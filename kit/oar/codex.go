package oar

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/kit/oar/core"
)

const (
	codexID         = "codex"
	codexRPCTimeout = 60 * time.Second
)

// CodexRuntime drives Codex via `codex app-server --listen stdio://`.
type CodexRuntime struct{}

func NewCodexRuntime() *CodexRuntime { return &CodexRuntime{} }

func (r *CodexRuntime) ID() string                        { return codexID }
func (r *CodexRuntime) DisplayName() string               { return "Codex" }
func (r *CodexRuntime) RefusedOptions() []RefusableOption { return RuntimeRefusedOptions(codexID) }
func (r *CodexRuntime) ProbesStartAgent() bool            { return false }

func (r *CodexRuntime) Capabilities() Capabilities {
	spec, _ := LookupRuntimeSpec(codexID)
	return spec.Capabilities
}

// CodexLoginStatus interprets `codex login status` output.
func CodexLoginStatus(ok bool, text string) LoginStatus {
	for _, line := range strings.Split(text, "\n") {
		if strings.EqualFold(strings.TrimSpace(line), "not logged in") {
			return LoginSignedOut
		}
	}
	if ok {
		return LoginSignedIn
	}
	return LoginUnknown
}

var codexLoginCheck = &LoginCheck{
	Args:   []string{"login", "status"},
	Status: CodexLoginStatus,
}

// CodexPolicy maps PermissionMode to Codex (approvalPolicy, sandbox).
func CodexPolicy(mode PermissionMode) (approvalPolicy, sandbox string) {
	switch mode.Effective() {
	case PermissionAcceptEdits:
		return "untrusted", "workspace-write"
	case PermissionBypass:
		return "never", "danger-full-access"
	case PermissionPlan:
		return "never", "read-only"
	default:
		return "untrusted", "read-only"
	}
}

// CodexOpenRequest builds the initial `thread/start` or `thread/resume` JSON-RPC method and params.
func CodexOpenRequest(opts *SessionOptions) (string, json.RawMessage) {
	approval, sandbox := CodexPolicy(opts.PermissionMode)
	fields := map[string]json.RawMessage{
		"cwd":            mustMarshalRaw(opts.Cwd),
		"approvalPolicy": mustMarshalRaw(approval),
		"sandbox":        mustMarshalRaw(sandbox),
	}
	if opts.Model != nil {
		fields["model"] = mustMarshalRaw(*opts.Model)
	}
	if opts.SystemPrompt != nil {
		fields["baseInstructions"] = mustMarshalRaw(*opts.SystemPrompt)
	}
	if opts.AppendSystemPrompt != nil {
		fields["developerInstructions"] = mustMarshalRaw(*opts.AppendSystemPrompt)
	}
	cfg := map[string]json.RawMessage{}
	if opts.Effort != nil {
		cfg["model_reasoning_effort"] = mustMarshalRaw(*opts.Effort)
	}
	if len(opts.DisallowedTools) > 0 {
		cfg["disallowed_tools"] = mustMarshalRaw(opts.DisallowedTools)
	}
	if len(opts.McpServers) > 0 {
		servers := make(map[string]json.RawMessage, len(opts.McpServers))
		for _, s := range opts.McpServers {
			if s.Kind == McpServerHttp || (s.Kind == 0 && s.URL != "") {
				hdrs := make(map[string]string, len(s.Headers))
				for _, h := range s.Headers {
					hdrs[h.Key] = h.Value
				}
				servers[s.Name] = mustMarshalRaw(struct {
					URL         string            `json:"url"`
					HTTPHeaders map[string]string `json:"http_headers"`
				}{URL: s.URL, HTTPHeaders: hdrs})
			} else {
				env := make(map[string]string, len(s.Env))
				for _, e := range s.Env {
					env[e.Key] = e.Value
				}
				args := s.Args
				if args == nil {
					args = []string{}
				}
				servers[s.Name] = mustMarshalRaw(struct {
					Command string            `json:"command"`
					Args    []string          `json:"args"`
					Env     map[string]string `json:"env"`
					Cwd     *string           `json:"cwd,omitempty"`
				}{Command: s.Command, Args: args, Env: env, Cwd: s.Cwd})
			}
		}
		cfg["mcp_servers"] = mustMarshalRaw(servers)
	}
	if len(cfg) > 0 {
		fields["config"] = mustMarshalRaw(cfg)
	}
	if opts.Resume != nil {
		fields["threadId"] = mustMarshalRaw(*opts.Resume)
		fields["excludeTurns"] = mustMarshalRaw(true)
		return "thread/resume", mustMarshalRaw(fields)
	}
	return "thread/start", mustMarshalRaw(fields)
}

var codexToolItems = []string{
	"commandExecution",
	"fileChange",
	"mcpToolCall",
	"dynamicToolCall",
	"webSearch",
	"collabAgentToolCall",
	"imageView",
}

func codexToolName(item json.RawMessage) string {
	kind, ok := core.StrOf(item, "type")
	if !ok || kind == "" {
		kind = "tool"
	}
	switch kind {
	case "mcpToolCall":
		srv, _ := core.StrOf(item, "server")
		if srv == "" {
			srv = "?"
		}
		tl, _ := core.StrOf(item, "tool")
		if tl == "" {
			tl = "?"
		}
		return fmt.Sprintf("mcp:%s/%s", srv, tl)
	case "dynamicToolCall":
		if tl, ok := core.StrOf(item, "tool"); ok && tl != "" {
			return tl
		}
		return kind
	default:
		return kind
	}
}

func codexPickFields(item json.RawMessage, keys ...string) json.RawMessage {
	var rawMap map[string]json.RawMessage
	if json.Unmarshal(item, &rawMap) != nil {
		return json.RawMessage("{}")
	}
	out := make(map[string]json.RawMessage, len(keys))
	for _, k := range keys {
		if v, ok := rawMap[k]; ok && len(bytes.TrimSpace(v)) > 0 && !bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			out[k] = v
		}
	}
	return mustMarshalRaw(out)
}

func codexToolInput(item json.RawMessage) json.RawMessage {
	kind, _ := core.StrOf(item, "type")
	switch kind {
	case "commandExecution":
		return codexPickFields(item, "command", "cwd")
	case "fileChange":
		return codexPickFields(item, "changes")
	case "mcpToolCall", "dynamicToolCall":
		var m map[string]json.RawMessage
		if json.Unmarshal(item, &m) == nil {
			if a, ok := m["arguments"]; ok && len(a) > 0 {
				return a
			}
		}
		return json.RawMessage("null")
	case "webSearch":
		return codexPickFields(item, "query", "action")
	case "collabAgentToolCall":
		return codexPickFields(item, "tool", "prompt", "receiverThreadIds")
	case "imageView":
		return codexPickFields(item, "path")
	default:
		return json.RawMessage("null")
	}
}

func codexToolOutput(item json.RawMessage) string {
	status, _ := core.StrOf(item, "status")
	kind, _ := core.StrOf(item, "type")
	switch kind {
	case "commandExecution":
		if agg, ok := core.StrOf(item, "aggregatedOutput"); ok && agg != "" {
			return agg
		}
		return status
	case "mcpToolCall":
		var parsed struct {
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(item, &parsed) == nil {
			if parsed.Error != nil && parsed.Error.Message != "" {
				return "error: " + parsed.Error.Message
			}
			var resObj struct {
				Content []struct {
					Text *string `json:"text"`
				} `json:"content"`
			}
			if json.Unmarshal(parsed.Result, &resObj) == nil {
				var texts []string
				for _, b := range resObj.Content {
					if b.Text != nil {
						texts = append(texts, *b.Text)
					}
				}
				if len(texts) > 0 {
					return strings.Join(texts, "\n")
				}
			}
			trimmed := bytes.TrimSpace(parsed.Result)
			if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
				return string(trimmed)
			}
		}
		return status
	case "dynamicToolCall":
		var parsed struct {
			ContentItems json.RawMessage `json:"contentItems"`
		}
		if json.Unmarshal(item, &parsed) == nil {
			trimmed := bytes.TrimSpace(parsed.ContentItems)
			if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
				return string(trimmed)
			}
		}
		return status
	case "webSearch":
		var parsed struct {
			Results json.RawMessage `json:"results"`
		}
		if json.Unmarshal(item, &parsed) == nil {
			trimmed := bytes.TrimSpace(parsed.Results)
			if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
				return string(trimmed)
			}
		}
		return ""
	default:
		return status
	}
}

func codexToolOK(item json.RawMessage) bool {
	var parsed struct {
		Status   *string `json:"status"`
		ExitCode *int64  `json:"exitCode"`
		Success  *bool   `json:"success"`
	}
	_ = json.Unmarshal(item, &parsed)
	if parsed.Status != nil {
		if *parsed.Status == "completed" {
			return parsed.ExitCode == nil || *parsed.ExitCode == 0
		}
		return false
	}
	if parsed.Success != nil {
		return *parsed.Success
	}
	return true
}

func codexFileChanges(item json.RawMessage) []EventKind {
	var parsed struct {
		Changes []struct {
			Path string `json:"path"`
			Kind struct {
				Type     string `json:"type"`
				MovePath string `json:"move_path"`
			} `json:"kind"`
		} `json:"changes"`
	}
	if json.Unmarshal(item, &parsed) != nil {
		return nil
	}
	var out []EventKind
	for _, ch := range parsed.Changes {
		if ch.Path == "" {
			continue
		}
		switch ch.Kind.Type {
		case "add":
			out = append(out, EventKind{Type: EventFileChanged, Path: ch.Path, Change: FileCreated})
		case "delete":
			out = append(out, EventKind{Type: EventFileChanged, Path: ch.Path, Change: FileDeleted})
		default:
			if ch.Kind.MovePath != "" {
				out = append(out, EventKind{Type: EventFileChanged, Path: ch.Path, Change: FileDeleted})
				out = append(out, EventKind{Type: EventFileChanged, Path: ch.Kind.MovePath, Change: FileCreated})
			} else {
				out = append(out, EventKind{Type: EventFileChanged, Path: ch.Path, Change: FileModified})
			}
		}
	}
	return out
}

// CodexServerRequestKind classifies a server-initiated Codex JSON-RPC request.
type CodexServerRequestKind uint8

const (
	CodexReqPermission CodexServerRequestKind = iota + 1
	CodexReqQuestion
	CodexReqUnsupported
)

type CodexServerRequest struct {
	Kind      CodexServerRequestKind
	AgentPath []string
	Tool      string
	Input     json.RawMessage
	Summary   string
	Text      string
}

type codexItemKey struct {
	thread string
	id     string
}

// CodexProjector folds Codex app-server notifications into OAR events.
type CodexProjector struct {
	rootThread       string
	subagents        *codexSubagents
	recordedChildren map[string]struct{}
	streamedItems    map[codexItemKey]struct{}
	completedItems   map[codexItemKey]struct{}
	items            map[codexItemKey]json.RawMessage
	total            *[2]uint64
	turnBaseline     *[2]uint64
	errorInTurn      bool
	lastError        *string
}

func NewCodexProjector(rootThread string) *CodexProjector {
	return &CodexProjector{
		rootThread:       rootThread,
		subagents:        newCodexSubagents(),
		recordedChildren: make(map[string]struct{}),
		streamedItems:    make(map[codexItemKey]struct{}),
		completedItems:   make(map[codexItemKey]struct{}),
		items:            make(map[codexItemKey]json.RawMessage),
	}
}

func (p *CodexProjector) threadOf(params json.RawMessage) string {
	var parsed struct {
		SubAgentActivity *struct {
			AgentThreadID string `json:"agentThreadId"`
		} `json:"subAgentActivity"`
		ThreadID string `json:"threadId"`
		Thread   *struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if json.Unmarshal(params, &parsed) == nil {
		if parsed.SubAgentActivity != nil && parsed.SubAgentActivity.AgentThreadID != "" {
			return parsed.SubAgentActivity.AgentThreadID
		}
		if parsed.ThreadID != "" {
			return parsed.ThreadID
		}
		if parsed.Thread != nil && parsed.Thread.ID != "" {
			return parsed.Thread.ID
		}
	}
	return p.rootThread
}

func (p *CodexProjector) Path(params json.RawMessage) []string {
	return p.subagents.path(p.rootThread, p.threadOf(params))
}

// Notification projects one Codex notification into (agentPath, EventKind) pairs.
func (p *CodexProjector) Notification(method string, params json.RawMessage) []codexProjectedEvent {
	evs, _ := p.project(method, params)
	return evs
}

func (p *CodexProjector) project(method string, params json.RawMessage) ([]codexProjectedEvent, bool) {
	thread := p.threadOf(params)
	out, keep := p.subagents.observe(p.rootThread, thread, method, params)
	if !keep {
		return nil, false
	}
	path := p.Path(params)
	root := len(path) == 0
	if method == "turn/started" {
		for k := range p.items {
			if k.thread == thread {
				delete(p.items, k)
			}
		}
		for k := range p.streamedItems {
			if k.thread == thread {
				delete(p.streamedItems, k)
			}
		}
		for k := range p.completedItems {
			if k.thread == thread {
				delete(p.completedItems, k)
			}
		}
	}

	switch method {
	case "item/agentMessage/delta":
		if delta, ok := core.StrOf(params, "delta"); ok && delta != "" {
			itemID, _ := core.StrOf(params, "itemId")
			p.streamedItems[codexItemKey{thread, itemID}] = struct{}{}
			out = append(out, codexProjectedEvent{Path: path, Kind: EventKind{Type: EventTextDelta, Text: delta}})
		}
	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		if delta, ok := core.StrOf(params, "delta"); ok && delta != "" {
			itemID, _ := core.StrOf(params, "itemId")
			p.streamedItems[codexItemKey{thread, itemID}] = struct{}{}
			out = append(out, codexProjectedEvent{Path: path, Kind: EventKind{Type: EventThinkingDelta, Text: delta}})
		}
	case "item/reasoning/summaryPartAdded":
		itemID, _ := core.StrOf(params, "itemId")
		if _, ok := p.streamedItems[codexItemKey{thread, itemID}]; ok {
			out = append(out, codexProjectedEvent{Path: path, Kind: EventKind{Type: EventThinkingDelta, Text: "\n\n"}})
		}
	case "item/started":
		var parsed struct {
			Item json.RawMessage `json:"item"`
		}
		_ = json.Unmarshal(params, &parsed)
		kind, _ := core.StrOf(parsed.Item, "type")
		if slices.Contains(codexToolItems, kind) {
			id, _ := core.StrOf(parsed.Item, "id")
			k := codexItemKey{thread, id}
			if _, ok := p.items[k]; ok {
				return out, true
			}
			if _, ok := p.completedItems[k]; ok {
				return out, true
			}
			p.items[k] = parsed.Item
			out = append(out, codexProjectedEvent{
				Path: path,
				Kind: EventKind{
					Type:  EventToolCallStarted,
					ID:    id,
					Name:  codexToolName(parsed.Item),
					Input: codexToolInput(parsed.Item),
				},
			})
		}
	case "item/completed":
		var parsed struct {
			TurnID string          `json:"turnId"`
			Item   json.RawMessage `json:"item"`
		}
		_ = json.Unmarshal(params, &parsed)
		id, _ := core.StrOf(parsed.Item, "id")
		k := codexItemKey{thread, id}
		if _, dup := p.completedItems[k]; dup {
			return out, true
		}
		p.completedItems[k] = struct{}{}
		kind, _ := core.StrOf(parsed.Item, "type")
		switch {
		case kind == "agentMessage":
			if text, ok := core.StrOf(parsed.Item, "text"); ok && text != "" {
				if _, streamed := p.streamedItems[k]; !streamed {
					out = append(out, codexProjectedEvent{
						Path: append([]string(nil), path...),
						Kind: EventKind{Type: EventTextDelta, Text: text},
					})
				}
				if !root && parsed.TurnID != "" {
					out = append(out, codexProjectedEvent{
						Path: path,
						Kind: EventKind{
							Type:     EventSubagentMessage,
							ThreadID: thread,
							TurnID:   parsed.TurnID,
							Text:     text,
						},
					})
				}
			}
		case kind == "reasoning":
			if _, streamed := p.streamedItems[k]; !streamed {
				var r struct {
					Summary []string `json:"summary"`
					Content []string `json:"content"`
				}
				_ = json.Unmarshal(parsed.Item, &r)
				parts := r.Summary
				if len(parts) == 0 {
					parts = r.Content
				}
				if len(parts) > 0 {
					out = append(out, codexProjectedEvent{
						Path: path,
						Kind: EventKind{Type: EventThinkingDelta, Text: strings.Join(parts, "\n\n")},
					})
				}
			}
		case slices.Contains(codexToolItems, kind):
			if _, had := p.items[k]; !had {
				out = append(out, codexProjectedEvent{
					Path: append([]string(nil), path...),
					Kind: EventKind{
						Type:  EventToolCallStarted,
						ID:    id,
						Name:  codexToolName(parsed.Item),
						Input: codexToolInput(parsed.Item),
					},
				})
			} else {
				delete(p.items, k)
			}
			ok := codexToolOK(parsed.Item)
			out = append(out, codexProjectedEvent{
				Path: append([]string(nil), path...),
				Kind: EventKind{
					Type:   EventToolCallFinished,
					ID:     id,
					OK:     ok,
					Output: codexToolOutput(parsed.Item),
				},
			})
			if ok && kind == "fileChange" {
				for _, fc := range codexFileChanges(parsed.Item) {
					out = append(out, codexProjectedEvent{Path: append([]string(nil), path...), Kind: fc})
				}
			}
		}
	case "thread/tokenUsage/updated":
		if root {
			var parsed struct {
				TokenUsage struct {
					Total struct {
						InputTokens  *uint64 `json:"inputTokens"`
						OutputTokens *uint64 `json:"outputTokens"`
					} `json:"total"`
				} `json:"tokenUsage"`
			}
			if json.Unmarshal(params, &parsed) == nil &&
				parsed.TokenUsage.Total.InputTokens != nil &&
				parsed.TokenUsage.Total.OutputTokens != nil {
				pair := [2]uint64{*parsed.TokenUsage.Total.InputTokens, *parsed.TokenUsage.Total.OutputTokens}
				p.total = &pair
			}
		}
	case "turn/started":
		if root {
			base := [2]uint64{0, 0}
			if p.total != nil {
				base = *p.total
			}
			p.turnBaseline = &base
			p.errorInTurn = false
			p.lastError = nil
		}
	case "error":
		var parsed struct {
			WillRetry bool `json:"willRetry"`
			Error     *struct {
				Message           string `json:"message"`
				AdditionalDetails string `json:"additionalDetails"`
			} `json:"error"`
		}
		_ = json.Unmarshal(params, &parsed)
		msg := "codex reported an error"
		if parsed.Error != nil && parsed.Error.Message != "" {
			msg = parsed.Error.Message
		}
		if parsed.Error != nil && parsed.Error.AdditionalDetails != "" {
			msg += ": " + parsed.Error.AdditionalDetails
		}
		if parsed.WillRetry {
			if root {
				m := msg
				p.lastError = &m
			}
		} else {
			if root {
				p.errorInTurn = true
			}
			out = append(out, codexProjectedEvent{Path: path, Kind: EventKind{Type: EventError, Message: msg}})
		}
	case "turn/completed":
		var parsed struct {
			Turn *struct {
				Status string `json:"status"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"turn"`
		}
		_ = json.Unmarshal(params, &parsed)
		var statusStr string
		if parsed.Turn != nil {
			statusStr = parsed.Turn.Status
		}
		var reason StopReason
		switch statusStr {
		case "completed":
			reason = StopCompleted
		case "interrupted":
			reason = StopAborted
		default:
			reason = StopError
		}
		if reason == StopError && !(root && p.errorInTurn) {
			var msg string
			if parsed.Turn != nil && parsed.Turn.Error != nil && parsed.Turn.Error.Message != "" {
				msg = parsed.Turn.Error.Message
			} else if root && p.lastError != nil {
				msg = *p.lastError
			} else {
				st := statusStr
				if st == "" {
					st = "failed"
				}
				msg = "codex turn " + st
			}
			out = append(out, codexProjectedEvent{Path: append([]string(nil), path...), Kind: EventKind{Type: EventError, Message: msg}})
		}
		var u Usage
		if root && p.total != nil && p.turnBaseline != nil {
			base := *p.turnBaseline
			p.turnBaseline = nil
			inDiff := uint64(0)
			if p.total[0] >= base[0] {
				inDiff = p.total[0] - base[0]
			}
			outDiff := uint64(0)
			if p.total[1] >= base[1] {
				outDiff = p.total[1] - base[1]
			}
			u.InputTokens = &inDiff
			u.OutputTokens = &outDiff
		}
		out = append(out, codexProjectedEvent{Path: path, Kind: EventKind{Type: EventTurnFinished, Reason: reason, Usage: u}})
	}
	return out, true
}

// ServerRequest classifies a server-initiated JSON-RPC request from Codex.
func (p *CodexProjector) ServerRequest(method string, params json.RawMessage) CodexServerRequest {
	agentPath := p.Path(params)
	reason, _ := core.StrOf(params, "reason")
	switch method {
	case "item/commandExecution/requestApproval", "execCommandApproval":
		var parsed struct {
			Command json.RawMessage `json:"command"`
			Cwd     json.RawMessage `json:"cwd"`
			Reason  json.RawMessage `json:"reason"`
		}
		_ = json.Unmarshal(params, &parsed)
		var cmdStr string
		if len(parsed.Command) > 0 {
			var s string
			var parts []string
			if json.Unmarshal(parsed.Command, &s) == nil {
				cmdStr = s
			} else if json.Unmarshal(parsed.Command, &parts) == nil {
				cmdStr = strings.Join(parts, " ")
			}
		}
		inObj := map[string]json.RawMessage{"command": mustMarshalRaw(cmdStr)}
		if len(bytes.TrimSpace(parsed.Cwd)) > 0 && !bytes.Equal(bytes.TrimSpace(parsed.Cwd), []byte("null")) {
			inObj["cwd"] = parsed.Cwd
		}
		if len(bytes.TrimSpace(parsed.Reason)) > 0 && !bytes.Equal(bytes.TrimSpace(parsed.Reason), []byte("null")) {
			inObj["reason"] = parsed.Reason
		}
		summary := fmt.Sprintf("Run: %s", cmdStr)
		if cmdStr == "" && reason != "" {
			summary = reason
		}
		return CodexServerRequest{
			Kind:      CodexReqPermission,
			AgentPath: agentPath,
			Tool:      "commandExecution",
			Input:     mustMarshalRaw(inObj),
			Summary:   summary,
		}
	case "item/fileChange/requestApproval", "applyPatchApproval":
		var parsed struct {
			ItemID      string          `json:"itemId"`
			FileChanges json.RawMessage `json:"fileChanges"`
			Reason      json.RawMessage `json:"reason"`
			GrantRoot   json.RawMessage `json:"grantRoot"`
		}
		_ = json.Unmarshal(params, &parsed)
		var changes json.RawMessage
		if parsed.ItemID != "" {
			if item, ok := p.items[codexItemKey{p.threadOf(params), parsed.ItemID}]; ok {
				var m map[string]json.RawMessage
				if json.Unmarshal(item, &m) == nil && len(m["changes"]) > 0 {
					changes = m["changes"]
				}
			}
		}
		if len(changes) == 0 && len(parsed.FileChanges) > 0 {
			changes = parsed.FileChanges
		}
		if len(changes) == 0 {
			changes = json.RawMessage("null")
		}
		var paths []string
		trimmedCh := bytes.TrimSpace(changes)
		if len(trimmedCh) > 0 && trimmedCh[0] == '[' {
			var list []struct {
				Path string `json:"path"`
			}
			if json.Unmarshal(trimmedCh, &list) == nil {
				for _, c := range list {
					if c.Path != "" {
						paths = append(paths, c.Path)
					}
				}
			}
		} else if len(trimmedCh) > 0 && trimmedCh[0] == '{' {
			var m map[string]json.RawMessage
			if json.Unmarshal(trimmedCh, &m) == nil {
				for k := range m {
					paths = append(paths, k)
				}
				slices.Sort(paths)
			}
		}
		inObj := map[string]json.RawMessage{"changes": changes}
		if len(bytes.TrimSpace(parsed.Reason)) > 0 && !bytes.Equal(bytes.TrimSpace(parsed.Reason), []byte("null")) {
			inObj["reason"] = parsed.Reason
		}
		if len(bytes.TrimSpace(parsed.GrantRoot)) > 0 && !bytes.Equal(bytes.TrimSpace(parsed.GrantRoot), []byte("null")) {
			inObj["grantRoot"] = parsed.GrantRoot
		}
		summary := "Apply file changes"
		if len(paths) > 0 {
			summary = "Edit: " + strings.Join(paths, ", ")
		} else if reason != "" {
			summary = reason
		}
		return CodexServerRequest{
			Kind:      CodexReqPermission,
			AgentPath: agentPath,
			Tool:      "fileChange",
			Input:     mustMarshalRaw(inObj),
			Summary:   summary,
		}
	case "item/permissions/requestApproval":
		var parsed struct {
			Permissions json.RawMessage `json:"permissions"`
			Reason      json.RawMessage `json:"reason"`
		}
		_ = json.Unmarshal(params, &parsed)
		in := mustMarshalRaw(struct {
			Permissions json.RawMessage `json:"permissions"`
			Reason      json.RawMessage `json:"reason"`
		}{Permissions: rawOrNullLocal(parsed.Permissions), Reason: rawOrNullLocal(parsed.Reason)})
		summary := "Grant additional permissions"
		if reason != "" {
			summary = reason
		}
		return CodexServerRequest{
			Kind:      CodexReqPermission,
			AgentPath: agentPath,
			Tool:      "permissions",
			Input:     in,
			Summary:   summary,
		}
	case "item/tool/requestUserInput":
		var parsed struct {
			Questions []struct {
				Question string `json:"question"`
			} `json:"questions"`
		}
		_ = json.Unmarshal(params, &parsed)
		var qs []string
		for _, q := range parsed.Questions {
			if q.Question != "" {
				qs = append(qs, q.Question)
			}
		}
		return CodexServerRequest{
			Kind:      CodexReqQuestion,
			AgentPath: agentPath,
			Text:      strings.Join(qs, "\n"),
		}
	default:
		return CodexServerRequest{Kind: CodexReqUnsupported}
	}
}

// CodexDecisionReply encodes the JSON-RPC result body for a Codex approval request.
func CodexDecisionReply(method string, params json.RawMessage, decision PermissionDecision) json.RawMessage {
	modern := func(once, always, no string) json.RawMessage {
		val := no
		switch decision.Kind {
		case DecisionAllowOnce:
			val = once
		case DecisionAllowAlways:
			val = always
		}
		return mustMarshalRaw(struct {
			Decision string `json:"decision"`
		}{Decision: val})
	}
	switch method {
	case "execCommandApproval", "applyPatchApproval":
		return modern("approved", "approved_for_session", "denied")
	case "item/permissions/requestApproval":
		var p struct {
			Permissions json.RawMessage `json:"permissions"`
		}
		_ = json.Unmarshal(params, &p)
		switch decision.Kind {
		case DecisionAllowOnce:
			return mustMarshalRaw(struct {
				Permissions json.RawMessage `json:"permissions"`
				Scope       string          `json:"scope"`
			}{Permissions: rawOrNullLocal(p.Permissions), Scope: "turn"})
		case DecisionAllowAlways:
			return mustMarshalRaw(struct {
				Permissions json.RawMessage `json:"permissions"`
				Scope       string          `json:"scope"`
			}{Permissions: rawOrNullLocal(p.Permissions), Scope: "session"})
		default:
			return json.RawMessage(`{"permissions":{}}`)
		}
	default:
		return modern("accept", "acceptForSession", "decline")
	}
}

type codexRPCOutcome struct {
	ok    bool
	value json.RawMessage
	err   string
}

type codexPendingApproval struct {
	nativeID json.RawMessage
	method   string
	params   json.RawMessage
}

type codexEarlyNotification struct {
	method string
	params json.RawMessage
	line   string
}

type codexSessionState struct {
	core         *SessionCore
	projMu       sync.Mutex
	projector    *CodexProjector
	threadID     string
	titleMu      sync.Mutex
	sessionTitle *string
	turnMu       sync.Mutex
	turnID       *string
	abortWanted  atomic.Bool
	approvals    *core.PendingTable[codexPendingApproval]
	cwd          string
	outputSchema json.RawMessage
	effort       *string
}

type codexShared struct {
	proc      *ChildProcess
	calls     *core.PendingRPCCalls[uint64, codexRPCOutcome]
	timeout   time.Duration
	sessionMu sync.Mutex
	session   *codexSessionState
	early     []codexEarlyNotification
}

func (s *codexShared) getSession() *codexSessionState {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	return s.session
}

func (s *codexShared) child() (*LineChild, error) {
	return s.proc.Require(codexID)
}

func (s *codexShared) sendRequest(method string, params any) (<-chan codexRPCOutcome, func(), error) {
	id := s.calls.NextSeq()
	ch, cleanup := s.calls.Register(id)
	child, err := s.child()
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	err = child.WriteJSON(struct {
		ID     uint64 `json:"id"`
		Method string `json:"method"`
		Params any    `json:"params"`
	}{ID: id, Method: method, Params: params})
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return ch, cleanup, nil
}

func (s *codexShared) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	ch, cleanup, err := s.sendRequest(method, params)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	timer := time.NewTimer(s.timeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		if res.ok {
			return res.value, nil
		}
		return nil, ProtocolError(fmt.Sprintf("codex %s: %s", method, res.err))
	case <-timer.C:
		return nil, ProtocolError(fmt.Sprintf("codex did not answer %s in time", method))
	case <-ctx.Done():
		return nil, ProtocolError(ctx.Err().Error())
	}
}

func (s *codexShared) notify(method string, params any) error {
	child, err := s.child()
	if err != nil {
		return err
	}
	return child.WriteJSON(struct {
		Method string `json:"method"`
		Params any    `json:"params"`
	}{Method: method, Params: params})
}

func (s *codexShared) replyOK(id json.RawMessage, result any) {
	child, err := s.child()
	if err != nil {
		slog.Warn("codex JSON-RPC reply dropped: child process unavailable", "request_id", string(id), "error", err)
		return
	}
	if err := child.WriteJSON(struct {
		ID     json.RawMessage `json:"id"`
		Result any             `json:"result"`
	}{ID: id, Result: result}); err != nil {
		slog.Error("codex JSON-RPC reply write failed", "request_id", string(id), "error", err)
	}
}

func (s *codexShared) replyErr(id json.RawMessage, code int64, msg string) {
	child, err := s.child()
	if err != nil {
		slog.Warn("codex JSON-RPC reply dropped: child process unavailable", "request_id", string(id), "error", err)
		return
	}
	if err := child.WriteJSON(struct {
		ID    json.RawMessage `json:"id"`
		Error struct {
			Code    int64  `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}{
		ID: id,
		Error: struct {
			Code    int64  `json:"code"`
			Message string `json:"message"`
		}{Code: code, Message: msg},
	}); err != nil {
		slog.Error("codex JSON-RPC reply write failed", "request_id", string(id), "error", err)
	}
}

func (s *codexShared) interrupt(sess *codexSessionState, turnID string) {
	id := s.calls.NextSeq()
	child, err := s.child()
	if err == nil {
		err = child.WriteJSON(struct {
			ID     uint64 `json:"id"`
			Method string `json:"method"`
			Params struct {
				ThreadID string `json:"threadId"`
				TurnID   string `json:"turnId"`
			} `json:"params"`
		}{
			ID:     id,
			Method: "turn/interrupt",
			Params: struct {
				ThreadID string `json:"threadId"`
				TurnID   string `json:"turnId"`
			}{ThreadID: sess.threadID, TurnID: turnID},
		})
	}
	if err != nil {
		slog.Warn("codex turn/interrupt call failed", "thread_id", sess.threadID, "turn_id", turnID, "error", err)
	}
}

func (s *codexShared) onLine(line string) {
	raw, ok := core.ParseStdoutJSON(codexID, line)
	if !ok {
		return
	}
	var msg struct {
		Method string          `json:"method"`
		ID     json.RawMessage `json:"id"`
		Params json.RawMessage `json:"params"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	hasID := len(bytes.TrimSpace(msg.ID)) > 0 && !bytes.Equal(bytes.TrimSpace(msg.ID), []byte("null"))
	hasMethod := msg.Method != ""
	switch {
	case !hasMethod && hasID:
		var numID uint64
		if json.Unmarshal(msg.ID, &numID) != nil {
			return
		}
		var out codexRPCOutcome
		if len(bytes.TrimSpace(msg.Error)) > 0 && !bytes.Equal(bytes.TrimSpace(msg.Error), []byte("null")) {
			errMsg, ok := core.StrOf(msg.Error, "message")
			if !ok {
				errMsg = string(msg.Error)
			}
			out = codexRPCOutcome{ok: false, err: errMsg}
		} else {
			val := msg.Result
			if len(val) == 0 {
				val = json.RawMessage("null")
			}
			out = codexRPCOutcome{ok: true, value: val}
		}
		s.calls.Resolve(numID, out)
	case hasMethod && hasID:
		params := msg.Params
		if len(params) == 0 {
			params = json.RawMessage("null")
		}
		s.onServerRequest(msg.Method, msg.ID, params)
	case hasMethod && !hasID:
		params := msg.Params
		if len(params) == 0 {
			params = json.RawMessage("null")
		}
		s.sessionMu.Lock()
		sess := s.session
		if sess == nil {
			s.early = append(s.early, codexEarlyNotification{method: msg.Method, params: params, line: line})
			s.sessionMu.Unlock()
			return
		}
		s.sessionMu.Unlock()
		s.onNotification(sess, msg.Method, params, line)
	}
}

func (s *codexShared) onNotification(sess *codexSessionState, method string, params json.RawMessage, line string) {
	sess.projMu.Lock()
	projected, keep := sess.projector.project(method, params)
	path := sess.projector.Path(params)
	if keep {
		for _, item := range projected {
			if item.Kind.Type == EventSubagentSpawned {
				if _, seen := sess.projector.recordedChildren[item.Kind.ThreadID]; !seen {
					sess.projector.recordedChildren[item.Kind.ThreadID] = struct{}{}
					sess.core.ChildSession(item.Kind.ParentThreadID, item.Kind.ThreadID, item.Path)
				}
			}
		}
		var relay struct {
			ThreadID         string `json:"threadId"`
			SubAgentActivity *struct {
				AgentThreadID string `json:"agentThreadId"`
			} `json:"subAgentActivity"`
		}
		if json.Unmarshal(params, &relay) == nil &&
			relay.SubAgentActivity != nil && relay.SubAgentActivity.AgentThreadID != "" &&
			relay.ThreadID != "" && relay.SubAgentActivity.AgentThreadID != relay.ThreadID &&
			len(path) > 0 {
			child := relay.SubAgentActivity.AgentThreadID
			if _, seen := sess.projector.recordedChildren[child]; !seen {
				sess.projector.recordedChildren[child] = struct{}{}
				sess.core.ChildSession(relay.ThreadID, child, path)
			}
		}
	}
	sess.projMu.Unlock()

	root := len(path) == 0
	if root {
		var nextTitle string
		switch method {
		case "thread/name/updated":
			if t, ok := core.StrOf(params, "threadName"); ok {
				nextTitle = t
			} else if t, ok := core.StrOf(params, "name"); ok {
				nextTitle = t
			}
		case "thread/started":
			var p struct {
				Thread struct {
					Name string `json:"name"`
				} `json:"thread"`
			}
			if json.Unmarshal(params, &p) == nil {
				nextTitle = p.Thread.Name
			}
		}
		if trimmed := strings.TrimSpace(nextTitle); trimmed != "" {
			sess.titleMu.Lock()
			t := trimmed
			sess.sessionTitle = &t
			sess.titleMu.Unlock()
		}
	}

	guard := sess.core.RecordRaw(method, path, line, params)
	if !keep {
		guard.Close()
		return
	}

	var interruptTurnID string
	if root && method == "turn/started" {
		var p struct {
			Turn struct {
				ID string `json:"id"`
			} `json:"turn"`
		}
		_ = json.Unmarshal(params, &p)
		if p.Turn.ID != "" {
			tid := p.Turn.ID
			sess.turnMu.Lock()
			sess.turnID = &tid
			sess.turnMu.Unlock()
		} else {
			sess.turnMu.Lock()
			sess.turnID = nil
			sess.turnMu.Unlock()
		}
		_ = sess.core.BeginTurn("")
		if p.Turn.ID != "" && sess.abortWanted.Load() {
			interruptTurnID = p.Turn.ID
		}
	}

	for _, ev := range projected {
		if len(ev.Path) == 0 && ev.Kind.Type == EventTurnFinished {
			sess.turnMu.Lock()
			sess.turnID = nil
			sess.turnMu.Unlock()
			sess.abortWanted.Store(false)
			s.proc.OnTurnFinished()
			sess.approvals.Clear()
		}
		guard.Emit(ev.Path, ev.Kind)
	}

	if method == "serverRequest/resolved" {
		var p struct {
			RequestID json.RawMessage `json:"requestId"`
		}
		if json.Unmarshal(params, &p) == nil && len(bytes.TrimSpace(p.RequestID)) > 0 && !bytes.Equal(bytes.TrimSpace(p.RequestID), []byte("null")) {
			reqID := jsonIDToString(p.RequestID)
			sess.approvals.WithdrawPermission(reqID, sess.core, func(codexPendingApproval) []string { return nil }, "withdrawn by codex")
		}
	}
	guard.Close()

	if interruptTurnID != "" {
		s.interrupt(sess, interruptTurnID)
	}
}

func (s *codexShared) onServerRequest(method string, id json.RawMessage, params json.RawMessage) {
	sess := s.getSession()
	if sess == nil {
		s.replyErr(id, -32601, "method not found")
		return
	}
	sess.projMu.Lock()
	req := sess.projector.ServerRequest(method, params)
	sess.projMu.Unlock()
	switch req.Kind {
	case CodexReqPermission:
		reqID := jsonIDToString(id)
		sess.approvals.Insert(reqID, codexPendingApproval{
			nativeID: append(json.RawMessage(nil), id...),
			method:   method,
			params:   append(json.RawMessage(nil), params...),
		})
		sess.core.Emit(req.AgentPath, EventKind{
			Type:      EventPermissionRequested,
			RequestID: reqID,
			Tool:      req.Tool,
			Input:     req.Input,
			Summary:   req.Summary,
		})
	case CodexReqQuestion:
		sess.core.Emit(req.AgentPath, EventKind{Type: EventQuestion, Text: req.Text})
		s.replyOK(id, struct {
			Answers map[string]string `json:"answers"`
		}{Answers: map[string]string{}})
	default:
		s.replyErr(id, -32601, "method not found")
	}
}

func (s *codexShared) onExit(code *int, stderr string) {
	msg := core.FormatExitMessage("codex app-server", code, stderr)
	s.calls.ResolveAllWith(func(uint64) codexRPCOutcome {
		return codexRPCOutcome{ok: false, err: msg}
	})
	s.proc.RecordExit(msg)
	var sc *SessionCore
	if sess := s.getSession(); sess != nil {
		sc = sess.core
	}
	s.proc.FinishExit(sc, msg)
}

func codexUserInput(cwd string, content []ContentBlock) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, 0, len(content))
	for _, blk := range content {
		switch blk.Kind {
		case ContentText:
			out = append(out, mustMarshalRaw(struct {
				Type         string   `json:"type"`
				Text         string   `json:"text"`
				TextElements []string `json:"text_elements"`
			}{Type: "text", Text: blk.Text, TextElements: []string{}}))
		case ContentFile:
			text, err := core.FileAsText(cwd, blk.Path, blk.Lines)
			if err != nil {
				return nil, err
			}
			out = append(out, mustMarshalRaw(struct {
				Type         string   `json:"type"`
				Text         string   `json:"text"`
				TextElements []string `json:"text_elements"`
			}{Type: "text", Text: text, TextElements: []string{}}))
		case ContentImage:
			full := core.AbsolutePath(cwd, blk.Path)
			info, err := os.Stat(full)
			if err != nil || info.IsDir() {
				return nil, Rejected(RejectionUnsupported, fmt.Sprintf("%s is not a file", full))
			}
			out = append(out, mustMarshalRaw(struct {
				Type string `json:"type"`
				Path string `json:"path"`
			}{Type: "localImage", Path: full}))
		}
	}
	return out, nil
}

type codexDriver struct {
	BaseDriver
	shared *codexShared
}

func (d *codexDriver) sess() *codexSessionState { return d.shared.getSession() }

func (d *codexDriver) ProcessGroupID() *uint32 { return d.shared.proc.PID() }

func (d *codexDriver) ReadSubagent(ctx context.Context, threadID string, turnID *string) (SubagentSnapshot, error) {
	reply, err := d.shared.call(ctx, "thread/read", struct {
		ThreadID     string `json:"threadId"`
		IncludeTurns bool   `json:"includeTurns"`
	}{ThreadID: threadID, IncludeTurns: turnID != nil})
	if err != nil {
		return SubagentSnapshot{}, err
	}
	return CodexReadSubagentSnapshot(reply, threadID, turnID)
}

func (d *codexDriver) SessionTitle() *string {
	s := d.sess()
	s.titleMu.Lock()
	defer s.titleMu.Unlock()
	return copyStringPtr(s.sessionTitle)
}

func (d *codexDriver) CheckContent(content []ContentBlock) error {
	_, err := codexUserInput(d.sess().cwd, content)
	return err
}

func (d *codexDriver) StartTurn(_ context.Context, content []ContentBlock) error {
	sess := d.sess()
	input, err := codexUserInput(sess.cwd, content)
	if err != nil {
		return err
	}
	params := struct {
		ThreadID     string            `json:"threadId"`
		Input        []json.RawMessage `json:"input"`
		Effort       *string           `json:"effort,omitempty"`
		OutputSchema json.RawMessage   `json:"outputSchema,omitempty"`
	}{
		ThreadID: sess.threadID,
		Input:    input,
		Effort:   sess.effort,
	}
	if len(bytes.TrimSpace(sess.outputSchema)) > 0 && !bytes.Equal(bytes.TrimSpace(sess.outputSchema), []byte("null")) {
		params.OutputSchema = sess.outputSchema
	}
	ch, cleanup, err := d.shared.sendRequest("turn/start", params)
	if err != nil {
		return err
	}
	sess.core.Spawn(func() {
		defer cleanup()
		res, ok := <-ch
		if !ok {
			return
		}
		if res.ok {
			var p struct {
				Turn struct {
					ID string `json:"id"`
				} `json:"turn"`
			}
			if json.Unmarshal(res.value, &p) == nil && p.Turn.ID != "" {
				sess.turnMu.Lock()
				if sess.turnID == nil {
					tid := p.Turn.ID
					sess.turnID = &tid
				}
				sess.turnMu.Unlock()
			}
		} else {
			sess.core.EmitRoot(EventKind{Type: EventError, Message: "codex refused the turn: " + res.err})
			sess.core.EmitRoot(EventKind{Type: EventTurnFinished, Reason: StopError})
		}
	})
	return nil
}

func (d *codexDriver) Steer(_ context.Context, content []ContentBlock) error {
	sess := d.sess()
	sess.turnMu.Lock()
	tid := copyStringPtr(sess.turnID)
	sess.turnMu.Unlock()
	if tid == nil {
		return Rejected(RejectionNoActiveTurn, "codex has not reported the running turn's id yet")
	}
	input, err := codexUserInput(sess.cwd, content)
	if err != nil {
		return err
	}
	ch, cleanup, err := d.shared.sendRequest("turn/steer", struct {
		ThreadID       string            `json:"threadId"`
		ExpectedTurnID string            `json:"expectedTurnId"`
		Input          []json.RawMessage `json:"input"`
	}{ThreadID: sess.threadID, ExpectedTurnID: *tid, Input: input})
	if err != nil {
		return err
	}
	sess.core.Spawn(func() {
		defer cleanup()
		res, ok := <-ch
		if ok && !res.ok {
			sess.core.EmitRoot(EventKind{Type: EventError, Message: "codex refused the steer: " + res.err})
		}
	})
	return nil
}

func (d *codexDriver) Abort(_ context.Context) error {
	sess := d.sess()
	sess.abortWanted.Store(true)
	sess.turnMu.Lock()
	tid := copyStringPtr(sess.turnID)
	sess.turnMu.Unlock()
	if tid != nil {
		d.shared.interrupt(sess, *tid)
	}
	d.shared.proc.ArmAbort(sess.core)
	return nil
}

func (d *codexDriver) RespondPermission(_ context.Context, requestID string, decision PermissionDecision) error {
	pending, err := d.sess().approvals.Take(requestID, codexID)
	if err != nil {
		return err
	}
	d.shared.replyOK(pending.nativeID, CodexDecisionReply(pending.method, pending.params, decision))
	return nil
}

func (d *codexDriver) Compact(ctx context.Context) error {
	_, err := d.shared.call(ctx, "thread/compact/start", struct {
		ThreadID string `json:"threadId"`
	}{ThreadID: d.sess().threadID})
	return err
}

func (d *codexDriver) Dispose(ctx context.Context) {
	d.shared.proc.Dispose(ctx, d.sess().core)
}

func (d *codexDriver) SignalDispose() {
	d.shared.proc.SignalDispose(d.sess().core)
}

func connectCodex(ctx context.Context, binary, cwd string, opts *SessionOptions) (*codexShared, error) {
	timeout := codexRPCTimeout
	if opts != nil && opts.RequestTimeout != nil {
		timeout = *opts.RequestTimeout
	}
	shared := &codexShared{
		proc:    core.NewChildProcess(),
		calls:   core.NewPendingRPCCalls[uint64, codexRPCOutcome](),
		timeout: timeout,
	}
	var env []EnvVar
	if opts != nil {
		env = opts.Env
	}
	child, err := core.SpawnLineChild(SpawnSpec{
		Label:   codexID,
		Binary:  binary,
		Args:    []string{"app-server", "--listen", "stdio://"},
		Cwd:     cwd,
		Env:     env,
		Options: opts,
	}, shared.onLine, shared.onExit)
	if err != nil {
		return nil, err
	}
	shared.proc.Attach(child)
	_, err = shared.call(ctx, "initialize", struct {
		ClientInfo struct {
			Name    string `json:"name"`
			Title   string `json:"title"`
			Version string `json:"version"`
		} `json:"clientInfo"`
		Capabilities struct {
			ExperimentalAPI bool `json:"experimentalApi"`
		} `json:"capabilities"`
	}{
		ClientInfo: struct {
			Name    string `json:"name"`
			Title   string `json:"title"`
			Version string `json:"version"`
		}{Name: "vibevalley", Title: "VibeValley", Version: "0.1.0"},
		Capabilities: struct {
			ExperimentalAPI bool `json:"experimentalApi"`
		}{ExperimentalAPI: true},
	})
	if err == nil {
		err = shared.notify("initialized", struct{}{})
	}
	if err != nil {
		child.Kill(ctx)
		return nil, err
	}
	return shared, nil
}

func (r *CodexRuntime) Installation(ctx context.Context) Installation {
	return core.ProbeInstallationWith(ctx, codexID, codexLoginCheck)
}

func (r *CodexRuntime) AccountUsage(ctx context.Context) (AccountUsage, error) {
	binary, err := RequireBinary(codexID)
	if err != nil {
		return AccountUsage{}, err
	}
	shared, err := connectCodex(ctx, binary, os.TempDir(), nil)
	if err != nil {
		return AccountUsage{}, err
	}
	defer shared.proc.KillChild(context.Background())

	var acct struct {
		Account *struct {
			Type  string  `json:"type"`
			Email *string `json:"email"`
		} `json:"account"`
		RequiresOpenAIAuth *bool `json:"requiresOpenaiAuth"`
	}
	if rawAcct, aErr := shared.call(ctx, "account/read", struct{}{}); aErr == nil {
		_ = json.Unmarshal(rawAcct, &acct)
	}
	nonSub := (acct.Account != nil && (acct.Account.Type == "apiKey" || acct.Account.Type == "amazonBedrock")) ||
		(acct.RequiresOpenAIAuth != nil && !*acct.RequiresOpenAIAuth)
	if nonSub {
		return AccountUsage{Kind: AccountUsageUnsupported, Reason: "unsupported_auth_mode"}, nil
	}
	var email *string
	if acct.Account != nil && acct.Account.Type == "chatgpt" {
		email = acct.Account.Email
	}
	limits, err := shared.call(ctx, "account/rateLimits/read", struct{}{})
	if err != nil {
		if ae, ok := err.(*AgentError); ok && ae.Kind == ErrProtocol && strings.Contains(strings.ToLower(ae.Message), "auth") {
			return AccountUsage{Kind: AccountUsageReauthRequired, Reason: "not_authenticated"}, nil
		}
		return AccountUsage{}, err
	}
	usage, ok := CodexUsageOf(limits, email)
	if !ok {
		return AccountUsage{}, ProtocolError("codex returned no usable account usage windows")
	}
	return *usage, nil
}

func (r *CodexRuntime) ListModels(ctx context.Context) ([]ModelInfo, error) {
	binary, err := RequireBinary(codexID)
	if err != nil {
		return nil, err
	}
	shared, err := connectCodex(ctx, binary, os.TempDir(), nil)
	if err != nil {
		return nil, err
	}
	defer shared.proc.KillChild(context.Background())

	var models []ModelInfo
	cursor := json.RawMessage("null")
	for {
		pageRaw, err := shared.call(ctx, "model/list", struct {
			Cursor json.RawMessage `json:"cursor"`
			Limit  int             `json:"limit"`
		}{Cursor: cursor, Limit: 100})
		if err != nil {
			return nil, err
		}
		var page struct {
			Data []struct {
				Hidden                    bool   `json:"hidden"`
				Model                     string `json:"model"`
				ID                        string `json:"id"`
				DisplayName               string `json:"displayName"`
				SupportedReasoningEfforts []struct {
					ReasoningEffort string `json:"reasoningEffort"`
				} `json:"supportedReasoningEfforts"`
				DefaultReasoningEffort *string `json:"defaultReasoningEffort"`
				IsDefault              bool    `json:"isDefault"`
			} `json:"data"`
			NextCursor json.RawMessage `json:"nextCursor"`
		}
		_ = json.Unmarshal(pageRaw, &page)
		for _, m := range page.Data {
			if m.Hidden {
				continue
			}
			id := m.Model
			if id == "" {
				id = m.ID
			}
			if id == "" {
				continue
			}
			name := m.DisplayName
			if name == "" {
				name = id
			}
			info := NewModelInfo(id, name)
			for _, e := range m.SupportedReasoningEfforts {
				if e.ReasoningEffort != "" {
					info.EffortLevels = append(info.EffortLevels, e.ReasoningEffort)
				}
			}
			info.DefaultEffort = m.DefaultReasoningEffort
			info.IsDefault = m.IsDefault
			models = append(models, info)
		}
		trimmed := bytes.TrimSpace(page.NextCursor)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			break
		}
		cursor = trimmed
	}
	return models, nil
}

func (r *CodexRuntime) Open(ctx context.Context, opts SessionOptions) (Session, error) {
	if err := opts.Prepare(codexID); err != nil {
		return nil, err
	}
	binary, err := opts.ResolveBinary(codexID)
	if err != nil {
		return nil, err
	}
	shared, err := connectCodex(ctx, binary, opts.Cwd, &opts)
	if err != nil {
		return nil, err
	}
	method, params := CodexOpenRequest(&opts)
	reply, err := shared.call(ctx, method, params)
	if err != nil {
		shared.proc.KillChild(ctx)
		if opts.Resume != nil {
			if ae, ok := err.(*AgentError); ok && ae.Kind == ErrProtocol {
				return nil, RejectedError("session_not_found: " + ae.Message)
			}
		}
		return nil, err
	}
	var opened struct {
		Thread *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"thread"`
		Model *string `json:"model"`
	}
	_ = json.Unmarshal(reply, &opened)
	if opened.Thread == nil || opened.Thread.ID == "" {
		shared.proc.KillChild(ctx)
		return nil, ProtocolError(fmt.Sprintf("codex %s returned no thread id", method))
	}
	threadID := opened.Thread.ID
	if opts.Model != nil && opened.Model != nil && *opts.Model != *opened.Model {
		shared.proc.KillChild(ctx)
		return nil, UnsupportedError("model", fmt.Sprintf("codex runs `%s` although `%s` was requested", *opened.Model, *opts.Model))
	}
	sc, err := core.OpenSessionCore(codexID, threadID, &opts, opened.Model)
	if err != nil {
		shared.proc.KillChild(ctx)
		return nil, err
	}
	if opts.Resume != nil {
		sc.ResumeMeter(reply, "missing_codex_resume_baseline")
	}
	sc.EmitRoot(EventKind{Type: EventSessionStarted, SessionID: threadID, Model: opened.Model})
	var initialTitle *string
	if trimmed := strings.TrimSpace(opened.Thread.Name); trimmed != "" {
		initialTitle = &trimmed
	}
	sess := &codexSessionState{
		core:         sc,
		projector:    NewCodexProjector(threadID),
		threadID:     threadID,
		sessionTitle: initialTitle,
		approvals:    core.NewPendingTable[codexPendingApproval](),
		cwd:          opts.Cwd,
		outputSchema: opts.OutputSchema,
		effort:       opts.Effort,
	}
	shared.sessionMu.Lock()
	shared.session = sess
	held := shared.early
	shared.early = nil
	shared.sessionMu.Unlock()

	for _, item := range held {
		shared.onNotification(sess, item.method, item.params, item.line)
	}
	if msg, ok := shared.proc.ExitMessage(); ok {
		shared.proc.FinishExit(sess.core, msg)
	}
	return NewCoreSession(sc, &codexDriver{shared: shared}, r.Capabilities()), nil
}

func codexWindowLabel(minutes *float64) string {
	if minutes == nil || *minutes <= 0 {
		return "Usage limit"
	}
	m := uint64(*minutes)
	unit := func(n uint64, one, many string) string {
		if n == 1 {
			return fmt.Sprintf("%d %s", n, one)
		}
		return fmt.Sprintf("%d %s", n, many)
	}
	switch {
	case m%(7*24*60) == 0:
		return unit(m/(7*24*60), "week", "weeks")
	case m%(24*60) == 0:
		return unit(m/(24*60), "day", "days")
	case m%60 == 0:
		return unit(m/60, "hour", "hours")
	default:
		return fmt.Sprintf("%d minutes", m)
	}
}

type wireCodexRateWindow struct {
	UsedPercent       *float64 `json:"usedPercent"`
	WindowDurationMin *float64 `json:"windowDurationMins"`
	ResetsAt          *int64   `json:"resetsAt"`
}

type wireCodexRateBucket struct {
	LimitID              *string              `json:"limitId"`
	LimitName            *string              `json:"limitName"`
	PlanType             *string              `json:"planType"`
	RateLimitReachedType json.RawMessage      `json:"rateLimitReachedType"`
	Primary              *wireCodexRateWindow `json:"primary"`
	Secondary            *wireCodexRateWindow `json:"secondary"`
}

// CodexUsageOf projects Codex's `account/rateLimits/read` result into AccountUsage.
func CodexUsageOf(result json.RawMessage, email *string) (*AccountUsage, bool) {
	cleanText := func(s *string) (string, bool) {
		if s == nil {
			return "", false
		}
		t := strings.TrimSpace(*s)
		if t == "" || len(t) > 80 {
			return "", false
		}
		return t, true
	}
	var parsed struct {
		RateLimits          *wireCodexRateBucket            `json:"rateLimits"`
		RateLimitsByLimitID map[string]*wireCodexRateBucket `json:"rateLimitsByLimitId"`
	}
	if json.Unmarshal(result, &parsed) != nil {
		return nil, false
	}
	var buckets []*wireCodexRateBucket
	var primaryID string
	var hasPrimaryID bool
	if parsed.RateLimits != nil {
		buckets = append(buckets, parsed.RateLimits)
		primaryID, hasPrimaryID = cleanText(parsed.RateLimits.LimitID)
	}
	if len(parsed.RateLimitsByLimitID) > 0 {
		keys := make([]string, 0, len(parsed.RateLimitsByLimitID))
		for k := range parsed.RateLimitsByLimitID {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			b := parsed.RateLimitsByLimitID[k]
			if b == nil {
				continue
			}
			bID, hasBID := cleanText(b.LimitID)
			if hasPrimaryID && (primaryID == k || (hasBID && primaryID == bID)) {
				continue
			}
			buckets = append(buckets, b)
		}
	}
	var windows []UsageWindow
	var rateLimited bool
	var plan *string
	for _, b := range buckets {
		limitID, hasLimitID := cleanText(b.LimitID)
		source, hasSource := cleanText(b.LimitName)
		if !hasSource && hasLimitID {
			if limitID == "codex" {
				source = "Codex"
			} else {
				source = limitID
			}
			hasSource = true
		}
		if plan == nil {
			if p, ok := cleanText(b.PlanType); ok {
				plan = &p
			}
		}
		if len(bytes.TrimSpace(b.RateLimitReachedType)) > 0 && !bytes.Equal(bytes.TrimSpace(b.RateLimitReachedType), []byte("null")) {
			rateLimited = true
		}
		for _, pair := range []struct {
			kind string
			w    *wireCodexRateWindow
		}{{"primary", b.Primary}, {"secondary", b.Secondary}} {
			if pair.w == nil || pair.w.UsedPercent == nil {
				continue
			}
			used := *pair.w.UsedPercent
			if used < 0.0 || used > 100.0 {
				continue
			}
			dur := codexWindowLabel(pair.w.WindowDurationMin)
			label := dur
			if hasSource {
				label = fmt.Sprintf("%s · %s", source, dur)
			}
			var resetsAt *string
			if pair.w.ResetsAt != nil {
				ts := time.Unix(*pair.w.ResetsAt, 0).UTC().Format("2006-01-02T15:04:05.000Z")
				resetsAt = &ts
			}
			var id *string
			if hasLimitID {
				v := fmt.Sprintf("%s:%s", limitID, pair.kind)
				id = &v
			}
			var durMs *uint64
			if pair.w.WindowDurationMin != nil && *pair.w.WindowDurationMin > 0 {
				ms := uint64(*pair.w.WindowDurationMin * 60_000.0)
				durMs = &ms
			}
			windows = append(windows, UsageWindow{
				Label:      label,
				UsedRatio:  core.RatioFromPercent(used),
				ResetsAt:   resetsAt,
				ID:         id,
				DurationMs: durMs,
			})
			if used >= 100.0 {
				rateLimited = true
			}
		}
	}
	if len(windows) == 0 {
		return nil, false
	}
	return &AccountUsage{
		Kind:        AccountUsageAvailable,
		Plan:        plan,
		Email:       email,
		RateLimited: rateLimited,
		Windows:     windows,
	}, true
}

func mustMarshalRaw(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func rawOrNullLocal(r json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(r)) == 0 {
		return json.RawMessage("null")
	}
	return r
}

func jsonIDToString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(bytes.TrimSpace(raw))
}

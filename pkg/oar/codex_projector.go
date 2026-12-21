package oar

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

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

func codexFileChanges(item json.RawMessage) []core.EventKind {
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
	var out []core.EventKind
	for _, ch := range parsed.Changes {
		if ch.Path == "" {
			continue
		}
		switch ch.Kind.Type {
		case "add":
			out = append(out, core.EventKind{Type: core.EventFileChanged, Path: ch.Path, Change: core.FileCreated})
		case "delete":
			out = append(out, core.EventKind{Type: core.EventFileChanged, Path: ch.Path, Change: core.FileDeleted})
		default:
			if ch.Kind.MovePath != "" {
				out = append(out, core.EventKind{Type: core.EventFileChanged, Path: ch.Path, Change: core.FileDeleted})
				out = append(out, core.EventKind{Type: core.EventFileChanged, Path: ch.Kind.MovePath, Change: core.FileCreated})
			} else {
				out = append(out, core.EventKind{Type: core.EventFileChanged, Path: ch.Path, Change: core.FileModified})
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
	Questions []core.UserQuestionItem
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
			out = append(out, codexProjectedEvent{Path: path, Kind: core.EventKind{Type: core.EventTextDelta, Text: delta}})
		}
	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		if delta, ok := core.StrOf(params, "delta"); ok && delta != "" {
			itemID, _ := core.StrOf(params, "itemId")
			p.streamedItems[codexItemKey{thread, itemID}] = struct{}{}
			out = append(out, codexProjectedEvent{Path: path, Kind: core.EventKind{Type: core.EventThinkingDelta, Text: delta}})
		}
	case "item/reasoning/summaryPartAdded":
		itemID, _ := core.StrOf(params, "itemId")
		if _, ok := p.streamedItems[codexItemKey{thread, itemID}]; ok {
			out = append(out, codexProjectedEvent{Path: path, Kind: core.EventKind{Type: core.EventThinkingDelta, Text: "\n\n"}})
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
				Kind: core.EventKind{
					Type:  core.EventToolCallStarted,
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
						Kind: core.EventKind{Type: core.EventTextDelta, Text: text},
					})
				}
				if !root && parsed.TurnID != "" {
					out = append(out, codexProjectedEvent{
						Path: path,
						Kind: core.EventKind{
							Type:     core.EventSubagentMessage,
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
						Kind: core.EventKind{Type: core.EventThinkingDelta, Text: strings.Join(parts, "\n\n")},
					})
				}
			}
		case slices.Contains(codexToolItems, kind):
			if _, had := p.items[k]; !had {
				out = append(out, codexProjectedEvent{
					Path: append([]string(nil), path...),
					Kind: core.EventKind{
						Type:  core.EventToolCallStarted,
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
				Kind: core.EventKind{
					Type:   core.EventToolCallFinished,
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
			out = append(out, codexProjectedEvent{Path: path, Kind: core.EventKind{Type: core.EventError, Message: msg}})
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
		var reason core.StopReason
		switch statusStr {
		case "completed":
			reason = core.StopCompleted
		case "interrupted":
			reason = core.StopAborted
		default:
			reason = core.StopError
		}
		if reason == core.StopError && !(root && p.errorInTurn) {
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
			out = append(out, codexProjectedEvent{Path: append([]string(nil), path...), Kind: core.EventKind{Type: core.EventError, Message: msg}})
		}
		var u core.Usage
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
		out = append(out, codexProjectedEvent{Path: path, Kind: core.EventKind{Type: core.EventTurnFinished, Reason: reason, Usage: u}})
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
				ID          string `json:"id"`
				Header      string `json:"header"`
				Question    string `json:"question"`
				MultiSelect bool   `json:"multiSelect"`
				IsOther     bool   `json:"isOther"`
				IsSecret    bool   `json:"isSecret"`
				Options     []struct {
					ID          string `json:"id"`
					Label       string `json:"label"`
					Description string `json:"description"`
				} `json:"options"`
			} `json:"questions"`
		}
		_ = json.Unmarshal(params, &parsed)
		var qs []string
		var items []core.UserQuestionItem
		for qi, q := range parsed.Questions {
			if strings.TrimSpace(q.Question) == "" {
				continue
			}
			qs = append(qs, q.Question)
			qid := strings.TrimSpace(q.ID)
			if qid == "" {
				qid = fmt.Sprintf("q%d", qi)
			}
			var hdr *string
			if strings.TrimSpace(q.Header) != "" {
				h := strings.TrimSpace(q.Header)
				hdr = &h
			}
			opts := make([]core.UserQuestionOption, 0, len(q.Options))
			for oi, o := range q.Options {
				oid := strings.TrimSpace(o.ID)
				if oid == "" {
					oid = fmt.Sprintf("o%d", oi)
				}
				var desc *string
				if o.Description != "" {
					d := o.Description
					desc = &d
				}
				opts = append(opts, core.UserQuestionOption{
					ID:          oid,
					Label:       o.Label,
					Description: desc,
				})
			}
			items = append(items, core.UserQuestionItem{
				ID:          qid,
				Question:    q.Question,
				Header:      hdr,
				Options:     opts,
				MultiSelect: q.MultiSelect,
				AllowOther:  q.IsOther || len(opts) == 0,
				Secret:      q.IsSecret,
			})
		}
		return CodexServerRequest{
			Kind:      CodexReqQuestion,
			AgentPath: agentPath,
			Text:      strings.Join(qs, "\n"),
			Questions: items,
		}
	default:
		return CodexServerRequest{Kind: CodexReqUnsupported}
	}
}

// CodexDecisionReply encodes the JSON-RPC result body for a Codex approval request.
func CodexDecisionReply(method string, params json.RawMessage, decision core.PermissionDecision) json.RawMessage {
	modern := func(once, always, no string) json.RawMessage {
		val := no
		switch decision.Kind {
		case core.DecisionAllowOnce:
			val = once
		case core.DecisionAllowAlways:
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
		case core.DecisionAllowOnce:
			return mustMarshalRaw(struct {
				Permissions json.RawMessage `json:"permissions"`
				Scope       string          `json:"scope"`
			}{Permissions: rawOrNullLocal(p.Permissions), Scope: "turn"})
		case core.DecisionAllowAlways:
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

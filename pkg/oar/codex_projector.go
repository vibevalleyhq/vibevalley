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
		clearCodexThreadItems(p, thread)
	}

	switch method {
	case "item/agentMessage/delta":
		out = projectCodexStreamDelta(p, thread, path, params, core.EventTextDelta, out)
	case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
		out = projectCodexStreamDelta(p, thread, path, params, core.EventThinkingDelta, out)
	case "item/reasoning/summaryPartAdded":
		itemID, _ := core.StrOf(params, "itemId")
		if _, ok := p.streamedItems[codexItemKey{thread, itemID}]; ok {
			out = append(out, codexProjectedEvent{Path: path, Kind: core.EventKind{Type: core.EventThinkingDelta, Text: "\n\n"}})
		}
	case "item/started":
		out = projectCodexItemStarted(p, thread, path, params, out)
	case "item/completed":
		out = projectCodexItemCompleted(p, thread, path, root, params, out)
	case "thread/tokenUsage/updated":
		if root {
			projectCodexTokenUsage(p, params)
		}
	case "turn/started":
		if root {
			projectCodexRootTurnStarted(p)
		}
	case "error":
		out = projectCodexError(p, path, root, params, out)
	case "turn/completed":
		out = projectCodexTurnCompleted(p, path, root, params, out)
	}
	return out, true
}

func clearCodexThreadItems(p *CodexProjector, thread string) {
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

func projectCodexStreamDelta(p *CodexProjector, thread string, path []string, params json.RawMessage, evType core.EventType, out []codexProjectedEvent) []codexProjectedEvent {
	delta, ok := core.StrOf(params, "delta")
	if !ok || delta == "" {
		return out
	}
	itemID, _ := core.StrOf(params, "itemId")
	p.streamedItems[codexItemKey{thread, itemID}] = struct{}{}
	return append(out, codexProjectedEvent{Path: path, Kind: core.EventKind{Type: evType, Text: delta}})
}

func projectCodexItemStarted(p *CodexProjector, thread string, path []string, params json.RawMessage, out []codexProjectedEvent) []codexProjectedEvent {
	var parsed struct {
		Item json.RawMessage `json:"item"`
	}
	_ = json.Unmarshal(params, &parsed)
	kind, _ := core.StrOf(parsed.Item, "type")
	if !slices.Contains(codexToolItems, kind) {
		return out
	}
	id, _ := core.StrOf(parsed.Item, "id")
	k := codexItemKey{thread, id}
	if _, ok := p.items[k]; ok {
		return out
	}
	if _, ok := p.completedItems[k]; ok {
		return out
	}
	p.items[k] = parsed.Item
	return append(out, codexProjectedEvent{
		Path: path,
		Kind: core.EventKind{
			Type:  core.EventToolCallStarted,
			ID:    id,
			Name:  codexToolName(parsed.Item),
			Input: codexToolInput(parsed.Item),
		},
	})
}

func projectCodexItemCompleted(p *CodexProjector, thread string, path []string, root bool, params json.RawMessage, out []codexProjectedEvent) []codexProjectedEvent {
	var parsed struct {
		TurnID string          `json:"turnId"`
		Item   json.RawMessage `json:"item"`
	}
	_ = json.Unmarshal(params, &parsed)
	id, _ := core.StrOf(parsed.Item, "id")
	k := codexItemKey{thread, id}
	if _, dup := p.completedItems[k]; dup {
		return out
	}
	p.completedItems[k] = struct{}{}
	kind, _ := core.StrOf(parsed.Item, "type")
	switch {
	case kind == "agentMessage":
		return projectCodexCompletedMessage(p, k, thread, parsed.TurnID, path, root, parsed.Item, out)
	case kind == "reasoning":
		return projectCodexCompletedReasoning(p, k, path, parsed.Item, out)
	case slices.Contains(codexToolItems, kind):
		return projectCodexCompletedTool(p, k, id, kind, path, parsed.Item, out)
	default:
		return out
	}
}

func projectCodexCompletedMessage(p *CodexProjector, k codexItemKey, thread, turnID string, path []string, root bool, item json.RawMessage, out []codexProjectedEvent) []codexProjectedEvent {
	text, ok := core.StrOf(item, "text")
	if !ok || text == "" {
		return out
	}
	if _, streamed := p.streamedItems[k]; !streamed {
		out = append(out, codexProjectedEvent{
			Path: append([]string(nil), path...),
			Kind: core.EventKind{Type: core.EventTextDelta, Text: text},
		})
	}
	if !root && turnID != "" {
		out = append(out, codexProjectedEvent{
			Path: path,
			Kind: core.EventKind{
				Type:     core.EventSubagentMessage,
				ThreadID: thread,
				TurnID:   turnID,
				Text:     text,
			},
		})
	}
	return out
}

func projectCodexCompletedReasoning(p *CodexProjector, k codexItemKey, path []string, item json.RawMessage, out []codexProjectedEvent) []codexProjectedEvent {
	if _, streamed := p.streamedItems[k]; streamed {
		return out
	}
	var r struct {
		Summary []string `json:"summary"`
		Content []string `json:"content"`
	}
	_ = json.Unmarshal(item, &r)
	parts := r.Summary
	if len(parts) == 0 {
		parts = r.Content
	}
	if len(parts) == 0 {
		return out
	}
	return append(out, codexProjectedEvent{
		Path: path,
		Kind: core.EventKind{Type: core.EventThinkingDelta, Text: strings.Join(parts, "\n\n")},
	})
}

func projectCodexCompletedTool(p *CodexProjector, k codexItemKey, id, kind string, path []string, item json.RawMessage, out []codexProjectedEvent) []codexProjectedEvent {
	if _, had := p.items[k]; !had {
		out = append(out, codexProjectedEvent{
			Path: append([]string(nil), path...),
			Kind: core.EventKind{
				Type:  core.EventToolCallStarted,
				ID:    id,
				Name:  codexToolName(item),
				Input: codexToolInput(item),
			},
		})
	} else {
		delete(p.items, k)
	}
	ok := codexToolOK(item)
	out = append(out, codexProjectedEvent{
		Path: append([]string(nil), path...),
		Kind: core.EventKind{
			Type:   core.EventToolCallFinished,
			ID:     id,
			OK:     ok,
			Output: codexToolOutput(item),
		},
	})
	if ok && kind == "fileChange" {
		for _, fc := range codexFileChanges(item) {
			out = append(out, codexProjectedEvent{Path: append([]string(nil), path...), Kind: fc})
		}
	}
	return out
}

func projectCodexTokenUsage(p *CodexProjector, params json.RawMessage) {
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

func projectCodexRootTurnStarted(p *CodexProjector) {
	base := [2]uint64{0, 0}
	if p.total != nil {
		base = *p.total
	}
	p.turnBaseline = &base
	p.errorInTurn = false
	p.lastError = nil
}

func projectCodexError(p *CodexProjector, path []string, root bool, params json.RawMessage, out []codexProjectedEvent) []codexProjectedEvent {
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
		return out
	}
	if root {
		p.errorInTurn = true
	}
	return append(out, codexProjectedEvent{Path: path, Kind: core.EventKind{Type: core.EventError, Message: msg}})
}

func projectCodexTurnCompleted(p *CodexProjector, path []string, root bool, params json.RawMessage, out []codexProjectedEvent) []codexProjectedEvent {
	var parsed struct {
		Turn *struct {
			Status string `json:"status"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"turn"`
	}
	_ = json.Unmarshal(params, &parsed)
	var statusStr, turnErrMsg string
	if parsed.Turn != nil {
		statusStr = parsed.Turn.Status
		if parsed.Turn.Error != nil {
			turnErrMsg = parsed.Turn.Error.Message
		}
	}
	reason := codexStopReason(statusStr)
	if reason == core.StopError && !(root && p.errorInTurn) {
		msg := codexTurnErrorMessage(turnErrMsg, statusStr, root, p.lastError)
		out = append(out, codexProjectedEvent{Path: append([]string(nil), path...), Kind: core.EventKind{Type: core.EventError, Message: msg}})
	}
	u := consumeCodexTurnUsage(p, root)
	return append(out, codexProjectedEvent{Path: path, Kind: core.EventKind{Type: core.EventTurnFinished, Reason: reason, Usage: u}})
}

func codexStopReason(statusStr string) core.StopReason {
	switch statusStr {
	case "completed":
		return core.StopCompleted
	case "interrupted":
		return core.StopAborted
	default:
		return core.StopError
	}
}

func codexTurnErrorMessage(turnErrMsg, statusStr string, root bool, lastError *string) string {
	if turnErrMsg != "" {
		return turnErrMsg
	}
	if root && lastError != nil {
		return *lastError
	}
	if statusStr == "" {
		statusStr = "failed"
	}
	return "codex turn " + statusStr
}

func consumeCodexTurnUsage(p *CodexProjector, root bool) core.Usage {
	var u core.Usage
	if !root || p.total == nil || p.turnBaseline == nil {
		return u
	}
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
	return u
}

// ServerRequest classifies a server-initiated JSON-RPC request from Codex.
func (p *CodexProjector) ServerRequest(method string, params json.RawMessage) CodexServerRequest {
	agentPath := p.Path(params)
	reason, _ := core.StrOf(params, "reason")
	switch method {
	case "item/commandExecution/requestApproval", "execCommandApproval":
		return codexCommandApprovalRequest(agentPath, reason, params)
	case "item/fileChange/requestApproval", "applyPatchApproval":
		return codexFileChangeApprovalRequest(p, agentPath, reason, params)
	case "item/permissions/requestApproval":
		return codexPermissionsApprovalRequest(agentPath, reason, params)
	case "item/tool/requestUserInput":
		return codexUserInputRequest(agentPath, params)
	default:
		return CodexServerRequest{Kind: CodexReqUnsupported}
	}
}

func hasNonNullRaw(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func codexCommandApprovalRequest(agentPath []string, reason string, params json.RawMessage) CodexServerRequest {
	var parsed struct {
		Command json.RawMessage `json:"command"`
		Cwd     json.RawMessage `json:"cwd"`
		Reason  json.RawMessage `json:"reason"`
	}
	_ = json.Unmarshal(params, &parsed)
	cmdStr := decodeCodexCommandText(parsed.Command)
	inObj := map[string]json.RawMessage{"command": mustMarshalRaw(cmdStr)}
	if hasNonNullRaw(parsed.Cwd) {
		inObj["cwd"] = parsed.Cwd
	}
	if hasNonNullRaw(parsed.Reason) {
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
}

func decodeCodexCommandText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []string
	if json.Unmarshal(raw, &parts) == nil {
		return strings.Join(parts, " ")
	}
	return ""
}

func codexFileChangeApprovalRequest(p *CodexProjector, agentPath []string, reason string, params json.RawMessage) CodexServerRequest {
	var parsed struct {
		ItemID      string          `json:"itemId"`
		FileChanges json.RawMessage `json:"fileChanges"`
		Reason      json.RawMessage `json:"reason"`
		GrantRoot   json.RawMessage `json:"grantRoot"`
	}
	_ = json.Unmarshal(params, &parsed)
	changes := resolveCodexApprovalChanges(p, params, parsed.ItemID, parsed.FileChanges)
	paths := extractCodexChangedPaths(changes)
	inObj := map[string]json.RawMessage{"changes": changes}
	if hasNonNullRaw(parsed.Reason) {
		inObj["reason"] = parsed.Reason
	}
	if hasNonNullRaw(parsed.GrantRoot) {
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
}

func resolveCodexApprovalChanges(p *CodexProjector, params json.RawMessage, itemID string, fallback json.RawMessage) json.RawMessage {
	if itemID != "" {
		if item, ok := p.items[codexItemKey{p.threadOf(params), itemID}]; ok {
			var m map[string]json.RawMessage
			if json.Unmarshal(item, &m) == nil && len(m["changes"]) > 0 {
				return m["changes"]
			}
		}
	}
	if len(fallback) > 0 {
		return fallback
	}
	return json.RawMessage("null")
}

func extractCodexChangedPaths(changes json.RawMessage) []string {
	trimmed := bytes.TrimSpace(changes)
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '[' {
		var list []struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(trimmed, &list) != nil {
			return nil
		}
		var paths []string
		for _, c := range list {
			if c.Path != "" {
				paths = append(paths, c.Path)
			}
		}
		return paths
	}
	if trimmed[0] == '{' {
		var m map[string]json.RawMessage
		if json.Unmarshal(trimmed, &m) != nil {
			return nil
		}
		paths := make([]string, 0, len(m))
		for k := range m {
			paths = append(paths, k)
		}
		slices.Sort(paths)
		return paths
	}
	return nil
}

func codexPermissionsApprovalRequest(agentPath []string, reason string, params json.RawMessage) CodexServerRequest {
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
}

type codexUserQuestionWire struct {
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
}

func codexUserInputRequest(agentPath []string, params json.RawMessage) CodexServerRequest {
	var parsed struct {
		Questions []codexUserQuestionWire `json:"questions"`
	}
	_ = json.Unmarshal(params, &parsed)
	var qs []string
	var items []core.UserQuestionItem
	for qi, q := range parsed.Questions {
		if strings.TrimSpace(q.Question) == "" {
			continue
		}
		qs = append(qs, q.Question)
		items = append(items, buildCodexQuestionItem(qi, q))
	}
	return CodexServerRequest{
		Kind:      CodexReqQuestion,
		AgentPath: agentPath,
		Text:      strings.Join(qs, "\n"),
		Questions: items,
	}
}

func buildCodexQuestionItem(qi int, q codexUserQuestionWire) core.UserQuestionItem {
	qid := strings.TrimSpace(q.ID)
	if qid == "" {
		qid = fmt.Sprintf("q%d", qi)
	}
	var hdr *string
	if h := strings.TrimSpace(q.Header); h != "" {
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
	return core.UserQuestionItem{
		ID:          qid,
		Question:    q.Question,
		Header:      hdr,
		Options:     opts,
		MultiSelect: q.MultiSelect,
		AllowOther:  q.IsOther || len(opts) == 0,
		Secret:      q.IsSecret,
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

type codexSubagentCall struct {
	ID                string                     `json:"id"`
	Tool              string                     `json:"tool"`
	Status            string                     `json:"status"`
	SenderThreadID    string                     `json:"senderThreadId"`
	ReceiverThreadIDs []string                   `json:"receiverThreadIds"`
	Prompt            *string                    `json:"prompt"`
	AgentsStates      map[string]json.RawMessage `json:"agentsStates"`
}

type codexSubagentSnapshotWire struct {
	Status  core.SubagentStatus `json:"status"`
	Message *string             `json:"message"`
}

type codexSubagentThread struct {
	parent       string
	hasParent    bool
	task         *string
	agentName    *string
	turn         string
	hasTurn      bool
	retired      map[string]struct{}
	ended        bool
	lastDirect   uint64
	lastSnapshot uint64
	hasState     bool
	stateStatus  core.SubagentStatus
	stateMessage *string
}

type codexSeenCall struct {
	prompt     *string
	startedSeq uint64
	hasStarted bool
	ended      bool
}

type codexCallKey struct {
	sender string
	id     string
}

type codexSubagents struct {
	threads  map[string]*codexSubagentThread
	calls    map[codexCallKey]*codexSeenCall
	sequence uint64
}

func newCodexSubagents() *codexSubagents {
	return &codexSubagents{
		threads: make(map[string]*codexSubagentThread),
		calls:   make(map[codexCallKey]*codexSeenCall),
	}
}

func codexTurnStatus(status string) (core.SubagentStatus, bool) {
	switch status {
	case "inProgress":
		return core.SubagentRunning, true
	case "completed":
		return core.SubagentCompleted, true
	case "failed":
		return core.SubagentErrored, true
	case "interrupted":
		return core.SubagentInterrupted, true
	default:
		return "", false
	}
}

// CodexReadSubagentSnapshot parses a Codex `thread/read` RPC response into SubagentSnapshot.
func CodexReadSubagentSnapshot(reply json.RawMessage, id string, turnID *string) (core.SubagentSnapshot, error) {
	var parsed struct {
		Thread struct {
			ID             string  `json:"id"`
			ParentThreadID *string `json:"parentThreadId"`
			AgentNickname  *string `json:"agentNickname"`
			Source         *struct {
				SubAgent *struct {
					ThreadSpawn *struct {
						ParentThreadID *string `json:"parent_thread_id"`
						AgentPath      *string `json:"agent_path"`
					} `json:"thread_spawn"`
				} `json:"subAgent"`
			} `json:"source"`
			Turns []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
				Items []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"items"`
			} `json:"turns"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(reply, &parsed); err != nil || parsed.Thread.ID != id {
		return core.SubagentSnapshot{}, core.ProtocolError("thread/read did not return the requested thread")
	}
	t := &parsed.Thread
	parentID := t.ParentThreadID
	var agentName *string
	if t.Source != nil && t.Source.SubAgent != nil && t.Source.SubAgent.ThreadSpawn != nil {
		sp := t.Source.SubAgent.ThreadSpawn
		if parentID == nil {
			parentID = sp.ParentThreadID
		}
		agentName = sp.AgentPath
	}
	if agentName == nil {
		agentName = t.AgentNickname
	}
	var status *core.SubagentStatus
	var message *string
	if turnID != nil {
		for i := range t.Turns {
			turn := &t.Turns[i]
			if turn.ID != *turnID {
				continue
			}
			if st, ok := codexTurnStatus(turn.Status); ok {
				status = &st
			}
			if turn.Error != nil && turn.Error.Message != "" {
				m := turn.Error.Message
				message = &m
			} else {
				for _, v := range slices.Backward(turn.Items) {
					if v.Type == "agentMessage" && v.Text != "" {
						m := v.Text
						message = &m
						break
					}
				}
			}
			break
		}
	}
	return core.SubagentSnapshot{
		ParentThreadID: parentID,
		AgentName:      agentName,
		Status:         status,
		Message:        message,
	}, nil
}

type codexProjectedEvent struct {
	Path []string
	Kind core.EventKind
}

func (s *codexSubagents) threadEntry(id string) *codexSubagentThread {
	t, ok := s.threads[id]
	if !ok {
		t = &codexSubagentThread{retired: make(map[string]struct{})}
		s.threads[id] = t
	}
	return t
}

func (s *codexSubagents) path(root, thread string) []string {
	var path []string
	child := thread
	for child != root && child != "" {
		path = append(path, child)
		t, ok := s.threads[child]
		if !ok || !t.hasParent {
			break
		}
		child = t.parent
	}
	slices.Reverse(path)
	return path
}

func (s *codexSubagents) spawn(root, parent, id string, task, agentName *string, out *[]codexProjectedEvent) {
	if id == "" || parent == "" || id == root {
		return
	}
	if slices.Contains(s.path(root, parent), id) {
		return
	}
	t := s.threadEntry(id)
	if t.hasParent && t.parent != parent {
		return
	}
	if t.hasParent && (t.task != nil || task == nil) && (t.agentName != nil || agentName == nil) {
		return
	}
	t.parent = parent
	t.hasParent = true
	if t.task == nil && task != nil {
		v := *task
		t.task = &v
	}
	if t.agentName == nil && agentName != nil {
		v := *agentName
		t.agentName = &v
	}
	*out = append(*out, codexProjectedEvent{
		Path: s.path(root, id),
		Kind: core.EventKind{
			Type:           core.EventSubagentSpawned,
			ParentThreadID: parent,
			ThreadID:       id,
			Task:           copyStringPtr(t.task),
			AgentName:      copyStringPtr(t.agentName),
		},
	})
}

// observe returns (events, keep). When keep is false, the notification belongs to a stale/retired turn and must be dropped.
func (s *codexSubagents) observe(root, thread, method string, params json.RawMessage) ([]codexProjectedEvent, bool) {
	s.sequence++
	var out []codexProjectedEvent

	var envelope struct {
		TurnID         string `json:"turnId"`
		ParentThreadID string `json:"parentThreadId"`
		Turn           *struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		} `json:"turn"`
		Plan   json.RawMessage `json:"plan"`
		Thread *struct {
			ParentThreadID string `json:"parentThreadId"`
			Source         *struct {
				SubAgent *struct {
					ThreadSpawn *struct {
						ParentThreadID string `json:"parent_thread_id"`
					} `json:"thread_spawn"`
				} `json:"subAgent"`
				SubagentLower *struct {
					ParentThreadID string `json:"parentThreadId"`
				} `json:"subagent"`
			} `json:"source"`
		} `json:"thread"`
		Item json.RawMessage `json:"item"`
	}
	_ = json.Unmarshal(params, &envelope)

	turnID := envelope.TurnID
	if envelope.Turn != nil && envelope.Turn.ID != "" {
		turnID = envelope.Turn.ID
	}
	if turnID != "" {
		t := s.threadEntry(thread)
		if _, retired := t.retired[turnID]; retired {
			return nil, false
		}
		switch {
		case t.hasTurn && method == "turn/started" && t.turn != turnID:
			t.retired[t.turn] = struct{}{}
			t.turn = turnID
			t.ended = false
		case t.hasTurn && method == "turn/started":
			return nil, false
		case t.hasTurn && t.turn != turnID:
			return nil, false
		case t.hasTurn && method == "turn/completed" && t.ended:
			return nil, false
		case !t.hasTurn && (method == "turn/started" || method == "turn/completed"):
			t.turn = turnID
			t.hasTurn = true
		}
		if method == "turn/completed" {
			t.ended = true
		}
		if thread != root {
			var status core.SubagentStatus
			var hasStatus bool
			switch method {
			case "turn/started":
				status, hasStatus = core.SubagentRunning, true
			case "turn/completed":
				if envelope.Turn != nil {
					status, hasStatus = codexTurnStatus(envelope.Turn.Status)
				}
			}
			if method == "turn/plan/updated" && !t.ended && len(envelope.Plan) > 0 {
				var steps []core.SubagentPlanStep
				if json.Unmarshal(envelope.Plan, &steps) == nil {
					out = append(out, codexProjectedEvent{
						Path: s.path(root, thread),
						Kind: core.EventKind{
							Type:     core.EventSubagentPlanUpdated,
							ThreadID: thread,
							TurnID:   turnID,
							Steps:    steps,
						},
					})
				}
			} else if hasStatus {
				var msg *string
				if envelope.Turn != nil && envelope.Turn.Error != nil && envelope.Turn.Error.Message != "" {
					m := envelope.Turn.Error.Message
					msg = &m
				}
				t.lastDirect = s.sequence
				t.hasState = true
				t.stateStatus = status
				t.stateMessage = copyStringPtr(msg)
				tid := turnID
				out = append(out, codexProjectedEvent{
					Path: s.path(root, thread),
					Kind: core.EventKind{
						Type:       core.EventSubagentStatusChanged,
						ThreadID:   thread,
						TurnIDOpt:  &tid,
						Status:     status,
						MessageOpt: msg,
					},
				})
			}
		}
	}

	if method == "thread/started" {
		parent := envelope.ParentThreadID
		if parent == "" && envelope.Thread != nil {
			parent = envelope.Thread.ParentThreadID
			if parent == "" && envelope.Thread.Source != nil {
				if envelope.Thread.Source.SubAgent != nil && envelope.Thread.Source.SubAgent.ThreadSpawn != nil {
					parent = envelope.Thread.Source.SubAgent.ThreadSpawn.ParentThreadID
				}
				if parent == "" && envelope.Thread.Source.SubagentLower != nil {
					parent = envelope.Thread.Source.SubagentLower.ParentThreadID
				}
			}
		}
		if parent != "" {
			s.spawn(root, parent, thread, nil, nil, &out)
		}
	}

	if (method == "item/started" || method == "item/completed") && len(envelope.Item) > 0 {
		itemType, _ := core.StrOf(envelope.Item, "type")
		if itemType == "subAgentActivity" {
			kindStr, _ := core.StrOf(envelope.Item, "kind")
			childID, _ := core.StrOf(envelope.Item, "agentThreadId")
			if kindStr == "started" && childID != "" {
				var agentPath *string
				if ap, ok := core.StrOf(envelope.Item, "agentPath"); ok && ap != "" {
					agentPath = &ap
				}
				s.spawn(root, thread, childID, nil, agentPath, &out)
			}
		}
		if itemType == "collabAgentToolCall" {
			var call codexSubagentCall
			if json.Unmarshal(envelope.Item, &call) == nil && call.ID != "" && call.Tool != "" {
				s.collaboration(root, thread, &call, method == "item/completed", &out)
			}
		}
	}
	return out, true
}

func isValidSubagentStatus(st core.SubagentStatus) bool {
	switch st {
	case core.SubagentPendingInit, core.SubagentRunning, core.SubagentInterrupted, core.SubagentCompleted, core.SubagentErrored, core.SubagentShutdown, core.SubagentNotFound:
		return true
	default:
		return false
	}
}

func (s *codexSubagents) collaboration(root, thread string, call *codexSubagentCall, completed bool, out *[]codexProjectedEvent) {
	sender := call.SenderThreadID
	if sender == "" {
		sender = thread
	}
	ck := codexCallKey{sender: sender, id: call.ID}
	seen, ok := s.calls[ck]
	if !ok {
		seen = &codexSeenCall{}
		s.calls[ck] = seen
	}
	if seen.ended || (!completed && seen.hasStarted) {
		return
	}
	if completed {
		seen.ended = true
	} else {
		seen.startedSeq = s.sequence
		seen.hasStarted = true
	}
	bound := seen.startedSeq
	var prompt *string
	if completed {
		if call.Prompt != nil {
			prompt = copyStringPtr(call.Prompt)
		} else {
			prompt = seen.prompt
			seen.prompt = nil
		}
	} else {
		seen.prompt = copyStringPtr(call.Prompt)
		prompt = copyStringPtr(call.Prompt)
	}

	if call.Tool == "spawnAgent" && call.Status != "failed" && call.Status != "interrupted" {
		for _, child := range call.ReceiverThreadIDs {
			s.spawn(root, sender, child, prompt, nil, out)
		}
	}
	if call.Tool == "wait" {
		targets := append([]string{}, call.ReceiverThreadIDs...)
		*out = append(*out, codexProjectedEvent{
			Path: s.path(root, sender),
			Kind: core.EventKind{
				Type:     core.EventSubagentWait,
				ThreadID: sender,
				CallID:   call.ID,
				Targets:  targets,
				Waiting:  !completed,
			},
		})
	}
	ids := make([]string, 0, len(call.AgentsStates))
	for id := range call.AgentsStates {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		if id == root || id == "" {
			continue
		}
		var snap codexSubagentSnapshotWire
		if json.Unmarshal(call.AgentsStates[id], &snap) != nil || !isValidSubagentStatus(snap.Status) {
			continue
		}
		t := s.threadEntry(id)
		if t.lastDirect > bound || t.lastSnapshot > bound {
			continue
		}
		wasTerminal := t.hasState && t.stateStatus != core.SubagentRunning && t.stateStatus != core.SubagentPendingInit
		restarting := call.Tool == "resumeAgent" || call.Tool == "followupTask" || call.Tool == "sendInput"
		if t.ended && !restarting &&
			(snap.Status == core.SubagentErrored || snap.Status == core.SubagentCompleted || snap.Status == core.SubagentInterrupted) &&
			t.hasState && t.stateStatus != snap.Status {
			continue
		}
		if wasTerminal && (snap.Status == core.SubagentRunning || snap.Status == core.SubagentPendingInit) && !restarting {
			continue
		}
		t.lastSnapshot = bound
		if t.hasState && t.stateStatus == snap.Status && (snap.Message == nil || equalStrPtr(t.stateMessage, snap.Message)) {
			continue
		}
		t.hasState = true
		t.stateStatus = snap.Status
		t.stateMessage = copyStringPtr(snap.Message)
		*out = append(*out, codexProjectedEvent{
			Path: s.path(root, id),
			Kind: core.EventKind{
				Type:       core.EventSubagentStatusChanged,
				ThreadID:   id,
				TurnIDOpt:  nil,
				Status:     snap.Status,
				MessageOpt: copyStringPtr(snap.Message),
			},
		})
	}
}

func copyStringPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := *s
	return &v
}

func equalStrPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

package oar

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

type claudeControlResult struct {
	OK    bool
	Value json.RawMessage
	Err   string
}

// ClaudeOutKind classifies a decoded Claude stream-json output.
type claudeOutKind uint8

const (
	claudeOutEvent claudeOutKind = iota + 1
	claudeOutRootActivity
	claudeOutControlResponse
	claudeOutPermission
	claudeOutAsk
	claudeOutPlan
	claudeOutPermissionCancelled
)

// ClaudeAnsweredInput validates answer against prompt and injects the "answers" object into an AskUserQuestion input JSON.
func claudeAnsweredInput(input json.RawMessage, prompt core.UserQuestionPrompt, answer core.UserQuestionAnswer) (json.RawMessage, error) {
	obj := map[string]json.RawMessage{}
	if len(input) > 0 {
		_ = json.Unmarshal(input, &obj)
	}
	ansMap := make(map[string]string, len(prompt.Questions))
	for _, q := range prompt.Questions {
		itemAns, ok := prompt.LookupItemAnswer(q)(answer)
		if !ok {
			ansMap[q.Question] = ""
			continue
		}
		formatted, err := core.FormatQuestionItemText(q, itemAns)
		if err != nil {
			return nil, err
		}
		ansMap[q.Question] = formatted
	}
	ansBytes, _ := json.Marshal(ansMap)
	obj["answers"] = ansBytes
	out, _ := json.Marshal(obj)
	return out, nil
}

// ClaudeOut is one projected item emitted by ClaudeProjector.Feed.
type claudeOut struct {
	Kind          claudeOutKind
	AgentPath     []string
	Event         core.EventKind
	RequestID     string
	ControlResult claudeControlResult
	Tool          string
	Input         json.RawMessage
	Summary       string
	Suggestions   json.RawMessage
	Questions     []core.UserQuestionItem
	Plan          string
}

type claudeToolInfo struct {
	name      string
	input     json.RawMessage
	agentPath []string
}

// ClaudeProjector folds Claude stream-json stdout lines into OAR events.
type claudeProjector struct {
	streamedMessages map[string]struct{}
	streamTools      map[string]string
	startedTools      map[string]struct{}
	tools             map[string]claudeToolInfo
	lastTotalCost     float64
	activeCommandUUID string
	AbortRequested    bool
}

func newClaudeProjector() *claudeProjector {
	return &claudeProjector{
		streamedMessages: make(map[string]struct{}),
		streamTools:      make(map[string]string),
		startedTools:     make(map[string]struct{}),
		tools:            make(map[string]claudeToolInfo),
	}
}

func (p *claudeProjector) agentPath(parentToolUseID *string) []string {
	if parentToolUseID == nil || *parentToolUseID == "" {
		return nil
	}
	parent := *parentToolUseID
	var path []string
	if info, ok := p.tools[parent]; ok {
		path = append(path, info.agentPath...)
	}
	path = append(path, parent)
	return path
}

func claudeAskQuestions(input json.RawMessage) []core.UserQuestionItem {
	var parsed struct {
		Questions []struct {
			Question    string `json:"question"`
			Header      string `json:"header"`
			MultiSelect bool   `json:"multiSelect"`
			Options     []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
			} `json:"options"`
		} `json:"questions"`
	}
	if json.Unmarshal(input, &parsed) != nil {
		return nil
	}
	var out []core.UserQuestionItem
	for qi, q := range parsed.Questions {
		if strings.TrimSpace(q.Question) == "" {
			continue
		}
		opts := make([]core.UserQuestionOption, 0, len(q.Options))
		for i, o := range q.Options {
			var desc *string
			if o.Description != "" {
				d := o.Description
				desc = &d
			}
			opts = append(opts, core.UserQuestionOption{
				ID:          fmt.Sprintf("o%d", i),
				Label:       o.Label,
				Description: desc,
			})
		}
		var hdr *string
		if strings.TrimSpace(q.Header) != "" {
			h := q.Header
			hdr = &h
		}
		out = append(out, core.UserQuestionItem{
			ID:          fmt.Sprintf("q%d", qi),
			Question:    q.Question,
			Header:      hdr,
			MultiSelect: q.MultiSelect,
			AllowOther:  true,
			Options:     opts,
		})
	}
	return out
}

func claudePermissionSummary(displayName, toolName, description string, input json.RawMessage) string {
	tool := displayName
	if tool == "" {
		tool = toolName
	}
	if tool == "" {
		tool = "tool"
	}
	var detailFields struct {
		Command  string `json:"command"`
		FilePath string `json:"file_path"`
		URL      string `json:"url"`
	}
	_ = json.Unmarshal(input, &detailFields)
	detail := detailFields.Command
	if detail == "" {
		detail = description
	}
	if detail == "" {
		detail = detailFields.FilePath
	}
	if detail == "" {
		detail = detailFields.URL
	}
	if detail == "" {
		return tool
	}
	return fmt.Sprintf("%s: %s", tool, detail)
}

func claudeToolResultParts(raw json.RawMessage) (string, []core.ImageData) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", nil
	}
	if trimmed[0] == '"' {
		var s string
		if json.Unmarshal(trimmed, &s) == nil {
			return s, nil
		}
	}
	if trimmed[0] != '[' {
		return string(trimmed), nil
	}
	var blocks []json.RawMessage
	if json.Unmarshal(trimmed, &blocks) != nil {
		return string(trimmed), nil
	}
	var parts []string
	var images []core.ImageData
	for _, blk := range blocks {
		part, img := parseClaudeToolResultBlock(blk)
		parts = append(parts, part)
		if img != nil {
			images = append(images, *img)
		}
	}
	return strings.Join(parts, "\n"), images
}

func parseClaudeToolResultBlock(blk json.RawMessage) (string, *core.ImageData) {
	var typed struct {
		Type   string `json:"type"`
		Text   string `json:"text"`
		Source *struct {
			Type      string `json:"type"`
			MediaType string `json:"media_type"`
			Data      string `json:"data"`
		} `json:"source"`
	}
	if json.Unmarshal(blk, &typed) != nil || typed.Type == "" {
		return string(blk), nil
	}
	if typed.Type == "text" {
		return typed.Text, nil
	}
	var img *core.ImageData
	if typed.Type == "image" && typed.Source != nil &&
		typed.Source.Type == "base64" && typed.Source.MediaType != "" && typed.Source.Data != "" {
		img = &core.ImageData{MediaType: typed.Source.MediaType, Data: typed.Source.Data}
	}
	return fmt.Sprintf("[%s]", typed.Type), img
}

// Feed projects one Claude stream-json frame into ClaudeOut items.
func (p *claudeProjector) Feed(raw json.RawMessage) []claudeOut {
	var head struct {
		Type            string  `json:"type"`
		ParentToolUseID *string `json:"parent_tool_use_id"`
	}
	if json.Unmarshal(raw, &head) != nil {
		return nil
	}
	switch head.Type {
	case "stream_event":
		return p.feedStreamEvent(raw)
	case "assistant":
		return p.feedAssistant(raw)
	case "user":
		return p.feedUser(raw)
	case "result":
		return p.feedResult(raw)
	case "control_response":
		return p.feedControlResponse(raw)
	case "control_request":
		return p.feedControlRequest(raw)
	case "control_cancel_request":
		var msg struct {
			RequestID string `json:"request_id"`
		}
		if json.Unmarshal(raw, &msg) == nil {
			return []claudeOut{{Kind: claudeOutPermissionCancelled, RequestID: msg.RequestID}}
		}
	case "command_lifecycle":
		return p.feedCommandLifecycle(raw)
	case "system":
		return p.feedSystem(raw)
	}
	return nil
}

func (p *claudeProjector) feedCommandLifecycle(raw json.RawMessage) []claudeOut {
	var msg struct {
		CommandUUID string `json:"command_uuid"`
		State       string `json:"state"`
	}
	if json.Unmarshal(raw, &msg) != nil || p.activeCommandUUID == "" || msg.CommandUUID != p.activeCommandUUID {
		return nil
	}
	if msg.State != "completed" && msg.State != "cancelled" && msg.State != "failed" {
		return nil
	}
	p.activeCommandUUID = ""
	aborted := p.AbortRequested
	p.AbortRequested = false
	if aborted {
		return []claudeOut{{Kind: claudeOutEvent, Event: core.EventKind{Type: core.EventTurnFinished, Reason: core.StopAborted}}}
	}
	return []claudeOut{
		{Kind: claudeOutEvent, Event: core.EventKind{Type: core.EventError, Message: fmt.Sprintf("claude ended command without a result (state=%s)", msg.State)}},
		{Kind: claudeOutEvent, Event: core.EventKind{Type: core.EventTurnFinished, Reason: core.StopError}},
	}
}

func (p *claudeProjector) feedStreamEvent(raw json.RawMessage) []claudeOut {
	var msg struct {
		ParentToolUseID *string `json:"parent_tool_use_id"`
		Event           *struct {
			Type    string `json:"type"`
			Index   *int   `json:"index"`
			Message *struct {
				ID string `json:"id"`
			} `json:"message"`
			ContentBlock *struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"content_block"`
			Delta *struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				PartialJSON string `json:"partial_json"`
			} `json:"delta"`
		} `json:"event"`
	}
	if json.Unmarshal(raw, &msg) != nil || msg.Event == nil {
		return nil
	}
	path := p.agentPath(msg.ParentToolUseID)
	lane := strings.Join(path, "\x00")
	switch msg.Event.Type {
	case "message_start":
		for k := range p.streamTools {
			if strings.HasPrefix(k, lane+"#") {
				delete(p.streamTools, k)
			}
		}
		if msg.Event.Message != nil && msg.Event.Message.ID != "" {
			p.streamedMessages[msg.Event.Message.ID] = struct{}{}
		}
		if len(path) == 0 {
			return []claudeOut{{Kind: claudeOutRootActivity}}
		}
	case "content_block_start":
		cb := msg.Event.ContentBlock
		if cb == nil || cb.Type != "tool_use" || cb.ID == "" || cb.Name == "" || msg.Event.Index == nil {
			return nil
		}
		p.streamTools[fmt.Sprintf("%s#%d", lane, *msg.Event.Index)] = cb.ID
		p.tools[cb.ID] = claudeToolInfo{name: cb.Name, input: json.RawMessage("null"), agentPath: append([]string(nil), path...)}
		if _, seen := p.startedTools[cb.ID]; !seen {
			p.startedTools[cb.ID] = struct{}{}
			return []claudeOut{{
				Kind:      claudeOutEvent,
				AgentPath: append([]string(nil), path...),
				Event:     core.EventKind{Type: core.EventToolCallStarted, ID: cb.ID, Name: cb.Name, Input: json.RawMessage("null")},
			}}
		}
	case "content_block_delta":
		d := msg.Event.Delta
		if d == nil {
			return nil
		}
		if d.Type == "text_delta" && d.Text != "" {
			return []claudeOut{{Kind: claudeOutEvent, AgentPath: path, Event: core.EventKind{Type: core.EventTextDelta, Text: d.Text}}}
		}
		if d.Type == "thinking_delta" && d.Thinking != "" {
			return []claudeOut{{Kind: claudeOutEvent, AgentPath: path, Event: core.EventKind{Type: core.EventThinkingDelta, Text: d.Thinking}}}
		}
		if d.Type == "input_json_delta" && msg.Event.Index != nil && d.PartialJSON != "" {
			if callID, ok := p.streamTools[fmt.Sprintf("%s#%d", lane, *msg.Event.Index)]; ok && callID != "" {
				return []claudeOut{{
					Kind:      claudeOutEvent,
					AgentPath: append([]string(nil), path...),
					Event:     core.EventKind{Type: core.EventToolCallInputDelta, ID: callID, Delta: d.PartialJSON},
				}}
			}
		}
	}
	return nil
}

func (p *claudeProjector) feedAssistant(raw json.RawMessage) []claudeOut {
	var msg struct {
		ParentToolUseID *string `json:"parent_tool_use_id"`
		Message         *struct {
			ID      string `json:"id"`
			Content []struct {
				Type     string          `json:"type"`
				Text     string          `json:"text"`
				Thinking string          `json:"thinking"`
				ID       string          `json:"id"`
				Name     string          `json:"name"`
				Input    json.RawMessage `json:"input"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return nil
	}
	var out []claudeOut
	path := p.agentPath(msg.ParentToolUseID)
	if len(path) == 0 {
		out = append(out, claudeOut{Kind: claudeOutRootActivity})
	}
	if msg.Message == nil {
		return out
	}
	_, streamed := p.streamedMessages[msg.Message.ID]
	for _, blk := range msg.Message.Content {
		switch blk.Type {
		case "text":
			if !streamed && blk.Text != "" {
				out = append(out, claudeOut{Kind: claudeOutEvent, AgentPath: append([]string(nil), path...), Event: core.EventKind{Type: core.EventTextDelta, Text: blk.Text}})
			}
		case "thinking":
			if !streamed && blk.Thinking != "" {
				out = append(out, claudeOut{Kind: claudeOutEvent, AgentPath: append([]string(nil), path...), Event: core.EventKind{Type: core.EventThinkingDelta, Text: blk.Thinking}})
			}
		case "tool_use":
			in := blk.Input
			if len(bytes.TrimSpace(in)) == 0 {
				in = json.RawMessage("null")
			}
			p.tools[blk.ID] = claudeToolInfo{name: blk.Name, input: in, agentPath: append([]string(nil), path...)}
			ev := core.EventKind{Type: core.EventToolCallStarted, ID: blk.ID, Name: blk.Name, Input: in}
			if _, alreadyStarted := p.startedTools[blk.ID]; alreadyStarted {
				ev = core.EventKind{Type: core.EventToolCallInput, ID: blk.ID, Input: in}
			}
			out = append(out, claudeOut{Kind: claudeOutEvent, AgentPath: append([]string(nil), path...), Event: ev})
		}
	}
	return out
}

func (p *claudeProjector) feedUser(raw json.RawMessage) []claudeOut {
	var msg struct {
		ParentToolUseID *string `json:"parent_tool_use_id"`
		Message         *struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
		ToolUseResult json.RawMessage `json:"tool_use_result"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return nil
	}
	path := p.agentPath(msg.ParentToolUseID)
	var blocks []struct {
		Type      string          `json:"type"`
		ToolUseID string          `json:"tool_use_id"`
		IsError   bool            `json:"is_error"`
		Content   json.RawMessage `json:"content"`
	}
	if msg.Message != nil && len(msg.Message.Content) > 0 && bytes.TrimSpace(msg.Message.Content)[0] == '[' {
		_ = json.Unmarshal(msg.Message.Content, &blocks)
	}
	var tur struct {
		Type     string `json:"type"`
		FilePath string `json:"filePath"`
	}
	if len(msg.ToolUseResult) > 0 && bytes.TrimSpace(msg.ToolUseResult)[0] == '{' {
		_ = json.Unmarshal(msg.ToolUseResult, &tur)
	}
	var out []claudeOut
	for _, blk := range blocks {
		if blk.Type != "tool_result" {
			continue
		}
		ok := !blk.IsError
		output, images := claudeToolResultParts(blk.Content)
		out = append(out, claudeOut{
			Kind:      claudeOutEvent,
			AgentPath: append([]string(nil), path...),
			Event:     core.EventKind{Type: core.EventToolCallFinished, ID: blk.ToolUseID, OK: ok, Output: output},
		})
		if len(images) > 0 {
			out = append(out, claudeOut{
				Kind:      claudeOutEvent,
				AgentPath: append([]string(nil), path...),
				Event:     core.EventKind{Type: core.EventToolImages, ID: blk.ToolUseID, Images: images},
			})
		}
		if fc, hasFC := p.claudeFileChangedEvent(blk.ToolUseID, ok, tur.Type, tur.FilePath, path); hasFC {
			out = append(out, fc)
		}
	}
	return out
}

func (p *claudeProjector) claudeFileChangedEvent(toolUseID string, ok bool, turType, turFilePath string, path []string) (claudeOut, bool) {
	toolInfo, exists := p.tools[toolUseID]
	if !exists || !ok || !slices.Contains(claudeFileTools, toolInfo.name) {
		return claudeOut{}, false
	}
	var fileIn struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	}
	_ = json.Unmarshal(toolInfo.input, &fileIn)
	file := turFilePath
	if file == "" {
		file = fileIn.FilePath
	}
	if file == "" {
		file = fileIn.NotebookPath
	}
	if file == "" {
		return claudeOut{}, false
	}
	change := core.FileModified
	if turType == "create" {
		change = core.FileCreated
	}
	return claudeOut{
		Kind:      claudeOutEvent,
		AgentPath: append([]string(nil), path...),
		Event:     core.EventKind{Type: core.EventFileChanged, Path: file, Change: change},
	}, true
}

func (p *claudeProjector) feedResult(raw json.RawMessage) []claudeOut {
	var msg struct {
		Subtype      string          `json:"subtype"`
		IsError      bool            `json:"is_error"`
		Result       json.RawMessage `json:"result"`
		Errors       json.RawMessage `json:"errors"`
		TotalCostUSD *float64        `json:"total_cost_usd"`
		Usage        *struct {
			InputTokens              *uint64 `json:"input_tokens"`
			OutputTokens             *uint64 `json:"output_tokens"`
			CacheReadInputTokens     uint64  `json:"cache_read_input_tokens"`
			CacheCreationInputTokens uint64  `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return nil
	}
	p.activeCommandUUID = ""
	aborted := p.AbortRequested
	p.AbortRequested = false
	var reason core.StopReason
	switch {
	case msg.Subtype == "success" && !msg.IsError:
		reason = core.StopCompleted
	case aborted:
		reason = core.StopAborted
	case msg.Subtype == "error_max_turns":
		reason = core.StopMaxTurns
	default:
		reason = core.StopError
	}
	var out []claudeOut
	if reason == core.StopError {
		var detail, resStr string
		if len(msg.Result) > 0 && json.Unmarshal(msg.Result, &resStr) == nil {
			detail = resStr
		} else if len(bytes.TrimSpace(msg.Errors)) > 0 && !bytes.Equal(bytes.TrimSpace(msg.Errors), []byte("null")) {
			detail = string(msg.Errors)
		} else {
			detail = msg.Subtype
		}
		out = append(out, claudeOut{Kind: claudeOutEvent, Event: core.EventKind{Type: core.EventError, Message: detail}})
	}
	var u core.Usage
	if msg.Usage != nil {
		if msg.Usage.InputTokens != nil {
			tot := *msg.Usage.InputTokens + msg.Usage.CacheReadInputTokens + msg.Usage.CacheCreationInputTokens
			u.InputTokens = &tot
		}
		u.OutputTokens = msg.Usage.OutputTokens
	}
	if msg.TotalCostUSD != nil {
		turn := max(*msg.TotalCostUSD-p.lastTotalCost, 0)
		p.lastTotalCost = *msg.TotalCostUSD
		u.CostUSD = &turn
	}
	return append(out, claudeOut{Kind: claudeOutEvent, Event: core.EventKind{Type: core.EventTurnFinished, Reason: reason, Usage: u}})
}

func (p *claudeProjector) feedControlResponse(raw json.RawMessage) []claudeOut {
	var msg struct {
		Response *struct {
			RequestID string          `json:"request_id"`
			Subtype   string          `json:"subtype"`
			Response  json.RawMessage `json:"response"`
			Error     string          `json:"error"`
		} `json:"response"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return nil
	}
	if msg.Response == nil {
		return []claudeOut{{Kind: claudeOutControlResponse, ControlResult: claudeControlResult{Err: "control request failed"}}}
	}
	if msg.Response.Subtype == "success" {
		val := msg.Response.Response
		if len(val) == 0 {
			val = json.RawMessage("null")
		}
		return []claudeOut{{Kind: claudeOutControlResponse, RequestID: msg.Response.RequestID, ControlResult: claudeControlResult{OK: true, Value: val}}}
	}
	errMsg := msg.Response.Error
	if errMsg == "" {
		errMsg = "control request failed"
	}
	return []claudeOut{{Kind: claudeOutControlResponse, RequestID: msg.Response.RequestID, ControlResult: claudeControlResult{Err: errMsg}}}
}

func (p *claudeProjector) feedControlRequest(raw json.RawMessage) []claudeOut {
	var msg struct {
		RequestID string `json:"request_id"`
		Request   *struct {
			Subtype               string          `json:"subtype"`
			ToolName              string          `json:"tool_name"`
			DisplayName           string          `json:"display_name"`
			Description           string          `json:"description"`
			ToolUseID             string          `json:"tool_use_id"`
			Input                 json.RawMessage `json:"input"`
			PermissionSuggestions json.RawMessage `json:"permission_suggestions"`
		} `json:"request"`
	}
	if json.Unmarshal(raw, &msg) != nil || msg.Request == nil || msg.Request.Subtype != "can_use_tool" {
		return nil
	}
	req := msg.Request
	var path []string
	if req.ToolUseID != "" {
		if info, ok := p.tools[req.ToolUseID]; ok {
			path = append([]string(nil), info.agentPath...)
		}
	}
	in := req.Input
	if len(bytes.TrimSpace(in)) == 0 {
		in = json.RawMessage("null")
	}
	switch req.ToolName {
	case "AskUserQuestion":
		return []claudeOut{{Kind: claudeOutAsk, RequestID: msg.RequestID, AgentPath: path, Input: in, Questions: claudeAskQuestions(in)}}
	case claudeExitPlan:
		var planIn struct {
			Plan string `json:"plan"`
		}
		_ = json.Unmarshal(in, &planIn)
		return []claudeOut{{Kind: claudeOutPlan, RequestID: msg.RequestID, AgentPath: path, Input: in, Plan: planIn.Plan}}
	default:
		summary := claudePermissionSummary(req.DisplayName, req.ToolName, req.Description, in)
		return []claudeOut{{
			Kind: claudeOutPermission, RequestID: msg.RequestID, AgentPath: path,
			Tool: req.ToolName, Input: in, Summary: summary, Suggestions: req.PermissionSuggestions,
		}}
	}
}

func (p *claudeProjector) feedSystem(raw json.RawMessage) []claudeOut {
	var msg struct {
		Subtype         string `json:"subtype"`
		PermissionMode  string `json:"permissionMode"`
		CompactMetadata *struct {
			Trigger    string  `json:"trigger"`
			PreTokens  *uint64 `json:"pre_tokens"`
			PostTokens *uint64 `json:"post_tokens"`
		} `json:"compact_metadata"`
		HookName string `json:"hook_name"`
		Outcome  string `json:"outcome"`
		ExitCode *int64 `json:"exit_code"`
		Stdout   string `json:"stdout"`
		Stderr   string `json:"stderr"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return nil
	}
	switch msg.Subtype {
	case "hook_response":
		if msg.Outcome == "success" && (msg.ExitCode == nil || *msg.ExitCode == 0) {
			return nil
		}
		text := strings.TrimSpace(msg.Stderr)
		if text == "" {
			text = strings.TrimSpace(msg.Stdout)
		}
		blocked := msg.Outcome == "blocked" || (msg.ExitCode != nil && *msg.ExitCode == 2)
		return []claudeOut{{Kind: claudeOutEvent, Event: core.EventKind{Type: core.EventHookNotice, Hook: msg.HookName, Blocked: blocked, Message: text}}}
	case "status":
		if mode, ok := claudePermissionModeOf(msg.PermissionMode); ok {
			return []claudeOut{{Kind: claudeOutEvent, Event: core.EventKind{Type: core.EventPermissionModeChanged, Mode: mode}}}
		}
	case "compact_boundary":
		trigger := "auto"
		var pre, post *uint64
		if msg.CompactMetadata != nil {
			if msg.CompactMetadata.Trigger != "" {
				trigger = msg.CompactMetadata.Trigger
			}
			pre, post = msg.CompactMetadata.PreTokens, msg.CompactMetadata.PostTokens
		}
		return []claudeOut{{Kind: claudeOutEvent, Event: core.EventKind{Type: core.EventContextCompacted, Trigger: trigger, TokensBefore: pre, TokensAfter: post}}}
	}
	return nil
}

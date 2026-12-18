package oar

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

type ClaudeControlResult struct {
	OK    bool
	Value json.RawMessage
	Err   string
}

// ClaudeOutKind classifies a decoded Claude stream-json output.
type ClaudeOutKind uint8

const (
	ClaudeOutEvent ClaudeOutKind = iota + 1
	ClaudeOutRootActivity
	ClaudeOutControlResponse
	ClaudeOutPermission
	ClaudeOutAsk
	ClaudeOutPlan
	ClaudeOutPermissionCancelled
)

// ClaudeAnsweredInput validates answer against prompt and injects the "answers" object into an AskUserQuestion input JSON.
func ClaudeAnsweredInput(input json.RawMessage, prompt core.UserQuestionPrompt, answer core.UserQuestionAnswer) (json.RawMessage, error) {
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
type ClaudeOut struct {
	Kind          ClaudeOutKind
	AgentPath     []string
	Event         core.EventKind
	RequestID     string
	ControlResult ClaudeControlResult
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
type ClaudeProjector struct {
	streamedMessages map[string]struct{}
	streamTools      map[string]string
	startedTools     map[string]struct{}
	tools            map[string]claudeToolInfo
	lastTotalCost    float64
	AbortRequested   bool
}

func NewClaudeProjector() *ClaudeProjector {
	return &ClaudeProjector{
		streamedMessages: make(map[string]struct{}),
		streamTools:      make(map[string]string),
		startedTools:     make(map[string]struct{}),
		tools:            make(map[string]claudeToolInfo),
	}
}

func (p *ClaudeProjector) agentPath(parentToolUseID *string) []string {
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
	if trimmed[0] == '[' {
		var blocks []json.RawMessage
		if json.Unmarshal(trimmed, &blocks) == nil {
			var parts []string
			var images []core.ImageData
			for _, blk := range blocks {
				var typed struct {
					Type   string `json:"type"`
					Text   string `json:"text"`
					Source *struct {
						Type      string `json:"type"`
						MediaType string `json:"media_type"`
						Data      string `json:"data"`
					} `json:"source"`
				}
				if json.Unmarshal(blk, &typed) == nil && typed.Type != "" {
					if typed.Type == "text" {
						parts = append(parts, typed.Text)
					} else {
						if typed.Type == "image" && typed.Source != nil &&
							typed.Source.Type == "base64" && typed.Source.MediaType != "" && typed.Source.Data != "" {
							images = append(images, core.ImageData{
								MediaType: typed.Source.MediaType,
								Data:      typed.Source.Data,
							})
						}
						parts = append(parts, fmt.Sprintf("[%s]", typed.Type))
					}
				} else {
					parts = append(parts, string(blk))
				}
			}
			return strings.Join(parts, "\n"), images
		}
	}
	return string(trimmed), nil
}

// Feed projects one Claude stream-json frame into ClaudeOut items.
func (p *ClaudeProjector) Feed(raw json.RawMessage) []ClaudeOut {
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
		return p.feedControlCancel(raw)
	case "system":
		return p.feedSystem(raw)
	default:
		return nil
	}
}

type claudeStreamDelta struct {
	Type        string `json:"type"`
	Text        string `json:"text"`
	Thinking    string `json:"thinking"`
	PartialJSON string `json:"partial_json"`
}

func (p *ClaudeProjector) feedStreamEvent(raw json.RawMessage) []ClaudeOut {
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
			Delta *claudeStreamDelta `json:"delta"`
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
			return []ClaudeOut{{Kind: ClaudeOutRootActivity}}
		}
	case "content_block_start":
		cb := msg.Event.ContentBlock
		if cb == nil || cb.Type != "tool_use" || cb.ID == "" || cb.Name == "" || msg.Event.Index == nil {
			return nil
		}
		p.streamTools[fmt.Sprintf("%s#%d", lane, *msg.Event.Index)] = cb.ID
		p.tools[cb.ID] = claudeToolInfo{name: cb.Name, input: json.RawMessage("null"), agentPath: append([]string(nil), path...)}
		if _, seen := p.startedTools[cb.ID]; seen {
			return nil
		}
		p.startedTools[cb.ID] = struct{}{}
		return []ClaudeOut{{
			Kind:      ClaudeOutEvent,
			AgentPath: append([]string(nil), path...),
			Event:     core.EventKind{Type: core.EventToolCallStarted, ID: cb.ID, Name: cb.Name, Input: json.RawMessage("null")},
		}}
	case "content_block_delta":
		return p.feedStreamDelta(msg.Event.Delta, msg.Event.Index, path, lane)
	}
	return nil
}

func (p *ClaudeProjector) feedStreamDelta(delta *claudeStreamDelta, idx *int, path []string, lane string) []ClaudeOut {
	if delta == nil {
		return nil
	}
	switch delta.Type {
	case "text_delta":
		if delta.Text != "" {
			return []ClaudeOut{{
				Kind:      ClaudeOutEvent,
				AgentPath: path,
				Event:     core.EventKind{Type: core.EventTextDelta, Text: delta.Text},
			}}
		}
	case "thinking_delta":
		if delta.Thinking != "" {
			return []ClaudeOut{{
				Kind:      ClaudeOutEvent,
				AgentPath: path,
				Event:     core.EventKind{Type: core.EventThinkingDelta, Text: delta.Thinking},
			}}
		}
	case "input_json_delta":
		if idx == nil || delta.PartialJSON == "" {
			return nil
		}
		if callID, ok := p.streamTools[fmt.Sprintf("%s#%d", lane, *idx)]; ok && callID != "" {
			return []ClaudeOut{{
				Kind:      ClaudeOutEvent,
				AgentPath: append([]string(nil), path...),
				Event:     core.EventKind{Type: core.EventToolCallInputDelta, ID: callID, Delta: delta.PartialJSON},
			}}
		}
	}
	return nil
}

func (p *ClaudeProjector) feedAssistant(raw json.RawMessage) []ClaudeOut {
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
	var out []ClaudeOut
	path := p.agentPath(msg.ParentToolUseID)
	if len(path) == 0 {
		out = append(out, ClaudeOut{Kind: ClaudeOutRootActivity})
	}
	if msg.Message == nil {
		return out
	}
	_, streamed := p.streamedMessages[msg.Message.ID]
	for _, blk := range msg.Message.Content {
		switch blk.Type {
		case "text":
			if !streamed && blk.Text != "" {
				out = append(out, ClaudeOut{
					Kind:      ClaudeOutEvent,
					AgentPath: append([]string(nil), path...),
					Event:     core.EventKind{Type: core.EventTextDelta, Text: blk.Text},
				})
			}
		case "thinking":
			if !streamed && blk.Thinking != "" {
				out = append(out, ClaudeOut{
					Kind:      ClaudeOutEvent,
					AgentPath: append([]string(nil), path...),
					Event:     core.EventKind{Type: core.EventThinkingDelta, Text: blk.Thinking},
				})
			}
		case "tool_use":
			in := blk.Input
			if len(bytes.TrimSpace(in)) == 0 {
				in = json.RawMessage("null")
			}
			p.tools[blk.ID] = claudeToolInfo{
				name:      blk.Name,
				input:     in,
				agentPath: append([]string(nil), path...),
			}
			if _, alreadyStarted := p.startedTools[blk.ID]; alreadyStarted {
				out = append(out, ClaudeOut{
					Kind:      ClaudeOutEvent,
					AgentPath: append([]string(nil), path...),
					Event:     core.EventKind{Type: core.EventToolCallInput, ID: blk.ID, Input: in},
				})
			} else {
				out = append(out, ClaudeOut{
					Kind:      ClaudeOutEvent,
					AgentPath: append([]string(nil), path...),
					Event:     core.EventKind{Type: core.EventToolCallStarted, ID: blk.ID, Name: blk.Name, Input: in},
				})
			}
		}
	}
	return out
}

func (p *ClaudeProjector) feedUser(raw json.RawMessage) []ClaudeOut {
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
	var out []ClaudeOut
	for _, blk := range blocks {
		if blk.Type != "tool_result" {
			continue
		}
		ok := !blk.IsError
		output, images := claudeToolResultParts(blk.Content)
		out = append(out, ClaudeOut{
			Kind:      ClaudeOutEvent,
			AgentPath: append([]string(nil), path...),
			Event: core.EventKind{
				Type:   core.EventToolCallFinished,
				ID:     blk.ToolUseID,
				OK:     ok,
				Output: output,
			},
		})
		if len(images) > 0 {
			out = append(out, ClaudeOut{
				Kind:      ClaudeOutEvent,
				AgentPath: append([]string(nil), path...),
				Event: core.EventKind{
					Type:   core.EventToolImages,
					ID:     blk.ToolUseID,
					Images: images,
				},
			})
		}
		if fc, hasFC := p.fileChangeForToolResult(blk.ToolUseID, ok, tur.FilePath, tur.Type, path); hasFC {
			out = append(out, fc)
		}
	}
	return out
}

func (p *ClaudeProjector) fileChangeForToolResult(toolUseID string, ok bool, resultPath, resultType string, path []string) (ClaudeOut, bool) {
	toolInfo, exists := p.tools[toolUseID]
	if !exists || !ok || !slices.Contains(claudeFileTools, toolInfo.name) {
		return ClaudeOut{}, false
	}
	var fileIn struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	}
	_ = json.Unmarshal(toolInfo.input, &fileIn)
	file := resultPath
	if file == "" {
		file = fileIn.FilePath
	}
	if file == "" {
		file = fileIn.NotebookPath
	}
	if file == "" {
		return ClaudeOut{}, false
	}
	change := core.FileModified
	if resultType == "create" {
		change = core.FileCreated
	}
	return ClaudeOut{
		Kind:      ClaudeOutEvent,
		AgentPath: append([]string(nil), path...),
		Event: core.EventKind{
			Type:   core.EventFileChanged,
			Path:   file,
			Change: change,
		},
	}, true
}

func (p *ClaudeProjector) feedResult(raw json.RawMessage) []ClaudeOut {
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
	var out []ClaudeOut
	if reason == core.StopError {
		out = append(out, ClaudeOut{
			Kind:  ClaudeOutEvent,
			Event: core.EventKind{Type: core.EventError, Message: claudeResultErrorDetail(msg.Result, msg.Errors, msg.Subtype)},
		})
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
		turn := max(0, *msg.TotalCostUSD-p.lastTotalCost)
		p.lastTotalCost = *msg.TotalCostUSD
		u.CostUSD = &turn
	}
	out = append(out, ClaudeOut{
		Kind:  ClaudeOutEvent,
		Event: core.EventKind{Type: core.EventTurnFinished, Reason: reason, Usage: u},
	})
	return out
}

func claudeResultErrorDetail(result, errs json.RawMessage, subtype string) string {
	var resStr string
	if len(result) > 0 && json.Unmarshal(result, &resStr) == nil {
		return resStr
	}
	if trimmed := bytes.TrimSpace(errs); len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
		return string(errs)
	}
	return subtype
}

func (p *ClaudeProjector) feedControlResponse(raw json.RawMessage) []ClaudeOut {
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
		return []ClaudeOut{{
			Kind:          ClaudeOutControlResponse,
			ControlResult: ClaudeControlResult{Err: "control request failed"},
		}}
	}
	if msg.Response.Subtype == "success" {
		val := msg.Response.Response
		if len(val) == 0 {
			val = json.RawMessage("null")
		}
		return []ClaudeOut{{
			Kind:          ClaudeOutControlResponse,
			RequestID:     msg.Response.RequestID,
			ControlResult: ClaudeControlResult{OK: true, Value: val},
		}}
	}
	errMsg := msg.Response.Error
	if errMsg == "" {
		errMsg = "control request failed"
	}
	return []ClaudeOut{{
		Kind:          ClaudeOutControlResponse,
		RequestID:     msg.Response.RequestID,
		ControlResult: ClaudeControlResult{Err: errMsg},
	}}
}

func (p *ClaudeProjector) feedControlRequest(raw json.RawMessage) []ClaudeOut {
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
		return []ClaudeOut{{
			Kind:      ClaudeOutAsk,
			RequestID: msg.RequestID,
			AgentPath: path,
			Input:     in,
			Questions: claudeAskQuestions(in),
		}}
	case claudeExitPlan:
		var planIn struct {
			Plan string `json:"plan"`
		}
		_ = json.Unmarshal(in, &planIn)
		return []ClaudeOut{{
			Kind:      ClaudeOutPlan,
			RequestID: msg.RequestID,
			AgentPath: path,
			Input:     in,
			Plan:      planIn.Plan,
		}}
	default:
		summary := claudePermissionSummary(req.DisplayName, req.ToolName, req.Description, in)
		return []ClaudeOut{{
			Kind:        ClaudeOutPermission,
			RequestID:   msg.RequestID,
			AgentPath:   path,
			Tool:        req.ToolName,
			Input:       in,
			Summary:     summary,
			Suggestions: req.PermissionSuggestions,
		}}
	}
}

func (p *ClaudeProjector) feedControlCancel(raw json.RawMessage) []ClaudeOut {
	var msg struct {
		RequestID string `json:"request_id"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return nil
	}
	return []ClaudeOut{{
		Kind:      ClaudeOutPermissionCancelled,
		RequestID: msg.RequestID,
	}}
}

func (p *ClaudeProjector) feedSystem(raw json.RawMessage) []ClaudeOut {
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
		return []ClaudeOut{{
			Kind: ClaudeOutEvent,
			Event: core.EventKind{
				Type:    core.EventHookNotice,
				Hook:    msg.HookName,
				Blocked: blocked,
				Message: text,
			},
		}}
	case "status":
		if mode, ok := claudePermissionModeOf(msg.PermissionMode); ok {
			return []ClaudeOut{{
				Kind:  ClaudeOutEvent,
				Event: core.EventKind{Type: core.EventPermissionModeChanged, Mode: mode},
			}}
		}
	case "compact_boundary":
		trigger := "auto"
		var pre, post *uint64
		if msg.CompactMetadata != nil {
			if msg.CompactMetadata.Trigger != "" {
				trigger = msg.CompactMetadata.Trigger
			}
			pre = msg.CompactMetadata.PreTokens
			post = msg.CompactMetadata.PostTokens
		}
		return []ClaudeOut{{
			Kind: ClaudeOutEvent,
			Event: core.EventKind{
				Type:         core.EventContextCompacted,
				Trigger:      trigger,
				TokensBefore: pre,
				TokensAfter:  post,
			},
		}}
	}
	return nil
}

const (
	claudeContextBreakdownTimeout = 10 * time.Second
	qwenContextReadbackTimeout    = 1 * time.Second
)

// ContextCategoryKind classifies a runtime-reported context category.
type ContextCategoryKind string

const (
	ContextCategoryUsed     ContextCategoryKind = "used"
	ContextCategoryDeferred ContextCategoryKind = "deferred"
	ContextCategoryReserved ContextCategoryKind = "reserved"
	ContextCategoryFree     ContextCategoryKind = "free"
	ContextCategoryUnknown  ContextCategoryKind = "unknown"
)

// ContextItem is one itemized entry inside a ContextCategory (e.g. a skill, MCP tool, or memory file).
type ContextItem struct {
	Name   string `json:"name"`
	Tokens uint64 `json:"tokens"`
}

// ContextCategory is one category in a session's ContextBreakdown.
type ContextCategory struct {
	Name   string              `json:"name"`
	Tokens uint64              `json:"tokens"`
	Kind   ContextCategoryKind `json:"kind"`
	Items  []ContextItem       `json:"items,omitempty"`
}

// ContextBreakdown reports what fills a live session's context window by native categories.
type ContextBreakdown struct {
	Tokens        uint64            `json:"tokens"`
	ContextWindow uint64            `json:"contextWindow"`
	Categories    []ContextCategory `json:"categories"`
}

// ModelRequest captures one attributed provider request built by the root agent's main loop.
type ModelRequest struct {
	At       string          `json:"at"`
	Format   string          `json:"format"`
	Body     json.RawMessage `json:"body,omitempty"`
	Withheld []string        `json:"withheld,omitempty"`
	Provider string          `json:"provider,omitempty"`
	Model    string          `json:"model,omitempty"`
}

// ContextBreakdownProvider may be implemented by a Session or CoreSession Driver that supports live context breakdown.
type ContextBreakdownProvider interface {
	ContextBreakdown(ctx context.Context) (*ContextBreakdown, error)
}

// ModelRequestProvider may be implemented by a Session or CoreSession Driver that captures attributed root model requests.
type ModelRequestProvider interface {
	LastModelRequest(ctx context.Context) (*ModelRequest, error)
}

// ReadContextBreakdown queries the live context window breakdown for sess without recording a prompt turn.
func ReadContextBreakdown(ctx context.Context, sess core.Session) (*ContextBreakdown, error) {
	if sess == nil {
		return nil, core.UnsupportedError("context_breakdown", "session is nil")
	}
	if p, ok := sess.(ContextBreakdownProvider); ok {
		return p.ContextBreakdown(ctx)
	}
	if cs, ok := sess.(*core.CoreSession); ok {
		if p, ok := cs.Driver().(ContextBreakdownProvider); ok {
			return p.ContextBreakdown(ctx)
		}
	}
	return nil, core.UnsupportedError("context_breakdown", sess.RuntimeID()+" does not expose live context breakdown")
}

// ReadLastModelRequest reads the latest attributed root model request captured for sess, if supported.
func ReadLastModelRequest(ctx context.Context, sess core.Session) (*ModelRequest, error) {
	if sess == nil {
		return nil, core.UnsupportedError("last_model_request", "session is nil")
	}
	if p, ok := sess.(ModelRequestProvider); ok {
		return p.LastModelRequest(ctx)
	}
	if cs, ok := sess.(*core.CoreSession); ok {
		if p, ok := cs.Driver().(ModelRequestProvider); ok {
			return p.LastModelRequest(ctx)
		}
	}
	return nil, core.UnsupportedError("last_model_request", sess.RuntimeID()+" does not expose root model request capture")
}

// ParseClaudeContextBreakdown projects Claude's `get_context_usage` (`detail: "full"`) response payload.
func ParseClaudeContextBreakdown(payload json.RawMessage) (*ContextBreakdown, error) {
	var wire struct {
		TotalTokens *uint64 `json:"totalTokens"`
		MaxTokens   *uint64 `json:"maxTokens"`
		Categories  []struct {
			Name   string  `json:"name"`
			Tokens *uint64 `json:"tokens"`
			Kind   string  `json:"kind"`
		} `json:"categories"`
		MemoryFiles []struct {
			Path   string  `json:"path"`
			Tokens *uint64 `json:"tokens"`
		} `json:"memoryFiles"`
		Skills *struct {
			SkillFrontmatter []struct {
				Name   string  `json:"name"`
				Tokens *uint64 `json:"tokens"`
			} `json:"skillFrontmatter"`
		} `json:"skills"`
		Agents []struct {
			AgentType string  `json:"agentType"`
			Tokens    *uint64 `json:"tokens"`
		} `json:"agents"`
		McpTools []struct {
			Name     string  `json:"name"`
			Tokens   *uint64 `json:"tokens"`
			IsLoaded bool    `json:"isLoaded"`
		} `json:"mcpTools"`
	}
	if err := json.Unmarshal(payload, &wire); err != nil {
		return nil, core.ProtocolError("decode claude context breakdown: " + err.Error())
	}
	if wire.TotalTokens == nil || wire.MaxTokens == nil {
		return nil, core.ProtocolError("claude get_context_usage answer has no totalTokens or maxTokens")
	}

	categorySet := make(map[string]bool, len(wire.Categories))
	for _, c := range wire.Categories {
		if c.Name != "" {
			categorySet[c.Name] = true
		}
	}

	itemsByCat := make(map[string][]ContextItem, 5)
	for _, mf := range wire.MemoryFiles {
		if mf.Path != "" && mf.Tokens != nil {
			itemsByCat["Memory files"] = append(itemsByCat["Memory files"], ContextItem{Name: mf.Path, Tokens: *mf.Tokens})
		}
	}
	if wire.Skills != nil {
		for _, sk := range wire.Skills.SkillFrontmatter {
			if sk.Name != "" && sk.Tokens != nil {
				itemsByCat["Skills"] = append(itemsByCat["Skills"], ContextItem{Name: sk.Name, Tokens: *sk.Tokens})
			}
		}
	}
	for _, ag := range wire.Agents {
		if ag.AgentType != "" && ag.Tokens != nil {
			itemsByCat["Custom agents"] = append(itemsByCat["Custom agents"], ContextItem{Name: ag.AgentType, Tokens: *ag.Tokens})
		}
	}
	const (
		mcpLoaded   = "MCP tools"
		mcpDeferred = "MCP tools (deferred)"
	)
	bothMCP := categorySet[mcpLoaded] && categorySet[mcpDeferred]
	for _, tool := range wire.McpTools {
		if tool.Name == "" || tool.Tokens == nil {
			continue
		}
		item := ContextItem{Name: tool.Name, Tokens: *tool.Tokens}
		switch {
		case bothMCP && tool.IsLoaded:
			itemsByCat[mcpLoaded] = append(itemsByCat[mcpLoaded], item)
		case bothMCP && !tool.IsLoaded:
			itemsByCat[mcpDeferred] = append(itemsByCat[mcpDeferred], item)
		case categorySet[mcpLoaded]:
			itemsByCat[mcpLoaded] = append(itemsByCat[mcpLoaded], item)
		default:
			itemsByCat[mcpDeferred] = append(itemsByCat[mcpDeferred], item)
		}
	}

	cats := make([]ContextCategory, 0, len(wire.Categories))
	for _, c := range wire.Categories {
		if c.Name == "" || c.Tokens == nil {
			continue
		}
		var kind ContextCategoryKind
		switch c.Kind {
		case "used":
			kind = ContextCategoryUsed
		case "deferred":
			kind = ContextCategoryDeferred
		case "buffer":
			kind = ContextCategoryReserved
		case "free":
			kind = ContextCategoryFree
		default:
			kind = ContextCategoryUnknown
		}
		cats = append(cats, ContextCategory{
			Name:   c.Name,
			Tokens: *c.Tokens,
			Kind:   kind,
			Items:  itemsByCat[c.Name],
		})
	}
	return &ContextBreakdown{
		Tokens:        *wire.TotalTokens,
		ContextWindow: *wire.MaxTokens,
		Categories:    cats,
	}, nil
}

// ContextBreakdown queries Claude's control channel (`get_context_usage`, `detail: "full"`).
func (d *claudeDriver) ContextBreakdown(ctx context.Context) (*ContextBreakdown, error) {
	if d.shared.core.RuntimeID() != claudeID {
		return nil, core.UnsupportedError("context_breakdown", d.shared.core.RuntimeID()+" does not support full context breakdown")
	}
	if d.shared.core.IsDisposed() {
		return nil, nil
	}
	tCtx, cancel := context.WithTimeout(ctx, claudeContextBreakdownTimeout)
	defer cancel()
	resp, err := d.shared.call(tCtx, "context_breakdown_failed", struct {
		Subtype string `json:"subtype"`
		Detail  string `json:"detail"`
	}{Subtype: "get_context_usage", Detail: "full"})
	if err != nil {
		return nil, err
	}
	return ParseClaudeContextBreakdown(resp)
}

// ParseQwenContextUsage parses Qwen's `get_context_usage` (`show_details: false`) control response payload.
// Estimated counts (`isEstimated: true`) are ignored for tokens, matching upstream `qwenContextUsage`.
func ParseQwenContextUsage(payload json.RawMessage) (tokens uint64, window uint64, ok bool) {
	var wire struct {
		Subtype           string  `json:"subtype"`
		TotalTokens       *uint64 `json:"totalTokens"`
		ContextWindowSize *uint64 `json:"contextWindowSize"`
		IsEstimated       *bool   `json:"isEstimated"`
	}
	if json.Unmarshal(payload, &wire) != nil {
		return 0, 0, false
	}
	if wire.Subtype != "" && wire.Subtype != "get_context_usage" {
		return 0, 0, false
	}
	if wire.ContextWindowSize != nil && *wire.ContextWindowSize > 0 {
		window = *wire.ContextWindowSize
	}
	if wire.IsEstimated != nil && !*wire.IsEstimated && wire.TotalTokens != nil {
		tokens = *wire.TotalTokens
	}
	if tokens == 0 && window == 0 {
		return 0, 0, false
	}
	return tokens, window, window > 0
}

func (s *claudeShared) readbackQwenContextUsage() {
	if s.core.IsDisposed() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), qwenContextReadbackTimeout)
	defer cancel()
	ch, cleanup, err := s.sendControlRequest(struct {
		Subtype     string `json:"subtype"`
		ShowDetails bool   `json:"show_details"`
	}{Subtype: "get_context_usage", ShowDetails: false})
	if err != nil {
		return
	}
	defer cleanup()
	select {
	case res := <-ch:
		if res.OK {
			if used, win, ok := ParseQwenContextUsage(res.Value); ok {
				s.core.UpdateContextWindow(used, win)
			}
		}
	case <-ctx.Done():
	}
}

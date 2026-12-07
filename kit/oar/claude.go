package oar

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"vibevalley.dev/vibevalley/kit/oar/core"
)

const (
	claudeID          = "claude"
	claudeOpenTimeout = 60 * time.Second
	claudeExitPlan    = "ExitPlanMode"
)

var claudeParentSessionMarkers = []string{
	"CLAUDECODE",
	"CLAUDE_CODE_SESSION_ID",
	"CLAUDE_CODE_CHILD_SESSION",
	"CLAUDE_CODE_SESSION_ATTENDED",
	"CLAUDE_CODE_CHROME_MCP_ORG_DENIED",
	"CLAUDE_CODE_EVAL_INTERVIEW_SESSION",
	"CLAUDE_CODE_BRIDGE_SESSION_ID",
	"CLAUDE_CODE_HOST_WORKTREE",
	"CLAUDE_CODE_HOST_WORKTREE_FENCE",
	"CLAUDE_CODE_ENTRYPOINT",
	"CLAUDE_CODE_MESSAGING_SOCKET",
	"CLAUDE_CODE_MESSAGING_TOKEN",
}

var claudeFileTools = []string{"Write", "Edit", "MultiEdit", "NotebookEdit"}

// ClaudeRuntime drives Claude Code via `claude -p --input-format stream-json --output-format stream-json`.
type ClaudeRuntime struct{}

func NewClaudeRuntime() *ClaudeRuntime { return &ClaudeRuntime{} }

func (r *ClaudeRuntime) ID() string                        { return claudeID }
func (r *ClaudeRuntime) DisplayName() string               { return "Claude Code" }
func (r *ClaudeRuntime) RefusedOptions() []RefusableOption { return RuntimeRefusedOptions(claudeID) }
func (r *ClaudeRuntime) ProbesStartAgent() bool            { return false }

func (r *ClaudeRuntime) Capabilities() Capabilities {
	spec, _ := LookupRuntimeSpec(claudeID)
	return spec.Capabilities
}

func claudePermissionModeFlag(mode PermissionMode) string {
	switch mode.Effective() {
	case PermissionAcceptEdits:
		return "acceptEdits"
	case PermissionBypass:
		return "bypassPermissions"
	case PermissionPlan:
		return "plan"
	default:
		return "default"
	}
}

func claudePermissionModeOf(flag string) (PermissionMode, bool) {
	switch flag {
	case "default", "manual":
		return PermissionAsk, true
	case "acceptEdits":
		return PermissionAcceptEdits, true
	case "bypassPermissions":
		return PermissionBypass, true
	case "plan":
		return PermissionPlan, true
	default:
		return "", false
	}
}

// ClaudeLoginStatus interprets `claude auth status` output.
func ClaudeLoginStatus(ok bool, text string) LoginStatus {
	start := strings.IndexByte(text, '{')
	if start < 0 {
		start = 0
	}
	var status struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	if json.Unmarshal([]byte(text[start:]), &status) == nil && status.LoggedIn != nil {
		if *status.LoggedIn {
			return LoginSignedIn
		}
		return LoginSignedOut
	}
	if ok {
		return LoginSignedIn
	}
	return LoginUnknown
}

var claudeLoginCheck = &LoginCheck{
	Args:   []string{"auth", "status"},
	Status: ClaudeLoginStatus,
}

// ClaudeLaunchArgs builds CLI arguments for launching Claude Code.
func ClaudeLaunchArgs(sessionID string, opts *SessionOptions) []string {
	args := []string{
		"-p",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
		"--permission-prompt-tool", "stdio",
		"--permission-mode", claudePermissionModeFlag(opts.PermissionMode),
		"--allow-dangerously-skip-permissions",
		"--include-hook-events",
	}
	if opts.Resume != nil {
		args = append(args, "--resume", sessionID)
	} else {
		args = append(args, "--session-id", sessionID)
	}
	if opts.Model != nil {
		args = append(args, "--model", *opts.Model)
	}
	if opts.SystemPrompt != nil {
		args = append(args, "--system-prompt", *opts.SystemPrompt)
	}
	if opts.AppendSystemPrompt != nil {
		args = append(args, "--append-system-prompt", *opts.AppendSystemPrompt)
	}
	if opts.Effort != nil {
		args = append(args, "--effort", *opts.Effort)
	}
	if len(opts.AllowedTools) > 0 {
		args = append(args, "--allowed-tools", strings.Join(opts.AllowedTools, ","))
	}
	for _, dir := range opts.AdditionalDirectories {
		args = append(args, "--add-dir", dir)
	}
	if len(bytes.TrimSpace(opts.OutputSchema)) > 0 && !bytes.Equal(bytes.TrimSpace(opts.OutputSchema), []byte("null")) {
		args = append(args, "--json-schema", string(opts.OutputSchema))
	}
	if len(opts.DisallowedTools) > 0 {
		args = append(args, "--disallowed-tools")
		args = append(args, opts.DisallowedTools...)
	}
	return args
}

// ClaudeControlResult is the outcome of a Claude CLI control_response reply.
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

// AskQuestion is one question of an AskUserQuestion tool call.
type AskQuestion struct {
	Question    string
	Header      *string
	MultiSelect bool
	Options     []InteractionOption
}

func (q *AskQuestion) labelOf(optionID string) (string, bool) {
	for _, o := range q.Options {
		if o.ID == optionID {
			return o.Label, true
		}
	}
	return "", false
}

// Answer maps an InteractionDecision into Claude's expected answer string.
// Returns (text, answered, valid): answered==false means Cancel; valid==false means unknown option.
func (q *AskQuestion) Answer(decision InteractionDecision) (string, bool, bool) {
	switch decision.Kind {
	case InteractionCancel:
		return "", false, true
	case InteractionSelect:
		label, ok := q.labelOf(decision.OptionID)
		if !ok {
			return "", false, false
		}
		return label, true, true
	case InteractionSelectMany:
		labels := make([]string, 0, len(decision.OptionIDs))
		for _, id := range decision.OptionIDs {
			label, ok := q.labelOf(id)
			if !ok {
				return "", false, false
			}
			labels = append(labels, label)
		}
		return strings.Join(labels, ", "), true, true
	case InteractionCustom:
		return decision.Text, true, true
	default:
		return "", false, false
	}
}

// ClaudeAnsweredInput injects the "answers" object into an AskUserQuestion input JSON.
func ClaudeAnsweredInput(input json.RawMessage, questions []AskQuestion, answers []string) json.RawMessage {
	obj := map[string]json.RawMessage{}
	if len(input) > 0 {
		_ = json.Unmarshal(input, &obj)
	}
	ansMap := make(map[string]string, len(questions))
	for i := 0; i < len(questions) && i < len(answers); i++ {
		ansMap[questions[i].Question] = answers[i]
	}
	ansBytes, _ := json.Marshal(ansMap)
	obj["answers"] = ansBytes
	out, _ := json.Marshal(obj)
	return out
}

// ClaudeOut is one projected item emitted by ClaudeProjector.Feed.
type ClaudeOut struct {
	Kind          ClaudeOutKind
	AgentPath     []string
	Event         EventKind
	RequestID     string
	ControlResult ClaudeControlResult
	Tool          string
	Input         json.RawMessage
	Summary       string
	Suggestions   json.RawMessage
	Questions     []AskQuestion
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
	tools            map[string]claudeToolInfo
	lastTotalCost    float64
	AbortRequested   bool
}

func NewClaudeProjector() *ClaudeProjector {
	return &ClaudeProjector{
		streamedMessages: make(map[string]struct{}),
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

func claudeAskPartID(requestID string, index int) string {
	return fmt.Sprintf("%s#%d", requestID, index)
}

func claudeAskPartOf(id string) (string, int, bool) {
	idx := strings.LastIndexByte(id, '#')
	if idx < 0 {
		return "", 0, false
	}
	n, err := strconv.Atoi(id[idx+1:])
	if err != nil || n < 0 {
		return "", 0, false
	}
	return id[:idx], n, true
}

func claudeAskQuestions(input json.RawMessage) []AskQuestion {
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
	var out []AskQuestion
	for _, q := range parsed.Questions {
		if strings.TrimSpace(q.Question) == "" {
			continue
		}
		opts := make([]InteractionOption, 0, len(q.Options))
		for i, o := range q.Options {
			var desc *string
			if o.Description != "" {
				d := o.Description
				desc = &d
			}
			opts = append(opts, InteractionOption{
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
		out = append(out, AskQuestion{
			Question:    q.Question,
			Header:      hdr,
			MultiSelect: q.MultiSelect,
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

func claudeToolResultParts(raw json.RawMessage) (string, []ImageData) {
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
			var images []ImageData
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
							images = append(images, ImageData{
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
	var out []ClaudeOut
	switch head.Type {
	case "stream_event":
		var msg struct {
			ParentToolUseID *string `json:"parent_tool_use_id"`
			Event           *struct {
				Type    string `json:"type"`
				Message *struct {
					ID string `json:"id"`
				} `json:"message"`
				Delta *struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					Thinking string `json:"thinking"`
				} `json:"delta"`
			} `json:"event"`
		}
		if json.Unmarshal(raw, &msg) != nil || msg.Event == nil {
			return nil
		}
		path := p.agentPath(msg.ParentToolUseID)
		switch msg.Event.Type {
		case "message_start":
			if msg.Event.Message != nil && msg.Event.Message.ID != "" {
				p.streamedMessages[msg.Event.Message.ID] = struct{}{}
			}
			if len(path) == 0 {
				out = append(out, ClaudeOut{Kind: ClaudeOutRootActivity})
			}
		case "content_block_delta":
			if msg.Event.Delta != nil {
				switch msg.Event.Delta.Type {
				case "text_delta":
					if msg.Event.Delta.Text != "" {
						out = append(out, ClaudeOut{
							Kind:      ClaudeOutEvent,
							AgentPath: path,
							Event:     EventKind{Type: EventTextDelta, Text: msg.Event.Delta.Text},
						})
					}
				case "thinking_delta":
					if msg.Event.Delta.Thinking != "" {
						out = append(out, ClaudeOut{
							Kind:      ClaudeOutEvent,
							AgentPath: path,
							Event:     EventKind{Type: EventThinkingDelta, Text: msg.Event.Delta.Thinking},
						})
					}
				}
			}
		}

	case "assistant":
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
						Event:     EventKind{Type: EventTextDelta, Text: blk.Text},
					})
				}
			case "thinking":
				if !streamed && blk.Thinking != "" {
					out = append(out, ClaudeOut{
						Kind:      ClaudeOutEvent,
						AgentPath: append([]string(nil), path...),
						Event:     EventKind{Type: EventThinkingDelta, Text: blk.Thinking},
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
				out = append(out, ClaudeOut{
					Kind:      ClaudeOutEvent,
					AgentPath: append([]string(nil), path...),
					Event: EventKind{
						Type:  EventToolCallStarted,
						ID:    blk.ID,
						Name:  blk.Name,
						Input: in,
					},
				})
			}
		}

	case "user":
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
		for _, blk := range blocks {
			if blk.Type != "tool_result" {
				continue
			}
			ok := !blk.IsError
			output, images := claudeToolResultParts(blk.Content)
			out = append(out, ClaudeOut{
				Kind:      ClaudeOutEvent,
				AgentPath: append([]string(nil), path...),
				Event: EventKind{
					Type:   EventToolCallFinished,
					ID:     blk.ToolUseID,
					OK:     ok,
					Output: output,
				},
			})
			if len(images) > 0 {
				out = append(out, ClaudeOut{
					Kind:      ClaudeOutEvent,
					AgentPath: append([]string(nil), path...),
					Event: EventKind{
						Type:   EventToolImages,
						ID:     blk.ToolUseID,
						Images: images,
					},
				})
			}
			toolInfo, exists := p.tools[blk.ToolUseID]
			if !exists || !ok || !slices.Contains(claudeFileTools, toolInfo.name) {
				continue
			}
			var fileIn struct {
				FilePath     string `json:"file_path"`
				NotebookPath string `json:"notebook_path"`
			}
			_ = json.Unmarshal(toolInfo.input, &fileIn)
			file := tur.FilePath
			if file == "" {
				file = fileIn.FilePath
			}
			if file == "" {
				file = fileIn.NotebookPath
			}
			if file != "" {
				change := FileModified
				if tur.Type == "create" {
					change = FileCreated
				}
				out = append(out, ClaudeOut{
					Kind:      ClaudeOutEvent,
					AgentPath: append([]string(nil), path...),
					Event: EventKind{
						Type:   EventFileChanged,
						Path:   file,
						Change: change,
					},
				})
			}
		}

	case "result":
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
		var reason StopReason
		switch {
		case msg.Subtype == "success" && !msg.IsError:
			reason = StopCompleted
		case aborted:
			reason = StopAborted
		case msg.Subtype == "error_max_turns":
			reason = StopMaxTurns
		default:
			reason = StopError
		}
		if reason == StopError {
			var detail string
			var resStr string
			if len(msg.Result) > 0 && json.Unmarshal(msg.Result, &resStr) == nil {
				detail = resStr
			} else if len(bytes.TrimSpace(msg.Errors)) > 0 && !bytes.Equal(bytes.TrimSpace(msg.Errors), []byte("null")) {
				detail = string(msg.Errors)
			} else {
				detail = msg.Subtype
			}
			out = append(out, ClaudeOut{
				Kind:  ClaudeOutEvent,
				Event: EventKind{Type: EventError, Message: detail},
			})
		}
		var u Usage
		if msg.Usage != nil {
			if msg.Usage.InputTokens != nil {
				tot := *msg.Usage.InputTokens + msg.Usage.CacheReadInputTokens + msg.Usage.CacheCreationInputTokens
				u.InputTokens = &tot
			}
			u.OutputTokens = msg.Usage.OutputTokens
		}
		if msg.TotalCostUSD != nil {
			turn := *msg.TotalCostUSD - p.lastTotalCost
			if turn < 0 {
				turn = 0
			}
			p.lastTotalCost = *msg.TotalCostUSD
			u.CostUSD = &turn
		}
		out = append(out, ClaudeOut{
			Kind:  ClaudeOutEvent,
			Event: EventKind{Type: EventTurnFinished, Reason: reason, Usage: u},
		})

	case "control_response":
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
			out = append(out, ClaudeOut{
				Kind:          ClaudeOutControlResponse,
				ControlResult: ClaudeControlResult{Err: "control request failed"},
			})
		} else if msg.Response.Subtype == "success" {
			val := msg.Response.Response
			if len(val) == 0 {
				val = json.RawMessage("null")
			}
			out = append(out, ClaudeOut{
				Kind:          ClaudeOutControlResponse,
				RequestID:     msg.Response.RequestID,
				ControlResult: ClaudeControlResult{OK: true, Value: val},
			})
		} else {
			errMsg := msg.Response.Error
			if errMsg == "" {
				errMsg = "control request failed"
			}
			out = append(out, ClaudeOut{
				Kind:          ClaudeOutControlResponse,
				RequestID:     msg.Response.RequestID,
				ControlResult: ClaudeControlResult{Err: errMsg},
			})
		}

	case "control_request":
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
			out = append(out, ClaudeOut{
				Kind:      ClaudeOutAsk,
				RequestID: msg.RequestID,
				AgentPath: path,
				Input:     in,
				Questions: claudeAskQuestions(in),
			})
		case claudeExitPlan:
			var planIn struct {
				Plan string `json:"plan"`
			}
			_ = json.Unmarshal(in, &planIn)
			out = append(out, ClaudeOut{
				Kind:      ClaudeOutPlan,
				RequestID: msg.RequestID,
				AgentPath: path,
				Input:     in,
				Plan:      planIn.Plan,
			})
		default:
			summary := claudePermissionSummary(req.DisplayName, req.ToolName, req.Description, in)
			out = append(out, ClaudeOut{
				Kind:        ClaudeOutPermission,
				RequestID:   msg.RequestID,
				AgentPath:   path,
				Tool:        req.ToolName,
				Input:       in,
				Summary:     summary,
				Suggestions: req.PermissionSuggestions,
			})
		}

	case "control_cancel_request":
		var msg struct {
			RequestID string `json:"request_id"`
		}
		if json.Unmarshal(raw, &msg) == nil {
			out = append(out, ClaudeOut{
				Kind:      ClaudeOutPermissionCancelled,
				RequestID: msg.RequestID,
			})
		}

	case "system":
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
			if msg.Outcome != "success" || (msg.ExitCode != nil && *msg.ExitCode != 0) {
				text := strings.TrimSpace(msg.Stderr)
				if text == "" {
					text = strings.TrimSpace(msg.Stdout)
				}
				blocked := msg.Outcome == "blocked" || (msg.ExitCode != nil && *msg.ExitCode == 2)
				out = append(out, ClaudeOut{
					Kind: ClaudeOutEvent,
					Event: EventKind{
						Type:    EventHookNotice,
						Hook:    msg.HookName,
						Blocked: blocked,
						Message: text,
					},
				})
			}
		case "status":
			if mode, ok := claudePermissionModeOf(msg.PermissionMode); ok {
				out = append(out, ClaudeOut{
					Kind:  ClaudeOutEvent,
					Event: EventKind{Type: EventPermissionModeChanged, Mode: mode},
				})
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
			out = append(out, ClaudeOut{
				Kind: ClaudeOutEvent,
				Event: EventKind{
					Type:         EventContextCompacted,
					Trigger:      trigger,
					TokensBefore: pre,
					TokensAfter:  post,
				},
			})
		}
	}
	return out
}

type claudePendingPermission struct {
	tool        string
	input       json.RawMessage
	suggestions json.RawMessage
	agentPath   []string
}

type claudePendingAsk struct {
	input     json.RawMessage
	questions []AskQuestion
	answers   []*string
	agentPath []string
}

type claudeModes struct {
	current   PermissionMode
	afterPlan PermissionMode
}

func newClaudeModes(launched PermissionMode) claudeModes {
	eff := launched.Effective()
	after := eff
	if eff == PermissionPlan {
		after = PermissionBypass
	}
	return claudeModes{current: eff, afterPlan: after}
}

func (m *claudeModes) observe(mode PermissionMode) {
	m.current = mode
	if mode != PermissionPlan {
		m.afterPlan = mode
	}
}

type claudeShared struct {
	core       *SessionCore
	proc       *ChildProcess
	projMu     sync.Mutex
	projector  *ClaudeProjector
	pending    *core.PendingTable[claudePendingPermission]
	asksMu     sync.Mutex
	asks       map[string]*claudePendingAsk
	modesMu    sync.Mutex
	modes      claudeModes
	control    *core.PendingRPCCalls[string, ClaudeControlResult]
	steersMu   sync.Mutex
	steers     []string
	opened     atomic.Bool
	cwd        string
	timeout    time.Duration
	secretsMu  sync.Mutex
	secretsDir string
}

func (s *claudeShared) cleanupSecrets() {
	s.secretsMu.Lock()
	dir := s.secretsDir
	s.secretsDir = ""
	s.secretsMu.Unlock()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
}

func (s *claudeShared) child() (*LineChild, error) {
	return s.proc.Require(claudeID)
}

func (s *claudeShared) sendControlRequest(request any) (<-chan ClaudeControlResult, func(), error) {
	id := fmt.Sprintf("vibevalley-%d", s.control.NextSeq())
	ch, cleanup := s.control.Register(id)
	chChild, err := s.child()
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	err = chChild.WriteJSON(struct {
		Type      string `json:"type"`
		RequestID string `json:"request_id"`
		Request   any    `json:"request"`
	}{Type: "control_request", RequestID: id, Request: request})
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return ch, cleanup, nil
}

func (s *claudeShared) call(ctx context.Context, code string, request any) (json.RawMessage, error) {
	ch, cleanup, err := s.sendControlRequest(request)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	timer := time.NewTimer(s.timeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		if res.OK {
			return res.Value, nil
		}
		return nil, Rejected(code, res.Err)
	case <-timer.C:
		return nil, Rejected(code, "claude did not answer in time")
	case <-ctx.Done():
		return nil, Rejected(code, ctx.Err().Error())
	}
}

func (s *claudeShared) answer(requestID string, response any) error {
	ch, err := s.child()
	if err != nil {
		return err
	}
	return ch.WriteJSON(struct {
		Type     string `json:"type"`
		Response struct {
			Subtype   string `json:"subtype"`
			RequestID string `json:"request_id"`
			Response  any    `json:"response"`
		} `json:"response"`
	}{
		Type: "control_response",
		Response: struct {
			Subtype   string `json:"subtype"`
			RequestID string `json:"request_id"`
			Response  any    `json:"response"`
		}{Subtype: "success", RequestID: requestID, Response: response},
	})
}

func (s *claudeShared) onLine(line string) {
	raw, ok := core.ParseStdoutJSON(s.core.RuntimeID(), line)
	if !ok {
		return
	}
	var meta struct {
		Type            string  `json:"type"`
		Subtype         string  `json:"subtype"`
		ParentToolUseID *string `json:"parent_tool_use_id"`
		SessionID       string  `json:"session_id"`
		Model           *string `json:"model"`
	}
	_ = json.Unmarshal(raw, &meta)
	if s.core.RuntimeID() != claudeID && meta.ParentToolUseID == nil && meta.SessionID != "" && s.core.Identify(meta.SessionID) {
		s.core.EmitRoot(EventKind{Type: EventSessionStarted, SessionID: meta.SessionID, Model: meta.Model})
	}
	s.projMu.Lock()
	path := s.projector.agentPath(meta.ParentToolUseID)
	s.projMu.Unlock()

	ty := meta.Type
	if ty == "" {
		ty = "unknown"
	}
	kind := ty
	if meta.Subtype != "" {
		kind = ty + "/" + meta.Subtype
	}
	guard := s.core.RecordRaw(kind, path, line, raw)
	var declinedAsks []string

	s.projMu.Lock()
	outs := s.projector.Feed(raw)
	s.projMu.Unlock()

	for _, item := range outs {
		switch item.Kind {
		case ClaudeOutRootActivity:
			if s.opened.Load() && !s.core.TurnActive() {
				s.steersMu.Lock()
				steer := strings.Join(s.steers, "\n")
				s.steers = nil
				s.steersMu.Unlock()
				_ = s.core.BeginTurn(steer)
			}
		case ClaudeOutEvent:
			finished := len(item.AgentPath) == 0 && item.Event.Type == EventTurnFinished
			if finished {
				s.pending.Clear()
				s.asksMu.Lock()
				clear(s.asks)
				s.asksMu.Unlock()
				s.proc.OnTurnFinished()
			}
			if item.Event.Type == EventPermissionModeChanged {
				s.modesMu.Lock()
				s.modes.observe(item.Event.Mode)
				s.modesMu.Unlock()
			}
			guard.Emit(item.AgentPath, item.Event)
		case ClaudeOutControlResponse:
			s.control.Resolve(item.RequestID, item.ControlResult)
		case ClaudeOutPermission:
			s.pending.Insert(item.RequestID, claudePendingPermission{
				tool:        item.Tool,
				input:       item.Input,
				suggestions: item.Suggestions,
				agentPath:   append([]string(nil), item.AgentPath...),
			})
			guard.Emit(item.AgentPath, EventKind{
				Type:      EventPermissionRequested,
				RequestID: item.RequestID,
				Tool:      item.Tool,
				Input:     item.Input,
				Summary:   item.Summary,
			})
		case ClaudeOutAsk:
			if len(item.Questions) == 0 {
				declinedAsks = append(declinedAsks, item.RequestID)
				continue
			}
			s.asksMu.Lock()
			s.asks[item.RequestID] = &claudePendingAsk{
				input:     item.Input,
				questions: item.Questions,
				answers:   make([]*string, len(item.Questions)),
				agentPath: append([]string(nil), item.AgentPath...),
			}
			s.asksMu.Unlock()
			for i, q := range item.Questions {
				guard.Emit(append([]string(nil), item.AgentPath...), EventKind{
					Type:         EventInteractionRequested,
					RequestID:    claudeAskPartID(item.RequestID, i),
					QuestionText: q.Question,
					Options:      q.Options,
					AllowCustom:  true,
					Header:       q.Header,
					MultiSelect:  q.MultiSelect,
				})
			}
		case ClaudeOutPlan:
			s.pending.Insert(item.RequestID, claudePendingPermission{
				tool:      claudeExitPlan,
				input:     item.Input,
				agentPath: append([]string(nil), item.AgentPath...),
			})
			guard.Emit(item.AgentPath, EventKind{
				Type:      EventPlanProposed,
				RequestID: item.RequestID,
				Plan:      item.Plan,
			})
		case ClaudeOutPermissionCancelled:
			s.pending.WithdrawPermission(item.RequestID, s.core, func(p claudePendingPermission) []string {
				return p.agentPath
			}, "withdrawn by claude")
		}
	}
	guard.Close()

	for _, reqID := range declinedAsks {
		err := s.answer(reqID, struct {
			Behavior string `json:"behavior"`
			Message  string `json:"message"`
		}{Behavior: "deny", Message: "The question had nothing to ask."})
		if err != nil {
			slog.Warn("claude failed to write question control response",
				"runtime", s.core.RuntimeID(), "request_id", reqID, "error", err)
		}
	}
}

func (s *claudeShared) onExit(code *int, stderr string) {
	c, sig, ok := s.proc.Status()
	s.core.ObserveExit(c, sig, ok)
	s.cleanupSecrets()
	message := core.FormatExitMessage(s.core.RuntimeID(), code, stderr)
	s.control.ResolveAllWith(func(string) ClaudeControlResult {
		return ClaudeControlResult{Err: message}
	})
	s.proc.RecordExit(message)
	var sc *SessionCore
	if s.opened.Load() {
		sc = s.core
	}
	s.proc.FinishExit(sc, message)
}

// ClaudeUserContent encodes ContentBlocks into Claude API user message blocks.
func ClaudeUserContent(cwd string, content []ContentBlock) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, 0, len(content))
	for _, blk := range content {
		switch blk.Kind {
		case ContentText:
			b, _ := json.Marshal(struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{Type: "text", Text: blk.Text})
			out = append(out, b)
		case ContentFile:
			text, err := core.FileAsText(cwd, blk.Path, blk.Lines)
			if err != nil {
				return nil, err
			}
			b, _ := json.Marshal(struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{Type: "text", Text: text})
			out = append(out, b)
		case ContentImage:
			mime, data, err := core.ReadImageBytes(cwd, blk.Path, func(full string) string {
				return fmt.Sprintf("%s: claude reads png, jpeg, gif and webp images", full)
			})
			if err != nil {
				return nil, err
			}
			b, _ := json.Marshal(struct {
				Type   string `json:"type"`
				Source struct {
					Type      string `json:"type"`
					MediaType string `json:"media_type"`
					Data      string `json:"data"`
				} `json:"source"`
			}{
				Type: "image",
				Source: struct {
					Type      string `json:"type"`
					MediaType string `json:"media_type"`
					Data      string `json:"data"`
				}{
					Type:      "base64",
					MediaType: mime,
					Data:      base64.StdEncoding.EncodeToString(data),
				},
			})
			out = append(out, b)
		}
	}
	return out, nil
}

type claudeDriver struct {
	BaseDriver
	shared *claudeShared
}

func (d *claudeDriver) sendUser(content []ContentBlock) error {
	allText := true
	for _, b := range content {
		if b.Kind != ContentText {
			allText = false
			break
		}
	}
	var msgContent any
	if allText {
		msgContent = RenderText(content)
	} else {
		blocks, err := ClaudeUserContent(d.shared.cwd, content)
		if err != nil {
			return err
		}
		msgContent = blocks
	}
	ch, err := d.shared.child()
	if err != nil {
		return err
	}
	return ch.WriteJSON(struct {
		Type    string `json:"type"`
		Message struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"message"`
		ParentToolUseID *string `json:"parent_tool_use_id"`
		UUID            string  `json:"uuid"`
		SessionID       string  `json:"session_id"`
	}{
		Type: "user",
		Message: struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		}{Role: "user", Content: msgContent},
		ParentToolUseID: nil,
		UUID:            d.shared.core.SpanID(),
		SessionID:       d.shared.core.SessionID(),
	})
}

func (d *claudeDriver) ProcessGroupID() *uint32 { return d.shared.proc.PID() }

func (d *claudeDriver) CheckContent(content []ContentBlock) error {
	_, err := ClaudeUserContent(d.shared.cwd, content)
	return err
}

func (d *claudeDriver) StartTurn(_ context.Context, content []ContentBlock) error {
	d.shared.steersMu.Lock()
	d.shared.steers = nil
	d.shared.steersMu.Unlock()
	return d.sendUser(content)
}

func (d *claudeDriver) Steer(_ context.Context, content []ContentBlock) error {
	if err := d.sendUser(content); err != nil {
		return err
	}
	d.shared.steersMu.Lock()
	d.shared.steers = append(d.shared.steers, RenderText(content))
	d.shared.steersMu.Unlock()
	return nil
}

func (d *claudeDriver) Abort(_ context.Context) error {
	d.shared.projMu.Lock()
	d.shared.projector.AbortRequested = true
	d.shared.projMu.Unlock()
	_, cleanup, err := d.shared.sendControlRequest(struct {
		Subtype string `json:"subtype"`
	}{Subtype: "interrupt"})
	if err != nil {
		return err
	}
	cleanup()
	d.shared.proc.ArmAbort(d.shared.core)
	return nil
}

func (d *claudeDriver) RespondPermission(_ context.Context, requestID string, decision PermissionDecision) error {
	pending, err := d.shared.pending.Take(requestID, claudeID)
	if err != nil {
		return err
	}
	var resp any
	switch {
	case (decision.Kind == DecisionAllowOnce || decision.Kind == DecisionAllowAlways) && pending.tool == claudeExitPlan:
		d.shared.modesMu.Lock()
		mode := d.shared.modes.afterPlan
		d.shared.modesMu.Unlock()
		resp = struct {
			Behavior           string          `json:"behavior"`
			UpdatedInput       json.RawMessage `json:"updatedInput"`
			UpdatedPermissions []struct {
				Type        string `json:"type"`
				Mode        string `json:"mode"`
				Destination string `json:"destination"`
			} `json:"updatedPermissions"`
		}{
			Behavior:     "allow",
			UpdatedInput: pending.input,
			UpdatedPermissions: []struct {
				Type        string `json:"type"`
				Mode        string `json:"mode"`
				Destination string `json:"destination"`
			}{{Type: "setMode", Mode: claudePermissionModeFlag(mode), Destination: "session"}},
		}
	case decision.Kind == DecisionAllowOnce:
		resp = struct {
			Behavior     string          `json:"behavior"`
			UpdatedInput json.RawMessage `json:"updatedInput"`
		}{Behavior: "allow", UpdatedInput: pending.input}
	case decision.Kind == DecisionAllowAlways:
		var updates json.RawMessage
		var arr []json.RawMessage
		if len(pending.suggestions) > 0 && json.Unmarshal(pending.suggestions, &arr) == nil && len(arr) > 0 {
			updates = pending.suggestions
		} else {
			updates, _ = json.Marshal([]struct {
				Type  string `json:"type"`
				Rules []struct {
					ToolName string `json:"toolName"`
				} `json:"rules"`
				Behavior    string `json:"behavior"`
				Destination string `json:"destination"`
			}{{
				Type: "addRules",
				Rules: []struct {
					ToolName string `json:"toolName"`
				}{{ToolName: pending.tool}},
				Behavior:    "allow",
				Destination: "session",
			}})
		}
		resp = struct {
			Behavior           string          `json:"behavior"`
			UpdatedInput       json.RawMessage `json:"updatedInput"`
			UpdatedPermissions json.RawMessage `json:"updatedPermissions"`
		}{Behavior: "allow", UpdatedInput: pending.input, UpdatedPermissions: updates}
	default:
		msg := "The user denied this tool use."
		if decision.Message != nil {
			msg = *decision.Message
		}
		resp = struct {
			Behavior string `json:"behavior"`
			Message  string `json:"message"`
		}{Behavior: "deny", Message: msg}
	}
	return d.shared.answer(requestID, resp)
}

func (d *claudeDriver) RespondInteraction(_ context.Context, requestID string, decision InteractionDecision) error {
	unknownErr := func() error {
		return Rejected(RejectionUnknownRequest, fmt.Sprintf("no question `%s` is waiting", requestID))
	}
	askID, index, ok := claudeAskPartOf(requestID)
	if !ok {
		return unknownErr()
	}

	var (
		allowInput    json.RawMessage
		declineOthers []string
		declinePath   []string
		doAllow       bool
		doDecline     bool
	)

	d.shared.asksMu.Lock()
	ask, exists := d.shared.asks[askID]
	if !exists || index >= len(ask.questions) {
		d.shared.asksMu.Unlock()
		return unknownErr()
	}
	text, answered, valid := ask.questions[index].Answer(decision)
	if !valid {
		d.shared.asksMu.Unlock()
		return Rejected(RejectionUnsupported, fmt.Sprintf("`%s` has no such option", requestID))
	}
	if !answered {
		delete(d.shared.asks, askID)
		for i := range ask.questions {
			if i != index && ask.answers[i] == nil {
				declineOthers = append(declineOthers, claudeAskPartID(askID, i))
			}
		}
		declinePath = append([]string(nil), ask.agentPath...)
		doDecline = true
	} else {
		ans := text
		ask.answers[index] = &ans
		allAnswered := true
		for _, a := range ask.answers {
			if a == nil {
				allAnswered = false
				break
			}
		}
		if allAnswered {
			delete(d.shared.asks, askID)
			flat := make([]string, len(ask.answers))
			for i, a := range ask.answers {
				if a != nil {
					flat[i] = *a
				}
			}
			allowInput = ClaudeAnsweredInput(ask.input, ask.questions, flat)
			doAllow = true
		}
	}
	d.shared.asksMu.Unlock()

	if doAllow {
		return d.shared.answer(askID, struct {
			Behavior     string          `json:"behavior"`
			UpdatedInput json.RawMessage `json:"updatedInput"`
		}{Behavior: "allow", UpdatedInput: allowInput})
	}
	if doDecline {
		cancelDec := InteractionDecision{Kind: InteractionCancel}
		for _, other := range declineOthers {
			dec := cancelDec
			d.shared.core.Emit(append([]string(nil), declinePath...), EventKind{
				Type:                EventInteractionResolved,
				RequestID:           other,
				InteractionDecision: &dec,
			})
		}
		return d.shared.answer(askID, struct {
			Behavior string `json:"behavior"`
			Message  string `json:"message"`
		}{Behavior: "deny", Message: "The user declined to answer."})
	}
	return nil
}

func (d *claudeDriver) SetConfig(ctx context.Context, model *string, effort *string, permissionMode *PermissionMode) error {
	if d.shared.core.RuntimeID() != claudeID {
		return UnsupportedError("set_config", fmt.Sprintf("%s takes its configuration at launch", d.shared.core.RuntimeID()))
	}
	if permissionMode != nil {
		_, err := d.shared.call(ctx, "set_permission_mode_failed", struct {
			Subtype string `json:"subtype"`
			Mode    string `json:"mode"`
		}{Subtype: "set_permission_mode", Mode: claudePermissionModeFlag(*permissionMode)})
		if err != nil {
			return err
		}
	}
	if model != nil {
		_, err := d.shared.call(ctx, "set_model_failed", struct {
			Subtype string `json:"subtype"`
			Model   string `json:"model"`
		}{Subtype: "set_model", Model: *model})
		if err != nil {
			return err
		}
	}
	if effort != nil {
		_, err := d.shared.call(ctx, "set_effort_failed", struct {
			Subtype  string `json:"subtype"`
			Settings struct {
				EffortLevel string `json:"effortLevel"`
			} `json:"settings"`
		}{
			Subtype: "apply_flag_settings",
			Settings: struct {
				EffortLevel string `json:"effortLevel"`
			}{EffortLevel: *effort},
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (d *claudeDriver) Compact(_ context.Context) error {
	if d.shared.core.RuntimeID() == "qwen" {
		return UnsupportedError("compact", "Qwen has no manual compact operation")
	}
	ch, err := d.shared.child()
	if err != nil {
		return err
	}
	return ch.WriteJSON(struct {
		Type      string `json:"type"`
		SessionID string `json:"session_id"`
		Message   struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
	}{
		Type:      "user",
		SessionID: d.shared.core.SessionID(),
		Message: struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		}{Role: "user", Content: "/compact"},
	})
}

func (d *claudeDriver) StopTask(ctx context.Context, id string) error {
	ch, cleanup, err := d.shared.sendControlRequest(struct {
		Subtype string `json:"subtype"`
		TaskID  string `json:"task_id"`
	}{Subtype: "stop_task", TaskID: id})
	if err != nil {
		return err
	}
	defer cleanup()
	timer := time.NewTimer(d.shared.timeout)
	defer timer.Stop()
	select {
	case res := <-ch:
		if res.OK {
			return nil
		}
		return Rejected("stop_task_failed", res.Err)
	case <-timer.C:
		return ProtocolError("timed out stopping task")
	case <-ctx.Done():
		return ProtocolError(ctx.Err().Error())
	}
}

func (d *claudeDriver) Dispose(ctx context.Context) {
	d.shared.proc.Dispose(ctx, d.shared.core)
	d.shared.cleanupSecrets()
}

func (d *claudeDriver) SignalDispose() {
	d.shared.proc.SignalDispose(d.shared.core)
	d.shared.cleanupSecrets()
}

type streamLaunch struct {
	runtime    string
	args       []string
	initialize json.RawMessage
	secretsDir string
}

type claudeStarted struct {
	shared *claudeShared
	init   json.RawMessage
}

func buildClaudeLaunch(sessionID string, opts *SessionOptions) (streamLaunch, error) {
	args := ClaudeLaunchArgs(sessionID, opts)
	var secretsDir string
	if len(opts.McpServers) > 0 {
		dir, err := core.PrivateDir("oar-claude-")
		if err != nil {
			return streamLaunch{}, err
		}
		mcpPath, err := core.WriteSecretFile(dir, "mcp.json", McpConfig(opts.McpServers))
		if err != nil {
			_ = os.RemoveAll(dir)
			return streamLaunch{}, err
		}
		args = append(args, "--mcp-config", mcpPath)
		secretsDir = dir
	}
	return streamLaunch{
		runtime:    claudeID,
		args:       args,
		initialize: json.RawMessage(`{"subtype":"initialize","hooks":null}`),
		secretsDir: secretsDir,
	}, nil
}

func startClaudeStream(ctx context.Context, binary string, opts *SessionOptions, sc *SessionCore, launch streamLaunch) (*claudeStarted, error) {
	timeout := claudeOpenTimeout
	if opts.RequestTimeout != nil {
		timeout = *opts.RequestTimeout
	}
	shared := &claudeShared{
		core:       sc,
		proc:       core.NewChildProcess(),
		projector:  NewClaudeProjector(),
		pending:    core.NewPendingTable[claudePendingPermission](),
		asks:       make(map[string]*claudePendingAsk),
		modes:      newClaudeModes(opts.PermissionMode),
		control:    core.NewPendingRPCCalls[string, ClaudeControlResult](),
		cwd:        opts.Cwd,
		timeout:    timeout,
		secretsDir: launch.secretsDir,
	}
	var envRemove []string
	if launch.runtime == claudeID {
		envRemove = claudeParentSessionMarkers
	}
	child, err := core.SpawnLineChild(SpawnSpec{
		Label:     launch.runtime,
		Binary:    binary,
		Args:      launch.args,
		Cwd:       opts.Cwd,
		Env:       opts.Env,
		Options:   opts,
		EnvRemove: envRemove,
	}, shared.onLine, shared.onExit)
	if err != nil {
		shared.cleanupSecrets()
		return nil, err
	}
	shared.proc.Attach(child)
	if len(launch.initialize) == 0 {
		return &claudeStarted{shared: shared, init: json.RawMessage("null")}, nil
	}
	ch, cleanup, err := shared.sendControlRequest(launch.initialize)
	if err != nil {
		child.Kill(ctx)
		shared.cleanupSecrets()
		return nil, err
	}
	defer cleanup()
	timer := time.NewTimer(shared.timeout)
	defer timer.Stop()
	var initVal json.RawMessage
	select {
	case res := <-ch:
		if !res.OK {
			child.Kill(ctx)
			shared.cleanupSecrets()
			return nil, claudeOpenFailure(opts, res.Err)
		}
		initVal = res.Value
	case <-timer.C:
		child.Kill(ctx)
		shared.cleanupSecrets()
		return nil, ProtocolError(fmt.Sprintf("%s did not answer `initialize` in time", launch.runtime))
	case <-ctx.Done():
		child.Kill(context.Background())
		shared.cleanupSecrets()
		return nil, ProtocolError(ctx.Err().Error())
	}

	if opts.Resume != nil && launch.runtime == claudeID {
		baseTimeout := 5 * time.Second
		if opts.BaselineTimeout != nil {
			baseTimeout = *opts.BaselineTimeout
		}
		var baseline json.RawMessage
		if bCh, bClean, bErr := shared.sendControlRequest(struct {
			Subtype string `json:"subtype"`
		}{Subtype: "get_usage"}); bErr == nil {
			bt := time.NewTimer(baseTimeout)
			select {
			case res := <-bCh:
				if res.OK {
					baseline = res.Value
				}
			case <-bt.C:
			case <-ctx.Done():
			}
			bt.Stop()
			bClean()
		}
		if len(baseline) == 0 {
			baseline = json.RawMessage("null")
		}
		shared.core.ResumeMeter(baseline, "missing_resume_usage_fields")
	}
	return &claudeStarted{shared: shared, init: initVal}, nil
}

func claudeOpenFailure(opts *SessionOptions, message string) error {
	lowered := strings.ToLower(message)
	if opts.Resume != nil && (strings.Contains(lowered, "no conversation found") || strings.Contains(lowered, "session")) {
		return RejectedError("session_not_found: " + message)
	}
	if strings.Contains(lowered, "login") || strings.Contains(lowered, "api key") || strings.Contains(lowered, "authenticat") {
		return NotAvailableError(message)
	}
	return ProtocolError(message)
}

type wireClaudeInit struct {
	Commands []struct {
		Name         string `json:"name"`
		Description  string `json:"description"`
		ArgumentHint string `json:"argumentHint"`
	} `json:"commands"`
	Models []struct {
		Value         string  `json:"value"`
		DisplayName   string  `json:"displayName"`
		ResolvedModel *string `json:"resolvedModel"`
	} `json:"models"`
	Account json.RawMessage `json:"account"`
}

// ClaudeCommandsOf extracts SlashCommands from Claude's initialize reply.
func ClaudeCommandsOf(init json.RawMessage) []SlashCommand {
	var parsed wireClaudeInit
	if json.Unmarshal(init, &parsed) != nil {
		return nil
	}
	var out []SlashCommand
	for _, c := range parsed.Commands {
		if strings.TrimSpace(c.Name) == "" {
			continue
		}
		out = append(out, SlashCommand{
			Name:         c.Name,
			Description:  c.Description,
			ArgumentHint: c.ArgumentHint,
		})
	}
	return out
}

func claudeModelsOf(init json.RawMessage) []ModelInfo {
	var parsed wireClaudeInit
	if json.Unmarshal(init, &parsed) != nil {
		return nil
	}
	out := make([]ModelInfo, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		name := m.DisplayName
		if name == "" {
			name = m.Value
		}
		out = append(out, NewModelInfo(m.Value, name))
	}
	return out
}

func claudeResolvedModel(init json.RawMessage, requested *string) *string {
	wanted := "default"
	if requested != nil {
		wanted = *requested
	}
	var parsed wireClaudeInit
	if json.Unmarshal(init, &parsed) == nil {
		for _, m := range parsed.Models {
			if m.Value == wanted && m.ResolvedModel != nil {
				v := *m.ResolvedModel
				return &v
			}
		}
	}
	if requested != nil {
		v := *requested
		return &v
	}
	return nil
}

func openSDKStream(ctx context.Context, binary string, opts *SessionOptions, caps Capabilities, launch streamLaunch) (Session, error) {
	id := launch.runtime + "-pending"
	if opts.Resume != nil {
		id = *opts.Resume
	}
	sc, err := core.OpenSessionCore(launch.runtime, id, opts, opts.Model)
	if err != nil {
		if launch.secretsDir != "" {
			_ = os.RemoveAll(launch.secretsDir)
		}
		return nil, err
	}
	started, err := startClaudeStream(ctx, binary, opts, sc, launch)
	if err != nil {
		return nil, err
	}
	return finishClaudeOpen(started, opts, caps), nil
}

func finishClaudeOpen(started *claudeStarted, opts *SessionOptions, caps Capabilities) Session {
	shared := started.shared
	shared.core.EmitRoot(EventKind{
		Type:      EventSessionStarted,
		SessionID: shared.core.SessionID(),
		Model:     claudeResolvedModel(started.init, opts.Model),
	})
	if cmds := ClaudeCommandsOf(started.init); len(cmds) > 0 {
		shared.core.EmitRoot(EventKind{Type: EventCommandsAvailable, Commands: cmds})
	}
	shared.opened.Store(true)
	if msg, ok := shared.proc.ExitMessage(); ok {
		shared.proc.FinishExit(shared.core, msg)
	}
	return NewCoreSession(shared.core, &claudeDriver{shared: shared}, caps)
}

func (r *ClaudeRuntime) Installation(ctx context.Context) Installation {
	return core.ProbeInstallationWith(ctx, claudeID, claudeLoginCheck)
}

func (r *ClaudeRuntime) Open(ctx context.Context, opts SessionOptions) (Session, error) {
	if err := opts.Prepare(claudeID); err != nil {
		return nil, err
	}
	if opts.Resume != nil && strings.TrimSpace(*opts.Resume) == "" {
		return nil, UnsupportedError("resume", fmt.Sprintf("invalid empty Claude session id: %q", *opts.Resume))
	}
	binary, err := opts.ResolveBinary(claudeID)
	if err != nil {
		return nil, err
	}
	sessionID := uuid.NewString()
	if opts.Resume != nil {
		sessionID = *opts.Resume
	}
	sc, err := core.OpenSessionCore(claudeID, sessionID, &opts, opts.Model)
	if err != nil {
		return nil, err
	}
	launch, err := buildClaudeLaunch(sessionID, &opts)
	if err != nil {
		return nil, err
	}
	started, err := startClaudeStream(ctx, binary, &opts, sc, launch)
	if err != nil {
		return nil, err
	}
	return finishClaudeOpen(started, &opts, r.Capabilities()), nil
}

type wireClaudeRateWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    *string  `json:"resets_at"`
}

type wireClaudeUsageReply struct {
	RateLimitsAvailable *bool   `json:"rate_limits_available"`
	SubscriptionType    *string `json:"subscription_type"`
	RateLimits          *struct {
		FiveHour          *wireClaudeRateWindow `json:"five_hour"`
		SevenDay          *wireClaudeRateWindow `json:"seven_day"`
		SevenDayOAuthApps *wireClaudeRateWindow `json:"seven_day_oauth_apps"`
		SevenDayOpus      *wireClaudeRateWindow `json:"seven_day_opus"`
		SevenDaySonnet    *wireClaudeRateWindow `json:"seven_day_sonnet"`
		ExtraUsage        *struct {
			IsEnabled   *bool    `json:"is_enabled"`
			Utilization *float64 `json:"utilization"`
		} `json:"extra_usage"`
	} `json:"rate_limits"`
}

// ClaudeUsageOf projects Claude's `get_usage` reply into AccountUsage.
func ClaudeUsageOf(reply json.RawMessage, email *string) (*AccountUsage, bool) {
	var parsed wireClaudeUsageReply
	if json.Unmarshal(reply, &parsed) != nil {
		return nil, false
	}
	return claudeUsageFromReply(&parsed, email)
}

func claudeUsageFromReply(parsed *wireClaudeUsageReply, email *string) (*AccountUsage, bool) {
	if parsed.RateLimits == nil {
		return nil, false
	}
	const hourMs uint64 = 3_600_000
	const weekMs uint64 = 7 * 24 * hourMs
	var windows []UsageWindow
	add := func(label, key string, entry *wireClaudeRateWindow, durMs *uint64) {
		if entry == nil || entry.Utilization == nil {
			return
		}
		pct := *entry.Utilization
		if pct < 0.0 || pct > 100.0 {
			return
		}
		id := key
		windows = append(windows, UsageWindow{
			Label:      label,
			UsedRatio:  core.RatioFromPercent(pct),
			ResetsAt:   entry.ResetsAt,
			ID:         &id,
			DurationMs: durMs,
		})
	}
	fiveH := 5 * hourMs
	wk := weekMs
	add("Current session", "five_hour", parsed.RateLimits.FiveHour, &fiveH)
	add("Current week (all models)", "seven_day", parsed.RateLimits.SevenDay, &wk)
	add("Current week (OAuth apps)", "seven_day_oauth_apps", parsed.RateLimits.SevenDayOAuthApps, &wk)
	add("Current week (Opus)", "seven_day_opus", parsed.RateLimits.SevenDayOpus, &wk)
	add("Current week (Sonnet)", "seven_day_sonnet", parsed.RateLimits.SevenDaySonnet, &wk)

	includedExhausted := false
	for _, w := range windows {
		if w.UsedRatio >= 1.0 {
			includedExhausted = true
			break
		}
	}
	extraOpen := false
	if ex := parsed.RateLimits.ExtraUsage; ex != nil && ex.IsEnabled != nil && *ex.IsEnabled && ex.Utilization != nil {
		extraOpen = *ex.Utilization < 100.0
		id := "extra_usage"
		windows = append(windows, UsageWindow{
			Label:     "Extra usage",
			UsedRatio: *ex.Utilization / 100.0,
			ID:        &id,
		})
	}
	if len(windows) == 0 {
		return nil, false
	}
	var plan *string
	if parsed.SubscriptionType != nil {
		if trimmed := strings.TrimSpace(*parsed.SubscriptionType); trimmed != "" {
			plan = &trimmed
		}
	}
	return &AccountUsage{
		Kind:        AccountUsageAvailable,
		Plan:        plan,
		Email:       email,
		RateLimited: includedExhausted && !extraOpen,
		Windows:     windows,
	}, true
}

func (r *ClaudeRuntime) AccountUsage(ctx context.Context) (AccountUsage, error) {
	binary, err := RequireBinary(claudeID)
	if err != nil {
		return AccountUsage{}, err
	}
	help, _ := core.RunCapture(ctx, binary, []string{"--help"}, 10*time.Second)
	if !strings.Contains(help, "--safe-mode") {
		return AccountUsage{Kind: AccountUsageUnsupported, Reason: "unsupported_installation"}, nil
	}
	return readClaudeAccountUsage(ctx, binary)
}

func (r *ClaudeRuntime) ListModels(ctx context.Context) ([]ModelInfo, error) {
	binary, err := RequireBinary(claudeID)
	if err != nil {
		return nil, err
	}
	help, _ := core.RunCapture(ctx, binary, []string{"--help"}, 10*time.Second)
	if !strings.Contains(help, "--safe-mode") {
		return []ModelInfo{}, nil
	}
	return readClaudeModels(ctx, binary)
}

type wireClaudeCtrlResp struct {
	RequestID string          `json:"request_id"`
	Subtype   string          `json:"subtype"`
	Response  json.RawMessage `json:"response"`
	Error     string          `json:"error"`
}

func spawnClaudeSafeModeProbe(label, binary string) (*LineChild, <-chan wireClaudeCtrlResp, error) {
	ch := make(chan wireClaudeCtrlResp, 64)
	child, err := core.SpawnLineChild(SpawnSpec{
		Label:  label,
		Binary: binary,
		Args: []string{
			"-p",
			"--input-format", "stream-json",
			"--output-format", "stream-json",
			"--verbose",
			"--no-session-persistence",
			"--safe-mode",
		},
		Cwd:       os.TempDir(),
		EnvRemove: claudeParentSessionMarkers,
	}, func(line string) {
		var env struct {
			Type     string              `json:"type"`
			Response *wireClaudeCtrlResp `json:"response"`
		}
		if json.Unmarshal([]byte(line), &env) == nil && env.Type == "control_response" && env.Response != nil {
			select {
			case ch <- *env.Response:
			default:
			}
		}
	}, func(_ *int, _ string) {
		close(ch)
	})
	if err != nil {
		return nil, nil, err
	}
	return child, ch, nil
}

func askClaudeProbe(ctx context.Context, child *LineChild, rx <-chan wireClaudeCtrlResp, deadline time.Time, id, subtype, errMsg string) (wireClaudeCtrlResp, error) {
	err := child.WriteJSON(struct {
		Type      string `json:"type"`
		RequestID string `json:"request_id"`
		Request   struct {
			Subtype string `json:"subtype"`
		} `json:"request"`
	}{
		Type:      "control_request",
		RequestID: id,
		Request: struct {
			Subtype string `json:"subtype"`
		}{Subtype: subtype},
	})
	if err != nil {
		return wireClaudeCtrlResp{}, err
	}
	for {
		rem := time.Until(deadline)
		if rem <= 0 {
			return wireClaudeCtrlResp{}, IoError(errMsg)
		}
		timer := time.NewTimer(rem)
		select {
		case resp, ok := <-rx:
			timer.Stop()
			if !ok {
				return wireClaudeCtrlResp{}, IoError(errMsg)
			}
			if resp.RequestID == id {
				return resp, nil
			}
		case <-timer.C:
			return wireClaudeCtrlResp{}, IoError(errMsg)
		case <-ctx.Done():
			timer.Stop()
			return wireClaudeCtrlResp{}, IoError(ctx.Err().Error())
		}
	}
}

func readClaudeAccountUsage(ctx context.Context, binary string) (AccountUsage, error) {
	child, rx, err := spawnClaudeSafeModeProbe("claude-usage", binary)
	if err != nil {
		return AccountUsage{}, err
	}
	defer child.Kill(context.Background())
	deadline := time.Now().Add(30 * time.Second)
	initResp, err := askClaudeProbe(ctx, child, rx, deadline, "usage-init", "initialize", "claude did not answer the usage query in time")
	if err != nil {
		return AccountUsage{}, err
	}
	var email *string
	var initParsed wireClaudeInit
	if json.Unmarshal(initResp.Response, &initParsed) == nil && len(initParsed.Account) > 0 {
		var acct struct {
			Email *string `json:"email"`
		}
		if json.Unmarshal(initParsed.Account, &acct) == nil {
			email = acct.Email
		}
	}
	reply, err := askClaudeProbe(ctx, child, rx, deadline, "usage-read", "get_usage", "claude did not answer the usage query in time")
	if err != nil {
		return AccountUsage{}, err
	}
	if reply.Subtype != "success" {
		detail := strings.ToLower(reply.Error)
		if detail == "" {
			detail = "malformed control response"
		}
		if strings.Contains(detail, "not logged in") || strings.Contains(detail, "authentication required") || strings.Contains(detail, "/login") {
			return AccountUsage{Kind: AccountUsageReauthRequired, Reason: "not_authenticated"}, nil
		}
		if strings.Contains(detail, "unsupported") || strings.Contains(detail, "unknown control request") || strings.Contains(detail, "not supported") {
			return AccountUsage{Kind: AccountUsageUnsupported, Reason: "endpoint_unavailable"}, nil
		}
		return AccountUsage{}, ProtocolError("claude usage query failed: " + detail)
	}
	var parsed wireClaudeUsageReply
	_ = json.Unmarshal(reply.Response, &parsed)
	if parsed.RateLimitsAvailable != nil && !*parsed.RateLimitsAvailable {
		return AccountUsage{Kind: AccountUsageUnsupported, Reason: "quota_unavailable"}, nil
	}
	usage, ok := claudeUsageFromReply(&parsed, email)
	if !ok {
		return AccountUsage{}, ProtocolError("claude get_usage returned no usable windows")
	}
	return *usage, nil
}

func readClaudeModels(ctx context.Context, binary string) ([]ModelInfo, error) {
	child, rx, err := spawnClaudeSafeModeProbe("claude-models", binary)
	if err != nil {
		return nil, err
	}
	defer child.Kill(context.Background())
	deadline := time.Now().Add(30 * time.Second)
	resp, err := askClaudeProbe(ctx, child, rx, deadline, "models-init", "initialize", "claude did not answer the model query in time")
	if err != nil {
		return nil, err
	}
	return claudeModelsOf(resp.Response), nil
}

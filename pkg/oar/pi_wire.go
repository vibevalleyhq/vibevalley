package oar

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

// --- Pi RPC wire records -----------------------------------------------------

type piWireEnvelope struct {
	Type string `json:"type"`
	// response
	ID      string          `json:"id,omitempty"`
	Command string          `json:"command,omitempty"`
	Success bool            `json:"success,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
	Error   string          `json:"error,omitempty"`
	// message_update / message_end
	Usage                 *piUsage                `json:"usage,omitempty"`
	AssistantMessageEvent *piAssistantStreamEvent `json:"assistantMessageEvent,omitempty"`
	Message               *piWireMessage          `json:"message,omitempty"`
	// tool_execution_*
	ToolCallID    string          `json:"toolCallId,omitempty"`
	ToolName      string          `json:"toolName,omitempty"`
	Args          json.RawMessage `json:"args,omitempty"`
	Result        *piToolResult   `json:"result,omitempty"`
	PartialResult *piToolResult   `json:"partialResult,omitempty"`
	IsError       bool            `json:"isError,omitempty"`
	// compaction
	Reason       string  `json:"reason,omitempty"`
	TokensBefore *uint64 `json:"tokensBefore,omitempty"`
	TokensAfter  *uint64 `json:"tokensAfter,omitempty"`
	// agent_settled
	Aborted bool `json:"aborted,omitempty"`
	// extension_ui_request
	Method      string   `json:"method,omitempty"`
	Title       string   `json:"title,omitempty"`
	Options     []string `json:"options,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Prefill     string   `json:"prefill,omitempty"`
	NotifyType  string   `json:"notifyType,omitempty"`
	// notify / confirm message shares JSON key "message" when string, decoded separately via RawMessage
}

type piExtensionUIRequest struct {
	ID          string   `json:"id"`
	Method      string   `json:"method"`
	Title       string   `json:"title,omitempty"`
	Message     string   `json:"message,omitempty"`
	Options     []string `json:"options,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Prefill     string   `json:"prefill,omitempty"`
	NotifyType  string   `json:"notifyType,omitempty"`
}

type piAssistantStreamEvent struct {
	Type    string `json:"type"`
	Delta   string `json:"delta,omitempty"`
	Content string `json:"content,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Error   string `json:"error,omitempty"`
}

type piUsage struct {
	Input      uint64 `json:"input"`
	Output     uint64 `json:"output"`
	CacheRead  uint64 `json:"cacheRead"`
	CacheWrite uint64 `json:"cacheWrite"`
	Cost       *struct {
		Total float64 `json:"total"`
	} `json:"cost,omitempty"`
}

func (u *piUsage) toOarUsage() core.Usage {
	if u == nil {
		return core.Usage{}
	}
	var out core.Usage
	if u.Input > 0 {
		v := u.Input
		out.InputTokens = &v
	}
	if u.Output > 0 {
		v := u.Output
		out.OutputTokens = &v
	}
	if u.CacheRead > 0 {
		v := u.CacheRead
		out.CacheReadTokens = &v
	}
	if u.CacheWrite > 0 {
		v := u.CacheWrite
		out.CacheWriteTokens = &v
	}
	if u.Cost != nil && u.Cost.Total > 0 {
		v := u.Cost.Total
		out.CostUSD = &v
	}
	return out
}

type piWireMessage struct {
	Role         string   `json:"role"`
	StopReason   string   `json:"stopReason,omitempty"`
	ErrorMessage string   `json:"errorMessage,omitempty"`
	Usage        *piUsage `json:"usage,omitempty"`
}

type piToolResult struct {
	Content []piContentItem `json:"content,omitempty"`
}

type piContentItem struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type piModelSpec struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Provider      string `json:"provider"`
	Reasoning     bool   `json:"reasoning"`
	ContextWindow uint64 `json:"contextWindow"`
}

func (m piModelSpec) qualifiedID() string {
	id := strings.TrimSpace(m.ID)
	prov := strings.TrimSpace(m.Provider)
	if prov != "" && id != "" && !strings.Contains(id, "/") {
		return prov + "/" + id
	}
	return id
}

func (m piModelSpec) displayName() string {
	name := strings.TrimSpace(m.Name)
	if name == "" {
		name = m.ID
	}
	if prov := strings.TrimSpace(m.Provider); prov != "" {
		return fmt.Sprintf("%s (%s)", name, prov)
	}
	return name
}

type piStateData struct {
	Model         *piModelSpec `json:"model,omitempty"`
	ThinkingLevel string       `json:"thinkingLevel,omitempty"`
	SessionFile   string       `json:"sessionFile,omitempty"`
	SessionID     string       `json:"sessionId,omitempty"`
	SessionName   string       `json:"sessionName,omitempty"`
}

type piAvailableModelsData struct {
	Models []piModelSpec `json:"models"`
}

type piThinkingLevelsData struct {
	Levels []string `json:"levels"`
}

type piPromptDisposition struct {
	Disposition string `json:"disposition"`
}

type piImagePayload struct {
	Type     string `json:"type"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
}

type piPendingUI struct {
	method  string
	options []string
	prompt  core.UserQuestionPrompt
}

type piRPCResp struct {
	success bool
	data    json.RawMessage
	errMsg  string
}

// ListModels queries the installed `pi` CLI via a short-lived `pi --mode rpc --no-session`
// process for its configured models, current default model, and supported thinking levels.

// --- Inbound stdout JSONL event handling -------------------------------------

func (d *piDriver) handleLine(line string) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || trimmed[0] != '{' {
		return
	}
	var head struct {
		Type string `json:"type"`
	}
	if json.Unmarshal([]byte(trimmed), &head) != nil {
		return
	}

	switch head.Type {
	case "response":
		var env piWireEnvelope
		if json.Unmarshal([]byte(trimmed), &env) != nil || env.ID == "" {
			return
		}
		d.mu.Lock()
		ch := d.pendingRPC[env.ID]
		delete(d.pendingRPC, env.ID)
		d.mu.Unlock()
		if ch != nil {
			ch <- piRPCResp{success: env.Success, data: env.Data, errMsg: env.Error}
		}

	case "extension_ui_request":
		var req piExtensionUIRequest
		if json.Unmarshal([]byte(trimmed), &req) != nil {
			return
		}
		d.handleExtensionUIRequest(req)

	case "message_update":
		var env piWireEnvelope
		if json.Unmarshal([]byte(trimmed), &env) != nil {
			return
		}
		if env.Usage != nil {
			d.mu.Lock()
			d.turnUsage = env.Usage.toOarUsage()
			d.mu.Unlock()
		}
		if ev := env.AssistantMessageEvent; ev != nil {
			switch ev.Type {
			case "text_delta":
				if ev.Delta != "" {
					d.mu.Lock()
					d.sawDeltaInTurn = true
					d.mu.Unlock()
					d.core.EmitRoot(core.EventKind{Type: core.EventTextDelta, Text: ev.Delta})
				}
			case "thinking_delta":
				if ev.Delta != "" {
					d.core.EmitRoot(core.EventKind{Type: core.EventThinkingDelta, Text: ev.Delta})
				}
			case "error":
				if ev.Error != "" {
					d.mu.Lock()
					d.turnErrMsg = ev.Error
					d.mu.Unlock()
					d.core.EmitRoot(core.EventKind{Type: core.EventError, Message: ev.Error})
				}
			}
		}

	case "message_end":
		var env piWireEnvelope
		if json.Unmarshal([]byte(trimmed), &env) != nil || env.Message == nil {
			return
		}
		if env.Message.Role == "assistant" {
			d.mu.Lock()
			if env.Message.Usage != nil {
				d.turnUsage = env.Message.Usage.toOarUsage()
			}
			if env.Message.ErrorMessage != "" {
				d.turnErrMsg = env.Message.ErrorMessage
			}
			d.mu.Unlock()
			if env.Message.ErrorMessage != "" {
				d.core.EmitRoot(core.EventKind{Type: core.EventError, Message: env.Message.ErrorMessage})
			}
		}

	case "tool_execution_start":
		var env piWireEnvelope
		if json.Unmarshal([]byte(trimmed), &env) != nil {
			return
		}
		in := env.Args
		if len(in) == 0 {
			in = json.RawMessage(`{}`)
		}
		if p := extractPiToolFilePath(env.ToolName, in); p != "" {
			d.mu.Lock()
			d.toolFilePaths[env.ToolCallID] = p
			d.mu.Unlock()
		}
		d.core.EmitRoot(core.EventKind{
			Type:  core.EventToolCallStarted,
			ID:    env.ToolCallID,
			Name:  env.ToolName,
			Input: in,
		})

	case "tool_execution_end":
		var env piWireEnvelope
		if json.Unmarshal([]byte(trimmed), &env) != nil {
			return
		}
		outText, imgs := extractPiToolResult(env.Result)
		d.core.EmitRoot(core.EventKind{
			Type:   core.EventToolCallFinished,
			ID:     env.ToolCallID,
			OK:     !env.IsError,
			Output: outText,
		})
		if len(imgs) > 0 {
			d.core.EmitRoot(core.EventKind{
				Type:   core.EventToolImages,
				ID:     env.ToolCallID,
				Images: imgs,
			})
		}
		d.mu.Lock()
		changedPath := d.toolFilePaths[env.ToolCallID]
		delete(d.toolFilePaths, env.ToolCallID)
		d.mu.Unlock()
		if !env.IsError && changedPath != "" {
			d.core.EmitRoot(core.EventKind{
				Type:   core.EventFileChanged,
				Path:   changedPath,
				Change: core.FileModified,
			})
		}

	case "compaction_end":
		var env piWireEnvelope
		if json.Unmarshal([]byte(trimmed), &env) != nil {
			return
		}
		trigger := env.Reason
		if trigger == "" {
			trigger = "auto"
		}
		d.core.EmitRoot(core.EventKind{
			Type:         core.EventContextCompacted,
			Trigger:      trigger,
			TokensBefore: env.TokensBefore,
			TokensAfter:  env.TokensAfter,
		})

	case "agent_settled":
		var env piWireEnvelope
		if json.Unmarshal([]byte(trimmed), &env) != nil {
			return
		}
		d.mu.Lock()
		usage := d.turnUsage
		errMsg := d.turnErrMsg
		d.mu.Unlock()
		reason := core.StopCompleted
		if env.Aborted {
			reason = core.StopAborted
		} else if errMsg != "" {
			reason = core.StopError
		}
		if d.core.TurnActive() {
			d.core.EmitRoot(core.EventKind{
				Type:   core.EventTurnFinished,
				Reason: reason,
				Usage:  usage,
			})
		}
	}
}

func (d *piDriver) handleExtensionUIRequest(req piExtensionUIRequest) {
	switch req.Method {
	case "notify":
		if strings.TrimSpace(req.Message) != "" {
			d.core.EmitRoot(core.EventKind{
				Type:    core.EventHookNotice,
				Hook:    "pi:notify",
				Message: req.Message,
				Blocked: strings.EqualFold(req.NotifyType, "error"),
			})
		}
	case "setTitle":
		d.setTitle(req.Title)
	case "confirm":
		if !d.hostQuestions {
			_ = d.child.WriteJSON(struct {
				Type      string `json:"type"`
				ID        string `json:"id"`
				Cancelled bool   `json:"cancelled"`
			}{Type: "extension_ui_response", ID: req.ID, Cancelled: true})
			return
		}
		question := strings.TrimSpace(req.Message)
		if question == "" {
			question = strings.TrimSpace(req.Title)
		}
		var header *string
		if t := strings.TrimSpace(req.Title); t != "" && t != question {
			header = &t
		}
		prompt := core.UserQuestionPrompt{
			RequestID: req.ID,
			Questions: []core.UserQuestionItem{{
				ID:       "q0",
				Question: question,
				Header:   header,
				Options: []core.UserQuestionOption{
					{ID: "confirm", Label: "Confirm"},
					{ID: "decline", Label: "Cancel"},
				},
			}},
		}
		d.mu.Lock()
		d.pendingUI[req.ID] = piPendingUI{method: "confirm", prompt: core.CloneQuestionPrompt(prompt)}
		d.mu.Unlock()
		d.core.EmitRoot(core.NewQuestionRequestedEvent(prompt))
	case "select":
		if !d.hostQuestions {
			_ = d.child.WriteJSON(struct {
				Type      string `json:"type"`
				ID        string `json:"id"`
				Cancelled bool   `json:"cancelled"`
			}{Type: "extension_ui_response", ID: req.ID, Cancelled: true})
			return
		}
		opts := make([]core.UserQuestionOption, 0, len(req.Options))
		for i, label := range req.Options {
			opts = append(opts, core.UserQuestionOption{
				ID:    fmt.Sprintf("opt-%d", i),
				Label: label,
			})
		}
		prompt := core.UserQuestionPrompt{
			RequestID: req.ID,
			Questions: []core.UserQuestionItem{{
				ID:       "q0",
				Question: strings.TrimSpace(req.Title),
				Options:  opts,
			}},
		}
		d.mu.Lock()
		d.pendingUI[req.ID] = piPendingUI{method: "select", options: append([]string(nil), req.Options...), prompt: core.CloneQuestionPrompt(prompt)}
		d.mu.Unlock()
		d.core.EmitRoot(core.NewQuestionRequestedEvent(prompt))
	case "input", "editor":
		if !d.hostQuestions {
			_ = d.child.WriteJSON(struct {
				Type      string `json:"type"`
				ID        string `json:"id"`
				Cancelled bool   `json:"cancelled"`
			}{Type: "extension_ui_response", ID: req.ID, Cancelled: true})
			return
		}
		question := strings.TrimSpace(req.Title)
		if req.Placeholder != "" {
			question = question + " (" + req.Placeholder + ")"
		}
		prompt := core.UserQuestionPrompt{
			RequestID: req.ID,
			Questions: []core.UserQuestionItem{{
				ID:         "q0",
				Question:   question,
				AllowOther: true,
			}},
		}
		d.mu.Lock()
		d.pendingUI[req.ID] = piPendingUI{method: req.Method, prompt: core.CloneQuestionPrompt(prompt)}
		d.mu.Unlock()
		d.core.EmitRoot(core.NewQuestionRequestedEvent(prompt))
	}
}

func (d *piDriver) handleExit(code *int, stderr string) {
	d.cleanupSecrets()
	d.mu.Lock()
	for id, ch := range d.pendingRPC {
		ch <- piRPCResp{success: false, errMsg: "pi process exited"}
		delete(d.pendingRPC, id)
	}
	d.mu.Unlock()

	if code != nil {
		d.core.ObserveExit(*code, "", true)
	}
	var errPtr *string
	if !d.core.IsDisposed() && code != nil && *code != 0 {
		msg := fmt.Sprintf("pi exited with status %d", *code)
		if trimmed := strings.TrimSpace(stderr); trimmed != "" {
			msg = msg + ": " + trimmed
		}
		errPtr = &msg
	}
	d.core.Finish(errPtr)
}

func extractPiToolFilePath(toolName string, args json.RawMessage) string {
	switch strings.ToLower(strings.TrimSpace(toolName)) {
	case "write", "edit":
		var p struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(args, &p) == nil && strings.TrimSpace(p.Path) != "" {
			return filepath.Clean(p.Path)
		}
	}
	return ""
}

func extractPiToolResult(res *piToolResult) (string, []core.ImageData) {
	if res == nil || len(res.Content) == 0 {
		return "", nil
	}
	var parts []string
	var imgs []core.ImageData
	for _, c := range res.Content {
		switch c.Type {
		case "text":
			if c.Text != "" {
				parts = append(parts, c.Text)
			}
		case "image":
			if c.Data != "" {
				mt := c.MimeType
				if mt == "" {
					mt = "image/png"
				}
				imgs = append(imgs, core.ImageData{MediaType: mt, Data: c.Data})
			}
		}
	}
	return strings.Join(parts, "\n"), imgs
}

package oar

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"uuid"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

type claudePendingPermission struct {
	tool        string
	input       json.RawMessage
	suggestions json.RawMessage
	agentPath   []string
}

type claudePendingAsk struct {
	input     json.RawMessage
	prompt    core.UserQuestionPrompt
	agentPath []string
}

type claudeModes struct {
	current   core.PermissionMode
	afterPlan core.PermissionMode
}

func newClaudeModes(launched core.PermissionMode) claudeModes {
	eff := launched.Effective()
	after := eff
	if eff == core.PermissionPlan {
		after = core.PermissionBypass
	}
	return claudeModes{current: eff, afterPlan: after}
}

func (m *claudeModes) observe(mode core.PermissionMode) {
	m.current = mode
	if mode != core.PermissionPlan {
		m.afterPlan = mode
	}
}

type claudeShared struct {
	core               *core.SessionCore
	proc               *core.ChildProcess
	projMu             sync.Mutex
	projector          *claudeProjector
	pending            *core.PendingTable[claudePendingPermission]
	asksMu             sync.Mutex
	asks               map[string]*claudePendingAsk
	modesMu            sync.Mutex
	modes              claudeModes
	inheritPermissions bool
	hostQuestions      bool
	control            *core.PendingRPCCalls[string, claudeControlResult]
	steersMu           sync.Mutex
	steers             []string
	opened             atomic.Bool
	cwd                string
	timeout            time.Duration
	secretsMu          sync.Mutex
	secretsDir         string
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

func (s *claudeShared) child() (*core.LineChild, error) {
	return s.proc.Require(claudeID)
}

func (s *claudeShared) sendControlRequest(request any) (<-chan claudeControlResult, func(), error) {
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
		return nil, core.Rejected(code, res.Err)
	case <-timer.C:
		return nil, core.Rejected(code, "claude did not answer in time")
	case <-ctx.Done():
		return nil, core.Rejected(code, ctx.Err().Error())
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
		s.core.EmitRoot(core.EventKind{Type: core.EventSessionStarted, SessionID: meta.SessionID, Model: meta.Model})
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
	var declinedPerms []string

	s.projMu.Lock()
	outs := s.projector.Feed(raw)
	s.projMu.Unlock()

	for _, item := range outs {
		switch item.Kind {
		case claudeOutRootActivity:
			if s.opened.Load() && !s.core.TurnActive() {
				s.steersMu.Lock()
				steer := strings.Join(s.steers, "\n")
				s.steers = nil
				s.steersMu.Unlock()
				_ = s.core.BeginTurn(steer)
			}
		case claudeOutEvent:
			finished := len(item.AgentPath) == 0 && item.Event.Type == core.EventTurnFinished
			if finished {
				s.pending.Clear()
				s.asksMu.Lock()
				clear(s.asks)
				s.asksMu.Unlock()
				s.proc.OnTurnFinished()
				if s.core.RuntimeID() == "qwen" {
					s.core.Spawn(func() { s.readbackQwenContextUsage() })
				}
			}
			if item.Event.Type == core.EventPermissionModeChanged {
				s.modesMu.Lock()
				s.modes.observe(item.Event.Mode)
				s.modesMu.Unlock()
			}
			guard.Emit(item.AgentPath, item.Event)
		case claudeOutControlResponse:
			s.control.Resolve(item.RequestID, item.ControlResult)
		case claudeOutPermission:
			if s.inheritPermissions {
				declinedPerms = append(declinedPerms, item.RequestID)
				continue
			}
			s.pending.Insert(item.RequestID, claudePendingPermission{
				tool:        item.Tool,
				input:       item.Input,
				suggestions: item.Suggestions,
				agentPath:   append([]string(nil), item.AgentPath...),
			})
			guard.Emit(item.AgentPath, core.EventKind{
				Type:      core.EventPermissionRequested,
				RequestID: item.RequestID,
				Tool:      item.Tool,
				Input:     item.Input,
				Summary:   item.Summary,
			})
		case claudeOutAsk:
			if len(item.Questions) == 0 || !s.hostQuestions {
				declinedAsks = append(declinedAsks, item.RequestID)
				continue
			}
			prompt := core.UserQuestionPrompt{
				RequestID: item.RequestID,
				Questions: item.Questions,
			}
			s.asksMu.Lock()
			s.asks[item.RequestID] = &claudePendingAsk{
				input:     item.Input,
				prompt:    core.CloneQuestionPrompt(prompt),
				agentPath: append([]string(nil), item.AgentPath...),
			}
			s.asksMu.Unlock()
			guard.Emit(append([]string(nil), item.AgentPath...), core.NewQuestionRequestedEvent(prompt))
		case claudeOutPlan:
			s.pending.Insert(item.RequestID, claudePendingPermission{
				tool:      claudeExitPlan,
				input:     item.Input,
				agentPath: append([]string(nil), item.AgentPath...),
			})
			guard.Emit(item.AgentPath, core.EventKind{
				Type:      core.EventPlanProposed,
				RequestID: item.RequestID,
				Plan:      item.Plan,
			})
		case claudeOutPermissionCancelled:
			s.pending.WithdrawPermission(item.RequestID, s.core, func(p claudePendingPermission) []string {
				return p.agentPath
			}, "withdrawn by claude")
		}
	}
	guard.Close()

	for _, reqID := range declinedPerms {
		_ = s.answer(reqID, struct {
			Behavior string `json:"behavior"`
			Message  string `json:"message"`
		}{Behavior: "deny", Message: "Tool approval was auto-declined under nativePermissions=inherit."})
	}
	for _, reqID := range declinedAsks {
		msg := "The question had nothing to ask."
		if !s.hostQuestions {
			msg = "User questions are disabled for this unattended session."
		}
		err := s.answer(reqID, struct {
			Behavior string `json:"behavior"`
			Message  string `json:"message"`
		}{Behavior: "deny", Message: msg})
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
	s.control.ResolveAllWith(func(string) claudeControlResult {
		return claudeControlResult{Err: message}
	})
	s.proc.RecordExit(message)
	var sc *core.SessionCore
	if s.opened.Load() {
		sc = s.core
	}
	s.proc.FinishExit(sc, message)
}

// ClaudeUserContent encodes ContentBlocks into Claude API user message blocks.
func claudeUserContent(cwd string, content []core.ContentBlock) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, 0, len(content))
	for _, blk := range content {
		switch blk.Kind {
		case core.ContentText:
			b, _ := json.Marshal(struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{Type: "text", Text: blk.Text})
			out = append(out, b)
		case core.ContentFile:
			text, err := core.FileAsText(cwd, blk.Path, blk.Lines)
			if err != nil {
				return nil, err
			}
			b, _ := json.Marshal(struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{Type: "text", Text: text})
			out = append(out, b)
		case core.ContentImage:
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
	core.BaseDriver

	shared *claudeShared
}

func (d *claudeDriver) sendUser(content []core.ContentBlock, msgUUID string) error {
	if msgUUID == "" {
		msgUUID = uuid.New().String()
	}
	allText := true
	for _, b := range content {
		if b.Kind != core.ContentText {
			allText = false
			break
		}
	}
	var msgContent any
	if allText {
		msgContent = core.RenderText(content)
	} else {
		blocks, err := claudeUserContent(d.shared.cwd, content)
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
		UUID:            msgUUID,
		SessionID:       d.shared.core.SessionID(),
	})
}

func (d *claudeDriver) ProcessGroupID() *uint32 { return d.shared.proc.PID() }

func (d *claudeDriver) CheckContent(content []core.ContentBlock) error {
	if d.shared.core.RuntimeID() == "qwen" {
		for _, b := range content {
			if b.Kind == core.ContentImage {
				return core.Rejected(core.RejectionUnsupported, "qwen SDK channel does not accept image input")
			}
		}
	}
	_, err := claudeUserContent(d.shared.cwd, content)
	return err
}

func (d *claudeDriver) StartTurn(_ context.Context, content []core.ContentBlock) error {
	msgUUID := uuid.New().String()
	d.shared.steersMu.Lock()
	d.shared.steers = nil
	d.shared.steersMu.Unlock()
	d.shared.projMu.Lock()
	d.shared.projector.activeCommandUUID = msgUUID
	d.shared.projMu.Unlock()
	if err := d.sendUser(content, msgUUID); err != nil {
		d.shared.projMu.Lock()
		if d.shared.projector.activeCommandUUID == msgUUID {
			d.shared.projector.activeCommandUUID = ""
		}
		d.shared.projMu.Unlock()
		return err
	}
	return nil
}

func (d *claudeDriver) Steer(_ context.Context, content []core.ContentBlock) error {
	if err := d.sendUser(content, uuid.New().String()); err != nil {
		return err
	}
	d.shared.steersMu.Lock()
	d.shared.steers = append(d.shared.steers, core.RenderText(content))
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

func (d *claudeDriver) RespondPermission(_ context.Context, requestID string, decision core.PermissionDecision) error {
	pending, err := d.shared.pending.Take(requestID, claudeID)
	if err != nil {
		return err
	}
	var resp any
	switch {
	case (decision.Kind == core.DecisionAllowOnce || decision.Kind == core.DecisionAllowAlways) && pending.tool == claudeExitPlan:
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
	case decision.Kind == core.DecisionAllowOnce:
		resp = struct {
			Behavior     string          `json:"behavior"`
			UpdatedInput json.RawMessage `json:"updatedInput"`
		}{Behavior: "allow", UpdatedInput: pending.input}
	case decision.Kind == core.DecisionAllowAlways:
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

func (d *claudeDriver) AnswerQuestion(_ context.Context, requestID string, answer core.UserQuestionAnswer) (*core.UserQuestionPrompt, error) {
	d.shared.asksMu.Lock()
	ask, exists := d.shared.asks[requestID]
	if !exists {
		d.shared.asksMu.Unlock()
		return nil, core.Rejected(core.RejectionUnknownRequest, fmt.Sprintf("no question `%s` is waiting", requestID))
	}
	promptCopy := core.CloneQuestionPrompt(ask.prompt)
	if answer.Declined {
		delete(d.shared.asks, requestID)
		d.shared.asksMu.Unlock()
		msg := strings.TrimSpace(answer.Reason)
		if msg == "" {
			msg = "The user declined to answer."
		}
		return &promptCopy, d.shared.answer(requestID, struct {
			Behavior string `json:"behavior"`
			Message  string `json:"message"`
		}{Behavior: "deny", Message: msg})
	}
	allowInput, err := claudeAnsweredInput(ask.input, ask.prompt, answer)
	if err != nil {
		d.shared.asksMu.Unlock()
		return nil, err
	}
	delete(d.shared.asks, requestID)
	d.shared.asksMu.Unlock()

	return &promptCopy, d.shared.answer(requestID, struct {
		Behavior     string          `json:"behavior"`
		UpdatedInput json.RawMessage `json:"updatedInput"`
	}{Behavior: "allow", UpdatedInput: allowInput})
}

func (d *claudeDriver) SetConfig(ctx context.Context, model *string, effort *string, permissionMode *core.PermissionMode) error {
	if d.shared.core.RuntimeID() != claudeID {
		return core.UnsupportedError("set_config", fmt.Sprintf("%s takes its configuration at launch", d.shared.core.RuntimeID()))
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
		return core.UnsupportedError("compact", "Qwen has no manual compact operation")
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
		return core.Rejected("stop_task_failed", res.Err)
	case <-timer.C:
		return core.ProtocolError("timed out stopping task")
	case <-ctx.Done():
		return core.ProtocolError(ctx.Err().Error())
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

package oar

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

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

type codexPendingQuestion struct {
	nativeID json.RawMessage
	prompt   core.UserQuestionPrompt
}

type codexEarlyNotification struct {
	method string
	params json.RawMessage
	line   string
}

type codexSessionState struct {
	core               *core.SessionCore
	projMu             sync.Mutex
	projector          *CodexProjector
	threadID           string
	titleMu            sync.Mutex
	sessionTitle       *string
	turnMu             sync.Mutex
	turnID             *string
	abortWanted        atomic.Bool
	approvals          *core.PendingTable[codexPendingApproval]
	questions          *core.PendingTable[codexPendingQuestion]
	inheritPermissions bool
	hostQuestions      bool
	cwd                string
	outputSchema       json.RawMessage
	cfgMu              sync.Mutex
	model              *string
	effort             *string
	serviceTier        *string
	permissionOverride *core.PermissionMode
}

type codexSandboxPolicy struct {
	Type string `json:"type"`
}

type codexTurnStartWire struct {
	ThreadID       string              `json:"threadId"`
	Input          []json.RawMessage   `json:"input"`
	Model          *string             `json:"model,omitempty"`
	Effort         *string             `json:"effort,omitempty"`
	ServiceTier    *string             `json:"serviceTier,omitempty"`
	ApprovalPolicy *string             `json:"approvalPolicy,omitempty"`
	SandboxPolicy  *codexSandboxPolicy `json:"sandboxPolicy,omitempty"`
	OutputSchema   json.RawMessage     `json:"outputSchema,omitempty"`
}

func (s *codexSessionState) buildTurnStartWire(input []json.RawMessage) codexTurnStartWire {
	s.cfgMu.Lock()
	curModel := copyStringPtr(s.model)
	curEffort := copyStringPtr(s.effort)
	curTier := copyStringPtr(s.serviceTier)
	var curPerm *core.PermissionMode
	if s.permissionOverride != nil {
		pm := *s.permissionOverride
		curPerm = &pm
	}
	s.cfgMu.Unlock()

	params := codexTurnStartWire{
		ThreadID:    s.threadID,
		Input:       input,
		Model:       curModel,
		Effort:      curEffort,
		ServiceTier: curTier,
	}
	if curPerm != nil {
		approval, sandboxType := CodexTurnPolicy(*curPerm)
		params.ApprovalPolicy = &approval
		params.SandboxPolicy = &codexSandboxPolicy{Type: sandboxType}
	}
	if len(bytes.TrimSpace(s.outputSchema)) > 0 && !bytes.Equal(bytes.TrimSpace(s.outputSchema), []byte("null")) {
		params.OutputSchema = s.outputSchema
	}
	return params
}

type codexShared struct {
	proc      *core.ChildProcess
	calls     *core.PendingRPCCalls[string, codexRPCOutcome]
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

func (s *codexShared) child() (*core.LineChild, error) {
	return s.proc.Require(codexID)
}

func (s *codexShared) sendRequest(method string, params any) (<-chan codexRPCOutcome, func(), error) {
	id := s.calls.NextSeq()
	ch, cleanup := s.calls.Register(core.NumericJSONRPCIDKey(id))
	child, err := s.child()
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	err = child.WriteJSON(core.JSONRPCRequest{
		ID:     id,
		Method: method,
		Params: params,
	})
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
		return nil, core.ProtocolError(fmt.Sprintf("codex %s: %s", method, res.err))
	case <-timer.C:
		return nil, core.ProtocolError(fmt.Sprintf("codex did not answer %s in time", method))
	case <-ctx.Done():
		return nil, core.ProtocolError(ctx.Err().Error())
	}
}

func (s *codexShared) notify(method string, params any) error {
	child, err := s.child()
	if err != nil {
		return err
	}
	return child.WriteJSON(core.JSONRPCNotification{
		Method: method,
		Params: params,
	})
}

func (s *codexShared) replyOK(id json.RawMessage, result any) {
	child, err := s.child()
	if err != nil {
		slog.Warn("codex JSON-RPC reply dropped: child process unavailable", "request_id", string(id), "error", err)
		return
	}
	if result == nil {
		result = json.RawMessage("null")
	}
	if err := child.WriteJSON(core.JSONRPCResponse{
		ID:     id,
		Result: result,
	}); err != nil {
		slog.Error("codex JSON-RPC reply write failed", "request_id", string(id), "error", err)
	}
}

func (s *codexShared) replyErr(id json.RawMessage, code int64, msg string) {
	child, err := s.child()
	if err != nil {
		slog.Warn("codex JSON-RPC reply dropped: child process unavailable", "request_id", string(id), "error", err)
		return
	}
	if err := child.WriteJSON(core.JSONRPCResponse{
		ID:    id,
		Error: &core.JSONRPCError{Code: code, Message: msg},
	}); err != nil {
		slog.Error("codex JSON-RPC reply write failed", "request_id", string(id), "error", err)
	}
}

func (s *codexShared) interrupt(sess *codexSessionState, turnID string) {
	id := s.calls.NextSeq()
	child, err := s.child()
	if err == nil {
		err = child.WriteJSON(core.JSONRPCRequest{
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
	env, err := core.DecodeJSONRPCEnvelope(raw)
	if err != nil {
		return
	}
	switch {
	case env.IsResponse():
		key := core.CanonicalJSONRPCIDKey(env.ID)
		if key == "" {
			return
		}
		var out codexRPCOutcome
		if rpcErr := env.DecodeError(); rpcErr != nil {
			out = codexRPCOutcome{ok: false, err: rpcErr.Message}
		} else {
			out = codexRPCOutcome{ok: true, value: env.ResultOrNull()}
		}
		s.calls.Resolve(key, out)
	case env.IsRequest():
		s.onServerRequest(env.Method, env.ID, env.ParamsOrNull())
	case env.IsNotification():
		params := env.ParamsOrNull()
		s.sessionMu.Lock()
		sess := s.session
		if sess == nil {
			s.early = append(s.early, codexEarlyNotification{method: env.Method, params: params, line: line})
			s.sessionMu.Unlock()
			return
		}
		s.sessionMu.Unlock()
		s.onNotification(sess, env.Method, params, line)
	}
}

func (s *codexShared) onNotification(sess *codexSessionState, method string, params json.RawMessage, line string) {
	sess.projMu.Lock()
	projected, keep := sess.projector.project(method, params)
	path := sess.projector.Path(params)
	if keep {
		for _, item := range projected {
			if item.Kind.Type == core.EventSubagentSpawned {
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
		if len(ev.Path) == 0 && ev.Kind.Type == core.EventTurnFinished {
			sess.turnMu.Lock()
			sess.turnID = nil
			sess.turnMu.Unlock()
			sess.abortWanted.Store(false)
			s.proc.OnTurnFinished()
			sess.approvals.Clear()
			sess.questions.Clear()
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
		if sess.inheritPermissions {
			s.replyOK(id, CodexDecisionReply(method, params, core.Deny(nil)))
			return
		}
		reqID := jsonIDToString(id)
		sess.approvals.Insert(reqID, codexPendingApproval{
			nativeID: append(json.RawMessage(nil), id...),
			method:   method,
			params:   append(json.RawMessage(nil), params...),
		})
		sess.core.Emit(req.AgentPath, core.EventKind{
			Type:      core.EventPermissionRequested,
			RequestID: reqID,
			Tool:      req.Tool,
			Input:     req.Input,
			Summary:   req.Summary,
		})
	case CodexReqQuestion:
		if len(req.Questions) == 0 || !sess.hostQuestions {
			type emptyAnswerItem struct {
				Answers []string `json:"answers"`
			}
			s.replyOK(id, struct {
				Answers map[string]emptyAnswerItem `json:"answers"`
			}{Answers: map[string]emptyAnswerItem{}})
			return
		}
		reqID := jsonIDToString(id)
		prompt := core.UserQuestionPrompt{
			RequestID: reqID,
			Questions: req.Questions,
		}
		sess.questions.Insert(reqID, codexPendingQuestion{
			nativeID: append(json.RawMessage(nil), id...),
			prompt:   core.CloneQuestionPrompt(prompt),
		})
		sess.core.Emit(req.AgentPath, core.NewQuestionRequestedEvent(prompt))
	default:
		s.replyErr(id, -32601, "method not found")
	}
}

func (s *codexShared) onExit(code *int, stderr string) {
	msg := core.FormatExitMessage("codex app-server", code, stderr)
	s.calls.ResolveAllWith(func(string) codexRPCOutcome {
		return codexRPCOutcome{ok: false, err: msg}
	})
	s.proc.RecordExit(msg)
	var sc *core.SessionCore
	if sess := s.getSession(); sess != nil {
		sc = sess.core
	}
	s.proc.FinishExit(sc, msg)
}

func codexUserInput(cwd string, content []core.ContentBlock) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, 0, len(content))
	for _, blk := range content {
		switch blk.Kind {
		case core.ContentText:
			out = append(out, mustMarshalRaw(struct {
				Type         string   `json:"type"`
				Text         string   `json:"text"`
				TextElements []string `json:"text_elements"`
			}{Type: "text", Text: blk.Text, TextElements: []string{}}))
		case core.ContentFile:
			text, err := core.FileAsText(cwd, blk.Path, blk.Lines)
			if err != nil {
				return nil, err
			}
			out = append(out, mustMarshalRaw(struct {
				Type         string   `json:"type"`
				Text         string   `json:"text"`
				TextElements []string `json:"text_elements"`
			}{Type: "text", Text: text, TextElements: []string{}}))
		case core.ContentImage:
			full := core.AbsolutePath(cwd, blk.Path)
			info, err := os.Stat(full)
			if err != nil || info.IsDir() {
				return nil, core.Rejected(core.RejectionUnsupported, fmt.Sprintf("%s is not a file", full))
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
	core.BaseDriver

	shared *codexShared
}

func (d *codexDriver) sess() *codexSessionState { return d.shared.getSession() }

func (d *codexDriver) ProcessGroupID() *uint32 { return d.shared.proc.PID() }

func (d *codexDriver) ReadSubagent(ctx context.Context, threadID string, turnID *string) (core.SubagentSnapshot, error) {
	reply, err := d.shared.call(ctx, "thread/read", struct {
		ThreadID     string `json:"threadId"`
		IncludeTurns bool   `json:"includeTurns"`
	}{ThreadID: threadID, IncludeTurns: turnID != nil})
	if err != nil {
		return core.SubagentSnapshot{}, err
	}
	return CodexReadSubagentSnapshot(reply, threadID, turnID)
}

func (d *codexDriver) SessionTitle() *string {
	s := d.sess()
	s.titleMu.Lock()
	defer s.titleMu.Unlock()
	return copyStringPtr(s.sessionTitle)
}

func (d *codexDriver) CheckContent(content []core.ContentBlock) error {
	_, err := codexUserInput(d.sess().cwd, content)
	return err
}

func (d *codexDriver) StartTurn(_ context.Context, content []core.ContentBlock) error {
	sess := d.sess()
	input, err := codexUserInput(sess.cwd, content)
	if err != nil {
		return err
	}
	params := sess.buildTurnStartWire(input)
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
			sess.core.EmitRoot(core.EventKind{Type: core.EventError, Message: "codex refused the turn: " + res.err})
			sess.core.EmitRoot(core.EventKind{Type: core.EventTurnFinished, Reason: core.StopError})
		}
	})
	return nil
}

func (d *codexDriver) Steer(_ context.Context, content []core.ContentBlock) error {
	sess := d.sess()
	sess.turnMu.Lock()
	tid := copyStringPtr(sess.turnID)
	sess.turnMu.Unlock()
	if tid == nil {
		return core.Rejected(core.RejectionNoActiveTurn, "codex has not reported the running turn's id yet")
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
			sess.core.EmitRoot(core.EventKind{Type: core.EventError, Message: "codex refused the steer: " + res.err})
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

func (d *codexDriver) RespondPermission(_ context.Context, requestID string, decision core.PermissionDecision) error {
	pending, err := d.sess().approvals.Take(requestID, codexID)
	if err != nil {
		return err
	}
	d.shared.replyOK(pending.nativeID, CodexDecisionReply(pending.method, pending.params, decision))
	return nil
}

func (d *codexDriver) AnswerQuestion(_ context.Context, requestID string, answer core.UserQuestionAnswer) (*core.UserQuestionPrompt, error) {
	sess := d.sess()
	var pending codexPendingQuestion
	type wireItem struct {
		Answers []string `json:"answers"`
	}
	answersMap := make(map[string]wireItem)

	err := sess.questions.WithLock(func(entries map[string]codexPendingQuestion) error {
		cur, ok := entries[requestID]
		if !ok {
			return core.Rejected(core.RejectionUnknownRequest, fmt.Sprintf("codex question `%s` is no longer waiting", requestID))
		}
		if !answer.Declined {
			for _, q := range cur.prompt.Questions {
				itemAns, hasAns := cur.prompt.LookupItemAnswer(q)(answer)
				if !hasAns {
					continue
				}
				vals, vErr := core.FormatQuestionItemValues(q, itemAns)
				if vErr != nil {
					return vErr
				}
				answersMap[q.ID] = wireItem{Answers: vals}
			}
		}
		delete(entries, requestID)
		pending = cur
		return nil
	})
	if err != nil {
		return nil, err
	}
	promptCopy := core.CloneQuestionPrompt(pending.prompt)
	d.shared.replyOK(pending.nativeID, struct {
		Answers map[string]wireItem `json:"answers"`
	}{Answers: answersMap})
	return &promptCopy, nil
}

func (d *codexDriver) Compact(ctx context.Context) error {
	_, err := d.shared.call(ctx, "thread/compact/start", struct {
		ThreadID string `json:"threadId"`
	}{ThreadID: d.sess().threadID})
	return err
}

func (d *codexDriver) SetConfig(_ context.Context, model *string, effort *string, permissionMode *core.PermissionMode) error {
	sess := d.sess()
	if sess == nil {
		return core.IoError("codex session is not initialized")
	}
	sess.cfgMu.Lock()
	if model != nil {
		sess.model = trimNonEmptyPtr(model)
	}
	if effort != nil {
		sess.effort = trimNonEmptyPtr(effort)
	}
	if permissionMode != nil {
		pm := *permissionMode
		sess.permissionOverride = &pm
	}
	sess.cfgMu.Unlock()
	return nil
}

func (d *codexDriver) Dispose(ctx context.Context) {
	d.shared.proc.Dispose(ctx, d.sess().core)
}

func (d *codexDriver) SignalDispose() {
	d.shared.proc.SignalDispose(d.sess().core)
}

func connectCodex(ctx context.Context, binary, cwd string, opts *core.SessionOptions) (*codexShared, error) {
	timeout := codexRPCTimeout
	if opts != nil && opts.RequestTimeout != nil {
		timeout = *opts.RequestTimeout
	}
	shared := &codexShared{
		proc:    core.NewChildProcess(),
		calls:   core.NewPendingRPCCalls[string, codexRPCOutcome](),
		timeout: timeout,
	}
	var env []core.EnvVar
	if opts != nil {
		env = opts.Env
	}
	child, err := core.SpawnLineChild(core.SpawnSpec{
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

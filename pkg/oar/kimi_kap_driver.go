package oar

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

func bootKimiKapProcess(ctx context.Context, binary string, opts core.SessionOptions) (kapBootInfo, *core.ChildProcess, *core.LineChild, error) {
	args := append([]string{"web", "--json", "--host", "127.0.0.1", "--port", "0"}, opts.LaunchArgs...)
	type bootOutcome struct {
		info kapBootInfo
		err  error
	}
	bootCh := make(chan bootOutcome, 1)
	var bootOnce sync.Once
	proc := core.NewChildProcess()

	child, err := core.SpawnLineChild(core.SpawnSpec{
		Label:   "kimi-kap",
		Binary:  binary,
		Args:    args,
		Cwd:     opts.Cwd,
		Env:     opts.Env,
		Options: &opts,
	}, func(line string) {
		if info, ok := parseKimiKapBootLine(line); ok {
			bootOnce.Do(func() {
				bootCh <- bootOutcome{info: info}
			})
		}
	}, func(code *int, stderr string) {
		bootOnce.Do(func() {
			bootCh <- bootOutcome{err: core.ProtocolError(core.FormatExitMessage("kimi web", code, stderr))}
		})
	})
	if err != nil {
		return kapBootInfo{}, nil, nil, err
	}
	proc.Attach(child)

	bTimer := time.NewTimer(kapBootTimeout)
	defer bTimer.Stop()
	select {
	case out := <-bootCh:
		if out.err != nil {
			child.Kill(context.Background())
			return kapBootInfo{}, nil, nil, out.err
		}
		return out.info, proc, child, nil
	case <-bTimer.C:
		child.Kill(context.Background())
		return kapBootInfo{}, nil, nil, core.ProtocolError("Kimi KAP server did not become ready in time")
	case <-ctx.Done():
		child.Kill(context.Background())
		return kapBootInfo{}, nil, nil, core.IoError(ctx.Err().Error())
	}
}

func listKimiKapModels(ctx context.Context, binary string) ([]core.ModelInfo, error) {
	boot, _, child, err := bootKimiKapProcess(ctx, binary, core.SessionOptions{Cwd: os.TempDir()})
	if err != nil {
		return nil, err
	}
	defer func() {
		_, _ = kapHTTPRequest(context.Background(), boot.Origin, boot.Token, http.MethodPost, "/shutdown", struct{}{})
		child.Kill(context.Background())
	}()

	data, err := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Models []struct {
			ID                    string   `json:"id"`
			Name                  string   `json:"name"`
			IsDefault             bool     `json:"is_default"`
			ThinkingEfforts       []string `json:"thinking_efforts"`
			DefaultThinkingEffort string   `json:"default_thinking_effort"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, core.ProtocolError("Kimi KAP /models returned invalid JSON: " + err.Error())
	}
	out := make([]core.ModelInfo, 0, len(payload.Models))
	for _, m := range payload.Models {
		if strings.TrimSpace(m.ID) == "" {
			continue
		}
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = m.ID
		}
		info := core.NewModelInfo(m.ID, name)
		info.IsDefault = m.IsDefault
		if len(m.ThinkingEfforts) > 0 {
			info.EffortLevels = append([]string(nil), m.ThinkingEfforts...)
		}
		if def := strings.TrimSpace(m.DefaultThinkingEffort); def != "" {
			info.DefaultEffort = &def
		}
		out = append(out, info)
	}
	return out, nil
}

func openKimiKapSession(ctx context.Context, binary string, opts core.SessionOptions) (core.Session, error) {
	if opts.Resume != nil && len(opts.AdditionalDirectories) > 0 {
		return nil, core.UnsupportedError("additional_directories", "kimi applies additionalDirectories only when creating a session")
	}
	if err := checkKimiKapLaunchArgs(opts.LaunchArgs); err != nil {
		return nil, err
	}

	boot, proc, child, err := bootKimiKapProcess(ctx, binary, opts)
	if err != nil {
		return nil, err
	}

	cleanupOnFail := func(ws *kapSocket, wsID string) {
		if ws != nil {
			ws.close()
		}
		if wsID != "" {
			_, _ = kapHTTPRequest(context.Background(), boot.Origin, boot.Token, http.MethodDelete, "/workspaces/"+url.PathEscape(wsID), nil)
		}
		_, _ = kapHTTPRequest(context.Background(), boot.Origin, boot.Token, http.MethodPost, "/shutdown", struct{}{})
		child.Kill(context.Background())
	}

	metaData, err := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodGet, "/meta", nil)
	if err != nil {
		cleanupOnFail(nil, "")
		return nil, err
	}
	if !hasRequiredKapCapabilities(metaData) {
		cleanupOnFail(nil, "")
		return nil, core.NotAvailableError("requires kimi >= 2.7.3 with full KAP WebSocket capabilities")
	}
	authData, err := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodGet, "/auth", nil)
	if err != nil {
		cleanupOnFail(nil, "")
		return nil, err
	}
	var authState struct {
		Authenticated *bool  `json:"authenticated"`
		Status        string `json:"status"`
	}
	_ = json.Unmarshal(authData, &authState)
	if (authState.Authenticated != nil && !*authState.Authenticated) || authState.Status == "unauthenticated" {
		cleanupOnFail(nil, "")
		return nil, core.NotAvailableError("Kimi is not authenticated; run `kimi login` first")
	}

	var workspaceID string
	if len(opts.AdditionalDirectories) > 0 {
		wsData, wsErr := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodPost, "/workspaces", struct {
			Root           string   `json:"root"`
			AdditionalDirs []string `json:"additional_dirs"`
		}{Root: opts.Cwd, AdditionalDirs: opts.AdditionalDirectories})
		if wsErr != nil {
			cleanupOnFail(nil, "")
			return nil, wsErr
		}
		var wsResp struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(wsData, &wsResp)
		workspaceID = wsResp.ID
	}

	permMode := "yolo"
	if opts.InheritsNativePermissions() {
		permMode = "default"
	} else {
		switch opts.PermissionMode.Effective() {
		case core.PermissionPlan:
			permMode = "plan"
		case core.PermissionAsk, core.PermissionAcceptEdits:
			permMode = "default"
		}
	}
	agentCfg := struct {
		PermissionMode string  `json:"permission_mode"`
		Model          *string `json:"model,omitempty"`
		Thinking       *string `json:"thinking,omitempty"`
	}{
		PermissionMode: permMode,
		Model:          opts.Model,
		Thinking:       opts.Effort,
	}
	mcpMap := toKapMcpServers(opts.McpServers)

	var sessionID string
	if opts.Resume == nil {
		createBody := struct {
			Cwd                string                     `json:"cwd,omitempty"`
			WorkspaceID        string                     `json:"workspace_id,omitempty"`
			AgentConfig        any                        `json:"agent_config"`
			McpServers         map[string]json.RawMessage `json:"mcp_servers,omitempty"`
			AppendSystemPrompt *string                    `json:"append_system_prompt,omitempty"`
		}{
			AgentConfig:        agentCfg,
			McpServers:         mcpMap,
			AppendSystemPrompt: opts.AppendSystemPrompt,
		}
		if workspaceID != "" {
			createBody.WorkspaceID = workspaceID
		} else {
			createBody.Cwd = opts.Cwd
		}
		sessData, sErr := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodPost, "/sessions", createBody)
		if sErr != nil {
			cleanupOnFail(nil, workspaceID)
			return nil, sErr
		}
		var created struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(sessData, &created)
		sessionID = created.ID
	} else {
		resumeID := strings.TrimSpace(*opts.Resume)
		existingData, gErr := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodGet, "/sessions/"+url.PathEscape(resumeID), nil)
		if gErr != nil {
			cleanupOnFail(nil, workspaceID)
			return nil, core.RejectedError("session_not_found: " + gErr.Error())
		}
		var existing struct {
			Cwd string `json:"cwd"`
		}
		_ = json.Unmarshal(existingData, &existing)
		if existing.Cwd != "" && existing.Cwd != opts.Cwd {
			cleanupOnFail(nil, workspaceID)
			return nil, core.UnsupportedError("cwd", fmt.Sprintf("session %s belongs to cwd %s, got %s", resumeID, existing.Cwd, opts.Cwd))
		}
		resumeBody := struct {
			AgentConfig        any                        `json:"agent_config"`
			McpServers         map[string]json.RawMessage `json:"mcp_servers,omitempty"`
			AppendSystemPrompt *string                    `json:"append_system_prompt,omitempty"`
		}{
			AgentConfig:        agentCfg,
			McpServers:         mcpMap,
			AppendSystemPrompt: opts.AppendSystemPrompt,
		}
		_, rErr := kapHTTPRequest(ctx, boot.Origin, boot.Token, http.MethodPost, "/sessions/"+url.PathEscape(resumeID)+":resume", resumeBody)
		if rErr != nil {
			cleanupOnFail(nil, workspaceID)
			return nil, rErr
		}
		sessionID = resumeID
	}
	if sessionID == "" {
		cleanupOnFail(nil, workspaceID)
		return nil, core.ProtocolError("Kimi KAP returned no session id")
	}

	sc, err := core.OpenSessionCore(kimiRuntimeID, sessionID, &opts, opts.Model)
	if err != nil {
		cleanupOnFail(nil, workspaceID)
		return nil, err
	}

	drv := &kapDriver{
		core:               sc,
		proc:               proc,
		origin:             boot.Origin,
		token:              boot.Token,
		sessionID:          sessionID,
		workspaceID:        workspaceID,
		cwd:                opts.Cwd,
		permissionMode:     opts.PermissionMode.Effective(),
		inheritPermissions: opts.InheritsNativePermissions(),
		hostQuestions:      opts.HostsUserQuestions(),
		projector:          newKapProjector(),
		interactions:       make(map[string]kapPendingInteraction),
	}

	agentReady := make(chan *string, 1)
	turnsReady := make(chan error, 1)
	var sawAgent, sawTurns atomic.Bool

	ws, err := connectKapSocket(ctx, boot.WSURL, boot.Token, func(rawLine string, frame map[string]json.RawMessage) {
		frameType, _ := kapStr(frame["type"])
		agentID, hasAgent := kapStr(frame["agent_id"])
		isMain := !hasAgent || agentID == "" || agentID == "main"
		if isMain && frameType == "agent" && sawAgent.CompareAndSwap(false, true) {
			var mPtr *string
			if m, okM := kapStr(frame["model"]); okM && m != "" {
				mPtr = &m
			}
			agentReady <- mPtr
		}
		if isMain && (frameType == "turns" || frameType == "turns.failed") && sawTurns.CompareAndSwap(false, true) {
			if frameType == "turns.failed" {
				msg, _ := kapStr(frame["msg"])
				if msg == "" {
					msg = "failed to load initial Kimi KAP turns"
				}
				turnsReady <- core.ProtocolError(msg)
			} else {
				turnsReady <- nil
			}
		}
		drv.onFrame(rawLine, frame)
	}, func() {
		if !drv.disposing.Load() {
			msg := "Kimi KAP WebSocket closed unexpectedly"
			sc.Finish(&msg)
			child.SignalKill()
		}
	})
	if err != nil {
		cleanupOnFail(nil, workspaceID)
		return nil, err
	}
	drv.socket = ws

	subPayload := map[string]json.RawMessage{
		"type":       mustMarshalRaw("subscribe"),
		"session_id": mustMarshalRaw(sessionID),
		"agent_ids":  mustMarshalRaw([]string{"main"}),
	}
	if _, err := ws.command(ctx, subPayload); err != nil {
		cleanupOnFail(ws, workspaceID)
		return nil, err
	}

	subTimer := time.NewTimer(kapSubscribeBudget)
	defer subTimer.Stop()
	var confirmedModel *string
	select {
	case confirmedModel = <-agentReady:
	case <-subTimer.C:
		cleanupOnFail(ws, workspaceID)
		return nil, core.ProtocolError("timed out waiting for initial Kimi KAP agent snapshot")
	case <-ctx.Done():
		cleanupOnFail(ws, workspaceID)
		return nil, core.IoError(ctx.Err().Error())
	}
	select {
	case tErr := <-turnsReady:
		if tErr != nil {
			cleanupOnFail(ws, workspaceID)
			return nil, tErr
		}
	case <-subTimer.C:
		cleanupOnFail(ws, workspaceID)
		return nil, core.ProtocolError("timed out waiting for initial Kimi KAP turns boundary")
	case <-ctx.Done():
		cleanupOnFail(ws, workspaceID)
		return nil, core.IoError(ctx.Err().Error())
	}

	if confirmedModel == nil {
		confirmedModel = opts.Model
	}
	sc.EmitRoot(core.EventKind{
		Type:      core.EventSessionStarted,
		SessionID: sessionID,
		Model:     confirmedModel,
	})
	drv.opened.Store(true)

	kapCaps := core.Capabilities{
		Resume:             true,
		Steer:              true,
		Queue:              true,
		QueueDurable:       false,
		PermissionRequests: true,
		ModelSelection:     true,
		Subagents:          true,
		Attribution:        core.AttributionAttributed,
		Images:             true,
		Usage:              true,
	}
	cs := core.NewCoreSession(sc, drv, kapCaps)
	cs.ApplySessionOptions(&opts)
	return cs, nil
}

type kapDriver struct {
	core.BaseDriver

	core               *core.SessionCore
	proc               *core.ChildProcess
	socket             *kapSocket
	origin             string
	token              string
	sessionID          string
	workspaceID        string
	cwd                string
	permissionMode     core.PermissionMode
	inheritPermissions bool
	hostQuestions      bool

	projMu       sync.Mutex
	projector    *kapProjector
	interMu      sync.Mutex
	interactions map[string]kapPendingInteraction

	opened    atomic.Bool
	disposing atomic.Bool
}

func (d *kapDriver) ProcessGroupID() *uint32 {
	return d.proc.PID()
}

func (d *kapDriver) CheckContent(content []core.ContentBlock) error {
	_, err := buildKapContent(d.cwd, content)
	return err
}

func (d *kapDriver) StartTurn(ctx context.Context, content []core.ContentBlock) error {
	parts, err := buildKapContent(d.cwd, content)
	if err != nil {
		return err
	}
	promptID := d.core.InputID()
	if promptID == "" {
		promptID = uuid.New().String()
	}
	_, err = kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost,
		"/sessions/"+url.PathEscape(d.sessionID)+"/prompts",
		struct {
			PromptID string            `json:"prompt_id"`
			Content  []json.RawMessage `json:"content"`
		}{PromptID: promptID, Content: parts},
	)
	return err
}

func (d *kapDriver) Steer(ctx context.Context, content []core.ContentBlock) error {
	parts, err := buildKapContent(d.cwd, content)
	if err != nil {
		return err
	}
	promptID := uuid.New().String()
	_, err = kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost,
		"/sessions/"+url.PathEscape(d.sessionID)+"/steer",
		struct {
			PromptID string            `json:"prompt_id"`
			Content  []json.RawMessage `json:"content"`
		}{PromptID: promptID, Content: parts},
	)
	return err
}

func (d *kapDriver) Abort(ctx context.Context) error {
	d.projMu.Lock()
	d.projector.AbortRequested = true
	d.projMu.Unlock()
	data, err := kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost,
		"/sessions/"+url.PathEscape(d.sessionID)+":cancel", struct{}{})
	if err != nil {
		return err
	}
	var res struct {
		Cancelled *bool `json:"cancelled"`
	}
	_ = json.Unmarshal(data, &res)
	if res.Cancelled != nil && !*res.Cancelled {
		return core.Rejected(core.RejectionNoActiveTurn, "Kimi reported no active turn to cancel")
	}
	return nil
}

func (d *kapDriver) Compact(ctx context.Context) error {
	_, err := kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost,
		"/sessions/"+url.PathEscape(d.sessionID)+":compact", struct{}{})
	return err
}

func (d *kapDriver) StopTask(ctx context.Context, id string) error {
	d.projMu.Lock()
	agentID := d.projector.TaskAgent(id)
	d.projMu.Unlock()
	_, err := d.socket.command(ctx, map[string]json.RawMessage{
		"type":       mustMarshalRaw("task.stop"),
		"session_id": mustMarshalRaw(d.sessionID),
		"agent_id":   mustMarshalRaw(agentID),
		"task_id":    mustMarshalRaw(id),
	})
	if err != nil {
		return core.Rejected(core.RejectionRuntimeRefused, err.Error())
	}
	return nil
}

func (d *kapDriver) RespondPermission(ctx context.Context, requestID string, decision core.PermissionDecision) error {
	d.interMu.Lock()
	_, ok := d.interactions[requestID]
	delete(d.interactions, requestID)
	d.interMu.Unlock()
	if !ok {
		return core.Rejected(core.RejectionUnknownRequest, "interaction is no longer pending")
	}
	decStr := "denied"
	if decision.Kind == core.DecisionAllowOnce || decision.Kind == core.DecisionAllowAlways {
		decStr = "approved"
	}
	_, err := kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost,
		"/sessions/"+url.PathEscape(d.sessionID)+"/interactions/"+url.PathEscape(requestID),
		struct {
			Kind     string `json:"kind"`
			Decision string `json:"decision"`
		}{Kind: "approval", Decision: decStr},
	)
	return err
}

func (d *kapDriver) AnswerQuestion(ctx context.Context, requestID string, answer core.UserQuestionAnswer) (*core.UserQuestionPrompt, error) {
	d.interMu.Lock()
	entry, ok := d.interactions[requestID]
	if !ok {
		d.interMu.Unlock()
		return nil, core.Rejected(core.RejectionUnknownRequest, "interaction is no longer pending")
	}
	promptCopy := core.CloneQuestionPrompt(entry.prompt)
	var payload any
	if answer.Declined {
		delete(d.interactions, requestID)
		d.interMu.Unlock()
		payload = struct {
			Kind      string `json:"kind"`
			Dismissed bool   `json:"dismissed"`
		}{Kind: "question", Dismissed: true}
	} else {
		var ansStr string
		if len(entry.prompt.Questions) > 0 {
			q0 := entry.prompt.Questions[0]
			if itemAns, hasAns := entry.prompt.LookupItemAnswer(q0)(answer); hasAns {
				formatted, fErr := core.FormatQuestionItemText(q0, itemAns)
				if fErr != nil {
					d.interMu.Unlock()
					return nil, fErr
				}
				ansStr = formatted
			}
		}
		delete(d.interactions, requestID)
		d.interMu.Unlock()
		payload = struct {
			Kind   string `json:"kind"`
			Answer string `json:"answer"`
		}{Kind: "question", Answer: ansStr}
	}
	_, err := kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost,
		"/sessions/"+url.PathEscape(d.sessionID)+"/interactions/"+url.PathEscape(requestID),
		payload,
	)
	if err != nil {
		return nil, err
	}
	return &promptCopy, nil
}

func (d *kapDriver) Dispose(ctx context.Context) {
	if !d.disposing.CompareAndSwap(false, true) {
		return
	}
	if d.socket != nil {
		d.socket.close()
	}
	if d.workspaceID != "" {
		_, _ = kapHTTPRequest(ctx, d.origin, d.token, http.MethodDelete, "/workspaces/"+url.PathEscape(d.workspaceID), nil)
	}
	_, _ = kapHTTPRequest(ctx, d.origin, d.token, http.MethodPost, "/shutdown", struct{}{})
	d.proc.Dispose(ctx, d.core)
}

func (d *kapDriver) SignalDispose() {
	d.disposing.Store(true)
	if d.socket != nil {
		d.socket.close()
	}
	d.proc.SignalDispose(d.core)
}

func (d *kapDriver) onFrame(rawLine string, frame map[string]json.RawMessage) {
	d.projMu.Lock()
	res := d.projector.FeedWithPolicy(frame, d.permissionMode, d.inheritPermissions, d.hostQuestions)
	d.projMu.Unlock()

	if len(res.SubscribeAgents) > 0 && d.socket != nil && !d.socket.closed.Load() {
		agents := append([]string(nil), res.SubscribeAgents...)
		d.core.Spawn(func() {
			_, _ = d.socket.command(context.Background(), map[string]json.RawMessage{
				"type":       mustMarshalRaw("subscribe"),
				"session_id": mustMarshalRaw(d.sessionID),
				"agent_ids":  mustMarshalRaw(agents),
			})
		})
	}
	if res.ContextWindow != nil {
		d.core.UpdateContextWindow(res.ContextWindow[0], res.ContextWindow[1])
	}
	if res.AutoApproveID != "" {
		interID := res.AutoApproveID
		d.core.Spawn(func() {
			_, _ = kapHTTPRequest(context.Background(), d.origin, d.token, http.MethodPost,
				"/sessions/"+url.PathEscape(d.sessionID)+"/interactions/"+url.PathEscape(interID),
				struct {
					Kind     string `json:"kind"`
					Decision string `json:"decision"`
				}{Kind: "approval", Decision: "approved"},
			)
		})
	}
	if res.AutoDenyID != "" {
		interID := res.AutoDenyID
		d.core.Spawn(func() {
			_, _ = kapHTTPRequest(context.Background(), d.origin, d.token, http.MethodPost,
				"/sessions/"+url.PathEscape(d.sessionID)+"/interactions/"+url.PathEscape(interID),
				struct {
					Kind     string `json:"kind"`
					Decision string `json:"decision"`
				}{Kind: "approval", Decision: "denied"},
			)
		})
	}
	if res.AutoDismissQuestionID != "" {
		interID := res.AutoDismissQuestionID
		d.core.Spawn(func() {
			_, _ = kapHTTPRequest(context.Background(), d.origin, d.token, http.MethodPost,
				"/sessions/"+url.PathEscape(d.sessionID)+"/interactions/"+url.PathEscape(interID),
				struct {
					Kind      string `json:"kind"`
					Dismissed bool   `json:"dismissed"`
				}{Kind: "question", Dismissed: true},
			)
		})
	}
	if res.PendingInteractionID != "" {
		d.interMu.Lock()
		d.interactions[res.PendingInteractionID] = res.PendingInteraction
		d.interMu.Unlock()
	}
	if !d.opened.Load() && len(res.Events) == 0 {
		return
	}
	guard := d.core.RecordRaw("kap/"+res.FrameType, res.AgentPath, rawLine, mustMarshalRaw(frame))
	for _, ev := range res.Events {
		guard.Emit(res.AgentPath, ev)
	}
	guard.Close()
}

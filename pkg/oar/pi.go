package oar

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"uuid"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	piRuntimeID     = "pi"
	piOpenTimeout   = 20 * time.Second
	piRPCReqTimeout = 15 * time.Second
	piModelTimeout  = 20 * time.Second
)

// PiRuntime drives the Pi coding agent CLI via `pi --mode rpc` (JSONL stdin/stdout).
type PiRuntime struct{}

func NewPiRuntime() *PiRuntime { return &PiRuntime{} }

func (r *PiRuntime) ID() string          { return piRuntimeID }
func (r *PiRuntime) DisplayName() string { return "Pi" }
func (r *PiRuntime) RefusedOptions() []core.RefusableOption {
	return core.RuntimeRefusedOptions(piRuntimeID)
}
func (r *PiRuntime) ProbesStartAgent() bool { return false }

func (r *PiRuntime) Capabilities() core.Capabilities {
	spec, _ := core.LookupRuntimeSpec(piRuntimeID)
	return spec.Capabilities
}

func (r *PiRuntime) Installation(ctx context.Context) core.Installation {
	return core.ProbeInstallationWith(ctx, piRuntimeID, nil)
}

func (r *PiRuntime) AccountUsage(_ context.Context) (core.AccountUsage, error) {
	return core.AccountUsage{}, core.UnsupportedError("account_usage", "pi does not expose a single-provider account quota endpoint")
}

func (r *PiRuntime) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
	bin, err := core.RequireBinary(piRuntimeID)
	if err != nil {
		return nil, err
	}
	tCtx, cancel := context.WithTimeout(ctx, piModelTimeout)
	defer cancel()

	var (
		mu       sync.Mutex
		pending  = map[string]chan piRPCResp{}
		state    piStateData
		models   piAvailableModelsData
		thinking piThinkingLevelsData
	)
	register := func(id string) chan piRPCResp {
		ch := make(chan piRPCResp, 1)
		mu.Lock()
		pending[id] = ch
		mu.Unlock()
		return ch
	}

	child, err := core.SpawnLineChild(core.SpawnSpec{
		Label:  "pi-list-models",
		Binary: bin,
		Args:   []string{"--mode", "rpc", "--no-session"},
		Cwd:    os.TempDir(),
	}, func(line string) {
		var env struct {
			Type    string          `json:"type"`
			ID      string          `json:"id"`
			Success bool            `json:"success"`
			Data    json.RawMessage `json:"data"`
			Error   string          `json:"error"`
		}
		if json.Unmarshal([]byte(line), &env) != nil || env.Type != "response" || env.ID == "" {
			return
		}
		mu.Lock()
		ch := pending[env.ID]
		delete(pending, env.ID)
		mu.Unlock()
		if ch != nil {
			ch <- piRPCResp{success: env.Success, data: env.Data, errMsg: env.Error}
		}
	}, func(_ *int, _ string) {
		mu.Lock()
		for k, ch := range pending {
			ch <- piRPCResp{success: false, errMsg: "pi exited before answering"}
			delete(pending, k)
		}
		mu.Unlock()
	})
	if err != nil {
		return nil, err
	}
	defer child.Kill(context.Background())

	chState := register("st")
	chModels := register("md")
	chThink := register("th")
	_ = child.WriteJSON(struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}{ID: "st", Type: "get_state"})
	_ = child.WriteJSON(struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}{ID: "md", Type: "get_available_models"})
	_ = child.WriteJSON(struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}{ID: "th", Type: "get_available_thinking_levels"})

	waitResp := func(ch chan piRPCResp) (piRPCResp, error) {
		select {
		case resp := <-ch:
			return resp, nil
		case <-tCtx.Done():
			return piRPCResp{}, tCtx.Err()
		}
	}

	if resp, err := waitResp(chState); err == nil && resp.success {
		_ = json.Unmarshal(resp.data, &state)
	}
	mResp, err := waitResp(chModels)
	if err != nil {
		return nil, err
	}
	if !mResp.success {
		return nil, core.ProtocolError("pi get_available_models failed: " + mResp.errMsg)
	}
	if err := json.Unmarshal(mResp.data, &models); err != nil {
		return nil, core.ProtocolError(fmt.Sprintf("decode pi models: %v", err))
	}
	if resp, err := waitResp(chThink); err == nil && resp.success {
		_ = json.Unmarshal(resp.data, &thinking)
	}

	defaultID := ""
	if state.Model != nil {
		defaultID = state.Model.qualifiedID()
	}
	defaultEfforts := thinking.Levels
	if len(defaultEfforts) == 0 {
		defaultEfforts = []string{"off", "low", "medium", "high"}
	}

	out := make([]core.ModelInfo, 0, len(models.Models))
	for _, m := range models.Models {
		qid := m.qualifiedID()
		if qid == "" {
			continue
		}
		var efforts []string
		if m.Reasoning {
			efforts = append([]string(nil), defaultEfforts...)
		} else {
			efforts = []string{"off"}
		}
		var defEffort *string
		if state.ThinkingLevel != "" && m.Reasoning {
			v := state.ThinkingLevel
			defEffort = &v
		}
		out = append(out, core.ModelInfo{
			ID:            qid,
			DisplayName:   m.displayName(),
			IsDefault:     qid == defaultID,
			EffortLevels:  efforts,
			DefaultEffort: defEffort,
		})
	}
	return out, nil
}

// Open starts a long-lived `pi --mode rpc` session wrapped in core.CoreSession.
func (r *PiRuntime) Open(ctx context.Context, opts core.SessionOptions) (core.Session, error) {
	if err := opts.Prepare(piRuntimeID); err != nil {
		return nil, err
	}
	bin, err := opts.ResolveBinary(piRuntimeID)
	if err != nil {
		return nil, err
	}

	args := buildPiSpawnArgs(opts)
	sessionID := "pi-" + uuid.New().String()[:8]
	var rec *core.Recorder
	if opts.RecordTo != "" {
		if rf, rerr := core.OpenRecordFile(opts.RecordTo); rerr == nil {
			rec = core.StartRecorder(rf, piRuntimeID, sessionID, opts.Cwd, opts.Model)
		}
	}
	sc := core.NewSessionCore(piRuntimeID, sessionID, rec)
	if opts.TraceID != nil {
		sc.SetSessionTraceID(opts.TraceID)
	}
	if opts.Ephemeral {
		sc.MarkUnresumable()
	}

	drv := &piDriver{
		core:          sc,
		cwd:           opts.Cwd,
		hostQuestions: opts.HostsUserQuestions(),
		pendingRPC:    make(map[string]chan piRPCResp),
		pendingUI:     make(map[string]piPendingUI),
		toolFilePaths: make(map[string]string),
		modelByBareID: make(map[string]piModelSpec),
	}

	child, err := core.SpawnLineChild(core.SpawnSpec{
		Label:   piRuntimeID,
		Binary:  bin,
		Args:    args,
		Cwd:     opts.Cwd,
		Env:     opts.Env,
		Options: &opts,
	}, drv.handleLine, drv.handleExit)
	if err != nil {
		return nil, err
	}
	drv.child = child

	// Query initial session state and available model catalog so SetConfig and ResumeID work immediately.
	openCtx, cancel := context.WithTimeout(ctx, piOpenTimeout)
	defer cancel()

	var initModel *string
	if resp, err := drv.callSimple(openCtx, "get_state"); err == nil && resp.success {
		var st piStateData
		if json.Unmarshal(resp.data, &st) == nil {
			if st.SessionFile != "" {
				sc.Identify(st.SessionFile)
			} else if st.SessionID != "" {
				sc.Identify(st.SessionID)
			}
			if st.SessionName != "" {
				drv.setTitle(st.SessionName)
			}
			if st.Model != nil {
				if qid := st.Model.qualifiedID(); qid != "" {
					initModel = &qid
				}
			}
		}
	}
	var catalogIDs []string
	if resp, err := drv.callSimple(openCtx, "get_available_models"); err == nil && resp.success {
		var md piAvailableModelsData
		if json.Unmarshal(resp.data, &md) == nil {
			drv.mu.Lock()
			for _, m := range md.Models {
				qid := m.qualifiedID()
				if qid != "" {
					catalogIDs = append(catalogIDs, qid)
				}
				drv.modelByBareID[strings.ToLower(m.ID)] = m
				drv.modelByBareID[strings.ToLower(qid)] = m
			}
			drv.mu.Unlock()
		}
	}

	if opts.Model != nil && strings.TrimSpace(*opts.Model) != "" {
		reqModel := strings.TrimSpace(*opts.Model)
		if !piModelMatchesConfirmation(reqModel, initModel) {
			child.Kill(context.Background())
			return nil, &core.ModelConfirmationError{
				Requested:          reqModel,
				Reported:           initModel,
				CatalogSelectorIDs: catalogIDs,
			}
		}
	}

	sc.EmitRoot(core.EventKind{
		Type:      core.EventSessionStarted,
		SessionID: sc.SessionID(),
		Model:     initModel,
	})

	cs := core.NewCoreSession(sc, drv, r.Capabilities())
	cs.ApplySessionOptions(&opts)
	return cs, nil
}

func buildPiSpawnArgs(opts core.SessionOptions) []string {
	args := []string{"--mode", "rpc"}
	if opts.Ephemeral {
		args = append(args, "--no-session")
	} else if opts.Resume != nil && strings.TrimSpace(*opts.Resume) != "" {
		args = append(args, "--session", strings.TrimSpace(*opts.Resume))
	}
	if opts.Model != nil && strings.TrimSpace(*opts.Model) != "" {
		args = append(args, "--model", strings.TrimSpace(*opts.Model))
	}
	if opts.Effort != nil && strings.TrimSpace(*opts.Effort) != "" {
		if lvl := normalizePiThinkingLevel(*opts.Effort); lvl != "" {
			args = append(args, "--thinking", lvl)
		}
	}
	if opts.SystemPrompt != nil && strings.TrimSpace(*opts.SystemPrompt) != "" {
		args = append(args, "--system-prompt", *opts.SystemPrompt)
	}
	if opts.AppendSystemPrompt != nil && strings.TrimSpace(*opts.AppendSystemPrompt) != "" {
		args = append(args, "--append-system-prompt", *opts.AppendSystemPrompt)
	}
	if opts.Name != nil && strings.TrimSpace(*opts.Name) != "" {
		args = append(args, "--name", strings.TrimSpace(*opts.Name))
	}
	if len(opts.AllowedTools) > 0 {
		args = append(args, "--tools", strings.Join(opts.AllowedTools, ","))
	}
	if len(opts.DisallowedTools) > 0 {
		args = append(args, "--exclude-tools", strings.Join(opts.DisallowedTools, ","))
	}
	if len(opts.LaunchArgs) > 0 {
		args = append(args, opts.LaunchArgs...)
	}
	return args
}

func normalizePiThinkingLevel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "off", "none", "minimal", "low", "medium", "high", "xhigh", "max":
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "none" {
			return "off"
		}
		return v
	default:
		return ""
	}
}

// --- piDriver ----------------------------------------------------------------

type piDriver struct {
	core.BaseDriver

	core          *core.SessionCore
	cwd           string
	hostQuestions bool
	child         *core.LineChild

	reqSeq atomic.Uint64

	mu             sync.Mutex
	pendingRPC     map[string]chan piRPCResp
	pendingUI      map[string]piPendingUI
	toolFilePaths  map[string]string
	modelByBareID  map[string]piModelSpec
	sessionTitle   string
	turnUsage      core.Usage
	turnErrMsg     string
	sawDeltaInTurn bool
}

func (d *piDriver) ProcessGroupID() *uint32 {
	if d.child == nil {
		return nil
	}
	pid := d.child.PID()
	if pid == 0 {
		return nil
	}
	return &pid
}

func (d *piDriver) SessionTitle() *string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.sessionTitle == "" {
		return nil
	}
	s := d.sessionTitle
	return &s
}

func (d *piDriver) setTitle(title string) {
	t := strings.TrimSpace(title)
	if t == "" {
		return
	}
	d.mu.Lock()
	d.sessionTitle = t
	d.mu.Unlock()
}

func (d *piDriver) nextID() string {
	return fmt.Sprintf("vv-%d", d.reqSeq.Add(1))
}

type piSimpleCmd struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

type piPromptCmd struct {
	ID      string           `json:"id"`
	Type    string           `json:"type"`
	Message string           `json:"message"`
	Images  []piImagePayload `json:"images,omitempty"`
}

type piSetModelCmd struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Provider string `json:"provider"`
	ModelID  string `json:"modelId"`
}

type piSetThinkingCmd struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Level string `json:"level"`
}

func (d *piDriver) callRPC(ctx context.Context, id string, cmd any) (piRPCResp, error) {
	if d.child == nil {
		return piRPCResp{}, core.IoError("pi process is not running")
	}
	ch := make(chan piRPCResp, 1)
	d.mu.Lock()
	d.pendingRPC[id] = ch
	d.mu.Unlock()

	if err := d.child.WriteJSON(cmd); err != nil {
		d.mu.Lock()
		delete(d.pendingRPC, id)
		d.mu.Unlock()
		return piRPCResp{}, err
	}

	reqCtx := ctx
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		reqCtx, cancel = context.WithTimeout(ctx, piRPCReqTimeout)
		defer cancel()
	}

	select {
	case resp := <-ch:
		return resp, nil
	case <-reqCtx.Done():
		d.mu.Lock()
		delete(d.pendingRPC, id)
		d.mu.Unlock()
		return piRPCResp{}, reqCtx.Err()
	}
}

func (d *piDriver) callSimple(ctx context.Context, cmdType string) (piRPCResp, error) {
	id := d.nextID()
	return d.callRPC(ctx, id, piSimpleCmd{ID: id, Type: cmdType})
}

func (d *piDriver) buildPromptParts(content []core.ContentBlock) (string, []piImagePayload, error) {
	var textParts []string
	var images []piImagePayload
	for _, b := range content {
		switch b.Kind {
		case core.ContentText:
			if b.Text != "" {
				textParts = append(textParts, b.Text)
			}
		case core.ContentFile:
			txt, err := core.FileAsText(d.cwd, b.Path, b.Lines)
			if err != nil {
				return "", nil, err
			}
			textParts = append(textParts, txt)
		case core.ContentImage:
			mime, raw, err := core.ReadImageBytes(d.cwd, b.Path, func(full string) string {
				return fmt.Sprintf("unsupported image format for %s", full)
			})
			if err != nil {
				return "", nil, err
			}
			images = append(images, piImagePayload{
				Type:     "image",
				Data:     base64.StdEncoding.EncodeToString(raw),
				MimeType: mime,
			})
		}
	}
	return strings.Join(textParts, "\n"), images, nil
}

func (d *piDriver) StartTurn(ctx context.Context, content []core.ContentBlock) error {
	text, images, err := d.buildPromptParts(content)
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.turnUsage = core.Usage{}
	d.turnErrMsg = ""
	d.sawDeltaInTurn = false
	d.mu.Unlock()

	id := d.nextID()
	resp, err := d.callRPC(ctx, id, piPromptCmd{
		ID:      id,
		Type:    "prompt",
		Message: text,
		Images:  images,
	})
	if err != nil {
		return err
	}
	if !resp.success {
		return core.ProtocolError("pi prompt rejected: " + resp.errMsg)
	}
	var disp piPromptDisposition
	if json.Unmarshal(resp.data, &disp) == nil && disp.Disposition == "handled" {
		d.core.EmitRoot(core.EventKind{
			Type:      core.EventInputHandled,
			RequestID: id,
			InputID:   d.core.InputID(),
		})
		d.core.EmitRoot(core.EventKind{Type: core.EventTurnFinished, Reason: core.StopCompleted})
	}
	return nil
}

func piModelMatchesConfirmation(requested string, reported *string) bool {
	if reported == nil || strings.TrimSpace(*reported) == "" {
		return false
	}
	reqLower := strings.ToLower(strings.TrimSpace(requested))
	repLower := strings.ToLower(strings.TrimSpace(*reported))
	if reqLower == repLower {
		return true
	}
	if _, bareRep, ok := strings.Cut(repLower, "/"); ok && reqLower == bareRep {
		return true
	}
	if _, bareReq, ok := strings.Cut(reqLower, "/"); ok && bareReq == repLower {
		return true
	}
	return false
}

func (d *piDriver) Steer(ctx context.Context, content []core.ContentBlock) error {
	text, images, err := d.buildPromptParts(content)
	if err != nil {
		return err
	}
	id := d.nextID()
	resp, err := d.callRPC(ctx, id, piPromptCmd{
		ID:      id,
		Type:    "steer",
		Message: text,
		Images:  images,
	})
	if err != nil {
		return err
	}
	if !resp.success {
		return core.ProtocolError("pi steer rejected: " + resp.errMsg)
	}
	var disp piPromptDisposition
	if json.Unmarshal(resp.data, &disp) == nil && disp.Disposition == "handled" {
		d.core.EmitRoot(core.EventKind{
			Type:      core.EventInputHandled,
			RequestID: id,
			InputID:   d.core.InputID(),
		})
	}
	return nil
}

func (d *piDriver) Abort(ctx context.Context) error {
	_, _ = d.callSimple(ctx, "clear_queue")
	resp, err := d.callSimple(ctx, "abort")
	if err != nil {
		return err
	}
	if !resp.success {
		return core.ProtocolError("pi abort failed: " + resp.errMsg)
	}
	return nil
}

func (d *piDriver) Compact(ctx context.Context) error {
	resp, err := d.callSimple(ctx, "compact")
	if err != nil {
		return err
	}
	if !resp.success {
		return core.ProtocolError("pi compact failed: " + resp.errMsg)
	}
	return nil
}

func (d *piDriver) SetConfig(ctx context.Context, model *string, effort *string, _ *core.PermissionMode) error {
	if model != nil && strings.TrimSpace(*model) != "" {
		prov, modID := d.resolveModelTarget(strings.TrimSpace(*model))
		if prov == "" {
			return core.ProtocolError(fmt.Sprintf("cannot determine provider for pi model %q (use provider/modelId)", *model))
		}
		id := d.nextID()
		resp, err := d.callRPC(ctx, id, piSetModelCmd{
			ID:       id,
			Type:     "set_model",
			Provider: prov,
			ModelID:  modID,
		})
		if err != nil {
			return err
		}
		if !resp.success {
			return core.ProtocolError("pi set_model failed: " + resp.errMsg)
		}
	}
	if effort != nil && strings.TrimSpace(*effort) != "" {
		lvl := normalizePiThinkingLevel(*effort)
		if lvl == "" {
			return core.ProtocolError(fmt.Sprintf("unsupported pi thinking level %q", *effort))
		}
		id := d.nextID()
		resp, err := d.callRPC(ctx, id, piSetThinkingCmd{
			ID:    id,
			Type:  "set_thinking_level",
			Level: lvl,
		})
		if err != nil {
			return err
		}
		if !resp.success {
			return core.ProtocolError("pi set_thinking_level failed: " + resp.errMsg)
		}
	}
	return nil
}

func (d *piDriver) resolveModelTarget(raw string) (provider, modelID string) {
	d.mu.Lock()
	if m, ok := d.modelByBareID[strings.ToLower(raw)]; ok && m.Provider != "" {
		d.mu.Unlock()
		return m.Provider, m.ID
	}
	d.mu.Unlock()
	if prov, id, ok := strings.Cut(raw, "/"); ok && prov != "" && id != "" {
		return prov, id
	}
	return "", raw
}

func (d *piDriver) RespondPermission(ctx context.Context, requestID string, decision core.PermissionDecision) error {
	var ans core.UserQuestionAnswer
	if decision.Kind == core.DecisionAllowOnce || decision.Kind == core.DecisionAllowAlways {
		ans = core.UserQuestionAnswer{
			Answers: map[string]core.QuestionItemAnswer{"": {Selected: []string{"confirm"}}},
		}
	} else {
		ans = core.UserQuestionAnswer{Declined: true}
	}
	_, err := d.AnswerQuestion(ctx, requestID, ans)
	return err
}

func (d *piDriver) AnswerQuestion(_ context.Context, requestID string, answer core.UserQuestionAnswer) (*core.UserQuestionPrompt, error) {
	d.mu.Lock()
	req, ok := d.pendingUI[requestID]
	delete(d.pendingUI, requestID)
	d.mu.Unlock()
	if !ok {
		return nil, core.ProtocolError(fmt.Sprintf("unknown pi extension_ui_request %q", requestID))
	}
	promptCopy := core.CloneQuestionPrompt(req.prompt)

	type uiResp struct {
		Type      string `json:"type"`
		ID        string `json:"id"`
		Value     string `json:"value,omitempty"`
		Confirmed *bool  `json:"confirmed,omitempty"`
		Cancelled bool   `json:"cancelled,omitempty"`
	}

	out := uiResp{Type: "extension_ui_response", ID: requestID}
	if answer.Declined {
		out.Cancelled = true
		return &promptCopy, d.child.WriteJSON(out)
	}
	var q0 core.UserQuestionItem
	if len(req.prompt.Questions) > 0 {
		q0 = req.prompt.Questions[0]
	}
	itemAns, hasAns := req.prompt.LookupItemAnswer(q0)(answer)
	if !hasAns {
		out.Cancelled = true
		return &promptCopy, d.child.WriteJSON(out)
	}
	switch {
	case len(itemAns.Selected) > 0:
		sel := itemAns.Selected[0]
		if req.method == "confirm" {
			v := sel == "confirm" || strings.EqualFold(sel, "yes") || strings.EqualFold(sel, "allow")
			out.Confirmed = &v
		} else {
			out.Value = resolvePiOptionValue(req.options, sel)
		}
	case itemAns.Text != "":
		if req.method == "confirm" {
			v := strings.EqualFold(strings.TrimSpace(itemAns.Text), "yes") || strings.EqualFold(strings.TrimSpace(itemAns.Text), "true")
			out.Confirmed = &v
		} else {
			out.Value = itemAns.Text
		}
	default:
		out.Cancelled = true
	}
	return &promptCopy, d.child.WriteJSON(out)
}

func resolvePiOptionValue(options []string, optionID string) string {
	for i, opt := range options {
		if optionID == opt || optionID == fmt.Sprintf("opt-%d", i) {
			return opt
		}
	}
	return optionID
}

func (d *piDriver) Dispose(ctx context.Context) {
	if d.child != nil {
		d.child.Kill(ctx)
	}
}

func (d *piDriver) SignalDispose() {
	if d.child != nil {
		d.child.SignalKill()
	}
}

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

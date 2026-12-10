package oar

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"vibevalley.dev/vibevalley/kit/oar/core"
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

func (r *PiRuntime) ID() string                        { return piRuntimeID }
func (r *PiRuntime) DisplayName() string               { return "Pi" }
func (r *PiRuntime) RefusedOptions() []RefusableOption { return RuntimeRefusedOptions(piRuntimeID) }
func (r *PiRuntime) ProbesStartAgent() bool            { return false }

func (r *PiRuntime) Capabilities() Capabilities {
	spec, _ := LookupRuntimeSpec(piRuntimeID)
	return spec.Capabilities
}

func (r *PiRuntime) Installation(ctx context.Context) Installation {
	return core.ProbeInstallationWith(ctx, piRuntimeID, nil)
}

func (r *PiRuntime) AccountUsage(_ context.Context) (AccountUsage, error) {
	return AccountUsage{}, UnsupportedError("account_usage", "pi does not expose a single-provider account quota endpoint")
}

func (r *PiRuntime) ListModels(ctx context.Context) ([]ModelInfo, error) {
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
		return nil, ProtocolError("pi get_available_models failed: " + mResp.errMsg)
	}
	if err := json.Unmarshal(mResp.data, &models); err != nil {
		return nil, ProtocolError(fmt.Sprintf("decode pi models: %v", err))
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

	out := make([]ModelInfo, 0, len(models.Models))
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
		out = append(out, ModelInfo{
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
func (r *PiRuntime) Open(ctx context.Context, opts SessionOptions) (Session, error) {
	if err := core.CheckCwd(opts.Cwd); err != nil {
		return nil, err
	}
	bin, err := core.RequireBinary(piRuntimeID)
	if err != nil {
		return nil, err
	}

	args := buildPiSpawnArgs(opts)
	sessionID := "pi-" + uuid.NewString()[:8]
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

	drv := &piDriver{
		core:          sc,
		cwd:           opts.Cwd,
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
	if resp, err := drv.callSimple(openCtx, "get_available_models"); err == nil && resp.success {
		var md piAvailableModelsData
		if json.Unmarshal(resp.data, &md) == nil {
			drv.mu.Lock()
			for _, m := range md.Models {
				drv.modelByBareID[strings.ToLower(m.ID)] = m
				drv.modelByBareID[strings.ToLower(m.qualifiedID())] = m
			}
			drv.mu.Unlock()
		}
	}

	sc.EmitRoot(EventKind{
		Type:      EventSessionStarted,
		SessionID: sc.SessionID(),
		Model:     initModel,
	})

	return core.NewCoreSession(sc, drv, r.Capabilities()), nil
}

func buildPiSpawnArgs(opts SessionOptions) []string {
	args := []string{"--mode", "rpc"}
	if opts.Resume != nil && strings.TrimSpace(*opts.Resume) != "" {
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

	core  *core.SessionCore
	cwd   string
	child *core.LineChild

	reqSeq atomic.Uint64

	mu             sync.Mutex
	pendingRPC     map[string]chan piRPCResp
	pendingUI      map[string]piPendingUI
	toolFilePaths  map[string]string
	modelByBareID  map[string]piModelSpec
	sessionTitle   string
	turnUsage      Usage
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
		return piRPCResp{}, IoError("pi process is not running")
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

func (d *piDriver) buildPromptParts(content []ContentBlock) (string, []piImagePayload, error) {
	var textParts []string
	var images []piImagePayload
	for _, b := range content {
		switch b.Kind {
		case ContentText:
			if b.Text != "" {
				textParts = append(textParts, b.Text)
			}
		case ContentFile:
			txt, err := core.FileAsText(d.cwd, b.Path, b.Lines)
			if err != nil {
				return "", nil, err
			}
			textParts = append(textParts, txt)
		case ContentImage:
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

func (d *piDriver) StartTurn(ctx context.Context, content []ContentBlock) error {
	text, images, err := d.buildPromptParts(content)
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.turnUsage = Usage{}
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
		return ProtocolError("pi prompt rejected: " + resp.errMsg)
	}
	var disp piPromptDisposition
	if json.Unmarshal(resp.data, &disp) == nil && disp.Disposition == "handled" {
		d.core.EmitRoot(EventKind{Type: EventTurnFinished, Reason: StopCompleted})
	}
	return nil
}

func (d *piDriver) Steer(ctx context.Context, content []ContentBlock) error {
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
		return ProtocolError("pi steer rejected: " + resp.errMsg)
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
		return ProtocolError("pi abort failed: " + resp.errMsg)
	}
	return nil
}

func (d *piDriver) Compact(ctx context.Context) error {
	resp, err := d.callSimple(ctx, "compact")
	if err != nil {
		return err
	}
	if !resp.success {
		return ProtocolError("pi compact failed: " + resp.errMsg)
	}
	return nil
}

func (d *piDriver) SetConfig(ctx context.Context, model *string, effort *string, _ *PermissionMode) error {
	if model != nil && strings.TrimSpace(*model) != "" {
		prov, modID := d.resolveModelTarget(strings.TrimSpace(*model))
		if prov == "" {
			return ProtocolError(fmt.Sprintf("cannot determine provider for pi model %q (use provider/modelId)", *model))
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
			return ProtocolError("pi set_model failed: " + resp.errMsg)
		}
	}
	if effort != nil && strings.TrimSpace(*effort) != "" {
		lvl := normalizePiThinkingLevel(*effort)
		if lvl == "" {
			return ProtocolError(fmt.Sprintf("unsupported pi thinking level %q", *effort))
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
			return ProtocolError("pi set_thinking_level failed: " + resp.errMsg)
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

func (d *piDriver) RespondPermission(ctx context.Context, requestID string, decision PermissionDecision) error {
	var id InteractionDecision
	if decision.Kind == DecisionAllowOnce || decision.Kind == DecisionAllowAlways {
		id = InteractionDecision{Kind: InteractionSelect, OptionID: "confirm"}
	} else {
		id = InteractionDecision{Kind: InteractionCancel}
	}
	return d.RespondInteraction(ctx, requestID, id)
}

func (d *piDriver) RespondInteraction(_ context.Context, requestID string, decision InteractionDecision) error {
	d.mu.Lock()
	req, ok := d.pendingUI[requestID]
	delete(d.pendingUI, requestID)
	d.mu.Unlock()
	if !ok {
		return ProtocolError(fmt.Sprintf("unknown pi extension_ui_request %q", requestID))
	}

	type uiResp struct {
		Type      string `json:"type"`
		ID        string `json:"id"`
		Value     string `json:"value,omitempty"`
		Confirmed *bool  `json:"confirmed,omitempty"`
		Cancelled bool   `json:"cancelled,omitempty"`
	}

	out := uiResp{Type: "extension_ui_response", ID: requestID}
	switch decision.Kind {
	case InteractionCancel:
		out.Cancelled = true
	case InteractionSelect:
		if req.method == "confirm" {
			v := decision.OptionID == "confirm" || strings.EqualFold(decision.OptionID, "yes") || strings.EqualFold(decision.OptionID, "allow")
			out.Confirmed = &v
		} else {
			out.Value = resolvePiOptionValue(req.options, decision.OptionID)
		}
	case InteractionCustom:
		if req.method == "confirm" {
			v := strings.EqualFold(strings.TrimSpace(decision.Text), "yes") || strings.EqualFold(strings.TrimSpace(decision.Text), "true")
			out.Confirmed = &v
		} else {
			out.Value = decision.Text
		}
	case InteractionSelectMany:
		if len(decision.OptionIDs) > 0 {
			out.Value = resolvePiOptionValue(req.options, decision.OptionIDs[0])
		} else {
			out.Cancelled = true
		}
	default:
		out.Cancelled = true
	}
	return d.child.WriteJSON(out)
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

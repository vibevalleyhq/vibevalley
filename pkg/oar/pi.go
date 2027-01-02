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

	"uuid"

	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

const (
	piRuntimeID     = "pi"
	piOpenTimeout   = 20 * time.Second
	piRPCReqTimeout = 15 * time.Second
	piModelTimeout  = 20 * time.Second
)

// PiRuntime drives the Pi coding agent CLI via `pi --mode rpc` (JSONL stdin/stdout).
type piRuntime struct{}

func newPiRuntime() *piRuntime { return &piRuntime{} }

func (r *piRuntime) ID() string          { return piRuntimeID }
func (r *piRuntime) DisplayName() string { return "Pi" }
func (r *piRuntime) RefusedOptions() []core.RefusableOption {
	return core.RuntimeRefusedOptions(piRuntimeID)
}
func (r *piRuntime) ProbesStartAgent() bool { return false }

func (r *piRuntime) Capabilities() core.Capabilities {
	spec, _ := core.LookupRuntimeSpec(piRuntimeID)
	return spec.Capabilities
}

func (r *piRuntime) Installation(ctx context.Context) core.Installation {
	return core.ProbeInstallationWith(ctx, piRuntimeID, nil)
}

func (r *piRuntime) AccountUsage(_ context.Context) (core.AccountUsage, error) {
	return core.AccountUsage{}, core.UnsupportedError("account_usage", "pi does not expose a single-provider account quota endpoint")
}

func (r *piRuntime) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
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
func (r *piRuntime) Open(ctx context.Context, opts core.SessionOptions) (core.Session, error) {
	if err := opts.Prepare(piRuntimeID); err != nil {
		return nil, err
	}
	bin, err := opts.ResolveBinary(piRuntimeID)
	if err != nil {
		return nil, err
	}

	args := buildPiSpawnArgs(opts)
	var secretsDir string
	if len(opts.McpServers) > 0 {
		dir, extPath, err := writePiMcpExtension(opts.McpServers)
		if err != nil {
			return nil, err
		}
		secretsDir = dir
		args = append(args, "--extension", extPath)
	}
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
		secretsDir:    secretsDir,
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
		drv.cleanupSecrets()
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
			drv.cleanupSecrets()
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
	secretsDir    string
	secretsOnce   sync.Once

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

func writePiMcpExtension(servers []core.McpServer) (secretsDir, extPath string, err error) {
	dir, err := core.PrivateDir("oar-pi-")
	if err != nil {
		return "", "", err
	}
	var sb strings.Builder
	sb.WriteString("export default function (pi) {\n")
	for _, s := range servers {
		if strings.TrimSpace(s.Name) == "" {
			continue
		}
		nameJSON, err := json.Marshal(s.Name)
		if err != nil {
			_ = os.RemoveAll(dir)
			return "", "", err
		}
		var cfgJSON []byte
		if s.Kind == core.McpServerHttp || (s.Kind == 0 && s.URL != "") {
			hdrs := make(map[string]string, len(s.Headers))
			for _, h := range s.Headers {
				if strings.EqualFold(h.Key, mcp.HeaderProtocolVersion) {
					continue
				}
				hdrs[h.Key] = h.Value
			}
			cfgJSON, err = json.Marshal(struct {
				URL      string            `json:"url"`
				Headers  map[string]string `json:"headers,omitempty"`
				Exposure string            `json:"exposure"`
			}{URL: s.URL, Headers: hdrs, Exposure: "direct"})
		} else {
			env := make(map[string]string, len(s.Env))
			for _, e := range s.Env {
				env[e.Key] = e.Value
			}
			args := s.Args
			if args == nil {
				args = []string{}
			}
			cfgJSON, err = json.Marshal(struct {
				Command  string            `json:"command"`
				Args     []string          `json:"args"`
				Env      map[string]string `json:"env,omitempty"`
				Cwd      *string           `json:"cwd,omitempty"`
				Exposure string            `json:"exposure"`
			}{Command: s.Command, Args: args, Env: env, Cwd: s.Cwd, Exposure: "direct"})
		}
		if err != nil {
			_ = os.RemoveAll(dir)
			return "", "", err
		}
		fmt.Fprintf(&sb, "  pi.registerMcpServer(%s, %s);\n", string(nameJSON), string(cfgJSON))
	}
	sb.WriteString("}\n")
	extPath, err = core.WriteSecretFile(dir, "vv-mcp.mjs", []byte(sb.String()))
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", "", err
	}
	return dir, extPath, nil
}

func (d *piDriver) cleanupSecrets() {
	d.secretsOnce.Do(func() {
		if d.secretsDir != "" {
			_ = os.RemoveAll(d.secretsDir)
		}
	})
}

func (d *piDriver) Dispose(ctx context.Context) {
	if d.child != nil {
		d.child.Kill(ctx)
	}
	d.cleanupSecrets()
}

func (d *piDriver) SignalDispose() {
	if d.child != nil {
		d.child.SignalKill()
	}
}

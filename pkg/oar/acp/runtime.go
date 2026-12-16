package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	acpCommandChannelCapacity  = 256
	acpIncomingChannelCapacity = 1024
)

var (
	_ core.Driver  = (*AcpDriver)(nil)
	_ core.Runtime = (*AcpRuntime)(nil)
)

// AcpDriver bridges core.CoreSession to a live ACP connection.
type AcpDriver struct {
	core.BaseDriver
	shared *acpShared
}

func (d *AcpDriver) blocks(content []core.ContentBlock) ([]json.RawMessage, error) {
	return PromptBlocks(d.shared.cwd, d.shared.imageInput.Load(), content)
}

func (d *AcpDriver) send(cmd command) error {
	select {
	case <-d.shared.connDone:
		return core.IoError("the ACP connection is closed")
	default:
	}
	select {
	case d.shared.commands <- cmd:
		return nil
	case <-d.shared.connDone:
		return core.IoError("the ACP connection is closed")
	default:
		slog.Warn("acp command channel full; rejecting command",
			"runtime_id", d.shared.runtimeID,
			"capacity", acpCommandChannelCapacity,
		)
		return core.IoError("the ACP command queue is full")
	}
}

func (d *AcpDriver) ProcessGroupID() *uint32 {
	return d.shared.proc.PID()
}

func (d *AcpDriver) ReadSubagent(ctx context.Context, threadID string, turnID *string) (core.SubagentSnapshot, error) {
	return d.shared.readSubagent(ctx, threadID, turnID)
}

func (d *AcpDriver) SwarmSnapshot() *core.SwarmSnapshot {
	return d.shared.swarmSnapshot()
}

func (d *AcpDriver) ReadChildTranscript(conversationID string, limit int) []core.ChildTranscriptStep {
	return d.shared.readChildTranscript(conversationID, limit)
}

func (d *AcpDriver) SessionTitle() *string {
	return d.shared.getSessionTitle()
}

func (d *AcpDriver) CheckContent(content []core.ContentBlock) error {
	_, err := d.blocks(content)
	return err
}

func (d *AcpDriver) StartTurn(_ context.Context, content []core.ContentBlock) error {
	blocks, err := d.blocks(content)
	if err != nil {
		return err
	}
	return d.send(command{kind: cmdPrompt, blocks: blocks})
}

func (d *AcpDriver) Steer(ctx context.Context, content []core.ContentBlock) error {
	blocks, err := d.blocks(content)
	if err != nil {
		return err
	}
	if d.shared.opencodeV2Steer.Load() {
		reply := make(chan error, 1)
		if err := d.send(command{kind: cmdSteer, blocks: blocks, reply: reply}); err != nil {
			return err
		}
		select {
		case err := <-reply:
			return err
		case <-d.shared.connDone:
			return core.IoError("the ACP connection is closed")
		case <-ctx.Done():
			return core.IoError(ctx.Err().Error())
		}
	}
	return d.send(command{kind: cmdSteer, blocks: blocks})
}

func (d *AcpDriver) Abort(_ context.Context) error {
	d.shared.turn.RequestAbort()
	if err := d.send(command{kind: cmdCancel}); err != nil {
		return err
	}
	if sc := d.shared.corePtr.Load(); sc != nil {
		d.shared.proc.ArmAbort(sc)
	}
	return nil
}

// RespondPermission answers a pending ACP permission request. A denial's message
// has no wire field in ACP and is not delivered.
func (d *AcpDriver) RespondPermission(_ context.Context, requestID string, decision core.PermissionDecision) error {
	var entry *pendingPermission
	var resp permissionResponseWire
	err := d.shared.pending.WithLock(func(entries map[string]*pendingPermission) error {
		cur, ok := entries[requestID]
		if !ok {
			return core.Rejected(core.RejectionUnknownRequest, fmt.Sprintf("the agent no longer waits on `%s`", requestID))
		}
		// Validate decision before removing so invalid decisions can be retried.
		picked, err := cur.options.Pick(decision)
		if err != nil {
			return err
		}
		if picked != nil {
			resp = selectedPermissionResponse(*picked, nil)
		} else {
			resp = cancelledPermissionResponse()
		}
		delete(entries, requestID)
		entry = cur
		return nil
	})
	if err != nil {
		return err
	}
	if err := entry.responder.respond(resp); err != nil {
		return core.IoError(fmt.Sprintf("permission answer: %v", err))
	}
	return nil
}

// AnswerQuestion answers a pending Antigravity `interaction_*` question.
func (d *AcpDriver) AnswerQuestion(_ context.Context, requestID string, answer core.UserQuestionAnswer) (*core.UserQuestionPrompt, error) {
	var entry *pendingInteraction
	var resp permissionResponseWire
	err := d.shared.pendingInteractions.WithLock(func(entries map[string]*pendingInteraction) error {
		cur, ok := entries[requestID]
		if !ok {
			return core.Rejected(core.RejectionUnknownRequest, fmt.Sprintf("the agent no longer waits on interaction `%s`", requestID))
		}
		if answer.Declined {
			resp = cancelledPermissionResponse()
		} else {
			var q0 core.UserQuestionItem
			if len(cur.prompt.Questions) > 0 {
				q0 = cur.prompt.Questions[0]
			}
			itemAns, hasAns := cur.prompt.LookupItemAnswer(q0)(answer)
			if !hasAns {
				resp = cancelledPermissionResponse()
			} else if len(itemAns.Selected) > 1 {
				return core.Rejected(core.RejectionUnsupported, "this interaction takes one option")
			} else if len(itemAns.Selected) == 1 && itemAns.Text == "" {
				sel := itemAns.Selected[0]
				if len(cur.options) > 0 {
					found := false
					for _, o := range cur.options {
						if o.ID == sel {
							found = true
							break
						}
					}
					if !found {
						return core.Rejected(core.RejectionUnsupported, fmt.Sprintf("unknown interaction option `%s`", sel))
					}
				}
				resp = selectedPermissionResponse(sel, nil)
			} else if itemAns.Text != "" {
				if !cur.allowCustom {
					return core.Rejected(core.RejectionUnsupported, "this interaction does not accept custom free-text replies")
				}
				customID := ""
				for _, o := range cur.options {
					lowID := strings.ToLower(o.ID)
					if lowID == "custom" || lowID == "other" || lowID == "freeform" {
						customID = o.ID
						break
					}
					if o.Kind != nil {
						lowK := strings.ToLower(*o.Kind)
						if lowK == "custom" || lowK == "other" || lowK == "freeform" {
							customID = o.ID
							break
						}
					}
				}
				if customID == "" {
					if len(cur.options) > 0 {
						customID = cur.options[0].ID
					} else {
						customID = "custom"
					}
				}
				txtJSON := mustMarshalJSON(itemAns.Text)
				meta := jsonObj{
					"customText": txtJSON,
					"text":       txtJSON,
					"answer":     txtJSON,
				}
				resp = selectedPermissionResponse(customID, meta)
			} else {
				resp = cancelledPermissionResponse()
			}
		}
		delete(entries, requestID)
		entry = cur
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := entry.responder.respond(resp); err != nil {
		return nil, core.IoError(fmt.Sprintf("interaction answer: %v", err))
	}
	promptCopy := core.CloneQuestionPrompt(entry.prompt)
	return &promptCopy, nil
}

func (d *AcpDriver) SetConfig(ctx context.Context, model *string, effort *string, permissionMode *core.PermissionMode) error {
	replyCh := make(chan error, 1)
	if err := d.send(command{
		kind:           cmdSetConfig,
		model:          model,
		effort:         effort,
		permissionMode: permissionMode,
		reply:          replyCh,
	}); err != nil {
		return err
	}
	timer := time.NewTimer(configTimeout)
	defer timer.Stop()
	select {
	case err := <-replyCh:
		return err
	case <-timer.C:
		return core.ProtocolError("timed out waiting for session config update")
	case <-ctx.Done():
		return core.ProtocolError("timed out waiting for session config update")
	case <-d.shared.connDone:
		return core.ProtocolError("timed out waiting for session config update")
	}
}

func (d *AcpDriver) Dispose(ctx context.Context) {
	_ = d.send(command{kind: cmdShutdown})
	d.shared.proc.Dispose(ctx, d.shared.corePtr.Load())
}

func (d *AcpDriver) SignalDispose() {
	_ = d.send(command{kind: cmdShutdown})
	d.shared.proc.SignalDispose(d.shared.corePtr.Load())
}

// AcpRuntime implements core.Runtime for any stdio ACP v1 or Antigravity ACP v2 agent.
type AcpRuntime struct {
	spec AcpAgentSpec
}

// NewAcpRuntime constructs an AcpRuntime from spec.
func NewAcpRuntime(spec AcpAgentSpec) *AcpRuntime {
	return &AcpRuntime{spec: spec}
}

// Spec returns a copy of this runtime's launch specification.
func (r *AcpRuntime) Spec() AcpAgentSpec {
	argsCopy := make([]string, len(r.spec.Args))
	copy(argsCopy, r.spec.Args)
	return AcpAgentSpec{
		ID:          r.spec.ID,
		DisplayName: r.spec.DisplayName,
		Command:     r.spec.Command,
		Args:        argsCopy,
	}
}

func (r *AcpRuntime) flavor() AcpFlavor {
	return FlavorOf(r.spec.ID)
}

func dshSpawnEnv(opts *core.SessionOptions) []core.EnvVar {
	out := append([]core.EnvVar(nil), opts.Env...)
	if opts.InheritsNativePermissions() {
		return out
	}
	for _, ev := range out {
		if ev.Key == "DSH_PERMISSION_MODE" && strings.TrimSpace(ev.Value) != "" {
			return out
		}
	}
	var mode string
	switch opts.PermissionMode.Effective() {
	case core.PermissionPlan:
		mode = "read-only"
	case core.PermissionBypass:
		mode = "danger-full-access"
	default:
		mode = "workspace-write"
	}
	return append(out, core.EnvVar{Key: "DSH_PERMISSION_MODE", Value: mode})
}

type connectedACP struct {
	shared *acpShared
	opened *openedSession
}

func (r *AcpRuntime) connect(ctx context.Context, opts *core.SessionOptions, probeModels bool) (*connectedACP, error) {
	flavor := r.flavor()
	binary, err := opts.ResolveBinary(r.spec.Command)
	if err != nil {
		return nil, err
	}
	spawnArgs := append([]string(nil), r.spec.Args...)
	spawnEnv := append([]core.EnvVar(nil), opts.Env...)
	if flavor == FlavorAntigravity {
		spawnArgs = antigravitySpawnArgs(r.spec.Args, opts)
		spawnEnv = antigravitySpawnEnv(opts)
	} else if IsDSHRuntime(r.spec.ID) {
		spawnEnv = dshSpawnEnv(opts)
	}

	if IsOpencodeRuntime(r.spec.ID) {
		ocRelease := probeOpencodeRelease(ctx, binary)
		if !HasOpencodeBackgroundChildUpdates(ocRelease) {
			return nil, core.NotAvailableError("requires opencode >= 2.3.0")
		}
	}

	shared := &acpShared{
		runtimeID:           r.spec.ID,
		flavor:              flavor,
		proc:                core.NewChildProcess(),
		tasks:               kitcore.NewTaskGroup(context.Background()),
		cwd:                 opts.Cwd,
		projector:           NewProjectorForFlavor(flavor),
		pending:             core.NewPendingTable[*pendingPermission](),
		pendingInteractions: core.NewPendingTable[*pendingInteraction](),
		permissionMode:      opts.PermissionMode.Effective(),
		inheritPermissions:  opts.InheritsNativePermissions(),
		hostQuestions:       opts.HostsUserQuestions(),
		turn:                NewTurnMachine(),
		children:            make(map[string][]string),
		commands:            make(chan command, acpCommandChannelCapacity),
		connDone:            make(chan struct{}),
	}

	incoming := make(chan string, acpIncomingChannelCapacity)
	ready := make(chan openResult, 2)
	var incomingCloseOnce sync.Once
	closeIncoming := func() {
		incomingCloseOnce.Do(func() {
			close(incoming)
		})
	}

	onLine := func(line string) {
		if flavor == FlavorAntigravity {
			if url, ok := authURLLine(line); ok {
				msg := fmt.Sprintf("antigravity requires login before opening an ACP session; run `agy acp --login` (auth URL: %s)", url)
				shared.setAuthNotice(msg)
				select {
				case ready <- openResult{err: core.NotAvailableError(msg)}:
				default:
				}
				// Signal kill asynchronously via shared.tasks: onLine runs inside LineChild's stdout reader task,
				// so calling KillChild synchronously would deadlock waiting on c.tasks.Shutdown for itself.
				shared.tasks.Go("oar.acp_auth_kill", func(_ context.Context) {
					killCtx, killCancel := context.WithTimeout(context.Background(), 2*time.Second)
					defer killCancel()
					shared.proc.KillChild(killCtx)
				})
				return
			}
		}
		select {
		case incoming <- line:
		case <-shared.connDone:
		}
	}
	onExit := func(_ *int, _ string) {
		closeIncoming()
	}

	child, err := core.SpawnLineChild(core.SpawnSpec{
		Label:   r.spec.ID,
		Binary:  binary,
		Args:    spawnArgs,
		Cwd:     opts.Cwd,
		Env:     spawnEnv,
		Options: opts,
	}, onLine, onExit)
	if err != nil {
		return nil, err
	}
	shared.proc.Attach(child)
	shared.tasks.Go("oar.acp_connection", func(_ context.Context) {
		runConnection(shared, child, incoming, *opts, probeModels, ready)
	})

	timeout := openTimeout
	if opts.RequestTimeout != nil {
		timeout = *opts.RequestTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case res := <-ready:
		if res.err != nil {
			killCtx, killCancel := context.WithTimeout(context.Background(), 3*time.Second)
			child.Kill(killCtx)
			killCancel()
			return nil, res.err
		}
		if flavor == FlavorAntigravity {
			if geminiDir, appDataDir, ok := resolveAntigravityDBDirs(spawnArgs, spawnEnv, opts.BaseEnv, opts.HasBaseEnv); ok {
				if base, okBase := BaseDataDir(geminiDir, appDataDir); okBase {
					reader := NewSwarmReader(base, res.opened.sessionID)
					if reader.HasSwarmFile() {
						shared.hasChildActivity.Store(true)
					}
					shared.swarmReaderMu.Lock()
					shared.swarmReader = reader
					shared.swarmReaderMu.Unlock()
					shared.setBaseDir(base)
				}
				if dbPath, okDB := ConversationDBPath(res.opened.sessionID, geminiDir, appDataDir); okDB {
					shared.setDBPath(dbPath)
				}
			}
		}
		return &connectedACP{shared: shared, opened: res.opened}, nil
	case <-timer.C:
		killCtx, killCancel := context.WithTimeout(context.Background(), 3*time.Second)
		child.Kill(killCtx)
		killCancel()
		return nil, core.ProtocolError(fmt.Sprintf("%s did not open a session in time", r.spec.ID))
	case <-ctx.Done():
		killCtx, killCancel := context.WithTimeout(context.Background(), 3*time.Second)
		child.Kill(killCtx)
		killCancel()
		return nil, core.ProtocolError(fmt.Sprintf("%s did not open a session in time", r.spec.ID))
	}
}

func (r *AcpRuntime) ID() string {
	return r.spec.ID
}

func (r *AcpRuntime) DisplayName() string {
	return r.spec.DisplayName
}

func (r *AcpRuntime) Capabilities() core.Capabilities {
	if spec, ok := core.LookupRuntimeSpec(r.spec.ID); ok {
		return spec.Capabilities
	}
	return core.Capabilities{
		Resume:             true,
		Steer:              false,
		Queue:              true,
		PermissionRequests: true,
		ModelSelection:     true,
		Subagents:          false,
		Usage:              true,
		ConfigOptions:      false,
	}
}

func (r *AcpRuntime) RefusedOptions() []core.RefusableOption {
	return core.RuntimeRefusedOptions(r.spec.ID)
}

func (r *AcpRuntime) ProbesStartAgent() bool {
	return r.flavor() != FlavorAntigravity
}

func (r *AcpRuntime) Installation(ctx context.Context) core.Installation {
	path, ok := core.FindBinary(r.spec.Command)
	if !ok {
		return core.Installation{Kind: core.InstallNotInstalled}
	}
	var version *string
	if out, okRun := core.RunCapture(ctx, path, []string{"--version"}, 15*time.Second); okRun {
		for line := range strings.SplitSeq(out, "\n") {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				v := trimmed
				version = &v
				break
			}
		}
	}
	switch r.flavor() {
	case FlavorAntigravity:
		return CheckAntigravityInstallation(path, version)
	default:
		if IsOpencodeRuntime(r.spec.ID) {
			var rel *OpencodeRelease
			if version != nil {
				rel, _ = ParseOpencodeRelease(*version)
			}
			if !HasOpencodeBackgroundChildUpdates(rel) {
				return core.Installation{
					Kind:    core.InstallUnusable,
					Version: version,
					Path:    path,
					Reason:  "requires opencode >= 2.3.0",
				}
			}
		}
		return core.Installation{
			Kind:    core.InstallAvailable,
			Version: version,
			Path:    path,
		}
	}
}

func (r *AcpRuntime) AccountUsage(ctx context.Context) (core.AccountUsage, error) {
	switch r.flavor() {
	case FlavorAntigravity:
		path, ok := core.FindBinary(r.spec.Command)
		if !ok {
			return core.AccountUsage{
				Kind:   core.AccountUsageUnsupported,
				Reason: "not_installed",
			}, nil
		}
		return ReadAccountUsage(ctx, path)
	default:
		return core.AccountUsage{
			Kind:   core.AccountUsageUnsupported,
			Reason: "not_supported",
		}, nil
	}
}

func (r *AcpRuntime) ListModels(ctx context.Context) ([]core.ModelInfo, error) {
	opts := core.SessionOptions{
		Cwd: os.TempDir(),
	}
	conn, err := r.connect(ctx, &opts, true)
	if err != nil {
		return nil, err
	}
	_ = (&AcpDriver{shared: conn.shared}).send(command{kind: cmdShutdown})
	killCtx, killCancel := context.WithTimeout(context.Background(), 3*time.Second)
	conn.shared.proc.KillChild(killCtx)
	killCancel()
	if conn.opened.hasProbed {
		return conn.opened.probedModels, nil
	}
	return ModelsOf(conn.opened.session), nil
}

func (r *AcpRuntime) Open(ctx context.Context, opts core.SessionOptions) (core.Session, error) {
	if err := opts.Prepare(r.spec.ID); err != nil {
		return nil, err
	}
	conn, err := r.connect(ctx, &opts, false)
	if err != nil {
		return nil, err
	}
	sc, err := core.OpenSessionCore(r.spec.ID, conn.opened.sessionID, &opts, conn.opened.model)
	if err != nil {
		_ = (&AcpDriver{shared: conn.shared}).send(command{kind: cmdShutdown})
		killCtx, killCancel := context.WithTimeout(context.Background(), 3*time.Second)
		conn.shared.proc.KillChild(killCtx)
		killCancel()
		return nil, err
	}
	if opts.Resume != nil && r.flavor() == FlavorGeneric {
		sc.ResumeMeter(json.RawMessage("null"), "acp_resume_baseline_unknown")
	}
	sc.EmitRoot(core.EventKind{
		Type:      core.EventSessionStarted,
		SessionID: conn.opened.sessionID,
		Model:     conn.opened.model,
	})
	conn.shared.corePtr.Store(sc)
	if conn.shared.connClosed.Load() {
		msg := fmt.Sprintf("%s closed the connection", r.spec.ID)
		sc.Finish(&msg)
	}
	caps := r.Capabilities()
	if conn.opened.steerSupported != nil {
		caps.Steer = *conn.opened.steerSupported
	}
	if conn.opened.attributionTier != "" {
		caps.Attribution = conn.opened.attributionTier
		caps.Subagents = conn.opened.attributionTier == core.AttributionAttributed || conn.opened.attributionTier == core.AttributionNested
	}
	cs := core.NewCoreSession(sc, &AcpDriver{shared: conn.shared}, caps)
	cs.ApplySessionOptions(&opts)
	return cs, nil
}

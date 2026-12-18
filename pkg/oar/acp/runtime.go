package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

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

// AcpFlavor selects protocol dialect and extensions for an ACP runtime.
type AcpFlavor uint8

const (
	FlavorGeneric AcpFlavor = iota
	FlavorAntigravity
)

// FlavorOf returns the ACP flavor for the given runtime ID.
func FlavorOf(runtimeID string) AcpFlavor {
	if runtimeID == "antigravity" || runtimeID == "acp:antigravity" {
		return FlavorAntigravity
	}
	return FlavorGeneric
}

// AcpAgentSpec describes how to launch one ACP agent subprocess.
type AcpAgentSpec struct {
	ID          string
	DisplayName string
	Command     string
	Args        []string
}

// NewAcpAgentSpec constructs an AcpAgentSpec.
func NewAcpAgentSpec(id, displayName, command string, args ...string) AcpAgentSpec {
	outArgs := make([]string, len(args))
	copy(outArgs, args)
	return AcpAgentSpec{
		ID:          id,
		DisplayName: displayName,
		Command:     command,
		Args:        outArgs,
	}
}

// AcpAgentSpecFromCommandLine parses one shell-style command line (`"my-agent --acp"`);
// single and double quotes group words and backslash escapes the next rune.
func AcpAgentSpecFromCommandLine(id, displayName, line string) (AcpAgentSpec, error) {
	words, err := splitCommandLine(line)
	if err != nil {
		return AcpAgentSpec{}, err
	}
	if len(words) == 0 {
		return AcpAgentSpec{}, core.UnsupportedError("command", "the ACP command line is empty")
	}
	return AcpAgentSpec{
		ID:          id,
		DisplayName: displayName,
		Command:     words[0],
		Args:        words[1:],
	}, nil
}

func splitCommandLine(line string) ([]string, error) {
	var words []string
	var current strings.Builder
	inWord := false
	var quote rune
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case quote != 0 && c == quote:
			quote = 0
		case (quote == '"' || quote == 0) && c == '\\':
			if i+1 < len(runes) {
				i++
				current.WriteRune(runes[i])
				inWord = true
			}
		case quote != 0:
			current.WriteRune(c)
		case c == '"' || c == '\'':
			quote = c
			inWord = true
		case unicode.IsSpace(c):
			if inWord {
				words = append(words, current.String())
				current.Reset()
				inWord = false
			}
		default:
			current.WriteRune(c)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, core.UnsupportedError("command", "unterminated quote")
	}
	if inWord {
		words = append(words, current.String())
	}
	return words, nil
}

// IsDSHRuntime reports whether runtimeID identifies DeepSeek Harness (`dsh --profile acp`).
func IsDSHRuntime(runtimeID string) bool {
	switch strings.ToLower(strings.TrimSpace(runtimeID)) {
	case "dsh", "acp:dsh", "deepseek", "acp:deepseek", "deepseek-harness", "acp:deepseek-harness":
		return true
	default:
		return false
	}
}

// BuiltinAgents returns the built-in ACP launch profiles.
func BuiltinAgents() []AcpAgentSpec {
	return []AcpAgentSpec{
		NewAcpAgentSpec("antigravity", "Antigravity CLI", "agy", "acp"),
		NewAcpAgentSpec("dsh", "DeepSeek Harness", "dsh", "--profile", "acp"),
		NewAcpAgentSpec("grok", "Grok CLI", "grok", "agent", "stdio"),
		NewAcpAgentSpec("codebuddy", "CodeBuddy CLI", "codebuddy", "--acp"),
		NewAcpAgentSpec("opencode", "OpenCode (ACP)", "opencode", "acp"),
		NewAcpAgentSpec("minimax-code", "MiniMax Code", "mcode", "acp"),
	}
}

type optionPair struct {
	kind     string
	optionID string
}

// OptionSet holds the agent's permission options, reduced to what a decision needs.
type OptionSet struct {
	options []optionPair
}

// OptionSetFromJSON decodes an ACP permission `options` array into an OptionSet.
func OptionSetFromJSON(options json.RawMessage) OptionSet {
	arr := decodeJSONArray(options)
	out := make([]optionPair, 0, len(arr))
	for _, item := range arr {
		kind, okK := strOf(item, "kind")
		optID, okID := strOf(item, "optionId")
		if okK && okID {
			out = append(out, optionPair{kind: kind, optionID: optID})
		}
	}
	return OptionSet{options: out}
}

func (s OptionSet) ofKind(kind string) (string, bool) {
	for _, opt := range s.options {
		if opt.kind == kind {
			return opt.optionID, true
		}
	}
	return "", false
}

// Pick chooses the option ID for decision; a nil *string with nil error answers "cancelled".
func (s OptionSet) Pick(decision core.PermissionDecision) (*string, error) {
	switch decision.Kind {
	case core.DecisionAllowOnce:
		if id, ok := s.ofKind("allow_once"); ok {
			return &id, nil
		}
		// The same path handles automatic approvals. Never widen a single
		// request to a persistent grant, even if that is the only option.
		return nil, core.UnsupportedError("AllowOnce", "the agent did not offer single-use approval for this request; deny it or review the scope of Always allow")
	case core.DecisionAllowAlways:
		if id, ok := s.ofKind("allow_always"); ok {
			return &id, nil
		}
		return nil, core.UnsupportedError("AllowAlways", "the agent offered no allow-always option for this request; answer AllowOnce")
	case core.DecisionDeny:
		if id, ok := s.ofKind("reject_once"); ok {
			return &id, nil
		}
		if id, ok := s.ofKind("reject_always"); ok {
			return &id, nil
		}
		return nil, nil
	default:
		return nil, core.UnsupportedError("PermissionDecision", "unknown permission decision")
	}
}

func normalizeModeID(id string) string {
	var b strings.Builder
	b.Grow(len(id))
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
		} else if c >= 'A' && c <= 'Z' {
			b.WriteByte(c + ('a' - 'A'))
		}
	}
	return b.String()
}

// MatchingMode finds a wire mode ID in available that corresponds to mode across generic ACP agents.
func MatchingMode(mode core.PermissionMode, available []string) (string, bool) {
	var wanted []string
	switch mode {
	case core.PermissionAsk:
		return "", false
	case core.PermissionAcceptEdits:
		wanted = []string{"acceptedits", "autoedit", "autoaccept", "autoacceptedits"}
	case core.PermissionBypass:
		wanted = []string{"bypasspermissions", "bypass", "yolo", "fullaccess", "dontask"}
	case core.PermissionPlan:
		wanted = []string{"plan", "planmode", "readonly"}
	default:
		return "", false
	}
	for _, id := range available {
		if slices.Contains(wanted, normalizeModeID(id)) {
			return id, true
		}
	}
	return "", false
}

func configOptionIn(options []json.RawMessage, category string) (json.RawMessage, bool) {
	for _, opt := range options {
		if c, ok := strOf(opt, "category"); ok && c == category {
			return opt, true
		}
		if id, ok := strOf(opt, "id"); ok && id == category {
			return opt, true
		}
	}
	return nil, false
}

func configOption(session json.RawMessage, category string) (json.RawMessage, bool) {
	obj := decodeJSONObj(session)
	if obj == nil {
		return nil, false
	}
	opts := decodeJSONArray(obj["configOptions"])
	if opts == nil {
		return nil, false
	}
	return configOptionIn(opts, category)
}

type valueName struct {
	value string
	name  string
}

func selectValues(option json.RawMessage) []valueName {
	obj := decodeJSONObj(option)
	if obj == nil {
		return nil
	}
	entries := decodeJSONArray(obj["options"])
	var out []valueName
	for _, entry := range entries {
		eObj := decodeJSONObj(entry)
		if eObj == nil {
			continue
		}
		// Either a flat option or a group of them.
		items := decodeJSONArray(eObj["options"])
		if items == nil {
			items = []json.RawMessage{entry}
		}
		for _, item := range items {
			if val, ok := strOf(item, "value"); ok {
				name, hasName := strOf(item, "name")
				if !hasName {
					name = val
				}
				out = append(out, valueName{value: val, name: name})
			}
		}
	}
	return out
}

// ExtractEffortConfig extracts supported effort levels and current default from ACP `configOptions`.
func ExtractEffortConfig(configOptions []json.RawMessage) ([]string, *string) {
	opt, ok := configOptionIn(configOptions, "thought_level")
	if !ok {
		opt, ok = configOptionIn(configOptions, "reasoning_effort")
	}
	if !ok {
		return []string{}, nil
	}
	vals := selectValues(opt)
	levels := make([]string, 0, len(vals))
	for _, vn := range vals {
		levels = append(levels, vn.value)
	}
	var def *string
	if cur, ok := strOf(opt, "currentValue"); ok {
		c := cur
		def = &c
	}
	return levels, def
}

// ModelsOf extracts advertised models from an ACP `session/new` / `session/resume` / `session/load` reply.
func ModelsOf(session json.RawMessage) []core.ModelInfo {
	cur, hasCur := currentModel(session)
	configOpts, _ := sessionConfigOptions(session)
	sessionEfforts, sessionDefEffort := ExtractEffortConfig(configOpts)
	var models []core.ModelInfo
	if opt, ok := configOption(session, "model"); ok {
		optObj := decodeJSONObj(opt)
		var rawItems []json.RawMessage
		if optObj != nil {
			for _, entry := range decodeJSONArray(optObj["options"]) {
				eObj := decodeJSONObj(entry)
				if eObj == nil {
					continue
				}
				if sub := decodeJSONArray(eObj["options"]); sub != nil {
					rawItems = append(rawItems, sub...)
				} else {
					rawItems = append(rawItems, entry)
				}
			}
		}
		for _, item := range rawItems {
			val, okVal := strOf(item, "value")
			if !okVal || strings.TrimSpace(val) == "" {
				continue
			}
			name, hasName := strOf(item, "name")
			if !hasName || strings.TrimSpace(name) == "" {
				name = val
			}
			mi := core.NewModelInfo(val, name)
			inEffect := hasCur && val == cur
			if thinkingRaw, hasThinking := jsonPointer(item, "/_meta/minimax-code~1model/thinking"); hasThinking && !isJSONNull(thinkingRaw) {
				tObj := decodeJSONObj(thinkingRaw)
				var ownEfforts []string
				if tObj != nil {
					for _, eo := range decodeJSONArray(tObj["effortOptions"]) {
						if s, okS := decodeJSONString(eo); okS && strings.TrimSpace(s) != "" {
							ownEfforts = append(ownEfforts, strings.TrimSpace(s))
						}
					}
				}
				if len(ownEfforts) > 0 {
					mi.EffortLevels = ownEfforts
				} else if inEffect && len(sessionEfforts) > 0 {
					mi.EffortLevels = append([]string(nil), sessionEfforts...)
				}
				if def, okDef := strOf(thinkingRaw, "defaultEffort"); okDef && slices.Contains(mi.EffortLevels, def) {
					d := def
					mi.DefaultEffort = &d
				} else if inEffect && sessionDefEffort != nil && slices.Contains(mi.EffortLevels, *sessionDefEffort) {
					d := *sessionDefEffort
					mi.DefaultEffort = &d
				}
			}
			models = append(models, mi)
		}
	} else if availRaw, ok := jsonPointer(session, "/models/availableModels"); ok {
		for _, m := range decodeJSONArray(availRaw) {
			id, hasID := strOf(m, "modelId")
			if !hasID {
				continue
			}
			name, hasName := strOf(m, "name")
			if !hasName {
				name = id
			}
			models = append(models, core.NewModelInfo(id, name))
		}
	}
	if hasCur {
		for i := range models {
			if models[i].ID == cur {
				models[i].IsDefault = true
			}
		}
	}
	if models == nil {
		return []core.ModelInfo{}
	}
	return models
}

func currentModel(session json.RawMessage) (string, bool) {
	if opt, ok := configOption(session, "model"); ok {
		if cur, ok := strOf(opt, "currentValue"); ok {
			return cur, true
		}
	}
	if raw, ok := jsonPointer(session, "/models/currentModelId"); ok {
		if s, ok := decodeJSONString(raw); ok {
			return s, true
		}
	}
	return "", false
}

func sessionConfigOptions(reply json.RawMessage) ([]json.RawMessage, bool) {
	obj := decodeJSONObj(reply)
	if obj == nil {
		return nil, false
	}
	arr := decodeJSONArray(obj["configOptions"])
	if arr == nil {
		return nil, false
	}
	return arr, true
}

const (
	// OpencodeChildUpdatesCap is declared in clientCapabilities._meta on OpenCode >= 2.3.0.
	OpencodeChildUpdatesCap = "opencode/child-session-updates"
	// OpencodeChildUpdateMethod is the ACP extension notification emitted for background children on OpenCode >= 2.3.0.
	OpencodeChildUpdateMethod = "opencode/session/child_update"
	// OpencodeSteeringMethod is OpenCode v2's mid-turn steering JSON-RPC request method (2.2.7+).
	OpencodeSteeringMethod = "_session/steering"
)

// OpencodeRelease represents a parsed `opencode --version` release line (`major` 1 or 2).
type OpencodeRelease struct {
	Major      int
	Minor      int
	Patch      int
	Prerelease bool
	Version    string
}

// IsOpencodeRuntime reports whether runtimeID identifies OpenCode (`opencode` or `acp:opencode`).
func IsOpencodeRuntime(runtimeID string) bool {
	switch strings.ToLower(strings.TrimSpace(runtimeID)) {
	case "opencode", "acp:opencode":
		return true
	default:
		return false
	}
}

// ParseOpencodeRelease parses an `opencode --version` stdout line (`1.18.30`, `opencode v2.3.0`, `2.2.0-beta`).
func ParseOpencodeRelease(raw string) (*OpencodeRelease, bool) {
	line := strings.TrimSpace(raw)
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	lower := strings.ToLower(line)
	if strings.HasPrefix(lower, "opencode") {
		line = strings.TrimSpace(line[len("opencode"):])
	}
	line = strings.TrimPrefix(strings.TrimPrefix(line, "v"), "V")
	if line == "" {
		return nil, false
	}
	// Strip whitespace tail if any
	if fields := strings.Fields(line); len(fields) > 0 {
		line = fields[0]
	}
	base := line
	prerelease := false
	if dash := strings.IndexAny(base, "-+"); dash >= 0 {
		if base[dash] == '-' {
			prerelease = true
		}
		base = base[:dash]
	}
	parts := strings.Split(base, ".")
	if len(parts) != 3 {
		return nil, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	minV, err2 := strconv.Atoi(parts[1])
	pat, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || (maj != 1 && maj != 2) || minV < 0 || pat < 0 {
		return nil, false
	}
	return &OpencodeRelease{
		Major:      maj,
		Minor:      minV,
		Patch:      pat,
		Prerelease: prerelease,
		Version:    line,
	}, true
}

// AtLeastV2 reports whether rel is OpenCode v2 at or above (minor, patch), treating a prerelease of the floor itself as below floor.
func (r *OpencodeRelease) AtLeastV2(minor, patch int) bool {
	if r == nil || r.Major != 2 {
		return false
	}
	if r.Minor != minor {
		return r.Minor > minor
	}
	if r.Patch != patch {
		return r.Patch > patch
	}
	return !r.Prerelease
}

// HasOpencodeBackgroundChildUpdates reports whether rel is OpenCode >= 2.3.0 (non-prerelease).
func HasOpencodeBackgroundChildUpdates(rel *OpencodeRelease) bool {
	return rel.AtLeastV2(3, 0)
}

func probeOpencodeRelease(ctx context.Context, binary string) *OpencodeRelease {
	pCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(pCtx, binary, "--version").Output()
	if err != nil {
		return nil
	}
	rel, ok := ParseOpencodeRelease(string(out))
	if !ok {
		return nil
	}
	return rel
}

// OpencodeSteeringAdvertised checks whether an ACP `initialize` reply advertises `_meta.steering.supported === true`.
func OpencodeSteeringAdvertised(initReply json.RawMessage) bool {
	v, ok := jsonPointer(initReply, "/_meta/steering/supported")
	if !ok {
		return false
	}
	b, isBool := decodeJSONBool(v)
	return isBool && b
}

func (s *acpShared) linkOpencodeSpawnedChild(update json.RawMessage) {
	if !IsOpencodeRuntime(s.runtimeID) {
		return
	}
	su, _ := strOf(update, "sessionUpdate")
	if su != "tool_call" && su != "tool_call_update" {
		return
	}
	rawChild, ok := jsonPointer(update, "/rawOutput/metadata/sessionID")
	if !ok {
		return
	}
	childID, okStr := decodeJSONString(rawChild)
	if !okStr || childID == "" {
		return
	}
	root := s.getAcpSessionID()
	if root == "" || childID == root {
		return
	}
	s.childrenMu.Lock()
	_, exists := s.children[childID]
	if !exists {
		path := []string{childID}
		s.children[childID] = path
		if sc := s.corePtr.Load(); sc != nil {
			sc.ChildSession(root, childID, path)
		}
	}
	s.childrenMu.Unlock()
}

func (s *acpShared) onOpencodeChildUpdate(ctx context.Context, rawLine string, params json.RawMessage) {
	childID, okC := strOf(params, "childSessionId")
	parentID, okP := strOf(params, "parentSessionId")
	if !okC || !okP || childID == "" || parentID == "" || childID == parentID {
		return
	}
	s.childrenMu.Lock()
	var childPath []string
	if existing, ok := s.children[childID]; ok {
		childPath = append([]string(nil), existing...)
	} else {
		root := s.getAcpSessionID()
		if pPath, okParent := s.children[parentID]; okParent {
			childPath = append(append([]string(nil), pPath...), childID)
		} else if parentID != root && parentID != "" {
			childPath = []string{parentID, childID}
		} else {
			childPath = []string{childID}
		}
		s.children[childID] = childPath
		if sc := s.corePtr.Load(); sc != nil {
			sc.ChildSession(parentID, childID, childPath)
		}
	}
	s.childrenMu.Unlock()

	msgType, _ := strOf(params, "type")
	switch msgType {
	case "update":
		pObj := decodeJSONObj(params)
		if pObj == nil || isJSONNull(pObj["update"]) {
			return
		}
		synth := mustMarshalJSON(struct {
			SessionID string          `json:"sessionId"`
			Update    json.RawMessage `json:"update"`
		}{
			SessionID: childID,
			Update:    pObj["update"],
		})
		s.onUpdate(ctx, rawLine, synth)
	case "status":
		sc := s.corePtr.Load()
		if sc == nil {
			return
		}
		statusStr, _ := strOf(params, "status")
		titleStr, hasTitle := strOf(params, "title")
		frame := sc.RecordRaw(OpencodeChildUpdateMethod+"/status", childPath, rawLine, params)
		switch statusStr {
		case "created":
			var taskPtr *string
			if hasTitle && strings.TrimSpace(titleStr) != "" {
				t := strings.TrimSpace(titleStr)
				taskPtr = &t
			}
			frame.Emit(childPath, core.EventKind{
				Type:           core.EventSubagentSpawned,
				ParentThreadID: parentID,
				ThreadID:       childID,
				Task:           taskPtr,
			})
		case "running":
			frame.Emit(childPath, core.EventKind{
				Type:     core.EventSubagentStatusChanged,
				ThreadID: childID,
				Status:   core.SubagentRunning,
			})
		case "completed":
			frame.Emit(childPath, core.EventKind{
				Type:     core.EventSubagentStatusChanged,
				ThreadID: childID,
				Status:   core.SubagentCompleted,
			})
		case "failed":
			frame.Emit(childPath, core.EventKind{
				Type:     core.EventSubagentStatusChanged,
				ThreadID: childID,
				Status:   core.SubagentErrored,
			})
		case "interrupted":
			frame.Emit(childPath, core.EventKind{
				Type:     core.EventSubagentStatusChanged,
				ThreadID: childID,
				Status:   core.SubagentInterrupted,
			})
		}
		frame.Close()
	}
}

func dispatchOpencodeV2Steer(ctx context.Context, conn *jsonRPCConn, sessionID string, blocks []json.RawMessage) error {
	steerCtx, cancel := context.WithTimeout(ctx, configTimeout)
	defer cancel()
	params := mustMarshalJSON(struct {
		SessionID string            `json:"sessionId"`
		Prompt    []json.RawMessage `json:"prompt"`
	}{
		SessionID: sessionID,
		Prompt:    blocks,
	})
	res, rErr, ioErr := conn.sendRequest(steerCtx, OpencodeSteeringMethod, params)
	if ioErr != nil {
		return ioErr
	}
	if rErr != nil {
		return core.Rejected(core.RejectionRuntimeRefused, acpError(OpencodeSteeringMethod, rErr))
	}
	outcome, _ := strOf(res, "outcome")
	switch outcome {
	case "injected":
		return nil
	case "promptRequired", "noRunningTurn":
		return core.Rejected(core.RejectionNoActiveTurn, "no running turn to steer")
	default:
		if outcome == "" {
			return nil
		}
		return core.Rejected(core.RejectionRuntimeRefused, "opencode steering answered outcome: "+outcome)
	}
}

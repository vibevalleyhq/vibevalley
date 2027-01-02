package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/agent"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

var _ RuntimePort = (*Bridge)(nil)

var ensurePathOnce sync.Once

// EnsureUserToolPath augments the process PATH with standard user/Homebrew CLI tool
// directories (~/.local/bin, /opt/homebrew/bin, /usr/local/bin, ~/.bun/bin, ~/.cargo/bin)
// when present on disk, so unpackaged GUI launches and oar.DefaultRuntimes() reliably
// locate `/Users/<user>/.local/bin/agy`, `claude`, `codex`, `opencode`, etc.
func ensureUserToolPathImpl() {
	ensurePathOnce.Do(func() {
		home, _ := os.UserHomeDir()
		candidates := make([]string, 0, 6)
		if home != "" {
			candidates = append(candidates,
				filepath.Join(home, ".local", "bin"),
				filepath.Join(home, ".npm-global", "bin"),
				filepath.Join(home, ".bun", "bin"),
				filepath.Join(home, ".cargo", "bin"),
			)
		}
		candidates = append(candidates, "/opt/homebrew/bin", "/usr/local/bin")

		sep := string(os.PathListSeparator)
		cur := os.Getenv("PATH")
		existing := make(map[string]bool)
		var parts []string
		for p := range strings.SplitSeq(cur, sep) {
			if p != "" {
				existing[filepath.Clean(p)] = true
				parts = append(parts, p)
			}
		}
		changed := false
		for _, dir := range candidates {
			clean := filepath.Clean(dir)
			if existing[clean] {
				continue
			}
			if st, err := os.Stat(clean); err == nil && st.IsDir() {
				parts = append(parts, clean)
				existing[clean] = true
				changed = true
			}
		}
		if changed {
			_ = os.Setenv("PATH", strings.Join(parts, sep))
		}
	})
}

type managedLiveSession struct {
	sessionID string
	machineID string
	runtimeID string
	cwd       string
	sess      oarcore.Session

	mu                  sync.Mutex
	active              *activeTurnState
	disposed            bool
	appliedModel        *string
	appliedEffort       *string
	appliedPerm         protocol.SessionPermissionMode
	appliedQuestions    bool
	appliedAppendSys    *string
	appliedMcpJSON      string
	lastTitle           string
	lastResumeID        *string
	resumeSynced        bool
	onTitle             func(string)
	onResumeID          func(*string)
	titleWatchStop      context.CancelFunc
	pendingSystemPrefix string
	pendingHandoff      string
	pendingPermRules    map[string]string
}

type activeTurnState struct {
	runID string
	sink  LiveTurnSink
	done  chan struct{}
	once  sync.Once
}

func (t *activeTurnState) finish() {
	if t == nil {
		return
	}
	t.once.Do(func() {
		close(t.done)
	})
}

func (t *activeTurnState) finishWith(outcome protocol.Outcome, detail string) {
	if t == nil {
		return
	}
	t.once.Do(func() {
		if t.sink.OnTurnFinished != nil {
			t.sink.OnTurnFinished(outcome, detail)
		}
		close(t.done)
	})
}

// NormalizeRuntimeID canonicalizes runtime aliases such as "agy" and "acp:antigravity"
// to VibeValley's wire runtime ID ("antigravity").
func (b *Bridge) NormalizeRuntimeID(id string) string {
	return NormalizeRuntimeAlias(id)
}

// RegisterRuntime registers a runtime into the Bridge registry safely under registryMu.
func (b *Bridge) RegisterRuntime(rt oarcore.Runtime) {
	b.registryMu.Lock()
	b.Registry.Register(rt)
	b.registryMu.Unlock()
}

func (b *Bridge) resolveRuntime(id string) oarcore.Runtime {
	norm := b.NormalizeRuntimeID(id)
	b.registryMu.RLock()
	defer b.registryMu.RUnlock()
	if rt := b.Registry.Get(norm); rt != nil {
		return rt
	}
	if rt := b.Registry.Get(id); rt != nil {
		return rt
	}
	return nil
}

func applyBinPathOverride(runtimeID string, binPath string) {
	if spec, ok := oarcore.LookupRuntimeSpec(runtimeID); ok && spec.Binary != "" {
		oarcore.SetBinary(spec.Binary, strings.TrimSpace(binPath))
	}
}

func convertModelEntries(models []oarcore.ModelInfo) []protocol.ModelEntry {
	out := make([]protocol.ModelEntry, 0, len(models))
	for _, m := range models {
		name := strings.TrimSpace(m.DisplayName)
		if name == "" {
			name = m.ID
		}
		efforts := m.EffortLevels
		if efforts == nil {
			efforts = []string{}
		}
		out = append(out, protocol.ModelEntry{
			Id:            m.ID,
			Name:          name,
			EffortLevels:  efforts,
			DefaultEffort: m.DefaultEffort,
			IsDefault:     m.IsDefault,
		})
	}
	return out
}

func toOARPermissionMode(mode protocol.SessionPermissionMode) oarcore.PermissionMode {
	switch mode {
	case protocol.SessionPermissionModeAsk:
		return oarcore.PermissionAsk
	case protocol.SessionPermissionModeAcceptEdits:
		return oarcore.PermissionAcceptEdits
	case protocol.SessionPermissionModePlan:
		return oarcore.PermissionPlan
	default:
		return oarcore.PermissionBypass
	}
}

func toOARPermissionDecision(d protocol.SessionPermissionDecision, msg *string) oarcore.PermissionDecision {
	switch d {
	case protocol.SessionPermissionDecisionAllowAlways:
		return oarcore.AllowAlways()
	case protocol.SessionPermissionDecisionAllowOnce:
		return oarcore.AllowOnce()
	default:
		return oarcore.Deny(msg)
	}
}

func toOAREnv(envMap map[string]string) []oarcore.EnvVar {
	if len(envMap) == 0 {
		return nil
	}
	out := make([]oarcore.EnvVar, 0, len(envMap))
	for k, v := range envMap {
		if strings.TrimSpace(k) != "" {
			out = append(out, oarcore.EnvVar{Key: k, Value: v})
		}
	}
	return out
}

// OpenSession opens or reuses a persistent live OAR session for req.SessionID.
func (b *Bridge) resolveSessionMcpServers(sessionID, normRT string, extras []protocol.MCPServer) []oarcore.McpServer {
	if normRT == agent.ID {
		return nil
	}
	var out []oarcore.McpServer
	if srv := b.mcpServerForSession(sessionID, normRT); srv != nil {
		out = append(out, *srv)
	}
	for _, extra := range extras {
		if srv, ok := protocolMcpToOAR(extra); ok && !strings.EqualFold(srv.Name, "vibevalley") {
			out = append(out, srv)
		}
	}
	return out
}

func canonicalMcpServersJSON(servers []protocol.MCPServer) string {
	if len(servers) == 0 {
		return ""
	}
	raw, err := json.Marshal(servers)
	if err != nil {
		return ""
	}
	return string(raw)
}

func protocolMcpToOAR(m protocol.MCPServer) (oarcore.McpServer, bool) {
	switch m.Type {
	case protocol.MCPServerTypeHttp:
		if m.Http == nil || strings.TrimSpace(m.Http.Name) == "" || strings.TrimSpace(m.Http.Url) == "" {
			return oarcore.McpServer{}, false
		}
		hdrs := make([]oarcore.EnvVar, 0, len(m.Http.Headers))
		for k, v := range m.Http.Headers {
			if strings.EqualFold(k, "MCP-Protocol-Version") {
				continue
			}
			hdrs = append(hdrs, oarcore.EnvVar{Key: k, Value: v})
		}
		return oarcore.NewHttpMcpServer(strings.TrimSpace(m.Http.Name), strings.TrimSpace(m.Http.Url), hdrs), true
	case protocol.MCPServerTypeStdio:
		if m.Stdio == nil || strings.TrimSpace(m.Stdio.Name) == "" || strings.TrimSpace(m.Stdio.Command) == "" {
			return oarcore.McpServer{}, false
		}
		env := make([]oarcore.EnvVar, 0, len(m.Stdio.Env))
		for k, v := range m.Stdio.Env {
			env = append(env, oarcore.EnvVar{Key: k, Value: v})
		}
		return oarcore.NewStdioMcpServer(strings.TrimSpace(m.Stdio.Name), strings.TrimSpace(m.Stdio.Command), slices.Clone(m.Stdio.Args), env, nil), true
	default:
		return oarcore.McpServer{}, false
	}
}

func (b *Bridge) OpenSession(ctx context.Context, req LiveSessionOpen) error {
	_, err := b.getOrOpenManagedSession(ctx, req)
	return err
}

func (b *Bridge) getOrOpenManagedSession(ctx context.Context, req LiveSessionOpen) (*managedLiveSession, error) {
	EnsureUserToolPath()
	machineID := strings.TrimSpace(req.MachineID)
	if machineID == "" {
		machineID = protocol.LocalMachineId
	}
	normRT := b.NormalizeRuntimeID(req.RuntimeID)
	hostQuestions := true
	if req.UserQuestions != nil {
		hostQuestions = *req.UserQuestions
	}
	b.liveMu.Lock()
	existing := b.liveSessions[req.SessionID]
	if existing != nil && req.UserQuestions == nil {
		existing.mu.Lock()
		hostQuestions = existing.appliedQuestions
		existing.mu.Unlock()
	}
	b.liveMu.Unlock()
	var appendSysChanged bool
	if existing != nil && !existing.isDead() {
		if existing.machineID == machineID && existing.runtimeID == normRT && existing.reconcileConfig(ctx, req, hostQuestions) {
			return existing, nil
		}
		existing.mu.Lock()
		appendSysChanged = !sameOptString(existing.appliedAppendSys, copyOptString(req.AppendSystemPrompt))
		existing.mu.Unlock()
		if req.Resume == nil && existing.machineID == machineID && existing.runtimeID == normRT {
			req.Resume = existing.cachedResumeID()
		}
		b.evictIdleSession(existing)
	}

	var rt oarcore.Runtime
	if machineID == protocol.LocalMachineId {
		rt = b.resolveRuntime(normRT)
		if rt == nil {
			return nil, fmt.Errorf("runtimebridge: unknown runtime %q", req.RuntimeID)
		}
	} else {
		if b.Machines == nil {
			return nil, fmt.Errorf("runtimebridge: machine service unavailable for %q", machineID)
		}
		m := b.Machines.Registry().Get(machineID)
		if m == nil {
			return nil, fmt.Errorf("runtimebridge: remote machine %q is not registered", machineID)
		}
		if desc := m.Descriptor(); desc.Status != protocol.MachineStatusOnline {
			return nil, fmt.Errorf("runtimebridge: remote machine %q is %s", machineID, desc.Status)
		}
		rt = m.Runtime(normRT)
		if rt == nil && req.RuntimeID != "" && req.RuntimeID != normRT {
			rt = m.Runtime(req.RuntimeID)
		}
		if rt == nil {
			return nil, fmt.Errorf("runtimebridge: runtime %q not available on machine %q", req.RuntimeID, machineID)
		}
	}
	cwd := strings.TrimSpace(req.Cwd)
	if cwd == "" && machineID == protocol.LocalMachineId {
		cwd = os.TempDir()
	}
	var resumeOpt *string
	if req.Resume != nil && strings.TrimSpace(*req.Resume) != "" && rt.Capabilities().Resume {
		r := strings.TrimSpace(*req.Resume)
		resumeOpt = &r
	}
	envVars, appendSys, inlineSysPrefix := b.resolveSessionEnvAndPromptFallback(normRT, rt, req, resumeOpt != nil, appendSysChanged)
	b.seedSessionAllowedRules(req.SessionID, req.AllowedRules)
	opts := oarcore.SessionOptions{
		Cwd:                   cwd,
		Model:                 req.Model,
		Effort:                req.Effort,
		PermissionMode:        toOARPermissionMode(req.PermissionMode),
		AllowedRules:          slices.Clone(req.AllowedRules),
		OnAllowRule:           func(rule string) { b.persistSessionAllowedRule(req.SessionID, rule) },
		Env:                   envVars,
		Resume:                resumeOpt,
		AppendSystemPrompt:    appendSys,
		AdditionalDirectories: append([]string(nil), req.AdditionalDirectories...),
	}
	if hostQuestions {
		opts.UserQuestions = oarcore.UserQuestionsHost
	}
	if req.BinPath != nil && strings.TrimSpace(*req.BinPath) != "" {
		opts.BinPath = strings.TrimSpace(*req.BinPath)
	}
	opts.McpServers = b.resolveSessionMcpServers(req.SessionID, normRT, req.McpServers)

	openCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	sess, err := rt.Open(openCtx, opts)
	if err != nil && opts.Resume != nil && shouldFallbackFromResumeError(err) {
		slog.Warn("runtimebridge.open.resume_fallback",
			"session_id", req.SessionID,
			"runtime", normRT,
			"resume_id", *opts.Resume,
			"err", err,
		)
		opts.Resume = nil
		sess, err = rt.Open(openCtx, opts)
	}
	if err != nil {
		return nil, fmt.Errorf("runtimebridge: open %s session: %w", normRT, err)
	}

	var pendingHandoff string
	if opts.Resume == nil && req.HandoffContext != nil {
		pendingHandoff = strings.TrimSpace(req.HandoffContext())
	}

	ms := &managedLiveSession{
		sessionID:           req.SessionID,
		machineID:           machineID,
		runtimeID:           normRT,
		cwd:                 cwd,
		sess:                sess,
		appliedModel:        copyOptString(req.Model),
		appliedEffort:       copyOptString(req.Effort),
		appliedPerm:         req.PermissionMode,
		appliedQuestions:    hostQuestions,
		appliedAppendSys:    copyOptString(req.AppendSystemPrompt),
		appliedMcpJSON:      canonicalMcpServersJSON(req.McpServers),
		pendingSystemPrefix: inlineSysPrefix,
		pendingHandoff:      pendingHandoff,
		pendingPermRules:    make(map[string]string),
	}

	b.liveMu.Lock()
	if prev, ok := b.liveSessions[req.SessionID]; ok && prev != nil && !prev.isDead() {
		b.liveMu.Unlock()
		b.tasks.Go("oar-session-dispose-dup-"+req.SessionID, func(_ context.Context) {
			closeCtx, c := context.WithTimeout(context.Background(), 3*time.Second)
			defer c()
			sess.Dispose(closeCtx)
		})
		return prev, nil
	}
	b.liveSessions[req.SessionID] = ms
	b.liveMu.Unlock()
	b.recordRuntimeConv(sess.ID(), req.SessionID)

	// Subscribe synchronously before returning so no early events from a fast Prompt can be missed.
	rx := sess.Events()
	b.tasks.Go("oar-session-pump-"+req.SessionID, func(_ context.Context) {
		b.pumpLiveSession(ms, rx)
	})
	return ms, nil
}

func (m *managedLiveSession) isDead() bool {
	m.mu.Lock()
	disposed := m.disposed
	m.mu.Unlock()
	if disposed || m.sess == nil {
		return true
	}
	st := m.sess.Status()
	return st == oarcore.StatusEnded || st == oarcore.StatusFailed
}

func (b *Bridge) pumpLiveSession(ms *managedLiveSession, rx <-chan oarcore.Event) {
	for ev := range rx {
		ms.syncMetadata()
		ms.mu.Lock()
		turn := ms.active
		ms.mu.Unlock()
		if turn == nil {
			continue
		}
		sink := turn.sink
		k := ev.Kind
		switch k.Type {
		case oarcore.EventThinkingDelta:
			if sink.OnThinkingDelta != nil {
				sink.OnThinkingDelta(k.Text)
			}
		case oarcore.EventTextDelta:
			if sink.OnTextDelta != nil {
				sink.OnTextDelta(k.Text)
			}
		case oarcore.EventToolCallStarted:
			if sink.OnToolCallStart != nil {
				sink.OnToolCallStart(k.ID, k.Name, k.Input)
			}
		case oarcore.EventToolCallFinished:
			if sink.OnToolCallEnd != nil {
				sink.OnToolCallEnd(k.ID, k.Name, k.OK, k.Output)
			}
		case oarcore.EventPermissionRequested:
			b.handleLivePermissionRequested(ms, ms.sessionID, k, sink)
		case oarcore.EventPermissionResolved:
			dispatchLivePermissionResolved(k, sink)
		case oarcore.EventPlanProposed:
			if sink.OnPlanProposed != nil {
				sink.OnPlanProposed(k.RequestID, k.Plan)
			}
		case oarcore.EventInteractionResolved:
			dispatchLiveInteractionResolved(k, sink)
		case oarcore.EventInteractionRequested:
			if sink.OnInteractionRequest != nil {
				var qItems []protocol.SessionQuestionItem
				if k.QuestionPrompt != nil && len(k.QuestionPrompt.Questions) > 0 {
					qItems = slices.Clone(k.QuestionPrompt.Questions)
				} else {
					opts := make([]protocol.SessionInteractionOption, 0, len(k.Options))
					for _, o := range k.Options {
						opts = append(opts, protocol.SessionInteractionOption{
							ID:          o.ID,
							Label:       o.Label,
							Description: o.Description,
							Warning:     o.Warning,
						})
					}
					qItems = []protocol.SessionQuestionItem{{
						ID:          "q1",
						Question:    k.QuestionText,
						Header:      k.Header,
						Options:     opts,
						MultiSelect: k.MultiSelect,
						AllowOther:  k.AllowCustom,
					}}
				}
				sink.OnInteractionRequest(protocol.SessionInteractionRequest{
					RequestId: k.RequestID,
					Questions: qItems,
				})
			}
		case oarcore.EventContextCompacted:
			if sink.OnContextCompacted != nil {
				sink.OnContextCompacted(k.Trigger)
			}
		case oarcore.EventSubagentSpawned:
			if sink.OnSubagentActivity != nil {
				name, detail := "", ""
				if k.AgentName != nil {
					name = *k.AgentName
				}
				if k.Task != nil {
					detail = *k.Task
				}
				sink.OnSubagentActivity(sessionmodel.SubagentActivity{
					ThreadID:  k.ThreadID,
					AgentName: name,
					Phase:     sessionmodel.SubagentPhaseSpawned,
					Detail:    detail,
				})
			}
		case oarcore.EventSubagentStatusChanged:
			if sink.OnSubagentActivity != nil {
				detail := ""
				if k.MessageOpt != nil {
					detail = *k.MessageOpt
				}
				sink.OnSubagentActivity(sessionmodel.SubagentActivity{
					ThreadID: k.ThreadID,
					Phase:    sessionmodel.NormalizeSubagentActivityPhase(string(k.Status)),
					Detail:   detail,
				})
			}
		case oarcore.EventSubagentWait:
			if sink.OnSubagentActivity != nil {
				phase := sessionmodel.SubagentPhaseResumed
				if k.Waiting {
					phase = sessionmodel.SubagentPhaseWaiting
				}
				sink.OnSubagentActivity(sessionmodel.SubagentActivity{
					ThreadID: k.ThreadID,
					Phase:    phase,
					Targets:  slices.Clone(k.Targets),
				})
			}
		case oarcore.EventSubagentMessage:
			if sink.OnSubagentActivity != nil {
				sink.OnSubagentActivity(sessionmodel.SubagentActivity{
					ThreadID: k.ThreadID,
					Phase:    sessionmodel.SubagentPhaseRunning,
					Detail:   k.Text,
				})
			}
		case oarcore.EventError:
			if sink.OnError != nil {
				sink.OnError(k.Message)
			}
		case oarcore.EventTurnFinished:
			ms.syncMetadata()
			if sink.OnUsage != nil {
				if tok, ok := convertEventTokens(k.Usage); ok {
					sink.OnUsage(tok)
				}
			}
			outcome := protocol.OutcomeCompleted
			switch k.Reason {
			case oarcore.StopAborted:
				outcome = protocol.OutcomeInterrupted
			case oarcore.StopError:
				outcome = protocol.OutcomeFailed
			}
			ms.mu.Lock()
			if ms.active == turn {
				ms.active = nil
			}
			ms.mu.Unlock()
			turn.finishWith(outcome, string(k.Reason))
			b.schedulePostTurnTitleWatch(ms)
		case oarcore.EventSessionEnded:
			ms.syncMetadata()
			ms.mu.Lock()
			ms.stopTitleWatchLocked()
			if ms.active == turn {
				ms.active = nil
			}
			ms.mu.Unlock()
			turn.finishWith(protocol.OutcomeCompleted, "session_ended")
		}
	}

	// Channel closed: ensure any in-flight turn terminates cleanly.
	ms.mu.Lock()
	ms.disposed = true
	ms.stopTitleWatchLocked()
	turn := ms.active
	ms.active = nil
	ms.mu.Unlock()
	if turn != nil {
		turn.finishWith(protocol.OutcomeFailed, "session_closed")
	}

	b.liveMu.Lock()
	stillCurrent := b.liveSessions[ms.sessionID] == ms
	if stillCurrent {
		delete(b.liveSessions, ms.sessionID)
	}
	b.liveMu.Unlock()
	if stillCurrent {
		b.clearRuntimeConv(ms.sessionID)
		b.notifySessionClosed(ms.sessionID)
	}
}

// HasActiveTurn reports whether sessionID currently has an active in-flight turn.
func (b *Bridge) HasActiveTurn(sessionID string) bool {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil {
		return false
	}
	ms.mu.Lock()
	active := !ms.disposed && ms.active != nil
	ms.mu.Unlock()
	return active
}

// SendTurn ensures a persistent live session is open, sends the user prompt, and waits
// until the streaming turn finishes (or ctx is cancelled).
func (b *Bridge) SendTurn(ctx context.Context, req LiveTurnRequest, sink LiveTurnSink) error {
	ms, err := b.getOrOpenManagedSession(ctx, req.Open)
	if err != nil {
		if sink.OnError != nil {
			sink.OnError(err.Error())
		}
		if sink.OnTurnFinished != nil {
			sink.OnTurnFinished(protocol.OutcomeFailed, err.Error())
		}
		return err
	}

	turn := &activeTurnState{
		runID: req.RunID,
		sink:  sink,
		done:  make(chan struct{}),
	}
	ms.mu.Lock()
	if ms.disposed {
		ms.mu.Unlock()
		err := fmt.Errorf("runtimebridge: session %q is closed", req.Open.SessionID)
		if sink.OnError != nil {
			sink.OnError(err.Error())
		}
		turn.finishWith(protocol.OutcomeFailed, err.Error())
		return err
	}
	if ms.active != nil {
		activeRunID := ms.active.runID
		ms.mu.Unlock()
		err := fmt.Errorf("runtimebridge: session %q already has active turn %q", req.Open.SessionID, activeRunID)
		if sink.OnError != nil {
			sink.OnError(err.Error())
		}
		turn.finishWith(protocol.OutcomeFailed, err.Error())
		return err
	}
	ms.active = turn
	ms.stopTitleWatchLocked()
	if sink.OnSessionTitle != nil {
		ms.onTitle = sink.OnSessionTitle
	}
	if sink.OnResumeID != nil {
		ms.onResumeID = sink.OnResumeID
	}
	ms.mu.Unlock()
	ms.syncMetadata()

	clearActive := func() {
		ms.mu.Lock()
		if ms.active == turn {
			ms.active = nil
		}
		ms.mu.Unlock()
	}
	defer func() {
		clearActive()
		turn.finish()
		b.scheduleIdleCrewReportDrain(req.Open.SessionID)
	}()

	promptText := req.Prompt
	if handoff := ms.takePendingHandoff(); handoff != "" {
		promptText = handoff + "\n\n" + promptText
	}
	if sysPrefix := ms.takePendingSystemPrefix(); sysPrefix != "" {
		promptText = "<system_context>\n" + sysPrefix + "\n</system_context>\n\n" + promptText
	}
	blocks := make([]oarcore.ContentBlock, 0, 1+len(req.Attachments))
	if promptText != "" || len(req.Attachments) == 0 {
		blocks = append(blocks, oarcore.TextBlock(promptText))
	}
	for _, att := range req.Attachments {
		if att.Path == "" {
			continue
		}
		if _, ok := oarcore.DetectImageMime(nil, att.Path); ok || isOARRasterImageMime(att.MimeType) {
			blocks = append(blocks, oarcore.ImageBlock(att.Path))
		} else {
			blocks = append(blocks, oarcore.FileBlock(att.Path, nil))
		}
	}

	if err := ms.sess.Prompt(ctx, blocks); err != nil {
		clearActive()
		slog.Warn("runtimebridge.send_turn.prompt_failed", "session_id", req.Open.SessionID, "runtime", ms.runtimeID, "err", err)
		if sink.OnError != nil {
			sink.OnError(err.Error())
		}
		turn.finishWith(protocol.OutcomeFailed, err.Error())
		return err
	}

	select {
	case <-turn.done:
		return nil
	case <-ctx.Done():
		clearActive()
		_ = ms.sess.Abort(context.Background())
		turn.finishWith(protocol.OutcomeInterrupted, "cancelled")
		return ctx.Err()
	}
}

// SteerSession injects mid-turn user input into an active OAR session when its
// runtime advertises Steer capability. Returns (false, nil) when the session is
// idle, closed, or does not support mid-turn steering so callers can fall back to queuing.
func (b *Bridge) SteerSession(ctx context.Context, sessionID, text string) (bool, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false, nil
	}
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil || ms.isDead() {
		return false, nil
	}
	ms.mu.Lock()
	active := ms.active != nil
	sess := ms.sess
	rtID := ms.runtimeID
	ms.mu.Unlock()
	if !active || sess == nil {
		return false, nil
	}
	if rt := b.resolveRuntime(rtID); rt != nil && !rt.Capabilities().Steer {
		return false, nil
	}
	res, err := oarcore.Deliver(ctx, sess, []oarcore.ContentBlock{oarcore.TextBlock(trimmed)}, oarcore.DeliverOptions{
		When: oarcore.DeliverSteer,
	})
	if err != nil {
		return false, err
	}
	return res.Accepted && res.Landed == oarcore.LandedSteered, nil
}

// StopSession aborts the active turn on a live OAR session.
func (b *Bridge) StopSession(ctx context.Context, sessionID string) error {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil || ms.sess == nil {
		return nil
	}
	return ms.sess.Abort(ctx)
}

// CloseSession disposes and removes a persistent live OAR session and any spawned Crew subagents.
func (b *Bridge) CloseSession(ctx context.Context, sessionID string) error {
	closeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b.closeCrewForSession(closeCtx, sessionID)

	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	delete(b.liveSessions, sessionID)
	b.liveMu.Unlock()
	b.clearRuntimeConv(sessionID)
	b.clearSessionToolAlwaysAllowed(sessionID)
	b.notifySessionClosed(sessionID)
	if ms == nil || ms.sess == nil {
		return nil
	}
	ms.mu.Lock()
	ms.disposed = true
	ms.stopTitleWatchLocked()
	ms.mu.Unlock()
	ms.sess.Dispose(closeCtx)
	return nil
}

func (b *Bridge) closeAllLiveSessions(ctx context.Context) {
	b.closeAllSessionCrews(ctx)
	b.liveMu.Lock()
	all := make([]*managedLiveSession, 0, len(b.liveSessions))
	ids := make([]string, 0, len(b.liveSessions))
	for id, ms := range b.liveSessions {
		all = append(all, ms)
		ids = append(ids, id)
		delete(b.liveSessions, id)
	}
	b.liveMu.Unlock()
	for _, id := range ids {
		b.clearRuntimeConv(id)
		b.notifySessionClosed(id)
	}
	for _, ms := range all {
		if ms == nil || ms.sess == nil {
			continue
		}
		closeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ms.sess.Dispose(closeCtx)
		cancel()
	}
}

func (b *Bridge) recordRuntimeConv(convID, sessionID string) {
	cid := strings.TrimSpace(convID)
	sid := strings.TrimSpace(sessionID)
	if b == nil || cid == "" || sid == "" {
		return
	}
	b.runtimeConvMu.Lock()
	if b.runtimeConvToSessionID == nil {
		b.runtimeConvToSessionID = make(map[string]string)
	}
	b.runtimeConvToSessionID[cid] = sid
	b.runtimeConvMu.Unlock()
}

func (b *Bridge) clearRuntimeConv(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if b == nil || sid == "" {
		return
	}
	b.runtimeConvMu.Lock()
	for cid, mapped := range b.runtimeConvToSessionID {
		if mapped == sid {
			delete(b.runtimeConvToSessionID, cid)
		}
	}
	b.runtimeConvMu.Unlock()
}

func (b *Bridge) notifySessionClosed(sessionID string) {
	if b != nil && b.onSessionClosed != nil && strings.TrimSpace(sessionID) != "" {
		b.onSessionClosed(strings.TrimSpace(sessionID))
	}
}

// ResolveSQLiteSessionID maps an in-process runtime conversation ID (including
// "worker:<id>" crew prefixes) back to its owning SQLite session ID ("sess_*").
func (b *Bridge) ResolveSQLiteSessionID(convID string) string {
	trimmed := strings.TrimSpace(convID)
	trimmed = strings.TrimPrefix(trimmed, "worker:")
	if trimmed == "" {
		return ""
	}
	if b != nil {
		b.runtimeConvMu.RLock()
		mapped := b.runtimeConvToSessionID[trimmed]
		b.runtimeConvMu.RUnlock()
		if mapped != "" {
			return mapped
		}
	}
	if strings.HasPrefix(trimmed, "sess_") {
		return trimmed
	}
	return ""
}

func isOARRasterImageMime(mimeType string) bool {
	switch strings.ToLower(strings.TrimSpace(mimeType)) {
	case "image/png", "image/jpeg", "image/jpg", "image/gif", "image/webp":
		return true
	default:
		return false
	}
}

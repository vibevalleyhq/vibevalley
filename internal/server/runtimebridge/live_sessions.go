package runtimebridge

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	agentruntime "vibevalley.dev/vibevalley/pkg/agent/runtime"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

var _ svcagent.LiveRuntimePort = (*Bridge)(nil)

var ensurePathOnce sync.Once

// EnsureUserToolPath augments the process PATH with standard user/Homebrew CLI tool
// directories (~/.local/bin, /opt/homebrew/bin, /usr/local/bin, ~/.bun/bin, ~/.cargo/bin)
// when present on disk, so unpackaged GUI launches and oar.DefaultRuntimes() reliably
// locate `/Users/<user>/.local/bin/agy`, `claude`, `codex`, `opencode`, etc.
func EnsureUserToolPath() {
	ensurePathOnce.Do(func() {
		home, _ := os.UserHomeDir()
		candidates := make([]string, 0, 6)
		if home != "" {
			candidates = append(candidates,
				filepath.Join(home, ".local", "bin"),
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
	runtimeID string
	cwd       string
	sess      oarcore.Session

	mu             sync.Mutex
	active         *activeTurnState
	disposed       bool
	lastTitle      string
	lastResumeID   *string
	resumeSynced   bool
	onTitle        func(string)
	onResumeID     func(*string)
	titleWatchStop context.CancelFunc
}

type activeTurnState struct {
	runID string
	sink  svcagent.LiveTurnSink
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
	return svcagent.NormalizeRuntimeAlias(id)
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
	if strings.TrimSpace(binPath) == "" {
		return
	}
	if spec, ok := oarcore.LookupRuntimeSpec(runtimeID); ok && spec.Binary != "" {
		oar.SetBinary(spec.Binary, strings.TrimSpace(binPath))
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
	case protocol.SessionPermissionModeBypass:
		return oarcore.PermissionBypass
	case protocol.SessionPermissionModeAcceptEdits:
		return oarcore.PermissionAcceptEdits
	case protocol.SessionPermissionModePlan:
		return oarcore.PermissionPlan
	default:
		return oarcore.PermissionAsk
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
func (b *Bridge) OpenSession(ctx context.Context, req svcagent.LiveSessionOpen) error {
	_, err := b.getOrOpenManagedSession(ctx, req)
	return err
}

func (b *Bridge) getOrOpenManagedSession(ctx context.Context, req svcagent.LiveSessionOpen) (*managedLiveSession, error) {
	EnsureUserToolPath()
	b.liveMu.Lock()
	if existing, ok := b.liveSessions[req.SessionID]; ok && existing != nil && !existing.isDead() {
		b.liveMu.Unlock()
		return existing, nil
	}
	b.liveMu.Unlock()

	normRT := b.NormalizeRuntimeID(req.RuntimeID)
	rt := b.resolveRuntime(normRT)
	if rt == nil {
		return nil, fmt.Errorf("runtimebridge: unknown runtime %q", req.RuntimeID)
	}
	cwd := strings.TrimSpace(req.Cwd)
	if cwd == "" {
		cwd = os.TempDir()
	}
	var resumeOpt *string
	if req.Resume != nil && strings.TrimSpace(*req.Resume) != "" && rt.Capabilities().Resume {
		r := strings.TrimSpace(*req.Resume)
		resumeOpt = &r
	}
	opts := oarcore.SessionOptions{
		Cwd:                   cwd,
		Model:                 req.Model,
		Effort:                req.Effort,
		PermissionMode:        toOARPermissionMode(req.PermissionMode),
		Env:                   toOAREnv(req.Env),
		Resume:                resumeOpt,
		AppendSystemPrompt:    req.AppendSystemPrompt,
		AdditionalDirectories: append([]string(nil), req.AdditionalDirectories...),
	}
	if req.BinPath != nil && strings.TrimSpace(*req.BinPath) != "" {
		opts.BinPath = strings.TrimSpace(*req.BinPath)
	}
	if normRT != agentruntime.ID {
		if srv := b.mcpServerForSession(req.SessionID, normRT); srv != nil {
			opts.McpServers = append(opts.McpServers, *srv)
		}
	}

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

	ms := &managedLiveSession{
		sessionID: req.SessionID,
		runtimeID: normRT,
		cwd:       cwd,
		sess:      sess,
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
			if sink.OnPermissionRequest != nil {
				var inStr *string
				if len(k.Input) > 0 {
					s := string(k.Input)
					inStr = &s
				}
				sink.OnPermissionRequest(protocol.SessionPermissionRequest{
					RequestId: k.RequestID,
					Tool:      k.Tool,
					Summary:   k.Summary,
					Input:     inStr,
				})
			}
		case oarcore.EventPlanProposed:
			if sink.OnPlanProposed != nil {
				sink.OnPlanProposed(k.RequestID, k.Plan)
			}
		case oarcore.EventInteractionRequested:
			if sink.OnInteractionRequest != nil {
				opts := make([]protocol.SessionInteractionOption, 0, len(k.Options))
				for _, o := range k.Options {
					opts = append(opts, protocol.SessionInteractionOption{
						Id:          o.ID,
						Label:       o.Label,
						Description: o.Description,
						Warning:     o.Warning,
					})
				}
				sink.OnInteractionRequest(protocol.SessionInteractionRequest{
					RequestId:   k.RequestID,
					Question:    k.QuestionText,
					Options:     opts,
					AllowCustom: k.AllowCustom,
					Header:      k.Header,
					MultiSelect: k.MultiSelect,
				})
			}
		case oarcore.EventContextCompacted:
			if sink.OnContextCompacted != nil {
				sink.OnContextCompacted(k.Trigger)
			}
		case oarcore.EventSubagentSpawned:
			if sink.OnSubagentActivity != nil {
				name := ""
				if k.AgentName != nil {
					name = *k.AgentName
				}
				detail := ""
				if k.Task != nil {
					detail = *k.Task
				}
				sink.OnSubagentActivity(k.ThreadID, name, "spawned", detail)
			}
		case oarcore.EventSubagentStatusChanged:
			if sink.OnSubagentActivity != nil {
				detail := ""
				if k.MessageOpt != nil {
					detail = *k.MessageOpt
				}
				sink.OnSubagentActivity(k.ThreadID, "", string(k.Status), detail)
			}
		case oarcore.EventSubagentWait:
			if sink.OnSubagentActivity != nil {
				st := "resumed"
				if k.Waiting {
					st = "waiting"
				}
				sink.OnSubagentActivity(k.ThreadID, "", st, strings.Join(k.Targets, ", "))
			}
		case oarcore.EventSubagentMessage:
			if sink.OnSubagentActivity != nil {
				sink.OnSubagentActivity(k.ThreadID, "", "message", k.Text)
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
	if cur, ok := b.liveSessions[ms.sessionID]; ok && cur == ms {
		delete(b.liveSessions, ms.sessionID)
	}
	b.liveMu.Unlock()
}

func convertEventTokens(u oarcore.Usage) (protocol.EventTokens, bool) {
	if u.InputTokens == nil && u.OutputTokens == nil && u.CacheReadTokens == nil && u.CostUSD == nil {
		return protocol.EventTokens{}, false
	}
	var tok protocol.EventTokens
	if u.InputTokens != nil {
		tok.Input = int64(*u.InputTokens)
	}
	if u.CacheReadTokens != nil {
		tok.CacheRead = int64(*u.CacheReadTokens)
	}
	if u.OutputTokens != nil {
		tok.Output = int64(*u.OutputTokens)
	}
	if u.CacheWriteTokens != nil {
		v := int64(*u.CacheWriteTokens)
		tok.CacheWrite = &v
	}
	if u.ReasoningTokens != nil {
		v := int64(*u.ReasoningTokens)
		tok.Reasoning = &v
	}
	if u.ContextUsedTokens != nil {
		v := int64(*u.ContextUsedTokens)
		tok.ContextUsed = &v
	}
	if u.ContextWindowTokens != nil {
		v := int64(*u.ContextWindowTokens)
		tok.ContextWindow = &v
	}
	if u.CostUSD != nil {
		v := int64(*u.CostUSD * 1_000_000)
		tok.CostMicros = &v
	}
	return tok, true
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
func (b *Bridge) SendTurn(ctx context.Context, req svcagent.LiveTurnRequest, sink svcagent.LiveTurnSink) error {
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
	}()

	blocks := make([]oarcore.ContentBlock, 0, 1+len(req.Attachments))
	if req.Prompt != "" || len(req.Attachments) == 0 {
		blocks = append(blocks, oarcore.TextBlock(req.Prompt))
	}
	for _, att := range req.Attachments {
		if att.Path == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(att.MimeType), "image/") {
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

// CloseSession disposes and removes a persistent live OAR session.
func (b *Bridge) CloseSession(ctx context.Context, sessionID string) error {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	delete(b.liveSessions, sessionID)
	b.liveMu.Unlock()
	if ms == nil || ms.sess == nil {
		return nil
	}
	ms.mu.Lock()
	ms.disposed = true
	ms.stopTitleWatchLocked()
	ms.mu.Unlock()
	closeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ms.sess.Dispose(closeCtx)
	return nil
}

// RespondPermission forwards a user permission decision to the live OAR session.
func (b *Bridge) RespondPermission(ctx context.Context, sessionID, requestID string, decision protocol.SessionPermissionDecision, message *string) error {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil || ms.sess == nil {
		return nil
	}
	return ms.sess.RespondPermission(ctx, requestID, toOARPermissionDecision(decision, message))
}

// RespondInteraction forwards a user interaction reply to the live OAR session.
func (b *Bridge) RespondInteraction(ctx context.Context, sessionID, requestID string, optionID *string, optionIDs []string, text *string, cancelled bool) error {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil || ms.sess == nil {
		return nil
	}
	var dec oarcore.InteractionDecision
	switch {
	case cancelled:
		dec = oarcore.InteractionDecision{Kind: oarcore.InteractionCancel}
	case len(optionIDs) > 0:
		dec = oarcore.InteractionDecision{Kind: oarcore.InteractionSelectMany, OptionIDs: append([]string(nil), optionIDs...)}
	case optionID != nil && *optionID != "":
		dec = oarcore.InteractionDecision{Kind: oarcore.InteractionSelect, OptionID: *optionID}
	case text != nil && strings.TrimSpace(*text) != "":
		dec = oarcore.InteractionDecision{Kind: oarcore.InteractionCustom, Text: *text}
	default:
		dec = oarcore.InteractionDecision{Kind: oarcore.InteractionCancel}
	}
	return ms.sess.RespondInteraction(ctx, requestID, dec)
}

// SetConfig forwards model/effort/permissionMode updates to the live OAR session.
func (b *Bridge) SetConfig(ctx context.Context, sessionID string, model, effort *string, mode *protocol.SessionPermissionMode) error {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil || ms.sess == nil {
		return nil
	}
	var pm *oarcore.PermissionMode
	if mode != nil {
		v := toOARPermissionMode(*mode)
		pm = &v
	}
	return ms.sess.SetConfig(ctx, model, effort, pm)
}

// CompactSession requests context compaction on the live OAR session.
func (b *Bridge) CompactSession(ctx context.Context, sessionID string) (string, error) {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil || ms.sess == nil {
		return "compacted session history", nil
	}
	res, err := ms.sess.Control(ctx, oarcore.ActionCompact, "", "", "")
	if err != nil {
		return "", err
	}
	if res.Reason != "" {
		return res.Reason, nil
	}
	return "compacted session history", nil
}

// ReadChildTranscript reads Antigravity / subagent child steps from the live OAR session.
func (b *Bridge) ReadChildTranscript(sessionID, conversationID string, limit int) []protocol.SessionChildStep {
	b.liveMu.Lock()
	ms := b.liveSessions[sessionID]
	b.liveMu.Unlock()
	if ms == nil || ms.sess == nil {
		return []protocol.SessionChildStep{}
	}
	if limit <= 0 {
		limit = 50
	}
	raw := ms.sess.ReadChildTranscript(conversationID, limit)
	out := make([]protocol.SessionChildStep, 0, len(raw))
	for _, st := range raw {
		calls := make([]protocol.SessionChildToolCall, 0, len(st.ToolCalls))
		for _, tc := range st.ToolCalls {
			calls = append(calls, protocol.SessionChildToolCall{
				Name: tc.Name,
				Args: tc.Summary,
			})
		}
		var inTok, cacheTok, outTok *int64
		if st.InputTokens != nil {
			v := int64(*st.InputTokens)
			inTok = &v
		}
		if st.CacheReadTokens != nil {
			v := int64(*st.CacheReadTokens)
			cacheTok = &v
		}
		if st.OutputTokens != nil {
			v := int64(*st.OutputTokens)
			outTok = &v
		}
		out = append(out, protocol.SessionChildStep{
			StepIndex:       int64(st.StepIndex),
			Source:          st.Source,
			Kind:            st.Kind,
			Status:          st.Status,
			CreatedAt:       st.CreatedAt,
			Model:           st.Model,
			Thinking:        st.Thinking,
			Content:         st.Content,
			Error:           st.Error,
			ToolCalls:       calls,
			InputTokens:     inTok,
			CacheReadTokens: cacheTok,
			OutputTokens:    outTok,
		})
	}
	return out
}

func (b *Bridge) closeAllLiveSessions(ctx context.Context) {
	b.liveMu.Lock()
	all := make([]*managedLiveSession, 0, len(b.liveSessions))
	for id, ms := range b.liveSessions {
		all = append(all, ms)
		delete(b.liveSessions, id)
	}
	b.liveMu.Unlock()
	for _, ms := range all {
		if ms == nil || ms.sess == nil {
			continue
		}
		closeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ms.sess.Dispose(closeCtx)
		cancel()
	}
}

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

	agentprofile "vibevalley.dev/vibevalley/internal/agent/profile"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/domains"
	"vibevalley.dev/vibevalley/kit/oar"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

var _ domains.LiveRuntimePort = (*Bridge)(nil)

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

	mu       sync.Mutex
	active   *activeTurnState
	disposed bool
}

type activeTurnState struct {
	runID string
	sink  domains.LiveTurnSink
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

// NormalizeRuntimeID canonicalizes runtime aliases such as "agy" and "acp:antigravity"
// to VibeValley's wire runtime ID ("antigravity").
func (b *Bridge) NormalizeRuntimeID(id string) string {
	return domains.NormalizeRuntimeAlias(id)
}

func (b *Bridge) resolveRuntime(id string) oarcore.Runtime {
	norm := b.NormalizeRuntimeID(id)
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

// ProbeRuntime probes one runtime's installation, account usage, and (optionally) models.
func (b *Bridge) ProbeRuntime(ctx context.Context, id string, settings protocol.RuntimeSettings, includeModels bool) (protocol.RuntimeInfo, bool) {
	EnsureUserToolPath()
	norm := b.NormalizeRuntimeID(id)
	rt := b.resolveRuntime(norm)
	if rt == nil {
		return protocol.RuntimeInfo{}, false
	}
	applyBinPathOverride(norm, settings.BinPath)

	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	inst := convertRuntimeInstallation(rt.Installation(probeCtx), norm)
	var modelsPtr *[]protocol.ModelEntry
	var usagePtr *protocol.AccountUsage

	if inst.Status == protocol.InstallationStatusAvailable {
		// Probe account usage (fast local read for antigravity; skips unsupported runtimes cleanly).
		usageCtx, uCancel := context.WithTimeout(probeCtx, 3*time.Second)
		if u, err := rt.AccountUsage(usageCtx); err == nil {
			if converted := convertAccountUsage(u); converted != nil {
				usagePtr = converted
			}
		}
		uCancel()

		// Reuse cached models when available; probe live when includeModels is requested or probe is cheap.
		b.probeMu.RLock()
		cachedModels, hasCachedModels := b.modelsCache[norm]
		b.probeMu.RUnlock()

		if includeModels || (!hasCachedModels && !rt.ProbesStartAgent()) {
			modCtx, mCancel := context.WithTimeout(probeCtx, 12*time.Second)
			if ms, err := rt.ListModels(modCtx); err == nil && len(ms) > 0 {
				converted := convertModelEntries(ms)
				b.probeMu.Lock()
				b.modelsCache[norm] = converted
				b.probeMu.Unlock()
				cp := append([]protocol.ModelEntry(nil), converted...)
				modelsPtr = &cp
			}
			mCancel()
		} else if hasCachedModels && len(cachedModels) > 0 {
			cp := append([]protocol.ModelEntry(nil), cachedModels...)
			modelsPtr = &cp
		}
	}

	localID := protocol.LocalMachineId
	info := protocol.RuntimeInfo{
		Id:           norm,
		MachineId:    &localID,
		Preset:       agentprofile.PresetOf(norm, b.locale),
		Support:      agentprofile.SupportOf(norm, b.locale),
		Installation: inst,
		Models:       modelsPtr,
		Usage:        usagePtr,
		Settings:     settings,
		CheckedAt:    b.clock.Now().UnixMilli(),
	}

	b.probeMu.Lock()
	b.probeCache[norm] = info
	b.probeMu.Unlock()
	return info, true
}

// ProbeAllRuntimes probes all registered runtimes concurrently with short timeouts.
func (b *Bridge) ProbeAllRuntimes(ctx context.Context, settings map[string]protocol.RuntimeSettings) map[string]protocol.RuntimeInfo {
	EnsureUserToolPath()
	rts := b.Registry.List()
	out := make(map[string]protocol.RuntimeInfo, len(rts))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, rt := range rts {
		wireID := b.NormalizeRuntimeID(rt.ID())
		if wireID == "demo" || wireID == "scripted" || wireID == "fake" {
			continue
		}
		s := settings[wireID]
		wg.Go(func() {
			info, ok := b.ProbeRuntime(ctx, wireID, s, false)
			if ok {
				mu.Lock()
				out[wireID] = info
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return out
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

func convertAccountUsage(u oarcore.AccountUsage) *protocol.AccountUsage {
	switch u.Kind {
	case oarcore.AccountUsageAvailable:
		windows := make([]protocol.UsageWindow, 0, len(u.Windows))
		for _, w := range u.Windows {
			var resets *int64
			if w.ResetsAt != nil && strings.TrimSpace(*w.ResetsAt) != "" {
				if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(*w.ResetsAt)); err == nil {
					ms := ts.UnixMilli()
					resets = &ms
				}
			}
			windows = append(windows, protocol.UsageWindow{
				Label:       w.Label,
				UsedPercent: protocol.JsNumber(w.UsedRatio * 100.0),
				ResetsAt:    resets,
			})
		}
		val := protocol.NewAccountUsageOk(protocol.AccountUsageOk{
			Subscription: u.Plan,
			Windows:      windows,
		})
		return &val
	case oarcore.AccountUsageReauthRequired:
		val := protocol.NewAccountUsageLoginRequired()
		return &val
	default:
		return nil
	}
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
func (b *Bridge) OpenSession(ctx context.Context, req domains.LiveSessionOpen) error {
	_, err := b.getOrOpenManagedSession(ctx, req)
	return err
}

func (b *Bridge) getOrOpenManagedSession(ctx context.Context, req domains.LiveSessionOpen) (*managedLiveSession, error) {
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
	opts := oarcore.SessionOptions{
		Cwd:            cwd,
		Model:          req.Model,
		Effort:         req.Effort,
		PermissionMode: toOARPermissionMode(req.PermissionMode),
		Env:            toOAREnv(req.Env),
	}
	if req.BinPath != nil && strings.TrimSpace(*req.BinPath) != "" {
		opts.BinPath = strings.TrimSpace(*req.BinPath)
	}

	openCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	sess, err := rt.Open(openCtx, opts)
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
		case oarcore.EventError:
			if sink.OnError != nil {
				sink.OnError(k.Message)
			}
		case oarcore.EventTurnFinished:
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
			if sink.OnTurnFinished != nil {
				sink.OnTurnFinished(outcome, string(k.Reason))
			}
			turn.finish()
		case oarcore.EventSessionEnded:
			if sink.OnTurnFinished != nil {
				sink.OnTurnFinished(protocol.OutcomeCompleted, "session_ended")
			}
			turn.finish()
		}
	}

	// Channel closed: ensure any in-flight turn terminates cleanly.
	ms.mu.Lock()
	ms.disposed = true
	turn := ms.active
	ms.active = nil
	ms.mu.Unlock()
	if turn != nil {
		if turn.sink.OnTurnFinished != nil {
			turn.sink.OnTurnFinished(protocol.OutcomeFailed, "session_closed")
		}
		turn.finish()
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

// SendTurn ensures a persistent live session is open, sends the user prompt, and waits
// until the streaming turn finishes (or ctx is cancelled).
func (b *Bridge) SendTurn(ctx context.Context, req domains.LiveTurnRequest, sink domains.LiveTurnSink) error {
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
	ms.active = turn
	ms.mu.Unlock()

	if err := ms.sess.Prompt(ctx, []oarcore.ContentBlock{oarcore.TextBlock(req.Prompt)}); err != nil {
		slog.Warn("runtimebridge.send_turn.prompt_failed", "session_id", req.Open.SessionID, "runtime", ms.runtimeID, "err", err)
		if sink.OnError != nil {
			sink.OnError(err.Error())
		}
		if sink.OnTurnFinished != nil {
			sink.OnTurnFinished(protocol.OutcomeFailed, err.Error())
		}
		turn.finish()
		return err
	}

	select {
	case <-turn.done:
		return nil
	case <-ctx.Done():
		_ = ms.sess.Abort(context.Background())
		if sink.OnTurnFinished != nil {
			sink.OnTurnFinished(protocol.OutcomeInterrupted, "cancelled")
		}
		turn.finish()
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
func (b *Bridge) RespondInteraction(ctx context.Context, sessionID, requestID string, optionID, text *string, cancelled bool) error {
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
	case optionID != nil && *optionID != "":
		dec = oarcore.InteractionDecision{Kind: oarcore.InteractionSelect, OptionID: *optionID}
	case text != nil:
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

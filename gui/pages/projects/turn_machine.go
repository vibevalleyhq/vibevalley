package projects

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

var queuedPromptSeq atomic.Uint64

func nextQueuedPromptID() string {
	n := queuedPromptSeq.Add(1)
	return fmt.Sprintf("qp-%d", n)
}

// TurnInFlightKind records the single in-flight local RPC mutation for a session (L1 client fact).
type TurnInFlightKind uint8

const (
	InFlightNone TurnInFlightKind = iota
	InFlightSending
	InFlightStopping
)

// TurnPhase is Region 1 of L2 derived state: mutually exclusive execution phase of a session.
type TurnPhase uint8

const (
	TurnPhaseIdle TurnPhase = iota
	TurnPhaseSending
	TurnPhaseStreaming
	TurnPhaseAwaitingGate
	TurnPhaseStopping
)

func (p TurnPhase) String() string {
	switch p {
	case TurnPhaseSending:
		return "sending"
	case TurnPhaseStreaming:
		return "streaming"
	case TurnPhaseAwaitingGate:
		return "awaiting_gate"
	case TurnPhaseStopping:
		return "stopping"
	default:
		return "idle"
	}
}

// IsBusy reports whether the session cannot accept an immediate direct RPC send.
func (p TurnPhase) IsBusy() bool {
	return p != TurnPhaseIdle
}

// CanStop reports whether an active server turn can be interrupted via session.stop.
func (p TurnPhase) CanStop() bool {
	return p == TurnPhaseStreaming || p == TurnPhaseAwaitingGate
}

// QueuePhase is Region 2 of L2 derived state: scheduling status of the session's pending queue.
type QueuePhase uint8

const (
	QueuePhaseEmpty QueuePhase = iota
	QueuePhaseArmed
	QueuePhasePaused
	QueuePhaseSteering
)

// ComposerPrimaryAction is the L3 lookup projection for the composer primary action button.
type ComposerPrimaryAction uint8

const (
	ComposerActionDisabled ComposerPrimaryAction = iota
	ComposerActionSend
	ComposerActionEnqueue
	ComposerActionStop
	ComposerActionBusy
)

// SessionTurnFacts holds the L1 canonical facts for one session (single source of truth).
// No derived booleans are stored here; L2 states are purely computed via DeriveTurnState.
type SessionTurnFacts struct {
	// L1-A: Observed server facts
	EventWorking bool
	LiveActive   bool
	HasEvents    bool
	GatePending  bool

	// L1-B: Client intent facts
	InFlight       TurnInFlightKind
	InFlightPrompt *chat.QueuedPrompt
	InFlightOptID  string
	SteerTargetID  string
	Queue          []chat.QueuedPrompt
}

// SessionTurnState holds the L2 orthogonal finite state combination derived purely from SessionTurnFacts.
type SessionTurnState struct {
	Phase      TurnPhase
	QueuePhase QueuePhase
	QueueLen   int
}

// DeriveTurnState computes L2 (TurnPhase x QueuePhase) deterministically from L1 facts.
func DeriveTurnState(f SessionTurnFacts) SessionTurnState {
	serverRunning := f.EventWorking || (f.LiveActive && f.HasEvents)
	var phase TurnPhase
	switch {
	case f.InFlight == InFlightStopping:
		phase = TurnPhaseStopping
	case f.InFlight == InFlightSending:
		phase = TurnPhaseSending
	case serverRunning && f.GatePending:
		phase = TurnPhaseAwaitingGate
	case serverRunning:
		phase = TurnPhaseStreaming
	default:
		phase = TurnPhaseIdle
	}

	var qPhase QueuePhase
	switch {
	case len(f.Queue) == 0:
		qPhase = QueuePhaseEmpty
	case f.SteerTargetID != "":
		qPhase = QueuePhaseSteering
	case f.Queue[0].Paused:
		qPhase = QueuePhasePaused
	default:
		qPhase = QueuePhaseArmed
	}

	return SessionTurnState{
		Phase:      phase,
		QueuePhase: qPhase,
		QueueLen:   len(f.Queue),
	}
}

// DeriveComposerAction projects L2 TurnPhase + draft presence into the L3 primary composer action.
func DeriveComposerAction(phase TurnPhase, hasDraftContent bool) ComposerPrimaryAction {
	switch phase {
	case TurnPhaseIdle:
		if hasDraftContent {
			return ComposerActionSend
		}
		return ComposerActionDisabled
	case TurnPhaseStreaming, TurnPhaseAwaitingGate:
		if hasDraftContent {
			return ComposerActionEnqueue
		}
		return ComposerActionStop
	case TurnPhaseSending, TurnPhaseStopping:
		if hasDraftContent {
			return ComposerActionEnqueue
		}
		return ComposerActionBusy
	default:
		return ComposerActionDisabled
	}
}

// TurnEventKind enumerates all events accepted by StepTurnMachine.
type TurnEventKind uint8

const (
	TurnEvSubmitPrompt TurnEventKind = iota
	TurnEvBindOptimisticID
	TurnEvSendSucceeded
	TurnEvSendConflictActiveTurn
	TurnEvSendFailed
	TurnEvRequestStop
	TurnEvStopFailed
	TurnEvTurnSettled
	TurnEvTriggerQueued
	TurnEvRemoveQueued
	TurnEvClearQueue
	TurnEvRestorePersistedQueue
	TurnEvSyncServerFacts
)

// TurnEvent represents an input event into the pure session turn state machine.
type TurnEvent struct {
	Kind        TurnEventKind
	Prompt      chat.QueuedPrompt
	OptID       string
	ErrText     string
	QueueIndex  int
	QueueID     string
	Restored    []chat.QueuedPrompt
	EventWork   bool
	LiveActive  bool
	HasEvents   bool
	GatePending bool
	CanDrain    bool
}

// TurnEffectKind enumerates side-effects returned as data by StepTurnMachine.
type TurnEffectKind uint8

const (
	TurnEffSendRPC TurnEffectKind = iota
	TurnEffStopRPC
	TurnEffClearComposer
	TurnEffEnsurePoller
	TurnEffDropOptimistic
	TurnEffFailOptimistic
	TurnEffPersistQueue
)

// TurnEffect describes one decoupled side-effect to execute outside the state lock.
type TurnEffect struct {
	Kind    TurnEffectKind
	Prompt  chat.QueuedPrompt
	OptID   string
	ErrText string
}

func cloneQueuedPrompt(p chat.QueuedPrompt) chat.QueuedPrompt {
	out := p
	if out.ID == "" {
		out.ID = nextQueuedPromptID()
	}
	if len(p.Attachments) > 0 {
		out.Attachments = append([]string(nil), p.Attachments...)
	} else {
		out.Attachments = nil
	}
	if len(p.AttachNames) > 0 {
		out.AttachNames = append([]string(nil), p.AttachNames...)
	} else {
		out.AttachNames = nil
	}
	return out
}

func cloneQueuedPromptSlice(in []chat.QueuedPrompt) []chat.QueuedPrompt {
	if len(in) == 0 {
		return nil
	}
	out := make([]chat.QueuedPrompt, len(in))
	for i, it := range in {
		out[i] = cloneQueuedPrompt(it)
	}
	return out
}

func isActiveTurnConflictError(errText string) bool {
	low := strings.ToLower(errText)
	return strings.Contains(low, "already has active turn")
}

// StepTurnMachine is the pure XState-style transition function:
// (SessionTurnFacts, TurnEvent) -> (SessionTurnFacts, []TurnEffect).
// It performs zero I/O, zero locking, and zero UI mutation.
func StepTurnMachine(f SessionTurnFacts, ev TurnEvent) (SessionTurnFacts, []TurnEffect) {
	next := f
	next.Queue = cloneQueuedPromptSlice(f.Queue)
	if f.InFlightPrompt != nil {
		cp := cloneQueuedPrompt(*f.InFlightPrompt)
		next.InFlightPrompt = &cp
	}

	var effects []TurnEffect

	switch ev.Kind {
	case TurnEvSyncServerFacts:
		next.EventWorking = ev.EventWork
		next.LiveActive = ev.LiveActive
		next.HasEvents = ev.HasEvents
		next.GatePending = ev.GatePending
		if ev.CanDrain && DeriveTurnState(next).Phase == TurnPhaseIdle {
			effects = append(effects, drainNextArmedQueued(&next)...)
		}
		return next, effects

	case TurnEvSubmitPrompt:
		p := cloneQueuedPrompt(ev.Prompt)
		p.Text = strings.TrimSpace(p.Text)
		p.Paused = false
		if p.Text == "" && len(p.Attachments) == 0 {
			return next, nil
		}
		st := DeriveTurnState(next)
		if st.Phase == TurnPhaseIdle {
			next.InFlight = InFlightSending
			next.InFlightPrompt = &p
			next.InFlightOptID = ""
			effects = append(effects,
				TurnEffect{Kind: TurnEffClearComposer},
				TurnEffect{Kind: TurnEffSendRPC, Prompt: p},
			)
			return next, effects
		}
		// Busy (Sending, Streaming, AwaitingGate, Stopping): unconditionally enqueue (text, image, or mixed).
		next.Queue = append(next.Queue, p)
		effects = append(effects,
			TurnEffect{Kind: TurnEffClearComposer},
			TurnEffect{Kind: TurnEffPersistQueue},
		)
		return next, effects

	case TurnEvBindOptimisticID:
		if next.InFlight == InFlightSending {
			next.InFlightOptID = ev.OptID
		}
		return next, nil

	case TurnEvSendSucceeded:
		next.InFlight = InFlightNone
		next.InFlightPrompt = nil
		next.InFlightOptID = ""
		next.LiveActive = true
		next.HasEvents = true
		effects = append(effects, TurnEffect{Kind: TurnEffEnsurePoller})
		return next, effects

	case TurnEvSendConflictActiveTurn:
		// Server confirmed an active turn is running: reconcile L1 facts and seamlessly move prompt to queue head.
		optID := next.InFlightOptID
		inFlight := next.InFlightPrompt
		next.InFlight = InFlightNone
		next.InFlightPrompt = nil
		next.InFlightOptID = ""
		next.LiveActive = true
		next.HasEvents = true
		if optID != "" {
			effects = append(effects, TurnEffect{Kind: TurnEffDropOptimistic, OptID: optID})
		}
		if inFlight != nil && (inFlight.Text != "" || len(inFlight.Attachments) > 0) {
			inFlight.Paused = false
			next.Queue = append([]chat.QueuedPrompt{*inFlight}, next.Queue...)
			effects = append(effects, TurnEffect{Kind: TurnEffPersistQueue})
		}
		effects = append(effects, TurnEffect{Kind: TurnEffEnsurePoller})
		return next, effects

	case TurnEvSendFailed:
		if isActiveTurnConflictError(ev.ErrText) {
			return StepTurnMachine(f, TurnEvent{Kind: TurnEvSendConflictActiveTurn})
		}
		optID := next.InFlightOptID
		next.InFlight = InFlightNone
		next.InFlightPrompt = nil
		next.InFlightOptID = ""
		if optID != "" {
			effects = append(effects, TurnEffect{Kind: TurnEffFailOptimistic, OptID: optID, ErrText: ev.ErrText})
		}
		return next, effects

	case TurnEvRequestStop:
		st := DeriveTurnState(next)
		if st.Phase.CanStop() || next.InFlight == InFlightSending {
			next.InFlight = InFlightStopping
			effects = append(effects, TurnEffect{Kind: TurnEffStopRPC})
		}
		return next, effects

	case TurnEvStopFailed:
		if next.InFlight == InFlightStopping {
			next.InFlight = InFlightNone
			next.SteerTargetID = ""
		}
		return next, effects

	case TurnEvTriggerQueued:
		idx := findQueuedIndex(next.Queue, ev.QueueIndex, ev.QueueID)
		if idx < 0 {
			return next, nil
		}
		target := next.Queue[idx]
		target.Paused = false
		st := DeriveTurnState(next)
		if st.Phase == TurnPhaseIdle {
			// Idle (e.g. after app restart): pop and send immediately on user's manual trigger!
			next.Queue = append(next.Queue[:idx], next.Queue[idx+1:]...)
			next.SteerTargetID = ""
			next.InFlight = InFlightSending
			next.InFlightPrompt = &target
			next.InFlightOptID = ""
			effects = append(effects,
				TurnEffect{Kind: TurnEffPersistQueue},
				TurnEffect{Kind: TurnEffSendRPC, Prompt: target},
			)
			return next, effects
		}
		// Busy: promote to head of queue, arm steer target, and request stop if currently streaming.
		rest := append(next.Queue[:idx], next.Queue[idx+1:]...)
		next.Queue = append([]chat.QueuedPrompt{target}, rest...)
		next.SteerTargetID = target.ID
		effects = append(effects, TurnEffect{Kind: TurnEffPersistQueue})
		if st.Phase.CanStop() {
			next.InFlight = InFlightStopping
			effects = append(effects, TurnEffect{Kind: TurnEffStopRPC})
		}
		return next, effects

	case TurnEvRemoveQueued:
		idx := findQueuedIndex(next.Queue, ev.QueueIndex, ev.QueueID)
		if idx < 0 {
			return next, nil
		}
		removedID := next.Queue[idx].ID
		next.Queue = append(next.Queue[:idx], next.Queue[idx+1:]...)
		if next.SteerTargetID != "" && next.SteerTargetID == removedID {
			next.SteerTargetID = ""
		}
		effects = append(effects, TurnEffect{Kind: TurnEffPersistQueue})
		return next, effects

	case TurnEvClearQueue:
		if len(next.Queue) == 0 {
			return next, nil
		}
		next.Queue = nil
		next.SteerTargetID = ""
		effects = append(effects, TurnEffect{Kind: TurnEffPersistQueue})
		return next, effects

	case TurnEvRestorePersistedQueue:
		// Restored across restart: preserve items & attachments, but mark Paused=true so they never auto-fire.
		restored := make([]chat.QueuedPrompt, 0, len(ev.Restored))
		for _, raw := range ev.Restored {
			p := cloneQueuedPrompt(raw)
			p.Text = strings.TrimSpace(p.Text)
			if p.Text == "" && len(p.Attachments) == 0 {
				continue
			}
			p.Paused = true
			restored = append(restored, p)
		}
		next.Queue = restored
		next.SteerTargetID = ""
		return next, nil

	case TurnEvTurnSettled:
		next.EventWorking = false
		next.LiveActive = false
		next.GatePending = false
		if next.InFlight == InFlightStopping {
			next.InFlight = InFlightNone
		}
		// Idempotency guard: if a queued item was already popped into InFlightSending by another poller, do not pop twice.
		if next.InFlight == InFlightSending {
			return next, nil
		}
		effects = append(effects, drainNextArmedQueued(&next)...)
		return next, effects
	}

	return next, nil
}

func drainNextArmedQueued(next *SessionTurnFacts) []TurnEffect {
	if next.InFlight == InFlightSending {
		return nil
	}
	drainIdx := -1
	if next.SteerTargetID != "" {
		drainIdx = findQueuedIndex(next.Queue, -1, next.SteerTargetID)
		next.SteerTargetID = ""
	}
	if drainIdx < 0 && len(next.Queue) > 0 && !next.Queue[0].Paused {
		drainIdx = 0
	}
	if drainIdx < 0 {
		return nil
	}
	head := next.Queue[drainIdx]
	head.Paused = false
	next.Queue = append(next.Queue[:drainIdx], next.Queue[drainIdx+1:]...)
	next.InFlight = InFlightSending
	next.InFlightPrompt = &head
	next.InFlightOptID = ""
	return []TurnEffect{
		{Kind: TurnEffPersistQueue},
		{Kind: TurnEffSendRPC, Prompt: head},
	}
}

func findQueuedIndex(q []chat.QueuedPrompt, idx int, id string) int {
	if id != "" {
		for i, it := range q {
			if it.ID == id {
				return i
			}
		}
	}
	if idx >= 0 && idx < len(q) {
		return idx
	}
	return -1
}

func (pg *Page) ensureTurnFactsMapLocked() {
	if pg.TurnFacts == nil {
		pg.TurnFacts = make(map[SessionUIKey]SessionTurnFacts)
	}
}

func (pg *Page) turnFactsLocked(key SessionUIKey) SessionTurnFacts {
	if pg == nil || key.IsEmpty() || pg.TurnFacts == nil {
		return SessionTurnFacts{}
	}
	return pg.TurnFacts[key]
}

func (pg *Page) turnStateForKeyLocked(key SessionUIKey) SessionTurnState {
	return DeriveTurnState(pg.turnFactsLocked(key))
}

func (pg *Page) isSessionBusyLocked(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	return pg.turnStateForKeyLocked(SessionKey(sessionID)).Phase.IsBusy()
}

func (pg *Page) hasArmedQueueLocked(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	st := pg.turnStateForKeyLocked(SessionKey(sessionID))
	return st.QueuePhase == QueuePhaseArmed || st.QueuePhase == QueuePhaseSteering
}

func (pg *Page) busySessionMapLocked() map[string]bool {
	out := make(map[string]bool, len(pg.TurnFacts))
	for k, facts := range pg.TurnFacts {
		if sid, ok := k.SessionID(); ok && DeriveTurnState(facts).Phase.IsBusy() {
			out[sid] = true
		}
	}
	return out
}

func (pg *Page) queuedPromptsForKeyLocked(key SessionUIKey) []chat.QueuedPrompt {
	return cloneQueuedPromptSlice(pg.turnFactsLocked(key).Queue)
}

func (pg *Page) stepTurnLocked(key SessionUIKey, ev TurnEvent) []TurnEffect {
	if key.IsEmpty() {
		return nil
	}
	pg.ensureTurnFactsMapLocked()
	next, effs := StepTurnMachine(pg.TurnFacts[key], ev)
	pg.TurnFacts[key] = next
	return effs
}

// SetActiveQueuedPromptsLocked replaces the active session's pending queue while pg.mu is held.
func (pg *Page) SetActiveQueuedPromptsLocked(items []chat.QueuedPrompt) {
	key := pg.ActiveSessionUIKey
	if key.IsEmpty() {
		key = pg.activeSessionKeyLocked()
	}
	if key.IsEmpty() {
		key = DefaultSessionKey()
	}
	pg.ensureTurnFactsMapLocked()
	f := pg.TurnFacts[key]
	f.Queue = cloneQueuedPromptSlice(items)
	pg.TurnFacts[key] = f
}

func (pg *Page) migrateTurnFactsLocked(oldKey SessionUIKey, newSessionID string) {
	if oldKey.IsEmpty() || newSessionID == "" || oldKey.IsSession() || pg.TurnFacts == nil {
		return
	}
	oldFacts, ok := pg.TurnFacts[oldKey]
	if !ok {
		return
	}
	delete(pg.TurnFacts, oldKey)
	newKey := SessionKey(newSessionID)
	cur, exists := pg.TurnFacts[newKey]
	if !exists {
		pg.TurnFacts[newKey] = oldFacts
		return
	}
	if len(oldFacts.Queue) > 0 {
		cur.Queue = append(cloneQueuedPromptSlice(oldFacts.Queue), cur.Queue...)
	}
	if cur.InFlight == InFlightNone && oldFacts.InFlight != InFlightNone {
		cur.InFlight = oldFacts.InFlight
		cur.InFlightPrompt = oldFacts.InFlightPrompt
		cur.InFlightOptID = oldFacts.InFlightOptID
	}
	pg.TurnFacts[newKey] = cur
}

func (pg *Page) readComposerAttachmentsForKeyLocked(targetKey SessionUIKey) (ids, names []string) {
	srcA, srcN := pg.PendingAttachments, pg.PendingAttachNames
	if !pg.ActiveSessionUIKey.IsEmpty() && !targetKey.IsEmpty() && pg.ActiveSessionUIKey != targetKey {
		if ui := pg.SessionUI[targetKey]; ui != nil {
			srcA, srcN = ui.PendingAttachments, ui.PendingAttachNames
		} else {
			srcA, srcN = nil, nil
		}
	}
	return append([]string(nil), srcA...), append([]string(nil), srcN...)
}

func (pg *Page) runTurnEffects(
	s *shell.Shell,
	repo *RepoEntry,
	sessionID string,
	targetKey SessionUIKey,
	effs []TurnEffect,
	asyncSend bool,
) {
	bump := func(mask DomainMask) {
		if asyncSend {
			pg.wakeDomainsFromBackground(s, mask)
			return
		}
		pg.bumpDomains(s, mask)
	}
	for _, eff := range effs {
		switch eff.Kind {
		case TurnEffClearComposer:
			pg.mu.Lock()
			pg.clearComposerForTargetLocked(repo, sessionID, targetKey)
			stillActive := pg.ActiveSessionUIKey.IsEmpty() || pg.ActiveSessionUIKey == targetKey
			pg.mu.Unlock()
			if !asyncSend && stillActive && pg.ChatDraft != nil {
				pg.ChatDraft.Set("")
			}
			pg.schedulePersistProjectsState(s)
			bump(DomainComposer)

		case TurnEffPersistQueue:
			pg.mu.Lock()
			pg.markProjectsPersistDirtyLocked()
			pg.mu.Unlock()
			pg.schedulePersistProjectsState(s)
			bump(DomainComposer)

		case TurnEffEnsurePoller:
			if sessionID != "" {
				if asyncSend {
					pg.ensureStreamPoller(s, sessionID)
				} else {
					pg.loadSessionEvents(s, sessionID)
					pg.ensureStreamPoller(s, sessionID)
				}
			}

		case TurnEffDropOptimistic:
			if sessionID != "" && eff.OptID != "" {
				removeOptimisticUserMessage(pg, sessionID, eff.OptID)
				bump(DomainFeed)
			}

		case TurnEffFailOptimistic:
			if sessionID != "" && eff.OptID != "" {
				markOptimisticUserMessageFailed(pg, sessionID, eff.OptID, eff.ErrText)
			}
			pg.mu.Lock()
			pg.SessionStatusNotice = eff.ErrText
			pg.mu.Unlock()
			bump(DomainFeed | DomainNav)

		case TurnEffStopRPC:
			if sessionID != "" {
				pg.execStopSession(s, sessionID)
			}

		case TurnEffSendRPC:
			prompt := eff.Prompt
			if asyncSend && sessionID != "" {
				targetRepo := repo
				sid := sessionID
				tKey := targetKey
				pg.runBackgroundTask("chat-queue-drain-"+sid, func(context.Context) {
					pg.execSendPrompt(s, targetRepo, sid, tKey, prompt, true)
				})
			} else {
				pg.execSendPrompt(s, repo, sessionID, targetKey, prompt, false)
			}
		}
	}
}

func (pg *Page) execSendPrompt(
	s *shell.Shell,
	repo *RepoEntry,
	targetSID string,
	targetKey SessionUIKey,
	prompt chat.QueuedPrompt,
	fromBackground bool,
) {
	wakeUI := func() {
		if fromBackground {
			pg.wakeDomainsFromBackground(s, DomainFeed|DomainComposer|DomainNav)
			return
		}
		pg.markViewDirty(s)
	}
	clean := strings.TrimSpace(prompt.Text)
	sid := strings.TrimSpace(targetSID)
	if clean == "" && len(prompt.Attachments) == 0 {
		if !targetKey.IsEmpty() {
			pg.mu.Lock()
			f := pg.TurnFacts[targetKey]
			if f.InFlight == InFlightSending {
				f.InFlight = InFlightNone
				f.InFlightPrompt = nil
				f.InFlightOptID = ""
				pg.TurnFacts[targetKey] = f
			}
			pg.mu.Unlock()
		}
		return
	}
	if repo == nil && sid == "" {
		pg.restoreUnsent(s, targetKey, prompt)
		return
	}

	// Only rebind for runtime mismatch on foreground user sends; background queue drains
	// belong strictly to the session they were queued on.
	if !fromBackground && sid != "" && repo != nil {
		sid, targetKey = pg.rebindSessionForRuntimeMismatch(s, repo, sid, targetKey)
	}
	if sid == "" {
		if repo == nil {
			pg.restoreUnsent(s, targetKey, prompt)
			return
		}
		sid = pg.openWorkspaceSession(s, repo, targetKey)
		if sid == "" {
			pg.restoreUnsent(s, targetKey, prompt)
			return
		}
		targetKey = SessionKey(sid)
	}
	if targetKey.IsEmpty() && sid != "" {
		targetKey = SessionKey(sid)
	}

	if s == nil || s.Bridge == nil {
		// Offline unit-test mode without live Bridge: clear InFlightSending cleanly.
		pg.mu.Lock()
		f := pg.TurnFacts[targetKey]
		f.InFlight = InFlightNone
		f.InFlightPrompt = nil
		f.InFlightOptID = ""
		pg.TurnFacts[targetKey] = f
		pg.mu.Unlock()
		wakeUI()
		return
	}

	sendKey := prompt.SendKey
	if sendKey == "" {
		sendKey = "send-" + rand.Text()
	}
	req := protocol.SessionSendInput{Id: sid, Text: clean, SendKey: &sendKey}
	if len(prompt.Attachments) > 0 {
		atts := append([]string(nil), prompt.Attachments...)
		req.Attachments = &atts
	}
	var ctxFiles []protocol.SessionContextFile
	for _, part := range chat.ExtractDraftParts(clean) {
		if part.Kind == "file" && strings.TrimSpace(part.Label) != "" {
			ctxFiles = append(ctxFiles, protocol.SessionContextFile{Path: strings.TrimSpace(part.Label)})
		}
	}
	if len(ctxFiles) > 0 {
		req.ContextFiles = &ctxFiles
	}

	optID := pushOptimisticUserMessage(pg, sid, sendKey, clean, prompt.Attachments)
	pg.mu.Lock()
	_ = pg.stepTurnLocked(targetKey, TurnEvent{Kind: TurnEvBindOptimisticID, OptID: optID})
	pg.mu.Unlock()
	wakeUI()

	ctx, cancel := serverCallTimeout()
	defer cancel()
	if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSend.Op(), req); err != nil {
		reason := err.Error()
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || s.Disconnected() {
			reason = locales.ProjectUnconfirmed()
		}
		pg.mu.Lock()
		failEffs := pg.stepTurnLocked(targetKey, TurnEvent{Kind: TurnEvSendFailed, ErrText: reason})
		pg.mu.Unlock()
		pg.runTurnEffects(s, repo, sid, targetKey, failEffs, fromBackground)
		if reason == locales.ProjectUnconfirmed() {
			pg.checkDelivery(s, sid, optID)
		}
		wakeUI()
		return
	}

	pg.mu.Lock()
	unarchivedOnSend := false
	if pg.viewingArchivedSessionID == sid {
		pg.viewingArchivedSessionID = ""
		unarchivedOnSend = true
	}
	if pg.optimisticArchived != nil && pg.optimisticArchived[sid] {
		pg.optimisticArchived[sid] = false
		unarchivedOnSend = true
	}
	okEffs := pg.stepTurnLocked(targetKey, TurnEvent{Kind: TurnEvSendSucceeded})
	pg.mu.Unlock()
	if unarchivedOnSend {
		pg.bumpDomains(s, DomainNav)
	}
	pg.runTurnEffects(s, repo, sid, targetKey, okEffs, fromBackground)
	wakeUI()
}

func (pg *Page) execStopSession(s *shell.Shell, sessionID string) {
	if sessionID == "" {
		return
	}
	sessKey := SessionKey(sessionID)
	if s == nil || s.Bridge == nil {
		pg.mu.Lock()
		targetRepo := pg.repoForSessionLocked(sessionID)
		effs := pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvTurnSettled})
		pg.mu.Unlock()
		pg.runTurnEffects(s, targetRepo, sessionID, sessKey, effs, false)
		pg.markViewDirty(s)
		return
	}
	ctx, cancel := serverCallTimeout()
	defer cancel()
	_, err := s.Bridge.Call(ctx, protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sessionID})
	pg.mu.Lock()
	var effs []TurnEffect
	var targetRepo *RepoEntry
	var hasRemainingQueue bool
	if err != nil {
		pg.SessionStatusNotice = err.Error()
		effs = pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvStopFailed})
	} else {
		pg.SessionStatusNotice = locales.ProjectsStopRequested()
		targetRepo = pg.repoForSessionLocked(sessionID)
		effs = pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvTurnSettled})
		hasRemainingQueue = pg.turnStateForKeyLocked(sessKey).Phase.IsBusy() || pg.hasArmedQueueLocked(sessionID)
	}
	pg.mu.Unlock()
	if !hasRemainingQueue {
		pg.stopStreamPollerFor(sessionID)
	}
	pg.runTurnEffects(s, targetRepo, sessionID, sessKey, effs, true)
	pg.markViewDirty(s)
}

// rebindSessionForRuntimeMismatch checks at Send time whether the user selected a different
// runtime than sid's server-bound runtime. Unused empty tabs are replaced in-place; tabs
// with existing history remain intact on their original runtime while a fresh tab opens for the new runtime.
func (pg *Page) rebindSessionForRuntimeMismatch(s *shell.Shell, repo *RepoEntry, sid string, targetKey SessionUIKey) (string, SessionUIKey) {
	if repo == nil || strings.TrimSpace(sid) == "" {
		return sid, targetKey
	}
	pg.mu.Lock()
	desiredRT := strings.TrimSpace(pg.ActiveRuntime)
	if !targetKey.IsEmpty() && pg.SessionUI[targetKey] != nil && strings.TrimSpace(pg.SessionUI[targetKey].ActiveRuntime) != "" {
		desiredRT = strings.TrimSpace(pg.SessionUI[targetKey].ActiveRuntime)
	}
	var (
		boundRT  string
		foundTab bool
	)
	for _, sw := range repo.Layout.Sessions {
		if sw.SessionID() == sid {
			boundRT = strings.TrimSpace(sw.Runtime)
			foundTab = true
			break
		}
	}
	if !foundTab || desiredRT == "" || boundRT == "" || sameRuntimeID(boundRT, desiredRT) {
		pg.mu.Unlock()
		return sid, targetKey
	}

	pg.ensureSessionUIMapLocked()
	pg.ensureTurnFactsMapLocked()

	desiredModel := pg.ActiveModel
	desiredEffort := pg.ActiveEffort
	desiredMachine := pg.ActiveMachineID
	desiredPerm := pg.ActivePermissionMode
	questionsOff := pg.DisableUserQuestions
	desiredAgent := pg.ActiveAgentID
	if srcUI := pg.SessionUI[targetKey]; srcUI != nil {
		if srcUI.ActiveModel != "" || desiredModel == "" {
			desiredModel = srcUI.ActiveModel
		}
		if srcUI.ActiveEffort != "" {
			desiredEffort = srcUI.ActiveEffort
		}
		if srcUI.ActiveMachineID != "" {
			desiredMachine = srcUI.ActiveMachineID
		}
		questionsOff = srcUI.DisableUserQuestions
		if srcUI.ActivePermissionMode != "" {
			desiredPerm = srcUI.ActivePermissionMode
		}
		if srcUI.ActiveAgentID != "" {
			desiredAgent = srcUI.ActiveAgentID
		}
	}

	inFlightFacts := pg.TurnFacts[targetKey]
	oldEmpty := len(pg.SessionEvents[sid]) == 0
	var closeUnusedSID string
	var tg *kitcore.TaskGroup

	if oldEmpty {
		repo.Layout.CloseSession(sid)
		delete(pg.SessionUI, SessionKey(sid))
		delete(pg.TurnFacts, targetKey)
		closeUnusedSID = sid
		if s != nil && s.Bridge != nil {
			tg = pg.ensureTasksLocked()
		}
	} else {
		if oldUI := pg.SessionUI[SessionKey(sid)]; oldUI != nil {
			oldUI.ActiveRuntime = boundRT
		}
		cleared := inFlightFacts
		cleared.InFlight = InFlightNone
		cleared.InFlightPrompt = nil
		cleared.InFlightOptID = ""
		pg.TurnFacts[targetKey] = cleared
	}

	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	tCopy := RuntimeDisplayName(pg.Runtimes, desiredRT)
	repo.Layout.OpenChatSession("", desiredRT, wt, &tCopy)
	newPendingKey := pg.sessionKeyForRepoSessionLocked(repo, "")
	pg.ActiveSessionUIKey = newPendingKey

	ui := pg.defaultSessionUILocked(desiredRT)
	ui.ActiveRuntime = desiredRT
	ui.UserPickedRuntime = true
	ui.ActiveAgentID = desiredAgent
	ui.DisableUserQuestions = questionsOff
	ui.ActiveModel = desiredModel
	if desiredEffort != "" {
		ui.ActiveEffort = desiredEffort
	}
	if desiredMachine != "" {
		ui.ActiveMachineID = desiredMachine
	}
	if desiredPerm != "" {
		ui.ActivePermissionMode = desiredPerm
	}
	pg.SessionUI[newPendingKey] = ui
	pg.TurnFacts[newPendingKey] = SessionTurnFacts{
		InFlight:       inFlightFacts.InFlight,
		InFlightPrompt: inFlightFacts.InFlightPrompt,
		InFlightOptID:  inFlightFacts.InFlightOptID,
		Queue:          append([]chat.QueuedPrompt(nil), inFlightFacts.Queue...),
	}
	pg.mu.Unlock()

	pg.notifySelectSession("")
	if closeUnusedSID != "" && tg != nil && s != nil && s.Bridge != nil {
		oldID := closeUnusedSID
		tg.Go("close-unused-rt-switch-"+oldID, func(_ context.Context) {
			rpcCtx, cancel := serverCallTimeout()
			defer cancel()
			_, _ = s.Bridge.Call(rpcCtx, protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: oldID})
		})
	}
	return "", newPendingKey
}

func (pg *Page) activeQueueTargetLocked() (*RepoEntry, string, SessionUIKey) {
	repo := pg.activeRepoLocked()
	var sid string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	key := pg.sessionKeyForRepoSessionLocked(repo, sid)
	if key.IsEmpty() {
		key = pg.ActiveSessionUIKey
	}
	return repo, sid, key
}

func (pg *Page) dispatchActiveQueueEvent(s *shell.Shell, ev TurnEvent) {
	pg.mu.Lock()
	repo, sid, key := pg.activeQueueTargetLocked()
	effs := pg.stepTurnLocked(key, ev)
	pg.mu.Unlock()
	pg.runTurnEffects(s, repo, sid, key, effs, false)
}

func (pg *Page) editQueuedPromptToDraft(s *shell.Shell, idx int) {
	pg.mu.Lock()
	repo, sid, key := pg.activeQueueTargetLocked()
	q := pg.queuedPromptsForKeyLocked(key)
	if idx < 0 || idx >= len(q) {
		pg.mu.Unlock()
		return
	}
	picked := q[idx]
	effs := pg.stepTurnLocked(key, TurnEvent{Kind: TurnEvRemoveQueued, QueueIndex: idx})
	if len(picked.Attachments) > 0 {
		pg.PendingAttachments = append(pg.PendingAttachments, picked.Attachments...)
		names := picked.AttachNames
		for len(names) < len(picked.Attachments) {
			names = append(names, picked.Attachments[len(names)])
		}
		pg.PendingAttachNames = append(pg.PendingAttachNames, names[:len(picked.Attachments)]...)
	}
	pg.mu.Unlock()
	if pg.ChatDraft != nil {
		cur := strings.TrimSpace(pg.ChatDraft.Peek())
		next := strings.TrimSpace(picked.Text)
		if cur != "" && next != "" {
			next = next + "\n" + cur
		} else if next == "" {
			next = cur
		}
		pg.ChatDraft.Set(next)
	}
	pg.runTurnEffects(s, repo, sid, key, effs, false)
	pg.bumpDomains(s, DomainComposer)
}

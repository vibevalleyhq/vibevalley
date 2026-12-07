package session

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/agent/storetypes"
	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

type chanBroadcaster[T any] struct {
	mu   sync.Mutex
	cap  int
	subs map[chan T]struct{}
}

func newChanBroadcaster[T any](capacity int) *chanBroadcaster[T] {
	if capacity < 1 {
		capacity = 1
	}
	return &chanBroadcaster[T]{cap: capacity, subs: make(map[chan T]struct{})}
}

func (b *chanBroadcaster[T]) Subscribe() (<-chan T, func()) {
	ch := make(chan T, b.cap)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		if _, ok := b.subs[ch]; ok {
			delete(b.subs, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
}

func (b *chanBroadcaster[T]) Publish(ev T) {
	b.mu.Lock()
	for ch := range b.subs {
		select {
		case ch <- ev:
		default:
		}
	}
	b.mu.Unlock()
}

// SessionLifecycleEvent notifies listeners when a session changes or leaves.
type SessionLifecycleEvent struct {
	Changed       *protocol.Session
	Left          bool
	At            int64
	SessionID     string
	Closed        *protocol.SessionClose
	MergedCommits *int64
}

// PermissionEventKind discriminates workspace permission events.
type PermissionEventKind uint8

const (
	PermissionEventRequested PermissionEventKind = iota
	PermissionEventResolved
	PermissionEventClearedSession
)

// PermissionEvent carries out-of-band workspace permission lifecycle notifications.
type PermissionEvent struct {
	Kind        PermissionEventKind
	SessionID   string
	SessionName string
	ChannelID   *string
	RequestID   string
	Request     *protocol.SessionPermissionRequest
	At          int64
}

// ActiveRunSnapshot pairs a session, active run, and optional report for grading.
type ActiveRunSnapshot struct {
	Session protocol.Session
	Run     protocol.Run
	Report  *Report
}

// RoundEnd hands a settled issue-bound turn back to the issue domain.
type RoundEnd struct {
	Session      protocol.Session
	IssueID      string
	Refining     bool
	Reason       oarcore.StopReason
	Spent        *protocol.Spent
	Said         string
	GradedOutput *string
	Asked        []protocol.Question
	Failure      *string
	FailureFix   *protocol.Missing
	Report       *Report
	RunID        *string
}

// Rounds decouples SessionEngine from the issue board domain.
type Rounds interface {
	LookupIssue(ctx context.Context, issueID string) *protocol.Issue
	RoundEnded(ctx context.Context, end RoundEnd)
	After(ctx context.Context)
}

// ReportSettlement carries inputs to settle a finished session round.
type ReportSettlement struct {
	Outcome protocol.Outcome
	Summary string
	Spent   *protocol.Spent
	Answer  *protocol.IssueAnswer
	RunID   *string
	Fix     *protocol.Missing
	TxHook  AtomicTxHook
}

// News carries work-log step announcements.
type News struct {
	Session string
	Cwd     string
	Step    Step
}

type sessionSlot struct {
	extra     storetypes.SessionExtra
	workspace *workspaceState
	cwd       string
}

// SessionEngine orchestrates live OAR sessions, generation-guarded event pumps,
// trajectories, MCP doors, and persistent mailboxes.
type SessionEngine struct {
	host       RuntimeHost
	drivers    SessionDriver
	config     RuntimeConfig
	trajectory *Trajectory

	writeMu sync.Mutex
	extraMu sync.Mutex

	live *GenerationTable[oarcore.Session]
	door *DoorRegistry

	slotsMu sync.Mutex
	slots   map[string]*sessionSlot

	roundsMu sync.RWMutex
	rounds   Rounds

	eventsBus     *chanBroadcaster[SessionLifecycleEvent]
	permissionBus *chanBroadcaster[PermissionEvent]

	listenersMu sync.RWMutex
	listeners   []func(News)

	recoverMu  sync.Mutex
	recovering []string
}

// NewSessionEngine hydrates persisted extras/configs and builds a SessionEngine.
func NewSessionEngine(ctx context.Context, host RuntimeHost, drivers SessionDriver, cfg RuntimeConfig, trajectory *Trajectory) (*SessionEngine, error) {
	extras, err := host.SessionExtras(ctx)
	if err != nil {
		return nil, StoreError(err)
	}
	configs, err := host.SessionConfigs(ctx)
	if err != nil {
		return nil, StoreError(err)
	}
	slots := make(map[string]*sessionSlot, len(extras)+len(configs))
	for id, ex := range extras {
		slots[id] = &sessionSlot{extra: ex}
	}
	for id, sc := range configs {
		sl, ok := slots[id]
		if !ok {
			sl = &sessionSlot{}
			slots[id] = sl
		}
		sl.workspace = &workspaceState{meta: WorkspaceMetaFromConfig(sc)}
	}
	return &SessionEngine{
		host:          host,
		drivers:       drivers,
		config:        cfg,
		trajectory:    trajectory,
		live:          NewGenerationTable[oarcore.Session](),
		door:          NewDoorRegistry(),
		slots:         slots,
		eventsBus:     newChanBroadcaster[SessionLifecycleEvent](256),
		permissionBus: newChanBroadcaster[PermissionEvent](128),
	}, nil
}

func (e *SessionEngine) Host() RuntimeHost               { return e.host }
func (e *SessionEngine) Driver() SessionDriver           { return e.drivers }
func (e *SessionEngine) Config() RuntimeConfig           { return e.config }
func (e *SessionEngine) Trajectory() *Trajectory         { return e.trajectory }
func (e *SessionEngine) SetMCPURL(url string)            { e.door.SetURL(url) }
func (e *SessionEngine) MCPURL() string                  { return e.door.URL() }
func (e *SessionEngine) Who(token string) (string, bool) { return e.door.Who(token) }
func (e *SessionEngine) OpeningSession(id string) *protocol.Session {
	return e.door.OpeningSession(id)
}
func (e *SessionEngine) MCPTokenFor(sessionID string) string { return e.door.TokenFor(sessionID) }
func (e *SessionEngine) DoorFor(sessionID string) *oarcore.McpServer {
	return e.door.ServerFor(sessionID)
}

func (e *SessionEngine) SubscribeEvents() (<-chan SessionLifecycleEvent, func()) {
	return e.eventsBus.Subscribe()
}

func (e *SessionEngine) SubscribePermissions() (<-chan PermissionEvent, func()) {
	return e.permissionBus.Subscribe()
}

func (e *SessionEngine) OnRounds(r Rounds) {
	e.roundsMu.Lock()
	e.rounds = r
	e.roundsMu.Unlock()
}

func (e *SessionEngine) OnNews(fn func(News)) {
	e.listenersMu.Lock()
	e.listeners = append(e.listeners, fn)
	e.listenersMu.Unlock()
}

func (e *SessionEngine) RecoverOnConnect(ids []string) {
	e.recoverMu.Lock()
	e.recovering = append(e.recovering, ids...)
	e.recoverMu.Unlock()
}

func (e *SessionEngine) RecordPath(sessionID string) string {
	return filepath.Join(e.config.RecordsDir, sessionID+".jsonl")
}

func (e *SessionEngine) Extra(sessionID string) storetypes.SessionExtra {
	e.slotsMu.Lock()
	defer e.slotsMu.Unlock()
	if sl, ok := e.slots[sessionID]; ok {
		return sl.extra
	}
	return storetypes.SessionExtra{}
}

func (e *SessionEngine) ActiveRunID(sessionID string) *string {
	return e.Extra(sessionID).Run
}

func (e *SessionEngine) WorkspaceSnapshot(sessionID string) WorkspaceSnapshot {
	e.slotsMu.Lock()
	defer e.slotsMu.Unlock()
	if sl, ok := e.slots[sessionID]; ok && sl.workspace != nil {
		return sl.workspace.snapshot()
	}
	return WorkspaceSnapshot{PermissionMode: protocol.SessionPermissionModeBypass}
}

func (e *SessionEngine) HasPendingPermission(sessionID, requestID string) bool {
	snap := e.WorkspaceSnapshot(sessionID)
	for _, p := range snap.PendingPermissions {
		if p.RequestId == requestID {
			return true
		}
	}
	return false
}

// LiveAgent returns the live OAR session handle for sessionID, if any.
func (e *SessionEngine) LiveAgent(sessionID string) (oarcore.Session, bool) {
	return e.live.Get(sessionID)
}

// Close signals disposal of every live OAR session handle.
func (e *SessionEngine) Close() {
	for _, agent := range e.live.DrainAll() {
		agent.SignalDispose()
	}
}

// Session loads a session from host and applies any live phase overlay.
func (e *SessionEngine) Session(ctx context.Context, id string) (*protocol.Session, error) {
	stored, err := e.host.SessionGet(ctx, id)
	if err != nil {
		return nil, StoreError(err)
	}
	if stored == nil {
		return nil, nil
	}
	if ov := e.host.LiveSessionOverlay(id); ov != nil {
		stored.Phase = ov.Phase
	}
	return stored, nil
}

// Sessions lists all sessions with live overlays applied.
func (e *SessionEngine) Sessions(ctx context.Context) ([]protocol.Session, error) {
	all, err := e.host.SessionAll(ctx)
	if err != nil {
		return nil, StoreError(err)
	}
	overlays := e.host.LiveCoreSessionOverlays()
	for i := range all {
		if ov, ok := overlays[string(all[i].Id)]; ok {
			all[i].Phase = ov.Phase
		}
	}
	return all, nil
}

// BeginRun opens a new Run on sessionID, closing any still-open prior run as Interrupted.
func (e *SessionEngine) BeginRun(ctx context.Context, sessionID string, trigger protocol.RunTrigger, heard []string) (string, error) {
	if err := e.EndRun(ctx, sessionID, protocol.OutcomeInterrupted, "", nil); err != nil {
		return "", err
	}
	e.writeMu.Lock()
	nextNum, err := e.host.NextSeq(ctx, "run", 0)
	e.writeMu.Unlock()
	if err != nil {
		return "", StoreError(err)
	}
	id := fmt.Sprintf("r%d", nextNum)
	run := protocol.Run{
		Id:          id,
		Session:     protocol.SessionId(sessionID),
		TriggeredBy: trigger,
		Heard:       nonNilStrings(heard),
		StartedAt:   e.host.Now(),
	}

	e.extraMu.Lock()
	extra := e.Extra(sessionID)
	runCopy := id
	extra.Run = &runCopy
	savedExtra, err := e.host.TxBeginRun(ctx, sessionID, run, extra)
	if err == nil {
		e.slotsMu.Lock()
		sl := e.ensureSlotLocked(sessionID)
		sl.extra = savedExtra
		e.slotsMu.Unlock()
	}
	e.extraMu.Unlock()
	if err != nil {
		return "", StoreError(err)
	}

	if agent, ok := e.live.Get(sessionID); ok {
		if pgid := agent.ProcessGroupID(); pgid != nil {
			_ = e.host.SessionRunSetPGID(ctx, id, pgid)
		}
	}
	e.Record(ctx, sessionID, Step{Kind: StepRunStarted, Run: id})
	return id, nil
}

// EndRun closes the currently open run on sessionID with outcome, summary, and optional spent.
func (e *SessionEngine) EndRun(ctx context.Context, sessionID string, outcome protocol.Outcome, summary string, spent *protocol.Spent) error {
	e.extraMu.Lock()
	defer e.extraMu.Unlock()

	e.slotsMu.Lock()
	sl, ok := e.slots[sessionID]
	if !ok || sl.extra.Run == nil {
		e.slotsMu.Unlock()
		return nil
	}
	runID := *sl.extra.Run
	extra := sl.extra
	extra.Run = nil
	e.slotsMu.Unlock()

	savedExtra, err := e.host.TxEndRun(ctx, sessionID, runID, e.host.Now(), outcome, summary, spent, extra)
	if err != nil {
		return StoreError(err)
	}
	e.slotsMu.Lock()
	e.ensureSlotLocked(sessionID).extra = savedExtra
	e.slotsMu.Unlock()

	e.Record(ctx, sessionID, Step{Kind: StepRunEnded, Run: runID, Outcome: outcome})
	return nil
}

// GoLive installs agent into GenerationTable, commits initial live state, and launches the event pump.
func (e *SessionEngine) GoLive(ctx context.Context, agent oarcore.Session, sess protocol.Session, hook AtomicTxHook) error {
	sid := string(sess.Id)
	extra := e.Extra(sid)
	if rid := agent.ResumeID(); rid != nil && *rid != "" {
		cp := *rid
		extra.AgentSession = &cp
	}
	mask, err := e.host.TxGoLive(ctx, sess, extra, e.host.Now(), hook)
	if err != nil {
		return StoreError(err)
	}
	e.host.MarkDirty(mask)

	e.slotsMu.Lock()
	sl := e.ensureSlotLocked(sid)
	sl.extra = extra
	if sess.Cwd != nil {
		sl.cwd = *sess.Cwd
	}
	e.slotsMu.Unlock()

	gen, prev, hadPrev := e.live.Install(sid, agent)
	if hadPrev {
		prev.SignalDispose()
	}

	e.host.LiveSetSession(sid, LiveSessionSnapshot{
		Phase:   sess.Phase,
		Updated: e.host.Now(),
	})
	cp := sess
	e.eventsBus.Publish(SessionLifecycleEvent{Changed: &cp, At: e.host.Now(), SessionID: sid})

	// Launch generation-guarded event pump via TaskGroup (zero bare go func).
	e.host.Tasks().Go("session.pump."+sid, func(pumpCtx context.Context) {
		e.pumpEvents(pumpCtx, sid, gen, agent)
	})
	return nil
}

func (e *SessionEngine) pumpEvents(ctx context.Context, sessionID string, gen uint64, agent oarcore.Session) {
	eventsCh := agent.Events()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-eventsCh:
			if !ok {
				e.live.RemoveIfCurrent(sessionID, gen)
				return
			}
			if !e.live.IsCurrent(sessionID, gen) {
				return
			}
			evCopy := ev
			e.Record(ctx, sessionID, Step{Kind: StepAgent, AgentEvent: &evCopy})

			if ev.Kind.Type == oarcore.EventToolImages && len(ev.Kind.Images) > 0 {
				e.keepToolImages(ctx, sessionID, ev.AgentPath, ev.Kind.ID, ev.Kind.Images)
			}
			if ev.Kind.Type == oarcore.EventSessionEnded {
				e.live.RemoveIfCurrent(sessionID, gen)
				return
			}
		}
	}
}

func (e *SessionEngine) keepToolImages(ctx context.Context, sessionID string, from []string, callID string, images []oarcore.ImageData) {
	var kept []string
	for i, img := range images {
		raw, err := base64.StdEncoding.DecodeString(img.Data)
		if err != nil {
			continue
		}
		ext := "png"
		if parts := strings.Split(img.MediaType, "/"); len(parts) > 1 && parts[len(parts)-1] != "" {
			ext = parts[len(parts)-1]
		}
		attID, ok, err := e.host.KeepToolImage(ctx, raw, fmt.Sprintf("%s-%d.%s", callID, i, ext), img.MediaType)
		if err != nil {
			slog.Warn("could not keep tool image", slog.String("session_id", sessionID), slog.String("error", err.Error()))
			continue
		}
		if !ok {
			return
		}
		kept = append(kept, attID)
	}
	if len(kept) > 0 {
		e.Record(ctx, sessionID, Step{
			Kind:        StepToolImages,
			Call:        callID,
			From:        from,
			Attachments: kept,
		})
	}
}

// Stop aborts an active session and transitions its phase to Resting.
func (e *SessionEngine) Stop(ctx context.Context, sessionID string) (*protocol.Session, *protocol.ApiError) {
	sess, err := e.Session(ctx, sessionID)
	if err != nil {
		return nil, ToAPIError(err)
	}
	if sess == nil {
		return nil, protocol.NewApiError(protocol.BizCodeSessionNotFound, fmt.Sprintf("session %q not found", sessionID))
	}
	if agent, ok := e.live.Get(sessionID); ok {
		_ = agent.Abort(ctx)
	}
	if err := e.EndRun(ctx, sessionID, protocol.OutcomeInterrupted, "Stopped by user", nil); err != nil {
		return nil, ToAPIError(err)
	}
	nextPhase := RestingPhase()
	updated, mask, err := e.host.TxPersistPhaseChange(ctx, sessionID, nextPhase, nil, nil, protocol.SliceMaskSessions|protocol.SliceMaskBoard)
	if err != nil {
		return nil, ToAPIError(StoreError(err))
	}
	e.host.MarkDirty(mask)
	e.host.LiveSetSession(sessionID, LiveSessionSnapshot{Phase: nextPhase, Updated: e.host.Now()})
	if updated != nil {
		cp := *updated
		e.eventsBus.Publish(SessionLifecycleEvent{Changed: &cp, At: e.host.Now(), SessionID: sessionID})
		return updated, nil
	}
	sess.Phase = nextPhase
	return sess, nil
}

// SettleReport atomically commits a finished session round and enqueues OutboxSessionReported.
func (e *SessionEngine) SettleReport(ctx context.Context, sess *protocol.Session, settlement ReportSettlement) (*protocol.Session, error) {
	sid := string(sess.Id)
	at := e.host.Now()
	nextPhase := SettledPhaseForOutcome(settlement.Outcome)
	if !CanTransitionPhase(sess.Phase, nextPhase) {
		return sess, nil
	}
	runID := settlement.RunID
	if runID == nil {
		runID = e.ActiveRunID(sid)
	}
	commit := FinishTurnCommit{
		SessionID: sid,
		At:        at,
		Outcome:   settlement.Outcome,
		Summary:   settlement.Summary,
		Spent:     settlement.Spent,
		RunID:     runID,
		NextRuns:  sess.Runs + 1,
		NextPhase: nextPhase,
		NextLastRun: protocol.LastRun{
			At:      at,
			Outcome: settlement.Outcome,
			Summary: settlement.Summary,
		},
		OutboxPayload: OutboxSessionReported{
			SessionID: sid,
			RunID:     runID,
			Outcome:   settlement.Outcome,
			Summary:   settlement.Summary,
			At:        at,
			Spent:     settlement.Spent,
			Answer:    settlement.Answer,
		},
		TxHook: settlement.TxHook,
	}
	updated, err := e.host.TxFinishTurn(ctx, commit)
	if err != nil {
		return nil, StoreError(err)
	}
	e.host.OutboxWake()
	e.host.LiveSetSession(sid, LiveSessionSnapshot{Phase: nextPhase, Updated: at})
	if updated != nil {
		cp := *updated
		e.eventsBus.Publish(SessionLifecycleEvent{Changed: &cp, At: at, SessionID: sid})
	}
	return updated, nil
}

// Record records a work-log step into Trajectory and notifies News listeners.
func (e *SessionEngine) Record(ctx context.Context, sessionID string, step Step) {
	if e.trajectory != nil {
		e.trajectory.Step(ctx, sessionID, step)
	}
	e.listenersMu.RLock()
	listeners := append([]func(News){}, e.listeners...)
	e.listenersMu.RUnlock()
	if len(listeners) == 0 {
		return
	}
	e.slotsMu.Lock()
	cwd := ""
	if sl, ok := e.slots[sessionID]; ok {
		cwd = sl.cwd
	}
	e.slotsMu.Unlock()
	news := News{Session: sessionID, Cwd: cwd, Step: step}
	for _, fn := range listeners {
		fn(news)
	}
}

// RecordInterrupted logs interrupted runs discovered during boot recovery.
func (e *SessionEngine) RecordInterrupted(ctx context.Context, pairs [][2]string) {
	for _, p := range pairs {
		e.Record(ctx, p[0], Step{Kind: StepRunEnded, Run: p[1], Outcome: protocol.OutcomeInterrupted})
	}
}

// Mailbox delegation helpers (matching crates/agent/src/runtime/session/mailbox.rs).

func (e *SessionEngine) EnqueueMailbox(ctx context.Context, sessionID, idempotencyKey string, source storetypes.MailboxSource, sourceMessageID *string, payload string) (storetypes.MailboxEntry, error) {
	return e.host.SessionEnqueueMailbox(ctx, sessionID, idempotencyKey, source, sourceMessageID, payload, e.host.Now())
}

func (e *SessionEngine) WithdrawMailbox(ctx context.Context, idempotencyKey string) (bool, error) {
	return e.host.SessionWithdrawMailbox(ctx, idempotencyKey, e.host.Now())
}

func (e *SessionEngine) WithdrawMailboxByMessage(ctx context.Context, messageID string) (uint64, error) {
	return e.host.SessionWithdrawMailboxByMessage(ctx, messageID, e.host.Now())
}

func (e *SessionEngine) ClaimNextMailbox(ctx context.Context, sessionID string) (*storetypes.MailboxEntry, error) {
	return e.host.SessionClaimNextMailbox(ctx, sessionID, e.host.Now())
}

func (e *SessionEngine) ClaimMailboxByKey(ctx context.Context, idempotencyKey string) (bool, error) {
	return e.host.SessionClaimMailboxByKey(ctx, idempotencyKey, e.host.Now())
}

func (e *SessionEngine) SettleMailbox(ctx context.Context, id int64, ok bool, result *string) error {
	return e.host.SessionSettleMailbox(ctx, id, ok, result, e.host.Now())
}

func (e *SessionEngine) MailboxEntries(ctx context.Context, sessionID string) ([]storetypes.MailboxEntry, error) {
	return e.host.SessionListMailbox(ctx, sessionID)
}

func (e *SessionEngine) DrainPassiveContext(ctx context.Context, sessionID string) ([]storetypes.MailboxEntry, error) {
	return e.host.SessionDrainPassiveContext(ctx, sessionID, e.host.Now())
}

func (e *SessionEngine) HasPendingIssueComments(ctx context.Context, sessionID string) (bool, error) {
	return e.host.SessionHasPendingIssueComments(ctx, sessionID)
}

func (e *SessionEngine) ClaimPendingIssueComments(ctx context.Context, sessionID string) ([]storetypes.MailboxEntry, error) {
	return e.host.SessionClaimPendingIssueComments(ctx, sessionID, e.host.Now())
}

func (e *SessionEngine) RequeueClaimedMailboxes(ctx context.Context, ids []int64) error {
	return e.host.SessionRequeueClaimedMailboxes(ctx, ids, e.host.Now())
}

func (e *SessionEngine) ensureSlotLocked(sessionID string) *sessionSlot {
	sl, ok := e.slots[sessionID]
	if !ok {
		sl = &sessionSlot{}
		e.slots[sessionID] = sl
	}
	return sl
}

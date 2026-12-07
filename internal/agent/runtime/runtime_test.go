package runtime

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/agent/runtime/session"
	"vibevalley.dev/vibevalley/internal/agent/storetypes"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

type fakeRuntimeHost struct {
	tasks *kitcore.TaskGroup
	mu    sync.Mutex
	now   int64
	seq   int64

	sessions    map[string]protocol.Session
	extras      map[string]storetypes.SessionExtra
	configs     map[string]storetypes.SessionConfig
	live        map[string]LiveSessionSnapshot
	events      []SessionEventWrite
	mailbox     []storetypes.MailboxEntry
	dirty       protocol.SliceMask
	interrupted []string
}

func newFakeRuntimeHost(tasks *kitcore.TaskGroup) *fakeRuntimeHost {
	return &fakeRuntimeHost{
		tasks:    tasks,
		now:      1000,
		sessions: make(map[string]protocol.Session),
		extras:   make(map[string]storetypes.SessionExtra),
		configs:  make(map[string]storetypes.SessionConfig),
		live:     make(map[string]LiveSessionSnapshot),
	}
}

func (h *fakeRuntimeHost) Now() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.now += 10
	return h.now
}
func (h *fakeRuntimeHost) Tasks() *kitcore.TaskGroup      { return h.tasks }
func (h *fakeRuntimeHost) MarkDirty(m protocol.SliceMask) { h.mu.Lock(); h.dirty |= m; h.mu.Unlock() }
func (h *fakeRuntimeHost) LiveSession(id string) *LiveSessionSnapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s, ok := h.live[id]; ok {
		return &s
	}
	return nil
}
func (h *fakeRuntimeHost) LiveSessionPhase(id string) *protocol.Phase {
	if s := h.LiveSession(id); s != nil {
		return &s.Phase
	}
	return nil
}
func (h *fakeRuntimeHost) LiveSessionOverlay(id string) *LiveSessionOverlay {
	if s := h.LiveSession(id); s != nil {
		return &LiveSessionOverlay{Phase: s.Phase}
	}
	return nil
}
func (h *fakeRuntimeHost) LiveCoreSessionOverlays() map[string]LiveSessionOverlay {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make(map[string]LiveSessionOverlay, len(h.live))
	for k, v := range h.live {
		out[k] = LiveSessionOverlay{Phase: v.Phase}
	}
	return out
}
func (h *fakeRuntimeHost) LiveSetSession(id string, snap LiveSessionSnapshot) {
	h.mu.Lock()
	h.live[id] = snap
	h.mu.Unlock()
}
func (h *fakeRuntimeHost) LiveRemoveSession(id string) {
	h.mu.Lock()
	delete(h.live, id)
	h.mu.Unlock()
}
func (h *fakeRuntimeHost) LiveUpdateSession(id string, fn func(*LiveSessionSnapshot)) {
	h.mu.Lock()
	snap := h.live[id]
	fn(&snap)
	h.live[id] = snap
	h.mu.Unlock()
}
func (h *fakeRuntimeHost) LivePublishSessionEvent(_ int64, _ string, _ protocol.SessionEvent) {}
func (h *fakeRuntimeHost) SubscribeSessionsSlice() SessionsSliceSubscription                  { return nil }
func (h *fakeRuntimeHost) KeepToolImage(_ context.Context, _ []byte, _, _ string) (string, bool, error) {
	return "att-1", true, nil
}
func (h *fakeRuntimeHost) AttachmentFile(_ context.Context, _ string) (string, string, bool, *protocol.ApiError) {
	return "", "", false, nil
}
func (h *fakeRuntimeHost) NextSeq(_ context.Context, _ string, minVal int64) (int64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	if h.seq < minVal {
		h.seq = minVal
	}
	return h.seq, nil
}
func (h *fakeRuntimeHost) DurableChecker(_ context.Context) (DurableSubmissionCheck, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) OutboxEnqueueSessionRemember(_ context.Context, _, _ string, _ *string) error {
	return nil
}
func (h *fakeRuntimeHost) OutboxWake() {}
func (h *fakeRuntimeHost) IssueIDForSession(_ context.Context, _ string) (*string, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionGet(_ context.Context, id string) (*protocol.Session, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s, ok := h.sessions[id]; ok {
		return &s, nil
	}
	return nil, nil
}
func (h *fakeRuntimeHost) SessionPast(_ context.Context, _ string) (*protocol.Session, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionAll(_ context.Context) ([]protocol.Session, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]protocol.Session, 0, len(h.sessions))
	for _, s := range h.sessions {
		out = append(out, s)
	}
	return out, nil
}
func (h *fakeRuntimeHost) SessionTelemetryForSession(_ context.Context, _ string) (*protocol.SessionTelemetry, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionTelemetryBySession(_ context.Context) (map[string]protocol.SessionTelemetry, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionExtras(_ context.Context) (map[string]storetypes.SessionExtra, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make(map[string]storetypes.SessionExtra, len(h.extras))
	for k, v := range h.extras {
		out[k] = v
	}
	return out, nil
}
func (h *fakeRuntimeHost) SessionPutExtra(_ context.Context, id string, extra *storetypes.SessionExtra) error {
	h.mu.Lock()
	h.extras[id] = *extra
	h.mu.Unlock()
	return nil
}
func (h *fakeRuntimeHost) SessionRemoveExtra(_ context.Context, id string) error {
	h.mu.Lock()
	delete(h.extras, id)
	h.mu.Unlock()
	return nil
}
func (h *fakeRuntimeHost) SessionConfig(_ context.Context, id string) (*storetypes.SessionConfig, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if c, ok := h.configs[id]; ok {
		return &c, nil
	}
	return nil, nil
}
func (h *fakeRuntimeHost) SessionPutConfig(_ context.Context, id string, cfg *storetypes.SessionConfig) error {
	h.mu.Lock()
	h.configs[id] = *cfg
	h.mu.Unlock()
	return nil
}
func (h *fakeRuntimeHost) SessionConfigs(_ context.Context) (map[string]storetypes.SessionConfig, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make(map[string]storetypes.SessionConfig, len(h.configs))
	for k, v := range h.configs {
		out[k] = v
	}
	return out, nil
}
func (h *fakeRuntimeHost) SessionRun(_ context.Context, _ string) (*protocol.Run, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionRunSetPGID(_ context.Context, _ string, _ *uint32) error { return nil }
func (h *fakeRuntimeHost) SessionRunActivePGIDs(_ context.Context) ([]ActivePGID, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionListEventsTail(_ context.Context, _, _ string, _ int64) ([]protocol.SessionEvent, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionListEventsAfter(_ context.Context, _, _ string, _, _ int64) ([]protocol.SessionEvent, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionListEventsBefore(_ context.Context, _, _ string, _, _ int64) ([]protocol.SessionEvent, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionListEventsRecentRuns(_ context.Context, _ string, _ *int64, _, _ int64) ([]protocol.SessionEvent, bool, error) {
	return nil, false, nil
}
func (h *fakeRuntimeHost) SessionMaxEventSeq(_ context.Context, _ string) (*int64, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionUpsertEventsBatch(_ context.Context, writes []SessionEventWrite) error {
	h.mu.Lock()
	h.events = append(h.events, writes...)
	h.mu.Unlock()
	return nil
}
func (h *fakeRuntimeHost) SessionDeleteEvents(_ context.Context, _ string) error { return nil }
func (h *fakeRuntimeHost) SessionEnqueueMailbox(_ context.Context, sid, key string, src storetypes.MailboxSource, msgID *string, payload string, now int64) (storetypes.MailboxEntry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e := storetypes.MailboxEntry{
		ID:              int64(len(h.mailbox) + 1),
		SessionID:       sid,
		IdempotencyKey:  key,
		Source:          src,
		SourceMessageID: msgID,
		Payload:         payload,
		Status:          storetypes.MailboxStatusPending,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	h.mailbox = append(h.mailbox, e)
	return e, nil
}
func (h *fakeRuntimeHost) SessionWithdrawMailbox(_ context.Context, key string, _ int64) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.mailbox {
		if h.mailbox[i].IdempotencyKey == key {
			h.mailbox[i].Status = storetypes.MailboxStatusWithdrawn
			return true, nil
		}
	}
	return false, nil
}
func (h *fakeRuntimeHost) SessionWithdrawMailboxByMessage(_ context.Context, _ string, _ int64) (uint64, error) {
	return 0, nil
}
func (h *fakeRuntimeHost) SessionClaimNextMailbox(_ context.Context, _ string, _ int64) (*storetypes.MailboxEntry, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionClaimMailboxByKey(_ context.Context, _ string, _ int64) (bool, error) {
	return true, nil
}
func (h *fakeRuntimeHost) SessionSettleMailbox(_ context.Context, _ int64, _ bool, _ *string, _ int64) error {
	return nil
}
func (h *fakeRuntimeHost) SessionListMailbox(_ context.Context, sid string) ([]storetypes.MailboxEntry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []storetypes.MailboxEntry
	for _, m := range h.mailbox {
		if m.SessionID == sid {
			out = append(out, m)
		}
	}
	return out, nil
}
func (h *fakeRuntimeHost) SessionDrainPassiveContext(_ context.Context, _ string, _ int64) ([]storetypes.MailboxEntry, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionHasPendingIssueComments(_ context.Context, _ string) (bool, error) {
	return false, nil
}
func (h *fakeRuntimeHost) SessionClaimPendingIssueComments(_ context.Context, _ string, _ int64) ([]storetypes.MailboxEntry, error) {
	return nil, nil
}
func (h *fakeRuntimeHost) SessionRequeueClaimedMailboxes(_ context.Context, _ []int64, _ int64) error {
	return nil
}
func (h *fakeRuntimeHost) ReopenInterruptSession(_ context.Context, sess protocol.Session, _ bool, _ int64, _ string) (*string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	sess.Phase = session.RestingPhase()
	h.sessions[string(sess.Id)] = sess
	h.interrupted = append(h.interrupted, string(sess.Id))
	rid := "r-old"
	return &rid, nil
}
func (h *fakeRuntimeHost) TxGoLive(_ context.Context, sess protocol.Session, extra storetypes.SessionExtra, _ int64, _ AtomicTxHook) (protocol.SliceMask, error) {
	h.mu.Lock()
	h.sessions[string(sess.Id)] = sess
	h.extras[string(sess.Id)] = extra
	h.mu.Unlock()
	return protocol.SliceMaskSessions, nil
}
func (h *fakeRuntimeHost) TxLiveTurn(_ context.Context, sess protocol.Session, _ int64, _ AtomicTxHook) (protocol.SliceMask, error) {
	h.mu.Lock()
	h.sessions[string(sess.Id)] = sess
	h.mu.Unlock()
	return protocol.SliceMaskSessions, nil
}
func (h *fakeRuntimeHost) TxPutSession(_ context.Context, sess protocol.Session, dirty protocol.SliceMask) (protocol.SliceMask, error) {
	h.mu.Lock()
	h.sessions[string(sess.Id)] = sess
	h.mu.Unlock()
	return dirty, nil
}
func (h *fakeRuntimeHost) TxDismissSession(_ context.Context, sess protocol.Session, dirty protocol.SliceMask) (protocol.SliceMask, error) {
	h.mu.Lock()
	h.sessions[string(sess.Id)] = sess
	h.mu.Unlock()
	return dirty, nil
}
func (h *fakeRuntimeHost) TxPersistPhaseChange(_ context.Context, id string, phase protocol.Phase, _ *string, _ *protocol.Spent, dirty protocol.SliceMask) (*protocol.Session, protocol.SliceMask, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[id]
	s.Phase = phase
	h.sessions[id] = s
	return &s, dirty, nil
}
func (h *fakeRuntimeHost) TxObserveSubagents(_ context.Context, _, _, _ string, _ protocol.SessionSubagents) (bool, error) {
	return false, nil
}
func (h *fakeRuntimeHost) TxReconcileSubagents(_ context.Context, _ protocol.SessionSubagents) error {
	return nil
}
func (h *fakeRuntimeHost) TxAppendRunHeard(_ context.Context, _ string, _ []string) error { return nil }
func (h *fakeRuntimeHost) TxBeginRun(_ context.Context, sid string, _ protocol.Run, extra storetypes.SessionExtra) (storetypes.SessionExtra, error) {
	h.mu.Lock()
	h.extras[sid] = extra
	h.mu.Unlock()
	return extra, nil
}
func (h *fakeRuntimeHost) TxEndRun(_ context.Context, sid, _ string, _ int64, _ protocol.Outcome, _ string, _ *protocol.Spent, extra storetypes.SessionExtra) (storetypes.SessionExtra, error) {
	h.mu.Lock()
	h.extras[sid] = extra
	h.mu.Unlock()
	return extra, nil
}
func (h *fakeRuntimeHost) TxFinishTurn(_ context.Context, commit FinishTurnCommit) (*protocol.Session, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.sessions[commit.SessionID]
	s.Phase = commit.NextPhase
	s.Runs = commit.NextRuns
	lr := commit.NextLastRun
	s.LastRun = &lr
	h.sessions[commit.SessionID] = s
	return &s, nil
}

func TestPhaseFSMInvariantsAndReportParsing(t *testing.T) {
	working := protocol.NewPhaseWorking(100, protocol.SessionActionThinking, "")
	done := session.SettledPhaseForOutcome(protocol.OutcomeCompleted)
	resting := session.SettledPhaseForOutcome(protocol.OutcomeInterrupted)
	failed := session.SettledPhaseForOutcome(protocol.OutcomeFailed)
	closed := session.ClosedPhase(300, protocol.SessionCloseCompleted)

	if !session.CanTransitionPhase(working, done) || !session.CanTransitionPhase(done, closed) {
		t.Fatal("expected valid forward transitions")
	}
	if session.CanTransitionPhase(closed, done) || session.CanTransitionPhase(closed, resting) || session.CanTransitionPhase(closed, failed) {
		t.Fatal("closed phase must not transition to done/resting/failed")
	}
	if !session.CanTransitionPhase(closed, working) || !session.CanTransitionPhase(closed, closed) {
		t.Fatal("closed phase must allow explicit working reopen or idempotent closed")
	}

	var rep Report
	raw := `{"status":"blocked","summary":"need input","questions":["Proceed?",{"question":"Pick DB","options":["sqlite","pg"]}],"answer":{"conclusion":"Use SQLite"}}`
	if err := json.Unmarshal([]byte(raw), &rep); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	if rep.Status != session.ReportStatusBlocked || len(rep.Questions) != 2 || rep.Answer == nil || rep.Answer.Conclusion != "Use SQLite" {
		t.Fatalf("unexpected report: %+v", rep)
	}
}

func TestRuntimeBootReopenMailboxAndJournal(t *testing.T) {
	ctx := context.Background()
	tg := kitcore.NewTaskGroup(ctx)
	defer tg.Shutdown(time.Second)

	host := newFakeRuntimeHost(tg)
	host.sessions["s-active"] = protocol.Session{
		Id:      "s-active",
		Runtime: "claude",
		Phase:   protocol.NewPhaseWorking(500, protocol.SessionActionThinking, ""),
	}

	cfg := RuntimeConfigUnder(t.TempDir())
	rt, opened, err := Open(ctx, host, &RuntimeDriver{}, cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer rt.Close(ctx)

	if len(opened.Interrupted) != 1 || opened.Interrupted[0][0] != "s-active" {
		t.Fatalf("expected s-active to be interrupted on boot, got %+v", opened)
	}

	// Door token minting + revocation.
	rt.SetMCPURL("http://127.0.0.1:8787/mcp")
	tok := rt.SessionEngine().MCPTokenFor("s-active")
	if who, ok := rt.Who(tok); !ok || who != "s-active" {
		t.Fatalf("expected token -> s-active, got %q/%v", who, ok)
	}

	// Mailbox enqueue + list + withdraw.
	if _, err := rt.EnqueueMailbox(ctx, "s-active", "k1", storetypes.MailboxSourceWorkspaceUser, nil, `{"text":"hi"}`); err != nil {
		t.Fatalf("EnqueueMailbox: %v", err)
	}
	entries, _ := rt.MailboxEntries(ctx, "s-active")
	if len(entries) != 1 || entries[0].IdempotencyKey != "k1" {
		t.Fatalf("unexpected mailbox entries: %+v", entries)
	}
	if ok, err := rt.WithdrawMailbox(ctx, "k1"); err != nil || !ok {
		t.Fatalf("WithdrawMailbox: %v %v", ok, err)
	}

	// Journal incremental text streaming + tool correlation + flush.
	j := session.NewJournal(nil, 0)
	t0 := time.UnixMilli(10_000)
	j.Apply(Step{Kind: session.StepRunStarted, Run: "r1"}, t0)
	j.Apply(Step{Kind: session.StepAgent, AgentEvent: &oarcore.Event{
		Kind: oarcore.EventKind{Type: oarcore.EventTextDelta, Text: "Hello "},
	}}, t0)
	j.Apply(Step{Kind: session.StepAgent, AgentEvent: &oarcore.Event{
		Kind: oarcore.EventKind{Type: oarcore.EventTextDelta, Text: "world!"},
	}}, t0.Add(50*time.Millisecond))
	j.Apply(Step{Kind: session.StepRunEnded, Run: "r1", Outcome: protocol.OutcomeCompleted}, t0.Add(400*time.Millisecond))

	entriesEv := j.Entries()
	if len(entriesEv) != 3 || entriesEv[1].Text != "Hello world!" {
		t.Fatalf("unexpected journal entries: %+v", entriesEv)
	}
	due := j.Due(true, t0.Add(500*time.Millisecond))
	if len(due) != 3 {
		t.Fatalf("expected 3 due events, got %d", len(due))
	}
}

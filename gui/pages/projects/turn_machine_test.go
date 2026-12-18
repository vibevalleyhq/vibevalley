package projects

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	shell "vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func hasTurnEffect(effs []TurnEffect, kind TurnEffectKind) (TurnEffect, bool) {
	for _, e := range effs {
		if e.Kind == kind {
			return e, true
		}
	}
	return TurnEffect{}, false
}

func TestTurnMachineEnqueuesWithAttachmentsWhenBusy(t *testing.T) {
	// L1 fact: server is streaming (even if only LiveActive+HasEvents is true, which previously bypassed SessionWorking!)
	f := SessionTurnFacts{
		LiveActive: true,
		HasEvents:  true,
	}
	st := DeriveTurnState(f)
	if st.Phase != TurnPhaseStreaming {
		t.Fatalf("expected TurnPhaseStreaming, got %v", st.Phase)
	}
	if act := DeriveComposerAction(st.Phase, true); act != ComposerActionEnqueue {
		t.Fatalf("expected ComposerActionEnqueue while streaming with draft/attachments, got %v", act)
	}

	// Submit a prompt WITH image attachments while busy -> must enqueue, never fire SendRPC.
	next, effs := StepTurnMachine(f, TurnEvent{
		Kind: TurnEvSubmitPrompt,
		Prompt: chat.QueuedPrompt{
			Text:        "这个是不是多此一举？",
			Attachments: []string{"att-img-1"},
			AttachNames: []string{"screenshot.png"},
		},
	})
	if _, sent := hasTurnEffect(effs, TurnEffSendRPC); sent {
		t.Fatalf("must NOT emit TurnEffSendRPC when session is busy")
	}
	if _, cleared := hasTurnEffect(effs, TurnEffClearComposer); !cleared {
		t.Fatalf("expected TurnEffClearComposer on enqueue")
	}
	if len(next.Queue) != 1 || len(next.Queue[0].Attachments) != 1 || next.Queue[0].Attachments[0] != "att-img-1" {
		t.Fatalf("expected attachment-bearing prompt in queue, got %+v", next.Queue)
	}
	if next.Queue[0].Paused {
		t.Fatalf("live-enqueued item must be armed (!Paused), got Paused=true")
	}

	// Also verify pure-image (empty text + attachment) enqueues cleanly.
	next2, _ := StepTurnMachine(next, TurnEvent{
		Kind: TurnEvSubmitPrompt,
		Prompt: chat.QueuedPrompt{
			Attachments: []string{"att-only-img"},
			AttachNames: []string{"only.png"},
		},
	})
	if len(next2.Queue) != 2 {
		t.Fatalf("expected pure-image prompt to enqueue, queue len=%d", len(next2.Queue))
	}
}

func TestTurnMachineActiveTurnConflictReconcilesToQueueWithoutError(t *testing.T) {
	// Client believed session was Idle, submitted prompt with attachment, and server replied "already has active turn".
	f := SessionTurnFacts{}
	f, effs := StepTurnMachine(f, TurnEvent{
		Kind: TurnEvSubmitPrompt,
		Prompt: chat.QueuedPrompt{
			ID:          "qp-conflict",
			Text:        "follow up with image",
			Attachments: []string{"att-99"},
			AttachNames: []string{"shot.png"},
		},
	})
	if _, ok := hasTurnEffect(effs, TurnEffSendRPC); !ok {
		t.Fatalf("expected initial TurnEffSendRPC from Idle")
	}
	f, _ = StepTurnMachine(f, TurnEvent{Kind: TurnEvBindOptimisticID, OptID: "opt-1"})

	// Server rejects with runtimebridge active-turn conflict -> must NOT emit FailOptimistic;
	// must drop optimistic bubble, prepend to queue, reconcile to Streaming, and ensure poller!
	f, effs = StepTurnMachine(f, TurnEvent{
		Kind:    TurnEvSendFailed,
		ErrText: `runtimebridge: session "sess_8c68eb8a5ea7590d" already has active turn "run_93c67b7706da574f"`,
	})
	if _, failed := hasTurnEffect(effs, TurnEffFailOptimistic); failed {
		t.Fatalf("active-turn conflict must NOT emit TurnEffFailOptimistic error banner")
	}
	if drop, ok := hasTurnEffect(effs, TurnEffDropOptimistic); !ok || drop.OptID != "opt-1" {
		t.Fatalf("expected TurnEffDropOptimistic(opt-1), got %+v", effs)
	}
	if _, ok := hasTurnEffect(effs, TurnEffEnsurePoller); !ok {
		t.Fatalf("expected TurnEffEnsurePoller after active-turn conflict")
	}
	st := DeriveTurnState(f)
	if st.Phase != TurnPhaseStreaming {
		t.Fatalf("expected reconciled phase TurnPhaseStreaming, got %v", st.Phase)
	}
	if len(f.Queue) != 1 || f.Queue[0].Text != "follow up with image" || len(f.Queue[0].Attachments) != 1 {
		t.Fatalf("expected prompt + attachments preserved in queue, got %+v", f.Queue)
	}
}

func TestTurnMachineIdempotentDrainAndPausedOnRestart(t *testing.T) {
	// 1. Live armed queue drains exactly once even if two pollers fire TurnEvTurnSettled back-to-back.
	f := SessionTurnFacts{
		EventWorking: true,
		HasEvents:    true,
		Queue: []chat.QueuedPrompt{
			{ID: "q1", Text: "first", Attachments: []string{"a1"}},
			{ID: "q2", Text: "second"},
		},
	}
	f, effs1 := StepTurnMachine(f, TurnEvent{Kind: TurnEvTurnSettled})
	send1, ok := hasTurnEffect(effs1, TurnEffSendRPC)
	if !ok || send1.Prompt.ID != "q1" || len(send1.Prompt.Attachments) != 1 {
		t.Fatalf("expected first settle to pop and send q1 with attachments, got %+v", effs1)
	}
	// Duplicate settle from split_sync while q1's SendRPC is still in flight:
	f, effs2 := StepTurnMachine(f, TurnEvent{Kind: TurnEvTurnSettled})
	if _, dup := hasTurnEffect(effs2, TurnEffSendRPC); dup {
		t.Fatalf("duplicate TurnEvTurnSettled while Sending must NOT pop q2 prematurely")
	}
	if len(f.Queue) != 1 || f.Queue[0].ID != "q2" {
		t.Fatalf("expected q2 still waiting in queue, got %+v", f.Queue)
	}

	// 2. Restored queue across app restart MUST stay Paused (never auto-drains on TurnEvTurnSettled),
	// and sends only when user explicitly dispatches TurnEvTriggerQueued!
	restoredFacts, _ := StepTurnMachine(SessionTurnFacts{}, TurnEvent{
		Kind: TurnEvRestorePersistedQueue,
		Restored: []chat.QueuedPrompt{
			{ID: "r1", Text: "restored prompt", Attachments: []string{"img-r1"}, Paused: false},
		},
	})
	st := DeriveTurnState(restoredFacts)
	if st.Phase != TurnPhaseIdle || st.QueuePhase != QueuePhasePaused {
		t.Fatalf("expected (Idle, QueuePhasePaused) after restore, got (%v, %v)", st.Phase, st.QueuePhase)
	}
	// Even if a TurnSettled arrives, paused item MUST NOT auto-send.
	afterSettle, settleEffs := StepTurnMachine(restoredFacts, TurnEvent{Kind: TurnEvTurnSettled})
	if _, autoSent := hasTurnEffect(settleEffs, TurnEffSendRPC); autoSent {
		t.Fatalf("restored paused queue item must NEVER auto-send without manual trigger")
	}
	if len(afterSettle.Queue) != 1 {
		t.Fatalf("expected restored item still in queue")
	}

	// Manual trigger sends it immediately!
	triggered, trigEffs := StepTurnMachine(afterSettle, TurnEvent{Kind: TurnEvTriggerQueued, QueueIndex: 0})
	sent, ok := hasTurnEffect(trigEffs, TurnEffSendRPC)
	if !ok || sent.Prompt.Text != "restored prompt" || len(sent.Prompt.Attachments) != 1 {
		t.Fatalf("expected manual trigger to send restored prompt + attachments, got %+v", trigEffs)
	}
	if len(triggered.Queue) != 0 || DeriveTurnState(triggered).Phase != TurnPhaseSending {
		t.Fatalf("expected queue empty and phase Sending after manual trigger")
	}
}

func TestTurnMachineSteerWhileStreamingStopsThenDrainsTarget(t *testing.T) {
	f := SessionTurnFacts{
		EventWorking: true,
		HasEvents:    true,
		Queue: []chat.QueuedPrompt{
			{ID: "q1", Text: "first"},
			{ID: "q2", Text: "urgent second"},
		},
	}
	// User triggers q2 ("interrupt current turn and send q2 now")
	f, effs := StepTurnMachine(f, TurnEvent{Kind: TurnEvTriggerQueued, QueueID: "q2"})
	if _, stopSent := hasTurnEffect(effs, TurnEffStopRPC); !stopSent {
		t.Fatalf("expected TurnEffStopRPC when steering while streaming")
	}
	if DeriveTurnState(f).Phase != TurnPhaseStopping || DeriveTurnState(f).QueuePhase != QueuePhaseSteering {
		t.Fatalf("expected (Stopping, Steering), got %+v", DeriveTurnState(f))
	}
	// Once stop settles, q2 must fire before q1!
	f, settleEffs := StepTurnMachine(f, TurnEvent{Kind: TurnEvTurnSettled})
	sent, ok := hasTurnEffect(settleEffs, TurnEffSendRPC)
	if !ok || sent.Prompt.ID != "q2" {
		t.Fatalf("expected steered item q2 to fire on settle, got %+v", settleEffs)
	}
	if len(f.Queue) != 1 || f.Queue[0].ID != "q1" {
		t.Fatalf("expected q1 remaining in queue, got %+v", f.Queue)
	}
}

func TestPersistedQueueRestoresPausedAcrossRestart(t *testing.T) {
	ctx := t.Context()
	store, err := workspace.OpenInMemoryStore(ctx)
	if err != nil {
		t.Fatalf("OpenInMemoryStore: %v", err)
	}
	defer func() { _ = store.Close() }()

	dir := initTempGitRepoUX(t)
	s1, pg1 := newUXTestShellAndPage(t)
	repo1 := BuildRepoEntry("demo", dir, nil, nil)
	repo1.Layout.OpenChatSession("sess-persist-1", "antigravity", dir, new("PersistQueue"))
	pg1.mu.Lock()
	pg1.Repos = []*RepoEntry{repo1}
	pg1.ActiveRepoID = repo1.ID
	persistKey := SessionKey("sess-persist-1")
	pg1.ActiveSessionUIKey = persistKey
	_ = pg1.stepTurnLocked(persistKey, TurnEvent{
		Kind:      TurnEvSyncServerFacts,
		EventWork: true,
		HasEvents: true,
	})
	_ = pg1.stepTurnLocked(persistKey, TurnEvent{
		Kind: TurnEvSubmitPrompt,
		Prompt: chat.QueuedPrompt{
			ID:          "qp-disk-1",
			Text:        "带图片的待发消息",
			Attachments: []string{"att-disk-1"},
			AttachNames: []string{"ui.png"},
		},
	})
	pg1.mu.Unlock()
	pg1.AttachPersistence(ctx, store)
	if err := pg1.FlushPersistedState(ctx); err != nil {
		t.Fatalf("FlushPersistedState: %v", err)
	}
	_ = s1

	// Simulate fresh app restart reading from the same persistence store.
	_, pg2 := newUXTestShellAndPage(t)
	repo2 := BuildRepoEntry("demo", dir, nil, nil)
	pg2.mu.Lock()
	pg2.Repos = []*RepoEntry{repo2}
	pg2.ActiveRepoID = repo2.ID
	pg2.mu.Unlock()
	pg2.AttachPersistence(ctx, store)

	pg2.mu.Lock()
	restored := pg2.queuedPromptsForKeyLocked(persistKey)
	st := pg2.turnStateForKeyLocked(persistKey)
	pg2.mu.Unlock()

	if len(restored) != 1 {
		t.Fatalf("expected 1 persisted queued prompt after restart, got %+v", restored)
	}
	if !restored[0].Paused || restored[0].Text != "带图片的待发消息" || len(restored[0].Attachments) != 1 {
		t.Fatalf("expected restored item Paused=true with attachments preserved, got %+v", restored[0])
	}
	if st.QueuePhase != QueuePhasePaused {
		t.Fatalf("expected QueuePhasePaused after restart, got %v", st.QueuePhase)
	}
}

func TestTurnMachineSyncServerFactsDrainsArmedQueueButNeverPaused(t *testing.T) {
	// 1. Armed queue stranded when server facts report idle -> must drain on CanDrain=true.
	armed := SessionTurnFacts{
		EventWorking: true,
		LiveActive:   true,
		HasEvents:    true,
		Queue:        []chat.QueuedPrompt{{ID: "q-armed", Text: "next turn please"}},
	}
	after, effs := StepTurnMachine(armed, TurnEvent{
		Kind:       TurnEvSyncServerFacts,
		EventWork:  false,
		LiveActive: false,
		HasEvents:  true,
		CanDrain:   true,
	})
	sent, ok := hasTurnEffect(effs, TurnEffSendRPC)
	if !ok || sent.Prompt.ID != "q-armed" {
		t.Fatalf("expected TurnEvSyncServerFacts(CanDrain=true) to drain armed queue, got effs=%+v", effs)
	}
	if len(after.Queue) != 0 || DeriveTurnState(after).Phase != TurnPhaseSending {
		t.Fatalf("expected empty queue + TurnPhaseSending, got len=%d phase=%v", len(after.Queue), DeriveTurnState(after).Phase)
	}

	// 2. Paused restored queue MUST NEVER auto-drain even with CanDrain=true.
	paused := SessionTurnFacts{
		HasEvents: true,
		Queue:     []chat.QueuedPrompt{{ID: "q-paused", Text: "restored", Paused: true}},
	}
	afterPaused, pausedEffs := StepTurnMachine(paused, TurnEvent{
		Kind:       TurnEvSyncServerFacts,
		EventWork:  false,
		LiveActive: false,
		HasEvents:  true,
		CanDrain:   true,
	})
	if _, sentPaused := hasTurnEffect(pausedEffs, TurnEffSendRPC); sentPaused {
		t.Fatalf("paused queue item must never auto-drain on TurnEvSyncServerFacts")
	}
	if len(afterPaused.Queue) != 1 {
		t.Fatalf("expected paused item preserved in queue")
	}
}

func TestSessionEndedByEventsHandlesTrailingMetadataAfterRunEnd(t *testing.T) {
	if !sessionEndedByEvents([]protocol.SessionEvent{
		{Seq: 1, Type: protocol.SessionEventTypeRunStart},
		{Seq: 2, Type: protocol.SessionEventTypeAssistantMessage},
		{Seq: 3, Type: protocol.SessionEventTypeRunEnd},
		{Seq: 4, Type: protocol.SessionEventTypeLlmUsage},
	}) {
		t.Fatalf("expected RunEnd followed by LlmUsage metadata to report ended=true")
	}
	if sessionEndedByEvents([]protocol.SessionEvent{
		{Seq: 1, Type: protocol.SessionEventTypeRunStart},
		{Seq: 2, Type: protocol.SessionEventTypeRunEnd},
		{Seq: 3, Type: protocol.SessionEventTypeRunStart},
		{Seq: 4, Type: protocol.SessionEventTypeAssistantMessage},
	}) {
		t.Fatalf("expected active RunStart after prior RunEnd to report ended=false")
	}
}

type queuedDrainStubTransport struct {
	mu              sync.Mutex
	bundle          protocol.SliceBundle
	events          []protocol.SessionEvent
	eventsBySession map[string][]protocol.SessionEvent
	sent            []string
	sendCh          chan string
}

func (st *queuedDrainStubTransport) Call(_ context.Context, op string, payload json.RawMessage) (bridge.CallReply, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	switch op {
	case protocol.EndpointSessionEventList.Op():
		var in protocol.SessionEventListInput
		_ = json.Unmarshal(payload, &in)
		evs := st.events
		if st.eventsBySession != nil {
			evs = st.eventsBySession[in.Id]
		}
		raw, _ := json.Marshal(protocol.SessionEventPage{Events: append([]protocol.SessionEvent(nil), evs...)})
		return bridge.CallReply{Seq: st.bundle.Seq, Payload: raw}, nil
	case protocol.EndpointSessionSend.Op():
		var in protocol.SessionSendInput
		_ = json.Unmarshal(payload, &in)
		st.sent = append(st.sent, in.Text)
		if st.eventsBySession != nil {
			evs := st.eventsBySession[in.Id]
			nextSeq := int64(len(evs) + 1)
			st.eventsBySession[in.Id] = append(evs,
				protocol.SessionEvent{Seq: nextSeq, Type: protocol.SessionEventTypeUserMessage, Text: in.Text},
				protocol.SessionEvent{Seq: nextSeq + 1, Type: protocol.SessionEventTypeRunStart},
			)
		} else {
			nextSeq := int64(len(st.events) + 1)
			st.events = append(st.events,
				protocol.SessionEvent{Seq: nextSeq, Type: protocol.SessionEventTypeUserMessage, Text: in.Text},
				protocol.SessionEvent{Seq: nextSeq + 1, Type: protocol.SessionEventTypeRunStart},
			)
		}
		st.bundle.Seq++
		for i := range st.bundle.Sessions.Sessions {
			if st.bundle.Sessions.Sessions[i].Id == in.Id || (in.Id == "" && i == 0) {
				st.bundle.Sessions.Sessions[i].Phase = protocol.PhaseView{Tag: protocol.PhaseKindWorking}
			}
		}
		select {
		case st.sendCh <- in.Text:
		default:
		}
		return bridge.CallReply{Seq: st.bundle.Seq, Payload: json.RawMessage(`{}`)}, nil
	default:
		return bridge.CallReply{Seq: st.bundle.Seq, Payload: json.RawMessage(`{}`)}, nil
	}
}

func (st *queuedDrainStubTransport) SnapshotBundle() protocol.SliceBundle {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.bundle
}

func (st *queuedDrainStubTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func TestQueuedPromptAutoDrainsAcrossConsecutiveTurnsAndOffRoute(t *testing.T) {
	stub := &queuedDrainStubTransport{
		sendCh: make(chan string, 4),
		bundle: protocol.SliceBundle{
			Seq: 1,
			Sessions: protocol.SessionsSlice{
				Seq: 1,
				Sessions: []protocol.SessionView{{
					Id:      "sess-drain-1",
					Name:    "DrainTest",
					Runtime: "claude",
					Phase:   protocol.PhaseView{Tag: protocol.PhaseKindWorking},
				}},
			},
		},
		events: []protocol.SessionEvent{
			{Seq: 1, Type: protocol.SessionEventTypeUserMessage, Text: "turn 1"},
			{Seq: 2, Type: protocol.SessionEventTypeRunStart},
		},
	}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	defer b.Close()
	sh := shell.NewShell(b, platform.NewHost(), true)
	defer sh.Close()
	// Even if user switches away from /projects to /notes while waiting, armed queue must still drain!
	sh.Navigate(string(shell.RouteNotes))

	pg := New()
	pg.StreamPollInterval = 15 * time.Millisecond
	defer pg.stopStreamPoller()

	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("demo", dir, nil, nil)
	repo.Layout.OpenChatSession("sess-drain-1", "claude", dir, new("DrainTest"))
	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	key := SessionKey("sess-drain-1")
	pg.ActiveSessionUIKey = key
	_ = pg.stepTurnLocked(key, TurnEvent{Kind: TurnEvSyncServerFacts, EventWork: true, LiveActive: true, HasEvents: true})
	_ = pg.stepTurnLocked(key, TurnEvent{Kind: TurnEvSubmitPrompt, Prompt: chat.QueuedPrompt{ID: "q-2", Text: "turn 2 queued"}})
	_ = pg.stepTurnLocked(key, TurnEvent{Kind: TurnEvSubmitPrompt, Prompt: chat.QueuedPrompt{ID: "q-3", Text: "turn 3 queued"}})
	pg.mu.Unlock()

	pg.ensureStreamPoller(sh, "sess-drain-1")

	// Finish Turn 1 with a trailing LlmUsage event after RunEnd.
	stub.mu.Lock()
	stub.events = append(stub.events,
		protocol.SessionEvent{Seq: 3, Type: protocol.SessionEventTypeAssistantMessage, Text: "done 1"},
		protocol.SessionEvent{Seq: 4, Type: protocol.SessionEventTypeRunEnd},
		protocol.SessionEvent{Seq: 5, Type: protocol.SessionEventTypeLlmUsage},
	)
	stub.bundle.Seq++
	stub.bundle.Sessions.Sessions[0].Phase = protocol.PhaseView{Tag: protocol.PhaseKindResting}
	stub.mu.Unlock()

	select {
	case got := <-stub.sendCh:
		if got != "turn 2 queued" {
			t.Fatalf("expected turn 2 queued to auto-send, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for queued prompt #2 to auto-drain")
	}

	// Finish Turn 2 -> poller must STILL be alive and auto-drain Turn 3!
	stub.mu.Lock()
	nextSeq := int64(len(stub.events) + 1)
	stub.events = append(stub.events,
		protocol.SessionEvent{Seq: nextSeq, Type: protocol.SessionEventTypeAssistantMessage, Text: "done 2"},
		protocol.SessionEvent{Seq: nextSeq + 1, Type: protocol.SessionEventTypeRunEnd},
	)
	stub.bundle.Seq++
	stub.bundle.Sessions.Sessions[0].Phase = protocol.PhaseView{Tag: protocol.PhaseKindResting}
	stub.mu.Unlock()

	select {
	case got := <-stub.sendCh:
		if got != "turn 3 queued" {
			t.Fatalf("expected turn 3 queued to auto-send, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for queued prompt #3 to auto-drain (poller exited early!)")
	}
}

func TestMultiSessionBackgroundQueueDrainDoesNotStarveOnSwitch(t *testing.T) {
	stub := &queuedDrainStubTransport{
		sendCh: make(chan string, 4),
		bundle: protocol.SliceBundle{
			Seq: 1,
			Sessions: protocol.SessionsSlice{
				Seq: 1,
				Sessions: []protocol.SessionView{
					{Id: "sess-a", Name: "SessionA", Runtime: "claude", Phase: protocol.PhaseView{Tag: protocol.PhaseKindWorking}},
					{Id: "sess-b", Name: "SessionB", Runtime: "codex", Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}},
				},
			},
		},
		eventsBySession: map[string][]protocol.SessionEvent{
			"sess-a": {
				{Seq: 1, Type: protocol.SessionEventTypeUserMessage, Text: "a-turn-1"},
				{Seq: 2, Type: protocol.SessionEventTypeRunStart},
			},
			"sess-b": {
				{Seq: 1, Type: protocol.SessionEventTypeUserMessage, Text: "b-turn-1"},
				{Seq: 2, Type: protocol.SessionEventTypeRunEnd},
			},
		},
	}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	defer b.Close()
	sh := shell.NewShell(b, platform.NewHost(), true)
	defer sh.Close()

	pg := New()
	pg.StreamPollInterval = 15 * time.Millisecond
	defer pg.stopStreamPoller()

	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("demo", dir, nil, nil)
	repo.Layout.OpenChatSession("sess-a", "claude", dir, new("SessionA"))
	repo.Layout.OpenChatSession("sess-b", "codex", dir, new("SessionB"))
	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	keyA := SessionKey("sess-a")
	pg.ActiveSessionUIKey = SessionKey("sess-b")
	_ = pg.stepTurnLocked(keyA, TurnEvent{Kind: TurnEvSyncServerFacts, EventWork: true, LiveActive: true, HasEvents: true})
	_ = pg.stepTurnLocked(keyA, TurnEvent{Kind: TurnEvSubmitPrompt, Prompt: chat.QueuedPrompt{ID: "qa-2", Text: "a-turn-2 queued"}})
	pg.mu.Unlock()

	pg.ensureStreamPoller(sh, "sess-a")

	// Switch foreground focus to idle sess-b and then to a blank tab (""):
	// neither must kill sess-a's background poller!
	pg.syncLiveSessionStreaming(sh, "sess-b")
	pg.syncLiveSessionStreaming(sh, "")

	// Complete sess-a Turn 1 on server -> sess-a must still auto-drain qa-2!
	stub.mu.Lock()
	stub.eventsBySession["sess-a"] = append(stub.eventsBySession["sess-a"],
		protocol.SessionEvent{Seq: 3, Type: protocol.SessionEventTypeAssistantMessage, Text: "a-done-1"},
		protocol.SessionEvent{Seq: 4, Type: protocol.SessionEventTypeRunEnd},
	)
	stub.bundle.Seq++
	stub.bundle.Sessions.Sessions[0].Phase = protocol.PhaseView{Tag: protocol.PhaseKindResting}
	stub.mu.Unlock()

	select {
	case got := <-stub.sendCh:
		if got != "a-turn-2 queued" {
			t.Fatalf("expected sess-a queued prompt to auto-drain, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out: switching to idle sess-b / blank tab starved sess-a background poller")
	}
}

func TestEditQueuedPromptRestoresDraftAndAttachments(t *testing.T) {
	sh, pg := newUXTestShellAndPage(t)
	dir := initTempGitRepoUX(t)
	repo := BuildRepoEntry("demo", dir, nil, nil)
	repo.Layout.OpenChatSession("sess-edit-q", "claude", dir, new("EditQ"))

	pg.mu.Lock()
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	key := SessionKey("sess-edit-q")
	pg.ActiveSessionUIKey = key
	_ = pg.stepTurnLocked(key, TurnEvent{Kind: TurnEvSyncServerFacts, EventWork: true, HasEvents: true})
	_ = pg.stepTurnLocked(key, TurnEvent{
		Kind: TurnEvSubmitPrompt,
		Prompt: chat.QueuedPrompt{
			ID:          "qe-1",
			Text:        "需要改一下的待发提示词",
			Attachments: []string{"att-edit-1"},
			AttachNames: []string{"mockup.png"},
		},
	})
	pg.mu.Unlock()
	pg.ChatDraft.Set("已有草稿")

	pg.editQueuedPromptToDraft(sh, 0)

	pg.mu.Lock()
	remaining := pg.queuedPromptsForKeyLocked(key)
	atts := append([]string(nil), pg.PendingAttachments...)
	names := append([]string(nil), pg.PendingAttachNames...)
	pg.mu.Unlock()

	if len(remaining) != 0 {
		t.Fatalf("expected queued item removed after edit-back, got %+v", remaining)
	}
	if got := pg.ChatDraft.Peek(); got != "需要改一下的待发提示词\n已有草稿" {
		t.Fatalf("expected restored draft text combined with existing draft, got %q", got)
	}
	if len(atts) != 1 || atts[0] != "att-edit-1" || len(names) != 1 || names[0] != "mockup.png" {
		t.Fatalf("expected restored attachment, got atts=%v names=%v", atts, names)
	}
}

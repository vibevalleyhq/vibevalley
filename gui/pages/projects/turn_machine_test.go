package projects

import (
	"testing"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/host/workspace"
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
	pg1.ActiveSessionUIKey = "sess:sess-persist-1"
	_ = pg1.stepTurnLocked("sess:sess-persist-1", TurnEvent{
		Kind:      TurnEvSyncServerFacts,
		EventWork: true,
		HasEvents: true,
	})
	_ = pg1.stepTurnLocked("sess:sess-persist-1", TurnEvent{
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
	restored := pg2.queuedPromptsForKeyLocked("sess:sess-persist-1")
	st := pg2.turnStateForKeyLocked("sess:sess-persist-1")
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

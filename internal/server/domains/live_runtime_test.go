package domains

import (
	"strings"
	"sync/atomic"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/storesql"
)

func TestSessionStreamWriterCoalesces500DeltasUnder30Writes(t *testing.T) {
	env := newTestEnv(t)

	cwd1 := t.TempDir()
	sess, apiErr := env.agent.SessionOpenWorkspace(env.ctx, protocol.SessionOpenWorkspaceInput{
		Cwd: &cwd1,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}

	var batchWrites atomic.Int64
	w := newSessionStreamWriter(env.agent, sess.Session.Id, "run-coalesce-1", 0)
	w.onBatchWritten = func() { batchWrites.Add(1) }

	// Stream 100 thinking deltas + 500 text deltas.
	for range 100 {
		w.onThinkingDelta("th ")
	}
	for range 500 {
		w.onTextDelta("tok ")
	}
	w.onTurnFinished(protocol.OutcomeCompleted, "done")

	writes := batchWrites.Load()
	if writes > 2 {
		t.Fatalf("expected <=2 SQLite UpsertEventsBatch writes for 600 streaming deltas, got %d", writes)
	}
	if writes == 0 {
		t.Fatalf("expected at least 1 SQLite write, got 0")
	}

	// Verify all 100 thinking tokens and 500 text tokens were persisted intact.
	events, err := env.store.SQL.Session.ListEventsAfter(env.ctx, sess.Session.Id, "", 0, 100)
	if err != nil {
		t.Fatalf("ListEventsAfter: %v", err)
	}
	var gotThinking, gotText string
	var sawRunEnd bool
	for _, ev := range events {
		switch ev.Type {
		case protocol.SessionEventTypeAssistantThinking:
			gotThinking = ev.Text
		case protocol.SessionEventTypeAssistantMessage:
			gotText = ev.Text
		case protocol.SessionEventTypeRunEnd:
			sawRunEnd = true
		}
	}
	if gotThinking != strings.Repeat("th ", 100) {
		t.Fatalf("thinking text mismatch: len=%d, want %d", len(gotThinking), len(strings.Repeat("th ", 100)))
	}
	if gotText != strings.Repeat("tok ", 500) {
		t.Fatalf("assistant text mismatch: len=%d, want %d", len(gotText), len(strings.Repeat("tok ", 500)))
	}
	if !sawRunEnd {
		t.Fatal("expected RunEnd event to be persisted")
	}

	// Verify mid-turn deltas are immediately visible via LiveState overlay with zero SQLite writes.
	cwd2 := t.TempDir()
	sess2, apiErr := env.agent.SessionOpenWorkspace(env.ctx, protocol.SessionOpenWorkspaceInput{
		Cwd: &cwd2,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace 2: %v", apiErr)
	}
	var midWrites atomic.Int64
	w2 := newSessionStreamWriter(env.agent, sess2.Session.Id, "run-coalesce-2", 0)
	w2.onBatchWritten = func() { midWrites.Add(1) }
	w2.onTextDelta("first ")
	w2.onTextDelta("second")

	if got := midWrites.Load(); got != 0 {
		t.Fatalf("expected 0 SQLite writes during in-flight streaming deltas, got %d", got)
	}
	page2, apiErr := env.agent.SessionEventList(env.ctx, protocol.SessionEventListInput{Id: sess2.Session.Id})
	if apiErr != nil {
		t.Fatalf("SessionEventList 2: %v", apiErr)
	}
	foundLive := false
	for _, ev := range page2.Events {
		if ev.Type == protocol.SessionEventTypeAssistantMessage && ev.Text == "first second" {
			foundLive = true
		}
	}
	if !foundLive {
		t.Fatalf("expected LiveState overlay to expose 'first second' immediately, got %+v", page2.Events)
	}
	w2.onTurnFinished(protocol.OutcomeCompleted, "done")
	if got := midWrites.Load(); got != 1 {
		t.Fatalf("expected exactly 1 durable SQLite write on turn finish, got %d", got)
	}
}

func TestSessionTitleDerivationAndBootReconciliation(t *testing.T) {
	env := newTestEnv(t)
	cwd := t.TempDir()

	// 1. Default-named session derives title from first prompt, then upgrades when runtime provides one.
	ws1, apiErr := env.agent.SessionOpenWorkspace(env.ctx, protocol.SessionOpenWorkspaceInput{
		Runtime: "antigravity",
		Cwd:     &cwd,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace ws1: %v", apiErr)
	}
	if apiErr := env.agent.SessionSend(env.ctx, protocol.SessionSendInput{
		Id:   ws1.Id,
		Text: "\n  修复标题不更新的问题  \n详细说明第二行",
	}); apiErr != nil {
		t.Fatalf("SessionSend ws1: %v", apiErr)
	}
	got1, apiErr := env.agent.SessionGet(env.ctx, ws1.Id)
	if apiErr != nil {
		t.Fatalf("SessionGet ws1: %v", apiErr)
	}
	if got1.Name != "修复标题不更新的问题" {
		t.Fatalf("expected first-line prompt title, got %q", got1.Name)
	}

	env.agent.updateSessionTitleFromRuntime(env.ctx, ws1.Id, "Fix Session Title Sync")
	got1, _ = env.agent.SessionGet(env.ctx, ws1.Id)
	if got1.Name != "Fix Session Title Sync" {
		t.Fatalf("expected runtime title override, got %q", got1.Name)
	}
	cfg1, err := env.store.SQL.Session.Config(env.ctx, ws1.Id)
	if err != nil || cfg1 == nil || cfg1.Title == nil || *cfg1.Title != "Fix Session Title Sync" {
		t.Fatalf("expected persisted config title, got %+v (err=%v)", cfg1, err)
	}

	// 2. Explicit title must not be overwritten by first prompt fallback.
	customTitle := "Manual Title"
	ws2, apiErr := env.agent.SessionOpenWorkspace(env.ctx, protocol.SessionOpenWorkspaceInput{
		Runtime: "antigravity",
		Cwd:     &cwd,
		Title:   &customTitle,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace ws2: %v", apiErr)
	}
	if apiErr := env.agent.SessionSend(env.ctx, protocol.SessionSendInput{
		Id:   ws2.Id,
		Text: "should not overwrite manual title",
	}); apiErr != nil {
		t.Fatalf("SessionSend ws2: %v", apiErr)
	}
	got2, _ := env.agent.SessionGet(env.ctx, ws2.Id)
	if got2.Name != customTitle {
		t.Fatalf("expected manual title %q preserved, got %q", customTitle, got2.Name)
	}

	// 3. Boot reconciliation settles orphaned Working sessions and backfills legacy default-named sessions.
	ws3, apiErr := env.agent.SessionOpenWorkspace(env.ctx, protocol.SessionOpenWorkspaceInput{
		Runtime: "antigravity",
		Cwd:     &cwd,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace ws3: %v", apiErr)
	}
	legacySess, _ := env.store.SQL.Session.Get(env.ctx, ws3.Id)
	legacySess.Phase = protocol.NewPhaseWorking(env.store.NowMS(), protocol.SessionActionThinking, "working")
	legacySess.Name = "antigravity"
	if err := env.store.SQL.Session.Put(env.ctx, legacySess, false); err != nil {
		t.Fatalf("Put legacy session: %v", err)
	}
	if err := env.store.SQL.Session.UpsertEventsBatch(env.ctx, []storesql.SessionEventBatch{{
		SessionID: ws3.Id,
		Events:    []protocol.SessionEvent{protocol.NewSessionEvent(1, 1, env.store.NowMS(), protocol.SessionEventTypeUserMessage, "历史会话首条提问")},
	}}); err != nil {
		t.Fatalf("UpsertEventsBatch ws3: %v", err)
	}

	reopened := OpenAgent(env.ctx, env.store, env.setting, env.agent.fakeRuntime)
	got3, apiErr := reopened.SessionGet(env.ctx, ws3.Id)
	if apiErr != nil {
		t.Fatalf("SessionGet ws3 after boot: %v", apiErr)
	}
	if got3.Phase.Tag != protocol.PhaseKindResting {
		t.Fatalf("expected orphaned Working session settled to Resting on boot, got %s", got3.Phase.Tag)
	}
	if got3.Name != "历史会话首条提问" {
		t.Fatalf("expected legacy default-named session backfilled on boot, got %q", got3.Name)
	}
}

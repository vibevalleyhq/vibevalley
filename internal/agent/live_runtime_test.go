package agent

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/media/storage"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func memAttachmentReader(clk kitcore.Clock) func(context.Context, string) ([]byte, bool, error) {
	b := storage.NewMemoryBackend(clk)
	return func(ctx context.Context, id string) ([]byte, bool, error) {
		data, _, ok, err := b.Get(ctx, storage.AttachmentKey(id))
		return data, ok, err
	}
}

type testFakeRuntime struct {
	mu       sync.Mutex
	replies  []string
	idx      int
	onPrompt func(string) string
}

func newTestFakeRuntime(replies ...string) *testFakeRuntime {
	if len(replies) == 0 {
		replies = []string{"[fake-runtime] ok"}
	}
	return &testFakeRuntime{replies: replies}
}

func (f *testFakeRuntime) NextReply() string { return f.NextReplyForPrompt("") }

func (f *testFakeRuntime) NextReplyForPrompt(prompt string) string {
	f.mu.Lock()
	fn := f.onPrompt
	f.mu.Unlock()
	if fn != nil {
		if out := fn(prompt); out != "" {
			return out
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.replies[f.idx%len(f.replies)]
	f.idx++
	return out
}

type testDirtyFeed struct {
	mask atomic.Uint32
}

func (f *testDirtyFeed) MarkDirty(m protocol.SliceMask) {
	for {
		old := f.mask.Load()
		if f.mask.CompareAndSwap(old, old|uint32(m)) {
			return
		}
	}
}

func (f *testDirtyFeed) TakeDirty() protocol.SliceMask {
	return protocol.SliceMask(f.mask.Swap(0))
}

func openTestAgentService(t *testing.T) (*Service, *store.Store, kitcore.Clock, *testDirtyFeed, string) {
	t.Helper()
	ctx := context.Background()
	home := t.TempDir()
	t.Setenv("HOME", home)
	sqlSvc, err := store.OpenStore(ctx, home)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	clk := kitcore.NewManualClock(1_735_000_000_000)
	tasks := kitcore.NewTaskGroup(ctx)
	t.Cleanup(func() { tasks.Shutdown(time.Second) })
	stateFeed := &testDirtyFeed{}
	sqlSvc.SetOnDomainDirty(func(mask protocol.SliceMask, _ []protocol.DomainStampKind) {
		stateFeed.MarkDirty(mask)
	})

	fakeRT := newTestFakeRuntime("deterministic assistant reply 1", "deterministic assistant reply 2")
	svc := Open(ctx, Deps{
		SessionRepo:    sqlSvc.Session,
		BotRepo:        sqlSvc.Bot,
		InboxRepo:      sqlSvc.Inbox,
		MemoryRepo:     sqlSvc.Memory,
		KVRepo:         sqlSvc.KV,
		StorageRepo:    sqlSvc.Storage,
		ReadAttachment: memAttachmentReader(clk),
		Clock:          clk,
		Home:           home,
		Version:        "0.9.0-test",
		Tasks:          tasks,
		MarkDirty:      stateFeed.MarkDirty,
		Runtime:        NewFakeRuntimePort(fakeRT.NextReplyForPrompt, "0.9.0-test", nil),
	})
	return svc, sqlSvc, clk, stateFeed, home
}

func TestSessionStreamWriterProjectsToolActivity(t *testing.T) {
	ctx := t.Context()
	svc, sql, _, stateFeed, _ := openTestAgentService(t)
	cwd := t.TempDir()
	ws, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Cwd: &cwd})
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	sink := newSessionStreamWriter(svc, ws.Id, "run-tools", 0).sink()
	tests := []struct {
		name, input string
		action      protocol.ToolAction
	}{
		{"Read", "", protocol.ToolActionReadFile},
		{"apply_patch", "", protocol.ToolActionEditFile},
		{"Grep", "", protocol.ToolActionSearch},
		{"exec_command", "", protocol.ToolActionRunCommand},
		{"WebFetch", "", protocol.ToolActionWeb},
		{"mcp__example", "", protocol.ToolActionMcp},
		{"collabAgentToolCall", `{"tool":"wait"}`, protocol.ToolActionWait},
		{"custom", `{"kind":"read"}`, protocol.ToolActionReadFile},
		{"unknown", "", protocol.ToolActionOther},
	}
	for _, tc := range tests {
		stateFeed.TakeDirty()
		sink.OnToolCallStart(tc.name, tc.name, []byte(tc.input))
		if !stateFeed.TakeDirty().Contains(protocol.SliceKindSessions) {
			t.Fatalf("%s: session slice not invalidated", tc.name)
		}
		s, apiErr := svc.SessionGet(ctx, ws.Id)
		if apiErr != nil {
			t.Fatal(apiErr)
		}
		phase := core.ProjectSessionView(s).Phase
		if phase.Working == nil || phase.Working.Doing.Action != tc.action.SessionAction() || phase.Working.Doing.Label != tc.name {
			t.Fatalf("%s: got phase %s %+v, want %s", tc.name, phase.Tag, phase.Working, tc.action)
		}
	}
	events, err := sql.Session.ListEventsAfter(ctx, ws.Id, "", 0, 100)
	if err != nil || len(events) != len(tests) {
		t.Fatalf("persisted %d calls, want %d, err=%v", len(events), len(tests), err)
	}
	for i, ev := range events {
		if ev.Action == nil || *ev.Action != tests[i].action {
			t.Fatalf("%s: persisted action %v, want %s", tests[i].name, ev.Action, tests[i].action)
		}
	}
}

func TestSessionStreamWriterCoalesces500DeltasUnder30Writes(t *testing.T) {
	ctx := context.Background()
	svc, sqlSvc, _, _, _ := openTestAgentService(t)

	cwd1 := t.TempDir()
	sess, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{
		Cwd: &cwd1,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}

	var batchWrites atomic.Int64
	w := newSessionStreamWriter(svc, sess.Session.Id, "run-coalesce-1", 0)
	w.onBatchWritten = func() { batchWrites.Add(1) }

	for range 100 {
		w.onThinkingDelta("th ")
	}
	for range 500 {
		w.onTextDelta("tok ")
	}
	w.onTurnFinished(protocol.OutcomeCompleted, "done")

	writes := batchWrites.Load()
	if writes > 2 || writes == 0 {
		t.Fatalf("expected 1..2 SQLite UpsertEventsBatch writes for 600 streaming deltas, got %d", writes)
	}

	events, err := sqlSvc.Session.ListEventsAfter(ctx, sess.Session.Id, "", 0, 100)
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

	cwd2 := t.TempDir()
	sess2, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Cwd: &cwd2})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace 2: %v", apiErr)
	}
	var midWrites atomic.Int64
	w2 := newSessionStreamWriter(svc, sess2.Session.Id, "run-coalesce-2", 0)
	w2.onBatchWritten = func() { midWrites.Add(1) }
	w2.onTextDelta("first ")
	w2.onTextDelta("second")

	if got := midWrites.Load(); got != 0 {
		t.Fatalf("expected 0 SQLite writes during in-flight streaming deltas, got %d", got)
	}
	page2, apiErr := svc.SessionEventList(ctx, protocol.SessionEventListInput{Id: sess2.Session.Id})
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
	ctx := context.Background()
	svc, sqlSvc, clk, stateFeed, home := openTestAgentService(t)
	cwd := t.TempDir()

	ws1, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{
		Runtime: "antigravity",
		Cwd:     &cwd,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace ws1: %v", apiErr)
	}
	if apiErr := svc.SessionSend(ctx, protocol.SessionSendInput{
		Id:   ws1.Id,
		Text: "\n  修复标题不更新的问题  \n详细说明第二行",
	}); apiErr != nil {
		t.Fatalf("SessionSend ws1: %v", apiErr)
	}
	got1, apiErr := svc.SessionGet(ctx, ws1.Id)
	if apiErr != nil {
		t.Fatalf("SessionGet ws1: %v", apiErr)
	}
	if got1.Name != "修复标题不更新的问题" {
		t.Fatalf("expected first-line prompt title, got %q", got1.Name)
	}

	svc.updateSessionTitleFromRuntime(ctx, ws1.Id, "Fix Session Title Sync")
	got1, _ = svc.SessionGet(ctx, ws1.Id)
	if got1.Name != "Fix Session Title Sync" {
		t.Fatalf("expected runtime title override, got %q", got1.Name)
	}
	cfg1, err := sqlSvc.Session.Config(ctx, ws1.Id)
	if err != nil || cfg1 == nil || cfg1.Title == nil || *cfg1.Title != "Fix Session Title Sync" {
		t.Fatalf("expected persisted config title, got %+v (err=%v)", cfg1, err)
	}

	customTitle := "Manual Title"
	ws2, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{
		Runtime: "antigravity",
		Cwd:     &cwd,
		Title:   &customTitle,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace ws2: %v", apiErr)
	}
	if apiErr := svc.SessionSend(ctx, protocol.SessionSendInput{
		Id:   ws2.Id,
		Text: "should not overwrite manual title",
	}); apiErr != nil {
		t.Fatalf("SessionSend ws2: %v", apiErr)
	}
	got2, _ := svc.SessionGet(ctx, ws2.Id)
	if got2.Name != customTitle {
		t.Fatalf("expected manual title %q preserved, got %q", customTitle, got2.Name)
	}

	ws3, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{
		Runtime: "antigravity",
		Cwd:     &cwd,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace ws3: %v", apiErr)
	}
	now := clk.Now().UnixMilli()
	legacySess, _ := sqlSvc.Session.Get(ctx, ws3.Id)
	legacySess.Phase = protocol.NewPhaseWorking(now, protocol.SessionActionThinking, "working")
	legacySess.Name = "antigravity"
	if err := sqlSvc.Session.Put(ctx, legacySess, false); err != nil {
		t.Fatalf("Put legacy session: %v", err)
	}
	if err := sqlSvc.Session.UpsertEventsBatch(ctx, []store.SessionEventBatch{{
		SessionID: ws3.Id,
		Events:    []protocol.SessionEvent{protocol.NewSessionEvent(1, 1, now, protocol.SessionEventTypeUserMessage, "历史会话首条提问")},
	}}); err != nil {
		t.Fatalf("UpsertEventsBatch ws3: %v", err)
	}

	reopened := Open(ctx, Deps{
		SessionRepo:    sqlSvc.Session,
		MemoryRepo:     sqlSvc.Memory,
		KVRepo:         sqlSvc.KV,
		StorageRepo:    sqlSvc.Storage,
		ReadAttachment: memAttachmentReader(clk),
		Clock:          clk,
		Home:           home,
		Version:        "0.9.0-test",
		MarkDirty:      stateFeed.MarkDirty,
		Runtime:        svc.runtime,
	})
	got3, apiErr := reopened.SessionGet(ctx, ws3.Id)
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

func TestSessionStreamWriterPreservesSinceAndRichToolLabel(t *testing.T) {
	ctx := context.Background()
	clk := kitcore.NewManualClock(1700000000000)
	home := t.TempDir()
	sqlSvc, err := store.OpenStore(ctx, home)
	if err != nil {
		t.Fatalf("store.OpenStore: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	stateFeed := &testDirtyFeed{}
	sqlSvc.SetOnDomainDirty(func(mask protocol.SliceMask, _ []protocol.DomainStampKind) {
		stateFeed.MarkDirty(mask)
	})
	svc := Open(ctx, Deps{
		SessionRepo:    sqlSvc.Session,
		BotRepo:        sqlSvc.Bot,
		InboxRepo:      sqlSvc.Inbox,
		MemoryRepo:     sqlSvc.Memory,
		KVRepo:         sqlSvc.KV,
		StorageRepo:    sqlSvc.Storage,
		ReadAttachment: memAttachmentReader(clk),
		Clock:          clk,
		Home:           home,
		Version:        "0.9.0-test",
		MarkDirty:      stateFeed.MarkDirty,
	})

	ws, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Runtime: "codex"})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}
	w := newSessionStreamWriter(svc, ws.Id, "run-1", 1)
	startMS := clk.Now().UnixMilli()
	w.setWorkingAction(protocol.SessionActionThinking, "thinking")

	clk.Advance(5 * time.Second)
	w.onToolCallStart("call-1", "Bash", json.RawMessage(`{"command":"go test ./internal/server"}`))

	sess, err := sqlSvc.Session.Get(ctx, ws.Id)
	if err != nil || sess == nil || sess.Phase.Working == nil {
		t.Fatalf("expected working session phase, got %+v err=%v", sess, err)
	}
	if sess.Phase.Working.Since != startMS {
		t.Fatalf("expected Working.Since preserved at %d across tool calls, got %d", startMS, sess.Phase.Working.Since)
	}
	if !strings.Contains(sess.Phase.Working.Doing.Label, "go test ./internal/server") {
		t.Fatalf("expected rich tool label containing command, got %q", sess.Phase.Working.Doing.Label)
	}
}

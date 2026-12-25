package agent

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type busyRuntime struct{ RuntimePort }

func (busyRuntime) IsFake() bool              { return false }
func (busyRuntime) HasActiveTurn(string) bool { return true }

func TestSessionSendPersistsKeyBeforeRetry(t *testing.T) {
	ctx := context.Background()
	svc, db, _, _, _ := openTestAgentService(t)
	open := func() string {
		t.Helper()
		cwd := t.TempDir()
		ws, err := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Cwd: &cwd})
		if err != nil {
			t.Fatal(err)
		}
		return ws.Id
	}
	id, other := open(), open()
	var replies atomic.Int64
	svc.mu.Lock()
	svc.runtime = NewFakeRuntimePort(func(string) string { replies.Add(1); return "done" }, "0.9.0-test", nil)
	svc.mu.Unlock()
	key := "send-once"
	req := protocol.SessionSendInput{Id: id, Text: "hello", SendKey: &key}
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 16 {
		wg.Go(func() {
			<-start
			if err := svc.SessionSend(ctx, req); err != nil {
				t.Errorf("concurrent retry: %v", err)
			}
		})
	}
	close(start)
	wg.Wait()
	assertRuns := func(id string, want int64) {
		t.Helper()
		s, err := db.Session.Get(ctx, id)
		if err != nil || s == nil || s.Runs != want {
			t.Fatalf("runs for %s: %+v, err %v", id, s, err)
		}
		events, err := db.Session.ListEventsTail(ctx, id, "", 100)
		if err != nil || int64(len(events)) != want*3 {
			t.Fatalf("events: %v, err %v", events, err)
		}
		if events[0].SendKey == nil || *events[0].SendKey != key || events[0].Text != "hello" {
			t.Fatalf("original message changed: %+v", events[0])
		}
	}
	assertRuns(id, 1)
	if n := replies.Load(); n != 1 {
		t.Fatalf("runtime replied %d times", n)
	}
	// A new service has no in-memory knowledge of the previous call. A replay
	// must succeed before applying the refusal for a different live turn.
	restarted := &Service{sessionRepo: db.Session, runtime: busyRuntime{}}
	again := req
	again.Text = "changed text"
	if err := restarted.SessionSend(ctx, again); err != nil {
		t.Fatalf("replay: %v", err)
	}
	again.SendKey = new("other")
	if err := restarted.SessionSend(ctx, again); err == nil || err.BizCode != protocol.BizCodeSessionRefused {
		t.Fatalf("new turn: %v", err)
	}
	assertRuns(id, 1)
	req.Id = other
	if err := svc.SessionSend(ctx, req); err != nil {
		t.Fatal(err)
	}
	assertRuns(other, 1)
	for _, k := range []*string{new("second"), nil, new(" "), nil} {
		req.SendKey = k
		if err := svc.SessionSend(ctx, req); err != nil {
			t.Fatal(err)
		}
	}
	assertRuns(other, 5)
	if err := svc.SessionSend(ctx, protocol.SessionSendInput{Id: other, Text: "retry", SendKey: &key}); err != nil {
		t.Fatal(err)
	}
	assertRuns(other, 5)
}

func TestSessionOpenWorkspaceAlwaysMintsInternalSessionID(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _, _ := openTestAgentService(t)
	cwd := t.TempDir()
	extID := "01a26dd8-2fea-7e52-844d-65a479403ab1"
	ws, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{
		SessionId: &extID,
		Runtime:   "codex",
		Cwd:       &cwd,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}
	if !strings.HasPrefix(ws.Id, "sess_") || ws.Id == extID {
		t.Fatalf("expected internal sess_... ID rather than external ID %q, got %q", extID, ws.Id)
	}
	resumed, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{
		SessionId: &ws.Id,
		Runtime:   "codex",
		Cwd:       &cwd,
	})
	if apiErr != nil || resumed.Id != ws.Id {
		t.Fatalf("expected existing internal session %q to reopen cleanly, got id=%q err=%v", ws.Id, resumed.Id, apiErr)
	}
}

func TestSessionArchiveSetAndAutoUnarchiveOnSend(t *testing.T) {
	ctx := context.Background()
	svc, db, _, stateFeed, _ := openTestAgentService(t)
	cwd := t.TempDir()
	ws, apiErr := svc.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{Cwd: &cwd})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace: %v", apiErr)
	}
	if apiErr := svc.SessionSend(ctx, protocol.SessionSendInput{Id: ws.Id, Text: "initial hello"}); apiErr != nil {
		t.Fatalf("initial SessionSend: %v", apiErr)
	}

	// Archive: sets Archived timestamp, preserves history, keeps session non-departed, dirties Sessions slice.
	stateFeed.TakeDirty()
	if apiErr := svc.SessionArchiveSet(ctx, protocol.OnSet{Id: ws.Id, On: true}); apiErr != nil {
		t.Fatalf("SessionArchiveSet(true): %v", apiErr)
	}
	if !stateFeed.TakeDirty().Contains(protocol.SliceKindSessions) {
		t.Fatalf("expected SessionArchiveSet(true) to invalidate Sessions slice")
	}
	archived, apiErr := svc.SessionGet(ctx, ws.Id)
	if apiErr != nil {
		t.Fatalf("SessionGet after archive: %v", apiErr)
	}
	if archived.Archived == nil || *archived.Archived <= 0 {
		t.Fatalf("expected non-zero Archived timestamp, got %+v", archived.Archived)
	}
	view := core.ProjectSessionView(archived)
	if view.Archived == nil || *view.Archived != *archived.Archived {
		t.Fatalf("expected SessionView.Archived projected, got %+v", view.Archived)
	}
	events, err := db.Session.ListEventsTail(ctx, ws.Id, "", 50)
	if err != nil || len(events) == 0 {
		t.Fatalf("expected archived session history preserved, got len=%d err=%v", len(events), err)
	}

	// Unarchive explicitly: clears Archived timestamp.
	stateFeed.TakeDirty()
	if apiErr := svc.SessionArchiveSet(ctx, protocol.OnSet{Id: ws.Id, On: false}); apiErr != nil {
		t.Fatalf("SessionArchiveSet(false): %v", apiErr)
	}
	if !stateFeed.TakeDirty().Contains(protocol.SliceKindSessions) {
		t.Fatalf("expected SessionArchiveSet(false) to invalidate Sessions slice")
	}
	unarchived, apiErr := svc.SessionGet(ctx, ws.Id)
	if apiErr != nil || unarchived.Archived != nil {
		t.Fatalf("expected Archived cleared after unarchive, got %+v err=%v", unarchived.Archived, apiErr)
	}

	// Re-archive, then send a message: SessionSend must auto-unarchive.
	if apiErr := svc.SessionArchiveSet(ctx, protocol.OnSet{Id: ws.Id, On: true}); apiErr != nil {
		t.Fatalf("re-archive: %v", apiErr)
	}
	if apiErr := svc.SessionSend(ctx, protocol.SessionSendInput{Id: ws.Id, Text: "wake up"}); apiErr != nil {
		t.Fatalf("SessionSend on archived session: %v", apiErr)
	}
	reopened, apiErr := svc.SessionGet(ctx, ws.Id)
	if apiErr != nil || reopened.Archived != nil {
		t.Fatalf("expected SessionSend to auto-unarchive session, got archived=%+v err=%v", reopened.Archived, apiErr)
	}

	// Unknown session returns BizCodeSessionNotFound.
	if apiErr := svc.SessionArchiveSet(ctx, protocol.OnSet{Id: "sess_missing", On: true}); apiErr == nil || apiErr.BizCode != protocol.BizCodeSessionNotFound {
		t.Fatalf("expected BizCodeSessionNotFound for missing session, got %+v", apiErr)
	}
}

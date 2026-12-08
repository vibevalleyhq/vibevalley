package domains

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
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
	if writes >= 30 {
		t.Fatalf("expected <30 SQLite UpsertEventsBatch writes for 600 streaming deltas, got %d", writes)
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

	// Verify periodic 150ms timer flushes mid-turn without waiting for onTurnFinished.
	cwd2 := t.TempDir()
	sess2, apiErr := env.agent.SessionOpenWorkspace(env.ctx, protocol.SessionOpenWorkspaceInput{
		Cwd: &cwd2,
	})
	if apiErr != nil {
		t.Fatalf("SessionOpenWorkspace 2: %v", apiErr)
	}
	w2 := newSessionStreamWriter(env.agent, sess2.Session.Id, "run-coalesce-2", 0)
	w2.onTextDelta("first ")
	w2.onTextDelta("second")
	time.Sleep(streamFlushInterval + 80*time.Millisecond)

	ev2, err := env.store.SQL.Session.ListEventsAfter(env.ctx, sess2.Session.Id, "", 0, 20)
	if err != nil {
		t.Fatalf("ListEventsAfter 2: %v", err)
	}
	foundCoalesced := false
	for _, ev := range ev2 {
		if ev.Type == protocol.SessionEventTypeAssistantMessage && ev.Text == "first second" {
			foundCoalesced = true
		}
	}
	if !foundCoalesced {
		t.Fatalf("expected periodic flush to persist coalesced text 'first second', got %+v", ev2)
	}
	w2.onTurnFinished(protocol.OutcomeCompleted, "done")
}

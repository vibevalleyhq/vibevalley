package orchestrator

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/kit/agent/ai"
	"vibevalley.dev/vibevalley/kit/agent/durable"
)

func TestSourceNowOnlyForUser(t *testing.T) {
	if !SourceUser.Now() {
		t.Fatalf("SourceUser.Now() = false, want true")
	}
	for _, s := range []Source{SourceChat, SourceIssue, SourceCron, SourcePatrol, SourceCall} {
		if s.Now() {
			t.Fatalf("%s.Now() = true, want false", s)
		}
	}
}

func TestToldBeforeStartsAtLastCompaction(t *testing.T) {
	entries := []EvalEntry{
		{Kind: EvalTurnStarted, Input: "old"},
		{Kind: EvalMessage, Message: ai.AssistantMessage("old reply")},
		{Kind: EvalCompacted, Summary: "summary-1"},
		{Kind: EvalTurnStarted, Input: "recent"},
		{Kind: EvalMessage, Message: ai.AssistantMessage("recent reply")},
	}
	msgs := ToldBefore(entries)
	if len(msgs) != 3 {
		t.Fatalf("len = %d, want 3", len(msgs))
	}
	if msgs[0].ContentText() != "summary-1" || msgs[1].ContentText() != "recent" || msgs[2].ContentText() != "recent reply" {
		t.Fatalf("unexpected messages: %+v", msgs)
	}
}

func TestMessageOfTurnStopsAtNextTurnStarted(t *testing.T) {
	entries := []EvalEntry{
		{Kind: EvalMessage, Message: ai.AssistantMessage("step 1")},
		{Kind: EvalCompacted, Summary: "ignored"},
		{Kind: EvalMessage, Message: ai.AssistantMessage("step 2")},
		{Kind: EvalTurnStarted, Input: "next turn"},
		{Kind: EvalMessage, Message: ai.AssistantMessage("should not appear")},
	}
	var did []ai.Message
	for _, e := range entries {
		m, has, cont := MessageOfTurn(e)
		if !cont {
			break
		}
		if has {
			did = append(did, m)
		}
	}
	if len(did) != 2 || did[0].ContentText() != "step 1" || did[1].ContentText() != "step 2" {
		t.Fatalf("unexpected turn messages: %+v", did)
	}
}

func TestReplyChannelCollectsChunksUntilClosed(t *testing.T) {
	tx, rx := ReplyChannel(8)
	ctx := context.Background()
	if err := tx.Send(ctx, "hello"); err != nil {
		t.Fatalf("send 1: %v", err)
	}
	if err := tx.Send(ctx, "world"); err != nil {
		t.Fatalf("send 2: %v", err)
	}
	tx.Close()
	got := rx.Whole(time.Second)
	if got != "hello\nworld" {
		t.Fatalf("Whole = %q, want %q", got, "hello\nworld")
	}
}

func TestSituationDelta(t *testing.T) {
	s := "Agents\n- alice: idle\n- bob: idle\nChannels\n- #general"
	if got := SituationDelta(s, s, "Changes:"); got != "" {
		t.Fatalf("unchanged delta = %q, want empty", got)
	}

	before := "Agents\n- alice: idle\n- bob: idle\nChannels\n- #general\n- #dev\nRepos\n- app"
	now := "Agents\n- alice: working\n- bob: idle\nChannels\n- #general\n- #dev\nRepos\n- app"
	diff := SituationDelta(before, now, "Changes:")
	if !strings.HasPrefix(diff, "Changes:\nAgents\n") || !strings.Contains(diff, "+ - alice: working") || !strings.Contains(diff, "− - alice: idle") || strings.Contains(diff, "bob: idle") {
		t.Fatalf("unexpected compact diff: %q", diff)
	}

	if got := SituationDelta("A\n- 1\n- 2", "B\n- 3\n- 4", "Changes:"); got != "B\n- 3\n- 4" {
		t.Fatalf("large change fallback = %q", got)
	}

	composed := ComposeTurnInput("Now: 12:00", "", "News: build green", []string{"User: hi"})
	if composed != "Now: 12:00\n\nNews: build green\n\nUser: hi" {
		t.Fatalf("composed = %q", composed)
	}
}

func TestInboxProjection(t *testing.T) {
	proj := NewInboxProjection()
	d1 := &durable.Document{
		ScopeKind: "conversation",
		ScopeID:   "conv-1",
		DocKind:   InboxDocKind,
		Rev:       1,
		State: json.RawMessage(`{
			"items": [
				{ "kind": "permission_park", "taskId": "t0", "createdAtMs": 10 },
				{ "kind": "budget_reached", "taskId": "t1", "conversationId": "conv-1", "createdAtMs": 20, "title": "Budget", "message": "Hit cap" },
				{ "kind": "mention", "taskId": "t2", "createdAtMs": 30, "title": "Ping", "message": "Check this" }
			]
		}`),
	}
	if !proj.ApplyDoc(d1, false) {
		t.Fatalf("first ApplyDoc = false, want true")
	}
	if proj.ApplyDoc(d1, false) {
		t.Fatalf("duplicate rev ApplyDoc = true, want false")
	}
	alerts := proj.Alerts()
	if len(alerts) != 2 {
		t.Fatalf("len(alerts) = %d, want 2", len(alerts))
	}
	if alerts[0].Kind != InboxAlertBudgetReached || alerts[0].ID != "durable:budget_reached:t1:20:1" || alerts[0].SessionID == nil || *alerts[0].SessionID != "conv-1" {
		t.Fatalf("unexpected alert[0]: %+v", alerts[0])
	}
	if alerts[1].Kind != InboxAlertMention || alerts[1].SessionID != nil {
		t.Fatalf("unexpected alert[1]: %+v", alerts[1])
	}
	if !proj.ApplyDoc(d1, true) {
		t.Fatalf("retire ApplyDoc = false, want true")
	}
	if len(proj.Alerts()) != 0 {
		t.Fatalf("expected empty alerts after retire")
	}
	if proj.ApplyDoc(d1, true) {
		t.Fatalf("second retire ApplyDoc = true, want false")
	}
}

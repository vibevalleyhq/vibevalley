package session

import (
	"context"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

func TestRegressionReadBackBindsResultsToObservedChildTurnAndPreservesGaps(t *testing.T) {
	disc := int64(15)
	summary := protocol.SessionSubagents{
		Run:            "r1",
		RootThreadId:   "root",
		DisconnectedAt: &disc,
		Threads:        []protocol.SubagentThread{},
		Waits:          []protocol.SubagentWait{},
	}

	turnA := "turn-a"
	ensureSubagentThread(&summary, "observed", 10).TurnId = &turnA

	running := protocol.SubagentStatusRunning
	ensureSubagentThread(&summary, "unavailable", 11).Status = &running

	ensureSubagentThread(&summary, "no-turn", 12)

	finished := "finished"
	errored := protocol.SubagentStatusErrored
	done := ensureSubagentThread(&summary, "done", 13)
	done.TurnId = &finished
	done.Status = &errored

	changed := ReadBackSubagents(
		context.Background(),
		&summary,
		func(_ context.Context, id string, turn *string) (oarcore.SubagentSnapshot, error) {
			if id == "unavailable" {
				return oarcore.SubagentSnapshot{}, oarcore.ProtocolError("thread unavailable")
			}
			var expected *string
			switch id {
			case "observed":
				s := "turn-a"
				expected = &s
			case "done":
				s := "finished"
				expected = &s
			}
			if (turn == nil) != (expected == nil) || (turn != nil && *turn != *expected) {
				t.Fatalf("unexpected turn for %s: got %v want %v", id, turn, expected)
			}
			parent := "root"
			name := "/root/" + id
			status := oarcore.SubagentCompleted
			if id == "done" {
				status = oarcore.SubagentRunning
			}
			msg := "last public reply"
			return oarcore.SubagentSnapshot{
				ParentThreadID: &parent,
				AgentName:      &name,
				Status:         &status,
				Message:        &msg,
			}, nil
		},
		func() int64 { return 25 },
	)

	if !changed {
		t.Fatal("expected ReadBackSubagents to report changes")
	}
	if summary.DisconnectedAt == nil || *summary.DisconnectedAt != 15 {
		t.Fatalf("disconnected_at changed: %v", summary.DisconnectedAt)
	}
	if summary.Threads[0].Status == nil || *summary.Threads[0].Status != protocol.SubagentStatusCompleted {
		t.Fatalf("observed status: %v", summary.Threads[0].Status)
	}
	if summary.Threads[0].LastActivity == nil || *summary.Threads[0].LastActivity != "last public reply" {
		t.Fatalf("observed lastActivity: %v", summary.Threads[0].LastActivity)
	}
	if summary.Threads[1].UpdatedAt != 11 || summary.Threads[1].Status == nil || *summary.Threads[1].Status != protocol.SubagentStatusRunning {
		t.Fatalf("unavailable thread should preserve gap: %+v", summary.Threads[1])
	}
	if summary.Threads[2].AgentName == nil || *summary.Threads[2].AgentName != "/root/no-turn" {
		t.Fatalf("no-turn agentName: %v", summary.Threads[2].AgentName)
	}
	if summary.Threads[2].Status != nil || summary.Threads[2].LastActivity != nil {
		t.Fatalf("no-turn should not infer status without observed turn: %+v", summary.Threads[2])
	}
	if summary.Threads[3].Status == nil || *summary.Threads[3].Status != protocol.SubagentStatusErrored {
		t.Fatalf("done thread must keep final errored status: %+v", summary.Threads[3])
	}
}

func TestObserveSubagentLifecycle(t *testing.T) {
	sess := protocol.Session{Id: "s1"}
	name := "worker-a"
	task := "port module"
	evSpawn := &oarcore.Event{
		AtMs: 100,
		Kind: oarcore.EventKind{
			Type:           oarcore.EventSubagentSpawned,
			ParentThreadID: "root",
			ThreadID:       "child-1",
			AgentName:      &name,
			Task:           &task,
		},
	}
	if !SubagentEventRelevant(evSpawn) {
		t.Fatal("spawn event should be relevant")
	}
	sub := ObserveSubagent(&sess, "run-1", "root", evSpawn)
	if sub == nil || len(sub.Threads) != 1 || sub.Threads[0].ThreadId != "child-1" {
		t.Fatalf("unexpected subagents after spawn: %+v", sub)
	}
	sess.Subagents = sub

	evWait := &oarcore.Event{
		AtMs: 120,
		Kind: oarcore.EventKind{
			Type:     oarcore.EventSubagentWait,
			ThreadID: "root",
			CallID:   "call-1",
			Targets:  []string{"child-1"},
			Waiting:  true,
		},
	}
	sub2 := ObserveSubagent(&sess, "run-1", "root", evWait)
	if sub2 == nil || len(sub2.Waits) != 1 {
		t.Fatalf("expected wait entry, got %+v", sub2)
	}
	sess.Subagents = sub2

	evEnd := &oarcore.Event{
		AtMs: 200,
		Kind: oarcore.EventKind{
			Type:   oarcore.EventTurnFinished,
			Reason: oarcore.StopError,
		},
	}
	sub3 := ObserveSubagent(&sess, "run-1", "root", evEnd)
	if sub3 == nil || sub3.DisconnectedAt == nil || *sub3.DisconnectedAt != 200 || len(sub3.Waits) != 0 {
		t.Fatalf("expected disconnected_at=200 and cleared waits, got %+v", sub3)
	}
}

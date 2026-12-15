package store

import (
	"context"
	"errors"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/db"
)

func TestStoreOnDirtyFiresOnCommitAndSkipsRollback(t *testing.T) {
	ctx := context.Background()
	svc := openTestService(t)

	var mu sync.Mutex
	var got protocol.SliceMask
	svc.SetOnDirty(func(mask protocol.SliceMask) {
		mu.Lock()
		got |= mask
		mu.Unlock()
	})
	reset := func() protocol.SliceMask {
		mu.Lock()
		v := got
		got = 0
		mu.Unlock()
		return v
	}

	// Rolled-back transaction must NOT fire OnDirty.
	_, _, err := db.RunTx(ctx, svc.Pool(), func(tx *db.Tx) (struct{}, error) {
		iss := protocol.Issue{Id: "iss-rb", Number: 1, Title: "rollback test", Status: protocol.IssueStatusTodo, Priority: protocol.PriorityMedium, Deliver: protocol.DeliverableChange, CreatedAt: 1000}
		if err := svc.Issue.PutInTx(ctx, tx, &iss); err != nil {
			return struct{}{}, err
		}
		return struct{}{}, errors.New("abort")
	})
	if err == nil {
		t.Fatal("expected rollback error")
	}
	if m := reset(); m != 0 {
		t.Fatalf("expected 0 dirty mask on rollback, got %v", m)
	}

	// Committed Issue.Put fires SliceMaskBoard.
	iss := protocol.Issue{Id: "iss-ok", Number: 2, Title: "commit test", Status: protocol.IssueStatusTodo, Priority: protocol.PriorityMedium, Deliver: protocol.DeliverableChange, CreatedAt: 1000}
	if err := svc.Issue.Put(ctx, &iss); err != nil {
		t.Fatalf("Issue.Put: %v", err)
	}
	if m := reset(); m&protocol.SliceMaskBoard == 0 {
		t.Fatalf("expected SliceMaskBoard after Issue.Put, got %v", m)
	}

	// Committed Session.Put fires SliceMaskSessions.
	sess := protocol.Session{
		Id:         "sess-dirty-1",
		Controller: protocol.SessionControllerUser,
		Name:       "s",
		Runtime:    "vivian",
		Policy:     protocol.ExecutionPolicySandboxDir(),
		HiredAt:    1000,
		Phase:      protocol.NewPhaseResting(),
	}
	if err := svc.Session.Put(ctx, &sess, false); err != nil {
		t.Fatalf("Session.Put: %v", err)
	}
	if m := reset(); m&protocol.SliceMaskSessions == 0 {
		t.Fatalf("expected SliceMaskSessions after Session.Put, got %v", m)
	}
}

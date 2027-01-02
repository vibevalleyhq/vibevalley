package store

import (
	"context"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestIssueStatusCountsAndDriftRepair(t *testing.T) {
	ctx := context.Background()
	svc := openTestStore(t)

	// 1. Put enforces effective status on write (delivered -> done even if caller left status=backlog).
	now := int64(1_700_000_000_000)
	merged := protocol.LandingMerged
	issDone := protocol.NewIssue("iss-done", 1, "Delivered issue", now)
	issDone.Status = protocol.IssueStatusBacklog
	issDone.ClosedAt = &now
	issDone.Delivered = &merged
	seedTestIssue(t, svc, &issDone)
	if err := svc.Issue.Put(ctx, &issDone); err != nil {
		t.Fatalf("Put delivered issue: %v", err)
	}
	gotDone, err := svc.Issue.Get(ctx, issDone.Id)
	if err != nil || gotDone == nil {
		t.Fatalf("Get delivered issue: %v", err)
	}
	if gotDone.Status != protocol.IssueStatusDone {
		t.Fatalf("expected write boundary to normalize delivered issue to done, got %q", gotDone.Status)
	}

	// 2. Simulate legacy drifted rows directly in SQLite and verify RepairDriftedStatus + CountByEffectiveStatus.
	issOpen := protocol.NewIssue("iss-open", 2, "Open issue", now+1)
	issOpen.Status = protocol.IssueStatusTodo
	seedTestIssue(t, svc, &issOpen)
	if err := svc.Issue.Put(ctx, &issOpen); err != nil {
		t.Fatalf("Put open issue: %v", err)
	}
	issDrifted := protocol.NewIssue("iss-drifted", 3, "Legacy drifted", now+2)
	issDrifted.Status = protocol.IssueStatusBacklog
	seedTestIssue(t, svc, &issDrifted)
	if err := svc.Issue.Put(ctx, &issDrifted); err != nil {
		t.Fatalf("Put drifted seed: %v", err)
	}
	if _, err := ExportDatabasePool(svc.Database).Writer().ExecContext(
		ctx,
		`UPDATE issue SET status = 'in_progress', closed_at = ?, delivered = 'merged' WHERE id = ?`,
		now+3, issDrifted.Id,
	); err != nil {
		t.Fatalf("inject drifted row: %v", err)
	}

	byStatus, total, err := svc.Issue.CountByEffectiveStatus(ctx)
	if err != nil {
		t.Fatalf("CountByEffectiveStatus: %v", err)
	}
	if total != 3 || byStatus[protocol.IssueStatusDone] != 2 || byStatus[protocol.IssueStatusTodo] != 1 {
		t.Fatalf("unexpected counts before repair: total=%d byStatus=%+v", total, byStatus)
	}

	repaired, err := svc.Issue.RepairDriftedStatus(ctx)
	if err != nil {
		t.Fatalf("RepairDriftedStatus: %v", err)
	}
	if repaired != 1 {
		t.Fatalf("expected 1 drifted row repaired, got %d", repaired)
	}
	gotRepaired, err := svc.Issue.Get(ctx, issDrifted.Id)
	if err != nil || gotRepaired == nil {
		t.Fatalf("Get repaired issue: %v", err)
	}
	if gotRepaired.Status != protocol.IssueStatusDone {
		t.Fatalf("expected repaired status=done, got %q", gotRepaired.Status)
	}
}

package cron

import (
	"context"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

func TestCronServiceLifecycleIsolated(t *testing.T) {
	ctx := context.Background()
	sqlSvc, err := store.OpenService(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	var synced protocol.SliceMask
	svc := New(Deps{
		Repo:  sqlSvc.Cron,
		Clock: kitcore.NewManualClock(1_735_000_000_000),
		SyncSlices: func(_ context.Context, mask protocol.SliceMask) {
			synced |= mask
		},
	})

	// Reject invalid input before touching persistence.
	if _, apiErr := svc.Create(ctx, protocol.CronRequest{Name: "  ", Text: "run"}); apiErr == nil {
		t.Fatalf("expected error for blank cron name")
	}

	// Create valid cron schedule.
	created, apiErr := svc.Create(ctx, protocol.CronRequest{
		Name: "Daily Digest",
		Text: "Summarize board progress",
		When: protocol.CronWhen{Kind: protocol.CronWhenKindEvery, Every: &protocol.CronWhenEvery{Minutes: 60}},
	})
	if apiErr != nil {
		t.Fatalf("create cron: %v", apiErr)
	}
	if synced&protocol.SliceMaskOps == 0 {
		t.Fatalf("expected Create to sync SliceMaskOps")
	}
	if list := svc.List(ctx); len(list) != 1 || list[0].Id != created.Id {
		t.Fatalf("expected 1 cron in List, got %+v", list)
	}

	// Disable via Update.
	synced = 0
	off := false
	if apiErr := svc.Update(ctx, protocol.CronUpdateInput{Id: created.Id, Enabled: &off}); apiErr != nil {
		t.Fatalf("update cron: %v", apiErr)
	}
	if synced&protocol.SliceMaskOps == 0 {
		t.Fatalf("expected Update to sync SliceMaskOps")
	}
	if list := svc.List(ctx); len(list) != 1 || list[0].Enabled {
		t.Fatalf("expected disabled cron, got %+v", list)
	}

	// PreviewDelete & View projection helper.
	if prev, apiErr := svc.PreviewDelete(ctx, created.Id); apiErr != nil || len(prev.Does) == 0 {
		t.Fatalf("preview delete: prev=%+v err=%v", prev, apiErr)
	}
	v := View(created, 1_735_000_000_000)
	if v.Id != created.Id || v.WhenText == "" {
		t.Fatalf("unexpected CronView: %+v", v)
	}

	// Delete removes record and notifies OpsSlice.
	synced = 0
	if apiErr := svc.Delete(ctx, created.Id); apiErr != nil {
		t.Fatalf("delete cron: %v", apiErr)
	}
	if synced&protocol.SliceMaskOps == 0 {
		t.Fatalf("expected Delete to sync SliceMaskOps")
	}
	if list := svc.List(ctx); len(list) != 0 {
		t.Fatalf("expected 0 crons after delete, got %d", len(list))
	}
}

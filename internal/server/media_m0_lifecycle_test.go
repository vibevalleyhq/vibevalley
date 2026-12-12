package server

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
)

// fixedStepClock advances monotonically on each Now() call using atomic operations.
type fixedStepClock struct {
	ms   atomic.Int64
	step int64
}

func newFixedStepClock(startMS, stepMS int64) *fixedStepClock {
	c := &fixedStepClock{step: stepMS}
	c.ms.Store(startMS)
	return c
}

func (c *fixedStepClock) Now() time.Time {
	next := c.ms.Add(c.step)
	return time.UnixMilli(next - c.step).UTC()
}

func (c *fixedStepClock) NowMS() int64 {
	return c.Now().UnixMilli()
}

var _ core.Clock = (*fixedStepClock)(nil)

func bootM0MediaTestApp(t *testing.T, homeDir string, clk core.Clock) *App {
	t.Helper()
	cfg := ConfigForTest(homeDir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{
		Clock: clk,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	return app
}

// TestM0MediaImageLifecycleFromRouterEntrypoint records the exact current production behavior
// of EndpointMediaImageCreate through Router.Call, SQLite media_job, StateFeed OpsSlice,
// duplicate ID resubmissions, cancellation, and same-directory restart.
func TestM0MediaImageLifecycleFromRouterEntrypoint(t *testing.T) {
	baseReq := func(id, prompt string) protocol.MediaImageRequest {
		return protocol.MediaImageRequest{
			Id:        id,
			Prompt:    prompt,
			Format:    protocol.MediaImageFormatText,
			Width:     1024,
			Height:    1024,
			Enhance:   false,
			Watermark: false,
		}
	}

	t.Run("create_get_ops_and_enqueue_only_boundary", func(t *testing.T) {
		clk := newFixedStepClock(1765500000000, 1000)
		app := bootM0MediaTestApp(t, t.TempDir(), clk)
		t.Cleanup(func() { _ = app.Close(context.Background()) })

		created := callServerTyped[protocol.MediaImageJob](t, app, protocol.EndpointMediaImageCreate, baseReq("mjob-m0-create", "ink wash mountain server rack"))
		if created.Id != "mjob-m0-create" || created.Phase != protocol.MediaPhaseQueued || created.PhaseText != "queued" {
			t.Fatalf("unexpected created image job: %+v", created)
		}
		if created.Model != "moss-image" || created.Connection != "default" || created.Revision != 1 || !created.CanCancel {
			t.Fatalf("unexpected default job metadata: %+v", created)
		}

		got := callServerTyped[protocol.MediaJob](t, app, protocol.EndpointMediaJobGet, protocol.MediaJobRequest{Id: "mjob-m0-create"})
		if got.Image == nil || got.Image.Id != "mjob-m0-create" || got.Image.Phase != protocol.MediaPhaseQueued {
			t.Fatalf("JobGet mismatch: %+v", got)
		}

		row, err := app.SQL().Media.FindJob(context.Background(), "mjob-m0-create")
		if err != nil || row == nil {
			t.Fatalf("SQL FindJob err=%v row=%v", err, row)
		}
		if row.Kind != "image" || row.Phase != "queued" {
			t.Fatalf("persisted media_job row kind=%q phase=%q, want image/queued", row.Kind, row.Phase)
		}

		ops := app.Feed().Ops().Load().Data
		if ops.MediaSummary.ActiveCount != 1 || len(ops.MediaSummary.ActiveIds) != 1 || ops.MediaSummary.ActiveIds[0] != "mjob-m0-create" {
			t.Fatalf("unexpected OpsSlice MediaSummary after create: %+v", ops.MediaSummary)
		}
	})

	t.Run("resubmit_same_id_same_prompt_overwrites_payload_in_queued", func(t *testing.T) {
		clk := newFixedStepClock(1765500010000, 1000)
		app := bootM0MediaTestApp(t, t.TempDir(), clk)
		t.Cleanup(func() { _ = app.Close(context.Background()) })

		first := callServerTyped[protocol.MediaImageJob](t, app, protocol.EndpointMediaImageCreate, baseReq("mjob-m0-dup-same", "cyber jiangnan"))
		second := callServerTyped[protocol.MediaImageJob](t, app, protocol.EndpointMediaImageCreate, baseReq("mjob-m0-dup-same", "cyber jiangnan"))

		if second.UpdatedAt <= first.UpdatedAt {
			t.Fatalf("expected UpdatedAt to advance on upsert (%d -> %d)", first.UpdatedAt, second.UpdatedAt)
		}
		row, err := app.SQL().Media.FindJob(context.Background(), "mjob-m0-dup-same")
		if err != nil || row == nil {
			t.Fatalf("FindJob: err=%v row=%v", err, row)
		}
		// SQLite ON CONFLICT preserves column created_at from first insert while updating phase/data/updated_at.
		if row.CreatedAt != first.CreatedAt || row.UpdatedAt != second.UpdatedAt || row.Phase != "queued" {
			t.Fatalf("unexpected row timestamps/phase after same-ID resubmit: %+v", row)
		}
		list := callServerTyped[[]protocol.MediaJob](t, app, protocol.EndpointMediaJobList, nil)
		if len(list) != 1 {
			t.Fatalf("expected 1 persisted job row for duplicate ID, got %d", len(list))
		}
	})

	t.Run("resubmit_same_id_different_prompt_replaces_persisted_prompt", func(t *testing.T) {
		clk := newFixedStepClock(1765500020000, 1000)
		app := bootM0MediaTestApp(t, t.TempDir(), clk)
		t.Cleanup(func() { _ = app.Close(context.Background()) })

		_ = callServerTyped[protocol.MediaImageJob](t, app, protocol.EndpointMediaImageCreate, baseReq("mjob-m0-dup-diff", "prompt v1"))
		second := callServerTyped[protocol.MediaImageJob](t, app, protocol.EndpointMediaImageCreate, baseReq("mjob-m0-dup-diff", "prompt v2"))
		if second.Prompt != "prompt v2" {
			t.Fatalf("expected returned prompt v2, got %q", second.Prompt)
		}

		got := callServerTyped[protocol.MediaJob](t, app, protocol.EndpointMediaJobGet, protocol.MediaJobRequest{Id: "mjob-m0-dup-diff"})
		if got.Image == nil || got.Image.Prompt != "prompt v2" {
			t.Fatalf("expected persisted prompt overwritten to v2 by MediaSaveJob upsert, got %+v", got.Image)
		}
	})

	t.Run("cancel_transitions_to_canceled_and_clears_ops_active_count", func(t *testing.T) {
		clk := newFixedStepClock(1765500030000, 1000)
		app := bootM0MediaTestApp(t, t.TempDir(), clk)
		t.Cleanup(func() { _ = app.Close(context.Background()) })

		_ = callServerTyped[protocol.MediaImageJob](t, app, protocol.EndpointMediaImageCreate, baseReq("mjob-m0-cancel", "bamboo bridge"))
		canceled := callServerTyped[protocol.MediaJob](t, app, protocol.EndpointMediaJobCancel, protocol.MediaJobRequest{Id: "mjob-m0-cancel"})
		if canceled.Image == nil || canceled.Image.Phase != protocol.MediaPhaseCanceled || canceled.Image.CanCancel {
			t.Fatalf("expected canceled phase with CanCancel=false, got %+v", canceled.Image)
		}

		ops := app.Feed().Ops().Load().Data
		if ops.MediaSummary.ActiveCount != 0 || len(ops.MediaSummary.ActiveIds) != 0 {
			t.Fatalf("expected 0 active jobs in OpsSlice after cancel, got %+v", ops.MediaSummary)
		}
	})

	t.Run("restart_same_home_preserves_queued_job_without_recovery_consumer", func(t *testing.T) {
		home := t.TempDir()
		clk1 := newFixedStepClock(1765500040000, 1000)
		app1 := bootM0MediaTestApp(t, home, clk1)

		_ = callServerTyped[protocol.MediaImageJob](t, app1, protocol.EndpointMediaImageCreate, baseReq("mjob-m0-restart-q", "lantern river"))
		_ = callServerTyped[protocol.MediaImageJob](t, app1, protocol.EndpointMediaImageCreate, baseReq("mjob-m0-restart-c", "misty pavilion"))
		_ = callServerTyped[protocol.MediaJob](t, app1, protocol.EndpointMediaJobCancel, protocol.MediaJobRequest{Id: "mjob-m0-restart-c"})

		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if err := app1.Close(closeCtx); err != nil {
			cancel()
			t.Fatalf("app1.Close: %v", err)
		}
		cancel()

		clk2 := newFixedStepClock(1765500090000, 1000)
		app2 := bootM0MediaTestApp(t, home, clk2)
		t.Cleanup(func() { _ = app2.Close(context.Background()) })

		gotQueued := callServerTyped[protocol.MediaJob](t, app2, protocol.EndpointMediaJobGet, protocol.MediaJobRequest{Id: "mjob-m0-restart-q"})
		if gotQueued.Image == nil || gotQueued.Image.Phase != protocol.MediaPhaseQueued {
			t.Fatalf("expected queued job preserved across restart (no OpenWithHost consumer wired), got %+v", gotQueued.Image)
		}
		gotCanceled := callServerTyped[protocol.MediaJob](t, app2, protocol.EndpointMediaJobGet, protocol.MediaJobRequest{Id: "mjob-m0-restart-c"})
		if gotCanceled.Image == nil || gotCanceled.Image.Phase != protocol.MediaPhaseCanceled {
			t.Fatalf("expected canceled job preserved across restart, got %+v", gotCanceled.Image)
		}

		// Trigger OpsSlice flush after boot and verify active summary matches persisted queued state.
		app2.store.SyncSlices(context.Background(), protocol.SliceMaskOps)
		ops := app2.Feed().Ops().Load().Data
		if ops.MediaSummary.ActiveCount != 1 || len(ops.MediaSummary.ActiveIds) != 1 || ops.MediaSummary.ActiveIds[0] != "mjob-m0-restart-q" {
			t.Fatalf("unexpected OpsSlice MediaSummary after restart: %+v", ops.MediaSummary)
		}
	})
}

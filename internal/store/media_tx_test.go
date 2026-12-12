package store

import (
	"context"
	"errors"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestMediaJobAtomicAdmitMutatePinsOutboxAndLibrary(t *testing.T) {
	ctx := context.Background()
	svc, err := OpenService(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("OpenService: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	const now int64 = 1_765_510_000_000

	// Reserve + ready a staged media input so AdmitJob can pin it atomically.
	inp, err := svc.Storage.ReserveMediaInput(ctx, "min-tx-1", protocol.MediaInputRequest{
		Kind: protocol.MediaInputKindImage,
		Name: "frame.png",
		Mime: "image/png",
		Size: 128,
	}, now, now+60_000, 16, 1<<20)
	if err != nil || inp == nil {
		t.Fatalf("ReserveMediaInput: inp=%+v err=%v", inp, err)
	}
	if err := svc.Storage.SetMediaInputHash(ctx, inp.Id, "deadbeef"); err != nil {
		t.Fatalf("SetMediaInputHash: %v", err)
	}
	if err := svc.Storage.MarkMediaInputReady(ctx, inp.Id, now+60_000); err != nil {
		t.Fatalf("MarkMediaInputReady: %v", err)
	}

	activePhases := []string{"queued", "generating", "downloading", "authorized", "uploading"}

	// 1. AdmitJob inserts media_job, pins min-tx-1, and enqueues outbox atomically.
	admittedRow := protocol.MediaJobRow{
		Id:        "mjob-tx-1",
		Kind:      "understanding",
		Phase:     "authorized",
		Data:      `{"ask":{"kind":"understanding"}}`,
		CreatedAt: now,
		UpdatedAt: now,
	}
	row, admitted, err := svc.Media.AdmitJob(ctx, "mjob-tx-1", activePhases, 2, func(existing *protocol.MediaJobRow) (protocol.MediaJobAdmitDecision, error) {
		if existing != nil {
			t.Fatalf("expected nil existing on first admit, got %+v", existing)
		}
		return protocol.MediaJobAdmitDecision{
			AdmitRow:    &admittedRow,
			PinInputIDs: []string{inp.Id},
			Outbox:      []protocol.MediaOutboxMessage{{Topic: "media.test.admitted", PayloadJSON: `{"id":"mjob-tx-1"}`}},
		}, nil
	})
	if err != nil || !admitted || row.Id != "mjob-tx-1" {
		t.Fatalf("AdmitJob 1: row=%+v admitted=%v err=%v", row, admitted, err)
	}
	inAfterPin, err := svc.Storage.FindMediaInputWrite(ctx, inp.Id)
	if err != nil || inAfterPin == nil || inAfterPin.CanDelete {
		t.Fatalf("expected min-tx-1 pinned (CanDelete=false), got %+v err=%v", inAfterPin, err)
	}

	// 2. Duplicate ID returning Existing is idempotent even when active cap is reached.
	secondRow := protocol.MediaJobRow{
		Id:        "mjob-tx-2",
		Kind:      "image",
		Phase:     "queued",
		Data:      `{"ask":{"kind":"image"}}`,
		CreatedAt: now + 10,
		UpdatedAt: now + 10,
	}
	if _, admitted2, err := svc.Media.AdmitJob(ctx, "mjob-tx-2", activePhases, 2, func(_ *protocol.MediaJobRow) (protocol.MediaJobAdmitDecision, error) {
		return protocol.MediaJobAdmitDecision{AdmitRow: &secondRow}, nil
	}); err != nil || !admitted2 {
		t.Fatalf("AdmitJob 2: admitted=%v err=%v", admitted2, err)
	}

	// Cap is now 2/2: idempotent hit on mjob-tx-1 still succeeds with admitted=false.
	idemRow, idemAdmitted, err := svc.Media.AdmitJob(ctx, "mjob-tx-1", activePhases, 2, func(existing *protocol.MediaJobRow) (protocol.MediaJobAdmitDecision, error) {
		if existing == nil {
			t.Fatalf("expected existing mjob-tx-1")
		}
		return protocol.MediaJobAdmitDecision{Existing: existing}, nil
	})
	if err != nil || idemAdmitted || idemRow.Id != "mjob-tx-1" {
		t.Fatalf("idempotent AdmitJob at cap failed: row=%+v admitted=%v err=%v", idemRow, idemAdmitted, err)
	}

	// 3. New ID beyond cap fails with ErrMediaCapacityExceeded and rolls back any pin/outbox side effects.
	thirdRow := protocol.MediaJobRow{
		Id:        "mjob-tx-3",
		Kind:      "speech",
		Phase:     "queued",
		Data:      `{"ask":{"kind":"speech"}}`,
		CreatedAt: now + 20,
		UpdatedAt: now + 20,
	}
	if _, admitted3, err := svc.Media.AdmitJob(ctx, "mjob-tx-3", activePhases, 2, func(_ *protocol.MediaJobRow) (protocol.MediaJobAdmitDecision, error) {
		return protocol.MediaJobAdmitDecision{
			AdmitRow: &thirdRow,
			Outbox:   []protocol.MediaOutboxMessage{{Topic: "media.test.should_rollback", PayloadJSON: `{}`}},
		}, nil
	}); !errors.Is(err, ErrMediaCapacityExceeded) || admitted3 {
		t.Fatalf("expected ErrMediaCapacityExceeded, got admitted=%v err=%v", admitted3, err)
	}
	if found3, _ := svc.Media.FindJob(ctx, "mjob-tx-3"); found3 != nil {
		t.Fatalf("mjob-tx-3 must not persist when capacity check fails: %+v", found3)
	}

	// 4. Recent and phase-filtered queries order deterministically.
	recent, err := svc.Media.ListRecentJobs(ctx, 10)
	if err != nil || len(recent) != 2 || recent[0].Id != "mjob-tx-2" || recent[1].Id != "mjob-tx-1" {
		t.Fatalf("ListRecentJobs = %+v, err=%v", recent, err)
	}
	activeAsc, err := svc.Media.ListJobsByPhases(ctx, activePhases, true)
	if err != nil || len(activeAsc) != 2 || activeAsc[0].Id != "mjob-tx-1" || activeAsc[1].Id != "mjob-tx-2" {
		t.Fatalf("ListJobsByPhases = %+v, err=%v", activeAsc, err)
	}

	// 5. MutateJob atomically updates phase, releases pins, records generated library item, and enqueues outbox.
	if err := svc.Storage.InsertAttachment(ctx, "att-gen-1", "moss-mjob-tx-2.png", "image/png", 512, now+30); err != nil {
		t.Fatalf("InsertAttachment: %v", err)
	}
	changed, err := svc.Media.MutateJob(ctx, "mjob-tx-1", activePhases, 2, func(cur protocol.MediaJobRow) (protocol.MediaJobMutateDecision, error) {
		cur.Phase = "canceled"
		cur.UpdatedAt = now + 30
		return protocol.MediaJobMutateDecision{
			Updated:          &cur,
			ReleaseInputPins: true,
		}, nil
	})
	if err != nil || !changed {
		t.Fatalf("MutateJob cancel+unpin: changed=%v err=%v", changed, err)
	}
	inAfterUnpin, err := svc.Storage.FindMediaInputWrite(ctx, inp.Id)
	if err != nil || inAfterUnpin == nil || !inAfterUnpin.CanDelete {
		t.Fatalf("expected min-tx-1 unpinned (CanDelete=true), got %+v err=%v", inAfterUnpin, err)
	}

	changed2, err := svc.Media.MutateJob(ctx, "mjob-tx-2", activePhases, 2, func(cur protocol.MediaJobRow) (protocol.MediaJobMutateDecision, error) {
		cur.Phase = "ready"
		cur.UpdatedAt = now + 40
		return protocol.MediaJobMutateDecision{
			Updated: &cur,
			GeneratedLibrary: &protocol.MediaGeneratedLibraryRecord{
				AttachmentID: "att-gen-1",
				Origin:       protocol.LibraryOriginGenerated("mjob-tx-2", protocol.JobKindImage),
			},
			Outbox: []protocol.MediaOutboxMessage{{
				Topic:       "media.announcement",
				PayloadJSON: `{"sendKey":"media:mjob-tx-2","channel":"general"}`,
			}},
		}, nil
	})
	if err != nil || !changed2 {
		t.Fatalf("MutateJob ready+library+outbox: changed=%v err=%v", changed2, err)
	}
	libItem, err := svc.Media.FindLibraryItem(ctx, "att-gen-1")
	if err != nil || libItem == nil || libItem.Origin.Kind != protocol.LibraryOriginKindGenerated || libItem.Origin.Job != "mjob-tx-2" {
		t.Fatalf("expected atomic generated library item, got %+v err=%v", libItem, err)
	}
	outboxItems, err := svc.Outbox.ClaimPending(ctx, now+50, 10)
	if err != nil || len(outboxItems) != 2 {
		t.Fatalf("expected 2 committed outbox items (rolled-back item excluded), got %+v err=%v", outboxItems, err)
	}
}

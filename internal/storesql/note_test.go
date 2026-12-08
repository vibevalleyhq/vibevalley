package storesql

import (
	"context"
	"slices"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/db"
)

func TestNoteServicePruneExcessNoteChangesBatch(t *testing.T) {
	ctx := context.Background()
	svc := openTestService(t)

	_, _, err := db.RunTx(ctx, svc.Pool(), func(tx *db.Tx) (struct{}, error) {
		for _, id := range []string{"note-a", "note-b"} {
			if err := svc.Note.AddInTx(ctx, tx, NewNote{
				ID:        id,
				Title:     "Title " + id,
				NoteType:  protocol.NoteTypeDoc,
				InTree:    true,
				ByID:      "user",
				ByName:    "User",
				Version:   1,
				CreatedAt: 1000,
			}); err != nil {
				return struct{}{}, err
			}
		}
		for seq := int64(1); seq <= 5; seq++ {
			if err := svc.Note.AddFileChangeInTx(ctx, tx, "note-a", seq, "user", nil, []string{"doc.md"}, nil, 1000+seq); err != nil {
				return struct{}{}, err
			}
		}
		for seq := int64(1); seq <= 4; seq++ {
			if err := svc.Note.AddFileChangeInTx(ctx, tx, "note-b", seq, "user", nil, []string{"doc.md"}, nil, 2000+seq); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatalf("seed notes and changes: %v", err)
	}

	if n, err := svc.Note.PruneExcessNoteChangesBatch(ctx, -1, 10); err != nil || n != 0 {
		t.Fatalf("negative keepPerNote: got (%d, %v), want (0, nil)", n, err)
	}
	if n, err := svc.Note.PruneExcessNoteChangesBatch(ctx, 2, 0); err != nil || n != 0 {
		t.Fatalf("zero limit: got (%d, %v), want (0, nil)", n, err)
	}

	// Excess rows: note-a has 3 excess (seqs 1,2,3), note-b has 2 excess (seqs 1,2) => 5 total.
	// First batch capped at limit=3 must delete 3.
	n1, err := svc.Note.PruneExcessNoteChangesBatch(ctx, 2, 3)
	if err != nil {
		t.Fatalf("PruneExcessNoteChangesBatch batch 1: %v", err)
	}
	if n1 != 3 {
		t.Fatalf("batch 1 deleted %d, want 3", n1)
	}

	// Second batch deletes the remaining 2 excess rows.
	n2, err := svc.Note.PruneExcessNoteChangesBatch(ctx, 2, 10)
	if err != nil {
		t.Fatalf("PruneExcessNoteChangesBatch batch 2: %v", err)
	}
	if n2 != 2 {
		t.Fatalf("batch 2 deleted %d, want 2", n2)
	}

	// Third batch has nothing left to prune.
	n3, err := svc.Note.PruneExcessNoteChangesBatch(ctx, 2, 10)
	if err != nil {
		t.Fatalf("PruneExcessNoteChangesBatch batch 3: %v", err)
	}
	if n3 != 0 {
		t.Fatalf("batch 3 deleted %d, want 0", n3)
	}

	rowsA, err := svc.Note.FileChangesAfter(ctx, "note-a", 0, 100)
	if err != nil {
		t.Fatalf("FileChangesAfter note-a: %v", err)
	}
	var seqsA []int64
	for _, r := range rowsA {
		seqsA = append(seqsA, r.Seq)
	}
	if !slices.Equal(seqsA, []int64{4, 5}) {
		t.Fatalf("note-a remaining seqs = %v, want [4 5]", seqsA)
	}

	rowsB, err := svc.Note.FileChangesAfter(ctx, "note-b", 0, 100)
	if err != nil {
		t.Fatalf("FileChangesAfter note-b: %v", err)
	}
	var seqsB []int64
	for _, r := range rowsB {
		seqsB = append(seqsB, r.Seq)
	}
	if !slices.Equal(seqsB, []int64{3, 4}) {
		t.Fatalf("note-b remaining seqs = %v, want [3 4]", seqsB)
	}
}

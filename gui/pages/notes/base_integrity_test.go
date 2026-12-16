package notes

import (
	"context"
	"testing"

	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestBaseRestartDoesNotAliasRows(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)
	sheet := &st.BaseDocs["note-tracker"].Sheets[0]
	sheet.Rows[0].ID = "r6"
	id := st.addBaseRowRPC(sh, "note-tracker")
	for _, r := range sheet.Rows[:len(sheet.Rows)-1] {
		if r.ID == id {
			t.Fatalf("reused row %s", id)
		}
	}
	row := sheet.Rows[len(sheet.Rows)-1]
	if len(row.Cells) != 0 {
		t.Fatalf("new record carries sample data: %+v", row.Cells)
	}
}

func TestBaseEditingPreservesTypedValues(t *testing.T) {
	st, sh, _ := newTestNotesShell(t)
	sheet := &st.BaseDocs["note-tracker"].Sheets[0]
	row := sheet.Rows[0]
	for _, tc := range []struct {
		kind  protocol.BaseColumnKind
		draft string
	}{{protocol.BaseColumnKindDate, "2026-13-42"}, {protocol.BaseColumnKindNumber, "十元"}, {protocol.BaseColumnKindNumber, "NaN"}} {
		for _, c := range sheet.Columns {
			if c.Kind != tc.kind {
				continue
			}
			old := note.CellAsText(row.Cells[c.ID])
			st.updateBaseCellRPC(sh, "note-tracker", row.ID, c.ID, c.Kind, tc.draft)
			if got := note.CellAsText(row.Cells[c.ID]); got != old {
				t.Errorf("invalid input replaced %q with %q", old, got)
			}
		}
	}
	delete(row.Cells, "due")
	if d := st.shiftBaseRowDateRPC(sh, "note-tracker", row.ID, "due", 1); d != "" {
		t.Errorf("shift manufactured a date %q", d)
	}
	st.BaseFilterQuery.Set("进行中")
	if len(st.computeBaseViewSnapshot(sh, "note-tracker", false).rows) == 0 {
		t.Error("visible status did not match")
	}
}

func TestBaseFailedWriteKeepsCellAndDraft(t *testing.T) {
	st, sh, b := newTestNotesShell(t)
	if err := b.AttachEmbedded(&failingNotesOpTransport{failOps: map[string]error{protocol.EndpointNoteFileWrite.Op(): context.Canceled}}); err != nil {
		t.Fatal(err)
	}
	st.ServerSynced = true
	sheet := &st.BaseDocs["note-tracker"].Sheets[0]
	row, col := sheet.Rows[0], sheet.Columns[0]
	before := note.CellAsText(row.Cells[col.ID])
	st.beginBaseEdit(sh, row, col)
	st.BaseEditDraft.Set("keep draft")
	if st.updateBaseCellRPC(sh, "note-tracker", row.ID, col.ID, col.Kind, st.BaseEditDraft.Peek()) || st.BaseError.Peek() == "" {
		t.Fatal("failed write reported as success")
	}
	if st.BaseEditRowID != row.ID || st.BaseEditDraft.Peek() != "keep draft" || note.CellAsText(sheet.Rows[0].Cells[col.ID]) != before {
		t.Fatal("failed write replaced saved data or discarded draft")
	}
}

func TestHistoryRequiresMatchingRevisionAndEntryFile(t *testing.T) {
	p := &protocol.NoteHistoryPreviewResult{NoteId: "n", NoteType: protocol.NoteTypeDoc, Frontiers: "f", Files: []protocol.NoteFileContent{{Path: "manifest.json", Content: "{}"}}}
	if revisionText(p, "n", "f") != "" {
		t.Fatal("manifest is not a revision preview")
	}
	p.Files = append(p.Files, protocol.NoteFileContent{Path: protocol.TypeSpec(p.NoteType).EntryPath, Content: note.MarkdownEntryContent(p.NoteType, "n", "hello")})
	if revisionText(p, "n", "other") != "" || revisionText(p, "other", "f") != "" {
		t.Fatal("stale revision was shown")
	}
	if revisionText(p, "n", "f") == "" {
		t.Fatal("document preview missing")
	}
}

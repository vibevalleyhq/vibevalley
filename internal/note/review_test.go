package note

import (
	"fmt"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestTemplateAndBidirectionalReconcileSyncDocAndBase(t *testing.T) {
	baseDoc := DefaultReviewBaseDocument(strPtr("vibevalley"), 1)
	rectKind := protocol.MediaAnnotationKindRect
	anns := []protocol.MediaAnnotation{
		{
			ID:        "ann-1",
			Number:    1,
			Kind:      &rectKind,
			Rect:      protocol.MediaAnnotationRect{X: 0.1, Y: 0.2, W: 0.3, H: 0.15},
			Severity:  protocol.MediaAnnotationSeverityP0,
			Title:     "Broken header alignment",
			Status:    protocol.MediaAnnotationStatusOpen,
			Author:    strPtr("user"),
			CreatedAt: int64Ptr(10),
			UpdatedAt: int64Ptr(10),
		},
	}
	blocks := []protocol.DocBlock{
		{
			ID: "b_media",
			Kind: protocol.BlockKind{
				Type: protocol.BlockKindTypeMedia,
				Media: &protocol.BlockMedia{
					MediaKind:   protocol.MediaKindImage,
					Src:         "asset/light.png",
					Caption:     strPtr("Light mode"),
					Annotations: &anns,
				},
			},
		},
	}

	seq := 0
	out, err := SyncDocToBase("n_doc", blocks, &baseDoc, nil, 100, func() string {
		seq++
		return fmt.Sprintf("row-%d", seq)
	})
	if err != nil {
		t.Fatalf("SyncDocToBase: %v", err)
	}
	if out.LinkedCount != 1 || out.UpdatedRows != 1 || out.UpdatedAnnotations != 1 || !out.DocChanged || !out.BaseChanged {
		t.Fatalf("unexpected outcome: %+v", out)
	}
	if len(baseDoc.Sheets[0].Rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(baseDoc.Sheets[0].Rows))
	}
	row := &baseDoc.Sheets[0].Rows[0]
	if row.ID != "row-1" {
		t.Fatalf("expected row-1, got %s", row.ID)
	}
	if row.AnnotationRef == nil || row.AnnotationRef.NoteId != "n_doc" || row.AnnotationRef.BlockId != "b_media" || row.AnnotationRef.AnnotationId != "ann-1" {
		t.Fatalf("unexpected annotationRef: %+v", row.AnnotationRef)
	}
	if CellAsText(row.Cells[ReviewColScreenshot]) != "asset/light.png" {
		t.Fatalf("unexpected screenshot cell: %+v", row.Cells[ReviewColScreenshot])
	}
	if CellAsText(row.Cells[AccColKind]) != "finding" {
		t.Fatalf("expected finding kind, got %q", CellAsText(row.Cells[AccColKind]))
	}
	if CellAsText(row.Cells[ReviewColResult]) != "fail" {
		t.Fatalf("expected fail result, got %q", CellAsText(row.Cells[ReviewColResult]))
	}

	// Edit Base row: result -> pass, severity -> p2, spawned issue -> i145, then sync BaseToDoc
	row.Cells[ReviewColResult] = TextCell("pass")
	row.Cells[ReviewColSeverity] = TextCell("p2")
	spawned := protocol.IssueId("i145")
	row.Cells[ReviewColToIssue] = protocol.BaseCellValue{
		Tag: protocol.BaseCellValueTagAgentRun,
		AgentRun: &protocol.BaseCellAgentRun{
			Status:         "done",
			SpawnedIssueId: &spawned,
			UpdatedAt:      150,
		},
	}

	out2, err := SyncBaseToDoc("n_doc", blocks, &baseDoc, nil, 200, func() string { return "unused" })
	if err != nil {
		t.Fatalf("SyncBaseToDoc: %v", err)
	}
	if out2.UpdatedAnnotations != 1 || !out2.DocChanged {
		t.Fatalf("unexpected out2: %+v", out2)
	}
	entries := CollectDocAnnotations(blocks)
	if len(entries) != 1 {
		t.Fatalf("expected 1 annotation entry, got %d", len(entries))
	}
	gotAnn := entries[0].Annotation
	if gotAnn.Status != protocol.MediaAnnotationStatusResolved {
		t.Fatalf("expected resolved status, got %s", gotAnn.Status)
	}
	if gotAnn.Severity != protocol.MediaAnnotationSeverityP2 {
		t.Fatalf("expected p2 severity, got %s", gotAnn.Severity)
	}
	if gotAnn.IssueId == nil || *gotAnn.IssueId != "i145" {
		t.Fatalf("expected issueId i145, got %v", gotAnn.IssueId)
	}
	if gotAnn.BaseRowId == nil || *gotAnn.BaseRowId != "row-1" {
		t.Fatalf("expected baseRowId row-1, got %v", gotAnn.BaseRowId)
	}

	// Clear annotation ref on base sheet
	clearedID, ok := ClearAnnotationRefOnBaseSheet(&baseDoc.Sheets[0], "n_doc", "b_media", "ann-1", 300)
	if !ok || clearedID != "row-1" || baseDoc.Sheets[0].Rows[0].AnnotationRef != nil {
		t.Fatalf("expected annotationRef cleared on row-1, got id=%q ok=%v ref=%+v", clearedID, ok, baseDoc.Sheets[0].Rows[0].AnnotationRef)
	}
}

func TestReviewReconcileErrorsAndAliasColumns(t *testing.T) {
	emptyDoc := DefaultBaseDocument()
	if _, err := ReconcileReviewChecklist("n_doc", nil, &emptyDoc, nil, protocol.ReviewSyncDirectionDocToBase, 1, nil); err == nil {
		t.Fatal("expected error for base with no sheets")
	}

	doc := DefaultReviewBaseDocument(nil, 1)
	if _, err := ReconcileReviewChecklist("n_doc", nil, &doc, strPtr("missing"), protocol.ReviewSyncDirectionDocToBase, 1, nil); err == nil {
		t.Fatal("expected error for missing sheet")
	}

	// Custom alias column names (not canonical IDs)
	sheet := protocol.BaseSheet{
		ID:   "custom",
		Name: "Checklist",
		Columns: []protocol.BaseColumn{
			tcol("col_t", "Title", protocol.BaseColumnKindText, nil),
			tcol("col_sev", "Priority", protocol.BaseColumnKindSelect, nil),
			tcol("col_st", "Status", protocol.BaseColumnKindSelect, nil),
			tcol("col_img", "Screenshot", protocol.BaseColumnKindMedia, nil),
		},
		Rows: []protocol.BaseRow{
			trow("r1", 1, map[string]protocol.BaseCellValue{
				"col_t":   TextCell("Adjusted Title"),
				"col_sev": TextCell("P1"),
				"col_st":  TextCell("fixed"),
			}),
		},
	}
	patch := ExtractAnnotationPatchFromBaseRow(&sheet, &sheet.Rows[0])
	if patch.Title == nil || *patch.Title != "Adjusted Title" {
		t.Fatalf("unexpected title patch: %+v", patch)
	}
	if patch.Severity == nil || *patch.Severity != protocol.MediaAnnotationSeverityP1 {
		t.Fatalf("unexpected severity patch: %+v", patch)
	}
	if patch.Status == nil || *patch.Status != protocol.MediaAnnotationStatusResolved {
		t.Fatalf("unexpected status patch: %+v", patch)
	}
}

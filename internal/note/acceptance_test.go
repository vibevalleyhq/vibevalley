package note

import (
	"errors"
	"reflect"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func cloneBaseDocForTest(t *testing.T, doc *BaseDocument) BaseDocument {
	t.Helper()
	raw, err := SerializeBaseDocument(doc)
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	out, err := ParseBaseDocument(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return out
}

func TestPresetsSeedPendingStandardRowsWithShortIDs(t *testing.T) {
	doc := AcceptanceBaseDocument(protocol.AcceptancePresetGeneral, []string{"跑通测试", " ", "页面能打开"}, nil, 5)
	rows := AcceptanceRows(&doc)
	if len(rows) != 2 || rows[0].Id != "r1" || rows[1].Id != "r2" {
		t.Fatalf("unexpected rows: %+v", rows)
	}
	for _, r := range rows {
		if r.Kind != protocol.AcceptanceRowKindStandard || r.Result != protocol.AcceptanceResultPending {
			t.Fatalf("unexpected row state: %+v", r)
		}
	}
	if !IsAcceptanceTable(&doc) || !IsAcceptanceSheet(&doc.Sheets[0]) {
		t.Fatal("expected acceptance table")
	}
	for _, col := range doc.Sheets[0].Columns {
		if col.Kind == protocol.BaseColumnKindCompare {
			t.Fatal("general preset should not include compare column")
		}
	}

	ui := AcceptanceBaseDocument(protocol.AcceptancePresetUiReview, nil, new("vibevalley"), 5)
	colIDs := make(map[string]bool)
	for _, col := range ui.Sheets[0].Columns {
		colIDs[col.ID] = true
	}
	for _, want := range []string{AccColCompare, AccColModule, AccColSeverity, AccColToIssue} {
		if !colIDs[want] {
			t.Fatalf("missing column %s in ui_review preset", want)
		}
	}
	if ui.Sheets[0].Views[0].Kind != protocol.BaseViewKindGallery {
		t.Fatalf("expected gallery as first view for ui_review, got %s", ui.Sheets[0].Views[0].Kind)
	}
}

func TestProgressCountsRowsByResult(t *testing.T) {
	doc := AcceptanceBaseDocument(protocol.AcceptancePresetGeneral, []string{"a", "b", "c", "d"}, nil, 1)
	if err := SetRowResult(&doc, "r1", protocol.AcceptanceResultPass, 2); err != nil {
		t.Fatalf("r1: %v", err)
	}
	if err := SetRowResult(&doc, "r2", protocol.AcceptanceResultFail, 2); err != nil {
		t.Fatalf("r2: %v", err)
	}
	if err := SetRowResult(&doc, "r3", protocol.AcceptanceResultNotApplicable, 2); err != nil {
		t.Fatalf("r3: %v", err)
	}
	want := protocol.AcceptanceProgress{
		Passed:        1,
		Failed:        1,
		Pending:       1,
		NotApplicable: 1,
		Total:         4,
	}
	if got := AcceptanceProgress(&doc); got != want {
		t.Fatalf("progress mismatch: got %+v want %+v", got, want)
	}
	raw, err := SerializeBaseDocument(&doc)
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	files := map[string][]byte{BaseFilePath: []byte(raw)}
	gotFiles := AcceptanceProgressOfFiles(protocol.NoteTypeBase, files)
	if gotFiles == nil || gotFiles.Total != 4 {
		t.Fatalf("expected total 4, got %+v", gotFiles)
	}
	if AcceptanceProgressOfFiles(protocol.NoteTypeDoc, files) != nil {
		t.Fatal("expected nil progress for doc note")
	}
}

func TestStandardsLockAfterDispatchAndNewRowsBecomeSupplements(t *testing.T) {
	before := AcceptanceBaseDocument(protocol.AcceptancePresetGeneral, []string{"a", "b"}, nil, 1)

	edited := cloneBaseDocForTest(t, &before)
	edited.Sheets[0].Rows[0].Cells[AccColStandard] = TextCell("a, changed")
	editedCopy := cloneBaseDocForTest(t, &edited)
	if err := SettleAcceptanceEdit(&before, &editedCopy, false, "user", 2); err != nil {
		t.Fatalf("pre-dispatch edit should succeed: %v", err)
	}
	err := SettleAcceptanceEdit(&before, &edited, true, "user", 2)
	if editErr, ok := errors.AsType[*AcceptanceEditError](err); !ok || editErr.Kind != AcceptanceEditStandardLocked || editErr.Row != "r1" {
		t.Fatalf("expected StandardLocked(r1), got %v", err)
	}
	if apiErr := AsApiError(err); apiErr.BizCode != protocol.BizCodeNoteRefused {
		t.Fatalf("expected BizCodeNoteRefused, got %+v", apiErr)
	}

	removed := cloneBaseDocForTest(t, &before)
	removed.Sheets[0].Rows = removed.Sheets[0].Rows[:1]
	err = SettleAcceptanceEdit(&before, &removed, true, "user", 2)
	if editErr, ok := errors.AsType[*AcceptanceEditError](err); !ok || editErr.Kind != AcceptanceEditStandardRemoved || editErr.Row != "r2" {
		t.Fatalf("expected StandardRemoved(r2), got %v", err)
	}

	emptied := BaseDocument{Version: 1, Sheets: []protocol.BaseSheet{}}
	err = SettleAcceptanceEdit(&before, &emptied, true, "user", 2)
	if editErr, ok := errors.AsType[*AcceptanceEditError](err); !ok || editErr.Kind != AcceptanceEditStandardRemoved || editErr.Row != "r1" {
		t.Fatalf("dropping sheet should fail StandardRemoved(r1), got %v", err)
	}

	// Retyping standard column fails StandardColumn
	retyped := cloneBaseDocForTest(t, &before)
	retyped.Sheets[0].Columns[0].Kind = protocol.BaseColumnKindNumber
	err = ValidateAcceptanceLock(&before, &retyped, true)
	if editErr, ok := errors.AsType[*AcceptanceEditError](err); !ok || editErr.Kind != AcceptanceEditStandardColumn {
		t.Fatalf("expected StandardColumn, got %v", err)
	}

	added := cloneBaseDocForTest(t, &before)
	added.Sheets[0].Rows = append(added.Sheets[0].Rows, acceptanceStandardRow("r3", "c", protocol.AcceptanceRowKindStandard, 2))
	if err := SetRowResult(&added, "r1", protocol.AcceptanceResultPass, 2); err != nil {
		t.Fatalf("set result: %v", err)
	}
	if err := SettleAcceptanceEdit(&before, &added, true, "Ada", 86_400_000); err != nil {
		t.Fatalf("settle added: %v", err)
	}
	rows := AcceptanceRows(&added)
	if rows[2].Kind != protocol.AcceptanceRowKindSupplement {
		t.Fatalf("new row after dispatch must become supplement, got %s", rows[2].Kind)
	}
	r1 := &added.Sheets[0].Rows[0]
	if accTextOf(r1, AccColVerifier) != "Ada" {
		t.Fatalf("expected verifier Ada, got %q", accTextOf(r1, AccColVerifier))
	}
	if accTextOf(r1, AccColVerifiedAt) != "1970-01-02" {
		t.Fatalf("expected verifiedAt 1970-01-02, got %q", accTextOf(r1, AccColVerifiedAt))
	}
	if accTextOf(&added.Sheets[0].Rows[1], AccColVerifier) != "" {
		t.Fatal("unchanged row should not get verifier stamped")
	}
}

func TestChecksWriteByRowIDAndMergeComparePairsByLabel(t *testing.T) {
	doc := AcceptanceBaseDocument(protocol.AcceptancePresetUiReview, []string{"a"}, nil, 1)
	pair := func(label, after string) protocol.ComparePair {
		return protocol.ComparePair{
			Label:       label,
			Before:      new("asset/before.png"),
			After:       after,
			Annotations: []protocol.MediaAnnotation{},
		}
	}
	check := AcceptanceCheck{
		Row:     "r1",
		Result:  protocol.AcceptanceResultPass,
		Proof:   "cargo test ok",
		Compare: []protocol.ComparePair{pair("浅色", "asset/a1.png")},
	}
	if err := ApplyAcceptanceCheck(&doc, check, 3); err != nil {
		t.Fatalf("first check: %v", err)
	}
	check2 := check
	check2.Compare = []protocol.ComparePair{pair("浅色", "asset/a2.png"), pair("深色", "asset/d.png")}
	if err := ApplyAcceptanceCheck(&doc, check2, 4); err != nil {
		t.Fatalf("second check: %v", err)
	}
	row := AcceptanceRows(&doc)[0]
	if row.Result != protocol.AcceptanceResultPass || row.Proof != "cargo test ok" {
		t.Fatalf("unexpected row: %+v", row)
	}
	if len(row.Compare) != 2 ||
		row.Compare[0].Label != "浅色" || row.Compare[0].After != "asset/a2.png" ||
		row.Compare[1].Label != "深色" || row.Compare[1].After != "asset/d.png" {
		t.Fatalf("unexpected compare pairs: %+v", row.Compare)
	}

	missing := check
	missing.Row = "r9"
	err := ApplyAcceptanceCheck(&doc, missing, 5)
	if rowErr, ok := errors.AsType[*AcceptanceRowError](err); !ok || rowErr.Row != "r9" {
		t.Fatalf("expected AcceptanceRowError(r9), got %v", err)
	}

	shots, err := AttachCompareEvidence(&doc, "r1", protocol.EvidenceSideBefore, new("窄屏"), "asset/n0.png", 6)
	if err != nil {
		t.Fatalf("attach before: %v", err)
	}
	if shots[2].Before == nil || *shots[2].Before != "asset/n0.png" || shots[2].After != "" {
		t.Fatalf("unexpected shots[2]: %+v", shots[2])
	}
	shots, err = AttachCompareEvidence(&doc, "r1", protocol.EvidenceSideAfter, nil, "asset/first.png", 6)
	if err != nil {
		t.Fatalf("attach after: %v", err)
	}
	if shots[0].After != "asset/first.png" {
		t.Fatalf("expected shots[0].After updated, got %+v", shots[0])
	}
}

func TestEnsureCompareColumnInsertsAfterProof(t *testing.T) {
	doc := AcceptanceBaseDocument(protocol.AcceptancePresetGeneral, []string{"a"}, nil, 1)
	EnsureCompareColumn(&doc)
	EnsureCompareColumn(&doc) // idempotent
	count := 0
	proofIdx, compareIdx := -1, -1
	for i, c := range doc.Sheets[0].Columns {
		if c.ID == AccColProof {
			proofIdx = i
		}
		if c.ID == AccColCompare {
			compareIdx = i
			count++
		}
	}
	if count != 1 || compareIdx != proofIdx+1 {
		t.Fatalf("expected single compare col right after proof (%d), got count=%d idx=%d", proofIdx, count, compareIdx)
	}
}

func TestEnsureAndDropAcceptanceEmbed(t *testing.T) {
	blocks := []protocol.DocBlock{
		{
			ID: "b1",
			Kind: protocol.BlockKind{
				Type:  protocol.BlockKindTypeProse,
				Prose: &protocol.BlockText{Text: "做个按钮"},
			},
		},
	}
	EnsureAcceptanceEmbed(&blocks, "n_acc")
	EnsureAcceptanceEmbed(&blocks, "n_acc") // idempotent
	embedCount := 0
	for i := range blocks {
		if blockEmbedsNote(&blocks[i], "n_acc") {
			embedCount++
		}
	}
	if embedCount != 1 || len(blocks) != 3 {
		t.Fatalf("expected 1 embed and 3 blocks, got %d / %d", embedCount, len(blocks))
	}

	// Simulate markdown round-trip turning BaseEmbed into prose `![[note:n_acc]]`
	blocks[2].Kind = protocol.BlockKind{
		Type:  protocol.BlockKindTypeProse,
		Prose: &protocol.BlockText{Text: "![[note:n_acc]]"},
	}
	EnsureAcceptanceEmbed(&blocks, "n_acc")
	if len(blocks) != 3 || blocks[2].Kind.Type != protocol.BlockKindTypeBaseEmbed {
		t.Fatalf("expected prose line converted back to BaseEmbed without duplicating: %+v", blocks)
	}

	DropAcceptanceEmbed(&blocks, "n_acc")
	if len(blocks) != 1 || blocks[0].ID != "b1" {
		t.Fatalf("expected only original prose block remaining, got %+v", blocks)
	}
}

func TestReplacingStandardsKeepsMatchingRowsAndFindings(t *testing.T) {
	doc := AcceptanceBaseDocument(protocol.AcceptancePresetGeneral, []string{"a", "b"}, nil, 1)
	if err := SetRowResult(&doc, "r2", protocol.AcceptanceResultPass, 2); err != nil {
		t.Fatalf("set result: %v", err)
	}
	if id, ok := AddFindingRow(&doc, "按钮错位", 2); !ok || id != "r3" {
		t.Fatalf("expected r3 finding, got %q %v", id, ok)
	}
	ReplaceStandards(&doc, []string{"b", "c"}, 3)
	rows := AcceptanceRows(&doc)
	type summary struct {
		id, std string
		res     protocol.AcceptanceResult
	}
	got := make([]summary, len(rows))
	for i, r := range rows {
		got[i] = summary{r.Id, r.Standard, r.Result}
	}
	want := []summary{
		{"r2", "b", protocol.AcceptanceResultPass},
		{"r1", "c", protocol.AcceptanceResultPending},
		{"r3", "按钮错位", protocol.AcceptanceResultFail},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}

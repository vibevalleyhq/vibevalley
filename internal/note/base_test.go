package note

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func tcol(id, name string, kind protocol.BaseColumnKind, formula *string) protocol.BaseColumn {
	return protocol.BaseColumn{
		ID:      id,
		Name:    name,
		Kind:    kind,
		Formula: formula,
	}
}

func topt(value, label, color string) protocol.BaseSelectOption {
	return protocol.BaseSelectOption{
		Value: value,
		Label: strPtr(label),
		Color: strPtr(color),
	}
}

func trow(id string, ts int64, cells map[string]protocol.BaseCellValue) protocol.BaseRow {
	return protocol.BaseRow{
		ID:        id,
		Cells:     cells,
		NoteId:    "",
		CreatedAt: ts,
		UpdatedAt: ts,
	}
}

func baseFiles(t *testing.T, doc *BaseDocument) map[string][]byte {
	t.Helper()
	raw, err := SerializeBaseDocument(doc)
	if err != nil {
		t.Fatalf("SerializeBaseDocument: %v", err)
	}
	return map[string][]byte{BaseFilePath: []byte(raw)}
}

func projectDoc(t *testing.T, id protocol.NoteId, doc *BaseDocument, sheetID, viewID, query *string) protocol.BaseViewSnapshot {
	t.Helper()
	snap, err := ProjectBaseView(id, baseFiles(t, doc), protocol.BaseViewRequest{
		ID:      id,
		SheetId: sheetID,
		ViewId:  viewID,
		Query:   query,
	})
	if err != nil {
		t.Fatalf("ProjectBaseView: %v", err)
	}
	return snap
}

func sampleBaseDoc() BaseDocument {
	cTitle := tcol("c_title", "Title", protocol.BaseColumnKindText, nil)
	cTitle.IsPrimary = boolPtr(true)
	filters := []protocol.BaseFilterRule{{ColumnId: "c_title", Op: protocol.BaseFilterOpNotEmpty}}
	sorts := []protocol.BaseSortRule{{ColumnId: "c_score", Desc: true}}
	summaries := []protocol.BaseSummaryConfig{
		{ColumnId: "c_score", Op: protocol.BaseSummaryOpSum},
		{ColumnId: "c_score", Op: protocol.BaseSummaryOpAvg},
	}
	return BaseDocument{
		Version: 1,
		Sheets: []protocol.BaseSheet{
			{
				ID:   "s1",
				Name: "Metrics",
				Columns: []protocol.BaseColumn{
					cTitle,
					tcol("c_score", "Score", protocol.BaseColumnKindNumber, nil),
					tcol("c_status", "Status", protocol.BaseColumnKindSelect, nil),
				},
				Rows: []protocol.BaseRow{
					trow("r1", 1, map[string]protocol.BaseCellValue{
						"c_title":  TextCell("Alpha"),
						"c_score":  NumberCell(10.0),
						"c_status": TextCell("todo"),
					}),
					trow("r2", 2, map[string]protocol.BaseCellValue{
						"c_title":  TextCell("Beta"),
						"c_score":  NumberCell(30.0),
						"c_status": TextCell("done"),
					}),
				},
				Views: []protocol.BaseViewConfig{
					{
						ID:        "v1",
						Name:      "Board",
						Kind:      protocol.BaseViewKindBoard,
						GroupBy:   strPtr("c_status"),
						Filters:   &filters,
						Sorts:     &sorts,
						Summaries: &summaries,
					},
				},
			},
		},
	}
}

func TestRegressionCardsSkipEmptyUntickedAndUnrated(t *testing.T) {
	blank := TextCell("  ")
	nonEmpty := TextCell("a")
	boolFalse := protocol.BaseCellValue{Tag: protocol.BaseCellValueTagBool, Bool: false}
	boolTrue := protocol.BaseCellValue{Tag: protocol.BaseCellValueTagBool, Bool: true}
	numZero := NumberCell(0.0)
	numThree := NumberCell(3.0)

	if CardShowsCell(protocol.BaseColumnKindText, nil) {
		t.Fatal("nil text cell should not show")
	}
	if CardShowsCell(protocol.BaseColumnKindText, &blank) {
		t.Fatal("blank text cell should not show")
	}
	if !CardShowsCell(protocol.BaseColumnKindText, &nonEmpty) {
		t.Fatal("non-empty text cell should show")
	}
	if CardShowsCell(protocol.BaseColumnKindCheckbox, &boolFalse) {
		t.Fatal("unticked checkbox should not show")
	}
	if !CardShowsCell(protocol.BaseColumnKindCheckbox, &boolTrue) {
		t.Fatal("ticked checkbox should show")
	}
	if CardShowsCell(protocol.BaseColumnKindRating, &numZero) {
		t.Fatal("unrated rating should not show")
	}
	if !CardShowsCell(protocol.BaseColumnKindRating, &numThree) {
		t.Fatal("positive rating should show")
	}
	if !CardShowsCell(protocol.BaseColumnKindNumber, &numZero) {
		t.Fatal("zero number cell should show")
	}
}

func TestRegressionDateBoundsCJKByteBoundary(t *testing.T) {
	got := DateBounds("2026-11-3发布")
	if got.IsRange || got.Start != nil || got.End != nil {
		t.Fatalf("expected empty date bounds, got %+v", got)
	}
	got2 := DateBounds("2026-11-30 发布")
	if got2.Start == nil || *got2.Start != "2026-11-30" {
		t.Fatalf("expected 2026-11-30, got %+v", got2)
	}
}

func TestRegressionCellItemsKeepDataImageURIsWhole(t *testing.T) {
	dataURI := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJ"
	if got := CellItems(TextCell(dataURI)); !reflect.DeepEqual(got, []string{dataURI}) {
		t.Fatalf("data URI split unexpectedly: %v", got)
	}
	if got := CellItems(TextCell("asset/a.png, asset/b.png")); !reflect.DeepEqual(got, []string{"asset/a.png", "asset/b.png"}) {
		t.Fatalf("comma list mismatch: %v", got)
	}
	stringsCell := protocol.BaseCellValue{Tag: protocol.BaseCellValueTagStrings, Strings: []string{dataURI, ""}}
	if got := CellItems(stringsCell); !reflect.DeepEqual(got, []string{dataURI}) {
		t.Fatalf("strings cell mismatch: %v", got)
	}
}

func TestCellCoercionsDateBoundsAndRowTitles(t *testing.T) {
	dataURI := "data:image/png;base64,AAA,BBB"
	if got := CellItems(TextCell(dataURI)); !reflect.DeepEqual(got, []string{dataURI}) {
		t.Fatalf("got %v", got)
	}
	if got := CellItems(TextCell(" a.png, ,b.png ")); !reflect.DeepEqual(got, []string{"a.png", "b.png"}) {
		t.Fatalf("got %v", got)
	}
	if got := CellItems(protocol.BaseCellValue{Tag: protocol.BaseCellValueTagStrings, Strings: []string{" x ", ""}}); !reflect.DeepEqual(got, []string{"x"}) {
		t.Fatalf("got %v", got)
	}

	r := DateBounds("2026-11-23 -> 2026-11-26")
	if !r.IsRange || r.Start == nil || *r.Start != "2026-11-23" || r.End == nil || *r.End != "2026-11-26" {
		t.Fatalf("unexpected range: %+v", r)
	}
	if b := DateBounds("2026-11-23 .. bad"); b.End != nil {
		t.Fatalf("expected nil end, got %+v", b)
	}
	if b := DateBounds("2026-11-23 → 2026-11-26"); b.IsRange {
		t.Fatalf("unicode arrow should not be range: %+v", b)
	}
	if b := DateBounds("  "); b.IsRange || b.Start != nil || b.End != nil {
		t.Fatalf("blank should be empty bounds: %+v", b)
	}

	row := trow("r1", 0, map[string]protocol.BaseCellValue{"c_title": TextCell("  Alpha ")})
	if got := RowTitle(&row, strPtr("c_title")); got != "Alpha" {
		t.Fatalf("expected Alpha, got %q", got)
	}
	if got := RowTitle(&row, strPtr("c_missing")); got != "r1" {
		t.Fatalf("expected r1, got %q", got)
	}
	if got := RowTitle(&row, nil); got != "r1" {
		t.Fatalf("expected r1, got %q", got)
	}
}

func TestRegressionSearchNarrowsRowsGroupsAndSummariesTogether(t *testing.T) {
	doc := sampleBaseDoc()
	all := projectDoc(t, "n_base", &doc, nil, nil, nil)
	found := projectDoc(t, "n_base", &doc, nil, nil, strPtr("  ALPHA "))
	if len(found.Rows) != 1 || found.Rows[0].ID != "r1" {
		t.Fatalf("unexpected rows: %+v", found.Rows)
	}
	if found.TotalRows != 1 {
		t.Fatalf("expected totalRows=1, got %d", found.TotalRows)
	}
	var groupSum uint32
	for _, g := range found.Groups {
		groupSum += g.Count
	}
	if groupSum != 1 {
		t.Fatalf("expected group count sum=1, got %d", groupSum)
	}
	if reflect.DeepEqual(found.Summaries, all.Summaries) {
		t.Fatalf("expected summaries to change on search")
	}
	if found.Summaries[0].Value != "10" {
		t.Fatalf("expected sum 10, got %s", found.Summaries[0].Value)
	}
	none := projectDoc(t, "n_base", &doc, nil, nil, strPtr("alpha nothing-like-this"))
	if len(none.Rows) != 0 {
		t.Fatalf("every word must match, got %d rows", len(none.Rows))
	}
}

func TestTimelineViewCarriesBothScales(t *testing.T) {
	doc := sampleBaseDoc()
	snap := projectDoc(t, "n_base", &doc, nil, strPtr("timeline"), nil)
	if snap.Timeline == nil {
		t.Fatal("timeline view must carry timeline projection")
	}
	for _, span := range []protocol.BaseTimelineSpan{snap.Timeline.Week, snap.Timeline.Month} {
		if len(span.Bars) != len(snap.Rows) {
			t.Fatalf("bars len %d != rows len %d", len(span.Bars), len(snap.Rows))
		}
		for i, bar := range span.Bars {
			if bar.RowId != snap.Rows[i].ID {
				t.Fatalf("bar[%d] rowId %q != %q", i, bar.RowId, snap.Rows[i].ID)
			}
		}
	}
	if len(snap.Timeline.Week.Ticks) != 7 {
		t.Fatalf("expected 7 week ticks, got %d", len(snap.Timeline.Week.Ticks))
	}
	if len(snap.Timeline.Month.Ticks) != 4 {
		t.Fatalf("expected 4 month ticks, got %d", len(snap.Timeline.Month.Ticks))
	}
	tableSnap := projectDoc(t, "n_base", &doc, nil, strPtr("table"), nil)
	if tableSnap.Timeline != nil {
		t.Fatal("non-timeline view must not carry timeline projection")
	}
}

func TestProjectsFilteredSortedGroupedAndSummarizedSnapshot(t *testing.T) {
	doc := sampleBaseDoc()
	snap := projectDoc(t, "n_base", &doc, nil, nil, nil)
	if snap.Rows[0].ID != "r2" {
		t.Fatalf("expected r2 first, got %s", snap.Rows[0].ID)
	}
	if snap.PrimaryColumnId == nil || *snap.PrimaryColumnId != "c_title" {
		t.Fatalf("expected primaryColumnId c_title, got %v", snap.PrimaryColumnId)
	}
	if len(snap.Groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(snap.Groups))
	}
	if snap.Summaries[0].Value != "40" || snap.Summaries[1].Value != "20" {
		t.Fatalf("unexpected summaries: %+v", snap.Summaries)
	}

	prompt := FormatAgentPrompt("Evaluate {{Title}} ({{c_score}})", &doc.Sheets[0], &doc.Sheets[0].Rows[0])
	if prompt != "Evaluate Alpha (10)" {
		t.Fatalf("unexpected prompt: %q", prompt)
	}
}

func TestCompiledSheetFormulasMatchSingleRowAcross500Rows(t *testing.T) {
	columns := []protocol.BaseColumn{
		tcol("c_title", "Title", protocol.BaseColumnKindText, nil),
		tcol("c_qty", "Qty", protocol.BaseColumnKindNumber, nil),
		tcol("c_price", "Unit Price", protocol.BaseColumnKindNumber, nil),
		tcol("f_total", "Total", protocol.BaseColumnKindFormula, strPtr("({c_qty} + 1) * {Unit Price} - 2.5")),
		tcol("f_label", "Label", protocol.BaseColumnKindFormula, strPtr(`concat({Title}, ":", {f_total})`)),
		tcol("f_bad", "Bad", protocol.BaseColumnKindFormula, strPtr("1 / 0")),
	}
	rows := make([]protocol.BaseRow, 500)
	for i := 0; i < 500; i++ {
		rows[i] = trow("r_"+strconvItoa(i), int64(i), map[string]protocol.BaseCellValue{
			"c_title": TextCell("Item " + strconvItoa(i)),
			"c_qty":   NumberCell(float64(i)),
			"c_price": NumberCell(2.5),
		})
	}
	doc := BaseDocument{
		Version: 1,
		Sheets: []protocol.BaseSheet{
			{ID: "s1", Name: "Bench", Columns: columns, Rows: rows, Views: []protocol.BaseViewConfig{}},
		},
	}
	snap := projectDoc(t, "n_bench", &doc, nil, nil, nil)
	if len(snap.Rows) != 500 {
		t.Fatalf("expected 500 rows, got %d", len(snap.Rows))
	}
	for i, projected := range snap.Rows {
		single := EvaluateRowFormulas(columns, rows[i])
		if !reflect.DeepEqual(projected.Cells, single.Cells) {
			t.Fatalf("row %d mismatch:\nprojected=%+v\nsingle=%+v", i, projected.Cells, single.Cells)
		}
	}
}

func strconvItoa(n int) string {
	return formatJsNumber(float64(n))
}

func TestEvaluatesFormulasNoteRefAndPageNoteIDLinks(t *testing.T) {
	r1 := trow("r1", 1, map[string]protocol.BaseCellValue{
		"c_title": TextCell("Spec Alpha"),
		"c_qty":   NumberCell(4.0),
		"c_price": NumberCell(12.5),
		"c_tags":  {Tag: protocol.BaseCellValueTagStrings, Strings: []string{"a", "b"}},
		"c_ref":   {Tag: protocol.BaseCellValueTagNoteRef, NoteId: "n_linked"},
	})
	r1.NoteId = "n_child_page"

	r2 := trow("r2", 2, map[string]protocol.BaseCellValue{
		"c_title": TextCell("Zero Denom"),
		"c_qty":   NumberCell(0.0),
		"c_price": NumberCell(5.0),
	})

	summaries := []protocol.BaseSummaryConfig{{ColumnId: "f_total", Op: protocol.BaseSummaryOpSum}}
	doc := BaseDocument{
		Version: 1,
		Sheets: []protocol.BaseSheet{
			{
				ID:   "s1",
				Name: "Formulas",
				Columns: []protocol.BaseColumn{
					tcol("c_title", "Title", protocol.BaseColumnKindText, nil),
					tcol("c_qty", "Qty", protocol.BaseColumnKindNumber, nil),
					tcol("c_price", "Unit Price", protocol.BaseColumnKindNumber, nil),
					tcol("c_tags", "Tags", protocol.BaseColumnKindMultiSelect, nil),
					tcol("c_ref", "Ref Note", protocol.BaseColumnKindNoteRef, nil),
					tcol("f_total", "Total", protocol.BaseColumnKindFormula, strPtr("({c_qty} + 1) * {Unit Price} - 2.5")),
					tcol("f_label", "Label", protocol.BaseColumnKindFormula, strPtr(`concat({Title}, " -> ", {f_total})`)),
					tcol("f_count", "Tag Count", protocol.BaseColumnKindFormula, strPtr("count({Tags}, {Ref Note})")),
					tcol("f_safe_div", "Safe Div", protocol.BaseColumnKindFormula, strPtr(`if({Qty} == 0, "none", {Unit Price} / {Qty})`)),
					tcol("f_bad", "Bad", protocol.BaseColumnKindFormula, strPtr("1 / 0 + unknownFn(")),
				},
				Rows: []protocol.BaseRow{r1, r2},
				Views: []protocol.BaseViewConfig{
					{ID: "v1", Name: "Table", Kind: protocol.BaseViewKindTable, Summaries: &summaries},
				},
			},
		},
	}

	files := baseFiles(t, &doc)
	roundTripped, err := ParseBaseDocument(string(files[BaseFilePath]))
	if err != nil {
		t.Fatalf("ParseBaseDocument round-trip: %v", err)
	}
	if gotFormula := roundTripped.Sheets[0].Columns[6].Formula; gotFormula == nil || *gotFormula != `concat({Title}, " -> ", {f_total})` {
		t.Fatalf("formula lost on round-trip: %v", gotFormula)
	}
	snap := projectDoc(t, "n_base", &doc, nil, nil, nil)

	gotR1 := snap.Rows[0]
	if gotR1.NoteId != "n_child_page" {
		t.Fatalf("expected n_child_page, got %s", gotR1.NoteId)
	}
	cRef := gotR1.Cells["c_ref"]
	if CellAsText(cRef) != "n_linked" || CellIsEmpty(&cRef) {
		t.Fatalf("unexpected c_ref: %+v", cRef)
	}
	if CellAsText(gotR1.Cells["f_total"]) != "60" {
		t.Fatalf("expected 60, got %s", CellAsText(gotR1.Cells["f_total"]))
	}
	if CellAsText(gotR1.Cells["f_label"]) != "Spec Alpha -> 60" {
		t.Fatalf("expected 'Spec Alpha -> 60', got %q", CellAsText(gotR1.Cells["f_label"]))
	}
	if CellAsText(gotR1.Cells["f_count"]) != "3" {
		t.Fatalf("expected 3, got %s", CellAsText(gotR1.Cells["f_count"]))
	}
	if CellAsText(gotR1.Cells["f_safe_div"]) != "3.125" {
		t.Fatalf("expected 3.125, got %s", CellAsText(gotR1.Cells["f_safe_div"]))
	}
	if CellAsText(gotR1.Cells["f_bad"]) != "—" {
		t.Fatalf("expected —, got %s", CellAsText(gotR1.Cells["f_bad"]))
	}

	gotR2 := snap.Rows[1]
	if CellAsText(gotR2.Cells["f_total"]) != "2.5" {
		t.Fatalf("expected 2.5, got %s", CellAsText(gotR2.Cells["f_total"]))
	}
	if CellAsText(gotR2.Cells["f_safe_div"]) != "none" {
		t.Fatalf("expected none, got %s", CellAsText(gotR2.Cells["f_safe_div"]))
	}
	if snap.Summaries[0].Value != "62.5" {
		t.Fatalf("expected 62.5, got %s", snap.Summaries[0].Value)
	}

	links := ExtractBaseLinks(files)
	hasChild, hasLinked := false, false
	for _, l := range links {
		if l.Kind == protocol.EntityKindNote && l.ID == "n_child_page" {
			hasChild = true
		}
		if l.Kind == protocol.EntityKindNote && l.ID == "n_linked" {
			hasLinked = true
		}
	}
	if !hasChild || !hasLinked {
		t.Fatalf("missing extracted links: %+v", links)
	}
}

func TestValidatesConstraintsAndProjectsOrFiltersAndColumnOrder(t *testing.T) {
	ratingMax := uint8(5)
	cTitle := tcol("c_title", "Title", protocol.BaseColumnKindText, nil)
	cTitle.IsPrimary = boolPtr(true)
	cTitle.Frozen = boolPtr(true)
	cTitle.Constraints = &protocol.BaseColumnConstraints{
		Required: boolPtr(true),
		Unique:   boolPtr(true),
		MinLen:   uint32Ptr(2),
	}
	cStatusOpts := []protocol.BaseSelectOption{topt("reading", "Reading", "amber"), topt("done", "Done", "green")}
	cStatus := tcol("c_status", "Status", protocol.BaseColumnKindSelect, nil)
	cStatus.Options = &cStatusOpts
	cRating := tcol("c_rating", "Rating", protocol.BaseColumnKindRating, nil)
	cRating.Constraints = &protocol.BaseColumnConstraints{RatingMax: &ratingMax}

	colOrder := []string{"c_rating", "c_title"}
	sheet := protocol.BaseSheet{
		ID:   "s1",
		Name: "Shelf",
		Columns: []protocol.BaseColumn{
			cTitle,
			cStatus,
			cRating,
			tcol("c_url", "URL", protocol.BaseColumnKindUrl, nil),
		},
		Rows: []protocol.BaseRow{
			trow("r1", 1, map[string]protocol.BaseCellValue{
				"c_title":  TextCell("Dune"),
				"c_status": TextCell("done"),
				"c_rating": NumberCell(5.0),
				"c_url":    TextCell("https://example.com/dune"),
			}),
		},
		Views: []protocol.BaseViewConfig{
			{
				ID:              "v1",
				Name:            "Filtered",
				Kind:            protocol.BaseViewKindBoard,
				GroupBy:         strPtr("c_status"),
				HideEmptyGroups: boolPtr(true),
				ColumnOrder:     &colOrder,
				FilterGroup: &protocol.BaseFilterGroup{
					Conjunction: protocol.BaseFilterConjunctionOr,
					Rules: []protocol.BaseFilterRule{
						{ColumnId: "c_rating", Op: protocol.BaseFilterOpGte, Value: strPtr("5")},
						{ColumnId: "c_status", Op: protocol.BaseFilterOpEq, Value: strPtr("reading")},
					},
				},
			},
		},
	}

	bad := map[string]protocol.BaseCellValue{
		"c_title":  TextCell("Dune"),
		"c_status": TextCell("archived"),
		"c_rating": NumberCell(7.0),
		"c_url":    TextCell("ftp://bad.example"),
	}
	errs := ValidateRowCells(&sheet, strPtr("r2"), bad, sheet.Rows)
	if len(errs) != 4 {
		t.Fatalf("expected 4 validation errors, got %d: %+v", len(errs), errs)
	}
	hasStatusAllowed := false
	for _, e := range errs {
		if e.ColumnID == "c_status" && len(e.AllowedValues) > 0 {
			hasStatusAllowed = true
		}
	}
	if !hasStatusAllowed {
		t.Fatalf("expected allowedValues on c_status error: %+v", errs)
	}

	good := map[string]protocol.BaseCellValue{
		"c_title":  TextCell("Neuromancer"),
		"c_status": TextCell("reading"),
		"c_rating": NumberCell(4.0),
		"c_url":    TextCell("https://example.com/neuro"),
	}
	if errs := ValidateRowCells(&sheet, strPtr("r2"), good, sheet.Rows); len(errs) != 0 {
		t.Fatalf("expected valid row, got %+v", errs)
	}

	sheet.Rows = append(sheet.Rows, trow("r2", 2, good))
	doc := BaseDocument{Version: 1, Sheets: []protocol.BaseSheet{sheet}}
	snap := projectDoc(t, "n1", &doc, nil, strPtr("v1"), nil)
	if snap.Columns[0].ID != "c_rating" || snap.Columns[1].ID != "c_title" {
		t.Fatalf("unexpected column order: %+v", snap.Columns)
	}
	if snap.TotalRows != 2 || len(snap.Groups) != 2 {
		t.Fatalf("expected 2 rows and 2 groups, got %d / %d", snap.TotalRows, len(snap.Groups))
	}
}

func TestRegressionProjectBaseViewResolvesViewKindsAndEmptyViewID(t *testing.T) {
	cTitle := tcol("c_title", "Title", protocol.BaseColumnKindText, nil)
	cTitle.IsPrimary = boolPtr(true)
	statusOpts := []protocol.BaseSelectOption{topt("todo", "Todo", "stone"), topt("doing", "Doing", "amber")}
	cStatus := tcol("c_status", "Status", protocol.BaseColumnKindSelect, nil)
	cStatus.Options = &statusOpts

	doc := BaseDocument{
		Version: 1,
		Sheets: []protocol.BaseSheet{
			{
				ID:      "s1",
				Name:    "Tasks",
				Columns: []protocol.BaseColumn{cTitle, cStatus},
				Rows: []protocol.BaseRow{
					trow("r1", 1, map[string]protocol.BaseCellValue{
						"c_title":  TextCell("Item 1"),
						"c_status": TextCell("doing"),
					}),
				},
				Views: []protocol.BaseViewConfig{
					{ID: "v_table", Name: "Table", Kind: protocol.BaseViewKindTable, ShowEmptyFields: boolPtr(true)},
					{ID: "v_board", Name: "Board", Kind: protocol.BaseViewKindBoard, GroupBy: strPtr("c_status")},
				},
			},
		},
	}

	boardByKind := projectDoc(t, "n_base", &doc, strPtr("s1"), strPtr("board"), nil)
	if boardByKind.ActiveViewId != "v_board" || boardByKind.ActiveViewKind != protocol.BaseViewKindBoard || len(boardByKind.Rows) != 1 || len(boardByKind.Groups) != 2 {
		t.Fatalf("unexpected boardByKind: %+v", boardByKind)
	}

	galleryFallback := projectDoc(t, "n_base", &doc, strPtr("s1"), strPtr("gallery"), nil)
	if galleryFallback.ActiveViewKind != protocol.BaseViewKindGallery || len(galleryFallback.Rows) != 1 {
		t.Fatalf("unexpected galleryFallback: %+v", galleryFallback)
	}
	if galleryFallback.ActiveView.ShowEmptyFields == nil || !*galleryFallback.ActiveView.ShowEmptyFields {
		t.Fatal("kind fallback must keep first view's card fields")
	}

	emptyView := projectDoc(t, "n_base", &doc, strPtr("s1"), strPtr(""), nil)
	if emptyView.ActiveViewId != "v_table" || len(emptyView.Rows) != 1 {
		t.Fatalf("unexpected emptyView: %+v", emptyView)
	}
}

func TestRegressionBoardLanesCarryDropCellForEveryGroupableKind(t *testing.T) {
	var columns []protocol.BaseColumn
	if err := json.Unmarshal([]byte(`[
		{"id":"title","name":"Title","kind":"text","isPrimary":true},
		{"id":"tags","name":"Tags","kind":"multiSelect","options":[{"value":"ui"},{"value":"api"}]},
		{"id":"owner","name":"Owner","kind":"agentRef"},
		{"id":"points","name":"Points","kind":"number"}
	]`), &columns); err != nil {
		t.Fatalf("unmarshal columns: %v", err)
	}
	rows := []protocol.BaseRow{
		trow("r1", 0, map[string]protocol.BaseCellValue{
			"tags":  {Tag: protocol.BaseCellValueTagStrings, Strings: []string{"ui", "api"}},
			"owner": {Tag: protocol.BaseCellValueTagAgentRef, AgentId: "laozhou"},
		}),
		trow("r2", 0, map[string]protocol.BaseCellValue{
			"points": NumberCell(3),
		}),
	}

	findLane := func(groups []protocol.BaseGroupSnapshot, key string) protocol.BaseGroupSnapshot {
		for _, g := range groups {
			if g.Key == key {
				return g
			}
		}
		t.Fatalf("lane %q not found in %+v", key, groups)
		return protocol.BaseGroupSnapshot{}
	}

	tags := BuildBaseGroups(columns, rows, strPtr("tags"), false)
	uiLane := findLane(tags, "ui")
	if !reflect.DeepEqual(uiLane.RowIds, []string{"r1"}) {
		t.Fatalf("ui lane rowIds: %v", uiLane.RowIds)
	}
	if uiLane.Cell == nil || uiLane.Cell.Tag != protocol.BaseCellValueTagStrings || !reflect.DeepEqual(uiLane.Cell.Strings, []string{"ui"}) {
		t.Fatalf("unexpected ui lane cell: %+v", uiLane.Cell)
	}
	apiLane := findLane(tags, "api")
	if !reflect.DeepEqual(apiLane.RowIds, []string{"r1"}) {
		t.Fatalf("api lane rowIds: %v", apiLane.RowIds)
	}
	noneLane := findLane(tags, "")
	if !noneLane.Uncategorized || noneLane.Cell != nil || noneLane.Label != "" || !reflect.DeepEqual(noneLane.RowIds, []string{"r2"}) {
		t.Fatalf("unexpected uncategorized lane: %+v", noneLane)
	}

	owners := BuildBaseGroups(columns, rows, strPtr("owner"), false)
	lz := findLane(owners, "laozhou")
	if lz.Cell == nil || lz.Cell.Tag != protocol.BaseCellValueTagAgentRef || lz.Cell.AgentId != "laozhou" {
		t.Fatalf("unexpected owner lane cell: %+v", lz.Cell)
	}

	points := BuildBaseGroups(columns, rows, strPtr("points"), false)
	three := findLane(points, "3")
	if three.Cell != nil || three.Uncategorized {
		t.Fatalf("number lane should not be a drop target: %+v", three)
	}
}

func TestUpsertRowClearsListedCellsAfterSettingOthers(t *testing.T) {
	doc, err := ParseBaseDocument(`{"version":1,"sheets":[{"id":"s1","name":"S","columns":[],"rows":[],"views":[]}]}`)
	if err != nil {
		t.Fatalf("ParseBaseDocument: %v", err)
	}
	if _, _, err := UpsertRow(&doc, protocol.BaseUpsertRowRequest{
		ID:      "n1",
		SheetId: strPtr("s1"),
		RowId:   strPtr("r1"),
		Cells: map[string]protocol.BaseCellValue{
			"a": TextCell("x"),
			"b": TextCell("y"),
		},
	}, 1, "r1"); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, _, err := UpsertRow(&doc, protocol.BaseUpsertRowRequest{
		ID:         "n1",
		SheetId:    strPtr("s1"),
		RowId:      strPtr("r1"),
		Cells:      map[string]protocol.BaseCellValue{"c": TextCell("z")},
		ClearCells: []string{"a"},
	}, 2, "r1"); err != nil {
		t.Fatalf("update: %v", err)
	}
	row := doc.Sheets[0].Rows[0]
	if _, hasA := row.Cells["a"]; hasA {
		t.Fatal("cell 'a' should have been cleared")
	}
	if CellAsText(row.Cells["b"]) != "y" || CellAsText(row.Cells["c"]) != "z" {
		t.Fatalf("unexpected cells: %+v", row.Cells)
	}
}

func TestBoardWithoutGroupByUsesFirstSelectThenAgent(t *testing.T) {
	cols := []protocol.BaseColumn{
		tcol("title", "Title", protocol.BaseColumnKindText, nil),
		tcol("owner", "Owner", protocol.BaseColumnKindAgentRef, nil),
	}
	got := defaultBoardGroupColumn(cols)
	if got == nil || *got != "owner" {
		t.Fatalf("expected owner, got %v", got)
	}
	cols = append(cols, tcol("status", "Status", protocol.BaseColumnKindSelect, nil))
	got2 := defaultBoardGroupColumn(cols)
	if got2 == nil || *got2 != "status" {
		t.Fatalf("expected status, got %v", got2)
	}
}

func TestMultiViewRulesMatchSharedRustTSGoldenFixture(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "crates", "note", "src", "base.golden.json")
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden fixture %s: %v", goldenPath, err)
	}

	var fixture struct {
		Columns         []protocol.BaseColumn        `json:"columns"`
		Rows            []protocol.BaseRow           `json:"rows"`
		GroupsKeepEmpty []protocol.BaseGroupSnapshot `json:"groupsKeepEmpty"`
		GroupsHideEmpty []protocol.BaseGroupSnapshot `json:"groupsHideEmpty"`
		SummaryConfigs  []protocol.BaseSummaryConfig `json:"summaryConfigs"`
		Summaries       []protocol.BaseSummaryResult `json:"summaries"`
		TimelineWeek    protocol.BaseTimelineSpan    `json:"timelineWeek"`
		TimelineMonth   protocol.BaseTimelineSpan    `json:"timelineMonth"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("parse base.golden.json: %v", err)
	}

	gotKeep := BuildBaseGroups(fixture.Columns, fixture.Rows, strPtr("status"), false)
	if !reflect.DeepEqual(gotKeep, fixture.GroupsKeepEmpty) {
		t.Fatalf("groupsKeepEmpty mismatch:\ngot:  %+v\nwant: %+v", gotKeep, fixture.GroupsKeepEmpty)
	}
	gotHide := BuildBaseGroups(fixture.Columns, fixture.Rows, strPtr("status"), true)
	if !reflect.DeepEqual(gotHide, fixture.GroupsHideEmpty) {
		t.Fatalf("groupsHideEmpty mismatch:\ngot:  %+v\nwant: %+v", gotHide, fixture.GroupsHideEmpty)
	}
	if empty := BuildBaseGroups(fixture.Columns, fixture.Rows, nil, false); len(empty) != 0 {
		t.Fatalf("expected empty groups for nil groupColID, got %+v", empty)
	}

	gotSummaries := ComputeBaseSummaries(fixture.Rows, fixture.SummaryConfigs)
	if !reflect.DeepEqual(gotSummaries, fixture.Summaries) {
		t.Fatalf("summaries mismatch:\ngot:  %+v\nwant: %+v", gotSummaries, fixture.Summaries)
	}

	for _, tc := range []struct {
		name     string
		scale    BaseTimelineScale
		expected protocol.BaseTimelineSpan
	}{
		{"week", BaseTimelineScaleWeek, fixture.TimelineWeek},
		{"month", BaseTimelineScaleMonth, fixture.TimelineMonth},
	} {
		actual := ProjectBaseTimeline(fixture.Rows, fixture.Columns, tc.scale)
		if !reflect.DeepEqual(actual.DateColumnId, tc.expected.DateColumnId) {
			t.Fatalf("%s dateColumnId mismatch: got %v want %v", tc.name, actual.DateColumnId, tc.expected.DateColumnId)
		}
		if actual.MinMs != tc.expected.MinMs || actual.MaxMs != tc.expected.MaxMs {
			t.Fatalf("%s bounds mismatch: got [%d,%d] want [%d,%d]", tc.name, actual.MinMs, actual.MaxMs, tc.expected.MinMs, tc.expected.MaxMs)
		}
		if len(actual.Ticks) != len(tc.expected.Ticks) {
			t.Fatalf("%s ticks len mismatch: %d vs %d", tc.name, len(actual.Ticks), len(tc.expected.Ticks))
		}
		for i, a := range actual.Ticks {
			e := tc.expected.Ticks[i]
			if a.Key != e.Key || a.Label != e.Label || math.Abs(a.LeftPct-e.LeftPct) >= 1e-6 {
				t.Fatalf("%s tick[%d] mismatch: got %+v want %+v", tc.name, i, a, e)
			}
		}
		if len(actual.Bars) != len(tc.expected.Bars) {
			t.Fatalf("%s bars len mismatch: %d vs %d", tc.name, len(actual.Bars), len(tc.expected.Bars))
		}
		for i, a := range actual.Bars {
			e := tc.expected.Bars[i]
			if a.RowId != e.RowId || a.StartMs != e.StartMs || a.EndMs != e.EndMs ||
				math.Abs(a.LeftPct-e.LeftPct) >= 1e-6 || math.Abs(a.WidthPct-e.WidthPct) >= 1e-6 {
				t.Fatalf("%s bar[%d] mismatch: got %+v want %+v", tc.name, i, a, e)
			}
		}
	}
}

func TestBaseColumnViewAndRowMutations(t *testing.T) {
	doc := sampleBaseDoc()
	seq := 0
	newID := func(prefix string) string {
		seq++
		return prefix + "_" + strconvItoa(seq)
	}

	// Add column
	newCol := tcol("c_notes", "Notes", protocol.BaseColumnKindText, nil)
	if _, err := ApplyBaseColumnMutation(&doc, protocol.BaseColumnMutateRequest{
		ID:     "n1",
		Op:     protocol.BaseMutateOpAdd,
		Column: &newCol,
	}, newID); err != nil {
		t.Fatalf("add column: %v", err)
	}
	if len(doc.Sheets[0].Columns) != 4 {
		t.Fatalf("expected 4 columns, got %d", len(doc.Sheets[0].Columns))
	}

	// Refuses deleting primary column
	if _, err := ApplyBaseColumnMutation(&doc, protocol.BaseColumnMutateRequest{
		ID:       "n1",
		Op:       protocol.BaseMutateOpDelete,
		ColumnId: strPtr("c_title"),
	}, newID); err == nil {
		t.Fatal("expected error deleting primary column")
	}

	// Delete non-primary column removes cell and view references
	if _, err := ApplyBaseColumnMutation(&doc, protocol.BaseColumnMutateRequest{
		ID:       "n1",
		Op:       protocol.BaseMutateOpDelete,
		ColumnId: strPtr("c_status"),
	}, newID); err != nil {
		t.Fatalf("delete column: %v", err)
	}
	if doc.Sheets[0].Views[0].GroupBy != nil {
		t.Fatal("deleting groupBy column should clear view.GroupBy")
	}

	// Add view & delete view
	newView := protocol.BaseViewConfig{ID: "v_table", Name: "Table", Kind: protocol.BaseViewKindTable}
	if _, vid, err := ApplyBaseViewMutation(&doc, protocol.BaseViewMutateRequest{
		ID:   "n1",
		Op:   protocol.BaseMutateOpAdd,
		View: &newView,
	}, newID); err != nil || vid == nil || *vid != "v_table" {
		t.Fatalf("add view failed: vid=%v err=%v", vid, err)
	}
	if _, _, err := ApplyBaseViewMutation(&doc, protocol.BaseViewMutateRequest{
		ID:     "n1",
		Op:     protocol.BaseMutateOpDelete,
		ViewId: strPtr("v_table"),
	}, newID); err != nil {
		t.Fatalf("delete view: %v", err)
	}
	// Cannot delete last view
	if _, _, err := ApplyBaseViewMutation(&doc, protocol.BaseViewMutateRequest{
		ID:     "n1",
		Op:     protocol.BaseMutateOpDelete,
		ViewId: strPtr("v1"),
	}, newID); err == nil {
		t.Fatal("expected error deleting last remaining view")
	}

	// Row batch add, reorder, delete
	items := []protocol.BaseRowMutateItem{
		{RowId: strPtr("r3"), Cells: map[string]protocol.BaseCellValue{"c_title": TextCell("Gamma"), "c_score": NumberCell(25)}},
	}
	if _, touched, _, err := ApplyBaseRowMutation(&doc, protocol.BaseRowMutateRequest{
		ID:   "n1",
		Op:   protocol.BaseMutateOpAdd,
		Rows: &items,
	}, 100, newID); err != nil || !reflect.DeepEqual(touched, []string{"r3"}) {
		t.Fatalf("add row failed: touched=%v err=%v", touched, err)
	}
	order := []string{"r3", "r1", "r2"}
	if _, _, _, err := ApplyBaseRowMutation(&doc, protocol.BaseRowMutateRequest{
		ID:     "n1",
		Op:     protocol.BaseMutateOpReorder,
		RowIds: &order,
	}, 101, newID); err != nil {
		t.Fatalf("reorder rows: %v", err)
	}
	if doc.Sheets[0].Rows[0].ID != "r3" {
		t.Fatalf("expected r3 first after reorder, got %s", doc.Sheets[0].Rows[0].ID)
	}
	doc.Sheets[0].Rows[0].NoteId = "n_page_r3"
	delIDs := []string{"r3"}
	if _, _, deletedDocs, err := ApplyBaseRowMutation(&doc, protocol.BaseRowMutateRequest{
		ID:     "n1",
		Op:     protocol.BaseMutateOpDelete,
		RowIds: &delIDs,
	}, 102, newID); err != nil || !reflect.DeepEqual(deletedDocs, []protocol.NoteId{"n_page_r3"}) {
		t.Fatalf("delete row failed: deletedDocs=%v err=%v", deletedDocs, err)
	}
}

func TestFormulaEdgeCases(t *testing.T) {
	cols := []protocol.BaseColumn{
		tcol("c_a", "A", protocol.BaseColumnKindNumber, nil),
		tcol("c_b", "B", protocol.BaseColumnKindCheckbox, nil),
	}
	row := trow("r1", 0, map[string]protocol.BaseCellValue{
		"c_a": NumberCell(10),
		"c_b": {Tag: protocol.BaseCellValueTagBool, Bool: true},
	})

	// Short-circuit && / || avoids 1/0
	if got := EvaluateFormula("false && (1 / 0 == 1)", cols, &row); got.Tag != protocol.BaseCellValueTagBool || got.Bool {
		t.Fatalf("expected false, got %+v", got)
	}
	if got := EvaluateFormula("true || (1 / 0 == 1)", cols, &row); got.Tag != protocol.BaseCellValueTagBool || !got.Bool {
		t.Fatalf("expected true, got %+v", got)
	}
	// Unary operators
	if got := EvaluateFormula("-{A} + +3", cols, &row); CellAsText(got) != "-7" {
		t.Fatalf("expected -7, got %+v", got)
	}
	if got := EvaluateFormula("!{B}", cols, &row); got.Tag != protocol.BaseCellValueTagBool || got.Bool {
		t.Fatalf("expected false, got %+v", got)
	}
	// Deep nesting > 64 fails cleanly to "—"
	deep := strings.Repeat("(", 70) + "1" + strings.Repeat(")", 70)
	if got := EvaluateFormula(deep, cols, &row); CellAsText(got) != "—" {
		t.Fatalf("expected — for deep nesting, got %+v", got)
	}
	// Empty formula returns empty text
	if got := EvaluateFormula("   ", cols, &row); got.Tag != protocol.BaseCellValueTagText || got.Text != "" {
		t.Fatalf("expected empty text, got %+v", got)
	}
}

func TestFilterOpsAndNestedFilterGroups(t *testing.T) {
	rows := []protocol.BaseRow{
		trow("r1", 1, map[string]protocol.BaseCellValue{
			"title": TextCell("Alpha Spec"),
			"score": NumberCell(15),
			"tags":  {Tag: protocol.BaseCellValueTagStrings, Strings: []string{"ui", "core"}},
			"date":  {Tag: protocol.BaseCellValueTagDateRange, DateRange: &protocol.BaseCellDateRange{Start: "2026-04-05", End: strPtr("2026-04-10")}},
		}),
		trow("r2", 2, map[string]protocol.BaseCellValue{
			"title": TextCell("Beta Note"),
			"score": NumberCell(5),
			"tags":  {Tag: protocol.BaseCellValueTagStrings, Strings: []string{"docs"}},
			"date":  TextCell("2026-04-20"),
		}),
	}

	mustMatch := func(r *protocol.BaseRow, rule protocol.BaseFilterRule, want bool) {
		t.Helper()
		if got := matchesFilter(r, &rule); got != want {
			t.Fatalf("row=%s rule=%+v: got %v want %v", r.ID, rule, got, want)
		}
	}

	mustMatch(&rows[0], protocol.BaseFilterRule{ColumnId: "title", Op: protocol.BaseFilterOpContains, Value: strPtr("spec")}, true)
	mustMatch(&rows[0], protocol.BaseFilterRule{ColumnId: "title", Op: protocol.BaseFilterOpNotContains, Value: strPtr("beta")}, true)
	mustMatch(&rows[0], protocol.BaseFilterRule{ColumnId: "title", Op: protocol.BaseFilterOpStartsWith, Value: strPtr("alpha")}, true)
	mustMatch(&rows[0], protocol.BaseFilterRule{ColumnId: "score", Op: protocol.BaseFilterOpGt, Value: strPtr("10")}, true)
	mustMatch(&rows[1], protocol.BaseFilterRule{ColumnId: "score", Op: protocol.BaseFilterOpLt, Value: strPtr("10")}, true)
	mustMatch(&rows[1], protocol.BaseFilterRule{ColumnId: "score", Op: protocol.BaseFilterOpLte, Value: strPtr("5")}, true)
	mustMatch(&rows[0], protocol.BaseFilterRule{ColumnId: "tags", Op: protocol.BaseFilterOpEq, Value: strPtr("UI")}, true)
	mustMatch(&rows[0], protocol.BaseFilterRule{ColumnId: "tags", Op: protocol.BaseFilterOpNeq, Value: strPtr("docs")}, true)
	anyVals := []string{"core", "infra"}
	mustMatch(&rows[0], protocol.BaseFilterRule{ColumnId: "tags", Op: protocol.BaseFilterOpIsAnyOf, Values: &anyVals}, true)
	mustMatch(&rows[1], protocol.BaseFilterRule{ColumnId: "tags", Op: protocol.BaseFilterOpIsNoneOf, Values: &anyVals}, true)
	mustMatch(&rows[0], protocol.BaseFilterRule{ColumnId: "date", Op: protocol.BaseFilterOpBefore, Value: strPtr("2026-04-10")}, true)
	mustMatch(&rows[1], protocol.BaseFilterRule{ColumnId: "date", Op: protocol.BaseFilterOpAfter, Value: strPtr("2026-04-10")}, true)
	numRange := []string{"10", "20"}
	mustMatch(&rows[0], protocol.BaseFilterRule{ColumnId: "score", Op: protocol.BaseFilterOpIsBetween, Values: &numRange}, true)
	dateRange := []string{"2026-04-01", "2026-04-15"}
	mustMatch(&rows[0], protocol.BaseFilterRule{ColumnId: "date", Op: protocol.BaseFilterOpIsBetween, Values: &dateRange}, true)
	mustMatch(&rows[1], protocol.BaseFilterRule{ColumnId: "missing", Op: protocol.BaseFilterOpEmpty}, true)

	sub := []protocol.BaseFilterGroup{
		{
			Conjunction: protocol.BaseFilterConjunctionOr,
			Rules: []protocol.BaseFilterRule{
				{ColumnId: "score", Op: protocol.BaseFilterOpGt, Value: strPtr("10")},
				{ColumnId: "title", Op: protocol.BaseFilterOpContains, Value: strPtr("missing")},
			},
		},
	}
	fg := protocol.BaseFilterGroup{
		Conjunction: protocol.BaseFilterConjunctionAnd,
		Rules:       []protocol.BaseFilterRule{{ColumnId: "date", Op: protocol.BaseFilterOpBefore, Value: strPtr("2026-04-10")}},
		Groups:      &sub,
	}
	if !matchesFilterGroup(&rows[0], &fg) || matchesFilterGroup(&rows[1], &fg) {
		t.Fatal("nested filter group evaluation mismatch")
	}
}

func TestValidateRowCellsComprehensiveAndExtractLinks(t *testing.T) {
	minNum := protocol.JsNumber(0)
	maxNum := protocol.JsNumber(100)
	prec := uint32(2)
	maxSel := uint32(1)
	msOpts := []protocol.BaseSelectOption{topt("a", "A", "stone"), topt("b", "B", "green")}
	cMS := tcol("c_ms", "Tags", protocol.BaseColumnKindMultiSelect, nil)
	cMS.Options = &msOpts
	cMS.Constraints = &protocol.BaseColumnConstraints{MaxSelected: &maxSel}

	cNum := tcol("c_num", "Num", protocol.BaseColumnKindNumber, nil)
	cNum.Constraints = &protocol.BaseColumnConstraints{Min: &minNum, Max: &maxNum, Precision: &prec}

	cDate := tcol("c_date", "Date", protocol.BaseColumnKindDate, nil)
	cDate.Constraints = &protocol.BaseColumnConstraints{MinDate: strPtr("2026-01-01"), MaxDate: strPtr("2026-12-31")}

	cText := tcol("c_text", "Code", protocol.BaseColumnKindText, nil)
	cText.Constraints = &protocol.BaseColumnConstraints{MaxLen: uint32Ptr(5), Pattern: strPtr(`^[A-Z]+$`)}

	sheet := protocol.BaseSheet{
		ID:      "s1",
		Name:    "Strict",
		Columns: []protocol.BaseColumn{cText, cNum, cMS, cDate, tcol("c_prog", "Progress", protocol.BaseColumnKindProgress, nil)},
	}

	tot := protocol.JsNumber(10)
	errs := ValidateRowCells(&sheet, nil, map[string]protocol.BaseCellValue{
		"unknown": TextCell("x"),
		"c_text":  TextCell("toolong1"),
		"c_num":   NumberCell(12.345),
		"c_ms":    {Tag: protocol.BaseCellValueTagStrings, Strings: []string{"a", "z"}},
		"c_date":  {Tag: protocol.BaseCellValueTagDateRange, DateRange: &protocol.BaseCellDateRange{Start: "2025-12-31", End: strPtr("2027-01-01")}},
		"c_prog":  {Tag: protocol.BaseCellValueTagProgress, Progress: &protocol.BaseCellProgress{Current: 12, Total: &tot}},
	}, nil)
	if len(errs) < 7 {
		t.Fatalf("expected >= 7 validation errors, got %d: %s", len(errs), FormatValidationErrors(errs))
	}

	// ExtractBaseLinks covers IssueRef, AgentRun.SpawnedIssueId, AnnotationRef, and markdown wikilinks
	spawned := protocol.IssueId("i99")
	doc := BaseDocument{
		Version: 0,
		Sheets: []protocol.BaseSheet{
			{
				ID:   "s1",
				Name: "Links",
				Rows: []protocol.BaseRow{
					{
						ID:            "r1",
						AnnotationRef: &protocol.BaseAnnotationRef{NoteId: "n_ann", BlockId: "b1", AnnotationId: "a1"},
						Cells: map[string]protocol.BaseCellValue{
							"c_iss": {Tag: protocol.BaseCellValueTagIssueRef, IssueId: "i42"},
							"c_run": {Tag: protocol.BaseCellValueTagAgentRun, AgentRun: &protocol.BaseCellAgentRun{Status: "done", SpawnedIssueId: &spawned, UpdatedAt: 1}},
							"c_txt": TextCell("see [[note:n_wiki]] and #77"),
							"c_str": {Tag: protocol.BaseCellValueTagStrings, Strings: []string{"[[issue:i88]]"}},
						},
					},
				},
			},
		},
	}
	NormalizeBaseDocument(&doc)
	if doc.Version != BaseSchemaVersion {
		t.Fatalf("NormalizeBaseDocument should set BaseSchemaVersion, got %d", doc.Version)
	}
	links := ExtractBaseLinks(baseFiles(t, &doc))
	seen := make(map[string]bool)
	for _, l := range links {
		seen[string(l.Kind)+":"+l.ID] = true
	}
	for _, want := range []string{"note:n_ann", "issue:i42", "issue:i99", "note:n_wiki", "issue:77", "issue:i88"} {
		if !seen[want] {
			t.Fatalf("missing link %s in %+v", want, links)
		}
	}
}

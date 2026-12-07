package note

import (
	"encoding/json"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func testBlk(id string, kind protocol.BlockKind, children ...protocol.DocBlock) protocol.DocBlock {
	var ch *[]protocol.DocBlock
	if len(children) > 0 {
		c := append([]protocol.DocBlock(nil), children...)
		ch = &c
	}
	return protocol.DocBlock{
		ID:       id,
		Kind:     kind,
		Children: ch,
	}
}

func testProse(id, text string) protocol.DocBlock {
	return testBlk(id, protocol.BlockKind{
		Type:  protocol.BlockKindTypeProse,
		Prose: &protocol.BlockText{Text: text},
	})
}

func testH1(id, text string) protocol.DocBlock {
	return testBlk(id, protocol.BlockKind{
		Type:    protocol.BlockKindTypeHeading,
		Heading: &protocol.BlockHeading{Level: 1, Text: text},
	})
}

func all30VariantBlocks() []protocol.DocBlock {
	kpiTone := protocol.KpiToneOk
	aligns := []protocol.ColumnAlign{protocol.ColumnAlignLeft, protocol.ColumnAlignRight}
	widths := []uint32{200, 120}
	heights := []uint32{34, 42}
	ratio := protocol.JsNumber(1.5)
	maxLvl := uint8(3)
	issueSt := protocol.IssueStatusTodo
	mode := protocol.EmbedDisplayModeCard
	dur := protocol.JsNumber(2.5)
	poster := protocol.JsNumber(0.5)
	height := uint32(280)
	props := map[string]json.RawMessage{"count": json.RawMessage("3")}
	steps := []protocol.SvgArtifactStep{{Step: 1, Title: "Step 1"}}
	svgAnns := []protocol.SvgNodeAnnotation{{NodeId: "n1", Title: "Node", Detail: "Links [[note:n_svg]]", Link: strPtr("#99")}}
	mediaAnns := []protocol.MediaAnnotation{{
		ID:       "ann1",
		Number:   1,
		Rect:     protocol.MediaAnnotationRect{X: 0.1, Y: 0.2, W: 0.3, H: 0.2},
		Severity: protocol.MediaAnnotationSeverityP1,
		Title:    "Spacing drift",
		Body:     strPtr("Tracks [[note:n_ann]]"),
		Status:   protocol.MediaAnnotationStatusOpen,
		IssueId:  func() *protocol.IssueId { id := protocol.IssueId("i42"); return &id }(),
	}}

	return []protocol.DocBlock{
		testProse("b1", "Hello [[note:n1]]"),
		testH1("b2", "Title"),
		testBlk("b3", protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: "Bullet"}}),
		testBlk("b4", protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: "One"}}),
		testBlk("b5", protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: true, Text: "Done"}}),
		testBlk("b6", protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Tone: protocol.CalloutToneTip, Title: strPtr("Tip"), Text: "Callout body"}}),
		testBlk("b7", protocol.BlockKind{Type: protocol.BlockKindTypeCode, Code: &protocol.BlockCode{Language: strPtr("go"), Code: "package main"}}),
		testBlk("b8", protocol.BlockKind{Type: protocol.BlockKindTypeKpi, Kpi: &protocol.BlockKpi{Items: []protocol.DocKpiItem{{Label: "QPS", Value: "12k", Delta: strPtr("+8%"), Tone: &kpiTone}}}}),
		testBlk("b9", protocol.BlockKind{Type: protocol.BlockKindTypeChart, Chart: &protocol.BlockChart{Title: strPtr("Traffic"), Kind: protocol.ChartKindBar, Labels: []string{"Mon", "Tue"}, Series: []protocol.DocChartSeries{{Name: "Req", Data: []protocol.JsNumber{10, 20}}}}}),
		testBlk("b10", protocol.BlockKind{Type: protocol.BlockKindTypeDiagram, Diagram: &protocol.BlockDiagram{Title: strPtr("Flow"), Source: "flowchart LR\n  A --> B"}}),
		testBlk("b11", protocol.BlockKind{Type: protocol.BlockKindTypeCompare, Compare: &protocol.BlockCompare{Title: strPtr("Diff"), BeforeLabel: "Old", AfterLabel: "New", BeforeAsset: "asset/a.png", AfterAsset: "asset/b.png"}}),
		testBlk("b12", protocol.BlockKind{Type: protocol.BlockKindTypeMedia, Media: &protocol.BlockMedia{MediaKind: protocol.MediaKindImage, Src: "asset/hero.png", Caption: strPtr("Hero"), Annotations: &mediaAnns}}),
		testBlk("b13", protocol.BlockKind{Type: protocol.BlockKindTypePreview, Preview: &protocol.BlockPreview{Entry: "structure/index.html", Height: &height, Title: strPtr("App")}}),
		testBlk("b14", protocol.BlockKind{Type: protocol.BlockKindTypeBaseEmbed, BaseEmbed: &protocol.BlockBaseEmbed{NoteId: "base-1", SheetId: strPtr("s1")}}),
		testBlk("b15", protocol.BlockKind{Type: protocol.BlockKindTypeIssueCard, IssueCard: &protocol.BlockIssueCard{IssueId: "iss-7"}}),
		testBlk("b16", protocol.BlockKind{Type: protocol.BlockKindTypeIssueList, IssueList: &protocol.BlockIssueList{Repo: strPtr("core"), Status: &issueSt, Tag: strPtr("p1"), Limit: uint32Ptr(10)}}),
		testBlk("b17", protocol.BlockKind{Type: protocol.BlockKindTypeColumns},
			testBlk("b18", protocol.BlockKind{Type: protocol.BlockKindTypeColumn, Column: &protocol.BlockColumn{WidthRatio: &ratio}}, testProse("b18_p", "Inside col")),
		),
		testBlk("b19", protocol.BlockKind{Type: protocol.BlockKindTypePageBreak, PageBreak: &protocol.BlockPageBreak{Title: strPtr("Slide 2"), SpeakerNotes: strPtr("Notes")}}),
		testBlk("b20", protocol.BlockKind{Type: protocol.BlockKindTypeDivider}),
		testBlk("b21", protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: "Quote text", Attribution: strPtr("Author")}}),
		testBlk("b22", protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: "More"}}, testProse("b22_p", "Hidden")),
		testBlk("b23", protocol.BlockKind{Type: protocol.BlockKindTypeTable, Table: &protocol.BlockTable{Headers: []string{"A", "B"}, Rows: [][]string{{"1", "2"}}, Alignments: &aligns, ColumnWidths: &widths, RowHeights: &heights}}),
		testBlk("b24", protocol.BlockKind{Type: protocol.BlockKindTypeBookmark, Bookmark: &protocol.BlockBookmark{Url: "https://vibevalley.dev", Title: strPtr("VV"), Description: strPtr("Home")}}),
		testBlk("b25", protocol.BlockKind{Type: protocol.BlockKindTypeToc, Toc: &protocol.BlockToc{MaxLevel: &maxLvl}}),
		testBlk("b26", protocol.BlockKind{Type: protocol.BlockKindTypeMath, Math: &protocol.BlockMath{Expression: "E = mc^2", Display: boolPtr(true)}}),
		testBlk("b27", protocol.BlockKind{Type: protocol.BlockKindTypeSvgArtifact, SvgArtifact: &protocol.BlockSvgArtifact{Title: strPtr("Stage"), SvgMarkup: `<svg viewBox="0 0 10 10"><rect width="10" height="10"/></svg>`, Steps: &steps, Annotations: &svgAnns}}),
		testBlk("b28", protocol.BlockKind{Type: protocol.BlockKindTypeEmbed, Embed: &protocol.BlockEmbed{Url: "https://github.com/foo/bar", Mode: &mode, Caption: strPtr("Repo")}}),
		testBlk("b29", protocol.BlockKind{Type: protocol.BlockKindTypeMotionScene, MotionScene: &protocol.BlockMotionScene{Title: strPtr("Anim"), Source: `{"version":1}`, DurationSecs: &dur, PosterTimeSecs: &poster, Height: &height, Autoplay: boolPtr(false), LoopPlayback: boolPtr(true)}}),
		testBlk("b30", protocol.BlockKind{Type: protocol.BlockKindTypeWidget, Widget: &protocol.BlockWidget{WidgetId: "counter", Title: strPtr("Counter"), Props: &props, StateKey: strPtr("st1"), Height: &height}}),
	}
}

func TestDocParseSerializeAndAll30Variants(t *testing.T) {
	blocks := all30VariantBlocks()
	if err := ValidateDocBlocks(blocks); err != nil {
		t.Fatalf("ValidateDocBlocks failed on valid 30-variant tree: %v", err)
	}
	doc := DocDocument{Version: DocSchemaVersion, Blocks: blocks}
	raw, err := SerializeDocDocument(&doc)
	if err != nil {
		t.Fatalf("SerializeDocDocument: %v", err)
	}
	if !strings.HasSuffix(raw, "\n") {
		t.Fatalf("expected trailing newline")
	}
	parsed, err := ParseDocDocument(raw)
	if err != nil {
		t.Fatalf("ParseDocDocument: %v", err)
	}
	if parsed.Version != DocSchemaVersion || len(parsed.Blocks) != len(blocks) {
		t.Fatalf("roundtrip mismatch: version=%d len=%d", parsed.Version, len(parsed.Blocks))
	}

	// DocFromRaw parses JSON when valid and falls back to Markdown otherwise.
	fromJSON := DocFromRaw(raw)
	if len(fromJSON.Blocks) != len(blocks) {
		t.Fatalf("DocFromRaw JSON len=%d want %d", len(fromJSON.Blocks), len(blocks))
	}
	fromMD := DocFromRaw("# Hello\n\nBody text")
	if len(fromMD.Blocks) != 2 || fromMD.Blocks[0].Kind.Type != protocol.BlockKindTypeHeading {
		t.Fatalf("DocFromRaw markdown failed: %+v", fromMD.Blocks)
	}

	// Exercise DocToMarkdown, DocLinks, DocWordCount, DocSlideCount, DocOutline, DocExtractExcerpt, DocToView.
	md := DocToMarkdown(&parsed)
	if !strings.Contains(md, "# Title") || !strings.Contains(md, "::: columns") || !strings.Contains(md, "```widget") {
		t.Fatalf("DocToMarkdown missing expected sections:\n%s", md)
	}
	links := DocLinks(parsed.Blocks)
	wantLinks := map[string]bool{"n1": false, "base-1": false, "iss-7": false, "i42": false, "n_ann": false, "n_svg": false, "99": false}
	for _, l := range links {
		if _, ok := wantLinks[l.ID]; ok {
			wantLinks[l.ID] = true
		}
	}
	for id, seen := range wantLinks {
		if !seen {
			t.Errorf("expected link %q in DocLinks, got %+v", id, links)
		}
	}
	if wc := DocWordCount(parsed.Blocks); wc < 20 {
		t.Fatalf("unexpected low word count: %d", wc)
	}
	if sc := DocSlideCount(parsed.Blocks); sc != 2 {
		t.Fatalf("DocSlideCount=%d want 2", sc)
	}
	if outline := DocOutline(parsed.Blocks); len(outline) != 5 {
		t.Fatalf("DocOutline len=%d want 5", len(outline))
	}
	if excerpt := DocExtractExcerpt(parsed.Blocks, 40); excerpt == "" {
		t.Fatalf("DocExtractExcerpt should be non-empty")
	}
	view := DocToView("note-1", "Title", &parsed)
	if view.SlideCount != 2 || view.AnnotationSummary == nil || view.AnnotationSummary.Total != 1 {
		t.Fatalf("unexpected DocView: %+v", view)
	}
}

func TestDocTitleEchoBlockID(t *testing.T) {
	title := "研发与人事协同总纲：网关高可用与 Q4 入职"
	got := DocTitleEchoBlockID(title, []protocol.DocBlock{testH1("h", "研发与人事协同总纲：网关高可用改造与 Q4 入职规范")})
	if got == nil || *got != "h" {
		t.Fatalf("expected echo 'h', got %v", got)
	}
	got2 := DocTitleEchoBlockID("Release plan", []protocol.DocBlock{testH1("h", "**Release** plan")})
	if got2 == nil || *got2 != "h" {
		t.Fatalf("expected echo 'h' for bold title, got %v", got2)
	}
	if DocTitleEchoBlockID(title, []protocol.DocBlock{testH1("h", "本周目标")}) != nil {
		t.Fatalf("unrelated heading should not match echo")
	}
	if DocTitleEchoBlockID("", []protocol.DocBlock{testH1("h", "Anything")}) != nil {
		t.Fatalf("empty title should not match echo")
	}
}

func TestMarkdownRoundtripTableNestedListsToggleColumnsMediaCompare(t *testing.T) {
	// Table with escaped pipes, code spans, <br>, and alignments
	tableMD := strings.Join([]string{
		`| **Step** | ` + "`Pipe \\| Code`" + ` | **Details** |`,
		`| :--- | :---: | ---: |`,
		`| **1. Smoke** | ` + "`a | b`" + ` | line one<br>line two |`,
	}, "\n")
	blocks := MarkdownToBlocks(tableMD)
	if len(blocks) != 1 || blocks[0].Kind.Type != protocol.BlockKindTypeTable {
		t.Fatalf("expected 1 table block, got %+v", blocks)
	}
	tbl := blocks[0].Kind.Table
	if tbl.Headers[1] != "`Pipe | Code`" || tbl.Rows[0][2] != "line one\nline two" {
		t.Fatalf("unexpected table parse: %+v", tbl)
	}
	again := MarkdownToBlocks(BlocksToMarkdown(blocks))
	if !docBlocksEqualJSON(blocks[0], again[0]) {
		t.Fatalf("table roundtrip mismatch")
	}

	// Nested lists
	listMD := "- a\n  - b\n    - c\n- d\n\n1. one\n   1. inner\n2. two\n\n- [ ] task\n  - [x] sub task"
	listBlocks := MarkdownToBlocks(listMD)
	if len(listBlocks) != 5 {
		t.Fatalf("expected 5 top-level list blocks, got %d", len(listBlocks))
	}
	exportedList := BlocksToMarkdown(listBlocks)
	wantList := "- a\n  - b\n    - c\n- d\n1. one\n   1. inner\n2. two\n- [ ] task\n  - [x] sub task"
	if exportedList != wantList {
		t.Fatalf("list markdown mismatch:\ngot:\n%s\nwant:\n%s", exportedList, wantList)
	}

	// Toggle
	toggle := testBlk("t", protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: "More"}},
		testProse("p", "Body"),
		testBlk("l", protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: "item"}}),
	)
	toggle.Collapsed = boolPtr(true)
	toggleMD := BlocksToMarkdown([]protocol.DocBlock{toggle})
	wantToggle := "<details>\n<summary>More</summary>\n\nBody\n\n- item\n</details>"
	if toggleMD != wantToggle {
		t.Fatalf("toggle md mismatch:\ngot:\n%s\nwant:\n%s", toggleMD, wantToggle)
	}
	toggleBack := MarkdownToBlocks(toggleMD)
	if len(toggleBack) != 1 || toggleBack[0].Collapsed == nil || !*toggleBack[0].Collapsed {
		t.Fatalf("toggle roundtrip failed: %+v", toggleBack)
	}

	// Columns with fenced code containing ":::"
	r1 := protocol.JsNumber(1.0)
	r2 := protocol.JsNumber(2.5)
	cols := testBlk("cols1", protocol.BlockKind{Type: protocol.BlockKindTypeColumns},
		testBlk("c1", protocol.BlockKind{Type: protocol.BlockKindTypeColumn, Column: &protocol.BlockColumn{WidthRatio: &r1}}, testProse("p1", "Left")),
		testBlk("c2", protocol.BlockKind{Type: protocol.BlockKindTypeColumn, Column: &protocol.BlockColumn{WidthRatio: &r2}},
			testProse("p2", "Right"),
			testBlk("k1", protocol.BlockKind{Type: protocol.BlockKindTypeCode, Code: &protocol.BlockCode{Language: strPtr("rust"), Code: `let x = ":::";`}}),
		),
	)
	colsMD := BlocksToMarkdown([]protocol.DocBlock{cols})
	if !strings.Contains(colsMD, "::: column width=1") || !strings.Contains(colsMD, "::: column width=2.5") {
		t.Fatalf("columns markdown missing width ratios:\n%s", colsMD)
	}
	colsBack := MarkdownToBlocks(colsMD)
	if len(colsBack) != 1 || colsBack[0].Kind.Type != protocol.BlockKindTypeColumns || colsBack[0].Children == nil || len(*colsBack[0].Children) != 2 {
		t.Fatalf("columns roundtrip failed: %+v", colsBack)
	}
	rightKids := *(*colsBack[0].Children)[1].Children
	if len(rightKids) != 2 || rightKids[1].Kind.Code == nil || rightKids[1].Kind.Code.Code != `let x = ":::";` {
		t.Fatalf("fenced ::: inside column corrupted: %+v", rightKids)
	}

	// Standalone images and compare blocks
	imgCompareMD := "Intro text\n![Before capture](/api/v1/attachment/att_1)\n![](asset/hero.png \"Hero\")\n\n![[note:n_embed]]\n\n```compare\n{\"title\":\"Card Spacing\",\"before\":{\"url\":\"asset/before.png\",\"label\":\"Before\"},\"after\":{\"attachment\":\"att_after\",\"label\":\"After\"}}\n```\n\n<!-- compare:Header Audit (Old vs New) -->\n"
	icBlocks := MarkdownToBlocks(imgCompareMD)
	if len(icBlocks) != 6 {
		t.Fatalf("expected 6 blocks, got %d", len(icBlocks))
	}
	if icBlocks[1].Kind.Media == nil || icBlocks[1].Kind.Media.Src != "/api/v1/attachment/att_1" {
		t.Fatalf("standalone image 1 mismatch: %+v", icBlocks[1])
	}
	if icBlocks[3].Kind.Type != protocol.BlockKindTypeProse {
		t.Fatalf("wikilink embed should stay prose, got %s", icBlocks[3].Kind.Type)
	}
	if icBlocks[4].Kind.Compare == nil || icBlocks[4].Kind.Compare.AfterAsset != "/api/v1/attachment/att_after" {
		t.Fatalf("compare fence mismatch: %+v", icBlocks[4])
	}
	if icBlocks[5].Kind.Compare == nil || icBlocks[5].Kind.Compare.BeforeLabel != "Old" || icBlocks[5].Kind.Compare.AfterLabel != "New" {
		t.Fatalf("compare comment mismatch: %+v", icBlocks[5])
	}
}

func TestNormalizeValidateSanitizeAndAppend(t *testing.T) {
	dirtySvg := `<svg viewBox="0 0 20 20" onload="alert(1)"><script>evil()</script><foreignObject>bad</foreignObject><a href="javascript:alert(2)"><rect onclick="x()" width="10" height="10"/></a></svg>`
	clean := SanitizeDocSvgMarkup(dirtySvg)
	if strings.Contains(clean, "<script") || strings.Contains(clean, "foreignObject") || strings.Contains(clean, "onload") || strings.Contains(clean, "onclick") || strings.Contains(clean, "javascript:") {
		t.Fatalf("SanitizeDocSvgMarkup leaked unsafe content: %s", clean)
	}
	if !strings.Contains(clean, "<rect") {
		t.Fatalf("SanitizeDocSvgMarkup stripped safe rect: %s", clean)
	}

	emptyKids := []protocol.DocBlock{}
	rawBlocks := []protocol.DocBlock{
		{ID: "", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 9, Text: "Big"}}, Children: &emptyKids},
		{ID: "b1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeSvgArtifact, SvgArtifact: &protocol.BlockSvgArtifact{SvgMarkup: dirtySvg}}},
		{ID: "b1", Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: "dup id"}}},
	}
	norm := NormalizeDocBlocks(rawBlocks)
	if err := ValidateDocBlocks(norm); err != nil {
		t.Fatalf("normalized blocks should validate cleanly: %v", err)
	}
	if norm[0].Kind.Heading.Level != 6 || norm[0].Children != nil {
		t.Fatalf("heading clamp / empty children cleanup failed: %+v", norm[0])
	}
	if strings.Contains(norm[1].Kind.SvgArtifact.SvgMarkup, "<script") {
		t.Fatalf("NormalizeDocBlocks did not sanitize svgArtifact")
	}
	if norm[1].ID == norm[2].ID {
		t.Fatalf("duplicate IDs were not deduplicated: %s", norm[1].ID)
	}

	// Validation catches errors
	if err := ValidateDocBlocks([]protocol.DocBlock{testProse("dup", "a"), testProse("dup", "b")}); err == nil {
		t.Fatalf("expected duplicate ID validation error")
	}
	if err := ValidateDocBlocks([]protocol.DocBlock{testBlk("cols", protocol.BlockKind{Type: protocol.BlockKindTypeColumns}, testProse("p", "not a column"))}); err == nil {
		t.Fatalf("expected non-column child validation error")
	}

	// AppendDocBlock inside nested tree & dedup ID
	doc := DocDocument{Version: 1, Blocks: []protocol.DocBlock{testProse("a", "one"), testProse("b", "two")}}
	AppendDocBlock(&doc, testProse("a", "inserted"), strPtr("a"))
	if len(doc.Blocks) != 3 || doc.Blocks[1].ID != "a_2" {
		t.Fatalf("AppendDocBlock failed: %+v", doc.Blocks)
	}

	// Ordinals
	n := func(id string) protocol.DocBlock {
		return testBlk(id, protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: id}})
	}
	ords := BlockListOrdinals([]protocol.DocBlock{n("a"), n("b"), testProse("p", "break"), n("c"), n("d"), n("e")})
	wantOrds := []uint32{1, 2, 0, 1, 2, 3}
	for i := range wantOrds {
		if ords[i] != wantOrds[i] {
			t.Fatalf("BlockListOrdinals[%d]=%d want %d", i, ords[i], wantOrds[i])
		}
	}
}

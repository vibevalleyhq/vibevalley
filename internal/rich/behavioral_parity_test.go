package rich

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func TestIssueChipStatusTonesAndPaletteColors(t *testing.T) {
	p := components.LightPalette
	cases := []struct {
		status protocol.IssueStatus
		want   protocol.IssueStatusTone
	}{
		{protocol.IssueStatusTodo, protocol.IssueStatusToneMuted},
		{protocol.IssueStatusInProgress, protocol.IssueStatusToneWater},
		{protocol.IssueStatusInReview, protocol.IssueStatusToneWheat},
		{protocol.IssueStatusDone, protocol.IssueStatusToneLeaf},
		{protocol.IssueStatus("unknown"), protocol.IssueStatusToneFaint},
	}
	for _, tc := range cases {
		got := IssueStatusToneOf(tc.status)
		if got != tc.want {
			t.Errorf("IssueStatusToneOf(%q) = %q, want %q", tc.status, got, tc.want)
		}
		col := IssueStatusColor(got, p)
		if col.A == 0 {
			t.Errorf("IssueStatusColor(%q) returned transparent color", got)
		}
	}
}

func TestIssueChipGlobalDirectoryRevisionAndLookup(t *testing.T) {
	rev1 := SetIssueDirectory([]protocol.Issue{
		{Number: 101, Title: "Auth refresh", Status: protocol.IssueStatusInReview},
		{Number: 102, Title: "Cache eviction", Status: protocol.IssueStatusDone},
	})
	if IssueDirectoryRevision() != rev1 {
		t.Fatalf("expected revision %d, got %d", rev1, IssueDirectoryRevision())
	}
	chip, ok := LookupIssueChip(101)
	if !ok || chip.Title != "Auth refresh" || chip.Status != protocol.IssueStatusInReview {
		t.Fatalf("unexpected global lookup #101: %+v ok=%v", chip, ok)
	}
	if _, ok := LookupIssueChip(9999); ok {
		t.Fatalf("expected #9999 missing")
	}
	rev2 := SetIssueDirectory(nil)
	if rev2 <= rev1 {
		t.Fatalf("clearing directory should advance revision: %d <= %d", rev2, rev1)
	}
}

func TestIssueChipBoundaryTruncationCJKAndASCII(t *testing.T) {
	exact := strings.Repeat("a", ShortTitleChars)
	if got := (IssueChip{Title: exact}).ShortTitle(); got != exact {
		t.Fatalf("exact length should not truncate: got %q", got)
	}
	over := strings.Repeat("b", ShortTitleChars+1)
	gotOver := (IssueChip{Title: over}).ShortTitle()
	if !strings.HasSuffix(gotOver, "…") || len([]rune(gotOver)) != ShortTitleChars+1 {
		t.Fatalf("unexpected ASCII truncation: %q (runes=%d)", gotOver, len([]rune(gotOver)))
	}
	if got := (IssueChip{Title: "   "}).ShortTitle(); got != "" {
		t.Fatalf("whitespace-only title should trim to empty, got %q", got)
	}
}

func TestFilePreviewKindFromExtensionAndBadges(t *testing.T) {
	cases := []struct {
		ext   string
		kind  FilePreviewKind
		badge string
	}{
		{".PNG", FilePreviewImage, "IMG"},
		{"webp", FilePreviewImage, "IMG"},
		{".go", FilePreviewCode, "CODE"},
		{"tsx", FilePreviewCode, "CODE"},
		{"mp3", FilePreviewAudio, "AUDIO"},
		{".mov", FilePreviewVideo, "VIDEO"},
		{"PDF", FilePreviewDocument, "PDF"},
		{"bin", FilePreviewOther, "FILE"},
		{"", FilePreviewOther, "FILE"},
	}
	for _, tc := range cases {
		k := FilePreviewKindFromExtension(tc.ext)
		if k != tc.kind || k.BadgeLabel() != tc.badge {
			t.Errorf("ext %q -> kind=%v badge=%q, want kind=%v badge=%q", tc.ext, k, k.BadgeLabel(), tc.kind, tc.badge)
		}
	}
}

func TestFileLinkParseURLSchemesAndRejections(t *testing.T) {
	u, ok := ParseFileURL("file:///tmp/dir/hello%20world.go#L5")
	if !ok || u.Path != "/tmp/dir/hello world.go" || u.LineStart == nil || *u.LineStart != 5 || u.LineEnd != nil {
		t.Fatalf("unexpected ParseFileURL single line: %+v ok=%v", u, ok)
	}
	if u.LineBadge() != "L5" || u.DefaultInlineLabel() != "hello world.go (L5)" {
		t.Fatalf("unexpected badge/label: %q / %q", u.LineBadge(), u.DefaultInlineLabel())
	}

	u2, ok := ParseFileURL("file://LOCALHOST/var/log/app.log")
	if !ok || u2.Path != "/var/log/app.log" || u2.LineStart != nil {
		t.Fatalf("unexpected localhost URL: %+v ok=%v", u2, ok)
	}

	for _, bad := range []string{
		"",
		"http://example.com/file.go",
		"file://remotehost/etc/passwd",
		"file://",
		"javascript:alert(1)",
	} {
		if got, ok := ParseFileURL(bad); ok {
			t.Errorf("ParseFileURL(%q) should fail, got %+v", bad, got)
		}
	}
}

func TestFileLinkParseFilePathRefAndLineBadges(t *testing.T) {
	ref, ok := ParseFilePathRef("crates/server/src/main.rs#L10-L20")
	if !ok || ref.Path != "crates/server/src/main.rs" || ref.LineBadge() != "L10–20" {
		t.Fatalf("unexpected hash range ref: %+v ok=%v", ref, ok)
	}

	ref2, ok := ParseFilePathRef("cmd/vibevalley/main.go:42")
	if !ok || ref2.Path != "cmd/vibevalley/main.go" || ref2.LineBadge() != "L42" || ref2.Col != nil {
		t.Fatalf("unexpected colon line ref: %+v ok=%v", ref2, ok)
	}

	// Equal start and end should render single line badge "L10".
	l10 := uint32(10)
	same := ParsedFileURL{Path: "/a/b.go", LineStart: &l10, LineEnd: &l10}
	if same.LineBadge() != "L10" {
		t.Fatalf("same start/end LineBadge = %q, want L10", same.LineBadge())
	}
}

func TestFileLinkSplitTrailingPunctBalancedParens(t *testing.T) {
	cases := []struct {
		in        string
		wantURL   string
		wantPunct string
	}{
		{"file:///tmp/doc.md.", "file:///tmp/doc.md", "."},
		{"file:///tmp/doc.md),", "file:///tmp/doc.md", "),"},
		{"file:///tmp/fn(1).go!", "file:///tmp/fn(1).go", "!"},
		{"file:///tmp/arr[0].rs；", "file:///tmp/arr[0].rs", "；"},
		{"file:///tmp/clean.go", "file:///tmp/clean.go", ""},
	}
	for _, tc := range cases {
		u, p := SplitTrailingURLPunct(tc.in)
		if u != tc.wantURL || p != tc.wantPunct {
			t.Errorf("SplitTrailingURLPunct(%q) = (%q, %q), want (%q, %q)", tc.in, u, p, tc.wantURL, tc.wantPunct)
		}
	}
}

func TestFileLinkShortDirHomeAndTruncation(t *testing.T) {
	home := os.Getenv("HOME")
	if home != "" {
		p := ParsedFileURL{Path: filepath.Join(home, "projects", "vv", "main.go")}
		short := p.ShortDir()
		if !strings.HasPrefix(short, "~") {
			t.Fatalf("expected ShortDir to collapse HOME to ~, got %q", short)
		}
	}
	deep := ParsedFileURL{Path: "/a/very/deep/nested/directory/structure/that/exceeds/forty/six/characters/file.go"}
	if got := deep.ShortDir(); len([]rune(got)) > 46 {
		t.Fatalf("ShortDir exceeded 46 runes: %q (%d)", got, len([]rune(got)))
	}
	rootFile := ParsedFileURL{Path: "file.go"}
	if got := rootFile.ShortDir(); got != "" {
		t.Fatalf("bare filename ShortDir = %q, want empty", got)
	}
}

func TestFileLinkClampPreviewSizeBoundsAndAspect(t *testing.T) {
	w, h := ClampPreviewSize(0, 0, false)
	if w < minPreviewW || h < minPreviewH {
		t.Fatalf("missing natural size should clamp to non-zero fallback: (%v, %v)", w, h)
	}
	w, h = ClampPreviewSize(4000, 1000, true)
	if w > maxPreviewW || h > maxPreviewH || h < minPreviewH {
		t.Fatalf("wide image out of bounds: (%v, %v)", w, h)
	}
	w, h = ClampPreviewSize(500, 3000, true)
	if w > maxPreviewW || h > maxPreviewH || w < minPreviewW {
		t.Fatalf("tall image out of bounds: (%v, %v)", w, h)
	}
}

func TestFileLinkInspectImageDimensionsAndBinaryFallback(t *testing.T) {
	dir := t.TempDir()
	// Valid PNG
	var buf bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, 64, 32))
	im.Set(1, 1, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	pngPath := filepath.Join(dir, "card.png")
	if err := os.WriteFile(pngPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	w, h, ok := ReadLocalImageDimensions(pngPath)
	if !ok || w != 64 || h != 32 {
		t.Fatalf("ReadLocalImageDimensions = (%v,%v,%v), want (64,32,true)", w, h, ok)
	}

	// Binary non-UTF8 blob falls back to SnapshotFile (not text snippet).
	binPath := filepath.Join(dir, "blob.dat")
	if err := os.WriteFile(binPath, []byte{0x00, 0xFF, 0xFE, 0x01, 0x02}, 0o600); err != nil {
		t.Fatal(err)
	}
	snap := InspectFilePreview(ParsedFileURL{Path: binPath, Kind: FilePreviewOther})
	if snap.Kind != SnapshotFile || snap.Bytes != 5 {
		t.Fatalf("expected SnapshotFile with 5 bytes, got %+v", snap)
	}
}

func TestFileLinkFormatBytesUnits(t *testing.T) {
	cases := []struct {
		n    uint64
		want string
	}{
		{0, "0 B"},
		{512, "512 B"},
		{1024, "1.0 KB"},
		{1536 * 1024, "1.5 MB"},
	}
	for _, tc := range cases {
		if got := FormatBytes(tc.n); got != tc.want {
			t.Errorf("FormatBytes(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestScanInlineEntitiesMentionsOffAndBoundaries(t *testing.T) {
	// With mentions=false, @alice stays plain text while #15 still parses.
	toks := ScanInlineEntities("Ping @alice about #15 and email foo@bar.com and anchor foo#99", false)
	var issues []uint32
	var mentions []string
	for _, tk := range toks {
		switch tk.Kind {
		case InlineEntityIssue:
			issues = append(issues, tk.IssueNumber)
		case InlineEntityMention:
			mentions = append(mentions, tk.MentionName)
		}
	}
	if len(issues) != 1 || issues[0] != 15 {
		t.Fatalf("expected only issue #15 (not foo#99), got %v", issues)
	}
	if len(mentions) != 0 {
		t.Fatalf("expected no mentions when mentions=false, got %v", mentions)
	}

	// With mentions=true, email foo@bar.com is NOT matched as a mention.
	toksOn := ScanInlineEntities("Contact foo@bar.com or @user:lucas", true)
	var found []string
	for _, tk := range toksOn {
		if tk.Kind == InlineEntityMention {
			found = append(found, tk.MentionName)
		}
	}
	if len(found) != 1 || found[0] != "user:lucas" {
		t.Fatalf("expected only @user:lucas, got %v", found)
	}
}

func TestScanInlineEntitiesAdjacentCJKPunctuation(t *testing.T) {
	toks := ScanInlineEntities("（#42），@agent:codex。请看", true)
	var gotIssue uint32
	var gotMention string
	for _, tk := range toks {
		if tk.Kind == InlineEntityIssue {
			gotIssue = tk.IssueNumber
		}
		if tk.Kind == InlineEntityMention {
			gotMention = tk.MentionName
		}
	}
	if gotIssue != 42 || gotMention != "agent:codex" {
		t.Fatalf("CJK boundary scan failed: issue=%d mention=%q toks=%+v", gotIssue, gotMention, toks)
	}
}

func TestScanInlineEntitiesNoteWikilinkEdgeCases(t *testing.T) {
	if id, label, ok := ParseNoteAttrs("  doc_1  ", "  "); !ok || id != "doc_1" || label != "doc_1" {
		t.Fatalf("ParseNoteAttrs blank alias = (%q, %q, %v)", id, label, ok)
	}
	if _, _, ok := ParseNoteAttrs("   ", "Alias"); ok {
		t.Fatalf("expected empty note id to fail ParseNoteAttrs")
	}

	toks := ScanInlineEntities("Compare [[note:n1]] and [[note:n2|Design Spec]]", true)
	var notes []InlineEntityToken
	for _, tk := range toks {
		if tk.Kind == InlineEntityNote {
			notes = append(notes, tk)
		}
	}
	if len(notes) != 2 || notes[0].NoteLabel != "n1" || notes[1].NoteLabel != "Design Spec" {
		t.Fatalf("unexpected note wikilinks: %+v", notes)
	}
}

func TestScanInlineEntitiesFileURLInsideSentence(t *testing.T) {
	toks := ScanInlineEntities("Opened (file:///tmp/app.go:88).", true)
	var fileTok *InlineEntityToken
	for i := range toks {
		if toks[i].Kind == InlineEntityFileLink {
			fileTok = &toks[i]
		}
	}
	if fileTok == nil || fileTok.FileURL == nil || fileTok.FileURL.Path != "/tmp/app.go" || *fileTok.FileURL.LineStart != 88 {
		t.Fatalf("expected clean file URL without trailing )., got %+v", toks)
	}
}

func TestParseInlineSpansMarksHardBreakAndLinks(t *testing.T) {
	spans := ParseInlineSpans("*italic* `code` [docs](https://vibevalley.dev)  \nnext")
	var sawItalic, sawCode, sawLink, sawBreak bool
	for _, sp := range spans {
		if sp.Kind == "hardBreak" {
			sawBreak = true
		}
		for _, m := range sp.Marks {
			if m.Kind == "italic" && sp.Text == "italic" {
				sawItalic = true
			}
			if m.Kind == "code" && sp.Text == "code" {
				sawCode = true
			}
			if m.Kind == "link" && m.Href == "https://vibevalley.dev" {
				sawLink = true
			}
		}
	}
	if !sawItalic || !sawCode || !sawLink || !sawBreak {
		t.Fatalf("missing expected inline span features: italic=%v code=%v link=%v break=%v spans=%+v",
			sawItalic, sawCode, sawLink, sawBreak, spans)
	}
}

func TestAttachmentExtractIDAndSplitOutsideCodeFences(t *testing.T) {
	if id, ok := ExtractAttachmentID("/api/v1/attachment/att_xyz"); !ok || id != "att_xyz" {
		t.Fatalf("relative attachment id failed: %q %v", id, ok)
	}
	if _, ok := ExtractAttachmentID("https://example.com/other/att_xyz"); ok {
		t.Fatalf("non-attachment URL should not match")
	}
	// Inline code backticks should NOT be extracted as images.
	src := "Use `![inline](/api/v1/attachment/att_ignored)` then:\n\n![one](/api/v1/attachment/att_1)\n![two](/api/v1/attachment/att_2)\n\nDone."
	segs := SplitAttachmentImages(src)
	var ids []string
	for _, seg := range segs {
		if seg.Kind == "images" {
			for _, it := range seg.Items {
				ids = append(ids, it.ID)
			}
		}
	}
	if len(ids) != 2 || ids[0] != "att_1" || ids[1] != "att_2" {
		t.Fatalf("expected [att_1 att_2], got %v (segs=%+v)", ids, segs)
	}
}

func TestMarkdownTypographyScaleSizes(t *testing.T) {
	if !MarkdownSizeDoc.IsDoc() || MarkdownSizeBase.IsDoc() || MarkdownSizeSm.IsDoc() {
		t.Fatalf("IsDoc classification broken")
	}
	if MarkdownSizeSm.BodyPt() >= MarkdownSizeBase.BodyPt() || MarkdownSizeBase.BodyPt() >= MarkdownSizeDoc.BodyPt() {
		t.Fatalf("body sizes should increase Sm < Base < Doc")
	}
	for _, sz := range []VvMarkdownSize{MarkdownSizeSm, MarkdownSizeBase, MarkdownSizeDoc} {
		if sz.LineHeightPt() <= sz.BodyPt() || sz.RootGapPt() <= 0 {
			t.Fatalf("invalid metrics for size %v", sz)
		}
		if sz.HeadingPt(1) <= sz.HeadingPt(2) || sz.HeadingPt(2) <= sz.HeadingPt(3) {
			t.Fatalf("heading scale should descend H1 > H2 > H3 for %v", sz)
		}
		if sz.HeadingPt(6) <= 0 {
			t.Fatalf("H6 must be positive")
		}
	}
}

func TestResolveMarkdownImageSrcRemoteFileAndRelative(t *testing.T) {
	if r := ResolveMarkdownImageSrc("   ", ""); r.Kind != ResolvedImageMissing {
		t.Fatalf("blank src should be Missing, got %+v", r)
	}
	for _, remote := range []string{
		"https://example.com/pic.png",
		"http://localhost:8080/a.jpg",
		"data:image/png;base64,AAAA",
		"asset:/icons/app.png",
	} {
		r := ResolveMarkdownImageSrc(remote, "")
		if r.Kind != ResolvedImageRemote || r.URI != remote {
			t.Fatalf("remote src %q -> %+v", remote, r)
		}
	}

	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sub", "hero.png")
	if err := os.MkdirAll(filepath.Dir(imgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, []byte("png"), 0o600); err != nil {
		t.Fatal(err)
	}

	realImgPath, err := filepath.EvalSymlinks(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	rel := ResolveMarkdownImageSrc("sub/hero.png", dir)
	if rel.Kind != ResolvedImageLocalFile || rel.Path != realImgPath {
		t.Fatalf("relative local image failed: %+v want %q", rel, realImgPath)
	}
	abs := ResolveMarkdownImageSrc(imgPath, "")
	if abs.Kind != ResolvedImageLocalFile || abs.Path != realImgPath {
		t.Fatalf("absolute local image failed: %+v want %q", abs, realImgPath)
	}
	fileURL := ResolveMarkdownImageSrc("file://"+imgPath, "")
	if fileURL.Kind != ResolvedImageLocalFile || fileURL.Path != realImgPath {
		t.Fatalf("file:// local image failed: %+v want %q", fileURL, realImgPath)
	}
	miss := ResolveMarkdownImageSrc("sub/does-not-exist.png", dir)
	if miss.Kind != ResolvedImageMissing {
		t.Fatalf("non-existent local image should be Missing, got %+v", miss)
	}
}

func TestParseKpiBlockObjectArrayAndMalformed(t *testing.T) {
	items, ok := ParseKpiBlock(`{"items":[{"label":"Velocity","value":"42","delta":"+12%","tone":"ok"}]}`)
	if !ok || len(items) != 1 || items[0].Label != "Velocity" || items[0].Value != "42" {
		t.Fatalf("object KPI parse failed: %+v ok=%v", items, ok)
	}
	itemsArr, ok := ParseKpiBlock(`[{"label":"Open","value":"3"},{"label":"Closed","value":"9"}]`)
	if !ok || len(itemsArr) != 2 || itemsArr[1].Value != "9" {
		t.Fatalf("array KPI parse failed: %+v ok=%v", itemsArr, ok)
	}
	itemsLines, ok := ParseKpiBlock("- Revenue: $12k\n• 活跃会话：5")
	if !ok || len(itemsLines) != 2 || itemsLines[0].Label != "Revenue" || itemsLines[1].Value != "5" {
		t.Fatalf("line-based KPI parse failed: %+v ok=%v", itemsLines, ok)
	}
	if _, ok := ParseKpiBlock(`   `); ok {
		t.Fatalf("blank KPI should fail")
	}
	if _, ok := ParseKpiBlock(`not json and no colon`); ok {
		t.Fatalf("malformed KPI without colon should fail")
	}
}

func TestParseCalloutBlockVariantsAndEffectiveText(t *testing.T) {
	c, ok := ParseCalloutBlock(`{"tone":"warn","title":"Watch out","body":"Check migrations"}`)
	if !ok || c.Tone != "warn" || c.Title != "Watch out" || c.EffectiveText() != "Check migrations" {
		t.Fatalf("JSON callout parse failed: %+v ok=%v", c, ok)
	}
	c2, ok := ParseCalloutBlock(`{"text":"Primary text","body":"Ignored body"}`)
	if !ok || c2.EffectiveText() != "Primary text" {
		t.Fatalf("EffectiveText should prefer text over body: %+v", c2)
	}
	plain, ok := ParseCalloutBlock("Plain markdown callout note")
	if !ok || plain.EffectiveText() != "Plain markdown callout note" {
		t.Fatalf("plain prose callout fallback failed: %+v ok=%v", plain, ok)
	}
	if _, ok := ParseCalloutBlock("   \n  "); ok {
		t.Fatalf("blank callout should fail")
	}
}

func TestCustomNodeKindRoundTripAndAllowGenUIGate(t *testing.T) {
	allKinds := []CustomNodeKind{
		CustomIssue, CustomMention, CustomNote, CustomFileLink,
		CustomMermaid, CustomCanvas, CustomChart, CustomGenUi,
		CustomWidget, CustomKpi, CustomCallout, CustomLiveFence,
	}
	for _, k := range allKinds {
		name := k.AsName()
		parsed, ok := ParseCustomNodeKind(name)
		if !ok || parsed != k {
			t.Fatalf("round-trip failed for %v (%q) -> (%v, %v)", k, name, parsed, ok)
		}
	}
	if _, ok := ParseCustomNodeKind("vv_unknown"); ok {
		t.Fatalf("unknown custom kind should fail")
	}
	if CustomKindForFenceLanguage("genui", false) != CustomNone {
		t.Fatalf("genui must be disabled when allowGenUI=false")
	}
	if CustomKindForFenceLanguage("widget", false) != CustomNone {
		t.Fatalf("widget must be disabled when allowGenUI=false")
	}
	if CustomKindForFenceLanguage("GENUI", true) != CustomGenUi {
		t.Fatalf("genui should be case-insensitive when allowGenUI=true")
	}
	if CustomKindForFenceLanguage("mermaid", false) != CustomMermaid {
		t.Fatalf("mermaid should remain active even when allowGenUI=false")
	}
}

func TestStreamDocEngineResetConfigureAndIdempotentTick(t *testing.T) {
	eng := NewStreamDocEngine(true, true)
	src := "# Title\n\nFirst paragraph.\n\nSecond paragraph."
	u1 := eng.Update(src, true, true)
	if !u1.DocumentChanged || len(u1.Document.Blocks) < 2 {
		t.Fatalf("expected initial parse change, got %+v", u1)
	}
	bytesAfterFirst := eng.TotalBytesParsed()
	// Identical tick must short-circuit with zero additional bytes parsed.
	u2 := eng.Update(src, true, true)
	if u2.DocumentChanged || eng.TotalBytesParsed() != bytesAfterFirst {
		t.Fatalf("idempotent tick reparsed: changed=%v bytes=%d vs %d", u2.DocumentChanged, eng.TotalBytesParsed(), bytesAfterFirst)
	}
	// Configure with same flags preserves frozen blocks; changing flags resets.
	frozenBefore := eng.FrozenBlockCount()
	eng.Configure(true, true)
	if eng.FrozenBlockCount() != frozenBefore {
		t.Fatalf("no-op Configure should preserve frozen blocks")
	}
	eng.Configure(false, true)
	if eng.FrozenBlockCount() != 0 {
		t.Fatalf("Configure flag change should reset frozen blocks")
	}
}

func TestStreamDocEngineOpenFenceLifecycleAndClosure(t *testing.T) {
	eng := NewStreamDocEngine(true, true)
	openSrc := "Intro\n\n```chart\n{\"kind\":\"bar\""
	u1 := eng.Update(openSrc, true, true)
	if u1.OpenFence == nil {
		t.Fatalf("expected open fence while streaming unclosed chart fence")
	}
	closedSrc := openSrc + "}\n```\n\nAfter."
	u2 := eng.Update(closedSrc, false, true)
	if u2.OpenFence != nil {
		t.Fatalf("expected OpenFence cleared once closed")
	}
	foundChart := false
	for _, b := range u2.Document.Blocks {
		if b.CustomKind == CustomChart {
			foundChart = true
		}
	}
	if !foundChart {
		t.Fatalf("expected CustomChart block after closing fence: %+v", u2.Document.Blocks)
	}
}

func TestVvI18nICUSelectOrdinalPluralAndNested(t *testing.T) {
	tpl := "{gender, select, female {She} male {He} other {They}} finished {rank, selectordinal, one {#st} two {#nd} few {#rd} other {#th}} with {count, plural, =0 {no errors} one {# error} other {# errors}}."
	got1 := FormatMessage(tpl, PStr("gender", "female"), PInt("rank", 1), PInt("count", 0))
	if got1 != "She finished 1st with no errors." {
		t.Fatalf("got1 = %q", got1)
	}
	got2 := FormatMessage(tpl, PStr("gender", "male"), PInt("rank", 2), PInt("count", 1))
	if got2 != "He finished 2nd with 1 error." {
		t.Fatalf("got2 = %q", got2)
	}
	got3 := FormatMessage(tpl, PStr("gender", "nb"), PInt("rank", 13), PInt("count", 4))
	if got3 != "They finished 13th with 4 errors." {
		t.Fatalf("got3 = %q", got3)
	}
}

func TestVvI18nLocaleFallbackChainAndNormalization(t *testing.T) {
	tr := NewVvI18n(
		WithDefaultLocale("zh_CN"),
		WithFallbackChain("en", "zh"),
		WithCatalog("zh", map[string]string{"greet": "你好 {who}", "only.zh": "中文专属"}),
		WithCatalog("en", map[string]string{"greet": "Hello {who}", "only.en": "English only"}),
	)
	if tr.Locale() != "zh" {
		t.Fatalf("expected normalized locale 'zh', got %q", tr.Locale())
	}
	if got := tr.T("greet", PStr("who", "World")); got != "你好 World" {
		t.Fatalf("T(greet) = %q", got)
	}
	if got := tr.Translate("zh-Hans", "only.en"); got != "English only" {
		t.Fatalf("fallback to en failed: %q", got)
	}
	tr.SetLocale("en-GB")
	if tr.Locale() != "en" || tr.T("only.zh") != "中文专属" {
		t.Fatalf("SetLocale/fallback failed: locale=%q text=%q", tr.Locale(), tr.T("only.zh"))
	}
}

func TestWidgetCanvas2DSVGCompilationAndXMLEscaping(t *testing.T) {
	svg := CompileCanvas2DSVG(200, 100, []WidgetCanvasCmd{
		{Op: "rect", X: 10, Y: 10, W: 50, H: 30, Fill: "#4d7a2a"},
		{Op: "circle", X: 80, Y: 50, R: 12, Stroke: "#111", StrokeWidth: new(float32(2))},
		{Op: "line", X1: 0, Y1: 0, X2: 100, Y2: 100, Stroke: "#333"},
		{Op: "text", X: 20, Y: 80, Text: `<script>&"safe"</script>`, Fill: "#222"},
	}, "Inter")
	if !strings.HasPrefix(svg, "<svg ") || !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("invalid SVG wrapper: %s", svg)
	}
	if strings.Contains(svg, "<script>") {
		t.Fatalf("SVG text failed XML escaping: %s", svg)
	}
	if !strings.Contains(svg, "&lt;script&gt;") || !strings.Contains(svg, "<rect") || !strings.Contains(svg, "<circle") {
		t.Fatalf("expected escaped text + rect + circle in SVG: %s", svg)
	}
	if got := WidgetCollabEntryKey("counter"); got != "widget:counter" && !strings.Contains(got, "counter") {
		t.Fatalf("unexpected WidgetCollabEntryKey: %q", got)
	}
}

func TestWidgetFaultMetadataAndActionPayloadDecoding(t *testing.T) {
	f := NewWidgetFault(FaultRuntime, "nil ref").WithLocation(12, 4)
	if f.Kind.BadgeLabel() != "RuntimeError" || !strings.Contains(f.LocationHint(), "12") || !strings.Contains(f.Error(), "nil ref") {
		t.Fatalf("unexpected fault metadata: badge=%q loc=%q err=%q", f.Kind.BadgeLabel(), f.LocationHint(), f.Error())
	}
	th := WidgetThemeForMode(true, true)
	if !th.Dark || !th.ReduceMotion || th.Tokens["page"] == "" {
		t.Fatalf("dark reduced-motion theme mismatch: %+v", th)
	}
	payload := DecodeWidgetActionPayload(json.RawMessage(`{"text":"copied!","href":"https://vibevalley.dev"}`))
	if payload.Text != "copied!" || payload.Href != "https://vibevalley.dev" {
		t.Fatalf("unexpected decoded action payload: %+v", payload)
	}
}

func TestPinyinBoundaryRunesAndMultiReadingDisambiguation(t *testing.T) {
	// Polyphone `长` (zhang/chang) should match both `zhang` and `chang`.
	if !MatchPinyin("成长记录", "chengzhang") || !MatchPinyin("长城", "changcheng") {
		t.Fatalf("polyphone 长 failed disambiguation")
	}
	// Tone-marked query normalization & whitespace tolerance.
	if !MatchPinyin("绿茶", "lǜ chá") {
		t.Fatalf("tone-marked pinyin query failed")
	}
	// Empty text with empty query matches; non-empty query on empty text does not.
	if !MatchPinyin("", "") || MatchPinyin("", "a") {
		t.Fatalf("empty string semantics violated")
	}
}

func TestMarkdownGitHubAlertsHeadlessRender(t *testing.T) {
	p := components.LightPalette
	src := strings.Join([]string{
		"> [!WARNING]",
		"> Database schema will be migrated.",
		"",
		"> [!TIP]",
		"> Run `just check` before pushing.",
	}, "\n")
	tester := myui.NewTester(func() {
		VvMarkdown(p, VvMarkdownProps{
			Source: src,
			Size:   MarkdownSizeBase,
			Width:  560,
		})
	}, 600, 400)
	if !tester.HasText("Database schema will be migrated.") || !tester.HasText("Run") {
		t.Fatalf("expected GitHub alert content rendered, got texts=%v", tester.Texts())
	}
}

package rich

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/markdown"
)

func TestIssueChipTruncationAndDirectoryRevision(t *testing.T) {
	long := IssueChip{
		Status: protocol.IssueStatusTodo,
		Title:  "网关 OAuth2 PKCE 令牌轮换与多租户隔离",
	}
	if got := long.ShortTitle(); got != "网关 OAuth2 PKCE 令牌轮…" {
		t.Fatalf("long ShortTitle = %q", got)
	}
	short := IssueChip{
		Status: protocol.IssueStatusDone,
		Title:  " Fix login ",
	}
	if got := short.ShortTitle(); got != "Fix login" {
		t.Fatalf("short ShortTitle = %q", got)
	}

	dir := NewIssueDirectory()
	iss := protocol.Issue{
		Number: 7,
		Title:  "Fix login timeout",
		Status: protocol.IssueStatusInProgress,
	}
	r1 := dir.Set([]protocol.Issue{iss})
	if r1 != 1 {
		t.Fatalf("expected rev 1, got %d", r1)
	}
	if r2 := dir.Set([]protocol.Issue{iss}); r2 != r1 {
		t.Fatalf("expected unchanged revision %d, got %d", r1, r2)
	}
	chip, ok := dir.Chip(7)
	if !ok || chip.Status != protocol.IssueStatusInProgress || chip.Title != "Fix login timeout" {
		t.Fatalf("unexpected chip lookup: %+v, %v", chip, ok)
	}
	if chip.Tone() != protocol.IssueStatusToneWater {
		t.Fatalf("expected water tone for in_progress, got %q", chip.Tone())
	}
	if _, ok := dir.Chip(8); ok {
		t.Fatalf("expected issue 8 missing")
	}
	if r3 := dir.Set(nil); r3 <= r1 {
		t.Fatalf("expected revision bump after clear, got %d", r3)
	}
}

func TestFileLinkParsingAndDiskInspection(t *testing.T) {
	img, ok := ParseFileURL("file:///Users/demo/my%20shot.png")
	if !ok {
		t.Fatalf("expected image file URL to parse")
	}
	if img.Path != "/Users/demo/my shot.png" || img.Kind != FilePreviewImage || img.FileName() != "my shot.png" {
		t.Fatalf("unexpected parsed image url: %+v", img)
	}

	code, ok := ParseFileURL("file:///Users/demo/src/lib.rs#L12-L24")
	if !ok || code.LineStart == nil || *code.LineStart != 12 || code.LineEnd == nil || *code.LineEnd != 24 {
		t.Fatalf("unexpected parsed hash line range: %+v", code)
	}
	if code.LineBadge() != "L12–24" || code.DefaultInlineLabel() != "lib.rs (L12–24)" {
		t.Fatalf("unexpected badge/label: %q / %q", code.LineBadge(), code.DefaultInlineLabel())
	}

	colon, ok := ParseFileURL("file://localhost/tmp/app.ts:42:7")
	if !ok || colon.Path != "/tmp/app.ts" || colon.LineStart == nil || *colon.LineStart != 42 || colon.Col == nil || *colon.Col != 7 {
		t.Fatalf("unexpected parsed colon ref: %+v", colon)
	}

	win, ok := ParseFileURL("file:///C:/work/main.go:18")
	if !ok || win.Path != "C:/work/main.go" || win.LineStart == nil || *win.LineStart != 18 {
		t.Fatalf("unexpected windows file url: %+v", win)
	}

	if _, ok := ParseFileURL("https://example.com/a.png"); ok {
		t.Fatalf("expected https URL to be rejected by ParseFileURL")
	}
	if _, ok := ParseFileURL("file://relative/path.png"); ok {
		t.Fatalf("expected relative file URL to be rejected")
	}

	relRef, ok := ParseFilePathRef("internal/rich/markdown.go:99:3")
	if !ok || relRef.Path != "internal/rich/markdown.go" || *relRef.LineStart != 99 || *relRef.Col != 3 {
		t.Fatalf("unexpected ParseFilePathRef: %+v", relRef)
	}

	u1, p1 := SplitTrailingURLPunct("file:///tmp/preview.png。")
	if u1 != "file:///tmp/preview.png" || p1 != "。" {
		t.Fatalf("SplitTrailingURLPunct CJK punct = (%q, %q)", u1, p1)
	}
	u2, p2 := SplitTrailingURLPunct("file:///tmp/a(1).png,")
	if u2 != "file:///tmp/a(1).png" || p2 != "," {
		t.Fatalf("SplitTrailingURLPunct balanced parens = (%q, %q)", u2, p2)
	}

	w, h := ClampPreviewSize(960, 540, true)
	if w != 288 || h != 162 {
		t.Fatalf("ClampPreviewSize(960,540) = (%v,%v), want (288,162)", w, h)
	}
	w, h = ClampPreviewSize(120, 80, true)
	if w != 120 || h != 80 {
		t.Fatalf("ClampPreviewSize(120,80) = (%v,%v), want (120,80)", w, h)
	}

	// Real temp directory with text file and PNG image.
	tmpDir := t.TempDir()
	rsPath := filepath.Join(tmpDir, "demo.rs")
	if err := os.WriteFile(rsPath, []byte("line1\nline2\nline3\nline4\nline5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l3, l4 := uint32(3), uint32(4)
	snap := InspectFilePreview(ParsedFileURL{Path: rsPath, LineStart: &l3, LineEnd: &l4, Kind: FilePreviewCode})
	if snap.Kind != SnapshotTextSnippet || snap.Ext != "rs" || len(snap.Lines) < 3 {
		t.Fatalf("unexpected text snippet snapshot: %+v", snap)
	}
	var sawHi3, sawHi4, sawPlain2 bool
	for _, ln := range snap.Lines {
		if ln.Number == 3 && ln.Text == "line3" && ln.Highlighted {
			sawHi3 = true
		}
		if ln.Number == 4 && ln.Text == "line4" && ln.Highlighted {
			sawHi4 = true
		}
		if ln.Number == 2 && ln.Text == "line2" && !ln.Highlighted {
			sawPlain2 = true
		}
	}
	if !sawHi3 || !sawHi4 || !sawPlain2 {
		t.Fatalf("unexpected snippet highlights: %+v", snap.Lines)
	}

	// Real 40x24 PNG header probe.
	var pngBuf bytes.Buffer
	imgRGBA := image.NewRGBA(image.Rect(0, 0, 40, 24))
	imgRGBA.Set(0, 0, color.RGBA{R: 77, G: 122, B: 42, A: 255})
	if err := png.Encode(&pngBuf, imgRGBA); err != nil {
		t.Fatal(err)
	}
	pngPath := filepath.Join(tmpDir, "tiny.png")
	if err := os.WriteFile(pngPath, pngBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	imgSnap := InspectFilePreview(ParsedFileURL{Path: pngPath, Kind: FilePreviewImage})
	if imgSnap.Kind != SnapshotImage || !imgSnap.HasNatural || imgSnap.NaturalWidth != 40 || imgSnap.NaturalHeight != 24 {
		t.Fatalf("unexpected image snapshot: %+v", imgSnap)
	}

	dirSnap := InspectFilePreview(ParsedFileURL{Path: tmpDir})
	if dirSnap.Kind != SnapshotDirectory || dirSnap.DirEntries != 2 {
		t.Fatalf("unexpected dir snapshot: %+v", dirSnap)
	}

	missSnap := InspectFilePreview(ParsedFileURL{Path: filepath.Join(tmpDir, "missing.txt")})
	if missSnap.Kind != SnapshotMissing {
		t.Fatalf("expected SnapshotMissing, got %+v", missSnap)
	}
}

func TestInlineSpansAttachmentsAndEntities(t *testing.T) {
	spans := ParseInlineSpans("See **bold** and [[note:n1|Architecture]] and #42")
	var sawBold, sawNote, sawIssue bool
	for _, sp := range spans {
		if sp.Kind == "text" && sp.Text == "bold" && len(sp.Marks) > 0 && sp.Marks[0].Kind == "bold" {
			sawBold = true
		}
		if sp.Kind == "ref" && sp.Target != nil && sp.Target.Kind == "note" && sp.Target.ID == "n1" && sp.Target.Label == "Architecture" {
			sawNote = true
		}
		if sp.Kind == "ref" && sp.Target != nil && sp.Target.Kind == "issueNumber" && sp.Target.ID == "42" {
			sawIssue = true
		}
	}
	if !sawBold || !sawNote || !sawIssue {
		t.Fatalf("unexpected ParseInlineSpans output: %+v", spans)
	}

	toks := ScanInlineEntities("Check #12 with @agent:laozhou and [[note:doc1|Spec]] plus file:///tmp/a.go:9。", true)
	var kinds []InlineEntityKind
	for _, tk := range toks {
		if tk.Kind != InlineEntityText {
			kinds = append(kinds, tk.Kind)
		}
	}
	if len(kinds) != 4 || kinds[0] != InlineEntityIssue || kinds[1] != InlineEntityMention || kinds[2] != InlineEntityNote || kinds[3] != InlineEntityFileLink {
		t.Fatalf("unexpected entity tokens: %+v", toks)
	}

	// Attachment extraction & splitting.
	if id, ok := ExtractAttachmentID("https://localhost:3000/api/v1/attachment/att_123?w=400"); !ok || id != "att_123" {
		t.Fatalf("ExtractAttachmentID failed: id=%q ok=%v", id, ok)
	}
	segs := SplitAttachmentImages("Hello\n\n![Shot](/api/v1/attachment/att_1)\n\n```\n![Ignored](/api/v1/attachment/att_2)\n```")
	var imageCount int
	for _, s := range segs {
		if s.Kind == "images" {
			imageCount += len(s.Items)
		}
	}
	if imageCount != 1 {
		t.Fatalf("expected exactly 1 attachment image outside code fence, got %+v", segs)
	}
}

func TestStreamDocEngineLinearAndDeferredRefs(t *testing.T) {
	docText := strings.Join([]string{
		"# Streaming Test",
		"",
		"Intro paragraph with **bold** and #42.",
		"",
		"```mermaid",
		"flowchart LR",
		"  A[Start] --> B[End]",
		"```",
		"",
		"Second paragraph after closed mermaid fence.",
		"",
		"```go",
		"func main() {}",
		"```",
		"",
		"- Item 1",
		"- Item 2",
		"",
		"Final paragraph.",
		"",
	}, "\n")

	eng := NewStreamDocEngine(true, true)
	sawLiveFence := false
	sawFrozenMermaid := false

	for pos := 0; pos < len(docText); {
		next := min(pos+17, len(docText))
		upd := eng.Update(docText[:next], true, true)
		if upd.OpenFence != nil {
			sawLiveFence = true
		}
		if next > strings.Index(docText, "Second paragraph") {
			for _, b := range upd.Document.Blocks {
				if b.CustomKind == CustomMermaid && b.Frozen {
					sawFrozenMermaid = true
				}
			}
		}
		pos = next
	}

	finalUpd := eng.Update(docText, false, true)
	refDoc := markdown.Parse(docText)
	if len(finalUpd.Document.Blocks) != len(refDoc.Blocks) {
		t.Fatalf("final block count %d != full parse %d", len(finalUpd.Document.Blocks), len(refDoc.Blocks))
	}
	if !sawLiveFence {
		t.Fatalf("expected live fence slot while streaming")
	}
	if !sawFrozenMermaid {
		t.Fatalf("expected closed mermaid fence to freeze before stream end")
	}
	if eng.TotalBytesParsed() >= len(docText)*6 {
		t.Fatalf("expected linear parsed bytes, got %d vs len %d", eng.TotalBytesParsed(), len(docText))
	}

	// Deferred reference link equivalence.
	refText := "See [VibeValley][vv] for details.\n\nMiddle paragraph.\n\n[vv]: https://vibevalley.dev\n"
	eng2 := NewStreamDocEngine(true, true)
	_ = eng2.Update(refText[:40], true, true)
	final2 := eng2.Update(refText, false, true)
	if len(final2.Document.Blocks) == 0 || final2.Document.Blocks[0].Block.Kind != markdown.BlockParagraph {
		t.Fatalf("unexpected deferred ref final blocks: %+v", final2.Document.Blocks)
	}
	foundLink := false
	for _, in := range final2.Document.Blocks[0].Block.Inlines {
		if in.Kind == markdown.InlineLink && in.URL == "https://vibevalley.dev" {
			foundLink = true
		}
	}
	if !foundLink {
		t.Fatalf("expected deferred reference link resolved on final flush: %+v", final2.Document.Blocks[0].Block.Inlines)
	}
}

func TestVvI18nResolutionInterpolationAndCoreLocales(t *testing.T) {
	i18n := NewVvI18n(
		WithDefaultLocale("en"),
		WithLocaleDir(filepath.Join("..", "core", "locales")),
		WithCatalog("zh", map[string]string{
			"custom.onlyZh": "仅中文：{name}",
		}),
		WithCatalog("en", map[string]string{
			"custom.items": "{n, plural, one {# item} other {# items}}",
		}),
	)

	if got := i18n.Translate("en", "custom.items", PInt("n", 1)); got != "1 item" {
		t.Fatalf("en singular plural = %q, want '1 item'", got)
	}
	if got := i18n.Translate("en", "custom.items", PInt("n", 5)); got != "5 items" {
		t.Fatalf("en plural = %q, want '5 items'", got)
	}
	if got := i18n.Translate("en", "web.base.rich.lines", PInt("n", 5)); got != "5 lines" {
		t.Fatalf("en core locale web.base.rich.lines = %q, want '5 lines'", got)
	}
	if got := i18n.Translate("zh", "web.base.rich.lines", PInt("n", 5)); got != "5 行" {
		t.Fatalf("zh lines = %q, want '5 行'", got)
	}
	// Fallback from en -> zh when key only exists in zh.
	if got := i18n.Translate("en", "custom.onlyZh", PStr("name", "Vibe")); got != "仅中文：Vibe" {
		t.Fatalf("fallback en->zh = %q", got)
	}
	// Missing key returns key verbatim.
	if got := i18n.Translate("en", "missing.key"); got != "missing.key" {
		t.Fatalf("missing key = %q", got)
	}
	// TranslateJSON handles valid and malformed JSON safely (resolving real core locale template).
	if got := i18n.TranslateJSON("en", "web.base.rich.diagramFailed", `{"why":"syntax"}`); !strings.Contains(got, "syntax") {
		t.Fatalf("TranslateJSON = %q, expected interpolated 'syntax'", got)
	}
	if got := i18n.TranslateJSON("en", "web.base.rich.copy", "{not json"); got != "Copy" {
		t.Fatalf("TranslateJSON malformed fallback = %q", got)
	}
	// Custom LocaleLookup hook takes precedence.
	hooked := NewVvI18n(WithLookup(func(locale, key string) (string, bool) {
		if locale == "en" && key == "hook.greeting" {
			return "Hello {user}!", true
		}
		return "", false
	}))
	if got := hooked.Translate("en-US", "hook.greeting", PStr("user", "Lucas")); got != "Hello Lucas!" {
		t.Fatalf("custom Lookup = %q", got)
	}
}

package exporthtml

import (
	"os"
	"path/filepath"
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

func TestExportHTMLDocPresetEscapingAndToc(t *testing.T) {
	blocks := []protocol.DocBlock{
		testBlk("h", protocol.BlockKind{
			Type:    protocol.BlockKindTypeHeading,
			Heading: &protocol.BlockHeading{Level: 2, Text: "Plan & **scope**"},
		}),
		testProse("p", "a <b> `x<y` [site](https://e.x) *it* ~~old~~ $a^2+b^2$"),
	}
	focal := 0.25
	html := RenderDocHTML(DocHTMLInput{
		Title:               "Gateway <Notes>",
		Blocks:              blocks,
		CoverDataURI:        new("data:image/png;base64,AA=="),
		CoverFocalY:         &focal,
		Preset:              protocol.NoteExportPresetDoc,
		IncludeSpeakerNotes: true,
		Print:               false,
	})
	if !strings.Contains(html, "<title>Gateway &lt;Notes&gt;</title>") {
		t.Fatalf("title not escaped")
	}
	if !strings.Contains(html, "@page { size: A4;") {
		t.Fatalf("missing A4 page rule")
	}
	if !strings.Contains(html, `<a href="#h-0">Plan &amp; <strong>scope</strong></a>`) {
		t.Fatalf("missing TOC link")
	}
	if !strings.Contains(html, `<h2 id="h-0">`) {
		t.Fatalf("missing heading anchor")
	}
	if !strings.Contains(html, `a &lt;b&gt; <code>x&lt;y</code> <a href="https://e.x">site</a> <em>it</em> <del>old</del>`) {
		t.Fatalf("inline markdown rendering mismatch:\n%s", html)
	}
	if !strings.Contains(html, "<math ") || !strings.Contains(html, "<msup>") {
		t.Fatalf("inline math not rendered as MathML")
	}
	if !strings.Contains(html, `object-position: 50% 25%`) {
		t.Fatalf("cover focalY missing")
	}
	if strings.Contains(html, "print()") {
		t.Fatalf("print() script should not appear when Print=false")
	}
}

func TestExportHTMLSlidesPresetAndSpeakerNotes(t *testing.T) {
	blocks := []protocol.DocBlock{
		testProse("a", "one"),
		testBlk("b", protocol.BlockKind{
			Type: protocol.BlockKindTypePageBreak,
			PageBreak: &protocol.BlockPageBreak{
				Title:        new("Two"),
				SpeakerNotes: new("say **this**"),
			},
		}),
		testProse("c", "two"),
	}
	html := RenderDocHTML(DocHTMLInput{
		Title:               "Deck",
		Blocks:              blocks,
		Preset:              protocol.NoteExportPresetSlides,
		IncludeSpeakerNotes: true,
		Print:               true,
	})
	if strings.Count(html, `<section class="slide">`) != 2 {
		t.Fatalf("expected 2 slide sections")
	}
	if !strings.Contains(html, "@page { size: 297mm 167mm;") {
		t.Fatalf("missing 16:9 slide @page rule")
	}
	if !strings.Contains(html, "<h2>Two</h2>") || !strings.Contains(html, "say <strong>this</strong>") {
		t.Fatalf("missing slide heading or speaker notes")
	}
	if !strings.Contains(html, "print()") {
		t.Fatalf("missing print() script when Print=true")
	}

	// Speaker notes omitted when IncludeSpeakerNotes=false
	noNotes := RenderDocHTML(DocHTMLInput{
		Title:               "Deck",
		Blocks:              blocks,
		Preset:              protocol.NoteExportPresetSlides,
		IncludeSpeakerNotes: false,
	})
	if strings.Contains(noNotes, "Speaker notes:") {
		t.Fatalf("speaker notes should be excluded when IncludeSpeakerNotes=false")
	}
}

func TestExportHTMLChartsShikiMathListsAndAllBlocks(t *testing.T) {
	blocks := []protocol.DocBlock{
		testBlk("m", protocol.BlockKind{
			Type: protocol.BlockKindTypeMath,
			Math: &protocol.BlockMath{Expression: `\sum_{k=1}^n k = \frac{n(n+1)}{2}`, Display: new(true)},
		}),
		testBlk("bad", protocol.BlockKind{
			Type: protocol.BlockKindTypeMath,
			Math: &protocol.BlockMath{Expression: `\frac{1}{`, Display: new(true)},
		}),
		testBlk("c_bar", protocol.BlockKind{
			Type: protocol.BlockKindTypeChart,
			Chart: &protocol.BlockChart{
				Title:  new("Load"),
				Kind:   protocol.ChartKindBar,
				Labels: []string{"a", "b"},
				Series: []protocol.DocChartSeries{{Name: "s1", Data: []protocol.JsNumber{1, 2}}, {Name: "s2", Data: []protocol.JsNumber{3, 4}}},
			},
		}),
		testBlk("c_area", protocol.BlockKind{
			Type: protocol.BlockKindTypeChart,
			Chart: &protocol.BlockChart{
				Kind:   protocol.ChartKindArea,
				Labels: []string{"a", "b"},
				Series: []protocol.DocChartSeries{{Name: "s1", Data: []protocol.JsNumber{2, 5}}},
			},
		}),
		testBlk("k", protocol.BlockKind{
			Type: protocol.BlockKindTypeCode,
			Code: &protocol.BlockCode{Language: new("rust"), Code: "fn main() {}"},
		}),
		testBlk("svg", protocol.BlockKind{
			Type: protocol.BlockKindTypeSvgArtifact,
			SvgArtifact: &protocol.BlockSvgArtifact{
				Title:     new("Diagram"),
				SvgMarkup: `<svg viewBox="0 0 10 10"><script>bad()</script><rect width="10" height="10"/></svg>`,
			},
		}),
		testBlk("d", protocol.BlockKind{
			Type:    protocol.BlockKindTypeDiagram,
			Diagram: &protocol.BlockDiagram{Title: new("Flow"), Source: "flowchart LR\n  A --> B"},
		}),
		testBlk("ms", protocol.BlockKind{
			Type:        protocol.BlockKindTypeMotionScene,
			MotionScene: &protocol.BlockMotionScene{Title: new("Intro"), Source: `{}`},
		}),
	}

	html := RenderDocHTML(DocHTMLInput{
		Title:  "Rich",
		Blocks: blocks,
		Preset: protocol.NoteExportPresetDoc,
		DiagramRenderer: func(source string) (string, error) {
			return `<svg viewBox="0 0 50 20"><text>OK</text></svg>`, nil
		},
		MotionPosterRenderer: func(source string, atSecs float64) (string, error) {
			return `<svg viewBox="0 0 50 20"><circle r="5"/></svg>`, nil
		},
	})
	if !strings.Contains(html, `<div class="math-block"><math`) || !strings.Contains(html, "<mfrac>") {
		t.Fatalf("valid display math should render MathML:\n%s", html)
	}
	if !strings.Contains(html, `<div class="box math-source">\frac{1}{</div>`) {
		t.Fatalf("unbalanced math should fall back to math-source box")
	}
	if strings.Count(html, "<svg") < 5 {
		t.Fatalf("expected bar chart, area chart, svgArtifact, diagram, and motionScene SVGs")
	}
	if !strings.Contains(html, `<pre class="code"><span class="lang">rust</span><code><span style="color:`) {
		t.Fatalf("expected shiki syntax-highlighted spans for rust")
	}
	if strings.Contains(html, "<script>bad()</script>") {
		t.Fatalf("svgArtifact script tag was not sanitized")
	}
	if !strings.Contains(html, "--vv-page:#FCFCFB") {
		t.Fatalf("svgArtifact missing injected light Papertrails CSS vars")
	}

	// Adjacent list items share one list and nest children
	parent := testBlk("a", protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: "a"}},
		testBlk("a1", protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: "a1"}}),
		testBlk("a2", protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: "a2"}}),
	)
	todo := testBlk("t", protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: "t"}},
		testBlk("t1", protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: true, Text: "sub"}}),
	)
	listHTML := RenderDocHTML(DocHTMLInput{
		Title:  "Lists",
		Blocks: []protocol.DocBlock{parent, testBlk("b", protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: "b"}}), todo},
		Preset: protocol.NoteExportPresetDoc,
	})
	if !strings.Contains(listHTML, "<ul><li>a<ol><li>a1</li><li>a2</li></ol></li><li>b</li></ul>") {
		t.Fatalf("list grouping/nesting mismatch:\n%s", listHTML)
	}
	if !strings.Contains(listHTML, `<div class="children"><div class="todo done">`) {
		t.Fatalf("todo children mismatch:\n%s", listHTML)
	}
}

func TestExportAssetsPathSafetyAndAtomicWrite(t *testing.T) {
	dir := t.TempDir()
	assetDir := filepath.Join(dir, "asset")
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetDir, "a.png"), []byte{1, 2, 3}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetDir, "secret.txt"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}

	assets, cover := LoadNoteAssets(dir, filepath.Join(assetDir, "a.png"))
	if cover == nil || !strings.HasPrefix(*cover, "data:image/png;base64,") {
		t.Fatalf("expected cover data URI, got %v", cover)
	}
	if uri, ok := NoteAssetDataURI("asset/a.png", assets); !ok || !strings.HasPrefix(uri, "data:image/png;base64,") {
		t.Fatalf("expected asset/a.png data URI, got %q %v", uri, ok)
	}
	if _, ok := NoteAssetDataURI("asset/secret.txt", assets); ok {
		t.Fatalf("non-image file should not be loaded as asset")
	}
	if _, ok := NoteAssetDataURI("asset/../../etc/passwd.png", assets); ok {
		t.Fatalf("path traversal should be rejected")
	}
	if _, ok := NoteAssetDataURI("/etc/a.png", assets); ok {
		t.Fatalf("absolute path should be rejected")
	}

	if got := ExportHTMLFilename("note/1:2", protocol.NoteExportPresetSlides); got != "note_1_2_slides.html" {
		t.Fatalf("ExportHTMLFilename=%q", got)
	}
	if got := ExportHTMLURL("n1", protocol.NoteExportPresetDoc); got != "/api/v1/note/n1/export.html?preset=doc" {
		t.Fatalf("ExportHTMLURL=%q", got)
	}

	outPath := filepath.Join(dir, "exports", "out.html")
	res, err := WriteExportHTMLAtomic(outPath, "<!doctype html><p>ok</p>")
	if err != nil {
		t.Fatalf("WriteExportHTMLAtomic: %v", err)
	}
	if res.Filename != "out.html" || res.Bytes != uint64(len("<!doctype html><p>ok</p>")) {
		t.Fatalf("unexpected export result: %+v", res)
	}
	content, err := os.ReadFile(outPath)
	if err != nil || string(content) != "<!doctype html><p>ok</p>" {
		t.Fatalf("written file mismatch: %q err=%v", string(content), err)
	}
}

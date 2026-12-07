package canvas

import (
	"bytes"
	"encoding/json"
	"image/png"
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:fix inline
func strPtr(s string) *string { return new(s) }

func TestModelJSONRoundTripAndExtensions(t *testing.T) {
	raw := `{
		"nodes": [
			{"id":"g1","type":"group","x":0,"y":0,"width":400,"height":300,"label":"Pipeline","color":"2","background":"assets/bg.png","backgroundStyle":"ratio","x-meta":{"v":1}},
			{"id":"t1","type":"text","x":20,"y":40,"width":160,"height":100,"text":"# Title\n- item [Link](https://example.com)","color":"#ff8800","customFlag":true},
			{"id":"f1","type":"file","x":210,"y":40,"width":160,"height":100,"file":"docs/spec.md","subpath":"#overview"},
			{"id":"l1","type":"link","x":210,"y":160,"width":160,"height":100,"url":"https://vibevalley.dev/docs","color":"5"}
		],
		"edges": [
			{"id":"e1","fromNode":"t1","toNode":"f1","fromSide":"right","toSide":"left","label":"reads","color":"#00aa88","x-weight":3}
		],
		"x-canvas-version": 2
	}`

	c, err := ParseCanvas([]byte(raw))
	if err != nil {
		t.Fatalf("ParseCanvas failed: %v", err)
	}
	if len(c.Nodes) != 4 || len(c.Edges) != 1 {
		t.Fatalf("unexpected counts: nodes=%d edges=%d", len(c.Nodes), len(c.Edges))
	}

	var ver int
	ok, err := c.Extensions.GetAs("x-canvas-version", &ver)
	if err != nil || !ok || ver != 2 {
		t.Fatalf("expected top-level extension x-canvas-version=2, got ok=%v ver=%d err=%v", ok, ver, err)
	}
	var flag bool
	ok, err = c.Nodes[1].Extensions().GetAs("customFlag", &flag)
	if err != nil || !ok || !flag {
		t.Fatalf("expected text node extension customFlag=true, got ok=%v flag=%v err=%v", ok, flag, err)
	}

	encoded, err := c.ToJSONPretty()
	if err != nil {
		t.Fatalf("ToJSONPretty failed: %v", err)
	}
	c2, err := ParseCanvas([]byte(encoded))
	if err != nil {
		t.Fatalf("re-parse failed: %v", err)
	}
	if !c.Extensions.Equal(c2.Extensions) {
		t.Fatalf("top-level extensions lost on round-trip")
	}
	if !c.Edges[0].Extensions.Equal(c2.Edges[0].Extensions) {
		t.Fatalf("edge extensions lost on round-trip")
	}

	c2.StripExtensions()
	if !c2.Extensions.IsEmpty() || !c2.Nodes[0].Extensions().IsEmpty() || !c2.Edges[0].Extensions.IsEmpty() {
		t.Fatalf("StripExtensions did not clear all extensions")
	}
}

func TestExtensionFiniteFloatAndNormalization(t *testing.T) {
	ext := NewExtensionFields()
	if err := ext.InsertAs("", 1); err == nil {
		t.Fatalf("expected error for empty extension key")
	}
	if err := ext.InsertAs("nan", math.NaN()); err == nil {
		t.Fatalf("expected error for NaN")
	}
	if err := ext.InsertAs("inf", math.Inf(1)); err == nil {
		t.Fatalf("expected error for Inf")
	}
	negZero := math.Copysign(0, -1)
	if err := ext.InsertAs("z", negZero); err != nil {
		t.Fatalf("unexpected error for -0.0: %v", err)
	}
	ext2 := NewExtensionFields()
	if err := ext2.InsertAs("z", 0.0); err != nil {
		t.Fatalf("unexpected error for 0.0: %v", err)
	}
	if !ext.Equal(ext2) {
		t.Fatalf("expected -0.0 and 0.0 to normalize equal")
	}
}

func TestColorsAndValidation(t *testing.T) {
	for _, code := range []string{"1", "2", "3", "4", "5", "6"} {
		c, err := ParseCanvasColor(code)
		if err != nil || !c.IsPreset || c.String() != code {
			t.Fatalf("preset %q failed: %+v err=%v", code, c, err)
		}
	}
	rgba, ok := ParseHexRGBA("#f0a")
	if !ok || rgba != RGB(0xff, 0x00, 0xaa) {
		t.Fatalf("short hex failed: %+v ok=%v", rgba, ok)
	}
	rgba, ok = ParseHexRGBA("#11223380")
	if !ok || rgba != RGBA(0x11, 0x22, 0x33, 0x80) {
		t.Fatalf("8-digit hex failed: %+v ok=%v", rgba, ok)
	}
	if _, err := ParseCanvasColor("invalid"); err == nil {
		t.Fatalf("expected error for invalid color")
	}

	if !IsValidURL("https://vibevalley.dev") || !IsValidURL("mailto:a@b.c") || !IsValidURL("vv://note/1") {
		t.Fatalf("expected valid URLs to pass")
	}
	if IsValidURL("") || IsValidURL("no-scheme") || IsValidURL("https://") || IsValidURL("https://bad space") {
		t.Fatalf("expected invalid URLs to fail")
	}
	if !IsValidSubpath("#heading") || IsValidSubpath("#") || IsValidSubpath("heading") {
		t.Fatalf("subpath validation mismatch")
	}

	bad := NewCanvas()
	bad.Nodes = append(bad.Nodes,
		NewTextNode("", NewNodeBounds(0, 0, 0, -5), "empty id and bad dims"),
		NewTextNode("dup", NewNodeBounds(0, 0, 100, 50), "ok"),
		NewTextNode("dup", NewNodeBounds(0, 0, 100, 50), "dup id"),
		NewFileNode("f1", NewNodeBounds(0, 0, 100, 50), ""),
		NewLinkNode("l1", NewNodeBounds(0, 0, 100, 50), "not a url"),
	)
	badSub := "bad"
	bad.Nodes[3].AsFile().Subpath = &badSub
	bad.Edges = append(bad.Edges,
		NewEdge("", "missing-src", "missing-dst"),
		NewEdge("e1", "dup", "dup"),
		NewEdge("e1", "dup", "dup"),
	)
	err := bad.Validate()
	if err == nil {
		t.Fatalf("expected validation failure")
	}
	report, ok := err.(*ValidationReport)
	if !ok || report.Len() < 8 {
		t.Fatalf("expected detailed ValidationReport, got %T (%v)", err, err)
	}
}

func TestGeometryAndRouting(t *testing.T) {
	curve := CubicBezier{
		P0: Point{X: 0, Y: 0},
		P1: Point{X: 100, Y: 0},
		P2: Point{X: 100, Y: 100},
		P3: Point{X: 0, Y: 100},
	}
	bbox := curve.BoundingBox()
	if math.Abs(bbox.X) > 1e-6 || math.Abs(bbox.Right()-75.0) > 1e-6 || math.Abs(bbox.Bottom()-100.0) > 1e-6 {
		t.Fatalf("unexpected cubic bounding box: %+v", bbox)
	}

	left := NewRect(0, 0, 200, 100)
	right := NewRect(360, 0, 200, 100)
	below := NewRect(0, 240, 200, 100)
	if fs, ts := ResolveEdgeSides(left, right, nil, nil, false); fs != SideRight || ts != SideLeft {
		t.Fatalf("expected right->left, got %s->%s", fs, ts)
	}
	if fs, ts := ResolveEdgeSides(left, below, nil, nil, false); fs != SideBottom || ts != SideTop {
		t.Fatalf("expected bottom->top, got %s->%s", fs, ts)
	}
	if fs, ts := ResolveEdgeSides(left, left, nil, nil, true); fs != SideRight || ts != SideBottom {
		t.Fatalf("expected self-loop right->bottom, got %s->%s", fs, ts)
	}

	c := NewCanvas()
	c.Nodes = append(c.Nodes,
		NewTextNode("a", NewNodeBounds(0, 0, 100, 100), "A"),
		NewTextNode("b", NewNodeBounds(110, 0, 100, 100), "B"),
	)
	c.Edges = append(c.Edges, NewEdge("short", "a", "b"), NewEdge("loop", "a", "a"))
	shortGeom, ok := ComputeEdgeGeometry(c, &c.Edges[0], DefaultArrowConfig())
	if !ok || shortGeom.FromArrow != nil || shortGeom.ToArrow == nil {
		t.Fatalf("unexpected short edge geometry: %+v ok=%v", shortGeom, ok)
	}
	loopGeom, ok := ComputeEdgeGeometry(c, &c.Edges[1], DefaultArrowConfig())
	if !ok || loopGeom.Curve.BoundingBox().Width <= 20 || loopGeom.Curve.BoundingBox().Height <= 20 {
		t.Fatalf("unexpected self-loop geometry: %+v", loopGeom)
	}
}

func TestTextHelpers(t *testing.T) {
	if got := SimplifyMarkdownInline("See [Spec](spec/1.0.md) and [Apps](/docs/apps.md)!"); got != "See Spec and Apps!" {
		t.Fatalf("unexpected SimplifyMarkdownInline: %q", got)
	}
	if got := SimplifyMarkdownInline("Array [1, 2] stays"); got != "Array [1, 2] stays" {
		t.Fatalf("unexpected broken bracket handling: %q", got)
	}
	lines := WrapText("https://example.com/very/long/path/without/spaces", 80, 12)
	if len(lines) < 3 || strings.Join(lines, "") != "https://example.com/very/long/path/without/spaces" {
		t.Fatalf("unexpected wrapped url lines: %v", lines)
	}
	cjk := WrapText("一二三四五六七八九十", 50, 14)
	if len(cjk) < 3 || strings.Join(cjk, "") != "一二三四五六七八九十" {
		t.Fatalf("unexpected wrapped CJK lines: %v", cjk)
	}
	if host, ok := ExtractURLHost("https://github.com/obsidianmd/jsoncanvas"); !ok || host != "github.com" {
		t.Fatalf("unexpected host: %q ok=%v", host, ok)
	}
	if _, ok := ExtractURLHost("mailto:hello@vibevalley.dev"); ok {
		t.Fatalf("expected non-authority scheme to return false")
	}
}

func TestRenderSVGAndPNGAndPainter(t *testing.T) {
	c := NewCanvas()
	g := NewGroupNode("g1", NewNodeBounds(0, 0, 520, 300), new("System"))
	bg := "assets/grid.png"
	bgStyle := BackgroundRepeat
	g.AsGroup().Background = &bg
	g.AsGroup().BackgroundStyle = &bgStyle
	c.Nodes = append(c.Nodes,
		g.WithColor(PresetCanvasColor(PresetCyan)),
		NewTextNode("t1", NewNodeBounds(24, 32, 200, 120), "# Heading\n- Alpha\n- Beta [link](https://example.com)").WithColor(PresetCanvasColor(PresetYellow)),
		NewFileNode("f1", NewNodeBounds(280, 32, 210, 110), "crates/core/src/lib.rs").WithColor(PresetCanvasColor(PresetGreen)),
		NewLinkNode("l1", NewNodeBounds(280, 170, 210, 100), "https://vibevalley.dev/canvas"),
	)
	sub := "#projection"
	c.Nodes[2].AsFile().Subpath = &sub

	e1 := NewEdge("e1", "t1", "f1").WithLabel("syncs").WithColor(PresetCanvasColor(PresetPurple))
	fromArrow := EndArrow
	e2 := NewEdge("e2", "f1", "l1").WithEnds(&fromArrow, &fromArrow)
	c.Edges = append(c.Edges, e1, e2)

	if err := c.Validate(); err != nil {
		t.Fatalf("sample canvas invalid: %v", err)
	}

	opts := DarkRenderOptions()
	opts.DashedEdges = map[EdgeID]struct{}{"e2": {}}
	svg := RenderSVG(c, &opts)
	if !strings.HasPrefix(svg, "<svg ") || !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("invalid SVG wrapper")
	}
	for _, want := range []string{`data-node-type="group"`, `data-node-type="text"`, `data-node-type="file"`, `data-node-type="link"`, `data-edge-id="e1"`, `stroke-dasharray="6.0 4.0"`, `syncs`} {
		if !strings.Contains(svg, want) {
			t.Fatalf("SVG missing %q", want)
		}
	}

	pngBytes, err := RenderPNG(c, &opts)
	if err != nil {
		t.Fatalf("RenderPNG failed: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("RenderPNG output is not valid PNG: %v", err)
	}
	if img.Bounds().Dx() < 100 || img.Bounds().Dy() < 100 {
		t.Fatalf("unexpected PNG dimensions: %v", img.Bounds())
	}

	// Verify mygo/ui Painter adapter compiles and renders cleanly in headless ui.Tester.
	tester := ui.NewTester(func() {
		ui.Box().Style(style.Width(400), style.Height(300)).Draw(func(p *ui.Painter, r ui.Rect) {
			Paint(p, r, c, &opts)
		})
	}, 400, 300)
	tester.Frame()
	frameImg := tester.Image()
	if frameImg == nil || frameImg.Bounds().Dx() != 400 || frameImg.Bounds().Dy() != 300 {
		t.Fatalf("expected 400x300 rendered frame from ui.Tester")
	}

	// Verify JSON marshal does not fail.
	if _, err := json.Marshal(c); err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
}

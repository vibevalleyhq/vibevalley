package canvas

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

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

	c, err := parseCanvas([]byte(raw))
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
	c2, err := parseCanvas([]byte(encoded))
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
	ext := newExtensionFields()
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
	ext2 := newExtensionFields()
	if err := ext2.InsertAs("z", 0.0); err != nil {
		t.Fatalf("unexpected error for 0.0: %v", err)
	}
	if !ext.Equal(ext2) {
		t.Fatalf("expected -0.0 and 0.0 to normalize equal")
	}
}

func TestColorsAndValidation(t *testing.T) {
	for _, code := range []string{"1", "2", "3", "4", "5", "6"} {
		c, err := parseCanvasColor(code)
		if err != nil || !c.IsPreset || c.String() != code {
			t.Fatalf("preset %q failed: %+v err=%v", code, c, err)
		}
	}
	rgba, ok := parseHexRGBA("#f0a")
	if !ok || rgba != rgb(0xff, 0x00, 0xaa) {
		t.Fatalf("short hex failed: %+v ok=%v", rgba, ok)
	}
	rgba, ok = parseHexRGBA("#11223380")
	if !ok || rgba != intRGBA(0x11, 0x22, 0x33, 0x80) {
		t.Fatalf("8-digit hex failed: %+v ok=%v", rgba, ok)
	}
	if _, err := parseCanvasColor("invalid"); err == nil {
		t.Fatalf("expected error for invalid color")
	}

	if !isValidURL("https://vibevalley.dev") || !isValidURL("mailto:a@b.c") || !isValidURL("vv://note/1") {
		t.Fatalf("expected valid URLs to pass")
	}
	if isValidURL("") || isValidURL("no-scheme") || isValidURL("https://") || isValidURL("https://bad space") {
		t.Fatalf("expected invalid URLs to fail")
	}
	if !isValidSubpath("#heading") || isValidSubpath("#") || isValidSubpath("heading") {
		t.Fatalf("subpath validation mismatch")
	}

	bad := newCanvas()
	bad.Nodes = append(bad.Nodes,
		newTextNode("", newNodeBounds(0, 0, 0, -5), "empty id and bad dims"),
		newTextNode("dup", newNodeBounds(0, 0, 100, 50), "ok"),
		newTextNode("dup", newNodeBounds(0, 0, 100, 50), "dup id"),
		newFileNode("f1", newNodeBounds(0, 0, 100, 50), ""),
		newLinkNode("l1", newNodeBounds(0, 0, 100, 50), "not a url"),
	)
	badSub := "bad"
	bad.Nodes[3].AsFile().Subpath = &badSub
	bad.Edges = append(bad.Edges,
		newEdge("", "missing-src", "missing-dst"),
		newEdge("e1", "dup", "dup"),
		newEdge("e1", "dup", "dup"),
	)
	err := bad.Validate()
	if err == nil {
		t.Fatalf("expected validation failure")
	}
	report, ok := err.(*validationReport)
	if !ok || report.Len() < 8 {
		t.Fatalf("expected detailed ValidationReport, got %T (%v)", err, err)
	}
}

func TestParseAnyBoardJSONAndExportSVG(t *testing.T) {
	c := newCanvas()
	c.Nodes = append(c.Nodes,
		newGroupNode("g1", newNodeBounds(0, 0, 520, 300), new("System")).WithColor(presetCanvasColor(presetCyan)),
		newTextNode("t1", newNodeBounds(24, 32, 200, 120), "# Heading\n- Alpha").WithColor(presetCanvasColor(presetYellow)),
		newFileNode("f1", newNodeBounds(280, 32, 210, 110), "docs/spec.md").WithColor(presetCanvasColor(presetGreen)),
	)
	c.Edges = append(c.Edges, newEdge("e1", "t1", "f1").WithLabel("syncs"))

	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	doc, err := ParseAnyBoardJSON(raw)
	if err != nil {
		t.Fatalf("ParseAnyBoardJSON (JSON Canvas) failed: %v", err)
	}
	svg := ExportSVG(&doc, true)
	if !strings.HasPrefix(svg, "<svg ") || !strings.HasSuffix(svg, "</svg>") {
		t.Fatalf("invalid SVG wrapper")
	}
	if !strings.Contains(svg, "syncs") {
		t.Fatalf("expected edge label 'syncs' in exported SVG")
	}

	boardJSON, err := EncodeBoardJSON(&doc)
	if err != nil {
		t.Fatalf("EncodeBoardJSON failed: %v", err)
	}
	doc2, err := ParseAnyBoardJSON([]byte(boardJSON))
	if err != nil {
		t.Fatalf("ParseAnyBoardJSON (BoardDoc) failed: %v", err)
	}
	if len(doc2.Elements) != len(doc.Elements) {
		t.Fatalf("round-trip element count mismatch: %d vs %d", len(doc2.Elements), len(doc.Elements))
	}
}

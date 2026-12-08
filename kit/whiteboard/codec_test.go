package whiteboard

import (
	"encoding/json"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/kit/canvas"
)

func makeTestEntry(path string, rev int64, value string) WhiteboardEntry {
	v := value
	return WhiteboardEntry{
		NoteID:    "art-test",
		Path:      path,
		Kind:      EntryKindJson,
		Mime:      "application/json",
		Size:      int64(len(value)),
		Rev:       rev,
		UpdatedBy: "user",
		Updated:   1_700_000_000,
		Value:     &v,
	}
}

func TestCodecRoundtripAll12ElementKindsExtraFieldsAndJSONCanvas(t *testing.T) {
	strPtr := func(s string) *string { return &s }
	f32Ptr := func(v float32) *float32 { return &v }
	f64Ptr := func(v float64) *float64 { return &v }
	fillPtr := func(f WbFill) *WbFill { return &f }
	sidePtr := func(s AnchorSide) *AnchorSide { return &s }
	rectPtr := func(r Rect2) *Rect2 { return &r }

	cardWithExtra := NewElementRecord("el-card", &ShapeElement{
		X: 100, Y: 120, W: 180, H: 110,
		Shape:        ShapeCard,
		Title:        "Launch Milestone",
		Body:         "Ship native whiteboard",
		Fill:         FillSun,
		Stroke:       strPtr("#1c1917"),
		StrokeStyle:  StrokeDashed,
		CornerRadius: f32Ptr(14),
		Sticker:      strPtr("mascot"),
		Badge:        strPtr("P0"),
		Align:        TextAlignCenter,
	})
	cardWithExtra.Extra = ExtraFields{
		"customTag": json.RawMessage(`"keep-me"`),
	}

	elements := []ElementRecord{
		NewElementRecord("el-text-callout", &TextElement{
			X: 40, Y: 24, W: 240, H: 52,
			Variant:   TextCallout,
			Label:     "Wait on locked config",
			Highlight: strPtr("locked config"),
			Icon:      strPtr("!"),
			Align:     TextAlignLeft,
			FontSize:  f32Ptr(14),
			Fill:      fillPtr(FillPeach),
			Color:     strPtr("#2a2520"),
		}),
		cardWithExtra,
		NewElementRecord("el-sticky", &ShapeElement{
			X: 320, Y: 120, W: 160, H: 120,
			Shape:       ShapeSticky,
			Title:       "Sticky note",
			Body:        "Action item",
			Fill:        FillLeaf,
			StrokeStyle: StrokeSolid,
			Align:       TextAlignLeft,
		}),
		NewElementRecord("el-diamond", &ShapeElement{
			X: 520, Y: 120, W: 140, H: 96,
			Shape:       ShapeDiamond,
			Title:       "Gate?",
			Fill:        FillWater,
			StrokeStyle: StrokeSolid,
			Align:       TextAlignCenter,
		}),
		NewElementRecord("el-cylinder", &ShapeElement{
			X: 690, Y: 120, W: 120, H: 96,
			Shape:       ShapeCylinder,
			Title:       "SQLite",
			Body:        "entries",
			Fill:        FillLavender,
			StrokeStyle: StrokeSolid,
			Align:       TextAlignCenter,
		}),
		NewElementRecord("el-zone", &ContainerElement{
			X: 20, Y: 90, W: 820, H: 340,
			Title:  "Sprint Zone",
			Fill:   FillSide,
			Stroke: strPtr("#5e5852"),
		}),
		NewElementRecord("el-timeline", &TimelineElement{
			X: 60, Y: 260, W: 720, H: 88,
			Fill:   FillPeach,
			Points: []Point2{NewPoint2(60, 320), NewPoint2(400, 290), NewPoint2(760, 260)},
			Milestones: []TimelineMilestone{
				{T: f64Ptr(0.1), Label: "Day 1", Kind: MilestoneMajor},
				{T: f64Ptr(0.55), Label: "4", Kind: MilestoneMinor, Tone: strPtr("peach"), Caption: strPtr("On the road")},
			},
		}),
		NewElementRecord("el-arrow", &ArrowElement{
			From:        BoundEndpoint(ElementID("el-card"), sidePtr(AnchorE)),
			To:          BoundEndpoint(ElementID("el-sticky"), sidePtr(AnchorW)),
			Bends:       []Point2{NewPoint2(300, 150)},
			Curve:       ArrowOrthogonal,
			Style:       StrokeDotted,
			StartHead:   ArrowHeadDot,
			EndHead:     ArrowHeadDiamond,
			Stroke:      strPtr("#4d7a2a"),
			StrokeWidth: 2.0,
			Label:       strPtr("syncs"),
		}),
		NewElementRecord("el-ink", &PathElement{
			Points: []StrokePoint{
				NewStrokePoint(100, 380, 0.4),
				NewStrokePoint(140, 392, 0.8),
				NewStrokePoint(180, 384, 0.6),
			},
			Stroke:      "#a83a2c",
			StrokeWidth: 3.5,
			Mode:        InkHighlighter,
		}),
		NewElementRecord("el-sticker", &StickerElement{
			X: 860, Y: 80, W: 72, H: 72,
			Sticker: "truck",
			Label:   strPtr("Delivery"),
		}),
		NewElementRecord("el-svg", &SVGElement{
			X: 860, Y: 170, W: 96, H: 64,
			SVG:   `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><circle cx="32" cy="32" r="20" fill="#74a046"/></svg>`,
			Label: strPtr("Badge"),
		}),
		NewElementRecord("el-image", &ImageElement{
			X: 860, Y: 250, W: 180, H: 120,
			AttachmentID: strPtr("att-1"),
			URI:          "file:///tmp/diagram.png",
			Alt:          strPtr("Architecture diagram"),
			Crop:         rectPtr(NewRect2(0, 0, 1, 1)),
		}),
		NewElementRecord("el-table", &TableElement{
			X: 60, Y: 460, W: 420, H: 160,
			Headers: []string{"Milestone", "Status"},
			Rows:    [][]string{{"Engine", "Done"}, {"Painter", "WIP"}},
			Fill:    FillDefault,
		}),
		NewElementRecord("el-claim", &ClaimElement{
			X: 520, Y: 460, W: 220, H: 120,
			Label:   "Active edit area",
			AgentID: strPtr("orchestrator"),
			Status:  strPtr("active"),
		}),
		NewElementRecord("el-html", &HTMLEmbedElement{
			X: 780, Y: 460, W: 240, H: 140,
			HTML:  "<div>Embedded widget</div>",
			Title: strPtr("Widget"),
		}),
	}

	original := NewBoardDoc("Roundtrip Board")
	original.Meta.Grid = GridDots
	original.Elements = elements
	for i := range original.Elements {
		original.Elements[i].Z = int32(i + 1)
		original.Elements[i].Rev = int64(i + 1)
	}
	p := DefaultPresence()
	p.ID = "orchestrator"
	p.Name = "Orchestrator"
	p.Color = PresenceCoral
	p.X = 200
	p.Y = 160
	p.Status = strPtr("planning")
	p.SelectedIDs = []ElementID{"el-card"}
	p.Rev = 2
	original.Presences = append(original.Presences, p)

	var entries []WhiteboardEntry
	metaWrite := EncodeMetaWrite(&original.Meta)
	entries = append(entries, makeTestEntry(metaWrite.Path, 1, *metaWrite.Value))
	for i := range original.Elements {
		el := &original.Elements[i]
		w := EncodeElementWrite(el, true)
		if w.Op != EntryOpSet {
			t.Fatalf("expected set op, got %v", w.Op)
		}
		if w.IfRev == nil || *w.IfRev != el.Rev {
			t.Fatalf("expected if_rev %d, got %v", el.Rev, w.IfRev)
		}
		entries = append(entries, makeTestEntry(w.Path, el.Rev, *w.Value))
	}
	for i := range original.Presences {
		pr := &original.Presences[i]
		w := EncodePresenceWrite(pr)
		entries = append(entries, makeTestEntry(w.Path, pr.Rev, *w.Value))
	}

	decoded := DecodeBoardEntries(entries, 42)
	if decoded.Seq != 42 {
		t.Fatalf("expected seq 42, got %d", decoded.Seq)
	}
	if decoded.Meta.Title != original.Meta.Title || decoded.Meta.Grid != original.Meta.Grid {
		t.Fatalf("meta mismatch: got %+v, want %+v", decoded.Meta, original.Meta)
	}
	if len(decoded.Elements) != len(original.Elements) {
		t.Fatalf("element count mismatch: got %d, want %d", len(decoded.Elements), len(original.Elements))
	}
	if len(decoded.Presences) != 1 || decoded.Presences[0].Color != PresenceCoral {
		t.Fatalf("presence mismatch: %+v", decoded.Presences)
	}

	decodedCard := decoded.Element("el-card")
	if decodedCard == nil {
		t.Fatal("el-card missing after decode")
	}
	if string(decodedCard.Extra["customTag"]) != `"keep-me"` {
		t.Fatalf("extra customTag not preserved: %q", string(decodedCard.Extra["customTag"]))
	}
	sh, ok := decodedCard.Kind.(*ShapeElement)
	if !ok || sh.Shape != ShapeCard || sh.Title != "Launch Milestone" || sh.StrokeStyle != StrokeDashed || sh.Fill != FillSun {
		t.Fatalf("decoded card mismatch: %+v", decodedCard.Kind)
	}

	if txt, ok := decoded.Element("el-text-callout").Kind.(*TextElement); !ok || txt.Variant != TextCallout {
		t.Fatalf("expected callout text, got %T", decoded.Element("el-text-callout").Kind)
	}
	if _, ok := decoded.Element("el-table").Kind.(*TableElement); !ok {
		t.Fatal("expected TableElement")
	}
	if _, ok := decoded.Element("el-claim").Kind.(*ClaimElement); !ok {
		t.Fatal("expected ClaimElement")
	}
	if _, ok := decoded.Element("el-html").Kind.(*HTMLEmbedElement); !ok {
		t.Fatal("expected HTMLEmbedElement")
	}

	// Verify RFC 7396 merge patch only sends changed fields and omits unchanged fields.
	updatedCard := decodedCard.Clone()
	updatedCard.Translate(25, 15)
	patch := EncodeElementPatch(decodedCard, &updatedCard, true)
	if patch.Op != EntryOpPatch {
		t.Fatalf("expected patch op, got %v", patch.Op)
	}
	if patch.IfRev == nil || *patch.IfRev != decodedCard.Rev {
		t.Fatalf("expected if_rev %d, got %v", decodedCard.Rev, patch.IfRev)
	}
	if patch.Value == nil {
		t.Fatal("patch value is nil")
	}
	patchObj := *patch.Value
	if !strings.Contains(patchObj, "125") || !strings.Contains(patchObj, "135") {
		t.Fatalf("patch should contain updated x/y: %s", patchObj)
	}
	if strings.Contains(patchObj, "Launch Milestone") {
		t.Fatalf("patch should not resend unchanged title: %s", patchObj)
	}

	// Verify JSON Canvas import & export round-trip.
	canvasJSON := `{
		"nodes": [
			{"id":"g1","type":"group","x":0,"y":0,"width":500,"height":300,"label":"Group A"},
			{"id":"t1","type":"text","x":40,"y":40,"width":180,"height":100,"text":"Node A\nDetails","color":"3"},
			{"id":"t2","type":"text","x":280,"y":40,"width":180,"height":100,"text":"Node B","color":"4"}
		],
		"edges": [
			{"id":"e1","fromNode":"t1","fromSide":"right","toNode":"t2","toSide":"left","fromEnd":"none","toEnd":"arrow","label":"links"}
		]
	}`
	jc, err := canvas.ParseCanvas([]byte(canvasJSON))
	if err != nil {
		t.Fatalf("unmarshal json canvas: %v", err)
	}
	if jc.Nodes[0].Type != canvas.NodeTypeGroup {
		t.Fatalf("expected group node, got %v", jc.Nodes[0].Type)
	}
	imported := ImportJSONCanvas(jc, "Imported")
	if len(imported.Elements) != 4 {
		t.Fatalf("expected 4 imported elements, got %d", len(imported.Elements))
	}
	t1 := imported.Element("t1")
	if t1 == nil || t1.ParentID == nil || *t1.ParentID != "g1" {
		t.Fatalf("expected t1 parent g1, got %+v", t1)
	}
	if sh1, ok := t1.Kind.(*ShapeElement); !ok || sh1.Fill != FillSun {
		t.Fatalf("expected t1 FillSun, got %+v", t1.Kind)
	}
	t2 := imported.Element("t2")
	if sh2, ok := t2.Kind.(*ShapeElement); !ok || sh2.Fill != FillLeaf {
		t.Fatalf("expected t2 FillLeaf, got %+v", t2.Kind)
	}

	exportedJSON, err := ExportJSONCanvas(&imported)
	if err != nil {
		t.Fatalf("ExportJSONCanvas failed: %v", err)
	}
	exported, err := canvas.ParseCanvas([]byte(exportedJSON))
	if err != nil {
		t.Fatalf("re-parse exported JSON canvas failed: %v", err)
	}
	if len(exported.Nodes) != 3 || len(exported.Edges) != 1 {
		t.Fatalf("expected 3 nodes + 1 edge on export, got %d nodes, %d edges", len(exported.Nodes), len(exported.Edges))
	}
}

func TestWhiteboardEntryNoteIDAndArtifactIDAliases(t *testing.T) {
	jsonWithNoteID := `[
		{
			"noteId": "note_01",
			"path": "board/meta",
			"kind": "json",
			"mime": "application/json",
			"size": 0,
			"rev": 1,
			"updatedBy": "user",
			"updated": 0,
			"value": "{\"title\":\"Canvas\",\"grid\":\"architectural\"}"
		},
		{
			"noteId": "note_01",
			"path": "elements/t1",
			"kind": "json",
			"mime": "application/json",
			"size": 42,
			"rev": 1,
			"updatedBy": "user",
			"updated": 0,
			"value": "{\"id\":\"t1\",\"type\":\"text\",\"label\":\"Gateway Node\",\"x\":60,\"y\":40}"
		}
	]`
	var entries []WhiteboardEntry
	if err := json.Unmarshal([]byte(jsonWithNoteID), &entries); err != nil {
		t.Fatalf("unmarshal noteId entries: %v", err)
	}
	if len(entries) != 2 || entries[0].NoteID != "note_01" {
		t.Fatalf("unexpected noteId entries: %+v", entries)
	}
	doc := DecodeBoardEntries(entries, 1)
	if len(doc.Elements) != 1 || doc.Elements[0].ID != "t1" {
		t.Fatalf("unexpected decoded doc: %+v", doc.Elements)
	}

	legacyJSON := `[
		{
			"artifactId": "art_01",
			"path": "elements/t2",
			"kind": "json",
			"mime": "application/json",
			"size": 42,
			"rev": 1,
			"updatedBy": "user",
			"updated": 0,
			"value": "{\"id\":\"t2\",\"type\":\"text\",\"label\":\"Legacy\",\"x\":10,\"y\":20}"
		}
	]`
	var legacyEntries []WhiteboardEntry
	if err := json.Unmarshal([]byte(legacyJSON), &legacyEntries); err != nil {
		t.Fatalf("unmarshal artifactId alias: %v", err)
	}
	if legacyEntries[0].NoteID != "art_01" {
		t.Fatalf("expected artifactId -> NoteID art_01, got %q", legacyEntries[0].NoteID)
	}
}

func TestBoardFileRoundtripPreservesOrderAndSkipsMalformed(t *testing.T) {
	raw := `{
		"version": 1,
		"grid": "dots",
		"elements": {
			"z-last": {"type": "text", "x": 10, "y": 10, "label": "First"},
			"a-first": {"type": "text", "x": 100, "y": 10, "label": "Second"},
			"broken": "not-an-object",
			"m-mid": {"type": "shape", "shape": "card", "x": 200, "y": 10, "w": 160, "h": 90, "title": "Third"}
		}
	}`
	doc := DecodeBoardJSON(raw, "Order Test", 7)
	if doc.Seq != 7 || doc.Meta.Title != "Order Test" || doc.Meta.Grid != GridDots {
		t.Fatalf("unexpected meta/seq: seq=%d meta=%+v", doc.Seq, doc.Meta)
	}
	if len(doc.Elements) != 3 {
		t.Fatalf("expected 3 valid elements (skipping malformed), got %d", len(doc.Elements))
	}
	if doc.Elements[0].ID != "z-last" || doc.Elements[1].ID != "a-first" || doc.Elements[2].ID != "m-mid" {
		t.Fatalf("file order not preserved: %v, %v, %v", doc.Elements[0].ID, doc.Elements[1].ID, doc.Elements[2].ID)
	}

	encoded, err := EncodeBoardJSON(&doc)
	if err != nil {
		t.Fatalf("EncodeBoardJSON failed: %v", err)
	}
	redecoded, err := ParseBoardJSON(encoded)
	if err != nil {
		t.Fatalf("ParseBoardJSON failed: %v", err)
	}
	if len(redecoded.Elements) != 3 || redecoded.Meta.Grid != GridDots {
		t.Fatalf("roundtrip board file mismatch: %+v", redecoded)
	}

	entries := BoardFileEntries(raw, "Order Test", 7)
	if len(entries) < 4 {
		t.Fatalf("BoardFileEntries failed: len=%d", len(entries))
	}
}

func TestDecodePresencesJSONDedupAndRegions(t *testing.T) {
	raw := `[
		{"id":"legacy-1","name":"Legacy Peer","color":"teal","x":180,"y":220,"status":"审阅中"},
		{"id":"agent-hl","name":"Designer","color":"#3b82f6","kind":"highlight","x":400,"y":300,"w":260,"h":150,"status":"排版中","viewport":{"x":300,"y":200,"w":800,"h":500,"zoom":1.25},"updatedAt":100},
		{"id":"agent-hl","name":"Designer","color":"#3b82f6","kind":"highlight","x":420,"y":310,"w":260,"h":150,"status":"排版中","viewport":{"x":320,"y":210,"w":800,"h":500,"zoom":1.25},"updatedAt":200},
		{"id":"vp-only","name":"Observer","color":"lavender","kind":"viewport","viewport":{"x":900,"y":600,"w":600,"h":400,"zoom":0.9},"updatedAt":150},
		{"id":"claim-1","name":"Coder","color":"coral","kind":"claim","x":50,"y":80,"w":220,"h":120,"status":"重构模块"}
	]`
	decoded := DecodePresencesJSON(raw)
	if len(decoded) != 4 {
		t.Fatalf("duplicate id must keep newer updatedAt; expected 4, got %d", len(decoded))
	}
	find := func(id string) *Presence {
		for i := range decoded {
			if decoded[i].ID == id {
				return &decoded[i]
			}
		}
		return nil
	}

	legacy := find("legacy-1")
	if legacy == nil || legacy.Kind != PresenceKindCursor || legacy.Color != PresenceTeal || !legacy.HasCursor {
		t.Fatalf("legacy presence mismatch: %+v", legacy)
	}

	hl := find("agent-hl")
	if hl == nil || hl.Kind != PresenceKindHighlight || hl.CustomColor == nil || *hl.CustomColor != "#3b82f6" || hl.X != 420 {
		t.Fatalf("highlight presence mismatch: %+v", hl)
	}
	if r, ok := hl.RegionRect(); !ok || r != NewRect2(420, 310, 260, 150) {
		t.Fatalf("highlight region mismatch: %+v %v", r, ok)
	}
	if hl.Viewport == nil || hl.Viewport.X != 320 || hl.Viewport.Zoom == nil || *hl.Viewport.Zoom != 1.25 {
		t.Fatalf("highlight viewport mismatch: %+v", hl.Viewport)
	}

	vpOnly := find("vp-only")
	if vpOnly == nil || vpOnly.Kind != PresenceKindViewport || vpOnly.HasCursor || vpOnly.FocusPoint() != NewPoint2(1200, 800) {
		t.Fatalf("viewport-only presence mismatch: %+v", vpOnly)
	}

	claim := find("claim-1")
	if claim == nil || claim.Kind != PresenceKindClaim {
		t.Fatalf("claim presence mismatch: %+v", claim)
	}
	if r, ok := claim.RegionRect(); !ok || r != NewRect2(50, 80, 220, 120) {
		t.Fatalf("claim region mismatch: %+v", r)
	}
}

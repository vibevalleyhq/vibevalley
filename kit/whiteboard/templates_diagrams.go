package whiteboard

func buildArchitectureDoc(copy *TemplateCopy) BoardDoc {
	doc := DefaultBoardDoc()
	doc.Meta = BoardMeta{Title: copy.ArchTitle, Grid: GridArchitectural}
	doc.Elements = []ElementRecord{
		tplTitleEl("ar-title", 72.0, 36.0, copy.ArchTitle),
		tplSubtitleEl("ar-sub", 72.0, 84.0, copy.ArchSubtitle, copy.ArchHighlight),
		NewElementRecord("z-core", &ContainerElement{X: 72.0, Y: 152.0, W: 540.0, H: 260.0, Title: "Rust Native Layer (crates/rich)", Fill: FillSide}),
		NewElementRecord("z-store", &ContainerElement{X: 660.0, Y: 152.0, W: 300.0, H: 260.0, Title: "Server & SQLite Store", Fill: FillSide}),
		tplCard("n-ui", Rect2{X: 104.0, Y: 222.0, W: 190.0, H: 112.0}, "VvWhiteboard", "Dual CanvasView + Native Dock", FillWater, strPtr("terminal")),
		tplCard("n-eng", Rect2{X: 366.0, Y: 222.0, W: 200.0, H: 112.0}, "Engine + Painter", "Spatial + Snap + Ink + Undo", FillLeaf, strPtr("gear")),
		tplCard("n-srv", Rect2{X: 710.0, Y: 196.0, W: 200.0, H: 96.0}, "artifact.entry.*", "SSE replay + rev guard", FillSun, strPtr("cloud")),
		tplCard("n-db", Rect2{X: 710.0, Y: 318.0, W: 200.0, H: 74.0}, "SQLite Store", "sqlc + merge patch", FillPeach, strPtr("database")),
		NewElementRecord("e-1", &ArrowElement{
			From: BoundEndpointSide("n-ui", AnchorE), To: BoundEndpointSide("n-eng", AnchorW),
			Curve: ArrowSmooth, Style: StrokeSolid, StartHead: ArrowHeadNone, EndHead: ArrowHeadArrow,
			StrokeWidth: 1.8, Label: strPtr("60fps"),
		}),
		NewElementRecord("e-2", &ArrowElement{
			From: BoundEndpointSide("n-eng", AnchorE), To: BoundEndpointSide("n-srv", AnchorW),
			Curve: ArrowSmooth, Style: StrokeSolid, StartHead: ArrowHeadNone, EndHead: ArrowHeadArrow,
			StrokeWidth: 1.8, Label: strPtr("ifRev batch"),
		}),
		NewElementRecord("e-3", &ArrowElement{
			From: BoundEndpointSide("n-srv", AnchorS), To: BoundEndpointSide("n-db", AnchorN),
			Curve: ArrowOrthogonal, Style: StrokeDashed, StartHead: ArrowHeadNone, EndHead: ArrowHeadArrow,
			StrokeWidth: 1.8,
		}),
	}
	return doc
}

func buildJourneyDoc(_ *TemplateCopy) BoardDoc {
	doc := DefaultBoardDoc()
	doc.Meta = BoardMeta{Title: "User Journey", Grid: GridDots}
	doc.Elements = []ElementRecord{
		tplTitleEl("j-title", 72.0, 36.0, "Onboarding User Journey"),
		tplSubtitleEl("j-sub", 72.0, 84.0, "Discover -> Install -> First collaborative board in 3 minutes", "3 minutes"),
		NewElementRecord("j-stage-1", &ContainerElement{X: 72.0, Y: 140.0, W: 250.0, H: 320.0, Title: "01 · Discover", Fill: FillWater}),
		NewElementRecord("j-stage-2", &ContainerElement{X: 348.0, Y: 140.0, W: 250.0, H: 320.0, Title: "02 · Setup", Fill: FillSun}),
		NewElementRecord("j-stage-3", &ContainerElement{X: 624.0, Y: 140.0, W: 250.0, H: 320.0, Title: "03 · Ship", Fill: FillLeaf}),
		tplCard("j-c1", Rect2{X: 96.0, Y: 204.0, W: 202.0, H: 106.0}, "Pick Starter Template", "Zero blank-page friction", FillDefault, strPtr("sparkles")),
		tplCard("j-c2", Rect2{X: 372.0, Y: 204.0, W: 202.0, H: 106.0}, "Co-edit with Agent", "Live presence & claims", FillSun, strPtr("mascot")),
		tplCard("j-c3", Rect2{X: 648.0, Y: 204.0, W: 202.0, H: 106.0}, "Export SVG / PNG", "Crisp editorial output", FillLeaf, strPtr("rocket")),
		tplCard("j-pain", Rect2{X: 372.0, Y: 340.0, W: 202.0, H: 92.0}, "Watchout", "Clarify dependencies early", FillBerry, strPtr("warning")),
	}
	return doc
}

func buildQuadrantDoc(_ *TemplateCopy) BoardDoc {
	doc := DefaultBoardDoc()
	doc.Meta = BoardMeta{Title: "Impact / Effort Quadrant", Grid: GridArchitectural}
	doc.Elements = []ElementRecord{
		tplTitleEl("q-title", 72.0, 36.0, "Impact vs. Effort Quadrant"),
		tplSubtitleEl("q-sub", 72.0, 84.0, "Prioritize high-leverage engineering work for Q4", "high-leverage"),
		NewElementRecord("q-x", &ArrowElement{
			From: FreeEndpoint(Point2{X: 72.0, Y: 350.0}), To: FreeEndpoint(Point2{X: 820.0, Y: 350.0}),
			Curve: ArrowStraight, Style: StrokeSolid, StartHead: ArrowHeadNone, EndHead: ArrowHeadArrow,
			StrokeWidth: 2.0, Label: strPtr("Effort ->"),
		}),
		NewElementRecord("q-y", &ArrowElement{
			From: FreeEndpoint(Point2{X: 446.0, Y: 560.0}), To: FreeEndpoint(Point2{X: 446.0, Y: 130.0}),
			Curve: ArrowStraight, Style: StrokeSolid, StartHead: ArrowHeadNone, EndHead: ArrowHeadArrow,
			StrokeWidth: 2.0, Label: strPtr("Impact"),
		}),
		tplCard("q-nw", Rect2{X: 120.0, Y: 170.0, W: 220.0, H: 120.0}, "Quick Wins", "Native Rust stickers & themes", FillLeaf, strPtr("check")),
		tplCard("q-ne", Rect2{X: 540.0, Y: 170.0, W: 220.0, H: 120.0}, "Big Bets", "Dual-layer Painter engine", FillWater, strPtr("rocket")),
		tplCard("q-sw", Rect2{X: 120.0, Y: 390.0, W: 220.0, H: 120.0}, "Fill-ins", "Minor keyboard polish", FillSun, strPtr("lightbulb")),
		tplCard("q-se", Rect2{X: 540.0, Y: 390.0, W: 220.0, H: 120.0}, "Reconsider", "WebView chrome workarounds", FillBerry, strPtr("bug")),
	}
	return doc
}

func buildComparisonDoc(_ *TemplateCopy) BoardDoc {
	doc := DefaultBoardDoc()
	doc.Meta = BoardMeta{Title: "Architecture Comparison", Grid: GridNone}
	doc.Elements = []ElementRecord{
		tplTitleEl("cmp-title", 72.0, 36.0, "Whiteboard Runtime Comparison"),
		tplSubtitleEl("cmp-sub", 72.0, 84.0, "Evaluating WebView vs. Pure-Rust nsh_core Canvas", "Pure-Rust"),
		NewElementRecord("cmp-table", &TableElement{
			X: 72.0, Y: 140.0, W: 760.0, H: 220.0,
			Headers: []string{"Dimension", "WKWebView Runtime", "Native Rust VvWhiteboard"},
			Rows: [][]string{
				{"Rendering & DPI", "Separate web process", "Native Metal tile cache"},
				{"Overlays & IME", "Occluded by NSView", "Unified GPUI overlays"},
				{"Visual Testing", "Blank in shot capture", "Full pixel capture in ui:gallery"},
				{"Undo / Concurrency", "UI string runtime", "Typed Rust ops + rev guard"},
			},
			Fill: FillDefault,
		}),
		tplCard("cmp-takeaway", Rect2{X: 72.0, Y: 392.0, W: 360.0, H: 108.0}, "Decision", "Build once in crates/rich for desktop speed & full testability", FillLeaf, strPtr("shield")),
	}
	return doc
}

package whiteboard

func buildTimelineDoc(copy *TemplateCopy) BoardDoc {
	doc := DefaultBoardDoc()
	doc.Meta = BoardMeta{
		Title: copy.TimelineTitle,
		Grid:  GridArchitectural,
	}
	doc.Elements = []ElementRecord{
		tplTitleEl("t-title", 72.0, 36.0, copy.TimelineTitle),
		tplSubtitleEl("t-sub", 72.0, 84.0, copy.TimelineSubtitle, copy.TimelineHighlight),
		NewElementRecord("tl-main", &TimelineElement{
			X:    72.0,
			Y:    264.0,
			W:    840.0,
			H:    96.0,
			Fill: FillPeach,
			Points: []Point2{
				{X: 76.0, Y: 356.0},
				{X: 240.0, Y: 350.0},
				{X: 430.0, Y: 312.0},
				{X: 640.0, Y: 306.0},
				{X: 890.0, Y: 264.0},
			},
			Milestones: []TimelineMilestone{
				{T: f64Ptr(0.04), Label: copy.Days[0], Kind: MilestoneMajor},
				{T: f64Ptr(0.16), Label: copy.Days[1], Kind: MilestoneMajor},
				{T: f64Ptr(0.27), Label: copy.Days[2], Kind: MilestoneMajor},
				{T: f64Ptr(0.38), Label: "4", Kind: MilestoneMinor},
				{T: f64Ptr(0.49), Label: "5", Kind: MilestoneMinor, Caption: strPtr(copy.RoadCaption)},
				{T: f64Ptr(0.60), Label: "6", Kind: MilestoneMinor},
				{T: f64Ptr(0.72), Label: copy.Days[3], Kind: MilestoneMajor},
				{T: f64Ptr(0.85), Label: copy.Days[4], Kind: MilestoneMajor},
				{T: f64Ptr(0.96), Label: "9", Kind: MilestoneMinor},
			},
		}),
		tplCard("c-1", Rect2{X: 64.0, Y: 174.0, W: 160.0, H: 108.0}, copy.Steps[0][0], copy.Steps[0][1], FillSun, strPtr("berry-lock")),
		tplCard("c-2", Rect2{X: 112.0, Y: 422.0, W: 168.0, H: 120.0}, copy.Steps[1][0], copy.Steps[1][1], FillSun, strPtr("chart-board")),
		tplCard("c-3", Rect2{X: 246.0, Y: 146.0, W: 168.0, H: 110.0}, copy.Steps[2][0], copy.Steps[2][1], FillSun, strPtr("price-tag")),
		tplCard("c-4", Rect2{X: 298.0, Y: 372.0, W: 170.0, H: 108.0}, copy.Steps[3][0], copy.Steps[3][1], FillSun, strPtr("crate")),
		tplCard("c-5", Rect2{X: 640.0, Y: 114.0, W: 176.0, H: 114.0}, copy.Steps[4][0], copy.Steps[4][1], FillPeach, strPtr("storefront")),
		tplCard("c-6", Rect2{X: 752.0, Y: 356.0, W: 176.0, H: 118.0}, copy.Steps[5][0], copy.Steps[5][1], FillPeach, strPtr("bowl")),
		NewElementRecord("s-truck", &StickerElement{X: 462.0, Y: 244.0, W: 112.0, H: 68.0, Sticker: "truck"}),
		NewElementRecord("s-mascot", &StickerElement{X: 752.0, Y: 26.0, W: 72.0, H: 72.0, Sticker: "mascot"}),
		NewElementRecord("t-callout", &TextElement{
			X: 492.0, Y: 404.0, W: 204.0, H: 48.0,
			Variant: TextCallout,
			Label:   copy.Callout,
			Icon:    strPtr("!"),
			Align:   TextAlignLeft,
		}),
		tplStemArrow("a-1", "c-1", AnchorS, Point2{X: 112.0, Y: 354.0}),
		tplStemArrow("a-2", "c-2", AnchorN, Point2{X: 204.0, Y: 352.0}),
		tplStemArrow("a-3", "c-3", AnchorS, Point2{X: 298.0, Y: 338.0}),
		tplStemArrow("a-4", "c-4", AnchorN, Point2{X: 392.0, Y: 320.0}),
		tplStemArrow("a-5", "c-5", AnchorS, Point2{X: 676.0, Y: 300.0}),
		tplStemArrow("a-6", "c-6", AnchorN, Point2{X: 780.0, Y: 282.0}),
		NewElementRecord("a-callout", &ArrowElement{
			From:        BoundEndpointSide("t-callout", AnchorE),
			To:          BoundEndpointSide("c-6", AnchorW),
			Curve:       ArrowSmooth,
			Style:       StrokeSolid,
			StartHead:   ArrowHeadNone,
			EndHead:     ArrowHeadArrow,
			Stroke:      strPtr("#c96e52"),
			StrokeWidth: 1.75,
		}),
	}

	p1 := DefaultPresence()
	p1.ID, p1.Name, p1.Color, p1.X, p1.Y, p1.Rev = "orchestrator", copy.OrchestratorLabel, PresenceCoral, 495.0, 96.0, 1
	p2 := DefaultPresence()
	p2.ID, p2.Name, p2.Color, p2.X, p2.Y, p2.Rev = "w1", copy.TeammateLabel, PresenceTeal, 826.0, 86.0, 1
	p3 := DefaultPresence()
	p3.ID, p3.Name, p3.Color, p3.X, p3.Y, p3.Rev = "user", copy.UserLabel, PresenceBlue, 636.0, 454.0, 1
	doc.Presences = []Presence{p1, p2, p3}
	return doc
}

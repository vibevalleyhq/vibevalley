package canvas

import (
	"fmt"
	"slices"
	"strings"
)

// TemplateKind selects one of the 6 starter whiteboard templates.
type TemplateKind string

const (
	TemplateTimeline     TemplateKind = "timeline"
	TemplateWorkshop     TemplateKind = "workshop"
	TemplateArchitecture TemplateKind = "architecture"
	TemplateUserJourney  TemplateKind = "user-journey"
	TemplateQuadrant     TemplateKind = "quadrant"
	TemplateComparison   TemplateKind = "comparison"
)

// AllTemplateKinds lists all 6 starter templates.
var AllTemplateKinds = [6]TemplateKind{
	TemplateTimeline,
	TemplateWorkshop,
	TemplateArchitecture,
	TemplateUserJourney,
	TemplateQuadrant,
	TemplateComparison,
}

// TemplateCopy holds localized copy for starter templates.
type TemplateCopy struct {
	TimelineTitle     string
	TimelineSubtitle  string
	TimelineHighlight string
	Days              [5]string
	RoadCaption       string
	Steps             [6][2]string
	Callout           string
	ArchTitle         string
	ArchSubtitle      string
	ArchHighlight     string
	UserLabel         string
	OrchestratorLabel string
	TeammateLabel     string
}

// TemplateCopyZh returns Simplified Chinese starter template copy.
func TemplateCopyZh() TemplateCopy {
	return TemplateCopy{
		TimelineTitle:     "产品发布时间线",
		TimelineSubtitle:  "从方案锁定到正式交付上线：全链路协同冲刺 12 天",
		TimelineHighlight: "12 天",
		Days:              [5]string{"Day 1", "Day 2", "Day 3", "Day 7", "Day 8"},
		RoadCaption:       "联调冲刺 4 天",
		Steps: [6][2]string{
			{"锁定核心范围", "核心功能已拍板"},
			{"确认发布清单", "拆解到每天交付物"},
			{"确定资源预算", "算力与配额已就位"},
			{"批产核心模块", "23 项任务并发推进"},
			{"准点抵达验收", "进入主站发布通道"},
			{"灰度与全量验证", "先验 12 组，再放量 500"},
		},
		Callout:           "合包检查需等待终版配置锁定",
		ArchTitle:         "VibeValley 原生白板架构",
		ArchSubtitle:      "双层 Painter 渲染与并发 Entry 同步，端到端延迟 < 16 ms",
		ArchHighlight:     "< 16 ms",
		UserLabel:         "研发",
		OrchestratorLabel: "主助手",
		TeammateLabel:     "老周",
	}
}

// TemplateCopyEn returns English starter template copy.
func TemplateCopyEn() TemplateCopy {
	return TemplateCopy{
		TimelineTitle:     "Launch Timeline",
		TimelineSubtitle:  "From locked scope to holiday delivery in 12 days",
		TimelineHighlight: "12 days",
		Days:              [5]string{"Day 1", "Day 2", "Day 3", "Day 7", "Day 8"},
		RoadCaption:       "4 days integration",
		Steps: [6][2]string{
			{"Lock scope", "Core milestones frozen"},
			{"Build forecast", "Break down deliverables"},
			{"Lock pricing", "Compute & budget set"},
			{"Produce core", "23 tasks in parallel"},
			{"Arrive on site", "Staging gate green"},
			{"Verification run", "12 canary, then 500"},
		},
		Callout:           "Final packaging waits on locked configuration",
		ArchTitle:         "Native Rust Whiteboard Architecture",
		ArchSubtitle:      "Dual-layer Painter rendering with entry concurrency < 16 ms",
		ArchHighlight:     "< 16 ms",
		UserLabel:         "Dev",
		OrchestratorLabel: "Orchestrator",
		TeammateLabel:     "Zhou",
	}
}

// BuildTemplateDoc constructs a starter BoardDoc with sequential z-order and auto-parented container children.
func BuildTemplateDoc(kind TemplateKind, copy *TemplateCopy) BoardDoc {
	var doc BoardDoc
	switch kind {
	case TemplateTimeline:
		doc = buildTimelineDoc(copy)
	case TemplateWorkshop:
		doc = buildWorkshopDoc(copy)
	case TemplateArchitecture:
		doc = buildArchitectureDoc(copy)
	case TemplateUserJourney:
		doc = buildJourneyDoc(copy)
	case TemplateQuadrant:
		doc = buildQuadrantDoc(copy)
	case TemplateComparison:
		doc = buildComparisonDoc(copy)
	default:
		doc = buildTimelineDoc(copy)
	}
	for idx := range doc.Elements {
		doc.Elements[idx].Z = int32(idx + 1)
	}
	lookup := doc.RectLookup()
	type contBox struct {
		id   ElementID
		rect Rect2
	}
	var containers []contBox
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if el.IsContainer() {
			if r, ok := lookup[el.ID]; ok {
				containers = append(containers, contBox{id: el.ID, rect: r})
			}
		}
	}
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if el.IsContainer() || el.IsArrow() || el.ParentID != nil {
			continue
		}
		if r, ok := lookup[el.ID]; ok {
			center := r.Center()
			for _, container := range slices.Backward(containers) {
				if container.rect.ContainsPoint(center) {
					cid := container.id
					el.ParentID = &cid
					break
				}
			}
		}
	}
	return doc
}

// BuildTemplateWrites builds the full list of store writes for a starter template.
func BuildTemplateWrites(kind TemplateKind, copy *TemplateCopy) []WhiteboardWriteInput {
	doc := BuildTemplateDoc(kind, copy)
	writes := make([]WhiteboardWriteInput, 0, len(doc.Elements)+len(doc.Presences)+1)
	writes = append(writes, EncodeMetaWrite(&doc.Meta))
	for i := range doc.Elements {
		writes = append(writes, EncodeElementWrite(&doc.Elements[i], false))
	}
	for i := range doc.Presences {
		writes = append(writes, EncodePresenceWrite(&doc.Presences[i]))
	}
	return writes
}

// Shared template builder helpers.

func tplCard(id string, rect Rect2, title, body string, fill WbFill, sticker *string) ElementRecord {
	return NewElementRecord(ElementID(id), &ShapeElement{
		X:           rect.X,
		Y:           rect.Y,
		W:           rect.W,
		H:           rect.H,
		Shape:       ShapeCard,
		Title:       title,
		Body:        body,
		Fill:        fill,
		StrokeStyle: StrokeSolid,
		Sticker:     cloneStrPtr(sticker),
		Align:       TextAlignCenter,
	})
}

func tplTitleEl(id string, x, y float64, text string) ElementRecord {
	return NewElementRecord(ElementID(id), &TextElement{
		X:       x,
		Y:       y,
		W:       680.0,
		H:       48.0,
		Variant: TextTitle,
		Label:   text,
		Align:   TextAlignLeft,
	})
}

func tplSubtitleEl(id string, x, y float64, text, highlight string) ElementRecord {
	return NewElementRecord(ElementID(id), &TextElement{
		X:         x,
		Y:         y,
		W:         700.0,
		H:         28.0,
		Variant:   TextSubtitle,
		Label:     text,
		Highlight: new(highlight),
		Align:     TextAlignLeft,
	})
}

func tplStemArrow(id, fromID string, side AnchorSide, to Point2) ElementRecord {
	return NewElementRecord(ElementID(id), &ArrowElement{
		From:        BoundEndpointSide(ElementID(fromID), side),
		To:          FreeEndpoint(to),
		Curve:       ArrowStraight,
		Style:       StrokeSolid,
		StartHead:   ArrowHeadNone,
		EndHead:     ArrowHeadNone,
		Stroke:      new("#c96e52"),
		StrokeWidth: 1.6,
	})
}

func tplStickyEl(id string, rect Rect2, title string, fill WbFill) ElementRecord {
	return NewElementRecord(ElementID(id), &ShapeElement{
		X:           rect.X,
		Y:           rect.Y,
		W:           rect.W,
		H:           rect.H,
		Shape:       ShapeSticky,
		Title:       title,
		Fill:        fill,
		StrokeStyle: StrokeSolid,
		Align:       TextAlignCenter,
	})
}

func tplPillEl(id string, rect Rect2, title string, fill WbFill, roundedBar bool) ElementRecord {
	shape := ShapePill
	if roundedBar {
		shape = ShapeRounded
	}
	return NewElementRecord(ElementID(id), &ShapeElement{
		X:           rect.X,
		Y:           rect.Y,
		W:           rect.W,
		H:           rect.H,
		Shape:       shape,
		Title:       title,
		Fill:        fill,
		StrokeStyle: StrokeSolid,
		Align:       TextAlignCenter,
	})
}

func tplConnectorArrow(id, fromID string, fromSide AnchorSide, toID string, toSide AnchorSide, head ArrowHead) ElementRecord {
	return NewElementRecord(ElementID(id), &ArrowElement{
		From:        BoundEndpointSide(ElementID(fromID), fromSide),
		To:          BoundEndpointSide(ElementID(toID), toSide),
		Curve:       ArrowStraight,
		Style:       StrokeSolid,
		StartHead:   ArrowHeadNone,
		EndHead:     head,
		Stroke:      new("#4a4540"),
		StrokeWidth: 1.5,
	})
}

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
				{T: new(0.04), Label: copy.Days[0], Kind: MilestoneMajor},
				{T: new(0.16), Label: copy.Days[1], Kind: MilestoneMajor},
				{T: new(0.27), Label: copy.Days[2], Kind: MilestoneMajor},
				{T: new(0.38), Label: "4", Kind: MilestoneMinor},
				{T: new(0.49), Label: "5", Kind: MilestoneMinor, Caption: new(copy.RoadCaption)},
				{T: new(0.60), Label: "6", Kind: MilestoneMinor},
				{T: new(0.72), Label: copy.Days[3], Kind: MilestoneMajor},
				{T: new(0.85), Label: copy.Days[4], Kind: MilestoneMajor},
				{T: new(0.96), Label: "9", Kind: MilestoneMinor},
			},
		}),
		tplCard("c-1", Rect2{X: 64.0, Y: 174.0, W: 160.0, H: 108.0}, copy.Steps[0][0], copy.Steps[0][1], FillSun, new("berry-lock")),
		tplCard("c-2", Rect2{X: 112.0, Y: 422.0, W: 168.0, H: 120.0}, copy.Steps[1][0], copy.Steps[1][1], FillSun, new("chart-board")),
		tplCard("c-3", Rect2{X: 246.0, Y: 146.0, W: 168.0, H: 110.0}, copy.Steps[2][0], copy.Steps[2][1], FillSun, new("price-tag")),
		tplCard("c-4", Rect2{X: 298.0, Y: 372.0, W: 170.0, H: 108.0}, copy.Steps[3][0], copy.Steps[3][1], FillSun, new("crate")),
		tplCard("c-5", Rect2{X: 640.0, Y: 114.0, W: 176.0, H: 114.0}, copy.Steps[4][0], copy.Steps[4][1], FillPeach, new("storefront")),
		tplCard("c-6", Rect2{X: 752.0, Y: 356.0, W: 176.0, H: 118.0}, copy.Steps[5][0], copy.Steps[5][1], FillPeach, new("bowl")),
		NewElementRecord("s-truck", &StickerElement{X: 462.0, Y: 244.0, W: 112.0, H: 68.0, Sticker: "truck"}),
		NewElementRecord("s-mascot", &StickerElement{X: 752.0, Y: 26.0, W: 72.0, H: 72.0, Sticker: "mascot"}),
		NewElementRecord("t-callout", &TextElement{
			X: 492.0, Y: 404.0, W: 204.0, H: 48.0,
			Variant: TextCallout,
			Label:   copy.Callout,
			Icon:    new("!"),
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
			Stroke:      new("#c96e52"),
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

func buildArchitectureDoc(copy *TemplateCopy) BoardDoc {
	doc := DefaultBoardDoc()
	doc.Meta = BoardMeta{Title: copy.ArchTitle, Grid: GridArchitectural}
	doc.Elements = []ElementRecord{
		tplTitleEl("ar-title", 72.0, 36.0, copy.ArchTitle),
		tplSubtitleEl("ar-sub", 72.0, 84.0, copy.ArchSubtitle, copy.ArchHighlight),
		NewElementRecord("z-core", &ContainerElement{X: 72.0, Y: 152.0, W: 540.0, H: 260.0, Title: "Rust Native Layer (crates/rich)", Fill: FillSide}),
		NewElementRecord("z-store", &ContainerElement{X: 660.0, Y: 152.0, W: 300.0, H: 260.0, Title: "Server & SQLite Store", Fill: FillSide}),
		tplCard("n-ui", Rect2{X: 104.0, Y: 222.0, W: 190.0, H: 112.0}, "VvWhiteboard", "Dual CanvasView + Native Dock", FillWater, new("terminal")),
		tplCard("n-eng", Rect2{X: 366.0, Y: 222.0, W: 200.0, H: 112.0}, "Engine + Painter", "Spatial + Snap + Ink + Undo", FillLeaf, new("gear")),
		tplCard("n-srv", Rect2{X: 710.0, Y: 196.0, W: 200.0, H: 96.0}, "artifact.entry.*", "SSE replay + rev guard", FillSun, new("cloud")),
		tplCard("n-db", Rect2{X: 710.0, Y: 318.0, W: 200.0, H: 74.0}, "SQLite Store", "sqlc + merge patch", FillPeach, new("database")),
		NewElementRecord("e-1", &ArrowElement{
			From: BoundEndpointSide("n-ui", AnchorE), To: BoundEndpointSide("n-eng", AnchorW),
			Curve: ArrowSmooth, Style: StrokeSolid, StartHead: ArrowHeadNone, EndHead: ArrowHeadArrow,
			StrokeWidth: 1.8, Label: new("60fps"),
		}),
		NewElementRecord("e-2", &ArrowElement{
			From: BoundEndpointSide("n-eng", AnchorE), To: BoundEndpointSide("n-srv", AnchorW),
			Curve: ArrowSmooth, Style: StrokeSolid, StartHead: ArrowHeadNone, EndHead: ArrowHeadArrow,
			StrokeWidth: 1.8, Label: new("ifRev batch"),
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
		tplCard("j-c1", Rect2{X: 96.0, Y: 204.0, W: 202.0, H: 106.0}, "Pick Starter Template", "Zero blank-page friction", FillDefault, new("sparkles")),
		tplCard("j-c2", Rect2{X: 372.0, Y: 204.0, W: 202.0, H: 106.0}, "Co-edit with Agent", "Live presence & claims", FillSun, new("mascot")),
		tplCard("j-c3", Rect2{X: 648.0, Y: 204.0, W: 202.0, H: 106.0}, "Export SVG / PNG", "Crisp editorial output", FillLeaf, new("rocket")),
		tplCard("j-pain", Rect2{X: 372.0, Y: 340.0, W: 202.0, H: 92.0}, "Watchout", "Clarify dependencies early", FillBerry, new("warning")),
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
			StrokeWidth: 2.0, Label: new("Effort ->"),
		}),
		NewElementRecord("q-y", &ArrowElement{
			From: FreeEndpoint(Point2{X: 446.0, Y: 560.0}), To: FreeEndpoint(Point2{X: 446.0, Y: 130.0}),
			Curve: ArrowStraight, Style: StrokeSolid, StartHead: ArrowHeadNone, EndHead: ArrowHeadArrow,
			StrokeWidth: 2.0, Label: new("Impact"),
		}),
		tplCard("q-nw", Rect2{X: 120.0, Y: 170.0, W: 220.0, H: 120.0}, "Quick Wins", "Native Rust stickers & themes", FillLeaf, new("check")),
		tplCard("q-ne", Rect2{X: 540.0, Y: 170.0, W: 220.0, H: 120.0}, "Big Bets", "Dual-layer Painter engine", FillWater, new("rocket")),
		tplCard("q-sw", Rect2{X: 120.0, Y: 390.0, W: 220.0, H: 120.0}, "Fill-ins", "Minor keyboard polish", FillSun, new("lightbulb")),
		tplCard("q-se", Rect2{X: 540.0, Y: 390.0, W: 220.0, H: 120.0}, "Reconsider", "WebView chrome workarounds", FillBerry, new("bug")),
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
		tplCard("cmp-takeaway", Rect2{X: 72.0, Y: 392.0, W: 360.0, H: 108.0}, "Decision", "Build once in crates/rich for desktop speed & full testability", FillLeaf, new("shield")),
	}
	return doc
}

func buildWorkshopDoc(copy *TemplateCopy) BoardDoc {
	isEn := copy.UserLabel == "Dev"
	var boardTitle, boardSub, c1T, c2T, c3T, c4T, c5T string
	var whoTexts, promiseTexts, channelTexts [4]string
	var riskTexts [6]string
	var dates, milestones, leads [3]string
	var proposalNote, kenjiName, rosaName string

	if isEn {
		boardTitle, boardSub = "Client Portal launch workshop", "Fernbrook"
		c1T, c2T, c3T, c4T, c5T = "Who it's for", "What we promise", "Where it shows up", "Open risks", "Launch plan"
		whoTexts = [4]string{
			"Ops leads at 50-500 person shops",
			"Teams texting job photos to clients",
			"Fernbrook Pro accounts",
			"Office managers who send quotes",
		}
		promiseTexts = [4]string{
			"Clients see the tech on the way",
			"Approve and pay from one link",
			"No app to download",
			"Every job photo in one place",
		}
		channelTexts = [4]string{
			"Launch webinar, Nov 18",
			"In-app banner for Pro admins",
			"Email to 4,200 admins",
			"Founder post on LinkedIn",
		}
		riskTexts = [6]string{
			"Payments not live in Canada",
			"Support load in week one",
			"Help articles not translated",
			"No lead for the status page",
			"Decide Canada go-live by Nov 4",
			"Canned replies ready by Nov 11",
		}
		dates = [3]string{"Nov 4", "Nov 11", "Nov 18"}
		milestones = [3]string{
			"Beta opens to 20 Pro customers",
			"Help center live, support trained",
			"Webinar, email and in-app banner",
		}
		leads = [3]string{"Theo", "Nadia", "Rosa"}
		proposalNote = "First moves and dates are my proposals, not agreed. Tell me which to change."
		kenjiName, rosaName = "Kenji", "Rosa"
	} else {
		boardTitle, boardSub = "客户门户启动工作坊", "VibeValley Studio"
		c1T, c2T, c3T, c4T, c5T = "面向人群", "核心承诺", "触达渠道", "待解风险", "上线计划"
		whoTexts = [4]string{
			"50–500 人规模服务机构负责人",
			"习惯发现场照片给客户的团队",
			"Fernbrook 专业版账号",
			"负责报价跟进的运营主管",
		}
		promiseTexts = [4]string{
			"客户实时查看技师在途进度",
			"单条链接完成确认与支付",
			"无需下载额外客户端",
			"现场交付照片集中归档",
		}
		channelTexts = [4]string{
			"11 月 18 日上线发布会",
			"专业版管理员应用内横幅",
			"向 4,200 位管理员发邮件",
			"创始人动态专栏宣发",
		}
		riskTexts = [6]string{
			"加拿大地区支付尚未开通",
			"首周客服咨询压力",
			"帮助中心暂未翻译",
			"状态页尚未定负责人",
			"11 月 4 日前拍板加拿大上线",
			"11 月 11 日前备好标准话术",
		}
		dates = [3]string{"11月4日", "11月11日", "11月18日"}
		milestones = [3]string{
			"向 20 位专业版客户开启内测",
			"帮助中心上线，客服培训完成",
			"发布会、邮件及应用内横幅上线",
		}
		leads = [3]string{"林舟", "苏晴", "陈默"}
		proposalNote = "初版排期与方案是我先拟的建议，还没定稿，告诉我需要改哪几项。"
		kenjiName, rosaName = "林舟", "陈默"
	}

	elements := []ElementRecord{
		NewElementRecord("ws-title", &TextElement{
			X: 56.0, Y: 26.0, W: 720.0, H: 44.0,
			Variant: TextTitle, Label: boardTitle, Align: TextAlignLeft, FontSize: new(float32(26.0)),
		}),
		NewElementRecord("ws-sub", &TextElement{
			X: 56.0, Y: 68.0, W: 360.0, H: 24.0,
			Variant: TextSubtitle, Label: boardSub, Align: TextAlignLeft, FontSize: new(float32(14.0)),
		}),
		NewElementRecord("ws-c-who", &ContainerElement{X: 56.0, Y: 136.0, W: 300.0, H: 244.0, Title: c1T, Fill: FillSide}),
		NewElementRecord("ws-c-promise", &ContainerElement{X: 386.0, Y: 136.0, W: 300.0, H: 244.0, Title: c2T, Fill: FillSide}),
		NewElementRecord("ws-c-channel", &ContainerElement{X: 716.0, Y: 136.0, W: 300.0, H: 244.0, Title: c3T, Fill: FillSide}),
		NewElementRecord("ws-c-risks", &ContainerElement{X: 56.0, Y: 428.0, W: 436.0, H: 224.0, Title: c4T, Fill: FillSide}),
		NewElementRecord("ws-c-plan", &ContainerElement{X: 522.0, Y: 428.0, W: 494.0, H: 224.0, Title: c5T, Fill: FillSide}),
	}

	for i, label := range whoTexts {
		col := float64(i % 2)
		row := float64(i / 2)
		elements = append(elements, tplStickyEl(fmt.Sprintf("ws-who-%d", i+1), Rect2{X: 70.0 + col*142.0, Y: 150.0 + row*112.0, W: 130.0, H: 100.0}, label, FillSun))
	}
	for i, label := range promiseTexts {
		col := float64(i % 2)
		row := float64(i / 2)
		elements = append(elements, tplStickyEl(fmt.Sprintf("ws-promise-%d", i+1), Rect2{X: 400.0 + col*142.0, Y: 150.0 + row*112.0, W: 130.0, H: 100.0}, label, FillLeaf))
	}
	for i, label := range channelTexts {
		col := float64(i % 2)
		row := float64(i / 2)
		elements = append(elements, tplStickyEl(fmt.Sprintf("ws-chan-%d", i+1), Rect2{X: 730.0 + col*142.0, Y: 150.0 + row*112.0, W: 130.0, H: 100.0}, label, FillWater))
	}
	for i, label := range riskTexts {
		col := float64(i % 3)
		row := float64(i / 3)
		elements = append(elements, tplStickyEl(fmt.Sprintf("ws-risk-%d", i+1), Rect2{X: 70.0 + col*140.0, Y: 442.0 + row*102.0, W: 128.0, H: 90.0}, label, FillBerry))
	}

	for i := range 3 {
		rowY := 450.0 + float64(i)*70.0
		tone := FillSide
		if i == 2 {
			tone = FillLavender
		}
		dID := fmt.Sprintf("ws-d-%d", i+1)
		mID := fmt.Sprintf("ws-m-%d", i+1)
		lID := fmt.Sprintf("ws-l-%d", i+1)
		elements = append(elements,
			tplPillEl(dID, Rect2{X: 540.0, Y: rowY, W: 78.0, H: 36.0}, dates[i], tone, false),
			tplPillEl(mID, Rect2{X: 642.0, Y: rowY, W: 266.0, H: 36.0}, milestones[i], tone, true),
			tplPillEl(lID, Rect2{X: 924.0, Y: rowY, W: 74.0, H: 36.0}, leads[i], tone, false),
			tplConnectorArrow(fmt.Sprintf("ws-hd-%d", i+1), dID, AnchorE, mID, AnchorW, ArrowHeadNone),
			tplConnectorArrow(fmt.Sprintf("ws-hl-%d", i+1), mID, AnchorE, lID, AnchorW, ArrowHeadNone),
		)
	}
	elements = append(elements,
		tplConnectorArrow("ws-vd-1", "ws-d-1", AnchorS, "ws-d-2", AnchorN, ArrowHeadArrow),
		tplConnectorArrow("ws-vd-2", "ws-d-2", AnchorS, "ws-d-3", AnchorN, ArrowHeadArrow),
	)

	p1 := DefaultPresence()
	p1.ID, p1.Name, p1.Color, p1.X, p1.Y, p1.Rev = "kenji", kenjiName, PresenceLeaf, 344.0, 388.0, 1
	p2 := DefaultPresence()
	p2.ID, p2.Name, p2.Color, p2.X, p2.Y, p2.Rev = "rosa", rosaName, PresenceBlue, 906.0, 388.0, 1
	p3 := DefaultPresence()
	p3.ID, p3.Name, p3.Color, p3.X, p3.Y, p3.Status, p3.Rev = "orchestrator", copy.OrchestratorLabel, PresenceCoral, 212.0, 658.0, new(proposalNote), 1

	doc := DefaultBoardDoc()
	doc.Meta = BoardMeta{Title: boardTitle, Grid: GridArchitectural}
	doc.Elements = elements
	doc.Presences = []Presence{p1, p2, p3}
	return doc
}

// StickerCategory groups built-in editorial stickers by domain.
type StickerCategory string

const (
	StickerLaunch      StickerCategory = "launch"
	StickerBusiness    StickerCategory = "business"
	StickerEngineering StickerCategory = "engineering"
	StickerStatus      StickerCategory = "status"
	StickerPeople      StickerCategory = "people"
	StickerTransport   StickerCategory = "transport"
)

// AllStickerCategories lists all 6 sticker categories.
var AllStickerCategories = [6]StickerCategory{
	StickerLaunch,
	StickerBusiness,
	StickerEngineering,
	StickerStatus,
	StickerPeople,
	StickerTransport,
}

// StickerSpec defines a built-in pure-vector sticker.
type StickerSpec struct {
	ID       string
	Category StickerCategory
	SVG      string
}

// Stickers contains all 25 built-in pure-vector stickers (zero <text> elements).
var Stickers = []StickerSpec{
	{
		ID:       "berry-lock",
		Category: StickerLaunch,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M24 22c-6-6-10-4-12 2 6 3 10 2 14-1zm12 0c6-6 10-4 12 2-6 3-10 2-14-1z" fill="#74a046" stroke="#2a2520" stroke-width="2" stroke-linejoin="round"/><circle cx="24" cy="30" r="8" fill="#8b63a8" stroke="#2a2520" stroke-width="2"/><circle cx="34" cy="27" r="8" fill="#9a72b8" stroke="#2a2520" stroke-width="2"/><circle cx="30" cy="36" r="8" fill="#7c5699" stroke="#2a2520" stroke-width="2"/><path d="M40 38v-4a6 6 0 0 1 12 0v4" fill="none" stroke="#2a2520" stroke-width="2.2" stroke-linecap="round"/><rect x="37" y="38" width="18" height="15" rx="4" fill="#a8c3e8" stroke="#2a2520" stroke-width="2"/><circle cx="46" cy="45" r="2.2" fill="#2a2520"/></svg>`,
	},
	{
		ID:       "price-tag",
		Category: StickerBusiness,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M18 14c-6 0-8 7-3 11" fill="none" stroke="#8b5a2b" stroke-width="2" stroke-linecap="round"/><path d="M18 14h24l12 16-22 22-14-14z" fill="#f3b07a" stroke="#2a2520" stroke-width="2" stroke-linejoin="round"/><circle cx="25" cy="22" r="3" fill="#fcfcfb" stroke="#2a2520" stroke-width="1.8"/><path d="M35 26v16M39 29.5c-2.5-1.5-7.5-1-7.5 2 0 3.2 8 2.6 8 6.2 0 2.8-5.5 3.2-8.2 1.4" fill="none" stroke="#2a2520" stroke-width="2.2" stroke-linecap="round"/></svg>`,
	},
	{
		ID:       "chart-board",
		Category: StickerBusiness,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect x="12" y="10" width="40" height="44" rx="5" fill="#d9c6a3" stroke="#2a2520" stroke-width="2"/><rect x="17" y="15" width="30" height="34" rx="2" fill="#fcfcfb" stroke="#2a2520" stroke-width="1.6"/><rect x="24" y="7" width="16" height="6" rx="3" fill="#e5a93c" stroke="#2a2520" stroke-width="1.8"/><rect x="21" y="36" width="5" height="9" fill="#74a046" stroke="#2a2520" stroke-width="1.4"/><rect x="29" y="30" width="5" height="15" fill="#e5a93c" stroke="#2a2520" stroke-width="1.4"/><rect x="37" y="22" width="5" height="23" fill="#dd6f57" stroke="#2a2520" stroke-width="1.4"/><path d="M21 31l10-7 10-8" fill="none" stroke="#2a2520" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
	},
	{
		ID:       "crate",
		Category: StickerBusiness,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><circle cx="24" cy="24" r="6" fill="#8b63a8" stroke="#2a2520" stroke-width="1.8"/><circle cx="33" cy="22" r="6.5" fill="#9a72b8" stroke="#2a2520" stroke-width="1.8"/><circle cx="42" cy="25" r="6" fill="#7c5699" stroke="#2a2520" stroke-width="1.8"/><circle cx="29" cy="29" r="6" fill="#8b63a8" stroke="#2a2520" stroke-width="1.8"/><circle cx="38" cy="29" r="6" fill="#9a72b8" stroke="#2a2520" stroke-width="1.8"/><rect x="13" y="30" width="38" height="22" rx="3" fill="#d9a86c" stroke="#2a2520" stroke-width="2"/><path d="M13 38h38M13 45h38M25 30v22M39 30v22" stroke="#2a2520" stroke-width="1.6"/></svg>`,
	},
	{
		ID:       "storefront",
		Category: StickerBusiness,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect x="12" y="26" width="40" height="28" rx="3" fill="#f7e8c4" stroke="#2a2520" stroke-width="2"/><path d="M10 14h44l3 12H7z" fill="#dd6f57" stroke="#2a2520" stroke-width="2" stroke-linejoin="round"/><path d="M21 14v12M32 14v12M43 14v12" stroke="#fcfcfb" stroke-width="2.6"/><rect x="26" y="36" width="12" height="18" rx="2" fill="#e5a93c" stroke="#2a2520" stroke-width="1.8"/><rect x="16" y="33" width="7" height="9" rx="1.5" fill="#9fc5e8" stroke="#2a2520" stroke-width="1.6"/><rect x="41" y="33" width="7" height="9" rx="1.5" fill="#9fc5e8" stroke="#2a2520" stroke-width="1.6"/></svg>`,
	},
	{
		ID:       "bowl",
		Category: StickerLaunch,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M44 12L35 28" stroke="#8b5a2b" stroke-width="3.5" stroke-linecap="round"/><path d="M12 28h40c0 14-8 24-20 24S12 42 12 28z" fill="#9d96e0" stroke="#2a2520" stroke-width="2" stroke-linejoin="round"/><ellipse cx="32" cy="28" rx="20" ry="6" fill="#cfcbf5" stroke="#2a2520" stroke-width="2"/><ellipse cx="32" cy="29" rx="15" ry="4" fill="#6f5396"/></svg>`,
	},
	{
		ID:       "truck",
		Category: StickerTransport,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 96 64"><rect x="8" y="16" width="50" height="32" rx="4" fill="#89b8e6" stroke="#2a2520" stroke-width="2.2"/><path d="M58 24h16l10 11v13H58z" fill="#f3b07a" stroke="#2a2520" stroke-width="2.2" stroke-linejoin="round"/><path d="M62 28h10l6 7H62z" fill="#dcebf8" stroke="#2a2520" stroke-width="1.6" stroke-linejoin="round"/><path d="M14 26h36M14 34h28" stroke="#fcfcfb" stroke-width="2.2" stroke-linecap="round"/><circle cx="24" cy="49" r="7" fill="#5e5852" stroke="#2a2520" stroke-width="2"/><circle cx="24" cy="49" r="2.8" fill="#f6f5f3"/><circle cx="72" cy="49" r="7" fill="#5e5852" stroke="#2a2520" stroke-width="2"/><circle cx="72" cy="49" r="2.8" fill="#f6f5f3"/></svg>`,
	},
	{
		ID:       "mascot",
		Category: StickerPeople,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M24 14l4-6 4 5 5-5 3 6" fill="#74a046" stroke="#2a2520" stroke-width="2" stroke-linejoin="round"/><circle cx="32" cy="32" r="16" fill="#e8b8cc" stroke="#2a2520" stroke-width="2.2"/><circle cx="32" cy="32" r="11" fill="#f8e8ef" stroke="#2a2520" stroke-width="1.5"/><circle cx="27" cy="30" r="2.4" fill="#2a2520"/><circle cx="37" cy="30" r="2.4" fill="#2a2520"/><path d="M26 36c2.5 3.5 9.5 3.5 12 0" fill="none" stroke="#2a2520" stroke-width="2" stroke-linecap="round"/><path d="M16 32l-7-4M48 32l7-4M25 47l-3 9M39 47l3 9" stroke="#74a046" stroke-width="3" stroke-linecap="round"/></svg>`,
	},
	{
		ID:       "warning",
		Category: StickerStatus,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M32 10L8 52h48z" fill="#ffe380" stroke="#2a2520" stroke-width="2.2" stroke-linejoin="round"/><path d="M32 25v14" stroke="#2a2520" stroke-width="3" stroke-linecap="round"/><circle cx="32" cy="45" r="2.4" fill="#2a2520"/></svg>`,
	},
	{
		ID:       "lightbulb",
		Category: StickerLaunch,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M22 36c-4-4-6-9-6-14a16 16 0 0 1 32 0c0 5-2 10-6 14l-2 6H24z" fill="#ffe380" stroke="#2a2520" stroke-width="2.2" stroke-linejoin="round"/><rect x="25" y="42" width="14" height="6" rx="2" fill="#d4d0ca" stroke="#2a2520" stroke-width="2"/><rect x="27" y="48" width="10" height="5" rx="2" fill="#aca59e" stroke="#2a2520" stroke-width="1.8"/></svg>`,
	},
	{
		ID:       "rocket",
		Category: StickerLaunch,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M32 8c10 8 14 20 12 32H20C18 28 22 16 32 8z" fill="#fcfcfb" stroke="#2a2520" stroke-width="2.2" stroke-linejoin="round"/><path d="M20 30l-8 8 8 4M44 30l8 8-8 4" fill="#dd6f57" stroke="#2a2520" stroke-width="2" stroke-linejoin="round"/><circle cx="32" cy="24" r="5" fill="#89b8e6" stroke="#2a2520" stroke-width="2"/><path d="M26 42l6 13 6-13" fill="#e5a93c" stroke="#2a2520" stroke-width="1.8" stroke-linejoin="round"/></svg>`,
	},
	{
		ID:       "flag",
		Category: StickerLaunch,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M18 10v44" stroke="#2a2520" stroke-width="2.6" stroke-linecap="round"/><path d="M18 13h28l-6 9 6 9H18z" fill="#dd6f57" stroke="#2a2520" stroke-width="2" stroke-linejoin="round"/></svg>`,
	},
	{
		ID:       "calendar",
		Category: StickerLaunch,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect x="10" y="14" width="44" height="40" rx="6" fill="#fcfcfb" stroke="#2a2520" stroke-width="2.2"/><path d="M10 24h44" stroke="#2a2520" stroke-width="2"/><path d="M21 9v8M43 9v8" stroke="#2a2520" stroke-width="2.6" stroke-linecap="round"/><circle cx="24" cy="36" r="3" fill="#dd6f57"/><circle cx="34" cy="36" r="3" fill="#74a046"/><circle cx="44" cy="36" r="3" fill="#e5a93c"/></svg>`,
	},
	{
		ID:       "clock",
		Category: StickerStatus,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><circle cx="32" cy="32" r="21" fill="#fcfcfb" stroke="#2a2520" stroke-width="2.2"/><circle cx="32" cy="32" r="17" fill="#fff4d8"/><path d="M32 19v13l9 6" fill="none" stroke="#2a2520" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
	},
	{
		ID:       "check",
		Category: StickerStatus,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><circle cx="32" cy="32" r="21" fill="#b4cb7c" stroke="#2a2520" stroke-width="2.2"/><path d="M22 33l7 7 14-16" fill="none" stroke="#2a2520" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
	},
	{
		ID:       "sparkles",
		Category: StickerStatus,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M28 10l4 14 14 4-14 4-4 14-4-14-14-4 14-4z" fill="#ffe380" stroke="#2a2520" stroke-width="2" stroke-linejoin="round"/><path d="M48 38l2.5 7 7 2.5-7 2.5-2.5 7-2.5-7-7-2.5 7-2.5z" fill="#f3b07a" stroke="#2a2520" stroke-width="1.8" stroke-linejoin="round"/></svg>`,
	},
	{
		ID:       "database",
		Category: StickerEngineering,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M16 18v28c0 5 7.2 8 16 8s16-3 16-8V18z" fill="#b5d3ed" stroke="#2a2520" stroke-width="2"/><ellipse cx="32" cy="18" rx="16" ry="6.5" fill="#e1effa" stroke="#2a2520" stroke-width="2"/><path d="M16 32c0 4 7.2 6.5 16 6.5s16-2.5 16-6.5" fill="none" stroke="#2a2520" stroke-width="1.8"/></svg>`,
	},
	{
		ID:       "cloud",
		Category: StickerEngineering,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M19 46h28a10 10 0 0 0 1-19.9A13 13 0 0 0 22.8 22a11 11 0 0 0-3.8 24z" fill="#dcebf8" stroke="#2a2520" stroke-width="2.2" stroke-linejoin="round"/></svg>`,
	},
	{
		ID:       "target",
		Category: StickerLaunch,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><circle cx="32" cy="32" r="21" fill="#fcfcfb" stroke="#2a2520" stroke-width="2.2"/><circle cx="32" cy="32" r="14" fill="#dd6f57" stroke="#2a2520" stroke-width="1.8"/><circle cx="32" cy="32" r="7" fill="#fcfcfb" stroke="#2a2520" stroke-width="1.8"/><circle cx="32" cy="32" r="2.8" fill="#2a2520"/></svg>`,
	},
	{
		ID:       "bug",
		Category: StickerEngineering,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><circle cx="32" cy="20" r="8" fill="#5e5852" stroke="#2a2520" stroke-width="2"/><ellipse cx="32" cy="37" rx="13" ry="15" fill="#dd6f57" stroke="#2a2520" stroke-width="2"/><path d="M32 22v30M19 30l-8-4M19 38H10M21 46l-7 5M45 30l8-4M45 38h9M43 46l7 5" fill="none" stroke="#2a2520" stroke-width="2" stroke-linecap="round"/></svg>`,
	},
	{
		ID:       "shield",
		Category: StickerEngineering,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M32 10l18 6v14c0 12-7.6 20.6-18 24-10.4-3.4-18-12-18-24V16z" fill="#b4cb7c" stroke="#2a2520" stroke-width="2.2" stroke-linejoin="round"/><path d="M24 33l6 6 11-12" fill="none" stroke="#2a2520" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
	},
	{
		ID:       "gear",
		Category: StickerEngineering,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><circle cx="32" cy="32" r="15" fill="#d9c6a3" stroke="#2a2520" stroke-width="2.2"/><circle cx="32" cy="32" r="6" fill="#fcfcfb" stroke="#2a2520" stroke-width="2"/><path d="M32 10v7M32 47v7M10 32h7M47 32h7M16.4 16.4l5 5M42.6 42.6l5 5M47.6 16.4l-5 5M21.4 42.6l-5 5" stroke="#2a2520" stroke-width="3" stroke-linecap="round"/></svg>`,
	},
	{
		ID:       "terminal",
		Category: StickerEngineering,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect x="10" y="14" width="44" height="36" rx="6" fill="#2a2520" stroke="#1c1917" stroke-width="2"/><path d="M19 25l8 7-8 7M31 39h13" fill="none" stroke="#8dbb5c" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round"/></svg>`,
	},
	{
		ID:       "megaphone",
		Category: StickerPeople,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M14 27h11l19-11v30L25 35H14a4 4 0 0 1-4-4 4 4 0 0 1 4-4z" fill="#f3b07a" stroke="#2a2520" stroke-width="2.2" stroke-linejoin="round"/><path d="M21 35l4 13h6l-4-13" fill="#d9c6a3" stroke="#2a2520" stroke-width="2" stroke-linejoin="round"/><path d="M50 24c4 4 4 10 0 14" fill="none" stroke="#dd6f57" stroke-width="2.4" stroke-linecap="round"/></svg>`,
	},
	{
		ID:       "trophy",
		Category: StickerPeople,
		SVG:      `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><path d="M20 14h24v13c0 8-5.4 13-12 13s-12-5-12-13z" fill="#ffe380" stroke="#2a2520" stroke-width="2.2" stroke-linejoin="round"/><path d="M20 18h-7c0 7 3 11 7 12M44 18h7c0 7-3 11-7 12" fill="none" stroke="#2a2520" stroke-width="2.2" stroke-linecap="round"/><path d="M32 40v9M23 49h18v5H23z" fill="#d9a86c" stroke="#2a2520" stroke-width="2" stroke-linejoin="round"/></svg>`,
	},
}

// StickerSVG returns the SVG markup for a built-in sticker ID.
func StickerSVG(id string) (string, bool) {
	norm := strings.TrimSpace(id)
	for i := range Stickers {
		if Stickers[i].ID == norm {
			return Stickers[i].SVG, true
		}
	}
	return "", false
}

// ResolveStickerSVG prefers valid custom SVG markup over a built-in sticker ID.
func ResolveStickerSVG(sticker, customSVG *string) (string, bool) {
	if customSVG != nil && strings.HasPrefix(strings.TrimSpace(*customSVG), "<svg") {
		return *customSVG, true
	}
	if sticker != nil {
		return StickerSVG(*sticker)
	}
	return "", false
}

// StickerCacheStats reports byte-weighted LRU hit/miss/eviction metrics for parsed sticker SVGs.
type StickerCacheStats struct {
	Hits       uint64
	Misses     uint64
	Evictions  uint64
	Entries    int
	Bytes      int
	MaxEntries int
	MaxBytes   int
}

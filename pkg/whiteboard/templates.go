package whiteboard

import "slices"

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

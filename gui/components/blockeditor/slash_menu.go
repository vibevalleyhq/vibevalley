package blockeditor

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// DefaultSlashCommands returns 28+ grouped localized block-editor slash commands across
// Basic, Lists, Structure, Visual, Embeds, and AI categories with Pinyin-searchable keywords.
func DefaultSlashCommands() []SlashCommand {
	return []SlashCommand{
		// Basic (7)
		{ID: "prose", Label: locales.NotesSlashParagraph(), Subtitle: locales.NotesSlashHintProse(), Group: SlashGroupBasic, Kind: protocol.BlockKindTypeProse, Keywords: []string{"text", "paragraph", "duanluo", "段落", "正文"}},
		{ID: "h1", Label: "H1 " + locales.NotesHeading(), Subtitle: locales.NotesSlashHintH1(), Group: SlashGroupBasic, Kind: protocol.BlockKindTypeHeading, HeadingLevel: 1, Keywords: []string{"heading", "title", "biaoti", "标题", "一级标题"}},
		{ID: "h2", Label: "H2 " + locales.NotesHeading(), Subtitle: locales.NotesSlashHintH2(), Group: SlashGroupBasic, Kind: protocol.BlockKindTypeHeading, HeadingLevel: 2, Keywords: []string{"heading", "biaoti", "标题", "二级标题"}},
		{ID: "h3", Label: "H3 " + locales.NotesHeading(), Subtitle: locales.NotesSlashHintH3(), Group: SlashGroupBasic, Kind: protocol.BlockKindTypeHeading, HeadingLevel: 3, Keywords: []string{"heading", "biaoti", "标题", "三级标题"}},
		{ID: "callout", Label: locales.NotesSlashCallout(), Subtitle: locales.NotesSlashHintCallout(), Group: SlashGroupBasic, Kind: protocol.BlockKindTypeCallout, Keywords: []string{"callout", "notice", "tishi", "提示", "标注"}},
		{ID: "quote", Label: locales.NotesSlashQuote(), Subtitle: locales.NotesSlashHintQuote(), Group: SlashGroupBasic, Kind: protocol.BlockKindTypeQuote, Keywords: []string{"quote", "blockquote", "yinyong", "引用"}},
		{ID: "code", Label: locales.NotesSlashCode(), Subtitle: locales.NotesSlashHintCode(), Group: SlashGroupBasic, Kind: protocol.BlockKindTypeCode, Keywords: []string{"code", "snippet", "daima", "代码"}},

		// Lists (4)
		{ID: "bulleted", Label: locales.NotesBulletedItemPlaceholder(), Subtitle: locales.NotesSlashHintBulleted(), Group: SlashGroupLists, Kind: protocol.BlockKindTypeBulleted, Keywords: []string{"bullet", "list", "wuxuliebiao", "无序列表"}},
		{ID: "numbered", Label: locales.NotesNumberedItemPlaceholder(), Subtitle: locales.NotesSlashHintNumbered(), Group: SlashGroupLists, Kind: protocol.BlockKindTypeNumbered, Keywords: []string{"number", "ordered", "youxuliebiao", "有序列表"}},
		{ID: "todo", Label: locales.NotesSlashTodo(), Subtitle: locales.NotesSlashHintTodo(), Group: SlashGroupLists, Kind: protocol.BlockKindTypeTodo, Keywords: []string{"todo", "task", "checkbox", "daiban", "待办"}},
		{ID: "toggle", Label: locales.NotesSlashToggle(), Subtitle: locales.NotesSlashHintToggle(), Group: SlashGroupLists, Kind: protocol.BlockKindTypeToggle, Keywords: []string{"toggle", "collapse", "zhedie", "折叠"}},

		// Structure (6)
		{ID: "columns", Label: locales.NotesSlashColumns(), Subtitle: locales.NotesSlashHintColumns(), Group: SlashGroupStructure, Kind: protocol.BlockKindTypeColumns, Keywords: []string{"columns", "layout", "fenlan", "分栏"}},
		{ID: "table", Label: locales.NotesTable(), Subtitle: locales.NotesSlashHintTable(), Group: SlashGroupStructure, Kind: protocol.BlockKindTypeTable, Keywords: []string{"table", "grid", "biaoge", "表格"}},
		{ID: "divider", Label: locales.NotesSlashDivider(), Subtitle: locales.NotesSlashHintDivider(), Group: SlashGroupStructure, Kind: protocol.BlockKindTypeDivider, Keywords: []string{"divider", "hr", "fengexian", "分割线"}},
		{ID: "toc", Label: locales.NotesTableOfContents(), Subtitle: locales.NotesSlashHintToc(), Group: SlashGroupStructure, Kind: protocol.BlockKindTypeToc, Keywords: []string{"toc", "outline", "mulu", "目录"}},
		{ID: "pageBreak", Label: locales.NotesSlashBreak(), Subtitle: locales.NotesSlashHintPageBreak(), Group: SlashGroupStructure, Kind: protocol.BlockKindTypePageBreak, Keywords: []string{"slide", "break", "fenye", "分页", "幻灯片"}},
		{ID: "bookmark", Label: locales.NotesLink(), Subtitle: locales.NotesSlashHintBookmark(), Group: SlashGroupStructure, Kind: protocol.BlockKindTypeBookmark, Keywords: []string{"bookmark", "link", "shuqian", "链接", "书签"}},

		// Visual (7)
		{ID: "chart", Label: locales.NotesChart(), Subtitle: locales.NotesSlashHintChart(), Group: SlashGroupVisual, Kind: protocol.BlockKindTypeChart, Keywords: []string{"chart", "graph", "tubiao", "图表"}},
		{ID: "diagram", Label: locales.NotesSlashDiagram(), Subtitle: locales.NotesSlashHintDiagram(), Group: SlashGroupVisual, Kind: protocol.BlockKindTypeDiagram, Keywords: []string{"diagram", "mermaid", "liuchengtu", "流程图"}},
		{ID: "math", Label: locales.NotesSlashMath(), Subtitle: locales.NotesSlashHintMath(), Group: SlashGroupVisual, Kind: protocol.BlockKindTypeMath, Keywords: []string{"math", "latex", "gongshi", "公式"}},
		{ID: "kpi", Label: locales.NotesSlashKpi(), Subtitle: locales.NotesSlashHintKpi(), Group: SlashGroupVisual, Kind: protocol.BlockKindTypeKpi, Keywords: []string{"kpi", "metric", "zhibiao", "指标"}},
		{ID: "compare", Label: locales.NotesSlashCompare(), Subtitle: locales.NotesSlashHintCompare(), Group: SlashGroupVisual, Kind: protocol.BlockKindTypeCompare, Keywords: []string{"compare", "diff", "duibi", "对比"}},
		{ID: "svg", Label: locales.NotesSlashVector(), Subtitle: locales.NotesSlashHintSvg(), Group: SlashGroupVisual, Kind: protocol.BlockKindTypeSvgArtifact, Keywords: []string{"svg", "vector", "shiliangtu", "矢量图"}},
		{ID: "motion", Label: locales.NotesMotionEmbed(), Subtitle: locales.NotesSlashHintMotion(), Group: SlashGroupVisual, Kind: protocol.BlockKindTypeMotionScene, Keywords: []string{"motion", "motion", "animation", "donghua", "动画"}},

		// Embeds (9)
		{ID: "image", Label: locales.NotesSlashImage(), Subtitle: locales.NotesSlashHintImage(), Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeMedia, Keywords: []string{"image", "photo", "media", "tupian", "图片"}},
		{ID: "video", Label: locales.NotesSlashVideo(), Subtitle: locales.NotesSlashHintVideo(), Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeMedia, Keywords: []string{"video", "shipin", "视频"}},
		{ID: "audio", Label: locales.NotesSlashAudio(), Subtitle: locales.NotesSlashHintAudio(), Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeMedia, Keywords: []string{"audio", "yinpin", "音频"}},
		{ID: "embed", Label: locales.NotesSlashWeb(), Subtitle: locales.NotesSlashHintEmbed(), Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeEmbed, Keywords: []string{"embed", "url", "qianru", "嵌入"}},
		{ID: "preview", Label: locales.NotesSlashPreview(), Subtitle: locales.NotesSlashHintPreview(), Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypePreview, Keywords: []string{"preview", "yulan", "预览"}},
		{ID: "widget", Label: locales.NotesSlashWidget(), Subtitle: locales.NotesSlashHintWidget(), Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeWidget, Keywords: []string{"widget", "zujian", "组件"}},
		{ID: "base", Label: locales.NotesSlashBase(), Subtitle: locales.NotesSlashHintBase(), Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeBaseEmbed, Keywords: []string{"base", "database", "shujuku", "数据库"}},
		{ID: "issueCard", Label: locales.NotesSlashIssue(), Subtitle: locales.NotesSlashHintIssueCard(), Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeIssueCard, Keywords: []string{"issue", "card", "wenti", "任务卡片"}},
		{ID: "issueList", Label: locales.NotesSlashIssues(), Subtitle: locales.NotesSlashHintIssueList(), Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeIssueList, Keywords: []string{"issues", "list", "renwuliebiao", "任务列表"}},

		// AI (1)
		{ID: "ai-image", Label: locales.NotesSlashGenerate(), Subtitle: locales.NotesSlashHintAiImage(), Group: SlashGroupAI, Kind: protocol.BlockKindTypeMedia, Keywords: []string{"ai", "image", "generate", "shengtu", "生图"}, IsAI: true},
	}
}

// SlashMenuProps configures the pure block-editor slash command palette (supports both Insert and Turn Into).
type SlashMenuProps struct {
	ActiveIndex     int
	AutoFocus       bool
	Items           []SlashCommand
	Query           string
	TurnIntoMode    bool
	OnInsert        func(kind protocol.BlockKindType)
	OnSelectCommand func(cmd SlashCommand)
	OnClose         func()
}

func slashGroupLabel(g SlashCommandGroup) string {
	switch g {
	case SlashGroupBasic:
		return locales.NotesSlashGroupBasic()
	case SlashGroupLists:
		return locales.NotesSlashGroupLists()
	case SlashGroupStructure:
		return locales.NotesSlashGroupStructure()
	case SlashGroupVisual:
		return locales.NotesSlashGroupVisual()
	case SlashGroupEmbeds:
		return locales.NotesSlashGroupEmbeds()
	case SlashGroupAI:
		return locales.NotesSlashGroupAI()
	default:
		return locales.NotesSlashGroupBlocks()
	}
}

func slashCommandIcon(cmd SlashCommand) string {
	switch cmd.ID {
	case "h1":
		return "heading1"
	case "h2":
		return "heading2"
	case "h3":
		return "heading3"
	case "callout":
		return "info"
	case "quote":
		return "quote"
	case "code":
		return "code"
	case "bulleted":
		return "list"
	case "numbered":
		return "listOrdered"
	case "todo":
		return "check"
	case "toggle":
		return "chevronRight"
	case "columns":
		return "columns"
	case "table":
		return "wbTable"
	case "divider":
		return "minus"
	case "toc":
		return "toc"
	case "pageBreak":
		return "pageBreak"
	case "bookmark":
		return "link"
	case "chart", "kpi":
		return "chart"
	case "compare":
		return "diff"
	case "diagram":
		return "artifacts"
	case "math":
		return "formula"
	case "svg", "image":
		return "image"
	case "video", "motion":
		return "video"
	case "audio":
		return "audio"
	case "embed", "preview":
		return "web"
	case "widget", "base":
		return "catalog"
	case "issueCard", "issueList":
		return "issues"
	case "ai-image":
		return "generate"
	default:
		return "wbText"
	}
}

func slashCommandShortcut(cmd SlashCommand) string {
	switch cmd.ID {
	case "h1":
		return "#"
	case "h2":
		return "##"
	case "h3":
		return "###"
	case "quote":
		return ">"
	case "code":
		return "```"
	case "bulleted":
		return "-"
	case "numbered":
		return "1."
	case "todo":
		return "[]"
	case "divider":
		return "---"
	default:
		return ""
	}
}

// SlashMenu renders the grouped, Pinyin-filterable slash command popover at a constant compact width
// so downward expansion never causes jarring horizontal layout shifts.
func SlashMenu(p design.Palette, props SlashMenuProps) {
	baseItems := props.Items
	if len(baseItems) == 0 {
		baseItems = DefaultSlashCommands()
	}
	querySig := myui.NewSignal(props.Query)
	activeIdx := myui.NewSignal(props.ActiveIndex)
	scroll := myui.NewScrollState()
	if props.ActiveIndex >= 6 {
		myui.Current().Post(func() { scroll.ScrollTo(0, float32(max(0, props.ActiveIndex-4)*30)) })
	}

	var composing func() bool
	triggerCmd := func(cmd SlashCommand) {
		if props.OnSelectCommand != nil {
			props.OnSelectCommand(cmd)
		}
		if props.OnInsert != nil {
			props.OnInsert(cmd.Kind)
		}
	}

	myui.Column().
		Label("notes-slash-menu").
		KeepFocus().
		Style(
			style.Width(288),
			style.MaxWidth(style.Percent(100)),
			style.MarginTop(4),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Shadow(style.BoxShadow{Y: 6, Blur: 18, Color: p.Float}),
			style.Overflow(style.Clip),
			style.NoShrink(true),
		).
		OnKey(func(k myui.KeyEvent) bool {
			if composing != nil && composing() {
				return false
			}
			filtered := FilterSlashCommands(baseItems, querySig.Peek())
			switch k.Key {
			case myui.KeyEscape:
				if props.OnClose != nil {
					props.OnClose()
				}
				return true
			case myui.KeyDown:
				if len(filtered) > 0 {
					activeIdx.Set((activeIdx.Peek() + 1) % len(filtered))
					scroll.ScrollTo(0, float32(max(0, activeIdx.Peek()-4)*30))
				}
				return true
			case myui.KeyUp:
				if len(filtered) > 0 {
					activeIdx.Set((activeIdx.Peek() - 1 + len(filtered)) % len(filtered))
					scroll.ScrollTo(0, float32(max(0, activeIdx.Peek()-4)*30))
				}
				return true
			case myui.KeyEnter:
				if len(filtered) > 0 {
					idx := activeIdx.Peek()
					if idx < 0 || idx >= len(filtered) {
						idx = 0
					}
					triggerCmd(filtered[idx])
					return true
				}
			}
			return false
		}).
		Children(func() {
			// Frameless integrated command search header (no stretching, no loud focus box).
			placeholder := locales.NotesSlashFilter()
			if props.TurnIntoMode {
				placeholder = locales.NotesSlashConvert() + "…"
			}
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Height(36),
					style.Padding(0, 8, 0, 10),
					style.Align(style.Center),
					style.Gap(7),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).
				Children(func() {
					design.Icon("search", 13, p.Faint)
					inp := design.BareInput(querySig, p)
					composing = inp.Composing
					if props.AutoFocus {
						inp.AutoFocus(myui.FocusOptions{})
					}
					inp.Placeholder(placeholder)
					inp.OnChange(func() { activeIdx.Set(0); scroll.ScrollTo(0, 0) })
					inp.Label("notes-slash-search").
						Style(
							style.Grow(1),
							style.MinWidth(0),
							style.Height(26),
							style.PaddingX(0),
							style.FontSize(12.5),
							style.Background(style.Transparent),
							style.BorderWidth(0),
						)

					closeHG := design.NewHoverGroup()
					closeHG.Attach(myui.ButtonBase().
						Label("notes-slash-close").
						Tooltip(locales.CommonClose()).
						Style(
							style.Width(22),
							style.Height(22),
							style.NoShrink(true),
							style.Radius(5),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							if props.OnClose != nil {
								props.OnClose()
							}
						})).
						Children(func() {
							closeHG.Icon("close", 12, p.Faint)
						})
				})

			myui.Column().
				TrackScroll(scroll).
				Style(
					style.Width(style.Percent(100)),
					style.MaxHeight(248),
					style.Padding(4, 5, 5, 5),
					style.Gap(1),
					style.Overflow(style.Scroll),
				).
				Children(func() {
					myui.Dynamic(func() {
						q := strings.TrimSpace(querySig.Get())
						filtered := FilterSlashCommands(baseItems, q)
						sel := activeIdx.Get()
						if len(filtered) == 0 {
							myui.Box().Style(style.Width(style.Percent(100)), style.Padding(12, 8), style.Align(style.Center)).Children(func() {
								myui.Text(locales.NotesSlashEmpty()).Style(
									design.FontSans(),
									style.FontSize(12),
									style.TextColor(p.Faint),
								)
							})
							return
						}

						var lastGroup SlashCommandGroup
						for i, cur := range filtered {
							if cur.Group != lastGroup {
								topPad := float32(6)
								if i == 0 {
									topPad = 2
								}
								myui.Text(slashGroupLabel(cur.Group)).Style(
									design.FontSans(),
									style.FontSize(10.5),
									style.FontWeight(design.FontWeightMedium),
									style.TextColor(p.Faint),
									style.Padding(topPad, 8, 2, 8),
									style.SingleLine(true),
								)
								lastGroup = cur.Group
							}

							cmd := cur
							isSelected := i == sel
							bg := style.Transparent
							tileBg := p.Side
							iconCol := p.Muted
							if isSelected {
								bg = p.Selected
								tileBg = p.Page
								iconCol = p.Ink
							}
							rowHG := design.NewHoverGroup()
							rowHG.Attach(myui.ButtonBase().
								Label("notes-slash-"+cmd.ID).
								Tooltip(cmd.Subtitle).
								Style(
									style.Direction(style.Horizontal),
									style.Width(style.Percent(100)),
									style.Height(30),
									style.NoShrink(true),
									style.Padding(0, 8, 0, 6),
									style.Gap(8),
									style.Align(style.Center),
									style.Justify(style.Start),
									style.Radius(design.DefaultRadii.MD),
									style.Background(bg),
									style.Hover(style.Background(p.Hover)),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() { triggerCmd(cmd) })).
								Children(func() {
									myui.Box().Style(
										style.Width(22),
										style.Height(22),
										style.NoShrink(true),
										style.Radius(5),
										style.Background(tileBg),
										style.BorderWidth(1),
										style.BorderColor(p.Line),
										style.Align(style.Center),
										style.Justify(style.Center),
									).Children(func() {
										rowHG.Icon(slashCommandIcon(cmd), 12.5, iconCol)
									})
									design.EllipsisText(cmd.Label, design.FontSans(), style.FontSize(12.5), style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0))
									if hint := slashCommandShortcut(cmd); hint != "" {
										myui.Text(hint).Style(
											design.FontMono(),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.NoShrink(true),
											style.SingleLine(true),
										)
									}
								})
						}
					})
				})
		})
}

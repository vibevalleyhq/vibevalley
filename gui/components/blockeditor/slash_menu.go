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
		{ID: "bulleted", Label: "• " + locales.NotesBulletedItemPlaceholder(), Subtitle: locales.NotesSlashHintBulleted(), Group: SlashGroupLists, Kind: protocol.BlockKindTypeBulleted, Keywords: []string{"bullet", "list", "wuxuliebiao", "无序列表"}},
		{ID: "numbered", Label: "1. " + locales.NotesNumberedItemPlaceholder(), Subtitle: locales.NotesSlashHintNumbered(), Group: SlashGroupLists, Kind: protocol.BlockKindTypeNumbered, Keywords: []string{"number", "ordered", "youxuliebiao", "有序列表"}},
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

		// Embeds (7)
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

// SlashMenu renders the grouped, Pinyin-filterable slash command menu with keyboard navigation.
func SlashMenu(p design.Palette, props SlashMenuProps) {
	baseItems := props.Items
	if len(baseItems) == 0 {
		baseItems = DefaultSlashCommands()
	}
	querySig := myui.NewSignal(props.Query)
	activeIdx := myui.NewSignal(0)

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
			style.Width(style.Percent(100)), style.MaxHeight(310), style.Overflow(style.Scroll), style.Radius(design.DefaultRadii.LG),
			style.PaddingX(12),
			style.PaddingY(8),
			style.Gap(8),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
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
				}
				return true
			case myui.KeyUp:
				if len(filtered) > 0 {
					activeIdx.Set((activeIdx.Peek() - 1 + len(filtered)) % len(filtered))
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
			// Header row: title, filter input, close button
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).
				Children(func() {
					title := locales.NotesSlashInsert()
					if props.TurnIntoMode {
						title = locales.NotesSlashConvert()
					}
					myui.Text(title).Style(
						design.FontSans(),
						style.FontSize(12),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Ink),
					)
					inp := design.BareInput(querySig, p)
					composing = inp.Composing
					if props.AutoFocus {
						inp.AutoFocus(myui.FocusOptions{})
					}
					inp.Placeholder(locales.NotesSlashFilter())
					inp.OnChange(func() { activeIdx.Set(0) })
					inp.Label("notes-slash-search").
						Style(
							style.Grow(1),
							style.MaxWidth(260),
							style.Height(26),
							style.PaddingX(8),
							style.FontSize(12),
							style.Radius(6),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						)

					design.ActionButton(locales.CommonClose(), design.ButtonGhost, p).
						Label("notes-slash-close").
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							if props.OnClose != nil {
								props.OnClose()
							}
						})
				})

			// Grouped filtered items
			myui.Dynamic(func() {
				q := strings.TrimSpace(querySig.Get())
				filtered := FilterSlashCommands(baseItems, q)
				sel := activeIdx.Get()
				if len(filtered) == 0 {
					myui.Text(locales.NotesSlashEmpty()).Style(
						design.FontSans(),
						style.FontSize(12),
						style.TextColor(p.Faint),
					)
					return
				}

				groupOrder := []SlashCommandGroup{
					SlashGroupBasic, SlashGroupLists, SlashGroupStructure,
					SlashGroupVisual, SlashGroupEmbeds, SlashGroupAI, "",
				}
				flatIdx := 0
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
					for _, g := range groupOrder {
						var groupItems []SlashCommand
						for _, it := range filtered {
							if it.Group == g {
								groupItems = append(groupItems, it)
							}
						}
						if len(groupItems) == 0 {
							continue
						}
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6), style.Wrap(true)).Children(func() {
							if g != "" {
								myui.Text(slashGroupLabel(g)).Style(
									design.FontSans(),
									style.FontSize(10.5),
									style.FontWeight(design.FontWeightMedium),
									style.TextColor(p.Faint),
									style.MinWidth(60),
								)
							}
							for _, it := range groupItems {
								cur := it
								kind := design.ButtonSecondary
								if flatIdx == sel && q != "" {
									kind = design.ButtonPrimary
								}
								flatIdx++
								design.ActionButton(cur.Label, kind, p).
									Label("notes-slash-"+cur.ID).
									Tooltip(cur.Subtitle).
									Style(style.Height(24), style.PaddingX(8)).
									OnClick(func() { triggerCmd(cur) })
							}
						})
					}
				})
			})
		})
}

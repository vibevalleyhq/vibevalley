package blockeditor

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// DefaultSlashCommands returns 28+ grouped localized block-editor slash commands across
// Basic, Lists, Structure, Visual, Embeds, and AI categories with Pinyin-searchable keywords.
func DefaultSlashCommands() []SlashCommand {
	return []SlashCommand{
		// Basic (7)
		{ID: "prose", Label: locales.NotesParagraph(), Subtitle: "Plain text paragraph", Group: SlashGroupBasic, Kind: protocol.BlockKindTypeProse, Keywords: []string{"text", "paragraph", "duanluo", "段落", "正文"}},
		{ID: "h1", Label: "H1 " + locales.NotesHeading(), Subtitle: "Large section heading", Group: SlashGroupBasic, Kind: protocol.BlockKindTypeHeading, HeadingLevel: 1, Keywords: []string{"heading", "title", "biaoti", "标题", "一级标题"}},
		{ID: "h2", Label: "H2 " + locales.NotesHeading(), Subtitle: "Medium section heading", Group: SlashGroupBasic, Kind: protocol.BlockKindTypeHeading, HeadingLevel: 2, Keywords: []string{"heading", "biaoti", "标题", "二级标题"}},
		{ID: "h3", Label: "H3 " + locales.NotesHeading(), Subtitle: "Small section heading", Group: SlashGroupBasic, Kind: protocol.BlockKindTypeHeading, HeadingLevel: 3, Keywords: []string{"heading", "biaoti", "标题", "三级标题"}},
		{ID: "callout", Label: locales.NotesCallout2(), Subtitle: "Highlighted info/ok/wait/bad box", Group: SlashGroupBasic, Kind: protocol.BlockKindTypeCallout, Keywords: []string{"callout", "notice", "tishi", "提示", "标注"}},
		{ID: "quote", Label: locales.NotesQuote(), Subtitle: "Quoted text with attribution", Group: SlashGroupBasic, Kind: protocol.BlockKindTypeQuote, Keywords: []string{"quote", "blockquote", "yinyong", "引用"}},
		{ID: "code", Label: locales.NotesCode(), Subtitle: "Syntax-highlighted code snippet", Group: SlashGroupBasic, Kind: protocol.BlockKindTypeCode, Keywords: []string{"code", "snippet", "daima", "代码"}},

		// Lists (4)
		{ID: "bulleted", Label: "• " + locales.NotesBulletedItemPlaceholder(), Subtitle: "Unordered bullet list", Group: SlashGroupLists, Kind: protocol.BlockKindTypeBulleted, Keywords: []string{"bullet", "list", "wuxuliebiao", "无序列表"}},
		{ID: "numbered", Label: "1. " + locales.NotesNumberedItemPlaceholder(), Subtitle: "Ordered numbered list", Group: SlashGroupLists, Kind: protocol.BlockKindTypeNumbered, Keywords: []string{"number", "ordered", "youxuliebiao", "有序列表"}},
		{ID: "todo", Label: locales.NotesTodo(), Subtitle: "Checkable task item", Group: SlashGroupLists, Kind: protocol.BlockKindTypeTodo, Keywords: []string{"todo", "task", "checkbox", "daiban", "待办"}},
		{ID: "toggle", Label: locales.NotesToggle(), Subtitle: "Collapsible nested container", Group: SlashGroupLists, Kind: protocol.BlockKindTypeToggle, Keywords: []string{"toggle", "collapse", "zhedie", "折叠"}},

		// Structure (6)
		{ID: "columns", Label: "Columns", Subtitle: "Side-by-side multi-column layout", Group: SlashGroupStructure, Kind: protocol.BlockKindTypeColumns, Keywords: []string{"columns", "layout", "fenlan", "分栏"}},
		{ID: "table", Label: locales.NotesTable(), Subtitle: "Sortable data table", Group: SlashGroupStructure, Kind: protocol.BlockKindTypeTable, Keywords: []string{"table", "grid", "biaoge", "表格"}},
		{ID: "divider", Label: "---", Subtitle: "Horizontal rule divider", Group: SlashGroupStructure, Kind: protocol.BlockKindTypeDivider, Keywords: []string{"divider", "hr", "fengexian", "分割线"}},
		{ID: "toc", Label: "Table of Contents", Subtitle: "Live heading outline", Group: SlashGroupStructure, Kind: protocol.BlockKindTypeToc, Keywords: []string{"toc", "outline", "mulu", "目录"}},
		{ID: "pageBreak", Label: "Page / Slide Break", Subtitle: "Presentation slide divider", Group: SlashGroupStructure, Kind: protocol.BlockKindTypePageBreak, Keywords: []string{"slide", "break", "fenye", "分页", "幻灯片"}},
		{ID: "bookmark", Label: locales.NotesLink(), Subtitle: "Rich URL bookmark card", Group: SlashGroupStructure, Kind: protocol.BlockKindTypeBookmark, Keywords: []string{"bookmark", "link", "shuqian", "链接", "书签"}},

		// Visual (7)
		{ID: "chart", Label: locales.NotesChart(), Subtitle: "Bar, line, or area chart", Group: SlashGroupVisual, Kind: protocol.BlockKindTypeChart, Keywords: []string{"chart", "graph", "tubiao", "图表"}},
		{ID: "diagram", Label: "Diagram", Subtitle: "Mermaid / Pele diagram", Group: SlashGroupVisual, Kind: protocol.BlockKindTypeDiagram, Keywords: []string{"diagram", "mermaid", "liuchengtu", "流程图"}},
		{ID: "math", Label: "Math (LaTeX)", Subtitle: "Display or inline math formula", Group: SlashGroupVisual, Kind: protocol.BlockKindTypeMath, Keywords: []string{"math", "latex", "gongshi", "公式"}},
		{ID: "kpi", Label: "KPI Metrics", Subtitle: "Key metric cards with trend", Group: SlashGroupVisual, Kind: protocol.BlockKindTypeKpi, Keywords: []string{"kpi", "metric", "zhibiao", "指标"}},
		{ID: "compare", Label: "Before / After", Subtitle: "Side-by-side visual compare", Group: SlashGroupVisual, Kind: protocol.BlockKindTypeCompare, Keywords: []string{"compare", "diff", "duibi", "对比"}},
		{ID: "svg", Label: "SVG Artifact", Subtitle: "Interactive vector graphic", Group: SlashGroupVisual, Kind: protocol.BlockKindTypeSvgArtifact, Keywords: []string{"svg", "vector", "shiliangtu", "矢量图"}},
		{ID: "dolly", Label: locales.NotesDollymotion(), Subtitle: "2D scripted motion scene", Group: SlashGroupVisual, Kind: protocol.BlockKindTypeMotionScene, Keywords: []string{"dolly", "motion", "animation", "donghua", "动画"}},

		// Embeds (7)
		{ID: "image", Label: "Image", Subtitle: "Image with visual review pins", Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeMedia, Keywords: []string{"image", "photo", "media", "tupian", "图片"}},
		{ID: "video", Label: "Video", Subtitle: "Video media block", Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeMedia, Keywords: []string{"video", "shipin", "视频"}},
		{ID: "audio", Label: "Audio", Subtitle: "Audio media block", Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeMedia, Keywords: []string{"audio", "yinpin", "音频"}},
		{ID: "embed", Label: "Web Embed", Subtitle: "YouTube, Bilibili, GitHub, Figma", Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeEmbed, Keywords: []string{"embed", "url", "qianru", "嵌入"}},
		{ID: "preview", Label: "Live Preview", Subtitle: "Embedded HTML/app preview", Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypePreview, Keywords: []string{"preview", "yulan", "预览"}},
		{ID: "widget", Label: "Interactive Widget", Subtitle: "Sandboxed JS widget", Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeWidget, Keywords: []string{"widget", "zujian", "组件"}},
		{ID: "base", Label: locales.NotesBaseembed(), Subtitle: "Embedded Base database view", Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeBaseEmbed, Keywords: []string{"base", "database", "shujuku", "数据库"}},
		{ID: "issueCard", Label: "Issue Card", Subtitle: "Live linked issue card", Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeIssueCard, Keywords: []string{"issue", "card", "wenti", "任务卡片"}},
		{ID: "issueList", Label: "Issue List", Subtitle: "Filtered live issue list", Group: SlashGroupEmbeds, Kind: protocol.BlockKindTypeIssueList, Keywords: []string{"issues", "list", "renwuliebiao", "任务列表"}},

		// AI (1)
		{ID: "ai-image", Label: "AI Image (/image)", Subtitle: "Generate image from prompt", Group: SlashGroupAI, Kind: protocol.BlockKindTypeMedia, Keywords: []string{"ai", "image", "generate", "shengtu", "生图"}, IsAI: true},
	}
}

// SlashMenuProps configures the pure block-editor slash command palette (supports both Insert and Turn Into).
type SlashMenuProps struct {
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
		return "Basic"
	case SlashGroupLists:
		return "Lists"
	case SlashGroupStructure:
		return "Structure"
	case SlashGroupVisual:
		return "Visual"
	case SlashGroupEmbeds:
		return "Embeds"
	case SlashGroupAI:
		return "AI"
	default:
		return "Blocks"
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
			style.Width(style.Percent(100)),
			style.PaddingX(12),
			style.PaddingY(8),
			style.Gap(8),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		OnKey(func(k myui.KeyEvent) bool {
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
					title := locales.NotesInsertBlock()
					if props.TurnIntoMode {
						title = "Turn into"
					}
					myui.Text(title).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
					inp := myui.TextInput(querySig)
					inp.Placeholder("Filter blocks (English / Pinyin)...")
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

					components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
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
					myui.Text("No matching blocks").Style(
						style.Font(design.DefaultTypography.Sans),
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
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(10.5),
									style.FontWeight(600),
									style.TextColor(p.Faint),
									style.MinWidth(60),
								)
							}
							for _, it := range groupItems {
								cur := it
								kind := components.ButtonSecondary
								if flatIdx == sel && q != "" {
									kind = components.ButtonPrimary
								}
								flatIdx++
								components.ActionButton(cur.Label, kind, p).
									Label("notes-slash-" + cur.ID).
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

package blockeditor

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/pele"
	"vibevalley.dev/vibevalley/pkg/pinyin"
)

// FilterWikilinkCandidates filters notes & issues by Pinyin-aware fuzzy match.
func FilterWikilinkCandidates(notes []LinkCandidate, issues []protocol.Issue, query string) []LinkCandidate {
	q := strings.TrimSpace(query)
	matcher := pinyin.NewMatcher()
	out := make([]LinkCandidate, 0, len(notes)+len(issues))

	for _, n := range notes {
		item := n
		if item.Kind == "" {
			item.Kind = "note"
		}
		if q == "" || matcher.MatchAny([]string{item.Title, item.ID, item.Subtitle}, q) {
			out = append(out, item)
		}
	}
	for _, iss := range issues {
		numStr := fmt.Sprintf("#%d", iss.Number)
		if q == "" || matcher.MatchAny([]string{iss.Title, numStr, string(iss.Id)}, q) {
			out = append(out, LinkCandidate{
				ID:       string(iss.Id),
				Title:    fmt.Sprintf("#%d %s", iss.Number, iss.Title),
				Subtitle: string(iss.Status),
				Kind:     "issue",
				Number:   uint32(iss.Number),
			})
		}
	}
	return out
}

// WikilinkMenuProps configures the `[[` Note + Issue fuzzy/pinyin picker.
type WikilinkMenuProps struct {
	Query    string
	Notes    []LinkCandidate
	Issues   []protocol.Issue
	OnSelect func(candidate LinkCandidate, wikilinkText string)
	OnClose  func()
}

// WikilinkMenu renders a `[[` wikilink picker for Notes and Issues with Pinyin search.
func WikilinkMenu(p design.Palette, props WikilinkMenuProps) {
	querySig := myui.NewSignal(props.Query)

	myui.Column().
		Label("wikilink-menu").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(8),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).
				Children(func() {
					myui.Text("[[ Link Note / Issue").Style(
						design.FontSans(),
						style.FontSize(12),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Ink),
					)
					inp := design.BareInput(querySig, p)
					inp.Placeholder("Search notes & issues...")
					inp.Label("wikilink-search").
						Style(
							style.Grow(1),
							style.MaxWidth(240),
							style.Height(26),
							style.PaddingX(8),
							style.FontSize(12),
							style.Radius(6),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						)
					design.ActionButton(locales.CommonClose(), design.ButtonGhost, p).
						Label("wikilink-close").
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() {
							if props.OnClose != nil {
								props.OnClose()
							}
						})
				})

			myui.Dynamic(func() {
				items := FilterWikilinkCandidates(props.Notes, props.Issues, querySig.Get())
				if len(items) == 0 {
					myui.Text("No matching notes or issues").Style(
						design.FontSans(),
						style.FontSize(12),
						style.TextColor(p.Faint),
					)
					return
				}
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
					for i, it := range items {
						if i >= 12 {
							break
						}
						cur := it
						myui.ButtonBase().
							Label(fmt.Sprintf("wikilink-item-%s-%s", cur.Kind, cur.ID)).
							Style(
								style.Width(style.Percent(100)),
								style.Direction(style.Horizontal),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.PaddingX(8),
								style.PaddingY(5),
								style.Radius(6),
								style.Background(p.Page),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								if props.OnSelect == nil {
									return
								}
								var linkText string
								if cur.Kind == "issue" {
									linkText = fmt.Sprintf("[[issue:%d|%s]]", cur.Number, cur.Title)
								} else {
									linkText = fmt.Sprintf("[[note:%s|%s]]", cur.ID, cur.Title)
								}
								props.OnSelect(cur, linkText)
							}).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
									design.Tag(cur.Kind, design.TagToneInfo, p)
									myui.Text(cur.Title).Style(
										design.FontSans(),
										style.FontSize(12.5),
										style.TextColor(p.Ink),
									)
								})
								if cur.Subtitle != "" {
									myui.Text(cur.Subtitle).Style(
										design.FontSans(),
										style.FontSize(11),
										style.TextColor(p.Muted),
									)
								}
							})
					}
				})
			})
		})
}

// BatchBarProps configures the multi-block selection floating action bar.
type BatchBarProps struct {
	SelectedCount  int
	OnTurnInto     func(kind protocol.BlockKindType)
	OnCopyMarkdown func()
	OnIndent       func()
	OnOutdent      func()
	OnDelete       func()
	OnClear        func()
}

// BatchBar renders multi-block actions (Turn Into, Copy Markdown, Indent/Outdent, Delete, Clear).
func BatchBar(p design.Palette, props BatchBarProps) {
	if props.SelectedCount <= 0 {
		return
	}
	myui.Row().
		Label("blockeditor-batch-bar").
		Style(
			style.MaxWidth(style.Percent(100)), style.AlignSelf(style.Center), style.Shadow(style.BoxShadow{Y: 4, Blur: 14, Color: p.Float}),
			style.PaddingX(6),
			style.PaddingY(5),
			style.Gap(4),
			style.Wrap(true),
			style.Align(style.Center),
			style.Radius(8),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.Tag(strconv.Itoa(props.SelectedCount), design.TagToneInfo, p)
			if props.OnTurnInto != nil {
				design.ActionButton(locales.NotesListBlock(), design.ButtonGhost, p).
					Label("batch-turn-bulleted").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(func() { props.OnTurnInto(protocol.BlockKindTypeBulleted) })
				design.ActionButton(locales.NotesTodo(), design.ButtonGhost, p).
					Label("batch-turn-todo").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(func() { props.OnTurnInto(protocol.BlockKindTypeTodo) })
			}
			if props.OnCopyMarkdown != nil {
				design.ActionButton(locales.NotesCopyMD(), design.ButtonGhost, p).
					Label("batch-copy-md").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(props.OnCopyMarkdown)
			}
			if props.OnIndent != nil {
				design.IconButton("indent", "Tab", false, p).
					Label("batch-indent").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(props.OnIndent)
			}
			if props.OnOutdent != nil {
				design.IconButton("outdent", "Shift+Tab", false, p).
					Label("batch-outdent").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(props.OnOutdent)
			}
			if props.OnDelete != nil {
				design.IconButton("delete", locales.CommonDelete(), false, p).
					Label("batch-delete").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(props.OnDelete)
			}
			if props.OnClear != nil {
				design.IconButton("close", locales.NotesClearSelection(), false, p).
					Label("batch-clear").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(props.OnClear)
			}
		})
}

// LightboxProps configures the VisualReviewLightbox modal for pinned image review.
type LightboxProps struct {
	BlockID  string
	Src      string
	Caption  string
	Pins     []MediaPin
	OnAddPin func(x, y float64, comment string)
	OnClose  func()
}

// VisualReviewLightbox renders an interactive image review panel where clicking adds (x, y) pins.
func VisualReviewLightbox(p design.Palette, props LightboxProps) {
	pendingX := myui.NewSignal(0.5)
	pendingY := myui.NewSignal(0.5)
	commentSig := myui.NewSignal("")

	myui.Column().
		Label("visual-review-lightbox").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12),
			style.Gap(10),
			style.Radius(10),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				title := "Visual Review"
				if strings.TrimSpace(props.Caption) != "" {
					title = props.Caption
				}
				myui.Text(title).Style(
					design.FontSans(),
					style.FontSize(14),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Ink),
				)
				design.ActionButton(locales.CommonClose(), design.ButtonGhost, p).
					Label("lightbox-close").
					OnClick(func() {
						if props.OnClose != nil {
							props.OnClose()
						}
					})
			})

			// Clickable canvas surface to pick normalized (x, y) pin coordinates
			var surfaceEl myui.Element
			myui.Box().
				Ref(&surfaceEl).
				Label("lightbox-surface").
				Style(
					style.Width(style.Percent(100)),
					style.Height(180),
					style.Padding(10),
					style.Radius(8),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Cursor(style.CursorPointer),
				).
				OnPointer(func(ev myui.PointerEvent) {
					if ev.Kind != myui.PointerPress {
						return
					}
					x, y := 0.5, 0.5
					if surfaceEl.Valid() {
						b := surfaceEl.Bounds()
						if b.W > 0 {
							x = clamp01(float64(ev.X-b.X) / float64(b.W))
						}
						if b.H > 0 {
							y = clamp01(float64(ev.Y-b.Y) / float64(b.H))
						}
					}
					pendingX.Set(x)
					pendingY.Set(y)
				}).
				Children(func() {
					myui.Text("Click to position pin · "+props.Src).Style(
						design.FontMono(),
						style.FontSize(11.5),
						style.TextColor(p.Muted),
					)
				})

			// Add pin composer row
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				myui.Dynamic(func() {
					lbl := fmt.Sprintf("(%.0f%%, %.0f%%)", pendingX.Get()*100, pendingY.Get()*100)
					design.Tag(lbl, design.TagToneInfo, p)
				})
				cinp := design.BareInput(commentSig, p)
				cinp.Placeholder("Add review note...")
				cinp.Label("lightbox-pin-comment").
					Style(
						style.Grow(1),
						style.Height(28),
						style.PaddingX(8),
						style.FontSize(12),
						style.Radius(6),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					)
				design.ActionButton("Add Pin", design.ButtonPrimary, p).
					Label("lightbox-add-pin").
					Style(style.Height(28), style.PaddingX(10)).
					OnClick(func() {
						if props.OnAddPin != nil {
							props.OnAddPin(pendingX.Peek(), pendingY.Peek(), strings.TrimSpace(commentSig.Peek()))
							commentSig.Set("")
						}
					})
			})

			// Existing pin comments list
			if len(props.Pins) > 0 {
				myui.Column().Label("lightbox-pin-list").Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
					for i, pin := range props.Pins {
						num := pin.Number
						if num == 0 {
							num = uint32(i + 1)
						}
						myui.Row().
							Style(style.Align(style.Center), style.Gap(8), style.Padding(6), style.Radius(6), style.Background(p.Side)).
							Children(func() {
								design.Tag(fmt.Sprintf("#%d", num), design.TagToneInfo, p)
								myui.Text(fmt.Sprintf("(%.0f%%, %.0f%%) %s", pin.X*100, pin.Y*100, pin.Comment)).Style(
									design.FontSans(),
									style.FontSize(12),
									style.TextColor(p.Ink),
								)
							})
					}
				})
			}
		})
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// AiImageCardProps configures the inline `/image` AI image prompt composer card.
type AiImageCardProps struct {
	BlockID    string
	Initial    string
	OnGenerate func(prompt string)
}

// AiImageCard renders an inline prompt composer card for `/image` generation.
func AiImageCard(p design.Palette, props AiImageCardProps) {
	promptSig := myui.NewSignal(props.Initial)

	myui.Column().
		Label("ai-image-card-"+props.BlockID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(8),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Accent),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
				design.Tag("AI /image", design.TagToneInfo, p)
				myui.Text(locales.NotesClickToWritePrompt()).Style(
					design.FontSans(),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				pinp := design.BareInput(promptSig, p)
				pinp.Placeholder("Describe the image to generate...")
				pinp.Label("ai-image-prompt-"+props.BlockID).
					Style(
						style.Grow(1),
						style.Height(30),
						style.PaddingX(8),
						style.FontSize(12.5),
						style.Radius(6),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					)
				design.ActionButton("Generate", design.ButtonPrimary, p).
					Label("ai-image-submit-"+props.BlockID).
					Style(style.Height(30), style.PaddingX(12)).
					OnClick(func() {
						if props.OnGenerate != nil {
							props.OnGenerate(strings.TrimSpace(promptSig.Peek()))
						}
					})
			})
		})
}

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

// PreviewProps configures an interactive Pele Mermaid diagram preview card.
type PreviewProps struct {
	Source   string
	MaxWidth float32
	OnCopy   func(source string)
}

// Preview renders a self-contained Pele diagram preview with zoom & source toggle controls.
func Preview(p design.Palette, props PreviewProps) {
	maxW := props.MaxWidth
	if maxW <= 0 {
		maxW = 640
	}
	st := NewViewState(props.Source)
	st.Evaluate(p.Dark, float64(maxW))

	zoomSig := myui.NewSignal(st.Zoom)
	showSourceSig := myui.NewSignal(st.ShowSource)

	myui.Column().
		Label("pele-diagram-preview").
		Style(
			style.Width(style.Percent(100)),
			style.Radius(8),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// Toolbar
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Height(30),
					style.PaddingX(8),
					style.Gap(6),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					lbl := st.DiagramType
					if lbl == "" {
						lbl = "mermaid"
					}
					design.Tag(lbl, design.TagToneInfo, p)
					myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
						design.CompactIconButton("zoomOut", "Zoom out", design.CompactToneDefault, p).
							Label("pele-zoom-out").
							OnClick(func() { zoomSig.Set(st.ZoomOut()) })
						myui.Dynamic(func() {
							pct := int(math.Round(float64(zoomSig.Get()) * 100))
							design.ActionButton(fmt.Sprintf("%d%%", pct), design.ButtonGhost, p).
								Label("pele-zoom-reset").
								Style(style.Height(22), style.PaddingX(6)).
								OnClick(func() { zoomSig.Set(st.ResetZoom()) })
						})
						design.CompactIconButton("zoomIn", "Zoom in", design.CompactToneDefault, p).
							Label("pele-zoom-in").
							OnClick(func() { zoomSig.Set(st.ZoomIn()) })
						design.ActionButton("Code", design.ButtonSecondary, p).
							Label("pele-toggle-source").
							Style(style.Height(22), style.PaddingX(8)).
							OnClick(func() { showSourceSig.Set(st.ToggleSource()) })
						if props.OnCopy != nil {
							design.CompactIconButton("copy", "Copy source", design.CompactToneDefault, p).
								Label("pele-copy-source").
								OnClick(func() { props.OnCopy(props.Source) })
						}
					})
				})

			// Body
			myui.Dynamic(func() {
				if showSourceSig.Get() || st.SVG == "" {
					body := props.Source
					col := p.Ink
					if !showSourceSig.Get() && st.ErrMsg != "" {
						body = st.ErrMsg
						col = p.Berry
					}
					myui.Box().
						Label("pele-source-view").
						Style(style.Width(style.Percent(100)), style.Padding(10)).
						Children(func() {
							myui.Text(body).Style(
								design.FontMono(),
								style.FontSize(11.5),
								style.TextColor(col),
							)
						})
					return
				}
				z := zoomSig.Get()
				w := float32(st.Width) * z
				h := float32(st.Height) * z
				if w <= 0 {
					w = maxW * z
				}
				if h <= 0 {
					h = 180 * z
				}
				myui.Box().
					Label("pele-svg-view").
					Style(style.Width(style.Percent(100)), style.Padding(8)).
					Children(func() {
						if parsed, err := myui.ParseSVG([]byte(st.SVG)); err == nil && parsed != nil {
							myui.Image(parsed).Style(style.Width(w), style.Height(h))
						}
					})
			})
		})
}

// ViewState holds pure, UI-agnostic state for an interactive Pele Mermaid diagram preview.
type ViewState struct {
	Source      string
	Zoom        float32
	ShowSource  bool
	DiagramType string
	SVG         string
	Width       float64
	Height      float64
	ErrMsg      string
}

// NewViewState initializes a diagram preview state at 100% zoom.
func NewViewState(source string) *ViewState {
	return &ViewState{
		Source: source,
		Zoom:   1.0,
	}
}

func (v *ViewState) ZoomIn() float32 {
	v.Zoom = float32(math.Min(2.5, math.Round(float64(v.Zoom+0.25)*100)/100))
	return v.Zoom
}

func (v *ViewState) ZoomOut() float32 {
	v.Zoom = float32(math.Max(0.5, math.Round(float64(v.Zoom-0.25)*100)/100))
	return v.Zoom
}

func (v *ViewState) ResetZoom() float32 {
	v.Zoom = 1.0
	return v.Zoom
}

func (v *ViewState) ToggleSource() bool {
	v.ShowSource = !v.ShowSource
	return v.ShowSource
}

// Evaluate parses and renders Source via kit/pele, updating DiagramType, SVG, dimensions, and ErrMsg.
func (v *ViewState) Evaluate(dark bool, maxWidth float64) bool {
	src := strings.TrimSpace(v.Source)
	if src == "" {
		v.DiagramType, v.SVG, v.ErrMsg = "", "", "Empty diagram source"
		return false
	}
	if dt, ok := pele.Detect(src); ok {
		v.DiagramType = dt.String()
	} else {
		v.DiagramType = "mermaid"
	}
	mode := pele.ThemeModeLight()
	if dark {
		mode = pele.ThemeModeDark()
	}
	w := math.Max(maxWidth, 160)
	res, perr := pele.Render(src, pele.RenderOptions{
		ThemeMode: mode,
		MaxWidth:  &w,
	})
	if perr != nil || res == nil || res.SVG == "" {
		v.SVG = ""
		if perr != nil {
			v.ErrMsg = perr.Message
		} else {
			v.ErrMsg = "Diagram render error"
		}
		return false
	}
	v.SVG = res.SVG
	v.Width = res.Width
	v.Height = res.Height
	v.ErrMsg = ""
	return true
}

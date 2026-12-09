package blockeditor

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// FilterWikilinkCandidates filters notes & issues by Pinyin-aware fuzzy match.
func FilterWikilinkCandidates(notes []LinkCandidate, issues []protocol.Issue, query string) []LinkCandidate {
	q := strings.TrimSpace(query)
	matcher := rich.NewPinyinMatcher()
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
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
					inp := myui.TextInput(querySig)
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
					components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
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
						style.Font(design.DefaultTypography.Sans),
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
									components.Tag(cur.Kind, components.TagToneInfo, p)
									myui.Text(cur.Title).Style(
										style.Font(design.DefaultTypography.Sans),
										style.FontSize(12.5),
										style.TextColor(p.Ink),
									)
								})
								if cur.Subtitle != "" {
									myui.Text(cur.Subtitle).Style(
										style.Font(design.DefaultTypography.Sans),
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
			style.Width(style.Percent(100)),
			style.PaddingX(12),
			style.PaddingY(8),
			style.Gap(8),
			style.Wrap(true),
			style.Align(style.Center),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Accent),
		).
		Children(func() {
			components.Tag(fmt.Sprintf("%d selected", props.SelectedCount), components.TagToneInfo, p)
			if props.OnTurnInto != nil {
				components.ActionButton("→ Bullet", components.ButtonSecondary, p).
					Label("batch-turn-bulleted").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(func() { props.OnTurnInto(protocol.BlockKindTypeBulleted) })
				components.ActionButton("→ Todo", components.ButtonSecondary, p).
					Label("batch-turn-todo").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(func() { props.OnTurnInto(protocol.BlockKindTypeTodo) })
			}
			if props.OnCopyMarkdown != nil {
				components.ActionButton("Copy MD", components.ButtonSecondary, p).
					Label("batch-copy-md").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(props.OnCopyMarkdown)
			}
			if props.OnIndent != nil {
				components.ActionButton("Indent", components.ButtonGhost, p).
					Label("batch-indent").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(props.OnIndent)
			}
			if props.OnOutdent != nil {
				components.ActionButton("Outdent", components.ButtonGhost, p).
					Label("batch-outdent").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(props.OnOutdent)
			}
			if props.OnDelete != nil {
				components.ActionButton(locales.CommonDelete(), components.ButtonDanger, p).
					Label("batch-delete").
					Style(style.Height(24), style.PaddingX(8)).
					OnClick(props.OnDelete)
			}
			if props.OnClear != nil {
				components.ActionButton(locales.NotesClear(), components.ButtonGhost, p).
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
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(14),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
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
					myui.Text("Click to position pin · " + props.Src).Style(
						style.Font(design.DefaultTypography.Mono),
						style.FontSize(11.5),
						style.TextColor(p.Muted),
					)
				})

			// Add pin composer row
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				myui.Dynamic(func() {
					lbl := fmt.Sprintf("(%.0f%%, %.0f%%)", pendingX.Get()*100, pendingY.Get()*100)
					components.Tag(lbl, components.TagToneInfo, p)
				})
				cinp := myui.TextInput(commentSig)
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
				components.ActionButton("Add Pin", components.ButtonPrimary, p).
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
								components.Tag(fmt.Sprintf("#%d", num), components.TagToneInfo, p)
								myui.Text(fmt.Sprintf("(%.0f%%, %.0f%%) %s", pin.X*100, pin.Y*100, pin.Comment)).Style(
									style.Font(design.DefaultTypography.Sans),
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
		Label("ai-image-card-" + props.BlockID).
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
				components.Tag("AI /image", components.TagToneInfo, p)
				myui.Text(locales.NotesClickToWritePrompt()).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				pinp := myui.TextInput(promptSig)
				pinp.Placeholder("Describe the image to generate...")
				pinp.Label("ai-image-prompt-" + props.BlockID).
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
				components.ActionButton("Generate", components.ButtonPrimary, p).
					Label("ai-image-submit-" + props.BlockID).
					Style(style.Height(30), style.PaddingX(12)).
					OnClick(func() {
						if props.OnGenerate != nil {
							props.OnGenerate(strings.TrimSpace(promptSig.Peek()))
						}
					})
			})
		})
}

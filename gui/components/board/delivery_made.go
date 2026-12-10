package board

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

// ---------------------------------------------------------------------------
// (a) IssueDeliverProperty — deliverable picker.
// ---------------------------------------------------------------------------

// IssueDeliverPropertyProps configures the Deliverable selector row shared by
// active issues and todo drafts.
type IssueDeliverPropertyProps struct {
	Value    protocol.Deliverable
	Disabled bool
	// OnSetDelivery fires with the newly chosen deliverable (never the current one).
	OnSetDelivery func(next protocol.Deliverable)
}

// DeliverableLabel is the localized name of a deliverable.
func DeliverableLabel(d protocol.Deliverable) string {
	switch d {
	case protocol.DeliverableChange:
		return locales.SharedDeliverableChange()
	case protocol.DeliverableBranch:
		return locales.SharedDeliverableBranch()
	case protocol.DeliverableAnswer:
		return locales.SharedDeliverableAnswer()
	case protocol.DeliverablePullRequest:
		return locales.SharedDeliverablePullRequest()
	default:
		return string(d)
	}
}

// IssueDeliverProperty renders the "Deliver" property: one chip per deliverable kind.
func IssueDeliverProperty(p design.Palette, props IssueDeliverPropertyProps) {
	icon := "diff"
	if props.Value == protocol.DeliverableAnswer {
		icon = "chat"
	}
	myui.Row().
		Label("issue-deliver").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
				design.Icon(icon, 13, p.Muted)
				myui.Text("Deliver").Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(11),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
			})
			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
				for _, d := range protocol.AllDeliverables {
					dmDeliverChip(p, d, d == props.Value, props.Disabled, props.OnSetDelivery)
				}
			})
		})
}

func dmDeliverChip(p design.Palette, d protocol.Deliverable, active, disabled bool, on func(protocol.Deliverable)) {
	bg, border, fg := p.Page, p.Line, p.Muted
	if active {
		bg, border, fg = p.Selected, p.Accent, p.Ink
	}
	attrs := []style.Attr{
		style.Direction(style.Horizontal),
		style.Height(26),
		style.PaddingX(8),
		style.Align(style.Center),
		style.Radius(design.DefaultRadii.SM),
		style.Background(bg),
		style.BorderWidth(1),
		style.BorderColor(border),
		style.Cursor(style.CursorPointer),
	}
	if disabled {
		attrs = append(attrs, style.Opacity(0.5), style.Cursor(style.CursorDefault))
	}
	myui.ButtonBase().
		Label("issue-deliver-" + string(d)).
		AccessSelected(active).
		Style(attrs...).
		OnClick(func() {
			if disabled || active || on == nil {
				return
			}
			on(d)
		}).
		Children(func() {
			myui.Text(DeliverableLabel(d)).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(fg),
				style.SingleLine(true),
			)
		})
}

// ---------------------------------------------------------------------------
// (b) DeliveryReceiptCard
// ---------------------------------------------------------------------------

// DeliveryImage is one image attachment shown in a receipt gallery.
type DeliveryImage struct {
	ID   string
	Name string
	// Source is the loaded thumbnail; nil renders an icon placeholder tile.
	Source myui.ImageSource
}

// DeliveryReceiptCardProps configures the pure DeliveryReceiptCard.
type DeliveryReceiptCardProps struct {
	Receipt protocol.DeliveryReceipt
	// Images are the gallery attachments (already minus the ones inlined in the summary).
	Images []DeliveryImage

	OnOpenURL      func(url string)
	OnCopy         func(text string)
	OnOpenNote     func(noteID string)
	OnOpenLightbox func(images []DeliveryImage, index int)
}

// DeliveryReceiptCard renders a delivery receipt: kind tag, compare badge, branch pill,
// per-kind body (PR link / copyable SHA / note link / answer), summary and image gallery.
func DeliveryReceiptCard(p design.Palette, props DeliveryReceiptCardProps) {
	r := props.Receipt
	meta := DeliveryReceiptKindMeta(r.Kind)
	summary := DeliveryReceiptSummary(r)
	branch := DeliveryReceiptBranch(r)
	images := props.Images

	myui.Column().
		Label("delivery-receipt").
		Style(
			style.Width(style.Percent(100)),
			style.MinWidth(0),
			style.Gap(8),
			style.Padding(14, 14, 14, 14),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8), style.Wrap(true)).Children(func() {
				myui.Text("Delivery receipt").Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
				design.TagWithIcon(meta.Icon, meta.Label, meta.Tone, p)
				if DeliveryHasCompare(summary) {
					myui.Row().Label("delivery-receipt-visual-diff-badge").Children(func() {
						design.TagWithIcon("diff", "Compare", design.TagToneInfo, p)
					})
				}
				if branch != "" {
					dmMonoPill(p, "delivery-receipt-branch", branch)
				}
			})

			switch r.Kind {
			case protocol.DeliveryReceiptKindPullRequest:
				if r.PullRequest != nil {
					dmPRBody(p, *r.PullRequest, props.OnOpenURL)
				}
			case protocol.DeliveryReceiptKindCommit:
				if r.Commit != nil {
					dmCommitBody(p, *r.Commit, props.OnCopy)
				}
			case protocol.DeliveryReceiptKindNote:
				if r.Note != nil {
					dmNoteBody(p, *r.Note, props.OnOpenNote)
				}
			}

			if summary != "" {
				label := "delivery-receipt-summary"
				if r.Kind == protocol.DeliveryReceiptKindAnswer {
					label = "delivery-receipt-answer"
				}
				myui.Column().Label(label).Style(style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
					dmMarkdown(p, summary, props.OnOpenURL)
				})
			}

			if len(images) > 0 {
				dmGallery(p, images, props.OnOpenLightbox)
			}
		})
}

func dmMonoPill(p design.Palette, label, text string) {
	myui.Row().
		Label(label).
		Style(
			style.Align(style.Center),
			style.PaddingX(6),
			style.PaddingY(1),
			style.Radius(design.DefaultRadii.SM),
			style.Background(p.Side),
		).
		Children(func() {
			myui.Text(text).Style(
				style.Font(design.DefaultTypography.Mono),
				style.FontSize(10),
				style.TextColor(p.Muted),
				style.SingleLine(true),
			)
		})
}

func dmMarkdown(p design.Palette, src string, onOpenURL func(string)) {
	rich.VvMarkdown(p, rich.VvMarkdownProps{
		Source: src,
		Size:   rich.MarkdownSizeSm,
		OnLinkPress: func(e rich.VvLinkPressEvent) {
			if onOpenURL != nil && e.URL != "" {
				onOpenURL(e.URL)
			}
		},
	})
}

// dmLinkChip is a bordered, clickable chip with a leading icon and text parts.
func dmLinkChip(p design.Palette, label, icon string, onClick func(), parts ...string) {
	myui.ButtonBase().
		Label(label).
		Style(
			style.Direction(style.Horizontal),
			style.Align(style.Center),
			style.AlignSelf(style.Start),
			style.Gap(6),
			style.PaddingX(10),
			style.PaddingY(4),
			style.MaxWidth(style.Percent(100)),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(onClick).
		Children(func() {
			design.Icon(icon, 12, p.Water)
			for i, part := range parts {
				if i == 0 {
					myui.Text(part).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(design.FontWeightRegular),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					continue
				}
				design.EllipsisText(part,
					style.MinWidth(0),
					style.Font(design.DefaultTypography.Mono),
					style.FontSize(10),
					style.TextColor(p.Muted),
				)
			}
		})
}

func dmPRBody(p design.Palette, pr protocol.DeliveryReceiptPullRequest, onOpenURL func(string)) {
	title := "Open pull request"
	if pr.Number != nil {
		title = fmt.Sprintf("PR #%d", *pr.Number)
	}
	url := pr.Url
	dmLinkChip(p, "delivery-receipt-pr-link", "branch", func() {
		if onOpenURL != nil && url != "" {
			onOpenURL(url)
		}
	}, title, url)
}

func dmCommitBody(p design.Palette, c protocol.DeliveryReceiptCommit, onCopy func(string)) {
	sha := c.Sha
	myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
		myui.Row().
			Style(style.PaddingX(8), style.PaddingY(2), style.Radius(design.DefaultRadii.SM), style.Background(p.Side)).
			Children(func() {
				myui.Text(DeliveryShortSha(sha)).Label("delivery-receipt-commit-sha").Style(
					style.Font(design.DefaultTypography.Mono),
					style.FontSize(12),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
			})
		design.IconButton("copy", locales.WebBaseRichCopy(), false, p).OnClick(func() {
			if onCopy != nil && sha != "" {
				onCopy(sha)
			}
		})
	})
}

func dmNoteBody(p design.Palette, n protocol.DeliveryReceiptNote, onOpenNote func(string)) {
	noteID := string(n.NoteId)
	title := noteID
	if n.Title != nil && strings.TrimSpace(*n.Title) != "" {
		title = strings.TrimSpace(*n.Title)
	}
	dmLinkChip(p, "delivery-receipt-note-link", "notes", func() {
		if onOpenNote != nil && noteID != "" {
			onOpenNote(noteID)
		}
	}, title, "Open note")
}

func dmGallery(p design.Palette, images []DeliveryImage, onOpen func([]DeliveryImage, int)) {
	myui.Column().
		Label("delivery-receipt-gallery").
		Style(
			style.Width(style.Percent(100)),
			style.Gap(6),
			style.PaddingTop(8),
			style.BorderWidth(0),
		).
		Children(func() {
			myui.Text("Gallery").Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(10),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Muted),
			)
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(8)).Children(func() {
				for i, img := range images {
					idx := i
					im := img
					myui.ButtonBase().
						Label("delivery-receipt-gallery-item-"+im.ID).
						Tooltip(im.Name).
						Style(
							style.Direction(style.Vertical),
							style.Width(112),
							style.Radius(design.DefaultRadii.MD),
							style.Overflow(style.Clip),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Hover(style.BorderColor(p.Faint)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							if onOpen != nil {
								onOpen(images, idx)
							}
						}).
						Children(func() {
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(64), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
								if im.Source != nil {
									src := im.Source
									myui.Image(func() myui.ImageSource { return src }).Fit(myui.Cover).
										Style(style.Width(style.Percent(100)), style.Height(64))
								} else {
									design.Icon("image", 16, p.Faint)
								}
							})
							myui.Box().Style(style.Width(style.Percent(100)), style.PaddingX(6), style.PaddingY(2)).Children(func() {
								design.EllipsisText(im.Name,
									style.Width(style.Percent(100)),
									style.MinWidth(0),
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(10),
									style.TextColor(p.Ink),
								)
							})
						})
				}
			})
		})
}

// ---------------------------------------------------------------------------
// (c) AnswerView
// ---------------------------------------------------------------------------

// AnswerViewProps configures the pure AnswerView.
type AnswerViewProps struct {
	Answer    protocol.IssueAnswer
	OnOpenURL func(url string)
}

// AnswerView renders an answer issue's conclusion: the answer, what it rests on
// (Evidence), what it is unsure of (Unsure), and what to do next (Next).
func AnswerView(p design.Palette, props AnswerViewProps) {
	a := props.Answer
	myui.Column().
		Label("issue-answer").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4)).
		Children(func() {
			if strings.TrimSpace(a.Conclusion) != "" {
				myui.Column().Label("issue-answer-conclusion").Style(style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
					rich.VvMarkdown(p, rich.VvMarkdownProps{
						Source: a.Conclusion,
						Size:   rich.MarkdownSizeBase,
						OnLinkPress: func(e rich.VvLinkPressEvent) {
							if props.OnOpenURL != nil && e.URL != "" {
								props.OnOpenURL(e.URL)
							}
						},
					})
				})
			}
			dmAnswerList(p, "answer-evidence", "Evidence", a.Evidence, props.OnOpenURL)
			dmAnswerList(p, "answer-unsure", "Unsure", a.Unsure, props.OnOpenURL)
			dmAnswerList(p, "answer-next", "Next", a.Next, props.OnOpenURL)
		})
}

func dmAnswerList(p design.Palette, label, head string, lines []string, onOpenURL func(string)) {
	if len(lines) == 0 {
		return
	}
	myui.Column().
		Label(label).
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4), style.MarginTop(10)).
		Children(func() {
			myui.Text(head).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(p.Muted),
			)
			for _, line := range lines {
				l := line
				myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6), style.Align(style.Start)).Children(func() {
					myui.Text("·").Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Muted),
						style.PaddingTop(2),
					)
					myui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
						dmMarkdown(p, l, onOpenURL)
					})
				})
			}
		})
}

// ---------------------------------------------------------------------------
// (d) IssueGitHubSections — Made vs Mentioned.
// ---------------------------------------------------------------------------

// IssueGitHubSectionsProps configures the Made / Mentioned GitHub sections of an issue.
type IssueGitHubSectionsProps struct {
	Refs []protocol.GitHubRef
	// Loaded reports the GitHub list has been read; Failed that reading it errored.
	Loaded, Failed bool
	Receipt        *protocol.DeliveryReceipt
	Images         []DeliveryImage
	// Answer is the answer issue conclusion shown inside Made (nil for none).
	Answer *protocol.IssueAnswer

	OnOpenURL      func(url string)
	OnCopy         func(text string)
	OnOpenNote     func(noteID string)
	OnOpenLightbox func(images []DeliveryImage, index int)
}

// IssueGitHubSections groups GitHub refs by Origin into Made (delivered) and Mentioned
// using GitHubCard, with PR receipt dedupe via GroupGitHubRefs. Empty areas are omitted.
func IssueGitHubSections(p design.Palette, props IssueGitHubSectionsProps) {
	g := GroupGitHubRefs(GitHubSectionsInput{
		Refs:      props.Refs,
		Loaded:    props.Loaded,
		Failed:    props.Failed,
		Receipt:   props.Receipt,
		HasAnswer: props.Answer != nil,
	})
	myui.Column().
		Label("issue-github-sections").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(20)).
		Children(func() {
			if g.HasMade {
				dmSection(p, "issue-made", "Made", func() {
					if len(g.Made) > 0 {
						myui.Column().Label("issue-made-github").Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
							for i, ref := range g.Made {
								GitHubCard(p, GitHubCardProps{Item: ref, TestID: fmt.Sprintf("issue-made-card-%d", i), OnOpenURL: props.OnOpenURL})
							}
						})
					}
					if g.PRSummary != "" {
						myui.Column().Label("issue-made-pr-summary").Style(style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
							dmMarkdown(p, g.PRSummary, props.OnOpenURL)
						})
					}
					if g.ReceiptCard != nil {
						DeliveryReceiptCard(p, DeliveryReceiptCardProps{
							Receipt:        *g.ReceiptCard,
							Images:         props.Images,
							OnOpenURL:      props.OnOpenURL,
							OnCopy:         props.OnCopy,
							OnOpenNote:     props.OnOpenNote,
							OnOpenLightbox: props.OnOpenLightbox,
						})
					}
					if props.Answer != nil {
						myui.Column().
							Label("issue-made-answer").
							Style(
								style.Width(style.Percent(100)),
								style.Padding(14, 14, 14, 14),
								style.Radius(design.DefaultRadii.LG),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							).
							Children(func() {
								AnswerView(p, AnswerViewProps{Answer: *props.Answer, OnOpenURL: props.OnOpenURL})
							})
					}
				})
			}
			if len(g.Mentioned) > 0 {
				dmSection(p, "issue-mentioned", "Mentioned", func() {
					myui.Column().Label("issue-mentioned-github").Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
						for i, ref := range g.Mentioned {
							GitHubCard(p, GitHubCardProps{Item: ref, TestID: fmt.Sprintf("issue-mentioned-card-%d", i), OnOpenURL: props.OnOpenURL})
						}
					})
				})
			}
		})
}

func dmSection(p design.Palette, label, title string, body func()) {
	myui.Column().
		Label(label).
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(10)).
		Children(func() {
			myui.Text(title).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Muted),
				style.SingleLine(true),
			)
			body()
		})
}

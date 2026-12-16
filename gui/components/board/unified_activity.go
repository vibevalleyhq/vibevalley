package board

import (
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// CommentDraft keeps the canonical targets of mentions across re-renders.
type CommentDraft struct {
	Text   *myui.Signal[string]
	picked *myui.Signal[[]UnifiedPickedMention]
}

func NewCommentDraft() *CommentDraft {
	return &CommentDraft{Text: myui.NewSignal(""), picked: myui.NewSignalFunc([]UnifiedPickedMention(nil), slices.Equal[[]UnifiedPickedMention])}
}

// UnifiedActivityProps configures the pure UnifiedIssueActivity stream: milestones, comments and
// runs merged chronologically, with an All/Comments filter and an @mention comment composer.
type UnifiedActivityProps struct {
	// Timeline supplies the milestones (nil = none yet).
	Timeline *protocol.IssueTimeline
	Comments []protocol.IssueComment
	Runs     []protocol.Run

	// NowMs is the render clock (never read inside the component); Loc is the day-boundary
	// zone (UTC when nil).
	NowMs int64
	Loc   *time.Location

	// Filter is UnifiedFilterAll (default) or UnifiedFilterComments.
	Filter string
	// HeadSessionID is the fallback session for per-run steps when a run record is unknown.
	HeadSessionID string

	// ActorNames maps agent id to display name; MentionAgents feeds the @ autocomplete.
	ActorNames    map[string]string
	MentionAgents []UnifiedMentionAgent

	// Closed disables posting and deleting (the server refuses comments on closed issues).
	Closed bool
	// Sending disables the composer while a comment is in flight.
	Sending bool
	// Loading shows "Reading…" in the empty state while the timeline is pending.
	Loading bool
	// CommentsError is shown as a banner above the stream.
	CommentsError string
	// AcceptanceEnabled shows the before-shot picker on image attachments (issue has an acceptance note).
	AcceptanceEnabled bool

	// Rich Markdown & attachment preview hooks (optional; zero values degrade gracefully).
	MarkdownCache  *design.LayoutCache
	Highlight      widgets.LineHighlighter
	IssueDirectory *rich.IssueDirectory
	AttachmentDir  string
	OnLinkPress    func(rich.VvLinkPressEvent)
	OnNotePress    func(rich.VvNotePressEvent)
	OnIssuePress   func(rich.VvIssuePressEvent)
	OnPreviewImage func(src, title string)

	// RenderRunSteps is a slot the page fills in (e.g. a trajectory view); component never imports it.
	RenderRunSteps func(sessionID, runID string)

	OnFilterChange   func(next string)
	Draft            *CommentDraft
	OnSubmitComment  func(text string) bool
	OnDeleteComment  func(commentID string)
	OnOpenRun        func(sessionID, runID string)
	OnOpenSession    func(sessionID string)
	OnPickBeforeShot func(attachmentID string)
	OnOpenFix        func(fix protocol.Missing)
}

func uaTxt(c style.Color, size float32, weight int) style.Attr {
	attrs := []style.Attr{
		design.FontSans(),
		style.FontSize(size),
		style.FontWeight(weight),
		style.TextColor(c),
	}
	return style.Of(attrs...)
}

func uaToneColor(p design.Palette, tone string) style.Color {
	switch tone {
	case "berry":
		return p.Berry
	case "wheat":
		return p.Wheat
	case "leaf":
		return p.Leaf
	case "muted":
		return p.Muted
	default:
		return p.Faint
	}
}

func uaActorName(actor protocol.ActorRef, names map[string]string) string {
	if actor.Kind == protocol.ActorRefKindAgent {
		if n := strings.TrimSpace(names[actor.Id]); n != "" {
			return n
		}
		return actor.Id
	}
	return locales.CommonYou()
}

// uaRail draws the connector rail: a round icon node plus, when another row follows, a hairline.
func uaRail(p design.Palette, icon string, color style.Color, hasNext bool, top float32) {
	myui.Column().Style(style.Width(20), style.NoShrink(true), style.Align(style.Center)).Children(func() {
		myui.Row().Style(
			style.Width(20), style.Height(20), style.Radius(10), style.Background(p.Side),
			style.Align(style.Center), style.Justify(style.Center), style.MarginTop(top),
		).Children(func() { design.Icon(icon, 11, color) })
		if hasNext {
			myui.Row().Style(style.Width(1), style.Grow(1), style.MarginTop(4), style.Background(p.Line))
		}
	})
}

func uaPad(hasNext bool, loose, tight float32) float32 {
	if hasNext {
		return loose
	}
	return tight
}

// UnifiedIssueActivity renders the unified chronological issue activity stream and comment composer.
func UnifiedIssueActivity(p design.Palette, props UnifiedActivityProps) {
	expanded := myui.NewSignalFunc([]string(nil), slices.Equal[[]string])

	var milestones []protocol.Milestone
	if props.Timeline != nil {
		milestones = props.Timeline.Milestones
	}
	items := UnifiedMergeActivity(milestones, props.Comments, props.Runs)
	commentCount := len(props.Comments)
	filter := props.Filter
	if filter != UnifiedFilterComments {
		filter = UnifiedFilterAll
	}

	myui.Column().
		Label("issue-activity").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(8)).
		Children(func() {
			uaHeader(p, props, filter, len(items), commentCount)
			if strings.TrimSpace(props.CommentsError) != "" {
				myui.Text(props.CommentsError).Label("issue-activity-error").Style(
					style.Width(style.Percent(100)), style.Padding(8, 12, 8, 12), style.Radius(design.DefaultRadii.MD),
					style.Background(p.BadSoft), uaTxt(p.Berry, 12, 500),
				)
			}
			myui.Dynamic(func() {
				rows := UnifiedArrangeActivity(items, filter == UnifiedFilterComments, expanded.Get(), props.Loc)
				if len(rows) == 0 {
					uaEmpty(p, props, filter, len(items))
					return
				}
				myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
					for i, row := range rows {
						hasNext := i+1 < len(rows) && rows[i+1].Kind != "day"
						uaRow(p, props, row, hasNext, func(key string) {
							expanded.Set(append(slices.Clone(expanded.Peek()), key))
						})
					}
				})
			})
			uaComposer(p, props)
		})
}

func uaHeader(p design.Palette, props UnifiedActivityProps, filter string, all, comments int) {
	myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
		myui.Text(locales.BoardActivityHeader()).Style(uaTxt(p.Muted, 12, design.FontWeightSemibold), style.Grow(1))
		myui.Row().Style(
			style.Align(style.Center), style.Gap(2), style.Padding(2, 2, 2, 2),
			style.Radius(design.DefaultRadii.MD), style.Background(p.Side),
		).Children(func() {
			for _, f := range []struct {
				id, label string
				n         int
			}{{UnifiedFilterAll, locales.BoardActivityFilterAll(), all}, {UnifiedFilterComments, locales.NotesComments(), comments}} {
				active := filter == f.id
				bg, fg, w := style.Color(p.Page), p.Muted, design.FontWeightRegular
				if !active {
					bg = p.Side
				} else {
					fg, w = p.Ink, design.FontWeightMedium
				}
				myui.ButtonBase().
					Label("issue-activity-filter-"+f.id).
					Style(
						style.Height(24), style.PaddingX(8), style.Gap(4), style.Align(style.Center),
						style.Radius(design.DefaultRadii.SM), style.Background(bg), style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if props.OnFilterChange != nil {
							props.OnFilterChange(f.id)
						}
					}).
					Children(func() {
						myui.Text(f.label).Style(uaTxt(fg, 11, w))
						myui.Textf("%d", f.n).Style(uaTxt(p.Faint, 11, design.FontWeightRegular), style.FontFeatures("tnum"))
					})
			}
		})
	})
}

func uaEmpty(p design.Palette, props UnifiedActivityProps, filter string, total int) {
	msg := locales.BoardActivityEmpty()
	switch {
	case filter == UnifiedFilterComments && total > 0:
		msg = locales.BoardActivityNoComments()
	case props.Loading:
		msg = locales.BoardActivityReading()
	}
	myui.Row().
		Label("issue-activity-empty").
		Style(
			style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8), style.Padding(10, 14, 10, 14),
			style.Radius(design.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line),
		).
		Children(func() {
			design.Icon("chat", 14, p.Faint)
			myui.Text(msg).Style(uaTxt(p.Muted, 12, 400), style.Grow(1), style.MinWidth(0))
		})
}

func uaRow(p design.Palette, props UnifiedActivityProps, row UnifiedActivityRow, hasNext bool, expand func(key string)) {
	switch row.Kind {
	case "day":
		myui.Text(UnifiedDayLabel(row.At, props.NowMs, props.Loc)).
			Label("issue-activity-day-"+row.Key).
			Style(uaTxt(p.Faint, 11, 500), style.Padding(10, 0, 6, 0))
	case "fold":
		uaFoldRow(p, row, hasNext, expand)
	default:
		if row.Item.Kind == "comment" {
			uaCommentRow(p, props, row.Item.Comment, hasNext)
		} else if row.Quiet {
			uaQuietRow(p, props, row.Item, hasNext)
		} else {
			uaMilestoneRow(p, props, row.Item, hasNext)
		}
	}
}

func uaFoldRow(p design.Palette, row UnifiedActivityRow, hasNext bool, expand func(key string)) {
	key := row.Key
	myui.ButtonBase().
		Label("issue-activity-fold-"+key).
		Style(
			style.Width(style.Percent(100)), style.Gap(10), style.Align(style.Stretch),
			style.Radius(design.DefaultRadii.SM), style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() { expand(key) }).
		Children(func() {
			uaRail(p, "more", p.Faint, hasNext, 0)
			myui.Row().Style(style.Grow(1), style.MinHeight(20), style.Align(style.Center), style.PaddingBottom(uaPad(hasNext, 8, 2))).Children(func() {
				myui.Text(locales.BoardActivityQuietUpdates(len(row.Items))).Style(uaTxt(p.Faint, 11, design.FontWeightRegular), style.FontFeatures("tnum"))
			})
		})
}

func uaMomentText(props UnifiedActivityProps, at int64, p design.Palette) {
	myui.Text(UnifiedShortMoment(at, props.NowMs, props.Loc)).Style(
		design.FontSans(), style.FontSize(11), style.FontFeatures("tnum"), style.TextColor(p.Faint), style.NoShrink(true),
	)
}

func uaSessionChip(p design.Palette, props UnifiedActivityProps, m protocol.Milestone) {
	if m.SessionId == nil || strings.TrimSpace(*m.SessionId) == "" {
		return
	}
	sid := strings.TrimSpace(*m.SessionId)
	label := sid
	if m.SessionName != nil && strings.TrimSpace(*m.SessionName) != "" {
		label = strings.TrimSpace(*m.SessionName)
	} else if len(label) > 10 {
		label = label[:10]
	}
	runes := []rune(label)
	if len(runes) > 22 {
		label = string(runes[:21]) + "…"
	}
	chipStyle := []style.Attr{
		style.Align(style.Center), style.Gap(4), style.Padding(1, 6, 1, 6),
		style.Radius(design.DefaultRadii.SM), style.Background(p.Side),
		style.BorderWidth(1), style.BorderColor(p.Line), style.NoShrink(true),
	}
	if props.OnOpenSession != nil {
		myui.ButtonBase().
			Label("issue-activity-session-" + sid).
			Style(append(chipStyle, style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)))...).
			OnClick(func() { props.OnOpenSession(sid) }).
			Children(func() {
				design.Icon("terminal", 10, p.Muted)
				myui.Text(label).Style(uaTxt(p.Muted, 10, 500), style.NoShrink(true))
			})
		return
	}
	myui.Row().
		Label("issue-activity-session-" + sid).
		Style(chipStyle...).
		Children(func() {
			design.Icon("terminal", 10, p.Muted)
			myui.Text(label).Style(uaTxt(p.Muted, 10, 500), style.NoShrink(true))
		})
}

func uaQuietRow(p design.Palette, props UnifiedActivityProps, item UnifiedActivityItem, hasNext bool) {
	m := item.Milestone
	myui.Row().
		Label("issue-activity-quiet-"+item.Key).
		Style(style.Width(style.Percent(100)), style.Gap(10), style.Align(style.Stretch)).
		Children(func() {
			uaRail(p, UnifiedMilestoneIcon(m.Kind), uaToneColor(p, UnifiedMilestoneTone(m.Kind)), hasNext, 0)
			myui.Row().Style(
				style.Grow(1), style.MinWidth(0), style.MinHeight(20), style.Gap(6), style.Align(style.Center),
				style.PaddingBottom(uaPad(hasNext, 8, 2)),
			).Children(func() {
				if m.Who != nil && *m.Who != "" {
					myui.Text(*m.Who).Style(uaTxt(p.Ink, 12, 500), style.NoShrink(true))
				}
				myui.Text(m.Text).Style(uaTxt(p.Muted, 12, 400), style.Grow(1), style.MinWidth(0))
				uaSessionChip(p, props, m)
				uaMomentText(props, m.At, p)
			})
		})
}

func uaMilestoneRow(p design.Palette, props UnifiedActivityProps, item UnifiedActivityItem, hasNext bool) {
	m := item.Milestone
	textColor, weight := style.Color(p.Ink), 400
	switch m.Kind {
	case protocol.MilestoneKindFailed, protocol.MilestoneKindRejected:
		textColor, weight = p.Berry, 500
	case protocol.MilestoneKindAsked:
		weight = 600
	}
	runID := ""
	if m.Run != nil {
		runID = *m.Run
	}
	session := props.HeadSessionID
	if item.Run != nil && item.Run.Session != "" {
		session = string(item.Run.Session)
	}
	showSteps := item.AttachRunSteps && runID != ""

	myui.Row().
		Label("issue-activity-milestone-"+item.Key).
		Style(style.Width(style.Percent(100)), style.Gap(10), style.Align(style.Stretch)).
		Children(func() {
			uaRail(p, UnifiedMilestoneIcon(m.Kind), uaToneColor(p, UnifiedMilestoneTone(m.Kind)), hasNext, 0)
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4), style.PaddingBottom(uaPad(hasNext, 12, 2))).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.MinHeight(20), style.Gap(6), style.Align(style.Center)).Children(func() {
					if m.Who != nil && *m.Who != "" {
						myui.Text(*m.Who).Style(uaTxt(p.Ink, 12, 500), style.NoShrink(true))
					}
					myui.Text(m.Text).Style(uaTxt(textColor, 12, weight), style.Grow(1), style.MinWidth(0))
					if showSteps && item.Run != nil {
						myui.Text(UnifiedRunMeta(*item.Run, props.NowMs)).
							Label("issue-activity-run-meta-"+runID).
							Style(design.FontMono(), style.FontSize(10), style.TextColor(p.Faint), style.NoShrink(true))
					}
					if showSteps && props.OnOpenRun != nil {
						design.ActionButton(locales.BoardActivityOpenRun(), design.ButtonGhost, p).
							Label("issue-activity-open-run-" + runID).
							OnClick(func() { props.OnOpenRun(session, runID) })
					} else {
						uaSessionChip(p, props, m)
					}
					uaMomentText(props, m.At, p)
				})
				if m.Said != nil && *m.Said != "" {
					uaSaid(p, props, m)
				}
				if showSteps && props.RenderRunSteps != nil && session != "" {
					myui.Column().Label("issue-activity-run-steps-"+runID).Style(style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
						props.RenderRunSteps(session, runID)
					})
				}
			})
		})
}

func uaSaid(p design.Palette, props UnifiedActivityProps, m protocol.Milestone) {
	nameOf := func(id string) string { return uaActorName(protocol.ActorRefAgent(id), props.ActorNames) }
	myui.Column().
		Label("milestone-said").
		Style(
			style.Width(style.Percent(100)), style.Gap(4), style.Padding(8, 12, 8, 12),
			style.Radius(design.DefaultRadii.MD), style.Background(p.Side),
		).
		Children(func() {
			said := *m.Said
			if strings.ContainsAny(said, "*`#[]\n>-") {
				rich.VvMarkdown(p, rich.VvMarkdownProps{
					Source:         UnifiedFormatCommentMentions(said, nameOf),
					Size:           rich.MarkdownSizeSm,
					Mentions:       true,
					Cache:          props.MarkdownCache,
					Highlight:      props.Highlight,
					IssueDirectory: props.IssueDirectory,
					OnLinkPress:    props.OnLinkPress,
					OnNotePress:    props.OnNotePress,
					OnIssuePress:   props.OnIssuePress,
				})
			} else {
				myui.Text(said).Style(uaTxt(p.Muted, 12, design.FontWeightRegular), style.LineHeight(1.48))
			}
			if m.Fix != nil && props.OnOpenFix != nil {
				fix := *m.Fix
				myui.ButtonBase().
					Label("activity-error-settings").
					Style(style.Cursor(style.CursorPointer), style.AlignSelf(style.Start)).
					OnClick(func() { props.OnOpenFix(fix) }).
					Children(func() {
						myui.Text(locales.BoardActivityGoToSettings()).Style(uaTxt(p.Link, 12, design.FontWeightMedium))
					})
			}
		})
}

func uaCommentRow(p design.Palette, props UnifiedActivityProps, c protocol.IssueComment, hasNext bool) {
	author := uaActorName(c.Author, props.ActorNames)
	nameOf := func(id string) string { return uaActorName(protocol.ActorRefAgent(id), props.ActorNames) }
	canDelete := c.Author.Kind == protocol.ActorRefKindUser && !props.Closed && props.OnDeleteComment != nil

	myui.Row().
		Label("issue-comment-"+c.Id).
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(10), style.Align(style.Stretch)).
		Children(func() {
			myui.Column().Style(style.Width(20), style.NoShrink(true), style.Align(style.Center)).Children(func() {
				myui.Row().Style(style.MarginTop(4)).Children(func() {
					design.AgentAvatar(author, string(c.Author.Kind), 20, p)
				})
				if hasNext {
					myui.Row().Style(style.Width(1), style.Grow(1), style.MarginTop(6), style.Background(p.Line))
				}
			})
			myui.Column().
				Style(
					style.Grow(1), style.MinWidth(0), style.Gap(6), style.Padding(8, 12, 8, 12),
					style.Radius(design.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line),
					style.MarginBottom(uaPad(hasNext, 12, 2)),
				).
				Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
						myui.Text(author).Style(uaTxt(p.Ink, 12, 600), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
						if strings.TrimSpace(c.Body) != "" {
							design.IconButton("copy", locales.ChatCopy(), false, p).Label("issue-comment-copy-" + c.Id).OnClick(func() { myui.Current().WriteClipboard(c.Body) })
						}
						if canDelete {
							confirm := myui.NewSignal(false)
							myui.Show(confirm.Get, func() {
								design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Label("issue-comment-keep-" + c.Id).OnClick(func() { confirm.Set(false) })
								design.ActionButton(locales.CommonConfirmDelete(), design.ButtonGhost, p).Label("issue-comment-confirm-" + c.Id).OnClick(func() { confirm.Set(false); props.OnDeleteComment(c.Id) })
							}, func() {
								design.IconButton("delete", locales.CommonDelete(), false, p).Label("issue-comment-delete-" + c.Id).OnClick(func() { confirm.Set(true) })
							})
						}
						uaMomentText(props, c.CreatedAt, p)
					})
					if len(c.Mentions) > 0 {
						myui.Row().Label("issue-comment-mentions").Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
							for _, m := range c.Mentions {
								label := locales.CommonYou()
								if m.Kind == protocol.ActorRefKindAgent {
									label = nameOf(m.Id)
								}
								myui.Row().
									Label("issue-comment-mention-chip-"+m.Id).
									Style(
										style.Gap(4), style.Align(style.Center), style.PaddingX(6), style.PaddingY(2),
										style.Radius(design.DefaultRadii.SM), style.Background(p.Selected),
									).
									Children(func() {
										design.AgentAvatar(label, string(m.Kind), 12, p)
										myui.Text("@" + label).Style(uaTxt(p.Ink, 11, 500))
									})
							}
						})
					}
					if strings.TrimSpace(c.Body) != "" {
						myui.Column().Label("issue-message-body").Style(style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
							rich.VvMarkdown(p, rich.VvMarkdownProps{
								Source: UnifiedFormatCommentMentions(c.Body, nameOf), PreserveLineBreaks: true, Selectable: true,
								Size:           rich.MarkdownSizeSm,
								Mentions:       true,
								BaseDir:        props.AttachmentDir,
								Cache:          props.MarkdownCache,
								Highlight:      props.Highlight,
								IssueDirectory: props.IssueDirectory,
								OnLinkPress:    props.OnLinkPress,
								OnNotePress:    props.OnNotePress,
								OnIssuePress:   props.OnIssuePress,
							})
						})
					}
					uaAttachments(p, props, c)
				})
		})
}

func uaAttachments(p design.Palette, props UnifiedActivityProps, c protocol.IssueComment) {
	if len(c.Attachments) == 0 {
		return
	}
	myui.Row().Label("issue-comment-attachments-"+c.Id).Style(style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
		for _, a := range c.Attachments {
			att := a
			isImage := strings.HasPrefix(att.Type, "image/")
			myui.Column().Style(style.Gap(4)).Children(func() {
				if isImage && props.AttachmentDir != "" {
					candPath := filepath.Join(props.AttachmentDir, att.Id, att.Name)
					thumb := myui.ButtonBase().
						Label("issue-attachment-thumb-"+att.Id).
						Style(style.Cursor(style.CursorPointer), style.AlignSelf(style.Start))
					if props.OnPreviewImage != nil {
						thumb.OnClick(func() { props.OnPreviewImage(candPath, att.Name) })
					}
					thumb.Children(func() {
						rich.RenderBlockImagePreview(p, candPath, att.Name, props.AttachmentDir, 220)
					})
				}
				myui.Textf("%s · %s", att.Name, design.FormatHumanBytes(att.Size)).Style(
					design.FontSans(), style.FontSize(11), style.FontFeatures("tnum"), style.TextColor(p.Faint),
				)
				if isImage && props.AcceptanceEnabled && props.OnPickBeforeShot != nil {
					myui.ButtonBase().
						Label("issue-evidence-before-"+att.Id).
						Style(
							style.Height(24), style.PaddingX(6), style.Gap(4), style.Align(style.Center), style.AlignSelf(style.Start),
							style.Radius(design.DefaultRadii.SM), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() { props.OnPickBeforeShot(att.Id) }).
						Children(func() {
							design.Icon("diff", 11, p.Muted)
							myui.Text(locales.BoardActivitySetBeforeShot()).Style(uaTxt(p.Muted, 11, design.FontWeightRegular))
						})
				}
			})
		}
	})
}

// Keep the draft across activity refreshes and clear it only on success.
func uaComposer(p design.Palette, props UnifiedActivityProps) {
	state := props.Draft
	if state == nil {
		state = NewCommentDraft()
	}
	draft, picked := state.Text, state.picked
	caret := myui.NewSignal(0) // rune offset
	selected := myui.NewSignal(0)
	dismissed := myui.NewSignal(false)

	options := UnifiedMentionOptions(props.MentionAgents)
	locked := props.Closed || props.Sending
	var ta *myui.TextAreaElement

	offered := func(peek bool) []UnifiedMentionOption {
		var text string
		var at int
		var gone bool
		if peek {
			text, at, gone = draft.Peek(), caret.Peek(), dismissed.Peek()
		} else {
			text, at, gone = draft.Get(), caret.Get(), dismissed.Get()
		}
		if gone || props.Closed {
			return nil
		}
		_, query, ok := UnifiedTypedMention(text, at)
		if !ok {
			return nil
		}
		return UnifiedFilterMentions(options, query)
	}
	pick := func(opt UnifiedMentionOption) {
		text, at := draft.Peek(), caret.Peek()
		start, _, ok := UnifiedTypedMention(text, at)
		if !ok || ta == nil {
			return
		}
		_, next := UnifiedInsertMention(text, at, start, opt.Shown)
		ta.ReplaceText(start, at, opt.Shown+" ")
		caret.Set(next)
		prev := picked.Peek()
		kept := make([]UnifiedPickedMention, 0, len(prev)+1)
		for _, pm := range prev {
			if pm.Shown != opt.Shown {
				kept = append(kept, pm)
			}
		}
		picked.Set(append(kept, UnifiedPickedMention{Shown: opt.Shown, Token: opt.Token}))
		selected.Set(0)
		dismissed.Set(false)
	}
	submit := func() {
		if locked || props.OnSubmitComment == nil || (ta != nil && ta.Composing()) {
			return
		}
		text := strings.TrimSpace(UnifiedExpandPickedMentions(draft.Peek(), picked.Peek()))
		if text == "" {
			return
		}
		if !props.OnSubmitComment(text) {
			return
		}
		draft.Set("")
		caret.Set(0)
		picked.Set(nil)
		selected.Set(0)
		dismissed.Set(false)
	}

	placeholder := locales.BoardActivityComposerPlaceholder()
	hint := locales.BoardActivityComposerHint()
	if props.Closed {
		placeholder, hint = locales.BoardActivityClosedPlaceholder(), locales.BoardActivityClosedHint()
	}
	myui.Column().
		Style(style.Width(style.Percent(100)), style.Position(style.Relative)).
		Children(func() {
			myui.Dynamic(func() {
				list := offered(false)
				if len(list) == 0 {
					return
				}
				sel := min(selected.Get(), len(list)-1)
				myui.Column().
					Label("issue-mention-menu").
					Style(
						style.Position(style.Absolute),
						style.Left(0),
						style.Right(0),
						style.Bottom(style.Percent(100)),
						style.MarginBottom(6),
						style.ZIndex(30),
						style.Gap(2), style.Padding(4, 4, 4, 4), style.Radius(design.DefaultRadii.LG),
						style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line),
						style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.Float}),
					).
					Children(func() {
						for i, opt := range list {
							id := opt.ActorID
							if opt.ActorKind == protocol.ActorRefKindUser {
								id = "user"
							}
							bg := style.Color(p.Elevated)
							if i == sel {
								bg = p.Selected
							}
							myui.ButtonBase().
								Label("issue-mention-opt-"+id).
								Style(
									style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.Padding(6, 8, 6, 8),
									style.Radius(design.DefaultRadii.SM), style.Background(bg), style.Cursor(style.CursorPointer),
								).
								OnClick(func() { pick(opt) }).
								Children(func() {
									design.AgentAvatar(opt.Name, string(opt.ActorKind), 16, p)
									myui.Text(opt.Name).Style(uaTxt(p.Ink, 12, design.FontWeightMedium), style.NoShrink(true))
									myui.Text(opt.Note).Style(uaTxt(p.Muted, 11, design.FontWeightRegular), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
								})
						}
					})
			})

			myui.Column().
				Label("issue-comment-composer").
				Style(
					style.Width(style.Percent(100)), style.Radius(design.DefaultRadii.XL), style.Background(p.Page),
					style.BorderWidth(1), style.BorderColor(p.Line), style.Overflow(style.Clip),
				).
				Children(func() {
					ta = design.HeadlessTextArea(draft)
					ta.Placeholder(placeholder).
						ReadOnly(locked).
						Lines(3, 8).
						OnChange(func() {
							_, end := ta.TextSelection()
							caret.Set(end)
							dismissed.Set(false)
							selected.Set(0)
						}).
						OnTextKey(func(k myui.TextKey) bool {
							if ta.Composing() {
								return false
							}
							if k.Key == myui.KeyEnter && (k.Mods == myui.Cmd || k.Mods == myui.Ctrl) {
								submit()
								return true
							}
							if k.Mods != 0 {
								return false
							}
							list := offered(true)
							cur := min(selected.Peek(), max(len(list)-1, 0))
							switch k.Key {
							case myui.KeyDown:
								if len(list) > 0 {
									selected.Set((cur + 1) % len(list))
									return true
								}
							case myui.KeyUp:
								if len(list) > 0 {
									selected.Set((cur + len(list) - 1) % len(list))
									return true
								}
							case myui.KeyEscape:
								if len(list) > 0 {
									dismissed.Set(true)
									return true
								}
							case myui.KeyTab:
								if len(list) > 0 {
									pick(list[cur])
									return true
								}
							case myui.KeyEnter:
								if len(list) > 0 {
									pick(list[cur])
									return true
								}
								return false
							}
							return false
						})
					ta.Label("issue-comment-input").Style(
						style.Width(style.Percent(100)), style.Padding(10, 14, 6, 14), style.Background(p.Page),
						uaTxt(p.Ink, 13, design.FontWeightRegular), style.LineHeight(1.48), style.MinHeight(50), style.MaxHeight(220),
					)
					myui.Row().
						Style(
							style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8), style.Padding(8, 12, 8, 12),
							style.Background(p.Side), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Text(hint).Style(uaTxt(p.Muted, 11, design.FontWeightRegular), style.Grow(1), style.MinWidth(0))
							design.ActionButtonWithIcon("send", locales.BoardActivityPostComment(), design.ButtonPrimary, p).
								Label("issue-comment-send").
								Disabled(func() bool { return locked || strings.TrimSpace(draft.Get()) == "" }).
								OnClick(submit)
						})
				})
		})
}

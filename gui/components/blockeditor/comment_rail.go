package blockeditor

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/x/date"
)

// CommentRailTab identifies the active tab inside the right collaborative review & outline rail.
type CommentRailTab string

const (
	CommentRailTabComments    CommentRailTab = "comments"
	CommentRailTabSuggestions CommentRailTab = "suggestions"
	CommentRailTabResolved    CommentRailTab = "resolved"
	CommentRailTabOutline     CommentRailTab = "outline"
)

// PendingCommentDraft holds an in-progress inline text comment anchored to a selected block span.
type PendingCommentDraft struct {
	BlockID     string
	StartOffset uint32
	EndOffset   uint32
	Quote       string
}

// CommentOutlineItem describes one heading entry inside the rail's Outline tab.
type CommentOutlineItem struct {
	ID    string
	Title string
	Level int
}

// CommentRailProps configures the pure right-side collaborative review, inline comment,
// suggestion diff, and outline rail shared by /notes and materialized Issue bodies.
type CommentRailProps struct {
	OnCommentSelection func()
	ActiveTab          CommentRailTab
	ShowOutlineTab     bool
	Width              float32
	Peers              []BlockPresence
	Comments           []protocol.NoteCommentThread
	ActiveCommentID    string
	Draft              *PendingCommentDraft
	DraftText          *myui.Signal[string]
	ReplyText          *myui.Signal[string]
	Suggestions        []protocol.Suggestion
	ActiveSuggestionID string
	Outline            []CommentOutlineItem
	ActiveOutlineID    string
	OutlineFooter      func()
	ScrollState        *myui.ScrollState
	NowMs              int64

	OnTabChange        func(tab CommentRailTab)
	OnSubmitDraft      func(draft PendingCommentDraft, body string)
	OnCancelDraft      func()
	OnSelectComment    func(commentID string)
	OnReplyComment     func(commentID, body string)
	OnResolveComment   func(commentID string, resolved bool)
	OnDeleteComment    func(commentID string)
	OnSelectSuggestion func(suggestionID string)
	OnAcceptSuggestion func(suggestionID string)
	OnRejectSuggestion func(suggestionID string)
	OnSelectOutline    func(outlineID string)
	OnPeerClick        func(peer BlockPresence)
}

// PresenceStrip renders a compact deduplicated collaborator avatar strip for live multi-user presence.
func PresenceStrip(p design.Palette, peers []BlockPresence, onPeerClick func(BlockPresence)) {
	unique := deduplicatePeers(peers)
	if len(unique) == 0 {
		return
	}
	myui.Row().
		Label("collab-presence-strip").
		Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).
		Children(func() {
			limit := min(len(unique), 5)
			for i := range limit {
				peer := unique[i]
				dotCol := parseHexColorFallback(peer.ColorHex, p.PeerPalette[i%len(p.PeerPalette)])
				role := "user"
				if peer.IsAgent {
					role = "agent"
				}
				btn := myui.ButtonBase().
					Label("collab-peer-"+peer.ActorID).
					Tooltip(peer.Name).
					Style(
						style.Direction(style.Horizontal),
						style.Height(24),
						style.PaddingX(5),
						style.Gap(4),
						style.Align(style.Center),
						style.Radius(design.DefaultRadii.Full),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(dotCol.Alpha(0.55)),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					)
				if onPeerClick != nil {
					cur := peer
					btn.OnClick(func() { onPeerClick(cur) })
				}
				btn.Children(func() {
					myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dotCol), style.NoShrink(true))
					design.AgentAvatar(peer.Name, role, 15, p)
					design.Text(truncateQuoteRunes(peer.Name, 6), design.RoleCaption, p, style.TextColor(p.Ink), style.SingleLine(true))
				})
			}
			if len(unique) > limit {
				design.Text(fmt.Sprintf("+%d", len(unique)-limit), design.RoleCaption, p, style.TextColor(p.Faint), style.FontFeatures("tnum"))
			}
		})
}

func deduplicatePeers(peers []BlockPresence) []BlockPresence {
	if len(peers) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(peers))
	out := make([]BlockPresence, 0, len(peers))
	for _, pr := range peers {
		key := strings.TrimSpace(pr.ActorID)
		if key == "" {
			key = strings.TrimSpace(pr.Name)
		}
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, pr)
	}
	return out
}

func truncateQuoteRunes(s string, maxRunes int) string {
	return design.TruncateRunes(strings.TrimSpace(strings.ReplaceAll(s, "\n", " ")), maxRunes)
}

func formatCommentMoment(atMs, nowMs int64) string {
	if atMs <= 0 {
		return ""
	}
	if nowMs > atMs {
		diff := (nowMs - atMs) / 1000
		switch {
		case diff < 60:
			return locales.NotesNow()
		case diff < 3600:
			return strconv.FormatInt(diff/60, 10) + "m"
		case diff < 86400:
			return strconv.FormatInt(diff/3600, 10) + "h"
		}
	}
	return date.FormatDateTime(atMs)
}

// CommentRail renders the non-overlapping right-side collaborative review & outline rail.
func CommentRail(p design.Palette, props CommentRailProps) {
	railW := props.Width
	if railW <= 0 {
		railW = 300
	}
	var openComments, resolvedComments []protocol.NoteCommentThread
	for _, th := range props.Comments {
		if th.Status == protocol.NoteCommentStatusResolved {
			resolvedComments = append(resolvedComments, th)
		} else {
			openComments = append(openComments, th)
		}
	}
	var openSugs []protocol.Suggestion
	for _, sg := range props.Suggestions {
		if sg.Status == protocol.SuggestionStatusOpen {
			openSugs = append(openSugs, sg)
		}
	}

	tab := props.ActiveTab
	if props.Draft != nil && tab == CommentRailTabOutline {
		tab = CommentRailTabComments
	}
	if tab == "" {
		switch {
		case props.Draft != nil || len(openComments) > 0:
			tab = CommentRailTabComments
		case len(openSugs) > 0:
			tab = CommentRailTabSuggestions
		case props.ShowOutlineTab:
			tab = CommentRailTabOutline
		default:
			tab = CommentRailTabComments
		}
	}

	draftSig := props.DraftText
	if draftSig == nil {
		draftSig = myui.NewSignal("")
	}
	replySig := props.ReplyText
	if replySig == nil {
		replySig = myui.NewSignal("")
	}

	myui.Column().
		Label("doc-comment-rail").
		Style(
			style.Width(railW),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.MinHeight(0),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Header: Tab switcher + optional collaborator strip
			myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.Padding(10, 12, 8, 12),
					style.Gap(8),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).
				Children(func() {
					renderCommentRailTabs(p, props, tab, len(openComments), len(openSugs), len(resolvedComments))
					if len(props.Peers) > 0 {
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
							design.Text(locales.NotesCollabOnline(), design.RoleCaption, p, style.TextColor(p.Faint), style.NoShrink(true))
							PresenceStrip(p, props.Peers, props.OnPeerClick)
						})
					}
				})

			// Scrollable body
			railScroll := design.ScrollContainer(p, func() {
				myui.Column().
					Style(style.Width(style.Percent(100)), style.Padding(12), style.Gap(10)).
					Children(func() {
						switch tab {
						case CommentRailTabOutline:
							renderCommentRailOutline(p, props)
						case CommentRailTabSuggestions:
							renderCommentRailSuggestions(p, props, openSugs)
						case CommentRailTabResolved:
							renderCommentRailThreads(p, props, resolvedComments, replySig, true)
						default:
							if props.Draft != nil {
								renderPendingCommentDraftCard(p, props, *props.Draft, draftSig)
							}
							renderCommentRailThreads(p, props, openComments, replySig, false)
						}
					})
			})
			if props.ScrollState != nil {
				railScroll.TrackScroll(props.ScrollState)
			}
		})
}

func renderCommentRailTabs(
	p design.Palette,
	props CommentRailProps,
	active CommentRailTab,
	openCount, sugCount, resolvedCount int,
) {
	type tabDef struct {
		id    CommentRailTab
		label string
		count int
	}
	tabs := []tabDef{
		{CommentRailTabComments, locales.NotesComments(), openCount},
		{CommentRailTabSuggestions, locales.NotesSuggestions(), sugCount},
	}
	if resolvedCount > 0 || active == CommentRailTabResolved {
		tabs = append(tabs, tabDef{CommentRailTabResolved, locales.NotesCommentResolved(), resolvedCount})
	}
	if props.ShowOutlineTab {
		tabs = append(tabs, tabDef{CommentRailTabOutline, locales.NotesOutline(), 0})
	}

	myui.Row().
		Style(
			style.Width(style.Percent(100)),
			style.Gap(2),
			style.Padding(2),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			for _, t := range tabs {
				cur := t
				isAct := cur.id == active
				bg := style.Transparent
				fg := p.Muted
				wt := design.FontWeightRegular
				if isAct {
					bg = p.Selected
					fg = p.Ink
					wt = design.FontWeightMedium
				}
				myui.ButtonBase().
					Label("comment-rail-tab-"+string(cur.id)).
					Style(
						style.Grow(1),
						style.Height(24),
						style.PaddingX(4),
						style.Gap(3),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(design.DefaultRadii.SM),
						style.Background(bg),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if props.OnTabChange != nil {
							props.OnTabChange(cur.id)
						}
					}).
					Children(func() {
						design.Text(cur.label, design.RoleCaption, p, style.TextColor(fg), style.FontWeight(wt), style.SingleLine(true))
						if cur.count > 0 {
							design.Text(strconv.Itoa(cur.count), design.RoleCaption, p, style.TextColor(p.Faint), style.FontFeatures("tnum"), style.NoShrink(true))
						}
					})
			}
		})
}

func renderPendingCommentDraftCard(
	p design.Palette,
	props CommentRailProps,
	draft PendingCommentDraft,
	draftSig *myui.Signal[string],
) {
	submit := func() {
		body := strings.TrimSpace(draftSig.Peek())
		if body == "" || props.OnSubmitDraft == nil {
			return
		}
		draftSig.Set("")
		props.OnSubmitDraft(draft, body)
	}

	myui.Column().
		Label("comment-draft-card").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(8),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Wheat.Alpha(0.65)),
			style.Shadow(style.BoxShadow{X: 0, Y: 3, Blur: 10, Color: p.Float}),
		).
		Children(func() {
			if strings.TrimSpace(draft.Quote) != "" {
				myui.Row().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(4, 8),
						style.Radius(design.DefaultRadii.SM),
						style.Background(p.WarnSoft),
						style.BorderWidth(0, 0, 0, 2),
						style.BorderColor(p.Wheat),
					).
					Children(func() {
						design.Text(truncateQuoteRunes(draft.Quote, 80), design.RoleCaption, p, style.TextColor(p.Ink))
					})
			}
			ta := design.BareTextArea(draftSig, p)
			ta.Label("comment-draft-input")
			ta.Placeholder(locales.NotesCommentDraftPlaceholder()).
				Lines(2, 6).
				OnTextKey(func(k myui.TextKey) bool {
					if ta.Composing() {
						return false
					}
					if k.Key == myui.KeyEscape {
						draftSig.Set("")
						if props.OnCancelDraft != nil {
							props.OnCancelDraft()
						}
						return true
					}
					if k.Key == myui.KeyEnter && k.Mods&myui.Shift == 0 {
						submit()
						return true
					}
					return false
				})
			ta.Style(
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				style.MinHeight(52),
				style.Padding(6, 8),
				style.Radius(design.DefaultRadii.SM),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				design.FontSans(),
				style.FontSize(12.5),
				style.LineHeight(1.45),
				style.TextColor(p.Ink),
			).AutoFocus(myui.FocusOptions{PreventScroll: true})

			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.End), style.Gap(6)).Children(func() {
				design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).
					Label("comment-draft-cancel").
					OnClick(func() {
						draftSig.Set("")
						if props.OnCancelDraft != nil {
							props.OnCancelDraft()
						}
					})
				design.ActionButton(locales.NotesCommentPost(), design.ButtonPrimary, p).
					Label("comment-draft-submit").
					Disabled(func() bool { return strings.TrimSpace(draftSig.Get()) == "" }).
					OnClick(submit)
			})
		})
}

func renderCommentRailThreads(
	p design.Palette,
	props CommentRailProps,
	threads []protocol.NoteCommentThread,
	replySig *myui.Signal[string],
	resolvedView bool,
) {
	if len(threads) == 0 && (resolvedView || props.Draft == nil) {
		myui.Column().
			Label("comment-rail-empty").
			Style(
				style.Width(style.Percent(100)),
				style.Padding(14, 12),
				style.Gap(6),
				style.Radius(design.DefaultRadii.LG),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).
			Children(func() {
				design.Icon("chat", 15, p.Faint)
				if props.OnCommentSelection != nil && !resolvedView {
					design.ActionButton(locales.NotesCommentSelection(), design.ButtonSecondary, p).Label("notes-comment-selection").OnClick(props.OnCommentSelection)
					return
				}
				msg := locales.NotesCommentEmpty()
				if resolvedView {
					msg = locales.NotesUndoSelect()
				}
				design.Text(msg, design.RoleMuted, p, style.LineHeight(1.48))
			})
		return
	}

	for _, th := range threads {
		cur := th
		isActive := props.ActiveCommentID != "" && props.ActiveCommentID == string(cur.ID)
		borderCol := p.Line
		bgCol := p.Page
		if isActive {
			borderCol = p.Wheat.Alpha(0.75)
			bgCol = p.Elevated
		}

		card := myui.Column().
			Label("comment-thread-"+string(cur.ID)).
			Style(
				style.Width(style.Percent(100)),
				style.Padding(10),
				style.Gap(7),
				style.Radius(design.DefaultRadii.LG),
				style.Background(bgCol),
				style.BorderWidth(1),
				style.BorderColor(borderCol),
				style.Cursor(style.CursorPointer),
			)
		if props.OnSelectComment != nil {
			cid := string(cur.ID)
			card.OnClick(func() { props.OnSelectComment(cid) })
		}
		card.Children(func() {
			// Quoted text anchor pill + orphaned badge
			if strings.TrimSpace(cur.Quote) != "" || cur.Orphaned {
				myui.Row().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(3, 8),
						style.Gap(6),
						style.Align(style.Center),
						style.Radius(design.DefaultRadii.SM),
						style.Background(p.WarnSoft.Alpha(0.75)),
						style.BorderWidth(0, 0, 0, 2),
						style.BorderColor(p.Wheat),
					).
					Children(func() {
						if cur.Orphaned {
							design.Tag(locales.NotesCommentOrphaned(), design.TagToneNeutral, p)
						}
						if strings.TrimSpace(cur.Quote) != "" {
							design.Ellipsis(truncateQuoteRunes(cur.Quote, 64), design.RoleCaption, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Muted))
						}
					})
			}

			// Author + timestamp + resolve/delete actions
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				design.AgentAvatar(cur.AuthorName, string(cur.AuthorKind), 18, p)
				design.Ellipsis(cur.AuthorName, design.RoleCaption, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink), style.FontWeight(design.FontWeightMedium))
				if ts := formatCommentMoment(cur.CreatedAt, props.NowMs); ts != "" {
					design.Text(ts, design.RoleCaption, p, style.TextColor(p.Faint), style.FontFeatures("tnum"), style.NoShrink(true))
				}
				if props.OnResolveComment != nil {
					resolveTip := locales.NotesCommentResolve()
					resolveIcon := "check"
					nextResolved := true
					if cur.Status == protocol.NoteCommentStatusResolved {
						resolveTip = locales.NotesCommentReopen()
						resolveIcon = "undo"
						nextResolved = false
					}
					cid := string(cur.ID)
					design.CompactIconButton(resolveIcon, resolveTip, design.CompactToneDefault, p).
						Label("comment-resolve-" + cid).
						OnClick(func() { props.OnResolveComment(cid, nextResolved) })
				}
				if props.OnDeleteComment != nil {
					cid := string(cur.ID)
					design.CompactIconButton("delete", locales.CommonDelete(), design.CompactToneDanger, p).
						Label("comment-delete-" + cid).
						OnClick(func() { props.OnDeleteComment(cid) })
				}
			})

			// Root comment body
			design.Text(cur.Body, design.RoleBody, p, style.FontSize(12.5), style.LineHeight(1.48), style.TextColor(p.Ink))

			// Threaded replies
			if len(cur.Replies) > 0 {
				myui.Column().
					Style(
						style.Width(style.Percent(100)),
						style.PaddingLeft(8),
						style.PaddingTop(4),
						style.Gap(6),
						style.BorderWidth(1, 0, 0, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						for _, rep := range cur.Replies {
							r := rep
							myui.Column().Label("comment-reply-"+string(r.ID)).Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
								myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(5)).Children(func() {
									design.AgentAvatar(r.AuthorName, string(r.AuthorKind), 15, p)
									design.Ellipsis(r.AuthorName, design.RoleCaption, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink), style.FontWeight(design.FontWeightMedium))
									if rts := formatCommentMoment(r.CreatedAt, props.NowMs); rts != "" {
										design.Text(rts, design.RoleCaption, p, style.TextColor(p.Faint), style.FontFeatures("tnum"), style.NoShrink(true))
									}
								})
								design.Text(r.Body, design.RoleMuted, p, style.FontSize(12), style.LineHeight(1.45), style.TextColor(p.Ink))
							})
						}
					})
			}

			// Inline reply input on active open thread
			if isActive && cur.Status == protocol.NoteCommentStatusOpen && props.OnReplyComment != nil {
				cid := string(cur.ID)
				sendReply := func() {
					txt := strings.TrimSpace(replySig.Peek())
					if txt == "" {
						return
					}
					replySig.Set("")
					props.OnReplyComment(cid, txt)
				}
				myui.Row().
					Style(style.Width(style.Percent(100)), style.Gap(4), style.Align(style.Center), style.PaddingTop(4)).
					Children(func() {
						inp := design.BareInput(replySig, p)
						inp.Label("comment-reply-input-" + cid)
						inp.Placeholder(locales.NotesCommentReplyPlaceholder())
						inp.OnSubmit(func() {
							if !inp.Composing() {
								sendReply()
							}
						})
						inp.Style(
							style.Grow(1),
							style.MinWidth(0),
							style.Height(26),
							style.PaddingX(8),
							style.Radius(design.DefaultRadii.SM),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							design.FontSans(),
							style.FontSize(12),
							style.TextColor(p.Ink),
						)
						design.CompactIconButton("send", locales.NotesCommentReply(), design.CompactToneDefault, p).
							Label("comment-reply-send-" + cid).
							OnClick(sendReply)
					})
			}
		})
	}
}

func renderCommentRailSuggestions(p design.Palette, props CommentRailProps, openSugs []protocol.Suggestion) {
	if len(openSugs) == 0 {
		myui.Column().
			Label("suggestion-rail-empty").
			Style(style.Width(style.Percent(100)), style.Padding(14, 12), style.Gap(6), style.Radius(design.DefaultRadii.LG), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
			Children(func() {
				design.Icon("diff", 15, p.Faint)
				design.Text(locales.NotesSuggestionEmpty(), design.RoleMuted, p)
			})
		return
	}
	for _, sg := range openSugs {
		cur := sg
		sid := string(cur.ID)
		isAct := props.ActiveSuggestionID != "" && props.ActiveSuggestionID == sid
		borderCol := p.Line
		if isAct {
			borderCol = p.Wheat.Alpha(0.75)
		}
		card := myui.Column().
			Label("rail-suggestion-"+sid).
			Style(
				style.Width(style.Percent(100)),
				style.Padding(10),
				style.Gap(6),
				style.Radius(design.DefaultRadii.LG),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(borderCol),
				style.Cursor(style.CursorPointer),
			)
		if props.OnSelectSuggestion != nil {
			card.OnClick(func() { props.OnSelectSuggestion(sid) })
		}
		card.Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				design.Icon("diff", 13, p.WarnInk)
				author := strings.TrimSpace(cur.Author)
				if author == "" {
					author = locales.NotesSuggestions()
				}
				design.Ellipsis(author, design.RoleCaption, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink), style.FontWeight(design.FontWeightMedium))
			})
			summary := ""
			if cur.Change.Summary != nil {
				summary = strings.TrimSpace(*cur.Change.Summary)
			} else if cur.Change.Content != nil {
				summary = truncateQuoteRunes(*cur.Change.Content, 72)
			}
			if summary == "" {
				summary = locales.NotesFormatOrWhitespaceOnly()
			}
			design.Text(summary, design.RoleMuted, p, style.FontSize(12), style.LineHeight(1.45))
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End), style.Gap(6), style.PaddingTop(2)).Children(func() {
				if props.OnRejectSuggestion != nil {
					design.ActionButton(locales.NotesReject(), design.ButtonGhost, p).
						Label("suggestion-reject-" + sid).
						OnClick(func() { props.OnRejectSuggestion(sid) })
				}
				if props.OnAcceptSuggestion != nil {
					design.ActionButton(locales.NotesAccept(), design.ButtonPrimary, p).
						Label("suggestion-accept-" + sid).
						OnClick(func() { props.OnAcceptSuggestion(sid) })
				}
			})
		})
	}
}

func renderCommentRailOutline(p design.Palette, props CommentRailProps) {
	myui.Column().
		Label("notes-outline-panel").
		Style(style.Width(style.Percent(100)), style.Gap(4)).
		Children(func() {
			for _, item := range props.Outline {
				cur := item
				fg := p.Muted
				wt := design.FontWeightRegular
				if cur.ID == props.ActiveOutlineID {
					fg = p.Accent
					wt = design.FontWeightMedium
				}
				myui.ButtonBase().
					Label("outline-"+cur.ID).
					Style(
						style.Direction(style.Horizontal),
						style.Width(style.Percent(100)),
						style.Justify(style.Start),
						style.PaddingLeft(float32(6+min(max(cur.Level, 0), 4)*10)),
						style.PaddingRight(6),
						style.PaddingY(4),
						style.Radius(design.DefaultRadii.SM),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if props.OnSelectOutline != nil {
							props.OnSelectOutline(cur.ID)
						}
					}).
					Children(func() {
						design.Ellipsis(cur.Title, design.RoleCaption, p, style.Grow(1), style.MinWidth(0), style.TextColor(fg), style.FontWeight(wt))
					})
			}
			if props.OutlineFooter != nil {
				myui.Column().
					Style(style.Width(style.Percent(100)), style.PaddingTop(8), style.MarginTop(4), style.Gap(4), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).
					Children(props.OutlineFooter)
			}
		})
}

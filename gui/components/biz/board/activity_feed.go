package board

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// IssueActivityFeedProps configures the pure IssueActivityFeed component.
type IssueActivityFeedProps struct {
	Records         []protocol.IssueActivityRecord
	Comments        []protocol.IssueComment
	ActorNames      map[string]string
	NowMs           int64
	OnDeleteComment func(commentID string)
}

// FormatActivityPayload translates any protocol.IssueActivityPayload variant into
// an icon name, human-readable summary, and semantic tone ("muted" | "leaf" | "wheat" | "berry").
func FormatActivityPayload(payload protocol.IssueActivityPayload) (icon, summary, tone string) {
	switch payload.Kind {
	case protocol.IssueActivityPayloadKindStatusChanged:
		if payload.StatusChanged != nil {
			t := "muted"
			if payload.StatusChanged.To == protocol.IssueStatusDone {
				t = "leaf"
			}
			return "partly", fmt.Sprintf("status %s → %s", payload.StatusChanged.From, payload.StatusChanged.To), t
		}
		return "partly", "status changed", "muted"
	case protocol.IssueActivityPayloadKindStartAtChanged:
		return "calendar", fmt.Sprintf("start date %s → %s", optTimestampLabel(payload.StartAtChanged, true), optTimestampLabel(payload.StartAtChanged, false)), "muted"
	case protocol.IssueActivityPayloadKindDueAtChanged:
		return "calendar", fmt.Sprintf("due date %s → %s", optTimestampLabel(payload.DueAtChanged, true), optTimestampLabel(payload.DueAtChanged, false)), "muted"
	case protocol.IssueActivityPayloadKindAssigneeChanged:
		return "agents", fmt.Sprintf("assignee %s → %s", optStrLabel(payload.AssigneeChanged, true), optStrLabel(payload.AssigneeChanged, false)), "muted"
	case protocol.IssueActivityPayloadKindOwnerChanged:
		from, to := "unassigned", "unassigned"
		if payload.OwnerChanged != nil {
			if payload.OwnerChanged.From != nil && payload.OwnerChanged.From.Id != "" {
				from = payload.OwnerChanged.From.Id
			}
			if payload.OwnerChanged.To != nil && payload.OwnerChanged.To.Id != "" {
				to = payload.OwnerChanged.To.Id
			}
		}
		return "agents", fmt.Sprintf("owner %s → %s", from, to), "muted"
	case protocol.IssueActivityPayloadKindPriorityChanged:
		if payload.PriorityChanged != nil {
			return "bolt", fmt.Sprintf("priority %s → %s", payload.PriorityChanged.From, payload.PriorityChanged.To), "wheat"
		}
		return "bolt", "priority changed", "muted"
	case protocol.IssueActivityPayloadKindTagsChanged:
		return "filter", formatListDelta("tags", payload.TagsChanged), "muted"
	case protocol.IssueActivityPayloadKindParentChanged:
		return "indent", fmt.Sprintf("parent %s → %s", optStrLabel(payload.ParentChanged, true), optStrLabel(payload.ParentChanged, false)), "muted"
	case protocol.IssueActivityPayloadKindDependenciesChanged:
		return "lock", formatListDelta("dependencies", payload.DependenciesChanged), "muted"
	case protocol.IssueActivityPayloadKindRelationsChanged:
		if payload.RelationsChanged != nil {
			var parts []string
			for _, a := range payload.RelationsChanged.Added {
				parts = append(parts, fmt.Sprintf("+%s %s", a.Kind, a.Issue))
			}
			for _, r := range payload.RelationsChanged.Removed {
				parts = append(parts, fmt.Sprintf("-%s %s", r.Kind, r.Issue))
			}
			if len(parts) > 0 {
				return "link", "relations " + strings.Join(parts, ", "), "muted"
			}
		}
		return "link", "relations changed", "muted"
	case protocol.IssueActivityPayloadKindTitleChanged:
		if payload.TitleChanged != nil {
			return "edit", fmt.Sprintf("title %q → %q", payload.TitleChanged.From, payload.TitleChanged.To), "muted"
		}
		return "edit", "title changed", "muted"
	case protocol.IssueActivityPayloadKindRepoChanged:
		return "repos", fmt.Sprintf("repo %s → %s", optStrLabel(payload.RepoChanged, true), optStrLabel(payload.RepoChanged, false)), "muted"
	case protocol.IssueActivityPayloadKindMentionDispatched:
		if payload.MentionDispatched != nil {
			return "mention", fmt.Sprintf("mentioned @%s (%s)", payload.MentionDispatched.Target.Id, payload.MentionDispatched.Mode), "leaf"
		}
		return "mention", "mention dispatched", "leaf"
	default:
		return "partly", string(payload.Kind), "muted"
	}
}

func optTimestampLabel(c *protocol.IssueActivityTimestampChanged, from bool) string {
	if c == nil {
		return "none"
	}
	v := c.To
	if from {
		v = c.From
	}
	if v == nil {
		return "none"
	}
	return FormatISODate(*v)
}

func optStrLabel(c *protocol.IssueActivityOptStringChanged, from bool) string {
	if c == nil {
		return "none"
	}
	v := c.To
	if from {
		v = c.From
	}
	if v == nil || strings.TrimSpace(*v) == "" {
		return "none"
	}
	return *v
}

func formatListDelta(label string, c *protocol.IssueActivityStringListChanged) string {
	if c == nil {
		return label + " changed"
	}
	var parts []string
	for _, a := range c.Added {
		parts = append(parts, "+"+a)
	}
	for _, r := range c.Removed {
		parts = append(parts, "-"+r)
	}
	if len(parts) == 0 {
		return label + " changed"
	}
	return label + " " + strings.Join(parts, ", ")
}

func actorDisplayName(actor protocol.ActorRef, names map[string]string) string {
	if names != nil {
		if n := strings.TrimSpace(names[actor.Id]); n != "" {
			return n
		}
	}
	if actor.Id != "" {
		return actor.Id
	}
	return string(actor.Kind)
}

func formatShortTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).UTC().Format("Jan 02 15:04")
}

// IssueActivityFeed renders typed activity payload rows and comment cards with delete callbacks.
func IssueActivityFeed(p design.Palette, props IssueActivityFeedProps) {
	myui.Column().
		Label("issue-activity-feed").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(8)).
		Children(func() {
			myui.Text(locales.BoardActivityTrajectoryComments()).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(600),
				style.TextColor(p.Muted),
			)

			// Typed activity records
			for _, rec := range props.Records {
				r := rec
				iconName, summary, tone := FormatActivityPayload(r.Payload)
				iconColor := p.Muted
				switch tone {
				case "leaf":
					iconColor = p.Leaf
				case "wheat":
					iconColor = p.Wheat
				case "berry":
					iconColor = p.Berry
				}
				actor := actorDisplayName(r.Actor, props.ActorNames)
				myui.Row().
					Label("activity-record-"+r.Id).
					Style(
						style.Width(style.Percent(100)),
						style.MinWidth(0),
						style.Align(style.Center),
						style.Gap(8),
						style.PaddingY(2),
					).
					Children(func() {
						myui.Row().
							Style(
								style.Width(20),
								style.Height(20),
								style.Radius(10),
								style.Background(p.Side),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.NoShrink(true),
							).
							Children(func() {
								components.Icon(iconName, 11, iconColor)
							})
						myui.Text(actor).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						myui.Text(summary).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Muted),
							style.Grow(1),
							style.MinWidth(0),
						)
						if ts := formatShortTime(r.CreatedAt); ts != "" {
							myui.Text(ts).Style(
								style.Font(design.DefaultTypography.Mono),
								style.FontSize(10),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						}
					})
			}

			// Comment cards
			for _, cm := range props.Comments {
				c := cm
				author := actorDisplayName(c.Author, props.ActorNames)
				myui.Column().
					Label("comment-card-"+c.Id).
					Style(
						style.Width(style.Percent(100)),
						style.MinWidth(0),
						style.Padding(10, 12, 10, 12),
						style.Gap(6),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								components.AgentAvatar(author, string(c.Author.Kind), 16, p)
								myui.Text(author).Style(
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(600),
									style.TextColor(p.Ink),
								)
								if ts := formatShortTime(c.CreatedAt); ts != "" {
									myui.Text(ts).Style(
										style.Font(design.DefaultTypography.Mono),
										style.FontSize(10),
										style.TextColor(p.Faint),
									)
								}
							})
							if props.OnDeleteComment != nil {
								components.ActionButton("Delete", components.ButtonGhost, p).
									Label("comment-delete-" + c.Id).
									OnClick(func() { props.OnDeleteComment(c.Id) })
							}
						})
						myui.Text(c.Body).Style(
							style.Width(style.Percent(100)),
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12),
							style.LineHeight(1.45),
							style.TextColor(p.Ink),
						)
						if len(c.Attachments) > 0 {
							myui.Textf("%d attachment(s)", len(c.Attachments)).Style(
								style.Font(design.DefaultTypography.Mono),
								style.FontSize(10),
								style.TextColor(p.Faint),
							)
						}
					})
			}
		})
}

// ActRunRow describes a live or past agent execution run associated with an issue.
type ActRunRow struct {
	Session   *protocol.Session
	LastRun   *protocol.IssueLastRun
	ChannelID string
	Label     string
	Live      bool
}

// ActLinesProps configures the ActLines live/past execution run strip.
type ActLinesProps struct {
	Runs          []ActRunRow
	OnOpenSession func(sessionID string)
	OnOpenChannel func(channelID string)

	// Move and Words are what the user did that the frame does not show yet.
	Move          *PendingMove
	Words         []PendingWord
	OnSayAgain    func(key string)
	OnTakeBack    func(key string)
	OnRetryMove   func(key string)
	OnPutBackMove func(key string)
}

// ActLines renders live and past execution run rows with open-session and
// open-linked-channel conversation callbacks.
func ActLines(p design.Palette, props ActLinesProps) {
	PendingActs(p, PendingActsProps{
		Move: props.Move, Words: props.Words,
		OnSayAgain: props.OnSayAgain, OnTakeBack: props.OnTakeBack,
		OnRetryMove: props.OnRetryMove, OnPutBackMove: props.OnPutBackMove,
	})
	if len(props.Runs) == 0 {
		return
	}
	myui.Column().
		Label("issue-act-lines").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6)).
		Children(func() {
			for idx, row := range props.Runs {
				r := row
				sessionID := ""
				title := strings.TrimSpace(r.Label)
				meta := ""
				if r.Session != nil {
					sessionID = string(r.Session.Id)
					if title == "" {
						title = r.Session.Name
					}
					meta = fmt.Sprintf("%s · %s", r.Session.Runtime, r.Session.Phase.Tag)
				}
				if r.LastRun != nil {
					outcome := "running"
					if r.LastRun.Outcome != nil {
						outcome = string(*r.LastRun.Outcome)
					}
					if meta != "" {
						meta += " · " + outcome
					} else {
						meta = outcome
					}
				}
				if title == "" {
					title = fmt.Sprintf("Run #%d", idx+1)
				}
				rowKey := sessionID
				if rowKey == "" {
					rowKey = fmt.Sprintf("%d", idx)
				}
				bg, border, dotCol := p.Side, p.Line, p.Muted
				if r.Live {
					bg, border, dotCol = p.OkSoft, p.Leaf.Alpha(0.4), p.Leaf
				}

				myui.Row().
					Label("act-run-"+rowKey).
					Style(
						style.Width(style.Percent(100)),
						style.MinWidth(0),
						style.Padding(8, 10, 8, 10),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Gap(8),
						style.Radius(components.DefaultRadii.MD),
						style.Background(bg),
						style.BorderWidth(1),
						style.BorderColor(border),
					).
					Children(func() {
						myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
							components.StatusDot(7, dotCol)
							myui.Text(title).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(500),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
							if meta != "" {
								myui.Text(meta).Style(
									style.Font(design.DefaultTypography.Mono),
									style.FontSize(11),
									style.TextColor(p.Muted),
									style.SingleLine(true),
								)
							}
						})
						myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(6)).Children(func() {
							if sessionID != "" && props.OnOpenSession != nil {
								sid := sessionID
								components.ActionButton("Open session", components.ButtonSecondary, p).
									Label("act-open-session-" + sid).
									OnClick(func() { props.OnOpenSession(sid) })
							}
							if r.ChannelID != "" && props.OnOpenChannel != nil {
								cid := r.ChannelID
								components.ActionButton("Conversation", components.ButtonGhost, p).
									Label("act-open-channel-" + cid).
									OnClick(func() { props.OnOpenChannel(cid) })
							}
						})
					})
			}
		})
}

// ReopenBannerProps configures the closed-issue reopen banner.
type ReopenBannerProps struct {
	IssueTitle      string
	ClosedLabel     string
	OnRequestReopen func()
}

// ReopenBanner renders a compact banner on closed issues inviting the user to reopen.
func ReopenBanner(p design.Palette, props ReopenBannerProps) {
	closedText := strings.TrimSpace(props.ClosedLabel)
	if closedText == "" {
		closedText = locales.BoardClosed()
	}
	myui.Row().
		Label("reopen-banner").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(8, 12, 8, 12),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Gap(8),
			style.Radius(components.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
				components.Icon("undo", 13, p.Muted)
				myui.Textf("%s · %s", closedText, props.IssueTitle).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			})
			components.ActionButton("Reopen", components.ButtonSecondary, p).
				Label("reopen-banner-action").
				OnClick(func() {
					if props.OnRequestReopen != nil {
						props.OnRequestReopen()
					}
				})
		})
}

// ReopenDialogBodyProps configures the ReopenDialogBody confirmation form.
type ReopenDialogBodyProps struct {
	IssueTitle    string
	InitialReason string
	OnConfirm     func(reason string)
	OnCancel      func()
}

// ReopenDialogBody renders the reopen confirmation body with reason input and confirm/cancel buttons.
func ReopenDialogBody(p design.Palette, props ReopenDialogBodyProps) {
	reason := myui.NewSignal(props.InitialReason)
	confirm := func() {
		if props.OnConfirm != nil {
			props.OnConfirm(strings.TrimSpace(reason.Peek()))
		}
	}

	myui.Column().
		Label("reopen-dialog-body").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(10)).
		Children(func() {
			myui.Textf("Reopen %s", props.IssueTitle).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(600),
				style.TextColor(p.Ink),
			)
			components.TextField(reason, "Why reopen this issue?", p).
				OnSubmit(confirm).
				Label("reopen-reason-input").
				Style(style.Width(style.Percent(100)))
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Justify(style.End),
					style.Align(style.Center),
					style.Gap(8),
					style.Padding(8, 0, 0, 0),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
						Label("reopen-cancel").
						OnClick(func() {
							if props.OnCancel != nil {
								props.OnCancel()
							}
						})
					components.ActionButton("Reopen", components.ButtonPrimary, p).
						Label("reopen-confirm").
						OnClick(confirm)
				})
		})
}

// ImpactPreviewCardProps configures the ImpactPreviewCard for delete/status-change previews.
type ImpactPreviewCardProps struct {
	Title        string
	Preview      protocol.Preview
	Danger       bool
	ConfirmLabel string
	OnConfirm    func()
	OnCancel     func()
}

// ImpactPreviewCard renders warnings from protocol.Preview (EndpointIssuePreviewDelete /
// EndpointIssueStatusPreviewUpdate) with confirm and cancel actions.
func ImpactPreviewCard(p design.Palette, props ImpactPreviewCardProps) {
	bg, border, fg := p.WarnSoft, p.Wheat.Alpha(0.45), p.WarnInk
	btnVariant := components.ButtonPrimary
	if props.Danger {
		bg, border, fg = p.BadSoft, p.Berry.Alpha(0.4), p.Berry
		btnVariant = components.ButtonDanger
	}
	confirmLabel := strings.TrimSpace(props.ConfirmLabel)
	if confirmLabel == "" {
		if props.Danger {
			confirmLabel = locales.CommonConfirmDelete()
		} else {
			confirmLabel = locales.BoardAccept()
		}
	}

	myui.Column().
		Label("impact-preview-card").
		Style(
			style.Width(style.Percent(100)),
			style.MinWidth(0),
			style.Padding(10, 12, 10, 12),
			style.Gap(8),
			style.Radius(components.DefaultRadii.MD),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
				components.Icon("warn", 13, fg)
				myui.Text(props.Title).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(600),
					style.TextColor(fg),
				)
			})
			for idx, item := range props.Preview.Does {
				myui.Textf("• %s", item).
					Label(fmt.Sprintf("impact-preview-item-%d", idx)).
					Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Ink),
					)
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End), style.Gap(8)).Children(func() {
				if props.OnCancel != nil {
					components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
						Label("impact-preview-cancel").
						OnClick(props.OnCancel)
				}
				if props.OnConfirm != nil {
					components.ActionButton(confirmLabel, btnVariant, p).
						Label("impact-preview-confirm").
						OnClick(props.OnConfirm)
				}
			})
		})
}

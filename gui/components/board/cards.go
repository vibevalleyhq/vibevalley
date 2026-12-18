package board

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blocks"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// DropGhost renders the dashed drop-placeholder ghost inside a Kanban lane.
func DropGhost(p design.Palette, props DropGhostProps) {
	myui.Column().
		Label("drop-placeholder-"+props.StatusKey).
		Style(
			style.Width(style.Percent(100)),
			style.MinHeight(76),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Leaf.Alpha(0.08)),
			style.Padding(10, 12, 10, 12),
			style.Justify(style.SpaceBetween),
			style.Gap(6),
			style.Overflow(style.Clip),
		).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			inner := myui.Rect{X: r.X + 0.75, Y: r.Y + 0.75, W: max(0, r.W-1.5), H: max(0, r.H-1.5)}
			pt.StrokeDashed(inner, p.Leaf, 5, 1.2)
		}).
		Children(func() {
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Gap(8),
				style.Opacity(0.75),
			).Children(func() {
				myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
					if props.RenderStatusMark != nil {
						props.RenderStatusMark()
					}
					if props.IssueNumber > 0 {
						myui.Textf("#%d", props.IssueNumber).Style(
							design.FontSans(),
							style.FontSize(11),
							style.FontWeight(design.FontWeightRegular),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					}
				})
				myui.Text(props.ColumnTitle).Style(
					design.FontSans(),
					style.FontSize(11),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.OkInk),
					style.SingleLine(true),
				)
			})
			myui.Text(props.IssueTitle).Style(
				style.Width(style.Percent(100)),
				design.FontSans(),
				style.FontSize(13),
				style.FontWeight(design.FontWeightRegular),
				style.LineHeight(1.46),
				style.TextColor(p.Muted),
				style.MaxLines(2),
			)
		})
}

// IssueCard renders a draggable Kanban issue card with priority bars, metadata row, tags,
// start-in-projects action, avatars, and optional media preview badge.
func IssueCard(p design.Palette, props IssueCardProps) {
	myui.ButtonBase().
		Label(fmt.Sprintf("#%d %s", props.Number, props.Title)).
		Style(issueCardAttrs(p, props)...).
		Drag(CardDrag{ID: props.ID, From: props.LaneStatus}).
		OnDragging(func(active bool) {
			if props.OnDragging != nil {
				props.OnDragging(active)
			}
		}).
		OnDragOver(func(d CardDrag, over bool) {
			if props.OnDragOver != nil {
				props.OnDragOver(d, over)
			}
		}).
		OnDrop(func(d CardDrag, _ myui.Point) {
			if props.OnDrop != nil {
				props.OnDrop(d)
			}
		}).
		OnClick(func() {
			if props.OnClick != nil {
				props.OnClick()
			}
		}).
		Children(func() {
			renderIssueCardHeaderRow(p, props)
			myui.Text(props.Title).Style(
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				style.MaxLines(2),
				design.FontSans(),
				style.FontSize(13),
				style.FontWeight(design.FontWeightRegular),
				style.LineHeight(1.46),
				style.TextColor(p.Ink),
			)
			renderIssueCardMetaRow(p, props)
			renderIssueCardBottomRow(p, props)
			if props.PreviewLabel != "" {
				cardSoftChip(props.PreviewLabel, p.Side, p.Line, p.Muted, "image", p.Muted)
			}
		})
}

func issueCardAttrs(p design.Palette, props IssueCardProps) []style.Attr {
	cardBg, border := p.Elevated, p.Line
	if props.Selected {
		cardBg = p.Selected
		border = p.Accent
	} else if props.IsDragging {
		border = p.Wheat
	}
	return []style.Attr{
		style.Direction(style.Vertical),
		style.Align(style.Start),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Overflow(style.Clip),
		style.Radius(design.DefaultRadii.LG),
		style.Background(cardBg),
		style.BorderWidth(1),
		style.BorderColor(border),
		style.Padding(10, 12, 10, 12),
		style.Gap(6),
		style.Cursor(style.CursorPointer),
		style.Hover(style.BorderColor(p.LineStrong), style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise})),
	}
}

func renderIssueCardHeaderRow(p design.Palette, props IssueCardProps) {
	showPriority := props.Priority == "urgent" || props.Priority == "high"
	myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
		myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4)).Children(func() {
			myui.Textf("#%d", props.Number).Style(
				design.FontSans(),
				style.FontSize(11),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(p.Faint),
				style.SingleLine(true),
			)
			if props.Repo != "" {
				myui.Text("·").Style(
					design.FontSans(),
					style.FontSize(11),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
				design.EllipsisText(props.Repo,
					style.MinWidth(0),
					design.FontSans(),
					style.FontSize(11),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Faint),
				)
			}
		})
		if showPriority {
			design.PriorityBars(props.Priority, p)
		}
	})
}

func renderIssueCardMetaRow(p design.Palette, props IssueCardProps) {
	hasLive := props.LiveChip != nil && props.LiveChip.Label != ""
	if !hasLive && !props.HasProgress && props.DateLabel == "" {
		return
	}
	myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
		if hasLive {
			renderIssueCardLiveChip(props.LiveChip)
		}
		if props.HasProgress {
			design.ProgressRing(props.ProgressDone, props.ProgressTotal, p)
		}
		if props.DateLabel != "" {
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(4)).Children(func() {
				design.Icon("calendar", 10, p.Muted)
				myui.Text(props.DateLabel).Style(
					design.FontSans(),
					style.FontSize(11),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
			})
		}
	})
}

func renderIssueCardLiveChip(chip *CardLiveChip) {
	myui.Row().Style(
		style.NoShrink(true),
		style.Align(style.Center),
		style.Radius(design.DefaultRadii.SM),
		style.Background(chip.Bg),
		style.BorderWidth(1),
		style.BorderColor(chip.Border),
		style.PaddingX(6),
		style.PaddingY(1),
	).Children(func() {
		myui.Text(chip.Label).Style(
			design.FontSans(),
			style.FontSize(11),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(chip.Fg),
			style.SingleLine(true),
		)
	})
}

func renderIssueCardBottomRow(p design.Palette, props IssueCardProps) {
	hasOwner := props.OwnerID != ""
	hasAgent := props.AssignedAgent != ""
	hasBottomRow := props.ParentLabel != "" || props.BlockerLabel != "" || len(props.Tags) > 0 ||
		hasAgent || hasOwner || props.ShowStartInProjects
	if !hasBottomRow {
		return
	}
	myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.End), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
		renderIssueCardTags(p, props)
		if hasAgent || hasOwner || props.ShowStartInProjects {
			renderIssueCardAssignees(p, props, hasOwner, hasAgent)
		}
	})
}

func renderIssueCardTags(p design.Palette, props IssueCardProps) {
	myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4), style.Overflow(style.Clip)).Children(func() {
		if props.ParentLabel != "" {
			cardSoftChip("> "+props.ParentLabel, p.Side, p.Line, p.Muted, "", p.Muted)
		}
		if props.BlockerLabel != "" {
			cardSoftChip(props.BlockerLabel, p.WarnSoft, p.Wheat.Alpha(0.45), p.WarnInk, "lock", p.WarnInk)
		}
		maxTags := 3
		if props.ParentLabel != "" || props.BlockerLabel != "" {
			maxTags = 2
		}
		shownTags := min(len(props.Tags), maxTags)
		for i := range shownTags {
			cardSoftChip(props.Tags[i], p.Side, p.Line, p.Muted, "", p.Muted)
		}
		if len(props.Tags) > shownTags {
			cardSoftChip(fmt.Sprintf("+%d", len(props.Tags)-shownTags), p.Side, p.Line, p.Faint, "", p.Faint)
		}
	})
}

func renderIssueCardAssignees(p design.Palette, props IssueCardProps, hasOwner, hasAgent bool) {
	myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(4)).Children(func() {
		if props.ShowStartInProjects && props.OnStartInProjects != nil {
			design.IconButton("chat", props.StartLabel, false, p).
				Key("card-start-projects-" + props.ID).
				OnClick(props.OnStartInProjects)
		}
		if hasOwner {
			design.AgentAvatar(props.OwnerID, props.OwnerKind, 16, p)
		}
		if hasAgent {
			design.AgentAvatar(props.AssignedAgent, "worker", 18, p)
		}
	})
}

func cardSoftChip(text string, bg, border, fg style.Color, icon string, iconColor style.Color) {
	myui.Row().Style(
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(4),
		style.Radius(design.DefaultRadii.SM),
		style.Background(bg),
		style.BorderWidth(1),
		style.BorderColor(border),
		style.PaddingX(6),
		style.PaddingY(1),
	).Children(func() {
		if icon != "" {
			design.Icon(icon, 10, iconColor)
		}
		myui.Text(text).Style(
			design.FontSans(),
			style.FontSize(11),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(fg),
			style.SingleLine(true),
		)
	})
}

// CardDrag is the typed drag payload carried by mygo/ui Element.Drag / OnDrop
// for native pointer drag-and-drop across Kanban lanes and intra-lane card slots.
type CardDrag struct {
	ID   string
	From string
}

// TriageItem represents a single backlog triage suggestion row.
type TriageItem struct {
	ID          string
	IssueNumber int64
	IssueTitle  string
	Summary     string
}

// TriagePanelProps configures the Board triage suggestions popover panel.
type TriagePanelProps struct {
	Items             []TriageItem
	ShowSuggestTriage bool
	OnConfirm         func(id string)
	OnDismiss         func(id string)
	OnSuggestTriage   func()
}

// FilterPanelProps configures the Board unified filter popover panel (scope, pulse, repo).
type FilterPanelProps struct {
	Scope         string
	Pulse         PulseFilter
	PulseCounts   PulseCounts
	RepoFilter    string
	Repos         []string
	HasActive     bool
	OnChangeScope func(next string)
	OnSelectPulse func(next PulseFilter)
	OnToggleRepo  func(repoName string)
	OnClear       func()
}

// DragBannerProps configures the pure Board active-drag indicator banner.
type DragBannerProps struct {
	PhaseText       string
	IssueID         string
	FromStatusLabel string
	OnCancelDrag    func()
}

// DropGhostProps configures the pure dashed drop-placeholder card shown during drag.
type DropGhostProps struct {
	StatusKey        string
	ColumnTitle      string
	IssueNumber      int64
	IssueTitle       string
	RenderStatusMark func()
}

// CardLiveChip holds the styling and label for an issue's live execution status pill.
type CardLiveChip struct {
	Label  string
	Bg     style.Color
	Border style.Color
	Fg     style.Color
}

// IssueCardProps configures the pure business Kanban IssueCard component.
type IssueCardProps struct {
	ID                  string
	LaneStatus          string
	Number              int64
	Title               string
	Repo                string
	Priority            string // "urgent" | "high" | ...
	Selected            bool
	IsDragging          bool
	LiveChip            *CardLiveChip
	HasProgress         bool
	ProgressDone        int
	ProgressTotal       int
	DateLabel           string
	ParentLabel         string
	BlockerLabel        string
	Tags                []string
	ShowStartInProjects bool
	StartLabel          string
	OwnerID             string
	OwnerKind           string
	AssignedAgent       string
	PreviewLabel        string

	OnClick           func()
	OnStartInProjects func()
	OnDragging        func(active bool)
	OnDragOver        func(drag CardDrag, over bool)
	OnDrop            func(drag CardDrag)
}

// StatusMark renders the compact vector status glyph for an issue status
// ("backlog" | "todo" | "in_progress" | "in_review" | "done" | "cancelled").
func StatusMark(status string, size float32, p design.Palette) myui.Element {
	return blocks.IssueStatusMark(protocol.IssueStatus(status), size, p)
}

// AllowsReview gates the two issue.review operations on the projected stage.
func AllowsReview(stage protocol.IssueStage, pass bool) bool {
	if stage.State != protocol.IssueStageKindReviewing {
		return false
	}
	if pass {
		return StageHasAct(stage, protocol.IssueActComplete) || StageHasAct(stage, protocol.IssueActAcknowledge)
	}
	return StageHasAct(stage, protocol.IssueActReject)
}

// ReviewConfirmed requires a response for the requested issue and verdict.
func ReviewConfirmed(req protocol.IssueReviewInput, result protocol.Issue) bool {
	want := protocol.IssueStatusDone
	if !req.Pass {
		want = protocol.IssueStatusInProgress
	}
	return result.Id == req.Id && result.Status == want
}

// TriagePanel renders pending backlog triage suggestions and the suggest action inside a Popover.
func TriagePanel(p design.Palette, props TriagePanelProps) {
	myui.Column().
		Label("board-triage-panel").
		Style(style.Width(style.Percent(100)), style.Gap(10), style.Padding(4)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Textf("%s (%d)", locales.BoardTriageSuggestions(), len(props.Items)).Style(
					design.FontSans(),
					style.FontSize(12),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Ink),
				)
				if props.ShowSuggestTriage || props.OnSuggestTriage != nil {
					design.ActionButtonWithIcon("generate", locales.BoardTriageSuggestions(), design.ButtonSecondary, p).
						Label("pulse-suggest-triage").
						OnClick(func() {
							if props.OnSuggestTriage != nil {
								props.OnSuggestTriage()
							}
						})
				}
			})

			if len(props.Items) == 0 {
				myui.Text(locales.BoardNoMatchingIssues()).Style(
					design.FontSans(),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
				return
			}

			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
				for _, item := range props.Items {
					it := item
					myui.Column().
						Label("board-triage-item-"+it.ID).
						Style(
							style.Width(style.Percent(100)),
							style.Padding(8),
							style.Gap(6),
							style.Radius(design.DefaultRadii.MD),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Textf("#%d %s", it.IssueNumber, it.IssueTitle).Style(
								design.FontSans(),
								style.FontSize(12),
								style.FontWeight(design.FontWeightMedium),
								style.TextColor(p.Ink),
							)
							if it.Summary != "" {
								myui.Text(it.Summary).Style(
									design.FontSans(),
									style.FontSize(11),
									style.TextColor(p.Muted),
								)
							}
							myui.Row().Style(style.Gap(6), style.Align(style.Center), style.Justify(style.End)).Children(func() {
								design.ActionButton(locales.BoardDismissTriage(), design.ButtonGhost, p).
									Label("board-triage-dismiss-" + it.ID).
									OnClick(func() {
										if props.OnDismiss != nil {
											props.OnDismiss(it.ID)
										}
									})
								design.ActionButton(locales.BoardConfirmTriage(), design.ButtonPrimary, p).
									Label("board-triage-confirm-" + it.ID).
									OnClick(func() {
										if props.OnConfirm != nil {
											props.OnConfirm(it.ID)
										}
									})
							})
						})
				}
			})
		})
}

func PulseLabel(pulse PulseFilter) string {
	switch pulse {
	case PulseBlocked:
		return locales.BoardFilterBlocked()
	case PulseInReview:
		return locales.SharedStatusInReview()
	case PulseOverdue:
		return locales.BoardFilterOverdue()
	default:
		return locales.BoardFilterAny()
	}
}

// FilterPanel renders the unified Board Scope, Pulse, and Repository filter controls inside a Popover.
func FilterPanel(p design.Palette, props FilterPanelProps) {
	activePulse := props.Pulse
	if activePulse == "" {
		activePulse = PulseAll
	}
	pills := []struct {
		id    PulseFilter
		count int
		warn  bool
	}{
		{PulseAll, props.PulseCounts.All, false},
		{PulseBlocked, props.PulseCounts.Blocked, true},
		{PulseInReview, props.PulseCounts.InReview, false},
		{PulseOverdue, props.PulseCounts.Overdue, true},
	}

	myui.Column().
		Label("board-filter-panel").
		Style(style.Width(style.Percent(100)), style.Gap(10), style.Padding(4)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(locales.BoardFilter()).Style(
					design.FontSans(),
					style.FontSize(12),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Ink),
				)
				if props.HasActive && props.OnClear != nil {
					design.ActionButton(locales.BoardFilterReset(), design.ButtonGhost, p).
						Label("board-filter-clear").
						OnClick(props.OnClear)
				}
			})

			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
				myui.Text(locales.BoardFilterScope()).Style(
					design.FontSans(),
					style.FontSize(11),
					style.TextColor(p.Muted),
				)
				design.SegmentedControl([]design.SegmentedOption{
					{ID: "all", Label: locales.CommonAll(), TestLabel: "Scope All"},
					{ID: "active", Label: locales.BoardActive(), TestLabel: "Scope Active"},
					{ID: "backlog", Label: locales.BoardBacklog(), TestLabel: "Scope Backlog"},
					{ID: "closed", Label: locales.BoardClosed(), TestLabel: "Scope Closed"},
				}, props.Scope, func(next string) {
					if props.OnChangeScope != nil {
						props.OnChangeScope(next)
					}
				}, p)
			})

			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
				myui.Text(locales.BoardFilterCondition()).Style(
					design.FontSans(),
					style.FontSize(11),
					style.TextColor(p.Muted),
				)
				myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(5)).Children(func() {
					for _, pl := range pills {
						item := pl
						selected := activePulse == item.id
						bg, border, fg := p.Page, p.Line, p.Muted
						if selected {
							bg, border, fg = p.Selected, p.Accent, p.Ink
						} else if item.warn && item.count > 0 {
							bg, border, fg = p.WarnSoft, p.Wheat.Alpha(0.45), p.WarnInk
						}
						myui.ButtonBase().
							Label("pulse-pill-"+string(item.id)).
							Style(
								style.Direction(style.Horizontal),
								style.Height(24),
								style.PaddingX(8),
								style.Gap(5),
								style.Align(style.Center),
								style.Radius(design.DefaultRadii.SM),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(border),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								if props.OnSelectPulse != nil {
									props.OnSelectPulse(item.id)
								}
							}).
							Children(func() {
								myui.Text(PulseLabel(item.id)).Style(
									design.FontSans(),
									style.FontSize(11),
									style.FontWeight(design.FontWeightRegular),
									style.TextColor(fg),
									style.SingleLine(true),
								)
								design.CountPill(strconv.Itoa(item.count), selected, p)
							})
					}
				})
			})

			if len(props.Repos) > 0 {
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
					myui.Text(locales.BoardLookRepo()).Style(
						design.FontSans(),
						style.FontSize(11),
						style.TextColor(p.Muted),
					)
					myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(5)).Children(func() {
						for _, rp := range props.Repos {
							repoName := rp
							active := props.RepoFilter == repoName
							bg := p.Elevated
							fg := p.Muted
							border := p.ShellBorder
							if active {
								bg = p.OkSoft
								fg = p.OkInk
								border = p.Accent.Alpha(0.4)
							}
							myui.ButtonBase().Label("repo-filter-"+repoName).Style(
								style.Height(24),
								style.PaddingX(8),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(design.DefaultRadii.SM),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(border),
								style.Cursor(style.CursorPointer),
							).OnClick(func() {
								if props.OnToggleRepo != nil {
									props.OnToggleRepo(repoName)
								}
							}).Children(func() {
								myui.Text(repoName).Style(
									design.FontSans(),
									style.FontSize(11),
									style.FontWeight(design.FontWeightRegular),
									style.TextColor(fg),
									style.SingleLine(true),
								)
							})
						}
					})
				})
			}
		})
}

// DragBanner renders the active-drag status bar with a Cancel Drag button.
func DragBanner(p design.Palette, props DragBannerProps) {
	myui.Row().
		Label("board-drag-banner").
		Style(
			style.PaddingX(16),
			style.PaddingY(7),
			style.Gap(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.WarnSoft),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Wheat.Alpha(0.45)),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				design.Icon("moveUp", 14, p.WarnInk)
				myui.Textf("%s · %s (%s)", props.PhaseText, props.IssueID, props.FromStatusLabel).Style(
					design.FontSans(),
					style.FontSize(12),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.WarnInk),
				)
			})
			design.ActionButton(locales.BoardCancelDrag(), design.ButtonSecondary, p).
				Label("board-cancel-drag").
				OnClick(func() {
					if props.OnCancelDrag != nil {
						props.OnCancelDrag()
					}
				})
		})
}

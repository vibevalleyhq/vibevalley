package board

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"

	"vibevalley.dev/vibevalley/locales"
)

// TriagePanel renders pending backlog triage suggestions and the suggest action inside a Popover.
func TriagePanel(p design.Palette, props TriagePanelProps) {
	myui.Column().
		Label("board-triage-panel").
		Style(style.Width(style.Percent(100)), style.Gap(10), style.Padding(4)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Textf("%s (%d)", locales.BoardTriageSuggestions(), len(props.Items)).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Ink),
				)
				if props.ShowSuggestTriage || props.OnSuggestTriage != nil {
					design.ActionButtonWithIcon("spark", locales.BoardTriageSuggestions(), design.ButtonSecondary, p).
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
					style.Font(design.DefaultTypography.Sans),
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
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(design.FontWeightMedium),
								style.TextColor(p.Ink),
							)
							if it.Summary != "" {
								myui.Text(it.Summary).Style(
									style.Font(design.DefaultTypography.Sans),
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

// FilterPanel renders the unified Board Scope, Pulse, and Repository filter controls inside a Popover.
func FilterPanel(p design.Palette, props FilterPanelProps) {
	activePulse := props.Pulse
	if activePulse == "" {
		activePulse = PulseAll
	}
	pills := []struct {
		id    PulseFilter
		label string
		count int
		warn  bool
	}{
		{PulseAll, locales.CommonAll(), props.PulseCounts.All, false},
		{PulseActive, locales.BoardActive(), props.PulseCounts.Active, false},
		{PulseBlocked, "Blocked", props.PulseCounts.Blocked, true},
		{PulseInReview, "In Review", props.PulseCounts.InReview, false},
		{PulseOverdue, "Overdue", props.PulseCounts.Overdue, true},
		{PulseTriage, "Triage", props.PulseCounts.Triage, false},
	}

	myui.Column().
		Label("board-filter-panel").
		Style(style.Width(style.Percent(100)), style.Gap(10), style.Padding(4)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(locales.BoardFilter()).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Ink),
				)
				if props.HasActive && props.OnClear != nil {
					design.ActionButton("Clear", design.ButtonGhost, p).
						Label("board-filter-clear").
						OnClick(props.OnClear)
				}
			})

			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
				myui.Text("Scope").Style(
					style.Font(design.DefaultTypography.Sans),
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
				myui.Text("Status").Style(
					style.Font(design.DefaultTypography.Sans),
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
								myui.Text(item.label).Style(
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(11),
									style.FontWeight(design.FontWeightRegular),
									style.TextColor(fg),
									style.SingleLine(true),
								)
								design.CountPill(fmt.Sprintf("%d", item.count), selected, p)
							})
					}
				})
			})

			if len(props.Repos) > 0 {
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
					myui.Text("Repository").Style(
						style.Font(design.DefaultTypography.Sans),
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
									style.Font(design.DefaultTypography.Sans),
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
					style.Font(design.DefaultTypography.Sans),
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

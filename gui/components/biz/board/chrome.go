package board

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// TriageBanner renders pending backlog triage suggestions with confirm/dismiss actions.
func TriageBanner(p design.Palette, props TriageBannerProps) {
	myui.Column().
		Label("board-triage-banner").
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.Padding(8, 16, 8, 16),
			style.Gap(6),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Textf("%s (%d)", locales.BoardTriageSuggestions(), len(props.Items)).Style(
				style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Accent))
			for _, item := range props.Items {
				it := item
				myui.Row().
					Label("board-triage-item-"+it.ID).
					Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).
					Children(func() {
						myui.Textf("#%d %s — %s", it.IssueNumber, it.IssueTitle, it.Summary).Style(
							style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0))
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.ActionButton(locales.BoardConfirmTriage(), components.ButtonPrimary, p).
								Label("board-triage-confirm-" + it.ID).
								OnClick(func() {
									if props.OnConfirm != nil {
										props.OnConfirm(it.ID)
									}
								})
							components.ActionButton(locales.BoardDismissTriage(), components.ButtonGhost, p).
								Label("board-triage-dismiss-" + it.ID).
								OnClick(func() {
									if props.OnDismiss != nil {
										props.OnDismiss(it.ID)
									}
								})
						})
					})
			}
		})
}

// FilterBar renders the Board scope segmented control and repo filter pills.
func FilterBar(p design.Palette, props FilterBarProps) {
	myui.Row().
		Label("board-filter-bar").
		Style(
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(16),
			style.PaddingY(7),
			style.Gap(10),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.SegmentedControl([]components.SegmentedOption{
				{ID: "all", Label: locales.CommonAll(), TestLabel: "Scope All"},
				{ID: "active", Label: locales.BoardActive(), TestLabel: "Scope Active"},
				{ID: "backlog", Label: locales.BoardBacklog(), TestLabel: "Scope Backlog"},
				{ID: "closed", Label: locales.BoardClosed(), TestLabel: "Scope Closed"},
			}, props.Scope, func(next string) {
				if props.OnChangeScope != nil {
					props.OnChangeScope(next)
				}
			}, p)

			if len(props.Repos) > 0 {
				myui.Box().Style(style.Width(1), style.Height(16), style.Background(p.Line))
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
						style.Radius(components.DefaultRadii.SM),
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
							style.FontWeight(500),
							style.TextColor(fg),
							style.SingleLine(true),
						)
					})
				}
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
					style.FontWeight(500),
					style.TextColor(p.WarnInk),
				)
			})
			components.ActionButton(locales.BoardCancelDrag(), components.ButtonSecondary, p).
				Label("board-cancel-drag").
				OnClick(func() {
					if props.OnCancelDrag != nil {
						props.OnCancelDrag()
					}
				})
		})
}

package git

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// CommitsPaneProps configures the pure Git Commits history & diff drilldown pane.
type CommitsPaneProps struct {
	Branch         string
	Commits        []CommitItem
	SelectedHash   string
	SelectedDiff   string
	OnBack         func()
	OnRefresh      func()
	OnSelectCommit func(item CommitItem)
	OnCopyDiff     func(code string)
}

// CommitsPane renders either the selected commit diff view or the commit history list.
func CommitsPane(p design.Palette, props CommitsPaneProps) {
	myui.Column().
		Label("projects-right-commits").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			if props.SelectedHash != "" {
				var selCommit *CommitItem
				for i := range props.Commits {
					if props.Commits[i].Hash == props.SelectedHash {
						selCommit = &props.Commits[i]
						break
					}
				}
				myui.Row().
					Style(
						style.Height(32),
						style.Width(style.Percent(100)),
						style.NoShrink(true),
						style.PaddingX(8),
						style.Gap(6),
						style.Align(style.Center),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.ButtonBase().
							Label("right-commits-back").
							Style(
								style.Direction(style.Horizontal),
								style.Height(22),
								style.PaddingX(6),
								style.Gap(4),
								style.Align(style.Center),
								style.Radius(5),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								if props.OnBack != nil {
									props.OnBack()
								}
							}).
							Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
									design.Icon("back", 12, p.Muted)
									myui.Text(locales.ProjectsCommits2()).Style(
										style.Font(design.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(500),
										style.TextColor(p.Muted),
										style.SingleLine(true),
									)
								})
							})
						if selCommit != nil {
							myui.Text(selCommit.ShortHash).Style(
								style.Font(design.DefaultTypography.Mono),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.Accent),
								style.SingleLine(true),
							)
							myui.Text(truncateRunes(selCommit.Subject, 28)).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
						}
					})

				myui.Box().Style(style.Padding(10), style.Width(style.Percent(100))).Children(func() {
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language:        "diff",
						Code:            props.SelectedDiff,
						Highlight:       widgets.ShikiHighlight,
						ShowLineNumbers: false,
						OnCopy:          props.OnCopyDiff,
					})
				})
				return
			}

			myui.Row().
				Style(
					style.Height(32),
					style.Width(style.Percent(100)),
					style.NoShrink(true),
					style.PaddingX(12),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Textf("%s · %d", props.Branch, len(props.Commits)).Style(
						style.Font(design.DefaultTypography.Mono),
						style.FontSize(11.5),
						style.FontWeight(500),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
					components.IconButton("refresh", locales.ProjectsRefreshCommits(), false, p).
						Label("right-commits-refresh").
						OnClick(func() {
							if props.OnRefresh != nil {
								props.OnRefresh()
							}
						})
				})

			if len(props.Commits) == 0 {
				myui.Text(locales.ProjectsNoGitCommitsFound()).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Faint),
					style.Padding(14),
				)
				return
			}

			myui.Column().Style(style.Padding(8, 10, 12, 10), style.Gap(4), style.Width(style.Percent(100))).Children(func() {
				for _, cm := range props.Commits {
					c := cm
					myui.ButtonBase().
						Label("commit-row-"+c.ShortHash).
						Style(
							style.Direction(style.Vertical),
							style.Align(style.Start),
							style.Width(style.Percent(100)),
							style.Padding(8, 10, 8, 10),
							style.Gap(4),
							style.Radius(7),
							style.Background(p.Elevated),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							if props.OnSelectCommit != nil {
								props.OnSelectCommit(c)
							}
						}).
						Children(func() {
							myui.Text(truncateRunes(c.Subject, 52)).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(12.5),
								style.FontWeight(500),
								style.TextColor(p.Ink),
								style.SingleLine(true),
								style.Overflow(style.Clip),
							)
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
								myui.Text(c.ShortHash).Style(
									style.Font(design.DefaultTypography.Mono),
									style.FontSize(11),
									style.FontWeight(500),
									style.TextColor(p.Accent),
									style.SingleLine(true),
								)
								myui.Text(c.Author).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(11),
									style.TextColor(p.Muted),
									style.SingleLine(true),
								)
								myui.Text(c.RelTime).Style(
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(10.5),
									style.TextColor(p.Faint),
									style.SingleLine(true),
								)
							})
						})
				}
			})
		})
}

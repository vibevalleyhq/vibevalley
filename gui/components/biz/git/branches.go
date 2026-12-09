package git

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// BranchesPaneProps configures the pure Git Branches & Worktrees pane.
type BranchesPaneProps struct {
	NewBranchInput   *myui.Signal[string]
	BranchNotice     string
	ActiveWorktree   string
	Branches         []BranchItem
	Worktrees        []WorktreeItem
	OnCreateBranch   func(name string)
	OnCheckoutBranch func(name string)
	OnSelectWorktree func(item WorktreeItem)
}

// BranchesPane renders local branches, worktrees, remote branches, and branch creation.
func BranchesPane(p design.Palette, props BranchesPaneProps) {
	var localBranches, remoteBranches []BranchItem
	for _, b := range props.Branches {
		if b.Remote {
			remoteBranches = append(remoteBranches, b)
		} else {
			localBranches = append(localBranches, b)
		}
	}

	myui.Column().
		Label("projects-right-branches").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			myui.Row().
				Style(
					style.NoShrink(true),
					style.Padding(10, 10, 10, 10),
					style.Gap(6),
					style.Align(style.Center),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					if props.NewBranchInput != nil {
						components.TextField(props.NewBranchInput, locales.ProjectsNewBranchName(), p).Style(style.Grow(1))
					}
					components.ActionButtonWithIcon("add", locales.ProjectsCreate(), components.ButtonSecondary, p).
						Label("right-branch-create").
						Style(style.Height(26), style.NoShrink(true)).
						OnClick(func() {
							if props.OnCreateBranch == nil || props.NewBranchInput == nil {
								return
							}
							name := strings.TrimSpace(props.NewBranchInput.Peek())
							if name == "" {
								return
							}
							props.OnCreateBranch(name)
						})
				})

			if props.BranchNotice != "" {
				myui.Text(props.BranchNotice).Style(
					style.Padding(6, 12, 2, 12),
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.OkInk),
				)
			}

			myui.Column().Style(style.Padding(10, 10, 14, 10), style.Gap(12), style.Width(style.Percent(100))).Children(func() {
				// Local Branches
				myui.Column().Style(style.Gap(3)).Children(func() {
					myui.Textf("%s (%d)", locales.ProjectsLocalBranches(), len(localBranches)).Style(
						style.Padding(0, 4, 2, 4),
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Faint),
					)
					for _, br := range localBranches {
						b := br
						bg := style.Transparent
						if b.Current {
							bg = p.Selected
						}
						myui.ButtonBase().
							Label("branch-row-"+sanitizeSlug(b.Name)).
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(28),
								style.PaddingX(8),
								style.Gap(6),
								style.Align(style.Center),
								style.Radius(6),
								style.Background(bg),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								if b.Current || props.OnCheckoutBranch == nil {
									return
								}
								props.OnCheckoutBranch(b.Name)
							}).
							Children(func() {
								if b.Current {
									design.Icon("check", 12, p.Accent)
								} else {
									design.Icon("branch", 12, p.Faint)
								}
								myui.Text(b.Name).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(design.DefaultTypography.Mono),
									style.FontSize(12),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								if b.Upstream != "" {
									myui.Text(b.Upstream).Style(
										style.Font(design.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
							})
					}
				})

				// Worktrees
				if len(props.Worktrees) > 0 {
					myui.Column().Style(style.Gap(3)).Children(func() {
						myui.Textf("%s (%d)", locales.ProjectsWorktrees(), len(props.Worktrees)).Style(
							style.Padding(0, 4, 2, 4),
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Faint),
						)
						for _, item := range props.Worktrees {
							wItem := item
							isAct := filepath.Clean(props.ActiveWorktree) == filepath.Clean(wItem.Path)
							bg := p.Elevated
							border := p.Line
							if isAct {
								bg = p.Selected
								border = p.Accent
							}
							myui.ButtonBase().
								Label("right-worktree-"+sanitizeSlug(wItem.Branch)).
								Style(
									style.Direction(style.Vertical),
									style.Align(style.Start),
									style.Width(style.Percent(100)),
									style.Padding(7, 8, 7, 8),
									style.Gap(3),
									style.Radius(7),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(border),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() {
									if props.OnSelectWorktree != nil {
										props.OnSelectWorktree(wItem)
									}
								}).
								Children(func() {
									myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(5)).Children(func() {
										design.Icon("branch", 11.5, p.Accent)
										myui.Text(wItem.Branch).Style(
											style.Grow(1),
											style.MinWidth(0),
											style.Font(design.DefaultTypography.Mono),
											style.FontSize(11.5),
											style.FontWeight(500),
											style.TextColor(p.Ink),
											style.SingleLine(true),
										)
										if wItem.Main {
											components.PillBadge(locales.ProjectsMain(), p)
										}
									})
									components.MiddlePathText(wItem.Path,
										style.Width(style.Percent(100)),
										style.MinWidth(0),
										style.Font(design.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.TextColor(p.Faint),
									)
								})
						}
					})
				}

				// Remote Branches
				if len(remoteBranches) > 0 {
					myui.Column().Style(style.Gap(2)).Children(func() {
						myui.Textf("%s (%d)", locales.ProjectsRemoteBranches(), len(remoteBranches)).Style(
							style.Padding(0, 4, 2, 4),
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Faint),
						)
						for _, br := range remoteBranches {
							b := br
							myui.Row().Style(style.Height(24), style.PaddingX(8), style.Gap(6), style.Align(style.Center)).Children(func() {
								design.Icon("branch", 11, p.Faint)
								myui.Text(b.Name).Style(
									style.Font(design.DefaultTypography.Mono),
									style.FontSize(11.5),
									style.TextColor(p.Muted),
									style.SingleLine(true),
								)
							})
						}
					})
				}
			})
		})
}

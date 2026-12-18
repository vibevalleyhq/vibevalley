package git

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"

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
	localBranches, remoteBranches := splitGitBranches(props.Branches)

	myui.Column().
		Label("projects-right-branches").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			renderBranchCreateHeader(p, props)
			if props.BranchNotice != "" {
				design.Text(props.BranchNotice, design.RoleCaption, p, style.TextColor(p.OkInk), style.Padding(6, 12, 2, 12))
			}
			myui.Column().Style(style.Padding(10, 10, 14, 10), style.Gap(12), style.Width(style.Percent(100))).Children(func() {
				renderLocalBranchesSection(p, localBranches, props.OnCheckoutBranch)
				renderWorktreesSection(p, props)
				renderRemoteBranchesSection(p, remoteBranches)
			})
		})
}

func splitGitBranches(branches []BranchItem) (local, remote []BranchItem) {
	for _, b := range branches {
		if b.Remote {
			remote = append(remote, b)
		} else {
			local = append(local, b)
		}
	}
	return local, remote
}

func renderBranchSectionTitle(p design.Palette, title string, count int) {
	myui.Textf("%s (%d)", title, count).Style(
		style.Padding(0, 4, 2, 4),
		design.FontSans(),
		style.FontSize(11),
		style.FontWeight(design.FontWeightRegular),
		style.TextColor(p.Faint),
	)
}

func renderBranchCreateHeader(p design.Palette, props BranchesPaneProps) {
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
				design.TextField(props.NewBranchInput, locales.ProjectsNewBranchName(), p).Style(style.Grow(1))
			}
			design.ActionButtonWithIcon("add", locales.ProjectsCreate(), design.ButtonSecondary, p).
				Label("right-branch-create").
				Style(style.Height(26), style.NoShrink(true)).
				OnClick(func() {
					if props.OnCreateBranch == nil || props.NewBranchInput == nil {
						return
					}
					if name := strings.TrimSpace(props.NewBranchInput.Peek()); name != "" {
						props.OnCreateBranch(name)
					}
				})
		})
}

func renderLocalBranchesSection(p design.Palette, branches []BranchItem, onCheckout func(string)) {
	myui.Column().Style(style.Gap(3)).Children(func() {
		renderBranchSectionTitle(p, locales.ProjectsLocalBranches(), len(branches))
		for _, b := range branches {
			renderLocalBranchRow(p, b, onCheckout)
		}
	})
}

func renderLocalBranchRow(p design.Palette, b BranchItem, onCheckout func(string)) {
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
			if !b.Current && onCheckout != nil {
				onCheckout(b.Name)
			}
		}).
		Children(func() {
			if b.Current {
				design.Icon("check", 12, p.Accent)
			} else {
				design.Icon("branch", 12, p.Faint)
			}
			design.Text(b.Name, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			if b.Upstream != "" {
				myui.Text(b.Upstream).Style(
					design.FontMono(),
					style.FontSize(10.5),
					style.TextColor(p.Faint),
					style.SingleLine(true),
				)
			}
		})
}

func renderWorktreesSection(p design.Palette, props BranchesPaneProps) {
	if len(props.Worktrees) == 0 {
		return
	}
	myui.Column().Style(style.Gap(3)).Children(func() {
		renderBranchSectionTitle(p, locales.ProjectsWorktrees(), len(props.Worktrees))
		for _, item := range props.Worktrees {
			renderWorktreeRow(p, item, props.ActiveWorktree, props.OnSelectWorktree)
		}
	})
}

func renderWorktreeRow(p design.Palette, wItem WorktreeItem, activeWorktree string, onSelect func(WorktreeItem)) {
	bg := p.Elevated
	border := p.Line
	if filepath.Clean(activeWorktree) == filepath.Clean(wItem.Path) {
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
			if onSelect != nil {
				onSelect(wItem)
			}
		}).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(5)).Children(func() {
				design.Icon("branch", 11.5, p.Accent)
				design.Text(wItem.Branch, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				if wItem.Main {
					design.Tag(locales.ProjectsMain(), design.TagToneNeutral, p)
				}
			})
			design.MiddlePathText(wItem.Path,
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				design.FontMono(),
				style.FontSize(10.5),
				style.TextColor(p.Faint),
			)
		})
}

func renderRemoteBranchesSection(p design.Palette, branches []BranchItem) {
	if len(branches) == 0 {
		return
	}
	myui.Column().Style(style.Gap(2)).Children(func() {
		renderBranchSectionTitle(p, locales.ProjectsRemoteBranches(), len(branches))
		for _, b := range branches {
			myui.Row().Style(style.Height(24), style.PaddingX(8), style.Gap(6), style.Align(style.Center)).Children(func() {
				design.Icon("branch", 11, p.Faint)
				design.Text(b.Name, design.RoleCode, p, style.TextColor(p.Muted), style.SingleLine(true))
			})
		}
	})
}

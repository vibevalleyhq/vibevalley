package git

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"

	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// ChangesPaneProps configures the pure Git Changes, Commit/PR strip, and DiffView pane.
type ChangesPaneProps struct {
	Zh                 bool
	CommitMsg          *myui.Signal[string]
	ListWidth          *myui.Signal[float32]
	ListScroll         *myui.ScrollState
	Changes            []ChangeItem
	CommitsCount       int
	DiffMode           widgets.DiffMode
	SelectedDiffPath   string
	SelectedDiffStaged bool
	DiffOldText        string
	DiffNewText        string
	CommitNotice       string
	PRNotice           string
	IsGroupExpanded    func(groupKey string, hasTracked bool) bool

	OnGenerateCommitMsg func()
	OnCommit            func(msg string, stagedCount int)
	OnStageAll          func()
	OnCreatePR          func()
	OnAIReview          func()
	OnRefresh           func()
	OnToggleGroup       func(groupKey string, nextExpanded bool)
	OnSelectFile        func(item ChangeItem)
	OnDiscardFile       func(item ChangeItem)
	OnToggleStageFile   func(item ChangeItem)
	OnSetDiffMode       func(mode widgets.DiffMode)
}

// ChangesPane renders a master-detail Left | Right Git Changes pane (draggable file list
// & commit strip on the left, independent DiffView on the right) with zero git-exec/Shell coupling.
func ChangesPane(p design.Palette, props ChangesPaneProps) {
	stagedCount, activeChange := resolveActiveChange(props)
	listW := props.ListWidth
	if listW == nil {
		listW = myui.NewSignal[float32](240)
	}

	myui.Column().
		Label("projects-companion-diff").
		Style(
			style.Grow(1),
			style.MinWidth(0),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
		).
		Children(func() {
			if len(props.Changes) == 0 {
				renderEmptyChangesView(p, props, stagedCount)
				return
			}
			split := design.TwoPaneProps{
				RootLabel:     "projects-changes-split",
				SidebarWidth:  listW,
				SidebarMinW:   180,
				SidebarMaxW:   440,
				SidebarResetW: 240,
				RenderSidebar: func() { renderChangesSidebar(p, props, stagedCount, activeChange) },
				RenderMain:    func() { renderActiveDiffPane(p, props, activeChange) },
			}
			panel := myui.Column()
			size := panel.Size()
			panel.Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0)).Children(func() {
				myui.DynamicOn(func() bool { width := size.Get().Width; return width > 0 && width < listW.Get()+340 }, func(narrow bool) {
					if !narrow {
						design.TwoPane(p, split)
						return
					}
					myui.Box().Style(style.Width(style.Fill), style.Height(style.Percent(46)), style.MinHeight(0)).Children(split.RenderSidebar)
					split.RenderMain()
				})
			})
		})
}

func resolveActiveChange(props ChangesPaneProps) (int, *ChangeItem) {
	stagedCount := 0
	var active *ChangeItem
	for i := range props.Changes {
		if props.Changes[i].Staged {
			stagedCount++
		}
		if props.Changes[i].Path == props.SelectedDiffPath && props.Changes[i].Staged == props.SelectedDiffStaged {
			active = &props.Changes[i]
		}
	}
	if active == nil && len(props.Changes) > 0 {
		active = &props.Changes[0]
	}
	return stagedCount, active
}

func isCommitBlocked(props ChangesPaneProps, stagedCount int) bool {
	return stagedCount == 0 || props.CommitMsg == nil || strings.TrimSpace(props.CommitMsg.Get()) == ""
}

func renderCommitStrip(p design.Palette, props ChangesPaneProps, stagedCount int) {
	commitBlocked := func() bool { return isCommitBlocked(props, stagedCount) }
	myui.Column().
		Style(
			style.NoShrink(true),
			style.Padding(4, 10),
			style.Gap(4),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				if props.CommitMsg != nil {
					design.TextField(props.CommitMsg, locales.ProjectsCommitMessage(), p).Style(style.Grow(1), style.MinWidth(0))
				}
				genTip := "Generate commit summary from staged diff"
				if props.Zh {
					genTip = "根据已暂存改动生成 Commit 摘要"
				}
				design.IconButton("generate", genTip, false, p).
					Label("projects-git-gen-commit-msg").
					OnClick(func() {
						if props.OnGenerateCommitMsg != nil {
							props.OnGenerateCommitMsg()
						}
					})
			})
			renderCommitActionButtons(p, props, stagedCount, commitBlocked)
			if stagedCount == 0 {
				design.Text(locales.ProjectsStageAtLeastOne(), design.RoleCaption, p, style.TextColor(p.Muted))
			} else {
				myui.DynamicOn(commitBlocked, func(blocked bool) {
					if blocked {
						design.Text(locales.ProjectsEnterACommitMessage(), design.RoleCaption, p, style.TextColor(p.Muted))
					}
				})
			}
			if props.CommitNotice != "" {
				design.Text(props.CommitNotice, design.RoleCaption, p, style.TextColor(p.OkInk))
			}
			if props.PRNotice != "" {
				design.Text(props.PRNotice, design.RoleCode, p, style.TextColor(p.Water))
			}
		})
}

func renderCommitActionButtons(p design.Palette, props ChangesPaneProps, stagedCount int, commitBlocked func() bool) {
	myui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
		design.ActionButton(locales.ProjectsStageAll(), design.ButtonPrimary, p).
			Label("projects-git-stage-all").
			Style(style.Height(26)).Disabled(len(props.Changes) == stagedCount).
			OnClick(func() {
				if props.OnStageAll != nil {
					props.OnStageAll()
				}
			})

		design.ActionButtonWithIcon("check", fmt.Sprintf("%s (%d)", locales.ProjectsCommit(), stagedCount), design.ButtonPrimary, p).
			Label("projects-git-commit").
			Disabled(commitBlocked).
			Style(style.Height(26), style.Dynamic(func() style.Attr {
				if commitBlocked() {
					return style.Opacity(0.45)
				}
				return style.Opacity(1)
			})).
			OnClick(func() {
				if props.OnCommit == nil || stagedCount == 0 || props.CommitMsg == nil {
					return
				}
				if msg := strings.TrimSpace(props.CommitMsg.Peek()); msg != "" {
					props.OnCommit(msg, stagedCount)
				}
			})

		design.ActionButtonWithIcon("branch", locales.ProjectsCreatePr(), design.ButtonSecondary, p).
			Label("projects-git-pr").
			Style(style.Height(26)).
			OnClick(func() {
				if props.OnCreatePR != nil {
					props.OnCreatePR()
				}
			})

		if len(props.Changes) > 0 {
			revLbl := "AI Review Diff"
			if props.Zh {
				revLbl = "AI 审查变更"
			}
			design.ActionButtonWithIcon("understand", revLbl, design.ButtonSecondary, p).
				Label("projects-git-ai-review").
				Style(style.Height(26)).
				OnClick(func() {
					if props.OnAIReview != nil {
						props.OnAIReview()
					}
				})
		}

		design.IconButton("refresh", locales.ProjectsRefreshGit(), false, p).
			Label("projects-git-refresh").
			OnClick(func() {
				if props.OnRefresh != nil {
					props.OnRefresh()
				}
			})
	})
}

func renderEmptyChangesView(p design.Palette, props ChangesPaneProps, stagedCount int) {
	renderCommitStrip(p, props, stagedCount)
	design.ScrollContainer(p, func() {
		myui.Column().Style(style.Padding(12), style.Width(style.Percent(100))).Children(func() {
			if props.CommitsCount == 0 {
				emptyTitle := "Empty Git repository · No commits or changes yet"
				if props.Zh {
					emptyTitle = "空 Git 仓库 · 尚无提交与未保存改动"
				}
				myui.Column().Label("projects-empty-git-repo").Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Padding(20), style.Gap(6)).Children(func() {
					design.Icon("branch", 18, p.Faint)
					design.Text(emptyTitle, design.RoleMuted, p)
				})
				return
			}
			design.Text(locales.ProjectsWorkingTreeCleanNo(), design.RoleMuted, p, style.TextColor(p.Faint), style.Padding(12))
		})
	}).Style(style.Grow(1), style.MinHeight(0))
}

func renderChangesSidebar(p design.Palette, props ChangesPaneProps, stagedCount int, activeChange *ChangeItem) {
	stagedList, unstagedList, untrackedList := PartitionChanges(props.Changes)
	hasTracked := len(stagedList) > 0 || len(unstagedList) > 0
	myui.Column().
		Label("projects-changes-list-pane").
		Style(
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.MinHeight(0),
			style.Background(p.Side),
		).
		Children(func() {
			renderCommitStrip(p, props, stagedCount)
			listScroll := design.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(6, 8, 12, 8), style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					untrackedTitle := "Untracked"
					if props.Zh {
						untrackedTitle = "未跟踪"
					}
					renderChangeGroupSection(p, props, "staged", locales.ProjectsStaged(), stagedList, hasTracked, activeChange)
					renderChangeGroupSection(p, props, "unstaged", locales.ProjectsUnstaged(), unstagedList, hasTracked, activeChange)
					renderChangeGroupSection(p, props, "untracked", untrackedTitle, untrackedList, hasTracked, activeChange)
				})
			})
			if props.ListScroll != nil {
				listScroll.TrackScroll(props.ListScroll)
			}
			listScroll.Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderChangeGroupSection(p design.Palette, props ChangesPaneProps, groupKey, sectionTitle string, list []ChangeItem, hasTracked bool, activeChange *ChangeItem) {
	if len(list) == 0 {
		return
	}
	expanded := true
	if props.IsGroupExpanded != nil {
		expanded = props.IsGroupExpanded(groupKey, hasTracked)
	}
	chev := "chevronRight"
	if expanded {
		chev = "chevronDown"
	}
	myui.Column().Style(style.Gap(1), style.Width(style.Percent(100))).Children(func() {
		myui.ButtonBase().
			Label("changes-group-"+groupKey).
			Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(24), style.Align(style.Center), style.Gap(5), style.Padding(0, 6, 0, 4), style.Radius(5), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
			OnClick(func() {
				if props.OnToggleGroup != nil {
					props.OnToggleGroup(groupKey, !expanded)
				}
			}).
			Children(func() {
				design.Icon(chev, 10, p.Faint)
				design.Text(sectionTitle, design.RoleCaption, p, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted), style.SingleLine(true))
				design.Text(fmt.Sprintf("%d", len(list)), design.RoleCode, p, style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
			})
		if !expanded {
			return
		}
		for _, ch := range list {
			renderChangeFileRow(p, props, ch, activeChange)
		}
	})
}

func renderChangeFileRow(p design.Palette, props ChangesPaneProps, cur ChangeItem, activeChange *ChangeItem) {
	isSel := activeChange != nil && activeChange.Path == cur.Path && activeChange.Staged == cur.Staged
	rowBg := style.Transparent
	if isSel {
		rowBg = p.Selected
	}
	statusCol := p.WarnInk
	if cur.Status == "A" || cur.Status == "?" {
		statusCol = p.Leaf
	} else if cur.Status == "D" {
		statusCol = p.Berry
	}
	baseName := filepath.Base(cur.Path)
	dirName := filepath.Dir(cur.Path)
	if dirName == "." {
		dirName = ""
	}
	myui.Row().
		Group().
		Style(
			style.Width(style.Percent(100)),
			style.Height(28),
			style.Padding(0, 6, 0, 8),
			style.Gap(4),
			style.Align(style.Center),
			style.Radius(6),
			style.Background(rowBg),
			style.Hover(style.Background(p.Hover)),
		).
		Children(func() {
			myui.ButtonBase().
				Label("diff-file-"+baseName).
				Tooltip(cur.Path).
				Drag(design.PathDrag{Path: cur.Path}).
				Style(
					style.Direction(style.Horizontal),
					style.Grow(1),
					style.MinWidth(0),
					style.Height(28),
					style.Gap(6),
					style.Align(style.Center),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					if props.OnSelectFile != nil {
						props.OnSelectFile(cur)
					}
				}).
				Children(func() {
					design.FileIcon(cur.Path, false, false, 13, p)
					nameCol := p.Ink
					if cur.Status == "D" {
						nameCol = p.Muted
					}
					design.Ellipsis(baseName, design.RoleMuted, p, style.TextColor(nameCol), style.NoShrink(false))
					if dirName != "" {
						design.Ellipsis(dirName, design.RoleCaption, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Faint))
					} else {
						myui.Box().Style(style.Grow(1))
					}
					if cur.Added > 0 {
						design.Text(fmt.Sprintf("+%d", cur.Added), design.RoleCode, p, style.FontSize(10.5), style.TextColor(p.OkInk), style.NoShrink(true), style.SingleLine(true))
					}
					if cur.Removed > 0 {
						design.Text(fmt.Sprintf("−%d", cur.Removed), design.RoleCode, p, style.FontSize(10.5), style.TextColor(p.Berry), style.NoShrink(true), style.SingleLine(true))
					}
					design.Text(cur.Status, design.RoleCode, p, style.FontSize(10.5), style.FontWeight(design.FontWeightMedium), style.TextColor(statusCol), style.Width(12), style.NoShrink(true), style.SingleLine(true))
				})

			myui.Row().
				Style(
					style.Align(style.Center),
					style.Gap(1),
					style.NoShrink(true),
					style.Opacity(0),
					style.GroupHover(style.Opacity(1)),
					style.FocusWithin(style.Opacity(1)),
				).
				Children(func() {
					if !cur.Staged {
						discardTip := "Discard unstaged changes (undoable)"
						if props.Zh {
							discardTip = "丢弃未暂存改动（可撤销）"
						}
						design.CompactIconButton("undo", discardTip, design.CompactToneDefault, p).
							Label("discard-change-" + baseName).Style(style.MarginRight(12)).
							OnClick(func() {
								if props.OnDiscardFile != nil {
									props.OnDiscardFile(cur)
								}
							})
					}
					stageLbl := locales.ProjectsStage()
					stageIcon := "add"
					if cur.Staged {
						stageLbl = locales.ProjectsUnstage()
						stageIcon = "minus"
					}
					design.CompactIconButton(stageIcon, stageLbl, design.CompactToneDefault, p).
						Label("toggle-stage-" + baseName).
						OnClick(func() {
							if props.OnToggleStageFile != nil {
								props.OnToggleStageFile(cur)
							}
						})
				})
		})
}

func renderActiveDiffPane(p design.Palette, props ChangesPaneProps, activeChange *ChangeItem) {
	myui.Column().
		Label("projects-changes-diff-pane").
		Style(
			style.Grow(1),
			style.MinWidth(0),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
		).
		Children(func() {
			if activeChange == nil {
				return
			}
			lines := widgets.ComputeLineDiff(props.DiffOldText, props.DiffNewText)
			added, removed := activeChange.Added, activeChange.Removed
			if added == 0 && removed == 0 {
				for _, l := range lines {
					switch l.Kind {
					case widgets.DiffAdded:
						added++
					case widgets.DiffRemoved:
						removed++
					}
				}
			}
			renderActiveDiffHeader(p, props, activeChange, added, removed)
			if props.DiffOldText == "" && props.DiffNewText == "" {
				design.ActionButtonWithIcon("refresh", locales.ProjectsRefreshGit(), design.ButtonSecondary, p).Label("projects-diff-retry").OnClick(func() {
					if props.OnSelectFile != nil {
						props.OnSelectFile(*activeChange)
					}
				})
				return
			}
			widgets.DiffView(p, widgets.DiffViewOptions{
				Title:        activeChange.Path,
				StateKey:     fmt.Sprintf("changes-diff:%s:%t", activeChange.Path, activeChange.Staged),
				Mode:         props.DiffMode,
				Wrap:         props.DiffMode == widgets.DiffSplit,
				Lines:        lines,
				ContextLines: 3,
				Flush:        true,
			}).Label("projects-diff-view")
		})
}

func renderActiveDiffHeader(p design.Palette, props ChangesPaneProps, activeChange *ChangeItem, added, removed int) {
	myui.Row().
		Label("projects-changes-diff-header").
		Style(
			style.MinHeight(32), style.Wrap(true),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.Padding(0, 6, 0, 6),
			style.Gap(5),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.FileIcon(activeChange.Path, false, false, 12, p)
			design.Text(activeChange.Path, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Overflow(style.Clip))
			if added > 0 {
				myui.Textf("+%d", added).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.OkInk), style.NoWrap(true))
			}
			if removed > 0 {
				myui.Textf("−%d", removed).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Berry), style.NoWrap(true))
			}
			modeID := "unified"
			if props.DiffMode == widgets.DiffSplit {
				modeID = "split"
			}
			design.SegmentedControl([]design.SegmentedOption{
				{ID: "unified", Label: locales.ProjectsUnified(), TestLabel: "Unified Diff"},
				{ID: "split", Label: locales.ProjectsSplit(), TestLabel: "Split Diff"},
			}, modeID, func(next string) {
				if props.OnSetDiffMode == nil {
					return
				}
				if next == "split" {
					props.OnSetDiffMode(widgets.DiffSplit)
				} else {
					props.OnSetDiffMode(widgets.DiffUnified)
				}
			}, p)
		})
}

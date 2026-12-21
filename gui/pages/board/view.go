package board

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

type boardRenderSnap struct {
	board      *protocol.BoardSlice
	mode       string
	hideClosed bool
	selectedID protocol.IssueId
	drag       BoardDragState
	filtered   []protocol.Issue
	issueByID  map[protocol.IssueId]protocol.Issue
}

func (pg *Page) snapshotBoardRender(s *state.App, ex *boardExtraState) boardRenderSnap {
	board := boardSliceGet(s)
	s.TrackRev()
	_ = ex.chromeRev.Get()
	mode := pg.Mode
	scope := pg.Scope
	repoFilter := pg.RepoFilter
	hideClosed := pg.HideClosed
	selectedID := pg.SelectedIssueID
	drag := pg.Drag
	if mode == "" {
		mode = "kanban"
	}
	if scope == "" {
		scope = "all"
	}
	query := strings.TrimSpace(strings.ToLower(pg.Filter.Get()))
	filtered := filterBoardIssuesScoped(board.Issues, query, scope, repoFilter)
	issueByID := make(map[protocol.IssueId]protocol.Issue, len(board.Issues))
	for _, iss := range board.Issues {
		issueByID[iss.Id] = iss
	}
	return boardRenderSnap{
		board:      board,
		mode:       mode,
		hideClosed: hideClosed,
		selectedID: selectedID,
		drag:       drag,
		filtered:   filtered,
		issueByID:  issueByID,
	}
}

// Render mounts the Board & Issues page with persistent scroll containers, toolbar, modes, and modals.
func (pg *Page) Render(s *state.App) {
	p := s.Env.Palette
	ex := pg.ensureExtra()
	pg.scheduleBoardTriageLoad(s)
	pg.mountStampWatchers(s)

	myui.Watch(ex.helpOpenSig.Get, func(open, _ bool) {
		ex.kb.HelpOpen = open
	})

	fullPageMemo := myui.NewMemo(func() protocol.IssueId {
		_ = boardSliceGet(s)
		s.TrackRev()
		_ = ex.chromeRev.Get()
		_ = ex.modalRev.Get()
		return pg.FullPageIssue()
	})
	createBarMemo := myui.NewMemo(func() bool {
		return ex.createOpenSig.Get()
	})
	modalOpenMemo := myui.NewMemo(func() bool {
		board := boardSliceGet(s)
		s.TrackRev()
		_ = ex.modalRev.Get()
		if pg.SelectedIssueID == "" || pg.Drag.Phase != DragIdle {
			return false
		}
		return FindIssueByID(pg.effectiveBoardIssues(board), pg.SelectedIssueID) != nil
	})
	overlayMemo := myui.NewMemo(func() string {
		_ = boardSliceGet(s)
		s.TrackRev()
		_ = ex.chromeRev.Get()
		helpOpen := ex.helpOpenSig.Get()
		overlay := EffectiveIssueOverlay(ex.kb.Overlay, s.SubRoute, pg.RepoFilter, pg.SelectedIssueID)
		peekID := ""
		if overlay.Kind == OverlayPeeking && pg.SelectedIssueID == "" {
			peekID = string(overlay.IssueID)
		}
		return fmt.Sprintf("%s|%v", peekID, helpOpen)
	})

	myui.DynamicOn(func() bool {
		return fullPageMemo.Get() != ""
	}, func(isFullPage bool) {
		if isFullPage {
			pg.renderFullPageIssueView(s, p, ex)
			return
		}
		pg.renderBoardMainContent(s, p, ex, createBarMemo, modalOpenMemo, overlayMemo)
	})
}

func (pg *Page) mountStampWatchers(s *state.App) {
	if s == nil || s.Store == nil || s.Store.Stamps == nil {
		return
	}
	ex := pg.ensureExtra()
	reposStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Repos })
	myui.Watch(reposStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev {
			ps := ensureBoardParity(ex)
			ps.reposLoaded = false
			pg.LoadBoardRepos(s)
		}
	})
	issuesStamp := s.Store.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Issues })
	myui.Watch(issuesStamp.Get, func(cur, prev int64) {
		if cur > 0 && cur != prev && ex.triageLoaded {
			ex.triageLoaded = false
			pg.scheduleBoardTriageLoad(s)
		}
	})
}

var boardToolbarGroup = style.Of(style.MaxWidth(style.Fill), style.Wrap(true), style.Align(style.Center))

// Wrap whole control groups before individual buttons so resizing keeps
// the search input and popover anchors mounted and the view switcher intact.
func boardToolbar(p design.Palette, search, actions func()) {
	design.Toolbar(p, func() {
		myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Wrap(true), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Row().Style(boardToolbarGroup, style.Gap(8)).Children(search)
			myui.Row().Style(boardToolbarGroup, style.Gap(6)).Children(actions)
		})
	}, nil).Style(style.Height(style.Auto), style.MinHeight(44), style.PaddingY(6))
}

func (pg *Page) renderBoardMainContent(
	s *state.App,
	p design.Palette,
	ex *boardExtraState,
	createBarMemo *myui.Memo[bool],
	modalOpenMemo *myui.Memo[bool],
	overlayMemo *myui.Memo[string],
) {
	myui.Column().
		Label("board-view").
		Focusable().
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		OnKey(func(ev myui.KeyEvent) bool {
			if ev.Key == myui.KeyPeriod && ev.Mods&(myui.Cmd|myui.Ctrl) != 0 {
				if pg.activeDetailIssueID() != "" {
					pg.ToggleChatDrawer(s)
					return true
				}
			}
			if c := myui.Current(); c != nil && c.FocusTakesText() {
				return false
			}
			key := mapBoardKeyEvent(ev)
			if key == "" {
				return false
			}
			if key == "e" || key == "E" {
				if ex.kb.Overlay.Kind == OverlayPeeking && ex.kb.Overlay.IssueID != "" {
					pg.ExpandIssueToFullPage(s, ex.kb.Overlay.IssueID)
					return true
				}
				if selID := pg.SelectedIssue(); selID != "" {
					pg.ExpandIssueToFullPage(s, selID)
					return true
				}
			}
			res := pg.HandleBoardKeyInput(s, key)
			return res.Handled
		}).
		Children(func() {
			hasTriageMemo := myui.NewMemo(func() bool {
				board := boardSliceGet(s)
				s.TrackRev()
				_ = ex.chromeRev.Get()
				if len(ex.triageItems) > 0 {
					return true
				}
				return computePulseCounts(pg.effectiveBoardIssues(board), time.Now().UnixMilli()).Triage > 0
			})

			mode := myui.NewMemo(func() boardMode { return pg.currentBoardMode(s, ex) })
			boardToolbar(p, func() {
				myui.Box().Label("board-search").Style(style.Width(216), style.MinWidth(140)).Children(func() {
					design.SearchField(pg.Filter, locales.BoardFilterIssues(), p)
				})

				// Filter button + anchored Popover (Scope + Pulse + Repository unified).
				filterActiveCount := func() int {
					_ = boardSliceGet(s)
					s.TrackRev()
					_ = ex.chromeRev.Get()
					pulse := ensureBoardExt(ex).pulseFilter
					n := 0
					if pg.Scope != "" && pg.Scope != "all" {
						n++
					}
					if pulse != "" && pulse != bizboard.PulseAll {
						n++
					}
					if pg.RepoFilter != "" {
						n++
					}
					return n
				}
				filterTrigger := myui.ButtonBase().
					Key("board-filter").Label(locales.BoardFilter()).
					Style(
						style.Direction(style.Horizontal),
						style.Height(28),
						style.PaddingX(10),
						style.Gap(6),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(design.DefaultRadii.MD),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
						style.Dynamic(func() style.Attr {
							if ex.filterOpenSig.Get() || filterActiveCount() > 0 {
								return style.Background(p.Selected)
							}
							return style.Background(p.Page)
						}),
					).
					OnClick(func() {
						ex.filterOpenSig.Set(!ex.filterOpenSig.Peek())
					}).
					Children(func() {
						myui.Dynamic(func() {
							activeCount := filterActiveCount()
							iconCol := p.Muted
							if ex.filterOpenSig.Get() || activeCount > 0 {
								iconCol = p.Accent
							}
							design.Icon("filter", 14, iconCol)
							myui.Text(locales.BoardFilter()).Style(
								design.FontSans(),
								style.FontSize(13),
								style.FontWeight(design.FontWeightRegular),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
							if activeCount > 0 {
								design.CountPill(strconv.Itoa(activeCount), false, p)
							}
						})
					})
				design.Popover(filterTrigger, ex.filterOpenSig, design.PopoverOptions{Width: 360}, func() {
					myui.Dynamic(func() {
						board := boardSliceGet(s)
						s.TrackRev()
						_ = ex.chromeRev.Get()
						scope := pg.Scope
						if scope == "" {
							scope = "all"
						}
						repoFilter := pg.RepoFilter
						activePulse := ensureBoardExt(ex).pulseFilter
						allIssues := pg.effectiveBoardIssues(board)
						scoped := filterBoardIssuesScoped(allIssues, strings.ToLower(strings.TrimSpace(pg.Filter.Get())), scope, repoFilter)
						counts := computePulseCounts(scoped, time.Now().UnixMilli())
						hasActive := scope != "all" || repoFilter != "" || (activePulse != "" && activePulse != bizboard.PulseAll)
						bizboard.FilterPanel(p, bizboard.FilterPanelProps{
							Scope:       scope,
							Pulse:       activePulse,
							PulseCounts: counts,
							RepoFilter:  repoFilter,
							Repos:       collectBoardRepos(board.Issues),
							HasActive:   hasActive,
							OnChangeScope: func(next string) {
								pg.Scope = next
								ex.bumpChrome(s)
							},
							OnSelectPulse: func(next bizboard.PulseFilter) {
								pg.SetPulseFilter(s, next)
							},
							OnToggleRepo: func(repoName string) {
								if pg.RepoFilter == repoName {
									pg.RepoFilter = ""
								} else {
									pg.RepoFilter = repoName
								}
								ex.bumpChrome(s)
							},
							OnClear: func() {
								pg.ClearBoardFilters(s)
							},
						})
					})
				}, p)

				// Triage Suggestions Popover button (replaces stacked Pulse/Triage rows).
				myui.Show(hasTriageMemo, func() {
					triageTrigger := myui.ButtonBase().
						Label(locales.BoardTriageSuggestions()).Key("board-triage-trigger").
						Style(
							style.Direction(style.Horizontal),
							style.Height(28),
							style.PaddingX(10),
							style.Gap(6),
							style.NoShrink(true),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(design.DefaultRadii.MD),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
							style.Dynamic(func() style.Attr {
								if ex.triageOpenSig.Get() {
									return style.Background(p.Selected)
								}
								return style.Background(p.Page)
							}),
						).
						OnClick(func() {
							ex.triageOpenSig.Set(!ex.triageOpenSig.Peek())
						}).
						Children(func() {
							myui.Dynamic(func() {
								_ = boardSliceGet(s)
								s.TrackRev()
								_ = ex.chromeRev.Get()
								itemCount := len(ex.triageItems)
								iconCol := p.Muted
								if itemCount > 0 || ex.triageOpenSig.Get() {
									iconCol = p.Accent
								}
								design.Icon("spark", 14, iconCol)
								myui.Text(locales.BoardTriageSuggestions()).Style(
									design.FontSans(),
									style.FontSize(12),
									style.FontWeight(design.FontWeightRegular),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								if itemCount > 0 {
									design.CountPill(strconv.Itoa(itemCount), true, p)
								}
							})
						})
					design.Popover(triageTrigger, ex.triageOpenSig, design.PopoverOptions{Width: 420}, func() {
						myui.Dynamic(func() {
							board := boardSliceGet(s)
							s.TrackRev()
							_ = ex.chromeRev.Get()
							counts := computePulseCounts(pg.effectiveBoardIssues(board), time.Now().UnixMilli())
							triageItems := make([]bizboard.TriageItem, len(ex.triageItems))
							for i, it := range ex.triageItems {
								triageItems[i] = bizboard.TriageItem{
									ID:          it.Id,
									IssueNumber: it.IssueNumber,
									IssueTitle:  it.IssueTitle,
									Summary:     it.Summary,
								}
							}
							bizboard.TriagePanel(p, bizboard.TriagePanelProps{
								Items:             triageItems,
								ShowSuggestTriage: counts.Triage > 0,
								OnConfirm:         func(id string) { pg.ConfirmBoardTriage(s, id) },
								OnDismiss:         func(id string) { pg.DismissBoardTriage(s, id) },
								OnSuggestTriage:   func() { _ = pg.SuggestBoardTriage(s, "") },
							})
						})
					}, p)
				})
			}, func() {
				myui.Dynamic(func() {
					_ = boardSliceGet(s)
					s.TrackRev()
					_ = ex.chromeRev.Get()
					curMode := pg.Mode
					if curMode == "" {
						curMode = "kanban"
					}
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "kanban", Label: locales.CommonBoard()},
						{ID: "list", Label: locales.CommonList()},
						{ID: "schedule", Label: locales.BoardSchedule()},
						{ID: "calendar", Label: locales.CommonCalendar()},
					}, curMode, func(next string) {
						pg.SwitchBoardMode(s, next)
					}, p)
				})

				// Display button + anchored Popover stays mounted permanently so clicks inside do not close it.
				currentBoardLook := func() bizboard.BoardLook {
					_ = boardSliceGet(s)
					s.TrackRev()
					_ = ex.chromeRev.Get()
					curMode := pg.Mode
					if curMode == "" {
						curMode = "kanban"
					}
					curLook := ensureBoardParity(ex).look
					curLook.View = curMode
					if curMode == "kanban" {
						curLook.View = "board"
					} else if curMode == "schedule" {
						curLook.View = "timeline"
					}
					return curLook
				}
				dispTrigger := myui.ButtonBase().
					Key("board-display").Label(locales.BoardDisplay()).
					Style(
						style.Direction(style.Horizontal),
						style.Height(28),
						style.PaddingX(10),
						style.Gap(6),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(design.DefaultRadii.MD),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Hover(style.Background(p.Hover)),
						style.Cursor(style.CursorPointer),
						style.Dynamic(func() style.Attr {
							if ex.lookOpenSig.Get() || bizboard.IsLookCustomized(currentBoardLook()) {
								return style.Background(p.Selected)
							}
							return style.Background(p.Page)
						}),
					).
					OnClick(func() { ex.lookOpenSig.Set(!ex.lookOpenSig.Peek()) }).
					Children(func() {
						design.Icon("settings", 14, p.Muted)
						myui.Text(locales.BoardDisplay()).Style(
							design.FontSans(),
							style.FontSize(12),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						myui.Dynamic(func() {
							if bizboard.IsLookCustomized(currentBoardLook()) {
								design.StatusDot(6, p.Leaf).Label("look-active-dot")
							}
						})
					})
				dispPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
				design.Popover(dispTrigger, ex.lookOpenSig, design.PopoverOptions{Placement: &dispPlace}, func() {
					myui.Dynamic(func() {
						bizboard.BoardLookPanel(p, bizboard.BoardLookMenuProps{
							Look: currentBoardLook(),
							OnChange: func(next bizboard.BoardLook) {
								pg.SetBoardLook(s, next)
							},
						})
					})
				}, p)

				design.IconButton("refresh", locales.BoardRefreshBoard(), false, p).OnClick(func() {
					pg.LoadBoardTriage(s)
					ex.bumpChrome(s)
				})
				myui.Dynamic(func() {
					s.TrackRev()
					_ = ex.chromeRev.Get()
					design.IconButton("sidebarRight", locales.BoardToggleSplitPane(), s.SplitPaneOpen, p).OnClick(func() {
						s.SplitPaneOpen = !s.SplitPaneOpen
						ex.bumpChrome(s)
					})
				})

				myui.Show(func() bool { return !createBarMemo.Get() && mode.Get().name != "start" }, func() {
					design.ActionButtonWithIcon("add", locales.BoardNewIssue(), design.ButtonPrimary, p).OnClick(func() {
						pg.triggerNewIssue(s)
					})
				})
			})

			filters := myui.NewMemo(func() boardFilterSummary {
				board := boardSliceGet(s)
				s.TrackRev()
				_ = ex.chromeRev.Get()
				_ = pg.Filter.Get()
				tags := pg.activeBoardFilterTags(s)
				if len(tags) == 0 {
					return boardFilterSummary{}
				}
				filtered, all := pg.effectiveBoardSnap(s, board)
				filtered = applyDisplayFilters(filtered, pg.DisplayConfig(), pg.PulseFilter(), time.Now().UnixMilli())
				look := pg.BoardLook()
				if look.Hierarchy == "top_level" || look.Hierarchy == "parents_only" {
					look.Ordering = "" // Only the count matters here.
					filtered = applyBoardLookFiltersAndOrder(filtered, look)
				}
				return boardFilterSummary{label: strings.Join(tags, " · "), matches: len(filtered), total: len(all)}
			})
			myui.DynamicOn(filters.Get, func(summary boardFilterSummary) {
				if summary.label == "" || summary.empty() {
					return
				}
				myui.Row().Label("board-applied-filters").Style(style.Width(style.Fill), style.Align(style.Center), style.PaddingX(boardPadX), style.Gap(8), style.NoShrink(true)).Children(func() {
					design.Ellipsis(summary.label, design.RoleBody, p, style.MinWidth(0), style.TextColor(p.Accent))
					design.Text(uxText(s, fmt.Sprintf("匹配 %d 张", summary.matches), fmt.Sprintf("Matches: %d", summary.matches)), design.RoleMuted, p, style.NoShrink(true))
					design.ActionButtonWithIcon("close", locales.BoardFilterReset(), design.ButtonGhost, p).Label("board-clear-applied").OnClick(func() { pg.ClearBoardFilters(s) })
				})
			})
			myui.Show(createBarMemo, func() {
				pg.renderBoardCreateBar(s, p, pg.RepoFilter)
			})

			pg.renderBoardPriorityMenuBanner(s, p, ex)
			myui.DynamicOn(func() bool { return filters.Get().empty() }, func(empty bool) {
				if empty {
					myui.Dynamic(func() { pg.renderBoardFilteredEmptyState(s, p, filters.Get().total, pg.activeBoardFilterTags(s)) })
					return
				}
				pg.renderBoardModesPersistent(s, p, ex, mode)
			})

			// Centered Issue Detail Modal overlay (keyed on modalOpenMemo so Prev/Next keeps frame mounted & resets scroll).
			myui.Show(modalOpenMemo, func() {
				pg.renderIssueDetailModal(s, p)
			})
			pg.renderBoardGuardModals(s, p, ex)

			// Quick-Peek modal (Space/Enter) & Keyboard Shortcuts help (?)
			myui.Dynamic(func() {
				_ = overlayMemo.Get()
				overlay := EffectiveIssueOverlay(ex.kb.Overlay, s.SubRoute, pg.RepoFilter, pg.SelectedIssueID)
				if overlay.Kind == OverlayPeeking && pg.SelectedIssueID == "" {
					if board := boardSlicePeek(s); board != nil {
						if peekIss := FindIssueByID(board.Issues, overlay.IssueID); peekIss != nil {
							pg.renderIssuePeekModal(s, p, peekIss)
						}
					}
				}
			})
			pg.renderBoardShortcutsModal(s, p)
		})
}

func (pg *Page) renderBoardDragBanner(s *state.App, p design.Palette, drag BoardDragState) {
	phaseText := locales.BoardDragging()
	if drag.Phase == DragDropTarget {
		phaseText = fmt.Sprintf("%s: %s", locales.BoardDropTarget(), issueStatusLabel(s, drag.HoverStatus))
	}
	bizboard.DragBanner(p, bizboard.DragBannerProps{
		PhaseText:       phaseText,
		IssueID:         string(drag.IssueID),
		FromStatusLabel: issueStatusLabel(s, drag.FromStatus),
		OnCancelDrag:    func() { pg.CancelIssueDrag(s) },
	})
}

// #041: Floating priority quick-picker overlay toggled by 'P' key (does not shift layout).
func (pg *Page) renderBoardPriorityMenuBanner(s *state.App, p design.Palette, ex *boardExtraState) {
	myui.Dynamic(func() {
		_ = boardSliceGet(s)
		s.TrackRev()
		_ = ex.chromeRev.Get()
		open, focusedID := ex.kb.PriorityMenuOpen, ex.kb.FocusedID
		if !open || focusedID == "" {
			return
		}
		myui.Row().
			Label("board-priority-menu").
			Style(
				style.Position(style.Absolute),
				style.Top(52),
				style.Left(16),
				style.ZIndex(500),
				style.PaddingX(14),
				style.PaddingY(8),
				style.Gap(8),
				style.Align(style.Center),
				style.Radius(design.DefaultRadii.LG),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.LineStrong),
				style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
			).
			Children(func() {
				myui.Text(uxText(s, "快速修改优先级 (1-4):", "Quick Priority (1-4):")).Style(
					design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted))
				for _, opt := range []struct {
					key  string
					prio protocol.Priority
					lbl  string
				}{
					{"1", protocol.PriorityUrgent, uxText(s, "1. 紧急", "1. Urgent")},
					{"2", protocol.PriorityHigh, uxText(s, "2. 高", "2. High")},
					{"3", protocol.PriorityMedium, uxText(s, "3. 中", "3. Medium")},
					{"4", protocol.PriorityLow, uxText(s, "4. 低", "4. Low")},
				} {
					pr := opt.prio
					design.ActionButton(opt.lbl, design.ButtonSecondary, p).
						Label("board-prio-opt-" + opt.key).
						OnClick(func() {
							ex.kb.PriorityMenuOpen = false
							pg.SetIssuePriorityOptimistic(s, focusedID, pr)
						})
				}
			})
	})
}

type boardFilterSummary struct {
	label          string
	matches, total int
}

func (f boardFilterSummary) empty() bool { return f.total > 0 && f.matches == 0 }

func (pg *Page) renderBoardFilteredEmptyState(s *state.App, p design.Palette, totalIssues int, tags []string) {
	myui.Column().
		Label("board-filtered-empty").
		Style(style.Grow(1), style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.Center), style.Padding(32)).
		Children(func() {
			myui.Column().
				Style(style.MaxWidth(440), style.Padding(24), style.Gap(12), style.Align(style.Center),
					style.Radius(design.DefaultRadii.XL), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line)).
				Children(func() {
					design.Icon("search", 24, p.Muted)
					myui.Text(uxText(s, "当前筛选条件下无匹配工单", "No issues match the current filters")).Style(
						design.FontSans(), style.FontSize(14), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
					myui.Text(uxText(s,
						fmt.Sprintf("共有 %d 条工单被当前筛选条件隐藏，数据并未丢失。", totalIssues),
						fmt.Sprintf("%d issues are hidden by active filters.", totalIssues),
					)).Style(design.FontSans(), style.FontSize(12), style.TextColor(p.Muted))
					if len(tags) > 0 {
						myui.Row().Label("board-active-filter-tags").Style(style.Gap(6), style.Wrap(true), style.Justify(style.Center)).Children(func() {
							for _, tg := range tags {
								design.TagWithIcon("filter", tg, design.TagToneNeutral, p)
							}
						})
					}
					design.ActionButtonWithIcon("close", uxText(s, "清空筛选", "Clear Filters"), design.ButtonPrimary, p).
						Label("board-clear-filters").
						OnClick(func() { pg.ClearBoardFilters(s) })
				})
		})
}

type boardMode struct {
	name, groupBy string
	hideClosed    bool
}

func (pg *Page) currentBoardMode(s *state.App, ex *boardExtraState) boardMode {
	_ = boardSliceGet(s)
	s.TrackRev()
	_ = ex.chromeRev.Get()
	view := boardMode{name: pg.Mode, hideClosed: pg.HideClosed}
	if view.name == "" {
		view.name = "kanban"
	}
	if view.name == "kanban" && pg.showBoardStart(s, ex) {
		return boardMode{name: "start"}
	}
	view.groupBy = pg.DisplayConfig().GroupBy
	if view.groupBy == "" {
		view.groupBy = "status"
	}
	return view
}

func (pg *Page) renderBoardModesPersistent(s *state.App, p design.Palette, ex *boardExtraState, mode *myui.Memo[boardMode]) {
	myui.Dynamic(func() {
		snap := pg.snapshotBoardRender(s, ex)
		if snap.drag.Phase != DragIdle {
			pg.renderBoardDragBanner(s, p, snap.drag)
		}
	})

	myui.Row().
		Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).
		Children(func() {
			myui.DynamicOn(mode.Get, func(view boardMode) {
				switch view.name {
				case "start":
					pg.renderBoardStart(s, p)
				case "list":
					myui.Column().Label("board-list").Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).Children(func() {
						pg.renderBoardListPersistent(s, p, ex)
					})
				case "schedule":
					myui.Column().Label("board-schedule").Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.MinWidth(0)).Children(func() {
						myui.Dynamic(func() {
							snap := pg.snapshotBoardRender(s, ex)
							pg.renderBoardTimelineGantt(s, p, snap.board, snap.selectedID)
						})
					})
				case "calendar":
					myui.Column().Label("board-calendar").Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).Children(func() {
						s.PersistentScroll(p, "board:calendar", func() {
							snap := pg.snapshotBoardRender(s, ex)
							pg.renderBoardCalendar(s, p, snap.board, snap.filtered, snap.selectedID)
						})
					})
				default:
					if view.groupBy != "status" {
						pg.renderBoardKanbanGrouped(s, p, ex, view.groupBy)
					} else {
						pg.renderBoardKanbanPersistent(s, p, ex, view.hideClosed)
					}
				}
			})
		})
}

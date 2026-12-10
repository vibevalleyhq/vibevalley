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
	"vibevalley.dev/vibevalley/gui/shell/desktop"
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

func (pg *Page) snapshotBoardRender(s *shell.Shell, ex *boardExtraState) boardRenderSnap {
	shell.TrackSeqSig(s.BoardSeq)
	s.TrackRev()
	_ = ex.chromeRev.Get()
	board := s.Bridge.Board()
	if board == nil {
		board = &protocol.BoardSlice{}
	}
	pg.mu.RLock()
	mode := pg.Mode
	scope := pg.Scope
	repoFilter := pg.RepoFilter
	hideClosed := pg.HideClosed
	selectedID := pg.SelectedIssueID
	drag := pg.Drag
	pg.mu.RUnlock()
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
func (pg *Page) Render(s *shell.Shell) {
	p := s.Env.Palette
	ex := pg.ensureExtra()
	pg.scheduleBoardTriageLoad(s)

	fullPageMemo := myui.NewMemo(func() protocol.IssueId {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		_ = ex.chromeRev.Get()
		_ = ex.modalRev.Get()
		return pg.FullPageIssue()
	})
	createBarMemo := myui.NewMemo(func() bool {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		_ = ex.chromeRev.Get()
		pg.extraMu.Lock()
		v := ex.createOpen
		pg.extraMu.Unlock()
		return v
	})
	modalOpenMemo := myui.NewMemo(func() bool {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		_ = ex.modalRev.Get()
		pg.mu.RLock()
		sel := pg.SelectedIssueID
		dragPhase := pg.Drag.Phase
		pg.mu.RUnlock()
		if sel == "" || dragPhase != DragIdle {
			return false
		}
		if board := s.Bridge.Board(); board != nil {
			return FindIssueByID(pg.effectiveBoardIssues(board), sel) != nil
		}
		return false
	})
	overlayMemo := myui.NewMemo(func() string {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		_ = ex.chromeRev.Get()
		pg.mu.RLock()
		repoFilter := pg.RepoFilter
		selID := pg.SelectedIssueID
		pg.mu.RUnlock()
		pg.extraMu.Lock()
		overlay := EffectiveIssueOverlay(ex.kb.Overlay, s.SubRoute, repoFilter, selID)
		helpOpen := ex.kb.HelpOpen
		pg.extraMu.Unlock()
		peekID := ""
		if overlay.Kind == OverlayPeeking && selID == "" {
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

func (pg *Page) renderBoardMainContent(
	s *shell.Shell,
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
				pg.extraMu.Lock()
				peekID := ex.kb.Overlay.IssueID
				isPeeking := ex.kb.Overlay.Kind == OverlayPeeking
				pg.extraMu.Unlock()
				if isPeeking && peekID != "" {
					pg.ExpandIssueToFullPage(s, peekID)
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
			// Sync Filter popover dismissal back to pg.FilterOpen.
			myui.Watch(ex.filterOpenSig.Get, func(open, _ bool) {
				pg.mu.Lock()
				pg.FilterOpen = open
				pg.mu.Unlock()
			})

			hasTriageMemo := myui.NewMemo(func() bool {
				shell.TrackSeqSig(s.BoardSeq)
				s.TrackRev()
				_ = ex.chromeRev.Get()
				pg.extraMu.Lock()
				hasItems := len(ex.triageItems) > 0
				pg.extraMu.Unlock()
				if hasItems {
					return true
				}
				if s.Bridge != nil {
					if b := s.Bridge.Board(); b != nil {
						return computePulseCounts(pg.effectiveBoardIssues(b), time.Now().UnixMilli()).Triage > 0
					}
				}
				return false
			})

			// Single clean 44px Papertrails toolbar: SearchField & Popover triggers stay mounted permanently across ticks.
			design.Toolbar(p, func() {
				myui.Box().Style(style.Width(216), style.NoShrink(true)).Children(func() {
					design.SearchField(pg.Filter, locales.BoardFilterIssues(), p)
				})

				// Filter button + anchored Popover (Scope + Pulse + Repository unified).
				filterActiveCount := func() int {
					shell.TrackSeqSig(s.BoardSeq)
					s.TrackRev()
					_ = ex.chromeRev.Get()
					pg.mu.RLock()
					scope := pg.Scope
					repoFilter := pg.RepoFilter
					pg.mu.RUnlock()
					pg.extraMu.Lock()
					pulse := ensureBoardExtLocked(ex).pulseFilter
					pg.extraMu.Unlock()
					n := 0
					if scope != "" && scope != "all" {
						n++
					}
					if pulse != "" && pulse != bizboard.PulseAll {
						n++
					}
					if repoFilter != "" {
						n++
					}
					return n
				}
				filterTrigger := myui.ButtonBase().
					Label("Filter").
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
						next := !ex.filterOpenSig.Peek()
						ex.filterOpenSig.Set(next)
						pg.mu.Lock()
						pg.FilterOpen = next
						pg.mu.Unlock()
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
								style.Font(design.DefaultTypography.Sans),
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
						shell.TrackSeqSig(s.BoardSeq)
						s.TrackRev()
						_ = ex.chromeRev.Get()
						pg.mu.RLock()
						scope := pg.Scope
						repoFilter := pg.RepoFilter
						pg.mu.RUnlock()
						if scope == "" {
							scope = "all"
						}
						pg.extraMu.Lock()
						activePulse := ensureBoardExtLocked(ex).pulseFilter
						pg.extraMu.Unlock()
						board := s.Bridge.Board()
						if board == nil {
							board = &protocol.BoardSlice{}
						}
						allIssues := pg.effectiveBoardIssues(board)
						counts := computePulseCounts(allIssues, time.Now().UnixMilli())
						hasActive := scope != "all" || repoFilter != "" || (activePulse != "" && activePulse != bizboard.PulseAll)
						bizboard.FilterPanel(p, bizboard.FilterPanelProps{
							Scope:       scope,
							Pulse:       activePulse,
							PulseCounts: counts,
							RepoFilter:  repoFilter,
							Repos:       collectBoardRepos(board.Issues),
							HasActive:   hasActive,
							OnChangeScope: func(next string) {
								pg.mu.Lock()
								pg.Scope = next
								pg.mu.Unlock()
								ex.bumpChrome(s)
								s.Bump()
							},
							OnSelectPulse: func(next bizboard.PulseFilter) {
								pg.SetPulseFilter(s, next)
							},
							OnToggleRepo: func(repoName string) {
								pg.mu.Lock()
								if pg.RepoFilter == repoName {
									pg.RepoFilter = ""
								} else {
									pg.RepoFilter = repoName
								}
								pg.mu.Unlock()
								ex.bumpChrome(s)
								s.Bump()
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
						Label("board-triage-trigger").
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
								shell.TrackSeqSig(s.BoardSeq)
								s.TrackRev()
								_ = ex.chromeRev.Get()
								pg.extraMu.Lock()
								itemCount := len(ex.triageItems)
								pg.extraMu.Unlock()
								iconCol := p.Muted
								if itemCount > 0 || ex.triageOpenSig.Get() {
									iconCol = p.Accent
								}
								design.Icon("spark", 14, iconCol)
								myui.Text(locales.BoardTriageSuggestions()).Style(
									style.Font(design.DefaultTypography.Sans),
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
							shell.TrackSeqSig(s.BoardSeq)
							s.TrackRev()
							_ = ex.chromeRev.Get()
							pg.extraMu.Lock()
							rawItems := append([]protocol.BacklogTriageSuggestion(nil), ex.triageItems...)
							pg.extraMu.Unlock()
							var counts bizboard.PulseCounts
							if s.Bridge != nil {
								if b := s.Bridge.Board(); b != nil {
									counts = computePulseCounts(pg.effectiveBoardIssues(b), time.Now().UnixMilli())
								}
							}
							triageItems := make([]bizboard.TriageItem, len(rawItems))
							for i, it := range rawItems {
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
					shell.TrackSeqSig(s.BoardSeq)
					s.TrackRev()
					_ = ex.chromeRev.Get()
					pg.mu.RLock()
					mode := pg.Mode
					pg.mu.RUnlock()
					if mode == "" {
						mode = "kanban"
					}
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "kanban", Label: locales.CommonBoard(), TestLabel: "Kanban"},
						{ID: "list", Label: locales.CommonList(), TestLabel: "List"},
						{ID: "schedule", Label: locales.BoardSchedule(), TestLabel: "Schedule"},
						{ID: "calendar", Label: locales.CommonCalendar(), TestLabel: "Calendar"},
					}, mode, func(next string) {
						pg.SwitchBoardMode(s, next)
					}, p)
				})

				// Display button + anchored Popover stays mounted permanently so clicks inside do not close it.
				currentBoardLook := func() bizboard.BoardLook {
					shell.TrackSeqSig(s.BoardSeq)
					s.TrackRev()
					_ = ex.chromeRev.Get()
					pg.mu.RLock()
					mode := pg.Mode
					pg.mu.RUnlock()
					if mode == "" {
						mode = "kanban"
					}
					pg.extraMu.Lock()
					curLook := ensureBoardParityLocked(ex).look
					pg.extraMu.Unlock()
					curLook.View = mode
					if mode == "kanban" {
						curLook.View = "board"
					} else if mode == "schedule" {
						curLook.View = "timeline"
					}
					return curLook
				}
				dispTrigger := myui.ButtonBase().
					Label("Display").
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
							style.Font(design.DefaultTypography.Sans),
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

				design.ActionButtonWithIcon("add", locales.BoardNewIssue(), design.ButtonPrimary, p).OnClick(func() {
					pg.triggerNewIssue(s)
				})
			})

			myui.Show(createBarMemo, func() {
				pg.mu.RLock()
				repoFilter := pg.RepoFilter
				pg.mu.RUnlock()
				pg.renderBoardCreateBar(s, p, repoFilter)
			})

			pg.renderBoardPriorityMenuBanner(s, p, ex)
			pg.renderBoardModesWithEmptyGuard(s, p, ex)

			// Centered Issue Detail Modal overlay (keyed on modalOpenMemo so Prev/Next keeps frame mounted & resets scroll).
			myui.Show(modalOpenMemo, func() {
				pg.renderIssueDetailModal(s, p)
			})
			pg.renderBoardGuardModals(s, p, ex)

			// Quick-Peek modal (Space/Enter) & Keyboard Shortcuts help (?)
			myui.Dynamic(func() {
				_ = overlayMemo.Get()
				pg.mu.RLock()
				repoFilter := pg.RepoFilter
				selID := pg.SelectedIssueID
				pg.mu.RUnlock()
				pg.extraMu.Lock()
				overlay := EffectiveIssueOverlay(ex.kb.Overlay, s.SubRoute, repoFilter, selID)
				pg.extraMu.Unlock()
				if overlay.Kind == OverlayPeeking && selID == "" {
					if board := s.Bridge.Board(); board != nil {
						if peekIss := FindIssueByID(board.Issues, overlay.IssueID); peekIss != nil {
							pg.renderIssuePeekModal(s, p, peekIss)
						}
					}
				}
			})
			pg.renderBoardShortcutsModal(s, p)
		})
}

func (pg *Page) renderBoardDragBanner(s *shell.Shell, p design.Palette, drag BoardDragState) {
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
func (pg *Page) renderBoardPriorityMenuBanner(s *shell.Shell, p design.Palette, ex *boardExtraState) {
	myui.Dynamic(func() {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		_ = ex.chromeRev.Get()
		pg.extraMu.Lock()
		open, focusedID := ex.kb.PriorityMenuOpen, ex.kb.FocusedID
		pg.extraMu.Unlock()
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
					style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted))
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
							pg.extraMu.Lock()
							ex.kb.PriorityMenuOpen = false
							pg.extraMu.Unlock()
							pg.SetIssuePriorityOptimistic(s, focusedID, pr)
						})
				}
			})
	})
}

func (pg *Page) renderBoardModesWithEmptyGuard(s *shell.Shell, p design.Palette, ex *boardExtraState) {
	myui.DynamicOn(func() bool {
		snap := pg.snapshotBoardRender(s, ex)
		effectiveAll := pg.effectiveBoardIssues(snap.board)
		filtered, _ := pg.effectiveBoardSnap(s, snap.board)
		return len(effectiveAll) > 0 && len(filtered) == 0 && len(pg.activeBoardFilterTags(s)) > 0
	}, func(isFilteredEmpty bool) {
		if isFilteredEmpty {
			myui.Dynamic(func() {
				snap := pg.snapshotBoardRender(s, ex)
				pg.renderBoardFilteredEmptyState(s, p, len(pg.effectiveBoardIssues(snap.board)), pg.activeBoardFilterTags(s))
			})
			return
		}
		pg.renderBoardModesPersistent(s, p, ex)
	})
}

func (pg *Page) renderBoardFilteredEmptyState(s *shell.Shell, p design.Palette, totalIssues int, tags []string) {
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
						style.Font(design.DefaultTypography.Sans), style.FontSize(14), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
					myui.Text(uxText(s,
						fmt.Sprintf("共有 %d 条工单被当前筛选条件隐藏，数据并未丢失。", totalIssues),
						fmt.Sprintf("%d issues are hidden by active filters.", totalIssues),
					)).Style(style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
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

func (pg *Page) renderBoardModesPersistent(s *shell.Shell, p design.Palette, ex *boardExtraState) {
	myui.Dynamic(func() {
		snap := pg.snapshotBoardRender(s, ex)
		if snap.drag.Phase != DragIdle {
			pg.renderBoardDragBanner(s, p, snap.drag)
		}
	})

	myui.Row().
		Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).
		Children(func() {
			myui.DynamicOn(func() string {
				shell.TrackSeqSig(s.BoardSeq)
				s.TrackRev()
				_ = ex.chromeRev.Get()
				pg.mu.RLock()
				mode := pg.Mode
				hideClosed := pg.HideClosed
				pg.mu.RUnlock()
				pg.extraMu.Lock()
				groupBy := ensureBoardExtLocked(ex).displayConfig.GroupBy
				pg.extraMu.Unlock()
				if mode == "" {
					mode = "kanban"
				}
				if groupBy == "" {
					groupBy = "status"
				}
				return mode + "|" + strconv.FormatBool(hideClosed) + "|" + groupBy
			}, func(modeKey string) {
				parts := strings.Split(modeKey, "|")
				mode := parts[0]
				hideClosed := len(parts) > 1 && parts[1] == "true"
				groupBy := "status"
				if len(parts) > 2 && parts[2] != "" {
					groupBy = parts[2]
				}
				switch mode {
				case "list":
					myui.Column().Label("board-list").Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.MinWidth(0), style.Padding(16), style.Gap(12)).Children(func() {
						s.PersistentScroll(p, "board:list", func() {
							snap := pg.snapshotBoardRender(s, ex)
							pg.renderBoardList(s, p, snap.board, snap.filtered, snap.issueByID, snap.selectedID)
						})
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
					if groupBy != "status" {
						pg.renderBoardKanbanGrouped(s, p, ex, groupBy)
					} else {
						pg.renderBoardKanbanPersistent(s, p, ex, hideClosed)
					}
				}
			})
		})
}

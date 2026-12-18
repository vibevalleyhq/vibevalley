package board

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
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

func (pg *Page) snapshotBoardRender(s *shell.Shell, ex *boardUIState) boardRenderSnap {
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
	ex := pg.boardState()
	pg.scheduleBoardTriageLoad(s)

	myui.Watch(ex.helpOpenSig.Get, func(open, _ bool) {
		pg.extraMu.Lock()
		ex.kb.HelpOpen = open
		pg.extraMu.Unlock()
	})

	fullPageMemo := myui.NewMemo(func() protocol.IssueId {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		_ = ex.chromeRev.Get()
		_ = ex.modalRev.Get()
		return pg.FullPageIssue()
	})
	createBarMemo := myui.NewMemo(func() bool {
		return ex.createOpenSig.Get()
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
		helpOpen := ex.helpOpenSig.Get()
		pg.extraMu.Lock()
		overlay := EffectiveIssueOverlay(ex.kb.Overlay, s.SubRoute, repoFilter, selID)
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
	s *shell.Shell,
	p design.Palette,
	ex *boardUIState,
	createBarMemo *myui.Memo[bool],
	modalOpenMemo *myui.Memo[bool],
	overlayMemo *myui.Memo[string],
) {
	myui.Column().
		Label("board-view").
		Focusable().
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		OnKey(func(ev myui.KeyEvent) bool {
			return handleBoardMainKey(pg, s, ex, ev)
		}).
		Children(func() {
			hasTriageMemo := myui.NewMemo(func() bool { return boardHasTriage(pg, s, ex) })
			mode := myui.NewMemo(func() boardMode { return pg.currentBoardMode(s, ex) })

			boardToolbar(p, func() {
				myui.Box().Label("board-search").Style(style.Width(216), style.MinWidth(140)).Children(func() {
					design.SearchField(pg.Filter, locales.BoardFilterIssues(), p)
				})
				renderBoardFilterPopover(pg, s, p, ex)
				myui.Show(hasTriageMemo, func() {
					renderBoardTriagePopover(pg, s, p, ex)
				})
			}, func() {
				renderBoardToolbarActions(pg, s, p, ex, createBarMemo, mode)
			})

			filters := myui.NewMemo(func() boardFilterSummary { return computeBoardFilterSummary(pg, s, ex) })
			myui.DynamicOn(filters.Get, func(summary boardFilterSummary) {
				renderBoardAppliedFiltersRow(pg, s, p, summary)
			})
			myui.Show(createBarMemo, func() {
				pg.mu.RLock()
				repoFilter := pg.RepoFilter
				pg.mu.RUnlock()
				pg.renderBoardCreateBar(s, p, repoFilter)
			})

			pg.renderBoardPriorityMenuBanner(s, p, ex)
			myui.DynamicOn(func() bool { return filters.Get().empty() }, func(empty bool) {
				if empty {
					myui.Dynamic(func() { pg.renderBoardFilteredEmptyState(s, p, filters.Get().total, pg.activeBoardFilterTags(s)) })
					return
				}
				pg.renderBoardModesPersistent(s, p, ex, mode)
			})

			myui.Show(modalOpenMemo, func() {
				pg.renderIssueDetailModal(s, p)
			})
			pg.renderBoardGuardModals(s, p, ex)
			myui.Dynamic(func() {
				renderBoardPeekOverlay(pg, s, p, ex, overlayMemo)
			})
			pg.renderBoardShortcutsModal(s, p)
		})
}

func handleBoardMainKey(pg *Page, s *shell.Shell, ex *boardUIState, ev myui.KeyEvent) bool {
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
	if (key == "e" || key == "E") && tryExpandBoardOverlayOrSelected(pg, s, ex) {
		return true
	}
	return pg.HandleBoardKeyInput(s, key).Handled
}

func tryExpandBoardOverlayOrSelected(pg *Page, s *shell.Shell, ex *boardUIState) bool {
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
	return false
}

func boardHasTriage(pg *Page, s *shell.Shell, ex *boardUIState) bool {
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
}

func boardActiveFilterCount(pg *Page, s *shell.Shell, ex *boardUIState) int {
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

func renderBoardFilterPopover(pg *Page, s *shell.Shell, p design.Palette, ex *boardUIState) {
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
				if ex.filterOpenSig.Get() || boardActiveFilterCount(pg, s, ex) > 0 {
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
				activeCount := boardActiveFilterCount(pg, s, ex)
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
			renderBoardFilterPanel(pg, s, p, ex)
		})
	}, p)
}

func renderBoardFilterPanel(pg *Page, s *shell.Shell, p design.Palette, ex *boardUIState) {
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
			pg.mu.Lock()
			pg.Scope = next
			pg.mu.Unlock()
			ex.bumpChrome(s)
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
		},
		OnClear: func() {
			pg.ClearBoardFilters(s)
		},
	})
}

func renderBoardTriagePopover(pg *Page, s *shell.Shell, p design.Palette, ex *boardUIState) {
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
				design.Icon("generate", 14, iconCol)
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
			renderBoardTriagePanel(pg, s, p, ex)
		})
	}, p)
}

func renderBoardTriagePanel(pg *Page, s *shell.Shell, p design.Palette, ex *boardUIState) {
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
}

func renderBoardToolbarActions(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	ex *boardUIState,
	createBarMemo *myui.Memo[bool],
	mode *myui.Memo[boardMode],
) {
	myui.Dynamic(func() {
		shell.TrackSeqSig(s.BoardSeq)
		s.TrackRev()
		_ = ex.chromeRev.Get()
		pg.mu.RLock()
		curMode := pg.Mode
		pg.mu.RUnlock()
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
	renderBoardDisplayPopover(pg, s, p, ex)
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
}

func boardCurrentLook(pg *Page, s *shell.Shell, ex *boardUIState) bizboard.BoardLook {
	shell.TrackSeqSig(s.BoardSeq)
	s.TrackRev()
	_ = ex.chromeRev.Get()
	pg.mu.RLock()
	curMode := pg.Mode
	pg.mu.RUnlock()
	if curMode == "" {
		curMode = "kanban"
	}
	pg.extraMu.Lock()
	curLook := ensureBoardParityLocked(ex).look
	pg.extraMu.Unlock()
	switch curMode {
	case "kanban":
		curLook.View = "board"
	case "schedule":
		curLook.View = "timeline"
	default:
		curLook.View = curMode
	}
	return curLook
}

func renderBoardDisplayPopover(pg *Page, s *shell.Shell, p design.Palette, ex *boardUIState) {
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
				if ex.lookOpenSig.Get() || bizboard.IsLookCustomized(boardCurrentLook(pg, s, ex)) {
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
				if bizboard.IsLookCustomized(boardCurrentLook(pg, s, ex)) {
					design.StatusDot(6, p.Leaf).Label("look-active-dot")
				}
			})
		})
	dispPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
	design.Popover(dispTrigger, ex.lookOpenSig, design.PopoverOptions{Placement: &dispPlace}, func() {
		myui.Dynamic(func() {
			bizboard.BoardLookPanel(p, bizboard.BoardLookMenuProps{
				Look: boardCurrentLook(pg, s, ex),
				OnChange: func(next bizboard.BoardLook) {
					pg.SetBoardLook(s, next)
				},
			})
		})
	}, p)
}

func computeBoardFilterSummary(pg *Page, s *shell.Shell, ex *boardUIState) boardFilterSummary {
	shell.TrackSeqSig(s.BoardSeq)
	s.TrackRev()
	_ = ex.chromeRev.Get()
	_ = pg.Filter.Get()
	tags := pg.activeBoardFilterTags(s)
	if len(tags) == 0 {
		return boardFilterSummary{}
	}
	filtered, all := pg.effectiveBoardSnap(s, s.Bridge.Board())
	filtered = applyDisplayFilters(filtered, pg.DisplayConfig(), pg.PulseFilter(), time.Now().UnixMilli())
	look := pg.BoardLook()
	if look.Hierarchy == "top_level" || look.Hierarchy == "parents_only" {
		look.Ordering = "" // Only the count matters here.
		filtered = applyBoardLookFiltersAndOrder(filtered, look)
	}
	return boardFilterSummary{label: strings.Join(tags, " · "), matches: len(filtered), total: len(all)}
}

func renderBoardAppliedFiltersRow(pg *Page, s *shell.Shell, p design.Palette, summary boardFilterSummary) {
	if summary.label == "" || summary.empty() {
		return
	}
	myui.Row().Label("board-applied-filters").Style(style.Width(style.Fill), style.Align(style.Center), style.PaddingX(boardPadX), style.Gap(8), style.NoShrink(true)).Children(func() {
		design.Ellipsis(summary.label, design.RoleBody, p, style.MinWidth(0), style.TextColor(p.Accent))
		design.Text(s.Text(fmt.Sprintf("匹配 %d 张", summary.matches), fmt.Sprintf("Matches: %d", summary.matches)), design.RoleMuted, p, style.NoShrink(true))
		design.ActionButtonWithIcon("close", locales.BoardFilterReset(), design.ButtonGhost, p).Label("board-clear-applied").OnClick(func() { pg.ClearBoardFilters(s) })
	})
}

func renderBoardPeekOverlay(pg *Page, s *shell.Shell, p design.Palette, ex *boardUIState, overlayMemo *myui.Memo[string]) {
	_ = overlayMemo.Get()
	pg.mu.RLock()
	repoFilter := pg.RepoFilter
	selID := pg.SelectedIssueID
	pg.mu.RUnlock()
	pg.extraMu.Lock()
	overlay := EffectiveIssueOverlay(ex.kb.Overlay, s.SubRoute, repoFilter, selID)
	pg.extraMu.Unlock()
	if overlay.Kind != OverlayPeeking || selID != "" {
		return
	}
	board := s.Bridge.Board()
	if board == nil {
		return
	}
	if peekIss := FindIssueByID(board.Issues, overlay.IssueID); peekIss != nil {
		pg.renderIssuePeekModal(s, p, peekIss)
	}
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
func (pg *Page) renderBoardPriorityMenuBanner(s *shell.Shell, p design.Palette, ex *boardUIState) {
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
				myui.Text(s.Text("快速修改优先级 (1-4):", "Quick Priority (1-4):")).Style(
					design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted))
				for _, opt := range []struct {
					key  string
					prio protocol.Priority
					lbl  string
				}{
					{"1", protocol.PriorityUrgent, s.Text("1. 紧急", "1. Urgent")},
					{"2", protocol.PriorityHigh, s.Text("2. 高", "2. High")},
					{"3", protocol.PriorityMedium, s.Text("3. 中", "3. Medium")},
					{"4", protocol.PriorityLow, s.Text("4. 低", "4. Low")},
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

type boardFilterSummary struct {
	label          string
	matches, total int
}

func (f boardFilterSummary) empty() bool { return f.total > 0 && f.matches == 0 }

func (pg *Page) renderBoardFilteredEmptyState(s *shell.Shell, p design.Palette, totalIssues int, tags []string) {
	myui.Column().
		Label("board-filtered-empty").
		Style(style.Grow(1), style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.Center), style.Padding(32)).
		Children(func() {
			hg := design.NewHoverGroup()
			hg.Attach(myui.Column().
				Style(style.MaxWidth(440), style.Padding(24), style.Gap(12), style.Align(style.Center),
					style.Radius(design.DefaultRadii.XL), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line))).
				Children(func() {
					hg.LayeredIcon("search", 40, design.LayeredIconOptions{
						Color:    p.Muted,
						Variant:  design.LayeredSoft,
						NoShadow: true,
					})
					myui.Text(s.Text("当前筛选条件下无匹配工单", "No issues match the current filters")).Style(
						design.FontSans(), style.FontSize(14), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
					myui.Text(s.Text(fmt.Sprintf("共有 %d 条工单被当前筛选条件隐藏，数据并未丢失。", totalIssues),
						fmt.Sprintf("%d issues are hidden by active filters.", totalIssues),
					)).Style(design.FontSans(), style.FontSize(12), style.TextColor(p.Muted))
					if len(tags) > 0 {
						myui.Row().Label("board-active-filter-tags").Style(style.Gap(6), style.Wrap(true), style.Justify(style.Center)).Children(func() {
							for _, tg := range tags {
								design.TagWithIcon("tag", tg, design.TagToneNeutral, p)
							}
						})
					}
					design.ActionButtonWithIcon("close", s.Text("清空筛选", "Clear Filters"), design.ButtonPrimary, p).
						Label("board-clear-filters").
						OnClick(func() { pg.ClearBoardFilters(s) })
				})
		})
}

type boardMode struct {
	name, groupBy string
	hideClosed    bool
}

func (pg *Page) currentBoardMode(s *shell.Shell, ex *boardUIState) boardMode {
	shell.TrackSeqSig(s.BoardSeq)
	s.TrackRev()
	_ = ex.chromeRev.Get()
	pg.mu.RLock()
	view := boardMode{name: pg.Mode, hideClosed: pg.HideClosed}
	pg.mu.RUnlock()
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

func (pg *Page) renderBoardModesPersistent(s *shell.Shell, p design.Palette, ex *boardUIState, mode *myui.Memo[boardMode]) {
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

// An empty page of results, a pending deletion and a new workspace are distinct.
func (pg *Page) showBoardStart(s *shell.Shell, ex *boardUIState) bool {
	b := s.Bridge.Board()
	if b == nil || b.Seq == 0 || len(b.Issues) != 0 || b.TotalIssues != 0 || b.BoardSummary.LaneCounts != (protocol.BoardLaneCounts{}) {
		return false
	}
	for _, count := range b.TotalByStatus {
		if count > 0 {
			return false
		}
	}
	if s.ConnSig.Get() != bridge.ConnReady || ex.createOpenSig.Get() {
		return false
	}
	_ = pg.Filter.Get()
	return pg.isBoardUnfiltered(pg.DisplayConfig(), pg.PulseFilter(), pg.BoardLook())
}

func (pg *Page) renderBoardStart(s *shell.Shell, p design.Palette) {
	win := myui.Current().Size()
	myui.Column().Label("board-start").Style(
		style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Align(style.Center),
		style.Justify(style.Center), style.Padding(16),
	).Children(func() {
		myui.Column().Label("board-start-content").Style(
			style.Width(style.Fill), style.MaxWidth(480), style.Align(style.Center), style.Gap(8),
		).Children(func() {
			myui.Show(func() bool { return win.Get().Height >= 380 }, func() { boardStartIllustration(p) })
			design.Text(locales.BoardStartTitle(), design.RolePageTitle, p, style.TextAlign(style.Center))
			design.Text(locales.BoardStartHint(), design.RoleBody, p, style.TextColor(p.Muted), style.TextAlign(style.Center), style.MaxWidth(style.Fill))
			myui.Row().Style(style.MaxWidth(style.Fill), style.PaddingTop(10), style.Gap(10), style.Wrap(true), style.Justify(style.Center)).Children(func() {
				design.Button(locales.BoardOpenProject(), design.ButtonOptions{LeadingIcon: "folder", Tone: design.ButtonPrimary, Size: design.ControlSizeLG}, p).
					Key("board-open-project").Disabled(pg.OnOpenProject == nil).OnClick(func() { pg.OnOpenProject(s) })
				design.Button(locales.BoardWriteFirstIssue(), design.ButtonOptions{LeadingIcon: "add", Tone: design.ButtonSecondary, Size: design.ControlSizeLG}, p).
					Key("board-first-issue").OnClick(func() { pg.triggerNewIssue(s) })
			})
		})
	})
}

// A miniature board uses the same palette as the full lanes.
func boardStartIllustration(p design.Palette) {
	myui.Box().Style(style.Width(132), style.Height(84), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		paper := myui.Rect{X: r.X + 3, Y: r.Y + 3, W: 120, H: 69}
		pt.Fill(myui.Rect{X: paper.X, Y: paper.Y + 3, W: paper.W, H: paper.H}, p.Line.Alpha(0.55), 10)
		pt.Fill(paper, p.Card, 10)
		pt.Border(paper, p.LineStrong, 1, 10)
		for col, tone := range []style.Color{p.Accent, p.Wheat, p.Muted} {
			x, y := paper.X+8+float32(col)*36, paper.Y+10
			pt.Fill(myui.Rect{X: x, Y: y, W: 6, H: 6}, tone, 3)
			pt.Fill(myui.Rect{X: x + 9, Y: y + 1.5, W: 17, H: 3}, p.LineStrong, 1.5)
			pt.Fill(myui.Rect{X: x, Y: y + 12, W: 32, H: 38}, p.Side, 4)
			for i := 0; i < 2-col; i++ {
				card := myui.Rect{X: x + 2, Y: y + 14 + float32(i)*18, W: 28, H: 16}
				pt.Fill(card, p.Page, 3)
				pt.Border(card, p.Line, 1, 3)
				pt.Fill(myui.Rect{X: card.X + 4, Y: card.Y + 4, W: 18, H: 2}, tone.Alpha(0.8), 1)
				pt.Fill(myui.Rect{X: card.X + 4, Y: card.Y + 9, W: 11, H: 2}, p.LineStrong, 1)
			}
		}
		x, y := r.X+115, r.Y+64
		pt.Fill(myui.Rect{X: x - 16, Y: y - 16, W: 32, H: 32}, p.Page, 16)
		pt.Fill(myui.Rect{X: x - 13, Y: y - 13, W: 26, H: 26}, p.Accent, 13)
		pt.Fill(myui.Rect{X: x - 6, Y: y - 1, W: 12, H: 2}, p.OnAccent, 1)
		pt.Fill(myui.Rect{X: x - 1, Y: y - 6, W: 2, H: 12}, p.OnAccent, 1)
	})
}

// A verdict belongs to the issue that was inspected, even if the user moves
// on while the server is deciding. Never turn a failed review into a move.
type reviewSubmission struct {
	draft *myui.Signal[string]
	busy  bool
	err   string
}

func (pg *Page) AcceptReviewIssue(s *shell.Shell, iss protocol.Issue) {
	pg.submitReview(s, iss, true, "")
}

func (pg *Page) RequestChangesOnIssue(s *shell.Shell, iss protocol.Issue, reason string) {
	pg.submitReview(s, iss, false, reason)
}

func (pg *Page) submitReview(s *shell.Shell, iss protocol.Issue, pass bool, reason string) {
	if s == nil || s.Bridge == nil || iss.Id == "" {
		return
	}
	ex := pg.boardState()
	if !bizboard.AllowsReview(iss.Stage, pass) {
		s.NotifyError(locales.ServerIssueReviewChanged(), nil)
		return
	}
	pg.extraMu.Lock()
	prev := ex.reviews[iss.Id]
	if prev != nil && prev.busy {
		pg.extraMu.Unlock()
		return
	}
	req := protocol.IssueReviewInput{Id: iss.Id, Pass: pass}
	submission := &reviewSubmission{}
	if !pass {
		words := strings.TrimSpace(reason)
		if prev != nil && prev.draft != nil {
			submission.draft = prev.draft
		} else {
			submission.draft = myui.NewSignal(words)
		}
		if words == "" {
			ex.reviews[iss.Id] = submission
			pg.extraMu.Unlock()
			ex.bumpModalMeta(s)
			return
		}
		req.Findings = &[]string{words}
	}
	submission.busy = true
	ex.reviews[iss.Id] = submission
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
	shell.RequestServer[protocol.Issue](s, "issue-review", 10*time.Second, protocol.EndpointIssueReview, req, func(result protocol.Issue, err error) {
		selected := pg.SelectedIssue() == iss.Id || pg.FullPageIssue() == iss.Id
		pg.extraMu.Lock()
		if err != nil || !bizboard.ReviewConfirmed(req, result) {
			msg := locales.BoardResultUnknown()
			if err != nil && !errors.Is(err, context.DeadlineExceeded) {
				msg = locales.BoardReviewFailed() + " · " + err.Error()
			}
			submission.busy = false
			submission.err = msg
			pg.extraMu.Unlock()
			if !selected {
				s.NotifyError(msg, nil)
			}
			ex.bumpModalMeta(s)
			return
		}
		delete(ex.reviews, iss.Id)
		delete(ex.timelineByIssue, iss.Id)
		delete(ex.commentsLoaded, iss.Id)
		pg.extraMu.Unlock()
		// issue.review already records findings and posts the comment.
		msg := locales.BoardIssueAccepted()
		if !pass {
			msg = locales.BoardChangesRequested()
		}
		s.NotifyInfo(msg, iss.Title)
		pg.ensureBoardCommentsLoaded(s, iss.Id)
		pg.ensureBoardIssueDetailsLoaded(s, iss.Id)
		ex.bumpModalMeta(s)
	})
}

func (pg *Page) renderBoardCreateBar(s *shell.Shell, p design.Palette, repoFilter string) {
	pg.renderRichNewIssueComposer(s, p, repoFilter)
}

func (pg *Page) renderIssuePeekModal(s *shell.Shell, p design.Palette, iss *protocol.Issue) {
	ex := pg.boardState()
	dismissPeek := func() {
		pg.extraMu.Lock()
		ex.kb.Overlay = IssueOverlayTransition(ex.kb.Overlay, IssueOverlayEvent{Kind: "dismiss"})
		pg.extraMu.Unlock()
		if s != nil && s.Env != nil && s.Env.Layers != nil {
			s.Env.Layers.Remove("board-issue-peek")
		}
		ex.bumpChrome(s)
	}
	peekZ := 500
	if s != nil && s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.Push(design.LayerEntry{
			ID:             "board-issue-peek",
			Kind:           design.LayerModal,
			CloseOnEscape:  true,
			CloseOnOutside: true,
			OnDismiss:      dismissPeek,
		})
		if z := s.Env.Layers.ZIndexFor("board-issue-peek"); z > 0 {
			peekZ = z
		}
	}
	issID := iss.Id
	currentIssID := func() protocol.IssueId { return issID }
	lookupIssue := pg.buildIssueLookup(s, currentIssID)
	myui.Box().
		Label("issue-peek-modal").
		Style(
			style.Position(style.Absolute),
			style.Top(0),
			style.Left(0),
			style.Right(0),
			style.Bottom(0),
			style.ZIndex(peekZ),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Padding(28),
		).
		Children(func() {
			myui.ButtonBase().
				Label("issue-peek-backdrop").
				Style(
					style.Position(style.Absolute),
					style.Top(0),
					style.Left(0),
					style.Right(0),
					style.Bottom(0),
					style.Background(p.Scrim),
				).
				OnClick(dismissPeek)
			myui.Column().
				Style(
					style.Position(style.Relative),
					style.ZIndex(1),
					style.Width(style.Percent(88)),
					style.MaxWidth(1040),
					style.MinWidth(600),
					style.Height(style.Percent(88)),
					style.MaxHeight(800),
					style.MinHeight(420),
					style.Radius(design.DefaultRadii.XL),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.LineStrong),
					style.Shadow(style.BoxShadow{X: 0, Y: 14, Blur: 36, Color: p.Float}),
					style.Overflow(style.Clip),
				).
				Children(func() {
					pg.renderIssueTopBarParity(s, p, ex, lookupIssue, false, dismissPeek)
					pg.renderIssueSheetAndDrawer(s, p, ex, currentIssID, lookupIssue, false, dismissPeek)
				})
		})
}

func (pg *Page) renderBoardShortcutsModal(s *shell.Shell, p design.Palette) {
	ex := pg.boardState()
	design.Dialog(ex.helpOpenSig, design.DialogOptions{
		ID:         "board-shortcuts",
		Title:      locales.BoardBoardShortcuts(),
		CloseLabel: locales.CommonClose(),
		Width:      360,
		OnClose: func() {
			pg.extraMu.Lock()
			ex.kb.HelpOpen = false
			pg.extraMu.Unlock()
		},
		Body: func() {
			myui.Column().Label("shortcuts").Style(style.Gap(8), style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
				for _, pair := range [][2]string{
					{"j / k", locales.BoardNextPreviousIssue()},
					{"h / l", s.Text("左右切换泳道列", "Switch Kanban column left / right")},
					{"Shift+H / L", locales.BoardMoveIssueLaneLeft()},
					{"Enter / Space", s.Text("打开工单详情 / 快速预览", "Open detail / Quick peek")},
					{"s + 1..6", locales.BoardOpenStatusMenu()},
					{"p + 1..4", s.Text("快速修改优先级", "Quick change priority")},
					{"Cmd+Z", s.Text("撤销上次移动或删除", "Undo last move or delete")},
					{"c / e / Esc", locales.BoardCreateEditClose()},
				} {
					myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(12), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						design.EllipsisText(pair[1],
							style.Grow(1),
							style.MinWidth(0),
							design.FontSans(),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
						design.KeyCap(pair[0], p)
					})
				}
			})
		},
	}, p)
}

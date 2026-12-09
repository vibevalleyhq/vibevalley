package views

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// #007: Lane counts distinguishing total and blocked issues, plus flow rule tooltip.
func boardLaneStats(issues []protocol.Issue, status protocol.IssueStatus) (total int, blocked int) {
	for _, iss := range issues {
		if normalizeBoardStatus(iss.Status) != status {
			continue
		}
		total++
		if len(iss.BlockedBy) > 0 || iss.Stage.State == protocol.IssueStageKindStuck {
			blocked++
		}
	}
	return total, blocked
}

func boardLaneRuleTooltip(s *shell.Shell, status protocol.IssueStatus, total, blocked int) string {
	var rule string
	switch status {
	case protocol.IssueStatusBacklog:
		rule = uxText(s, "需求池：待细化或排期的想法与工单，拖拽到「待办」即可进入开发队列", "Backlog: unscheduled ideas. Drag to Todo when ready.")
	case protocol.IssueStatusTodo:
		rule = uxText(s, "待办队列：已明确验收标准，随时可派发给 Agent 或在 Projects 开工", "Todo: refined issues ready to dispatch or start in Projects.")
	case protocol.IssueStatusInProgress:
		rule = uxText(s, "进行中（建议 WIP <= 5）：正在开发或由 Agent 执行中，完成后流转至「待验收」", "In Progress (WIP <= 5): active work moving to In Review.")
	case protocol.IssueStatusInReview:
		rule = uxText(s, "待验收：等待人工检查 Diff、测试证据并点击「通过验收」或「要求修改」", "In Review: awaiting human review to Accept or Request Changes.")
	case protocol.IssueStatusDone:
		rule = uxText(s, "已完成：验收通过的交付成果，将纳入晨间简报与交付复盘统计", "Done: accepted deliveries included in Digest and Retro.")
	case protocol.IssueStatusCanceled:
		rule = uxText(s, "已取消：不再推进的工单，支持 Cmd+Z 或撤销恢复原列", "Canceled: stopped work. Supports Cmd+Z or Undo toast.")
	default:
		rule = string(status)
	}
	if blocked > 0 {
		return fmt.Sprintf("%s (%s: %d, %s: %d)", rule, uxText(s, "总数", "Total"), total, uxText(s, "阻塞", "Blocked"), blocked)
	}
	return fmt.Sprintf("%s (%s: %d)", rule, uxText(s, "总数", "Total"), total)
}

func (w *Workbench) renderBoardKanbanLaneHeaderPolish(s *shell.Shell, p components.Palette, col boardStatusColumn, snap boardRenderSnap) {
	colStatus := col.Status
	filtered, _ := w.effectiveBoardSnap(s, snap.board)
	total, blocked := boardLaneStats(filtered, colStatus)
	tip := boardLaneRuleTooltip(s, colStatus, total, blocked)

	myui.Row().
		Label("board-lane-header-"+string(colStatus)).
		Tooltip(tip).
		Style(style.Height(24), style.PaddingX(4), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(5), style.MinWidth(0)).Children(func() {
				statusMark(colStatus, 14, p)
				components.EllipsisText(boardColumnTitle(s, col),
					style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				countPill(total, p)
				if blocked > 0 {
					myui.Row().
						Label("board-lane-blocked-"+string(colStatus)).
						Tooltip(uxText(s, fmt.Sprintf("%d 个工单处于阻塞或卡住状态", blocked), fmt.Sprintf("%d blocked or stuck issues", blocked))).
						Style(style.NoShrink(true), style.Align(style.Center), style.Gap(3), style.Height(18), style.PaddingX(5),
							style.Radius(components.DefaultRadii.Full), style.Background(p.BadSoft), style.BorderWidth(1), style.BorderColor(p.Berry.Alpha(0.35))).
						Children(func() {
							components.Icon("lock", 9.5, p.Berry)
							myui.Textf("%d", blocked).Style(
								style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(500), style.TextColor(p.Berry), style.SingleLine(true))
						})
				}
			})
			if snap.drag.Phase != DragIdle && snap.drag.FromStatus != colStatus {
				myui.Row().Style(style.Gap(4), style.NoShrink(true)).Children(func() {
					components.ActionButton("Hover "+col.EnLabel, components.ButtonGhost, p).OnClick(func() { w.HoverIssueDrag(s, colStatus) })
					components.ActionButton("Drop "+col.EnLabel, components.ButtonPrimary, p).OnClick(func() {
						w.HoverIssueDrag(s, colStatus)
						w.DropIssueDrag(s, colStatus)
					})
				})
				return
			}
			if colStatus != protocol.IssueStatusCanceled {
				components.IconButton("add", uxText(s, "在此列新建工单", "New issue in "+col.EnLabel), false, p).
					Label("board-lane-add-" + string(colStatus)).
					OnClick(func() { w.TriggerNewIssueInLane(s, colStatus) })
			}
		})
}

// #091: Open create bar inheriting current BoardRepoFilter and target lane Status.
func (w *Workbench) TriggerNewIssueInLane(s *shell.Shell, status protocol.IssueStatus) {
	if s == nil {
		return
	}
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	if status == "" {
		w.mu.RLock()
		scope := w.BoardScope
		w.mu.RUnlock()
		if scope == "backlog" {
			status = protocol.IssueStatusBacklog
		} else {
			status = protocol.IssueStatusTodo
		}
	}
	ux.createStatus = status
	ex.createOpen = true
	boardExtraMu.Unlock()
	ex.bumpChrome(s)
}

func (w *Workbench) currentCreateStatus() protocol.IssueStatus {
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	defer boardExtraMu.Unlock()
	if ux := ensureBoardUXLocked(ex); ux.createStatus != "" {
		return ux.createStatus
	}
	w.mu.RLock()
	scope := w.BoardScope
	w.mu.RUnlock()
	if scope == "backlog" {
		return protocol.IssueStatusBacklog
	}
	return protocol.IssueStatusTodo
}

// #091: Create issue inheriting active BoardRepoFilter and lane status.
func (w *Workbench) CreateBoardIssueWithContext(s *shell.Shell, title, desc, repo string, status protocol.IssueStatus, prio protocol.Priority) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil
	}
	if strings.TrimSpace(repo) == "" {
		w.mu.RLock()
		repo = w.BoardRepoFilter
		w.mu.RUnlock()
	}
	if status == "" {
		status = w.currentCreateStatus()
	}
	w.mu.Lock()
	w.NextLocalMsgSeq++
	seq := w.NextLocalMsgSeq
	w.mu.Unlock()
	reqKey := fmt.Sprintf("board:create:%d", seq)
	req := protocol.IssueRequest{Title: title, Priority: &prio, RequestKey: &reqKey}
	if d := strings.TrimSpace(desc); d != "" {
		req.Description = &d
	}
	if r := strings.TrimSpace(repo); r != "" {
		req.Repo = &r
	}
	reply, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueCreate.Op(), req)
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.BoardCreateFailed() + err.Error()
	} else {
		ex.createOpen = false
		ex.createTitle.Set("")
		ex.createDesc.Set("")
		ex.statusNotice = locales.BoardIssueCreated()
	}
	boardExtraMu.Unlock()
	if err == nil && status != "" && status != protocol.IssueStatusBacklog && len(reply.Payload) > 0 {
		var created struct {
			Id     protocol.IssueId     `json:"id"`
			Status protocol.IssueStatus `json:"status"`
		}
		if json.Unmarshal(reply.Payload, &created) == nil && created.Id != "" && created.Status != status {
			w.moveIssueOptimistic(s, created.Id, created.Status, status, "", false)
		}
	}
	s.Bump()
	return err
}

// #028: Preserve Selected/Focused issue across Kanban/List/Schedule/Calendar switches & auto-scroll.
func (w *Workbench) SwitchBoardMode(s *shell.Shell, nextMode string) {
	if nextMode == "" {
		nextMode = "kanban"
	}
	ex := getBoardExtra(w)
	w.mu.Lock()
	w.BoardMode = nextMode
	sel := w.SelectedIssueID
	w.mu.Unlock()

	boardExtraMu.Lock()
	ux := ensureBoardUXLocked(ex)
	targetID := sel
	if targetID == "" {
		targetID = ex.kb.FocusedID
	}
	if targetID == "" {
		targetID = ux.lastActiveIssueID
	}
	if targetID != "" {
		ex.kb.FocusedID = targetID
		ux.lastActiveIssueID = targetID
	}
	boardExtraMu.Unlock()

	if s != nil && targetID != "" && s.Bridge != nil {
		if board := s.Bridge.Board(); board != nil {
			filtered, _ := w.effectiveBoardSnap(s, board)
			w.scrollBoardModeToIssue(s, nextMode, board, filtered, targetID)
		}
	}
	ex.bumpChrome(s)
}

func (w *Workbench) scrollBoardModeToIssue(s *shell.Shell, mode string, board *protocol.BoardSlice, filtered []protocol.Issue, targetID protocol.IssueId) {
	if s == nil || targetID == "" || len(filtered) == 0 {
		return
	}
	switch mode {
	case "kanban":
		var targetLane protocol.IssueStatus
		for _, iss := range filtered {
			if iss.Id == targetID {
				targetLane = normalizeBoardStatus(iss.Status)
				break
			}
		}
		if targetLane == "" {
			return
		}
		laneIdx := 0
		for _, iss := range filtered {
			if normalizeBoardStatus(iss.Status) != targetLane {
				continue
			}
			if iss.Id == targetID {
				viewScrollState(s, "board:lane:"+string(targetLane)).ScrollTo(0, float32(laneIdx)*108)
				return
			}
			laneIdx++
		}
	case "list":
		grouped := make(map[protocol.IssueStatus][]protocol.Issue, len(boardColumns))
		for _, iss := range filtered {
			grouped[normalizeBoardStatus(iss.Status)] = append(grouped[normalizeBoardStatus(iss.Status)], iss)
		}
		y := float32(0)
		for _, col := range boardColumns {
			colIssues := grouped[col.Status]
			if len(colIssues) == 0 {
				continue
			}
			y += 28
			for _, iss := range colIssues {
				if iss.Id == targetID {
					viewScrollState(s, "board:list").ScrollTo(0, max(0, y-40))
					return
				}
				y += 40
			}
			y += 14
		}
	case "schedule":
		for i, iss := range filtered {
			if iss.Id == targetID {
				viewScrollState(s, "board:schedule").ScrollTo(0, float32(i)*56)
				return
			}
		}
	case "calendar":
		byDay := make(map[string][]protocol.Issue)
		var dayKeys []string
		for _, iss := range filtered {
			if d := issueCompactDate(iss, board); d != "" {
				if _, ok := byDay[d]; !ok {
					dayKeys = append(dayKeys, d)
				}
				byDay[d] = append(byDay[d], iss)
			}
		}
		slices.Sort(dayKeys)
		y := float32(0)
		for _, dk := range dayKeys {
			y += 32
			for _, iss := range byDay[dk] {
				if iss.Id == targetID {
					viewScrollState(s, "board:calendar").ScrollTo(0, max(0, y-32))
					return
				}
				y += 44
			}
			y += 16
		}
	}
}

// #079: Active filter detection & centered zero-match empty state with active tags and Clear Filters button.
func (w *Workbench) activeBoardFilterTags(s *shell.Shell) []string {
	var tags []string
	if w.BoardFilter != nil {
		if q := strings.TrimSpace(w.BoardFilter.Peek()); q != "" {
			tags = append(tags, uxText(s, "搜索: "+q, "Search: "+q))
		}
	}
	w.mu.RLock()
	scope, repo := w.BoardScope, w.BoardRepoFilter
	w.mu.RUnlock()
	if scope != "" && scope != "all" {
		tags = append(tags, uxText(s, "范围: "+scope, "Scope: "+scope))
	}
	if repo != "" {
		tags = append(tags, uxText(s, "仓库: "+repo, "Repo: "+repo))
	}
	return tags
}

// ClearBoardFilters resets search query, scope, and repository filter in one click.
func (w *Workbench) ClearBoardFilters(s *shell.Shell) {
	if w.BoardFilter != nil {
		w.BoardFilter.Set("")
	}
	w.mu.Lock()
	w.BoardScope = "all"
	w.BoardRepoFilter = ""
	w.mu.Unlock()
	getBoardExtra(w).bumpChrome(s)
	if s != nil {
		s.Bump()
	}
}

func (w *Workbench) renderBoardModesWithEmptyGuard(s *shell.Shell, p components.Palette, ex *boardExtraState) {
	myui.DynamicOn(func() bool {
		snap := w.snapshotBoardRender(s, ex)
		effectiveAll := w.effectiveBoardIssues(snap.board)
		filtered, _ := w.effectiveBoardSnap(s, snap.board)
		return len(effectiveAll) > 0 && len(filtered) == 0 && len(w.activeBoardFilterTags(s)) > 0
	}, func(isFilteredEmpty bool) {
		if isFilteredEmpty {
			myui.Dynamic(func() {
				snap := w.snapshotBoardRender(s, ex)
				w.renderBoardFilteredEmptyState(s, p, len(w.effectiveBoardIssues(snap.board)), w.activeBoardFilterTags(s))
			})
			return
		}
		w.renderBoardModesPersistent(s, p, ex)
	})
}

func (w *Workbench) renderBoardFilteredEmptyState(s *shell.Shell, p components.Palette, totalIssues int, tags []string) {
	myui.Column().
		Label("board-filtered-empty").
		Style(style.Grow(1), style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.Center), style.Padding(32)).
		Children(func() {
			myui.Column().
				Style(style.MaxWidth(440), style.Padding(24), style.Gap(12), style.Align(style.Center),
					style.Radius(components.DefaultRadii.XL), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line)).
				Children(func() {
					components.Icon("search", 24, p.Muted)
					myui.Text(uxText(s, "当前筛选条件下无匹配工单", "No issues match the current filters")).Style(
						style.Font(components.DefaultTypography.Sans), style.FontSize(14), style.FontWeight(600), style.TextColor(p.Ink))
					myui.Text(uxText(s,
						fmt.Sprintf("共有 %d 条工单被当前筛选条件隐藏，数据并未丢失。", totalIssues),
						fmt.Sprintf("%d issues are hidden by active filters.", totalIssues),
					)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
					if len(tags) > 0 {
						myui.Row().Label("board-active-filter-tags").Style(style.Gap(6), style.Wrap(true), style.Justify(style.Center)).Children(func() {
							for _, tg := range tags {
								softChip(tg, p.Side, p.Line, p.Ink, "filter", p.Accent)
							}
						})
					}
					components.ActionButtonWithIcon("close", uxText(s, "清空筛选", "Clear Filters"), components.ButtonPrimary, p).
						Label("board-clear-filters").
						OnClick(func() { w.ClearBoardFilters(s) })
				})
		})
}

// #041: Floating/inline priority quick-picker menu toggled by 'P' key.
func (w *Workbench) renderBoardPriorityMenuBanner(s *shell.Shell, p components.Palette, ex *boardExtraState) {
	myui.Dynamic(func() {
		trackSeqSig(s.BoardSeq)
		trackShellRev(s)
		_ = ex.chromeRev.Get()
		boardExtraMu.Lock()
		open, focusedID := ex.kb.PriorityMenuOpen, ex.kb.FocusedID
		boardExtraMu.Unlock()
		if !open || focusedID == "" {
			return
		}
		myui.Row().
			Label("board-priority-menu").
			Style(style.Width(style.Percent(100)), style.NoShrink(true), style.PaddingX(16), style.PaddingY(7),
				style.Gap(8), style.Align(style.Center), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
			Children(func() {
				myui.Text(uxText(s, "快速修改优先级 (1-4):", "Quick Priority (1-4):")).Style(
					style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Muted))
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
					components.ActionButton(opt.lbl, components.ButtonSecondary, p).
						Label("board-prio-opt-" + opt.key).
						OnClick(func() {
							boardExtraMu.Lock()
							ex.kb.PriorityMenuOpen = false
							boardExtraMu.Unlock()
							w.SetIssuePriorityOptimistic(s, focusedID, pr)
						})
				}
			})
	})
}

// #102: One-click "Start in Projects" intent from Kanban card or Issue Detail Modal.
func (w *Workbench) StartIssueInProjects(s *shell.Shell, iss protocol.Issue) {
	if s == nil || iss.Id == "" {
		return
	}
	w.mu.Lock()
	w.SelectedIssueID = ""
	w.mu.Unlock()
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	ex.kb.Overlay = InitialIssueOverlay()
	boardExtraMu.Unlock()
	if s.Env != nil && s.Env.Layers != nil {
		s.Env.Layers.Remove("board-issue-detail")
	}

	repoName := ""
	if iss.Repo != nil {
		repoName = strings.TrimSpace(*iss.Repo)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s #%d %s", uxText(s, "请协助完成工单", "Please work on issue"), iss.Number, iss.Title)
	if repoName != "" {
		fmt.Fprintf(&b, "\n%s: %s", uxText(s, "仓库", "Repo"), repoName)
	}
	if d := strings.TrimSpace(iss.Description); d != "" {
		fmt.Fprintf(&b, "\n\n%s", d)
	}
	prompt := b.String()

	pst := projectsStateFor(w)
	var matchedRepo *projectRepoEntry
	pst.mu.Lock()
	for _, r := range pst.Repos {
		if repoName != "" && (strings.EqualFold(r.Name, repoName) || strings.HasSuffix(r.Path, "/"+repoName)) {
			matchedRepo = r
			break
		}
	}
	if matchedRepo == nil && len(pst.Repos) > 0 {
		for _, r := range pst.Repos {
			if r.ID == pst.ActiveRepoID {
				matchedRepo = r
				break
			}
		}
		if matchedRepo == nil {
			matchedRepo = pst.Repos[0]
		}
	}
	pst.mu.Unlock()

	var sid string
	if matchedRepo != nil {
		pst.selectRepo(s, matchedRepo)
		sid = pst.openWorkspaceSessionRPC(s, matchedRepo, "")
	} else if s.Bridge != nil {
		req := protocol.SessionOpenWorkspaceInput{
			Runtime: "claude",
			Title:   new(fmt.Sprintf("#%d %s", iss.Number, iss.Title)),
		}
		if repoName != "" {
			req.Repo = &repoName
		}
		reply, err := s.Bridge.Call(context.Background(), protocol.EndpointSessionOpenWorkspace.Op(), req)
		if err == nil && len(reply.Payload) > 0 {
			var sw protocol.SessionWorkspace
			if json.Unmarshal(reply.Payload, &sw) == nil && string(sw.Id) != "" {
				sid = string(sw.Id)
			}
		}
	}
	if sid != "" {
		w.mu.Lock()
		w.SelectedSessionID = sid
		w.mu.Unlock()
	}
	pst.mu.Lock()
	if pst.DraftBySessionID == nil {
		pst.DraftBySessionID = make(map[string]string)
	}
	if sid != "" {
		pst.DraftBySessionID[sid] = prompt
	}
	pst.mu.Unlock()
	if pst.ChatDraft != nil {
		pst.ChatDraft.Set(prompt)
	}

	norm := normalizeBoardStatus(iss.Status)
	if norm == protocol.IssueStatusBacklog || norm == protocol.IssueStatusTodo {
		w.moveIssueOptimistic(s, iss.Id, norm, protocol.IssueStatusInProgress, "", true)
	}
	s.Navigate(string(shell.RouteProjects))
	s.NotifyInfo(
		uxText(s, fmt.Sprintf("已在 Projects 开启 #%d 开工会话", iss.Number), fmt.Sprintf("Started #%d in Projects", iss.Number)),
		iss.Title,
	)
}

// #016: Collapsible disclosure sections in Issue Detail Modal for Evidence, Dependencies, and Activity.
func (w *Workbench) renderIssueEvidenceCollapsible(s *shell.Shell, p components.Palette, iss *protocol.Issue) {
	if iss == nil || (iss.DeliveryEvidence == nil && iss.PullRequest == nil) {
		return
	}
	ux := getBoardUX(w)
	badge := ""
	if iss.PullRequest != nil {
		badge = fmt.Sprintf("PR #%d", iss.PullRequest.Number)
	} else if iss.DeliveryEvidence != nil && iss.DeliveryEvidence.Check != nil {
		badge = string(iss.DeliveryEvidence.Check.Status)
	}
	myui.Column().Label("issue-delivery-evidence").Style(style.Width(style.Percent(100))).Children(func() {
		parts := components.Collapsible(ux.evidenceOpen, components.CollapsibleHeader{
			Title: locales.BoardDeliveryEvidence(), Badge: badge, Icon: "diff",
		}, func() {
			myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
				if iss.PullRequest != nil {
					components.PillBadge(fmt.Sprintf("PR #%d (%s)", iss.PullRequest.Number, iss.PullRequest.State), p)
				}
				if iss.DeliveryEvidence != nil {
					if iss.DeliveryEvidence.MergedCommit != nil && *iss.DeliveryEvidence.MergedCommit != "" {
						components.PillBadge("commit "+*iss.DeliveryEvidence.MergedCommit, p)
					}
					if iss.DeliveryEvidence.Check != nil {
						components.Tag("checks: "+string(iss.DeliveryEvidence.Check.Status), checkTone(iss.DeliveryEvidence.Check.Status), p)
					}
				}
			})
		}, p)
		parts.Trigger.Label("issue-section-evidence")
	})
}

func (w *Workbench) renderIssueDependenciesCollapsible(
	s *shell.Shell, p components.Palette, board *protocol.BoardSlice,
	iss *protocol.Issue, blocksIssues, subIssues []protocol.Issue,
) {
	totalDeps := len(iss.BlockedBy) + len(blocksIssues) + len(subIssues)
	if totalDeps == 0 {
		return
	}
	ux := getBoardUX(w)
	depsSig := issueDepsSignal(ux, iss.Id, len(iss.BlockedBy) > 0)

	components.Divider(p)
	myui.Column().Label("issue-dependencies").Style(style.Width(style.Percent(100))).Children(func() {
		parts := components.Collapsible(depsSig, components.CollapsibleHeader{
			Title: locales.BoardSubIssuesDependencies(), Badge: fmt.Sprintf("%d", totalDeps), Icon: "link",
		}, func() {
			if len(iss.BlockedBy) > 0 {
				myui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
					myui.Text(locales.BoardBlockedBy()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Berry))
					for _, bid := range iss.BlockedBy {
						targetID := bid
						lbl := string(bid)
						if bIss := findIssueByID(board.Issues, bid); bIss != nil {
							lbl = fmt.Sprintf("#%d %s", bIss.Number, bIss.Title)
						}
						components.ActionButton(lbl, components.ButtonGhost, p).
							Label("dep-blockedby-" + string(targetID)).Style(style.MaxWidth(180)).
							OnClick(func() { w.selectBoardIssue(s, targetID) })
					}
				})
			}
			if len(blocksIssues) > 0 {
				myui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
					myui.Text(locales.BoardBlocks()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.WarnInk))
					for _, blk := range blocksIssues {
						targetID := blk.Id
						components.ActionButton(fmt.Sprintf("#%d", blk.Number), components.ButtonGhost, p).
							Label("dep-blocks-" + string(targetID)).OnClick(func() { w.selectBoardIssue(s, targetID) })
					}
				})
			}
			if len(subIssues) > 0 {
				myui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
					myui.Text(locales.BoardSubIssues()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
					for _, sub := range subIssues {
						targetID := sub.Id
						components.ActionButton(fmt.Sprintf("#%d", sub.Number), components.ButtonGhost, p).
							Label("dep-sub-" + string(targetID)).OnClick(func() { w.selectBoardIssue(s, targetID) })
					}
				})
			}
		}, p)
		parts.Trigger.Label("issue-section-deps")
	})
}

func issueDepsSignal(ux *boardUXState, id protocol.IssueId, defaultOpen bool) *myui.Signal[bool] {
	boardExtraMu.Lock()
	defer boardExtraMu.Unlock()
	if ux.depsSignals == nil {
		ux.depsSignals = make(map[protocol.IssueId]*myui.Signal[bool])
	}
	if sig, ok := ux.depsSignals[id]; ok && sig != nil {
		return sig
	}
	sig := myui.NewSignal(defaultOpen)
	ux.depsSignals[id] = sig
	return sig
}

func (w *Workbench) renderIssueActivityCollapsible(
	s *shell.Shell, p components.Palette, issID protocol.IssueId,
	tl *protocol.IssueTimeline, ch *protocol.Changes, localComments []boardCommentItem,
) {
	ux := getBoardUX(w)
	count := len(localComments)
	if tl != nil {
		count += len(tl.Milestones)
	}
	if ch != nil {
		count += len(ch.Files) + len(ch.Uncommitted)
	}
	myui.Column().Label("issue-activity-timeline").Style(style.Width(style.Percent(100))).Children(func() {
		parts := components.Collapsible(ux.activityOpen, components.CollapsibleHeader{
			Title: locales.BoardActivityTrajectoryComments(), Badge: fmt.Sprintf("%d", count), Icon: "log",
		}, func() {
			if tl != nil && len(tl.Milestones) > 0 {
				myui.Column().Label("issue-timeline-milestones").Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					myui.Text(locales.BoardTimeline()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
					for _, m := range tl.Milestones {
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							myui.Text(formatShortDay(m.At)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
							txt := m.Text
							if m.Who != nil && *m.Who != "" {
								txt = *m.Who + " · " + txt
							}
							myui.Text(txt).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
						})
					}
				})
			}
			if ch != nil {
				myui.Column().Label("issue-diff-panel").Style(
					style.Gap(4), style.Padding(8, 10, 8, 10), style.Radius(components.DefaultRadii.MD),
					style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Width(style.Percent(100)),
				).Children(func() {
					myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
						myui.Text(locales.BoardDiffFiles()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
						if ch.Branch != nil && *ch.Branch != "" {
							components.PillBadge(*ch.Branch, p)
						}
					})
					if len(ch.Files) == 0 && len(ch.Uncommitted) == 0 {
						myui.Text(locales.BoardNoDiffChanges()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
					} else {
						for _, cf := range ch.Files {
							myui.Row().Style(style.Gap(8), style.Justify(style.SpaceBetween)).Children(func() {
								myui.Text(cf.Path).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
								myui.Textf("+%d -%d", cf.Added, cf.Removed).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							})
						}
						for _, uc := range ch.Uncommitted {
							myui.Textf("[%s] %s", uc.Status, uc.Path).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Accent))
						}
					}
				})
			}
			if sessSlice := s.Bridge.Sessions(); sessSlice != nil {
				for _, sess := range sessSlice.Sessions {
					if sid, ok := sess.IssueId(); ok && protocol.IssueId(sid) == issID {
						myui.Row().Style(style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Gap(6),
							style.Align(style.Center), style.Radius(components.DefaultRadii.MD), style.Background(p.Side)).Children(func() {
							components.StatusDot(6, p.Water)
							myui.Textf("%s · %s (%s)", sess.Name, sess.Runtime, sess.Phase.Tag).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Ink))
						})
					}
				}
			}
			for _, cm := range localComments {
				myui.Column().Style(style.Width(style.Percent(100)), style.Padding(8, 10, 8, 10), style.Gap(2),
					style.Radius(components.DefaultRadii.MD), style.Background(p.Side)).Children(func() {
					myui.Text(cm.Author).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
					myui.Text(cm.Text).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
				})
			}
		}, p)
		parts.Trigger.Label("issue-section-activity")
	})
}

func (w *Workbench) isBoardIssueFocused(id protocol.IssueId) bool {
	if id == "" {
		return false
	}
	ex := getBoardExtra(w)
	boardExtraMu.Lock()
	focused := ex.kb.FocusedID
	boardExtraMu.Unlock()
	return focused == id
}

package board

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	biztrajectory "vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type issueDetailMode string

const (
	detailModeActive       issueDetailMode = "active"
	detailModeTodo         issueDetailMode = "todo"
	detailModeOrchestrator issueDetailMode = "orchestrator"
)

func resolveIssueDetailMode(iss protocol.Issue) issueDetailMode {
	if iss.Cron != nil && strings.TrimSpace(*iss.Cron) != "" {
		return detailModeOrchestrator
	}
	norm := normalizeBoardStatus(iss.Status)
	if (norm == protocol.IssueStatusBacklog || norm == protocol.IssueStatusTodo) &&
		len(iss.Sessions) == 0 && iss.LastRun == nil &&
		iss.Stage.State != protocol.IssueStageKindWorking &&
		iss.Stage.State != protocol.IssueStageKindAsking &&
		iss.Stage.State != protocol.IssueStageKindReviewing &&
		iss.Stage.State != protocol.IssueStageKindStuck {
		if norm == protocol.IssueStatusBacklog || iss.QueuedAt != nil || iss.Refining != nil {
			return detailModeTodo
		}
	}
	return detailModeActive
}

func (pg *Page) renderTodoDetailBannerAndTalk(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
	saveFn func(),
) {
	nowMs := time.Now().UnixMilli()
	norm := normalizeBoardStatus(iss.Status)
	isBacklog := norm == protocol.IssueStatusBacklog
	drafting := iss.Refining != nil
	drafterName := ""
	if iss.Refining != nil {
		drafterName = iss.Refining.Name
	}

	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	refineOpen := ps.refineOpen
	refineText := ps.refineText
	saveState := ps.todoSaveState
	edited := ps.todoEdited || ex.editTitle.Peek() != iss.Title || ex.editDesc.Peek() != iss.Description
	pg.extraMu.Unlock()

	talkProps := bizboard.TodoTalkCardProps{
		Drafting:    drafting,
		DrafterName: drafterName,
		Questions:   iss.Questions,
		Refined:     strings.TrimSpace(iss.Description) != "",
		CanRefine:   !drafting,
		RefineOpen:  refineOpen,
		Text:        refineText,
		OnDraft: func(words string) {
			_ = pg.RefineBoardIssue(s, iss.Id, words)
			pg.extraMu.Lock()
			pSt := ensureBoardParityLocked(ex)
			pSt.refineOpen = false
			pSt.refineText.Set("")
			pg.extraMu.Unlock()
			ex.bumpModalMeta(s)
		},
		OnCancelDraft: func() {
			pg.extraMu.Lock()
			ensureBoardParityLocked(ex).refineOpen = false
			pg.extraMu.Unlock()
			ex.bumpModalMeta(s)
		},
	}
	talkVisible := bizboard.TodoTalkVisible(isBacklog, talkProps)

	myui.Column().Label("issue-todo-detail-bar").Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
		if iss.QueuedAt != nil && *iss.QueuedAt > 0 {
			bizboard.QueuedBanner(p, bizboard.QueuedBannerProps{
				AgoText: bizboard.UnifiedShortMoment(*iss.QueuedAt, nowMs, nil),
				OnUnqueue: func() {
					pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusBacklog)
				},
			})
		}

		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8), style.Wrap(true)).Children(func() {
			bizboard.TodoTriageActions(p, bizboard.TodoTriageActionsProps{
				Backlog:     isBacklog,
				Startable:   strings.TrimSpace(iss.Title) != "",
				Drafting:    drafting,
				TalkVisible: talkVisible,
				Polish:      strings.TrimSpace(iss.Description) != "",
				OnMarkReady: func() {
					pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusTodo)
				},
				OnOpenDraft: func() {
					pg.extraMu.Lock()
					ensureBoardParityLocked(ex).refineOpen = true
					pg.extraMu.Unlock()
					ex.bumpModalMeta(s)
				},
			})
			bizboard.TodoSaveBar(p, bizboard.TodoSaveBarProps{
				Edited:  edited,
				CanSave: edited && saveState != bizboard.SaveSaving,
				State:   saveState,
				OnSave: func() {
					pg.extraMu.Lock()
					ensureBoardParityLocked(ex).todoSaveState = bizboard.SaveSaving
					pg.extraMu.Unlock()
					ex.bumpModalMeta(s)
					if saveFn != nil {
						saveFn()
					}
					pg.extraMu.Lock()
					pSt := ensureBoardParityLocked(ex)
					pSt.todoEdited = false
					pSt.todoSaveState = bizboard.SaveSaved
					pg.extraMu.Unlock()
					ex.bumpModalMeta(s)
				},
			})
		})

		if talkVisible {
			bizboard.TodoTalkCard(p, talkProps)
		}
	})
}

func (pg *Page) renderOrchestratorDetailMain(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
) {
	nowMs := time.Now().UnixMilli()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	runs := append([]protocol.Run(nil), ext.runsByIssue[iss.Id]...)
	pg.extraMu.Unlock()

	// Reverse-chronological order (newest first) for Orchestrator runs.
	slices.SortStableFunc(runs, func(a, b protocol.Run) int {
		return cmpDescInt64(a.StartedAt, b.StartedAt)
	})

	myui.Column().Label("orchestrator-issue-detail").Style(style.Width(style.Percent(100)), style.Gap(14)).Children(func() {
		if iss.Cron != nil && strings.TrimSpace(*iss.Cron) != "" {
			myui.Row().Label("orchestrator-cron-strip").Style(
				style.Width(style.Percent(100)), style.Padding(8, 12, 8, 12), style.Gap(8), style.Align(style.Center),
				style.Radius(design.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line),
			).Children(func() {
				design.Icon("clock", 13, p.Water)
				myui.Text(uxText(s, "定时编排", "Orchestrator Schedule")).Style(
					style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
				design.Tag(*iss.Cron, design.TagToneNeutral, p)
			})
		}

		if iss.DeliveryReceipt != nil {
			bizboard.DeliveryReceiptCard(p, bizboard.DeliveryReceiptCardProps{
				Receipt: *iss.DeliveryReceipt,
				OnOpenURL: func(rawURL string) {
					if pg.OnOpenMarkdownLink != nil {
						pg.OnOpenMarkdownLink(s, rawURL)
					}
				},
				OnCopy: func(text string) { pg.copyBoardText(s, text) },
				OnOpenNote: func(noteID string) {
					pg.SetSelectedIssue("")
					pg.ExitFullPageIssue(s)
					s.Navigate("/notes/" + noteID)
				},
			})
		}

		myui.Column().Label("orchestrator-runs-list").Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				myui.Text(uxText(s, "执行记录", "Runs")).Style(
					style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
				design.CountPill(fmt.Sprintf("%d", len(runs)), false, p)
			})
			if len(runs) == 0 {
				myui.Text(uxText(s, "暂无运行记录", "No runs recorded yet.")).Style(
					style.Font(design.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Faint))
				return
			}
			for _, r := range runs {
				runCopy := r
				sessID := string(runCopy.Session)
				key := sessID + ":" + runCopy.Id
				pg.extraMu.Lock()
				steps := append([]protocol.SessionEvent(nil), ensureBoardParityLocked(ex).runEventsByKey[key]...)
				pg.extraMu.Unlock()

				myui.Column().Label("orchestrator-run-"+runCopy.Id).Style(
					style.Width(style.Percent(100)), style.Padding(12), style.Gap(8),
					style.Radius(design.DefaultRadii.LG), style.Background(p.Side),
					style.BorderWidth(1), style.BorderColor(p.Line),
				).Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
						title := runCopy.Summary
						if strings.TrimSpace(title) == "" {
							title = "Run " + runCopy.Id
						}
						myui.Text(title).Style(
							style.Grow(1), style.MinWidth(0), style.Font(design.DefaultTypography.Sans),
							style.FontSize(13), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
						myui.Text(bizboard.UnifiedRunMeta(runCopy, nowMs)).Style(
							style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted), style.NoShrink(true))
						if sessID != "" {
							design.ActionButton(locales.ProjectsOpenTrajectory(), design.ButtonGhost, p).
								Label("orchestrator-run-open-" + runCopy.Id).
								OnClick(func() {
									pg.SetSelectedIssue("")
									pg.ExitFullPageIssue(s)
									s.Navigate(string(shell.RouteProjects) + "/" + sessID)
								})
						}
					})
					if len(steps) > 0 {
						biztrajectory.RunSteps(p, biztrajectory.RunStepsProps{
							Session:      sessID,
							Run:          runCopy.Id,
							Steps:        steps,
							Orchestrator: true,
							NowMs:        nowMs,
						})
					}
				})
			}
		})
	})
}

func (pg *Page) renderClosedReopenBanner(s *shell.Shell, p design.Palette, iss protocol.Issue) {
	if !isClosedIssueStatus(iss.Status) {
		return
	}
	note := issueStatusLabel(s, iss.Status) + " · read only"
	targets := []bizboard.ReopenTarget{
		{Status: string(protocol.IssueStatusTodo), Label: issueStatusLabel(s, protocol.IssueStatusTodo)},
		{Status: string(protocol.IssueStatusBacklog), Label: issueStatusLabel(s, protocol.IssueStatusBacklog)},
		{Status: string(protocol.IssueStatusInProgress), Label: issueStatusLabel(s, protocol.IssueStatusInProgress)},
	}
	issCopy := iss
	bizboard.IssueClosedBanner(p, bizboard.IssueClosedBannerProps{
		Note: note,
		Right: func() {
			bizboard.ReopenControl(p, bizboard.ReopenControlProps{
				Targets: targets,
				OnReopen: func(status string) {
					pg.RequestMoveIssueStatus(s, issCopy, protocol.IssueStatus(status))
				},
			})
		},
	})
}

package board

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/components/rich"
	biztrajectory "vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) activeSessionForIssue(s *shell.Shell, issueID protocol.IssueId) *protocol.SessionView {
	if s == nil || s.Bridge == nil {
		return nil
	}
	sessSlice := s.Bridge.Sessions()
	if sessSlice == nil {
		return nil
	}
	var fallback *protocol.SessionView
	for i := range sessSlice.Sessions {
		sess := &sessSlice.Sessions[i]
		matched := sess.Issue != nil && *sess.Issue == issueID
		if !matched {
			if sid, ok := sess.IssueId(); ok && protocol.IssueId(sid) == issueID {
				matched = true
			}
		}
		if matched {
			if sess.Phase.Tag == "working" || sess.Phase.Tag == "starting" || sess.Phase.Tag == "asking" {
				return sess
			}
			if fallback == nil {
				fallback = sess
			}
		}
	}
	return fallback
}

func hasDeliveryRecord(d *protocol.DeliveryEvidence) bool {
	return d != nil && (d.Check != nil || len(d.Reviews) > 0 || d.MergedCommit != nil && *d.MergedCommit != "")
}

func stageToneAndCopy(s *shell.Shell, iss protocol.Issue) (tone, head, line string) {
	switch iss.Stage.State {
	case protocol.IssueStageKindAsking:
		return "wheat", locales.MobileAwaitingReply(), uxText(s, "回复后助手将继续处理工单。", "Reply below so the agent can keep going.")
	case protocol.IssueStageKindReviewing:
		progress := uxText(s, "未设置验收项", "No acceptance criteria")
		if a := iss.Acceptance; a != nil && a.Total > 0 {
			progress = fmt.Sprintf(uxText(s, "已通过 %d/%d", "Passed %d/%d"), a.Passed, a.Total)
		}
		evidence := uxText(s, "未附交付记录", "No delivery evidence attached")
		switch d := iss.DeliveryEvidence; {
		case iss.PullRequest != nil:
			evidence = fmt.Sprintf("PR #%d", iss.PullRequest.Number)
		case d != nil && d.Check != nil:
			evidence = uxText(s, "检查结果 ", "Checks ") + string(d.Check.Status)
		case d != nil && d.MergedCommit != nil && *d.MergedCommit != "":
			evidence = uxText(s, "合并提交 ", "Merged commit ") + bizboard.DeliveryShortSha(*d.MergedCommit)
		case d != nil && len(d.Reviews) > 0:
			evidence = fmt.Sprintf(uxText(s, "%d 条代码评审", "Code reviews: %d"), len(d.Reviews))
		case len(iss.Attachments) > 0:
			evidence = fmt.Sprintf(uxText(s, "%d 个工单附件", "Issue attachments: %d"), len(iss.Attachments))
		}
		return "wheat", locales.SharedStatusInReview(), progress + " · " + evidence
	case protocol.IssueStageKindStuck:
		msg := uxText(s, "助手遇到问题，等待处理。", "The agent hit a blocker.")
		if iss.Stage.Stuck != nil && strings.TrimSpace(string(*iss.Stage.Stuck)) != "" {
			msg = string(*iss.Stage.Stuck)
		}
		return "berry", locales.BoardStuck(), msg
	case protocol.IssueStageKindWorking:
		return "water", locales.CommonWorking(), uxText(s, "助手正在处理这张工单。", "Agent is actively working on this issue.")
	case protocol.IssueStageKindCanceled:
		return "muted", locales.SharedStatusCanceled(), uxText(s, "如需继续，请补充说明后重新打开工单。", "Reopen with guidance if work should resume.")
	default:
		return "muted", "", ""
	}
}

func (pg *Page) renderActiveLiveAndStage(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
) {
	nowMs := time.Now().UnixMilli()
	sess := pg.activeSessionForIssue(s, iss.Id)
	sessionID := ""
	agentName := ""
	doing := ""
	if sess != nil {
		sessionID = string(sess.Id)
		agentName = sess.Name
		doing = sess.PhaseText
	}
	var sinceMs int64
	if iss.Stage.Since != nil {
		sinceMs = *iss.Stage.Since
	} else if iss.LastRun != nil {
		sinceMs = iss.LastRun.StartedAt
	}
	var mergedPRNum int64
	var mergedPRURL string
	if iss.PullRequest != nil && strings.EqualFold(string(iss.PullRequest.State), "merged") {
		mergedPRNum = iss.PullRequest.Number
		mergedPRURL = iss.PullRequest.Url
	}

	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	askBox := ps.askBox
	askText := ps.askText
	review := ex.reviews[iss.Id]
	if review != nil && review.draft != nil && bizboard.AllowsReview(iss.Stage, false) {
		askBox = "reject"
		askText = review.draft
	}
	askBusy := ps.askBusy || (review != nil && review.busy)
	pendingMove := ps.pendingMove
	pendingWords := append([]bizboard.PendingWord(nil), ps.pendingWords...)
	openedThreads := make(map[string]bool, len(ps.subagentOpened))
	maps.Copy(openedThreads, ps.subagentOpened)
	pg.extraMu.Unlock()

	hero := bizboard.LiveHeroOf(bizboard.LiveHeroInput{
		NowMs:          nowMs,
		Open:           !isClosedIssueStatus(iss.Status),
		Working:        iss.Stage.State == protocol.IssueStageKindWorking || (sess != nil && (sess.Phase.Tag == "working" || sess.Phase.Tag == "starting")),
		SinceMs:        sinceMs,
		Doing:          doing,
		AgentName:      agentName,
		MergedPRNumber: mergedPRNum,
		MergedPRURL:    mergedPRURL,
		SessionID:      sessionID,
	})
	if hero != nil {
		bizboard.LiveHeroBanner(p, bizboard.LiveHeroBannerProps{
			Hero:     *hero,
			Stage:    iss.Stage,
			TellOpen: askBox == "tell",
			OnTell: func() {
				pg.extraMu.Lock()
				pSt := ensureBoardParityLocked(ex)
				if pSt.askBox == "tell" {
					pSt.askBox = ""
				} else {
					pSt.askBox = "tell"
				}
				pg.extraMu.Unlock()
				ex.bumpModalMeta(s)
			},
			OnStop:     func() { pg.HandleIssueStageAct(s, iss, protocol.IssueActStop) },
			OnComplete: func() { pg.HandleIssueStageAct(s, iss, protocol.IssueActComplete) },
			OnOpenTrajectory: func(sid string) {
				pg.openSession(s, sid)
			},
		})
	}

	if review != nil && review.err != "" {
		design.Text(review.err, design.RoleBody, p, style.TextColor(p.Berry), style.Width(style.Fill)).Role(myui.RoleAlert)
	}
	tone, head, line := stageToneAndCopy(s, iss)
	redundantWorkingAsk := hero != nil && iss.Stage.State == protocol.IssueStageKindWorking && len(iss.Questions) == 0 && askBox == ""
	showAsk := !redundantWorkingAsk && (len(iss.Questions) > 0 ||
		iss.Stage.State == protocol.IssueStageKindAsking ||
		iss.Stage.State == protocol.IssueStageKindReviewing ||
		iss.Stage.State == protocol.IssueStageKindStuck ||
		askBox != "" ||
		len(iss.Stage.Acts) > 0)
	if showAsk && head != "" {
		bizboard.IssueAskCard(p, bizboard.IssueAskCardProps{
			RenderEvidence: func() {
				if iss.Stage.State == protocol.IssueStageKindReviewing {
					pg.renderIssueEvidenceCollapsible(s, p, &iss)
				}
			},
			Stage:     iss.Stage,
			Tone:      tone,
			Head:      head,
			Line:      line,
			SessionID: sessionID,
			Questions: iss.Questions,
			Busy:      askBusy,
			Box:       askBox,
			Text:      askText,
			OnCancelReview: func() {
				pg.extraMu.Lock()
				if current := ex.reviews[iss.Id]; current != nil && !current.busy {
					delete(ex.reviews, iss.Id)
				}
				pg.extraMu.Unlock()
				ex.bumpModalMeta(s)
			},
			OnAct: func(act protocol.IssueAct) {
				pg.HandleIssueStageAct(s, iss, act)
			},
			OnSay: func(act protocol.IssueAct, words string) {
				pg.SubmitIssueStageSay(s, iss, act, words)
			},
			OnAnswerOption: func(option string) {
				pg.SubmitIssueStageSay(s, iss, protocol.IssueActAnswer, option)
			},
			OnOpenTrajectory: func(sid string) {
				pg.openSession(s, sid)
			},
		})
	}

	if pendingMove != nil || len(pendingWords) > 0 {
		bizboard.PendingActs(p, bizboard.PendingActsProps{
			Move:  pendingMove,
			Words: pendingWords,
			OnSayAgain: func(key string) {
				pg.retryPendingWord(s, iss, key)
			},
			OnTakeBack: func(key string) {
				pg.removePendingWord(s, key)
			},
			OnRetryMove: func(_ string) {
				pg.extraMu.Lock()
				ensureBoardParityLocked(ex).pendingMove = nil
				pg.extraMu.Unlock()
				ex.bumpModalMeta(s)
			},
			OnPutBackMove: func(_ string) {
				pg.extraMu.Lock()
				ensureBoardParityLocked(ex).pendingMove = nil
				pg.extraMu.Unlock()
				ex.bumpModalMeta(s)
			},
		})
	}

	if sess != nil && sess.Subagents != nil && len(sess.Subagents.Threads) > 0 {
		biztrajectory.SubagentProgress(p, biztrajectory.SubagentProgressProps{
			Session:  string(sess.Id),
			Progress: *sess.Subagents,
			NowMs:    nowMs,
			Opened:   openedThreads,
			OnToggleThread: func(threadID string, open bool) {
				key := fmt.Sprintf("%s:%s:%s", sess.Id, sess.Subagents.Run, threadID)
				pg.extraMu.Lock()
				ensureBoardParityLocked(ex).subagentOpened[key] = open
				pg.extraMu.Unlock()
				ex.bumpModalMeta(s)
			},
		})
	}
}

func (pg *Page) renderActiveMadeAndActivity(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	board *protocol.BoardSlice,
	iss protocol.Issue,
) {
	nowMs := time.Now().UnixMilli()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ps := ensureBoardParityLocked(ex)
	ghRefs := append([]protocol.GitHubRef(nil), ext.githubByIssue[iss.Id]...)
	extraLoaded := ext.extraLoaded[iss.Id]
	runs := append([]protocol.Run(nil), ext.runsByIssue[iss.Id]...)
	rawComments := append([]protocol.IssueComment(nil), ext.rawCommentsByIssue[iss.Id]...)
	localComments := append([]boardCommentItem(nil), ex.localComments[iss.Id]...)
	tl := ex.timelineByIssue[iss.Id]
	actFilter := ps.activityFilter
	pg.extraMu.Unlock()

	// Sub-Issues Section inline in main column.
	pg.renderSubIssuesInlineSection(s, p, board, iss)

	// Made (IssueGitHubSections splitting delivery vs mention + DeliveryReceiptCard + AnswerView).
	hasMadeOrMention := len(ghRefs) > 0 || iss.DeliveryReceipt != nil || iss.Answer != nil
	if hasMadeOrMention {
		myui.Column().Label("issue-github-cards").Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
			bizboard.IssueGitHubSections(p, bizboard.IssueGitHubSectionsProps{
				Refs:    ghRefs,
				Loaded:  extraLoaded,
				Receipt: iss.DeliveryReceipt,
				Answer:  iss.Answer,
				OnOpenURL: func(rawURL string) {
					if pg.OnOpenMarkdownLink != nil {
						pg.OnOpenMarkdownLink(s, rawURL)
					}
				},
				OnCopy: func(text string) {
					pg.copyBoardText(s, text)
				},
				OnOpenNote: func(noteID string) {
					s.OpenTarget(shell.RouteNotes, noteID)
				},
				OnOpenLightbox: func(images []bizboard.DeliveryImage, idx int) {
					if idx >= 0 && idx < len(images) {
						im := images[idx]
						pg.extraMu.Lock()
						ensureBoardExtLocked(ex).lightbox = boardLightboxState{
							Open:    true,
							BlockID: im.ID,
							Src:     "/api/v1/attachment/" + im.ID,
							Caption: im.Name,
						}
						pg.extraMu.Unlock()
						ex.bumpModalMeta(s)
					}
				},
			})
		})
	}

	// UnifiedIssueActivity (milestones + comments + runs + RunSteps + @mention autocomplete + BeforeShotPicker).
	comments := rawComments
	if len(comments) == 0 && len(localComments) > 0 {
		for i, cm := range localComments {
			comments = append(comments, protocol.IssueComment{
				Id:        fmt.Sprintf("local-%d", i),
				IssueId:   iss.Id,
				Author:    protocol.ActorRef{Kind: protocol.ActorRefKindUser, Id: cm.Author},
				Body:      cm.Text,
				CreatedAt: cm.At.UnixMilli(),
			})
		}
	}

	actorNames, mentionAgents := pg.collectMentionActors(s, board)
	headSess := ""
	if sess := pg.activeSessionForIssue(s, iss.Id); sess != nil {
		headSess = string(sess.Id)
	} else if len(iss.Sessions) > 0 {
		headSess = string(iss.Sessions[len(iss.Sessions)-1])
	}

	// Only offer a file disclosure when there are changes to inspect.
	ux := pg.getUX()
	pg.extraMu.Lock()
	ch := ex.diffByIssue[iss.Id]
	draft := ex.commentDrafts[iss.Id]
	if draft == nil {
		draft = bizboard.NewCommentDraft()
		ex.commentDrafts[iss.Id] = draft
	}
	pg.extraMu.Unlock()
	diffCount := 0
	if ch != nil {
		diffCount = len(ch.Files) + len(ch.Uncommitted)
	}
	if diffCount > 0 {
		actBadge := fmt.Sprintf("%d", diffCount)
		myui.Column().Label("issue-activity-timeline").Style(style.Width(style.Percent(100))).Children(func() {
			parts := design.Collapsible(ux.activityOpen, design.CollapsibleHeader{
				Title: uxText(s, "文件变更", "Changed files"), Badge: actBadge, Icon: "diff",
			}, func() {
				if ch != nil && diffCount > 0 {
					myui.Column().Label("issue-diff-panel").Style(
						style.Gap(4), style.Padding(8, 10, 8, 10), style.Radius(design.DefaultRadii.MD),
						style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Width(style.Percent(100)),
					).Children(func() {
						for _, f := range ch.Uncommitted {
							design.Ellipsis(f.Path+" · "+f.Status, design.RoleCode, p, style.MinWidth(0))
						}
						for _, cf := range ch.Files {
							myui.Row().Style(style.Gap(8), style.Justify(style.SpaceBetween)).Children(func() {
								design.Ellipsis(cf.Path, design.RoleCode, p, style.MinWidth(0), style.Grow(1))
								myui.Textf("+%d -%d", cf.Added, cf.Removed).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
							})
						}
					})
				}
			}, p)
			parts.Trigger.Label("issue-section-activity")
		})

	}
	myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.Background(p.Line), style.MarginY(6))
	bizboard.UnifiedIssueActivity(p, bizboard.UnifiedActivityProps{
		Draft:             draft,
		Timeline:          tl,
		Comments:          comments,
		Runs:              runs,
		NowMs:             nowMs,
		Filter:            actFilter,
		HeadSessionID:     headSess,
		ActorNames:        actorNames,
		MentionAgents:     mentionAgents,
		Closed:            isClosedIssueStatus(iss.Status),
		AcceptanceEnabled: iss.AcceptanceNoteId != nil && *iss.AcceptanceNoteId != "",
		MarkdownCache:     s.Env.LayoutCache,
		Highlight:         widgets.ShikiHighlight,
		OnLinkPress: func(ev rich.VvLinkPressEvent) {
			if pg.OnOpenMarkdownLink != nil {
				pg.OnOpenMarkdownLink(s, ev.URL)
			}
		},
		OnNotePress: func(ev rich.VvNotePressEvent) {
			if ev.ID != "" {
				s.OpenTarget(shell.RouteNotes, ev.ID)
			}
		},
		OnIssuePress: func(ev rich.VvIssuePressEvent) {
			if ev.Number > 0 && board != nil {
				for _, cand := range board.Issues {
					if cand.Number == int64(ev.Number) {
						pg.SelectIssue(s, cand.Id)
						return
					}
				}
			}
		},
		OnPreviewImage: func(src, title string) {
			pg.extraMu.Lock()
			ensureBoardExtLocked(ex).lightbox = boardLightboxState{
				Open:    true,
				Src:     src,
				Caption: title,
			}
			pg.extraMu.Unlock()
			ex.bumpModalMeta(s)
		},
		RenderRunSteps: func(sessionID, runID string) {
			pg.renderInlineRunSteps(s, p, ex, sessionID, runID, iss.Cron != nil)
		},
		OnFilterChange: func(next string) {
			pg.SetActivityFilter(s, next)
		},
		OnSubmitComment: func(text string) bool {
			return nil == pg.CommentOnBoardIssue(s, iss.Id, text)
		},
		OnDeleteComment: func(commentID string) {
			if err := pg.DeleteIssueComment(s, iss.Id, commentID); err != nil {
				s.NotifyError(uxText(s, "评论删除失败", "Could not delete comment"), err)
			}
		},
		OnOpenRun: func(sessionID, _ string) {
			if sessionID != "" {
				pg.openSession(s, sessionID)
			}
		},
		OnOpenSession: func(sessionID string) {
			pg.openSession(s, sessionID)
		},
	})
}

func (pg *Page) renderSubIssuesInlineSection(s *shell.Shell, p design.Palette, board *protocol.BoardSlice, iss protocol.Issue) {
	if board == nil {
		return
	}
	var subs []protocol.Issue
	for _, other := range pg.effectiveBoardIssues(board) {
		if other.Parent != nil && *other.Parent == iss.Id {
			subs = append(subs, other)
		}
	}
	if len(subs) == 0 {
		return
	}
	myui.Column().Label("issue-sub-issues-section").Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
		myui.Textf("%s (%d)", locales.BoardSubIssues(), len(subs)).Style(
			design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
		for _, sub := range subs {
			subCopy := sub
			myui.ButtonBase().
				Label("sub-issue-row-"+string(subCopy.Id)).
				Style(
					style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Padding(6, 10, 6, 10),
					style.Gap(8), style.Align(style.Center), style.Radius(design.DefaultRadii.MD),
					style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line),
					style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer),
				).
				OnClick(func() { pg.SelectIssue(s, subCopy.Id) }).
				Children(func() {
					bizboard.StatusMark(string(normalizeBoardStatus(subCopy.Status)), 13, p)
					myui.Textf("#%d", subCopy.Number).Style(
						design.FontMono(), style.FontSize(11), style.TextColor(p.Faint), style.NoShrink(true))
					design.EllipsisText(subCopy.Title,
						style.Grow(1), style.MinWidth(0), design.FontSans(), style.FontSize(12), style.TextColor(p.Ink))
				})
		}
	})
}

func (pg *Page) renderInlineRunSteps(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	sessionID, runID string,
	orchestrator bool,
) {
	key := sessionID + ":" + runID
	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	steps := append([]protocol.SessionEvent(nil), ps.runEventsByKey[key]...)
	pg.extraMu.Unlock()

	if len(steps) == 0 {
		return
	}
	biztrajectory.RunSteps(p, biztrajectory.RunStepsProps{
		Session:      sessionID,
		Run:          runID,
		Steps:        steps,
		Orchestrator: orchestrator,
		NowMs:        time.Now().UnixMilli(),
	})
}

// LoadRunEvents fetches session events for a specific run via EndpointSessionEventList.
func (pg *Page) LoadRunEvents(s *shell.Shell, sessionID, runID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	var runPtr *string
	if runID != "" {
		r := runID
		runPtr = &r
	}
	page, err := shell.CallRPC[protocol.SessionEventPage](context.Background(), s, protocol.EndpointSessionEventList, protocol.SessionEventListInput{
		Id:  sessionID,
		Run: runPtr,
	})
	if err != nil {
		return
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ensureBoardParityLocked(ex).runEventsByKey[sessionID+":"+runID] = page.Events
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

func (pg *Page) collectMentionActors(s *shell.Shell, board *protocol.BoardSlice) (map[string]string, []bizboard.UnifiedMentionAgent) {
	names := make(map[string]string)
	var agents []bizboard.UnifiedMentionAgent
	seen := make(map[string]bool)
	add := func(id, name, duty string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		if name == "" {
			name = id
		}
		names[id] = name
		agents = append(agents, bizboard.UnifiedMentionAgent{ID: id, Name: name, Duty: duty})
	}
	if s != nil && s.Bridge != nil {
		if sessSlice := s.Bridge.Sessions(); sessSlice != nil {
			for _, sess := range sessSlice.Sessions {
				add(sess.Name, sess.Name, sess.Runtime)
			}
		}
	}
	if board != nil {
		for _, iss := range board.Issues {
			if iss.Owner != nil && iss.Owner.Kind == protocol.ActorRefKindAgent && iss.Owner.Id != "" {
				add(iss.Owner.Id, iss.Owner.Id, "agent")
			}
		}
	}
	return names, agents
}

// HandleIssueStageAct executes a stage action button from LiveHeroBanner or IssueAskCard.
func (pg *Page) HandleIssueStageAct(s *shell.Shell, iss protocol.Issue, act protocol.IssueAct) {
	ex := pg.ensureExtra()
	switch act {
	case protocol.IssueActTell:
		pg.extraMu.Lock()
		ensureBoardParityLocked(ex).askBox = "tell"
		pg.extraMu.Unlock()
		ex.bumpModalMeta(s)
	case protocol.IssueActReject:
		pg.extraMu.Lock()
		words := ""
		if current := ex.reviews[iss.Id]; current != nil && current.draft != nil {
			words = current.draft.Peek()
		}
		pg.extraMu.Unlock()
		pg.RequestChangesOnIssue(s, iss, words)
	case protocol.IssueActStop:
		pg.stopIssueSession(s, iss)
	case protocol.IssueActComplete, protocol.IssueActAcknowledge:
		if iss.Stage.State == protocol.IssueStageKindReviewing {
			pg.AcceptReviewIssue(s, iss)
		} else {
			pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusDone)
		}
	case protocol.IssueActStart, protocol.IssueActResume, protocol.IssueActCure:
		pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusInProgress)
	case protocol.IssueActClose:
		pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusCanceled)
	case protocol.IssueActReopen:
		pg.RequestMoveIssueStatus(s, iss, protocol.IssueStatusTodo)
	case protocol.IssueActAnswer:
		pg.extraMu.Lock()
		words := strings.TrimSpace(ensureBoardParityLocked(ex).askText.Peek())
		pg.extraMu.Unlock()
		if words != "" {
			pg.SubmitIssueStageSay(s, iss, protocol.IssueActAnswer, words)
		}
	}
}

// SubmitIssueStageSay dispatches answer/tell/reject/reopen text to the appropriate backend RPC.
func (pg *Page) SubmitIssueStageSay(s *shell.Shell, iss protocol.Issue, act protocol.IssueAct, words string) {
	if s == nil || s.Bridge == nil {
		return
	}
	words = strings.TrimSpace(words)
	if act == protocol.IssueActReject {
		pg.RequestChangesOnIssue(s, iss, words)
		return
	}
	ex := pg.ensureExtra()
	wordKey := fmt.Sprintf("w-%d", time.Now().UnixNano())
	if words != "" {
		pg.extraMu.Lock()
		ps := ensureBoardParityLocked(ex)
		ps.pendingWords = append(ps.pendingWords, bizboard.PendingWord{Key: wordKey, Text: words})
		pg.extraMu.Unlock()
		ex.bumpModalMeta(s)
	}

	var err error
	sess := pg.activeSessionForIssue(s, iss.Id)
	switch act {
	case protocol.IssueActAnswer:
		if sess != nil {
			_, err = s.Bridge.Call(context.Background(), protocol.EndpointSessionRespondInteraction.Op(), protocol.SessionRespondInteractionInput{
				Id:        string(sess.Id),
				RequestId: "ask",
				Answers:   map[string]protocol.SessionQuestionItemAnswer{"q1": {Text: words}},
			})
		} else {
			err = pg.CommentOnBoardIssue(s, iss.Id, words)
		}
	case protocol.IssueActTell:
		if sess != nil {
			_, err = s.Bridge.Call(context.Background(), protocol.EndpointSessionSend.Op(), protocol.SessionSendInput{
				Id:   string(sess.Id),
				Text: words,
			})
		} else {
			err = pg.CommentOnBoardIssue(s, iss.Id, words)
		}
	case protocol.IssueActReopen:
		pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusTodo)
		if words != "" {
			_ = pg.CommentOnBoardIssue(s, iss.Id, words)
		}
	}

	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	if err != nil {
		for i := range ps.pendingWords {
			if ps.pendingWords[i].Key == wordKey {
				ps.pendingWords[i].Failed = true
				ps.pendingWords[i].Reason = err.Error()
			}
		}
	} else {
		ps.askBox = ""
		ps.askText.Set("")
		ps.pendingWords = filterPendingWords(ps.pendingWords, wordKey)
	}
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

func (pg *Page) stopIssueSession(s *shell.Shell, iss protocol.Issue) {
	if s == nil || s.Bridge == nil {
		return
	}
	sess := pg.activeSessionForIssue(s, iss.Id)
	if sess == nil {
		return
	}
	if _, err := s.Bridge.Call(context.Background(), protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{
		Id: string(sess.Id),
	}); err != nil {
		s.NotifyError(locales.SharedActStop(), err)
		return
	}
	pg.ensureExtra().bumpAll(s)
}

func (pg *Page) retryPendingWord(s *shell.Shell, iss protocol.Issue, key string) {
	ex := pg.ensureExtra()
	var text string
	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	for _, w := range ps.pendingWords {
		if w.Key == key {
			text = w.Text
			break
		}
	}
	ps.pendingWords = filterPendingWords(ps.pendingWords, key)
	pg.extraMu.Unlock()
	if text != "" {
		pg.SubmitIssueStageSay(s, iss, protocol.IssueActTell, text)
	}
}

func (pg *Page) removePendingWord(s *shell.Shell, key string) {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	ps.pendingWords = filterPendingWords(ps.pendingWords, key)
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

func filterPendingWords(words []bizboard.PendingWord, removeKey string) []bizboard.PendingWord {
	out := make([]bizboard.PendingWord, 0, len(words))
	for _, w := range words {
		if w.Key != removeKey {
			out = append(out, w)
		}
	}
	return out
}

func (pg *Page) copyBoardText(s *shell.Shell, text string) {
	if text == "" {
		return
	}
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	ex.statusNotice = "Copied " + text
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

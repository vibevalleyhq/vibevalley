package board

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderIssueDetailRightRail(
	s *shell.Shell,
	p components.Palette,
	ex *boardExtraState,
	lookupIssue issueLookupFn,
	closeModal func(),
) {
	myui.Column().
		Style(
			style.Width(268),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
			style.Padding(16),
		).
		Children(func() {
			rightSV := components.ScrollContainer(p, func() {
				myui.Dynamic(func() {
					shell.TrackSeqSig(s.BoardSeq)
					s.TrackRev()
					_ = ex.modalMetaRev.Get()
					iss, board, _, _ := lookupIssue()
					if iss == nil {
						return
					}
					curID := iss.Id
					pg.extraMu.Lock()
					editPrio := ex.editPriority
					if ex.editIssueID != iss.Id {
						editPrio = iss.Priority
					}
					statusMenuOpen := ex.kb.StatusMenuOpen
					pg.extraMu.Unlock()

					var subIssues []protocol.Issue
					var blocksIssues []protocol.Issue
					for _, other := range pg.effectiveBoardIssues(board) {
						if other.Parent != nil && *other.Parent == iss.Id {
							subIssues = append(subIssues, other)
						}
						if slices.Contains(other.BlockedBy, iss.Id) {
							blocksIssues = append(blocksIssues, other)
						}
					}

					myui.Column().Style(style.Gap(14), style.Width(style.Percent(100))).Children(func() {
						// Action bar: Start in Projects (#102), Accept / Request Changes, Dispatch, Status
						normStatus := normalizeBoardStatus(iss.Status)
						myui.Row().Label("issue-review-dispatch-bar").Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
							issCopy := *iss
							components.ActionButtonWithIcon("play", uxText(s, "在 Projects 开工", "Start in Projects"), components.ButtonPrimary, p).
								Label("issue-start-projects").
								OnClick(func() {
									pg.StartIssueInProjects(s, issCopy)
								})
							if normStatus == protocol.IssueStatusInReview {
								components.ActionButton(locales.BoardAccept(), components.ButtonSecondary, p).Label("issue-accept").OnClick(func() {
									pg.AcceptReviewIssue(s, issCopy)
								})
								components.ActionButton(locales.BoardRequestChanges(), components.ButtonGhost, p).Label("issue-request-changes").OnClick(func() {
									pg.RequestChangesOnIssue(s, issCopy, ex.commentDraft.Peek())
								})
							} else if normStatus == protocol.IssueStatusTodo || normStatus == protocol.IssueStatusBacklog {
								components.ActionButton(locales.BoardDispatchToAgent(), components.ButtonSecondary, p).Label("issue-dispatch-agent").OnClick(func() {
									pg.DispatchIssueToAgent(s, issCopy)
								})
							}
							components.ActionButton(locales.BoardStatusS(), components.ButtonGhost, p).Label("todo-status").OnClick(func() {
								pg.extraMu.Lock()
								ex.kb.FocusedID = issCopy.Id
								ex.kb.StatusMenuOpen = !ex.kb.StatusMenuOpen
								pg.extraMu.Unlock()
								ex.bumpModalMeta(s)
							})
						})

						// Searchable / numbered status menu (toggled by S key or button)
						if statusMenuOpen {
							offered := OfferedStatusMoves(*iss)
							myui.Column().Label("todo-status-search").Style(
								style.Padding(8),
								style.Gap(4),
								style.Radius(components.DefaultRadii.LG),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							).Children(func() {
								myui.Text(locales.BoardPickTargetStatus1()).Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
								myui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
									for idx, stOpt := range offered {
										target := stOpt
										components.ActionButton(fmt.Sprintf("%d. %s", idx+1, issueStatusLabel(s, target)), components.ButtonSecondary, p).
											Label(fmt.Sprintf("status-opt-%d", idx+1)).
											OnClick(func() {
												pg.extraMu.Lock()
												ex.kb.StatusMenuOpen = false
												pg.extraMu.Unlock()
												pg.MoveIssueStatus(s, curID, target)
											})
									}
								})
							})
						}

						// Status Moves
						moves := iss.Moves
						if len(moves) == 0 {
							for _, col := range boardColumns[:4] {
								if col.Status != iss.Status {
									moves = append(moves, protocol.IssueMoveOption{To: col.Status, Does: protocol.IssueMoveTrack})
								}
							}
						}
						myui.Column().Style(style.Gap(6)).Children(func() {
							myui.Text(locales.BoardMoveStatus()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.Muted),
							)
							myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
								limit := min(len(moves), 3)
								for i := range limit {
									mv := moves[i]
									target := mv.To
									components.ActionButton(issueStatusLabel(s, target), components.ButtonSecondary, p).OnClick(func() {
										pg.MoveIssueStatus(s, curID, target)
									})
								}
							})
						})

						// Priority selector (instant optimistic save #053)
						myui.Column().Style(style.Gap(6)).Children(func() {
							myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								components.PriorityBars(string(editPrio), p)
								myui.Text(locales.BoardPriority()).Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
							})
							myui.Row().Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).Children(func() {
								for _, prOpt := range []protocol.Priority{protocol.PriorityUrgent, protocol.PriorityHigh, protocol.PriorityMedium, protocol.PriorityLow} {
									prVal := prOpt
									variant := components.ButtonGhost
									if editPrio == prVal {
										variant = components.ButtonSecondary
									}
									components.ActionButton(strings.ToUpper(string(prVal)), variant, p).
										Label("issue-edit-prio-" + string(prVal)).
										OnClick(func() {
											pg.SetIssuePriorityOptimistic(s, curID, prVal)
										})
								}
							})
						})

						// Owner / Tags
						if iss.AssignedAgent != nil && *iss.AssignedAgent != "" {
							myui.Column().Style(style.Gap(4)).Children(func() {
								myui.Text(locales.BoardAssignee()).Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
								myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
									components.AgentAvatar(*iss.AssignedAgent, "worker", 20, p)
									myui.Text(*iss.AssignedAgent).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(400),
										style.TextColor(p.Ink),
									)
								})
							})
						}

						if len(iss.Tags) > 0 {
							myui.Column().Style(style.Gap(4)).Children(func() {
								myui.Text(locales.BoardTags()).Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Muted))
								myui.Row().Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).Children(func() {
									for _, tg := range iss.Tags {
										ui.SoftChip(tg, p.TagNeutralBg, p.TagNeutralBorder, p.Muted, "", p.Muted)
									}
								})
							})
						}

						// Linked Body Note (open existing or create & link new Doc note)
						{
							issCopy := *iss
							if !isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
								components.ActionButtonWithIcon("notes", locales.BoardOpenBodyNote(), components.ButtonSecondary, p).
									Label("issue-body-note-open").
									OnClick(func() {
										_ = pg.OpenOrCreateIssueBodyNote(s, issCopy)
									})
							} else {
								components.ActionButtonWithIcon("notes", locales.BoardCreateBodyNote(), components.ButtonSecondary, p).
									Label("issue-body-note-create").
									OnClick(func() {
										_ = pg.OpenOrCreateIssueBodyNote(s, issCopy)
									})
							}
						}

						// Sub-issues & Dependency Links (collapsible #016)
						pg.renderIssueDependenciesCollapsible(s, p, board, iss, blocksIssues, subIssues)

						components.Divider(p)

						// Cancel / Delete issue with Undo toast over confirmation (#064)
						myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
							if normStatus != protocol.IssueStatusCanceled {
								components.ActionButton(uxText(s, "取消工单", "Cancel Issue"), components.ButtonGhost, p).
									Label("issue-cancel-btn").
									OnClick(func() {
										pg.MoveIssueStatus(s, curID, protocol.IssueStatusCanceled)
										closeModal()
									})
							}
							components.ActionButton(locales.BoardDeleteIssue(), components.ButtonGhost, p).Label("issue-delete").OnClick(func() {
								_ = pg.DeleteBoardIssue(s, curID)
							})
						})
					})
				})
			})
			rightSV.TrackScroll(s.ScrollState("board:modal:right"))
		})
}

// #016: Collapsible disclosure sections in Issue Detail Modal for Evidence, Dependencies, and Activity.
func (pg *Page) renderIssueEvidenceCollapsible(_ *shell.Shell, p components.Palette, iss *protocol.Issue) {
	if iss == nil || (iss.DeliveryEvidence == nil && iss.PullRequest == nil) {
		return
	}
	ux := pg.getUX()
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

func (pg *Page) renderIssueDependenciesCollapsible(
	s *shell.Shell, p components.Palette, board *protocol.BoardSlice,
	iss *protocol.Issue, blocksIssues, subIssues []protocol.Issue,
) {
	totalDeps := len(iss.BlockedBy) + len(blocksIssues) + len(subIssues)
	if totalDeps == 0 {
		return
	}
	depsSig := pg.issueDepsSignal(iss.Id, len(iss.BlockedBy) > 0)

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
						if bIss := FindIssueByID(board.Issues, bid); bIss != nil {
							lbl = fmt.Sprintf("#%d %s", bIss.Number, bIss.Title)
						}
						components.ActionButton(lbl, components.ButtonGhost, p).
							Label("dep-blockedby-" + string(targetID)).Style(style.MaxWidth(180)).
							OnClick(func() { pg.SelectIssue(s, targetID) })
					}
				})
			}
			if len(blocksIssues) > 0 {
				myui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
					myui.Text(locales.BoardBlocks()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.WarnInk))
					for _, blk := range blocksIssues {
						targetID := blk.Id
						components.ActionButton(fmt.Sprintf("#%d", blk.Number), components.ButtonGhost, p).
							Label("dep-blocks-" + string(targetID)).OnClick(func() { pg.SelectIssue(s, targetID) })
					}
				})
			}
			if len(subIssues) > 0 {
				myui.Row().Style(style.Gap(5), style.Wrap(true), style.Align(style.Center)).Children(func() {
					myui.Text(locales.BoardSubIssues()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
					for _, sub := range subIssues {
						targetID := sub.Id
						components.ActionButton(fmt.Sprintf("#%d", sub.Number), components.ButtonGhost, p).
							Label("dep-sub-" + string(targetID)).OnClick(func() { pg.SelectIssue(s, targetID) })
					}
				})
			}
		}, p)
		parts.Trigger.Label("issue-section-deps")
	})
}

func (pg *Page) issueDepsSignal(id protocol.IssueId, defaultOpen bool) *myui.Signal[bool] {
	ex := pg.ensureExtra()
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	ux := ensureBoardUXLocked(ex)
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

func (pg *Page) renderIssueActivityCollapsible(
	s *shell.Shell, p components.Palette, issID protocol.IssueId,
	tl *protocol.IssueTimeline, ch *protocol.Changes, localComments []boardCommentItem,
) {
	ux := pg.getUX()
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

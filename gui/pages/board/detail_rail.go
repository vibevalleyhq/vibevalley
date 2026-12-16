package board

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderIssueInspectorSide(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	lookupIssue issueLookupFn,
	closeModal func(),
) {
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
		ps := ensureBoardParityLocked(ex)
		repos := append([]protocol.RepoSummary(nil), ps.repos...)
		pg.extraMu.Unlock()

		normStatus := normalizeBoardStatus(iss.Status)
		issCopy := *iss

		myui.Column().Style(style.Gap(12), style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
			// Section 1: Single contextual primary CTA + overflow workflow split menu.
			pg.renderInspectorPrimaryAction(s, p, ex, issCopy, normStatus, closeModal)

			// Section 2: Quiet borderless-at-rest core property grid.
			myui.Column().Label("issue-core-properties").Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(2)).Children(func() {
				pg.renderInspectorStatusProperty(s, p, ex, issCopy)
				pg.renderInspectorPriorityProperty(s, p, curID, editPrio)
				pg.renderIssueRightRailCoreProperties(s, p, board, issCopy)
				pg.renderIssueRepoPickerProperty(s, p, issCopy, repos)
				pg.renderIssueRightRailDateAndTagProperties(s, p, issCopy)
			})

			design.Divider(p)

			// Section 3: Relations & Attachments (vertical zero-overlap lists).
			pg.renderIssueRelationPicker(s, p, board, issCopy)
			bizboard.AttachmentStrip(p, pg.issueAttachmentProps(s, ex, issCopy))

			// Secondary facts (Deliverable, Projects, Helper, Discusses, Lifecycle, Terminal, Delete) folded in More.
			pg.renderIssueInspectorExtendedFacts(s, p, ex, issCopy, closeModal)
		})
	})
}

func (pg *Page) renderInspectorPrimaryAction(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
	normStatus protocol.IssueStatus,
	closeModal func(),
) {
	pg.extraMu.Lock()
	review := ex.reviews[iss.Id]
	pg.extraMu.Unlock()

	moreOpen := myui.NewSignal(false)
	myui.Row().Label("issue-review-dispatch-bar").Style(style.Width(style.Percent(100)), style.Gap(4), style.Align(style.Center)).Children(func() {
		if bizboard.AllowsReview(iss.Stage, true) {
			label := locales.BoardAccept()
			busy := review != nil && review.busy
			if busy {
				label = locales.BoardSubmitting()
			}
			design.ActionButtonWithIcon("check", label, design.ButtonSecondary, p).
				Key("issue-accept").Disabled(busy || review != nil && review.draft != nil).
				Style(style.Grow(1), style.MinWidth(0)).
				OnClick(func() {
					pg.AcceptReviewIssue(s, iss)
				})
		} else {
			design.ActionButtonWithIcon("chat", projectActionLabel(iss), design.ButtonPrimary, p).
				Key("issue-start-projects").
				Style(style.Grow(1), style.MinWidth(0)).
				OnClick(func() {
					pg.StartIssueInProjects(s, iss)
				})
		}

		menu := design.Menu(moreOpen, p)
		menu.Trigger.
			Label("issue-primary-more").
			Style(
				style.Width(30),
				style.Height(30),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Radius(design.DefaultRadii.MD),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Hover)),
			).
			Children(func() {
				design.Icon("choose", 12, p.Muted)
			})
		menu.Popup(210, func() {
			if bizboard.AllowsReview(iss.Stage, false) {
				menu.Item("edit", locales.BoardRequestChanges(), "", false, func() {
					pg.RequestChangesOnIssue(s, iss, "")
				}).Label("issue-request-changes")
			} else if normStatus == protocol.IssueStatusTodo || normStatus == protocol.IssueStatusBacklog {
				menu.Item("agents", locales.BoardDispatchToAgent(), "", false, func() {
					pg.DispatchIssueToAgent(s, iss)
				}).Label("issue-dispatch-agent")
			}
			if normStatus == protocol.IssueStatusBacklog {
				menu.Item("check", uxText(s, "标记就绪", "Mark ready"), "", false, func() {
					pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusTodo)
				}).Label("todo-mark-ready")
				menu.Item("generate", uxText(s, "AI 润色", "Polish"), "", false, func() {
					pg.extraMu.Lock()
					ensureBoardParityLocked(ex).refineOpen = true
					pg.extraMu.Unlock()
					ex.bumpModalMeta(s)
				}).Label("issue-draft-toggle")
			}
			if !isSyntheticBodyNoteID(iss.Id, iss.BodyNoteId) {
				menu.Item("notes", locales.BoardOpenBodyNote(), "", false, func() {
					_ = pg.OpenOrCreateIssueBodyNote(s, iss)
				}).Label("issue-body-note-open")
			} else {
				menu.Item("notes", locales.BoardCreateBodyNote(), "", false, func() {
					_ = pg.OpenOrCreateIssueBodyNote(s, iss)
				}).Label("issue-body-note-create")
			}
			if normStatus != protocol.IssueStatusCanceled {
				menu.Separator()
				menu.Item("close", uxText(s, "取消工单", "Cancel Issue"), "", true, func() {
					pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusCanceled)
					closeModal()
				}).Label("issue-cancel-btn")
			}
		}, myui.Placement{Side: myui.SideBottom, Align: style.End})
	})
}

func (pg *Page) renderInspectorStatusProperty(
	s *shell.Shell,
	p design.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
) {
	bizboard.Property(p, bizboard.PropertyProps{
		Label: uxText(s, "状态", "Status"),
		Icon:  "issues",
		Inset: true,
		Value: func() {
			trigger := myui.ButtonBase().
				Label("todo-status").
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.MinWidth(0),
					style.MinHeight(28),
					style.PaddingX(6),
					style.PaddingY(4),
					style.Gap(6),
					style.Align(style.Center),
					style.Justify(style.Start),
					style.Radius(design.DefaultRadii.MD),
					style.Background(style.Transparent),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() {
					next := !ex.statusMenuOpenSig.Peek()
					pg.extraMu.Lock()
					ex.kb.FocusedID = iss.Id
					ex.kb.StatusMenuOpen = next
					pg.extraMu.Unlock()
					ex.statusMenuOpenSig.Set(next)
				}).
				Children(func() {
					bizboard.StatusMark(string(normalizeBoardStatus(iss.Status)), 13, p)
					design.Ellipsis(issueStatusLabel(s, iss.Status), design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.FontSize(12))
					design.Text("S", design.RoleCaption, p, style.TextColor(p.Faint))
				})

			statusPlace := myui.Placement{Side: myui.SideBottom, Align: style.End}
			design.Popover(trigger, ex.statusMenuOpenSig, design.PopoverOptions{Width: 224, Placement: &statusPlace}, func() {
				offered := OfferedStatusMoves(iss)
				selectStatus := func(target protocol.IssueStatus) {
					if !ex.statusMenuOpenSig.Peek() {
						return
					}
					pg.extraMu.Lock()
					ex.kb.StatusMenuOpen = false
					pg.extraMu.Unlock()
					ex.statusMenuOpenSig.Set(false)
					pg.RequestMoveIssueStatus(s, iss, target)
				}
				// The popover is mounted outside the board's keyboard event subtree.
				myui.Column().Label("todo-status-search").Focusable().AutoFocus(myui.FocusOptions{PreventScroll: true}).
					OnKey(func(ev myui.KeyEvent) bool {
						key := mapBoardKeyEvent(ev)
						if ev.Mods != 0 || len(key) != 1 || key[0] < '1' || int(key[0]-'1') >= len(offered) {
							return false
						}
						selectStatus(offered[key[0]-'1'])
						return true
					}).Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
					design.Text(locales.BoardPickTargetStatus1(), design.RoleCaption, p, style.PaddingX(6), style.PaddingBottom(2))
					for idx, stOpt := range offered {
						target := stOpt
						num := idx + 1
						myui.ButtonBase().
							Label(fmt.Sprintf("status-opt-%d", num)).
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(28),
								style.PaddingX(8),
								style.Gap(8),
								style.Align(style.Center),
								style.Justify(style.Start),
								style.Radius(design.DefaultRadii.MD),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() { selectStatus(target) }).
							Children(func() {
								if normalizeBoardStatus(target) == normalizeBoardStatus(iss.Status) {
									design.Icon("check", 13, p.Accent)
								} else {
									bizboard.StatusMark(string(normalizeBoardStatus(target)), 13, p)
								}
								design.Ellipsis(issueStatusLabel(s, target), design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.FontSize(12))
								design.Text(fmt.Sprintf("%d", num), design.RoleCaption, p, style.TextColor(p.Faint))
							})
					}
				})
			}, p)
		},
	})
}

func (pg *Page) renderInspectorPriorityProperty(
	s *shell.Shell,
	p design.Palette,
	curID protocol.IssueId,
	editPrio protocol.Priority,
) {
	open := myui.NewSignal(false)
	bizboard.Property(p, bizboard.PropertyProps{
		Label: locales.BoardPriority(),
		Icon:  "bolt",
		Inset: true,
		Value: func() {
			trigger := myui.ButtonBase().
				Label("issue-priority-trigger").
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.MinWidth(0),
					style.MinHeight(28),
					style.PaddingX(6),
					style.PaddingY(4),
					style.Gap(6),
					style.Align(style.Center),
					style.Justify(style.Start),
					style.Radius(design.DefaultRadii.MD),
					style.Background(style.Transparent),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() { open.Set(!open.Peek()) }).
				Children(func() {
					design.PriorityBars(string(editPrio), p)
					design.Ellipsis(prioLabel(editPrio), design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.FontSize(12))
				})

			place := myui.Placement{Side: myui.SideBottom, Align: style.End}
			design.Popover(trigger, open, design.PopoverOptions{Width: 196, Placement: &place}, func() {
				myui.Column().Label("issue-priority-popover").Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
					for _, prOpt := range []protocol.Priority{protocol.PriorityUrgent, protocol.PriorityHigh, protocol.PriorityMedium, protocol.PriorityLow} {
						prVal := prOpt
						active := editPrio == prVal
						bg := style.Transparent
						if active {
							bg = p.Selected
						}
						myui.ButtonBase().
							Label("issue-edit-prio-"+string(prVal)).
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(28),
								style.PaddingX(8),
								style.Gap(8),
								style.Align(style.Center),
								style.Justify(style.Start),
								style.Radius(design.DefaultRadii.MD),
								style.Background(bg),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								open.Set(false)
								pg.SetIssuePriorityOptimistic(s, curID, prVal)
							}).
							Children(func() {
								design.PriorityBars(string(prVal), p)
								design.Ellipsis(prioLabel(prVal), design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.FontSize(12))
								if active {
									design.Icon("check", 12, p.Accent)
								}
							})
					}
				})
			}, p)
		},
	})
}

// #016: Collapsible disclosure sections in Issue Detail Modal for Evidence, Dependencies, and Activity.
func (pg *Page) renderIssueEvidenceCollapsible(s *shell.Shell, p design.Palette, iss *protocol.Issue) {
	if iss == nil || (iss.PullRequest == nil && !hasDeliveryRecord(iss.DeliveryEvidence)) {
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
		parts := design.Collapsible(ux.evidenceOpen, design.CollapsibleHeader{
			Title: locales.BoardDeliveryEvidence(), Badge: badge, Icon: "diff",
		}, func() {
			myui.Column().Style(style.Gap(8), style.Width(style.Percent(100))).Children(func() {
				myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
					if iss.PullRequest != nil {
						pr := iss.PullRequest
						title := fmt.Sprintf("PR #%d (%s)", pr.Number, pr.State)
						if pr.Url != "" && pg.OnOpenMarkdownLink != nil {
							design.ActionButtonWithIcon("link", title, design.ButtonSecondary, p).Label("issue-open-evidence-pr").OnClick(func() { pg.OnOpenMarkdownLink(s, pr.Url) })
						} else {
							design.Tag(title, design.TagToneNeutral, p)
						}
					}
					if iss.DeliveryEvidence != nil {
						for _, review := range iss.DeliveryEvidence.Reviews {
							design.Tag(uxText(s, "评审 ", "Review ")+bizboard.DeliveryShortSha(review.Revision.Tree), design.TagToneNeutral, p)
						}
						if iss.DeliveryEvidence.MergedCommit != nil && *iss.DeliveryEvidence.MergedCommit != "" {
							design.Tag("commit "+*iss.DeliveryEvidence.MergedCommit, design.TagToneNeutral, p)
						}
						if iss.DeliveryEvidence.Check != nil {
							design.Tag("checks: "+string(iss.DeliveryEvidence.Check.Status), checkTone(iss.DeliveryEvidence.Check.Status), p)
						}
					}
				})
			})
		}, p)
		parts.Trigger.Label("issue-section-evidence")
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
	s *shell.Shell, p design.Palette, issID protocol.IssueId,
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
		parts := design.Collapsible(ux.activityOpen, design.CollapsibleHeader{
			Title: locales.BoardActivityTrajectoryComments(), Badge: fmt.Sprintf("%d", count), Icon: "log",
		}, func() {
			if tl != nil && len(tl.Milestones) > 0 {
				myui.Column().Label("issue-timeline-milestones").Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					myui.Text(locales.BoardTimeline()).Style(design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted))
					for _, m := range tl.Milestones {
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							myui.Text(formatShortDay(m.At)).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Faint))
							txt := m.Text
							if m.Who != nil && *m.Who != "" {
								txt = *m.Who + " · " + txt
							}
							myui.Text(txt).Style(design.FontSans(), style.FontSize(12), style.TextColor(p.Ink))
						})
					}
				})
			}
			if ch != nil {
				myui.Column().Label("issue-diff-panel").Style(
					style.Gap(4), style.Padding(8, 10, 8, 10), style.Radius(design.DefaultRadii.MD),
					style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Width(style.Percent(100)),
				).Children(func() {
					myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
						myui.Text(locales.BoardDiffFiles()).Style(design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted))
						if ch.Branch != nil && *ch.Branch != "" {
							design.Tag(*ch.Branch, design.TagToneNeutral, p)
						}
					})
					if len(ch.Files) == 0 && len(ch.Uncommitted) == 0 {
						myui.Text(locales.BoardNoDiffChanges()).Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Faint))
					} else {
						for _, cf := range ch.Files {
							myui.Row().Style(style.Gap(8), style.Justify(style.SpaceBetween)).Children(func() {
								myui.Text(cf.Path).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Ink))
								myui.Textf("+%d -%d", cf.Added, cf.Removed).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
							})
						}
						for _, uc := range ch.Uncommitted {
							myui.Textf("[%s] %s", uc.Status, uc.Path).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Accent))
						}
					}
				})
			}
			if sessSlice := s.Bridge.Sessions(); sessSlice != nil {
				for _, sess := range sessSlice.Sessions {
					if sid, ok := sess.IssueId(); ok && protocol.IssueId(sid) == issID {
						myui.Row().Style(style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Gap(6),
							style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Background(p.Side)).Children(func() {
							design.StatusDot(6, p.Water)
							myui.Textf("%s · %s (%s)", sess.Name, sess.Runtime, sess.Phase.Tag).Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Ink))
						})
					}
				}
			}
			pg.renderIssueActivityFeedPanel(s, p, pg.ensureExtra(), issID, localComments)
		}, p)
		parts.Trigger.Label("issue-section-activity")
	})
}

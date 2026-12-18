package board

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blockeditor"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderIssueInspectorSide(
	s *shell.Shell,
	p design.Palette,
	ex *boardUIState,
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
				pg.renderInspectorPriorityProperty(s, p, curID, iss.Priority)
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
	ex *boardUIState,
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
		menu.Popup(design.MenuWidthStandard, func() {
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
				menu.Item("check", s.Text("标记就绪", "Mark ready"), "", false, func() {
					pg.MoveIssueStatus(s, iss.Id, protocol.IssueStatusTodo)
				}).Label("todo-mark-ready")
				menu.Item("add", s.Text("补充描述", "Add context"), "", false, func() {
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
				menu.Item("close", s.Text("取消工单", "Cancel Issue"), "", true, func() {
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
	ex *boardUIState,
	iss protocol.Issue,
) {
	bizboard.Property(p, bizboard.PropertyProps{
		Label: s.Text("状态", "Status"),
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
							design.Tag(s.Text("评审 ", "Review ")+bizboard.DeliveryShortSha(review.Revision.Tree), design.TagToneNeutral, p)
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
	ex := pg.boardState()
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
			pg.renderIssueActivityFeedPanel(s, p, pg.boardState(), issID, localComments)
		}, p)
		parts.Trigger.Label("issue-section-activity")
	})
}

func (pg *Page) renderIssueInspectorExtendedFacts(
	s *shell.Shell,
	p design.Palette,
	ex *boardUIState,
	iss protocol.Issue,
	closeModal func(),
) {
	nowMs := time.Now().UnixMilli()
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ps := ensureBoardParityLocked(ex)
	repos := append([]protocol.RepoSummary(nil), ps.repos...)
	backlinks := append([]protocol.EntityLink(nil), ps.backlinksByIssue[iss.Id]...)
	runs := append([]protocol.Run(nil), ext.runsByIssue[iss.Id]...)
	pg.extraMu.Unlock()

	sess := pg.activeSessionForIssue(s, iss.Id)
	cwd := pg.resolveIssueCwd(iss, sess, repos)

	// Secondary facts folded cleanly behind SheetMore so the default right rail fits without clutter.
	bizboard.SheetMore(p, func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4)).Children(func() {
			renderIssueDeliverProperty(pg, s, p, iss)
			renderIssueProjectsProperty(s, p, iss.Projects)
			renderIssueHelperProperty(s, p, sess)
			renderIssueBacklinksProperty(s, p, backlinks)
			renderIssueLifecycleTimestamps(p, iss, nowMs)
			renderIssueRuntimeFacts(pg, s, p, iss, sess, runs, cwd, nowMs)
			renderIssueResolvedFindingsProperty(p, iss.Findings)
			renderIssueInspectorFooterActions(pg, s, p, iss, cwd, closeModal)
		})
	})
}

func renderIssueDeliverProperty(pg *Page, s *shell.Shell, p design.Palette, iss protocol.Issue) {
	deliverVal := iss.Deliver
	if deliverVal == "" {
		deliverVal = protocol.DeliverableChange
	}
	bizboard.IssueDeliverProperty(p, bizboard.IssueDeliverPropertyProps{
		Value:    deliverVal,
		Disabled: isClosedIssueStatus(iss.Status),
		OnSetDelivery: func(next protocol.Deliverable) {
			_ = pg.UpdateIssueDeliverable(s, iss.Id, next)
		},
	})
}

func renderIssueProjectsProperty(s *shell.Shell, p design.Palette, projects []string) {
	if len(projects) == 0 {
		return
	}
	bizboard.Property(p, bizboard.PropertyProps{
		Label:      s.Text("关联项目", "Projects"),
		Icon:       "repos",
		AlignStart: true,
		Value: func() {
			myui.Row().Label("issue-extra-projects").Style(style.Wrap(true), style.Gap(4)).Children(func() {
				for _, proj := range projects {
					design.Tag(proj, design.TagToneNeutral, p)
				}
			})
		},
	})
}

func renderIssueHelperProperty(s *shell.Shell, p design.Palette, sess *protocol.SessionView) {
	if sess == nil {
		return
	}
	helperName := sess.Name
	modelName := strings.TrimSpace(sess.Runtime)
	if helperName == "" && modelName == "" {
		return
	}
	bizboard.Property(p, bizboard.PropertyProps{
		Label: s.Text("助手", "Helper"),
		Icon:  "agents",
		Value: func() {
			myui.Row().Label("issue-helper-prop").Style(style.Align(style.Center), style.Gap(6), style.Wrap(true)).Children(func() {
				if helperName != "" {
					design.StatusDot(6, p.Leaf)
					design.Text(helperName, design.RoleMuted, p, style.TextColor(p.Ink))
				}
				if modelName != "" {
					design.Tag(modelName, design.TagToneNeutral, p)
				}
			})
		},
	})
}

func renderIssueBacklinksProperty(s *shell.Shell, p design.Palette, backlinks []protocol.EntityLink) {
	if len(backlinks) == 0 {
		return
	}
	bizboard.Property(p, bizboard.PropertyProps{
		Label:      s.Text("讨论", "Discusses"),
		Icon:       "chat",
		AlignStart: true,
		Value: func() {
			myui.Column().Label("issue-discusses-links").Style(style.Gap(2), style.Width(style.Percent(100))).Children(func() {
				for _, lnk := range backlinks {
					renderIssueBacklinkButton(s, p, lnk)
				}
			})
		},
	})
}

func renderIssueBacklinkButton(s *shell.Shell, p design.Palette, cur protocol.EntityLink) {
	lbl := cur.SourceId
	if cur.Title != nil && strings.TrimSpace(*cur.Title) != "" {
		lbl = strings.TrimSpace(*cur.Title)
	}
	design.ActionButton(lbl, design.ButtonGhost, p).
		Label("issue-backlink-" + cur.ID).
		OnClick(func() {
			if cur.SourceKind == protocol.EntityKindNote {
				s.OpenTarget(shell.RouteNotes, cur.SourceId)
			} else {
				s.OpenTarget(shell.RouteChannels, cur.SourceId)
			}
		})
}

func renderIssueLifecycleTimestamps(p design.Palette, iss protocol.Issue, nowMs int64) {
	if iss.CreatedAt > 0 {
		inspectorMonoProp(p, "Opened", bizboard.UnifiedShortMoment(iss.CreatedAt, nowMs, nil))
	}
	if iss.LastRun != nil && iss.LastRun.StartedAt > 0 {
		inspectorMonoProp(p, "Started", bizboard.UnifiedShortMoment(iss.LastRun.StartedAt, nowMs, nil))
	}
	if iss.Stage.State == protocol.IssueStageKindAsking && iss.Stage.Since != nil && *iss.Stage.Since > 0 {
		inspectorMonoProp(p, "Waiting", bizboard.UnifiedShortMoment(*iss.Stage.Since, nowMs, nil))
	}
	if iss.DeliveryEvidence != nil && iss.DeliveryEvidence.MergedCommit != nil && *iss.DeliveryEvidence.MergedCommit != "" {
		inspectorMonoProp(p, "Merged", bizboard.DeliveryShortSha(*iss.DeliveryEvidence.MergedCommit))
	}
	if iss.ReviewedAt != nil && *iss.ReviewedAt > 0 {
		inspectorMonoProp(p, "Reviewed", bizboard.UnifiedShortMoment(*iss.ReviewedAt, nowMs, nil))
	}
	if iss.ClosedAt != nil && *iss.ClosedAt > 0 {
		inspectorMonoProp(p, "Closed", bizboard.UnifiedShortMoment(*iss.ClosedAt, nowMs, nil))
	}
}

func renderIssueRuntimeFacts(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	iss protocol.Issue,
	sess *protocol.SessionView,
	runs []protocol.Run,
	cwd string,
	nowMs int64,
) {
	if len(iss.Assignments) > 0 {
		crew := make([]string, 0, len(iss.Assignments))
		for _, a := range iss.Assignments {
			crew = append(crew, a.Agent)
		}
		inspectorMonoProp(p, "Crew", strings.Join(crew, ", "))
	}
	if sess != nil && sess.Profile != nil && *sess.Profile != "" {
		inspectorMonoProp(p, "Profile", *sess.Profile)
	}
	if cwd != "" {
		bizboard.Property(p, bizboard.PropertyProps{
			Label: "Cwd",
			Icon:  "folder",
			Value: func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(4), style.MinWidth(0)).Children(func() {
					design.Ellipsis(cwd, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.FontSize(10), style.TextColor(p.Muted))
					design.IconButton("copy", "Copy cwd", false, p).Label("issue-copy-cwd").OnClick(func() {
						pg.copyBoardText(s, cwd)
					})
				})
			},
		})
	}
	if took := formatIssueTook(runs, sess, nowMs); took != "" {
		inspectorMonoProp(p, "Took", took)
	}
}

func renderIssueResolvedFindingsProperty(p design.Palette, findings []protocol.Finding) {
	var resolved []protocol.Finding
	for _, f := range findings {
		if f.Resolved {
			resolved = append(resolved, f)
		}
	}
	if len(resolved) == 0 {
		return
	}
	bizboard.Property(p, bizboard.PropertyProps{
		Label:      "Resolved",
		Icon:       "check",
		AlignStart: true,
		Value: func() {
			myui.Column().Label("issue-resolved-findings").Style(style.Gap(4)).Children(func() {
				for _, rf := range resolved {
					myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
						design.Icon("check", 11, p.Leaf)
						design.Text(rf.Text, design.RoleCaption, p, style.TextColor(p.Muted))
					})
				}
			})
		},
	})
}

func renderIssueInspectorFooterActions(pg *Page, s *shell.Shell, p design.Palette, iss protocol.Issue, cwd string, closeModal func()) {
	if cwd != "" || s.OnOpenTerminal != nil {
		design.ActionButtonWithIcon("terminal", s.Text("打开工作区终端", "Open Workspace Terminal"), design.ButtonGhost, p).
			Label("issue-open-terminal").
			Style(style.Width(style.Percent(100)), style.Justify(style.Start)).
			OnClick(func() {
				if s != nil && s.OnOpenTerminal != nil {
					s.OnOpenTerminal(cwd)
				}
			})
	}
	design.ActionButtonWithIcon("delete", locales.BoardDeleteIssue(), design.ButtonGhost, p).
		Label("issue-delete").
		Style(style.Width(style.Percent(100)), style.Justify(style.Start)).
		OnClick(func() {
			_ = pg.PreviewDeleteIssue(s, iss)
			if closeModal != nil {
				closeModal()
			}
		})
}

func (pg *Page) renderIssueRepoPickerProperty(
	s *shell.Shell,
	p design.Palette,
	iss protocol.Issue,
	repos []protocol.RepoSummary,
) {
	open := myui.NewSignal(false)
	curRepo := ""
	if iss.Repo != nil {
		curRepo = strings.TrimSpace(*iss.Repo)
	}
	bizboard.Property(p, bizboard.PropertyProps{
		Label: s.Text("仓库", "Repo"),
		Icon:  "repos",
		Inset: true,
		Value: func() {
			trigger := myui.ButtonBase().
				Label("issue-repo-picker").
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
					next := !open.Peek()
					open.Set(next)
					if next && len(repos) == 0 {
						pg.LoadBoardRepos(s)
					}
				}).
				Children(func() {
					if curRepo != "" {
						design.Ellipsis(curRepo, design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.FontSize(12))
					} else {
						design.Ellipsis(s.Text("未绑定", "None"), design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Faint))
					}
				})

			place := myui.Placement{Side: myui.SideBottom, Align: style.End}
			design.Popover(trigger, open, design.PopoverOptions{Width: 224, Placement: &place}, func() {
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
					for _, r := range repos {
						rName := r.Name
						active := rName == curRepo
						bg := style.Transparent
						if active {
							bg = p.Selected
						}
						myui.ButtonBase().
							Label("issue-repo-opt-"+rName).
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(28),
								style.PaddingX(8),
								style.Gap(6),
								style.Align(style.Center),
								style.Justify(style.Start),
								style.Radius(design.DefaultRadii.MD),
								style.Background(bg),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								open.Set(false)
								_ = pg.UpdateIssueRepo(s, iss.Id, rName)
							}).
							Children(func() {
								design.Icon("repos", 12, p.Muted)
								design.Ellipsis(rName, design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.FontSize(12))
								if active {
									design.Icon("check", 12, p.Accent)
								}
							})
					}
					design.ActionButtonWithIcon("refresh", s.Text("刷新仓库", "Refresh repos"), design.ButtonGhost, p).
						Label("issue-repo-refresh").
						Style(style.Width(style.Percent(100)), style.Justify(style.Start), style.Height(26)).
						OnClick(func() { pg.LoadBoardRepos(s) })
				})
			}, p)
		},
	})
}

func inspectorMonoProp(p design.Palette, label, val string) {
	bizboard.Property(p, bizboard.PropertyProps{
		Label: label,
		Value: func() {
			design.Ellipsis(val, design.RoleCode, p, style.FontSize(11), style.TextColor(p.Muted)).Label("prop-val-" + strings.ToLower(label))
		},
	})
}

func (pg *Page) resolveIssueCwd(iss protocol.Issue, sess *protocol.SessionView, repos []protocol.RepoSummary) string {
	if sess != nil && sess.Cwd != nil && strings.TrimSpace(*sess.Cwd) != "" {
		return strings.TrimSpace(*sess.Cwd)
	}
	if iss.Repo != nil && *iss.Repo != "" {
		for _, r := range repos {
			if r.Name == *iss.Repo && strings.TrimSpace(r.Path) != "" {
				return strings.TrimSpace(r.Path)
			}
		}
		return *iss.Repo
	}
	return ""
}

func formatIssueTook(runs []protocol.Run, sess *protocol.SessionView, nowMs int64) string {
	var totalMs int64
	var totalCny float64
	var totalTok int64
	for _, r := range runs {
		end := nowMs
		if r.EndedAt != nil {
			end = *r.EndedAt
		}
		if end > r.StartedAt {
			totalMs += end - r.StartedAt
		}
		if r.Spent != nil {
			if r.Spent.Cny != nil {
				totalCny += r.Spent.Cny.Get()
			}
			totalTok += r.Spent.Tokens
		}
	}
	if sess != nil && sess.Spent != nil && len(runs) == 0 {
		if sess.Spent.Cny != nil {
			totalCny = sess.Spent.Cny.Get()
		}
		totalTok = sess.Spent.Tokens
	}
	if len(runs) == 0 && totalCny == 0 && totalTok == 0 {
		return ""
	}
	var parts []string
	if len(runs) > 0 {
		parts = append(parts, fmt.Sprintf("%d runs", len(runs)))
	}
	if totalMs > 0 {
		parts = append(parts, bizboard.UnifiedTookText(totalMs))
	}
	if totalCny > 0 {
		parts = append(parts, fmt.Sprintf("¥%.2f", totalCny))
	}
	if totalTok > 0 {
		parts = append(parts, fmt.Sprintf("%d tok", totalTok))
	}
	return strings.Join(parts, " · ")
}

// UpdateIssueDeliverable persists iss.Deliver via EndpointIssueUpdate.
func (pg *Page) UpdateIssueDeliverable(s *shell.Shell, id protocol.IssueId, next protocol.Deliverable) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	d := next
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
		Id:      string(id),
		Deliver: &d,
	})
	pg.boardState().bumpAll(s)
	return err
}

// UpdateIssueRepo persists iss.Repo via EndpointIssueUpdate.
func (pg *Page) UpdateIssueRepo(s *shell.Shell, id protocol.IssueId, repo string) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	r := strings.TrimSpace(repo)
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueUpdate.Op(), protocol.IssueUpdateInput{
		Id:   string(id),
		Repo: &r,
	})
	pg.boardState().bumpAll(s)
	return err
}

// LoadBoardRepos fetches available repos via EndpointRepoList.
func (pg *Page) LoadBoardRepos(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	var repos []protocol.RepoSummary
	var err error
	if s.Store != nil && s.Store.Catalog != nil {
		repos, err = s.Store.Catalog.LoadRepos(context.Background())
	} else {
		repos, err = shell.CallServer[[]protocol.RepoSummary](context.Background(), s, protocol.EndpointRepoList, struct{}{})
	}
	if err != nil {
		return
	}
	ex := pg.boardState()
	pg.extraMu.Lock()
	ps := ensureBoardParityLocked(ex)
	ps.repos = repos
	ps.reposLoaded = true
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

// CreateBoardRepo creates a new repo via EndpointRepoCreate and reloads the repo list.
func (pg *Page) CreateBoardRepo(s *shell.Shell, name string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(name) == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRepoCreate.Op(), protocol.NewRepo{Name: strings.TrimSpace(name)})
	if err == nil {
		if s.Store != nil && s.Store.Catalog != nil {
			s.Store.Catalog.Invalidate(state.CatalogRepos)
		}
		pg.LoadBoardRepos(s)
	}
	return err
}

// MountBoardRepo mounts an existing local repo path via EndpointRepoMount and reloads the repo list.
func (pg *Page) MountBoardRepo(s *shell.Shell, path string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(path) == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRepoMount.Op(), protocol.MountRepo{Path: strings.TrimSpace(path)})
	if err == nil {
		pg.LoadBoardRepos(s)
	}
	return err
}

// LoadIssueBacklinks fetches channel/note backlinks for issueID via EndpointNoteLinkList.
func (pg *Page) LoadIssueBacklinks(s *shell.Shell, issueID protocol.IssueId) {
	if s == nil || s.Bridge == nil || issueID == "" {
		return
	}
	res, err := shell.CallServer[protocol.EntityLinkListResult](context.Background(), s, protocol.EndpointNoteLinkList, protocol.EntityLinkListRequest{
		EntityKind: protocol.EntityKindIssue,
		EntityId:   string(issueID),
	})
	if err != nil {
		return
	}
	ex := pg.boardState()
	pg.extraMu.Lock()
	ensureBoardParityLocked(ex).backlinksByIssue[issueID] = res.Backlinks
	pg.extraMu.Unlock()
	ex.bumpModalMeta(s)
}

func (pg *Page) collectOwnerOptions(s *shell.Shell, board *protocol.BoardSlice) []bizboard.OwnerOption {
	seen := make(map[string]struct{})
	opts := []bizboard.OwnerOption{
		{
			Ref:          protocol.ActorRef{Kind: protocol.ActorRefKindUser, Id: "user"},
			Name:         locales.CommonYou(),
			RuntimeLabel: "human",
			Ready:        true,
		},
	}
	seen["human:user"] = struct{}{}

	addAgent := func(id string, ready bool, rt string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		key := "agent:" + id
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		opts = append(opts, bizboard.OwnerOption{
			Ref:          protocol.ActorRef{Kind: protocol.ActorRefKindAgent, Id: id},
			Name:         id,
			RuntimeLabel: rt,
			Ready:        ready,
		})
	}

	if board != nil {
		for _, iss := range board.Issues {
			if iss.Owner != nil && iss.Owner.Kind == protocol.ActorRefKindAgent {
				addAgent(iss.Owner.Id, true, "agent")
			}
		}
	}
	if s != nil && s.Bridge != nil {
		if sessSlice := s.Bridge.Sessions(); sessSlice != nil {
			for _, sess := range sessSlice.Sessions {
				addAgent(sess.Name, true, string(sess.Runtime))
			}
		}
	}
	return opts
}

func (pg *Page) renderIssueRightRailCoreProperties(
	s *shell.Shell,
	p design.Palette,
	board *protocol.BoardSlice,
	iss protocol.Issue,
) {
	// OwnerPicker
	bizboard.OwnerPicker(p, bizboard.OwnerPickerProps{
		Current: iss.Owner,
		Options: pg.collectOwnerOptions(s, board),
		OnSelect: func(next *protocol.ActorRef) {
			if err := pg.UpdateIssueOwner(s, iss.Id, next); err != nil {
				s.NotifyError(s.Text("属性更新失败", "Property update failed"), err)
			}
		},
	})
}

func (pg *Page) renderIssueRightRailDateAndTagProperties(
	s *shell.Shell,
	p design.Palette,
	iss protocol.Issue,
) {
	// DatePropertyEditor (StartAt & DueAt)
	var startPtr, duePtr *int64
	if iss.StartAt != nil && int64(*iss.StartAt) > 0 {
		v := int64(*iss.StartAt)
		startPtr = &v
	}
	if iss.DueAt != nil && int64(*iss.DueAt) > 0 {
		v := int64(*iss.DueAt)
		duePtr = &v
	}
	bizboard.DatePropertyEditor(p, bizboard.DatePropertyEditorProps{
		Label: s.Text("开始日期", "Start"),
		Value: startPtr, MaxDay: duePtr,
		TestIDPrefix: "issue-start",
		OnChange: func(next *int64) {
			if err := pg.UpdateIssueDates(s, iss.Id, next, nil, true, false); err != nil {
				s.NotifyError(s.Text("属性更新失败", "Property update failed"), err)
			}
		},
	})
	bizboard.DatePropertyEditor(p, bizboard.DatePropertyEditorProps{
		Label: s.Text("截止日期", "Due"),
		Value: duePtr, MinDay: startPtr,
		TestIDPrefix: "issue-due",
		OnChange: func(next *int64) {
			if err := pg.UpdateIssueDates(s, iss.Id, nil, next, false, true); err != nil {
				s.NotifyError(s.Text("属性更新失败", "Property update failed"), err)
			}
		},
	})

	// TagEditor
	bizboard.TagEditor(p, bizboard.TagEditorProps{
		Tags:        iss.Tags,
		Placeholder: s.Text("添加标签...", "Add tag..."),
		OnAdd: func(tag string) {
			if err := pg.AddIssueTag(s, iss, tag); err != nil {
				s.NotifyError(s.Text("属性更新失败", "Property update failed"), err)
			}
		},
		OnRemove: func(tag string) {
			if err := pg.RemoveIssueTag(s, iss, tag); err != nil {
				s.NotifyError(s.Text("属性更新失败", "Property update failed"), err)
			}
		},
	})
}

func (pg *Page) renderIssueRelationPicker(
	s *shell.Shell,
	p design.Palette,
	board *protocol.BoardSlice,
	iss protocol.Issue,
) {
	allIssues := pg.effectiveBoardIssues(board)
	byID := make(map[protocol.IssueId]protocol.Issue, len(allIssues))
	candidates := make([]bizboard.RelationOption, 0, len(allIssues))
	for _, other := range allIssues {
		byID[other.Id] = other
		if other.Id == iss.Id {
			continue
		}
		candidates = append(candidates, bizboard.RelationOption{
			ID:     string(other.Id),
			Number: other.Number,
			Title:  other.Title,
		})
	}
	var parentOpt *bizboard.RelationOption
	if iss.Parent != nil && *iss.Parent != "" {
		if pIss, ok := byID[*iss.Parent]; ok {
			parentOpt = &bizboard.RelationOption{ID: string(pIss.Id), Number: pIss.Number, Title: pIss.Title}
		} else {
			parentOpt = &bizboard.RelationOption{ID: string(*iss.Parent), Title: string(*iss.Parent)}
		}
	}
	blockedBy := make([]bizboard.RelationOption, 0, len(iss.BlockedBy))
	for _, bid := range iss.BlockedBy {
		if bIss, ok := byID[bid]; ok {
			blockedBy = append(blockedBy, bizboard.RelationOption{ID: string(bIss.Id), Number: bIss.Number, Title: bIss.Title})
		} else {
			blockedBy = append(blockedBy, bizboard.RelationOption{ID: string(bid), Title: string(bid)})
		}
	}
	rels := make([]bizboard.RelationItem, 0, len(iss.Relations))
	for _, r := range iss.Relations {
		item := bizboard.RelationItem{
			Kind:    string(r.Kind),
			IssueID: string(r.Issue),
			Title:   string(r.Issue),
		}
		if rIss, ok := byID[r.Issue]; ok {
			item.Number = rIss.Number
			item.Title = rIss.Title
		}
		rels = append(rels, item)
	}
	bizboard.RelationPicker(p, bizboard.RelationPickerProps{
		Parent:     parentOpt,
		BlockedBy:  blockedBy,
		Relations:  rels,
		Candidates: candidates,
		OnSetParent: func(parentID string) {
			_ = pg.SetIssueParent(s, iss.Id, parentID)
		},
		OnToggleBlockedBy: func(blockerID string) {
			_ = pg.ToggleIssueBlockedBy(s, iss, blockerID)
		},
		OnAddRelation: func(kind, targetID string) {
			_ = pg.AddIssueRelation(s, iss, kind, targetID)
		},
		OnRemoveRelation: func(kind, targetID string) {
			_ = pg.RemoveIssueRelation(s, iss, kind, targetID)
		},
		OnOpenIssue: func(targetID string) {
			pg.SelectIssue(s, protocol.IssueId(targetID))
		},
	})
}

func (pg *Page) pickIssueFiles(s *shell.Shell, id protocol.IssueId) {
	if id == "" {
		return
	}
	if !s.PickFilesAsync(locales.BoardAttachFiles(), true, func(paths []string) { pg.attachPickedIssueFiles(s, id, paths) }) {
		s.NotifyError(s.Text("无法打开文件选择器", "Unable to open the file picker"), nil)
	}
}

func (pg *Page) issueAttachmentProps(s *shell.Shell, ex *boardUIState, iss protocol.Issue) bizboard.AttachmentStripProps {
	pg.extraMu.Lock()
	locals := append([]boardAttachmentItem(nil), ex.localAttachments[iss.Id]...)
	pg.extraMu.Unlock()

	files := append([]protocol.Attachment(nil), iss.Attachments...)
	seen := make(map[string]struct{}, len(files))
	for _, f := range files {
		seen[f.Id] = struct{}{}
	}
	for _, la := range locals {
		if _, ok := seen[la.ID]; ok && la.ID != "" {
			continue
		}
		files = append(files, protocol.Attachment{
			Id:   la.ID,
			Name: la.Name,
			Type: la.Mime,
		})
	}
	return bizboard.AttachmentStripProps{
		Files: files,
		OnPreviewImage: func(att protocol.Attachment) {
			pg.extraMu.Lock()
			ensureBoardExtLocked(ex).lightbox = boardLightboxState{
				Open:    true,
				BlockID: att.Id,
				Src:     "/api/v1/attachment/" + att.Id,
				Caption: att.Name,
			}
			pg.extraMu.Unlock()
			ex.bumpModalMeta(s)
		},
		OnOpenFile: func(att protocol.Attachment) {
			if pg.OnOpenMarkdownLink != nil {
				pg.OnOpenMarkdownLink(s, "/api/v1/attachment/"+att.Id)
			}
		},
		OnRemove: func(attID string) {
			_ = pg.RemoveIssueAttachment(s, iss, attID)
		},
		OnAttach: func() { pg.pickIssueFiles(s, iss.Id) },
	}
}

func (pg *Page) renderIssueGitHubAndRunsSection(
	s *shell.Shell,
	p design.Palette,
	ex *boardUIState,
	iss protocol.Issue,
) {
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	ghRefs := append([]protocol.GitHubRef(nil), ext.githubByIssue[iss.Id]...)
	runs := append([]protocol.Run(nil), ext.runsByIssue[iss.Id]...)
	hist := ext.historyByIssue[iss.Id]
	convID := ext.conversationByIssue[iss.Id]
	pg.extraMu.Unlock()

	if len(ghRefs) > 0 {
		myui.Column().Label("issue-github-cards").Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
			myui.Textf("GitHub (%d)", len(ghRefs)).Style(
				design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
			for i, ref := range ghRefs {
				cur := ref
				bizboard.GitHubCard(p, bizboard.GitHubCardProps{
					Item:   cur,
					TestID: fmt.Sprintf("issue-github-card-%d", i),
					OnOpenURL: func(rawURL string) {
						if pg.OnOpenMarkdownLink != nil {
							pg.OnOpenMarkdownLink(s, rawURL)
						}
					},
				})
			}
		})
	}

	actRuns := pg.buildActRunRows(s, iss, runs, hist, convID)
	if len(actRuns) > 0 || convID != "" {
		myui.Column().Label("issue-act-lines").Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
			bizboard.ActLines(p, bizboard.ActLinesProps{
				Runs: actRuns,
				OnOpenSession: func(sessionID string) {
					pg.openSession(s, sessionID)
				},
				OnOpenChannel: func(channelID string) {
					s.OpenTarget(shell.RouteChannels, channelID)
				},
			})
		})
	}
}

func (pg *Page) buildActRunRows(
	s *shell.Shell,
	iss protocol.Issue,
	runs []protocol.Run,
	hist *protocol.IssueHistory,
	convID string,
) []bizboard.ActRunRow {
	var rows []bizboard.ActRunRow
	seenSess := make(map[string]struct{})
	if s != nil && s.Bridge != nil {
		if sessSlice := s.Bridge.Sessions(); sessSlice != nil {
			for i := range sessSlice.Sessions {
				sess := sessSlice.Sessions[i]
				if sid, ok := sess.IssueId(); ok && protocol.IssueId(sid) == iss.Id {
					sCopy := protocol.Session{
						Id:      sess.Id,
						Name:    sess.Name,
						Runtime: sess.Runtime,
						Brief:   sess.Brief,
						HiredAt: sess.HiredAt,
						Runs:    sess.Runs,
					}
					seenSess[string(sess.Id)] = struct{}{}
					rows = append(rows, bizboard.ActRunRow{
						Session:   &sCopy,
						ChannelID: convID,
						Label:     sess.Name,
						Live:      sess.Phase.Tag == "working" || sess.Phase.Tag == "starting",
					})
				}
			}
		}
	}
	if hist != nil {
		for i := range hist.Sessions {
			sess := hist.Sessions[i]
			if _, ok := seenSess[string(sess.Id)]; ok {
				continue
			}
			sCopy := sess
			seenSess[string(sess.Id)] = struct{}{}
			rows = append(rows, bizboard.ActRunRow{
				Session:   &sCopy,
				ChannelID: convID,
				Label:     sess.Name,
			})
		}
	}
	for _, r := range runs {
		if _, ok := seenSess[string(r.Session)]; ok {
			continue
		}
		summary := r.Summary
		if summary == "" {
			summary = fmt.Sprintf("Run %s", r.Id)
		}
		rows = append(rows, bizboard.ActRunRow{
			LastRun: &protocol.IssueLastRun{
				StartedAt: r.StartedAt,
				EndedAt:   r.EndedAt,
				Outcome:   r.Outcome,
			},
			ChannelID: convID,
			Label:     summary,
			Live:      r.EndedAt == nil,
		})
	}
	if len(rows) == 0 && (iss.LastRun != nil || convID != "") {
		rows = append(rows, bizboard.ActRunRow{
			LastRun:   iss.LastRun,
			ChannelID: convID,
			Label:     fmt.Sprintf("#%d", iss.Number),
		})
	}
	return rows
}

func (pg *Page) renderIssueActivityFeedPanel(
	s *shell.Shell,
	p design.Palette,
	ex *boardUIState,
	issID protocol.IssueId,
	localComments []boardCommentItem,
) {
	pg.extraMu.Lock()
	ext := ensureBoardExtLocked(ex)
	rawComments := append([]protocol.IssueComment(nil), ext.rawCommentsByIssue[issID]...)
	pg.extraMu.Unlock()

	comments := rawComments
	if len(comments) == 0 && len(localComments) > 0 {
		for i, cm := range localComments {
			comments = append(comments, protocol.IssueComment{
				Id:        fmt.Sprintf("local-%d", i),
				IssueId:   issID,
				Author:    protocol.ActorRef{Kind: protocol.ActorRefKindUser, Id: cm.Author},
				Body:      cm.Text,
				CreatedAt: cm.At.UnixMilli(),
			})
		}
	}

	if len(comments) == 0 {
		return
	}
	bizboard.IssueActivityFeed(p, bizboard.IssueActivityFeedProps{
		Comments: comments,
		NowMs:    time.Now().UnixMilli(),
		OnDeleteComment: func(commentID string) {
			_ = pg.DeleteIssueComment(s, issID, commentID)
		},
	})
}

func (pg *Page) renderIssueLightboxOverlay(s *shell.Shell, p design.Palette, ex *boardUIState) {
	pg.extraMu.Lock()
	lb := ensureBoardExtLocked(ex).lightbox
	pg.extraMu.Unlock()
	if !lb.Open {
		return
	}
	blockeditor.VisualReviewLightbox(p, blockeditor.LightboxProps{
		BlockID: lb.BlockID,
		Src:     lb.Src,
		Caption: lb.Caption,
		OnClose: func() {
			pg.extraMu.Lock()
			ensureBoardExtLocked(ex).lightbox = boardLightboxState{}
			pg.extraMu.Unlock()
			ex.bumpModalMeta(s)
		},
	})
}

func isClosedIssueStatus(st protocol.IssueStatus) bool {
	norm := normalizeBoardStatus(st)
	return slices.Contains([]protocol.IssueStatus{protocol.IssueStatusDone, protocol.IssueStatusCanceled}, norm)
}

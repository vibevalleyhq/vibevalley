package board

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"strings"
	"time"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderIssueInspectorSide(
	s *state.App,
	p design.Palette,
	ex *boardExtraState,
	lookupIssue issueLookupFn,
	closeModal func(),
) {
	myui.Dynamic(func() {
		s.TrackSlices(protocol.SliceMaskBoard | protocol.SliceMaskSessions)
		state.TrackLocal(ex.modalMetaRev)
		iss, board, _, _ := lookupIssue()
		if iss == nil {
			return
		}
		curID := iss.Id
		repos := ensureBoardParity(ex).repos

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
	s *state.App,
	p design.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
	normStatus protocol.IssueStatus,
	closeModal func(),
) {
	review := ex.reviews[iss.Id]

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
				menu.Item("add", uxText(s, "补充描述", "Add context"), "", false, func() {
					ensureBoardParity(ex).refineOpen = true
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
	s *state.App,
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
					ex.kb.FocusedID = iss.Id
					ex.kb.StatusMenuOpen = next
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
					ex.kb.StatusMenuOpen = false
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
	s *state.App,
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
func (pg *Page) renderIssueEvidenceCollapsible(s *state.App, p design.Palette, iss *protocol.Issue) {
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
						if pr.Url != "" && s != nil && s.Port.OpenMarkdownLink != nil {
							design.ActionButtonWithIcon("link", title, design.ButtonSecondary, p).Label("issue-open-evidence-pr").OnClick(func() { s.OpenMarkdownLink(pr.Url) })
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
	ux := ensureBoardUX(pg.ensureExtra())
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

func (pg *Page) renderIssueInspectorExtendedFacts(
	s *state.App,
	p design.Palette,
	ex *boardExtraState,
	iss protocol.Issue,
	closeModal func(),
) {
	nowMs := time.Now().UnixMilli()
	ext := ensureBoardExt(ex)
	ps := ensureBoardParity(ex)
	repos := ps.repos
	backlinks := ps.backlinksByIssue[iss.Id]
	runs := ext.runsByIssue[iss.Id]

	sess := pg.activeSessionForIssue(s, iss.Id)
	cwd := pg.resolveIssueCwd(iss, sess, repos)

	// Secondary facts folded cleanly behind SheetMore so the default right rail fits without clutter.
	bizboard.SheetMore(p, func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4)).Children(func() {
			// 1. Deliverable picker (IssueDeliverProperty).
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

			// 2. ExtraProjects chips.
			if len(iss.Projects) > 0 {
				bizboard.Property(p, bizboard.PropertyProps{
					Label:      uxText(s, "关联项目", "Projects"),
					Icon:       "repos",
					AlignStart: true,
					Value: func() {
						myui.Row().Label("issue-extra-projects").Style(style.Wrap(true), style.Gap(4)).Children(func() {
							for _, proj := range iss.Projects {
								design.Tag(proj, design.TagToneNeutral, p)
							}
						})
					},
				})
			}

			// 3. Helper + Model (agent readiness).
			helperName := ""
			if sess != nil {
				helperName = sess.Name
			}
			modelName := ""
			if sess != nil && strings.TrimSpace(sess.Runtime) != "" {
				modelName = sess.Runtime
			}
			if helperName != "" || modelName != "" {
				bizboard.Property(p, bizboard.PropertyProps{
					Label: uxText(s, "助手", "Helper"),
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

			// 4. Discusses (channel/note backlinks via OpNoteLinkList).
			if len(backlinks) > 0 {
				bizboard.Property(p, bizboard.PropertyProps{
					Label:      uxText(s, "讨论", "Discusses"),
					Icon:       "chat",
					AlignStart: true,
					Value: func() {
						myui.Column().Label("issue-discusses-links").Style(style.Gap(2), style.Width(style.Percent(100))).Children(func() {
							for _, lnk := range backlinks {
								cur := lnk
								lbl := cur.SourceId
								if cur.Title != nil && strings.TrimSpace(*cur.Title) != "" {
									lbl = strings.TrimSpace(*cur.Title)
								}
								design.ActionButton(lbl, design.ButtonGhost, p).
									Label("issue-backlink-" + cur.ID).
									OnClick(func() {
										if cur.SourceKind == protocol.EntityKindNote {
											s.OpenTarget(state.RouteNotes, cur.SourceId)
										} else {
											s.OpenTarget(state.RouteChannels, cur.SourceId)
										}
									})
							}
						})
					},
				})
			}

			// 5. Lifecycle timestamps: Opened / Started / Waiting / MergedCommit / Reviewed / ClosedAt.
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

			// 6. Crew / Profile / Cwd / Took / Resolved findings.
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
			var resolved []protocol.Finding
			for _, f := range iss.Findings {
				if f.Resolved {
					resolved = append(resolved, f)
				}
			}
			if len(resolved) > 0 {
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

			// 7. Workspace Terminal + Delete Issue.
			if cwd != "" || s.OnOpenTerminal != nil {
				targetCwd := cwd
				design.ActionButtonWithIcon("terminal", uxText(s, "打开工作区终端", "Open Workspace Terminal"), design.ButtonGhost, p).
					Label("issue-open-terminal").
					Style(style.Width(style.Percent(100)), style.Justify(style.Start)).
					OnClick(func() {
						if s != nil && s.OnOpenTerminal != nil {
							s.OnOpenTerminal(targetCwd)
						}
					})
			}
			issSnap := iss
			design.ActionButtonWithIcon("delete", locales.BoardDeleteIssue(), design.ButtonGhost, p).
				Label("issue-delete").
				Style(style.Width(style.Percent(100)), style.Justify(style.Start)).
				OnClick(func() {
					_ = pg.PreviewDeleteIssue(s, issSnap)
					if closeModal != nil {
						closeModal()
					}
				})
		})
	})
}

func (pg *Page) renderIssueRepoPickerProperty(
	s *state.App,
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
		Label: uxText(s, "仓库", "Repo"),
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
						design.Ellipsis(uxText(s, "未绑定", "None"), design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Faint))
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
					design.ActionButtonWithIcon("refresh", uxText(s, "刷新仓库", "Refresh repos"), design.ButtonGhost, p).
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

// UpdateIssueDeliverable persists iss.Deliver via OpIssueUpdate.
func (pg *Page) UpdateIssueDeliverable(s *state.App, id protocol.IssueId, next protocol.Deliverable) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	d := next
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueUpdate, protocol.IssueUpdateInput{
		Id:      string(id),
		Deliver: &d,
	})
	pg.ensureExtra().bumpAll(s)
	return err
}

// UpdateIssueRepo persists iss.Repo via OpIssueUpdate.
func (pg *Page) UpdateIssueRepo(s *state.App, id protocol.IssueId, repo string) error {
	if s == nil || s.Bridge == nil || id == "" {
		return nil
	}
	r := strings.TrimSpace(repo)
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueUpdate, protocol.IssueUpdateInput{
		Id:   string(id),
		Repo: &r,
	})
	pg.ensureExtra().bumpAll(s)
	return err
}

// LoadBoardRepos requests a reactive reload of available repos via myui.NewAsync (OpRepoList).
func (pg *Page) LoadBoardRepos(s *state.App) {
	if s == nil {
		return
	}
	ex := pg.ensureExtra()
	ps := ensureBoardParity(ex)
	bumpBoardSignal(ps.reposReloadRev)
}

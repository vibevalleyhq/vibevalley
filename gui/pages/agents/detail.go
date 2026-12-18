package agents

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func renderAgentDetailStage(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	rtMap map[string]protocol.RuntimeInfo,
	runtimes []protocol.RuntimeInfo,
) {
	zh := s != nil && s.LocaleCode() == "zh"
	st.mu.Lock()
	confirmDelID := st.confirmDeleteAgentID
	activeTab := st.detailTab
	if activeTab == "" {
		activeTab = "config"
	}
	notice := st.lastActionNotice
	noticeIsErr := st.lastActionIsErr
	activeSess := st.activeSessionByAgent[ag.Id]
	st.mu.Unlock()

	if activeSess == "" && s != nil && s.Bridge != nil && s.Bridge.Sessions() != nil {
		for _, sv := range s.Bridge.Sessions().Sessions {
			if sv.Profile != nil && *sv.Profile == ag.Id {
				activeSess = sv.Id
				break
			}
		}
	}
	rt := rtMap[ag.Runtime]
	rtLabel := rt.Preset.Label
	if rtLabel == "" {
		rtLabel = ag.Runtime
	}
	ready := isAgentRuntimeReady(ag, rtMap)
	isOrch := ag.Role == protocol.AgentRoleOrchestrator
	avatarHint := agentAvatarHint(ag)
	if isOrch {
		avatarHint = "avatar-orchestrator"
	}

	myui.Column().
		Label("agent-detail-card").
		Style(
			style.Width(style.Percent(100)),
			style.Gap(16),
		).
		Children(func() {
			// 1. Calm Hero Identity Header Card.
			myui.Column().Style(
				style.Width(style.Percent(100)),
				style.Radius(12),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Padding(16, 18, 16, 18),
				style.Gap(12),
			).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Justify(style.SpaceBetween), style.Gap(14)).Children(func() {
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Start), style.Gap(12)).Children(func() {
						design.AgentAvatar(ag.Name, avatarHint, 42, p)
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
							myui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(7)).Children(func() {
								design.Text(ag.Name, design.RoleHeading, p, style.FontSize(16), style.FontWeight(design.FontWeightSemibold), style.SingleLine(true))
								if ag.Code != "" {
									renderAgentCodeMono("@"+ag.Code, p)
								}
								roleLbl := design.PickLocale(zh, "执行队友", "Worker")
								if isOrch {
									roleLbl = design.PickLocale(zh, "编排队友", "Orchestrator")
								}
								design.Tag(roleLbl, design.TagToneNeutral, p)
								if ag.Runtime != "" {
									myui.Row().Style(
										style.Height(22),
										style.PaddingX(7),
										style.Gap(5),
										style.Align(style.Center),
										style.Radius(design.DefaultRadii.MD),
										style.Background(p.Side),
										style.BorderWidth(1),
										style.BorderColor(p.Line),
									).Children(func() {
										design.EngineLogo(ag.Runtime, 13, p)
										dotCol := p.Leaf
										if !ready {
											dotCol = p.Berry
										}
										design.StatusDot(5, dotCol)
										design.Text(rtLabel, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
									})
								}
							})
							if strings.TrimSpace(ag.Duty) != "" {
								design.Text(ag.Duty, design.RoleMuted, p)
							}
							renderAgentCapabilityPills(s, p, ag)
						})
					})

					// Right actions: instant ToggleSwitch + primary Chat + compact utility icons.
					myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
						if !isOrch {
							myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
								stateTxt := design.PickLocale(zh, "已启用", "On")
								stateCol := p.OkInk
								if !ag.Enabled {
									stateTxt = design.PickLocale(zh, "已停用", "Off")
									stateCol = p.Muted
								}
								design.Text(stateTxt, design.RoleCaption, p, style.TextColor(stateCol), style.SingleLine(true))
								design.ToggleSwitch(ag.Enabled, "agent-edit-enabled", func() {
									toggleAgentEnabled(s, st, ag.Id)
									st.mu.Lock()
									st.lastActionNotice = design.PickLocale(zh, "已自动保存", "Saved automatically")
									st.lastActionIsErr = false
									st.mu.Unlock()
									s.MarkDirty()
								}, p)
							})
						}
						design.ActionButtonWithIcon("chat", locales.AgentsChat(), design.ButtonPrimary, p).OnClick(func() {
							if st.OnOpenChat != nil {
								st.OnOpenChat(s, ag.Id)
							}
						})
						design.IconButton("refresh", locales.AgentsRefreshRuntime(), false, p).OnClick(func() {
							refreshAgentRuntimeAsync(s, st, ag.Runtime)
						})
						if activeSess != "" {
							design.IconButton("open", "agent-open-trajectory", false, p).
								Tooltip(design.PickLocale(zh, "查看最近轨迹", "Open Trajectory")).
								OnClick(func() {
									if s != nil {
										s.OpenTarget(shell.RouteSessions, activeSess)
									}
								})
						}
						if !isOrch && confirmDelID != ag.Id {
							design.IconButton("delete", "agent-delete", false, p).
								Tooltip(locales.CommonDelete()).
								OnClick(func() {
									st.mu.Lock()
									st.confirmDeleteAgentID = ag.Id
									st.lastActionNotice = ""
									st.lastActionIsErr = false
									st.mu.Unlock()
									s.MarkDirty()
								})
						}
						design.IconButton("close", locales.AgentsCloseDetail(), false, p).OnClick(func() {
							st.mu.Lock()
							st.selectedAgentID = ""
							st.userClosedDetail = true
							st.confirmDeleteAgentID = ""
							st.mu.Unlock()
							s.MarkDirty()
						})
					})
				})

				if confirmDelID == ag.Id {
					myui.Row().
						Label("agent-delete-impact").
						Style(
							style.Width(style.Percent(100)),
							style.Padding(9, 12, 9, 12),
							style.Gap(10),
							style.Radius(8),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Background(p.BadSoft),
							style.BorderWidth(1),
							style.BorderColor(p.Berry),
						).
						Children(func() {
							design.Text(locales.AgentsDeleteImpact(ag.Name), design.RoleMuted, p, style.TextColor(p.Berry), style.Grow(1))
							myui.Row().Style(style.NoShrink(true), style.Gap(6)).Children(func() {
								design.ActionButton(locales.CommonConfirmDelete(), design.ButtonDanger, p).Label("agent-delete-confirm").OnClick(func() {
									deleteAgentByID(s, st, ag.Id)
									s.MarkDirty()
								})
								design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Label("agent-delete-cancel").OnClick(func() {
									st.mu.Lock()
									st.confirmDeleteAgentID = ""
									st.mu.Unlock()
									s.MarkDirty()
								})
							})
						})
				}
			})

			// 2. Clean Detail Tab Bar (Config | Memory | Workspace Ops) + inline save status.
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(12)).Children(func() {
				design.SegmentedControl([]design.SegmentedOption{
					{ID: "config", Label: design.PickLocale(zh, "配置与权限", "Configuration"), TestLabel: "agent-detail-tab-config"},
					{ID: "memory", Label: design.PickLocale(zh, "长期记忆", "Memory"), TestLabel: "agent-detail-tab-memory"},
					{ID: "ops", Label: design.PickLocale(zh, "工作区与调试", "Workspace & Ops"), TestLabel: "agent-detail-tab-ops"},
				}, activeTab, func(next string) {
					st.mu.Lock()
					st.detailTab = next
					st.mu.Unlock()
					s.MarkDirty()
				}, p)

				if notice != "" && !noticeIsErr {
					myui.Row().Label("agents-action-notice").Style(style.Align(style.Center), style.Gap(5)).Children(func() {
						design.Icon("check", 12, p.OkInk)
						design.Text(notice, design.RoleCaption, p, style.TextColor(p.OkInk), style.SingleLine(true))
					})
				}
			})

			if notice != "" && noticeIsErr {
				myui.Row().
					Label("agents-action-error").
					Style(
						style.Width(style.Percent(100)),
						style.Padding(8, 12, 8, 12),
						style.Radius(8),
						style.Background(p.BadSoft),
						style.BorderWidth(1),
						style.BorderColor(p.Berry),
					).
					Children(func() {
						design.Text(notice, design.RoleMuted, p, style.TextColor(p.Berry))
					})
			}

			// 3. Focused Tab Content.
			switch activeTab {
			case "memory":
				myui.Column().Style(
					style.Width(style.Percent(100)),
					style.Radius(12),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Padding(16, 18, 18, 18),
				).Children(func() {
					renderAgentMemoryPanel(s, p, st, ag)
				})
			case "ops":
				myui.Column().Style(
					style.Width(style.Percent(100)),
					style.Radius(12),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Padding(16, 18, 18, 18),
				).Children(func() {
					renderAgentSessionAndIssueOps(s, p, st, ag)
				})
			default:
				renderAgentConfigForm(s, p, st, ag, runtimes)
			}
		})
}

func renderAgentSessionAndIssueOps(s *shell.Shell, p design.Palette, st *Page, ag protocol.Agent) {
	zh := s != nil && s.LocaleCode() == "zh"
	st.mu.Lock()
	sessID := st.activeSessionByAgent[ag.Id]
	st.mu.Unlock()

	if sessID == "" && s != nil && s.Bridge != nil && s.Bridge.Sessions() != nil {
		for _, sv := range s.Bridge.Sessions().Sessions {
			if sv.Profile != nil && *sv.Profile == ag.Id {
				sessID = sv.Id
				break
			}
		}
	}
	targetIssueID := ""
	if s != nil && s.Bridge != nil && s.Bridge.Board() != nil {
		for _, iss := range s.Bridge.Board().Issues {
			if (iss.Owner != nil && iss.Owner.Id == ag.Id) || targetIssueID == "" {
				targetIssueID = iss.Id
				if iss.Owner != nil && iss.Owner.Id == ag.Id {
					break
				}
			}
		}
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(16)).Children(func() {
		// Workspace session lifecycle + approval controls.
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
			design.Text(design.PickLocale(zh, "工作区会话控制", "Workspace Session"), design.RoleHeading, p)
			design.Text(design.PickLocale(zh, "手动开启、停止或批准该队友的工作区执行会话。", "Start, stop, inspect, or resolve pending approvals for this teammate's workspace session."), design.RoleMuted, p)
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
				design.ActionButtonWithIcon("terminal", locales.AgentsOpenWorkspace(), design.ButtonSecondary, p).OnClick(func() {
					if s == nil || s.Bridge == nil {
						if s != nil {
							s.MarkDirty()
						}
						return
					}
					prof := ag.Id
					title := ag.Name
					req := protocol.SessionOpenWorkspaceInput{
						Runtime: ag.Runtime,
						Profile: &prof,
						Title:   &title,
					}
					shell.RequestServer(s, "agent-open-workspace-"+ag.Id, 15*time.Second, protocol.EndpointSessionOpenWorkspace, req, func(ws protocol.SessionWorkspace, err error) {
						st.mu.Lock()
						if err != nil {
							st.lastActionNotice = locales.ChannelsError() + ": " + err.Error()
							st.lastActionIsErr = true
						} else if ws.Id != "" {
							if st.activeSessionByAgent == nil {
								st.activeSessionByAgent = make(map[string]string)
							}
							st.activeSessionByAgent[ag.Id] = ws.Id
							st.lastActionNotice = locales.AgentsOpenedSession() + ws.Id
							st.lastActionIsErr = false
						}
						st.mu.Unlock()
						s.MarkDirty()
					})
				})

				if sessID != "" {
					design.ActionButtonWithIcon("clock", design.PickLocale(zh, "查看轨迹", "Open Trajectory"), design.ButtonSecondary, p).
						Label("agent-open-trajectory-ops").
						OnClick(func() {
							s.OpenTarget(shell.RouteSessions, sessID)
						})
				}

				design.ActionButtonWithIcon("stop", locales.AgentsStopSession(), design.ButtonSecondary, p).OnClick(func() {
					if sessID == "" {
						return
					}
					if s == nil || s.Bridge == nil {
						st.mu.Lock()
						st.lastActionNotice = locales.AgentsStopSignalSent()
						st.lastActionIsErr = false
						st.mu.Unlock()
						if s != nil {
							s.MarkDirty()
						}
						return
					}
					s.RunServerAction("agent-stop-session-"+sessID, 10*time.Second, protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sessID}, func(_ bridge.CallReply, callErr error) {
						st.mu.Lock()
						if callErr != nil {
							st.lastActionNotice = locales.ChannelsError() + ": " + callErr.Error()
							st.lastActionIsErr = true
						} else {
							st.lastActionNotice = locales.AgentsStopSignalSent()
							st.lastActionIsErr = false
						}
						st.mu.Unlock()
						s.MarkDirty()
					})
				})

				design.ActionButtonWithIcon("close", locales.AgentsCloseWorkspace(), design.ButtonGhost, p).OnClick(func() {
					if sessID == "" {
						return
					}
					if s == nil || s.Bridge == nil {
						st.mu.Lock()
						delete(st.activeSessionByAgent, ag.Id)
						st.lastActionNotice = locales.AgentsWorkspaceClosed()
						st.lastActionIsErr = false
						st.mu.Unlock()
						if s != nil {
							s.MarkDirty()
						}
						return
					}
					s.RunServerAction("agent-close-workspace-"+sessID, 10*time.Second, protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: sessID}, func(_ bridge.CallReply, callErr error) {
						st.mu.Lock()
						if callErr != nil {
							st.lastActionNotice = locales.ChannelsError() + ": " + callErr.Error()
							st.lastActionIsErr = true
						} else {
							delete(st.activeSessionByAgent, ag.Id)
							st.lastActionNotice = locales.AgentsWorkspaceClosed()
							st.lastActionIsErr = false
						}
						st.mu.Unlock()
						s.MarkDirty()
					})
				})

				design.ActionButtonWithIcon("check", locales.AgentsApproveTool(), design.ButtonSecondary, p).OnClick(func() {
					if sessID == "" || s == nil || s.Bridge == nil {
						return
					}
					shell.RequestServer(s, "agent-approval-list-"+sessID, 10*time.Second, protocol.EndpointSessionApprovalList, protocol.SessionApprovalListInput{Id: &sessID}, func(approvals []protocol.SessionApproval, listErr error) {
						if listErr != nil {
							st.mu.Lock()
							st.lastActionNotice = locales.ChannelsError() + ": " + listErr.Error()
							st.lastActionIsErr = true
							st.mu.Unlock()
							s.MarkDirty()
							return
						}
						if len(approvals) == 0 || approvals[0].TaskId == "" || approvals[0].ToolCallId == "" {
							st.mu.Lock()
							st.lastActionNotice = locales.ChannelsError()
							st.lastActionIsErr = true
							st.mu.Unlock()
							s.MarkDirty()
							return
						}
						ap := approvals[0]
						targetSessID := ap.Id
						if targetSessID == "" {
							targetSessID = sessID
						}
						s.RunServerAction("agent-approval-resolve-"+targetSessID, 10*time.Second, protocol.EndpointSessionApprovalResolve.Op(), protocol.SessionApprovalResolveInput{
							Id:         targetSessID,
							TaskId:     ap.TaskId,
							ToolCallId: ap.ToolCallId,
							Approved:   true,
						}, func(_ bridge.CallReply, resolveErr error) {
							st.mu.Lock()
							if resolveErr != nil {
								st.lastActionNotice = locales.ChannelsError() + ": " + resolveErr.Error()
								st.lastActionIsErr = true
							} else {
								st.lastActionNotice = locales.AgentsApprovalResolved()
								st.lastActionIsErr = false
							}
							st.mu.Unlock()
							s.MarkDirty()
						})
					})
				})
			})
		})

		// Eval recording row.
		myui.Column().Style(
			style.Width(style.Percent(100)),
			style.Gap(8),
			style.PaddingTop(12),
			style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(p.Line),
		).Children(func() {
			design.Text(design.PickLocale(zh, "评测用例记录", "Session Evaluation"), design.RoleHeading, p)
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				eInp := design.TextField(st.EvalWantInput, locales.AgentsRecordSessionEvalExpectation(), p)
				eInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30))
				design.ActionButton(locales.AgentsCreateEval(), design.ButtonSecondary, p).OnClick(func() {
					if sessID == "" {
						return
					}
					want := strings.TrimSpace(st.EvalWantInput.Get())
					if want == "" {
						want = ag.Name + " check"
					}
					if s == nil || s.Bridge == nil {
						st.EvalWantInput.Set("")
						st.mu.Lock()
						st.lastActionNotice = locales.AgentsEvalCaseCreated()
						st.lastActionIsErr = false
						st.mu.Unlock()
						if s != nil {
							s.MarkDirty()
						}
						return
					}
					s.RunServerAction("agent-create-eval-"+sessID, 10*time.Second, protocol.EndpointSessionEvalCreate.Op(), protocol.SessionEvalRequest{
						Id:   &sessID,
						On:   protocol.JsNumber(1),
						Want: want,
					}, func(_ bridge.CallReply, callErr error) {
						if callErr != nil {
							st.mu.Lock()
							st.lastActionNotice = locales.BoardCreateFailed() + callErr.Error()
							st.lastActionIsErr = true
							st.mu.Unlock()
							s.MarkDirty()
							return
						}
						st.EvalWantInput.Set("")
						st.mu.Lock()
						st.lastActionNotice = locales.AgentsEvalCaseCreated()
						st.lastActionIsErr = false
						st.mu.Unlock()
						s.MarkDirty()
					})
				})
			})
		})

		// Quick issue operations row.
		if targetIssueID != "" {
			myui.Column().Style(
				style.Width(style.Percent(100)),
				style.Gap(8),
				style.PaddingTop(12),
				style.BorderWidth(1, 0, 0, 0),
				style.BorderColor(p.Line),
			).Children(func() {
				design.Text(design.PickLocale(zh, "关联工单快捷操作", "Assigned Issue Shortcut"), design.RoleHeading, p)
				myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
					cInp := design.TextField(st.IssueCommentInput, locales.AgentsCommentOnAssignedIssue(), p)
					cInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30))
					design.ActionButton(locales.AgentsComment(), design.ButtonSecondary, p).OnClick(func() {
						txt := strings.TrimSpace(st.IssueCommentInput.Get())
						if txt == "" {
							return
						}
						if s == nil || s.Bridge == nil {
							st.IssueCommentInput.Set("")
							st.mu.Lock()
							st.lastActionNotice = locales.AgentsIssueCommentPosted()
							st.lastActionIsErr = false
							st.mu.Unlock()
							if s != nil {
								s.MarkDirty()
							}
							return
						}
						s.RunServerAction("agent-issue-comment-"+string(targetIssueID), 10*time.Second, protocol.EndpointIssueCommentCreate.Op(), protocol.IssueCommentCreateInput{
							Id:   targetIssueID,
							Text: txt,
						}, func(_ bridge.CallReply, callErr error) {
							if callErr != nil {
								st.mu.Lock()
								st.lastActionNotice = locales.BoardCommentFailed() + callErr.Error()
								st.lastActionIsErr = true
								st.mu.Unlock()
								s.MarkDirty()
								return
							}
							st.IssueCommentInput.Set("")
							st.mu.Lock()
							st.lastActionNotice = locales.AgentsIssueCommentPosted()
							st.lastActionIsErr = false
							st.mu.Unlock()
							s.MarkDirty()
						})
					})
					design.ActionButton(locales.AgentsMoveToReview(), design.ButtonSecondary, p).OnClick(func() {
						if s == nil || s.Bridge == nil {
							if st.OnSelectIssue != nil {
								st.OnSelectIssue(targetIssueID)
							}
							st.mu.Lock()
							st.lastActionNotice = locales.AgentsIssueStatusUpdated()
							st.lastActionIsErr = false
							st.mu.Unlock()
							if s != nil {
								s.MarkDirty()
							}
							return
						}
						agID := ag.Id
						s.RunServerAction("agent-issue-review-"+string(targetIssueID), 10*time.Second, protocol.EndpointIssueStatusUpdate.Op(), protocol.IssueStatusUpdateInput{
							Id:     targetIssueID,
							Status: protocol.IssueStatusInReview,
							Agent:  &agID,
						}, func(_ bridge.CallReply, callErr error) {
							if callErr != nil {
								st.mu.Lock()
								st.lastActionNotice = locales.BoardUpdateFailed() + callErr.Error()
								st.lastActionIsErr = true
								st.mu.Unlock()
								s.MarkDirty()
								return
							}
							if st.OnSelectIssue != nil {
								st.OnSelectIssue(targetIssueID)
							}
							st.mu.Lock()
							st.lastActionNotice = locales.AgentsIssueStatusUpdated()
							st.lastActionIsErr = false
							st.mu.Unlock()
							s.MarkDirty()
						})
					})
				})
			})
		}
	})
}

func refreshAgentRuntimeAsync(s *shell.Shell, st *Page, runtimeID string) {
	rtID := strings.TrimSpace(runtimeID)
	if s == nil || s.Bridge == nil || rtID == "" {
		st.mu.Lock()
		st.lastActionNotice = locales.AgentsRuntimeRefreshTriggered()
		st.lastActionIsErr = false
		st.mu.Unlock()
		if s != nil {
			s.MarkDirty()
		}
		return
	}
	s.RunBackground("agent-refresh-runtime-"+rtID, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, 35*time.Second)
		defer cancel()

		var updated protocol.RuntimeInfo
		var callErr error
		if s.Store != nil && s.Store.Catalog != nil {
			updated, callErr = s.Store.Catalog.RefreshRuntime(ctx, rtID)
		} else {
			updated, callErr = shell.CallServer[protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeRefresh, protocol.RuntimeRefreshInput{Id: rtID})
		}

		st.mu.Lock()
		if callErr != nil {
			st.lastActionNotice = locales.ChannelsError() + ": " + callErr.Error()
			st.lastActionIsErr = true
		} else {
			if updated.Id != "" {
				replaced := false
				for i := range st.runtimes {
					if strings.EqualFold(st.runtimes[i].Id, updated.Id) {
						st.runtimes[i] = updated
						replaced = true
						break
					}
				}
				if !replaced {
					st.runtimes = append(st.runtimes, updated)
				}
			}
			st.lastActionNotice = locales.AgentsRuntimeRefreshTriggered()
			st.lastActionIsErr = false
		}
		st.mu.Unlock()
		s.UpdateOnMain(func() { s.MarkDirty() })
	})
}

func updateAgentProfile(s *shell.Shell, st *Page, updated protocol.Agent) {
	applyLocal := func(next protocol.Agent) {
		st.mu.Lock()
		for i := range st.agents {
			if st.agents[i].Id == next.Id {
				st.agents[i] = next
				break
			}
		}
		st.lastActionIsErr = false
		st.mu.Unlock()
		if s != nil && s.Store != nil && s.Store.Catalog != nil {
			s.Store.Catalog.UpsertAgent(next)
		}
	}
	if s == nil || s.Bridge == nil {
		applyLocal(updated)
		return
	}
	shell.RequestServer(s, "agent-update-"+updated.Id, 10*time.Second, protocol.EndpointAgentUpdate, updated, func(got protocol.Agent, err error) {
		if err != nil {
			st.mu.Lock()
			st.lastActionNotice = locales.BoardUpdateFailed() + err.Error()
			st.lastActionIsErr = true
			st.mu.Unlock()
			s.MarkDirty()
			return
		}
		if got.Id != "" {
			updated = got
		}
		applyLocal(updated)
		s.MarkDirty()
	})
}

func marshalAgentForUndo(ag protocol.Agent) []byte {
	if ag.Role == "" {
		ag.Role = protocol.AgentRoleWorker
	}
	if ag.Mode == "" {
		ag.Mode = protocol.AgentExecutionModeManaged
	}
	if ag.PersonaMode == "" {
		ag.PersonaMode = protocol.PersonaModeAppend
	}
	if ag.Look.Build == "" {
		ag.Look.Build = protocol.BuildBiped
	}
	if ag.Look.Head == "" {
		ag.Look.Head = protocol.HeadRounded
	}
	raw, _ := json.Marshal(ag)
	return raw
}

func deleteAgentByID(s *shell.Shell, st *Page, id string) {
	var cachedJSON []byte
	var removedName string
	st.mu.Lock()
	for _, ag := range st.agents {
		if ag.Id == id {
			removedName = ag.Name
			cachedJSON = marshalAgentForUndo(ag)
			break
		}
	}
	st.mu.Unlock()

	applyDelete := func() {
		st.mu.Lock()
		out := make([]protocol.Agent, 0, len(st.agents))
		for _, ag := range st.agents {
			if ag.Id != id {
				out = append(out, ag)
			}
		}
		st.agents = out
		st.confirmDeleteAgentID = ""
		if st.selectedAgentID == id {
			st.selectedAgentID = ""
		}
		st.lastActionIsErr = false
		st.mu.Unlock()
		if s != nil && s.Store != nil && s.Store.Catalog != nil {
			s.Store.Catalog.RemoveAgent(id)
		}
		notifyAgentDeletedUndo(s, st, removedName, cachedJSON)
	}

	if s == nil || s.Bridge == nil {
		applyDelete()
		return
	}
	s.RunServerAction("agent-delete-"+id, 10*time.Second, protocol.EndpointAgentDelete.Op(), protocol.AgentDeleteInput{Id: id}, func(_ bridge.CallReply, err error) {
		if err != nil {
			st.mu.Lock()
			st.confirmDeleteAgentID = ""
			st.lastActionNotice = locales.BoardDeleteFailed() + err.Error()
			st.lastActionIsErr = true
			st.mu.Unlock()
			s.MarkDirty()
			return
		}
		applyDelete()
		s.MarkDirty()
	})
}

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

func renderAgentQuickDetailCard(s *shell.Shell, p design.Palette, st *Page, ag protocol.Agent, rt protocol.RuntimeInfo) {
	rtName := rt.Preset.Label
	if rtName == "" {
		rtName = ag.Runtime
	}
	isDefaultOrch := ag.Id == "orchestrator" || ag.Code == "O-01"
	st.mu.Lock()
	confirmDel := st.confirmDeleteAgentID == ag.Id
	st.mu.Unlock()
	myui.Column().
		Label("agent-detail-card").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(16),
			style.Gap(12),
			style.Radius(12),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(10)).Children(func() {
					design.AgentAvatar(ag.Name, agentAvatarHint(ag), 32, p)
					myui.Column().Style(style.Gap(2)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							renderAgentCodeMono(ag.Code, p)
							design.Text(ag.Name, design.RoleHeading, p)
							design.Tag(rtName, design.TagToneNeutral, p)
						})
						design.Text(ag.Duty, design.RoleMuted, p)
					})
				})
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.ActionButtonWithIcon("chat", locales.AgentsChat(), design.ButtonSecondary, p).OnClick(func() {
						if st.OnOpenChat != nil {
							st.OnOpenChat(s, ag.Id)
						}
					})
					rtRefreshing := s != nil && s.Store != nil && s.Store.Catalog != nil && s.Store.Catalog.IsRuntimeRefreshing(ag.Runtime)
					refreshBtn := design.ActionButtonWithIcon("refresh", locales.AgentsRefreshRuntime(), design.ButtonSecondary, p)
					if rtRefreshing {
						refreshBtn.Disabled(true)
					}
					refreshBtn.OnClick(func() {
						refreshAgentRuntimeAsync(s, st, ag.Runtime)
					})
					if !isDefaultOrch {
						if confirmDel {
							design.ActionButton(locales.CommonConfirmDelete(), design.ButtonDanger, p).Label("agent-delete-confirm").OnClick(func() {
								deleteAgentByID(s, st, ag.Id)
								s.Bump()
							})
							design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Label("agent-delete-cancel").OnClick(func() {
								st.mu.Lock()
								st.confirmDeleteAgentID = ""
								st.mu.Unlock()
								s.Bump()
							})
						} else {
							design.ActionButton(locales.CommonDelete(), design.ButtonDanger, p).Label("agent-delete").OnClick(func() {
								st.mu.Lock()
								st.confirmDeleteAgentID = ag.Id
								st.mu.Unlock()
								s.Bump()
							})
						}
					}
					design.IconButton("close", locales.AgentsCloseDetail(), false, p).OnClick(func() {
						st.mu.Lock()
						st.selectedAgentID = ""
						st.confirmDeleteAgentID = ""
						st.mu.Unlock()
						s.Bump()
					})
				})
			})
			if confirmDel {
				design.Text(locales.AgentsDeleteImpact(ag.Name), design.RoleBody, p, style.TextColor(p.WarnInk), style.Width(style.Percent(100))).Label("agent-delete-impact")
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				nInp := design.TextField(st.editName, locales.AgentsName(), p)
				nInp.Style(style.Width(200), style.Height(30))
				dInp := design.TextField(st.editDuty, locales.AgentsDuty(), p)
				dInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30))
				design.ActionButton(locales.CommonSave2(), design.ButtonPrimary, p).OnClick(func() {
					updated := ag
					if nm := strings.TrimSpace(st.editName.Get()); nm != "" {
						updated.Name = nm
					}
					updated.Duty = strings.TrimSpace(st.editDuty.Get())
					updateAgentProfile(s, st, updated)
					s.Bump()
				})
			})

			// Live workspace session, approval, eval, and assigned-issue controls.
			renderAgentCapabilityPills(s, p, ag)
			renderAgentSessionAndIssueOps(s, p, st, ag)
			renderAgentMemoryPanel(s, p, st, ag)

			if len(ag.Tags) > 0 {
				myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
					for _, tag := range ag.Tags {
						design.Tag(tag, design.TagToneNeutral, p)
					}
				})
			}
		})
}

func renderAgentSessionAndIssueOps(s *shell.Shell, p design.Palette, st *Page, ag protocol.Agent) {
	st.mu.Lock()
	sessID := st.activeSessionByAgent[ag.Id]
	notice := st.lastActionNotice
	noticeIsErr := st.lastActionIsErr
	st.mu.Unlock()

	if sessID == "" && s.Bridge != nil && s.Bridge.Sessions() != nil {
		for _, sv := range s.Bridge.Sessions().Sessions {
			if sv.Profile != nil && *sv.Profile == ag.Id {
				sessID = sv.Id
				break
			}
		}
	}
	targetIssueID := ""
	if s.Bridge != nil && s.Bridge.Board() != nil {
		for _, iss := range s.Bridge.Board().Issues {
			if (iss.Owner != nil && iss.Owner.Id == ag.Id) || targetIssueID == "" {
				targetIssueID = iss.Id
				if iss.Owner != nil && iss.Owner.Id == ag.Id {
					break
				}
			}
		}
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8), style.PaddingTop(6), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
		// Workspace session lifecycle + approval buttons
		myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
			design.ActionButtonWithIcon("terminal", locales.AgentsOpenWorkspace(), design.ButtonSecondary, p).OnClick(func() {
				if s.Bridge == nil {
					s.Bump()
					return
				}
				prof := ag.Id
				title := ag.Name
				req := protocol.SessionOpenWorkspaceInput{
					Runtime: ag.Runtime,
					Profile: &prof,
					Title:   &title,
				}
				shell.CallRPCAsync(s, "agent-open-workspace-"+ag.Id, 15*time.Second, protocol.EndpointSessionOpenWorkspace, req, func(ws protocol.SessionWorkspace, err error) {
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
					s.Bump()
				})
			})

			if sessID != "" {
				zh := s != nil && s.LocaleCode() == "zh"
				design.ActionButtonWithIcon("clock", design.PickLocale(zh, "查看轨迹", "Open Trajectory"), design.ButtonSecondary, p).
					Label("agent-open-trajectory").
					OnClick(func() {
						s.OpenTarget(shell.RouteSessions, sessID)
					})
			}

			design.ActionButtonWithIcon("stop", locales.AgentsStopSession(), design.ButtonSecondary, p).OnClick(func() {
				if sessID == "" {
					return
				}
				if s.Bridge == nil {
					st.mu.Lock()
					st.lastActionNotice = locales.AgentsStopSignalSent()
					st.lastActionIsErr = false
					st.mu.Unlock()
					s.Bump()
					return
				}
				s.RunRPCAsync("agent-stop-session-"+sessID, 10*time.Second, protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sessID}, func(_ bridge.CallReply, callErr error) {
					st.mu.Lock()
					if callErr != nil {
						st.lastActionNotice = locales.ChannelsError() + ": " + callErr.Error()
						st.lastActionIsErr = true
					} else {
						st.lastActionNotice = locales.AgentsStopSignalSent()
						st.lastActionIsErr = false
					}
					st.mu.Unlock()
					s.Bump()
				})
			})

			design.ActionButtonWithIcon("close", locales.AgentsCloseWorkspace(), design.ButtonGhost, p).OnClick(func() {
				if sessID == "" {
					return
				}
				if s.Bridge == nil {
					st.mu.Lock()
					delete(st.activeSessionByAgent, ag.Id)
					st.lastActionNotice = locales.AgentsWorkspaceClosed()
					st.lastActionIsErr = false
					st.mu.Unlock()
					s.Bump()
					return
				}
				s.RunRPCAsync("agent-close-workspace-"+sessID, 10*time.Second, protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: sessID}, func(_ bridge.CallReply, callErr error) {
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
					s.Bump()
				})
			})

			design.ActionButtonWithIcon("check", locales.AgentsApproveTool(), design.ButtonSecondary, p).OnClick(func() {
				if sessID == "" || s.Bridge == nil {
					return
				}
				shell.CallRPCAsync(s, "agent-approval-list-"+sessID, 10*time.Second, protocol.EndpointSessionApprovalList, protocol.SessionApprovalListInput{Id: &sessID}, func(approvals []protocol.SessionApproval, listErr error) {
					if listErr != nil {
						st.mu.Lock()
						st.lastActionNotice = locales.ChannelsError() + ": " + listErr.Error()
						st.lastActionIsErr = true
						st.mu.Unlock()
						s.Bump()
						return
					}
					if len(approvals) == 0 || approvals[0].TaskId == "" || approvals[0].ToolCallId == "" {
						st.mu.Lock()
						st.lastActionNotice = locales.ChannelsError()
						st.lastActionIsErr = true
						st.mu.Unlock()
						s.Bump()
						return
					}
					ap := approvals[0]
					targetSessID := sessID
					if ap.Id != "" {
						targetSessID = ap.Id
					}
					s.RunRPCAsync("agent-approval-resolve-"+targetSessID, 10*time.Second, protocol.EndpointSessionApprovalResolve.Op(), protocol.SessionApprovalResolveInput{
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
						s.Bump()
					})
				})
			})
		})

		// Eval creation row
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
			eInp := design.TextField(st.EvalWantInput, locales.AgentsRecordSessionEvalExpectation(), p)
			eInp.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.FontSize(12))
			design.ActionButton(locales.AgentsCreateEval(), design.ButtonSecondary, p).OnClick(func() {
				if sessID == "" {
					return
				}
				want := strings.TrimSpace(st.EvalWantInput.Get())
				if want == "" {
					want = ag.Name + " check"
				}
				if s.Bridge == nil {
					st.EvalWantInput.Set("")
					st.mu.Lock()
					st.lastActionNotice = locales.AgentsEvalCaseCreated()
					st.lastActionIsErr = false
					st.mu.Unlock()
					s.Bump()
					return
				}
				s.RunRPCAsync("agent-create-eval-"+sessID, 10*time.Second, protocol.EndpointSessionEvalCreate.Op(), protocol.SessionEvalRequest{
					Id:   &sessID,
					On:   protocol.JsNumber(1),
					Want: want,
				}, func(_ bridge.CallReply, callErr error) {
					if callErr != nil {
						st.mu.Lock()
						st.lastActionNotice = locales.BoardCreateFailed() + callErr.Error()
						st.lastActionIsErr = true
						st.mu.Unlock()
						s.Bump()
						return
					}
					st.EvalWantInput.Set("")
					st.mu.Lock()
					st.lastActionNotice = locales.AgentsEvalCaseCreated()
					st.lastActionIsErr = false
					st.mu.Unlock()
					s.Bump()
				})
			})
		})

		// Quick issue comment & status transition row
		if targetIssueID != "" {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
				cInp := design.TextField(st.IssueCommentInput, locales.AgentsCommentOnAssignedIssue(), p)
				cInp.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.FontSize(12))
				design.ActionButton(locales.AgentsComment(), design.ButtonSecondary, p).OnClick(func() {
					txt := strings.TrimSpace(st.IssueCommentInput.Get())
					if txt == "" {
						return
					}
					if s.Bridge == nil {
						st.IssueCommentInput.Set("")
						st.mu.Lock()
						st.lastActionNotice = locales.AgentsIssueCommentPosted()
						st.lastActionIsErr = false
						st.mu.Unlock()
						s.Bump()
						return
					}
					s.RunRPCAsync("agent-issue-comment-"+string(targetIssueID), 10*time.Second, protocol.EndpointIssueCommentCreate.Op(), protocol.IssueCommentCreateInput{
						Id:   targetIssueID,
						Text: txt,
					}, func(_ bridge.CallReply, callErr error) {
						if callErr != nil {
							st.mu.Lock()
							st.lastActionNotice = locales.BoardCommentFailed() + callErr.Error()
							st.lastActionIsErr = true
							st.mu.Unlock()
							s.Bump()
							return
						}
						st.IssueCommentInput.Set("")
						st.mu.Lock()
						st.lastActionNotice = locales.AgentsIssueCommentPosted()
						st.lastActionIsErr = false
						st.mu.Unlock()
						s.Bump()
					})
				})
				design.ActionButton(locales.AgentsMoveToReview(), design.ButtonSecondary, p).OnClick(func() {
					if s.Bridge == nil {
						if st.OnSelectIssue != nil {
							st.OnSelectIssue(targetIssueID)
						}
						st.mu.Lock()
						st.lastActionNotice = locales.AgentsIssueStatusUpdated()
						st.lastActionIsErr = false
						st.mu.Unlock()
						s.Bump()
						return
					}
					agID := ag.Id
					s.RunRPCAsync("agent-issue-review-"+string(targetIssueID), 10*time.Second, protocol.EndpointIssueStatusUpdate.Op(), protocol.IssueStatusUpdateInput{
						Id:     targetIssueID,
						Status: protocol.IssueStatusInReview,
						Agent:  &agID,
					}, func(_ bridge.CallReply, callErr error) {
						if callErr != nil {
							st.mu.Lock()
							st.lastActionNotice = locales.BoardUpdateFailed() + callErr.Error()
							st.lastActionIsErr = true
							st.mu.Unlock()
							s.Bump()
							return
						}
						if st.OnSelectIssue != nil {
							st.OnSelectIssue(targetIssueID)
						}
						st.mu.Lock()
						st.lastActionNotice = locales.AgentsIssueStatusUpdated()
						st.lastActionIsErr = false
						st.mu.Unlock()
						s.Bump()
					})
				})
			})
		}

		if notice != "" {
			if noticeIsErr {
				myui.Row().
					Label("agents-action-error").
					Style(
						style.Width(style.Percent(100)),
						style.Padding(6, 10, 6, 10),
						style.Radius(6),
						style.Background(p.BadSoft),
						style.BorderWidth(1),
						style.BorderColor(p.Berry),
					).
					Children(func() {
						design.Text(notice, design.RoleMuted, p, style.TextColor(p.Berry))
					})
			} else {
				myui.Text(notice).Label("agents-action-notice").Style(design.FontSans(), style.FontSize(11.5), style.TextColor(p.OkInk))
			}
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
			s.Bump()
		}
		return
	}
	s.RunAsync("agent-refresh-runtime-"+rtID, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, 35*time.Second)
		defer cancel()

		var updated protocol.RuntimeInfo
		var callErr error
		if s.Store != nil && s.Store.Catalog != nil {
			updated, callErr = s.Store.Catalog.RefreshRuntime(ctx, rtID)
		} else {
			updated, callErr = shell.CallRPC[protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeRefresh, protocol.RuntimeRefreshInput{Id: rtID})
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
		s.UpdateOnMain(func() { s.Bump() })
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
	shell.CallRPCAsync(s, "agent-update-"+updated.Id, 10*time.Second, protocol.EndpointAgentUpdate, updated, func(got protocol.Agent, err error) {
		if err != nil {
			st.mu.Lock()
			st.lastActionNotice = locales.BoardUpdateFailed() + err.Error()
			st.lastActionIsErr = true
			st.mu.Unlock()
			s.Bump()
			return
		}
		if got.Id != "" {
			updated = got
		}
		applyLocal(updated)
		s.Bump()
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
	s.RunRPCAsync("agent-delete-"+id, 10*time.Second, protocol.EndpointAgentDelete.Op(), protocol.AgentDeleteInput{Id: id}, func(_ bridge.CallReply, err error) {
		if err != nil {
			st.mu.Lock()
			st.confirmDeleteAgentID = ""
			st.lastActionNotice = locales.BoardDeleteFailed() + err.Error()
			st.lastActionIsErr = true
			st.mu.Unlock()
			s.Bump()
			return
		}
		applyDelete()
		s.Bump()
	})
}

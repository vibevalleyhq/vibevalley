package agents

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func renderAgentQuickDetailCard(s *shell.Shell, p components.Palette, st *Page, ag protocol.Agent, rt protocol.RuntimeInfo) {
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
					components.AgentAvatar(ag.Name, agentAvatarHint(ag), 32, p)
					myui.Column().Style(style.Gap(2)).Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							renderAgentCodeMono(ag.Code, p)
							myui.Text(ag.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(14), style.FontWeight(600), style.TextColor(p.Ink))
							components.PillBadge(rtName, p)
						})
						myui.Text(ag.Duty).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
					})
				})
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					components.ActionButtonWithIcon("chat", locales.AgentsChat(), components.ButtonSecondary, p).OnClick(func() {
						openAgentDirectChannel(s, st, ag.Id)
					})
					components.ActionButtonWithIcon("refresh", locales.AgentsRefreshRuntime(), components.ButtonSecondary, p).OnClick(func() {
						var callErr error
						if s.Bridge != nil && ag.Runtime != "" {
							_, callErr = s.Bridge.Call(context.Background(), protocol.EndpointRuntimeRefresh.Op(), protocol.RuntimeRefreshInput{Id: ag.Runtime})
						}
						st.mu.Lock()
						if callErr != nil {
							st.lastActionNotice = locales.ChannelsError() + ": " + callErr.Error()
							st.lastActionIsErr = true
						} else {
							st.lastActionNotice = locales.AgentsRuntimeRefreshTriggered()
							st.lastActionIsErr = false
						}
						st.mu.Unlock()
						s.Bump()
					})
					if !isDefaultOrch {
						if confirmDel {
							components.ActionButton(locales.CommonConfirmDelete(), components.ButtonDanger, p).Label("agent-delete-confirm").OnClick(func() {
								deleteAgentByID(s, st, ag.Id)
								s.Bump()
							})
							components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).Label("agent-delete-cancel").OnClick(func() {
								st.mu.Lock()
								st.confirmDeleteAgentID = ""
								st.mu.Unlock()
								s.Bump()
							})
						} else {
							components.ActionButton(locales.CommonDelete(), components.ButtonDanger, p).Label("agent-delete").OnClick(func() {
								st.mu.Lock()
								st.confirmDeleteAgentID = ag.Id
								st.mu.Unlock()
								s.Bump()
							})
						}
					}
					components.IconButton("close", locales.AgentsCloseDetail(), false, p).OnClick(func() {
						st.mu.Lock()
						st.selectedAgentID = ""
						st.confirmDeleteAgentID = ""
						st.mu.Unlock()
						s.Bump()
					})
				})
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
				nInp := components.TextField(st.editName, locales.AgentsName(), p)
				nInp.Style(style.Width(200), style.Height(30))
				dInp := components.TextField(st.editDuty, locales.AgentsDuty(), p)
				dInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30))
				components.ActionButton(locales.CommonSave2(), components.ButtonPrimary, p).OnClick(func() {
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
						components.PillBadge(tag, p)
					}
				})
			}
		})
}

func openAgentDirectChannel(s *shell.Shell, st *Page, agentID string) {
	if agentID == "" {
		agentID = "orchestrator"
	}
	if s.Bridge != nil {
		if reply, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelDirectCreate.Op(), protocol.ChannelDirectCreateInput{Agent: agentID}); err == nil && len(reply.Payload) > 0 {
			var chID string
			if json.Unmarshal(reply.Payload, &chID) == nil && strings.TrimSpace(chID) != "" {
				if st.OnSelectChannel != nil {
					st.OnSelectChannel(strings.TrimSpace(chID))
				}
				s.Navigate("/channels/" + strings.TrimSpace(chID))
				return
			}
		}
	}
	s.Navigate("/channels")
}

func renderAgentSessionAndIssueOps(s *shell.Shell, p components.Palette, st *Page, ag protocol.Agent) {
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
			if (iss.AssignedAgent != nil && *iss.AssignedAgent == ag.Id) || targetIssueID == "" {
				targetIssueID = iss.Id
				if iss.AssignedAgent != nil && *iss.AssignedAgent == ag.Id {
					break
				}
			}
		}
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8), style.PaddingTop(6), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).Children(func() {
		// Workspace session lifecycle + approval buttons
		myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
			components.ActionButtonWithIcon("terminal", locales.AgentsOpenWorkspace(), components.ButtonSecondary, p).OnClick(func() {
				if s.Bridge != nil {
					prof := ag.Id
					title := ag.Name
					req := protocol.SessionOpenWorkspaceInput{
						Runtime: ag.Runtime,
						Profile: &prof,
						Title:   &title,
					}
					reply, err := s.Bridge.Call(context.Background(), protocol.EndpointSessionOpenWorkspace.Op(), req)
					if err != nil {
						st.mu.Lock()
						st.lastActionNotice = locales.ChannelsError() + ": " + err.Error()
						st.lastActionIsErr = true
						st.mu.Unlock()
					} else if len(reply.Payload) > 0 {
						var ws protocol.SessionWorkspace
						if json.Unmarshal(reply.Payload, &ws) == nil && ws.Id != "" {
							st.mu.Lock()
							if st.activeSessionByAgent == nil {
								st.activeSessionByAgent = make(map[string]string)
							}
							st.activeSessionByAgent[ag.Id] = ws.Id
							st.lastActionNotice = locales.AgentsOpenedSession() + ws.Id
							st.lastActionIsErr = false
							st.mu.Unlock()
						}
					}
				}
				s.Bump()
			})

			if sessID != "" {
				zh := s != nil && s.LocaleCode() == "zh"
				components.ActionButtonWithIcon("clock", zhOr(zh, "查看轨迹", "Open Trajectory"), components.ButtonSecondary, p).
					Label("agent-open-trajectory").
					OnClick(func() {
						s.Navigate("/sessions/" + sessID)
					})
			}

			components.ActionButtonWithIcon("stop", locales.AgentsStopSession(), components.ButtonSecondary, p).OnClick(func() {
				if sessID == "" {
					return
				}
				var callErr error
				if s.Bridge != nil {
					_, callErr = s.Bridge.Call(context.Background(), protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sessID})
				}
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

			components.ActionButtonWithIcon("close", locales.AgentsCloseWorkspace(), components.ButtonGhost, p).OnClick(func() {
				if sessID == "" {
					return
				}
				var callErr error
				if s.Bridge != nil {
					_, callErr = s.Bridge.Call(context.Background(), protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: sessID})
				}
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

			components.ActionButtonWithIcon("check", locales.AgentsApproveTool(), components.ButtonSecondary, p).OnClick(func() {
				if sessID == "" || s.Bridge == nil {
					return
				}
				listReply, listErr := s.Bridge.Call(context.Background(), protocol.EndpointSessionApprovalList.Op(), protocol.SessionApprovalListInput{Id: &sessID})
				if listErr != nil {
					st.mu.Lock()
					st.lastActionNotice = locales.ChannelsError() + ": " + listErr.Error()
					st.lastActionIsErr = true
					st.mu.Unlock()
					s.Bump()
					return
				}
				var approvals []protocol.SessionApproval
				if err := json.Unmarshal(listReply.Payload, &approvals); err != nil || len(approvals) == 0 || approvals[0].TaskId == "" || approvals[0].ToolCallId == "" {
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
				_, resolveErr := s.Bridge.Call(context.Background(), protocol.EndpointSessionApprovalResolve.Op(), protocol.SessionApprovalResolveInput{
					Id:         targetSessID,
					TaskId:     ap.TaskId,
					ToolCallId: ap.ToolCallId,
					Approved:   true,
				})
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

		// Eval creation row
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
			eInp := components.TextField(st.EvalWantInput, locales.AgentsRecordSessionEvalExpectation(), p)
			eInp.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.FontSize(12))
			components.ActionButton(locales.AgentsCreateEval(), components.ButtonSecondary, p).OnClick(func() {
				if sessID == "" {
					return
				}
				want := strings.TrimSpace(st.EvalWantInput.Get())
				if want == "" {
					want = ag.Name + " check"
				}
				var callErr error
				if s.Bridge != nil {
					_, callErr = s.Bridge.Call(context.Background(), protocol.EndpointSessionEvalCreate.Op(), protocol.SessionEvalRequest{
						Id:   &sessID,
						On:   protocol.JsNumber(1),
						Want: want,
					})
				}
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

		// Quick issue comment & status transition row
		if targetIssueID != "" {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
				cInp := components.TextField(st.IssueCommentInput, locales.AgentsCommentOnAssignedIssue(), p)
				cInp.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.FontSize(12))
				components.ActionButton(locales.AgentsComment(), components.ButtonSecondary, p).OnClick(func() {
					txt := strings.TrimSpace(st.IssueCommentInput.Get())
					if txt == "" {
						return
					}
					var callErr error
					if s.Bridge != nil {
						_, callErr = s.Bridge.Call(context.Background(), protocol.EndpointIssueCommentCreate.Op(), protocol.IssueCommentCreateInput{
							Id:   targetIssueID,
							Text: txt,
						})
					}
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
				components.ActionButton(locales.AgentsMoveToReview(), components.ButtonSecondary, p).OnClick(func() {
					var callErr error
					if s.Bridge != nil {
						agID := ag.Id
						_, callErr = s.Bridge.Call(context.Background(), protocol.EndpointIssueStatusUpdate.Op(), protocol.IssueStatusUpdateInput{
							Id:     targetIssueID,
							Status: protocol.IssueStatusInReview,
							Agent:  &agID,
						})
					}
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
						myui.Text(notice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Berry))
					})
			} else {
				myui.Text(notice).Label("agents-action-notice").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.OkInk))
			}
		}
	})
}

func updateAgentProfile(s *shell.Shell, st *Page, updated protocol.Agent) {
	if s.Bridge != nil {
		reply, err := s.Bridge.Call(context.Background(), protocol.EndpointAgentUpdate.Op(), updated)
		if err != nil {
			st.mu.Lock()
			st.lastActionNotice = locales.BoardUpdateFailed() + err.Error()
			st.lastActionIsErr = true
			st.mu.Unlock()
			return
		}
		if len(reply.Payload) > 0 {
			var got protocol.Agent
			if json.Unmarshal(reply.Payload, &got) == nil && got.Id != "" {
				updated = got
			}
		}
	}
	st.mu.Lock()
	for i := range st.agents {
		if st.agents[i].Id == updated.Id {
			st.agents[i] = updated
			break
		}
	}
	st.lastActionIsErr = false
	st.mu.Unlock()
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
	if s.Bridge != nil {
		if _, err := s.Bridge.Call(context.Background(), protocol.EndpointAgentDelete.Op(), protocol.AgentDeleteInput{Id: id}); err != nil {
			st.mu.Lock()
			st.confirmDeleteAgentID = ""
			st.lastActionNotice = locales.BoardDeleteFailed() + err.Error()
			st.lastActionIsErr = true
			st.mu.Unlock()
			return
		}
	}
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
	notifyAgentDeletedUndo(s, st, removedName, cachedJSON)
}

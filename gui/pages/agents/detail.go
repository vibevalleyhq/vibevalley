package agents

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func renderAgentQuickDetailCard(s *state.App, p design.Palette, st *Page, ag protocol.Agent, rt protocol.RuntimeInfo, allRuntimes []protocol.RuntimeInfo) {
	rtName := rt.Preset.Label
	if rtName == "" {
		rtName = ag.Runtime
	}
	isDefaultOrch := ag.Id == "orchestrator" || ag.Code == "O-01"
	confirmDel := st.confirmDeleteAgentID == ag.Id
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
						if s != nil {
							s.Navigate("/channels?dm=" + url.QueryEscape(ag.Id))
						}
					})
					rtRefreshing := st.isRuntimeRefreshing(ag.Runtime)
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
								st.bump(s)
							})
							design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Label("agent-delete-cancel").OnClick(func() {
								st.confirmDeleteAgentID = ""
								st.bump(s)
							})
						} else {
							design.ActionButton(locales.CommonDelete(), design.ButtonDanger, p).Label("agent-delete").OnClick(func() {
								st.confirmDeleteAgentID = ag.Id
								st.bump(s)
							})
						}
					}
					design.IconButton("close", locales.AgentsCloseDetail(), false, p).OnClick(func() {
						st.selectedAgentID = ""
						st.confirmDeleteAgentID = ""
						st.bump(s)
					})
				})
			})
			if confirmDel {
				design.Text(locales.AgentsDeleteImpact(ag.Name), design.RoleBody, p, style.TextColor(p.WarnInk), style.Width(style.Percent(100))).Label("agent-delete-impact")
			}
			renderAgentConfigForm(s, p, st, ag, allRuntimes)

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

func renderAgentSessionAndIssueOps(s *state.App, p design.Palette, st *Page, ag protocol.Agent) {
	sessID := st.activeSessionByAgent[ag.Id]
	notice := st.lastActionNotice
	noticeIsErr := st.lastActionIsErr

	if sessID == "" && s != nil && s.Store != nil && s.Store.Sessions != nil {
		for _, sv := range s.Store.Sessions.Get().Sessions {
			if sv.Profile != nil && *sv.Profile == ag.Id {
				sessID = sv.Id
				break
			}
		}
	}
	targetIssueID := ""
	if s != nil && s.Store != nil && s.Store.Board != nil {
		for _, iss := range s.Store.Board.Get().Issues {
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
					st.bump(s)
					return
				}
				prof := ag.Id
				title := ag.Name
				req := protocol.SessionOpenWorkspaceInput{
					Runtime: ag.Runtime,
					Profile: &prof,
					Title:   &title,
				}
				s.CallOp(st.ensureTasks(), "agents-open-workspace-"+ag.Id, 15*time.Second, protocol.OpSessionOpenWorkspace, req, func(ws protocol.SessionWorkspace, err error) {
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
					st.bump(s)
				})
			})

			if sessID != "" {
				zh := s != nil && s.LocaleCode() == "zh"
				design.ActionButtonWithIcon("clock", design.PickLocale(zh, "查看轨迹", "Open Trajectory"), design.ButtonSecondary, p).
					Label("agent-open-trajectory").
					OnClick(func() {
						s.OpenTarget(state.RouteSessions, sessID)
					})
			}

			design.ActionButtonWithIcon("stop", locales.AgentsStopSession(), design.ButtonSecondary, p).OnClick(func() {
				if sessID == "" {
					return
				}
				if s.Bridge == nil {
					st.lastActionNotice = locales.AgentsStopSignalSent()
					st.lastActionIsErr = false
					st.bump(s)
					return
				}
				s.CallOpVoid(st.ensureTasks(), "agents-stop-session-"+sessID, 10*time.Second, protocol.OpSessionStop, protocol.SessionStopInput{Id: sessID}, func(callErr error) {
					if callErr != nil {
						st.lastActionNotice = locales.ChannelsError() + ": " + callErr.Error()
						st.lastActionIsErr = true
					} else {
						st.lastActionNotice = locales.AgentsStopSignalSent()
						st.lastActionIsErr = false
					}
					st.bump(s)
				})
			})

			design.ActionButtonWithIcon("close", locales.AgentsCloseWorkspace(), design.ButtonGhost, p).OnClick(func() {
				if sessID == "" {
					return
				}
				if s.Bridge == nil {
					delete(st.activeSessionByAgent, ag.Id)
					st.lastActionNotice = locales.AgentsWorkspaceClosed()
					st.lastActionIsErr = false
					st.bump(s)
					return
				}
				s.CallOpVoid(st.ensureTasks(), "agents-close-workspace-"+sessID, 10*time.Second, protocol.OpSessionCloseWorkspace, protocol.SessionCloseWorkspaceInput{Id: sessID}, func(callErr error) {
					if callErr != nil {
						st.lastActionNotice = locales.ChannelsError() + ": " + callErr.Error()
						st.lastActionIsErr = true
					} else {
						delete(st.activeSessionByAgent, ag.Id)
						st.lastActionNotice = locales.AgentsWorkspaceClosed()
						st.lastActionIsErr = false
					}
					st.bump(s)
				})
			})

			design.ActionButtonWithIcon("check", locales.AgentsApproveTool(), design.ButtonSecondary, p).OnClick(func() {
				if sessID == "" || s.Bridge == nil {
					return
				}
				s.CallOp(st.ensureTasks(), "agents-approval-list-"+sessID, 10*time.Second, protocol.OpSessionApprovalList, protocol.SessionApprovalListInput{Id: &sessID}, func(approvals []protocol.SessionApproval, listErr error) {
					if listErr != nil {
						st.lastActionNotice = locales.ChannelsError() + ": " + listErr.Error()
						st.lastActionIsErr = true
						st.bump(s)
						return
					}
					if len(approvals) == 0 || approvals[0].TaskId == "" || approvals[0].ToolCallId == "" {
						st.lastActionNotice = locales.ChannelsError()
						st.lastActionIsErr = true
						st.bump(s)
						return
					}
					ap := approvals[0]
					targetSessID := sessID
					if ap.Id != "" {
						targetSessID = ap.Id
					}
					s.CallOpVoid(st.ensureTasks(), "agents-approval-resolve-"+targetSessID, 10*time.Second, protocol.OpSessionApprovalResolve, protocol.SessionApprovalResolveInput{
						Id:         targetSessID,
						TaskId:     ap.TaskId,
						ToolCallId: ap.ToolCallId,
						Approved:   true,
					}, func(resolveErr error) {
						if resolveErr != nil {
							st.lastActionNotice = locales.ChannelsError() + ": " + resolveErr.Error()
							st.lastActionIsErr = true
						} else {
							st.lastActionNotice = locales.AgentsApprovalResolved()
							st.lastActionIsErr = false
						}
						st.bump(s)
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
				want := strings.TrimSpace(st.EvalWantInput.Peek())
				if want == "" {
					want = ag.Name + " check"
				}
				if s.Bridge == nil {
					st.EvalWantInput.Set("")
					st.lastActionNotice = locales.AgentsEvalCaseCreated()
					st.lastActionIsErr = false
					st.bump(s)
					return
				}
				s.CallOp(st.ensureTasks(), "agents-create-eval-"+sessID, 10*time.Second, protocol.OpSessionEvalCreate, protocol.SessionEvalRequest{
					Id:   &sessID,
					On:   protocol.JsNumber(1),
					Want: want,
				}, func(_ protocol.SessionEval, callErr error) {
					if callErr != nil {
						st.lastActionNotice = locales.BoardCreateFailed() + callErr.Error()
						st.lastActionIsErr = true
						st.bump(s)
						return
					}
					st.EvalWantInput.Set("")
					st.lastActionNotice = locales.AgentsEvalCaseCreated()
					st.lastActionIsErr = false
					st.bump(s)
				})
			})
		})

		// Quick issue comment & status transition row
		if targetIssueID != "" {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
				cInp := design.TextField(st.IssueCommentInput, locales.AgentsCommentOnAssignedIssue(), p)
				cInp.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.FontSize(12))
				design.ActionButton(locales.AgentsComment(), design.ButtonSecondary, p).OnClick(func() {
					txt := strings.TrimSpace(st.IssueCommentInput.Peek())
					if txt == "" {
						return
					}
					if s.Bridge == nil {
						st.IssueCommentInput.Set("")
						st.lastActionNotice = locales.AgentsIssueCommentPosted()
						st.lastActionIsErr = false
						st.bump(s)
						return
					}
					s.CallOp(st.ensureTasks(), "agents-issue-comment-"+string(targetIssueID), 10*time.Second, protocol.OpIssueCommentCreate, protocol.IssueCommentCreateInput{
						Id:   targetIssueID,
						Text: txt,
					}, func(_ protocol.Applied, callErr error) {
						if callErr != nil {
							st.lastActionNotice = locales.BoardCommentFailed() + callErr.Error()
							st.lastActionIsErr = true
							st.bump(s)
							return
						}
						st.IssueCommentInput.Set("")
						st.lastActionNotice = locales.AgentsIssueCommentPosted()
						st.lastActionIsErr = false
						st.bump(s)
					})
				})
				design.ActionButton(locales.AgentsMoveToReview(), design.ButtonSecondary, p).OnClick(func() {
					if s.Bridge == nil {
						s.Navigate("/board/" + url.PathEscape(string(targetIssueID)))
						st.lastActionNotice = locales.AgentsIssueStatusUpdated()
						st.lastActionIsErr = false
						st.bump(s)
						return
					}
					agID := ag.Id
					s.CallOp(st.ensureTasks(), "agents-issue-review-"+string(targetIssueID), 10*time.Second, protocol.OpIssueStatusUpdate, protocol.IssueStatusUpdateInput{
						Id:     targetIssueID,
						Status: protocol.IssueStatusInReview,
						Agent:  &agID,
					}, func(_ protocol.AppliedIssue, callErr error) {
						if callErr != nil {
							st.lastActionNotice = locales.BoardUpdateFailed() + callErr.Error()
							st.lastActionIsErr = true
							st.bump(s)
							return
						}
						s.Navigate("/board/" + url.PathEscape(string(targetIssueID)))
						st.lastActionNotice = locales.AgentsIssueStatusUpdated()
						st.lastActionIsErr = false
						st.bump(s)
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

func refreshAgentRuntimeAsync(s *state.App, st *Page, runtimeID string) {
	rtID := strings.TrimSpace(runtimeID)
	if s == nil || s.Bridge == nil || rtID == "" {
		st.lastActionNotice = locales.AgentsRuntimeRefreshTriggered()
		st.lastActionIsErr = false
		st.bump(s)
		return
	}
	key := strings.ToLower(rtID)
	if st.refreshingRuntimes[key] {
		return
	}
	st.refreshingRuntimes[key] = true
	s.CallOp(st.ensureTasks(), "agents-refresh-runtime-"+rtID, 35*time.Second, protocol.OpRuntimeRefresh, protocol.RuntimeRefreshInput{Id: rtID}, func(updated protocol.RuntimeInfo, callErr error) {
		delete(st.refreshingRuntimes, key)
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
				st.hasProbedModels = state.RuntimesHaveLiveModels(st.runtimes)
			}
			st.lastActionNotice = locales.AgentsRuntimeRefreshTriggered()
			st.lastActionIsErr = false
		}
		st.bump(s)
	})
}

func updateAgentProfile(s *state.App, st *Page, updated protocol.Agent) {
	applyLocal := func(next protocol.Agent) {
		for i := range st.agents {
			if st.agents[i].Id == next.Id {
				st.agents[i] = next
				break
			}
		}
		if st.selectedAgentID == next.Id && st.editDraft != nil {
			st.editDraft.Commit(agentEditDraftFrom(next))
		}
		st.lastActionIsErr = false
	}
	if s == nil || s.Bridge == nil {
		applyLocal(updated)
		return
	}
	s.CallOp(st.ensureTasks(), "agents-update-"+updated.Id, 10*time.Second, protocol.OpAgentUpdate, updated, func(got protocol.Agent, err error) {
		if err != nil {
			st.lastActionNotice = locales.BoardUpdateFailed() + err.Error()
			st.lastActionIsErr = true
			st.bump(s)
			return
		}
		if got.Id != "" {
			updated = got
		}
		applyLocal(updated)
		st.bump(s)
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

func deleteAgentByID(s *state.App, st *Page, id string) {
	var cachedJSON []byte
	var removedName string
	for _, ag := range st.agents {
		if ag.Id == id {
			removedName = ag.Name
			cachedJSON = marshalAgentForUndo(ag)
			break
		}
	}

	applyDelete := func() {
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
		notifyAgentDeletedUndo(s, st, removedName, cachedJSON)
	}

	if s == nil || s.Bridge == nil {
		applyDelete()
		return
	}
	s.CallOpVoid(st.ensureTasks(), "agents-delete-"+id, 10*time.Second, protocol.OpAgentDelete, protocol.AgentDeleteInput{Id: id}, func(err error) {
		if err != nil {
			st.confirmDeleteAgentID = ""
			st.lastActionNotice = locales.BoardDeleteFailed() + err.Error()
			st.lastActionIsErr = true
			st.bump(s)
			return
		}
		applyDelete()
		st.bump(s)
	})
}

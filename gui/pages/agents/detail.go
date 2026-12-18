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

	if activeSess == "" {
		activeSess = findAgentBridgeSessionID(s, ag.Id)
	}
	rtLabel := rtMap[ag.Runtime].Preset.Label
	if rtLabel == "" {
		rtLabel = ag.Runtime
	}
	ready := isAgentRuntimeReady(ag, rtMap)
	isOrch := ag.Role == protocol.AgentRoleOrchestrator

	myui.Column().
		Label("agent-detail-card").
		Style(style.Width(style.Percent(100)), style.Gap(16)).
		Children(func() {
			renderAgentHeroHeaderCard(s, p, st, ag, rtLabel, activeSess, confirmDelID, ready, isOrch, zh)
			renderAgentDetailTabBar(s, p, st, activeTab, notice, noticeIsErr, zh)
			if notice != "" && noticeIsErr {
				renderAgentActionErrorBanner(p, notice)
			}
			renderAgentDetailTabBody(s, p, st, ag, runtimes, activeTab)
		})
}

func findAgentBridgeSessionID(s *shell.Shell, agentID string) string {
	if s == nil || s.Bridge == nil || s.Bridge.Sessions() == nil {
		return ""
	}
	for _, sv := range s.Bridge.Sessions().Sessions {
		if sv.Profile != nil && *sv.Profile == agentID {
			return sv.Id
		}
	}
	return ""
}

func renderAgentHeroHeaderCard(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	rtLabel, activeSess, confirmDelID string,
	ready, isOrch, zh bool,
) {
	avatarHint := agentAvatarHint(ag)
	if isOrch {
		avatarHint = "avatar-orchestrator"
	}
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
			renderAgentIdentitySummary(s, p, ag, rtLabel, avatarHint, ready, isOrch, zh)
			renderAgentHeroActions(s, p, st, ag, activeSess, confirmDelID, isOrch, zh)
		})
		if confirmDelID == ag.Id {
			renderAgentDeleteImpactRow(s, p, st, ag)
		}
	})
}

func renderAgentIdentitySummary(
	s *shell.Shell,
	p design.Palette,
	ag protocol.Agent,
	rtLabel, avatarHint string,
	ready, isOrch, zh bool,
) {
	roleLbl := design.PickLocale(zh, "执行队友", "Worker")
	if isOrch {
		roleLbl = design.PickLocale(zh, "编排队友", "Orchestrator")
	}
	myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Start), style.Gap(12)).Children(func() {
		design.AgentAvatar(ag.Name, avatarHint, 42, p)
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(5)).Children(func() {
			myui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(7)).Children(func() {
				design.Text(ag.Name, design.RoleHeading, p, style.FontSize(16), style.FontWeight(design.FontWeightSemibold), style.SingleLine(true))
				if ag.Code != "" {
					renderAgentCodeMono("@"+ag.Code, p)
				}
				design.Tag(roleLbl, design.TagToneNeutral, p)
				if ag.Runtime != "" {
					renderAgentRuntimeBadge(p, ag.Runtime, rtLabel, ready)
				}
			})
			if strings.TrimSpace(ag.Duty) != "" {
				design.Text(ag.Duty, design.RoleMuted, p)
			}
			renderAgentCapabilityPills(s, p, ag)
		})
	})
}

func renderAgentRuntimeBadge(p design.Palette, runtimeID, rtLabel string, ready bool) {
	dotCol := p.Leaf
	if !ready {
		dotCol = p.Berry
	}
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
		design.EngineLogo(runtimeID, 13, p)
		design.StatusDot(5, dotCol)
		design.Text(rtLabel, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
	})
}

func renderAgentHeroActions(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	activeSess, confirmDelID string,
	isOrch, zh bool,
) {
	myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(8)).Children(func() {
		if !isOrch {
			renderAgentEnabledToggle(s, p, st, ag, zh)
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
}

func renderAgentEnabledToggle(s *shell.Shell, p design.Palette, st *Page, ag protocol.Agent, zh bool) {
	stateTxt, stateCol := design.PickLocale(zh, "已启用", "On"), p.OkInk
	if !ag.Enabled {
		stateTxt, stateCol = design.PickLocale(zh, "已停用", "Off"), p.Muted
	}
	myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
		design.Text(stateTxt, design.RoleCaption, p, style.TextColor(stateCol), style.SingleLine(true))
		design.ToggleSwitch(ag.Enabled, "agent-edit-enabled", func() {
			toggleAgentEnabled(s, st, ag.Id)
			st.setActionNotice(s, design.PickLocale(zh, "已自动保存", "Saved automatically"), false)
		}, p)
	})
}

func renderAgentDeleteImpactRow(s *shell.Shell, p design.Palette, st *Page, ag protocol.Agent) {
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

func renderAgentDetailTabBar(s *shell.Shell, p design.Palette, st *Page, activeTab, notice string, noticeIsErr, zh bool) {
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
}

func renderAgentActionErrorBanner(p design.Palette, notice string) {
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

func renderAgentDetailTabBody(
	s *shell.Shell,
	p design.Palette,
	st *Page,
	ag protocol.Agent,
	runtimes []protocol.RuntimeInfo,
	activeTab string,
) {
	cardAttrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Radius(12),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Padding(16, 18, 18, 18),
	}
	switch activeTab {
	case "memory":
		myui.Column().Style(cardAttrs...).Children(func() {
			renderAgentMemoryPanel(s, p, st, ag)
		})
	case "ops":
		myui.Column().Style(cardAttrs...).Children(func() {
			renderAgentSessionAndIssueOps(s, p, st, ag)
		})
	default:
		renderAgentConfigForm(s, p, st, ag, runtimes)
	}
}

func (st *Page) setActionNotice(s *shell.Shell, msg string, isErr bool) {
	st.mu.Lock()
	st.lastActionNotice = msg
	st.lastActionIsErr = isErr
	st.mu.Unlock()
	if s != nil {
		s.MarkDirty()
	}
}

func resolveAgentOpsTargets(s *shell.Shell, st *Page, agentID string) (sessID, targetIssueID string) {
	st.mu.Lock()
	sessID = st.activeSessionByAgent[agentID]
	st.mu.Unlock()

	if sessID == "" && s != nil && s.Bridge != nil && s.Bridge.Sessions() != nil {
		for _, sv := range s.Bridge.Sessions().Sessions {
			if sv.Profile != nil && *sv.Profile == agentID {
				sessID = sv.Id
				break
			}
		}
	}
	if s != nil && s.Bridge != nil && s.Bridge.Board() != nil {
		for _, iss := range s.Bridge.Board().Issues {
			if iss.Owner != nil && iss.Owner.Id == agentID {
				return sessID, iss.Id
			}
			if targetIssueID == "" {
				targetIssueID = iss.Id
			}
		}
	}
	return sessID, targetIssueID
}

func renderAgentSessionAndIssueOps(s *shell.Shell, p design.Palette, st *Page, ag protocol.Agent) {
	zh := s != nil && s.LocaleCode() == "zh"
	sessID, targetIssueID := resolveAgentOpsTargets(s, st, ag.Id)

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(16)).Children(func() {
		renderAgentWorkspaceSessionSection(s, p, st, ag, sessID, zh)
		renderAgentEvalSection(s, p, st, ag, sessID, zh)
		if targetIssueID != "" {
			renderAgentIssueShortcutSection(s, p, st, ag, targetIssueID, zh)
		}
	})
}

func renderAgentWorkspaceSessionSection(s *shell.Shell, p design.Palette, st *Page, ag protocol.Agent, sessID string, zh bool) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		design.Text(design.PickLocale(zh, "工作区会话控制", "Workspace Session"), design.RoleHeading, p)
		design.Text(design.PickLocale(zh, "手动开启、停止或批准该队友的工作区执行会话。", "Start, stop, inspect, or resolve pending approvals for this teammate's workspace session."), design.RoleMuted, p)
		myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			design.ActionButtonWithIcon("terminal", locales.AgentsOpenWorkspace(), design.ButtonSecondary, p).OnClick(func() {
				openAgentWorkspaceSession(s, st, ag)
			})
			if sessID != "" {
				design.ActionButtonWithIcon("clock", design.PickLocale(zh, "查看轨迹", "Open Trajectory"), design.ButtonSecondary, p).
					Label("agent-open-trajectory-ops").
					OnClick(func() { s.OpenTarget(shell.RouteSessions, sessID) })
			}
			design.ActionButtonWithIcon("stop", locales.AgentsStopSession(), design.ButtonSecondary, p).OnClick(func() {
				stopAgentWorkspaceSession(s, st, sessID)
			})
			design.ActionButtonWithIcon("close", locales.AgentsCloseWorkspace(), design.ButtonGhost, p).OnClick(func() {
				closeAgentWorkspaceSession(s, st, ag.Id, sessID)
			})
			design.ActionButtonWithIcon("check", locales.AgentsApproveTool(), design.ButtonSecondary, p).OnClick(func() {
				approveNextAgentToolCall(s, st, sessID)
			})
		})
	})
}

func openAgentWorkspaceSession(s *shell.Shell, st *Page, ag protocol.Agent) {
	if s == nil || s.Bridge == nil {
		if s != nil {
			s.MarkDirty()
		}
		return
	}
	prof, title := ag.Id, ag.Name
	req := protocol.SessionOpenWorkspaceInput{Runtime: ag.Runtime, Profile: &prof, Title: &title}
	shell.RequestServer(s, "agent-open-workspace-"+ag.Id, 15*time.Second, protocol.EndpointSessionOpenWorkspace, req, func(ws protocol.SessionWorkspace, err error) {
		if err != nil {
			st.setActionNotice(s, locales.ChannelsError()+": "+err.Error(), true)
			return
		}
		if ws.Id != "" {
			st.mu.Lock()
			if st.activeSessionByAgent == nil {
				st.activeSessionByAgent = make(map[string]string)
			}
			st.activeSessionByAgent[ag.Id] = ws.Id
			st.mu.Unlock()
			st.setActionNotice(s, locales.AgentsOpenedSession()+ws.Id, false)
			return
		}
		s.MarkDirty()
	})
}

func stopAgentWorkspaceSession(s *shell.Shell, st *Page, sessID string) {
	if sessID == "" {
		return
	}
	if s == nil || s.Bridge == nil {
		st.setActionNotice(s, locales.AgentsStopSignalSent(), false)
		return
	}
	s.RunServerAction("agent-stop-session-"+sessID, 10*time.Second, protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sessID}, func(_ bridge.CallReply, callErr error) {
		if callErr != nil {
			st.setActionNotice(s, locales.ChannelsError()+": "+callErr.Error(), true)
			return
		}
		st.setActionNotice(s, locales.AgentsStopSignalSent(), false)
	})
}

func closeAgentWorkspaceSession(s *shell.Shell, st *Page, agentID, sessID string) {
	if sessID == "" {
		return
	}
	if s == nil || s.Bridge == nil {
		st.mu.Lock()
		delete(st.activeSessionByAgent, agentID)
		st.mu.Unlock()
		st.setActionNotice(s, locales.AgentsWorkspaceClosed(), false)
		return
	}
	s.RunServerAction("agent-close-workspace-"+sessID, 10*time.Second, protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: sessID}, func(_ bridge.CallReply, callErr error) {
		if callErr != nil {
			st.setActionNotice(s, locales.ChannelsError()+": "+callErr.Error(), true)
			return
		}
		st.mu.Lock()
		delete(st.activeSessionByAgent, agentID)
		st.mu.Unlock()
		st.setActionNotice(s, locales.AgentsWorkspaceClosed(), false)
	})
}

func approveNextAgentToolCall(s *shell.Shell, st *Page, sessID string) {
	if sessID == "" || s == nil || s.Bridge == nil {
		return
	}
	shell.RequestServer(s, "agent-approval-list-"+sessID, 10*time.Second, protocol.EndpointSessionApprovalList, protocol.SessionApprovalListInput{Id: &sessID}, func(approvals []protocol.SessionApproval, listErr error) {
		if listErr != nil {
			st.setActionNotice(s, locales.ChannelsError()+": "+listErr.Error(), true)
			return
		}
		if len(approvals) == 0 || approvals[0].TaskId == "" || approvals[0].ToolCallId == "" {
			st.setActionNotice(s, locales.ChannelsError(), true)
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
			if resolveErr != nil {
				st.setActionNotice(s, locales.ChannelsError()+": "+resolveErr.Error(), true)
				return
			}
			st.setActionNotice(s, locales.AgentsApprovalResolved(), false)
		})
	})
}

func renderAgentEvalSection(s *shell.Shell, p design.Palette, st *Page, ag protocol.Agent, sessID string, zh bool) {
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
				createAgentSessionEval(s, st, ag.Name, sessID)
			})
		})
	})
}

func createAgentSessionEval(s *shell.Shell, st *Page, agentName, sessID string) {
	if sessID == "" {
		return
	}
	want := strings.TrimSpace(st.EvalWantInput.Get())
	if want == "" {
		want = agentName + " check"
	}
	if s == nil || s.Bridge == nil {
		st.EvalWantInput.Set("")
		st.setActionNotice(s, locales.AgentsEvalCaseCreated(), false)
		return
	}
	s.RunServerAction("agent-create-eval-"+sessID, 10*time.Second, protocol.EndpointSessionEvalCreate.Op(), protocol.SessionEvalRequest{
		Id:   &sessID,
		On:   protocol.JsNumber(1),
		Want: want,
	}, func(_ bridge.CallReply, callErr error) {
		if callErr != nil {
			st.setActionNotice(s, locales.BoardCreateFailed()+callErr.Error(), true)
			return
		}
		st.EvalWantInput.Set("")
		st.setActionNotice(s, locales.AgentsEvalCaseCreated(), false)
	})
}

func renderAgentIssueShortcutSection(s *shell.Shell, p design.Palette, st *Page, ag protocol.Agent, targetIssueID string, zh bool) {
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
				postAgentIssueComment(s, st, targetIssueID)
			})
			design.ActionButton(locales.AgentsMoveToReview(), design.ButtonSecondary, p).OnClick(func() {
				moveAgentIssueToReview(s, st, ag.Id, targetIssueID)
			})
		})
	})
}

func postAgentIssueComment(s *shell.Shell, st *Page, targetIssueID string) {
	txt := strings.TrimSpace(st.IssueCommentInput.Get())
	if txt == "" {
		return
	}
	if s == nil || s.Bridge == nil {
		st.IssueCommentInput.Set("")
		st.setActionNotice(s, locales.AgentsIssueCommentPosted(), false)
		return
	}
	s.RunServerAction("agent-issue-comment-"+targetIssueID, 10*time.Second, protocol.EndpointIssueCommentCreate.Op(), protocol.IssueCommentCreateInput{
		Id:   targetIssueID,
		Text: txt,
	}, func(_ bridge.CallReply, callErr error) {
		if callErr != nil {
			st.setActionNotice(s, locales.BoardCommentFailed()+callErr.Error(), true)
			return
		}
		st.IssueCommentInput.Set("")
		st.setActionNotice(s, locales.AgentsIssueCommentPosted(), false)
	})
}

func moveAgentIssueToReview(s *shell.Shell, st *Page, agentID, targetIssueID string) {
	if s == nil || s.Bridge == nil {
		if st.OnSelectIssue != nil {
			st.OnSelectIssue(targetIssueID)
		}
		st.setActionNotice(s, locales.AgentsIssueStatusUpdated(), false)
		return
	}
	agID := agentID
	s.RunServerAction("agent-issue-review-"+targetIssueID, 10*time.Second, protocol.EndpointIssueStatusUpdate.Op(), protocol.IssueStatusUpdateInput{
		Id:     targetIssueID,
		Status: protocol.IssueStatusInReview,
		Agent:  &agID,
	}, func(_ bridge.CallReply, callErr error) {
		if callErr != nil {
			st.setActionNotice(s, locales.BoardUpdateFailed()+callErr.Error(), true)
			return
		}
		if st.OnSelectIssue != nil {
			st.OnSelectIssue(targetIssueID)
		}
		st.setActionNotice(s, locales.AgentsIssueStatusUpdated(), false)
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

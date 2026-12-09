package sessions

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	biztrajectory "vibevalley.dev/vibevalley/gui/components/biz/trajectory"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) renderSessionTrajectory(p components.Palette, s *shell.Shell, sess *protocol.SessionView) {
	if sess == nil {
		components.Card(p, func() {
			myui.Text(locales.SessionsSelectAnActiveSession()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.TextColor(p.Muted),
			)
		})
		return
	}

	sid := string(sess.Id)
	cwd := ""
	if sess.Cwd != nil {
		cwd = strings.TrimSpace(*sess.Cwd)
	}

	pg.mu.RLock()
	evSt := pg.EventPages[sid]
	var proj protocol.SessionTrajectoryProjection
	var hasMore, loadingMore bool
	if evSt != nil {
		proj = evSt.Projection
		hasMore = evSt.HasMore
		loadingMore = evSt.LoadingMore
	} else {
		proj = biztrajectory.EmptyProjection()
	}
	approvals := append([]protocol.SessionApproval(nil), pg.Approvals[sid]...)
	compactRes := pg.CompactResult[sid]
	compactBusy := pg.CompactBusy[sid]
	stopBusy := pg.StopBusy[sid]
	evalBusy := pg.EvalBusy[sid]
	subagentOpened := make(map[string]bool, len(pg.SubagentOpened))
	maps.Copy(subagentOpened, pg.SubagentOpened)
	pg.mu.RUnlock()

	nowMs := time.Now().UnixMilli()
	pg.renderRunHeaderCard(p, s, sess, proj, compactRes, compactBusy, stopBusy)

	if len(approvals) > 0 {
		pg.renderApprovalsStrip(p, s, sid, approvals)
	}

	if sess.Subagents != nil && len(sess.Subagents.Threads) > 0 {
		pg.renderSubagentsSection(p, s, sid, *sess.Subagents, nowMs, subagentOpened)
	}

	biztrajectory.TrajectoryView(p, biztrajectory.TrajectoryViewProps{
		Projection:    proj,
		State:         pg.viewStateFor(sid),
		SessionID:     sid,
		SessionCwd:    cwd,
		NowMs:         nowMs,
		Working:       sess.Phase.Tag == protocol.PhaseKindWorking,
		HasMore:       hasMore,
		LoadingMore:   loadingMore,
		MarkWrongBusy: evalBusy,
		OnLoadOlder: func() {
			pg.loadSessionEventsRPC(s, sid, true)
		},
		OnCopy: func(text string) {
			platform.ClipboardWrite(text)
		},
		OnOpenFile: func(path string, _ int64) {
			pg.openFileFromTrajectory(s, path, false)
		},
		OnOpenDiff: func(path string) {
			pg.openFileFromTrajectory(s, path, true)
		},
		OnMarkWrong: func(req protocol.SessionEvalRequest) {
			pg.markWrongSessionRPC(s, sid, req)
		},
	})
}

func (pg *Page) renderRunHeaderCard(
	p components.Palette,
	s *shell.Shell,
	sess *protocol.SessionView,
	proj protocol.SessionTrajectoryProjection,
	compactRes *protocol.SessionCompactResult,
	compactBusy bool,
	stopBusy bool,
) {
	sid := string(sess.Id)
	title := sess.Name
	if title == "" {
		title = sid
	}
	sub := sess.PhaseText
	if sub == "" {
		sub = sess.Brief
	}
	dotCol := sessionPhaseColor(p, sess.Phase.Tag)
	cwd := ""
	if sess.Cwd != nil {
		cwd = strings.TrimSpace(*sess.Cwd)
	}

	components.Card(p, func() {
		myui.Column().Label("sessions-run-header").Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(10)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(10), style.Grow(1), style.MinWidth(0)).Children(func() {
					components.StatusDot(8, dotCol)
					components.AgentAvatar(title, sess.Runtime, 32, p)
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						myui.Text(title).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(14.5),
							style.FontWeight(600),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						if sub != "" {
							myui.Text(sub).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Muted),
								style.SingleLine(true),
							)
						}
					})
				})

				myui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
					components.PillBadge(sess.Runtime, p)
					if sess.Profile != nil && strings.TrimSpace(*sess.Profile) != "" {
						components.PillBadge(strings.TrimSpace(*sess.Profile), p)
					}
					components.Tag(sessionPhaseLabel(sess.Phase.Tag), sessionPhaseTone(sess.Phase.Tag), p)
				})
			})

			myui.Row().Label("sessions-run-metrics").Style(
				style.Width(style.Percent(100)),
				style.Wrap(true),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Gap(10),
			).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Wrap(true), style.Gap(10)).Children(func() {
					if sess.Telemetry != nil {
						sat := biztrajectory.ContextSaturationOf(*sess.Telemetry)
						if sat.HasContext {
							biztrajectory.ContextSaturationMeter(p, biztrajectory.ContextSaturationMeterProps{
								Saturation: sat,
								TestID:     "sessions-header-saturation",
							})
						}
					}
					metrics := buildRunMetricsLine(sess, proj)
					if metrics != "" {
						myui.Text(metrics).Label("sessions-header-metrics-text").Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					}
				})

				myui.Row().Label("sessions-run-actions").Style(style.Align(style.Center), style.Wrap(true), style.Gap(6)).Children(func() {
					if sess.Phase.Tag == protocol.PhaseKindWorking {
						components.ActionButton("Stop", components.ButtonDanger, p).
							Label("sessions-action-stop").
							Disabled(stopBusy).
							OnClick(func() {
								pg.stopSessionRPC(s, sid)
							})
					}
					components.ActionButton("Compact", components.ButtonSecondary, p).
						Label("sessions-action-compact").
						Disabled(compactBusy).
						OnClick(func() {
							pg.compactSessionRPC(s, sid)
						})
					components.ActionButtonWithIcon("bolt", "Run Code", components.ButtonSecondary, p).
						Label("sessions-action-run-code").
						OnClick(func() {
							pg.CodeModeOpen.Set(true)
						})
					components.ActionButtonWithIcon("shuffle", "Rerun", components.ButtonSecondary, p).
						Label("sessions-action-rerun").
						OnClick(func() {
							opts := pg.buildRerunOptions(s, sess)
							curAgent := ""
							if sess.Profile != nil {
								curAgent = strings.TrimSpace(*sess.Profile)
							}
							pg.RerunTarget.Set(biztrajectory.DefaultRerunTarget(opts, curAgent, sess.Runtime))
							pg.RerunOpen.Set(true)
						})
					if sess.Issue != nil && strings.TrimSpace(string(*sess.Issue)) != "" {
						issueID := strings.TrimSpace(string(*sess.Issue))
						components.ActionButton("Open Issue", components.ButtonGhost, p).
							Label("sessions-action-open-issue").
							OnClick(func() {
								s.Navigate(string(shell.RouteBoard) + "/" + issueID)
							})
					}
					components.ActionButtonWithIcon("terminal", "Open Terminal", components.ButtonGhost, p).
						Label("sessions-action-open-terminal").
						OnClick(func() {
							if s.OnOpenTerminal != nil {
								s.OnOpenTerminal(cwd)
							} else {
								pg.OpenTerminal(s, cwd)
							}
						})
				})
			})

			if compactRes != nil {
				biztrajectory.CompactResultBanner(p, biztrajectory.CompactResultBannerProps{
					Result: *compactRes,
					OnDismiss: func() {
						pg.mu.Lock()
						delete(pg.CompactResult, sid)
						pg.mu.Unlock()
						s.Bump()
					},
				})
			}
		})
	})
}

func buildRunMetricsLine(sess *protocol.SessionView, proj protocol.SessionTrajectoryProjection) string {
	var parts []string
	if totalMs := proj.Summary.ModelMs + proj.Summary.ToolMs; totalMs > 0 {
		parts = append(parts, biztrajectory.SecondsText(totalMs))
	}
	if cny := sessionCostCny(*sess); cny > 0 {
		parts = append(parts, fmt.Sprintf("¥%.2f", cny))
	}
	var inTok, outTok int64
	if sess.Telemetry != nil {
		inTok = sess.Telemetry.InputTokens + sess.Telemetry.CacheReadTokens
		outTok = sess.Telemetry.OutputTokens
	} else {
		inTok = proj.Summary.Input + proj.Summary.CacheRead
		outTok = proj.Summary.Output
	}
	if inTok+outTok > 0 {
		parts = append(parts, fmt.Sprintf("%s/%s tok", biztrajectory.FormatCompactTokens(inTok), biztrajectory.FormatCompactTokens(outTok)))
	} else if sess.Spent != nil && sess.Spent.Tokens > 0 {
		parts = append(parts, biztrajectory.FormatCompactTokens(sess.Spent.Tokens)+" tok")
	}
	if sess.Runs > 0 {
		parts = append(parts, fmt.Sprintf("%d runs", sess.Runs))
	}
	return strings.Join(parts, " · ")
}

func (pg *Page) renderApprovalsStrip(p components.Palette, s *shell.Shell, sid string, approvals []protocol.SessionApproval) {
	myui.Column().
		Label("sessions-approvals-strip").
		Style(
			style.Width(style.Percent(100)),
			style.Gap(8),
			style.Padding(10, 12, 10, 12),
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.WarnSoft),
			style.BorderWidth(1),
			style.BorderColor(p.Wheat),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				components.Icon("lock", 13, p.WarnInk)
				myui.Text(fmt.Sprintf("Pending Tool Approvals (%d)", len(approvals))).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(600),
					style.TextColor(p.WarnInk),
				)
			})
			for _, item := range approvals {
				appr := item
				key := sid + ":" + appr.ToolCallId
				pg.mu.RLock()
				busy := pg.ResolvingApproval[key]
				pg.mu.RUnlock()

				myui.Row().
					Label("sessions-approval-"+appr.ToolCallId).
					Style(
						style.Width(style.Percent(100)),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Gap(10),
						style.Padding(8, 10, 8, 10),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
							myui.Text(appr.ToolName).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.FontWeight(600),
								style.TextColor(p.Ink),
							)
							detail := strings.TrimSpace(appr.Reason)
							if detail == "" {
								detail = strings.TrimSpace(appr.ArgumentsJson)
							}
							if detail != "" {
								myui.Text(detail).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11),
									style.TextColor(p.Muted),
									style.MaxLines(2),
								)
							}
						})
						myui.Row().Style(style.Align(style.Center), style.Gap(6), style.NoShrink(true)).Children(func() {
							components.ActionButton("Approve", components.ButtonPrimary, p).
								Label("sessions-approval-approve-"+appr.ToolCallId).
								Disabled(busy).
								OnClick(func() {
									pg.resolveSessionApprovalRPC(s, sid, appr, true)
								})
							components.ActionButton("Reject", components.ButtonDanger, p).
								Label("sessions-approval-reject-"+appr.ToolCallId).
								Disabled(busy).
								OnClick(func() {
									pg.resolveSessionApprovalRPC(s, sid, appr, false)
								})
						})
					})
			}
		})
}

func (pg *Page) renderSubagentsSection(
	p components.Palette,
	s *shell.Shell,
	sid string,
	sub protocol.SessionSubagents,
	nowMs int64,
	opened map[string]bool,
) {
	components.Card(p, func() {
		biztrajectory.SubagentProgress(p, biztrajectory.SubagentProgressProps{
			Session:  sid,
			Progress: sub,
			NowMs:    nowMs,
			Opened:   opened,
			OnToggleThread: func(threadID string, open bool) {
				key := sid + ":" + sub.Run + ":" + threadID
				pg.mu.Lock()
				if open {
					pg.SubagentOpened[key] = true
				} else {
					delete(pg.SubagentOpened, key)
				}
				pg.mu.Unlock()
				if open {
					pg.loadChildTranscriptRPC(s, sid, threadID)
				}
			},
			RenderThreadLog: func(threadID string) {
				trKey := sid + ":" + threadID
				pg.mu.RLock()
				tr := pg.ChildTranscripts[trKey]
				pg.mu.RUnlock()
				if tr == nil || tr.Loading {
					myui.Text("Loading subagent transcript…").Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Faint),
					)
					return
				}
				if tr.Err != "" {
					myui.Text(tr.Err).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Berry),
					)
					return
				}
				if len(tr.Steps) == 0 {
					myui.Text("No transcript steps recorded.").Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Faint),
					)
					return
				}
				biztrajectory.WorkLog(p, biztrajectory.WorkLogProps{
					Steps: childStepsToEvents(tr.Steps),
					NowMs: nowMs,
				})
			},
		})
	})
}

func (pg *Page) renderSessionDialogs(p components.Palette, s *shell.Shell, snapFn func() sessionsSnapshot) {
	components.Dialog(pg.CodeModeOpen, components.DialogOptions{
		ID:         "sessions-codemode-dialog",
		Title:      "Run Code",
		CloseLabel: "Close",
		Width:      540,
		Body: func() {
			myui.Dynamic(func() {
				trackSessionsSignals(s)
				snap := snapFn()
				sid := snap.SelectedID
				pg.mu.RLock()
				res := pg.RunCodeResult[sid]
				busy := pg.RunCodeBusy[sid]
				pg.mu.RUnlock()
				biztrajectory.CodeModeDialogBody(p, biztrajectory.CodeModeDialogBodyProps{
					Script:  pg.CodeModeScript,
					Result:  res,
					Running: busy,
					OnRun: func(script string) {
						pg.runCodeSessionRPC(s, sid, script)
					},
					OnClose: func() {
						pg.CodeModeOpen.Set(false)
					},
					OnCopy: func(text string) {
						platform.ClipboardWrite(text)
					},
				})
			})
		},
	}, p)

	components.Dialog(pg.RerunOpen, components.DialogOptions{
		ID:         "sessions-rerun-dialog",
		Title:      "Rerun Session",
		CloseLabel: "Close",
		Width:      460,
		Body: func() {
			myui.Dynamic(func() {
				trackSessionsSignals(s)
				snap := snapFn()
				sid := snap.SelectedID
				curAgent, curRuntime := "", ""
				if snap.Selected != nil {
					curRuntime = snap.Selected.Runtime
					if snap.Selected.Profile != nil {
						curAgent = strings.TrimSpace(*snap.Selected.Profile)
					}
				}
				pg.mu.RLock()
				busy := pg.RerunBusy[sid]
				pg.mu.RUnlock()
				biztrajectory.RerunDialogBody(p, biztrajectory.RerunDialogBodyProps{
					Options:        pg.buildRerunOptions(s, snap.Selected),
					CurrentAgent:   curAgent,
					CurrentRuntime: curRuntime,
					Target:         pg.RerunTarget,
					Note:           pg.RerunNote,
					Submitting:     busy,
					OnSubmit: func(target biztrajectory.RerunTarget, label, note string) {
						pg.rerunSessionRPC(s, sid, target, label, note)
					},
					OnCancel: func() {
						pg.RerunOpen.Set(false)
					},
				})
			})
		},
	}, p)
}

func (pg *Page) buildRerunOptions(s *shell.Shell, sess *protocol.SessionView) []biztrajectory.RerunOption {
	seen := map[string]bool{}
	var opts []biztrajectory.RerunOption
	add := func(val, lbl, grp string) {
		if val == "" || seen[val] {
			return
		}
		seen[val] = true
		opts = append(opts, biztrajectory.RerunOption{Value: val, Label: lbl, Group: grp})
	}
	if sess != nil && sess.Profile != nil && strings.TrimSpace(*sess.Profile) != "" {
		prof := strings.TrimSpace(*sess.Profile)
		add("agent:"+prof, prof, "Agents")
	}
	if s != nil && s.Bridge != nil {
		for _, sv := range s.Bridge.Sessions().Sessions {
			if sv.Profile != nil && strings.TrimSpace(*sv.Profile) != "" {
				prof := strings.TrimSpace(*sv.Profile)
				add("agent:"+prof, prof, "Agents")
			}
		}
	}
	for _, rt := range []struct {
		id    string
		label string
	}{
		{"claude", "Claude Code"},
		{"codex", "Codex"},
		{"gemini", "Gemini CLI"},
		{"opencode", "OpenCode"},
	} {
		add("runtime:"+rt.id, rt.label, "Runtimes")
	}
	if sess != nil && strings.TrimSpace(sess.Runtime) != "" {
		rt := strings.TrimSpace(sess.Runtime)
		add("runtime:"+rt, rt, "Runtimes")
	}
	return opts
}

func sessionPhaseColor(p components.Palette, tag protocol.PhaseKind) style.Color {
	switch tag {
	case protocol.PhaseKindWorking:
		return p.Water
	case protocol.PhaseKindDone:
		return p.Leaf
	case protocol.PhaseKindFailed:
		return p.Berry
	case protocol.PhaseKindResting:
		return p.Wheat
	default:
		return p.Idle
	}
}

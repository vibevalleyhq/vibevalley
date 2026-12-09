package views

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type devtoolsDiagState struct {
	mu          sync.Mutex
	targetID    *myui.Signal[string]
	pathInput   *myui.Signal[string]
	lastOutput  string
	rpcDelayMS  uint32
	sliceDelayM uint32
}

var devtoolsStateMu sync.Mutex

func getDevToolsDiagState(w *Workbench) *devtoolsDiagState {
	devtoolsStateMu.Lock()
	defer devtoolsStateMu.Unlock()
	if w != nil && w.devtoolsState != nil {
		return w.devtoolsState
	}
	st := &devtoolsDiagState{
		targetID:  myui.NewSignal(""),
		pathInput: myui.NewSignal(""),
	}
	if w != nil {
		w.devtoolsState = st
	}
	return st
}

func devtoolsRunRPC(s *shell.Shell, st *devtoolsDiagState, op string, payload any) {
	msg := op + ": ok"
	if s != nil && s.Bridge != nil {
		reply, err := s.Bridge.Call(context.Background(), op, payload)
		if err != nil {
			msg = op + ": " + err.Error()
		} else if len(reply.Payload) > 0 {
			snippet := string(reply.Payload)
			if len(snippet) > 160 {
				snippet = snippet[:160] + "..."
			}
			msg = fmt.Sprintf("%s (seq=%d): %s", op, reply.Seq, snippet)
		}
	}
	st.mu.Lock()
	st.lastOutput = msg
	st.mu.Unlock()
	if s != nil {
		s.Bump()
	}
}

func (w *Workbench) renderDevToolsView(s *shell.Shell) {
	p := s.Env.Palette
	dst := getDevToolsDiagState(w)

	myui.Column().
		Label("devtools-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				trackDevToolsSignals(s)
				w.mu.RLock()
				tab := w.DevToolsTab
				w.mu.RUnlock()
				// Single 44px Papertrails toolbar with windowDrag
				myui.Row().
					DragWindow().
					Style(
						style.Height(44),
						style.PaddingX(16),
						style.Gap(8),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Background(p.Page),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							components.Icon("bug", 14, p.Accent)
							myui.Text(locales.DevtoolsDevtoolsInspector()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(600),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
							components.PillBadge(fmt.Sprintf("epoch %d", s.Bridge.Epoch()), p)
						})

						components.SegmentedControl([]components.SegmentedOption{
							{ID: "slices", TestLabel: "6 Slices", Label: locales.Devtools6Slices()},
							{ID: "layers", TestLabel: "LayerStack", Label: "LayerStack"},
							{ID: "cache", TestLabel: "LayoutCache", Label: "LayoutCache"},
							{ID: "vdp", TestLabel: "VDP Gates", Label: "VDP Gates"},
							{ID: "optimistic", TestLabel: "Optimistic Queue", Label: locales.DevtoolsOptimisticQueue()},
							{ID: "rpc", TestLabel: "RPC Diagnostics", Label: locales.DevtoolsRpcDiagnostics()},
						}, tab, func(id string) {
							w.mu.Lock()
							w.DevToolsTab = id
							w.mu.Unlock()
							s.Bump()
						}, p)
					})
			})

			myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
				persistentScroll(p, s, "devtools:main", func() {
					trackDevToolsSignals(s)
					w.mu.RLock()
					tab := w.DevToolsTab
					w.mu.RUnlock()
					components.PageBody(components.PageWidthManage, p, func() {
						myui.Column().
							Style(style.Width(style.Percent(100)), style.Gap(12)).
							Children(func() {
								switch tab {
								case "layers":
									settingsCard(p, func() {
										myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
											settingsSectionTitle(p, "LayerStack 弹层治理栈", "单一 Esc 关闭栈，确保右键菜单/抽屉/命令面板零残留")
											myui.Textf("Active dismissible layers: %d", s.Env.Layers.Len()).Style(
												style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Ink))
											components.ActionButton("Dismiss Top Layer (Esc)", components.ButtonSecondary, p).OnClick(func() {
												s.Env.Layers.HandleEscape()
												s.Bump()
											})
										})
									})
								case "cache":
									stats := s.Env.LayoutCache.Stats()
									settingsCard(p, func() {
										myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
											settingsSectionTitle(p, "LayoutCache 文本排版缓存", "LRU 宽度量化缓存命中率监控")
											myui.Textf("Entries: %d · Hits: %d · Misses: %d · Evictions: %d",
												stats.Entries, stats.Hits, stats.Misses, stats.Evictions).Style(
												style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Ink))
											components.ActionButton("Clear LayoutCache", components.ButtonSecondary, p).OnClick(func() {
												s.Env.LayoutCache.Clear()
												s.Bump()
											})
										})
									})
								case "vdp":
									eps := env.DiscoverLocalDebugEndpoints(nil)
									settingsCard(p, func() {
										myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
											settingsSectionTitle(p, "VDP 实机探针端点", "本机隔离调试协议通道发现")
											myui.Textf("Discovered local VDP endpoints: %d", len(eps)).Style(
												style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Ink))
											for _, ep := range eps {
												line := fmt.Sprintf("PID %d · %s · channel=%s", ep.Pid, ep.HttpUrl, ep.Channel)
												if ep.AutomationSocket != "" {
													line += " · auto=" + ep.AutomationSocket
												}
												myui.Text(line).Style(
													style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
											}
										})
									})
								case "optimistic":
									var pending []bridge.OptimisticIntent
									for _, kind := range []protocol.SliceKind{
										protocol.SliceKindBoard,
										protocol.SliceKindSessions,
										protocol.SliceKindCollab,
										protocol.SliceKindInbox,
										protocol.SliceKindOps,
										protocol.SliceKindFarm,
									} {
										pending = append(pending, s.Bridge.Optimistic().PendingForSlice(kind)...)
									}
									settingsCard(p, func() {
										myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
											settingsSectionTitle(p, "Optimistic Queue 乐观更新队列", "等待服务端 Slice Seq 确认的待提交意图")
											myui.Textf("Pending optimistic intents: %d", len(pending)).Style(
												style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Ink))
											for _, intent := range pending {
												myui.Textf("[%s] %s — %s (reply seq=%d)",
													intent.Slice, intent.RequestKey, intent.Label, intent.ReplySeq).Style(
													style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Accent))
											}
										})
									})
								case "rpc":
									renderDevToolsRPCDiagnostics(s, p, dst)
								default:
									board := s.Bridge.Board()
									sessions := s.Bridge.Sessions()
									collab := s.Bridge.Collab()
									inbox := s.Bridge.Inbox()
									ops := s.Bridge.Ops()
									farm := s.Bridge.Farm()
									rows := []struct {
										name   string
										seq    int64
										detail string
										tone   components.TagTone
									}{
										{"board", board.Seq, fmt.Sprintf("issues=%d · slots=%d/%d", len(board.Issues), board.BoardSummary.RunningSlots, board.BoardSummary.MaxRunning), components.TagToneOk},
										{"sessions", sessions.Seq, fmt.Sprintf("sessions=%d · machines=%d", len(sessions.Sessions), len(sessions.Machines)), components.TagToneInfo},
										{"collab", collab.Seq, fmt.Sprintf("unread=%d · connectors=%d", collab.ChannelSummary.UnreadTotal, len(collab.Connectors)), components.TagToneInfo},
										{"inbox", inbox.Seq, fmt.Sprintf("items=%d · call=%s", len(inbox.Items), inbox.Call), components.TagToneWait},
										{"ops", ops.Seq, fmt.Sprintf("crons=%d · mediaActive=%d", len(ops.Crons), ops.MediaSummary.ActiveCount), components.TagToneNeutral},
										{"farm", farm.Seq, fmt.Sprintf("level=%d · plots=%d", farm.View.Level.Level, len(farm.View.Plots)), components.TagToneOk},
									}
									for _, row := range rows {
										myui.Row().
											Style(
												style.PaddingX(16),
												style.PaddingY(12),
												style.Radius(components.DefaultRadii.LG),
												style.Background(p.Page),
												style.BorderWidth(1),
												style.BorderColor(p.Line),
												style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
												style.Align(style.Center),
												style.Justify(style.SpaceBetween),
											).
											Children(func() {
												myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
													components.Tag(row.name, row.tone, p)
													myui.Text(row.detail).Style(
														style.Font(components.DefaultTypography.Mono),
														style.FontSize(12),
														style.TextColor(p.Ink),
													)
												})
												components.PillBadge(fmt.Sprintf("seq=%d", row.seq), p)
											})
									}
								}
							})
					})
				})
			})
		})
}

func renderDevToolsRPCDiagnostics(s *shell.Shell, p components.Palette, dst *devtoolsDiagState) {
	dst.mu.Lock()
	lastOut := dst.lastOutput
	rpcDelay := dst.rpcDelayMS
	sliceDelay := dst.sliceDelayM
	dst.mu.Unlock()

	targetID := func(fallback string) string {
		if v := strings.TrimSpace(dst.targetID.Get()); v != "" {
			return v
		}
		return fallback
	}
	pathVal := func(fallback string) string {
		if v := strings.TrimSpace(dst.pathInput.Get()); v != "" {
			return v
		}
		return fallback
	}

	settingsCard(p, func() {
		myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
			settingsSectionTitle(p, "服务端诊断、轨迹导出与故障注入", "直连嵌入式/远程 Server RPC，覆盖全部壳层与诊断接口")
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
				idInp := components.TextField(dst.targetID, locales.DevtoolsTargetIdIssueSession(), p)
				idInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30), style.Font(components.DefaultTypography.Mono), style.FontSize(12))
				pInp := components.TextField(dst.pathInput, locales.DevtoolsLocalFilePathOr(), p)
				pInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30), style.Font(components.DefaultTypography.Mono), style.FontSize(12))
			})

			// 1. Debug & Trajectory RPCs
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				components.ActionButton("Debug Snapshot", components.ButtonPrimary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointDebugSnapshot.Op(), nil)
				})
				components.ActionButton("Export Bundle", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointDebugBundleExport.Op(), nil)
				})
				components.ActionButton("Toggle Delay Override", components.ButtonSecondary, p).OnClick(func() {
					nextDelay := uint32(150)
					if rpcDelay > 0 {
						nextDelay = 0
					}
					dst.mu.Lock()
					dst.rpcDelayMS = nextDelay
					dst.sliceDelayM = nextDelay
					dst.mu.Unlock()
					devtoolsRunRPC(s, dst, protocol.EndpointDebugOverrideSet.Op(), protocol.DebugOverrideConfig{
						RpcDelayMs:   nextDelay,
						SliceDelayMs: sliceDelay,
					})
				})
				components.ActionButton("List Trajectories", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointDebugTrajectoryList.Op(), nil)
				})
				components.ActionButton("Get Trajectory", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointDebugTrajectoryGet.Op(), protocol.DebugTrajectoryGetRequest{
						Id: targetID("sess-1"),
					})
				})
				components.ActionButton("Export Trajectory", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointDebugTrajectoryExport.Op(), protocol.DebugTrajectoryExportRequest{
						Id: targetID("sess-1"),
					})
				})
			})

			components.Divider(p)

			// 2. Agent, Session, Channel & Settings Probes
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				components.ActionButton("Validate Agents", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointAgentValidate.Op(), protocol.AgentValidateRequest{Agents: []protocol.Agent{}})
				})
				components.ActionButton("Stop Session", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: targetID("sess-1")})
				})
				components.ActionButton("List Channel Messages", components.ButtonSecondary, p).OnClick(func() {
					limit := int64(20)
					devtoolsRunRPC(s, dst, protocol.EndpointChannelMessageList.Op(), protocol.ChannelMessageListInput{
						Id:    targetID("general"),
						Limit: &limit,
					})
				})
				components.ActionButton("Sync Locale Setting", components.ButtonSecondary, p).OnClick(func() {
					loc := s.Locale
					devtoolsRunRPC(s, dst, protocol.EndpointSettingUpdate.Op(), protocol.SettingsUpdate{Locale: &loc})
				})
			})

			components.Divider(p)

			// 3. Issue Lifecycle Probes
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				components.ActionButton("Create Issue", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointIssueCreate.Op(), protocol.IssueRequest{
						Title: pathVal("Diagnostic probe issue"),
					})
				})
				components.ActionButton("Comment Issue", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointIssueCommentCreate.Op(), protocol.IssueCommentCreateInput{
						Id:   targetID("iss-1"),
						Text: pathVal("Diagnostic note"),
					})
				})
				components.ActionButton("Refine Issue", components.ButtonSecondary, p).OnClick(func() {
					txt := pathVal("Refine scope")
					devtoolsRunRPC(s, dst, protocol.EndpointIssueRefine.Op(), protocol.IssueRefineInput{
						Id:   targetID("iss-1"),
						Text: &txt,
					})
				})
				components.ActionButton("Review Issue", components.ButtonSecondary, p).OnClick(func() {
					txt := pathVal("LGTM")
					devtoolsRunRPC(s, dst, protocol.EndpointIssueReview.Op(), protocol.IssueReviewInput{
						Id:   targetID("iss-1"),
						Pass: true,
						Text: &txt,
					})
				})
				components.ActionButton("Move Issue Status", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointIssueStatusUpdate.Op(), protocol.IssueStatusUpdateInput{
						Id:     targetID("iss-1"),
						Status: protocol.IssueStatusInProgress,
					})
				})
			})

			components.Divider(p)

			// 4. Attachment & Media Input Diagnostics (including 3 native file endpoints)
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				components.ActionButton("Upload Attachment", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointAttachmentCreate.Op(), protocol.AttachmentUpload{
						Name: "diag.txt",
						Type: "text/plain",
						Data: base64.StdEncoding.EncodeToString([]byte("vibevalley-diag")),
					})
				})
				components.ActionButton("Import Attachment Path", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointAttachmentImportPath.Op(), protocol.AttachmentImportPathInput{
						Path: pathVal("/tmp/diag.txt"),
					})
				})
				components.ActionButton("Read Attachment File", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, "attachment.file", protocol.AttachmentFileInput{
						Id: targetID("att-1"),
					})
				})
				components.ActionButton("Create Media Input", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointMediaInputCreate.Op(), protocol.MediaInputRequest{
						Kind: protocol.MediaInputKindAudio,
						Name: "diag.wav",
						Mime: "audio/wav",
						Size: 1024,
					})
				})
				components.ActionButton("Upload Media Input", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, "media.input.uploadFile", protocol.MediaInputUploadFileInput{
						Id:   targetID("mi-1"),
						Path: pathVal("/tmp/diag.wav"),
					})
				})
				components.ActionButton("Read Media Input File", components.ButtonSecondary, p).OnClick(func() {
					devtoolsRunRPC(s, dst, "media.input.file", protocol.MediaInputFileInput{
						Id: targetID("mi-1"),
					})
				})
				components.ActionButton("Delete Media Input", components.ButtonDanger, p).OnClick(func() {
					devtoolsRunRPC(s, dst, protocol.EndpointMediaInputDelete.Op(), protocol.MediaJobRequest{
						Id: targetID("mi-1"),
					})
				})
			})

			if lastOut != "" {
				myui.Box().Style(
					style.Width(style.Percent(100)),
					style.Padding(10),
					style.Radius(components.DefaultRadii.MD),
					style.Background(p.CodeBg),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					myui.Text(lastOut).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11),
						style.TextColor(p.CodeInk),
					)
				})
			}
		})
	})
}

// Package dev implements the desktop DevTools inspector page (6 slices, LayerStack,
// LayoutCache, VDP endpoints, optimistic queue, and RPC diagnostic probes).
// All UI state lives on the MyGo main thread with zero mutexes.
package dev

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	debugproto "vibevalley.dev/vibevalley/internal/protocol/debug"

	"vibevalley.dev/vibevalley/locales"
)

var (
	opAttachmentFile       = protocol.Define[protocol.AttachmentFileInput, protocol.AttachmentFile](0, protocol.NativeEndpointAttachmentFile.Spec())
	opMediaInputUploadFile = protocol.Define[protocol.MediaInputUploadFileInput, protocol.MediaInput](0, protocol.NativeEndpointMediaInputUploadFile.Spec())
	opMediaInputFile       = protocol.Define[protocol.MediaInputFileInput, protocol.AttachmentFile](0, protocol.NativeEndpointMediaInputFile.Spec())
)

// Page owns UI state for the DevTools inspector route on the MyGo main thread.
type Page struct {
	Tab         string // "slices" | "layers" | "cache" | "vdp" | "optimistic" | "rpc"
	targetID    *myui.Signal[string]
	pathInput   *myui.Signal[string]
	lastOutput  string
	rpcDelayMS  uint32
	sliceDelayM uint32
}

// New constructs a DevTools page defaulted to the 6-slice tab.
func New() *Page {
	return &Page{
		Tab:       "slices",
		targetID:  myui.NewSignal(""),
		pathInput: myui.NewSignal(""),
	}
}

func (pg *Page) runRPC[Req, Resp any](s *state.App, op protocol.Descriptor[Req, Resp], req Req) {
	msg := op.Op() + ": ok"
	if s != nil && s.Bridge != nil {
		resp, err := s.Bridge.Call(context.Background(), op, req)
		if err != nil {
			msg = op.Op() + ": " + err.Error()
		} else if _, isVoid := any(resp).(protocol.NoOutput); !isVoid {
			if raw, mErr := json.Marshal(resp); mErr == nil && len(raw) > 0 {
				snippet := string(raw)
				if len(snippet) > 160 {
					snippet = snippet[:160] + "..."
				}
				msg = fmt.Sprintf("%s: %s", op.Op(), snippet)
			}
		}
	}
	pg.lastOutput = msg
	if s != nil {
		s.Bump()
	}
}

func snapshotSlices(s *state.App) (
	protocol.BoardSlice,
	protocol.SessionsSlice,
	protocol.CollabSlice,
	protocol.InboxSlice,
	protocol.OpsSlice,
	protocol.FarmFrame,
) {
	var (
		board    protocol.BoardSlice
		sessions protocol.SessionsSlice
		collab   protocol.CollabSlice
		inbox    protocol.InboxSlice
		ops      protocol.OpsSlice
		farm     protocol.FarmFrame
	)
	if s == nil {
		return board, sessions, collab, inbox, ops, farm
	}
	if s.Store != nil {
		if s.Store.Board != nil {
			board = s.Store.Board.Get()
		}
		if s.Store.Sessions != nil {
			sessions = s.Store.Sessions.Get()
		}
		if s.Store.Collab != nil {
			collab = s.Store.Collab.Get()
		}
		if s.Store.Inbox != nil {
			inbox = s.Store.Inbox.Get()
		}
		if s.Store.Ops != nil {
			ops = s.Store.Ops.Get()
		}
		if s.Store.Farm != nil {
			farm = s.Store.Farm.Get()
		}
	}
	if s.Bridge != nil {
		if b := s.Bridge.Board(); b != nil && b.Seq > board.Seq {
			board = *b
		}
		if ss := s.Bridge.Sessions(); ss != nil && ss.Seq > sessions.Seq {
			sessions = *ss
		}
		if c := s.Bridge.Collab(); c != nil && c.Seq > collab.Seq {
			collab = *c
		}
		if in := s.Bridge.Inbox(); in != nil && in.Seq > inbox.Seq {
			inbox = *in
		}
		if o := s.Bridge.Ops(); o != nil && o.Seq > ops.Seq {
			ops = *o
		}
		if f := s.Bridge.Farm(); f != nil && f.Seq > farm.Seq {
			farm = *f
		}
	}
	return board, sessions, collab, inbox, ops, farm
}

// Render mounts the DevTools inspector route inside the desktop Shell.
func (pg *Page) Render(s *state.App) {
	p := s.Env.Palette

	myui.Column().
		Label("devtools-view").
		Style(style.Grow(1), style.MinHeight(0), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				s.TrackSlices(protocol.SliceMaskAll)
				tab := pg.Tab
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
							design.Icon("bug", 14, p.Accent)
							design.Text(locales.DevtoolsDevtoolsInspector(), design.RoleHeading, p, style.SingleLine(true))
							design.Tag(fmt.Sprintf("epoch %d", s.Bridge.Epoch()), design.TagToneNeutral, p)
						})

						design.SegmentedControl([]design.SegmentedOption{
							{ID: "slices", TestLabel: "6 Slices", Label: locales.Devtools6Slices()},
							{ID: "layers", TestLabel: "LayerStack", Label: "LayerStack"},
							{ID: "cache", TestLabel: "LayoutCache", Label: "LayoutCache"},
							{ID: "vdp", TestLabel: "VDP Gates", Label: "VDP Gates"},
							{ID: "optimistic", TestLabel: "Optimistic Queue", Label: locales.DevtoolsOptimisticQueue()},
							{ID: "rpc", TestLabel: "RPC Diagnostics", Label: locales.DevtoolsRpcDiagnostics()},
						}, tab, func(id string) {
							pg.Tab = id
							s.Bump()
						}, p)
					})
			})

			myui.Box().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
				s.PersistentScroll(p, "devtools:main", func() {
					s.TrackSlices(protocol.SliceMaskAll)
					tab := pg.Tab
					design.PageBody(design.PageWidthManage, p, func() {
						myui.Column().
							Style(style.Width(style.Percent(100)), style.Gap(12)).
							Children(func() {
								switch tab {
								case "layers":
									design.Card(p, func() {
										myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
											design.SectionTitle(p, "LayerStack 弹层治理栈", "单一 Esc 关闭栈，确保右键菜单/抽屉/命令面板零残留")
											myui.Textf("Active dismissible layers: %d", s.Env.Layers.Len()).Style(
												design.FontMono(), style.FontSize(12), style.TextColor(p.Ink))
											design.ActionButton("Dismiss Top Layer (Esc)", design.ButtonSecondary, p).OnClick(func() {
												s.Env.Layers.HandleEscape()
												s.Bump()
											})
										})
									})
								case "cache":
									stats := s.Env.LayoutCache.Stats()
									design.Card(p, func() {
										myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
											design.SectionTitle(p, "LayoutCache 文本排版缓存", "LRU 宽度量化缓存命中率监控")
											myui.Textf("Entries: %d · Hits: %d · Misses: %d · Evictions: %d",
												stats.Entries, stats.Hits, stats.Misses, stats.Evictions).Style(
												design.FontMono(), style.FontSize(12), style.TextColor(p.Ink))
											design.ActionButton("Clear LayoutCache", design.ButtonSecondary, p).OnClick(func() {
												s.Env.LayoutCache.Clear()
												s.Bump()
											})
										})
									})
								case "vdp":
									eps := env.DiscoverLocalDebugEndpoints(nil)
									design.Card(p, func() {
										myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
											design.SectionTitle(p, "VDP 实机探针端点", "本机隔离调试协议通道发现")
											myui.Textf("Discovered local VDP endpoints: %d", len(eps)).Style(
												design.FontMono(), style.FontSize(12), style.TextColor(p.Ink))
											for _, ep := range eps {
												line := fmt.Sprintf("PID %d · %s · channel=%s", ep.Pid, ep.HttpUrl, ep.Channel)
												if ep.AutomationSocket != "" {
													line += " · auto=" + ep.AutomationSocket
												}
												design.Text(line, design.RoleCode, p, style.TextColor(p.Muted))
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
									design.Card(p, func() {
										myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
											design.SectionTitle(p, "Optimistic Queue 乐观更新队列", "等待服务端 Slice Seq 确认的待提交意图")
											myui.Textf("Pending optimistic intents: %d", len(pending)).Style(
												design.FontMono(), style.FontSize(12), style.TextColor(p.Ink))
											for _, intent := range pending {
												myui.Textf("[%s] %s — %s (reply seq=%d)",
													intent.Slice, intent.RequestKey, intent.Label, intent.ReplySeq).Style(
													design.FontMono(), style.FontSize(11), style.TextColor(p.Accent))
											}
										})
									})
								case "rpc":
									pg.renderRPCDiagnostics(s, p)
								default:
									board, sessions, collab, inbox, ops, farm := snapshotSlices(s)
									rows := []struct {
										name   string
										seq    int64
										detail string
										tone   design.TagTone
									}{
										{"board", board.Seq, fmt.Sprintf("issues=%d · slots=%d/%d", len(board.Issues), board.BoardSummary.RunningSlots, board.BoardSummary.MaxRunning), design.TagToneOk},
										{"sessions", sessions.Seq, fmt.Sprintf("sessions=%d · machines=%d", len(sessions.Sessions), len(sessions.Machines)), design.TagToneInfo},
										{"collab", collab.Seq, fmt.Sprintf("unread=%d · connectors=%d", collab.ChannelSummary.UnreadTotal, len(collab.Connectors)), design.TagToneInfo},
										{"inbox", inbox.Seq, fmt.Sprintf("items=%d · call=%s", len(inbox.Items), inbox.Call), design.TagToneWait},
										{"ops", ops.Seq, fmt.Sprintf("crons=%d · mediaActive=%d", len(ops.Crons), ops.MediaSummary.ActiveCount), design.TagToneNeutral},
										{"farm", farm.Seq, fmt.Sprintf("level=%d · plots=%d", farm.View.Level.Level, len(farm.View.Plots)), design.TagToneOk},
									}
									for _, row := range rows {
										myui.Row().
											Style(
												style.PaddingX(16),
												style.PaddingY(12),
												style.Radius(design.DefaultRadii.LG),
												style.Background(p.Page),
												style.BorderWidth(1),
												style.BorderColor(p.Line),
												style.Shadow(style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise}),
												style.Align(style.Center),
												style.Justify(style.SpaceBetween),
											).
											Children(func() {
												myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
													design.Tag(row.name, row.tone, p)
													design.Text(row.detail, design.RoleCode, p)
												})
												design.Tag(fmt.Sprintf("seq=%d", row.seq), design.TagToneNeutral, p)
											})
									}
								}
							})
					})
				})
			})
		})
}

func (pg *Page) renderRPCDiagnostics(s *state.App, p design.Palette) {
	lastOut := pg.lastOutput
	rpcDelay := pg.rpcDelayMS
	sliceDelay := pg.sliceDelayM

	targetID := func(fallback string) string {
		if v := strings.TrimSpace(pg.targetID.Peek()); v != "" {
			return v
		}
		return fallback
	}
	pathVal := func(fallback string) string {
		if v := strings.TrimSpace(pg.pathInput.Peek()); v != "" {
			return v
		}
		return fallback
	}

	design.Card(p, func() {
		myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
			design.SectionTitle(p, "服务端诊断、轨迹导出与故障注入", "直连嵌入式/远程 Server RPC，覆盖全部壳层与诊断接口")
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
				idInp := design.TextField(pg.targetID, locales.DevtoolsTargetIdIssueSession(), p)
				idInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30), design.FontMono(), style.FontSize(12))
				pInp := design.TextField(pg.pathInput, locales.DevtoolsLocalFilePathOr(), p)
				pInp.Style(style.Grow(1), style.MinWidth(0), style.Height(30), design.FontMono(), style.FontSize(12))
			})

			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				design.ActionButton("Debug Snapshot", design.ButtonPrimary, p).OnClick(func() {
					pg.runRPC(s, debugproto.OpDebugSnapshot, protocol.NoInput{})
				})
				design.ActionButton("Export Bundle", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, debugproto.OpDebugBundleExport, protocol.NoInput{})
				})
				design.ActionButton("Toggle Delay Override", design.ButtonSecondary, p).OnClick(func() {
					nextDelay := uint32(150)
					if rpcDelay > 0 {
						nextDelay = 0
					}
					pg.rpcDelayMS = nextDelay
					pg.sliceDelayM = nextDelay
					pg.runRPC(s, debugproto.OpDebugOverrideSet, debugproto.DebugOverrideConfig{
						RpcDelayMs:   nextDelay,
						SliceDelayMs: sliceDelay,
					})
				})
				design.ActionButton("List Trajectories", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, debugproto.OpDebugTrajectoryList, protocol.NoInput{})
				})
				design.ActionButton("Get Trajectory", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, debugproto.OpDebugTrajectoryGet, debugproto.DebugTrajectoryGetRequest{
						Id: targetID("sess-1"),
					})
				})
				design.ActionButton("Export Trajectory", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, debugproto.OpDebugTrajectoryExport, debugproto.DebugTrajectoryExportRequest{
						Id: targetID("sess-1"),
					})
				})
			})

			design.Divider(p)

			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				design.ActionButton("Validate Agents", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, protocol.OpAgentValidate, protocol.AgentValidateRequest{Agents: []protocol.Agent{}})
				})
				design.ActionButton("Stop Session", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, protocol.OpSessionStop, protocol.SessionStopInput{Id: targetID("sess-1")})
				})
				design.ActionButton("List Channel Messages", design.ButtonSecondary, p).OnClick(func() {
					limit := int64(20)
					pg.runRPC(s, protocol.OpChannelMessageList, protocol.ChannelMessageListInput{
						Id:    targetID("general"),
						Limit: &limit,
					})
				})
				design.ActionButton("Sync Locale Setting", design.ButtonSecondary, p).OnClick(func() {
					loc := s.Locale
					pg.runRPC(s, protocol.OpSettingUpdate, protocol.SettingsUpdate{Locale: &loc})
				})
			})

			design.Divider(p)

			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				design.ActionButton("Create Issue", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, protocol.OpIssueCreate, protocol.IssueRequest{
						Title: pathVal("Diagnostic probe issue"),
					})
				})
				design.ActionButton("Comment Issue", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, protocol.OpIssueCommentCreate, protocol.IssueCommentCreateInput{
						Id:   targetID("iss-1"),
						Text: pathVal("Diagnostic note"),
					})
				})
				design.ActionButton("Review Issue", design.ButtonSecondary, p).OnClick(func() {
					txt := pathVal("LGTM")
					pg.runRPC(s, protocol.OpIssueReview, protocol.IssueReviewInput{
						Id:   targetID("iss-1"),
						Pass: true,
						Text: &txt,
					})
				})
				design.ActionButton("Move Issue Status", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, protocol.OpIssueStatusUpdate, protocol.IssueStatusUpdateInput{
						Id:     targetID("iss-1"),
						Status: protocol.IssueStatusInProgress,
					})
				})
			})

			design.Divider(p)

			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				design.ActionButton("Upload Attachment", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, protocol.OpAttachmentCreate, protocol.AttachmentUpload{
						Name: "diag.txt",
						Type: "text/plain",
						Data: base64.StdEncoding.EncodeToString([]byte("vibevalley-diag")),
					})
				})
				design.ActionButton("Import Attachment Path", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, protocol.OpAttachmentImportPath, protocol.AttachmentImportPathInput{
						Path: pathVal("/tmp/diag.txt"),
					})
				})
				design.ActionButton("Read Attachment File", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, opAttachmentFile, protocol.AttachmentFileInput{
						Id: targetID("att-1"),
					})
				})
				design.ActionButton("Create Media Input", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, protocol.OpMediaInputCreate, protocol.MediaInputRequest{
						Kind: protocol.MediaInputKindAudio,
						Name: "diag.wav",
						Mime: "audio/wav",
						Size: 1024,
					})
				})
				design.ActionButton("Upload Media Input", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, opMediaInputUploadFile, protocol.MediaInputUploadFileInput{
						Id:   targetID("mi-1"),
						Path: pathVal("/tmp/diag.wav"),
					})
				})
				design.ActionButton("Read Media Input File", design.ButtonSecondary, p).OnClick(func() {
					pg.runRPC(s, opMediaInputFile, protocol.MediaInputFileInput{
						Id: targetID("mi-1"),
					})
				})
				design.ActionButton("Delete Media Input", design.ButtonDanger, p).OnClick(func() {
					pg.runRPC(s, protocol.OpMediaInputDelete, protocol.MediaJobRequest{
						Id: targetID("mi-1"),
					})
				})
			})

			if lastOut != "" {
				myui.Box().Style(
					style.Width(style.Percent(100)),
					style.Padding(10),
					style.Radius(design.DefaultRadii.MD),
					style.Background(p.CodeBg),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					design.Text(lastOut, design.RoleCode, p, style.TextColor(p.CodeInk))
				})
			}
		})
	})
}

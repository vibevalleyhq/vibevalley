package views

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func (w *Workbench) renderDevToolsView(s *shell.Shell) {
	p := s.Env.Palette
	c := nfColors(p)

	w.mu.RLock()
	tab := w.DevToolsTab
	w.mu.RUnlock()

	myui.Column().
		Label("devtools-view").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(c.warmPageBg)).
		Children(func() {
			// Single 44px Papertrails toolbar with windowDrag
			myui.Row().
				DragWindow().
				Style(
					style.Height(44),
					style.PaddingX(16),
					style.Gap(8),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Background(c.canvasBg),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(c.border),
					style.NoShrink(true),
				).
				Children(func() {
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						components.Icon("bug", 14, c.accent)
						myui.Text(nfTr(s, "诊断与开发者工具", "DevTools Inspector")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(600),
							style.TextColor(c.ink),
							style.NoWrap(true),
						)
						components.PillBadge(fmt.Sprintf("epoch %d", s.Bridge.Epoch()), p)
					})

					nfSegmentedControl(c, tab, []nfSegOption{
						{ID: "slices", Label: "6 Slices", Text: nfTr(s, "6 路切片", "6 Slices")},
						{ID: "layers", Label: "LayerStack", Text: "LayerStack"},
						{ID: "cache", Label: "LayoutCache", Text: "LayoutCache"},
						{ID: "vdp", Label: "VDP Gates", Text: "VDP Gates"},
						{ID: "optimistic", Label: "Optimistic Queue", Text: nfTr(s, "乐观队列", "Optimistic Queue")},
					}, func(id string) {
						w.mu.Lock()
						w.DevToolsTab = id
						w.mu.Unlock()
						s.Bump()
					})
				})

			myui.Column().
				Style(
					style.Grow(1),
					style.PaddingX(24),
					style.PaddingY(20),
					style.Align(style.Center),
					style.Overflow(style.Scroll),
				).
				Children(func() {
					myui.Column().
						Style(style.Width(style.Percent(100)), style.MaxWidth(820), style.Gap(12)).
						Children(func() {
							switch tab {
							case "layers":
								settingsCard(c, func() {
									myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
										settingsSectionTitle(c, "LayerStack 弹层治理栈", "单一 Esc 关闭栈，确保右键菜单/抽屉/命令面板零残留")
										myui.Text(fmt.Sprintf("Active dismissible layers: %d", s.Env.Layers.Len())).Style(
											style.Font(components.DefaultTypography.Mono), style.FontSize(12.5), style.TextColor(c.ink))
										components.ActionButton("Dismiss Top Layer (Esc)", components.ButtonSecondary, p).OnClick(func() {
											s.Env.Layers.HandleEscape()
											s.Bump()
										})
									})
								})
							case "cache":
								stats := s.Env.LayoutCache.Stats()
								settingsCard(c, func() {
									myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
										settingsSectionTitle(c, "LayoutCache 文本排版缓存", "LRU 宽度量化缓存命中率监控")
										myui.Text(fmt.Sprintf("Entries: %d · Hits: %d · Misses: %d · Evictions: %d",
											stats.Entries, stats.Hits, stats.Misses, stats.Evictions)).Style(
											style.Font(components.DefaultTypography.Mono), style.FontSize(12.5), style.TextColor(c.ink))
										components.ActionButton("Clear LayoutCache", components.ButtonSecondary, p).OnClick(func() {
											s.Env.LayoutCache.Clear()
											s.Bump()
										})
									})
								})
							case "vdp":
								eps := env.DiscoverLocalDebugEndpoints(nil)
								settingsCard(c, func() {
									myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
										settingsSectionTitle(c, "VDP 实机探针端点", "本机隔离调试协议通道发现")
										myui.Text(fmt.Sprintf("Discovered local VDP endpoints: %d", len(eps))).Style(
											style.Font(components.DefaultTypography.Mono), style.FontSize(12.5), style.TextColor(c.ink))
										for _, ep := range eps {
											myui.Text(fmt.Sprintf("PID %d · %s · channel=%s", ep.Pid, ep.HttpUrl, ep.Channel)).Style(
												style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(c.muted))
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
								settingsCard(c, func() {
									myui.Column().Style(style.Padding(16), style.Gap(10)).Children(func() {
										settingsSectionTitle(c, "Optimistic Queue 乐观更新队列", "等待服务端 Slice Seq 确认的待提交意图")
										myui.Text(fmt.Sprintf("Pending optimistic intents: %d", len(pending))).Style(
											style.Font(components.DefaultTypography.Mono), style.FontSize(12.5), style.TextColor(c.ink))
										for _, intent := range pending {
											myui.Text(fmt.Sprintf("[%s] %s — %s (reply seq=%d)",
												intent.Slice, intent.RequestKey, intent.Label, intent.ReplySeq)).Style(
												style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(c.accent))
										}
									})
								})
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
											style.Radius(10),
											style.Background(c.canvasBg),
											style.BorderWidth(1),
											style.BorderColor(c.border),
											style.Shadow(c.cardShadow),
											style.Align(style.Center),
											style.Justify(style.SpaceBetween),
										).
										Children(func() {
											myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
												components.Tag(row.name, row.tone, p)
												myui.Text(row.detail).Style(
													style.Font(components.DefaultTypography.Mono),
													style.FontSize(12),
													style.TextColor(c.ink),
												)
											})
											components.PillBadge(fmt.Sprintf("seq=%d", row.seq), p)
										})
								}
							}
						})
				})
		})
}

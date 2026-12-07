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
	w.mu.RLock()
	tab := w.DevToolsTab
	w.mu.RUnlock()

	myui.Column().
		Label("devtools-view").
		Style(style.Grow(1), style.Height(style.Percent(100))).
		Children(func() {
			viewHeader(p, "bug", "DevTools Inspector", fmt.Sprintf("epoch %d", s.Bridge.Epoch()), func() {
				tabs := []struct {
					id    string
					label string
				}{
					{"slices", "6 Slices"},
					{"layers", "LayerStack"},
					{"cache", "LayoutCache"},
					{"vdp", "VDP Gates"},
					{"optimistic", "Optimistic Queue"},
				}
				for _, t := range tabs {
					tb := t
					v := components.ButtonSecondary
					if tab == tb.id {
						v = components.ButtonPrimary
					}
					components.ActionButton(tb.label, v, p).OnClick(func() {
						w.mu.Lock()
						w.DevToolsTab = tb.id
						w.mu.Unlock()
						s.Bump()
					})
				}
			})

			myui.Column().
				Style(style.Grow(1), style.Padding(16), style.Gap(10), style.Overflow(style.Scroll)).
				Children(func() {
					switch tab {
					case "layers":
						myui.Text(fmt.Sprintf("Active dismissible layers: %d", s.Env.Layers.Len())).Style(
							style.Font(components.DefaultTypography.Mono), style.FontSize(12.5), style.TextColor(p.Ink))
						components.ActionButton("Dismiss Top Layer (Esc)", components.ButtonSecondary, p).OnClick(func() {
							s.Env.Layers.HandleEscape()
							s.Bump()
						})
					case "cache":
						stats := s.Env.LayoutCache.Stats()
						myui.Text(fmt.Sprintf("Entries: %d · Hits: %d · Misses: %d · Evictions: %d",
							stats.Entries, stats.Hits, stats.Misses, stats.Evictions)).Style(
							style.Font(components.DefaultTypography.Mono), style.FontSize(12.5), style.TextColor(p.Ink))
						components.ActionButton("Clear LayoutCache", components.ButtonSecondary, p).OnClick(func() {
							s.Env.LayoutCache.Clear()
							s.Bump()
						})
					case "vdp":
						eps := env.DiscoverLocalDebugEndpoints(nil)
						myui.Text(fmt.Sprintf("Discovered local VDP endpoints: %d", len(eps))).Style(
							style.Font(components.DefaultTypography.Mono), style.FontSize(12.5), style.TextColor(p.Ink))
						for _, ep := range eps {
							myui.Text(fmt.Sprintf("PID %d · %s · channel=%s", ep.Pid, ep.HttpUrl, ep.Channel)).Style(
								style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Muted))
						}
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
						myui.Text(fmt.Sprintf("Pending optimistic intents: %d", len(pending))).Style(
							style.Font(components.DefaultTypography.Mono), style.FontSize(12.5), style.TextColor(p.Ink))
						for _, intent := range pending {
							myui.Text(fmt.Sprintf("[%s] %s — %s (reply seq=%d)",
								intent.Slice, intent.RequestKey, intent.Label, intent.ReplySeq)).Style(
								style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Accent))
						}
					default:
						board := s.Bridge.Board()
						sessions := s.Bridge.Sessions()
						collab := s.Bridge.Collab()
						inbox := s.Bridge.Inbox()
						ops := s.Bridge.Ops()
						farm := s.Bridge.Farm()
						rows := []string{
							fmt.Sprintf("board    seq=%d · issues=%d · slots=%d/%d", board.Seq, len(board.Issues), board.BoardSummary.RunningSlots, board.BoardSummary.MaxRunning),
							fmt.Sprintf("sessions seq=%d · sessions=%d · machines=%d", sessions.Seq, len(sessions.Sessions), len(sessions.Machines)),
							fmt.Sprintf("collab   seq=%d · unread=%d · connectors=%d", collab.Seq, collab.ChannelSummary.UnreadTotal, len(collab.Connectors)),
							fmt.Sprintf("inbox    seq=%d · items=%d · call=%s", inbox.Seq, len(inbox.Items), inbox.Call),
							fmt.Sprintf("ops      seq=%d · crons=%d · mediaActive=%d", ops.Seq, len(ops.Crons), ops.MediaSummary.ActiveCount),
							fmt.Sprintf("farm     seq=%d · level=%d · plots=%d", farm.Seq, farm.View.Level.Level, len(farm.View.Plots)),
						}
						for _, row := range rows {
							myui.Box().Style(
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Radius(components.DefaultRadii.SM),
								style.Padding(10),
							).Children(func() {
								myui.Text(row).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(12),
									style.TextColor(p.Ink),
								)
							})
						}
					}
				})
		})
}

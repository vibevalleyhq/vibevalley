package runtimes

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func renderRuntimeInspector(s *shell.Shell, p components.Palette, st *Page, rt protocol.RuntimeInfo) {
	myui.Column().
		Label("runtimes-inspector").
		Style(
			style.Width(288),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(
				style.Height(44),
				style.PaddingX(14),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Text(locales.RuntimesRuntimeInspector()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
				components.IconButton("close", locales.RuntimesCloseInspector(), false, p).OnClick(func() {
					st.mu.Lock()
					st.inspectorOpen = false
					st.mu.Unlock()
					s.Bump()
				})
			})
			myui.Column().Style(style.Padding(14), style.Gap(12)).Children(func() {
				renderRuntimeGroup(locales.RuntimesCapabilities(), "", nil, p, func() {
					myui.Column().Style(style.Padding(12), style.Gap(8)).Children(func() {
						steerText := locales.RuntimesSupportsLiveSteering()
						if !rt.Support.Steer {
							steerText = locales.RuntimesNoLiveSteering()
						}
						myui.Text(steerText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
						procText := locales.RuntimesRunsInDedicatedSubprocess()
						if rt.Support.InProcess {
							procText = locales.RuntimesRunsInProcessInside()
						}
						myui.Text(procText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
						if len(rt.Support.Capabilities) > 0 {
							myui.Row().Style(style.Wrap(true), style.Gap(4)).Children(func() {
								for _, capID := range rt.Support.Capabilities {
									components.PillBadge(string(capID), p)
								}
							})
						}
					})
				})

				if host, ok := mcpHostForRuntime(rt.Id); ok {
					var servers []protocol.InventoryEntry
					if rt.McpServers != nil {
						servers = *rt.McpServers
					}
					renderRuntimeGroup("MCP", fmt.Sprintf("%d", len(servers)), nil, p, func() {
						if len(servers) == 0 {
							myui.Box().Style(style.Padding(12)).Children(func() {
								myui.Text(locales.RuntimesNoMcpServersConfigured()).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.TextColor(p.Muted),
								)
							})
						}
						for i, srv := range servers {
							curSrv := srv
							if i > 0 {
								components.Divider(p)
							}
							myui.Row().Style(style.Width(style.Percent(100)), style.Padding(10, 12, 10, 12), style.Gap(8), style.Align(style.Center)).Children(func() {
								myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
									myui.Text(curSrv.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
									if curSrv.Description != "" {
										myui.Text(curSrv.Description).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
									}
								})
								components.ToggleSwitch(curSrv.Enabled, "Toggle MCP "+curSrv.Name, func() {
									toggleRuntimeMcpServer(s, st, rt.Id, host, curSrv.Name, !curSrv.Enabled)
									s.Bump()
								}, p)
								components.IconButton("delete", "Remove MCP "+curSrv.Name, false, p).OnClick(func() {
									removeRuntimeMcpServer(s, st, rt.Id, host, curSrv.Name)
									s.Bump()
								})
							})
						}
						// Inline Add / Save MCP Server form wired to runtime.mcpServer.save.
						components.Divider(p)
						myui.Column().Style(style.Width(style.Percent(100)), style.Padding(10, 12, 12, 12), style.Gap(6)).Children(func() {
							nInp := components.TextField(st.MCPNameInput, locales.RuntimesMcpServerName(), p)
							nInp.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
							cInp := components.TextField(st.MCPCmdInput, locales.RuntimesCommandOrUrl(), p)
							cInp.Style(style.Width(style.Percent(100)), style.Height(28), style.Font(components.DefaultTypography.Mono), style.FontSize(11.5))
							components.ActionButton(locales.RuntimesSaveMcpServer(), components.ButtonSecondary, p).OnClick(func() {
								name := strings.TrimSpace(st.MCPNameInput.Get())
								cmdOrURL := strings.TrimSpace(st.MCPCmdInput.Get())
								if name == "" || cmdOrURL == "" {
									return
								}
								saveRuntimeMcpServer(s, st, rt.Id, host, name, cmdOrURL)
								st.MCPNameInput.Set("")
								st.MCPCmdInput.Set("")
								s.Bump()
							})
						})
					})
				}
			})
		})
}

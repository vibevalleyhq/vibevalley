package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) scheduleMcpSettingsLoad(s *shell.Shell) {
	if !platform.IsAppRunning() {
		return
	}
	pg.startMcpSettingsLoad(s)
}

func (pg *Page) startMcpSettingsLoad(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	ex := pg.extra
	pg.extraMu.Lock()
	if ex.mcpLoaded || ex.mcpLoading {
		pg.extraMu.Unlock()
		return
	}
	ex.mcpLoading = true
	repo := strings.TrimSpace(ex.mcpRepoPath.Peek())
	selHost := ex.mcpSelectedHost
	if selHost == "" {
		selHost = protocol.McpHostIdClaude
		ex.mcpSelectedHost = selHost
	}
	tg := ex.ensureTasksLocked()
	pg.extraMu.Unlock()

	tg.Go("settings-mcp-load", func(ctx context.Context) {
		listRes, listErr := pg.fetchMcpList(ctx, s, repo)
		srvRes, srvErr := pg.fetchMcpServers(ctx, s, selHost)
		pg.extraMu.Lock()
		ex.mcpLoading = false
		ex.mcpLoaded = true
		if listErr == nil && listRes != nil {
			ex.mcpList = listRes
		}
		if srvErr == nil && srvRes != nil {
			ex.mcpServers[selHost] = srvRes.Servers
			if srvRes.ConfigPath != nil {
				ex.mcpConfigPath[selHost] = *srvRes.ConfigPath
			}
		}
		pg.extraMu.Unlock()
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { s.Bump() })
		} else {
			s.WakeFromBackground()
		}
		tg.NotifyWake()
	})
}

func (pg *Page) fetchMcpList(parentCtx context.Context, s *shell.Shell, repoPath string) (*protocol.McpListResult, error) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(parentCtx, 10*time.Second)
	defer cancel()
	in := protocol.McpListInput{}
	if strings.TrimSpace(repoPath) != "" {
		r := strings.TrimSpace(repoPath)
		in.RepoPath = &r
	}
	raw, err := s.Bridge.Call(ctx, protocol.EndpointRuntimeMcpList.Op(), in)
	if err != nil {
		return nil, err
	}
	if len(raw.Payload) > 0 {
		var res protocol.McpListResult
		if err := json.Unmarshal(raw.Payload, &res); err == nil {
			return &res, nil
		}
	}
	return nil, nil
}

func (pg *Page) fetchMcpServers(parentCtx context.Context, s *shell.Shell, host protocol.McpHostId) (*protocol.McpServerListResult, error) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(parentCtx, 10*time.Second)
	defer cancel()
	raw, err := s.Bridge.Call(ctx, protocol.EndpointRuntimeMcpServerList.Op(), protocol.McpServerListInput{Host: host})
	if err != nil {
		return nil, err
	}
	if len(raw.Payload) > 0 {
		var res protocol.McpServerListResult
		if err := json.Unmarshal(raw.Payload, &res); err == nil {
			return &res, nil
		}
	}
	return nil, nil
}

// RefreshMcpSettings loads MCP host installation state and configured servers for the selected host.
func (pg *Page) RefreshMcpSettings(s *shell.Shell, repoPath string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := pg.extra
	pg.extraMu.Lock()
	selHost := ex.mcpSelectedHost
	if selHost == "" {
		selHost = protocol.McpHostIdClaude
		ex.mcpSelectedHost = selHost
	}
	pg.extraMu.Unlock()
	if r := strings.TrimSpace(repoPath); r != "" {
		ex.mcpRepoPath.Set(r)
	}
	listRes, err := pg.fetchMcpList(context.Background(), s, strings.TrimSpace(ex.mcpRepoPath.Peek()))
	srvRes, _ := pg.fetchMcpServers(context.Background(), s, selHost)
	pg.extraMu.Lock()
	ex.mcpLoaded = true
	if listRes != nil {
		ex.mcpList = listRes
	}
	if srvRes != nil {
		ex.mcpServers[selHost] = srvRes.Servers
		if srvRes.ConfigPath != nil {
			ex.mcpConfigPath[selHost] = *srvRes.ConfigPath
		}
	}
	pg.extraMu.Unlock()
	pg.setSettingsNotice(s, err, locales.SettingsMcpRefreshedMsg())
	return err
}

// InstallMcpHost dispatches runtime.mcp.install for an external editor/CLI host.
func (pg *Page) InstallMcpHost(s *shell.Shell, host protocol.McpHostId, repoPath string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := pg.extra
	in := protocol.McpInstallInput{Host: host}
	rp := strings.TrimSpace(repoPath)
	if rp == "" {
		rp = strings.TrimSpace(ex.mcpRepoPath.Peek())
	}
	if rp != "" {
		in.RepoPath = &rp
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpInstall.Op(), in)
	if err == nil {
		if listRes, lErr := pg.fetchMcpList(context.Background(), s, rp); lErr == nil && listRes != nil {
			pg.extraMu.Lock()
			ex.mcpList = listRes
			ex.mcpLoaded = true
			pg.extraMu.Unlock()
		}
	}
	pg.setSettingsNotice(s, err, locales.SettingsMcpInstalledMsg())
	return err
}

// UninstallMcpHost dispatches runtime.mcp.uninstall for an external editor/CLI host.
func (pg *Page) UninstallMcpHost(s *shell.Shell, host protocol.McpHostId) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := pg.extra
	cleanup := true
	in := protocol.McpUninstallInput{
		Host:                host,
		CleanupLegacyGlobal: &cleanup,
	}
	rp := strings.TrimSpace(ex.mcpRepoPath.Peek())
	if rp != "" {
		in.RepoPath = &rp
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpUninstall.Op(), in)
	if err == nil && ex.mcpLoaded {
		if listRes, lErr := pg.fetchMcpList(context.Background(), s, rp); lErr == nil && listRes != nil {
			pg.extraMu.Lock()
			ex.mcpList = listRes
			pg.extraMu.Unlock()
		}
	}
	pg.setSettingsNotice(s, err, "已卸载 MCP 宿主 "+string(host))
	return err
}

// SelectMcpHost switches the active host inspected in the custom MCP server section and loads its servers.
func (pg *Page) SelectMcpHost(s *shell.Shell, host protocol.McpHostId) error {
	if s == nil {
		return nil
	}
	ex := pg.extra
	pg.extraMu.Lock()
	ex.mcpSelectedHost = host
	pg.extraMu.Unlock()
	if s.Bridge == nil {
		s.Bump()
		return nil
	}
	srvRes, err := pg.fetchMcpServers(context.Background(), s, host)
	if err == nil && srvRes != nil {
		pg.extraMu.Lock()
		ex.mcpServers[host] = srvRes.Servers
		if srvRes.ConfigPath != nil {
			ex.mcpConfigPath[host] = *srvRes.ConfigPath
		}
		pg.extraMu.Unlock()
	}
	s.Bump()
	return err
}

// SaveHostMcpServer saves a stdio or streamable HTTP third-party MCP server on the selected host.
func (pg *Page) SaveHostMcpServer(s *shell.Shell, host protocol.McpHostId) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := pg.extra
	pg.extraMu.Lock()
	transport := ex.mcpServerTransport
	pg.extraMu.Unlock()
	if transport == "" {
		transport = protocol.McpServerTransportKindStdio
	}
	name := strings.TrimSpace(ex.mcpServerName.Peek())
	in := protocol.McpServerSaveInput{
		Host:      host,
		Name:      name,
		Transport: transport,
		Enabled:   true,
	}
	if transport == protocol.McpServerTransportKindStdio {
		cmdStr := strings.TrimSpace(ex.mcpServerCommand.Peek())
		if cmdStr != "" {
			in.Command = &cmdStr
		}
		if argsStr := strings.TrimSpace(ex.mcpServerArgs.Peek()); argsStr != "" {
			in.Args = strings.Fields(argsStr)
		}
	} else {
		urlStr := strings.TrimSpace(ex.mcpServerURL.Peek())
		if urlStr != "" {
			in.Url = &urlStr
		}
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerSave.Op(), in)
	if err == nil {
		var res protocol.McpServerListResult
		if len(raw.Payload) > 0 && json.Unmarshal(raw.Payload, &res) == nil {
			pg.extraMu.Lock()
			ex.mcpServers[host] = res.Servers
			if res.ConfigPath != nil {
				ex.mcpConfigPath[host] = *res.ConfigPath
			}
			ex.mcpFormOpen = false
			pg.extraMu.Unlock()
		}
		ex.mcpServerName.Set("")
		ex.mcpServerCommand.Set("")
		ex.mcpServerArgs.Set("")
		ex.mcpServerURL.Set("")
	}
	pg.setSettingsNotice(s, err, locales.SettingsMcpSavedServerMsg())
	return err
}

// ToggleHostMcpServer enables or disables a third-party MCP server entry on a host.
func (pg *Page) ToggleHostMcpServer(s *shell.Shell, host protocol.McpHostId, name string, enabled bool) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := pg.extra
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerToggle.Op(), protocol.McpServerToggleInput{
		Host:    host,
		Name:    name,
		Enabled: enabled,
	})
	if err == nil && len(raw.Payload) > 0 {
		var res protocol.McpServerListResult
		if json.Unmarshal(raw.Payload, &res) == nil {
			pg.extraMu.Lock()
			ex.mcpServers[host] = res.Servers
			pg.extraMu.Unlock()
		}
	}
	pg.setSettingsNotice(s, err, locales.SettingsMcpToggledServerMsg())
	return err
}

// RemoveHostMcpServer removes a third-party MCP server entry from a host config.
func (pg *Page) RemoveHostMcpServer(s *shell.Shell, host protocol.McpHostId, name string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := pg.extra
	removed, hadRemoved := pg.snapshotHostMcpServer(host, name)
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerRemove.Op(), protocol.McpServerRemoveInput{
		Host: host,
		Name: name,
	})
	if err == nil && len(raw.Payload) > 0 {
		var res protocol.McpServerListResult
		if json.Unmarshal(raw.Payload, &res) == nil {
			pg.extraMu.Lock()
			ex.mcpServers[host] = res.Servers
			pg.extraMu.Unlock()
		}
	}
	if err == nil && hadRemoved {
		pg.notifyMcpServerRemovedUndo(s, host, removed)
	}
	pg.setSettingsNotice(s, err, locales.SettingsMcpRemovedServerMsg())
	return err
}

func (pg *Page) renderMcpSettingsPanel(s *shell.Shell, p components.Palette) {
	pg.scheduleMcpSettingsLoad(s)
	ex := pg.extra
	pg.extraMu.Lock()
	notice := ex.statusNotice
	mcpList := ex.mcpList
	selHost := ex.mcpSelectedHost
	if selHost == "" {
		selHost = protocol.McpHostIdClaude
	}
	snippetHost := ex.mcpSnippetHost
	servers := append([]protocol.McpServerEntry(nil), ex.mcpServers[selHost]...)
	cfgPath := ex.mcpConfigPath[selHost]
	formOpen := ex.mcpFormOpen
	transport := ex.mcpServerTransport
	if transport == "" {
		transport = protocol.McpServerTransportKindStdio
	}
	pg.extraMu.Unlock()

	myui.Column().Label("settings-mcp-panel").Style(style.Gap(16)).Children(func() {
		// Card 1: Streamable HTTP Endpoint & Repository Scope
		settingsCard(p, func() {
			myui.Column().Style(style.Padding(16), style.Gap(12), style.Width(style.Percent(100))).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(12)).Children(func() {
					settingsSectionTitle(p, locales.SettingsMcpEndpointTitle(), locales.SettingsMcpEndpointDesc())
					components.ActionButtonWithIcon("refresh", locales.SettingsMcpRefresh(), components.ButtonSecondary, p).
						Label("settings-mcp-refresh").
						OnClick(func() {
							_ = pg.RefreshMcpSettings(s, ex.mcpRepoPath.Peek())
						})
				})

				if mcpList != nil && mcpList.HttpUrl != nil && *mcpList.HttpUrl != "" {
					myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
						myui.Text(locales.SettingsMcpHttpUrl()).Style(
							style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Muted))
						myui.Text(*mcpList.HttpUrl).Style(
							style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Accent))
					})
				}

				myui.Row().Style(style.Gap(8), style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
					myui.Text(locales.SettingsMcpRepoScope()).Style(
						style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Muted))
					repoIn := myui.TextInput(ex.mcpRepoPath)
					repoIn.Label("settings-mcp-repo-input")
					repoIn.Placeholder("/path/to/repo")
					repoIn.Style(style.Grow(1), style.Height(30), style.FontSize(12))
				})

				if mcpList != nil && mcpList.LegacyGlobalHosts != nil && len(*mcpList.LegacyGlobalHosts) > 0 {
					var legacyNames []string
					for _, lh := range *mcpList.LegacyGlobalHosts {
						legacyNames = append(legacyNames, string(lh))
					}
					myui.Text(locales.SettingsMcpLegacyWarning()+": "+strings.Join(legacyNames, ", ")).Style(
						style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.WarnInk))
				}
			})
		})

		// Card 2: External Editor / CLI MCP Host Integrations
		settingsCard(p, func() {
			myui.Column().Style(style.Padding(16), style.Gap(10), style.Width(style.Percent(100))).Children(func() {
				settingsSectionTitle(p, locales.SettingsExternalEditorMcpHosts(), locales.SettingsManageClaudeCodexCursor())

				hosts := make([]protocol.McpHostInfo, 0, len(protocol.AllMcpHostIds))
				if mcpList != nil && len(mcpList.Hosts) > 0 {
					hosts = mcpList.Hosts
				} else {
					for _, hid := range protocol.AllMcpHostIds {
						hosts = append(hosts, protocol.McpHostInfo{
							Id:     hid,
							Label:  string(hid),
							Status: protocol.McpInstallStatusNotInstalled(),
						})
					}
				}

				for idx, hostInfo := range hosts {
					h := hostInfo
					lastRow := idx == len(hosts)-1
					statusLbl, statusTone := mcpHostStatusTag(h.Status)
					installLbl := locales.SettingsMcpInstall()
					if h.Status.Kind == protocol.McpInstallStatusKindOutdated || h.Status.Kind == protocol.McpInstallStatusKindInstalled {
						installLbl = locales.SettingsMcpUpdateInstall()
					}
					myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
						settingsCardRow(p, lastRow && snippetHost != h.Id, func() {
							myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
								myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									myui.Text(h.Label).Style(
										style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
									components.Tag(statusLbl, statusTone, p)
								})
								if h.ConfigPath != nil && strings.TrimSpace(*h.ConfigPath) != "" {
									myui.Text(*h.ConfigPath).Style(
										style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
								}
							})
							myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								if h.HttpSnippet != nil && *h.HttpSnippet != "" {
									snipBtnLbl := locales.SettingsMcpViewSnippet()
									if snippetHost == h.Id {
										snipBtnLbl = locales.SettingsMcpHideSnippet()
									}
									components.ActionButton(snipBtnLbl, components.ButtonGhost, p).
										Label("settings-mcp-snippet-" + string(h.Id)).
										OnClick(func() {
											pg.extraMu.Lock()
											if ex.mcpSnippetHost == h.Id {
												ex.mcpSnippetHost = ""
											} else {
												ex.mcpSnippetHost = h.Id
											}
											pg.extraMu.Unlock()
											s.Bump()
										})
								}
								components.ActionButton(installLbl, components.ButtonSecondary, p).
									Label("settings-mcp-install-" + string(h.Id)).
									OnClick(func() {
										_ = pg.InstallMcpHost(s, h.Id, ex.mcpRepoPath.Peek())
									})
								components.ActionButton(locales.SettingsUninstallMcp(), components.ButtonGhost, p).
									Label("settings-mcp-uninstall-" + string(h.Id)).
									OnClick(func() {
										_ = pg.UninstallMcpHost(s, h.Id)
									})
							})
						})
						if snippetHost == h.Id && h.HttpSnippet != nil && *h.HttpSnippet != "" {
							myui.Box().Style(
								style.Width(style.Percent(100)),
								style.Padding(10),
								style.MarginBottom(8),
								style.Radius(components.DefaultRadii.LG),
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							).Children(func() {
								myui.Text(*h.HttpSnippet).Style(
									style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
							})
						}
					})
				}
			})
		})

		// Card 3: Third-Party MCP Servers per Host
		settingsCard(p, func() {
			myui.Column().Style(style.Padding(16), style.Gap(12), style.Width(style.Percent(100))).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(12)).Children(func() {
					settingsSectionTitle(p, locales.SettingsMcpServersTitle(), locales.SettingsMcpServersDesc())
					components.ActionButtonWithIcon("add", locales.SettingsMcpAddServer(), components.ButtonSecondary, p).
						Label("settings-mcp-server-add").
						OnClick(func() {
							pg.extraMu.Lock()
							ex.mcpFormOpen = !ex.mcpFormOpen
							pg.extraMu.Unlock()
							s.Bump()
						})
				})

				myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
					for _, hid := range protocol.AllMcpHostIds {
						h := hid
						variant := components.ButtonGhost
						if selHost == h {
							variant = components.ButtonSecondary
						}
						components.ActionButton(string(h), variant, p).
							Label("settings-mcp-host-" + string(h)).
							OnClick(func() {
								_ = pg.SelectMcpHost(s, h)
							})
					}
				})

				if cfgPath != "" {
					myui.Text(cfgPath).Style(
						style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
				}

				if formOpen {
					myui.Column().Label("settings-mcp-server-form").Style(
						style.Padding(12),
						style.Gap(8),
						style.Radius(components.DefaultRadii.LG),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Width(style.Percent(100)),
					).Children(func() {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							stdioVar := components.ButtonGhost
							httpVar := components.ButtonGhost
							if transport == protocol.McpServerTransportKindStdio {
								stdioVar = components.ButtonSecondary
							} else {
								httpVar = components.ButtonSecondary
							}
							components.ActionButton(locales.SettingsMcpTransportStdio(), stdioVar, p).
								Label("settings-mcp-transport-stdio").
								OnClick(func() {
									pg.extraMu.Lock()
									ex.mcpServerTransport = protocol.McpServerTransportKindStdio
									pg.extraMu.Unlock()
									s.Bump()
								})
							components.ActionButton(locales.SettingsMcpTransportHttp(), httpVar, p).
								Label("settings-mcp-transport-http").
								OnClick(func() {
									pg.extraMu.Lock()
									ex.mcpServerTransport = protocol.McpServerTransportKindStreamableHttp
									pg.extraMu.Unlock()
									s.Bump()
								})
						})

						nameIn := myui.TextInput(ex.mcpServerName)
						nameIn.Label("settings-mcp-server-name")
						nameIn.Placeholder(locales.SettingsMcpServerNamePlaceholder())
						nameIn.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12))

						if transport == protocol.McpServerTransportKindStdio {
							cmdIn := myui.TextInput(ex.mcpServerCommand)
							cmdIn.Label("settings-mcp-server-cmd")
							cmdIn.Placeholder(locales.SettingsMcpServerCmdPlaceholder())
							cmdIn.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12))

							argsIn := myui.TextInput(ex.mcpServerArgs)
							argsIn.Label("settings-mcp-server-args")
							argsIn.Placeholder(locales.SettingsMcpServerArgsPlaceholder())
							argsIn.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12))
						} else {
							urlIn := myui.TextInput(ex.mcpServerURL)
							urlIn.Label("settings-mcp-server-url")
							urlIn.Placeholder(locales.SettingsMcpServerUrlPlaceholder())
							urlIn.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12))
						}

						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.ActionButton(locales.SettingsMcpSaveServer(), components.ButtonPrimary, p).
								Label("settings-mcp-server-save").
								OnClick(func() {
									_ = pg.SaveHostMcpServer(s, selHost)
								})
							components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).OnClick(func() {
								pg.extraMu.Lock()
								ex.mcpFormOpen = false
								pg.extraMu.Unlock()
								s.Bump()
							})
						})
					})
				}

				if len(servers) == 0 {
					myui.Text(locales.SettingsMcpNoServers()).Style(
						style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
				} else {
					for i, srv := range servers {
						item := srv
						settingsCardRow(p, i == len(servers)-1, func() {
							myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									myui.Text(item.Name).Style(
										style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
									stateLbl := locales.SettingsMcpDisabled()
									stateTone := components.TagToneNeutral
									if item.Enabled {
										stateLbl = locales.SettingsMcpEnabled()
										stateTone = components.TagToneOk
									}
									components.Tag(stateLbl, stateTone, p)
								})
								detail := string(item.Transport)
								if item.Url != nil && *item.Url != "" {
									detail += " · " + *item.Url
								} else if item.Command != nil && *item.Command != "" {
									detail += " · " + *item.Command
									if len(item.Args) > 0 {
										detail += " " + strings.Join(item.Args, " ")
									}
								}
								myui.Text(detail).Style(
									style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
							})
							myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								nextEnabled := !item.Enabled
								toggleLbl := locales.SettingsMcpEnabled()
								if item.Enabled {
									toggleLbl = locales.SettingsMcpDisabled()
								}
								components.ActionButton(toggleLbl, components.ButtonGhost, p).
									Label("settings-mcp-server-toggle-" + item.Name).
									OnClick(func() {
										_ = pg.ToggleHostMcpServer(s, selHost, item.Name, nextEnabled)
									})
								components.ActionButton(locales.CommonDelete(), components.ButtonGhost, p).
									Label("settings-mcp-server-remove-" + item.Name).
									OnClick(func() {
										_ = pg.RemoveHostMcpServer(s, selHost, item.Name)
									})
							})
						})
					}
				}

				if notice != "" {
					myui.Text(notice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Accent))
				}
			})
		})
	})
}

func mcpHostStatusTag(st protocol.McpInstallStatus) (string, components.TagTone) {
	switch st.Kind {
	case protocol.McpInstallStatusKindInstalled:
		return locales.SettingsMcpStatusInstalled(), components.TagToneOk
	case protocol.McpInstallStatusKindOutdated:
		return locales.SettingsMcpStatusOutdated(), components.TagToneWait
	case protocol.McpInstallStatusKindUnsupported:
		return locales.SettingsMcpStatusUnsupported(), components.TagToneBad
	default:
		return locales.SettingsMcpStatusNotInstalled(), components.TagToneNeutral
	}
}

// --- #069 MCP Server Undo-Over-Confirmation ---

func (pg *Page) snapshotHostMcpServer(host protocol.McpHostId, name string) (protocol.McpServerEntry, bool) {
	ex := pg.extra
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	for _, srv := range ex.mcpServers[host] {
		if srv.Name == name {
			cp := srv
			cp.Args = slices.Clone(srv.Args)
			cp.Env = maps.Clone(srv.Env)
			cp.Headers = maps.Clone(srv.Headers)
			return cp, true
		}
	}
	return protocol.McpServerEntry{}, false
}

func (pg *Page) notifyMcpServerRemovedUndo(s *shell.Shell, host protocol.McpHostId, removed protocol.McpServerEntry) {
	if s == nil || removed.Name == "" {
		return
	}
	zh := isZhLocale(s)
	s.NotifyUndo(
		fmt.Sprintf(zhOr(zh, "已移除 MCP 服务器 %s", "Removed MCP server %s"), removed.Name),
		zhOr(zh, "点击撤销可立即恢复该条 Server 的命令与参数配置。", "Click Undo to restore command and arguments immediately."),
		zhOr(zh, "撤销", "Undo"),
		8*time.Second,
		func() { _ = pg.restoreHostMcpServer(s, host, removed) },
	)
}

func (pg *Page) restoreHostMcpServer(s *shell.Shell, host protocol.McpHostId, entry protocol.McpServerEntry) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	in := protocol.McpServerSaveInput{
		Host: host, Name: entry.Name, Transport: entry.Transport, Command: entry.Command,
		Args: slices.Clone(entry.Args), Env: maps.Clone(entry.Env), Url: entry.Url,
		Headers: maps.Clone(entry.Headers), Enabled: entry.Enabled,
	}
	if in.Transport == "" {
		in.Transport = protocol.McpServerTransportKindStdio
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerSave.Op(), in)
	if err == nil {
		ex := pg.extra
		pg.extraMu.Lock()
		var res protocol.McpServerListResult
		if len(raw.Payload) > 0 && json.Unmarshal(raw.Payload, &res) == nil && len(res.Servers) > 0 {
			ex.mcpServers[host] = res.Servers
		} else {
			ex.mcpServers[host] = append(ex.mcpServers[host], entry)
		}
		pg.extraMu.Unlock()
	}
	pg.setSettingsNotice(s, err, zhOr(isZhLocale(s), "已恢复 MCP 服务器 ", "Restored MCP server ")+entry.Name)
	return err
}

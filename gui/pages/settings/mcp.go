package settings

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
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
	if !ex.mcpAsync.CanAutoFetch() || !ex.mcpAsync.BeginLoad() {
		return
	}
	repo := strings.TrimSpace(ex.mcpRepoPath.Peek())
	selHost := ex.mcpSelectedHost
	if selHost == "" {
		selHost = protocol.McpHostIdClaude
		ex.mcpSelectedHost = selHost
	}
	tg := pg.ensureTasks()

	tg.Go("settings-mcp-load", func(ctx context.Context) {
		listRes, listErr := pg.fetchMcpList(ctx, s, repo)
		srvRes, srvErr := pg.fetchMcpServers(ctx, s, selHost)
		s.UpdateOnMain(func() {
			pg.applyMcpSettingsLoad(s, selHost, listRes, listErr, srvRes, srvErr)
		})
		tg.NotifyWake()
	})
}

func (pg *Page) applyMcpSettingsLoad(
	s *shell.Shell,
	selHost protocol.McpHostId,
	listRes *protocol.McpListResult,
	listErr error,
	srvRes *protocol.McpServerListResult,
	srvErr error,
) {
	ex := pg.extra
	ex.mcpAsync.Succeed("")
	if listErr == nil && listRes != nil {
		ex.mcpList = listRes
	}
	if srvErr == nil && srvRes != nil {
		ex.mcpServers[selHost] = srvRes.Servers
		if srvRes.ConfigPath != nil {
			ex.mcpConfigPath[selHost] = *srvRes.ConfigPath
		}
	}
	if s != nil {
		s.Bump()
	}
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
	res, err := s.Bridge.Call(ctx, protocol.OpRuntimeMcpList, in)
	if err != nil {
		return nil, err
	}
	return &res, nil
}

func (pg *Page) fetchMcpServers(parentCtx context.Context, s *shell.Shell, host protocol.McpHostId) (*protocol.McpServerListResult, error) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(parentCtx, 10*time.Second)
	defer cancel()
	res, err := s.Bridge.Call(ctx, protocol.OpRuntimeMcpServerList, protocol.McpServerListInput{Host: host})
	if err != nil {
		return nil, err
	}
	return &res, nil
}

// RefreshMcpSettings loads MCP host installation state and configured servers for the selected host.
func (pg *Page) RefreshMcpSettings(s *shell.Shell, repoPath string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := pg.extra
	selHost := ex.mcpSelectedHost
	if selHost == "" {
		selHost = protocol.McpHostIdClaude
		ex.mcpSelectedHost = selHost
	}
	if r := strings.TrimSpace(repoPath); r != "" {
		ex.mcpRepoPath.Set(r)
	}
	listRes, err := pg.fetchMcpList(context.Background(), s, strings.TrimSpace(ex.mcpRepoPath.Peek()))
	srvRes, _ := pg.fetchMcpServers(context.Background(), s, selHost)
	ex.mcpAsync.Succeed("")
	if listRes != nil {
		ex.mcpList = listRes
	}
	if srvRes != nil {
		ex.mcpServers[selHost] = srvRes.Servers
		if srvRes.ConfigPath != nil {
			ex.mcpConfigPath[selHost] = *srvRes.ConfigPath
		}
	}
	pg.setMcpNotice(s, err, locales.SettingsMcpRefreshedMsg())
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
	_, err := s.Bridge.Call(context.Background(), protocol.OpRuntimeMcpInstall, in)
	if err == nil {
		if listRes, lErr := pg.fetchMcpList(context.Background(), s, rp); lErr == nil && listRes != nil {
			ex.mcpList = listRes
			ex.mcpAsync.Succeed("")
		}
	}
	pg.setMcpNotice(s, err, locales.SettingsMcpInstalledMsg())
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
	_, err := s.Bridge.Call(context.Background(), protocol.OpRuntimeMcpUninstall, in)
	if err == nil && ex.mcpAsync.Loaded {
		if listRes, lErr := pg.fetchMcpList(context.Background(), s, rp); lErr == nil && listRes != nil {
			ex.mcpList = listRes
		}
	}
	pg.setMcpNotice(s, err, "已卸载 MCP 宿主 "+string(host))
	return err
}

// SelectMcpHost switches the active host inspected in the custom MCP server section and loads its servers.
func (pg *Page) SelectMcpHost(s *shell.Shell, host protocol.McpHostId) error {
	if s == nil {
		return nil
	}
	ex := pg.extra
	ex.mcpSelectedHost = host
	if s.Bridge == nil {
		s.Bump()
		return nil
	}
	srvRes, err := pg.fetchMcpServers(context.Background(), s, host)
	if err == nil && srvRes != nil {
		ex.mcpServers[host] = srvRes.Servers
		if srvRes.ConfigPath != nil {
			ex.mcpConfigPath[host] = *srvRes.ConfigPath
		}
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
	transport := ex.mcpServerTransport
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
	res, err := s.Bridge.Call(context.Background(), protocol.OpRuntimeMcpServerSave, in)
	if err == nil {
		ex.mcpServers[host] = res.Servers
		if res.ConfigPath != nil {
			ex.mcpConfigPath[host] = *res.ConfigPath
		}
		ex.mcpFormOpen = false
		ex.mcpServerName.Set("")
		ex.mcpServerCommand.Set("")
		ex.mcpServerArgs.Set("")
		ex.mcpServerURL.Set("")
	}
	pg.setMcpNotice(s, err, locales.SettingsMcpSavedServerMsg())
	return err
}

// ToggleHostMcpServer enables or disables a third-party MCP server entry on a host.
func (pg *Page) ToggleHostMcpServer(s *shell.Shell, host protocol.McpHostId, name string, enabled bool) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := pg.extra
	res, err := s.Bridge.Call(context.Background(), protocol.OpRuntimeMcpServerToggle, protocol.McpServerToggleInput{
		Host:    host,
		Name:    name,
		Enabled: enabled,
	})
	if err == nil {
		ex.mcpServers[host] = res.Servers
	}
	pg.setMcpNotice(s, err, locales.SettingsMcpToggledServerMsg())
	return err
}

// RemoveHostMcpServer removes a third-party MCP server entry from a host config.
func (pg *Page) RemoveHostMcpServer(s *shell.Shell, host protocol.McpHostId, name string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := pg.extra
	removed, hadRemoved := pg.snapshotHostMcpServer(host, name)
	res, err := s.Bridge.Call(context.Background(), protocol.OpRuntimeMcpServerRemove, protocol.McpServerRemoveInput{
		Host: host,
		Name: name,
	})
	if err == nil {
		ex.mcpServers[host] = res.Servers
	}
	if err == nil && hadRemoved {
		pg.notifyMcpServerRemovedUndo(s, host, removed)
	}
	pg.setMcpNotice(s, err, locales.SettingsMcpRemovedServerMsg())
	return err
}

func (pg *Page) renderMcpSettingsPanel(s *shell.Shell, p design.Palette) {
	ex := pg.extra
	notice := ex.mcpNotice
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

	zh := isZhLocale(s)
	myui.Column().Label("settings-mcp-panel").Style(style.Gap(20)).Children(func() {
		// Group 1: Bridge Endpoint & Repository Scope
		Group(p, tr(zh, "Bridge Endpoint", "桥接端点"), "", func() {
			myui.Column().Style(style.Padding(14, 16, 14, 16), style.Gap(10), style.Width(style.Percent(100))).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(12)).Children(func() {
					settingsSectionTitle(p, tr(zh, "Local MCP Bridge", "本机桥接"), locales.SettingsMcpEndpointDesc())
					design.ActionButtonWithIcon("refresh", tr(zh, "Refresh", "刷新"), design.ButtonSecondary, p).
						Label("settings-mcp-refresh").
						OnClick(func() {
							_ = pg.RefreshMcpSettings(s, ex.mcpRepoPath.Peek())
						})
				})

				if mcpList != nil && mcpList.HttpUrl != nil && *mcpList.HttpUrl != "" {
					myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
						design.Text(locales.SettingsMcpHttpUrl(), design.RoleMuted, p)
						design.Text(*mcpList.HttpUrl, design.RoleCode, p, style.TextColor(p.Accent))
					})
				}

				myui.Row().Style(style.Gap(8), style.Width(style.Percent(100)), style.Align(style.Center)).Children(func() {
					design.Text(locales.SettingsMcpRepoScope(), design.RoleMuted, p)
					repoIn := design.BareInput(ex.mcpRepoPath, p)
					repoIn.Label("settings-mcp-repo-input")
					repoIn.Placeholder("/path/to/repo")
					repoIn.Style(style.Grow(1), style.Height(30), style.FontSize(12))
				})

				if mcpList != nil && mcpList.LegacyGlobalHosts != nil && len(*mcpList.LegacyGlobalHosts) > 0 {
					var legacyNames []string
					for _, lh := range *mcpList.LegacyGlobalHosts {
						legacyNames = append(legacyNames, string(lh))
					}
					design.Text(locales.SettingsMcpLegacyWarning()+": "+strings.Join(legacyNames, ", "), design.RoleCaption, p, style.TextColor(p.WarnInk))
				}
			})
		})

		// Group 2: External Coding Hosts with Brand EngineLogos
		Group(p, tr(zh, "Coding Hosts", "宿主同步"), tr(zh, "Inject VibeValley MCP into local agents", "一键注入外部编码宿主"), func() {
			myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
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
									design.EngineLogo(string(h.Id), 18, p)
									design.Text(h.Label, design.RoleBody, p)
									design.Tag(statusLbl, statusTone, p)
								})
								if h.ConfigPath != nil && strings.TrimSpace(*h.ConfigPath) != "" {
									design.Text(*h.ConfigPath, design.RoleCode, p, style.TextColor(p.Faint))
								}
							})
							myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								if h.HttpSnippet != nil && *h.HttpSnippet != "" {
									snipBtnLbl := locales.SettingsMcpViewSnippet()
									if snippetHost == h.Id {
										snipBtnLbl = locales.SettingsMcpHideSnippet()
									}
									design.ActionButton(snipBtnLbl, design.ButtonGhost, p).
										Label("settings-mcp-snippet-" + string(h.Id)).
										OnClick(func() {
											if ex.mcpSnippetHost == h.Id {
												ex.mcpSnippetHost = ""
											} else {
												ex.mcpSnippetHost = h.Id
											}
											s.Bump()
										})
								}
								design.ActionButton(installLbl, design.ButtonSecondary, p).
									Label("settings-mcp-install-" + string(h.Id)).
									OnClick(func() {
										_ = pg.InstallMcpHost(s, h.Id, ex.mcpRepoPath.Peek())
									})
								design.ActionButton(locales.SettingsUninstallMcp(), design.ButtonGhost, p).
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
								style.Radius(design.DefaultRadii.LG),
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							).Children(func() {
								design.Text(*h.HttpSnippet, design.RoleCode, p)
							})
						}
					})
				}
			})
		})

		// Group 3: Third-Party MCP Servers per Host
		Group(p, tr(zh, "Custom Servers", "外部服务"), "", func() {
			myui.Column().Style(style.Padding(14, 16, 14, 16), style.Gap(12), style.Width(style.Percent(100))).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(12)).Children(func() {
					settingsSectionTitle(p, tr(zh, "Host Servers", "第三方服务"), locales.SettingsMcpServersDesc())
					design.ActionButtonWithIcon("add", tr(zh, "Add Server", "新增服务"), design.ButtonSecondary, p).
						Label("settings-mcp-server-add").
						OnClick(func() {
							ex.mcpFormOpen = !ex.mcpFormOpen
							s.Bump()
						})
				})

				myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
					for _, hid := range protocol.AllMcpHostIds {
						h := hid
						variant := design.ButtonGhost
						if selHost == h {
							variant = design.ButtonSecondary
						}
						design.ActionButton(string(h), variant, p).
							Label("settings-mcp-host-" + string(h)).
							OnClick(func() {
								_ = pg.SelectMcpHost(s, h)
							})
					}
				})

				if cfgPath != "" {
					design.Text(cfgPath, design.RoleCode, p, style.TextColor(p.Faint))
				}

				if formOpen {
					myui.Column().Label("settings-mcp-server-form").Style(
						style.Padding(12),
						style.Gap(8),
						style.Radius(design.DefaultRadii.LG),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Width(style.Percent(100)),
					).Children(func() {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							stdioVar := design.ButtonGhost
							httpVar := design.ButtonGhost
							if transport == protocol.McpServerTransportKindStdio {
								stdioVar = design.ButtonSecondary
							} else {
								httpVar = design.ButtonSecondary
							}
							design.ActionButton(locales.SettingsMcpTransportStdio(), stdioVar, p).
								Label("settings-mcp-transport-stdio").
								OnClick(func() {
									ex.mcpServerTransport = protocol.McpServerTransportKindStdio
									s.Bump()
								})
							design.ActionButton(locales.SettingsMcpTransportHttp(), httpVar, p).
								Label("settings-mcp-transport-http").
								OnClick(func() {
									ex.mcpServerTransport = protocol.McpServerTransportKindStreamableHttp
									s.Bump()
								})
						})

						nameIn := design.BareInput(ex.mcpServerName, p)
						nameIn.Label("settings-mcp-server-name")
						nameIn.Placeholder(locales.SettingsMcpServerNamePlaceholder())
						nameIn.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12))

						if transport == protocol.McpServerTransportKindStdio {
							cmdIn := design.BareInput(ex.mcpServerCommand, p)
							cmdIn.Label("settings-mcp-server-cmd")
							cmdIn.Placeholder(locales.SettingsMcpServerCmdPlaceholder())
							cmdIn.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12))

							argsIn := design.BareInput(ex.mcpServerArgs, p)
							argsIn.Label("settings-mcp-server-args")
							argsIn.Placeholder(locales.SettingsMcpServerArgsPlaceholder())
							argsIn.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12))
						} else {
							urlIn := design.BareInput(ex.mcpServerURL, p)
							urlIn.Label("settings-mcp-server-url")
							urlIn.Placeholder(locales.SettingsMcpServerUrlPlaceholder())
							urlIn.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12))
						}

						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							design.ActionButton(locales.SettingsMcpSaveServer(), design.ButtonPrimary, p).
								Label("settings-mcp-server-save").
								OnClick(func() {
									_ = pg.SaveHostMcpServer(s, selHost)
								})
							design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).OnClick(func() {
								ex.mcpFormOpen = false
								s.Bump()
							})
						})
					})
				}

				if len(servers) == 0 {
					design.Text(locales.SettingsMcpNoServers(), design.RoleMuted, p)
				} else {
					for i, srv := range servers {
						item := srv
						settingsCardRow(p, i == len(servers)-1, func() {
							myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
								myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									design.Text(item.Name, design.RoleBody, p)
									stateLbl := locales.SettingsMcpDisabled()
									stateTone := design.TagToneNeutral
									if item.Enabled {
										stateLbl = locales.SettingsMcpEnabled()
										stateTone = design.TagToneOk
									}
									design.Tag(stateLbl, stateTone, p)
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
								design.Text(detail, design.RoleCode, p, style.TextColor(p.Faint))
							})
							myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								nextEnabled := !item.Enabled
								toggleLbl := locales.SettingsMcpEnabled()
								if item.Enabled {
									toggleLbl = locales.SettingsMcpDisabled()
								}
								design.ActionButton(toggleLbl, design.ButtonGhost, p).
									Label("settings-mcp-server-toggle-" + item.Name).
									OnClick(func() {
										_ = pg.ToggleHostMcpServer(s, selHost, item.Name, nextEnabled)
									})
								design.ActionButton(locales.CommonDelete(), design.ButtonGhost, p).
									Label("settings-mcp-server-remove-" + item.Name).
									OnClick(func() {
										_ = pg.RemoveHostMcpServer(s, selHost, item.Name)
									})
							})
						})
					}
				}

				if notice != "" {
					design.Text(notice, design.RoleCaption, p, style.TextColor(p.Accent))
				}
			})
		})
	})
}

func mcpHostStatusTag(st protocol.McpInstallStatus) (string, design.TagTone) {
	switch st.Kind {
	case protocol.McpInstallStatusKindInstalled:
		return locales.SettingsMcpStatusInstalled(), design.TagToneOk
	case protocol.McpInstallStatusKindOutdated:
		return locales.SettingsMcpStatusOutdated(), design.TagToneWait
	case protocol.McpInstallStatusKindUnsupported:
		return locales.SettingsMcpStatusUnsupported(), design.TagToneBad
	default:
		return locales.SettingsMcpStatusNotInstalled(), design.TagToneNeutral
	}
}

// --- #069 MCP Server Undo-Over-Confirmation ---

func (pg *Page) snapshotHostMcpServer(host protocol.McpHostId, name string) (protocol.McpServerEntry, bool) {
	for _, srv := range pg.extra.mcpServers[host] {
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
		fmt.Sprintf(design.PickLocale(zh, "已移除 MCP 服务器 %s", "Removed MCP server %s"), removed.Name),
		design.PickLocale(zh, "点击撤销可立即恢复该条 Server 的命令与参数配置。", "Click Undo to restore command and arguments immediately."),
		design.PickLocale(zh, "撤销", "Undo"),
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
	res, err := s.Bridge.Call(context.Background(), protocol.OpRuntimeMcpServerSave, in)
	if err == nil {
		if len(res.Servers) > 0 {
			pg.extra.mcpServers[host] = res.Servers
		} else {
			pg.extra.mcpServers[host] = append(pg.extra.mcpServers[host], entry)
		}
	}
	pg.setMcpNotice(s, err, design.PickLocale(isZhLocale(s), "已恢复 MCP 服务器 ", "Restored MCP server ")+entry.Name)
	return err
}

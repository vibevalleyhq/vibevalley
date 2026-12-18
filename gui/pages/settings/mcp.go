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
	pg.extraMu.Lock()
	if !ex.mcpAsync.CanAutoFetch() || !ex.mcpAsync.BeginLoad() {
		pg.extraMu.Unlock()
		return
	}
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
		pg.extraMu.Unlock()
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { s.MarkDirty() })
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
	res, err := shell.CallServer[protocol.McpListResult](ctx, s, protocol.EndpointRuntimeMcpList, in)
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
	res, err := shell.CallServer[protocol.McpServerListResult](ctx, s, protocol.EndpointRuntimeMcpServerList, protocol.McpServerListInput{Host: host})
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
	pg.extraMu.Unlock()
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
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpInstall.Op(), in)
	if err == nil {
		if listRes, lErr := pg.fetchMcpList(context.Background(), s, rp); lErr == nil && listRes != nil {
			pg.extraMu.Lock()
			ex.mcpList = listRes
			ex.mcpAsync.Succeed("")
			pg.extraMu.Unlock()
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
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpUninstall.Op(), in)
	if err == nil && ex.mcpAsync.Loaded {
		if listRes, lErr := pg.fetchMcpList(context.Background(), s, rp); lErr == nil && listRes != nil {
			pg.extraMu.Lock()
			ex.mcpList = listRes
			pg.extraMu.Unlock()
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
	pg.extraMu.Lock()
	ex.mcpSelectedHost = host
	pg.extraMu.Unlock()
	if s.Bridge == nil {
		s.MarkDirty()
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
	s.MarkDirty()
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
	res, err := shell.CallServer[protocol.McpServerListResult](context.Background(), s, protocol.EndpointRuntimeMcpServerSave, in)
	if err == nil {
		pg.extraMu.Lock()
		ex.mcpServers[host] = res.Servers
		if res.ConfigPath != nil {
			ex.mcpConfigPath[host] = *res.ConfigPath
		}
		ex.mcpFormOpen = false
		pg.extraMu.Unlock()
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
	res, err := shell.CallServer[protocol.McpServerListResult](context.Background(), s, protocol.EndpointRuntimeMcpServerToggle, protocol.McpServerToggleInput{
		Host:    host,
		Name:    name,
		Enabled: enabled,
	})
	if err == nil {
		pg.extraMu.Lock()
		ex.mcpServers[host] = res.Servers
		pg.extraMu.Unlock()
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
	res, err := shell.CallServer[protocol.McpServerListResult](context.Background(), s, protocol.EndpointRuntimeMcpServerRemove, protocol.McpServerRemoveInput{
		Host: host,
		Name: name,
	})
	if err == nil {
		pg.extraMu.Lock()
		ex.mcpServers[host] = res.Servers
		pg.extraMu.Unlock()
	}
	if err == nil && hadRemoved {
		pg.notifyMcpServerRemovedUndo(s, host, removed)
	}
	pg.setMcpNotice(s, err, locales.SettingsMcpRemovedServerMsg())
	return err
}

type mcpPanelSnapshot struct {
	notice      string
	mcpList     *protocol.McpListResult
	selHost     protocol.McpHostId
	snippetHost protocol.McpHostId
	servers     []protocol.McpServerEntry
	cfgPath     string
	formOpen    bool
	transport   protocol.McpServerTransportKind
}

func snapshotMcpPanelState(pg *Page) mcpPanelSnapshot {
	ex := pg.extra
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()

	selHost := ex.mcpSelectedHost
	if selHost == "" {
		selHost = protocol.McpHostIdClaude
	}
	transport := ex.mcpServerTransport
	if transport == "" {
		transport = protocol.McpServerTransportKindStdio
	}
	return mcpPanelSnapshot{
		notice:      ex.mcpNotice,
		mcpList:     ex.mcpList,
		selHost:     selHost,
		snippetHost: ex.mcpSnippetHost,
		servers:     append([]protocol.McpServerEntry(nil), ex.mcpServers[selHost]...),
		cfgPath:     ex.mcpConfigPath[selHost],
		formOpen:    ex.mcpFormOpen,
		transport:   transport,
	}
}

func (pg *Page) renderMcpSettingsPanel(s *shell.Shell, p design.Palette) {
	st := snapshotMcpPanelState(pg)
	zh := isZhLocale(s)
	myui.Column().Label("settings-mcp-panel").Style(style.Gap(20)).Children(func() {
		renderMcpBridgeEndpointGroup(pg, s, p, st.mcpList, zh)
		renderMcpCodingHostsGroup(pg, s, p, st, zh)
		renderMcpCustomServersGroup(pg, s, p, st, zh)
	})
}

func renderMcpBridgeEndpointGroup(pg *Page, s *shell.Shell, p design.Palette, mcpList *protocol.McpListResult, zh bool) {
	ex := pg.extra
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
			if legacyText := formatMcpLegacyHosts(mcpList); legacyText != "" {
				design.Text(locales.SettingsMcpLegacyWarning()+": "+legacyText, design.RoleCaption, p, style.TextColor(p.WarnInk))
			}
		})
	})
}

func formatMcpLegacyHosts(mcpList *protocol.McpListResult) string {
	if mcpList == nil || mcpList.LegacyGlobalHosts == nil || len(*mcpList.LegacyGlobalHosts) == 0 {
		return ""
	}
	legacyNames := make([]string, 0, len(*mcpList.LegacyGlobalHosts))
	for _, lh := range *mcpList.LegacyGlobalHosts {
		legacyNames = append(legacyNames, string(lh))
	}
	return strings.Join(legacyNames, ", ")
}

func renderMcpCodingHostsGroup(pg *Page, s *shell.Shell, p design.Palette, st mcpPanelSnapshot, zh bool) {
	Group(p, tr(zh, "Coding Hosts", "宿主同步"), tr(zh, "Inject VibeValley MCP into local agents", "一键注入外部编码宿主"), func() {
		myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
			hosts := mcpHostInfoList(st.mcpList)
			for idx, h := range hosts {
				renderMcpHostRow(pg, s, p, h, st.snippetHost, idx == len(hosts)-1)
			}
		})
	})
}

func mcpHostInfoList(mcpList *protocol.McpListResult) []protocol.McpHostInfo {
	if mcpList != nil && len(mcpList.Hosts) > 0 {
		return mcpList.Hosts
	}
	hosts := make([]protocol.McpHostInfo, 0, len(protocol.AllMcpHostIds))
	for _, hid := range protocol.AllMcpHostIds {
		hosts = append(hosts, protocol.McpHostInfo{
			Id:     hid,
			Label:  string(hid),
			Status: protocol.McpInstallStatusNotInstalled(),
		})
	}
	return hosts
}

func renderMcpHostRow(pg *Page, s *shell.Shell, p design.Palette, h protocol.McpHostInfo, snippetHost protocol.McpHostId, lastRow bool) {
	ex := pg.extra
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
			renderMcpHostActions(pg, s, p, h, snippetHost, installLbl, ex.mcpRepoPath)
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

func renderMcpHostActions(
	pg *Page,
	s *shell.Shell,
	p design.Palette,
	h protocol.McpHostInfo,
	snippetHost protocol.McpHostId,
	installLbl string,
	repoPath *myui.Signal[string],
) {
	myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
		if h.HttpSnippet != nil && *h.HttpSnippet != "" {
			snipBtnLbl := locales.SettingsMcpViewSnippet()
			if snippetHost == h.Id {
				snipBtnLbl = locales.SettingsMcpHideSnippet()
			}
			design.ActionButton(snipBtnLbl, design.ButtonGhost, p).
				Label("settings-mcp-snippet-" + string(h.Id)).
				OnClick(func() {
					toggleMcpSnippetHost(pg, s, h.Id)
				})
		}
		design.ActionButton(installLbl, design.ButtonSecondary, p).
			Label("settings-mcp-install-" + string(h.Id)).
			OnClick(func() {
				_ = pg.InstallMcpHost(s, h.Id, repoPath.Peek())
			})
		design.ActionButton(locales.SettingsUninstallMcp(), design.ButtonGhost, p).
			Label("settings-mcp-uninstall-" + string(h.Id)).
			OnClick(func() {
				_ = pg.UninstallMcpHost(s, h.Id)
			})
	})
}

func toggleMcpSnippetHost(pg *Page, s *shell.Shell, hostID protocol.McpHostId) {
	pg.extraMu.Lock()
	if pg.extra.mcpSnippetHost == hostID {
		pg.extra.mcpSnippetHost = ""
	} else {
		pg.extra.mcpSnippetHost = hostID
	}
	pg.extraMu.Unlock()
	s.MarkDirty()
}

func renderMcpCustomServersGroup(pg *Page, s *shell.Shell, p design.Palette, st mcpPanelSnapshot, zh bool) {
	Group(p, tr(zh, "Custom Servers", "外部服务"), "", func() {
		myui.Column().Style(style.Padding(14, 16, 14, 16), style.Gap(12), style.Width(style.Percent(100))).Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(12)).Children(func() {
				settingsSectionTitle(p, tr(zh, "Host Servers", "第三方服务"), locales.SettingsMcpServersDesc())
				design.ActionButtonWithIcon("add", tr(zh, "Add Server", "新增服务"), design.ButtonSecondary, p).
					Label("settings-mcp-server-add").
					OnClick(func() {
						pg.extraMu.Lock()
						pg.extra.mcpFormOpen = !pg.extra.mcpFormOpen
						pg.extraMu.Unlock()
						s.MarkDirty()
					})
			})
			renderMcpHostSelectorRow(pg, s, p, st.selHost)
			if st.cfgPath != "" {
				design.Text(st.cfgPath, design.RoleCode, p, style.TextColor(p.Faint))
			}
			if st.formOpen {
				renderMcpAddServerForm(pg, s, p, st)
			}
			renderMcpServerList(pg, s, p, st.selHost, st.servers)
			if st.notice != "" {
				design.Text(st.notice, design.RoleCaption, p, style.TextColor(p.Accent))
			}
		})
	})
}

func renderMcpHostSelectorRow(pg *Page, s *shell.Shell, p design.Palette, selHost protocol.McpHostId) {
	myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
		for _, h := range protocol.AllMcpHostIds {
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
}

func renderMcpAddServerForm(pg *Page, s *shell.Shell, p design.Palette, st mcpPanelSnapshot) {
	ex := pg.extra
	setTransport := func(kind protocol.McpServerTransportKind) {
		pg.extraMu.Lock()
		ex.mcpServerTransport = kind
		pg.extraMu.Unlock()
		s.MarkDirty()
	}
	myui.Column().Label("settings-mcp-server-form").Style(
		style.Padding(12),
		style.Gap(8),
		style.Radius(design.DefaultRadii.LG),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Width(style.Percent(100)),
	).Children(func() {
		stdioVar, httpVar := design.ButtonGhost, design.ButtonGhost
		if st.transport == protocol.McpServerTransportKindStdio {
			stdioVar = design.ButtonSecondary
		} else {
			httpVar = design.ButtonSecondary
		}
		myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			design.ActionButton(locales.SettingsMcpTransportStdio(), stdioVar, p).
				Label("settings-mcp-transport-stdio").
				OnClick(func() { setTransport(protocol.McpServerTransportKindStdio) })
			design.ActionButton(locales.SettingsMcpTransportHttp(), httpVar, p).
				Label("settings-mcp-transport-http").
				OnClick(func() { setTransport(protocol.McpServerTransportKindStreamableHttp) })
		})
		renderMcpFormField(ex.mcpServerName, "settings-mcp-server-name", locales.SettingsMcpServerNamePlaceholder(), p)
		if st.transport == protocol.McpServerTransportKindStdio {
			renderMcpFormField(ex.mcpServerCommand, "settings-mcp-server-cmd", locales.SettingsMcpServerCmdPlaceholder(), p)
			renderMcpFormField(ex.mcpServerArgs, "settings-mcp-server-args", locales.SettingsMcpServerArgsPlaceholder(), p)
		} else {
			renderMcpFormField(ex.mcpServerURL, "settings-mcp-server-url", locales.SettingsMcpServerUrlPlaceholder(), p)
		}
		myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			design.ActionButton(locales.SettingsMcpSaveServer(), design.ButtonPrimary, p).
				Label("settings-mcp-server-save").
				OnClick(func() { _ = pg.SaveHostMcpServer(s, st.selHost) })
			design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).OnClick(func() {
				pg.extraMu.Lock()
				ex.mcpFormOpen = false
				pg.extraMu.Unlock()
				s.MarkDirty()
			})
		})
	})
}

func renderMcpFormField(sig *myui.Signal[string], label, placeholder string, p design.Palette) {
	in := design.BareInput(sig, p)
	in.Label(label)
	in.Placeholder(placeholder)
	in.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12))
}

func renderMcpServerList(pg *Page, s *shell.Shell, p design.Palette, selHost protocol.McpHostId, servers []protocol.McpServerEntry) {
	if len(servers) == 0 {
		design.Text(locales.SettingsMcpNoServers(), design.RoleMuted, p)
		return
	}
	for i, item := range servers {
		renderMcpServerRow(pg, s, p, selHost, item, i == len(servers)-1)
	}
}

func renderMcpServerRow(pg *Page, s *shell.Shell, p design.Palette, selHost protocol.McpHostId, item protocol.McpServerEntry, last bool) {
	stateLbl, stateTone := locales.SettingsMcpDisabled(), design.TagToneNeutral
	toggleLbl := locales.SettingsMcpEnabled()
	if item.Enabled {
		stateLbl, stateTone = locales.SettingsMcpEnabled(), design.TagToneOk
		toggleLbl = locales.SettingsMcpDisabled()
	}
	settingsCardRow(p, last, func() {
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				design.Text(item.Name, design.RoleBody, p)
				design.Tag(stateLbl, stateTone, p)
			})
			design.Text(formatMcpServerDetail(item), design.RoleCode, p, style.TextColor(p.Faint))
		})
		myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			design.ActionButton(toggleLbl, design.ButtonGhost, p).
				Label("settings-mcp-server-toggle-" + item.Name).
				OnClick(func() { _ = pg.ToggleHostMcpServer(s, selHost, item.Name, !item.Enabled) })
			design.ActionButton(locales.CommonDelete(), design.ButtonGhost, p).
				Label("settings-mcp-server-remove-" + item.Name).
				OnClick(func() { _ = pg.RemoveHostMcpServer(s, selHost, item.Name) })
		})
	})
}

func formatMcpServerDetail(item protocol.McpServerEntry) string {
	detail := string(item.Transport)
	if item.Url != nil && *item.Url != "" {
		return detail + " · " + *item.Url
	}
	if item.Command != nil && *item.Command != "" {
		detail += " · " + *item.Command
		if len(item.Args) > 0 {
			detail += " " + strings.Join(item.Args, " ")
		}
	}
	return detail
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
	res, err := shell.CallServer[protocol.McpServerListResult](context.Background(), s, protocol.EndpointRuntimeMcpServerSave, in)
	if err == nil {
		ex := pg.extra
		pg.extraMu.Lock()
		if len(res.Servers) > 0 {
			ex.mcpServers[host] = res.Servers
		} else {
			ex.mcpServers[host] = append(ex.mcpServers[host], entry)
		}
		pg.extraMu.Unlock()
	}
	pg.setMcpNotice(s, err, design.PickLocale(isZhLocale(s), "已恢复 MCP 服务器 ", "Restored MCP server ")+entry.Name)
	return err
}

func (pg *Page) RequestClearOutbox(s *shell.Shell, connectorID string) {
	s.RequestClearOutbox(connectorID, func(result protocol.ConnectorOutboxClearResult) {
		pg.recordClearedOutboxPending(s, connectorID, result.Pending)
		s.MarkDirty()
	})
}

// LoadConnectorOutboxSettings hydrates ConnectorOutboxSettings from setting.get once.
func (pg *Page) LoadConnectorOutboxSettings(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	st := pg.outbox
	pg.outboxMu.Lock()
	if st.loaded || st.loading {
		pg.outboxMu.Unlock()
		return
	}
	st.loading = true
	pg.outboxMu.Unlock()

	shell.RequestServer(s, "connector-outbox-settings-load", 5*time.Second, protocol.EndpointSettingGet, nil, func(status protocol.SettingsStatus, err error) {
		pg.outboxMu.Lock()
		st.loading = false
		st.loaded = true
		if err == nil && status.ConnectorOutbox.MaxPending > 0 {
			st.cfg = status.ConnectorOutbox
		}
		pg.outboxMu.Unlock()
		s.MarkDirty()
	})
}

// UpdateConnectorOutboxSettings persists ConnectorOutboxSettings via setting.update.
func (pg *Page) UpdateConnectorOutboxSettings(s *shell.Shell, cfg protocol.ConnectorOutboxSettings) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	st := pg.outbox
	pg.outboxMu.Lock()
	st.saving = true
	st.cfg = cfg
	st.loaded = true
	pg.outboxMu.Unlock()
	s.MarkDirty()

	zh := s.Locale != protocol.LocaleEn
	var retErr error
	cp := cfg
	shell.RequestServer(s, "connector-outbox-settings-save", 5*time.Second, protocol.EndpointSettingUpdate, protocol.SettingsUpdate{
		ConnectorOutbox: &cp,
	}, func(status protocol.SettingsStatus, err error) {
		pg.outboxMu.Lock()
		st.saving = false
		if err == nil && status.ConnectorOutbox.MaxPending > 0 {
			st.cfg = status.ConnectorOutbox
		}
		pg.outboxMu.Unlock()
		retErr = err
		okMsg := "Updated undelivered queue cleanup policy"
		if zh {
			if cfg.AutoDropExcess {
				okMsg = fmt.Sprintf("已开启自动清理（最多保留 %d 条待发消息）", cfg.MaxPending)
			} else {
				okMsg = "已关闭自动清理未投递消息"
			}
		}
		pg.setConnectorNotice(s, err, okMsg)
	})
	return retErr
}

func (pg *Page) recordClearedOutboxPending(s *shell.Shell, connectorID string, remaining int64) {
	var curSeq int64
	if s != nil && s.Bridge != nil {
		if collab := s.Bridge.Collab(); collab != nil {
			curSeq = collab.Seq
		}
	}
	st := pg.outbox
	pg.outboxMu.Lock()
	if st.pendingOverrides == nil {
		st.pendingOverrides = make(map[string]connectorPendingOverride)
	}
	ov := connectorPendingOverride{pending: max(0, remaining), atCollabSeq: curSeq}
	if connectorID == "all" {
		for _, cid := range protocol.AllConnectorIDs {
			st.pendingOverrides[string(cid)] = ov
		}
	} else {
		st.pendingOverrides[connectorID] = ov
	}
	pg.outboxMu.Unlock()
}

func (pg *Page) effectiveConnectorPending(s *shell.Shell, connectorID string, slicePending int64) int64 {
	var curSeq int64
	if s != nil && s.Bridge != nil {
		if collab := s.Bridge.Collab(); collab != nil {
			curSeq = collab.Seq
		}
	}
	st := pg.outbox
	pg.outboxMu.Lock()
	ov, ok := st.pendingOverrides[connectorID]
	if ok && curSeq > ov.atCollabSeq {
		delete(st.pendingOverrides, connectorID)
		ok = false
	}
	pg.outboxMu.Unlock()
	if ok {
		return ov.pending
	}
	return slicePending
}

func (pg *Page) hasLocalClearOverride(s *shell.Shell, connectorID string) bool {
	var curSeq int64
	if s != nil && s.Bridge != nil {
		if collab := s.Bridge.Collab(); collab != nil {
			curSeq = collab.Seq
		}
	}
	st := pg.outbox
	pg.outboxMu.Lock()
	ov, ok := st.pendingOverrides[connectorID]
	pg.outboxMu.Unlock()
	return ok && curSeq <= ov.atCollabSeq
}

func connectorPendingReasonText(zh bool, cs protocol.ConnectorStatus) string {
	switch cs.State {
	case protocol.ConnectorStatePaused:
		if cs.Id == protocol.ConnectorIDWeixin {
			if zh {
				return "微信会话已过期暂停，新消息正进入待发队列，请重新扫码连接或清理队列"
			}
			return "WeChat session expired and paused; new messages are queuing in the outbox."
		}
		if zh {
			return "该渠道连接已暂停，新消息正进入待发队列，请重新连接或清理队列"
		}
		return "Connector is paused; new messages are queuing in the outbox."
	case protocol.ConnectorStateOff:
		if zh {
			return "当前渠道未连接，离线期间产生的消息正滞留在待发队列"
		}
		return "Connector is offline; undelivered messages are waiting in the outbox."
	default:
		return ""
	}
}

func (pg *Page) renderConnectorPendingReason(s *shell.Shell, p design.Palette, cs protocol.ConnectorStatus) {
	effPending := pg.effectiveConnectorPending(s, string(cs.Id), cs.Pending)
	if effPending <= 0 {
		return
	}
	zh := s == nil || s.Locale != protocol.LocaleEn
	reason := connectorPendingReasonText(zh, cs)
	if reason == "" {
		return
	}
	myui.Row().
		Label("connector-pending-reason-"+string(cs.Id)).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(6, 10, 6, 10),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.WarnSoft),
			style.BorderWidth(1),
			style.BorderColor(p.Wheat),
		).
		Children(func() {
			design.Icon("warn", 12, p.WarnInk)
			design.Text(reason, design.RoleMuted, p, style.TextColor(p.WarnInk), style.Grow(1), style.MinWidth(0))
		})
}

func (pg *Page) renderConnectorPendingRow(s *shell.Shell, p design.Palette, connectorID string, pending int64, busy bool) {
	zh := s == nil || s.Locale != protocol.LocaleEn
	effPending := pg.effectiveConnectorPending(s, connectorID, pending)
	wasCleared := pg.hasLocalClearOverride(s, connectorID)
	clearLabel := "Clear Queue"
	if zh {
		clearLabel = "清理待发队列"
	}
	myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
		myui.Textf("%s: %d", locales.SettingsWeixinPending(), effPending).
			Label("connector-pending-count-"+connectorID).
			Style(
				design.FontMono(),
				style.FontSize(12),
				style.TextColor(p.Muted),
			)
		if effPending > 0 || wasCleared {
			design.ActionButtonWithIcon("delete", clearLabel, design.ButtonSecondary, p).
				Label("connector-clear-outbox-"+connectorID).
				Disabled(busy || effPending == 0).
				Style(style.Height(24), style.PaddingX(8)).
				OnClick(func() {
					pg.RequestClearOutbox(s, connectorID)
				})
		}
	})
}

func (pg *Page) renderConnectorPendingBadge(s *shell.Shell, p design.Palette, connectorID string, pending int64, busy bool) {
	effPending := pg.effectiveConnectorPending(s, connectorID, pending)
	if effPending <= 0 {
		return
	}
	zh := s == nil || s.Locale != protocol.LocaleEn
	clearLabel := fmt.Sprintf("Clear (%d)", effPending)
	if zh {
		clearLabel = fmt.Sprintf("清理待发 (%d)", effPending)
	}
	design.ActionButtonWithIcon("delete", clearLabel, design.ButtonSecondary, p).
		Label("connector-clear-outbox-"+connectorID).
		Disabled(busy).
		Style(style.Height(24), style.PaddingX(8)).
		OnClick(func() {
			pg.RequestClearOutbox(s, connectorID)
		})
}

func (pg *Page) renderConnectorOutboxPolicyCard(s *shell.Shell, p design.Palette, statusByID map[protocol.ConnectorID]protocol.ConnectorStatus) {
	pg.LoadConnectorOutboxSettings(s)
	st := pg.outbox
	pg.outboxMu.Lock()
	cfg := st.cfg
	saving := st.saving
	pg.outboxMu.Unlock()

	var totalPending int64
	for _, cs := range statusByID {
		totalPending += pg.effectiveConnectorPending(s, string(cs.Id), cs.Pending)
	}
	zh := s == nil || s.Locale != protocol.LocaleEn
	title := "Undelivered Queue Cleanup"
	desc := "Automatically drop excess or expired undelivered connector messages, or clear the backlog now."
	toggleTitle := "Auto-clean excess undelivered messages"
	toggleDesc := "When enabled, oldest pending messages beyond the cap or age window are automatically dropped."
	capLabel := "Max pending kept"
	ageLabel := "Drop older than"
	clearAllLabel := fmt.Sprintf("Clear All Undelivered (%d)", totalPending)
	if zh {
		title = "未投递渠道消息清理"
		desc = "当外部渠道离线或暂停导致待发消息积压时，可开启自动清理开关或一键清空积压队列。"
		toggleTitle = "自动清理过多未投递的渠道消息"
		toggleDesc = "开启后自动丢弃超出上限或超时的积压待发消息，并立即清理当前超额队列。"
		capLabel = "最多保留待发条数"
		ageLabel = "超时自动丢弃"
		clearAllLabel = fmt.Sprintf("立即清理全部未投递消息 (%d 条)", totalPending)
	}

	settingsCard(p, func() {
		myui.Column().Label("settings-connector-outbox-card").Style(style.Padding(16), style.Gap(12)).Children(func() {
			settingsSectionTitle(p, title, desc)

			// Main auto-cleanup toggle row
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Gap(12),
					style.Padding(10, 12, 10, 12),
					style.Radius(design.DefaultRadii.MD),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						design.Text(toggleTitle, design.RoleHeading, p)
						design.Text(toggleDesc, design.RoleMuted, p)
					})
					toggleLabel := "OFF"
					toggleTone := design.ButtonSecondary
					if cfg.AutoDropExcess {
						toggleLabel = "ON"
						toggleTone = design.ButtonPrimary
					}
					if zh {
						if cfg.AutoDropExcess {
							toggleLabel = "已开启"
						} else {
							toggleLabel = "已关闭"
						}
					}
					design.ActionButton(toggleLabel, toggleTone, p).
						Label("connector-outbox-auto-drop-toggle").
						Disabled(saving).
						Style(style.Height(28), style.PaddingX(12)).
						OnClick(func() {
							next := cfg
							next.AutoDropExcess = !cfg.AutoDropExcess
							_ = pg.UpdateConnectorOutboxSettings(s, next)
						})
				})

			// Preset cap & age controls
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Align(style.Center), style.Gap(14)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Text(capLabel, design.RoleMuted, p)
					for _, capVal := range []int64{20, 50, 100} {
						v := capVal
						tone := design.ButtonGhost
						if cfg.MaxPending == v {
							tone = design.ButtonSecondary
						}
						design.ActionButton(fmt.Sprintf("%d", v), tone, p).
							Label(fmt.Sprintf("connector-outbox-cap-%d", v)).
							Disabled(saving).
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								next := cfg
								next.MaxPending = v
								_ = pg.UpdateConnectorOutboxSettings(s, next)
							})
					}
				})
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Text(ageLabel, design.RoleMuted, p)
					ageOpts := []struct {
						hours int64
						label string
					}{
						{6, "6h"},
						{24, "24h"},
						{72, "72h"},
						{0, func() string {
							if zh {
								return "不限"
							}
							return "Off"
						}()},
					}
					for _, opt := range ageOpts {
						o := opt
						tone := design.ButtonGhost
						if cfg.MaxAgeHours == o.hours {
							tone = design.ButtonSecondary
						}
						design.ActionButton(o.label, tone, p).
							Label(fmt.Sprintf("connector-outbox-age-%d", o.hours)).
							Disabled(saving).
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								next := cfg
								next.MaxAgeHours = o.hours
								_ = pg.UpdateConnectorOutboxSettings(s, next)
							})
					}
				})
			})

			// One-click clear all pending button
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.ActionButtonWithIcon("delete", clearAllLabel, design.ButtonSecondary, p).
					Label("connector-clear-outbox-all").
					Disabled(saving || totalPending == 0).
					OnClick(func() {
						pg.RequestClearOutbox(s, "all")
					})
			})
		})
	})
}

// renderExternalConnectorsCard renders Feishu & QQ bot controls with progressive disclosure (#015).
func (pg *Page) renderExternalConnectorsCard(
	s *shell.Shell,
	p design.Palette,
	ex *settingsExtraState,
	statusByID map[protocol.ConnectorID]protocol.ConnectorStatus,
	notice string,
) {
	otherConnectors := []struct {
		id   protocol.ConnectorID
		name string
	}{
		{protocol.ConnectorIDFeishu, locales.SettingsFeishuBot()},
		{protocol.ConnectorIDQq, "QQ"},
	}
	zh := isZhLocale(s)
	settingsCard(p, func() {
		myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
			settingsSectionTitle(p, locales.SettingsExternalChatConnectors(), locales.SettingsLoginVerifyCodeBind())
			for i, cn := range otherConnectors {
				cur := cn
				cid := string(cur.id)
				fields := ex.bots[cur.id]
				busy := pg.isConnectorBusy(cid)
				st := statusByID[cur.id]
				if st.Id == "" {
					st = protocol.ConnectorStatus{Id: cur.id, State: protocol.ConnectorStateOff}
				}
				tagLabel, tagTone := connectorStateTag(st.State)
				effPending := pg.effectiveConnectorPending(s, cid, st.Pending)

				if i > 0 {
					design.Divider(p)
				}
				myui.Column().Label("connector-card-"+cid).Style(style.Width(style.Percent(100)), style.Gap(8), style.PaddingY(4)).Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							design.Text(cur.name, design.RoleBody, p)
							design.Tag(tagLabel, tagTone, p)
						})
						if effPending > 0 {
							pg.renderConnectorPendingBadge(s, p, cid, st.Pending, busy)
						}
					})
					if st.Error != "" {
						design.Text(st.Error, design.RoleMuted, p, style.TextColor(p.Berry))
					}
					pg.renderConnectorPendingReason(s, p, st)

					switch st.State {
					case protocol.ConnectorStateWaiting, protocol.ConnectorStateScanned, protocol.ConnectorStateVerify, protocol.ConnectorStatePairing:
						myui.Row().Label("connector-stage-verify-"+cid).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							codeIn := design.BareInput(fields.code, p)
							codeIn.Label("connector-code-" + cid)
							codeIn.Placeholder(locales.SettingsCode())
							codeIn.Style(style.Width(140), style.Height(28), style.FontSize(12))
							design.ActionButton(locales.SettingsVerify(), design.ButtonPrimary, p).
								Label("connector-verify-" + cid).Disabled(busy).
								OnClick(func() { _ = pg.ConnectorVerify(s, cid, fields.code.Get()) })
							design.ActionButton(locales.SettingsLogout(), design.ButtonGhost, p).
								Label("connector-logout-" + cid).Disabled(busy).
								OnClick(func() { _ = pg.ConnectorLogout(s, cid) })
						})
					case protocol.ConnectorStateConnected:
						bound := "general"
						if st.Channel != nil && *st.Channel != "" {
							bound = *st.Channel
						}
						hint := fmt.Sprintf("Credentials saved · Bound channel #%s", bound)
						if zh {
							hint = fmt.Sprintf("凭证已安全收起 · 当前绑定频道 #%s", bound)
						}
						design.Text(hint, design.RoleMuted, p)
						myui.Row().Label("connector-stage-connected-"+cid).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							chIn := design.BareInput(fields.channel, p)
							chIn.Label("connector-channel-input-" + cid)
							chIn.Placeholder("general")
							chIn.Style(style.Width(140), style.Height(28), style.FontSize(12))
							design.ActionButton(locales.SettingsBindChannel(), design.ButtonSecondary, p).
								Label("connector-channel-" + cid).Disabled(busy).
								OnClick(func() { _ = pg.ConnectorSetChannel(s, cid, fields.channel.Get()) })
							design.ActionButton(locales.SettingsLogout(), design.ButtonGhost, p).
								Label("connector-logout-" + cid).Disabled(busy).
								OnClick(func() { _ = pg.ConnectorLogout(s, cid) })
						})
					default:
						myui.Row().Label("connector-stage-login-"+cid).Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							appIn := design.BareInput(fields.appID, p)
							appIn.Label("connector-appid-" + cid)
							appIn.Placeholder("App ID")
							appIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
							secIn := design.BareInput(fields.secret, p).Password(true)
							secIn.Label("connector-secret-" + cid)
							secIn.Placeholder("Secret")
							secIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
							design.ActionButton(locales.SettingsLogin(), design.ButtonSecondary, p).
								Label("connector-login-" + cid).Disabled(func() bool {
								return busy || strings.TrimSpace(fields.appID.Get()) == "" || strings.TrimSpace(fields.secret.Get()) == ""
							}).
								OnClick(func() { _ = pg.ConnectorLogin(s, cid, fields.appID.Get(), fields.secret.Get()) })
						})
					}
				})
			}
			if notice != "" {
				design.Text(notice, design.RoleCaption, p, style.TextColor(p.Accent))
			}
		})
	})
}

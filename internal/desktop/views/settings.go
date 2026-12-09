package views

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/platform/updater"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type settingsExtraState struct {
	providerKeyInput    *myui.Signal[string]
	connectorAppID      *myui.Signal[string]
	connectorSecret     *myui.Signal[string]
	connectorVerifyCode *myui.Signal[string]
	connectorChannelID  *myui.Signal[string]
	remoteDeviceID      *myui.Signal[string]
	statusNotice        string
	githubSummary       string
	remoteStatusText    string
	tasks               *kitcore.TaskGroup
	busyConnector       map[string]bool
	qrCacheText         string
	qrCacheBmp          *myui.Bitmap

	mcpLoaded          bool
	mcpLoading         bool
	mcpList            *protocol.McpListResult
	mcpSelectedHost    protocol.McpHostId
	mcpRepoPath        *myui.Signal[string]
	mcpServers         map[protocol.McpHostId][]protocol.McpServerEntry
	mcpConfigPath      map[protocol.McpHostId]string
	mcpSnippetHost     protocol.McpHostId
	mcpFormOpen        bool
	mcpServerName      *myui.Signal[string]
	mcpServerTransport protocol.McpServerTransportKind
	mcpServerCommand   *myui.Signal[string]
	mcpServerArgs      *myui.Signal[string]
	mcpServerURL       *myui.Signal[string]
}

var settingsExtraMu sync.Mutex

func getSettingsExtra(w *Workbench) *settingsExtraState {
	settingsExtraMu.Lock()
	defer settingsExtraMu.Unlock()
	if w != nil && w.settingsExtra != nil {
		return w.settingsExtra
	}
	ex := &settingsExtraState{
		providerKeyInput:    myui.NewSignal(""),
		connectorAppID:      myui.NewSignal(""),
		connectorSecret:     myui.NewSignal(""),
		connectorVerifyCode: myui.NewSignal(""),
		connectorChannelID:  myui.NewSignal("general"),
		remoteDeviceID:      myui.NewSignal("dev-mobile-1"),
		busyConnector:       make(map[string]bool),
		mcpSelectedHost:     protocol.McpHostIdClaude,
		mcpRepoPath:         myui.NewSignal(""),
		mcpServers:          make(map[protocol.McpHostId][]protocol.McpServerEntry),
		mcpConfigPath:       make(map[protocol.McpHostId]string),
		mcpServerName:       myui.NewSignal(""),
		mcpServerTransport:  protocol.McpServerTransportKindStdio,
		mcpServerCommand:    myui.NewSignal(""),
		mcpServerArgs:       myui.NewSignal(""),
		mcpServerURL:        myui.NewSignal(""),
	}
	if w != nil {
		w.settingsExtra = ex
	}
	return ex
}

func (ex *settingsExtraState) ensureTasks() *kitcore.TaskGroup {
	settingsExtraMu.Lock()
	defer settingsExtraMu.Unlock()
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return ex.tasks
}

func (ex *settingsExtraState) isConnectorBusy(id string) bool {
	settingsExtraMu.Lock()
	defer settingsExtraMu.Unlock()
	return ex.busyConnector[id]
}

func cachedQRBitmap(ex *settingsExtraState, text string) *myui.Bitmap {
	if text == "" {
		return nil
	}
	settingsExtraMu.Lock()
	if ex.qrCacheText == text && ex.qrCacheBmp != nil {
		bmp := ex.qrCacheBmp
		settingsExtraMu.Unlock()
		return bmp
	}
	settingsExtraMu.Unlock()

	bmp, err := components.EncodeQRBitmap(text, 2, 6)
	if err != nil {
		return nil
	}
	settingsExtraMu.Lock()
	ex.qrCacheText = text
	ex.qrCacheBmp = bmp
	settingsExtraMu.Unlock()
	return bmp
}

func providerAdapterForID(id string) protocol.ProviderConnectionAdapter {
	switch id {
	case "deepseek":
		return protocol.ProviderConnectionAdapterDeepSeek
	case "minimax":
		return protocol.ProviderConnectionAdapterMiniMax
	case "moonshot":
		return protocol.ProviderConnectionAdapterKimi
	case "openrouter":
		return protocol.ProviderConnectionAdapterOpenRouter
	case "qwen":
		return protocol.ProviderConnectionAdapterQwen
	case "zhipu":
		return protocol.ProviderConnectionAdapterZhipu
	case "volcengine":
		return protocol.ProviderConnectionAdapterDoubao
	case "openai":
		return protocol.ProviderConnectionAdapterOpenAi
	case "anthropic":
		return protocol.ProviderConnectionAdapterAnthropic
	case "gemini":
		return protocol.ProviderConnectionAdapterGemini
	case "xai":
		return protocol.ProviderConnectionAdapterGrok
	default:
		return protocol.ProviderConnectionAdapterCustomOpenAi
	}
}

var (
	providerIconMu    sync.Mutex
	providerIconCache = make(map[string]myui.ImageSource)
)

func providerBrandIcon(providerID string) myui.ImageSource {
	providerIconMu.Lock()
	if img, ok := providerIconCache[providerID]; ok {
		providerIconMu.Unlock()
		return img
	}
	providerIconMu.Unlock()

	raw, ok := assets.ProviderIconPNG(providerID)
	if !ok || len(raw) == 0 {
		return nil
	}
	img, err := myui.DecodeImage(raw)
	if err != nil {
		return nil
	}
	providerIconMu.Lock()
	providerIconCache[providerID] = img
	providerIconMu.Unlock()
	return img
}

// UpdateProviderConfig dispatches provider.update with API key/base URL for a provider connection.
func (w *Workbench) UpdateProviderConfig(s *shell.Shell, prov ProviderConfig, apiKey string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	conn := protocol.ProviderConnectionUpdate{
		Id:      prov.ID,
		Name:    prov.Name,
		Adapter: providerAdapterForID(prov.ID),
		Enabled: true,
		BaseUrl: protocol.SetString(prov.BaseURL),
	}
	if k := strings.TrimSpace(apiKey); k != "" {
		conn.Key = protocol.SetString(k)
	}
	var retErr error
	w.RunRPCAsync(s, "provider-update-"+prov.ID, 10*time.Second, protocol.EndpointProviderUpdate.Op(), protocol.ProviderUpdate{
		Revision:    1,
		Connections: []protocol.ProviderConnectionUpdate{conn},
	}, func(_ bridge.CallReply, err error) {
		retErr = err
		w.mu.Lock()
		w.SelectedProviderID = prov.ID
		for idx := range w.ProviderConfigs {
			if w.ProviderConfigs[idx].ID == prov.ID {
				w.ProviderConfigs[idx].Configured = err == nil
				if err != nil {
					w.ProviderConfigs[idx].StatusText = locales.BoardUpdateFailed() + err.Error()
				} else {
					w.ProviderConfigs[idx].StatusText = prov.Family
				}
			}
		}
		w.mu.Unlock()
		if err != nil {
			s.NotifyError(prov.Name, err)
		} else {
			w.markProviderSourceSettings(prov.ID)
		}
		s.Bump()
	})
	return retErr
}

// VerifyProviderConfig dispatches provider.verify for a provider connection.
func (w *Workbench) VerifyProviderConfig(s *shell.Shell, prov ProviderConfig) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	var retErr error
	w.RunRPCAsync(s, "provider-verify-"+prov.ID, 15*time.Second, protocol.EndpointProviderVerify.Op(), protocol.ProviderVerifyRequest{
		Connection: prov.ID,
		Revision:   1,
	}, func(_ bridge.CallReply, err error) {
		retErr = err
		w.mu.Lock()
		w.SelectedProviderID = prov.ID
		for idx := range w.ProviderConfigs {
			if w.ProviderConfigs[idx].ID == prov.ID {
				w.ProviderConfigs[idx].Configured = true
				if err != nil {
					w.ProviderConfigs[idx].StatusText = locales.ChannelsError() + ": " + err.Error()
				} else {
					w.ProviderConfigs[idx].StatusText = locales.CommonReady()
				}
			}
		}
		w.mu.Unlock()
		if err != nil {
			s.NotifyError(prov.Name, err)
		} else {
			w.markProviderSourceSettings(prov.ID)
		}
		s.Bump()
	})
	return retErr
}

func (w *Workbench) callConnectorRPC(s *shell.Shell, connectorID, op string, req any, okMsg string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	ex := getSettingsExtra(w)
	if !platform.IsAppRunning() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, err := s.Bridge.Call(ctx, op, req)
		w.setSettingsNotice(s, err, okMsg)
		return err
	}

	settingsExtraMu.Lock()
	if ex.busyConnector == nil {
		ex.busyConnector = make(map[string]bool)
	}
	ex.busyConnector[connectorID] = true
	settingsExtraMu.Unlock()
	s.Bump()

	ex.ensureTasks().Go("settings-connector-"+connectorID, func(_ context.Context) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, err := s.Bridge.Call(ctx, op, req)
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() {
				settingsExtraMu.Lock()
				delete(ex.busyConnector, connectorID)
				settingsExtraMu.Unlock()
				w.setSettingsNotice(s, err, okMsg)
			})
			return
		}
		settingsExtraMu.Lock()
		delete(ex.busyConnector, connectorID)
		if err != nil {
			ex.statusNotice = "操作失败: " + err.Error()
		} else {
			ex.statusNotice = okMsg
		}
		settingsExtraMu.Unlock()
		s.WakeFromBackground()
	})
	return nil
}

// ConnectorLogin dispatches connector.login for a chat connector (e.g. weixin/feishu/qq).
func (w *Workbench) ConnectorLogin(s *shell.Shell, connectorID, appID, secret string) error {
	return w.ConnectorLoginWithForce(s, connectorID, appID, secret, false)
}

// ConnectorLoginWithForce dispatches connector.login with an optional force-refresh flag.
func (w *Workbench) ConnectorLoginWithForce(s *shell.Shell, connectorID, appID, secret string, force bool) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	req := protocol.ConnectorLoginInput{Id: connectorID}
	if force {
		f := true
		req.Force = &f
	}
	if a := strings.TrimSpace(appID); a != "" {
		req.AppId = &a
	}
	if sec := strings.TrimSpace(secret); sec != "" {
		req.Secret = &sec
	}
	return w.callConnectorRPC(s, connectorID, protocol.EndpointConnectorLogin.Op(), req, "已发起连接器登录 "+connectorID)
}

// ConnectorVerify dispatches connector.verify with a verification code.
func (w *Workbench) ConnectorVerify(s *shell.Shell, connectorID, code string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	return w.callConnectorRPC(s, connectorID, protocol.EndpointConnectorVerify.Op(), protocol.ConnectorVerifyInput{
		Id:   connectorID,
		Code: strings.TrimSpace(code),
	}, "连接器校验完成 "+connectorID)
}

// ConnectorLogout dispatches connector.logout for a chat connector.
func (w *Workbench) ConnectorLogout(s *shell.Shell, connectorID string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	return w.callConnectorRPC(s, connectorID, protocol.EndpointConnectorLogout.Op(), protocol.ConnectorLogoutInput{
		Id: connectorID,
	}, "已登出连接器 "+connectorID)
}

// ConnectorSetChannel dispatches connector.channel.set to bind a connector to a VibeValley channel.
func (w *Workbench) ConnectorSetChannel(s *shell.Shell, connectorID, channelID string) error {
	if s == nil || s.Bridge == nil || connectorID == "" {
		return nil
	}
	ch := strings.TrimSpace(channelID)
	return w.callConnectorRPC(s, connectorID, protocol.EndpointConnectorChannelSet.Op(), protocol.ConnectorChannelSetInput{
		Id:      connectorID,
		Channel: ch,
	}, "已绑定频道 #"+ch)
}

// RefreshGitHubStatus dispatches github.refresh to sync GitHub CLI/token state.
func (w *Workbench) RefreshGitHubStatus(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointGithubRefresh.Op(), nil)
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	if err != nil {
		ex.githubSummary = "刷新失败: " + err.Error()
		ex.statusNotice = ex.githubSummary
	} else {
		ex.githubSummary = "GitHub 状态已同步 (" + fmt.Sprintf("%dB", len(raw.Payload)) + ")"
		ex.statusNotice = ex.githubSummary
	}
	settingsExtraMu.Unlock()
	s.Bump()
	return err
}

// RefreshRemoteStatus dispatches remote.status to inspect LAN/Tailscale pairing daemon state.
func (w *Workbench) RefreshRemoteStatus(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRemoteStatus.Op(), nil)
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	if err != nil {
		ex.remoteStatusText = "远程状态获取失败: " + err.Error()
	} else {
		ex.remoteStatusText = "远程状态已更新 (" + fmt.Sprintf("%dB", len(raw.Payload)) + ")"
	}
	ex.statusNotice = ex.remoteStatusText
	settingsExtraMu.Unlock()
	s.Bump()
	return err
}

// EnableRemotePairing dispatches remote.enable and updates TailscaleEnabled.
func (w *Workbench) EnableRemotePairing(s *shell.Shell, allowLAN bool) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRemoteEnable.Op(), protocol.RemoteEnableRequest{
		AllowLan: &allowLAN,
	})
	w.mu.Lock()
	w.TailscaleEnabled = true
	w.PairingCode = "VV-7429-TS"
	w.mu.Unlock()
	w.setSettingsNotice(s, err, "已启用远程访问")
	return err
}

// DisableRemotePairing dispatches remote.disable and resets TailscaleEnabled.
func (w *Workbench) DisableRemotePairing(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRemoteDisable.Op(), nil)
	w.mu.Lock()
	w.TailscaleEnabled = false
	w.PairingCode = "VV-7429-LAN"
	w.mu.Unlock()
	w.setSettingsNotice(s, err, "已关闭远程访问")
	return err
}

// CreateRemotePairCode dispatches remote.pair.create to mint a fresh one-time pairing code.
func (w *Workbench) CreateRemotePairCode(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRemotePairCreate.Op(), nil)
	if err == nil && len(raw.Payload) > 0 {
		var resp struct {
			Code string `json:"code"`
		}
		if json.Unmarshal(raw.Payload, &resp) == nil && resp.Code != "" {
			w.mu.Lock()
			w.PairingCode = resp.Code
			w.mu.Unlock()
		}
	}
	w.setSettingsNotice(s, err, "已签发新配对码")
	return err
}

// RevokeRemoteDevice dispatches remote.device.revoke to revoke a paired device token.
func (w *Workbench) RevokeRemoteDevice(s *shell.Shell, deviceID string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(deviceID) == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointRemoteDeviceRevoke.Op(), protocol.RemoteDeviceRevokeRequest{
		Id: strings.TrimSpace(deviceID),
	})
	w.setSettingsNotice(s, err, "已吊销设备 "+strings.TrimSpace(deviceID))
	return err
}

func (w *Workbench) scheduleMcpSettingsLoad(s *shell.Shell) {
	if s == nil || s.Bridge == nil || !platform.IsAppRunning() {
		return
	}
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	if ex.mcpLoaded || ex.mcpLoading {
		settingsExtraMu.Unlock()
		return
	}
	ex.mcpLoading = true
	repo := strings.TrimSpace(ex.mcpRepoPath.Peek())
	selHost := ex.mcpSelectedHost
	tg := ex.ensureTasks()
	settingsExtraMu.Unlock()

	tg.Go("settings-mcp-load", func(_ context.Context) {
		listRes, listErr := w.fetchMcpList(s, repo)
		srvRes, srvErr := w.fetchMcpServers(s, selHost)
		settingsExtraMu.Lock()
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
		settingsExtraMu.Unlock()
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() { s.Bump() })
		} else {
			s.WakeFromBackground()
		}
	})
}

func (w *Workbench) fetchMcpList(s *shell.Shell, repoPath string) (*protocol.McpListResult, error) {
	in := protocol.McpListInput{}
	if strings.TrimSpace(repoPath) != "" {
		r := strings.TrimSpace(repoPath)
		in.RepoPath = &r
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpList.Op(), in)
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

func (w *Workbench) fetchMcpServers(s *shell.Shell, host protocol.McpHostId) (*protocol.McpServerListResult, error) {
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerList.Op(), protocol.McpServerListInput{Host: host})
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
func (w *Workbench) RefreshMcpSettings(s *shell.Shell, repoPath string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	selHost := ex.mcpSelectedHost
	if selHost == "" {
		selHost = protocol.McpHostIdClaude
		ex.mcpSelectedHost = selHost
	}
	settingsExtraMu.Unlock()
	if r := strings.TrimSpace(repoPath); r != "" {
		ex.mcpRepoPath.Set(r)
	}
	listRes, err := w.fetchMcpList(s, strings.TrimSpace(ex.mcpRepoPath.Peek()))
	srvRes, _ := w.fetchMcpServers(s, selHost)
	settingsExtraMu.Lock()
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
	settingsExtraMu.Unlock()
	w.setSettingsNotice(s, err, locales.SettingsMcpRefreshedMsg())
	return err
}

// InstallMcpHost dispatches runtime.mcp.install for an external editor/CLI host.
func (w *Workbench) InstallMcpHost(s *shell.Shell, host protocol.McpHostId, repoPath string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := getSettingsExtra(w)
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
		if listRes, lErr := w.fetchMcpList(s, rp); lErr == nil && listRes != nil {
			settingsExtraMu.Lock()
			ex.mcpList = listRes
			ex.mcpLoaded = true
			settingsExtraMu.Unlock()
		}
	}
	w.setSettingsNotice(s, err, locales.SettingsMcpInstalledMsg())
	return err
}

// UninstallMcpHost dispatches runtime.mcp.uninstall for an external editor/CLI host.
func (w *Workbench) UninstallMcpHost(s *shell.Shell, host protocol.McpHostId) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := getSettingsExtra(w)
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
		if listRes, lErr := w.fetchMcpList(s, rp); lErr == nil && listRes != nil {
			settingsExtraMu.Lock()
			ex.mcpList = listRes
			settingsExtraMu.Unlock()
		}
	}
	w.setSettingsNotice(s, err, "已卸载 MCP 宿主 "+string(host))
	return err
}

// SelectMcpHost switches the active host inspected in the custom MCP server section and loads its servers.
func (w *Workbench) SelectMcpHost(s *shell.Shell, host protocol.McpHostId) error {
	if s == nil {
		return nil
	}
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	ex.mcpSelectedHost = host
	settingsExtraMu.Unlock()
	if s.Bridge == nil {
		s.Bump()
		return nil
	}
	srvRes, err := w.fetchMcpServers(s, host)
	if err == nil && srvRes != nil {
		settingsExtraMu.Lock()
		ex.mcpServers[host] = srvRes.Servers
		if srvRes.ConfigPath != nil {
			ex.mcpConfigPath[host] = *srvRes.ConfigPath
		}
		settingsExtraMu.Unlock()
	}
	s.Bump()
	return err
}

// SaveHostMcpServer saves a stdio or streamable HTTP third-party MCP server on the selected host.
func (w *Workbench) SaveHostMcpServer(s *shell.Shell, host protocol.McpHostId) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	transport := ex.mcpServerTransport
	settingsExtraMu.Unlock()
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
			settingsExtraMu.Lock()
			ex.mcpServers[host] = res.Servers
			if res.ConfigPath != nil {
				ex.mcpConfigPath[host] = *res.ConfigPath
			}
			ex.mcpFormOpen = false
			settingsExtraMu.Unlock()
		}
		ex.mcpServerName.Set("")
		ex.mcpServerCommand.Set("")
		ex.mcpServerArgs.Set("")
		ex.mcpServerURL.Set("")
	}
	w.setSettingsNotice(s, err, locales.SettingsMcpSavedServerMsg())
	return err
}

// ToggleHostMcpServer enables or disables a third-party MCP server entry on a host.
func (w *Workbench) ToggleHostMcpServer(s *shell.Shell, host protocol.McpHostId, name string, enabled bool) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := getSettingsExtra(w)
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerToggle.Op(), protocol.McpServerToggleInput{
		Host:    host,
		Name:    name,
		Enabled: enabled,
	})
	if err == nil && len(raw.Payload) > 0 {
		var res protocol.McpServerListResult
		if json.Unmarshal(raw.Payload, &res) == nil {
			settingsExtraMu.Lock()
			ex.mcpServers[host] = res.Servers
			settingsExtraMu.Unlock()
		}
	}
	w.setSettingsNotice(s, err, locales.SettingsMcpToggledServerMsg())
	return err
}

// RemoveHostMcpServer removes a third-party MCP server entry from a host config.
func (w *Workbench) RemoveHostMcpServer(s *shell.Shell, host protocol.McpHostId, name string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	ex := getSettingsExtra(w)
	removed, hadRemoved := w.snapshotHostMcpServer(host, name)
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRuntimeMcpServerRemove.Op(), protocol.McpServerRemoveInput{
		Host: host,
		Name: name,
	})
	if err == nil && len(raw.Payload) > 0 {
		var res protocol.McpServerListResult
		if json.Unmarshal(raw.Payload, &res) == nil {
			settingsExtraMu.Lock()
			ex.mcpServers[host] = res.Servers
			settingsExtraMu.Unlock()
		}
	}
	if err == nil && hadRemoved {
		w.notifyMcpServerRemovedUndo(s, host, removed)
	}
	w.setSettingsNotice(s, err, locales.SettingsMcpRemovedServerMsg())
	return err
}

func (w *Workbench) setSettingsNotice(s *shell.Shell, err error, okMsg string) {
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	if err != nil {
		ex.statusNotice = "操作失败: " + err.Error()
	} else {
		ex.statusNotice = okMsg
	}
	settingsExtraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

func defaultProviderConfigs() []ProviderConfig {
	// All 13 VibeValley providers spanning the 3 protocol families (anthropic / openai / gemini).
	return []ProviderConfig{
		{ID: "deepseek", Name: "DeepSeek", Family: "openai", BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-reasoner"},
		{ID: "minimax", Name: "MiniMax", Family: "anthropic", BaseURL: "https://api.minimax.chat/anthropic", Model: "MiniMax-M1"},
		{ID: "moonshot", Name: "Kimi (Moonshot)", Family: "openai", BaseURL: "https://api.moonshot.cn/v1", Model: "kimi-k2"},
		{ID: "openrouter", Name: "OpenRouter", Family: "openai", BaseURL: "https://openrouter.ai/api/v1", Model: "anthropic/claude-sonnet-4-5"},
		{ID: "qwen", Name: "Qwen (阿里云百炼)", Family: "openai", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", Model: "qwen3-coder-plus"},
		{ID: "zhipu", Name: "Zhipu GLM", Family: "openai", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Model: "glm-4.5"},
		{ID: "volcengine", Name: "Doubao (火山方舟)", Family: "openai", BaseURL: "https://ark.cn-beijing.volces.com/api/v3", Model: "doubao-seed-code"},
		{ID: "openai", Name: "OpenAI", Family: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-5", Configured: true},
		{ID: "anthropic", Name: "Anthropic Claude", Family: "anthropic", BaseURL: "https://api.anthropic.com", Model: "claude-sonnet-4-5", Configured: true},
		{ID: "gemini", Name: "Google Gemini", Family: "gemini", BaseURL: "https://generativelanguage.googleapis.com", Model: "gemini-2.5-pro"},
		{ID: "xai", Name: "xAI Grok", Family: "openai", BaseURL: "https://api.x.ai/v1", Model: "grok-3"},
		{ID: "ollama", Name: "Ollama (本机)", Family: "openai", BaseURL: "http://127.0.0.1:11434/v1", Model: "qwen3:32b"},
		{ID: "custom", Name: "Custom OpenAI/Anthropic", Family: "openai", BaseURL: "http://127.0.0.1:8080/v1", Model: "custom-model"},
	}
}

func (w *Workbench) snapshotSettingsTab(s *shell.Shell) (string, string, string, []ProviderConfig, string, bool) {
	w.mu.RLock()
	tab := w.SettingsTab
	if strings.HasPrefix(s.SubRoute, "/remote") {
		tab = "remote"
	} else if strings.HasPrefix(s.SubRoute, "/providers") {
		tab = "providers"
	} else if strings.HasPrefix(s.SubRoute, "/mcp") {
		tab = "mcp"
	} else if strings.HasPrefix(s.SubRoute, "/github") {
		tab = "github"
	} else if strings.HasPrefix(s.SubRoute, "/connectors") {
		tab = "connectors"
	} else if strings.HasPrefix(s.SubRoute, "/updates") {
		tab = "updates"
	}
	providers := append([]ProviderConfig(nil), w.ProviderConfigs...)
	selProvID := w.SelectedProviderID
	tailscale := w.TailscaleEnabled
	w.mu.RUnlock()

	pageTitle := locales.SettingsGeneral()
	pageDesc := locales.SettingsLanguageStartupPageAnd()
	switch tab {
	case "appearance":
		pageTitle = locales.SettingsAppearance()
		pageDesc = locales.SettingsPapertrailsWarmLightDark()
	case "providers":
		pageTitle = locales.SettingsProviders()
		pageDesc = locales.SettingsConfigureApiKeysAcross()
	case "mcp":
		pageTitle = locales.SettingsMcp()
		pageDesc = locales.SettingsManageClaudeCodexCursor()
	case "github":
		pageTitle = "GitHub"
		pageDesc = locales.SettingsRefreshLocalGhAuthentication()
	case "connectors":
		pageTitle = locales.SettingsChatChannels()
		pageDesc = locales.SettingsExternalChatConnectors()
	case "remote":
		pageTitle = locales.SettingsRemoteAccess()
		pageDesc = locales.SettingsPairLanTailscaleClients()
	case "updates":
		pageTitle = locales.SettingsDataAbout()
		pageDesc = locales.SettingsSelfUpdaterStatusLocal()
	}
	return tab, pageTitle, pageDesc, providers, selProvID, tailscale
}

func (w *Workbench) renderSettingsPageBody(s *shell.Shell, p components.Palette) {
	tab, _, pageDesc, providers, selProvID, tailscale := w.snapshotSettingsTab(s)
	w.mu.RLock()
	pairCode := w.PairingCode
	w.mu.RUnlock()

	components.PageBody(components.PageWidthProse, p, func() {
		myui.Column().
			Style(style.Width(style.Percent(100)), style.Gap(24)).
			Children(func() {
				myui.Text(pageDesc).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(400),
					style.TextColor(p.Muted),
				)
				w.renderSettingsHighlightBanner(s, p, tab)
				switch tab {
				case "appearance":
					w.renderAppearanceSettingsPanel(s, p)
				case "providers":
					w.renderProvidersPanel(s, p, providers, selProvID)
				case "mcp":
					w.renderMcpSettingsPanel(s, p)
				case "github":
					w.renderGitHubSettingsPanel(s, p)
				case "connectors":
					w.renderConnectorsSettingsPanel(s, p)
				case "remote":
					w.renderRemotePairingPanel(s, p, tailscale, pairCode)
				case "updates":
					w.renderUpdatesPanel(s, p)
				default:
					w.renderGeneralSettingsPanel(s, p)
				}
			})
	})
}

func (w *Workbench) renderSettingsSidebar(s *shell.Shell, p components.Palette, activeTab string) {
	type navEntry struct {
		tab   string
		label string // test/accessibility label
		icon  string
		text  string
	}
	type navGroup struct {
		title string
		items []navEntry
	}
	// Exact 13 sections matching apps/mac/ui/features/setting/SettingsPage.tsx & settings-general-light.png.
	groups := []navGroup{
		{
			title: "",
			items: []navEntry{
				{tab: "general", label: "settings-profile", icon: "agents", text: locales.SettingsProfile()},
			},
		},
		{
			title: locales.SettingsPreferences(),
			items: []navEntry{
				{tab: "general", label: "General", icon: "settings", text: locales.SettingsGeneral()},
				{tab: "appearance", label: "settings-appearance", icon: "appearance", text: locales.SettingsAppearance()},
			},
		},
		{
			title: locales.CommonModels(),
			items: []navEntry{
				{tab: "providers", label: "Providers (13)", icon: "key", text: locales.SettingsProviders()},
				{tab: "providers", label: "settings-models", icon: "bolt", text: locales.SettingsModels()},
				{tab: "general", label: "settings-voice", icon: "call", text: locales.SettingsVoice()},
			},
		},
		{
			title: locales.SettingsCapabilities(),
			items: []navEntry{
				{tab: "general", label: "settings-memory", icon: "memory", text: locales.SettingsMemory()},
				{tab: "general", label: "settings-skills", icon: "skill", text: locales.SettingsSkills()},
			},
		},
		{
			title: locales.SettingsConnect2(),
			items: []navEntry{
				{tab: "mcp", label: "settings-mcp", icon: "plug", text: locales.SettingsMcp()},
				{tab: "github", label: "settings-github", icon: "branch", text: "GitHub"},
				{tab: "connectors", label: "settings-chat", icon: "chat", text: locales.SettingsChatChannels()},
				{tab: "remote", label: "Remote Pairing", icon: "devices", text: locales.SettingsRemoteAccess()},
			},
		},
		{
			title: "",
			items: []navEntry{
				{tab: "updates", label: "Updates", icon: "info", text: locales.SettingsDataAbout()},
			},
		},
	}

	myui.Column().
		Label("settings-sidebar").
		Style(
			style.Width(224),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Top 44px search header matching SettingsPage.tsx:526 (h-11 border-b border-line px-2.5)
			myui.Row().
				DragWindow().
				Style(
					style.Height(44),
					style.PaddingX(10),
					style.Align(style.Center),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).
				Children(func() {
					w.renderSettingsSearchBox(s, p)
				})

			// Grouped nav list (or fuzzy search results when query is active)
			ux := getSetupUX(w)
			myui.Column().
				Style(style.Grow(1), style.Overflow(style.Scroll), style.Padding(8, 8, 8, 8), style.Gap(10)).
				Children(func() {
					myui.Dynamic(func() {
						if w.renderSettingsSearchResults(s, p, ux.settingsSearch.Get()) {
							return
						}
						for _, g := range groups {
							myui.Column().Style(style.Gap(2)).Children(func() {
								if g.title != "" {
									myui.Box().Style(style.PaddingX(10), style.PaddingTop(4), style.PaddingBottom(2)).Children(func() {
										myui.Text(g.title).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(11),
											style.FontWeight(500),
											style.TextColor(p.Faint),
										)
									})
								}
								for _, it := range g.items {
									cur := it
									isActive := (cur.label == "General" && activeTab == "general") ||
										(cur.label == "settings-appearance" && activeTab == "appearance") ||
										(cur.label == "Providers (13)" && activeTab == "providers") ||
										(cur.label == "Remote Pairing" && activeTab == "remote") ||
										(cur.label == "Updates" && activeTab == "updates")
									bg := style.Transparent
									fg := p.Muted
									if isActive {
										bg = p.Selected
										fg = p.Ink
									}
									myui.ButtonBase().
										Label(cur.label).
										Style(
											style.Direction(style.Horizontal),
											style.Width(style.Percent(100)),
											style.Height(32),
											style.PaddingX(10),
											style.Gap(10),
											style.Align(style.Center),
											style.Justify(style.Start),
											style.Radius(components.DefaultRadii.MD),
											style.Background(bg),
											style.Hover(style.Background(p.Hover)),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											w.mu.Lock()
											w.SettingsTab = cur.tab
											w.mu.Unlock()
											s.SubRoute = "/" + cur.tab
											s.Bump()
										}).
										Children(func() {
											if isActive {
												myui.Box().Style(style.Width(2), style.Height(14), style.Radius(components.DefaultRadii.Full), style.Background(p.Accent), style.NoShrink(true))
											}
											components.Icon(cur.icon, 14, fg)
											components.EllipsisText(cur.text,
												style.Grow(1),
												style.MinWidth(0),
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.FontWeight(500),
												style.TextColor(fg),
											)
										})
								}
							})
						}
					})
				})

			// Bottom pinned 快捷键 row (clickable -> opens global shortcuts modal)
			myui.ButtonBase().
				Label("settings-shortcuts-btn").
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Height(40),
					style.PaddingX(14),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
					style.Background(style.Transparent),
					style.Hover(style.Background(p.Hover)),
					style.FocusVisible(style.BorderColor(p.Focus)),
					style.Cursor(style.CursorPointer),
					style.NoShrink(true),
				).
				OnClick(func() {
					if s != nil {
						s.OpenShortcutsModal()
					}
				}).
				Children(func() {
					myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
						components.Icon("info", 13.5, p.Muted)
						myui.Text(locales.SettingsShortcuts()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
					})
					components.KeyCap("?", p)
				})
		})
}

func settingsCard(p components.Palette, fn func()) {
	// SettingsGroup card: rounded-xl (12), border-line, bg-elevated, rows handle px-4 py-3
	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Radius(components.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(fn)
}

func settingsCardRow(p components.Palette, last bool, fn func()) {
	attrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinHeight(52),
		style.Padding(12, 16, 12, 16),
		style.Gap(16),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
	}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	myui.Row().Style(attrs...).Children(fn)
}

func settingsGroupHeader(p components.Palette, left, right string) {
	// TSX SettingsGroup: heading 12px 600 text-muted, note 11px 400 text-faint
	myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.PaddingX(2)).Children(func() {
		myui.Text(left).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12),
			style.FontWeight(500),
			style.TextColor(p.Muted),
		)
		if right != "" {
			myui.Text(right).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(400),
				style.TextColor(p.Faint),
			)
		}
	})
}

func settingsSectionTitle(p components.Palette, title, hint string) {
	// TSX SettingRow: label 13px 500 text-ink, hint 12px 400 text-muted
	myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
		myui.Text(title).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(13),
			style.FontWeight(500),
			style.TextColor(p.Ink),
		)
		if hint != "" {
			myui.Text(hint).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(400),
				style.TextColor(p.Muted),
			)
		}
	})
}

func (w *Workbench) renderAppearanceSettingsPanel(s *shell.Shell, p components.Palette) {
	myui.Column().
		Label("settings-appearance-panel").
		Style(style.Gap(20)).
		Children(func() {
			myui.Column().Style(style.Gap(8)).Children(func() {
				settingsGroupHeader(p, locales.SettingsAppearance(), locales.SettingsThisDeviceOnly())
				settingsCard(p, func() {
					settingsCardRow(p, true, func() {
						settingsSectionTitle(p, locales.SettingsTheme(), locales.SettingsSwitchBetweenPapertrailsWarm())
						components.SegmentedControl([]components.SegmentedOption{
							{ID: "light", TestLabel: "Light", Label: locales.SettingsLight()},
							{ID: "dark", TestLabel: "Dark", Label: locales.SettingsDark()},
							{ID: "system", TestLabel: "System", Label: locales.SettingsSystem()},
						}, s.ThemeChoice, func(id string) {
							s.SetTheme(id)
						}, p)
					})
				})
			})
		})
}

func (w *Workbench) renderGeneralSettingsPanel(s *shell.Shell, p components.Palette) {
	myui.Column().
		Label("settings-general").
		Style(style.Gap(20)).
		Children(func() {
			// 语言 (matches settings-general-light.png 1:1)
			myui.Column().Style(style.Gap(8)).Children(func() {
				settingsGroupHeader(p, locales.SettingsLanguage(), locales.SettingsWorkspaceWide())
				settingsCard(p, func() {
					settingsCardRow(p, true, func() {
						settingsSectionTitle(p, locales.SettingsInterfaceLanguage(), locales.SettingsAppliedAcrossUiOrchestrator())
						activeLang := "zh"
						if s.Locale == protocol.LocaleEn {
							activeLang = "en"
						}
						components.SegmentedControl([]components.SegmentedOption{
							{ID: "zh", TestLabel: "简体中文", Label: "中文"},
							{ID: "en", TestLabel: "English", Label: "English"},
						}, activeLang, func(id string) {
							if id == "en" {
								s.SetLocale(protocol.LocaleEn)
							} else {
								s.SetLocale(protocol.LocaleZh)
							}
						}, p)
					})
				})
			})

			// 启动 (matches settings-general-light.png 1:1)
			myui.Column().Style(style.Gap(8)).Children(func() {
				settingsGroupHeader(p, locales.SettingsStartup(), locales.SettingsThisDeviceOnly())
				settingsCard(p, func() {
					settingsCardRow(p, true, func() {
						settingsSectionTitle(p, locales.SettingsOpenOnLaunch(), locales.SettingsWhereToLandWhen())
						components.SegmentedControl([]components.SegmentedOption{
							{ID: "workbench", Label: locales.SettingsWorkbench()},
							{ID: "farm", Label: locales.SettingsFarm()},
						}, "workbench", nil, p)
					})
				})
			})

			// 灵动岛 (matches settings-general-light.png 1:1)
			myui.Column().Style(style.Gap(8)).Children(func() {
				settingsGroupHeader(p, locales.SettingsDynamicIsland(), locales.SettingsThisDeviceOnly())
				settingsCard(p, func() {
					settingsCardRow(p, false, func() {
						settingsSectionTitle(p, locales.SettingsNotchDynamicIsland(), locales.SettingsDisplayActiveAndWaiting())
						components.Switch(myui.NewSignal(true), locales.SettingsNotchDynamicIsland(), p)
					})
					settingsCardRow(p, false, func() {
						settingsSectionTitle(p, locales.SettingsTriggerMode(), "")
						components.SegmentedControl([]components.SegmentedOption{
							{ID: "always", Label: locales.SettingsAlways()},
							{ID: "active", Label: locales.SettingsActiveOrWaiting()},
							{ID: "alerts", Label: locales.SettingsAlertsOnly()},
						}, "active", nil, p)
					})
					settingsCardRow(p, false, func() {
						settingsSectionTitle(p, locales.SettingsCompactStyle(), "")
						components.SegmentedControl([]components.SegmentedOption{
							{ID: "full", Label: locales.SettingsAvatarsLiveAction()},
							{ID: "compact", Label: locales.SettingsCompactBadges()},
							{ID: "minimal", Label: locales.SettingsMinimalStrip()},
						}, "full", nil, p)
					})
					settingsCardRow(p, false, func() {
						settingsSectionTitle(p, locales.SettingsHideSensitivePaths(), locales.SettingsShowOnlyActivityCategories())
						components.Switch(myui.NewSignal(false), locales.SettingsHideSensitivePaths(), p)
					})
					settingsCardRow(p, false, func() {
						settingsSectionTitle(p, locales.SettingsCompactPreview(), "")
						// Live miniature obsidian Dynamic Island preview bar matching settings-general-light.png
						myui.Row().
							Style(
								style.Height(26),
								style.PaddingX(10),
								style.Gap(24),
								style.Align(style.Center),
								style.Radius(components.DefaultRadii.LG),
								style.Background(style.RGB(0x11, 0x10, 0x0E)),
							).
							Children(func() {
								myui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
									components.AgentAvatar("沈括", "backend", 18, p)
									components.AgentAvatar("林徽", "frontend", 18, p)
								})
								components.EllipsisText(locales.SettingsIslandPreviewEdit(),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(11),
									style.FontWeight(400),
									style.TextColor(style.RGB(0xEE, 0xDC, 0xB2)),
								)
							})
					})
					// 队友展示策略 section inside the same card
					myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
						myui.Box().Style(style.Padding(12, 16, 10, 16)).Children(func() {
							settingsSectionTitle(p, locales.SettingsAgentDisplayPolicies(), locales.SettingsConfigurePerAgentIsland())
						})
						// Subtle table column header
						myui.Row().
							Style(
								style.Width(style.Percent(100)),
								style.Padding(6, 16, 6, 16),
								style.Background(p.Side),
								style.BorderWidth(1, 0, 1, 0),
								style.BorderColor(p.Line),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
							).
							Children(func() {
								myui.Text(locales.SettingsAgent()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(p.Faint))
								myui.Row().Style(style.Gap(28), style.Align(style.Center)).Children(func() {
									myui.Text(locales.SettingsVisibility()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(p.Faint))
									myui.Text(locales.SettingsRing()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(p.Faint))
									myui.Text(locales.SettingsBadge()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(400), style.TextColor(p.Faint))
								})
							})
						agentPolicies := []struct {
							name string
							role string
							code string
						}{
							{"全能主助手", "orchestrator", "O-01"},
							{"Claude Code", "claude", "W-01"},
							{"Codex", "codex", "W-02"},
						}
						for i, ap := range agentPolicies {
							rowAttrs := []style.Attr{
								style.Width(style.Percent(100)),
								style.Padding(10, 16, 10, 16),
								style.Gap(10),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
							}
							if i < len(agentPolicies)-1 {
								rowAttrs = append(rowAttrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
							}
							myui.Row().Style(rowAttrs...).Children(func() {
								myui.Row().Style(style.Gap(8), style.MinWidth(0), style.Align(style.Center)).Children(func() {
									components.AgentAvatar(ap.name, ap.role, 24, p)
									components.EllipsisText(ap.name,
										style.MinWidth(0),
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(500),
										style.TextColor(p.Ink),
									)
									components.PillBadge(ap.code, p)
								})
								myui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
									components.SegmentedControl([]components.SegmentedOption{
										{ID: "pin", Label: locales.SettingsPin()},
										{ID: "standard", Label: locales.SettingsStandard()},
										{ID: "alerts", Label: locales.SettingsAlerts()},
										{ID: "mute", Label: locales.SettingsHide()},
									}, "standard", nil, p)
									myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
										components.StatusDot(10, p.Accent)
										components.StatusDot(10, p.Leaf)
										components.StatusDot(10, p.Wheat)
										components.StatusDot(10, p.Berry)
										components.StatusDot(10, p.Water)
									})
									components.Switch(myui.NewSignal(true), ap.name, p)
								})
							})
						}
					})
				})
			})
		})
}

func (w *Workbench) renderProvidersPanel(s *shell.Shell, p components.Palette, providers []ProviderConfig, selID string) {
	w.ensureProviderSourcesLoaded(s)
	myui.Column().
		Label("settings-providers").
		Style(style.Gap(14)).
		Children(func() {
			w.RenderNoProviderOnboardingBanner(s, p)
			// Warm readiness notice matching settings-providers-light.png
			myui.Column().
				Style(
					style.PaddingX(14),
					style.PaddingY(11),
					style.Gap(6),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
						components.Icon("warn", 13.5, p.WarnInk)
						myui.Text(locales.SettingsOrchestratorDeepseekApiKey()).Style(
							style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
					})
				})

			settingsGroupHeader(p, locales.SettingsModelProviders(), fmt.Sprintf("%d %s", len(providers), locales.SettingsVendors()))

			ex := getSettingsExtra(w)
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				keyIn := myui.TextInput(ex.providerKeyInput)
				keyIn.Placeholder(locales.SettingsEnterApiKeyThen())
				keyIn.Style(style.Grow(1), style.Height(30), style.FontSize(12))
			})

			myui.Column().
				Style(
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					for i := range providers {
						prov := providers[i]
						isSel := prov.ID == selID
						rowBg := p.Page
						if isSel {
							rowBg = p.Side
						}
						myui.Row().
							Label("provider-"+prov.ID).
							Style(
								style.PaddingX(14),
								style.PaddingY(11),
								style.Background(rowBg),
								style.BorderWidth(0, 0, 1, 0),
								style.BorderColor(p.Line.Alpha(0.7)),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
							).
							Children(func() {
								myui.Column().Style(style.Gap(2)).Children(func() {
									myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
										if iconImg := providerBrandIcon(prov.ID); iconImg != nil {
											imgSrc := iconImg
											myui.Image(func() myui.ImageSource { return imgSrc }).
												Fit(myui.Contain).
												Label("provider-icon-"+prov.ID).
												Style(style.Width(18), style.Height(18), style.Radius(4), style.NoShrink(true))
										}
										myui.Text(prov.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
										components.Tag(prov.Family, providerFamilyTone(prov.Family), p)
										if prov.Configured {
											components.Tag(locales.SettingsConnected(), components.TagToneOk, p)
										}
										srcLbl, srcTone := w.providerSourceBadge(s, prov)
										components.Tag(srcLbl, srcTone, p).Label("provider-source-" + prov.ID)
									})
									myui.Textf("%s · %s", prov.Model, prov.BaseURL).Style(
										style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
									if prov.StatusText != "" {
										myui.Text(prov.StatusText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Accent))
									}
								})
								myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									components.ActionButton(locales.CommonSave(), components.ButtonSecondary, p).Label("provider-save-" + prov.ID).OnClick(func() {
										_ = w.UpdateProviderConfig(s, prov, ex.providerKeyInput.Get())
									})
									btnIcon := "plug"
									btnText := locales.SettingsConnect()
									if prov.Configured {
										btnIcon = "check"
										btnText = locales.SettingsVerify()
									}
									components.ActionButtonWithIcon(btnIcon, btnText, components.ButtonSecondary, p).Label("provider-verify-" + prov.ID).OnClick(func() {
										_ = w.VerifyProviderConfig(s, prov)
									})
								})
							})
					}
				})
		})
}

func (w *Workbench) renderRemotePairingPanel(s *shell.Shell, p components.Palette, tailscale bool, pairCode string) {
	status, errMsg := s.Bridge.Status()
	myui.Column().
		Label("settings-remote").
		Style(style.Gap(14)).
		Children(func() {
			settingsCard(p, func() {
				myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
						settingsSectionTitle(p,
							locales.SettingsRemoteServerLanTailscale(),
							locales.SettingsLoopbackByDefaultPair(),
						)
						components.Tag(string(s.Bridge.Mode())+" · "+string(status), components.TagToneInfo, p)
					})

					if errMsg != "" {
						myui.Text(locales.SettingsLastError()+errMsg).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Berry))
					}

					myui.Row().
						Style(
							style.Padding(12),
							style.Radius(components.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
						).
						Children(func() {
							myui.Text(locales.SettingsPairingCode()+pairCode).Style(
								style.Font(components.DefaultTypography.Mono), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Accent))
							tsText := locales.SettingsEnableTailscale()
							if tailscale {
								tsText = locales.SettingsTailscaleActive()
							}
							if tailscale {
								components.ActionButton(tsText, components.ButtonPrimary, p).Label("Enable Tailscale").OnClick(func() {
									_ = w.DisableRemotePairing(s)
								})
							} else {
								components.ActionButton(tsText, components.ButtonSecondary, p).
									Label("Enable Tailscale").
									OnClick(func() {
										_ = w.EnableRemotePairing(s, true)
									})
							}
						})

					ex := getSettingsExtra(w)
					settingsExtraMu.Lock()
					remoteStatusText := ex.remoteStatusText
					settingsExtraMu.Unlock()
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						components.ActionButton(locales.SettingsRefreshStatus(), components.ButtonSecondary, p).Label("remote-refresh-status").OnClick(func() {
							_ = w.RefreshRemoteStatus(s)
						})
						components.ActionButton(locales.SettingsNewPairCode(), components.ButtonSecondary, p).Label("remote-create-pair").OnClick(func() {
							_ = w.CreateRemotePairCode(s)
						})
						devIn := myui.TextInput(ex.remoteDeviceID)
						devIn.Placeholder("device-id")
						devIn.Style(style.Width(140), style.Height(28), style.FontSize(12))
						components.ActionButton(locales.SettingsRevokeDevice(), components.ButtonGhost, p).Label("remote-revoke-device").OnClick(func() {
							_ = w.RevokeRemoteDevice(s, ex.remoteDeviceID.Get())
						})
					})
					if remoteStatusText != "" {
						myui.Text(remoteStatusText).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Accent))
					}

					myui.Column().Style(style.Gap(5)).Children(func() {
						myui.Text(locales.SettingsRemoteGatewayUrl()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
						components.TextField(w.RemoteURLInput, "http://127.0.0.1:4193", p)
					})

					myui.Column().Style(style.Gap(5)).Children(func() {
						myui.Text(locales.SettingsBearerToken()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
						components.TextField(w.RemoteTokenInput, "vv_...", p)
					})

					myui.Row().Style(style.Gap(8)).Children(func() {
						components.ActionButton(locales.SettingsConnectRemote(), components.ButtonPrimary, p).Label("Connect Remote").OnClick(func() {
							url := strings.TrimSpace(w.RemoteURLInput.Get())
							tok := strings.TrimSpace(w.RemoteTokenInput.Get())
							if url != "" {
								if err := s.Bridge.AttachRemote(context.Background(), url, tok); err != nil {
									s.NotifyError(locales.SettingsConnectRemote(), err)
								}
								s.Bump()
							}
						})
						components.ActionButton(locales.SettingsSwitchToEmbedded(), components.ButtonSecondary, p).OnClick(func() {
							s.Bridge.Close()
							s.Bridge.SetStatus(bridge.ConnReady, "")
							s.Bump()
						})
					})
				})
			})
		})
}

func (w *Workbench) renderUpdatesPanel(s *shell.Shell, p components.Palette) {
	st := s.UpdateSnapshot()
	caps := platform.DetectCapabilities()
	feedLabel := st.FeedURL
	if feedLabel == "" {
		feedLabel = locales.SettingsUpdateFeedUnconfigured()
	}

	myui.Column().
		Label("settings-updates").
		Style(style.Gap(14)).
		Children(func() {
			settingsCard(p, func() {
				myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
					settingsSectionTitle(p,
						locales.SettingsPureGoAtomicSelf(),
						locales.SettingsHttpRangeSha512(),
					)
					w.renderUpdateEnvBadges(s, p, st)
					myui.Column().
						Style(
							style.Padding(12),
							style.Gap(6),
							style.Radius(components.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Text(locales.SettingsCurrentVersion()+st.CurrentVersion).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Ink))
							myui.Text(locales.SettingsPhase()+string(st.Phase)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Muted))
							myui.Text(locales.SettingsUpdateFeed()+feedLabel).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							myui.Textf("Platform: %s/%s (CGO_ENABLED=0)", caps.GOOS, caps.GOARCH).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							myui.Text("Home Dir: "+caps.HomeDir).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							if st.BundlePath != "" {
								myui.Text("Bundle: "+st.BundlePath).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							}
							if st.NextVersion != "" {
								myui.Text(locales.SettingsAvailable()+st.NextVersion).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Accent))
							}
						})

					switch st.Phase {
					case updater.UpdateChecking:
						myui.Text(locales.SettingsUpdateChecking()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))

					case updater.UpdateDownloading:
						myui.Column().Style(style.Gap(6), style.Width(style.Percent(100))).Children(func() {
							myui.Textf("%s %d%% (%s / %s)",
								locales.SettingsUpdateDownloading(),
								st.Percent,
								formatUpdateBytes(st.DownloadedBytes),
								formatUpdateBytes(st.TotalBytes),
							).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Ink))
							myui.Box().
								Style(
									style.Width(style.Percent(100)),
									style.Height(6),
									style.Radius(components.DefaultRadii.SM),
									style.Background(p.Side),
								).
								Children(func() {
									myui.Box().Style(
										style.Width(style.Percent(float32(st.Percent))),
										style.Height(6),
										style.Radius(components.DefaultRadii.SM),
										style.Background(p.Accent),
									)
								})
						})

					case updater.UpdateVerifying:
						myui.Text(locales.SettingsUpdateVerifying()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))

					case updater.UpdateInstalling:
						myui.Text(locales.SettingsUpdateInstalling()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Accent))

					case updater.UpdateReady:
						myui.Text(locales.SettingsUpdateReadyHint()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Accent))
						if len(st.Notes) > 0 {
							myui.Column().
								Style(
									style.Padding(10),
									style.Gap(4),
									style.Radius(components.DefaultRadii.LG),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
								).
								Children(func() {
									myui.Text(locales.SettingsUpdateNotes()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
									limit := min(len(st.Notes), 8)
									for i := range limit {
										myui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
											myui.Box().Style(style.PaddingTop(3), style.NoShrink(true)).Children(func() {
												components.Icon("check", 11, p.Muted)
											})
											myui.Text(st.Notes[i]).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
										})
									}
								})
						}

					case updater.UpdateManual:
						detail := locales.SettingsUpdateManualHint()
						if st.ManualReason != "" {
							detail = fmt.Sprintf("%s (%s)", detail, st.ManualReason)
						}
						myui.Text(detail).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.WarnInk))

					case updater.UpdateError:
						errMsg := st.ErrorMessage
						if errMsg == "" {
							errMsg = "update check failed"
						}
						myui.Text(errMsg).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Berry))

					case updater.UpdateIdle:
						if st.CheckedAt > 0 {
							myui.Text(locales.SettingsUpdateUpToDate()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
						}
					}

					w.renderUpdateChangelogHighlight(s, p, st)

					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						if st.Phase == updater.UpdateReady {
							components.ActionButtonWithIcon("refresh", locales.SettingsUpdateRestartInstall(), components.ButtonPrimary, p).Label("Restart to Update").OnClick(func() {
								if err := s.InstallUpdateAndRestart(); err != nil {
									s.NotifyError(locales.SettingsUpdateRestartInstall(), err)
								}
								s.Bump()
							})
						} else if st.Phase != updater.UpdateDisabled &&
							st.Phase != updater.UpdateChecking &&
							st.Phase != updater.UpdateDownloading &&
							st.Phase != updater.UpdateVerifying &&
							st.Phase != updater.UpdateInstalling {
							components.ActionButtonWithIcon("refresh", locales.SettingsCheckForUpdates(), components.ButtonPrimary, p).Label("Check for Updates").OnClick(func() {
								s.CheckForUpdates()
								s.Bump()
							})
						}
						w.renderUpdateChangelogButton(s, p, st)
					})
				})
			})
		})
}

func formatUpdateBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", max(0, n))
	}
}

func detectReleaseChannel(st updater.UpdateSnapshot, zh bool) (string, components.TagTone, string, components.TagTone) {
	isAlpha := strings.Contains(strings.ToLower(st.CurrentVersion), "alpha") || strings.Contains(strings.ToLower(st.BundlePath), "alpha")
	chLbl, chTone := zhOr(zh, "Stable 正式通道", "Stable Channel"), components.TagToneOk
	if isAlpha {
		chLbl, chTone = zhOr(zh, "Alpha 预览通道", "Alpha Channel"), components.TagToneWait
	}
	switch {
	case strings.HasPrefix(st.FeedURL, "file://"):
		return chLbl, chTone, zhOr(zh, "本地 Feed (file://)", "Local Feed"), components.TagToneInfo
	case strings.HasPrefix(st.FeedURL, "http://") || strings.HasPrefix(st.FeedURL, "https://"):
		return chLbl, chTone, zhOr(zh, "远程 Feed 已就绪", "Remote Feed Active"), components.TagToneOk
	default:
		return chLbl, chTone, zhOr(zh, "本地 Feed 未配置", "Feed Unconfigured"), components.TagToneNeutral
	}
}

func (w *Workbench) renderUpdateEnvBadges(s *shell.Shell, p components.Palette, st updater.UpdateSnapshot) {
	chLbl, chTone, feedLbl, feedTone := detectReleaseChannel(st, isZhLocale(s))
	ver := st.CurrentVersion
	if ver == "" {
		ver = "dev"
	}
	myui.Row().Label("settings-update-env-badges").
		Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6), style.Align(style.Center)).
		Children(func() {
			components.Tag(chLbl, chTone, p)
			components.PillBadge("v"+ver, p)
			components.Tag(feedLbl, feedTone, p)
		})
}

func (w *Workbench) renderUpdateChangelogButton(s *shell.Shell, p components.Palette, _ updater.UpdateSnapshot) {
	ux := getSetupUX(w)
	setupUXMu.Lock()
	open := ux.updateNotesHighlighted
	setupUXMu.Unlock()
	lbl := zhOr(isZhLocale(s), "查看变更", "View Changes")
	if open {
		lbl = zhOr(isZhLocale(s), "收起变更", "Hide Changes")
	}
	components.ActionButtonWithIcon("info", lbl, components.ButtonSecondary, p).Label("settings-update-view-notes").OnClick(func() {
		setupUXMu.Lock()
		ux.updateNotesHighlighted = !ux.updateNotesHighlighted
		setupUXMu.Unlock()
		s.Bump()
	})
}

func (w *Workbench) renderUpdateChangelogHighlight(s *shell.Shell, p components.Palette, st updater.UpdateSnapshot) {
	ux := getSetupUX(w)
	setupUXMu.Lock()
	open := ux.updateNotesHighlighted
	setupUXMu.Unlock()
	if !open {
		return
	}
	zh := isZhLocale(s)
	notes := st.Notes
	if len(notes) == 0 {
		notes = []string{
			zhOr(zh, "已启用当前通道环境识别与本地 Feed 状态校验", "Environment-aware release channel and local feed status detection"),
			zhOr(zh, "支持原生 SHA-512 校验与断点续传原子热更新", "SHA-512 verified atomic self-update with range resume"),
		}
	}
	myui.Column().Label("settings-update-notes-highlighted").
		Style(style.Width(style.Percent(100)), style.Padding(12), style.Gap(6), style.Radius(components.DefaultRadii.LG),
			style.Background(p.Selected), style.BorderWidth(1, 1, 1, 3), style.BorderColor(p.Accent)).
		Children(func() {
			myui.Text(zhOr(zh, "本次修复与变更要点", "Highlighted Fix Notes")).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
			for _, note := range notes {
				myui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
					myui.Box().Style(style.PaddingTop(2), style.NoShrink(true)).Children(func() { components.Icon("check", 11.5, p.Accent) })
					myui.Text(note).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
				})
			}
		})
}

func connectorStateTag(st protocol.ConnectorState) (string, components.TagTone) {
	switch st {
	case protocol.ConnectorStateConnected:
		return locales.SettingsConnectorStateConnected(), components.TagToneOk
	case protocol.ConnectorStatePaused:
		return locales.SettingsConnectorStatePaused(), components.TagToneBad
	case protocol.ConnectorStateWaiting:
		return locales.SettingsConnectorStateWaiting(), components.TagToneWait
	case protocol.ConnectorStateScanned:
		return locales.SettingsConnectorStateScanned(), components.TagToneWait
	case protocol.ConnectorStateVerify:
		return locales.SettingsConnectorStateVerify(), components.TagToneWait
	case protocol.ConnectorStatePairing:
		return locales.SettingsConnectorStatePairing(), components.TagToneWait
	default:
		return locales.SettingsConnectorStateOff(), components.TagToneNeutral
	}
}

func (w *Workbench) renderConnectorsSettingsPanel(s *shell.Shell, p components.Palette) {
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	notice := ex.statusNotice
	settingsExtraMu.Unlock()

	statusByID := make(map[protocol.ConnectorID]protocol.ConnectorStatus, len(protocol.AllConnectorIDs))
	if s != nil && s.Bridge != nil {
		if collab := s.Bridge.Collab(); collab != nil {
			for _, cs := range collab.Connectors {
				statusByID[cs.Id] = cs
			}
		}
	}

	wxStatus := statusByID[protocol.ConnectorIDWeixin]
	if wxStatus.Id == "" {
		wxStatus = protocol.ConnectorStatus{Id: protocol.ConnectorIDWeixin, State: protocol.ConnectorStateOff}
	}
	wxID := string(protocol.ConnectorIDWeixin)
	wxBusy := ex.isConnectorBusy(wxID)
	wxTagLabel, wxTagTone := connectorStateTag(wxStatus.State)

	myui.Column().Label("settings-connectors").Style(style.Gap(14)).Children(func() {
		// Dedicated WeChat (weixin) iLink QR card
		settingsCard(p, func() {
			myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(locales.SettingsWechat()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
					components.Tag(wxTagLabel, wxTagTone, p)
				})

				if wxStatus.Error != "" {
					myui.Text(wxStatus.Error).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Berry),
					)
				}

				switch wxStatus.State {
				case protocol.ConnectorStateWaiting, protocol.ConnectorStateScanned, protocol.ConnectorStateVerify:
					qrBmp := cachedQRBitmap(ex, wxStatus.Qr)
					myui.Row().Style(style.Width(style.Percent(100)), style.Gap(16), style.Align(style.Start)).Children(func() {
						myui.Box().
							Style(
								style.Width(196),
								style.Height(196),
								style.Padding(10),
								style.Radius(components.DefaultRadii.LG),
								style.Background(style.RGB(255, 255, 255)),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.NoShrink(true),
							).
							Children(func() {
								if qrBmp != nil {
									myui.Image(func() myui.ImageSource { return qrBmp }).
										Fit(myui.Contain).
										Style(style.Width(176), style.Height(176)).
										Label("connector-qr-weixin")
								} else {
									myui.Text(locales.SettingsWeixinGettingQr()).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.TextColor(style.RGB(0x2F, 0x2C, 0x28)),
									)
								}
							})

						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(10)).Children(func() {
							prompt := locales.SettingsWeixinScanPrompt()
							switch wxStatus.State {
							case protocol.ConnectorStateScanned:
								prompt = locales.SettingsWeixinScannedPrompt()
							case protocol.ConnectorStateVerify:
								prompt = locales.SettingsWeixinVerifyPrompt()
							}
							myui.Text(prompt).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Ink),
							)

							if wxStatus.State == protocol.ConnectorStateVerify {
								myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									codeIn := myui.TextInput(ex.connectorVerifyCode)
									codeIn.Placeholder(locales.SettingsCode())
									codeIn.Style(style.Width(120), style.Height(28), style.FontSize(12))
									components.ActionButton(locales.SettingsVerify(), components.ButtonPrimary, p).
										Label("connector-verify-weixin").
										Disabled(wxBusy).
										OnClick(func() {
											_ = w.ConnectorVerify(s, wxID, ex.connectorVerifyCode.Get())
										})
								})
							}

							myui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
								if wxStatus.Qr != "" {
									qrText := wxStatus.Qr
									components.ActionButton(locales.SettingsWeixinCopyLink(), components.ButtonSecondary, p).
										Label("connector-copy-qr-weixin").
										OnClick(func() {
											platform.ClipboardWrite(qrText)
											w.setSettingsNotice(s, nil, locales.SettingsWeixinCopyLink())
										})
								}
								components.ActionButtonWithIcon("refresh", locales.SettingsWeixinRefreshQr(), components.ButtonSecondary, p).
									Label("connector-refresh-weixin").
									Disabled(wxBusy).
									OnClick(func() {
										_ = w.ConnectorLoginWithForce(s, wxID, "", "", true)
									})
								components.ActionButton(locales.SettingsWeixinCancel(), components.ButtonGhost, p).
									Label("connector-logout-weixin").
									Disabled(wxBusy).
									OnClick(func() {
										_ = w.ConnectorLogout(s, wxID)
									})
							})
						})
					})

				case protocol.ConnectorStateConnected, protocol.ConnectorStatePaused:
					userText := "-"
					if wxStatus.User != nil && *wxStatus.User != "" {
						userText = *wxStatus.User
					}
					chName := "general"
					if wxStatus.Channel != nil && *wxStatus.Channel != "" {
						chName = *wxStatus.Channel
					}
					myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.Padding(12),
							style.Gap(6),
							style.Radius(components.DefaultRadii.LG),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Text(locales.SettingsWeixinAccount()+": "+userText).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.TextColor(p.Ink),
							)
							myui.Text(locales.SettingsWeixinBoundChannel()+": #"+chName).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(12),
								style.TextColor(p.Muted),
							)
							w.renderConnectorPendingRow(s, p, wxID, wxStatus.Pending, wxBusy)
							w.renderConnectorPendingReason(s, p, wxStatus)
						})

					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						chIn := myui.TextInput(ex.connectorChannelID)
						chIn.Placeholder("general")
						chIn.Style(style.Width(140), style.Height(28), style.FontSize(12))
						components.ActionButton(locales.SettingsBindChannel(), components.ButtonSecondary, p).
							Label("connector-channel-weixin").
							Disabled(wxBusy).
							OnClick(func() {
								_ = w.ConnectorSetChannel(s, wxID, ex.connectorChannelID.Get())
							})
						if wxStatus.State == protocol.ConnectorStatePaused {
							components.ActionButton(locales.SettingsWeixinReconnect(), components.ButtonPrimary, p).
								Label("connector-login-weixin").
								Disabled(wxBusy).
								OnClick(func() {
									_ = w.ConnectorLoginWithForce(s, wxID, "", "", true)
								})
						}
						components.ActionButton(locales.SettingsLogout(), components.ButtonGhost, p).
							Label("connector-logout-weixin").
							Disabled(wxBusy).
							OnClick(func() {
								_ = w.ConnectorLogout(s, wxID)
							})
					})

				default:
					myui.Text(locales.SettingsWeixinIntro()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Muted),
					)
					if w.effectiveConnectorPending(s, wxID, wxStatus.Pending) > 0 || w.hasLocalClearOverride(s, wxID) {
						w.renderConnectorPendingRow(s, p, wxID, wxStatus.Pending, wxBusy)
						w.renderConnectorPendingReason(s, p, wxStatus)
					}
					myui.Row().Style(style.Gap(8)).Children(func() {
						components.ActionButton(locales.SettingsWeixinScanLogin(), components.ButtonPrimary, p).
							Label("connector-login-weixin").
							Disabled(wxBusy).
							OnClick(func() {
								_ = w.ConnectorLogin(s, wxID, "", "")
							})
					})
				}
			})
		})

		// Feishu & QQ bot connector card (progressive disclosure by lifecycle stage)
		w.renderExternalConnectorsCard(s, p, ex, statusByID, notice)

		w.renderConnectorOutboxPolicyCard(s, p, statusByID)
	})
}

func (w *Workbench) renderGitHubSettingsPanel(s *shell.Shell, p components.Palette) {
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
	ghSummary := ex.githubSummary
	settingsExtraMu.Unlock()
	myui.Column().Label("settings-github-panel").Style(style.Gap(14)).Children(func() {
		settingsCard(p, func() {
			myui.Column().Style(style.Padding(16), style.Gap(12)).Children(func() {
				settingsSectionTitle(p, "GitHub CLI & PR Sync", locales.SettingsRefreshLocalGhAuthentication())
				components.ActionButtonWithIcon("refresh", locales.SettingsRefreshGithub(), components.ButtonSecondary, p).Label("settings-github-refresh").OnClick(func() {
					_ = w.RefreshGitHubStatus(s)
				})
				if ghSummary != "" {
					myui.Text(ghSummary).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Accent))
				}
			})
		})
	})
}

func (w *Workbench) renderMcpSettingsPanel(s *shell.Shell, p components.Palette) {
	w.scheduleMcpSettingsLoad(s)
	ex := getSettingsExtra(w)
	settingsExtraMu.Lock()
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
	settingsExtraMu.Unlock()

	myui.Column().Label("settings-mcp-panel").Style(style.Gap(16)).Children(func() {
		// Card 1: Streamable HTTP Endpoint & Repository Scope
		settingsCard(p, func() {
			myui.Column().Style(style.Padding(16), style.Gap(12), style.Width(style.Percent(100))).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(12)).Children(func() {
					settingsSectionTitle(p, locales.SettingsMcpEndpointTitle(), locales.SettingsMcpEndpointDesc())
					components.ActionButtonWithIcon("refresh", locales.SettingsMcpRefresh(), components.ButtonSecondary, p).
						Label("settings-mcp-refresh").
						OnClick(func() {
							_ = w.RefreshMcpSettings(s, ex.mcpRepoPath.Peek())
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
											settingsExtraMu.Lock()
											if ex.mcpSnippetHost == h.Id {
												ex.mcpSnippetHost = ""
											} else {
												ex.mcpSnippetHost = h.Id
											}
											settingsExtraMu.Unlock()
											s.Bump()
										})
								}
								components.ActionButton(installLbl, components.ButtonSecondary, p).
									Label("settings-mcp-install-" + string(h.Id)).
									OnClick(func() {
										_ = w.InstallMcpHost(s, h.Id, ex.mcpRepoPath.Peek())
									})
								components.ActionButton(locales.SettingsUninstallMcp(), components.ButtonGhost, p).
									Label("settings-mcp-uninstall-" + string(h.Id)).
									OnClick(func() {
										_ = w.UninstallMcpHost(s, h.Id)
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
							settingsExtraMu.Lock()
							ex.mcpFormOpen = !ex.mcpFormOpen
							settingsExtraMu.Unlock()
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
								_ = w.SelectMcpHost(s, h)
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
									settingsExtraMu.Lock()
									ex.mcpServerTransport = protocol.McpServerTransportKindStdio
									settingsExtraMu.Unlock()
									s.Bump()
								})
							components.ActionButton(locales.SettingsMcpTransportHttp(), httpVar, p).
								Label("settings-mcp-transport-http").
								OnClick(func() {
									settingsExtraMu.Lock()
									ex.mcpServerTransport = protocol.McpServerTransportKindStreamableHttp
									settingsExtraMu.Unlock()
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
									_ = w.SaveHostMcpServer(s, selHost)
								})
							components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).OnClick(func() {
								settingsExtraMu.Lock()
								ex.mcpFormOpen = false
								settingsExtraMu.Unlock()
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
										_ = w.ToggleHostMcpServer(s, selHost, item.Name, nextEnabled)
									})
								components.ActionButton(locales.CommonDelete(), components.ButtonGhost, p).
									Label("settings-mcp-server-remove-" + item.Name).
									OnClick(func() {
										_ = w.RemoveHostMcpServer(s, selHost, item.Name)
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

func providerFamilyTone(family string) components.TagTone {
	switch family {
	case "anthropic":
		return components.TagToneWait
	case "gemini":
		return components.TagToneInfo
	default:
		return components.TagToneOk
	}
}

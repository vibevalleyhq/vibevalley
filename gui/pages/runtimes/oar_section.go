package runtimes

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/oar"
	"vibevalley.dev/vibevalley/pkg/oar/core"
)

type runtimeOarInventory struct {
	loaded   bool
	loading  bool
	skills   chat.RuntimeInventoryCatalog
	commands chat.RuntimeInventoryCatalog
	mcp      chat.RuntimeInventoryCatalog
	tools    chat.RuntimeInventoryCatalog
}

func oarTabSignalForRuntime(st *Page, rtID string) *myui.Signal[string] {
	if st.oarTabSigs == nil {
		st.oarTabSigs = make(map[string]*myui.Signal[string])
	}
	if sig, ok := st.oarTabSigs[rtID]; ok && sig != nil {
		return sig
	}
	sig := myui.NewSignal("skills")
	st.oarTabSigs[rtID] = sig
	return sig
}

func ensureOarInventoryLoaded(s *state.App, st *Page, rt protocol.RuntimeInfo, force bool) runtimeOarInventory {
	if st.oarInventory == nil {
		st.oarInventory = make(map[string]runtimeOarInventory)
	}
	cur, exists := st.oarInventory[rt.Id]
	if (exists && (cur.loaded || cur.loading)) && !force {
		return cur
	}
	cur.loading = true
	if !cur.loaded {
		loadingCat := chat.RuntimeInventoryCatalog{Status: "loading"}
		cur.skills = loadingCat
		cur.commands = loadingCat
		cur.mcp = loadingCat
		cur.tools = loadingCat
	}
	st.oarInventory[rt.Id] = cur

	rtID := rt.Id
	binPath := strings.TrimSpace(rt.Settings.BinPath)
	if binPath == "" && rt.Installation.Status == protocol.InstallationStatusAvailable && rt.Installation.Available != nil {
		binPath = strings.TrimSpace(rt.Installation.Available.Command)
	}

	discover := func(ctx context.Context) runtimeOarInventory {
		opts := oar.InventoryOptions{Binary: binPath, ProbeLive: false}
		skRes := oar.DiscoverSkills(ctx, rtID, opts)
		cmdRes := oar.DiscoverCommands(ctx, rtID, opts)
		mcpRes := oar.DiscoverMcpServers(ctx, rtID, opts)

		next := runtimeOarInventory{
			loaded:   true,
			loading:  false,
			skills:   convertSkillInventory(skRes),
			commands: convertCommandInventory(cmdRes),
			mcp:      convertMcpInventory(mcpRes),
			tools: chat.RuntimeInventoryCatalog{
				Status: "ok",
				View:   string(oar.ViewMcpOnly),
				Items:  nil,
			},
		}
		if force {
			probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			tRes := oar.DiscoverTools(probeCtx, rtID, opts)
			cancel()
			next.tools = convertToolInventory(tRes)
		} else if _, ok := mcpHostForRuntime(rtID); !ok && rtID != "pi" && rtID != "opencode" && rtID != "kimi" {
			next.tools = chat.RuntimeInventoryCatalog{
				Status: "unsupported",
				Reason: "Click Refresh to probe live tool inventory when supported by this runtime.",
			}
		}
		return next
	}

	if s != nil && s.IsAppRunning() && s.HasLiveWindow() {
		st.ensureTasks().Go("runtimes-oar-inv-"+rtID, func(ctx context.Context) {
			next := discover(ctx)
			s.UpdateOnMain(func() {
				st.oarInventory[rtID] = next
				s.Bump()
			})
		})
		return cur
	}

	next := discover(context.Background())
	st.oarInventory[rtID] = next
	return next
}

func convertSkillInventory(res oar.InventoryResult[oar.SkillEntry]) chat.RuntimeInventoryCatalog {
	items := make([]chat.RuntimeInventoryItem, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, chat.RuntimeInventoryItem{
			Name:        it.Name,
			Description: it.Description,
			Scope:       it.Scope,
			Path:        it.Path,
		})
	}
	return chat.RuntimeInventoryCatalog{
		Status:  string(res.Kind),
		View:    string(res.View),
		Partial: res.Partial,
		Reason:  res.Reason,
		Items:   items,
	}
}

func convertCommandInventory(res oar.InventoryResult[oar.CommandEntry]) chat.RuntimeInventoryCatalog {
	items := make([]chat.RuntimeInventoryItem, 0, len(res.Items))
	for _, it := range res.Items {
		items = append(items, chat.RuntimeInventoryItem{
			Name:        it.Name,
			Description: it.Description,
			Scope:       it.Scope,
			Badge:       it.ArgumentHint,
			Path:        it.Path,
		})
	}
	return chat.RuntimeInventoryCatalog{
		Status:  string(res.Kind),
		View:    string(res.View),
		Partial: res.Partial,
		Reason:  res.Reason,
		Items:   items,
	}
}

func convertMcpInventory(res oar.InventoryResult[oar.McpInventoryEntry]) chat.RuntimeInventoryCatalog {
	items := make([]chat.RuntimeInventoryItem, 0, len(res.Items))
	for _, it := range res.Items {
		en := it.Enabled
		items = append(items, chat.RuntimeInventoryItem{
			Name:    it.Name,
			Scope:   it.Scope,
			Badge:   it.Transport,
			Enabled: &en,
		})
	}
	return chat.RuntimeInventoryCatalog{
		Status:  string(res.Kind),
		View:    string(res.View),
		Partial: res.Partial,
		Reason:  res.Reason,
		Items:   items,
	}
}

func convertToolInventory(res oar.InventoryResult[oar.ToolEntry]) chat.RuntimeInventoryCatalog {
	items := make([]chat.RuntimeInventoryItem, 0, len(res.Items))
	for _, it := range res.Items {
		badge := it.Source
		if it.McpServerID != "" {
			badge = "mcp:" + it.McpServerID
		}
		items = append(items, chat.RuntimeInventoryItem{
			Name:        it.Name,
			Description: it.Description,
			Badge:       badge,
			Enabled:     it.Enabled,
		})
	}
	return chat.RuntimeInventoryCatalog{
		Status:  string(res.Kind),
		View:    string(res.View),
		Partial: res.Partial,
		Reason:  res.Reason,
		Items:   items,
	}
}

func nativeUpgradeDisplayCommand(rtID, binPath string) string {
	bin := strings.TrimSpace(binPath)
	if bin == "" {
		if spec, ok := core.LookupRuntimeSpec(rtID); ok && spec.Binary != "" {
			bin = spec.Binary
		} else {
			bin = rtID
		}
	}
	switch strings.TrimPrefix(strings.ToLower(strings.TrimSpace(rtID)), "acp:") {
	case "claude", "codex", "antigravity", "grok":
		return bin + " update"
	case "kimi":
		return bin + " upgrade -y"
	case "opencode":
		return bin + " upgrade"
	case "pi":
		return "npm install -g --ignore-scripts @earendil-works/pi-coding-agent@latest"
	case "dsh":
		return "npm install -g @deepseek-ai/dsh@latest"
	case "codebuddy":
		return "npm install -g @tencent-ai/codebuddy-code@latest"
	case "minimax-code":
		return "npm install -g @minimax-ai/code@latest"
	default:
		return ""
	}
}

func renderRuntimeOarSections(s *state.App, p design.Palette, st *Page, rt protocol.RuntimeInfo) {
	zh := (s == nil || s.Locale != protocol.LocaleEn)
	installed := rt.Installation.Status == protocol.InstallationStatusAvailable
	var installedVer, binPath string
	var oarInst core.Installation
	if installed && rt.Installation.Available != nil {
		binPath = strings.TrimSpace(rt.Installation.Available.Command)
		if rt.Installation.Available.Version != nil {
			installedVer = strings.TrimSpace(*rt.Installation.Available.Version)
		}
		oarInst = core.Installation{Kind: core.InstallAvailable, Path: binPath}
		if installedVer != "" {
			vCopy := installedVer
			oarInst.Version = &vCopy
		}
	} else {
		oarInst = core.Installation{Kind: core.InstallNotInstalled}
	}

	verReport := core.CheckSuggestedVersion(rt.Id, oarInst)
	plan := oar.PlanRuntimeInstall(rt.Id, oar.InstallOptions{})
	installCmd := ""
	if len(plan.Steps) > 0 {
		installCmd = plan.Steps[0].Display
	}
	upgradeCmd := ""
	if installed {
		upgradeCmd = nativeUpgradeDisplayCommand(rt.Id, binPath)
	}
	authStatus := ""
	if rt.Usage != nil {
		switch rt.Usage.Status {
		case protocol.AccountUsageStatusOk, protocol.AccountUsageStatusBalance:
			authStatus = "authenticated"
		case protocol.AccountUsageStatusLoginRequired:
			authStatus = "unauthenticated"
		}
	}

	life := snapshotOarLifecycle(st, rt.Id)
	if life.pendingAuth {
		authStatus = "pending_login"
	}
	pasteSig := oarAuthCodeSignalForRuntime(st, rt.Id)

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		design.Text(design.PickLocale(zh, "OAR 生命周期与版本基线", "OAR Lifecycle & Version Floor"), design.RoleMuted, p, style.PaddingX(2))
		chat.RuntimeLifecycleCard(p, chat.RuntimeLifecycleCardProps{
			RuntimeID:         rt.Id,
			RuntimeLabel:      rt.Preset.Label,
			Installed:         installed,
			InstalledVersion:  installedVer,
			BinaryPath:        binPath,
			SuggestedVersion:  verReport.SuggestedVersion,
			MeetsSuggestion:   verReport.MeetsSuggestion,
			UpgradeSuggested:  verReport.UpgradeSuggested,
			VersionReason:     verReport.Reason,
			InstallKind:       plan.Kind,
			InstallCommand:    installCmd,
			InstallSource:     plan.Source,
			UnsupportedReason: string(plan.Reason),
			UnsupportedDetail: plan.Detail,
			UpgradeCommand:    upgradeCmd,
			AuthStatus:        authStatus,
			LoginURL:          life.loginURL,
			DeviceCode:        life.deviceCode,
			ShowPasteCode:     life.needsCode && life.pendingAuth,
			PasteCodeSig:      pasteSig,
			BusyAction:        life.busyAction,
			ActionMessage:     life.message,
			ActionIsError:     life.isError,
			Zh:                zh,
			OnInstall: func() {
				runOarInstallAsync(s, st, rt.Id, zh)
			},
			OnUpgrade: func() {
				runOarUpgradeAsync(s, st, rt.Id, zh)
			},
			OnLogin: func() {
				startOarLoginAsync(s, st, rt.Id, zh)
			},
			OnCancelLogin: func() {
				cancelOarLoginAsync(s, st, rt.Id, zh)
			},
			OnLogout: func() {
				runOarLogoutAsync(s, st, rt.Id, zh)
			},
			OnOpenLoginURL: func(url string) {
				if c := myui.Current(); c != nil {
					c.OpenURL(url)
				}
			},
			OnCopyDeviceCode: func(code string) {
				platform.ClipboardWrite(code)
				if s != nil {
					s.NotifyInfo(design.PickLocale(zh, "已复制设备码", "Copied device code"), code)
				}
			},
			OnSubmitAuthCode: func(code string) {
				submitOarLoginCodeAsync(s, st, rt.Id, code, zh)
			},
			OnCopyCommand: func(cmd string) {
				platform.ClipboardWrite(cmd)
				if s != nil {
					s.NotifyInfo(design.PickLocale(zh, "已复制命令", "Copied command"), cmd)
				}
			},
			OnOpenSource: func(url string) {
				if c := myui.Current(); c != nil {
					c.OpenURL(url)
				}
			},
		})
	})

	inv := ensureOarInventoryLoaded(s, st, rt, false)
	tabSig := oarTabSignalForRuntime(st, rt.Id)
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		design.Text(design.PickLocale(zh, "原生资产目录 (OAR Zero-Turn Inventory)", "Native Inventory (Skills · Commands · MCP · Tools)"), design.RoleMuted, p, style.PaddingX(2))
		chat.RuntimeInventoryCard(p, chat.RuntimeInventoryCardProps{
			RuntimeID:    rt.Id,
			ActiveTabSig: tabSig,
			Skills:       inv.skills,
			Commands:     inv.commands,
			MCP:          inv.mcp,
			Tools:        inv.tools,
			Zh:           zh,
			OnRefresh: func() {
				ensureOarInventoryLoaded(s, st, rt, true)
			},
		})
	})
}

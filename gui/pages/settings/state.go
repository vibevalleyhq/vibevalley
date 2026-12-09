// Package settings implements the desktop Settings page (general, appearance,
// 13 AI providers, remote pairing, updates, connectors/outbox, GitHub, and MCP).
package settings

import (
	"context"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// ProviderConfig holds desktop UI state for one of VibeValley's 13 supported AI providers.
type ProviderConfig struct {
	ID         string
	Name       string
	Family     string // "anthropic" | "openai" | "gemini"
	BaseURL    string
	Model      string
	Configured bool
	StatusText string
}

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

	startupLanding        string
	islandEnabled         *myui.Signal[bool]
	islandTriggerMode     string
	islandCompactStyle    string
	islandHidePaths       *myui.Signal[bool]
	agentPolicyVisibility map[string]string
	agentPolicyBadge      map[string]*myui.Signal[bool]
}

type connectorPendingOverride struct {
	pending     int64
	atCollabSeq int64
}

type connectorOutboxUIState struct {
	loaded           bool
	loading          bool
	saving           bool
	cfg              protocol.ConnectorOutboxSettings
	pendingOverrides map[string]connectorPendingOverride
}

type setupUXState struct {
	settingsSearch         *myui.Signal[string]
	highlightSection       string
	highlightTitle         string
	providerLoaded         bool
	providerLoading        bool
	providerChatReady      bool
	providerSources        map[string]string // "settings" | "env" | ""
	updateNotesHighlighted bool
}

// Page owns all desktop Settings UI state, sub-panel caches, and async RPC tasks.
type Page struct {
	mu                 sync.RWMutex
	Tab                string // "general" | "appearance" | "providers" | "remote" | "updates" | "connectors" | "github" | "mcp"
	RemoteURLInput     *myui.Signal[string]
	RemoteTokenInput   *myui.Signal[string]
	TailscaleEnabled   bool
	PairingCode        string
	ProviderConfigs    []ProviderConfig
	SelectedProviderID string

	extraMu  sync.Mutex
	extra    *settingsExtraState
	outboxMu sync.Mutex
	outbox   *connectorOutboxUIState
	uxMu     sync.Mutex
	ux       *setupUXState
}

// New constructs a Settings page initialized with defaults and 13 provider templates.
func New() *Page {
	provs := DefaultProviderConfigs()
	selID := ""
	if len(provs) > 0 {
		selID = provs[0].ID
	}
	return &Page{
		Tab:                "general",
		RemoteURLInput:     myui.NewSignal("http://127.0.0.1:4193"),
		RemoteTokenInput:   myui.NewSignal(""),
		PairingCode:        "VV-7429-LAN",
		ProviderConfigs:    provs,
		SelectedProviderID: selID,
		extra: &settingsExtraState{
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
			startupLanding:      "workbench",
			islandEnabled:       myui.NewSignal(true),
			islandTriggerMode:   "active",
			islandCompactStyle:  "full",
			islandHidePaths:     myui.NewSignal(false),
			agentPolicyVisibility: map[string]string{
				"O-01": "standard",
				"W-01": "standard",
				"W-02": "standard",
			},
			agentPolicyBadge: map[string]*myui.Signal[bool]{
				"O-01": myui.NewSignal(true),
				"W-01": myui.NewSignal(true),
				"W-02": myui.NewSignal(true),
			},
		},
		outbox: &connectorOutboxUIState{
			cfg: protocol.ConnectorOutboxSettings{
				AutoDropExcess: false,
				MaxPending:     50,
				MaxAgeHours:    24,
			},
			pendingOverrides: make(map[string]connectorPendingOverride),
		},
		ux: &setupUXState{
			settingsSearch:  myui.NewSignal(""),
			providerSources: make(map[string]string),
		},
	}
}

// Close shuts down background RPC tasks owned by the Settings page.
func (pg *Page) Close() {
	if pg == nil {
		return
	}
	pg.extraMu.Lock()
	tg := pg.extra.tasks
	pg.extra.tasks = nil
	pg.extraMu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

func (ex *settingsExtraState) ensureTasksLocked() *kitcore.TaskGroup {
	if ex.tasks == nil {
		ex.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return ex.tasks
}

func (pg *Page) ensureTasks() *kitcore.TaskGroup {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return pg.extra.ensureTasksLocked()
}

func (pg *Page) isConnectorBusy(id string) bool {
	pg.extraMu.Lock()
	defer pg.extraMu.Unlock()
	return pg.extra.busyConnector[id]
}

func trackSignals(s *shell.Shell) {
	s.TrackRev()
	if s == nil {
		return
	}
	shell.TrackSeqSig(s.OpsSeq)
	if s.ConnSig != nil {
		_ = s.ConnSig.Get()
	}
}

func isZhLocale(s *shell.Shell) bool { return s == nil || s.Locale != protocol.LocaleEn }

func zhOr(zh bool, zhVal, enVal string) string {
	if zh {
		return zhVal
	}
	return enVal
}

func (pg *Page) cachedQRBitmap(text string) *myui.Bitmap {
	if text == "" {
		return nil
	}
	pg.extraMu.Lock()
	if pg.extra.qrCacheText == text && pg.extra.qrCacheBmp != nil {
		bmp := pg.extra.qrCacheBmp
		pg.extraMu.Unlock()
		return bmp
	}
	pg.extraMu.Unlock()

	bmp, err := components.EncodeQRBitmap(text, 2, 6)
	if err != nil {
		return nil
	}
	pg.extraMu.Lock()
	pg.extra.qrCacheText = text
	pg.extra.qrCacheBmp = bmp
	pg.extraMu.Unlock()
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

func (pg *Page) setSettingsNotice(s *shell.Shell, err error, okMsg string) {
	ex := pg.extra
	pg.extraMu.Lock()
	if err != nil {
		ex.statusNotice = "操作失败: " + err.Error()
	} else {
		ex.statusNotice = okMsg
	}
	pg.extraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

func DefaultProviderConfigs() []ProviderConfig {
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

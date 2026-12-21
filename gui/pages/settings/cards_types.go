package settings

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/locales"
)

// NavItem defines one 2nd-level indented Settings sidebar destination.
// Every item's ID maps uniquely to a real settings panel so active highlight never drifts.
type NavItem struct {
	ID    string
	Label string // accessibility / test label
	Icon  string
	Text  string
	Badge string // optional compact right-aligned count / status meta
}

// NavGroup defines one 1st-level Settings mental domain containing indented 2nd-level items.
type NavGroup struct {
	ID    string
	Icon  string
	Title string
	Items []NavItem
}

// DefaultNavGroups returns the canonical 5-domain × 2-level indented Settings navigation tree
// using the active locale (all Chinese titles <= 4 characters).
func DefaultNavGroups() []NavGroup {
	zh := locales.SettingsGeneral() == "通用"
	return NavGroupsForLocale(zh)
}

// NavGroupsForLocale returns the 5-domain × 2-level indented Settings tree for zh or en.
func NavGroupsForLocale(zh bool) []NavGroup {
	pick := func(en, cn string) string {
		if zh {
			return cn
		}
		return en
	}
	return []NavGroup{
		{
			ID:    "prefs",
			Icon:  "appearance",
			Title: pick("Preferences", "偏好外观"),
			Items: []NavItem{
				{ID: "general", Label: "General", Text: pick("General", "通用偏好")},
				{ID: "appearance", Label: "settings-appearance", Text: pick("Appearance", "外观排版")},
			},
		},
		{
			ID:    "models-domain",
			Icon:  "generate",
			Title: pick("Models & Voice", "模型语音"),
			Items: []NavItem{
				{ID: "providers", Label: "Providers (13)", Text: pick("Providers", "服务商")},
				{ID: "models", Label: "settings-models", Text: pick("Routing", "模型路由")},
				{ID: "voice", Label: "settings-voice", Text: pick("Voice", "实时语音")},
			},
		},
		{
			ID:    "island-domain",
			Icon:  "realtime",
			Title: pick("Dynamic Island", "灵动岛"),
			Items: []NavItem{
				{ID: "island", Label: "settings-island-nav", Text: pick("Notch Style", "刘海样式")},
				{ID: "island-agents", Label: "settings-island-agents", Text: pick("Teammates", "队友策略")},
			},
		},
		{
			ID:    "integrations",
			Icon:  "plug",
			Title: pick("Integrations", "连接扩展"),
			Items: []NavItem{
				{ID: "mcp", Label: "settings-mcp", Text: pick("MCP", "MCP 服务")},
				{ID: "github", Label: "settings-github", Text: "GitHub"},
				{ID: "memory", Label: "settings-memory", Text: pick("Memory", "长期记忆")},
				{ID: "skills", Label: "settings-skills", Text: pick("Skills", "技能目录")},
				{ID: "remote", Label: "Remote Pairing", Text: pick("Remote", "远程配对")},
				{ID: "connectors", Label: "settings-chat", Text: pick("Channels", "消息渠道")},
			},
		},
		{
			ID:    "system",
			Icon:  "info",
			Title: pick("System", "系统关于"),
			Items: []NavItem{
				{ID: "updates", Label: "Updates", Text: pick("Updates", "版本更新")},
				{ID: "storage", Label: "settings-storage", Text: pick("Storage", "本地存储")},
			},
		},
	}
}

// SidebarProps configures the two-level indented Settings navigation sidebar component.
type SidebarProps struct {
	ActiveTab           string
	ActiveTabFn         func() string
	Groups              []NavGroup
	GroupsFn            func() []NavGroup
	CollapsedDomains    map[string]bool
	CollapsedDomainsFn  func() map[string]bool
	ScrollState         *myui.ScrollState
	OnToggleDomain      func(domainID string)
	RenderSearchBox     func()
	RenderSearchResults func() bool
	OnSelectTab         func(id string)
	OnOpenShortcuts     func()
}

// AppearancePanelProps configures the pure Appearance settings panel.
// Optional blocks (Motion, UI Scale, Mono font picker, Terminal size, specimen) render only
// when their callbacks/signals are supplied, so a Theme-only host keeps working.
type AppearancePanelProps struct {
	Zh bool

	ThemeChoice   string // "light" | "dark" | "system"
	OnSelectTheme func(id string)

	MotionChoice   string // "on" | "off" | "system"
	OnSelectMotion func(id string)

	UIScale         int // 90 | 100 | 110 | 125 (percent)
	OnSelectUIScale func(percent int)

	MonoFont         string
	InstalledFonts   []string             // host-installed monospace families (empty = presets only)
	FontPickerOpen   *myui.Signal[bool]   // caller-owned
	FontQuery        *myui.Signal[string] // caller-owned search text
	PreviewFont      *myui.Signal[string] // caller-owned focus preview family ("" = none)
	FontListScroll   *myui.ScrollState
	OnSelectMonoFont func(family string)

	TerminalFontSize         int // pt
	OnSelectTerminalFontSize func(pt int)

	Error string
}

// IslandAgent is one agent row in the Dynamic Island per-agent policy table.
type IslandAgent struct {
	ID   string
	Name string
	Code string // short code badge, e.g. "SK"
	Role string // avatar role tint, e.g. "backend"
}

// IslandAgentPolicy is the per-agent Dynamic Island display policy.
type IslandAgentPolicy struct {
	Visibility       string // "pinned" | "normal" | "alertsOnly" | "muted" (empty = normal)
	RingTone         string // "auto" | "leaf" | "wheat" | "berry" | "water" (empty = auto)
	ShowRuntimeBadge bool
}

// GeneralPanelProps configures the pure General settings panel.
type GeneralPanelProps struct {
	Zh bool

	Locale          string // "zh" | "en"
	StartupLanding  string // "workbench" | "farm"
	OnSelectLocale  func(id string)
	OnSelectStartup func(id string)
}

// IslandPanelProps configures the pure Dynamic Island settings panel.
// All toggle signals must be owned outside render (never allocated per frame).
type IslandPanelProps struct {
	Zh bool

	IslandEnabled        *myui.Signal[bool]
	IslandTriggerMode    string // "always" | "active" | "alerts"
	IslandCompactStyle   string // "full" | "compact" | "minimal"
	IslandHidePaths      *myui.Signal[bool]
	OnSelectTriggerMode  func(id string)
	OnSelectCompactStyle func(id string)

	// Agents + AgentPolicies drive the typed AgentPolicyRow table and the live preview strip.
	Agents          []IslandAgent
	AgentPolicies   map[string]IslandAgentPolicy
	OnAgentVis      func(agentID, visibility string)
	OnAgentRingTone func(agentID, tone string)
	OnAgentBadge    func(agentID string, show bool)

	// OmitAgentTable hides the inline per-agent table when Teammates is rendered on its own sub-pane.
	OmitAgentTable bool

	// RenderAgentPolicies is an optional host slot rendered after the typed table.
	RenderAgentPolicies func()
}

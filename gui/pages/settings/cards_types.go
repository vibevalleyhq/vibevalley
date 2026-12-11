package settings

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/locales"
)

// NavItem defines one 1-to-1 Settings sidebar destination.
// Every item's ID maps uniquely to a real settings panel so active highlight never drifts.
type NavItem struct {
	ID    string
	Label string // accessibility / test label
	Icon  string
	Text  string
}

// NavGroup groups related Settings sidebar items under an optional heading.
type NavGroup struct {
	Title string
	Items []NavItem
}

// DefaultNavGroups returns the canonical 14-section Settings navigation tree.
// Every Label is a stable, unique accessibility/test label; IDs match the panel routing keys.
func DefaultNavGroups() []NavGroup {
	return []NavGroup{
		{
			Title: locales.SettingsPreferences(),
			Items: []NavItem{
				{ID: "profile", Label: "settings-profile", Icon: "agents", Text: locales.SettingsProfile()},
				{ID: "general", Label: "General", Icon: "settings", Text: locales.SettingsGeneral()},
				{ID: "appearance", Label: "settings-appearance", Icon: "appearance", Text: locales.SettingsAppearance()},
				{ID: "island", Label: "settings-island-nav", Icon: "realtime", Text: locales.SettingsDynamicIsland()},
			},
		},
		{
			Title: locales.CommonModels(),
			Items: []NavItem{
				{ID: "providers", Label: "Providers (13)", Icon: "key", Text: locales.SettingsProviders()},
				{ID: "models", Label: "settings-models", Icon: "generate", Text: locales.SettingsModels()},
				{ID: "voice", Label: "settings-voice", Icon: "call", Text: locales.SettingsVoice()},
			},
		},
		{
			Title: locales.SettingsCapabilities(),
			Items: []NavItem{
				{ID: "memory", Label: "settings-memory", Icon: "memory", Text: locales.SettingsMemory()},
				{ID: "skills", Label: "settings-skills", Icon: "skill", Text: locales.SettingsSkills()},
				{ID: "mcp", Label: "settings-mcp", Icon: "plug", Text: locales.SettingsMcp()},
			},
		},
		{
			Title: locales.SettingsConnect2(),
			Items: []NavItem{
				{ID: "github", Label: "settings-github", Icon: "branch", Text: "GitHub"},
				{ID: "connectors", Label: "settings-chat", Icon: "chat", Text: locales.SettingsChatChannels()},
				{ID: "remote", Label: "Remote Pairing", Icon: "devices", Text: locales.SettingsRemoteAccess()},
			},
		},
		{
			Title: "",
			Items: []NavItem{
				{ID: "updates", Label: "Updates", Icon: "info", Text: locales.SettingsDataAbout()},
			},
		},
	}
}

// SidebarProps configures the pure Settings navigation sidebar component.
type SidebarProps struct {
	ActiveTab           string
	Groups              []NavGroup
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

	// RenderAgentPolicies is an optional host slot rendered after the typed table.
	RenderAgentPolicies func()
}

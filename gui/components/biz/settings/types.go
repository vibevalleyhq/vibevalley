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

// DefaultNavGroups returns the canonical 8-section Settings navigation tree.
func DefaultNavGroups() []NavGroup {
	return []NavGroup{
		{
			Title: locales.SettingsPreferences(),
			Items: []NavItem{
				{ID: "general", Label: "General", Icon: "settings", Text: locales.SettingsGeneral()},
				{ID: "appearance", Label: "settings-appearance", Icon: "appearance", Text: locales.SettingsAppearance()},
			},
		},
		{
			Title: locales.CommonModels(),
			Items: []NavItem{
				{ID: "providers", Label: "Providers (13)", Icon: "key", Text: locales.SettingsProviders()},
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
type AppearancePanelProps struct {
	ThemeChoice   string // "light" | "dark" | "system"
	OnSelectTheme func(id string)
}

// GeneralPanelProps configures the pure General & Dynamic Island settings panel.
// All toggle signals must be owned outside render (never allocated per frame).
type GeneralPanelProps struct {
	Locale              string // "zh" | "en"
	StartupLanding      string // "workbench" | "farm"
	IslandEnabled       *myui.Signal[bool]
	IslandTriggerMode   string // "always" | "active" | "alerts"
	IslandCompactStyle  string // "full" | "compact" | "minimal"
	IslandHidePaths     *myui.Signal[bool]
	OnSelectLocale      func(id string)
	OnSelectStartup     func(id string)
	OnSelectTriggerMode func(id string)
	OnSelectCompactStyle func(id string)
	RenderAgentPolicies func()
}

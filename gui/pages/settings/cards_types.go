package settings

import "vibevalley.dev/vibevalley/locales"

// DefaultNavGroups returns the canonical 5-domain × 2-level indented Settings navigation tree
// in the active locale (all Chinese titles <= 4 characters).
func defaultNavGroupsImpl() []NavGroup {
	return []NavGroup{
		{
			ID:    "prefs",
			Icon:  "appearance",
			Title: locales.SettingsPreferences(),
			Items: []NavItem{
				{ID: "general", Label: "General", Text: locales.SettingsGeneral2()},
				{ID: "appearance", Label: "settings-appearance", Text: locales.SettingsNavAppearance()},
			},
		},
		{
			ID:    "models-domain",
			Icon:  "generate",
			Title: locales.SettingsNavModelsVoice(),
			Items: []NavItem{
				{ID: "providers", Label: "Providers (13)", Text: locales.SettingsNavProviders()},
				{ID: "models", Label: "settings-models", Text: locales.SettingsNavRouting()},
				{ID: "voice", Label: "settings-voice", Text: locales.SettingsNavVoice()},
			},
		},
		{
			ID:    "island-domain",
			Icon:  "realtime",
			Title: locales.SettingsNavIsland(),
			Items: []NavItem{
				{ID: "island", Label: "settings-island-nav", Text: locales.SettingsNavNotchStyle()},
				{ID: "island-agents", Label: "settings-island-agents", Text: locales.SettingsNavTeammates()},
			},
		},
		{
			ID:    "integrations",
			Icon:  "plug",
			Title: locales.SettingsNavIntegrations(),
			Items: []NavItem{
				{ID: "mcp", Label: "settings-mcp", Text: locales.SettingsNavMcp()},
				{ID: "github", Label: "settings-github", Text: "GitHub"},
				{ID: "memory", Label: "settings-memory", Text: locales.SettingsNavMemory()},
				{ID: "skills", Label: "settings-skills", Text: locales.SettingsNavSkills()},
				{ID: "remote", Label: "Remote Pairing", Text: locales.SettingsNavRemote()},
				{ID: "connectors", Label: "settings-chat", Text: locales.SettingsNavChannels()},
			},
		},
		{
			ID:    "system",
			Icon:  "info",
			Title: locales.SettingsNavSystem(),
			Items: []NavItem{
				{ID: "updates", Label: "Updates", Text: locales.SettingsNavUpdates()},
				{ID: "storage", Label: "settings-storage", Text: locales.SettingsNavStorage()},
			},
		},
	}
}

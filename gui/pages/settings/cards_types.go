package settings

import (
	"vibevalley.dev/vibevalley/locales"
)

// DefaultNavGroups returns the canonical 5-domain × 2-level indented Settings navigation tree
// using the active locale (all Chinese titles <= 4 characters).
func defaultNavGroupsImpl() []NavGroup {
	zh := locales.SettingsGeneral() == "通用"
	return NavGroupsForLocale(zh)
}

// NavGroupsForLocale returns the 5-domain × 2-level indented Settings tree for zh or en.
func navGroupsForLocaleImpl(zh bool) []NavGroup {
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

package settings

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// AppearancePanel renders the Light / Dark / System theme settings card.
func AppearancePanel(p design.Palette, props AppearancePanelProps) {
	myui.Column().
		Label("settings-appearance-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, locales.SettingsAppearance(), locales.SettingsThisDeviceOnly(), func() {
				Row(p, locales.SettingsTheme(), locales.SettingsSwitchBetweenPapertrailsWarm(), true, func() {
					components.SegmentedControl([]components.SegmentedOption{
						{ID: "light", TestLabel: "Light", Label: locales.SettingsLight()},
						{ID: "dark", TestLabel: "Dark", Label: locales.SettingsDark()},
						{ID: "system", TestLabel: "System", Label: locales.SettingsSystem()},
					}, props.ThemeChoice, func(id string) {
						if props.OnSelectTheme != nil {
							props.OnSelectTheme(id)
						}
					}, p)
				})
			})
		})
}

// GeneralPanel renders the General & Dynamic Island settings groups with live, stateful controls.
func GeneralPanel(p design.Palette, props GeneralPanelProps) {
	activeLang := props.Locale
	if activeLang == "" {
		activeLang = "zh"
	}
	startup := props.StartupLanding
	if startup == "" {
		startup = "workbench"
	}
	triggerMode := props.IslandTriggerMode
	if triggerMode == "" {
		triggerMode = "active"
	}
	compactStyle := props.IslandCompactStyle
	if compactStyle == "" {
		compactStyle = "full"
	}

	myui.Column().
		Label("settings-general").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, locales.SettingsLanguage(), locales.SettingsWorkspaceWide(), func() {
				Row(p, locales.SettingsInterfaceLanguage(), locales.SettingsAppliedAcrossUiOrchestrator(), true, func() {
					components.SegmentedControl([]components.SegmentedOption{
						{ID: "zh", TestLabel: "简体中文", Label: "中文"},
						{ID: "en", TestLabel: "English", Label: "English"},
					}, activeLang, func(id string) {
						if props.OnSelectLocale != nil {
							props.OnSelectLocale(id)
						}
					}, p)
				})
			})

			Group(p, locales.SettingsStartup(), locales.SettingsThisDeviceOnly(), func() {
				Row(p, locales.SettingsOpenOnLaunch(), locales.SettingsWhereToLandWhen(), true, func() {
					components.SegmentedControl([]components.SegmentedOption{
						{ID: "workbench", TestLabel: "settings-startup-workbench", Label: locales.SettingsWorkbench()},
						{ID: "farm", TestLabel: "settings-startup-farm", Label: locales.SettingsFarm()},
					}, startup, func(id string) {
						if props.OnSelectStartup != nil {
							props.OnSelectStartup(id)
						}
					}, p)
				})
			})

			Group(p, locales.SettingsDynamicIsland(), locales.SettingsThisDeviceOnly(), func() {
				Row(p, locales.SettingsNotchDynamicIsland(), locales.SettingsDisplayActiveAndWaiting(), false, func() {
					if props.IslandEnabled != nil {
						components.Switch(props.IslandEnabled, locales.SettingsNotchDynamicIsland(), p).
							Label("settings-island-enabled")
					}
				})
				Row(p, locales.SettingsTriggerMode(), "", false, func() {
					components.SegmentedControl([]components.SegmentedOption{
						{ID: "always", TestLabel: "settings-island-trigger-always", Label: locales.SettingsAlways()},
						{ID: "active", TestLabel: "settings-island-trigger-active", Label: locales.SettingsActiveOrWaiting()},
						{ID: "alerts", TestLabel: "settings-island-trigger-alerts", Label: locales.SettingsAlertsOnly()},
					}, triggerMode, func(id string) {
						if props.OnSelectTriggerMode != nil {
							props.OnSelectTriggerMode(id)
						}
					}, p)
				})
				Row(p, locales.SettingsCompactStyle(), "", false, func() {
					components.SegmentedControl([]components.SegmentedOption{
						{ID: "full", TestLabel: "settings-island-style-full", Label: locales.SettingsAvatarsLiveAction()},
						{ID: "compact", TestLabel: "settings-island-style-compact", Label: locales.SettingsCompactBadges()},
						{ID: "minimal", TestLabel: "settings-island-style-minimal", Label: locales.SettingsMinimalStrip()},
					}, compactStyle, func(id string) {
						if props.OnSelectCompactStyle != nil {
							props.OnSelectCompactStyle(id)
						}
					}, p)
				})
				Row(p, locales.SettingsHideSensitivePaths(), locales.SettingsShowOnlyActivityCategories(), false, func() {
					if props.IslandHidePaths != nil {
						components.Switch(props.IslandHidePaths, locales.SettingsHideSensitivePaths(), p).
							Label("settings-island-hide-paths")
					}
				})
				Row(p, locales.SettingsCompactPreview(), "", props.RenderAgentPolicies == nil, func() {
					myui.Dynamic(func() {
						hidePaths := props.IslandHidePaths != nil && props.IslandHidePaths.Get()
						previewText := locales.SettingsIslandPreviewEdit()
						if hidePaths {
							previewText = "Editing file · 2 active"
						}
						gap := float32(24)
						if compactStyle == "compact" {
							gap = 12
						} else if compactStyle == "minimal" {
							gap = 8
						}
						myui.Row().
							Style(
								style.Height(26),
								style.PaddingX(10),
								style.Gap(gap),
								style.Align(style.Center),
								style.Radius(components.DefaultRadii.LG),
								style.Background(style.RGB(0x11, 0x10, 0x0E)),
							).
							Children(func() {
								if compactStyle != "minimal" {
									myui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
										components.AgentAvatar("沈括", "backend", 18, p)
										components.AgentAvatar("林徽", "frontend", 18, p)
									})
								}
								if compactStyle != "compact" {
									components.EllipsisText(previewText,
										style.MinWidth(0),
										style.Font(design.DefaultTypography.Mono),
										style.FontSize(11),
										style.FontWeight(400),
										style.TextColor(style.RGB(0xEE, 0xDC, 0xB2)),
									)
								}
							})
					})
				})
				if props.RenderAgentPolicies != nil {
					props.RenderAgentPolicies()
				}
			})
		})
}

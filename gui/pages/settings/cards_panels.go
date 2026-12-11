package settings

import (
	"strconv"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// AppearancePanel renders Theme, Motion, UI Scale, the searchable monospace font picker with
// focus preview, terminal font size and the live UI + `0O1lI` code specimen card.
// Every block beyond Theme is opt-in through its props so minimal hosts keep working.
func AppearancePanel(p design.Palette, props AppearancePanelProps) {
	myui.Column().
		Label("settings-appearance-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			if props.Error != "" {
				design.NoticeStrip("warn", props.Error, "", design.TagToneBad, nil, p).Label("appearance-error")
			}
			Group(p, locales.SettingsAppearance(), locales.SettingsThisDeviceOnly(), func() {
				hasMore := props.OnSelectMotion != nil || props.OnSelectUIScale != nil ||
					props.FontPickerOpen != nil || props.OnSelectTerminalFontSize != nil
				Row(p, locales.SettingsTheme(), locales.SettingsSwitchBetweenPapertrailsWarm(), !hasMore, func() {
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "light", TestLabel: "Light", Label: locales.SettingsLight()},
						{ID: "dark", TestLabel: "Dark", Label: locales.SettingsDark()},
						{ID: "system", TestLabel: "System", Label: locales.SettingsSystem()},
					}, props.ThemeChoice, func(id string) {
						if props.OnSelectTheme != nil {
							props.OnSelectTheme(id)
						}
					}, p)
				})
				if props.OnSelectMotion != nil {
					Row(p, tr(props.Zh, "Motion", "动效"), tr(props.Zh, "Animate transitions, or follow the system reduce-motion setting", "界面过渡动画，可跟随系统“减少动态效果”"), props.OnSelectUIScale == nil && props.FontPickerOpen == nil && props.OnSelectTerminalFontSize == nil, func() {
						motion := props.MotionChoice
						if motion == "" {
							motion = "system"
						}
						design.SegmentedControl([]design.SegmentedOption{
							{ID: "on", TestLabel: "settings-motion-on", Label: tr(props.Zh, "On", "开")},
							{ID: "off", TestLabel: "settings-motion-off", Label: tr(props.Zh, "Off", "关")},
							{ID: "system", TestLabel: "settings-motion-system", Label: locales.SettingsSystem()},
						}, motion, props.OnSelectMotion, p)
					})
				}
				if props.OnSelectUIScale != nil {
					Row(p, tr(props.Zh, "UI scale", "界面缩放"), tr(props.Zh, "Scales text and controls across the whole app", "整体缩放文字与控件"), props.FontPickerOpen == nil && props.OnSelectTerminalFontSize == nil, func() {
						scale := props.UIScale
						if scale == 0 {
							scale = 100
						}
						opts := make([]design.SegmentedOption, 0, len(UIScales))
						for _, v := range UIScales {
							opts = append(opts, design.SegmentedOption{ID: strconv.Itoa(v), TestLabel: "settings-scale-" + strconv.Itoa(v), Label: strconv.Itoa(v) + "%"})
						}
						design.SegmentedControl(opts, strconv.Itoa(scale), func(id string) {
							if n, err := strconv.Atoi(id); err == nil {
								props.OnSelectUIScale(n)
							}
						}, p)
					})
				}
				if props.FontPickerOpen != nil {
					FormBlock(p, tr(props.Zh, "Monospace font", "等宽字体"), tr(props.Zh, "Used by code, terminal and diffs. Focus a font with the keyboard to preview it.", "用于代码、终端与差异视图；键盘聚焦字体可预览"), props.OnSelectTerminalFontSize == nil, func() {
						MonoFontPicker(p, props)
					})
				}
				if props.OnSelectTerminalFontSize != nil {
					Row(p, tr(props.Zh, "Terminal font size", "终端字号"), tr(props.Zh, "Applies to terminals and code blocks", "作用于终端与代码块"), true, func() {
						size := props.TerminalFontSize
						if size == 0 {
							size = 13
						}
						opts := make([]design.SegmentedOption, 0, len(TerminalFontSizes))
						for _, v := range TerminalFontSizes {
							opts = append(opts, design.SegmentedOption{ID: strconv.Itoa(v), TestLabel: "settings-terminal-size-" + strconv.Itoa(v), Label: strconv.Itoa(v) + "pt"})
						}
						design.SegmentedControl(opts, strconv.Itoa(size), func(id string) {
							if n, err := strconv.Atoi(id); err == nil {
								props.OnSelectTerminalFontSize(n)
							}
						}, p)
					})
				}
			})
			if props.OnSelectUIScale != nil || props.FontPickerOpen != nil || props.OnSelectTerminalFontSize != nil {
				Group(p, tr(props.Zh, "Preview", "预览"), tr(props.Zh, "Live specimen of the choices above", "上方选择的实时样例"), func() {
					FontSpecimen(p, props)
				})
			}
		})
}

// GeneralPanel renders the General settings groups (Language & Startup) with live controls.
func GeneralPanel(p design.Palette, props GeneralPanelProps) {
	activeLang := props.Locale
	if activeLang == "" {
		activeLang = "zh"
	}
	startup := props.StartupLanding
	if startup == "" {
		startup = "workbench"
	}

	myui.Column().
		Label("settings-general").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			Group(p, locales.SettingsLanguage(), locales.SettingsWorkspaceWide(), func() {
				Row(p, locales.SettingsInterfaceLanguage(), locales.SettingsAppliedAcrossUiOrchestrator(), true, func() {
					design.SegmentedControl([]design.SegmentedOption{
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
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "workbench", TestLabel: "settings-startup-workbench", Label: locales.SettingsWorkbench()},
						{ID: "farm", TestLabel: "settings-startup-farm", Label: locales.SettingsFarm()},
					}, startup, func(id string) {
						if props.OnSelectStartup != nil {
							props.OnSelectStartup(id)
						}
					}, p)
				})
			})
		})
}

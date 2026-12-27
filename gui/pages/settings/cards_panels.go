package settings

import (
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// AppearancePanel renders Theme, Motion, UI Scale, the searchable monospace font picker with
// focus preview, terminal font size and the live UI + `0O1lI` code specimen card.
// Every block beyond Theme is opt-in through its props so minimal hosts keep working.
func appearancePanelImpl(p design.Palette, props AppearancePanelProps) {
	myui.Column().
		Label("settings-appearance-panel").
		Style(style.Width(style.Percent(100)), style.Gap(20)).
		Children(func() {
			if props.Error != "" {
				design.NoticeStrip("warn", props.Error, "", design.TagToneBad, nil, p).Label("appearance-error")
			}
			group(p, locales.SettingsVisuals(), locales.SettingsThisDeviceOnly(), func() {
				hasMore := props.OnSelectMotion != nil || props.OnSelectUIScale != nil ||
					props.FontPickerOpen != nil || props.OnSelectTerminalFontSize != nil
				intRow(p, locales.SettingsTheme(), locales.SettingsSwitchBetweenPapertrailsWarm(), !hasMore, func() {
					themeOpts := []design.SegmentedOption{
						{ID: "light", TestLabel: "Light", Label: locales.SettingsLight()},
						{ID: "dark", TestLabel: "Dark", Label: locales.SettingsDark()},
						{ID: "system", TestLabel: "System", Label: locales.SettingsSystem()},
					}
					themeSel := myui.NewSignal(max(0, slices.IndexFunc(themeOpts, func(o design.SegmentedOption) bool { return o.ID == props.ThemeChoice })))
					design.Segmented(themeSel, themeOpts, false, p).OnChange(func() {
						if props.OnSelectTheme != nil {
							props.OnSelectTheme(themeOpts[themeSel.Peek()].ID)
						}
					})
				})
				if props.OnSelectUIScale != nil {
					intRow(p, locales.SettingsUiScale(), locales.SettingsScalesTextAndControlsIn(), props.OnSelectMotion == nil && props.FontPickerOpen == nil && props.OnSelectTerminalFontSize == nil, func() {
						scale := props.UIScale
						if scale == 0 {
							scale = 100
						}
						opts := make([]design.SegmentedOption, 0, len(uiScales))
						for _, v := range uiScales {
							opts = append(opts, design.SegmentedOption{ID: strconv.Itoa(v), TestLabel: "settings-scale-" + strconv.Itoa(v), Label: strconv.Itoa(v) + "%"})
						}
						scaleID := strconv.Itoa(scale)
						scaleSel := myui.NewSignal(max(0, slices.IndexFunc(opts, func(o design.SegmentedOption) bool { return o.ID == scaleID })))
						design.Segmented(scaleSel, opts, false, p).OnChange(func() {
							if n, err := strconv.Atoi(opts[scaleSel.Peek()].ID); err == nil {
								props.OnSelectUIScale(n)
							}
						})
					})
				}
				if props.OnSelectMotion != nil {
					intRow(p, locales.SettingsMotion(), locales.SettingsAnimateTransitionsOrFollowThe(), props.FontPickerOpen == nil && props.OnSelectTerminalFontSize == nil, func() {
						motion := props.MotionChoice
						if motion == "" {
							motion = "system"
						}
						motionOpts := []design.SegmentedOption{
							{ID: "on", TestLabel: "settings-motion-on", Label: locales.SettingsOn2()},
							{ID: "off", TestLabel: "settings-motion-off", Label: locales.SettingsOff2()},
							{ID: "system", TestLabel: "settings-motion-system", Label: locales.SettingsSystem()},
						}
						motionSel := myui.NewSignal(max(0, slices.IndexFunc(motionOpts, func(o design.SegmentedOption) bool { return o.ID == motion })))
						design.Segmented(motionSel, motionOpts, false, p).OnChange(func() {
							props.OnSelectMotion(motionOpts[motionSel.Peek()].ID)
						})
					})
				}
				if props.FontPickerOpen != nil {
					formBlock(p, locales.SettingsCodeFont(), locales.SettingsFocusAFontWithThe(), props.OnSelectTerminalFontSize == nil, func() {
						monoFontPicker(p, props)
					})
				}
				if props.OnSelectTerminalFontSize != nil {
					formBlock(p, locales.SettingsPreviewSizePt(), locales.SettingsFontAndSizeApplyOnly(), true, func() {
						size := props.TerminalFontSize
						if size == 0 {
							size = 13
						}
						opts := make([]design.SegmentedOption, 0, len(terminalFontSizes))
						for _, v := range terminalFontSizes {
							opts = append(opts, design.SegmentedOption{ID: strconv.Itoa(v), TestLabel: "settings-terminal-size-" + strconv.Itoa(v), Label: strconv.Itoa(v)})
						}
						sizeID := strconv.Itoa(size)
						sizeSel := myui.NewSignal(max(0, slices.IndexFunc(opts, func(o design.SegmentedOption) bool { return o.ID == sizeID })))
						design.Segmented(sizeSel, opts, true, p).OnChange(func() {
							if n, err := strconv.Atoi(opts[sizeSel.Peek()].ID); err == nil {
								props.OnSelectTerminalFontSize(n)
							}
						})
					})
				}
			})
			if props.OnSelectUIScale != nil || props.FontPickerOpen != nil || props.OnSelectTerminalFontSize != nil {
				group(p, locales.SettingsSpecimen(), "", func() {
					fontSpecimen(p, props)
				})
			}
		})
}

// GeneralPanel renders the concise General settings card (Language & Default Startup).
func generalPanelImpl(p design.Palette, props GeneralPanelProps) {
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
			group(p, locales.SettingsLanguageLaunch(), "", func() {
				intRow(p, locales.SettingsLanguage(), locales.SettingsAppliedAcrossUiOrchestrator(), false, func() {
					langOpts := []design.SegmentedOption{
						{ID: "zh", TestLabel: "简体中文", Label: "中文"},
						{ID: "en", TestLabel: "English", Label: "English"},
					}
					langSel := myui.NewSignal(max(0, slices.IndexFunc(langOpts, func(o design.SegmentedOption) bool { return o.ID == activeLang })))
					design.Segmented(langSel, langOpts, false, p).OnChange(func() {
						if props.OnSelectLocale != nil {
							props.OnSelectLocale(langOpts[langSel.Peek()].ID)
						}
					})
				})
				intRow(p, locales.SettingsDefaultView(), locales.SettingsWhereToLandWhen(), true, func() {
					startupOpts := []design.SegmentedOption{
						{ID: "workbench", TestLabel: "settings-startup-workbench", Label: locales.SettingsWorkbench()},
						{ID: "farm", TestLabel: "settings-startup-farm", Label: locales.SettingsCyberFarm()},
					}
					startupSel := myui.NewSignal(max(0, slices.IndexFunc(startupOpts, func(o design.SegmentedOption) bool { return o.ID == startup })))
					design.Segmented(startupSel, startupOpts, false, p).OnChange(func() {
						if props.OnSelectStartup != nil {
							props.OnSelectStartup(startupOpts[startupSel.Peek()].ID)
						}
					})
				})
			})
		})
}

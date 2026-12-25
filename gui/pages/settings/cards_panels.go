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
			group(p, tr(props.Zh, "Visuals", "界面视觉"), tr(props.Zh, "This device only", "仅当前设备"), func() {
				hasMore := props.OnSelectMotion != nil || props.OnSelectUIScale != nil ||
					props.FontPickerOpen != nil || props.OnSelectTerminalFontSize != nil
				intRow(p, tr(props.Zh, "Theme", "外观主题"), locales.SettingsSwitchBetweenPapertrailsWarm(), !hasMore, func() {
					themeOpts := []design.SegmentedOption{
						{ID: "light", TestLabel: "Light", Label: tr(props.Zh, "Light", "浅色")},
						{ID: "dark", TestLabel: "Dark", Label: tr(props.Zh, "Dark", "深色")},
						{ID: "system", TestLabel: "System", Label: tr(props.Zh, "System", "系统")},
					}
					themeSel := myui.NewSignal(max(0, slices.IndexFunc(themeOpts, func(o design.SegmentedOption) bool { return o.ID == props.ThemeChoice })))
					design.Segmented(themeSel, themeOpts, false, p).OnChange(func() {
						if props.OnSelectTheme != nil {
							props.OnSelectTheme(themeOpts[themeSel.Peek()].ID)
						}
					})
				})
				if props.OnSelectUIScale != nil {
					intRow(p, tr(props.Zh, "UI scale", "界面缩放"), tr(props.Zh, "Scales text and controls in this window", "缩放当前窗口的文字与控件"), props.OnSelectMotion == nil && props.FontPickerOpen == nil && props.OnSelectTerminalFontSize == nil, func() {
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
					intRow(p, tr(props.Zh, "Motion", "界面动效"), tr(props.Zh, "Animate transitions, or follow the system reduce-motion setting", "支持跟随系统“减少动态效果”"), props.FontPickerOpen == nil && props.OnSelectTerminalFontSize == nil, func() {
						motion := props.MotionChoice
						if motion == "" {
							motion = "system"
						}
						motionOpts := []design.SegmentedOption{
							{ID: "on", TestLabel: "settings-motion-on", Label: tr(props.Zh, "On", "开启")},
							{ID: "off", TestLabel: "settings-motion-off", Label: tr(props.Zh, "Off", "关闭")},
							{ID: "system", TestLabel: "settings-motion-system", Label: tr(props.Zh, "System", "系统")},
						}
						motionSel := myui.NewSignal(max(0, slices.IndexFunc(motionOpts, func(o design.SegmentedOption) bool { return o.ID == motion })))
						design.Segmented(motionSel, motionOpts, false, p).OnChange(func() {
							props.OnSelectMotion(motionOpts[motionSel.Peek()].ID)
						})
					})
				}
				if props.FontPickerOpen != nil {
					formBlock(p, tr(props.Zh, "Code font", "代码字体"), tr(props.Zh, "Focus a font with the keyboard to preview it below.", "用键盘聚焦字体，在下方预览效果。"), props.OnSelectTerminalFontSize == nil, func() {
						monoFontPicker(p, props)
					})
				}
				if props.OnSelectTerminalFontSize != nil {
					formBlock(p, tr(props.Zh, "Preview size (pt)", "预览字号 (pt)"), tr(props.Zh, "Font and size apply only to this sample.", "字体和字号仅应用于本页示例。"), true, func() {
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
				group(p, tr(props.Zh, "Specimen", "字样预览"), "", func() {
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
			group(p, tr(props.Zh, "Language & Launch", "语言启动"), "", func() {
				intRow(p, tr(props.Zh, "Language", "界面语言"), locales.SettingsAppliedAcrossUiOrchestrator(), false, func() {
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
				intRow(p, tr(props.Zh, "Default view", "默认启动"), locales.SettingsWhereToLandWhen(), true, func() {
					startupOpts := []design.SegmentedOption{
						{ID: "workbench", TestLabel: "settings-startup-workbench", Label: tr(props.Zh, "Workbench", "工作台")},
						{ID: "farm", TestLabel: "settings-startup-farm", Label: tr(props.Zh, "Cyber Farm", "赛博农场")},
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

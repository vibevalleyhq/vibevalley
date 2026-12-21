package settings

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// tr picks the Chinese or English copy for strings that have no locales catalog key yet.
func tr(zh bool, en, cn string) string {
	if zh {
		return cn
	}
	return en
}

// FieldSource resolves a stable, caller-owned draft signal for a keyed form field.
// Panels with a dynamic number of inputs (provider connections, skills, ...) call it
// during render; the owner must return the same signal for the same key every frame.
type FieldSource func(key string) *myui.Signal[string]

// Bind resolves key through fs, returning nil when fs is nil.
func (fs FieldSource) Bind(key string) *myui.Signal[string] {
	if fs == nil {
		return nil
	}
	return fs(key)
}

// BoolSource is the bool counterpart of FieldSource.
type BoolSource func(key string) *myui.Signal[bool]

// Bind resolves key through bs, returning nil when bs is nil.
func (bs BoolSource) Bind(key string) *myui.Signal[bool] {
	if bs == nil {
		return nil
	}
	return bs(key)
}

func caption(p design.Palette, text string, size float32, weight int, c style.Color) myui.Element {
	return myui.Text(text).Style(
		design.FontSans(),
		style.FontSize(size),
		style.FontWeight(weight),
		style.TextColor(c),
	)
}

func mono(p design.Palette, text string, size float32, c style.Color) myui.Element {
	return myui.Text(text).Style(
		design.FontMono(),
		style.FontSize(size),
		style.FontWeight(design.FontWeightRegular),
		style.TextColor(c),
	)
}

// FormBlock renders a padded vertical block (title, optional hint, then body) inside a Group card.
func FormBlock(p design.Palette, title, hint string, last bool, body func()) {
	attrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Padding(12, 16, 12, 16),
		style.Gap(8),
	}
	if !last {
		attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
	}
	myui.Column().Style(attrs...).Children(func() {
		if title != "" {
			caption(p, title, 13, design.FontWeightRegular, p.Ink)
		}
		if hint != "" {
			caption(p, hint, 12, 400, p.Muted)
		}
		if body != nil {
			body()
		}
	})
}

// InputRow renders a labeled single-line text field bound to a caller-owned signal.
func InputRow(p design.Palette, title, hint, placeholder, testID string, value *myui.Signal[string], last bool) {
	FormBlock(p, title, hint, last, func() {
		if value == nil {
			return
		}
		inp := design.TextField(value, placeholder, p)
		if testID != "" {
			inp.Label(testID)
		}
		inp.Style(style.Width(style.Percent(100)))
	})
}

// SaveBarProps configures the sticky dirty/save/undo bar shared by every form panel.
type SaveBarProps struct {
	Zh     bool
	Dirty  bool
	Busy   bool
	Error  string // shown in berry on the left; keeps the bar visible
	Notice string // shown in leaf on the left once a save lands
	TestID string // label prefix; defaults to "settings"
	OnSave func()
	OnUndo func()
}

// SaveBar renders `<TestID>-savebar` with `<TestID>-save` / `<TestID>-undo` buttons.
// It renders nothing when the form is clean and there is no message to show.
func SaveBar(p design.Palette, props SaveBarProps) {
	if !props.Dirty && props.Error == "" && props.Notice == "" {
		return
	}
	id := props.TestID
	if id == "" {
		id = "settings"
	}
	myui.Row().
		Label(id+"-savebar").
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10, 14, 10, 14),
			style.Gap(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
				switch {
				case props.Error != "":
					caption(p, props.Error, 12, 400, p.Berry).Label(id + "-error")
				case props.Notice != "":
					caption(p, props.Notice, 12, 400, p.Leaf).Label(id + "-notice")
				case props.Dirty:
					caption(p, tr(props.Zh, "Unsaved changes", "有未保存的更改"), 12, 400, p.Muted)
				}
			})
			if !props.Dirty {
				return
			}
			myui.Row().Style(style.Gap(8), style.NoShrink(true)).Children(func() {
				design.ActionButton(tr(props.Zh, "Undo", "撤销"), design.ButtonSecondary, p).
					Label(id + "-undo").
					OnClick(func() {
						if props.OnUndo != nil && !props.Busy {
							props.OnUndo()
						}
					})
				label := locales.CommonSave()
				if props.Busy {
					label = tr(props.Zh, "Saving…", "保存中…")
				}
				design.ActionButton(label, design.ButtonPrimary, p).
					Label(id + "-save").
					OnClick(func() {
						if props.OnSave != nil && props.Dirty && !props.Busy {
							props.OnSave()
						}
					})
			})
		})
}

// KeyRowProps configures one secret-key field (provider key, GitHub token, memory key ...).
type KeyRowProps struct {
	AutoFocus   bool
	Zh          bool
	Title       string
	Hint        string
	Status      protocol.KeyStatus
	Draft       *myui.Signal[string]
	Placeholder string
	TestID      string // input label; defaults to "settings-key"
	Removing    bool   // saved key staged for removal
	OnRemove    func(removing bool)
	Last        bool
}

// KeyRow renders the saved-key status chip, a password input for a replacement key and
// a stage/undo removal button. Real secrets never travel back to the UI; only KeyStatus does.
func KeyRow(p design.Palette, props KeyRowProps) {
	id := props.TestID
	if id == "" {
		id = "settings-key"
	}
	has := props.Status.Source != nil
	FormBlock(p, "", "", props.Last, func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
			if props.Title != "" {
				caption(p, props.Title, 13, design.FontWeightRegular, p.Ink)
			}
			myui.Box().Style(style.Grow(1))
			switch {
			case props.Removing:
				design.Tag(tr(props.Zh, "Will be removed", "将被移除"), design.TagToneBad, p).Label(id + "-status")
			case has && *props.Status.Source == protocol.KeySourceConfig:
				design.Tag(tr(props.Zh, "From config file", "来自配置文件"), design.TagToneInfo, p).Label(id + "-status")
			case has:
				txt := tr(props.Zh, "Configured", "已配置")
				if props.Status.Hint != nil && *props.Status.Hint != "" {
					txt += " · " + *props.Status.Hint
				}
				design.Tag(txt, design.TagToneOk, p).Label(id + "-status")
			default:
				design.Tag(tr(props.Zh, "Not set", "未设置"), design.TagToneNeutral, p).Label(id + "-status")
			}
		})
		if props.Hint != "" {
			caption(p, props.Hint, 12, 400, p.Muted)
		}
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center)).Children(func() {
			if props.Draft != nil {
				inp := design.TextField(props.Draft, props.Placeholder, p).
					Password(true).
					Label(id).
					Style(style.Grow(1), style.MinWidth(0), design.FontMono())
				if props.AutoFocus {
					inp.AutoFocus()
				}
			}
			if has && props.OnRemove != nil {
				txt := tr(props.Zh, "Remove", "移除")
				if props.Removing {
					txt = tr(props.Zh, "Keep", "保留")
				}
				design.ActionButton(txt, design.ButtonSecondary, p).
					Label(id + "-remove").
					OnClick(func() { props.OnRemove(!props.Removing) })
			}
		})
	})
}

// ReadinessCardProps configures the per-page "what works / what is missing" card.
type ReadinessCardProps struct {
	Zh                 bool
	Features           []protocol.Feature
	All                map[protocol.Feature]protocol.Readiness
	CollapseSameReason bool
	SelfTab            string // fix links that point at this tab are hidden
	OnFix              func(tab string, missing protocol.Missing)
}

// FeatureLabel returns the human label of a readiness feature.
func FeatureLabel(zh bool, f protocol.Feature) string {
	switch f {
	case protocol.FeatureOrchestrator:
		return tr(zh, "Orchestrator", "编排器")
	case protocol.FeatureImage:
		return tr(zh, "Image generation", "图像生成")
	case protocol.FeatureUnderstanding:
		return tr(zh, "Media understanding", "媒体理解")
	case protocol.FeatureSpeech:
		return tr(zh, "Speech", "语音合成")
	case protocol.FeatureSpeakers:
		return tr(zh, "Speakers", "说话人")
	case protocol.FeatureVoiceDesign:
		return tr(zh, "Voice design", "声音设计")
	case protocol.FeatureTranscription:
		return tr(zh, "Transcription", "语音转写")
	case protocol.FeatureLive:
		return tr(zh, "Live", "实时对话")
	case protocol.FeatureVision:
		return tr(zh, "Vision", "视觉")
	case protocol.FeatureCall:
		return tr(zh, "Voice call", "语音通话")
	default:
		return string(f)
	}
}

// MissingWords explains what is missing for a not-ready feature.
func MissingWords(zh bool, m protocol.Missing) string {
	switch m {
	case protocol.MissingDeepseekKey:
		return tr(zh, "a DeepSeek API key", "需要 DeepSeek API 密钥")
	case protocol.MissingMossAccount:
		return tr(zh, "a MOSS account", "需要 MOSS 账号")
	case protocol.MissingMossKey:
		return tr(zh, "a MOSS API key", "需要 MOSS API 密钥")
	case protocol.MissingMossOff:
		return tr(zh, "MOSS to be enabled", "需要启用 MOSS")
	case protocol.MissingBinding:
		return tr(zh, "a model binding", "需要绑定模型")
	default:
		return string(m)
	}
}

// FixTab maps a missing prerequisite to the Settings nav item that resolves it.
func FixTab(m protocol.Missing) string {
	if m == protocol.MissingBinding {
		return "models"
	}
	return "providers"
}

type readinessRow struct {
	key   string
	ready bool
	text  string
	tab   string
	miss  protocol.Missing
}

func buildReadinessRows(props ReadinessCardProps) []readinessRow {
	var rows []readinessRow
	readyText := func(names string) string {
		return tr(props.Zh, names+" ready", names+" 已就绪")
	}
	lacksText := func(names string, m protocol.Missing) string {
		return tr(props.Zh, names+" needs "+MissingWords(false, m), names+" "+MissingWords(true, m))
	}
	if props.CollapseSameReason {
		var readyNames []string
		order := []protocol.Missing{}
		lacking := map[protocol.Missing][]string{}
		for _, f := range props.Features {
			st, ok := props.All[f]
			if !ok {
				continue
			}
			if st.Ready {
				readyNames = append(readyNames, FeatureLabel(props.Zh, f))
				continue
			}
			m := protocol.MissingDeepseekKey
			if st.Missing != nil {
				m = *st.Missing
			}
			if _, seen := lacking[m]; !seen {
				order = append(order, m)
			}
			lacking[m] = append(lacking[m], FeatureLabel(props.Zh, f))
		}
		if len(readyNames) > 0 {
			rows = append(rows, readinessRow{key: "ready:" + strings.Join(readyNames, ","), ready: true, text: readyText(strings.Join(readyNames, ", "))})
		}
		for _, m := range order {
			rows = append(rows, readinessRow{key: "lacks:" + string(m), text: lacksText(strings.Join(lacking[m], ", "), m), tab: FixTab(m), miss: m})
		}
		return rows
	}
	for _, f := range props.Features {
		st, ok := props.All[f]
		if !ok {
			continue
		}
		name := FeatureLabel(props.Zh, f)
		if st.Ready {
			rows = append(rows, readinessRow{key: "ready:" + string(f), ready: true, text: readyText(name)})
			continue
		}
		m := protocol.MissingDeepseekKey
		if st.Missing != nil {
			m = *st.Missing
		}
		rows = append(rows, readinessRow{key: "lacks:" + string(f), text: lacksText(name, m), tab: FixTab(m), miss: m})
	}
	return rows
}

// ReadinessCard renders `readiness` with one `readiness-row-ready` / `readiness-row-lacking`
// row per feature (or per shared missing reason) and a `readiness-fix` jump link.
func ReadinessCard(p design.Palette, props ReadinessCardProps) {
	rows := buildReadinessRows(props)
	if len(rows) == 0 {
		return
	}
	myui.Column().
		Label("readiness").
		Style(
			style.Width(style.Percent(100)),
			style.Gap(6),
			style.Padding(10, 14, 10, 14),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Side),
		).
		Children(func() {
			for _, r := range rows {
				row := r
				lbl := "readiness-row-lacking"
				if row.ready {
					lbl = "readiness-row-ready"
				}
				myui.Row().Label(lbl).Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
					if row.ready {
						design.Icon("check", 14, p.Leaf)
					} else {
						design.Icon("warn", 14, p.Wheat)
					}
					caption(p, row.text, 13, 400, p.Ink)
					if !row.ready && row.tab != props.SelfTab && props.OnFix != nil {
						myui.ButtonBase().
							Label("readiness-fix").
							Style(style.Cursor(style.CursorPointer), style.PaddingX(4)).
							OnClick(func() { props.OnFix(row.tab, row.miss) }).
							Children(func() {
								caption(p, tr(props.Zh, "Fix", "去修复"), 12, design.FontWeightRegular, p.Link)
							})
					}
				})
			}
		})
}

// UnsavedSwitchDialogProps configures the guard shown when leaving a dirty panel.
type UnsavedSwitchDialogProps struct {
	Zh          bool
	Open        *myui.Signal[bool]
	TargetLabel string // destination panel name, shown in the body
	OnSave      func() // save, then switch
	OnDiscard   func() // drop edits, then switch
	OnStay      func() // close and stay
}

// UnsavedSwitchDialog renders the `settings-unsaved-switch` modal with save / discard / stay actions.
func UnsavedSwitchDialog(p design.Palette, props UnsavedSwitchDialogProps) {
	if props.Open == nil {
		return
	}
	call := func(fn func()) {
		props.Open.Set(false)
		if fn != nil {
			fn()
		}
	}
	body := tr(props.Zh, "This page has unsaved changes.", "当前页面有未保存的更改。")
	if props.TargetLabel != "" {
		body = tr(props.Zh, "Leave for \""+props.TargetLabel+"\" with unsaved changes?", "带着未保存的更改前往「"+props.TargetLabel+"」？")
	}
	design.Dialog(props.Open, design.DialogOptions{
		ID:         "settings-unsaved-switch",
		Title:      tr(props.Zh, "Unsaved changes", "未保存的更改"),
		CloseLabel: tr(props.Zh, "Stay", "留下"),
		Width:      420,
		OnClose:    nil,
		Body: func() {
			caption(p, body, 13, 400, p.Ink).Label("settings-unsaved-body")
		},
		Footer: func() {
			design.ActionButton(tr(props.Zh, "Stay", "留下"), design.ButtonSecondary, p).
				Label("settings-unsaved-stay").OnClick(func() { call(props.OnStay) })
			design.ActionButton(tr(props.Zh, "Discard", "放弃更改"), design.ButtonDanger, p).
				Label("settings-unsaved-discard").OnClick(func() { call(props.OnDiscard) })
			design.ActionButton(tr(props.Zh, "Save & switch", "保存并切换"), design.ButtonPrimary, p).
				Label("settings-unsaved-save").OnClick(func() { call(props.OnSave) })
		},
	}, p)
}

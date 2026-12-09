package settings

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// DefaultMonoFonts is the curated monospace preset order (also the fallback list).
var DefaultMonoFonts = []string{
	"Maple Mono NF CN",
	"JetBrainsMono Nerd Font",
	"JetBrains Maple Mono",
	"Sarasa Mono SC",
	"JetBrains Mono",
	"SF Mono",
	"Menlo",
	"IBM Plex Mono",
	"Fira Code",
	"Monaco",
}

// TerminalFontSizes are the selectable terminal font sizes (pt).
var TerminalFontSizes = []int{11, 12, 13, 14, 15, 16, 18, 20}

// UIScales are the selectable UI scale percentages.
var UIScales = []int{90, 100, 110, 125}

// MonoFontOption is one row in the searchable monospace font picker.
type MonoFontOption struct {
	Value     string
	Installed bool
}

// FontFamilyStack appends CJK and monospace fallbacks so every family renders Latin and Chinese cleanly.
func FontFamilyStack(family string) string {
	family = strings.TrimSpace(family)
	if family == "" {
		return "PingFang SC, Menlo, monospace"
	}
	return family + ", PingFang SC, Menlo, monospace"
}

// BuildMonoFontOptions puts genuinely installed fonts first (curated order, then alphabetical)
// followed by uninstalled preset fallbacks. Without a host font list only presets are returned.
func BuildMonoFontOptions(hostFonts []string, current string) []MonoFontOption {
	installed := map[string]bool{}
	var uniq []string
	for _, raw := range hostFonts {
		name := strings.TrimSpace(raw)
		if name != "" && !installed[name] {
			installed[name] = true
			uniq = append(uniq, name)
		}
	}
	current = strings.TrimSpace(current)
	if len(uniq) == 0 {
		presets := slices.Clone(DefaultMonoFonts)
		if current != "" && !slices.Contains(presets, current) {
			presets = append([]string{current}, presets...)
		}
		out := make([]MonoFontOption, 0, len(presets))
		for _, n := range presets {
			out = append(out, MonoFontOption{Value: n})
		}
		return out
	}
	seen := map[string]bool{}
	var out []MonoFontOption
	for _, n := range DefaultMonoFonts {
		if installed[n] && !seen[n] {
			seen[n] = true
			out = append(out, MonoFontOption{Value: n, Installed: true})
		}
	}
	var rest []string
	for _, n := range uniq {
		if !seen[n] {
			rest = append(rest, n)
		}
	}
	sort.Strings(rest)
	for _, n := range rest {
		seen[n] = true
		out = append(out, MonoFontOption{Value: n, Installed: true})
	}
	if current != "" && !seen[current] {
		seen[current] = true
		out = append(out, MonoFontOption{Value: current})
	}
	for _, n := range DefaultMonoFonts {
		if !seen[n] {
			seen[n] = true
			out = append(out, MonoFontOption{Value: n})
		}
	}
	return out
}

// FilterMonoFonts keeps options whose name contains query (case-insensitive, whitespace-insensitive).
func FilterMonoFonts(opts []MonoFontOption, query string) []MonoFontOption {
	q := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(query), " ", ""))
	if q == "" {
		return opts
	}
	var out []MonoFontOption
	for _, o := range opts {
		if strings.Contains(strings.ToLower(strings.ReplaceAll(o.Value, " ", "")), q) {
			out = append(out, o)
		}
	}
	return out
}

// MonoFontPicker renders the font row control: `mono-font-trigger` toggles an inline panel with
// `mono-font-search` and `mono-font-option-<family>` rows. Focusing an option (keyboard navigation) previews it live
// through props.PreviewFont (consumed by the specimen card) before it is chosen.
func MonoFontPicker(p design.Palette, props AppearancePanelProps) {
	if props.FontPickerOpen == nil {
		return
	}
	opts := BuildMonoFontOptions(props.InstalledFonts, props.MonoFont)
	hasHost := len(props.InstalledFonts) > 0
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
		myui.Dynamic(func() {
			cur := props.MonoFont
			if cur == "" {
				cur = DefaultMonoFonts[0]
			}
			myui.ButtonBase().
				Label("mono-font-trigger").
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Height(design.DefaultControlHeights.Input),
					style.PaddingX(10),
					style.Gap(8),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Radius(design.DefaultRadii.MD),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Hover(style.BorderColor(p.Faint)),
					style.FocusVisible(style.BorderColor(p.Focus)),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() { props.FontPickerOpen.Set(!props.FontPickerOpen.Peek()) }).
				Children(func() {
					myui.Text(cur).Style(
						style.Font(FontFamilyStack(cur)),
						style.FontSize(13),
						style.TextColor(p.Ink),
						style.SingleLine(true),
						style.Grow(1),
						style.MinWidth(0),
					)
					design.Icon("choose", 12, p.Muted)
				})
		})
		myui.Show(func() bool { return props.FontPickerOpen.Get() }, func() {
			myui.Column().
				Label("mono-font-panel").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(design.DefaultRadii.MD),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Background(p.Elevated),
				).
				Children(func() {
					if props.FontQuery != nil {
						myui.Box().Style(style.Padding(6)).Children(func() {
							design.SearchField(props.FontQuery, tr(props.Zh, "Search fonts", "搜索字体"), p).Label("mono-font-search")
						})
					}
					myui.Box().Style(style.Width(style.Percent(100)), style.Height(220)).Children(func() {
						design.ScrollContainer(p, func() {
							myui.Dynamic(func() {
								q := ""
								if props.FontQuery != nil {
									q = props.FontQuery.Get()
								}
								shown := FilterMonoFonts(opts, q)
								if len(shown) == 0 {
									caption(p, tr(props.Zh, "No matching font", "没有匹配的字体"), 12, 400, p.Muted).Label("mono-font-empty")
									return
								}
								for _, o := range shown {
									monoFontOptionRow(p, props, o, hasHost && !o.Installed)
								}
							})
						}).Style(style.Grow(1), style.MinHeight(0))
					})
				})
		})
	})
}

func monoFontOptionRow(p design.Palette, props AppearancePanelProps, o MonoFontOption, fallback bool) {
	selected := o.Value == props.MonoFont
	bg := style.Transparent
	if selected {
		bg = p.Selected
	}
	fg := p.Ink
	if fallback {
		fg = p.Muted
	}
	myui.ButtonBase().
		Label("mono-font-option-"+o.Value).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(30),
			style.PaddingX(10),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnFocus(func(in bool) {
			if props.PreviewFont == nil {
				return
			}
			if in {
				props.PreviewFont.Set(o.Value)
			} else if props.PreviewFont.Peek() == o.Value {
				props.PreviewFont.Set("")
			}
		}).
		OnClick(func() {
			if props.PreviewFont != nil {
				props.PreviewFont.Set("")
			}
			props.FontPickerOpen.Set(false)
			if props.OnSelectMonoFont != nil {
				props.OnSelectMonoFont(o.Value)
			}
		}).
		Children(func() {
			myui.Text(o.Value).Style(
				style.Font(FontFamilyStack(o.Value)),
				style.FontSize(13),
				style.TextColor(fg),
				style.SingleLine(true),
				style.Grow(1),
				style.MinWidth(0),
			)
			if fallback {
				design.PillBadge(tr(props.Zh, "Not installed", "未安装"), p)
			}
			if selected {
				design.Icon("check", 12, p.Accent)
			}
		})
}

// FontSpecimen renders `appearance-specimen`: a live UI text sample at the chosen scale and a
// monospace card (bilingual comment + the `0O1lI` confusables line) in the previewed or
// selected font at the terminal size.
func FontSpecimen(p design.Palette, props AppearancePanelProps) {
	scale := props.UIScale
	if scale <= 0 {
		scale = 100
	}
	term := props.TerminalFontSize
	if term <= 0 {
		term = 13
	}
	uiSize := float32(13*scale) / 100
	myui.Column().Label("appearance-specimen").Style(style.Width(style.Percent(100))).Children(func() {
		myui.Column().
			Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(4), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
			Children(func() {
				myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
					caption(p, tr(props.Zh, "Interface", "界面"), 11, 500, p.Faint)
					mono(p, strconv.Itoa(scale)+"% · "+strconv.FormatFloat(float64(uiSize), 'f', -1, 32)+"pt", 11, p.Muted).Label("specimen-ui-meta")
				})
				myui.Text(tr(props.Zh, "The quick brown fox jumps over the lazy dog. 1234567890", "敏捷的棕色狐狸跳过了懒狗。1234567890")).
					Label("specimen-ui-text").
					Style(style.Font(design.DefaultTypography.Sans), style.FontSize(uiSize), style.TextColor(p.Ink))
			})
		myui.Column().
			Style(style.Width(style.Percent(100)), style.Padding(12, 16, 12, 16), style.Gap(6), style.Background(p.Side)).
			Children(func() {
				myui.Dynamic(func() {
					font := props.MonoFont
					if props.PreviewFont != nil && props.PreviewFont.Get() != "" {
						font = props.PreviewFont.Get()
					}
					if font == "" {
						font = "Menlo"
					}
					fam := FontFamilyStack(font)
					sz := float32(term)
					myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
						caption(p, tr(props.Zh, "Code", "代码"), 11, 500, p.Faint)
						mono(p, font+" · "+strconv.Itoa(term)+"pt", 11, p.Muted).Label("specimen-code-meta")
					})
					myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.Padding(10, 12, 10, 12),
							style.Gap(2),
							style.Radius(design.DefaultRadii.MD),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							specimenLine("// 中英文等宽对齐：连字与易混淆字符", fam, sz, p.Muted, "specimen-code-comment")
							specimenLine("const check = (x: number) => x !== 0O1lI;", fam, sz, p.Ink, "specimen-code-line")
							specimenLine(`const font = "`+font+`"; // `+strconv.Itoa(term)+"pt", fam, sz, p.Accent, "specimen-code-meta-line")
						})
				})
			})
	})
}

func specimenLine(text, family string, size float32, c style.Color, label string) {
	myui.Text(text).Label(label).Style(style.Font(family), style.FontSize(size), style.TextColor(c))
}

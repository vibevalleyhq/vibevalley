package genui

import (
	"fmt"
	"math"
	"strings"

	mymd "github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/charts"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	genuikit "vibevalley.dev/vibevalley/pkg/genui"
)

// Props configures GenUI rendering on mygo/ui.
type Props struct {
	Spec           string
	Streaming      bool
	ExternalState  map[string]genuikit.StateValue
	Session        *Session
	Width          float32
	OnAction       func(ActionEvent)
	RenderMarkdown func(p design.Palette, source string, width float32)
}

// Render connects pkg/genui's incremental JSONL runtime to native mygo/ui GPU widgets,
// rendering all 19 ResolvedNodeKind variants.
func Render(p design.Palette, props Props) myui.Element {
	sess := props.Session
	if sess == nil {
		sess = NewSession()
	}
	width := props.Width
	if width <= 0 {
		width = 600
	}

	return myui.Column().Style(style.Width(width)).Children(func() {
		myui.Dynamic(func() {
			if sess.rev != nil {
				_ = sess.rev.Get()
			}
			sess.Sync(props.Spec, props.Streaming, props.ExternalState)
			resolved := sess.Resolve()
			firstErr := ""
			if len(sess.errors) > 0 {
				firstErr = sess.errors[0]
			}

			if resolved.Root == nil {
				if firstErr != "" {
					renderFallback(p, props.Spec, firstErr, width)
					return
				}
				if props.Streaming {
					myui.Column().Style(
						style.Width(width),
						style.Padding(12),
						style.Radius(design.DefaultRadii.LG),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).Children(func() {
						design.Text("…", design.RoleMuted, p)
					})
					return
				}
				renderFallback(p, props.Spec, "GenUI specification contains no root node", width)
				return
			}

			updater := func(key string, val genuikit.StateValue) {
				if ev, ok := sess.SetState(key, val); ok && props.OnAction != nil {
					props.OnAction(ev)
				}
			}

			myui.Column().Style(
				style.Width(width),
				style.Gap(12),
				style.Padding(14),
				style.Radius(design.DefaultRadii.LG),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).Children(func() {
				if resolved.Title != nil || resolved.Subtitle != nil {
					myui.Column().Style(style.Gap(2)).Children(func() {
						if resolved.Title != nil && *resolved.Title != "" {
							design.Text(*resolved.Title, design.RoleTitle, p, style.FontSize(15))
						}
						if resolved.Subtitle != nil && *resolved.Subtitle != "" {
							design.Text(*resolved.Subtitle, design.RoleMuted, p)
						}
					})
				}

				innerW := max(float32(120), width-28)
				renderNode(p, *resolved.Root, updater, props.RenderMarkdown, innerW)

				if firstErr != "" {
					design.Text(firstErr, design.RoleCaption, p, style.TextColor(p.Berry))
				}

				if len(resolved.Diagnostics) > 0 {
					limit := min(len(resolved.Diagnostics), 3)
					parts := make([]string, limit)
					for i := range limit {
						d := resolved.Diagnostics[i]
						parts[i] = fmt.Sprintf("%s.%s: %s", d.NodeID, d.Field, d.Error.Error())
					}
					design.Text(strings.Join(parts, "; "), design.RoleCaption, p, style.TextColor(p.WarnInk))
				}
			})
		})
	})
}

func renderFallback(p design.Palette, spec, errMsg string, width float32) myui.Element {
	return myui.Column().Style(style.Width(width), style.Gap(4)).Children(func() {
		widgets.CodeBlock(p, widgets.CodeBlockOptions{
			Language:        "json",
			Code:            spec,
			ShowLineNumbers: false,
		})
		design.Text(errMsg, design.RoleMuted, p, style.TextColor(p.Berry))
	})
}

func renderNode(
	p design.Palette,
	node genuikit.ResolvedNode,
	updater func(key string, val genuikit.StateValue),
	renderMD func(p design.Palette, source string, width float32),
	width float32,
) {
	k := node.Kind
	switch k.Kind {
	case genuikit.KindStack:
		renderGenuiStack(p, k, updater, renderMD, width)
	case genuikit.KindGrid:
		renderGenuiGrid(p, k, updater, renderMD, width)
	case genuikit.KindCard:
		renderGenuiCard(p, k, updater, renderMD, width)
	case genuikit.KindTabs:
		renderGenuiTabs(p, k, updater, renderMD, width)
	case genuikit.KindDivider:
		design.LabeledDivider(optStrVal(k.LabelOpt), p)
	case genuikit.KindText:
		design.Text(k.ValueText, design.RoleBody, p, style.FontSize(textSizePt(k.Size)), style.TextColor(toneColor(k.Tone, p)))
	case genuikit.KindMarkdown:
		renderGenuiMarkdown(p, k.Text, renderMD, width)
	case genuikit.KindMetric:
		design.MetricCard(design.MetricCardOptions{Label: k.Label, Value: k.ValueText, Delta: optStrVal(k.Delta)}, p)
	case genuikit.KindBadge:
		renderGenuiBadge(p, k)
	case genuikit.KindProgress:
		design.ProgressCard(optStrVal(k.LabelOpt), k.Ratio, p)
	case genuikit.KindCallout:
		design.CalloutCard(mapCalloutTone(k.CalloutKind), optStrVal(k.Title), k.Body, p)
	case genuikit.KindTable:
		renderGenuiTable(p, k)
	case genuikit.KindSlider:
		renderGenuiSlider(p, k, updater)
	case genuikit.KindSwitch:
		renderGenuiSwitch(k, updater)
	case genuikit.KindSelect:
		renderGenuiSelect(p, k, updater)
	case genuikit.KindChart:
		renderGenuiChart(p, k, width)
	case genuikit.KindDiagram:
		charts.DiagramCard(p, k.Source, width, nil)
	case genuikit.KindCanvas:
		charts.CanvasCard(p, k.Data, width)
	case genuikit.KindCodeBlock:
		widgets.CodeBlock(p, widgets.CodeBlockOptions{Language: optStrVal(k.Language), Code: k.Code, ShowLineNumbers: true})
	}
}

func optStrVal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func renderGenuiStack(
	p design.Palette,
	k genuikit.ResolvedNodeKind,
	updater func(key string, val genuikit.StateValue),
	renderMD func(p design.Palette, source string, width float32),
	width float32,
) {
	gap := max(k.Gap, 0)
	align := styleAlign(k.Align)
	renderKids := func() {
		for _, ch := range k.Children {
			renderNode(p, ch, updater, renderMD, width)
		}
	}
	if k.Direction == genuikit.StackHorizontal {
		myui.Row().Style(style.Gap(gap), style.Wrap(true), style.Align(align)).Children(renderKids)
		return
	}
	myui.Column().Style(style.Gap(gap), style.Align(align)).Children(renderKids)
}

func renderGenuiGrid(
	p design.Palette,
	k genuikit.ResolvedNodeKind,
	updater func(key string, val genuikit.StateValue),
	renderMD func(p design.Palette, source string, width float32),
	width float32,
) {
	cols := max(1, int(k.Columns))
	gap := max(k.Gap, 0)
	colW := max(float32(80), (width-gap*float32(cols-1))/float32(cols))
	myui.Column().Style(style.Gap(gap)).Children(func() {
		for i := 0; i < len(k.Children); i += cols {
			chunk := k.Children[i:min(i+cols, len(k.Children))]
			renderGenuiGridRow(p, chunk, cols, gap, colW, updater, renderMD)
		}
	})
}

func renderGenuiGridRow(
	p design.Palette,
	chunk []genuikit.ResolvedNode,
	cols int,
	gap, colW float32,
	updater func(key string, val genuikit.StateValue),
	renderMD func(p design.Palette, source string, width float32),
) {
	myui.Row().Style(style.Gap(gap)).Children(func() {
		for _, ch := range chunk {
			child := ch
			myui.Column().Style(style.Grow(1)).Children(func() {
				renderNode(p, child, updater, renderMD, colW)
			})
		}
		for range cols - len(chunk) {
			myui.Box().Style(style.Grow(1))
		}
	})
}

func renderGenuiCard(
	p design.Palette,
	k genuikit.ResolvedNodeKind,
	updater func(key string, val genuikit.StateValue),
	renderMD func(p design.Palette, source string, width float32),
	width float32,
) {
	innerW := max(float32(100), width-24)
	design.CardBox(optStrVal(k.Title), optStrVal(k.Subtitle), p, func() {
		for _, ch := range k.Children {
			renderNode(p, ch, updater, renderMD, innerW)
		}
	})
}

func renderGenuiTabs(
	p design.Palette,
	k genuikit.ResolvedNodeKind,
	updater func(key string, val genuikit.StateValue),
	renderMD func(p design.Palette, source string, width float32),
	width float32,
) {
	choices, active, activeID := resolveGenuiTabs(k)
	bindKey := k.Bind
	design.PillTabs(choices, activeID, func(tabID string) {
		updater(bindKey, genuikit.TextValue(tabID))
	}, p, func() {
		if active == nil {
			return
		}
		myui.Column().Style(style.Gap(8)).Children(func() {
			for _, ch := range active.Children {
				renderNode(p, ch, updater, renderMD, width)
			}
		})
	})
}

func resolveGenuiTabs(k genuikit.ResolvedNodeKind) ([]design.PillChoice, *genuikit.ResolvedTab, string) {
	choices := make([]design.PillChoice, len(k.Tabs))
	activeID := k.ActiveTab
	var active *genuikit.ResolvedTab
	for i, tab := range k.Tabs {
		choices[i] = design.PillChoice{ID: tab.ID, Label: tab.Label}
		if active == nil && (tab.Active || tab.ID == k.ActiveTab) {
			active = &k.Tabs[i]
			activeID = tab.ID
		}
	}
	if active == nil && len(k.Tabs) > 0 {
		active = &k.Tabs[0]
		activeID = active.ID
	}
	return choices, active, activeID
}

func renderGenuiMarkdown(p design.Palette, text string, renderMD func(p design.Palette, source string, width float32), width float32) {
	if renderMD != nil {
		renderMD(p, text, width)
		return
	}
	mymd.View(text, widgets.PapertrailsMarkdownOptions(p))
}

func renderGenuiBadge(p design.Palette, k genuikit.ResolvedNodeKind) {
	bg, fg := badgeColors(k.Tone, p)
	myui.Box().Style(
		style.PaddingX(8),
		style.PaddingY(2),
		style.Radius(999),
		style.Background(bg),
	).Children(func() {
		design.Text(k.Label, design.RoleCaption, p, style.TextColor(fg), style.NoWrap(true))
	})
}

func renderGenuiTable(p design.Palette, k genuikit.ResolvedNodeKind) {
	cols := make([]design.TableColumn, len(k.TableColumns))
	for i, c := range k.TableColumns {
		cols[i] = design.TableColumn{Label: c.Label, Align: textAlign(c.Align)}
	}
	rows := make([][]string, len(k.TableRows))
	for i, r := range k.TableRows {
		rows[i] = r.Cells
	}
	design.DataTable(cols, rows, p)
}

func renderGenuiSlider(p design.Palette, k genuikit.ResolvedNodeKind, updater func(key string, val genuikit.StateValue)) {
	step := k.Step
	if step <= 0 || math.IsInf(step, 0) || math.IsNaN(step) {
		step = 1
	}
	cur, lo, hi := k.NumValue, k.Min, k.Max
	displayVal := widgets.FormatCleanNumber(cur)
	if unit := optStrVal(k.Unit); unit != "" {
		displayVal += " " + unit
	}
	bindKey := k.Bind
	decVal := snapClamped(cur-step, lo, hi, step)
	incVal := snapClamped(cur+step, lo, hi, step)

	myui.Column().Style(style.Gap(4)).Children(func() {
		myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			design.Text(k.Label, design.RoleBody, p, style.FontSize(12.5))
			myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				design.CompactIconButton("minus", "Decrease", design.CompactToneDefault, p).Label("-").OnClick(func() {
					updater(bindKey, genuikit.MustNumberValue(decVal))
				})
				design.Text(displayVal, design.RoleMuted, p, style.NoWrap(true))
				design.CompactIconButton("add", "Increase", design.CompactToneDefault, p).Label("+").OnClick(func() {
					updater(bindKey, genuikit.MustNumberValue(incVal))
				})
			})
		})
		sig := myui.NewSignal(cur)
		myui.StepSlider(sig, lo, hi, step).Label(k.Label).OnChange(func() {
			updater(bindKey, genuikit.MustNumberValue(sig.Get()))
		})
	})
}

func renderGenuiSwitch(k genuikit.ResolvedNodeKind, updater func(key string, val genuikit.StateValue)) {
	sig := myui.NewSignal(k.Checked)
	bindKey := k.Bind
	design.SwitchControl(sig, k.Label).OnChange(func() {
		updater(bindKey, genuikit.BoolValue(sig.Get()))
	})
}

func renderGenuiSelect(p design.Palette, k genuikit.ResolvedNodeKind, updater func(key string, val genuikit.StateValue)) {
	choices := make([]design.PillChoice, len(k.Options))
	for i, o := range k.Options {
		choices[i] = design.PillChoice{ID: o.Value, Label: o.Label}
	}
	bindKey := k.Bind
	design.PillSelect(k.Label, choices, k.Selected, func(val string) {
		updater(bindKey, genuikit.TextValue(val))
	}, p)
}

func renderGenuiChart(p design.Palette, k genuikit.ResolvedNodeKind, width float32) {
	if k.Chart == nil {
		return
	}
	specJSON, gerr := k.Chart.ToChartSpecJSON()
	if gerr != nil {
		design.Text(gerr.Error(), design.RoleMuted, p, style.TextColor(p.Berry))
		return
	}
	charts.RenderChartJSONCard(p, specJSON, optStrVal(k.Chart.Title), width)
}

func styleAlign(a genuikit.Align) style.Alignment {
	switch a {
	case genuikit.AlignCenter:
		return style.Center
	case genuikit.AlignEnd:
		return style.End
	case genuikit.AlignStretch:
		return style.Stretch
	default:
		return style.Start
	}
}

func textAlign(a genuikit.TextAlign) style.Alignment {
	switch a {
	case genuikit.TextAlignCenter:
		return style.Center
	case genuikit.TextAlignRight:
		return style.End
	default:
		return style.Start
	}
}

func textSizePt(s genuikit.TextSize) float32 {
	switch s {
	case genuikit.TextXs:
		return 11.0
	case genuikit.TextSm:
		return 12.5
	case genuikit.TextLg:
		return 16.0
	case genuikit.TextXl:
		return 20.0
	default:
		return 14.0
	}
}

func toneColor(t genuikit.Tone, p design.Palette) style.Color {
	switch t {
	case genuikit.ToneMuted:
		return p.Muted
	case genuikit.ToneAccent:
		return p.Accent
	case genuikit.TonePositive:
		return p.OkInk
	case genuikit.ToneWarning:
		return p.WarnInk
	case genuikit.ToneDanger:
		return p.Berry
	default:
		return p.Ink
	}
}

func badgeColors(t genuikit.Tone, p design.Palette) (bg, fg style.Color) {
	switch t {
	case genuikit.ToneMuted:
		return p.Hover, p.Muted
	case genuikit.ToneAccent:
		return p.OkSoft, p.Accent
	case genuikit.TonePositive:
		return p.OkSoft, p.OkInk
	case genuikit.ToneWarning:
		return p.WarnSoft, p.WarnInk
	case genuikit.ToneDanger:
		return p.BadSoft, p.Berry
	default:
		return p.Selected, p.Ink
	}
}

func mapCalloutTone(k genuikit.CalloutKind) design.CalloutTone {
	switch k {
	case genuikit.CalloutTip:
		return design.CalloutTip
	case genuikit.CalloutWarning:
		return design.CalloutWarning
	case genuikit.CalloutDanger:
		return design.CalloutDanger
	case genuikit.CalloutSuccess:
		return design.CalloutSuccess
	default:
		return design.CalloutInfo
	}
}

func snapClamped(candidate, lo, hi, step float64) float64 {
	clamped := clampFloat64(candidate, lo, hi)
	if step <= 0 || math.IsInf(step, 0) || math.IsNaN(step) {
		return clamped
	}
	steps := math.Round((clamped - lo) / step)
	snapped := clampFloat64(lo+steps*step, lo, hi)
	return math.Round(snapped*1e6) / 1e6
}

func clampFloat64(v, lo, hi float64) float64 {
	if math.IsNaN(v) || v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

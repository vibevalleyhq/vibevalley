package widget

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	mymd "github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/charts"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// Props configures widget rendering and interaction callbacks.
type Props struct {
	WidgetID       string
	Title          string
	Source         string
	PropsJSON      string
	InitialState   map[string]json.RawMessage
	ContextJSON    string
	StateKey       string
	Height         float32
	Width          float32
	TaskMode       bool
	Limits         *Limits
	Session        *Session
	OnStateChange  func(StateEvent)
	OnAction       func(ActionEvent)
	RenderMarkdown func(p design.Palette, source string, width float32)
}

// Render renders a sandboxed interactive JS widget natively onto mygo/ui GPU widgets
// with a warm Papertrails fault boundary on timeout, OOM, syntax, security, or runtime errors.
func Render(p design.Palette, props Props) myui.Element {
	sess := props.Session
	if sess == nil {
		sess = NewSession(props.InitialState)
	}
	limits := DefaultLimits()
	if props.TaskMode {
		limits = TaskModeLimits()
	}
	if props.Limits != nil {
		limits = *props.Limits
	}
	width := props.Width
	if width <= 0 {
		width = 560
	}

	ctxInfo := BuildContext(props.PropsJSON, props.ContextJSON, p.Dark, design.MotionDisabled())

	attrs := []style.Attr{style.Gap(8), style.Width(width)}
	if props.Height > 0 {
		attrs = append(attrs, style.MinHeight(props.Height))
	}

	return myui.Column().Style(attrs...).Children(func() {
		myui.Dynamic(func() {
			if sess.rev != nil {
				_ = sess.rev.Get()
			}
			outcome, fault := sess.Eval(context.Background(), props.Source, ctxInfo, limits)
			if fault != nil {
				renderFaultBoundary(p, fault, props, sess)
				return
			}
			dispatch := func(handlerID string, val json.RawMessage) {
				next, changed, dfault := sess.Dispatch(context.Background(), props.Source, ctxInfo, handlerID, val, limits)
				if dfault != nil {
					sess.bumpRev()
					return
				}
				snapJSON := sess.StateJSON()
				if changed && props.OnStateChange != nil {
					patchBytes, _ := json.Marshal(next.StateOps)
					props.OnStateChange(StateEvent{
						WidgetID:  props.WidgetID,
						StateJSON: snapJSON,
						PatchJSON: string(patchBytes),
					})
				}
				if props.OnAction != nil {
					for _, act := range next.Actions {
						props.OnAction(ActionEvent{
							Action:    act.Action,
							Payload:   DecodeActionPayload(act.Payload),
							StateJSON: snapJSON,
						})
					}
				}
			}
			renderNode(p, outcome.Tree, sess, dispatch, props.RenderMarkdown, width)
		})
	})
}

func renderFaultBoundary(p design.Palette, fault *Fault, props Props, sess *Session) {
	headline := strings.TrimSpace(props.Title)
	if headline == "" {
		headline = "Widget"
	}
	detailMsg := fault.Message
	switch fault.Kind {
	case FaultTimeout:
		detailMsg = locales.WebNoteWidgetTimeoutError()
	case FaultOutOfMemory:
		detailMsg = locales.WebNoteWidgetOomError()
	case FaultEmptySource:
		detailMsg = locales.WebNoteWidgetEmptySource()
	}
	headerTitle := fmt.Sprintf("%s · %s", locales.WebNoteWidgetFaultTitle(), headline)
	resetLabel := locales.WebNoteWidgetResetState()
	fixLabel := locales.WebNoteWidgetAskAgentFix()

	myui.Column().Style(
		style.Gap(8),
		style.Padding(12),
		style.Radius(design.DefaultRadii.LG),
		style.Background(p.BadSoft),
		style.BorderWidth(1),
		style.BorderColor(p.Berry),
	).Children(func() {
		myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				design.Icon("warn", 14, p.Berry)
				design.Text(headerTitle, design.RoleHeading, p, style.TextColor(p.Berry))
			})
			myui.Box().Style(
				style.PaddingX(8),
				style.PaddingY(2),
				style.Radius(999),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(p.Berry),
			).Children(func() {
				design.Text(fault.Kind.BadgeLabel(), design.RoleCode, p,
					style.FontSize(10.5),
					style.TextColor(p.Berry),
					style.NoWrap(true),
				)
			})
		})

		design.Text(detailMsg, design.RoleBody, p, style.FontSize(12))

		if loc := fault.LocationHint(); loc != "" {
			design.Text(fmt.Sprintf("%s — %s", loc, fault.Message), design.RoleCode, p,
				style.FontSize(11),
				style.TextColor(p.Muted),
			)
		}

		myui.Row().Style(style.Gap(8)).Children(func() {
			design.PillButton(resetLabel, p.Page, p.Line, p.Ink, func() {
				sess.ResetState()
				if props.OnStateChange != nil {
					props.OnStateChange(StateEvent{
						WidgetID:  props.WidgetID,
						StateJSON: "{}",
						PatchJSON: "[]",
					})
				}
				if props.OnAction != nil {
					props.OnAction(ActionEvent{
						Action:    "resetState",
						StateJSON: "{}",
					})
				}
			})
			design.PillButton(fixLabel, p.OkSoft, p.Accent, p.OkInk, func() {
				if props.OnAction != nil {
					props.OnAction(ActionEvent{
						Action: "askAgentFix",
						Payload: ActionPayload{
							Kind:    string(fault.Kind),
							Message: fault.Message,
							Line:    fault.Line,
							Column:  fault.Column,
							Source:  props.Source,
						},
						StateJSON: sess.StateJSON(),
					})
				}
			})
		})
	})
}

type nodeRenderCtx struct {
	p        design.Palette
	sess     *Session
	dispatch func(handlerID string, val json.RawMessage)
	renderMD func(p design.Palette, source string, width float32)
}

func renderNode(
	p design.Palette,
	node Node,
	sess *Session,
	dispatch func(handlerID string, val json.RawMessage),
	renderMD func(p design.Palette, source string, width float32),
	width float32,
) {
	rc := nodeRenderCtx{p: p, sess: sess, dispatch: dispatch, renderMD: renderMD}
	renderNodeWithCtx(rc, node, width)
}

var leafNodeRenderers = map[string]func(rc nodeRenderCtx, node Node, width float32){
	"button":   func(rc nodeRenderCtx, node Node, _ float32) { renderButtonNode(rc, node) },
	"slider":   func(rc nodeRenderCtx, node Node, _ float32) { renderSliderNode(rc, node) },
	"switch":   func(rc nodeRenderCtx, node Node, _ float32) { renderSwitchNode(rc, node) },
	"select":   func(rc nodeRenderCtx, node Node, _ float32) { renderSelectNode(rc, node) },
	"input":    func(rc nodeRenderCtx, node Node, _ float32) { renderInputNode(rc, node) },
	"table":    func(rc nodeRenderCtx, node Node, _ float32) { renderTableNode(rc.p, node) },
	"canvas2D": func(rc nodeRenderCtx, node Node, width float32) { renderVectorNode(rc.p, node, width, true) },
	"svg":      func(rc nodeRenderCtx, node Node, width float32) { renderVectorNode(rc.p, node, width, false) },
	"markdown": renderMarkdownNode,
	"chart":    func(rc nodeRenderCtx, node Node, width float32) { charts.RenderChartJSONCard(rc.p, string(node.Spec), node.Title, width) },
	"diagram":  func(rc nodeRenderCtx, node Node, width float32) { renderDiagramNode(rc.p, node, width) },
	"code": func(rc nodeRenderCtx, node Node, _ float32) {
		widgets.CodeBlock(rc.p, widgets.CodeBlockOptions{
			Language:        node.Language,
			Code:            node.Code,
			ShowLineNumbers: false,
		})
	},
	"metric": func(rc nodeRenderCtx, node Node, _ float32) {
		design.MetricCard(design.MetricCardOptions{
			Label:         node.Label,
			Value:         node.ValueString(),
			Delta:         node.Delta,
			ValueColor:    toneColor(node.Tone, rc.p),
			HasValueColor: true,
		}, rc.p)
	},
	"badge":    func(rc nodeRenderCtx, node Node, _ float32) { renderBadgeNode(rc.p, node) },
	"text":     func(rc nodeRenderCtx, node Node, _ float32) { renderTextNode(rc.p, node) },
	"divider":  func(rc nodeRenderCtx, node Node, _ float32) { design.LabeledDivider(node.Label, rc.p) },
	"progress": func(rc nodeRenderCtx, node Node, _ float32) { design.ProgressCard(node.Label, node.ValueFloat64(), rc.p) },
}

func renderNodeWithCtx(rc nodeRenderCtx, node Node, width float32) {
	switch node.Kind {
	case "row":
		renderRowNode(rc, node, resolveNodeGap(node), width)
	case "col":
		renderColNode(rc, node, resolveNodeGap(node), width)
	case "grid":
		renderGridNode(rc, node, resolveNodeGap(node), width)
	case "card":
		renderCardNode(rc, node, width)
	case "tabs":
		renderTabsNode(rc, node, width)
	default:
		if fn, ok := leafNodeRenderers[node.Kind]; ok {
			fn(rc, node, width)
		}
	}
}

func resolveNodeGap(node Node) float32 {
	if node.Gap != nil && *node.Gap >= 0 {
		return *node.Gap
	}
	return 8
}

func renderRowNode(rc nodeRenderCtx, node Node, gap, width float32) {
	attrs := []style.Attr{style.Gap(gap), style.Align(styleAlign(node.Align))}
	if node.Wrap == nil || *node.Wrap {
		attrs = append(attrs, style.Wrap(true))
	}
	myui.Row().Style(attrs...).Children(func() {
		for _, ch := range node.Children {
			renderNodeWithCtx(rc, ch, width)
		}
	})
}

func renderColNode(rc nodeRenderCtx, node Node, gap, width float32) {
	myui.Column().Style(style.Gap(gap), style.Align(styleAlign(node.Align))).Children(func() {
		for _, ch := range node.Children {
			renderNodeWithCtx(rc, ch, width)
		}
	})
}

func renderGridNode(rc nodeRenderCtx, node Node, gap, width float32) {
	cols := max(1, node.Columns)
	if node.Columns == 0 {
		cols = 2
	}
	colW := max(float32(80), (width-gap*float32(cols-1))/float32(cols))
	myui.Column().Style(style.Gap(gap)).Children(func() {
		for i := 0; i < len(node.Children); i += cols {
			chunk := node.Children[i:min(i+cols, len(node.Children))]
			renderGridRow(rc, chunk, cols, gap, colW)
		}
	})
}

func renderGridRow(rc nodeRenderCtx, chunk []Node, cols int, gap, colW float32) {
	myui.Row().Style(style.Gap(gap)).Children(func() {
		for _, ch := range chunk {
			child := ch
			myui.Column().Style(style.Grow(1)).Children(func() {
				renderNodeWithCtx(rc, child, colW)
			})
		}
		for range cols - len(chunk) {
			myui.Box().Style(style.Grow(1))
		}
	})
}

func renderCardNode(rc nodeRenderCtx, node Node, width float32) {
	innerW := max(float32(120), width-24)
	design.CardBox(node.Title, node.Subtitle, rc.p, func() {
		for _, ch := range node.Children {
			renderNodeWithCtx(rc, ch, innerW)
		}
	})
}

func resolveTabsSelection(node Node, sess *Session) ([]design.PillChoice, map[string]TabItem, *TabItem, string) {
	activeID := node.Active
	if activeID == "" {
		activeID = sess.activeTab
	}
	if activeID == "" && len(node.Tabs) > 0 {
		activeID = node.Tabs[0].ID
	}
	choices := make([]design.PillChoice, len(node.Tabs))
	var activeTab *TabItem
	tabByID := make(map[string]TabItem, len(node.Tabs))
	for i, tab := range node.Tabs {
		choices[i] = design.PillChoice{ID: tab.ID, Label: tab.Label}
		tabByID[tab.ID] = tab
		if activeTab == nil && tab.ID == activeID {
			activeTab = &node.Tabs[i]
		}
	}
	if activeTab == nil && len(node.Tabs) > 0 {
		activeTab = &node.Tabs[0]
		activeID = activeTab.ID
	}
	return choices, tabByID, activeTab, activeID
}

func renderTabsNode(rc nodeRenderCtx, node Node, width float32) {
	choices, tabByID, activeTab, activeID := resolveTabsSelection(node, rc.sess)
	design.PillTabs(choices, activeID, func(tabID string) {
		rc.sess.activeTab = tabID
		rc.sess.bumpRev()
		if t, ok := tabByID[tabID]; ok && t.OnSelect != "" {
			raw, _ := json.Marshal(tabID)
			rc.dispatch(t.OnSelect, raw)
		}
	}, rc.p, func() {
		if activeTab == nil {
			return
		}
		myui.Column().Style(style.Gap(8)).Children(func() {
			for _, ch := range activeTab.Children {
				renderNodeWithCtx(rc, ch, width)
			}
		})
	})
}

func renderButtonNode(rc nodeRenderCtx, node Node) {
	bg, border, fg := buttonColors(node.Tone, rc.p)
	attrs := []style.Attr{
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.PaddingX(10),
		style.PaddingY(5),
		style.Radius(design.DefaultRadii.MD),
		style.Background(bg),
		style.BorderWidth(1),
		style.BorderColor(border),
	}
	if node.Disabled {
		attrs = append(attrs, style.Opacity(0.5))
	} else {
		attrs = append(attrs, style.Cursor(style.CursorPointer))
	}
	el := myui.ButtonBase().Style(attrs...).Label(node.Label)
	if node.Disabled {
		el = el.AccessDisabled(true)
	} else if node.OnPress != "" {
		hid := node.OnPress
		el = el.OnClick(func() {
			rc.dispatch(hid, nil)
		})
	}
	el.Children(func() {
		design.Text(node.Label, design.RoleBody, rc.p, style.FontSize(12), style.TextColor(fg), style.NoWrap(true))
	})
}

func sliderBounds(node Node) (lo, hi, step float64) {
	lo, hi, step = 0.0, 100.0, 1.0
	if node.Min != nil {
		lo = *node.Min
	}
	if node.Max != nil {
		hi = *node.Max
	}
	if node.Step != nil && *node.Step > 0 && !math.IsInf(*node.Step, 0) {
		step = *node.Step
	}
	return lo, hi, step
}

func renderSliderNode(rc nodeRenderCtx, node Node) {
	curVal := node.ValueFloat64()
	lo, hi, step := sliderBounds(node)
	readout := widgets.FormatCleanNumber(curVal)
	if node.Unit != "" {
		readout += " " + node.Unit
	}
	myui.Column().Style(style.Gap(4)).Children(func() {
		myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			design.Text(node.Label, design.RoleBody, rc.p, style.FontSize(12))
			design.Text(readout, design.RoleCode, rc.p, style.FontSize(11.5), style.TextColor(rc.p.Muted), style.NoWrap(true))
		})
		sig := myui.NewSignal(curVal)
		sl := myui.StepSlider(sig, lo, hi, step).Label(node.Label)
		if node.OnChange != "" {
			hid := node.OnChange
			sl.OnChange(func() {
				raw, _ := json.Marshal(sig.Get())
				rc.dispatch(hid, raw)
			})
		}
	})
}

func renderSwitchNode(rc nodeRenderCtx, node Node) {
	sig := myui.NewSignal(node.Checked)
	sw := design.SwitchControl(sig, node.Label)
	if node.OnChange != "" {
		hid := node.OnChange
		sw.OnChange(func() {
			raw, _ := json.Marshal(sig.Get())
			rc.dispatch(hid, raw)
		})
	}
}

func renderSelectNode(rc nodeRenderCtx, node Node) {
	choices := make([]design.PillChoice, len(node.Options))
	for i, opt := range node.Options {
		choices[i] = design.PillChoice{ID: opt.Value, Label: opt.Label}
	}
	design.PillSelect(node.Label, choices, node.Selected, func(val string) {
		if node.OnChange != "" {
			raw, _ := json.Marshal(val)
			rc.dispatch(node.OnChange, raw)
		}
	}, rc.p)
}

func renderInputNode(rc nodeRenderCtx, node Node) {
	draftKey := node.Label + ":" + node.OnChange + ":" + node.OnSubmit
	sig := rc.sess.inputSignal(draftKey, node.ValueString())
	myui.Column().Style(style.Gap(4)).Children(func() {
		if node.Label != "" {
			design.Text(node.Label, design.RoleMuted, rc.p)
		}
		inp := design.TextField(sig, node.Placeholder, rc.p)
		if node.Label != "" {
			inp.Label(node.Label)
		}
		bindInputHandlers(inp, sig, node.OnChange, node.OnSubmit, rc.dispatch)
	})
}

func bindInputHandlers(inp *myui.TextInputElement, sig *myui.Signal[string], onChange, onSubmit string, dispatch func(string, json.RawMessage)) {
	if onChange != "" {
		inp.OnChange(func() {
			raw, _ := json.Marshal(sig.Get())
			dispatch(onChange, raw)
		})
	}
	if onSubmit != "" {
		inp.OnSubmit(func() {
			raw, _ := json.Marshal(sig.Get())
			dispatch(onSubmit, raw)
		})
	}
}

func renderTableNode(p design.Palette, node Node) {
	cols := make([]design.TableColumn, len(node.TableColumns))
	for i, c := range node.TableColumns {
		cols[i] = design.TableColumn{Label: c.Label, Align: tableAlign(c.Align)}
	}
	design.DataTable(cols, node.Rows, p)
}

func renderVectorNode(p design.Palette, node Node, width float32, isCanvas bool) {
	w, h := float32(320), float32(140)
	if node.Width != nil && *node.Width > 1 {
		w = *node.Width
	}
	if node.Height != nil && *node.Height > 1 {
		h = *node.Height
	}
	svg := node.Markup
	label := "SVG"
	if isCanvas {
		label = "Canvas2D"
		if svg == "" {
			svg = CompileCanvas2DSVG(w, h, node.Commands, design.DefaultTypography.Sans)
		}
	}
	widgets.SVGCard(p, svg, min(w, width), h, label)
}

func renderMarkdownNode(rc nodeRenderCtx, node Node, width float32) {
	if rc.renderMD != nil {
		rc.renderMD(rc.p, node.Text, width)
		return
	}
	mymd.View(node.Text, widgets.PapertrailsMarkdownOptions(rc.p))
}

func renderDiagramNode(p design.Palette, node Node, width float32) {
	maxW := width
	if node.MaxWidth != nil && *node.MaxWidth > 0 && *node.MaxWidth < maxW {
		maxW = *node.MaxWidth
	}
	charts.DiagramCard(p, node.Source, maxW, nil)
}

func renderBadgeNode(p design.Palette, node Node) {
	bg, _, fg := buttonColors(node.Tone, p)
	myui.Box().Style(
		style.PaddingX(8),
		style.PaddingY(2),
		style.Radius(999),
		style.Background(bg),
	).Children(func() {
		design.Text(node.Label, design.RoleCaption, p, style.TextColor(fg), style.NoWrap(true))
	})
}

func renderTextNode(p design.Palette, node Node) {
	role := design.RoleBody
	if node.Mono {
		role = design.RoleCode
	}
	design.Text(node.ValueString(), role, p,
		style.FontSize(node.Size.Pt()),
		style.TextColor(toneColor(node.Tone, p)),
	)
}

func styleAlign(a Align) style.Alignment {
	switch a {
	case AlignCenter:
		return style.Center
	case AlignEnd:
		return style.End
	case AlignStretch:
		return style.Stretch
	default:
		return style.Start
	}
}

func tableAlign(a TextAlign) style.Alignment {
	switch a {
	case TextAlignCenter:
		return style.Center
	case TextAlignRight:
		return style.End
	default:
		return style.Start
	}
}

func toneColor(t Tone, p design.Palette) style.Color {
	switch t {
	case ToneMuted:
		return p.Muted
	case ToneAccent:
		return p.Accent
	case TonePositive:
		return p.OkInk
	case ToneWarning:
		return p.WarnInk
	case ToneDanger:
		return p.Berry
	default:
		return p.Ink
	}
}

func buttonColors(t Tone, p design.Palette) (bg, border, fg style.Color) {
	switch t {
	case ToneAccent:
		return p.Accent, p.Accent, p.Page
	case TonePositive:
		return p.OkSoft, p.Accent, p.OkInk
	case ToneWarning:
		return p.WarnSoft, p.Wheat, p.WarnInk
	case ToneDanger:
		return p.BadSoft, p.Berry, p.Berry
	case ToneMuted:
		return p.Hover, p.Line, p.Muted
	default:
		return p.Page, p.Line, p.Ink
	}
}

package blockeditor

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymd "github.com/egoist/mygo/ui/markdown"
	"vibevalley.dev/vibevalley/gui/components/charts"
	"vibevalley.dev/vibevalley/gui/design"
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

func renderNode(
	p design.Palette,
	node Node,
	sess *Session,
	dispatch func(handlerID string, val json.RawMessage),
	renderMD func(p design.Palette, source string, width float32),
	width float32,
) {
	gap := float32(8)
	if node.Gap != nil && *node.Gap >= 0 {
		gap = *node.Gap
	}

	switch node.Kind {
	case "row":
		attrs := []style.Attr{style.Gap(gap), style.Align(styleAlign(node.Align))}
		if node.Wrap == nil || *node.Wrap {
			attrs = append(attrs, style.Wrap(true))
		}
		myui.Row().Style(attrs...).Children(func() {
			for _, ch := range node.Children {
				renderNode(p, ch, sess, dispatch, renderMD, width)
			}
		})

	case "col":
		myui.Column().Style(style.Gap(gap), style.Align(styleAlign(node.Align))).Children(func() {
			for _, ch := range node.Children {
				renderNode(p, ch, sess, dispatch, renderMD, width)
			}
		})

	case "grid":
		cols := max(1, node.Columns)
		if node.Columns == 0 {
			cols = 2
		}
		colW := max(float32(80), (width-gap*float32(cols-1))/float32(cols))
		myui.Column().Style(style.Gap(gap)).Children(func() {
			for i := 0; i < len(node.Children); i += cols {
				end := min(i+cols, len(node.Children))
				chunk := node.Children[i:end]
				myui.Row().Style(style.Gap(gap)).Children(func() {
					for _, ch := range chunk {
						child := ch
						myui.Column().Style(style.Grow(1)).Children(func() {
							renderNode(p, child, sess, dispatch, renderMD, colW)
						})
					}
					for k := len(chunk); k < cols; k++ {
						myui.Box().Style(style.Grow(1))
					}
				})
			}
		})

	case "card":
		innerW := max(float32(120), width-24)
		design.Card(p, func() {
			if node.Title != "" {
				design.SectionTitle(p, node.Title, node.Subtitle).Style(style.Grow(0))
			} else if node.Subtitle != "" {
				design.Text(node.Subtitle, design.RoleMuted, p)
			}
			for _, ch := range node.Children {
				renderNode(p, ch, sess, dispatch, renderMD, innerW)
			}
		}).Style(style.Gap(8), style.Padding(12), style.Background(p.Side))

	case "tabs":
		activeID := node.Active
		if activeID == "" {
			activeID = sess.activeTab
		}
		items := make([]design.TabItem, len(node.Tabs))
		activeIdx := 0
		for i, tab := range node.Tabs {
			items[i] = design.TabItem{ID: tab.ID, Label: tab.Label}
			if tab.ID == activeID {
				activeIdx = i
			}
		}
		sel := myui.NewSignal(activeIdx)
		myui.Column().Style(style.Gap(8)).Children(func() {
			design.Tabs(sel, items, design.TabVariantPill, p).OnChange(func() {
				idx := sel.Peek()
				if idx < 0 || idx >= len(node.Tabs) {
					return
				}
				t := node.Tabs[idx]
				sess.activeTab = t.ID
				sess.bumpRev()
				if t.OnSelect != "" {
					raw, _ := json.Marshal(t.ID)
					dispatch(t.OnSelect, raw)
				}
			})
			design.Divider(p)
			if activeIdx < len(node.Tabs) {
				myui.Column().Style(style.Gap(8)).Children(func() {
					for _, ch := range node.Tabs[activeIdx].Children {
						renderNode(p, ch, sess, dispatch, renderMD, width)
					}
				})
			}
		})

	case "button":
		bg, border, fg := buttonColors(node.Tone, p)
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
				dispatch(hid, nil)
			})
		}
		el.Children(func() {
			design.Text(node.Label, design.RoleBody, p, style.FontSize(12), style.TextColor(fg), style.NoWrap(true))
		})

	case "slider":
		curVal := node.ValueFloat64()
		lo := 0.0
		if node.Min != nil {
			lo = *node.Min
		}
		hi := 100.0
		if node.Max != nil {
			hi = *node.Max
		}
		step := 1.0
		if node.Step != nil && *node.Step > 0 && !math.IsInf(*node.Step, 0) {
			step = *node.Step
		}
		readout := design.FormatCleanNumber(curVal)
		if node.Unit != "" {
			readout += " " + node.Unit
		}
		myui.Column().Style(style.Gap(4)).Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Text(node.Label, design.RoleBody, p, style.FontSize(12))
				design.Text(readout, design.RoleCode, p, style.FontSize(11.5), style.TextColor(p.Muted), style.NoWrap(true))
			})
			sig := myui.NewSignal(curVal)
			sl := myui.StepSlider(sig, lo, hi, step).Label(node.Label)
			if node.OnChange != "" {
				hid := node.OnChange
				sl.OnChange(func() {
					raw, _ := json.Marshal(sig.Get())
					dispatch(hid, raw)
				})
			}
		})

	case "switch":
		sig := myui.NewSignal(node.Checked)
		myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			sw := design.Switch(sig, node.Label, p)
			if node.OnChange != "" {
				hid := node.OnChange
				sw.OnChange(func() {
					raw, _ := json.Marshal(sig.Get())
					dispatch(hid, raw)
				})
			}
			if node.Label != "" {
				design.Text(node.Label, design.RoleBody, p)
			}
		})

	case "select":
		choices := make([]design.PillChoice, len(node.Options))
		for i, opt := range node.Options {
			choices[i] = design.PillChoice{ID: opt.Value, Label: opt.Label}
		}
		design.PillSelect(node.Label, choices, node.Selected, func(val string) {
			if node.OnChange != "" {
				raw, _ := json.Marshal(val)
				dispatch(node.OnChange, raw)
			}
		}, p)

	case "input":
		draftKey := node.Label + ":" + node.OnChange + ":" + node.OnSubmit
		sig := sess.inputSignal(draftKey, node.ValueString())
		myui.Column().Style(style.Gap(4)).Children(func() {
			if node.Label != "" {
				design.Text(node.Label, design.RoleMuted, p)
			}
			inp := design.TextField(sig, node.Placeholder, p)
			if node.Label != "" {
				inp.Label(node.Label)
			}
			if node.OnChange != "" {
				hid := node.OnChange
				inp.OnChange(func() {
					raw, _ := json.Marshal(sig.Get())
					dispatch(hid, raw)
				})
			}
			if node.OnSubmit != "" {
				hid := node.OnSubmit
				inp.OnSubmit(func() {
					raw, _ := json.Marshal(sig.Get())
					dispatch(hid, raw)
				})
			}
		})

	case "table":
		cols := make([]design.TableColumn, len(node.TableColumns))
		for i, c := range node.TableColumns {
			cols[i] = design.TableColumn{Label: c.Label, Align: tableAlign(c.Align)}
		}
		design.DataTable(cols, node.Rows, p)

	case "canvas2D":
		w, h := float32(320), float32(140)
		if node.Width != nil && *node.Width > 1 {
			w = *node.Width
		}
		if node.Height != nil && *node.Height > 1 {
			h = *node.Height
		}
		svg := node.Markup
		if svg == "" {
			svg = CompileCanvas2DSVG(w, h, node.Commands, design.DefaultTypography.Sans)
		}
		design.SVGCard(p, svg, min(w, width), h, "Canvas2D")

	case "svg":
		w, h := float32(320), float32(140)
		if node.Width != nil && *node.Width > 1 {
			w = *node.Width
		}
		if node.Height != nil && *node.Height > 1 {
			h = *node.Height
		}
		design.SVGCard(p, node.Markup, min(w, width), h, "SVG")

	case "markdown":
		if renderMD != nil {
			renderMD(p, node.Text, width)
		} else {
			mymd.View(node.Text, design.PapertrailsMarkdownOptions(p))
		}

	case "chart":
		charts.JSONChartCard(string(node.Spec), node.Title, 220, p)

	case "diagram":
		maxW := width
		if node.MaxWidth != nil && *node.MaxWidth > 0 && *node.MaxWidth < maxW {
			maxW = *node.MaxWidth
		}
		design.DiagramCard(p, node.Source, maxW, nil)

	case "code":
		design.CodeBlock(p, design.CodeBlockOptions{
			Language:        node.Language,
			Code:            node.Code,
			ShowLineNumbers: false,
		})

	case "metric":
		design.MetricCard(design.MetricCardOptions{
			Label:         node.Label,
			Value:         node.ValueString(),
			Delta:         node.Delta,
			ValueColor:    toneColor(node.Tone, p),
			HasValueColor: true,
		}, p)

	case "badge":
		bg, _, fg := buttonColors(node.Tone, p)
		myui.Box().Style(
			style.PaddingX(8),
			style.PaddingY(2),
			style.Radius(999),
			style.Background(bg),
		).Children(func() {
			design.Text(node.Label, design.RoleCaption, p, style.TextColor(fg), style.NoWrap(true))
		})

	case "text":
		role := design.RoleBody
		if node.Mono {
			role = design.RoleCode
		}
		design.Text(node.ValueString(), role, p,
			style.FontSize(node.Size.Pt()),
			style.TextColor(toneColor(node.Tone, p)),
		)

	case "divider":
		design.LabeledDivider(node.Label, p)

	case "progress":
		design.ProgressCard(node.Label, node.ValueFloat64(), p)
	}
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

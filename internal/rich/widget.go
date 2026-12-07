package rich

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/chart"
	"vibevalley.dev/vibevalley/kit/pele"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

// VvWidgetSession retains collaborative widget state, active tab, and fault boundary state across frames.
type VvWidgetSession struct {
	state       map[string]json.RawMessage
	lastSource  string
	activeFault *WidgetFault
	activeTab   string
	inputDrafts map[string]*myui.Signal[string]
	lastOutcome *WidgetEvalOutcome
	rev         *myui.Signal[uint64]
}

// NewWidgetSession constructs a VvWidgetSession initialized with optional state entries.
func NewWidgetSession(initial map[string]json.RawMessage) *VvWidgetSession {
	st := make(map[string]json.RawMessage, len(initial))
	maps.Copy(st, initial)
	return &VvWidgetSession{
		state:       st,
		inputDrafts: make(map[string]*myui.Signal[string]),
		rev:         myui.NewSignal[uint64](0),
	}
}

func (s *VvWidgetSession) bumpRev() {
	if s.rev != nil {
		s.rev.Set(s.rev.Get() + 1)
	}
}

// StateSnapshot returns a copy of the current widget state map.
func (s *VvWidgetSession) StateSnapshot() map[string]json.RawMessage {
	cp := make(map[string]json.RawMessage, len(s.state))
	maps.Copy(cp, s.state)
	return cp
}

// StateJSON returns the serialized JSON object of s's current state.
func (s *VvWidgetSession) StateJSON() string {
	return string(marshalStateMap(s.state))
}

// ActiveFault returns the current fault boundary error, if any.
func (s *VvWidgetSession) ActiveFault() *WidgetFault {
	return s.activeFault
}

// ResetState clears widget state and clears any active fault.
func (s *VvWidgetSession) ResetState() {
	s.state = make(map[string]json.RawMessage)
	s.activeFault = nil
	s.lastOutcome = nil
	s.bumpRev()
}

// Eval renders source against the session's current state.
func (s *VvWidgetSession) Eval(ctx context.Context, source string, ctxInfo WidgetContextInfo, limits WidgetLimits) (*WidgetEvalOutcome, *WidgetFault) {
	if source != s.lastSource {
		s.lastSource = source
		s.activeFault = nil
	}
	if s.activeFault != nil {
		return nil, s.activeFault
	}
	outcome, fault := EvalWidgetRender(ctx, source, s.state, ctxInfo, limits)
	if fault != nil {
		s.activeFault = fault
		return nil, fault
	}
	s.lastOutcome = outcome
	return outcome, nil
}

// Dispatch invokes handlerID with eventValue, mutates session state, and returns the updated outcome.
func (s *VvWidgetSession) Dispatch(
	ctx context.Context,
	source string,
	ctxInfo WidgetContextInfo,
	handlerID string,
	eventValue json.RawMessage,
	limits WidgetLimits,
) (*WidgetEvalOutcome, bool, *WidgetFault) {
	prevJSON := s.StateJSON()
	outcome, fault := EvalWidgetWithEvent(ctx, source, s.state, ctxInfo, handlerID, eventValue, limits)
	if fault != nil {
		s.activeFault = fault
		return nil, false, fault
	}
	s.activeFault = nil
	s.lastOutcome = outcome
	nextJSON := string(marshalStateMap(outcome.State))
	changed := len(outcome.StateOps) > 0 || nextJSON != prevJSON
	if changed {
		s.state = make(map[string]json.RawMessage, len(outcome.State))
		maps.Copy(s.state, outcome.State)
	}
	for _, act := range outcome.Actions {
		if act.Action == "resetState" && !changed {
			s.state = make(map[string]json.RawMessage)
		}
	}
	s.bumpRev()
	return outcome, changed, nil
}

func (s *VvWidgetSession) inputSignal(key, initial string) *myui.Signal[string] {
	if sig, ok := s.inputDrafts[key]; ok {
		return sig
	}
	sig := myui.NewSignal(initial)
	s.inputDrafts[key] = sig
	return sig
}

// VvWidgetProps configures VvWidget rendering and interaction callbacks.
type VvWidgetProps struct {
	WidgetID      string
	Title         string
	Source        string
	PropsJSON     string
	InitialState  map[string]json.RawMessage
	ContextJSON   string
	StateKey      string
	Height        float32
	Width         float32
	TaskMode      bool
	Limits        *WidgetLimits
	Session       *VvWidgetSession
	I18n          *VvI18n
	OnStateChange func(VvWidgetStateEvent)
	OnAction      func(VvWidgetActionEvent)
}

// VvWidget renders a sandboxed interactive JS widget natively onto mygo/ui GPU widgets
// with a warm Papertrails fault boundary on timeout, OOM, syntax, security, or runtime errors.
func VvWidget(p components.Palette, props VvWidgetProps) myui.Element {
	sess := props.Session
	if sess == nil {
		sess = NewWidgetSession(props.InitialState)
	}
	limits := DefaultWidgetLimits()
	if props.TaskMode {
		limits = TaskModeWidgetLimits()
	}
	if props.Limits != nil {
		limits = *props.Limits
	}
	tr := props.I18n
	if tr == nil {
		tr = defaultI18n
	}
	width := props.Width
	if width <= 0 {
		width = 560
	}

	ctxInfo := BuildWidgetContext(props.PropsJSON, props.ContextJSON, p.Dark, components.MotionDisabled())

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
				renderWidgetFaultBoundary(p, fault, props, sess, tr)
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
					props.OnStateChange(VvWidgetStateEvent{
						WidgetID:  props.WidgetID,
						StateJSON: snapJSON,
						PatchJSON: string(patchBytes),
					})
				}
				if props.OnAction != nil {
					for _, act := range next.Actions {
						props.OnAction(VvWidgetActionEvent{
							Action:    act.Action,
							Payload:   DecodeWidgetActionPayload(act.Payload),
							StateJSON: snapJSON,
						})
					}
				}
			}
			renderWidgetNode(p, outcome.Tree, sess, dispatch, width)
		})
	})
}

func renderWidgetFaultBoundary(
	p components.Palette,
	fault *WidgetFault,
	props VvWidgetProps,
	sess *VvWidgetSession,
	tr *VvI18n,
) {
	headline := strings.TrimSpace(props.Title)
	if headline == "" {
		headline = "Widget"
	}
	detailMsg := fault.Message
	switch fault.Kind {
	case FaultTimeout:
		detailMsg = tr.T("web.note.widget.timeoutError")
	case FaultOutOfMemory:
		detailMsg = tr.T("web.note.widget.oomError")
	case FaultEmptySource:
		detailMsg = tr.T("web.note.widget.emptySource")
	}
	headerTitle := fmt.Sprintf("%s · %s", tr.T("web.note.widget.faultTitle"), headline)
	resetLabel := tr.T("web.note.widget.resetState")
	fixLabel := tr.T("web.note.widget.askAgentFix")

	myui.Column().Style(
		style.Gap(8),
		style.Padding(12),
		style.Radius(8),
		style.Background(p.BadSoft),
		style.BorderWidth(1),
		style.BorderColor(p.Berry),
	).Children(func() {
		myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				components.Icon("warn", 14, p.Berry)
				myui.Text(headerTitle).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(600),
					style.TextColor(p.Berry),
				)
			})
			myui.Box().Style(
				style.PaddingX(8),
				style.PaddingY(2),
				style.Radius(999),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(p.Berry),
			).Children(func() {
				myui.Text(fault.Kind.BadgeLabel()).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(10.5),
					style.TextColor(p.Berry),
					style.NoWrap(true),
				)
			})
		})

		myui.Text(detailMsg).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12),
			style.TextColor(p.Ink),
		)

		if loc := fault.LocationHint(); loc != "" {
			myui.Text(fmt.Sprintf("%s — %s", loc, fault.Message)).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(11),
				style.TextColor(p.Muted),
			)
		}

		myui.Row().Style(style.Gap(8)).Children(func() {
			widgetPillButton(resetLabel, p.Page, p.Line, p.Ink, func() {
				sess.ResetState()
				if props.OnStateChange != nil {
					props.OnStateChange(VvWidgetStateEvent{
						WidgetID:  props.WidgetID,
						StateJSON: "{}",
						PatchJSON: "[]",
					})
				}
				if props.OnAction != nil {
					props.OnAction(VvWidgetActionEvent{
						Action:    "resetState",
						StateJSON: "{}",
					})
				}
			})
			widgetPillButton(fixLabel, p.OkSoft, p.Accent, p.OkInk, func() {
				if props.OnAction != nil {
					props.OnAction(VvWidgetActionEvent{
						Action: "askAgentFix",
						Payload: VvWidgetActionPayload{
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

func renderWidgetNode(
	p components.Palette,
	node WidgetNode,
	sess *VvWidgetSession,
	dispatch func(handlerID string, val json.RawMessage),
	width float32,
) {
	gap := float32(8)
	if node.Gap != nil && *node.Gap >= 0 {
		gap = *node.Gap
	}

	switch node.Kind {
	case "row":
		attrs := []style.Attr{style.Gap(gap), style.Align(widgetStyleAlign(node.Align))}
		if node.Wrap == nil || *node.Wrap {
			attrs = append(attrs, style.Wrap(true))
		}
		myui.Row().Style(attrs...).Children(func() {
			for _, ch := range node.Children {
				renderWidgetNode(p, ch, sess, dispatch, width)
			}
		})

	case "col":
		myui.Column().Style(style.Gap(gap), style.Align(widgetStyleAlign(node.Align))).Children(func() {
			for _, ch := range node.Children {
				renderWidgetNode(p, ch, sess, dispatch, width)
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
							renderWidgetNode(p, child, sess, dispatch, colW)
						})
					}
					for k := len(chunk); k < cols; k++ {
						myui.Box().Style(style.Grow(1))
					}
				})
			}
		})

	case "card":
		myui.Column().Style(
			style.Gap(8),
			style.Padding(12),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			if node.Title != "" || node.Subtitle != "" {
				myui.Column().Style(style.Gap(2)).Children(func() {
					if node.Title != "" {
						myui.Text(node.Title).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13.5),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
					}
					if node.Subtitle != "" {
						myui.Text(node.Subtitle).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.TextColor(p.Muted),
						)
					}
				})
			}
			innerW := max(float32(120), width-24)
			for _, ch := range node.Children {
				renderWidgetNode(p, ch, sess, dispatch, innerW)
			}
		})

	case "tabs":
		activeID := node.Active
		if activeID == "" {
			activeID = sess.activeTab
		}
		if activeID == "" && len(node.Tabs) > 0 {
			activeID = node.Tabs[0].ID
		}
		myui.Column().Style(style.Gap(8)).Children(func() {
			myui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
				for _, tab := range node.Tabs {
					t := tab
					isActive := t.ID == activeID
					bg, border, fg := p.Page, p.Line, p.Muted
					if isActive {
						bg, border, fg = p.Selected, p.Accent, p.Ink
					}
					widgetPillButton(t.Label, bg, border, fg, func() {
						sess.activeTab = t.ID
						sess.bumpRev()
						if t.OnSelect != "" {
							raw, _ := json.Marshal(t.ID)
							dispatch(t.OnSelect, raw)
						}
					})
				}
			})
			components.Divider(p)
			var activeTab *WidgetTabItem
			for i := range node.Tabs {
				if node.Tabs[i].ID == activeID {
					activeTab = &node.Tabs[i]
					break
				}
			}
			if activeTab == nil && len(node.Tabs) > 0 {
				activeTab = &node.Tabs[0]
			}
			if activeTab != nil {
				myui.Column().Style(style.Gap(8)).Children(func() {
					for _, ch := range activeTab.Children {
						renderWidgetNode(p, ch, sess, dispatch, width)
					}
				})
			}
		})

	case "button":
		bg, border, fg := widgetButtonColors(node.Tone, p)
		attrs := []style.Attr{
			style.Direction(style.Horizontal),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.PaddingX(10),
			style.PaddingY(5),
			style.Radius(6),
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
			myui.Text(node.Label).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(fg),
				style.NoWrap(true),
			)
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
		readout := formatCleanNumber(curVal)
		if node.Unit != "" {
			readout += " " + node.Unit
		}
		myui.Column().Style(style.Gap(4)).Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(node.Label).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Ink),
				)
				myui.Text(readout).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(11.5),
					style.TextColor(p.Muted),
					style.NoWrap(true),
				)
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
		sw := myui.Switch(sig, node.Label)
		if node.OnChange != "" {
			hid := node.OnChange
			sw.OnChange(func() {
				raw, _ := json.Marshal(sig.Get())
				dispatch(hid, raw)
			})
		}

	case "select":
		myui.Column().Style(style.Gap(6)).Children(func() {
			if node.Label != "" {
				myui.Text(node.Label).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			}
			myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
				for _, opt := range node.Options {
					o := opt
					selected := o.Value == node.Selected
					bg, border, fg := p.Page, p.Line, p.Muted
					if selected {
						bg, border, fg = p.Selected, p.Accent, p.Ink
					}
					widgetPillButton(o.Label, bg, border, fg, func() {
						if node.OnChange != "" {
							raw, _ := json.Marshal(o.Value)
							dispatch(node.OnChange, raw)
						}
					})
				}
			})
		})

	case "input":
		draftKey := node.Label + ":" + node.OnChange + ":" + node.OnSubmit
		sig := sess.inputSignal(draftKey, node.ValueString())
		myui.Column().Style(style.Gap(4)).Children(func() {
			if node.Label != "" {
				myui.Text(node.Label).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Muted),
				)
			}
			inp := components.TextField(sig, node.Placeholder, p)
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
		myui.Column().Style(
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(6),
			style.Overflow(style.Clip),
		).Children(func() {
			if len(node.TableColumns) > 0 {
				myui.Row().Style(style.Background(p.Side), style.PaddingX(8), style.PaddingY(6), style.Gap(8)).Children(func() {
					for _, col := range node.TableColumns {
						myui.Text(col.Label).Style(
							style.Grow(1),
							style.TextAlign(widgetTableAlign(col.Align)),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
					}
				})
			}
			for rIdx, row := range node.Rows {
				components.Divider(p)
				rowAttrs := []style.Attr{style.PaddingX(8), style.PaddingY(5), style.Gap(8)}
				if rIdx%2 == 1 {
					rowAttrs = append(rowAttrs, style.Background(p.Hover))
				}
				myui.Row().Style(rowAttrs...).Children(func() {
					for cIdx, cell := range row {
						align := style.Start
						if cIdx < len(node.TableColumns) {
							align = widgetTableAlign(node.TableColumns[cIdx].Align)
						}
						myui.Text(cell).Style(
							style.Grow(1),
							style.TextAlign(align),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Ink),
						)
					}
				})
			}
		})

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
			svg = CompileCanvas2DSVG(w, h, node.Commands, components.DefaultTypography.Sans)
		}
		renderSVGCard(p, svg, min(w, width), h, "Canvas2D")

	case "svg":
		w, h := float32(320), float32(140)
		if node.Width != nil && *node.Width > 1 {
			w = *node.Width
		}
		if node.Height != nil && *node.Height > 1 {
			h = *node.Height
		}
		renderSVGCard(p, node.Markup, min(w, width), h, "SVG")

	case "markdown":
		RenderMarkdown(p, VvMarkdownProps{
			Source:      node.Text,
			Size:        MarkdownSizeSm,
			AllowGenUI:  false,
			AllowWidget: false,
			Width:       width,
		})

	case "chart":
		renderChartBlock(p, string(node.Spec), node.Title, width)

	case "diagram":
		maxW := width
		if node.MaxWidth != nil && *node.MaxWidth > 0 && *node.MaxWidth < maxW {
			maxW = *node.MaxWidth
		}
		renderDiagramBlock(p, node.Source, maxW, nil)

	case "code":
		widgets.CodeBlock(p, widgets.CodeBlockOptions{
			Language:        node.Language,
			Code:            node.Code,
			ShowLineNumbers: false,
		})

	case "metric":
		myui.Column().Style(
			style.Gap(4),
			style.Padding(10),
			style.Radius(6),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.Text(node.Label).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11.5),
				style.TextColor(p.Muted),
			)
			myui.Text(node.ValueString()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(18),
				style.FontWeight(600),
				style.TextColor(widgetToneColor(node.Tone, p)),
			)
			if node.Delta != "" {
				myui.Text(node.Delta).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Accent),
				)
			}
		})

	case "badge":
		bg, _, fg := widgetButtonColors(node.Tone, p)
		myui.Box().Style(
			style.PaddingX(8),
			style.PaddingY(2),
			style.Radius(999),
			style.Background(bg),
		).Children(func() {
			myui.Text(node.Label).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(500),
				style.TextColor(fg),
				style.NoWrap(true),
			)
		})

	case "text":
		fontFamily := components.DefaultTypography.Sans
		if node.Mono {
			fontFamily = components.DefaultTypography.Mono
		}
		myui.Text(node.ValueString()).Style(
			style.Font(fontFamily),
			style.FontSize(node.Size.Pt()),
			style.TextColor(widgetToneColor(node.Tone, p)),
		)

	case "divider":
		myui.Row().Style(style.Gap(8), style.Align(style.Center), style.MarginY(4)).Children(func() {
			myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
			if node.Label != "" {
				myui.Text(node.Label).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
				myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
			}
		})

	case "progress":
		ratio := clampFloat64(node.ValueFloat64(), 0, 1)
		pct := fmt.Sprintf("%d%%", int(math.Round(ratio*100)))
		myui.Column().Style(
			style.Gap(6),
			style.Padding(10),
			style.Radius(6),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(node.Label).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.TextColor(p.Muted),
				)
				myui.Text(pct).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.FontWeight(500),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
			})
			myui.Box().Style(
				style.Height(6),
				style.Width(style.Percent(100)),
				style.Radius(999),
				style.Background(p.Line),
				style.Overflow(style.Clip),
			).Children(func() {
				myui.Box().Style(
					style.Height(6),
					style.Width(style.Percent(float32(ratio*100))),
					style.Radius(999),
					style.Background(p.Accent),
				)
			})
		})
	}
}

func widgetPillButton(label string, bg, border, fg style.Color, onClick func()) myui.Element {
	el := myui.ButtonBase().Style(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.PaddingX(10),
		style.PaddingY(4),
		style.Radius(6),
		style.Background(bg),
		style.BorderWidth(1),
		style.BorderColor(border),
		style.Cursor(style.CursorPointer),
	).Label(label)
	if onClick != nil {
		el = el.OnClick(onClick)
	}
	return el.Children(func() {
		myui.Text(label).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12),
			style.FontWeight(500),
			style.TextColor(fg),
			style.NoWrap(true),
		)
	})
}

func widgetStyleAlign(a WidgetAlign) style.Alignment {
	switch a {
	case WidgetAlignCenter:
		return style.Center
	case WidgetAlignEnd:
		return style.End
	case WidgetAlignStretch:
		return style.Stretch
	default:
		return style.Start
	}
}

func widgetTableAlign(a WidgetTextAlign) style.Alignment {
	switch a {
	case WidgetTextAlignCenter:
		return style.Center
	case WidgetTextAlignRight:
		return style.End
	default:
		return style.Start
	}
}

func widgetToneColor(t WidgetTone, p components.Palette) style.Color {
	switch t {
	case WidgetToneMuted:
		return p.Muted
	case WidgetToneAccent:
		return p.Accent
	case WidgetTonePositive:
		return p.OkInk
	case WidgetToneWarning:
		return p.WarnInk
	case WidgetToneDanger:
		return p.Berry
	default:
		return p.Ink
	}
}

func widgetButtonColors(t WidgetTone, p components.Palette) (bg, border, fg style.Color) {
	switch t {
	case WidgetToneMuted:
		return p.Side, p.Line, p.Muted
	case WidgetToneAccent, WidgetTonePositive:
		return p.OkSoft, p.Accent, p.OkInk
	case WidgetToneWarning:
		return p.Side, p.Wheat, p.WarnInk
	case WidgetToneDanger:
		return p.BadSoft, p.Berry, p.Berry
	default:
		return p.Page, p.Line, p.Ink
	}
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

func renderSVGCard(p components.Palette, svgMarkup string, width, height float32, fallbackLabel string) {
	w := max(width, 60)
	h := max(height, 40)
	if parsed, err := myui.ParseSVG([]byte(svgMarkup)); err == nil && parsed != nil {
		myui.Box().Style(
			style.Radius(6),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Background(p.Page),
			style.Padding(4),
		).Children(func() {
			myui.Image(parsed).Style(style.Width(w), style.Height(h))
		})
		return
	}
	myui.Box().Style(
		style.PaddingX(10),
		style.PaddingY(8),
		style.Radius(6),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Background(p.Side),
	).Children(func() {
		myui.Text(fallbackLabel).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12),
			style.TextColor(p.Muted),
		)
	})
}

func renderChartBlock(p components.Palette, specJSON string, title string, width float32) {
	opts := chart.LightRenderOptions()
	if p.Dark {
		opts = chart.DarkRenderOptions()
	}
	rendered, err := chart.RenderJSON(specJSON, &opts)
	if err != nil || rendered == nil || rendered.SVG == "" {
		msg := "Chart render error"
		if err != nil {
			msg = err.Error()
		}
		myui.Column().Style(style.Gap(4)).Children(func() {
			myui.Text(msg).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.TextColor(p.Berry),
			)
		})
		return
	}
	w := float32(rendered.Width)
	h := float32(rendered.Height)
	if w <= 0 {
		w = width
	}
	if h <= 0 {
		h = 220
	}
	if w > width && width > 60 {
		scale := width / w
		w = width
		h *= scale
	}
	myui.Column().Style(style.Gap(4)).Children(func() {
		if title != "" {
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(600),
				style.TextColor(p.Ink),
			)
		}
		renderSVGCard(p, rendered.SVG, w, h, "Chart")
	})
}

func renderDiagramBlock(p components.Palette, source string, width float32, onPress func(source string)) {
	mode := pele.ThemeModeLight()
	if p.Dark {
		mode = pele.ThemeModeDark()
	}
	maxW := float64(max(width, 160))
	res, perr := pele.Render(source, pele.RenderOptions{
		ThemeMode: mode,
		MaxWidth:  &maxW,
	})
	if perr != nil || res == nil || res.SVG == "" {
		msg := "Diagram render error"
		if perr != nil {
			msg = perr.Message
		}
		myui.Text(msg).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12),
			style.TextColor(p.Berry),
		)
		return
	}
	w := float32(res.Width)
	h := float32(res.Height)
	if w <= 0 {
		w = width
	}
	if h <= 0 {
		h = 180
	}
	if w > width && width > 60 {
		scale := width / w
		w = width
		h *= scale
	}
	attrs := []style.Attr{
		style.Radius(6),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Background(p.Page),
		style.Padding(6),
	}
	if onPress != nil {
		attrs = append(attrs, style.Cursor(style.CursorPointer))
	}
	box := myui.Box().Style(attrs...)
	if onPress != nil {
		src := source
		box = box.OnClick(func() {
			onPress(src)
		})
	}
	box.Children(func() {
		if parsed, err := myui.ParseSVG([]byte(res.SVG)); err == nil && parsed != nil {
			myui.Image(parsed).Style(style.Width(w), style.Height(h))
		} else {
			myui.Text("Diagram").Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.TextColor(p.Muted),
			)
		}
	})
}

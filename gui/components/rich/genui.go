package rich

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/pkg/canvas"
	"vibevalley.dev/vibevalley/pkg/genui"
)

// VvGenUiActionEvent is emitted when an interactive control inside VvGenUi mutates state.
type VvGenUiActionEvent struct {
	Action    string `json:"action"`
	Payload   string `json:"payload"`
	StateJSON string `json:"stateJson"`
}

// VvGenUiSession holds incremental JSONL stream state, reactive GenUiRuntime, and resolved tree cache.
type VvGenUiSession struct {
	initialized   bool
	lastSpec      string
	lastStreaming bool
	isSingleDoc   bool
	runtime       *genui.GenUiRuntime
	errors        []string
	cachedDocGen  uint64
	cachedRev     uint64
	hasCache      bool
	cachedDoc     genui.ResolvedDoc
	rev           *myui.Signal[uint64]
}

// NewGenUiSession creates a new empty VvGenUiSession.
func NewGenUiSession() *VvGenUiSession {
	return &VvGenUiSession{
		runtime: genui.NewRuntime(),
		rev:     myui.NewSignal[uint64](0),
	}
}

func (s *VvGenUiSession) bumpRev() {
	if s.rev != nil {
		s.rev.Set(s.rev.Get() + 1)
	}
}

// Runtime returns the underlying kit/genui.GenUiRuntime.
func (s *VvGenUiSession) Runtime() *genui.GenUiRuntime {
	return s.runtime
}

// Errors returns any JSONL stream or patch errors recorded during Sync.
func (s *VvGenUiSession) Errors() []string {
	out := make([]string, len(s.errors))
	copy(out, s.errors)
	return out
}

// StateJSON returns the serialized JSON object of the runtime state store.
func (s *VvGenUiSession) StateJSON() string {
	b, err := json.Marshal(s.runtime.State().Entries())
	if err != nil {
		return "{}"
	}
	return string(b)
}

// Resolve returns the resolved UI tree snapshot, reusing the cached snapshot when
// neither the document generation nor state revision changed.
func (s *VvGenUiSession) Resolve() genui.ResolvedDoc {
	docGen := s.runtime.Doc().Generation
	stateRev := s.runtime.StateRevision()
	if s.hasCache && s.cachedDocGen == docGen && s.cachedRev == stateRev {
		return s.cachedDoc
	}
	doc := s.runtime.ResolveTree()
	s.cachedDocGen = docGen
	s.cachedRev = stateRev
	s.cachedDoc = doc
	s.hasCache = true
	return doc
}

// SetState updates key in the GenUI reactive state store and returns the resulting action event.
func (s *VvGenUiSession) SetState(key string, val genui.StateValue) (VvGenUiActionEvent, bool) {
	summary := formatGenUIStateSummary(val)
	if _, err := s.runtime.SetState(key, val); err != nil {
		return VvGenUiActionEvent{}, false
	}
	s.hasCache = false
	s.bumpRev()
	return VvGenUiActionEvent{
		Action:    "state_change",
		Payload:   fmt.Sprintf("%s=%s", key, summary),
		StateJSON: s.StateJSON(),
	}, true
}

func (s *VvGenUiSession) applyExternalState(ext map[string]genui.StateValue) bool {
	if len(ext) == 0 {
		return false
	}
	prevRev := s.runtime.StateRevision()
	for k, v := range ext {
		_, _ = s.runtime.SetState(k, v)
	}
	changed := s.runtime.StateRevision() != prevRev
	if changed {
		s.hasCache = false
	}
	return changed
}

// Sync ingests a JSONL prefix stream (or standalone GenUiSpec JSON when streaming is false),
// preserving user state edits and incremental node generations across streaming updates.
// Returns true when the resolved tree or fallback view changed.
func (s *VvGenUiSession) Sync(spec string, streaming bool, externalState map[string]genui.StateValue) bool {
	if s.initialized && spec == s.lastSpec && streaming == s.lastStreaming {
		return s.applyExternalState(externalState)
	}

	if s.initialized && !s.isSingleDoc && s.lastSpec != "" && strings.HasPrefix(spec, s.lastSpec) {
		prevDocGen := s.runtime.Doc().Generation
		prevStateRev := s.runtime.StateRevision()
		prevErrCount := len(s.errors)
		prevStreaming := s.lastStreaming

		delta := spec[len(s.lastSpec):]
		if delta != "" {
			collectGenUIErrors(s.runtime.PushChunk(delta), &s.errors)
		}
		if !streaming && s.lastStreaming {
			collectGenUIErrors(s.runtime.FinishStream(), &s.errors)
		}
		s.lastSpec = spec
		s.lastStreaming = streaming
		s.applyExternalState(externalState)

		changed := s.runtime.Doc().Generation != prevDocGen ||
			s.runtime.StateRevision() != prevStateRev ||
			len(s.errors) != prevErrCount ||
			streaming != prevStreaming
		if changed {
			s.hasCache = false
		}
		showingFallback := s.runtime.Doc().RootID == nil && !streaming
		return changed || showingFallback
	}

	s.initialized = true
	s.runtime = genui.NewRuntime()
	s.errors = nil
	s.isSingleDoc = false
	s.hasCache = false

	trimmed := strings.TrimSpace(spec)
	if trimmed != "" {
		collectGenUIErrors(s.runtime.PushChunk(spec), &s.errors)
		if !streaming {
			collectGenUIErrors(s.runtime.FinishStream(), &s.errors)
		}

		if !streaming && len(s.runtime.Doc().Nodes) == 0 && len(s.errors) > 0 && strings.HasPrefix(trimmed, "{") {
			var parsed genui.GenUiSpec
			if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
				if rt, gerr := genui.FromSpec(parsed); gerr == nil {
					s.runtime = rt
					s.errors = nil
					s.isSingleDoc = true
				}
			}
		}
	}

	s.applyExternalState(externalState)
	s.lastSpec = spec
	s.lastStreaming = streaming
	return true
}

func collectGenUIErrors(events []genui.RuntimeEvent, out *[]string) {
	for _, ev := range events {
		if ev.Kind == genui.RuntimeEventError && ev.Error != nil {
			*out = append(*out, fmt.Sprintf("line %d: %s", ev.Line, ev.Error.Error()))
		}
	}
}

// VvGenUiProps configures VvGenUi rendering on mygo/ui.
type VvGenUiProps struct {
	Spec          string
	Streaming     bool
	ExternalState map[string]genui.StateValue
	Session       *VvGenUiSession
	Width         float32
	OnAction      func(VvGenUiActionEvent)
}

// VvGenUi connects kit/genui's incremental JSONL runtime to native mygo/ui GPU widgets,
// rendering all 19 ResolvedNodeKind variants (Stack, Grid, Card, Tabs, Divider, Text,
// Markdown, Metric, Badge, Progress, Callout, Table, Slider, Switch, Select, Chart,
// Diagram, Canvas, CodeBlock).
func VvGenUi(p design.Palette, props VvGenUiProps) myui.Element {
	sess := props.Session
	if sess == nil {
		sess = NewGenUiSession()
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
					renderGenUIFallback(p, props.Spec, firstErr, width)
					return
				}
				if props.Streaming {
					myui.Column().Style(
						style.Width(width),
						style.Padding(12),
						style.Radius(8),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).Children(func() {
						myui.Text("…").Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
					})
					return
				}
				renderGenUIFallback(p, props.Spec, "GenUI specification contains no root node", width)
				return
			}

			updater := func(key string, val genui.StateValue) {
				if ev, ok := sess.SetState(key, val); ok && props.OnAction != nil {
					props.OnAction(ev)
				}
			}

			myui.Column().Style(
				style.Width(width),
				style.Gap(12),
				style.Padding(14),
				style.Radius(8),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).Children(func() {
				if resolved.Title != nil || resolved.Subtitle != nil {
					myui.Column().Style(style.Gap(2)).Children(func() {
						if resolved.Title != nil && *resolved.Title != "" {
							myui.Text(*resolved.Title).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(15),
								style.FontWeight(design.FontWeightMedium),
								style.TextColor(p.Ink),
							)
						}
						if resolved.Subtitle != nil && *resolved.Subtitle != "" {
							myui.Text(*resolved.Subtitle).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Muted),
							)
						}
					})
				}

				innerW := max(float32(120), width-28)
				renderGenUINode(p, *resolved.Root, updater, innerW)

				if firstErr != "" {
					myui.Text(firstErr).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Berry),
					)
				}

				if len(resolved.Diagnostics) > 0 {
					limit := min(len(resolved.Diagnostics), 3)
					parts := make([]string, limit)
					for i := range limit {
						d := resolved.Diagnostics[i]
						parts[i] = fmt.Sprintf("%s.%s: %s", d.NodeID, d.Field, d.Error.Error())
					}
					myui.Text(strings.Join(parts, "; ")).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.WarnInk),
					)
				}
			})
		})
	})
}

func renderGenUIFallback(p design.Palette, spec, errMsg string, width float32) myui.Element {
	return myui.Column().Style(style.Width(width), style.Gap(4)).Children(func() {
		widgets.CodeBlock(p, widgets.CodeBlockOptions{
			Language:        "json",
			Code:            spec,
			ShowLineNumbers: false,
		})
		myui.Text(errMsg).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(12),
			style.TextColor(p.Berry),
		)
	})
}

func renderGenUINode(
	p design.Palette,
	node genui.ResolvedNode,
	updater func(key string, val genui.StateValue),
	width float32,
) {
	k := node.Kind
	switch k.Kind {
	case genui.KindStack:
		gap := max(k.Gap, 0)
		align := genUIStyleAlign(k.Align)
		if k.Direction == genui.StackHorizontal {
			myui.Row().Style(style.Gap(gap), style.Wrap(true), style.Align(align)).Children(func() {
				for _, ch := range k.Children {
					renderGenUINode(p, ch, updater, width)
				}
			})
		} else {
			myui.Column().Style(style.Gap(gap), style.Align(align)).Children(func() {
				for _, ch := range k.Children {
					renderGenUINode(p, ch, updater, width)
				}
			})
		}

	case genui.KindGrid:
		cols := max(1, int(k.Columns))
		gap := max(k.Gap, 0)
		colW := max(float32(80), (width-gap*float32(cols-1))/float32(cols))
		myui.Column().Style(style.Gap(gap)).Children(func() {
			for i := 0; i < len(k.Children); i += cols {
				end := min(i+cols, len(k.Children))
				chunk := k.Children[i:end]
				myui.Row().Style(style.Gap(gap)).Children(func() {
					for _, ch := range chunk {
						child := ch
						myui.Column().Style(style.Grow(1)).Children(func() {
							renderGenUINode(p, child, updater, colW)
						})
					}
					for j := len(chunk); j < cols; j++ {
						myui.Box().Style(style.Grow(1))
					}
				})
			}
		})

	case genui.KindCard:
		myui.Column().Style(
			style.Gap(10),
			style.Padding(12),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			if k.Title != nil || k.Subtitle != nil {
				myui.Column().Style(style.Gap(2)).Children(func() {
					if k.Title != nil && *k.Title != "" {
						myui.Text(*k.Title).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(13.5),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(p.Ink),
						)
					}
					if k.Subtitle != nil && *k.Subtitle != "" {
						myui.Text(*k.Subtitle).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
					}
				})
			}
			innerW := max(float32(100), width-24)
			for _, ch := range k.Children {
				renderGenUINode(p, ch, updater, innerW)
			}
		})

	case genui.KindTabs:
		myui.Column().Style(style.Gap(8)).Children(func() {
			myui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
				for _, tab := range k.Tabs {
					t := tab
					isActive := t.Active || t.ID == k.ActiveTab
					bg, border, fg := p.Page, p.Line, p.Muted
					if isActive {
						bg, border, fg = p.Selected, p.Accent, p.Ink
					}
					bindKey := k.Bind
					tabID := t.ID
					widgetPillButton(t.Label, bg, border, fg, func() {
						updater(bindKey, genui.TextValue(tabID))
					})
				}
			})
			design.Divider(p)
			var active *genui.ResolvedTab
			for i := range k.Tabs {
				if k.Tabs[i].Active || k.Tabs[i].ID == k.ActiveTab {
					active = &k.Tabs[i]
					break
				}
			}
			if active == nil && len(k.Tabs) > 0 {
				active = &k.Tabs[0]
			}
			if active != nil {
				myui.Column().Style(style.Gap(8)).Children(func() {
					for _, ch := range active.Children {
						renderGenUINode(p, ch, updater, width)
					}
				})
			}
		})

	case genui.KindDivider:
		myui.Row().Style(style.Gap(8), style.Align(style.Center), style.MarginY(4)).Children(func() {
			myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
			if k.LabelOpt != nil && *k.LabelOpt != "" {
				myui.Text(*k.LabelOpt).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
				myui.Box().Style(style.Grow(1), style.Height(1), style.Background(p.Line))
			}
		})

	case genui.KindText:
		myui.Text(k.ValueText).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(genUITextSizePt(k.Size)),
			style.TextColor(genUIToneColor(k.Tone, p)),
		)

	case genui.KindMarkdown:
		RenderMarkdown(p, VvMarkdownProps{
			Source:      k.Text,
			Size:        MarkdownSizeSm,
			AllowGenUI:  false,
			AllowWidget: false,
			Width:       width,
		})

	case genui.KindMetric:
		myui.Column().Style(
			style.Gap(4),
			style.Padding(10),
			style.Radius(6),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.Text(k.Label).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(11.5),
				style.TextColor(p.Muted),
			)
			myui.Text(k.ValueText).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(18),
				style.FontWeight(design.FontWeightSemibold),
				style.TextColor(p.Ink),
			)
			if k.Delta != nil && *k.Delta != "" {
				myui.Text(*k.Delta).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Accent),
				)
			}
		})

	case genui.KindBadge:
		bg, fg := genUIBadgeColors(k.Tone, p)
		myui.Box().Style(
			style.PaddingX(8),
			style.PaddingY(2),
			style.Radius(999),
			style.Background(bg),
		).Children(func() {
			myui.Text(k.Label).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(11.5),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(fg),
				style.NoWrap(true),
			)
		})

	case genui.KindProgress:
		ratio := clampFloat64(k.Ratio, 0, 1)
		pct := fmt.Sprintf("%d%%", int(math.Round(ratio*100)))
		lbl := ""
		if k.LabelOpt != nil {
			lbl = *k.LabelOpt
		}
		myui.Column().Style(
			style.Gap(6),
			style.Padding(10),
			style.Radius(6),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(lbl).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.TextColor(p.Muted),
				)
				myui.Text(pct).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.FontWeight(design.FontWeightRegular),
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

	case genui.KindCallout:
		border, bg, titleFG := genUICalloutColors(k.CalloutKind, p)
		myui.Row().Style(style.Radius(6), style.Background(bg), style.Overflow(style.Clip)).Children(func() {
			myui.Box().Style(style.Width(3), style.Background(border))
			myui.Column().Style(style.Grow(1), style.Gap(4), style.PaddingX(12), style.PaddingY(8)).Children(func() {
				if k.Title != nil && strings.TrimSpace(*k.Title) != "" {
					myui.Text(*k.Title).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12.5),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(titleFG),
					)
				}
				myui.Text(k.Body).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(13),
					style.TextColor(p.Ink),
				)
			})
		})

	case genui.KindTable:
		myui.Column().Style(
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(6),
			style.Overflow(style.Clip),
		).Children(func() {
			myui.Row().Style(style.Background(p.Side), style.PaddingX(8), style.PaddingY(6), style.Gap(8)).Children(func() {
				for _, col := range k.TableColumns {
					myui.Text(col.Label).Style(
						style.Grow(1),
						style.TextAlign(genUITextAlign(col.Align)),
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Ink),
					)
				}
			})
			for rIdx, row := range k.TableRows {
				design.Divider(p)
				rowAttrs := []style.Attr{style.PaddingX(8), style.PaddingY(5), style.Gap(8)}
				if rIdx%2 == 1 {
					rowAttrs = append(rowAttrs, style.Background(p.Hover))
				}
				myui.Row().Style(rowAttrs...).Children(func() {
					for cIdx, cell := range row.Cells {
						align := style.Start
						if cIdx < len(k.TableColumns) {
							align = genUITextAlign(k.TableColumns[cIdx].Align)
						}
						myui.Text(cell).Style(
							style.Grow(1),
							style.TextAlign(align),
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.TextColor(p.Ink),
						)
					}
				})
			}
		})

	case genui.KindSlider:
		step := k.Step
		if step <= 0 || math.IsInf(step, 0) || math.IsNaN(step) {
			step = 1
		}
		cur := k.NumValue
		lo, hi := k.Min, k.Max
		displayVal := formatCleanNumber(cur)
		if k.Unit != nil && *k.Unit != "" {
			displayVal += " " + *k.Unit
		}
		bindKey := k.Bind
		decVal := snapClamped(cur-step, lo, hi, step)
		incVal := snapClamped(cur+step, lo, hi, step)

		myui.Column().Style(style.Gap(4)).Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(k.Label).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.TextColor(p.Ink),
				)
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					widgetPillButton("-", p.Page, p.Line, p.Muted, func() {
						updater(bindKey, genui.MustNumberValue(decVal))
					})
					myui.Text(displayVal).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(design.FontWeightRegular),
						style.TextColor(p.Muted),
						style.NoWrap(true),
					)
					widgetPillButton("+", p.Page, p.Line, p.Muted, func() {
						updater(bindKey, genui.MustNumberValue(incVal))
					})
				})
			})
			sig := myui.NewSignal(cur)
			myui.StepSlider(sig, lo, hi, step).Label(k.Label).OnChange(func() {
				updater(bindKey, genui.MustNumberValue(sig.Get()))
			})
		})

	case genui.KindSwitch:
		sig := myui.NewSignal(k.Checked)
		bindKey := k.Bind
		myui.Switch(sig, k.Label).OnChange(func() {
			updater(bindKey, genui.BoolValue(sig.Get()))
		})

	case genui.KindSelect:
		bindKey := k.Bind
		myui.Column().Style(style.Gap(6)).Children(func() {
			myui.Text(k.Label).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12.5),
				style.TextColor(p.Muted),
			)
			myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
				for _, opt := range k.Options {
					o := opt
					selected := o.Value == k.Selected
					bg, border, fg := p.Page, p.Line, p.Muted
					if selected {
						bg, border, fg = p.Selected, p.Accent, p.Ink
					}
					widgetPillButton(o.Label, bg, border, fg, func() {
						updater(bindKey, genui.TextValue(o.Value))
					})
				}
			})
		})

	case genui.KindChart:
		if k.Chart == nil {
			return
		}
		specJSON, gerr := k.Chart.ToChartSpecJSON()
		if gerr != nil {
			myui.Text(gerr.Error()).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12),
				style.TextColor(p.Berry),
			)
			return
		}
		title := ""
		if k.Chart.Title != nil {
			title = *k.Chart.Title
		}
		renderChartBlock(p, specJSON, title, width)

	case genui.KindDiagram:
		renderDiagramBlock(p, k.Source, width, nil)

	case genui.KindCanvas:
		renderCanvasBlock(p, k.Data, width)

	case genui.KindCodeBlock:
		lang := ""
		if k.Language != nil {
			lang = *k.Language
		}
		widgets.CodeBlock(p, widgets.CodeBlockOptions{
			Language:        lang,
			Code:            k.Code,
			ShowLineNumbers: true,
		})
	}
}

func renderCanvasBlock(p design.Palette, data string, width float32) {
	doc, err := canvas.ParseAnyBoardJSON([]byte(data))
	if err != nil {
		myui.Textf("Canvas error: %v", err).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(12),
			style.TextColor(p.Berry),
		)
		return
	}
	svg := canvas.ExportSVG(&doc, p.Dark)
	renderSVGCard(p, svg, width, 240, "Canvas")
}

func genUIStyleAlign(a genui.Align) style.Alignment {
	switch a {
	case genui.AlignCenter:
		return style.Center
	case genui.AlignEnd:
		return style.End
	case genui.AlignStretch:
		return style.Stretch
	default:
		return style.Start
	}
}

func genUITextAlign(a genui.TextAlign) style.Alignment {
	switch a {
	case genui.TextAlignCenter:
		return style.Center
	case genui.TextAlignRight:
		return style.End
	default:
		return style.Start
	}
}

func genUITextSizePt(s genui.TextSize) float32 {
	switch s {
	case genui.TextXs:
		return 11.0
	case genui.TextSm:
		return 12.5
	case genui.TextLg:
		return 16.0
	case genui.TextXl:
		return 20.0
	default:
		return 14.0
	}
}

func genUIToneColor(t genui.Tone, p design.Palette) style.Color {
	switch t {
	case genui.ToneMuted:
		return p.Muted
	case genui.ToneAccent:
		return p.Accent
	case genui.TonePositive:
		return p.OkInk
	case genui.ToneWarning:
		return p.WarnInk
	case genui.ToneDanger:
		return p.Berry
	default:
		return p.Ink
	}
}

func genUIBadgeColors(t genui.Tone, p design.Palette) (bg, fg style.Color) {
	switch t {
	case genui.ToneMuted:
		return p.Hover, p.Muted
	case genui.ToneAccent:
		return p.OkSoft, p.Accent
	case genui.TonePositive:
		return p.OkSoft, p.OkInk
	case genui.ToneWarning:
		return p.WarnSoft, p.WarnInk
	case genui.ToneDanger:
		return p.BadSoft, p.Berry
	default:
		return p.Selected, p.Ink
	}
}

func genUICalloutColors(k genui.CalloutKind, p design.Palette) (border, bg, titleFG style.Color) {
	switch k {
	case genui.CalloutTip:
		return p.Accent, p.OkSoft, p.OkInk
	case genui.CalloutWarning:
		return p.Wheat, p.WarnSoft, p.WarnInk
	case genui.CalloutDanger:
		return p.Berry, p.BadSoft, p.Berry
	case genui.CalloutSuccess:
		return p.Leaf, p.OkSoft, p.OkInk
	default:
		return p.Water, p.Side, p.Water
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

func formatGenUIStateSummary(v genui.StateValue) string {
	switch v.Kind {
	case genui.ValueNull:
		return "null"
	case genui.ValueBool:
		if v.Bool {
			return "true"
		}
		return "false"
	case genui.ValueNumber:
		return formatCleanNumber(v.Number)
	case genui.ValueText:
		return v.Text
	case genui.ValueList:
		return fmt.Sprintf("[%d items]", len(v.List))
	case genui.ValueRecord:
		return fmt.Sprintf("{%d keys}", len(v.Record))
	default:
		return "null"
	}
}

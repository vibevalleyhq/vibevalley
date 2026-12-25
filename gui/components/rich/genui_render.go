package rich

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/charts"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/chart"
	kit "vibevalley.dev/vibevalley/pkg/genui"
)

// Props configures native interactive TSX UI rendering on mygo/ui across ChatUI, Notes, Issues, and Channels.
type Props struct {
	Title             string
	Spec              string
	Streaming         bool
	Interrupted       bool
	Frameless         bool
	Context           kit.Context
	Limits            *kit.Limits
	Track             func() (spec string, streaming, interrupted bool)
	Session           *Session
	Width             float32
	OnInsertSelection func([]Selection)
	OnStateChange     func(stateJSON string)
	OnAction          func(kit.Action)
}

type childSlotKey struct {
	key  string
	kind string
	idx  int
}

// Render mounts a retained reactive view of an assistant's ```ui TypeScript/TSX fence.
// Top-level and container children are keyed via myui.For so newly streamed siblings
// never unmount or interrupt an active slider drag or keyboard focus.
func Render(p design.Palette, props Props) myui.Element {
	sess := props.Session
	if sess == nil {
		sess = NewSession()
	}
	width := props.Width
	if width <= 0 {
		width = 600
	}
	ctxInfo := props.Context
	ctxInfo.Dark = p.Dark
	ctxInfo.ReduceMotion = design.MotionDisabled()
	sess.configureHost(ctxInfo, props.Limits, props.OnStateChange, props.OnAction)
	if props.Track == nil {
		sess.syncQuiet(props.Spec, props.Streaming, props.Interrupted)
	}
	trackAll := func() (*kit.Node, *kit.FaultError, bool) {
		if props.Track != nil {
			spec, streaming, interrupted := props.Track()
			sess.syncQuiet(spec, streaming, interrupted)
		} else if sess.docRev != nil {
			_ = sess.docRev.Get()
		}
		if sess.rev != nil {
			_ = sess.rev.Get()
		}
		prog := sess.Program()
		return prog.Tree(), prog.Fault(), prog.Streaming()
	}
	pad := float32(14)
	if props.Frameless {
		pad = 10
	}
	innerW := max(float32(120), width-pad*2-2)

	surfaceAttrs := []style.Attr{
		style.Width(width),
		style.Gap(12),
		style.Padding(pad),
	}
	if !props.Frameless {
		surfaceAttrs = append(surfaceAttrs,
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		)
	}

	return myui.Column().Style(style.Width(width)).Children(func() {
		myui.Column().Label("genui-card-shell").Style(surfaceAttrs...).Children(func() {
			renderSurfaceHeaderOrPlaceholder(p, props, sess, trackAll)

			rootChildren := func() []kit.Node {
				tree, fault, _ := trackAll()
				if fault != nil || tree == nil {
					return nil
				}
				if tree.Kind == "card" || tree.Kind == "col" {
					return tree.Children
				}
				return []kit.Node{*tree}
			}
			renderKeyedChildren(p, sess, trackAll, "root", rootChildren, innerW)
			renderProgressiveTrailingSkeletons(p, sess, trackAll, innerW)
			renderSurfaceFooter(p, props, sess, trackAll)
		})
	})
}

func renderSurfaceHeaderOrPlaceholder(
	p design.Palette,
	props Props,
	sess *Session,
	trackAll func() (*kit.Node, *kit.FaultError, bool),
) {
	myui.Dynamic(func() {
		tree, fault, streaming := trackAll()
		if fault != nil {
			renderFaultCard(p, props, sess, fault)
			return
		}
		if tree == nil {
			hint := kit.InspectStreamingShell(sess.Spec())
			title := hint.Title
			if title == "" {
				title = props.Title
			}
			renderCardHeaderOrSkeleton(p, title, hint.Subtitle, true)
			return
		}
		if tree.Kind == "card" && (tree.Title != "" || tree.Subtitle != "" || streaming) {
			renderCardHeaderOrSkeleton(p, tree.Title, tree.Subtitle, streaming)
		} else if streaming {
			renderCardHeaderOrSkeleton(p, "", "", true)
		}
	})
}

func renderCardHeaderOrSkeleton(p design.Palette, title, subtitle string, streaming bool) {
	if title != "" || subtitle != "" || !streaming {
		renderCardHeader(p, title, subtitle, streaming)
		return
	}
	myui.Row().Style(
		style.Width(style.Percent(100)),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.Gap(10),
	).Children(func() {
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(6)).Children(func() {
			design.Skeleton(184, 16, 5, p)
			design.Skeleton(276, 11, 4, p)
		})
		renderStreamingPill(p)
	})
}

func renderProgressiveTrailingSkeletons(
	p design.Palette,
	sess *Session,
	trackAll func() (*kit.Node, *kit.FaultError, bool),
	width float32,
) {
	myui.Dynamic(func() {
		tree, fault, streaming := trackAll()
		if fault != nil || !streaming {
			return
		}
		hint := kit.InspectStreamingShell(sess.Spec())
		seen := make(map[string]bool, 8)
		collectNodeKinds(tree, seen)

		if hint.HasControls && tree == nil {
			myui.Row().Label("genui-skeleton-controls").
				Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(8)).
				Children(func() {
					design.Skeleton(212, 26, 7, p)
					design.Skeleton(92, 22, 999, p)
				})
		}
		if hint.HasMetrics && !seen["metric"] && !seen["grid"] {
			cols := max(1, min(4, hint.MetricCols))
			gap := float32(8)
			effCols := min(cols, max(1, int((width+gap)/(145+gap))))
			colW := max(float32(110), (width-gap*float32(effCols-1))/float32(effCols))
			myui.Row().Label("genui-skeleton-metrics").
				Style(style.Width(style.Percent(100)), style.Gap(gap), style.Wrap(true)).
				Children(func() {
					for range effCols {
						renderMetricTileSkeleton(p, colW)
					}
				})
		}
		if hint.HasChart && !seen["chart"] && !seen["canvas2d"] && !seen["diagram"] {
			renderChartStageSkeleton(p)
		}
		if hint.HasTable && !seen["table"] {
			renderTableStageSkeleton(p)
		}
	})
}

func collectNodeKinds(n *kit.Node, out map[string]bool) {
	if n == nil {
		return
	}
	out[n.Kind] = true
	for i := range n.Children {
		collectNodeKinds(&n.Children[i], out)
	}
	for i := range n.Tabs {
		for j := range n.Tabs[i].Children {
			collectNodeKinds(&n.Tabs[i].Children[j], out)
		}
	}
}

func renderMetricTileSkeleton(p design.Palette, colW float32) {
	myui.Column().Style(
		style.Width(colW),
		style.MinWidth(0),
		style.Gap(7),
		style.Padding(10, 12, 10, 12),
		style.Radius(design.DefaultRadii.MD),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		design.Skeleton(76, 10, 4, p)
		design.Skeleton(112, 18, 5, p)
		design.Skeleton(88, 10, 4, p)
	})
}

func renderChartStageSkeleton(p design.Palette) {
	myui.Column().Label("genui-skeleton-chart").Style(
		style.Width(style.Percent(100)),
		style.Gap(10),
		style.Padding(12),
		style.Radius(design.DefaultRadii.MD),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
			myui.Column().Style(style.Gap(5)).Children(func() {
				design.Skeleton(136, 13, 4, p)
				design.Skeleton(208, 10, 4, p)
			})
			design.Skeleton(96, 18, 5, p)
		})
		myui.Row().Style(style.Width(style.Percent(100)), style.Height(148), style.Align(style.End), style.Gap(10), style.PaddingTop(14)).Children(func() {
			for _, h := range []float32{96, 104, 100, 84, 76, 68, 58, 48} {
				barH := h
				myui.Box().Style(style.Grow(1), style.Height(barH), style.Radius(5), style.Background(p.Hover))
			}
		})
	})
}

func renderTableStageSkeleton(p design.Palette) {
	myui.Column().Label("genui-skeleton-table").Style(
		style.Width(style.Percent(100)),
		style.Gap(6),
		style.Padding(10, 12, 10, 12),
		style.Radius(design.DefaultRadii.MD),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		design.Skeleton(0, 14, 4, p)
		design.Skeleton(0, 12, 4, p)
		design.Skeleton(0, 12, 4, p)
	})
}

func renderSurfaceFooter(
	p design.Palette,
	props Props,
	sess *Session,
	trackAll func() (*kit.Node, *kit.FaultError, bool),
) {
	myui.Dynamic(func() {
		tree, fault, streaming := trackAll()
		if fault != nil || sess.Interrupted() {
			design.Text(locales.ChatAnswerIncomplete(), design.RoleCaption, p, style.TextColor(p.WarnInk))
			return
		}
		if streaming || tree == nil || props.OnInsertSelection == nil {
			return
		}
		selections := collectVisibleSelections(nil, *tree)
		if len(selections) == 0 {
			return
		}
		design.Divider(p)
		myui.Row().Style(style.Justify(style.End), style.Width(style.Fill)).Children(func() {
			design.Button(locales.ChatAddSelection(), design.ButtonOptions{Tone: design.ButtonPrimary}, p).
				OnClick(func() { props.OnInsertSelection(selections) })
		})
	})
}

func collectVisibleSelections(out []Selection, node kit.Node) []Selection {
	switch node.Kind {
	case "card", "col", "row", "grid":
		for _, ch := range node.Children {
			out = collectVisibleSelections(out, ch)
		}
	case "tabs":
		if len(node.Tabs) == 0 {
			return out
		}
		activeID := node.Active
		if activeID == "" {
			activeID = node.Tabs[0].ID
		}
		for _, tab := range node.Tabs {
			if tab.ID == activeID {
				for _, ch := range tab.Children {
					out = collectVisibleSelections(out, ch)
				}
				break
			}
		}
	case "slider":
		if node.Label != "" {
			out = append(out, Selection{Label: node.Label, Value: design.FormatCleanNumber(node.ValueFloat64())})
		}
	case "select", "segmented":
		if node.Label != "" && node.SelectedValue != "" {
			out = append(out, Selection{Label: node.Label, Value: node.SelectedValue})
		}
	case "switch":
		if node.Label != "" {
			out = append(out, Selection{Label: node.Label, Value: strconv.FormatBool(node.Checked)})
		}
	case "diff":
		if node.Label != "" && node.Checked {
			out = append(out, Selection{Label: node.Label, Value: locales.ChatAnswerSelected()})
		}
	case "chart":
		if node.Label != "" && node.SelectedValue != "" {
			out = append(out, Selection{Label: node.Label, Value: node.SelectedValue})
		}
	}
	return out
}

func renderCardHeader(p design.Palette, title, subtitle string, streaming bool) {
	myui.Row().Style(
		style.Width(style.Percent(100)),
		style.Align(style.Start),
		style.Justify(style.SpaceBetween),
		style.Gap(10),
	).Children(func() {
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			if title != "" {
				design.Text(title, design.RoleHeading, p, style.FontSize(15))
			}
			if subtitle != "" {
				design.Text(subtitle, design.RoleMuted, p)
			}
		})
		if streaming {
			renderStreamingPill(p)
		}
	})
}

func renderStreamingPill(p design.Palette) {
	myui.Row().Style(
		style.Gap(6),
		style.Align(style.Center),
		style.PaddingX(8),
		style.PaddingY(3),
		style.Radius(999),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		design.StatusDot(6, p.Accent)
		design.Text("Streaming", design.RoleCaption, p, style.TextColor(p.Muted))
	})
}

func renderFaultCard(p design.Palette, props Props, sess *Session, fault *kit.FaultError) {
	headline := props.Title
	if headline == "" {
		headline = "Intelligent UI"
	}
	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Gap(8),
		style.Padding(12),
		style.Radius(design.DefaultRadii.MD),
		style.Background(p.BadSoft),
		style.BorderWidth(1),
		style.BorderColor(p.Berry),
	).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				design.Icon("warn", 14, p.Berry)
				design.Text(fmt.Sprintf("%s · %s", locales.WebNoteWidgetFaultTitle(), headline), design.RoleHeading, p, style.TextColor(p.Berry))
			})
			design.Tag(fault.Kind.BadgeLabel(), design.TagToneBad, p)
		})
		design.Text(fault.Error(), design.RoleCode, p, style.FontSize(11.5), style.TextColor(p.Ink))
		myui.Row().Style(style.Gap(8)).Children(func() {
			design.PillButton(locales.WebNoteWidgetResetState(), p.Page, p.Line, p.Ink, func() {
				sess.ResetState()
				if props.Track == nil {
					sess.FeedStatus(props.Spec, props.Streaming, props.Interrupted)
				}
			})
			if props.OnAction != nil {
				design.PillButton(locales.WebNoteWidgetAskAgentFix(), p.OkSoft, p.Accent, p.OkInk, func() {
					props.OnAction(kit.Action{
						Name: "askAgentFix",
						Payload: kit.ActionPayload{
							Kind:    string(fault.Kind),
							Message: fault.Message,
							Line:    fault.Line,
							Column:  fault.Column,
							Source:  props.Spec,
						},
					})
				})
			}
		})
	})
}

func renderKeyedChildren(
	p design.Palette,
	sess *Session,
	trackAll func() (*kit.Node, *kit.FaultError, bool),
	pathPrefix string,
	getNodes func() []kit.Node,
	width float32,
) {
	myui.For(
		func() []childSlotKey {
			nodes := getNodes()
			keys := make([]childSlotKey, len(nodes))
			for i, n := range nodes {
				k := n.Key
				if k == "" {
					k = fmt.Sprintf("%s/%s#%d", pathPrefix, n.Kind, i)
				} else {
					k = fmt.Sprintf("%s/%s:%s", pathPrefix, n.Kind, k)
				}
				keys[i] = childSlotKey{key: k, kind: n.Kind, idx: i}
			}
			return keys
		},
		func(item childSlotKey) string { return item.key },
		func(item childSlotKey) {
			lookup := func() (kit.Node, bool) {
				nodes := getNodes()
				if item.idx >= 0 && item.idx < len(nodes) && nodes[item.idx].Kind == item.kind {
					return nodes[item.idx], true
				}
				for _, n := range nodes {
					if n.Key != "" && fmt.Sprintf("%s/%s:%s", pathPrefix, n.Kind, n.Key) == item.key {
						return n, true
					}
				}
				return kit.Node{}, false
			}
			renderSlot(p, sess, trackAll, item.key, item.kind, lookup, width)
		},
	)
}

func renderSlot(
	p design.Palette,
	sess *Session,
	trackAll func() (*kit.Node, *kit.FaultError, bool),
	slotKey string,
	kind string,
	lookup func() (kit.Node, bool),
	width float32,
) {
	switch kind {
	case "slider":
		renderSliderSlot(p, sess, slotKey, lookup)
	case "switch":
		renderSwitchSlot(p, sess, slotKey, lookup)
	case "diff":
		renderDiffSlot(p, sess, slotKey, lookup)
	case "input":
		renderInputSlot(p, sess, slotKey, lookup)
	case "col":
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
			renderKeyedChildren(p, sess, trackAll, slotKey, func() []kit.Node {
				if n, ok := lookup(); ok {
					return n.Children
				}
				return nil
			}, width)
		})
	case "card":
		innerW := max(float32(120), width-26)
		myui.Column().Style(
			style.Width(style.Percent(100)),
			style.Gap(10),
			style.Padding(12),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.Dynamic(func() {
				n, ok := lookup()
				if !ok || (n.Title == "" && n.Subtitle == "") {
					return
				}
				renderCardHeader(p, n.Title, n.Subtitle, false)
			})
			renderKeyedChildren(p, sess, trackAll, slotKey, func() []kit.Node {
				if n, ok := lookup(); ok {
					return n.Children
				}
				return nil
			}, innerW)
		})
	default:
		myui.Dynamic(func() {
			n, ok := lookup()
			if !ok {
				return
			}
			renderImmediateNode(p, sess, slotKey, n, width)
		})
	}
}

func renderSliderSlot(p design.Palette, sess *Session, slotKey string, lookup func() (kit.Node, bool)) {
	initNode := myui.Untrack(func() kit.Node {
		n, _ := lookup()
		return n
	})
	lo := float32(0)
	if initNode.Min != nil {
		lo = float32(*initNode.Min)
	}
	hi := float32(100)
	if initNode.Max != nil {
		hi = float32(*initNode.Max)
	}
	step := float32(1)
	if initNode.Step != nil && *initNode.Step > 0 {
		step = float32(*initNode.Step)
	}
	sig := sess.float32Signal(slotKey, float32(initNode.ValueFloat64()))

	var activeHandler string
	myui.Watch(
		func() float32 {
			n, found := lookup()
			if !found {
				return sig.Peek()
			}
			activeHandler = n.OnChange
			return float32(n.ValueFloat64())
		},
		func(target, _ float32) {
			if math.Abs(float64(sig.Peek()-target)) > 1e-4 {
				sig.Set(target)
			}
		},
	)

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
		myui.Dynamic(func() {
			n, found := lookup()
			if !found {
				return
			}
			cur := float64(sig.Get())
			readout := design.FormatCleanNumber(cur)
			if n.Unit != "" {
				readout += " " + n.Unit
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				design.Text(n.Label, design.RoleBody, p, style.FontSize(12.5))
				design.Text(readout, design.RoleCode, p, style.FontSize(11.5), style.TextColor(p.Muted))
			})
		})
		sl := design.Slider(sig, lo, hi, step, p)
		if initNode.Label != "" {
			sl.Label(initNode.Label)
		}
		myui.Watch(func() float32 { return sig.Get() }, func(val, prev float32) {
			if math.Abs(float64(val-prev)) <= 1e-5 || activeHandler == "" {
				return
			}
			raw, _ := json.Marshal(float64(val))
			sess.dispatch(activeHandler, raw, p.Dark)
		})
	})
}

func renderSwitchSlot(p design.Palette, sess *Session, slotKey string, lookup func() (kit.Node, bool)) {
	initNode := myui.Untrack(func() kit.Node {
		n, _ := lookup()
		return n
	})
	sig := sess.boolSignal(slotKey, initNode.Checked)
	var activeHandler string
	myui.Watch(
		func() bool {
			n, found := lookup()
			if !found {
				return sig.Peek()
			}
			activeHandler = n.OnChange
			return n.Checked
		},
		func(target, _ bool) {
			if sig.Peek() != target {
				sig.Set(target)
			}
		},
	)
	myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
		sw := design.Switch(sig, initNode.Label, p)
		sw.OnChange(func() {
			if activeHandler != "" {
				raw, _ := json.Marshal(sig.Peek())
				sess.dispatch(activeHandler, raw, p.Dark)
			}
		})
		if initNode.Label != "" {
			design.Text(initNode.Label, design.RoleBody, p)
		}
	})
}

func renderDiffSlot(p design.Palette, sess *Session, slotKey string, lookup func() (kit.Node, bool)) {
	initNode := myui.Untrack(func() kit.Node {
		n, _ := lookup()
		return n
	})
	sig := sess.boolSignal(slotKey, initNode.Checked)
	var activeHandler string
	myui.Watch(
		func() bool {
			n, found := lookup()
			if !found {
				return sig.Peek()
			}
			activeHandler = n.OnChange
			return n.Checked
		},
		func(target, _ bool) {
			if sig.Peek() != target {
				sig.Set(target)
			}
		},
	)
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
		design.Checkbox(sig, initNode.Label, p).OnChange(func() {
			if activeHandler != "" {
				raw, _ := json.Marshal(sig.Peek())
				sess.dispatch(activeHandler, raw, p.Dark)
			}
		})
		myui.Dynamic(func() {
			n, found := lookup()
			if !found {
				return
			}
			design.DiffView(p, design.DiffViewOptions{
				Title: locales.ChatAnswerPreview(),
				Wrap:  true,
				Lines: design.ComputeLineDiff(n.Before, n.After),
			})
		})
	})
}

func renderInputSlot(p design.Palette, sess *Session, slotKey string, lookup func() (kit.Node, bool)) {
	initNode := myui.Untrack(func() kit.Node {
		n, _ := lookup()
		return n
	})
	sig := sess.stringSignal(slotKey, initNode.ValueString())
	var onChangeID, onSubmitID string
	myui.Watch(
		func() string {
			n, found := lookup()
			if !found {
				return sig.Peek()
			}
			onChangeID = n.OnChange
			onSubmitID = n.OnSubmit
			return n.ValueString()
		},
		func(_, _ string) {},
	)
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
		if initNode.Label != "" {
			design.Text(initNode.Label, design.RoleMuted, p)
		}
		tf := design.TextField(sig, initNode.Placeholder, p)
		tf.OnChange(func() {
			if onChangeID != "" {
				raw, _ := json.Marshal(sig.Peek())
				sess.dispatch(onChangeID, raw, p.Dark)
			}
		})
		tf.OnSubmit(func() {
			if onSubmitID != "" {
				raw, _ := json.Marshal(sig.Peek())
				sess.dispatch(onSubmitID, raw, p.Dark)
			}
		})
	})
}

func renderImmediateNode(p design.Palette, sess *Session, slotKey string, node kit.Node, width float32) {
	if renderContainerNode(p, sess, slotKey, node, width) {
		return
	}
	if renderControlNode(p, sess, slotKey, node, width) {
		return
	}
	renderLeafNode(p, node, width)
}

func renderContainerNode(p design.Palette, sess *Session, slotKey string, node kit.Node, width float32) bool {
	gap := float32(8)
	if node.Gap != nil && *node.Gap >= 0 {
		gap = *node.Gap
	}
	switch node.Kind {
	case "row":
		attrs := []style.Attr{
			style.Width(style.Percent(100)),
			style.Gap(gap),
			style.Align(mapAlign(node.Align)),
			mapJustifyAttr(node.Justify),
		}
		if node.Wrap == nil || *node.Wrap {
			attrs = append(attrs, style.Wrap(true))
		}
		myui.Row().Style(attrs...).Children(func() {
			for i, ch := range node.Children {
				renderImmediateNode(p, sess, fmt.Sprintf("%s/r%d", slotKey, i), ch, width)
			}
		})
		return true
	case "col":
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(gap), style.Align(mapAlign(node.Align))).Children(func() {
			for i, ch := range node.Children {
				renderImmediateNode(p, sess, fmt.Sprintf("%s/c%d", slotKey, i), ch, width)
			}
		})
		return true
	case "grid":
		cols := max(1, node.Columns)
		if node.Columns <= 0 {
			cols = 2
		}
		effCols := min(cols, max(1, int((width+gap)/(145+gap))))
		colW := max(float32(110), (width-gap*float32(effCols-1))/float32(effCols))
		myui.Row().Style(style.Width(style.Percent(100)), style.Gap(gap), style.Wrap(true)).Children(func() {
			for i, ch := range node.Children {
				child, idx := ch, i
				myui.Column().Style(style.Width(colW), style.MinWidth(0)).Children(func() {
					renderImmediateNode(p, sess, fmt.Sprintf("%s/g%d", slotKey, idx), child, colW)
				})
			}
			if sess.Program().Streaming() && len(node.Children) > 0 && len(node.Children) < effCols {
				for range effCols - len(node.Children) {
					renderMetricTileSkeleton(p, colW)
				}
			}
		})
		return true
	case "tabs":
		renderTabsNode(p, sess, slotKey, node, width)
		return true
	default:
		return false
	}
}

func renderControlNode(p design.Palette, sess *Session, slotKey string, node kit.Node, width float32) bool {
	switch node.Kind {
	case "slider":
		renderImmediateSlider(p, sess, slotKey, node)
	case "switch":
		renderImmediateSwitch(p, sess, node)
	case "diff":
		renderImmediateDiff(p, sess, node)
	case "segmented":
		renderSegmentedNode(p, sess, node)
	case "select":
		choices := make([]design.PillChoice, len(node.Options))
		for i, opt := range node.Options {
			choices[i] = design.PillChoice{ID: opt.Value, Label: opt.Label}
		}
		design.PillSelect(node.Label, choices, node.SelectedValue, func(val string) {
			if node.OnChange != "" {
				raw, _ := json.Marshal(val)
				sess.dispatch(node.OnChange, raw, p.Dark)
			}
		}, p)
	case "button":
		renderButtonNode(p, sess, node)
	case "chart":
		renderChartNode(p, sess, node, width)
	case "table":
		renderTableNode(p, sess, node)
	default:
		return false
	}
	return true
}

func renderImmediateSlider(p design.Palette, sess *Session, slotKey string, node kit.Node) {
	lo, hi, step := float32(0), float32(100), float32(1)
	if node.Min != nil {
		lo = float32(*node.Min)
	}
	if node.Max != nil {
		hi = float32(*node.Max)
	}
	if node.Step != nil && *node.Step > 0 {
		step = float32(*node.Step)
	}
	sig := sess.float32Signal(slotKey, float32(node.ValueFloat64()))
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
		readout := design.FormatCleanNumber(node.ValueFloat64())
		if node.Unit != "" {
			readout += " " + node.Unit
		}
		myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
			design.Text(node.Label, design.RoleBody, p, style.FontSize(12.5))
			design.Text(readout, design.RoleCode, p, style.FontSize(11.5), style.TextColor(p.Muted))
		})
		sl := design.Slider(sig, lo, hi, step, p)
		if node.Label != "" {
			sl.Label(node.Label)
		}
		if node.OnChange != "" {
			hid := node.OnChange
			myui.Watch(func() float32 { return sig.Get() }, func(val, prev float32) {
				if math.Abs(float64(val-prev)) > 1e-5 {
					raw, _ := json.Marshal(float64(val))
					sess.dispatch(hid, raw, p.Dark)
				}
			})
		}
	})
}

func renderImmediateSwitch(p design.Palette, sess *Session, node kit.Node) {
	sig := myui.NewSignal(node.Checked)
	myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
		design.Switch(sig, node.Label, p).OnChange(func() {
			if node.OnChange != "" {
				raw, _ := json.Marshal(sig.Peek())
				sess.dispatch(node.OnChange, raw, p.Dark)
			}
		})
		if node.Label != "" {
			design.Text(node.Label, design.RoleBody, p)
		}
	})
}

func renderImmediateDiff(p design.Palette, sess *Session, node kit.Node) {
	sig := myui.NewSignal(node.Checked)
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
		design.Checkbox(sig, node.Label, p).OnChange(func() {
			if node.OnChange != "" {
				raw, _ := json.Marshal(sig.Peek())
				sess.dispatch(node.OnChange, raw, p.Dark)
			}
		})
		design.DiffView(p, design.DiffViewOptions{
			Title: locales.ChatAnswerPreview(),
			Wrap:  true,
			Lines: design.ComputeLineDiff(node.Before, node.After),
		})
	})
}

func renderLeafNode(p design.Palette, node kit.Node, width float32) {
	if renderGraphicLeafNode(p, node, width) {
		return
	}
	switch node.Kind {
	case "metric":
		design.MetricCard(design.MetricCardOptions{
			Label:         node.Label,
			Value:         node.ValueString(),
			Delta:         node.Delta,
			ValueColor:    toneColor(node.Tone, p),
			HasValueColor: node.Tone != "" && node.Tone != kit.ToneDefault,
		}, p)
	case "badge":
		design.Tag(node.Label, mapTagTone(node.Tone), p)
	case "text":
		role := design.RoleBody
		if node.Mono {
			role = design.RoleCode
		}
		attrs := []style.Attr{style.FontSize(node.Size.Pt()), style.TextColor(toneColor(node.Tone, p))}
		if node.Bold {
			attrs = append(attrs, style.FontWeight(design.FontWeightSemibold))
		}
		design.Text(node.ValueString(), role, p, attrs...)
	case "divider":
		design.LabeledDivider(node.Label, p)
	case "progress":
		design.ProgressCard(node.Label, node.ValueFloat64(), p)
	case "callout":
		design.CalloutBox(mapRichCalloutTone(string(node.Tone)), node.Title, p, func() {
			if node.Text != "" {
				design.Text(node.Text, design.RoleBody, p)
			}
		})
	}
}

func renderGraphicLeafNode(p design.Palette, node kit.Node, width float32) bool {
	switch node.Kind {
	case "code":
		design.CodeBlock(p, design.CodeBlockOptions{Language: node.Language, Code: node.Code})
	case "diagram":
		maxW := width
		if node.MaxWidth != nil && *node.MaxWidth > 0 && *node.MaxWidth < maxW {
			maxW = *node.MaxWidth
		}
		design.DiagramCard(p, node.Source, maxW, nil)
	case "markdown":
		VvMarkdown(p, VvMarkdownProps{Source: node.Text, Width: width})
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
			svg = kit.CompileCanvas2DSVG(w, h, node.Commands, design.DefaultTypography.Sans)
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
	default:
		return false
	}
	return true
}

func renderTabsNode(p design.Palette, sess *Session, slotKey string, node kit.Node, width float32) {
	if len(node.Tabs) == 0 {
		return
	}
	sigKey := slotKey + ":tab"
	defaultID := node.Active
	if defaultID == "" {
		defaultID = node.Tabs[0].ID
	}
	tabSig := sess.stringSignal(sigKey, defaultID)
	activeID := node.Active
	if activeID == "" {
		activeID = tabSig.Get()
	}
	items := make([]design.TabItem, len(node.Tabs))
	activeIdx := 0
	for i, t := range node.Tabs {
		items[i] = design.TabItem{ID: t.ID, Label: t.Label}
		if t.ID == activeID {
			activeIdx = i
		}
	}
	sel := myui.NewSignal(activeIdx)
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		design.Tabs(sel, items, design.TabVariantPill, p).OnChange(func() {
			idx := sel.Peek()
			if idx < 0 || idx >= len(node.Tabs) {
				return
			}
			chosen := node.Tabs[idx]
			tabSig.Set(chosen.ID)
			raw, _ := json.Marshal(chosen.ID)
			if chosen.OnSelect != "" {
				sess.dispatch(chosen.OnSelect, raw, p.Dark)
			} else if node.OnChange != "" {
				sess.dispatch(node.OnChange, raw, p.Dark)
			}
		})
		if activeIdx < len(node.Tabs) {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
				for i, ch := range node.Tabs[activeIdx].Children {
					renderImmediateNode(p, sess, fmt.Sprintf("%s/t%d", slotKey, i), ch, width)
				}
			})
		}
	})
}

func renderSegmentedNode(p design.Palette, sess *Session, node kit.Node) {
	if len(node.Options) == 0 {
		return
	}
	segOpts := make([]design.SegmentedOption, len(node.Options))
	for i, opt := range node.Options {
		segOpts[i] = design.SegmentedOption{ID: opt.Value, Label: opt.Label}
	}
	activeIdx := max(0, slices.IndexFunc(segOpts, func(o design.SegmentedOption) bool {
		return o.ID == node.SelectedValue
	}))
	sel := myui.NewSignal(activeIdx)
	myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Wrap(true)).Children(func() {
		if node.Label != "" {
			design.Text(node.Label, design.RoleMuted, p)
		}
		design.Segmented(sel, segOpts, false, p).OnChange(func() {
			idx := sel.Peek()
			if idx >= 0 && idx < len(segOpts) && node.OnChange != "" {
				raw, _ := json.Marshal(segOpts[idx].ID)
				sess.dispatch(node.OnChange, raw, p.Dark)
			}
		})
	})
}

func renderButtonNode(p design.Palette, sess *Session, node kit.Node) {
	bg, border, fg := p.Page, p.Line, p.Ink
	if node.Selected {
		bg, border, fg = p.Selected, p.Accent, p.Accent
	} else {
		switch node.Tone {
		case kit.ToneAccent:
			bg, border, fg = p.Accent, p.Accent, p.Page
		case kit.TonePositive:
			bg, border, fg = p.OkSoft, p.Accent, p.OkInk
		case kit.ToneWarning:
			bg, border, fg = p.WarnSoft, p.Wheat, p.WarnInk
		case kit.ToneDanger:
			bg, border, fg = p.BadSoft, p.Berry, p.Berry
		case kit.ToneMuted:
			bg, border, fg = p.Side, p.Line, p.Muted
		}
	}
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
		attrs = append(attrs, style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)))
	}
	btn := myui.ButtonBase().Label(node.Label).Style(attrs...)
	if !node.Disabled && node.OnPress != "" {
		hid := node.OnPress
		btn = btn.OnClick(func() {
			sess.dispatch(hid, nil, p.Dark)
		})
	}
	btn.Children(func() {
		weight := design.FontWeightRegular
		if node.Selected {
			weight = design.FontWeightSemibold
		}
		design.Text(node.Label, design.RoleBody, p, style.FontSize(12), style.FontWeight(weight), style.TextColor(fg), style.NoWrap(true))
	})
}

func renderChartNode(p design.Palette, sess *Session, node kit.Node, width float32) {
	spec, err := chart.ParseSpec(string(node.Spec))
	if err != nil || spec == nil {
		msg := "Invalid chart spec"
		if err != nil {
			msg = err.Error()
		}
		design.Text(msg, design.RoleMuted, p, style.TextColor(p.Berry))
		return
	}
	h := float32(220)
	if node.Height != nil && *node.Height >= 80 {
		h = *node.Height
	}
	opts := charts.ChartCardOptions{
		Title:         node.Title,
		Subtitle:      node.Subtitle,
		Value:         node.ValueString(),
		Delta:         node.Delta,
		DeltaTone:     mapTagTone(node.DeltaTone),
		Width:         width,
		Height:        h,
		Ranges:        node.Ranges,
		ActiveRange:   node.ActiveRange,
		SelectedIndex: node.SelectedIndex,
	}
	if node.OnRange != "" {
		hid := node.OnRange
		opts.OnRange = func(r string) {
			raw, _ := json.Marshal(r)
			sess.dispatch(hid, raw, p.Dark)
		}
	}
	if node.OnSelect != "" {
		hid := node.OnSelect
		opts.OnSelect = func(sel charts.ChartSelection) {
			payload, _ := json.Marshal(kit.ChartHitEvent{
				Index:          sel.Index,
				Label:          sel.Label,
				SeriesIndex:    sel.SeriesIndex,
				SeriesName:     sel.SeriesName,
				Value:          sel.Value,
				FormattedValue: sel.FormattedValue,
			})
			sess.dispatch(hid, payload, p.Dark)
		}
	}
	charts.ChartCard(opts, spec, p)
}

func renderTableNode(p design.Palette, sess *Session, node kit.Node) {
	cols := make([]design.TableColumn, len(node.TableColumns))
	for i, c := range node.TableColumns {
		cols[i] = design.TableColumn{Label: c.Label, Align: mapTableAlign(c.Align)}
	}
	if node.SelectedRow == nil && node.OnSelect == "" {
		design.DataTable(cols, node.Rows, p)
		return
	}
	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Overflow(style.Clip),
	).Children(func() {
		if len(cols) > 0 {
			myui.Row().Style(style.Width(style.Percent(100)), style.Background(p.Side), style.PaddingX(10), style.PaddingY(6), style.Gap(8)).Children(func() {
				for _, col := range cols {
					design.Text(col.Label, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextAlign(col.Align), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
				}
			})
		}
		for rIdx, row := range node.Rows {
			design.Divider(p)
			idx, cells := rIdx, row
			selected := node.SelectedRow != nil && *node.SelectedRow == idx
			bg := p.Page
			if selected {
				bg = p.Selected
			} else if idx%2 == 1 {
				bg = p.Side
			}
			rowAttrs := []style.Attr{
				style.Width(style.Percent(100)),
				style.Direction(style.Horizontal),
				style.PaddingX(10),
				style.PaddingY(6),
				style.Gap(8),
				style.Background(bg),
			}
			if node.OnSelect != "" {
				hid := node.OnSelect
				myui.ButtonBase().Label(fmt.Sprintf("table-row-%d", idx)).Style(
					append(rowAttrs, style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)))...,
				).OnClick(func() {
					raw, _ := json.Marshal(idx)
					sess.dispatch(hid, raw, p.Dark)
				}).Children(func() {
					renderTableRowCells(p, cols, cells, selected)
				})
			} else {
				myui.Row().Style(rowAttrs...).Children(func() {
					renderTableRowCells(p, cols, cells, selected)
				})
			}
		}
	})
}

func renderTableRowCells(p design.Palette, cols []design.TableColumn, cells []string, selected bool) {
	for cIdx, cell := range cells {
		align := style.Start
		if cIdx < len(cols) {
			align = cols[cIdx].Align
		}
		fg := p.Ink
		weight := design.FontWeightRegular
		if selected {
			weight = design.FontWeightSemibold
			if cIdx == 0 {
				fg = p.Accent
			}
		}
		design.Text(cell, design.RoleBody, p,
			style.Grow(1),
			style.MinWidth(0),
			style.FontSize(12),
			style.FontWeight(weight),
			style.TextColor(fg),
			style.TextAlign(align),
			style.FontFeatures("tnum"),
			style.SingleLine(true),
		)
	}
}

func mapAlign(a kit.Align) style.Alignment {
	switch a {
	case kit.AlignCenter:
		return style.Center
	case kit.AlignEnd:
		return style.End
	case kit.AlignStretch:
		return style.Stretch
	default:
		return style.Start
	}
}

func mapJustifyAttr(j kit.Justify) style.Attr {
	switch j {
	case kit.JustifyCenter:
		return style.Justify(style.Center)
	case kit.JustifyEnd:
		return style.Justify(style.End)
	case kit.JustifyBetween:
		return style.Justify(style.SpaceBetween)
	default:
		return style.Justify(style.Start)
	}
}

func mapTableAlign(a kit.TextAlign) style.Alignment {
	switch a {
	case kit.TextAlignCenter:
		return style.Center
	case kit.TextAlignRight:
		return style.End
	default:
		return style.Start
	}
}

func mapTagTone(t kit.Tone) design.TagTone {
	switch t {
	case kit.TonePositive, kit.ToneAccent:
		return design.TagToneOk
	case kit.ToneWarning:
		return design.TagToneWarn
	case kit.ToneDanger:
		return design.TagToneBad
	default:
		return design.TagToneInfo
	}
}

func toneColor(t kit.Tone, p design.Palette) style.Color {
	switch t {
	case kit.ToneMuted:
		return p.Muted
	case kit.ToneAccent:
		return p.Accent
	case kit.TonePositive:
		return p.OkInk
	case kit.ToneWarning:
		return p.WarnInk
	case kit.ToneDanger:
		return p.Berry
	default:
		return p.Ink
	}
}

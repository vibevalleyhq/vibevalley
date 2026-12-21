package genui

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
	kit "vibevalley.dev/vibevalley/pkg/genui"
)

// Selection contains only the displayed label and scalar value of a control.
// Never send a raw state store or a model-authored action to the composer.
type Selection struct{ Label, Value string }

// componentRowItem carries only comparable structural identity so myui.For never
// remounts a mounted control when its runtime state value changes during a drag.
type componentRowItem struct {
	key     string
	nodeID  string
	metrics string
}

// Group adjacent metrics on wide displays without changing control node identity.
func buildComponentRows(nodes []kit.ResolvedNode, width float32) []componentRowItem {
	out := make([]componentRowItem, 0, len(nodes))
	cols := min(3, max(1, int(width/158)))
	for i := 0; i < len(nodes); {
		node := nodes[i]
		if node.Kind.Kind == kit.KindMetric {
			start := i
			i++
			for i < len(nodes) && i-start < cols && nodes[i].Kind.Kind == kit.KindMetric {
				i++
			}
			ids := make([]string, i-start)
			for j := start; j < i; j++ {
				ids[j-start] = nodes[j].ID
			}
			joined := strings.Join(ids, ",")
			out = append(out, componentRowItem{
				key:     "metrics:" + joined,
				metrics: joined,
			})
			continue
		}
		out = append(out, componentRowItem{
			key:    "node:" + node.ID,
			nodeID: node.ID,
		})
		i++
	}
	return out
}

// Traverse the same active branch as PillTabs. Page navigation stays local.
func visibleFields(out []Selection, k kit.ResolvedNodeKind) []Selection {
	var children []kit.ResolvedNode
	switch k.Kind {
	case kit.KindGrid:
		children = k.Children
	case kit.KindTabs:
		for _, tab := range k.Tabs {
			if tab.Active {
				children = tab.Children
				break
			}
		}
	case kit.KindSlider:
		return append(out, Selection{k.Label, widgets.FormatCleanNumber(k.NumValue)})
	case kit.KindSelect:
		return append(out, Selection{k.Label, k.Selected})
	case kit.KindSwitch:
		return append(out, Selection{k.Label, strconv.FormatBool(k.Checked)})
	case kit.KindChartChoice:
		if k.Chart != nil {
			return append(out, Selection{k.Chart.Label, k.Chart.Selected})
		}
	case kit.KindDiff:
		if k.Diff != nil && k.Diff.Checked {
			return append(out, Selection{k.Diff.Label, locales.ChatAnswerSelected()})
		}
	}
	for _, child := range children {
		out = visibleFields(out, child.Kind)
	}
	return out
}

func renderDiffChoice(p design.Palette, sess *Session, diff kit.ResolvedDiff, update func(string, kit.StateValue)) {
	myui.Column().Style(style.Gap(6)).Children(func() {
		checked := sess.boolSignal(diff.Bind, diff.Checked)
		bindKey := diff.Bind
		design.Checkbox(checked, diff.Label, p).OnChange(func() {
			update(bindKey, kit.BoolValue(checked.Peek()))
		})
		widgets.DiffView(p, widgets.DiffViewOptions{
			Title: locales.ChatAnswerPreview(),
			Wrap:  true,
			Lines: widgets.ComputeLineDiff(diff.Before, diff.After),
		})
	})
}

// One button per bar keeps exact values available and lets the user choose
// a category without relying on pointer coordinates or a raster hit map.
func renderChartChoice(p design.Palette, chart kit.ResolvedChartChoice, update func(string, kit.StateValue)) {
	if len(chart.Values) != len(chart.Categories) || len(chart.Categories) == 0 {
		return
	}
	var lo, hi float64
	for _, v := range chart.Values {
		lo = min(lo, v)
		hi = max(hi, v)
	}
	scale := max(math.Abs(lo), hi)
	if scale == 0 {
		scale = 1
		hi = 1
	}
	position := func(n float64) float32 { return float32(100 * (n/scale - lo/scale) / (hi/scale - lo/scale)) }
	zero := position(0)
	myui.Column().Style(style.Gap(4)).Children(func() {
		design.Text(chart.Label, design.RoleCaption, p, style.TextColor(p.Muted))
		for i, name := range chart.Categories {
			v := chart.Values[i]
			edge := position(v)
			active := name == chart.Selected
			color, bg, border := p.Muted, p.Page, p.Line
			if active {
				color, bg, border = p.Accent, p.Selected, p.Accent
			}
			choiceName := name
			myui.ButtonBase().Label(name).Style(
				style.Direction(style.Vertical), style.Align(style.Stretch),
				style.Gap(5), style.PaddingX(10), style.PaddingY(7), style.Background(bg), style.BorderWidth(1), style.BorderColor(border), style.Radius(design.DefaultRadii.MD),
				style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)), style.FocusVisible(style.BorderColor(p.Focus)),
			).OnClick(func() { update(chart.Bind, kit.TextValue(choiceName)) }).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					if active {
						design.Icon("check", 12, p.Accent)
					}
					design.Text(name, design.RoleBody, p, style.Grow(1), style.MinWidth(0))
					design.Text(widgets.FormatCleanNumber(v), design.RoleBody, p)
				})
				myui.Row().Style(style.Height(5), style.Background(p.Track), style.Radius(3)).Children(func() {
					if start := min(zero, edge); start > 0 {
						myui.Box().Style(style.Width(style.Percent(start)))
					}
					myui.Box().Style(style.Width(style.Percent(max(zero, edge)-min(zero, edge))), style.Height(5), style.Background(color), style.Radius(3))
				})
			})
		}
	})
}

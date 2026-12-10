// Package widgets provides VibeValley's Tier 2 native GPU UI widgets built on gui/design
// and github.com/egoist/mygo/ui (v1.0.0-beta.4): virtualized List/Table/Tree, rich Markdown renderer,
// code & diff widgets, block text editor primitive, toast stack, modal dialogs, and command palette.
package widgets

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// VirtualListOptions configures a VibeValley-styled virtualized list.
type VirtualListOptions[T any, K comparable] struct {
	Items     []T
	Key       func(T) K
	Selected  *myui.Signal[K]
	RowHeight float32
	EmptyText string
	RenderRow func(item T, r myui.ListRow)
}

var virtualListRowStyle = style.Of(
	style.Radius(6),
	style.Width(style.Percent(100)),
)

// VirtualList renders a virtualized scrollable list styled with VibeValley's palette.
func VirtualList[T any, K comparable](p design.Palette, opts VirtualListOptions[T, K]) myui.Element {
	if len(opts.Items) == 0 {
		msg := opts.EmptyText
		if msg == "" {
			msg = "No items"
		}
		return myui.Box().Style(
			style.Grow(1),
			style.Padding(24),
			style.Align(style.Center),
			style.Justify(style.Center),
		).Children(func() {
			myui.Text(msg).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeSM.Size),
				style.TextColor(p.Faint),
			)
		})
	}
	el := myui.List(opts.Items, opts.Key, func(item T, r myui.ListRow) {
		if opts.RenderRow != nil {
			opts.RenderRow(item, r)
		}
	}).RowStyle(virtualListRowStyle)
	if opts.RowHeight > 0 {
		el.RowHeight(opts.RowHeight)
	}
	if opts.Selected != nil {
		el.Select(opts.Selected)
	}
	return el.Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Element
}

// ViewportWindow describes a bounded [Start, End) slice of items to mount for
// a scrollable list along with top and bottom spacer heights to preserve scroll geometry.
type ViewportWindow struct {
	Start          int
	End            int
	TopSpacerPx    float32
	BottomSpacerPx float32
}

// ComputeViewportWindow calculates a bounded visible window [Start, End) plus overscan
// from scrollY, viewportH, item count, and estimated row height. When anchorBottom is true
// and scrollY <= 0, the trailing items are mounted so recent chat/timeline items appear immediately.
func ComputeViewportWindow(total int, scrollY, viewportH, estRowH float32, overscan int, anchorBottom bool) ViewportWindow {
	if total <= 0 {
		return ViewportWindow{}
	}
	if estRowH <= 0 {
		estRowH = 72
	}
	if viewportH <= 0 {
		viewportH = 720
	}
	if overscan < 0 {
		overscan = 6
	}
	visibleCount := int(viewportH/estRowH) + 2
	maxMounted := max(visibleCount+2*overscan, 12)
	if total <= maxMounted {
		return ViewportWindow{Start: 0, End: total}
	}
	var start, end int
	if anchorBottom && scrollY <= 0 {
		end = total
		start = max(0, total-maxMounted)
	} else {
		first := max(0, int(scrollY/estRowH))
		start = max(0, first-overscan)
		end = min(total, start+maxMounted)
		if end-start < maxMounted {
			start = max(0, end-maxMounted)
		}
	}
	return ViewportWindow{
		Start:          start,
		End:            end,
		TopSpacerPx:    float32(start) * estRowH,
		BottomSpacerPx: float32(total-end) * estRowH,
	}
}

// RenderViewportSpacer emits a lightweight spacer box for unmounted items above/below a window.
func RenderViewportSpacer(height float32) {
	if height <= 0 {
		return
	}
	myui.Box().Style(style.Width(style.Percent(100)), style.Height(height), style.NoShrink(true))
}

// DataTableOptions configures a VibeValley-styled virtualized data table.
type DataTableOptions[T any, K comparable] struct {
	Items      []T
	Key        func(T) K
	Columns    []myui.TableColumn
	Selected   *myui.Signal[K]
	EmptyText  string
	RenderCell func(item T, col int)
}

// DataTable renders a virtualized resizable/sortable table built on mygo/ui's Table.
func DataTable[T any, K comparable](p design.Palette, opts DataTableOptions[T, K]) myui.Element {
	if len(opts.Items) == 0 {
		msg := opts.EmptyText
		if msg == "" {
			msg = "No rows"
		}
		return myui.Column().Style(
			style.Grow(1),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(design.DefaultRadii.MD),
			style.Padding(24),
			style.Align(style.Center),
			style.Justify(style.Center),
		).Children(func() {
			myui.Text(msg).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeSM.Size),
				style.TextColor(p.Faint),
			)
		})
	}
	el := myui.Table(opts.Items, opts.Key, opts.Columns, func(item T, col int) {
		if opts.RenderCell != nil {
			opts.RenderCell(item, col)
		}
	})
	if opts.Selected != nil {
		el.Select(opts.Selected)
	}
	return el.Style(
		style.Grow(1),
		style.MinHeight(0),
		style.MinWidth(0),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(design.DefaultRadii.MD),
	).Element
}

// TreeItemNode represents one node in a virtualized/collapsible tree view.
type TreeItemNode struct {
	ID       string
	Label    string
	Icon     string
	Badge    string
	Children []TreeItemNode
}

// TreeView renders a virtualized collapsible keyboard-navigable tree styled with VibeValley's palette.
func TreeView(p design.Palette, roots []TreeItemNode, selected *myui.Signal[string], onSelect func(id string)) myui.Element {
	el := myui.Tree(
		roots,
		func(n TreeItemNode) string { return n.ID },
		func(n TreeItemNode) []TreeItemNode { return n.Children },
		func(n TreeItemNode, r myui.TreeRow) {
			row := myui.Row().Label(n.Label).Style(style.Gap(6), style.MinWidth(0), style.Align(style.Center)).Children(func() {
				if n.Icon != "" {
					design.Icon(n.Icon, 14, p.Muted)
				}
				myui.Text(n.Label).Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(design.DefaultTypography.SizeSM.Size),
					style.SingleLine(true),
					style.TextColor(p.Ink),
				)
				if n.Badge != "" {
					design.Tag(n.Badge, design.TagToneNeutral, p)
				}
			})
			id := n.ID
			row.OnClick(func() {
				if r.HasChildren() {
					r.Toggle()
				}
				if onSelect != nil {
					if selected != nil {
						selected.Set(id)
					}
					onSelect(id)
				}
			})
		},
	)
	if selected != nil {
		el.Select(selected)
	}
	return el.Style(
		style.Grow(1),
		style.MinHeight(0),
		style.MinWidth(0),
		style.Background(p.Side),
		style.Padding(4),
		style.Radius(design.DefaultRadii.MD),
	).Element
}

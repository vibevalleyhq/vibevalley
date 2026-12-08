// Package widgets provides VibeValley's Tier 2 native GPU UI widgets built on kit/ui/components
// and github.com/egoist/mygo/ui (v1.0.0-beta.4): virtualized List/Table/Tree, rich Markdown renderer,
// code & diff widgets, block text editor primitive, toast stack, modal dialogs, and command palette.
package widgets

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// VirtualListOptions configures a VibeValley-styled virtualized list.
type VirtualListOptions[T any, K comparable] struct {
	Items     []T
	Key       func(T) K
	Selected  *myui.Signal[K]
	EmptyText string
	RenderRow func(item T, r myui.ListRow)
}

// VirtualList renders a virtualized scrollable list styled with VibeValley's palette.
func VirtualList[T any, K comparable](p components.Palette, opts VirtualListOptions[T, K]) myui.Element {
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
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(components.DefaultTypography.SizeSM.Size),
				style.TextColor(p.Faint),
			)
		})
	}
	el := myui.List(opts.Items, opts.Key, func(item T, r myui.ListRow) {
		if opts.RenderRow != nil {
			opts.RenderRow(item, r)
		}
	})
	if opts.Selected != nil {
		el.Select(opts.Selected)
	}
	return el.Style(style.Grow(1)).Element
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
func DataTable[T any, K comparable](p components.Palette, opts DataTableOptions[T, K]) myui.Element {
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
			style.Radius(components.DefaultRadii.MD),
			style.Padding(24),
			style.Align(style.Center),
			style.Justify(style.Center),
		).Children(func() {
			myui.Text(msg).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(components.DefaultTypography.SizeSM.Size),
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
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(components.DefaultRadii.MD),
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
func TreeView(p components.Palette, roots []TreeItemNode, selected *myui.Signal[string], onSelect func(id string)) myui.Element {
	el := myui.Tree(
		roots,
		func(n TreeItemNode) string { return n.ID },
		func(n TreeItemNode) []TreeItemNode { return n.Children },
		func(n TreeItemNode, r myui.TreeRow) {
			row := myui.Row().Label(n.Label).Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if n.Icon != "" {
					components.Icon(n.Icon, 14, p.Muted)
				}
				myui.Text(n.Label).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(components.DefaultTypography.SizeSM.Size),
					style.TextColor(p.Ink),
				)
				if n.Badge != "" {
					components.PillBadge(n.Badge, p)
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
		style.Background(p.Side),
		style.Padding(4),
		style.Radius(components.DefaultRadii.MD),
	).Element
}

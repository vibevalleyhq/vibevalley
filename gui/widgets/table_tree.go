package widgets

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// DataTableOptions configures a VibeValley-styled virtualized data table.
type DataTableOptions[T any, K comparable] struct {
	Items       []T
	Key         func(T) K
	Columns     []myui.TableColumn
	Selected    *myui.Signal[K]
	ScrollState *myui.ScrollState
	EmptyText   string
	RenderCell  func(item T, col int)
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
			design.Text(msg, design.RoleMuted, p, style.TextColor(p.Faint))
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
	if opts.ScrollState != nil {
		el.Element.TrackScroll(opts.ScrollState)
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
				design.Text(n.Label, design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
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

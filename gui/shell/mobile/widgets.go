// Package mobile provides VibeValley's Paper-themed mobile touch UI primitives
// built on github.com/egoist/mygo/ui/mobile and gui/design.
// Desktop binaries do not import this package and pay zero binary size for it.
package shell

import (
	"strconv"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymobile "github.com/egoist/mygo/ui/mobile"
	"vibevalley.dev/vibevalley/gui/design"
)

// TabSpec describes one destination tab in the mobile bottom navigation bar.
type TabSpec struct {
	ID    string
	Label string
	Icon  string
	Badge int
}

var (
	topBarBase = style.Of(
		style.Width(style.Fill),
		style.Height(48),
		style.PaddingX(12),
		style.Gap(8),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.BorderWidth(1),
		style.NoShrink(true),
	)
	cardBase = style.Of(
		style.Width(style.Fill),
		style.Padding(12),
		style.Gap(8),
		style.Radius(12),
		style.BorderWidth(1),
	)
	tapCardBase = style.Of(
		style.Direction(style.Vertical),
		style.Width(style.Fill),
		style.Padding(12),
		style.Gap(6),
		style.Radius(12),
		style.BorderWidth(1),
	)
	emptyStateBase = style.Of(
		style.Grow(1),
		style.Width(style.Fill),
		style.Padding(24),
		style.Gap(10),
		style.Align(style.Center),
		style.Justify(style.Center),
	)
)

// TopBar renders a mobile navigation header styled with Paper palette tokens.
func TopBar(title string, leading, trailing func(), p design.Palette) myui.Element {
	return myui.Row().
		Label("mobile-top-bar").
		BaseStyle(
			topBarBase,
			style.Background(p.Elevated),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(6), style.MinWidth(44)).Children(func() {
				if leading != nil {
					leading()
				}
			})
			myui.Text(title).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(16),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			myui.Row().Style(style.Align(style.Center), style.Justify(style.End), style.Gap(6), style.MinWidth(44)).Children(func() {
				if trailing != nil {
					trailing()
				}
			})
		})
}

// BottomTabs renders a native-feel mobile bottom tab bar backed by mygo/ui/mobile.BottomBar
// and VibeValley's compiled vector icons.
func BottomTabs(selected *myui.Signal[int], specs []TabSpec, _ design.Palette) myui.Element {
	btns := make([]mymobile.BarButton, len(specs))
	for i, sp := range specs {
		iconName := sp.Icon
		badge := ""
		if sp.Badge > 0 {
			badge = strconv.Itoa(sp.Badge)
		}
		btns[i] = mymobile.BarButton{
			Label: sp.Label,
			Badge: badge,
			Icon: func(pt *myui.Painter, r myui.Rect, col style.Color) {
				design.DrawIcon(pt, iconName, r, col)
			},
		}
	}
	return mymobile.BottomBar(selected, btns...).Label("mobile-bottom-tabs")
}

// BottomSheet mounts a draggable bottom sheet over the current mobile screen.
func BottomSheet(open *myui.Signal[bool], label string, detents []float32, p design.Palette, content func()) {
	if len(detents) == 0 {
		detents = []float32{0.58, 0.92}
	}
	mymobile.Sheet(open, mymobile.SheetOptions{
		Detents:    detents,
		Background: p.Elevated,
		Label:      label,
	}, content)
}

// SwipeCard wraps a mobile list card in a finger-swipeable action row.
func SwipeCard(state *mymobile.SwipeState, leading, trailing []mymobile.SwipeAction, content func()) myui.Element {
	return mymobile.SwipeRow(state, mymobile.SwipeOptions{
		Leading:  leading,
		Trailing: trailing,
	}, content)
}

// Card renders a non-interactive rounded Paper surface card.
func Card(label string, p design.Palette, children func()) myui.Element {
	return myui.Column().
		Label(label).
		BaseStyle(
			cardBase,
			style.Background(p.Elevated),
			style.BorderColor(p.Line),
		).
		Children(children)
}

// TapCard renders a touch-interactive rounded Paper surface card; chain .OnClick(fn) to handle taps.
func TapCard(label string, p design.Palette, children func()) myui.Element {
	return myui.ButtonBase().
		Label(label).
		BaseStyle(
			tapCardBase,
			style.Background(p.Elevated),
			style.BorderColor(p.Line),
			style.Pressed(style.Background(p.Selected)),
		).
		Children(children)
}

// EmptyState renders a centered Paper empty-state placeholder for mobile screens.
func EmptyState(icon, message string, p design.Palette) myui.Element {
	return myui.Column().
		Label("mobile-empty-"+icon).
		BaseStyle(emptyStateBase).
		Children(func() {
			design.Icon(icon, 28, p.Muted)
			myui.Text(message).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(13),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(p.Muted),
			)
		})
}

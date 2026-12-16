package shell

import (
	"maps"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

func (it NavItem) pinnable() bool {
	switch it.Route {
	case RouteSessions, RouteMedia, RouteRuntimes, RouteAgents:
		return true
	}
	return false
}

func (s *Shell) railVisible(it NavItem) bool {
	if it.Group == "debug" {
		return s.DebugEnabled
	}
	s.mu.RLock()
	pinned, set := s.railPins[it.Route]
	s.mu.RUnlock()
	if it.pinnable() && set {
		return pinned
	}
	return it.Group != "more"
}

func (s *Shell) setRailPin(route RouteID, pin bool) {
	s.mu.Lock()
	pins := maps.Clone(s.railPins)
	if pins == nil {
		pins = make(map[RouteID]bool)
	}
	pins[route] = pin
	s.railPins = pins
	s.scheduleLayoutPrefsSaveLocked()
	s.mu.Unlock()
	s.BumpChrome()
}

func (s *Shell) renderMore(compact bool, p design.Palette) {
	menu := design.Menu(myui.NewSignal(false), p)
	title, icon := locales.RailMore(), "more"
	fg, bg := p.Muted, style.Transparent
	for _, it := range DefaultNavItems {
		if it.pinnable() && !s.railVisible(it) && s.navItemActive(it) {
			title, icon = s.navItemTitle(it), it.Icon
			fg, bg = p.OnRail, p.RailActive
		}
	}
	w, h := float32(64), float32(50)
	if compact {
		w, h = 40, 40
	}
	menu.Trigger.Label(locales.RailMore()).Key("more-tools").Tooltip(title).Style(
		style.Direction(style.Vertical), style.Width(w), style.Height(h), style.PaddingX(2), style.NoShrink(true),
		style.Background(bg), style.Hover(style.Background(p.Hover)), style.Radius(design.DefaultRadii.LG),
		style.Align(style.Center), style.Justify(style.Center), style.Gap(2), style.Cursor(style.CursorPointer),
	).Children(func() {
		design.Icon(icon, 20, fg)
		if !compact {
			design.EllipsisText(title, design.FontSans(), style.FontSize(design.DefaultTypography.Size2XS.Size), style.TextColor(fg), style.MaxWidth(60))
		}
	})
	menu.Popup(254, func() {
		for _, it := range DefaultNavItems {
			if !it.pinnable() {
				continue
			}
			pinned := s.railVisible(it)
			action := locales.RailPin()
			if pinned {
				action = locales.RailUnpin()
			}
			myui.Row().Style(style.Align(style.Center), style.Width(style.Fill)).Children(func() {
				menu.Item(it.Icon, s.navItemTitle(it), "", false, func() { s.Navigate(string(it.Route)) }).Style(style.Grow(1))
				design.ActionButton(action, design.ButtonGhost, p).Label(action + " · " + s.navItemTitle(it)).OnClick(func() { s.setRailPin(it.Route, !pinned); menu.Close() })
			})
		}
	})
}

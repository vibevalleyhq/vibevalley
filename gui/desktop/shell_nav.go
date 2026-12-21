package desktop

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

func (s *Shell) destinationName(route RouteID) string {
	switch route {
	case RouteInbox:
		return locales.InboxInbox()
	case RouteDashboard:
		return locales.WebBasePlaceDashboardLabel()
	case RouteSessions:
		return locales.DashboardRuns()
	case RouteBoard:
		return locales.WebBasePlaceIssuesLabel()
	case RouteProjects:
		return locales.WebBasePlaceWorkspaceName()
	case RouteChannels:
		return locales.WebBasePlaceChatLabel()
	case RouteNotes:
		return locales.WebBasePlaceContentLabel()
	}
	for _, it := range DefaultNavItems {
		if it.Route == route {
			return s.navItemTitle(it)
		}
	}
	return strings.TrimPrefix(string(route), "/")
}

func (s *Shell) renderReturn(p design.Palette) {
	myui.Dynamic(func() {
		_ = s.ChromeRev.Get()
		if s.RouteSig.Get() == RouteBoard && s.CurrentObject != nil && s.CurrentObject(RouteBoard) != "" {
			return
		}
		if label := s.ReturnLabel(); label != "" {
			myui.Row().Style(style.NoShrink(true), style.Height(32), style.Align(style.Center), style.PaddingX(12), style.Background(p.Page)).Children(func() {
				design.ActionButtonWithIcon("back", label, design.ButtonGhost, p).OnClick(func() { s.ReturnToSource() })
			})
		}
	})
}

func (s *Shell) NewLabel() string {
	if s.Route == RouteNotes {
		if s.LocaleCode() == "en" {
			return "New Note"
		}
		return "新建笔记"
	}
	if s.LocaleCode() == "en" {
		return "New Chat"
	}
	return "新建对话"
}

func (s *Shell) NewItem() {
	if s.Env.Layers.Len() != 0 || s.PaletteState.Open.Peek() {
		return
	}
	if s.Route == RouteNotes {
		if s.OnNewNote != nil {
			s.OnNewNote()
		}
		return
	}
	s.invokeHook(func() func() { return s.OnNewChat }, func() { s.Navigate(string(RouteProjects)) })
}

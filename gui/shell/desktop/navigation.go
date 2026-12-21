package shell

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Each window owns its return path. Pages retain their own drafts, filters and scroll states.
type returnPoint struct {
	route  RouteID
	sub    string
	object string
}

// CurrentRoute reads the route from background tasks without touching UI signals.
func (s *Shell) CurrentRoute() RouteID {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Route
}

// RecordSelection follows in-page changes such as stepping to the next issue.
// It never creates a new return point or changes another page's subroute.
func (s *Shell) RecordSelection(route RouteID, id string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Route != route {
		return
	}
	s.navigationEpoch.Add(1)
	s.SubRoute = ""
	if id != "" {
		s.SubRoute = "/" + id
	}
}

func (s *Shell) unavailable(route RouteID) {
	title, body := "无法打开", "目标已移除或尚未同步。请刷新后重试。"
	if s.LocaleCode() == "en" {
		title, body = "Unable to open", "This item was removed or has not synced yet. Refresh and try again."
	}
	s.NotifyInfo(title+" · "+s.destinationName(route), body)
}

// BeginTarget guards asynchronous link resolution against later navigation.
func (s *Shell) BeginTarget() func() bool {
	epoch := s.navigationEpoch.Add(1)
	route := s.Route
	origin := ""
	if s.CurrentObject != nil {
		origin = s.CurrentObject(route)
	}
	return func() bool {
		return s.navigationEpoch.Load() == epoch && route == s.Route &&
			(s.CurrentObject == nil || s.CurrentObject(route) == origin)
	}
}

// OpenTarget selects a real page object before changing the visible route.
func (s *Shell) OpenTarget(route RouteID, id string) {
	current := s.BeginTarget()
	id = strings.TrimSpace(id)
	if id != "" && s.OnSelectTarget != nil && s.OnSelectTarget(route, id) {
		s.NavigateFrom(string(route) + "/" + id)
		return
	}
	// Linked notes may not appear in the tree, e.g. a newly created issue body.
	if route == RouteNotes && id != "" && s.Bridge != nil && s.OnLinkedNote != nil {
		RequestServer(s, "resolve-linked-note", 5*time.Second, protocol.EndpointNoteGet, protocol.NoteGetInput{ID: protocol.NoteId(id)}, func(n protocol.Note, err error) {
			if !current() {
				return
			}
			if err != nil || string(n.ID) != id {
				s.unavailable(route)
				return
			}
			s.OnLinkedNote(n)
			s.NavigateFrom(string(route) + "/" + id)
		})
		return
	}
	s.unavailable(route)
}

// OpenSession routes a session ID directly to its real host context:
// issue-bound sessions open on Board, channel-bound sessions open on Channels,
// and workspace/project sessions open in Projects.
func (s *Shell) OpenSession(sessionID string) {
	if s == nil {
		return
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		s.NavigateFrom(string(RouteProjects))
		return
	}
	if s.OnOpenSession != nil && s.OnOpenSession(sid) {
		return
	}
	if s.Bridge != nil {
		if ss := s.Bridge.Sessions(); ss != nil {
			for _, sess := range ss.Sessions {
				if string(sess.Id) != sid {
					continue
				}
				if sess.Issue != nil && strings.TrimSpace(*sess.Issue) != "" {
					s.OpenTarget(RouteBoard, strings.TrimSpace(*sess.Issue))
					return
				}
				if sess.Channel != nil && strings.TrimSpace(*sess.Channel) != "" {
					s.OpenTarget(RouteChannels, strings.TrimSpace(*sess.Channel))
					return
				}
				break
			}
		}
	}
	s.NavigateFrom(string(RouteProjects) + "/" + sid)
}

func (s *Shell) OpenIssueNumber(number uint32) {
	if s.Bridge != nil {
		if board := s.Bridge.Board(); board != nil {
			for _, issue := range board.Issues {
				if issue.Number == int64(number) {
					s.OpenTarget(RouteBoard, string(issue.Id))
					return
				}
			}
		}
	}
	s.unavailable(RouteBoard)
}

// NavigateFrom is for following a link or bringing a draft to another page.
// Switching sections explicitly via Navigate starts a fresh return path.
func (s *Shell) NavigateFrom(path string) {
	if path == "" {
		return
	}
	s.mu.RLock()
	prev := returnPoint{route: s.Route, sub: s.SubRoute}
	s.mu.RUnlock()
	if path != string(prev.route) && !strings.HasPrefix(path, string(prev.route)+"/") {
		if s.CurrentObject != nil {
			prev.object = s.CurrentObject(prev.route)
		}
		s.mu.Lock()
		s.sources = append(s.sources, prev)
		s.mu.Unlock()
	}
	s.navigate(path, true)
}

func (s *Shell) ReturnToSource() bool {
	s.mu.Lock()
	n := len(s.sources)
	if n == 0 {
		s.mu.Unlock()
		return false
	}
	prev := s.sources[n-1]
	s.sources = s.sources[:n-1]
	s.mu.Unlock()
	if prev.object != "" && s.OnSelectTarget != nil && !s.OnSelectTarget(prev.route, prev.object) {
		s.unavailable(prev.route)
		prev.sub = ""
	}
	s.navigate(string(prev.route)+prev.sub, true)
	return true
}

func (s *Shell) destinationName(route RouteID) string {
	switch route {
	case RouteInbox:
		return locales.InboxInbox()
	case RouteDashboard:
		return locales.WebBasePlaceDashboardLabel()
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

// ReturnLabel can be used by detail views with their own back control.
func (s *Shell) ReturnLabel() string {
	s.mu.RLock()
	if len(s.sources) == 0 {
		s.mu.RUnlock()
		return ""
	}
	prev := s.sources[len(s.sources)-1]
	s.mu.RUnlock()
	name := s.destinationName(prev.route)
	if prev.route == RouteBoard && s.Bridge != nil && prev.object != "" {
		if b := s.Bridge.Board(); b != nil {
			for _, issue := range b.Issues {
				if string(issue.Id) == prev.object {
					name = fmt.Sprintf("%s #%d", name, issue.Number)
					break
				}
			}
		}
	}
	if s.LocaleCode() == "en" {
		return "Back to " + name
	}
	return "返回" + name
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

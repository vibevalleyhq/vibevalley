package state

import (
	"context"
	"fmt"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type returnPoint struct {
	route  RouteID
	sub    string
	object string
}

// ParseRoutePath normalizes a raw route/URL path (preserving optional query string) into
// its canonical RouteID, sub-route path (without query), and canonical router location.
func ParseRoutePath(raw string) (route RouteID, sub string, canonical string) {
	p := strings.TrimSpace(raw)
	if p == "" {
		return RouteBoard, "", string(RouteBoard)
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	pathPart, rawQuery, hasQuery := strings.Cut(p, "?")
	switch {
	case strings.HasPrefix(pathPart, "/dashboard"):
		route = RouteDashboard
		sub = strings.TrimPrefix(pathPart, "/dashboard")
	case strings.HasPrefix(pathPart, "/board"), strings.HasPrefix(pathPart, "/issues"):
		route = RouteBoard
		sub = strings.TrimPrefix(strings.TrimPrefix(pathPart, "/board"), "/issues")
	case strings.HasPrefix(pathPart, "/projects"), strings.HasPrefix(pathPart, "/repos"), strings.HasPrefix(pathPart, "/workspace"):
		route = RouteProjects
		sub = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(pathPart, "/projects"), "/repos"), "/workspace")
	case strings.HasPrefix(pathPart, "/channels"), strings.HasPrefix(pathPart, "/chat"):
		route = RouteChannels
		sub = strings.TrimPrefix(strings.TrimPrefix(pathPart, "/channels"), "/chat")
	case strings.HasPrefix(pathPart, "/inbox"):
		route = RouteInbox
		sub = strings.TrimPrefix(pathPart, "/inbox")
	case strings.HasPrefix(pathPart, "/notes"):
		route = RouteNotes
		sub = strings.TrimPrefix(pathPart, "/notes")
	case strings.HasPrefix(pathPart, "/media"), strings.HasPrefix(pathPart, "/library"):
		route = RouteMedia
		sub = strings.TrimPrefix(strings.TrimPrefix(pathPart, "/media"), "/library")
	case strings.HasPrefix(pathPart, "/farm"):
		route = RouteFarm
		sub = strings.TrimPrefix(pathPart, "/farm")
	case strings.HasPrefix(pathPart, "/runtimes"):
		route = RouteRuntimes
		sub = strings.TrimPrefix(pathPart, "/runtimes")
	case strings.HasPrefix(pathPart, "/agents"), strings.HasPrefix(pathPart, "/team"):
		route = RouteAgents
		sub = strings.TrimPrefix(strings.TrimPrefix(pathPart, "/agents"), "/team")
	case strings.HasPrefix(pathPart, "/story"):
		route = RouteStory
		sub = strings.TrimPrefix(pathPart, "/story")
	case strings.HasPrefix(pathPart, "/settings"):
		route = RouteSettings
		sub = strings.TrimPrefix(pathPart, "/settings")
	case strings.HasPrefix(pathPart, "/dev"):
		route = RouteDev
		sub = strings.TrimPrefix(pathPart, "/dev")
	default:
		route = RouteBoard
		sub = pathPart
	}
	canonical = string(route) + sub
	if hasQuery && rawQuery != "" {
		canonical += "?" + rawQuery
	}
	return route, sub, canonical
}

// RouteDisplayName returns the canonical localized display name for a top-level RouteID.
func RouteDisplayName(route RouteID) string {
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
	case RouteMedia:
		return locales.WebBasePlaceMediaLabel()
	case RouteFarm:
		return locales.WebBasePlaceFarmLabel()
	case RouteRuntimes:
		return locales.RuntimesRuntimes()
	case RouteAgents:
		return locales.WebBasePlaceTeamLabel()
	case RouteStory:
		return "Story"
	case RouteSettings:
		return locales.WebBasePlaceSettingsLabel()
	case RouteDev:
		return "Dev"
	default:
		return strings.TrimPrefix(string(route), "/")
	}
}

// CurrentRoute reads the active top-level RouteID safely from any goroutine or handler
// without subscribing to UI signals.
func (a *App) CurrentRoute() RouteID {
	if a == nil {
		return RouteBoard
	}
	a.mu.RLock()
	r := a.lastRoute
	a.mu.RUnlock()
	if r == "" {
		return RouteBoard
	}
	return r
}

// CurrentSubRoute reads the active sub-route (without query string) safely without subscribing
// to UI signals.
func (a *App) CurrentSubRoute() string {
	if a == nil {
		return ""
	}
	a.mu.RLock()
	sub := a.lastSubRoute
	a.mu.RUnlock()
	return sub
}

// CurrentRouteReactive derives the active top-level RouteID reactively from Store.Router.Path().
func (a *App) CurrentRouteReactive() RouteID {
	if a == nil {
		return RouteBoard
	}
	if a.Store != nil && a.Store.Router != nil {
		route, _, _ := ParseRoutePath(a.Store.Router.Path())
		return route
	}
	return a.CurrentRoute()
}

// CurrentRoutePath derives the active (RouteID, subRoute) reactively from Store.Router.Path().
func (a *App) CurrentRoutePath() (RouteID, string) {
	if a == nil {
		return RouteBoard, ""
	}
	if a.Store != nil && a.Store.Router != nil {
		route, sub, _ := ParseRoutePath(a.Store.Router.Path())
		return route, sub
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.lastRoute, a.lastSubRoute
}

// Navigate switches the active route and optional sub-route / query string, clearing any return trail.
func (a *App) Navigate(path string) {
	a.navigate(path, false)
}

// NavigateFrom navigates while recording the previous route on the return stack.
func (a *App) NavigateFrom(path string) {
	if a == nil || path == "" {
		return
	}
	a.mu.RLock()
	prev := returnPoint{route: a.lastRoute, sub: a.lastSubRoute}
	a.mu.RUnlock()
	pathNoQuery, _, _ := strings.Cut(strings.TrimSpace(path), "?")
	if pathNoQuery != string(prev.route) && !strings.HasPrefix(pathNoQuery, string(prev.route)+"/") {
		if a.CurrentObject != nil {
			prev.object = a.CurrentObject(prev.route)
		}
		a.mu.Lock()
		a.sources = append(a.sources, prev)
		a.mu.Unlock()
	}
	a.navigate(path, true)
}

func (a *App) navigate(path string, retainSource bool) {
	if a == nil {
		return
	}
	p := strings.TrimSpace(path)
	if p == "" {
		return
	}
	_, _, canonical := ParseRoutePath(p)
	hadSources := false
	if !retainSource {
		a.mu.Lock()
		hadSources = len(a.sources) > 0
		a.sources = nil
		a.mu.Unlock()
	}
	if a.Store != nil && a.Store.Router != nil {
		a.Store.Router.Push(canonical)
	}
	if !a.applyLocation(canonical) && hadSources {
		a.BumpChrome()
	}
}

// applyLocation synchronizes App's single-direction location snapshot from Store.Router
// and fires navigation hooks at most once per distinct location transition.
func (a *App) applyLocation(loc string) bool {
	if a == nil || strings.TrimSpace(loc) == "" {
		return false
	}
	nextRoute, nextSub, canonical := ParseRoutePath(loc)
	a.mu.Lock()
	if a.lastLocation == canonical {
		a.mu.Unlock()
		return false
	}
	prevRoute := a.lastRoute
	a.lastLocation = canonical
	a.lastRoute = nextRoute
	a.lastSubRoute = nextSub
	a.mu.Unlock()

	a.navigationEpoch.Add(1)
	if a.Port.OnRouteNavigated != nil {
		a.Port.OnRouteNavigated(prevRoute, nextRoute)
	}
	if a.Port.OnLocationChanged != nil {
		a.Port.OnLocationChanged(canonical)
	}
	a.BumpChrome()
	return true
}

// SyncLocationFromRouter reconciles App state when ui.Router changes via Back/Forward/Push.
func (a *App) SyncLocationFromRouter(loc string) {
	a.applyLocation(loc)
}

// RecordSelection follows in-page selection changes without creating a new return point
// or firing external URL location handlers.
func (a *App) RecordSelection(route RouteID, id string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	if a.lastRoute != route {
		a.mu.Unlock()
		return
	}
	nextSub := ""
	if id != "" {
		nextSub = "/" + id
	}
	canonical := string(route) + nextSub
	a.lastSubRoute = nextSub
	a.lastLocation = canonical
	a.mu.Unlock()

	a.navigationEpoch.Add(1)
	if a.Store != nil && a.Store.Router != nil {
		a.Store.Router.Replace(canonical)
	}
}

func (a *App) unavailable(route RouteID) {
	title, body := "无法打开", "目标已移除或尚未同步。请刷新后重试。"
	if a.LocaleCode() == "en" {
		title, body = "Unable to open", "This item was removed or has not synced yet. Refresh and try again."
	}
	a.NotifyInfo(title+" · "+RouteDisplayName(route), body)
}

// BeginTarget guards asynchronous link resolution against later navigation.
func (a *App) BeginTarget() func() bool {
	if a == nil {
		return func() bool { return false }
	}
	epoch := a.navigationEpoch.Add(1)
	route := a.CurrentRoute()
	origin := ""
	if a.CurrentObject != nil {
		origin = a.CurrentObject(route)
	}
	return func() bool {
		return a.navigationEpoch.Load() == epoch && route == a.CurrentRoute() &&
			(a.CurrentObject == nil || a.CurrentObject(route) == origin)
	}
}

// OpenTarget selects a real page object before changing the visible route.
func (a *App) OpenTarget(route RouteID, id string) {
	if a == nil {
		return
	}
	current := a.BeginTarget()
	id = strings.TrimSpace(id)
	if id != "" && a.OnSelectTarget != nil && a.OnSelectTarget(route, id) {
		a.NavigateFrom(string(route) + "/" + id)
		return
	}
	if route == RouteNotes && id != "" && a.Bridge != nil && a.OnLinkedNote != nil {
		a.RunAsync("resolve-linked-note", func(parentCtx context.Context) {
			ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
			n, err := a.Bridge.Call(ctx, protocol.OpNoteGet, protocol.NoteGetInput{ID: protocol.NoteId(id)})
			cancel()
			a.UpdateOnMain(func() {
				if !current() {
					return
				}
				if err != nil || string(n.ID) != id {
					a.unavailable(route)
					return
				}
				a.OnLinkedNote(n)
				a.NavigateFrom(string(route) + "/" + id)
			})
		})
		return
	}
	a.unavailable(route)
}

// OpenSession routes a session ID directly to its real host context:
// issue-bound sessions open on Board, channel-bound sessions open on Channels,
// and workspace/project sessions open in Projects.
func (a *App) OpenSession(sessionID string) {
	if a == nil {
		return
	}
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		a.NavigateFrom(string(RouteProjects))
		return
	}
	if a.Port.OpenSession != nil && a.Port.OpenSession(sid) {
		return
	}
	if a.Store != nil && a.Store.Sessions != nil {
		for _, sess := range a.Store.Sessions.Peek().Sessions {
			if string(sess.Id) != sid {
				continue
			}
			if sess.Issue != nil && strings.TrimSpace(*sess.Issue) != "" {
				a.OpenTarget(RouteBoard, strings.TrimSpace(*sess.Issue))
				return
			}
			if sess.Channel != nil && strings.TrimSpace(*sess.Channel) != "" {
				a.OpenTarget(RouteChannels, strings.TrimSpace(*sess.Channel))
				return
			}
			break
		}
	}
	a.NavigateFrom(string(RouteProjects) + "/" + sid)
}

// OpenIssueNumber resolves an issue by its human number and opens it on the Board route.
func (a *App) OpenIssueNumber(number uint32) {
	if a == nil {
		return
	}
	if a.Store != nil && a.Store.Board != nil {
		board := a.Store.Board.Peek()
		for _, issue := range board.Issues {
			if issue.Number == int64(number) {
				a.OpenTarget(RouteBoard, string(issue.Id))
				return
			}
		}
	}
	a.unavailable(RouteBoard)
}

// ReturnToSource pops the return stack and restores the originating route and object.
func (a *App) ReturnToSource() bool {
	if a == nil {
		return false
	}
	a.mu.Lock()
	n := len(a.sources)
	if n == 0 {
		a.mu.Unlock()
		return false
	}
	prev := a.sources[n-1]
	a.sources = a.sources[:n-1]
	a.mu.Unlock()
	if prev.object != "" && a.OnSelectTarget != nil && !a.OnSelectTarget(prev.route, prev.object) {
		a.unavailable(prev.route)
		prev.sub = ""
	}
	target := string(prev.route) + prev.sub
	if a.Store != nil && a.Store.Router != nil && myui.Untrack(a.Store.Router.CanGoBack) {
		a.Store.Router.Back()
		if myui.Untrack(a.Store.Router.Path) != target {
			a.Store.Router.Replace(target)
		}
		if !a.applyLocation(target) {
			a.BumpChrome()
		}
		return true
	}
	a.navigate(target, true)
	return true
}

// ReturnLabel returns the localized back button label for the top of the return stack.
func (a *App) ReturnLabel() string {
	if a == nil {
		return ""
	}
	a.mu.RLock()
	if len(a.sources) == 0 {
		a.mu.RUnlock()
		return ""
	}
	prev := a.sources[len(a.sources)-1]
	a.mu.RUnlock()
	name := RouteDisplayName(prev.route)
	if prev.route == RouteBoard && a.Store != nil && a.Store.Board != nil && prev.object != "" {
		board := a.Store.Board.Peek()
		for _, issue := range board.Issues {
			if string(issue.Id) == prev.object {
				name = fmt.Sprintf("%s #%d", name, issue.Number)
				break
			}
		}
	}
	if a.LocaleCode() == "en" {
		return "Back to " + name
	}
	return "返回" + name
}

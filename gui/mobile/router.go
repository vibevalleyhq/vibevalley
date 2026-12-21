package mobile

import (
	"fmt"
	"net/url"
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// RouteName returns the canonical current router path (e.g. "/inbox", "/board/iss_1").
func (a *App) RouteName() string {
	p := myui.Untrack(a.Store.Router.Path)
	if p == "" {
		return "/inbox"
	}
	return p
}

// ActiveTabIndex returns the tab index corresponding to the current router path.
func (a *App) ActiveTabIndex() int {
	return tabForPathOrDefault(myui.Untrack(a.Store.Router.Path))
}

// ActiveIssueID returns the issue ID when on /board/{issueId}, or "".
func (a *App) ActiveIssueID() string {
	return issueIDForPath(myui.Untrack(a.Store.Router.Path))
}

// IssueDetailOpen reports whether an issue detail route (/board/{issueId}) is currently shown.
func (a *App) IssueDetailOpen() bool {
	return a.ActiveIssueID() != ""
}

// Navigate switches the active mobile route by route slug or tab name.
func (a *App) Navigate(route string) {
	trimmed := strings.TrimSpace(route)
	clean := "/" + strings.Trim(strings.ToLower(trimmed), "/")
	switch clean {
	case "/inbox":
		a.Store.Router.Replace("/inbox")
	case "/chat", "/channels":
		a.Store.Router.Replace("/chat")
	case "/board", "/issues":
		a.Store.Router.Replace("/board")
	case "/notes":
		a.Store.Router.Replace("/notes")
	case "/farm":
		a.Store.Router.Replace("/farm")
	case "/pairing":
		a.Store.Router.Replace("/pairing")
	case "/pair", "/connect", "/settings":
		a.PairingSheetOpen.Set(true)
	default:
		if strings.HasPrefix(clean, "/board/") || strings.HasPrefix(clean, "/chat/") || strings.HasPrefix(clean, "/notes/") {
			a.Store.Router.Push(trimmed)
		}
	}
	device.HapticSelection()
}

// OpenIssue pushes /board/{issueId}?from=<tab> onto the router stack so the originating tab
// is driven purely by route query params without shadow state.
func (a *App) OpenIssue(issueID string) {
	id := strings.TrimSpace(issueID)
	if id == "" {
		return
	}
	cur := myui.Untrack(a.Store.Router.Path)
	fromSlug := myui.Untrack(func() string { return a.Store.Router.Query("from") })
	if issueIDForPath(cur) == "" || fromSlug == "" {
		fromSlug = tabSlug(tabForPathOrDefault(cur))
	}
	a.Store.Router.Push("/board/" + url.PathEscape(id) + "?from=" + url.QueryEscape(fromSlug))
	device.HapticSelection()
}

func (a *App) issueSourceTab() int {
	from := myui.Untrack(func() string { return a.Store.Router.Query("from") })
	return tabForSlug(from)
}

// IssueBackLabel names the page restored by CloseIssue.
func (a *App) IssueBackLabel() string { return locales.MobileReturnTo(a.tabTitle(a.issueSourceTab())) }

// CloseIssue pops the issue detail route back to the originating page.
func (a *App) CloseIssue() {
	if myui.Untrack(a.Store.Router.CanGoBack) {
		a.Store.Router.Back()
		return
	}
	a.Store.Router.Replace(tabPath(a.issueSourceTab()))
}

// OpenChannel navigates to /chat/{channelId}, pushing from non-chat pages or replacing between channels.
func (a *App) OpenChannel(channelID string) {
	id := strings.TrimSpace(channelID)
	if id == "" {
		a.Store.Router.Replace("/chat")
		device.HapticSelection()
		return
	}
	target := "/chat/" + url.PathEscape(id)
	cur := myui.Untrack(a.Store.Router.Path)
	if channelIDForPath(cur) != "" {
		a.Store.Router.Replace(target)
	} else {
		a.Store.Router.Push(target)
	}
	device.HapticSelection()
}

// CloseChannel pops the channel detail route back to the previous page (or /inbox).
func (a *App) CloseChannel() {
	if myui.Untrack(a.Store.Router.CanGoBack) {
		a.Store.Router.Back()
		return
	}
	a.Store.Router.Replace("/inbox")
}

// OpenNote pushes /notes/{noteId} onto the router stack.
func (a *App) OpenNote(n protocol.Note) {
	a.notes.rememberMeta(n)
	a.notes.notice.Set("")
	a.Store.Router.Push("/notes/" + url.PathEscape(string(n.ID)))
	device.HapticSelection()
}

// CloseNote pops the note detail route back to /notes.
func (a *App) CloseNote() {
	a.notes.notice.Set("")
	if myui.Untrack(a.Store.Router.CanGoBack) {
		a.Store.Router.Back()
		return
	}
	a.Store.Router.Replace("/notes")
}

func (a *App) activeChannelParam() string {
	if id := channelIDForPath(myui.Untrack(a.Store.Router.Path)); id != "" {
		return id
	}
	return myui.Untrack(func() string { return a.Store.Router.Query("channel") })
}

func (a *App) renderRoute(rt *myui.Route, p design.Palette) {
	switch {
	case rt.Match("/pairing"):
		rt.Title(locales.MobilePairTitle())
		a.renderPairing(p)
	case rt.Match("/inbox"):
		rt.Title(locales.MobileTabInbox())
		a.inbox.render(a, p)
	case rt.Match("/board"):
		rt.Title(locales.MobileTabBoard())
		a.board.renderList(a, p)
	case rt.Match("/board/{issueId}"):
		issueID := rt.Param("issueId")
		rt.HideTabs(true)
		rt.Title(func() string {
			b := a.Store.Board.Get()
			for _, iss := range b.Issues {
				if iss.Id == issueID {
					return fmt.Sprintf("#%d · %s", iss.Number, iss.Title)
				}
			}
			return locales.MobileTabBoard()
		})
		a.board.renderDetail(a, issueID, p)
	case rt.Match("/chat"):
		rt.Title(locales.MobileTabChat())
		a.chat.render(a, "", p)
	case rt.Match("/chat/{channelId}"):
		channelID := rt.Param("channelId")
		rt.HideTabs(true)
		rt.Title(func() string {
			_ = a.Store.Collab.Get()
			_, channels := resolveActiveChannel(a, channelID)
			for _, ch := range channels {
				if ch.Id == channelID {
					return channelTitle(ch)
				}
			}
			return locales.MobileTabChat()
		})
		a.chat.render(a, channelID, p)
	case rt.Match("/notes"):
		rt.Title(locales.MobileTabNotes())
		a.notes.renderList(a, p)
	case rt.Match("/notes/{noteId}"):
		noteID := protocol.NoteId(rt.Param("noteId"))
		rt.HideTabs(true)
		rt.Title(func() string {
			if title := a.notes.titleOf(noteID); title != "" {
				return title
			}
			return locales.MobileTabNotes()
		})
		a.notes.renderDetail(a, noteID, p)
	case rt.Match("/farm"):
		rt.Title(locales.MobileTabFarm())
		a.farm.render(a, p)
	default:
		rt.Title(locales.MobileTabInbox())
		a.inbox.render(a, p)
	}
}

func (a *App) tabTitle(tab int) string {
	switch tab {
	case TabInbox:
		return locales.MobileTabInbox()
	case TabChat:
		return locales.MobileTabChat()
	case TabBoard:
		return locales.MobileTabBoard()
	case TabNotes:
		return locales.MobileTabNotes()
	case TabFarm:
		return locales.MobileTabFarm()
	default:
		return "VibeValley"
	}
}

func tabPath(tab int) string {
	switch tab {
	case TabInbox:
		return "/inbox"
	case TabChat:
		return "/chat"
	case TabBoard:
		return "/board"
	case TabNotes:
		return "/notes"
	case TabFarm:
		return "/farm"
	default:
		return "/inbox"
	}
}

func tabSlug(tab int) string {
	return strings.TrimPrefix(tabPath(tab), "/")
}

func tabForSlug(slug string) int {
	switch strings.ToLower(strings.TrimSpace(slug)) {
	case "chat":
		return TabChat
	case "board":
		return TabBoard
	case "notes":
		return TabNotes
	case "farm":
		return TabFarm
	default:
		return TabInbox
	}
}

func tabForPath(p string) (int, bool) {
	switch {
	case p == "/inbox":
		return TabInbox, true
	case p == "/chat" || strings.HasPrefix(p, "/chat/"):
		return TabChat, true
	case p == "/board" || strings.HasPrefix(p, "/board/"):
		return TabBoard, true
	case p == "/notes" || strings.HasPrefix(p, "/notes/"):
		return TabNotes, true
	case p == "/farm":
		return TabFarm, true
	default:
		return TabInbox, false
	}
}

func tabForPathOrDefault(p string) int {
	tab, _ := tabForPath(p)
	return tab
}

func issueIDForPath(p string) string {
	if rest, ok := strings.CutPrefix(p, "/board/"); ok && rest != "" && !strings.Contains(rest, "/") {
		return rest
	}
	return ""
}

func channelIDForPath(p string) string {
	if rest, ok := strings.CutPrefix(p, "/chat/"); ok && rest != "" && !strings.Contains(rest, "/") {
		return rest
	}
	return ""
}

func noteIDForPath(p string) string {
	if rest, ok := strings.CutPrefix(p, "/notes/"); ok && rest != "" && !strings.Contains(rest, "/") {
		return rest
	}
	return ""
}

func isDetailPath(p string) bool {
	return issueIDForPath(p) != "" || channelIDForPath(p) != "" || noteIDForPath(p) != ""
}

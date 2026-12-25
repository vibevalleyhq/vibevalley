package desktop

import (
	"strings"

	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Keep all page-to-page resolution here. The shell only owns the return path.
func (w *Workbench) bindTargets(s *Shell) {
	s.OnLinkedNote = func(n protocol.Note) { w.Notes.OpenLinkedNote(s.App, n) }
	s.Port.OpenSession = func(id string) bool { return w.openSessionInContext(s, id) }
	s.CurrentObject = func(route state.RouteID) string {
		switch route {
		case state.RouteBoard:
			return string(w.Board.SelectedIssue())
		case state.RouteNotes:
			return w.Notes.SelectedNoteID.Peek()
		case state.RouteChannels:
			return w.Channels.SelectedChannel()
		}
		return ""
	}
	s.OnSelectTarget = func(route state.RouteID, id string) bool {
		if s.Store == nil {
			return false
		}
		switch route {
		case state.RouteBoard:
			return w.Board.LocateIssue(s.App, protocol.IssueId(id))
		case state.RouteChannels:
			return w.selectChannelTarget(s, id)
		case state.RouteProjects:
			return w.Projects.LocateRepo(s.App, id)
		case state.RouteNotes:
			return w.Notes.LocateNote(s.App, id)
		case state.RouteAgents:
			return w.Agents.LocateAgent(s.App, id)
		}
		return false
	}
}

func (w *Workbench) selectChannelTarget(s *Shell, id string) bool {
	if s.Store.Collab == nil {
		return false
	}
	c := s.Store.Collab.Peek()
	if c.Chat == nil {
		return false
	}
	for _, channel := range c.Chat.Channels {
		if channel.Id != id || channel.Archived != nil {
			continue
		}
		if w.Channels.SelectedChannel() != id || s.CurrentRoute() == state.RouteChannels {
			w.Channels.LocateChannel(s.App, id)
		}
		return true
	}
	return false
}

func (w *Workbench) openSessionInContext(s *Shell, sessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || s == nil {
		return false
	}
	var found *protocol.SessionView
	if s.Store != nil && s.Store.Sessions != nil {
		ss := s.Store.Sessions.Peek()
		for i := range ss.Sessions {
			if string(ss.Sessions[i].Id) == sid {
				sess := ss.Sessions[i]
				found = &sess
				break
			}
		}
	}
	if found != nil {
		if found.Issue != nil && strings.TrimSpace(*found.Issue) != "" {
			s.OpenTarget(state.RouteBoard, strings.TrimSpace(*found.Issue))
			return true
		}
		if found.Channel != nil && strings.TrimSpace(*found.Channel) != "" {
			s.OpenTarget(state.RouteChannels, strings.TrimSpace(*found.Channel))
			return true
		}
		var repo, cwd string
		if found.Repo != nil {
			repo = strings.TrimSpace(*found.Repo)
		}
		if found.Cwd != nil {
			cwd = strings.TrimSpace(*found.Cwd)
		}
		if w.Projects.FocusWorkspaceSession(s.App, sid, repo, cwd, found.Runtime) {
			return true
		}
	}
	if w.Projects.FocusExistingSession(s.App, sid) {
		return true
	}
	if found != nil {
		s.NavigateFrom(string(state.RouteProjects) + "/" + sid)
		return true
	}
	return false
}

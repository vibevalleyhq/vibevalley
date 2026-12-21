package desktop

import (
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Keep all page-to-page resolution here. The shell only owns the return path.
func (w *Workbench) bindTargets(s *Shell) {
	s.OnLinkedNote = func(n protocol.Note) { w.Notes.OpenLinkedNote(s.App, n) }
	s.CurrentObject = func(route state.RouteID) string {
		switch route {
		case state.RouteBoard:
			return string(w.Board.SelectedIssue())
		case state.RouteNotes:
			return w.Notes.SelectedNoteID.Peek()
		case state.RouteChannels:
			return w.Channels.SelectedChannel()
		case state.RouteSessions:
			return w.Sessions.SelectedSession()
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
			if s.Store.Collab != nil {
				if c := s.Store.Collab.Peek(); c.Chat != nil {
					for _, channel := range c.Chat.Channels {
						if channel.Id == id && channel.Archived == nil {
							if w.Channels.SelectedChannel() != id || s.CurrentRoute() == state.RouteChannels {
								w.Channels.LocateChannel(s.App, id)
							}
							return true
						}
					}
				}
			}
		case state.RouteSessions:
			if s.Store.Sessions != nil {
				for _, session := range s.Store.Sessions.Peek().Sessions {
					if string(session.Id) == id {
						w.Sessions.OpenTrajectory(session)
						return true
					}
				}
			}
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

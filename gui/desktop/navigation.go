package desktop

import (
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Keep all page-to-page resolution here. The shell only owns the return path.
func (w *Workbench) bindTargets(s *Shell) {
	s.OnLinkedNote = func(n protocol.Note) { w.Notes.OpenLinkedNote(s.App, n) }
	s.CurrentObject = func(route RouteID) string {
		switch route {
		case RouteBoard:
			return string(w.Board.SelectedIssue())
		case RouteNotes:
			return w.Notes.SelectedNoteID.Peek()
		case RouteChannels:
			return w.Channels.SelectedChannel()
		case RouteSessions:
			return w.Sessions.SelectedSession()
		}
		return ""
	}
	s.OnSelectTarget = func(route RouteID, id string) bool {
		if s.Bridge == nil {
			return false
		}
		switch route {
		case RouteBoard:
			return w.Board.LocateIssue(s.App, protocol.IssueId(id))
		case RouteChannels:
			if c := s.Bridge.Collab(); c != nil && c.Chat != nil {
				for _, channel := range c.Chat.Channels {
					if channel.Id == id && channel.Archived == nil {
						if w.Channels.SelectedChannel() != id || s.Route == RouteChannels {
							w.Channels.LocateChannel(s.App, id)
						}
						return true
					}
				}
			}
		case RouteSessions:
			if ss := s.Bridge.Sessions(); ss != nil {
				for _, session := range ss.Sessions {
					if string(session.Id) == id {
						w.Sessions.OpenTrajectory(session)
						return true
					}
				}
			}
		case RouteProjects:
			return w.Projects.LocateRepo(s.App, id)
		case RouteNotes:
			return w.Notes.LocateNote(s.App, id)
		case RouteAgents:
			return w.Agents.LocateAgent(s.App, id)
		}
		return false
	}
}

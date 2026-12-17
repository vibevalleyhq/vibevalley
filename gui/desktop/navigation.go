package desktop

import (
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Keep all page-to-page resolution here. The shell only owns the return path.
func (w *Workbench) bindTargets(s *shell.Shell) {
	s.OnLinkedNote = func(n protocol.Note) { w.Notes.OpenLinkedNote(s, n) }
	s.CurrentObject = func(route shell.RouteID) string {
		switch route {
		case shell.RouteBoard:
			return string(w.Board.SelectedIssue())
		case shell.RouteNotes:
			return w.Notes.SelectedNoteID.Peek()
		case shell.RouteChannels:
			return w.Channels.SelectedChannel()
		case shell.RouteSessions:
			return w.Sessions.SelectedSession()
		}
		return ""
	}
	s.OnSelectTarget = func(route shell.RouteID, id string) bool {
		if s.Bridge == nil {
			return false
		}
		switch route {
		case shell.RouteBoard:
			return w.Board.LocateIssue(s, protocol.IssueId(id))
		case shell.RouteChannels:
			if c := s.Bridge.Collab(); c != nil && c.Chat != nil {
				for _, channel := range c.Chat.Channels {
					if channel.Id == id && channel.Archived == nil {
						if w.Channels.SelectedChannel() != id || s.Route == shell.RouteChannels {
							w.Channels.LocateChannel(s, id)
						}
						return true
					}
				}
			}
		case shell.RouteSessions:
			if ss := s.Bridge.Sessions(); ss != nil {
				for _, session := range ss.Sessions {
					if string(session.Id) == id {
						w.Sessions.OpenTrajectory(session)
						return true
					}
				}
			}
		case shell.RouteProjects:
			return w.Projects.LocateRepo(s, id)
		case shell.RouteNotes:
			return w.Notes.LocateNote(s, id)
		case shell.RouteAgents:
			return w.Agents.LocateAgent(s, id)
		}
		return false
	}
}

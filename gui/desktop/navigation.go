package desktop

import (
	"strings"

	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// Keep all page-to-page resolution here. The shell only owns the return path.
func (w *Workbench) bindTargets(s *shell.Shell) {
	s.OnLinkedNote = func(n protocol.Note) { w.Notes.OpenLinkedNote(s, n) }
	s.OnOpenSession = func(id string) bool { return w.openSessionInContext(s, id) }
	s.CurrentObject = func(route shell.RouteID) string {
		switch route {
		case shell.RouteBoard:
			return string(w.Board.SelectedIssue())
		case shell.RouteNotes:
			return w.Notes.SelectedNoteID.Peek()
		case shell.RouteChannels:
			return w.Channels.SelectedChannel()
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

func (w *Workbench) openSessionInContext(s *shell.Shell, sessionID string) bool {
	sid := strings.TrimSpace(sessionID)
	if sid == "" || s == nil {
		return false
	}
	var found *protocol.SessionView
	if s.Bridge != nil {
		if ss := s.Bridge.Sessions(); ss != nil {
			for i := range ss.Sessions {
				if string(ss.Sessions[i].Id) == sid {
					sess := ss.Sessions[i]
					found = &sess
					break
				}
			}
		}
	}
	if found != nil {
		if found.Issue != nil && strings.TrimSpace(*found.Issue) != "" {
			s.OpenTarget(shell.RouteBoard, strings.TrimSpace(*found.Issue))
			return true
		}
		if found.Channel != nil && strings.TrimSpace(*found.Channel) != "" {
			s.OpenTarget(shell.RouteChannels, strings.TrimSpace(*found.Channel))
			return true
		}
		var repo, cwd string
		if found.Repo != nil {
			repo = strings.TrimSpace(*found.Repo)
		}
		if found.Cwd != nil {
			cwd = strings.TrimSpace(*found.Cwd)
		}
		if w.Projects.FocusWorkspaceSession(s, sid, repo, cwd, found.Runtime) {
			return true
		}
	}
	if w.Projects.FocusExistingSession(s, sid) {
		return true
	}
	if found != nil {
		s.NavigateFrom(string(shell.RouteProjects) + "/" + sid)
		return true
	}
	return false
}

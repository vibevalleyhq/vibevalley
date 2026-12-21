package store

import (
	"database/sql"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func readSessionSubject(ownerType, ownerID sql.NullString) *protocol.SessionSubject {
	if !ownerType.Valid || !ownerID.Valid {
		return nil
	}
	switch ownerType.String {
	case "issue":
		s := protocol.SessionSubjectIssue(ownerID.String)
		return &s
	case "channel":
		s := protocol.SessionSubjectChannel(ownerID.String)
		return &s
	case "workspace":
		if pid, ok := strings.CutPrefix(ownerID.String, "project:"); ok && pid != "" {
			s := protocol.SessionSubjectProject(pid)
			return &s
		}
		s := protocol.SessionSubjectWorkspace(ownerID.String)
		return &s
	case "project":
		s := protocol.SessionSubjectProject(ownerID.String)
		return &s
	case "orchestrator":
		s := protocol.SessionSubjectOrchestrator(ownerID.String)
		return &s
	default:
		return nil
	}
}

func sessionOwnerParts(s *protocol.Session) (*string, *string) {
	if s.Subject != nil {
		switch s.Subject.Kind {
		case protocol.SessionSubjectKindIssue:
			return strPtr("issue"), strPtr(s.Subject.Id)
		case protocol.SessionSubjectKindChannel:
			return strPtr("channel"), strPtr(s.Subject.Id)
		case protocol.SessionSubjectKindWorkspace:
			return strPtr("workspace"), strPtr(s.Subject.Repo)
		case protocol.SessionSubjectKindProject:
			return strPtr("workspace"), strPtr("project:" + s.Subject.Id)
		case protocol.SessionSubjectKindOrchestrator:
			return strPtr("orchestrator"), strPtr(s.Subject.AgentId)
		}
	}
	if s.Role != nil && *s.Role == protocol.AgentRoleOrchestrator {
		if s.Profile != nil {
			return strPtr("orchestrator"), strPtr(*s.Profile)
		}
		return strPtr("orchestrator"), strPtr(s.Id)
	}
	if len(s.Bindings) > 0 && s.Bindings[0].Kind == protocol.ContextRefKindChannel {
		return strPtr("channel"), strPtr(s.Bindings[0].Id)
	}
	if s.Controller == protocol.SessionControllerUser {
		if s.Cwd != nil {
			return strPtr("workspace"), strPtr(*s.Cwd)
		}
		return strPtr("workspace"), strPtr(s.Id)
	}
	return nil, nil
}

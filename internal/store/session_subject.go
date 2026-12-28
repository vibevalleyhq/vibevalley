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
	case "project", "workspace":
		id := strings.TrimPrefix(ownerID.String, "project:")
		s := protocol.SessionSubjectProject(id)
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
		case protocol.SessionSubjectKindProject:
			return strPtr("project"), strPtr(s.Subject.Id)
		case protocol.SessionSubjectKindWorkspace:
			return strPtr("project"), strPtr(strings.TrimPrefix(s.Subject.Repo, "project:"))
		case protocol.SessionSubjectKindOrchestrator:
			return strPtr("project"), strPtr(s.Subject.AgentId)
		}
	}
	if len(s.Bindings) > 0 && s.Bindings[0].Kind == protocol.ContextRefKindChannel {
		return strPtr("channel"), strPtr(s.Bindings[0].Id)
	}
	if s.Controller == protocol.SessionControllerUser {
		if s.Cwd != nil {
			return strPtr("project"), strPtr(*s.Cwd)
		}
		return strPtr("project"), strPtr(s.Id)
	}
	return nil, nil
}

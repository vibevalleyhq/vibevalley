package projects

import "strings"

// ImageSourceKind discriminates disk file images from in-memory session image attachments.
type ImageSourceKind uint8

const (
	ImageSourceFile ImageSourceKind = iota + 1
	ImageSourceAttachment
)

// ImageSourceKey is a comparable value-object key for right-pane image caches and zoom maps.
type ImageSourceKey struct {
	Kind         ImageSourceKind
	Path         string
	AttachmentID string
}

func fileImageKey(path string) ImageSourceKey {
	return ImageSourceKey{Kind: ImageSourceFile, Path: strings.TrimSpace(path)}
}

func attachmentImageKey(attachmentID string) ImageSourceKey {
	return ImageSourceKey{Kind: ImageSourceAttachment, AttachmentID: strings.TrimSpace(attachmentID)}
}

func (k ImageSourceKey) IsAttachment() bool {
	return k.Kind == ImageSourceAttachment && k.AttachmentID != ""
}

func (k ImageSourceKey) TabID() string {
	if k.IsAttachment() {
		return "attachment:" + k.AttachmentID
	}
	return k.Path
}

// SessionUIKeyKind discriminates live session UI slots from repository draft/root slots.
type SessionUIKeyKind uint8

const (
	SessionKeyEmpty SessionUIKeyKind = iota
	SessionKeyLive
	SessionKeyRepoDraft
	SessionKeyRepoRoot
	SessionKeyDefault
)

// SessionUIKey is a comparable value-object key replacing stringly-typed "sess:...",
// "repo:...:draft:...", and "repo:..." composite strings across Page state maps.
type SessionUIKey struct {
	Kind  SessionUIKeyKind
	ID    string
	Draft string
}

func defaultSessionKey() SessionUIKey {
	return SessionUIKey{Kind: SessionKeyDefault, ID: "default"}
}

func intSessionKey(sessionID string) SessionUIKey {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return SessionUIKey{}
	}
	return SessionUIKey{Kind: SessionKeyLive, ID: sid}
}

func repoDraftKey(repoID, draftKey string) SessionUIKey {
	rid := strings.TrimSpace(repoID)
	dk := strings.TrimSpace(draftKey)
	if rid == "" {
		return SessionUIKey{}
	}
	if dk == "" {
		return SessionUIKey{Kind: SessionKeyRepoRoot, ID: rid}
	}
	return SessionUIKey{Kind: SessionKeyRepoDraft, ID: rid, Draft: dk}
}

func repoRootKey(repoID string) SessionUIKey {
	rid := strings.TrimSpace(repoID)
	if rid == "" {
		return SessionUIKey{}
	}
	return SessionUIKey{Kind: SessionKeyRepoRoot, ID: rid}
}

func parseSessionUIKey(raw string) SessionUIKey {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return SessionUIKey{}
	}
	if trimmed == "default" || trimmed == "active" {
		return defaultSessionKey()
	}
	if sid, ok := strings.CutPrefix(trimmed, "sess:"); ok {
		return intSessionKey(sid)
	}
	if rest, ok := strings.CutPrefix(trimmed, "repo:"); ok {
		if repoID, draftKey, hasDraft := strings.Cut(rest, ":draft:"); hasDraft {
			return repoDraftKey(repoID, draftKey)
		}
		return repoRootKey(rest)
	}
	return intSessionKey(trimmed)
}

func (k SessionUIKey) IsEmpty() bool {
	return k.Kind == SessionKeyEmpty || k.ID == ""
}

func (k SessionUIKey) IsSession() bool {
	return k.Kind == SessionKeyLive && k.ID != ""
}

func (k SessionUIKey) SessionID() (string, bool) {
	if k.IsSession() {
		return k.ID, true
	}
	return "", false
}

func (k SessionUIKey) String() string {
	switch k.Kind {
	case SessionKeyLive:
		return "sess:" + k.ID
	case SessionKeyRepoDraft:
		return "repo:" + k.ID + ":draft:" + k.Draft
	case SessionKeyRepoRoot:
		return "repo:" + k.ID
	case SessionKeyDefault:
		return "default"
	default:
		return ""
	}
}

func (k SessionUIKey) MarshalText() ([]byte, error) {
	return []byte(k.String()), nil
}

func (k *SessionUIKey) UnmarshalText(text []byte) error {
	*k = parseSessionUIKey(string(text))
	return nil
}

// RepoSessionKey is a comparable value-object key for per-(repo, session) draft and prompt-history maps.
type repoSessionKey struct {
	RepoID    string
	SessionID string
}

func sessionDraftKey(repo *RepoEntry, sessionID string) repoSessionKey {
	repoID := ""
	if repo != nil {
		repoID = repo.ID
	}
	return repoSessionKey{RepoID: repoID, SessionID: sessionID}
}

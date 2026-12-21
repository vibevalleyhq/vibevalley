package note

import (
	"context"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
)

// NoteHost is the narrow dependency-inversion port decoupling NoteManager from SQLite,
// media jobs, attachments, and server state slices.
type NoteHost interface {
	Now() int64
	Clock() core.Clock
	Tasks() *core.TaskGroup
	Fetcher() UnfurlFetcher

	GetNote(ctx context.Context, id protocol.NoteId) (*NoteRow, error)
	ListNotes(ctx context.Context, filter NoteListFilter) ([]NoteRow, error)
	ListVersions(ctx context.Context, noteID protocol.NoteId) ([]VersionRow, error)
	VersionsByNoteIDs(ctx context.Context, noteIDs []protocol.NoteId) (map[protocol.NoteId][]VersionRow, error)
	GetVersion(ctx context.Context, noteID protocol.NoteId, version int64) (*VersionRow, error)
	DeleteNote(ctx context.Context, id protocol.NoteId) error

	CollabSnapshot(ctx context.Context, noteID protocol.NoteId) ([]byte, bool, error)
	UpsertCollabSnapshot(ctx context.Context, noteID protocol.NoteId, snapshot []byte, at int64) error

	StoredSuggestions(ctx context.Context, noteID protocol.NoteId, limit int64) ([]StoredSuggestion, error)
	StoredSuggestion(ctx context.Context, suggestionID string) (*StoredSuggestion, error)
	AddSuggestion(ctx context.Context, sug StoredSuggestion) error
	ResolveSuggestion(ctx context.Context, id string, status protocol.SuggestionStatus, at int64, resolvedBy string) error

	CreateNote(ctx context.Context, commit NoteCreateCommit) error
	CommitNoteEdit(ctx context.Context, commit NoteCommitInput) (bool, error)
	AddNoteVersion(ctx context.Context, ver NewVersion) error
	UpdateNoteMeta(ctx context.Context, update NoteMetaUpdate) error

	ResolveIssueRef(ctx context.Context, issueRef string) (string, bool, error)
	IsAcceptanceNoteDispatched(ctx context.Context, noteID protocol.NoteId) (bool, error)
}

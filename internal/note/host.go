package note

import (
	"context"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/core"
)

// IssueAcceptanceNote links an issue's numeric number to its optional acceptance note ID.
type IssueAcceptanceNote struct {
	IssueNumber int64
	NoteID      *protocol.NoteId
}

// ImportedAttachment holds the filename and raw bytes returned when importing a chat attachment.
type ImportedAttachment struct {
	Filename string
	Bytes    []byte
}

// NoteHost is the narrow dependency-inversion port decoupling NoteManager from SQLite,
// media jobs, attachments, and server state slices.
type NoteHost interface {
	Now() int64
	Clock() core.Clock
	Tasks() *core.TaskGroup
	Fetcher() UnfurlFetcher
	MarkDirty(mask protocol.SliceMask)

	GetNote(ctx context.Context, id protocol.NoteId) (*NoteRow, error)
	ListNotes(ctx context.Context, filter NoteListFilter) ([]NoteRow, error)
	ListVersions(ctx context.Context, noteID protocol.NoteId) ([]VersionRow, error)
	VersionsByNoteIDs(ctx context.Context, noteIDs []protocol.NoteId) (map[protocol.NoteId][]VersionRow, error)
	GetVersion(ctx context.Context, noteID protocol.NoteId, version int64) (*VersionRow, error)
	DeleteNote(ctx context.Context, id protocol.NoteId) error

	CollabSnapshot(ctx context.Context, noteID protocol.NoteId) ([]byte, bool, error)
	UpsertCollabSnapshot(ctx context.Context, noteID protocol.NoteId, snapshot []byte, at int64) error
	FileChangesAfter(ctx context.Context, noteID protocol.NoteId, afterSeq int64, limit int64) ([]FileChangeRow, error)

	StoredSuggestions(ctx context.Context, noteID protocol.NoteId, limit int64) ([]StoredSuggestion, error)
	StoredSuggestion(ctx context.Context, suggestionID string) (*StoredSuggestion, error)
	AddSuggestion(ctx context.Context, sug StoredSuggestion) error
	ResolveSuggestion(ctx context.Context, id string, status protocol.SuggestionStatus, at int64, resolvedBy string) error

	CreateNote(ctx context.Context, commit NoteCreateCommit) error
	CommitNoteEdit(ctx context.Context, commit NoteCommitInput) (bool, error)
	AddNoteVersion(ctx context.Context, ver NewVersion) error
	UpdateNoteMeta(ctx context.Context, update NoteMetaUpdate) error

	ResolveIssueRef(ctx context.Context, issueRef string) (string, bool, error)
	IssueAcceptanceNote(ctx context.Context, issueRef string) (*IssueAcceptanceNote, error)
	IsAcceptanceNoteDispatched(ctx context.Context, noteID protocol.NoteId) (bool, error)
	IssueRepo(ctx context.Context, issueID string) (repo *string, exists bool, err error)

	ReadAttachmentForImport(ctx context.Context, attachmentID string) (*ImportedAttachment, error)
	MediaJob(ctx context.Context, jobID string) (*protocol.MediaJob, error)
}

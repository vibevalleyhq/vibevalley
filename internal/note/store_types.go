package note

import "vibevalley.dev/vibevalley/internal/protocol"

// NoteRow is the SQL persistence projection for a note record.
type NoteRow struct {
	ID                protocol.NoteId
	Title             string
	NoteType          protocol.NoteType
	ParentID          *protocol.NoteId
	SortOrder         int64
	InTree            bool
	Preview           *protocol.NotePreview
	ByID              string
	ByName            string
	Version           int64
	Seq               int64
	HumanTouchedPaths []string
	CreatedAt         int64
	UpdatedAt         int64
}

// NewNote holds creation fields for a new note row.
type NewNote struct {
	ID        protocol.NoteId
	Title     string
	NoteType  protocol.NoteType
	ParentID  *protocol.NoteId
	SortOrder int64
	InTree    bool
	Preview   *protocol.NotePreview
	ByID      string
	ByName    string
	Version   int64
	CreatedAt int64
}

// NewVersion holds fields for an immutable version snapshot record.
type NewVersion struct {
	NoteID    protocol.NoteId
	Version   int64
	StorageID string
	Size      int64
	Note      *string
	ByID      string
	ByName    string
	CreatedAt int64
}

// VersionRow is a persisted version snapshot record.
type VersionRow struct {
	Version   int64
	StorageID string
	Size      int64
	Note      *string
	ByID      string
	ByName    string
	CreatedAt int64
}

// FileChangeRow is one note_change journal row.
type FileChangeRow struct {
	Seq       int64
	Frontiers *string
	Actor     string
	Paths     []string
	Deleted   []string
}

// StoredSuggestion wraps a wire Suggestion with its commit origin metadata.
type StoredSuggestion struct {
	Wire   protocol.Suggestion
	Origin *string
}

// CollabSnapshotRow holds the persisted binary CRDT snapshot for a note.
type CollabSnapshotRow struct {
	NoteID    protocol.NoteId
	Snapshot  []byte
	UpdatedAt int64
}

// NoteListFilterKind discriminates NoteListFilter variants.
type NoteListFilterKind int

const (
	NoteListFilterAll NoteListFilterKind = iota
	NoteListFilterInChannel
	NoteListFilterForIssue
	NoteListFilterChildren
)

// NoteListFilter selects a filtered note list from NoteHost.
type NoteListFilter struct {
	Kind     NoteListFilterKind
	NoteType *protocol.NoteType
	Limit    int64
	Channel  string
	IssueID  string
	ParentID *protocol.NoteId
}

// NoteCreateCommit is the atomic creation payload across note, version, collab, and links.
type NoteCreateCommit struct {
	Note        NewNote
	Version     NewVersion
	DocSnapshot []byte
	IssueID     *string
	ChannelID   *string
	Actor       string
	Frontiers   *string
	Paths       []string
	ParsedLinks []protocol.NoteLinkRef
	SyncPreview *protocol.NotePreview
	At          int64
}

// NoteCommitInput is the atomic edit commit payload across note, note_collab, note_change,
// note_suggestion, entity_link, and linked issue acceptance progress.
type NoteCommitInput struct {
	NoteID             protocol.NoteId
	NoteType           protocol.NoteType
	NewSeq             int64
	NewTitle           *string
	DocSnapshot        []byte
	Actor              string
	RecordHumanTouched bool
	Frontiers          *string
	WrittenPaths       []string
	DeletedPaths       []string
	ParsedLinks        []protocol.NoteLinkRef
	HasParsedLinks     bool
	Preview            *protocol.NotePreview
	Acceptance         *protocol.AcceptanceProgress
	AcceptedSuggestion *AcceptedSuggestionRef
	At                 int64
}

// AcceptedSuggestionRef identifies a suggestion resolved as part of an atomic note commit.
type AcceptedSuggestionRef struct {
	SuggestionID string
	ResolvedBy   string
}

// NoteMetaUpdate is the atomic metadata update payload for renaming, tree ordering, in_tree, and explicit issue link.
type NoteMetaUpdate struct {
	NoteID           protocol.NoteId
	NewTitle         *string
	InTree           *bool
	HasTreeOrder     bool
	ParentID         *protocol.NoteId
	SortOrder        int64
	HasExplicitIssue bool
	ExplicitIssueID  *string
	At               int64
}

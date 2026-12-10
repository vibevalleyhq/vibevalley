package store

import (
	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

// NoteRow is the persistence projection of a `note` row.
type NoteRow struct {
	ID                string
	Title             string
	NoteType          protocol.NoteType
	ParentID          *string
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

// NewNote is the insert payload for a `note` row.
type NewNote struct {
	ID        string
	Title     string
	NoteType  protocol.NoteType
	ParentID  *string
	SortOrder int64
	InTree    bool
	Preview   *protocol.NotePreview
	ByID      string
	ByName    string
	Version   int64
	CreatedAt int64
}

// VersionRow is the persistence projection of a `note_version` row.
type VersionRow struct {
	Version   int64
	StorageID string
	Size      int64
	Note      string
	ByID      string
	ByName    string
	CreatedAt int64
}

// NewVersion is the insert payload for a `note_version` row.
type NewVersion struct {
	NoteID    string
	Version   int64
	StorageID string
	Size      int64
	Note      string
	ByID      string
	ByName    string
	CreatedAt int64
}

// StoredSuggestion pairs the wire Suggestion with its optional internal origin tag.
type StoredSuggestion struct {
	Wire   protocol.Suggestion
	Origin *string
}

// CollabSnapshotRow represents a row from `note_collab`.
type CollabSnapshotRow struct {
	NoteID    string
	Snapshot  []byte
	UpdatedAt int64
}

// FileChangeRow represents a `files` row from `note_change`.
type FileChangeRow struct {
	Seq       int64
	Frontiers *string
	Actor     string
	Paths     []string
	Deleted   []string
}

// LegacyMarkdownSeed holds a pending (NoteID, Payload) seed from `note_change`.
type LegacyMarkdownSeed struct {
	NoteID  string
	Payload string
}

// NoteCreateCommit carries all inputs for atomically creating a note, its initial version,
// collab snapshot, file change log, and entity links.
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

// NoteCommitInput carries all inputs for atomically committing a note edit.
type NoteCommitInput struct {
	NoteID             string
	NoteType           protocol.NoteType
	DocSnapshot        []byte
	NewTitle           *string
	NewSeq             int64
	Actor              string
	Frontiers          *string
	WrittenPaths       []string
	DeletedPaths       []string
	RecordHumanTouched bool
	AcceptedSuggestion *AcceptedSuggestionRef
	ParsedLinks        *[]protocol.NoteLinkRef
	Preview            *protocol.NotePreview
	Acceptance         *protocol.AcceptanceProgress
	At                 int64
}

type AcceptedSuggestionRef struct {
	SuggestionID string
	Resolver     string
}

// NoteMetaUpdate carries optional metadata updates for a note, executed under per-note lock + CAS retry.
type NoteMetaUpdate struct {
	NoteID        string
	NewTitle      *string
	InTree        *bool
	TreeOrder     *NoteTreeOrderUpdate
	ExplicitIssue **string // non-nil outer pointer means update; inner nil clears issue link
	At            int64
}

type NoteTreeOrderUpdate struct {
	ParentID  *string
	SortOrder int64
}

func optNoteTypeAny(nt *protocol.NoteType) any {
	if nt == nil {
		return nil
	}
	return string(*nt)
}

func noteRowFromSQLite(r sqlitegen.Note) (NoteRow, error) {
	nt, err := parseEnum("note.note_type", r.NoteType, protocol.ParseNoteType)
	if err != nil {
		return NoteRow{}, err
	}
	var preview *protocol.NotePreview
	if r.PreviewJson.Valid {
		p, err := db.DecodeJSON[protocol.NotePreview](r.PreviewJson.String)
		if err != nil {
			return NoteRow{}, errCustom("corrupt note.preview_json: " + err.Error())
		}
		preview = &p
	}
	touched, err := db.DecodeJSON[[]string](r.HumanTouchedPaths)
	if err != nil {
		return NoteRow{}, errCustom("corrupt note.human_touched_paths JSON: " + err.Error())
	}
	return NoteRow{
		ID: r.ID, Title: r.Title, NoteType: nt, ParentID: optStringPtr(r.ParentID),
		SortOrder: r.SortOrder, InTree: r.InTree, Preview: preview,
		ByID: r.ByID, ByName: r.ByName, Version: r.Version, Seq: r.Seq,
		HumanTouchedPaths: touched, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}, nil
}

func noteRowsFromSQLite(rows []sqlitegen.Note) ([]NoteRow, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	out := make([]NoteRow, 0, len(rows))
	for _, r := range rows {
		nr, err := noteRowFromSQLite(r)
		if err != nil {
			return nil, err
		}
		out = append(out, nr)
	}
	return out, nil
}

func versionRowFromSQLite(r sqlitegen.NoteVersion) VersionRow {
	return VersionRow{
		Version: r.Version, StorageID: r.StorageID, Size: r.Size, Note: r.Note.String,
		ByID: r.ByID, ByName: r.ByName, CreatedAt: r.CreatedAt,
	}
}

func suggestionFromSQLite(r sqlitegen.NoteSuggestion) (StoredSuggestion, error) {
	change, err := db.DecodeJSON[protocol.SuggestionChange](r.Change)
	if err != nil {
		return StoredSuggestion{}, errCustom("corrupt note_suggestion.change JSON: " + err.Error())
	}
	status, err := parseEnum("note_suggestion.status", r.Status, protocol.ParseSuggestionStatus)
	if err != nil {
		return StoredSuggestion{}, err
	}
	var sOff, eOff *uint32
	if r.StartOffset.Valid && r.StartOffset.Int64 >= 0 {
		u := uint32(r.StartOffset.Int64)
		sOff = &u
	}
	if r.EndOffset.Valid && r.EndOffset.Int64 >= 0 {
		u := uint32(r.EndOffset.Int64)
		eOff = &u
	}
	return StoredSuggestion{
		Wire: protocol.Suggestion{
			ID: r.ID, NoteId: r.NoteID, Path: r.Path, Author: r.Author,
			BaseRev: r.AtRev, BaseHash: optStringPtr(r.BaseHash), Change: change,
			Status: status, CreatedAt: r.CreatedAt, ResolvedAt: optInt64Ptr(r.ResolvedAt),
			ResolvedBy: optStringPtr(r.ResolvedBy), CursorStart: optStringPtr(r.CursorStart),
			CursorEnd: optStringPtr(r.CursorEnd), StartOffset: sOff, EndOffset: eOff,
		},
		Origin: optStringPtr(r.Origin),
	}, nil
}

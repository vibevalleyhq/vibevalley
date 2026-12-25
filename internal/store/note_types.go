package store

import (
	"vibevalley.dev/vibevalley/internal/protocol"
	sqlitegen "vibevalley.dev/vibevalley/internal/store/sqlite/generated"
	"vibevalley.dev/vibevalley/pkg/db"
)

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

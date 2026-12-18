package note

import (
	"context"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
)

func (n *Service) BaseView(ctx context.Context, req protocol.BaseViewRequest) (protocol.BaseViewSnapshot, *protocol.ApiError) {
	res, err := n.mgr.BaseView(ctx, req)
	if err != nil {
		return protocol.BaseViewSnapshot{}, note.AsApiError(err)
	}
	return res, nil
}

// --- Annotations & Review Sync ---

// AnnotationUpsert upserts a MediaAnnotation on a doc block or media note.
func (n *Service) AnnotationUpsert(ctx context.Context, req protocol.NoteAnnotationUpsertRequest) (protocol.NoteAnnotationMutationResult, *protocol.ApiError) {
	res, err := n.mgr.UpsertAnnotation(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.NoteAnnotationMutationResult{}, note.AsApiError(err)
	}
	return res, nil
}

// --- Note Types & Files ---

func noteTypeReferences(t protocol.NoteType) []string {
	dir := "note/types/" + string(t) + "/references"
	entries, err := fs.ReadDir(assets.ServerFS(), dir)
	if err != nil {
		return []string{}
	}
	refs := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			refs = append(refs, e.Name())
		}
	}
	slices.Sort(refs)
	return refs
}

// TypeList returns all 4 consolidated note primitives and their available reference guides.
func (n *Service) TypeList(ctx context.Context) []protocol.NoteTypeInfo {
	_ = ctx
	specs := protocol.AllNoteTypeSpecs()
	out := make([]protocol.NoteTypeInfo, 0, len(specs))
	for _, sp := range specs {
		title := strings.ToUpper(sp.Slug[:1]) + sp.Slug[1:]
		out = append(out, protocol.NoteTypeInfo{
			Type:       sp.NoteType,
			Title:      title,
			Summary:    fmt.Sprintf("VibeValley %s note primitive (%s)", sp.Slug, sp.EntryPath),
			Entry:      sp.EntryPath,
			References: noteTypeReferences(sp.NoteType),
		})
	}
	return out
}

// TypeRead reads a note primitive's embedded SKILL.md guide or a named reference chapter.
func (n *Service) TypeRead(ctx context.Context, req protocol.NoteTypeReadRequest) (protocol.NoteTypeGuide, *protocol.ApiError) {
	_ = ctx
	if _, ok := protocol.ParseNoteType(string(req.Type)); !ok {
		return protocol.NoteTypeGuide{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "unknown note type")
	}
	refs := noteTypeReferences(req.Type)
	rel := "note/types/" + string(req.Type) + "/SKILL.md"
	if req.Reference != nil && strings.TrimSpace(*req.Reference) != "" {
		refName := strings.TrimSpace(*req.Reference)
		if strings.ContainsAny(refName, `/\`) || strings.Contains(refName, "..") {
			return protocol.NoteTypeGuide{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid reference name")
		}
		rel = "note/types/" + string(req.Type) + "/references/" + refName
	}
	content, err := assets.ReadServerFile(rel)
	if err != nil {
		return protocol.NoteTypeGuide{}, protocol.NewApiError(protocol.BizCodeNoteNotFound, "note type guide not found")
	}
	title := strings.ToUpper(string(req.Type)[:1]) + string(req.Type)[1:]
	return protocol.NoteTypeGuide{
		Type:       req.Type,
		Title:      title,
		Reference:  req.Reference,
		Content:    string(content),
		References: refs,
	}, nil
}

// FileList lists files inside a note directory.
func (n *Service) FileList(ctx context.Context, req protocol.NoteFileListRequest) (protocol.NoteFileListResult, *protocol.ApiError) {
	res, err := n.mgr.ListFiles(ctx, req)
	if err != nil {
		return protocol.NoteFileListResult{}, note.AsApiError(err)
	}
	return res, nil
}

// FileGet reads one file inside a note directory (or historical snapshot version).
func (n *Service) FileGet(ctx context.Context, req protocol.NoteFileGetRequest) (protocol.NoteFileContent, *protocol.ApiError) {
	res, err := n.mgr.GetFile(ctx, req)
	if err != nil {
		return protocol.NoteFileContent{}, note.AsApiError(err)
	}
	return res, nil
}

// FileWrite atomically writes files into a note directory with origin attribution and CRDT sync.
func (n *Service) FileWrite(ctx context.Context, req protocol.NoteFileWriteRequest) (protocol.NoteFileWriteResult, *protocol.ApiError) {
	maker := noteMakerFromOrigin(req.Origin)
	meta := note.CommitMetaForMaker(maker, req.Summary, n.nowMS())
	res, err := n.mgr.WriteFilesWithMeta(ctx, maker, req, meta)
	if err != nil {
		return protocol.NoteFileWriteResult{}, note.AsApiError(err)
	}
	return res, nil
}

// FileDelete deletes a file under structure/ or asset/ with CRDT sync.
func (n *Service) FileDelete(ctx context.Context, req protocol.NoteFileDeleteRequest) (protocol.NoteFileDeleteResult, *protocol.ApiError) {
	maker := noteMakerFromOrigin(req.Origin)
	meta := note.CommitMetaForMaker(maker, req.Summary, n.nowMS())
	res, err := n.mgr.DeleteFileWithMeta(ctx, maker, req, meta)
	if err != nil {
		return protocol.NoteFileDeleteResult{}, note.AsApiError(err)
	}
	return res, nil
}

// --- Suggestions & Presence ---

// SuggestionList returns open and resolved suggestions for a note.
func (n *Service) SuggestionList(ctx context.Context, noteID protocol.NoteId) ([]protocol.Suggestion, *protocol.ApiError) {
	res, err := n.mgr.ListSuggestions(ctx, noteID)
	if err != nil {
		return nil, note.AsApiError(err)
	}
	return protocol.NonNilSlice(res), nil
}

// SuggestionCreate records a proposed edit suggestion on a note.
func (n *Service) SuggestionCreate(ctx context.Context, req protocol.NoteSuggestionCreateInput) (protocol.Suggestion, *protocol.ApiError) {
	res, err := n.mgr.CreateSuggestion(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Suggestion{}, note.AsApiError(err)
	}
	return res, nil
}

// SuggestionAccept accepts a pending suggestion and applies it atomically.
func (n *Service) SuggestionAccept(ctx context.Context, req protocol.NoteSuggestionAcceptInput) (protocol.Suggestion, *protocol.ApiError) {
	res, err := n.mgr.AcceptSuggestion(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Suggestion{}, note.AsApiError(err)
	}
	return res, nil
}

// SuggestionReject rejects a pending suggestion.
func (n *Service) SuggestionReject(ctx context.Context, req protocol.NoteSuggestionAcceptInput) (protocol.Suggestion, *protocol.ApiError) {
	res, err := n.mgr.RejectSuggestion(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Suggestion{}, note.AsApiError(err)
	}
	return res, nil
}

// PresenceList returns all active non-expired live collaborators on a note.
func (n *Service) PresenceList(_ context.Context, req protocol.NotePresenceFollowRequest) ([]protocol.NotePresence, *protocol.ApiError) {
	return protocol.NonNilSlice(n.mgr.PresenceSnapshot(req.ID)), nil
}

// PresenceUpdate updates ephemeral live presence state for a note.
func (n *Service) PresenceUpdate(ctx context.Context, req protocol.NotePresenceUpdateRequest) *protocol.ApiError {
	if req.Presence != nil {
		act := actor.From(ctx)
		if strings.TrimSpace(req.Presence.ID) == "" {
			req.Presence.ID = act.ParticipantString()
		}
		if strings.TrimSpace(req.Presence.Name) == "" {
			req.Presence.Name = act.DisplayName
		}
	}
	if err := n.mgr.UpdatePresence(req); err != nil {
		return note.AsApiError(err)
	}
	return nil
}

// --- History & Collab ---

// HistoryList returns collaborative commit history timeline, newest first.
func (n *Service) HistoryList(ctx context.Context, req protocol.NoteHistoryListRequest) ([]protocol.NoteHistoryEntry, *protocol.ApiError) {
	res, err := n.mgr.HistoryList(ctx, req)
	if err != nil {
		return nil, note.AsApiError(err)
	}
	return protocol.NonNilSlice(res), nil
}

// HistoryPreview returns a read-only snapshot projection at the requested frontiers.
func (n *Service) HistoryPreview(ctx context.Context, req protocol.NoteHistoryPreviewRequest) (protocol.NoteHistoryPreviewResult, *protocol.ApiError) {
	res, err := n.mgr.HistoryPreview(ctx, req)
	if err != nil {
		return protocol.NoteHistoryPreviewResult{}, note.AsApiError(err)
	}
	return res, nil
}

// HistoryRestore restores a note to the snapshot at the requested frontiers.
func (n *Service) HistoryRestore(ctx context.Context, req protocol.NoteHistoryRestoreRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.HistoryRestore(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return res, nil
}

// HistoryFork forks a new note starting from the snapshot at the requested frontiers.
func (n *Service) HistoryFork(ctx context.Context, req protocol.NoteHistoryForkRequest) (protocol.Note, *protocol.ApiError) {
	src, err := n.mgr.Get(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	prev, err := n.mgr.HistoryPreview(ctx, protocol.NoteHistoryPreviewRequest{
		ID:        req.ID,
		Frontiers: req.Frontiers,
	})
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	title := src.Title + " (Fork)"
	if req.Title != nil && strings.TrimSpace(*req.Title) != "" {
		title = strings.TrimSpace(*req.Title)
	}
	files := make([]protocol.NoteFileWriteItem, 0, len(prev.Files))
	for _, f := range prev.Files {
		if f.Path == note.ManifestFile {
			continue
		}
		enc := f.Encoding
		mime := f.Mime
		files = append(files, protocol.NoteFileWriteItem{
			Path:     f.Path,
			Content:  f.Content,
			Encoding: &enc,
			Mime:     &mime,
		})
	}
	return n.Create(ctx, protocol.NoteRequest{
		Title:    title,
		NoteType: src.NoteType,
		Files:    &files,
		Channel:  req.Channel,
	})
}

// HistoryUndoOrigin selectively undoes commits matching one origin.
func (n *Service) HistoryUndoOrigin(ctx context.Context, req protocol.NoteHistoryUndoOriginRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.HistoryUndoOrigin(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return res, nil
}

// HistoryCompact compacts operation history into a shallow snapshot and returns the Note.
func (n *Service) HistoryCompact(ctx context.Context, req protocol.NoteHistoryCompactRequest) (protocol.Note, *protocol.ApiError) {
	if err := n.mgr.HistoryCompact(ctx, req); err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return n.Get(ctx, req.ID)
}

// --- Cover, Asset Import, HTML Export, Embed Unfurl ---

// CoverSet saves, repositions, or clears a note cover image.

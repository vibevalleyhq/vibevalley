package note

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/pkg/core"
)

func (n *Service) BaseView(ctx context.Context, req protocol.BaseViewRequest) (protocol.BaseViewSnapshot, *protocol.ApiError) {
	res, err := n.mgr.BaseView(ctx, req)
	if err != nil {
		return protocol.BaseViewSnapshot{}, note.AsApiError(err)
	}
	return res, nil
}

// BaseUpsertRow inserts or updates a row in a base note sheet.
func (n *Service) BaseUpsertRow(ctx context.Context, req protocol.BaseUpsertRowRequest) (protocol.BaseViewSnapshot, *protocol.ApiError) {
	doc, apiErr := n.loadBaseDoc(ctx, req.ID)
	if apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	sheetID, _, err := note.UpsertRow(&doc, req, n.nowMS(), core.PrefixedID("row"))
	if err != nil {
		return protocol.BaseViewSnapshot{}, note.AsApiError(err)
	}
	if apiErr := n.saveBaseDoc(ctx, req.ID, &doc, req.Origin, "upsert base row"); apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	return n.BaseView(ctx, protocol.BaseViewRequest{ID: req.ID, SheetId: &sheetID})
}

// BaseCreate creates a Base note with template/sheets and returns both Note and initial BaseViewSnapshot.
func (n *Service) BaseCreate(ctx context.Context, req protocol.BaseCreateRequest) (protocol.BaseCreateResult, *protocol.ApiError) {
	created, err := n.mgr.BaseCreate(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.BaseCreateResult{}, note.AsApiError(err)
	}
	snap, apiErr := n.BaseView(ctx, protocol.BaseViewRequest{ID: created.ID})
	if apiErr != nil {
		return protocol.BaseCreateResult{}, apiErr
	}
	return protocol.BaseCreateResult{
		Note:     created,
		Snapshot: snap,
	}, nil
}

// BaseColumnMutate mutates Base sheet columns atomically.
func (n *Service) BaseColumnMutate(ctx context.Context, req protocol.BaseColumnMutateRequest) (protocol.BaseViewSnapshot, *protocol.ApiError) {
	doc, apiErr := n.loadBaseDoc(ctx, req.ID)
	if apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	sheetID, err := note.ApplyBaseColumnMutation(&doc, req, core.PrefixedID)
	if err != nil {
		return protocol.BaseViewSnapshot{}, note.AsApiError(err)
	}
	if apiErr := n.saveBaseDoc(ctx, req.ID, &doc, req.Origin, "mutate base column"); apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	return n.BaseView(ctx, protocol.BaseViewRequest{ID: req.ID, SheetId: &sheetID})
}

// BaseViewMutate mutates Base sheet views, filters, sorts, or decoration.
func (n *Service) BaseViewMutate(ctx context.Context, req protocol.BaseViewMutateRequest) (protocol.BaseViewSnapshot, *protocol.ApiError) {
	doc, apiErr := n.loadBaseDoc(ctx, req.ID)
	if apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	sheetID, viewID, err := note.ApplyBaseViewMutation(&doc, req, core.PrefixedID)
	if err != nil {
		return protocol.BaseViewSnapshot{}, note.AsApiError(err)
	}
	if apiErr := n.saveBaseDoc(ctx, req.ID, &doc, req.Origin, "mutate base view"); apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	return n.BaseView(ctx, protocol.BaseViewRequest{ID: req.ID, SheetId: &sheetID, ViewId: viewID})
}

// BaseRowMutate mutates Base rows (upsert, delete, reorder).
func (n *Service) BaseRowMutate(ctx context.Context, req protocol.BaseRowMutateRequest) (protocol.BaseViewSnapshot, *protocol.ApiError) {
	doc, apiErr := n.loadBaseDoc(ctx, req.ID)
	if apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	sheetID, _, _, err := note.ApplyBaseRowMutation(&doc, req, n.nowMS(), core.PrefixedID)
	if err != nil {
		return protocol.BaseViewSnapshot{}, note.AsApiError(err)
	}
	if apiErr := n.saveBaseDoc(ctx, req.ID, &doc, req.Origin, "mutate base row"); apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	return n.BaseView(ctx, protocol.BaseViewRequest{ID: req.ID, SheetId: &sheetID})
}

// BaseRunAgentColumn evaluates an agent column across targeted rows and persists updated cells.
func (n *Service) BaseRunAgentColumn(ctx context.Context, req protocol.BaseRunAgentColumnRequest) (protocol.BaseRunAgentColumnResult, *protocol.ApiError) {
	doc, apiErr := n.loadBaseDoc(ctx, req.ID)
	if apiErr != nil {
		return protocol.BaseRunAgentColumnResult{}, apiErr
	}
	if len(doc.Sheets) == 0 {
		return protocol.BaseRunAgentColumnResult{}, protocol.NewApiError(protocol.BizCodeNoteRefused, "base has no sheets")
	}
	sheetIdx := 0
	if req.SheetId != nil && *req.SheetId != "" {
		found := false
		for i := range doc.Sheets {
			if doc.Sheets[i].ID == *req.SheetId {
				sheetIdx = i
				found = true
				break
			}
		}
		if !found {
			return protocol.BaseRunAgentColumnResult{}, protocol.NewApiError(protocol.BizCodeNoteNotFound, "base sheet not found")
		}
	}
	sheet := &doc.Sheets[sheetIdx]
	var col *protocol.BaseColumn
	for i := range sheet.Columns {
		if sheet.Columns[i].ID == req.ColumnId {
			col = &sheet.Columns[i]
			break
		}
	}
	if col == nil {
		return protocol.BaseRunAgentColumnResult{}, protocol.NewApiError(protocol.BizCodeNoteNotFound, "base column not found")
	}
	targetRows := make(map[string]struct{})
	if req.RowIds != nil {
		for _, rid := range *req.RowIds {
			targetRows[rid] = struct{}{}
		}
	}
	tpl := ""
	if col.AgentConfig != nil {
		tpl = col.AgentConfig.PromptTemplate
	}
	updatedRowIDs := make([]string, 0)
	for i := range sheet.Rows {
		row := &sheet.Rows[i]
		if len(targetRows) > 0 {
			if _, ok := targetRows[row.ID]; !ok {
				continue
			}
		}
		if row.Cells == nil {
			row.Cells = make(map[string]protocol.BaseCellValue)
		}
		prompt := note.FormatAgentPrompt(tpl, sheet, row)
		if prompt == "" {
			prompt = "processed"
		}
		row.Cells[req.ColumnId] = note.TextCell(prompt)
		row.UpdatedAt = n.nowMS()
		updatedRowIDs = append(updatedRowIDs, row.ID)
	}
	if len(updatedRowIDs) > 0 {
		if apiErr := n.saveBaseDoc(ctx, req.ID, &doc, req.Origin, "run agent column"); apiErr != nil {
			return protocol.BaseRunAgentColumnResult{}, apiErr
		}
	}
	return protocol.BaseRunAgentColumnResult{
		NoteId:          req.ID,
		SheetId:         sheet.ID,
		ColumnId:        req.ColumnId,
		Executed:        uint32(len(updatedRowIDs)),
		UpdatedRowIds:   updatedRowIDs,
		SpawnedIssueIds: []string{},
	}, nil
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

// AnnotationDelete deletes a MediaAnnotation from a doc block or media note.
func (n *Service) AnnotationDelete(ctx context.Context, req protocol.NoteAnnotationDeleteRequest) (protocol.NoteAnnotationMutationResult, *protocol.ApiError) {
	item, err := n.mgr.Get(ctx, req.ID)
	if err != nil {
		return protocol.NoteAnnotationMutationResult{}, note.AsApiError(err)
	}
	maker := noteMakerFromOrigin(req.Origin)
	meta := note.CommitMetaForMaker(maker, core.OptString("delete annotation"), n.nowMS())
	if item.NoteType == protocol.NoteTypeDoc {
		if req.BlockId == nil || strings.TrimSpace(*req.BlockId) == "" {
			return protocol.NoteAnnotationMutationResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "blockId is required for doc annotation delete")
		}
		dv, err := n.mgr.DocView(ctx, req.ID)
		if err != nil {
			return protocol.NoteAnnotationMutationResult{}, note.AsApiError(err)
		}
		_, remaining, err := note.DeleteDocBlockAnnotation(dv.Blocks, *req.BlockId, req.AnnotationId)
		if err != nil {
			return protocol.NoteAnnotationMutationResult{}, note.AsApiError(err)
		}
		docJSON, err := json.MarshalIndent(struct {
			SchemaVersion int                 `json:"schemaVersion"`
			Blocks        []protocol.DocBlock `json:"blocks"`
		}{SchemaVersion: 1, Blocks: dv.Blocks}, "", "  ")
		if err != nil {
			return protocol.NoteAnnotationMutationResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		if _, err := n.mgr.WriteFilesWithMeta(ctx, maker, protocol.NoteFileWriteRequest{
			ID: req.ID,
			Files: []protocol.NoteFileWriteItem{{
				Path:    protocol.TypeSpec(protocol.NoteTypeDoc).EntryPath,
				Content: string(docJSON),
			}},
			Origin: req.Origin,
		}, meta); err != nil {
			return protocol.NoteAnnotationMutationResult{}, note.AsApiError(err)
		}
		return protocol.NoteAnnotationMutationResult{
			NoteId:      req.ID,
			BlockId:     req.BlockId,
			Annotations: protocol.NonNilSlice(remaining),
			Summary:     note.SummarizeAnnotations(remaining),
		}, nil
	}
	entryPath := protocol.TypeSpec(protocol.NoteTypeMedia).EntryPath
	fc, err := n.mgr.GetFile(ctx, protocol.NoteFileGetRequest{ID: req.ID, Path: entryPath})
	if err != nil {
		return protocol.NoteAnnotationMutationResult{}, note.AsApiError(err)
	}
	updated, _, remaining, err := note.DeleteMediaDocAnnotation(fc.Content, req.BlockId, req.AnnotationId)
	if err != nil {
		return protocol.NoteAnnotationMutationResult{}, note.AsApiError(err)
	}
	if _, err := n.mgr.WriteFilesWithMeta(ctx, maker, protocol.NoteFileWriteRequest{
		ID: req.ID,
		Files: []protocol.NoteFileWriteItem{{
			Path:    entryPath,
			Content: updated,
		}},
		Origin: req.Origin,
	}, meta); err != nil {
		return protocol.NoteAnnotationMutationResult{}, note.AsApiError(err)
	}
	return protocol.NoteAnnotationMutationResult{
		NoteId:      req.ID,
		BlockId:     req.BlockId,
		Annotations: protocol.NonNilSlice(remaining),
		Summary:     note.SummarizeAnnotations(remaining),
	}, nil
}

// BaseSyncReview bidirectionally syncs MediaAnnotation pins in a doc note with a review Base note.
func (n *Service) BaseSyncReview(ctx context.Context, req protocol.NoteReviewSyncRequest) (protocol.NoteReviewSyncResult, *protocol.ApiError) {
	dv, err := n.mgr.DocView(ctx, req.ID)
	if err != nil {
		return protocol.NoteReviewSyncResult{}, note.AsApiError(err)
	}
	baseID := protocol.NoteId("")
	sheetID := req.SheetId
	if req.BaseNoteId != nil && *req.BaseNoteId != "" {
		baseID = *req.BaseNoteId
	} else if foundBase, foundSheet, ok := note.FindFirstBaseEmbed(dv.Blocks); ok {
		baseID = foundBase
		if sheetID == nil {
			sheetID = foundSheet
		}
	}
	createdBase := false
	var baseDoc note.BaseDocument
	if baseID == "" {
		baseDoc = note.DefaultReviewBaseDocument(req.SpawnIssueRepo, n.nowMS())
		encoded, serErr := note.SerializeBaseDocument(&baseDoc)
		if serErr != nil {
			return protocol.NoteReviewSyncResult{}, protocol.NewApiError(protocol.BizCodeInternalError, serErr.Error())
		}
		created, cErr := n.Create(ctx, protocol.NoteRequest{
			Title:    "Review Checklist",
			NoteType: protocol.NoteTypeBase,
			Content:  &encoded,
		})
		if cErr != nil {
			return protocol.NoteReviewSyncResult{}, cErr
		}
		baseID = created.ID
		createdBase = true
	} else {
		var apiErr *protocol.ApiError
		baseDoc, apiErr = n.loadBaseDoc(ctx, baseID)
		if apiErr != nil {
			return protocol.NoteReviewSyncResult{}, apiErr
		}
	}
	dir := protocol.ReviewSyncDirectionDocToBase
	if req.Direction != nil && *req.Direction != "" {
		dir = *req.Direction
	}
	outcome, err := note.ReconcileReviewChecklist(req.ID, dv.Blocks, &baseDoc, sheetID, dir, n.nowMS(), func() string { return core.PrefixedID("row") })
	if err != nil {
		return protocol.NoteReviewSyncResult{}, note.AsApiError(err)
	}
	if outcome.BaseChanged || createdBase {
		if apiErr := n.saveBaseDoc(ctx, baseID, &baseDoc, req.Origin, "sync review checklist"); apiErr != nil {
			return protocol.NoteReviewSyncResult{}, apiErr
		}
	}
	if outcome.DocChanged {
		docJSON, mErr := json.MarshalIndent(struct {
			SchemaVersion int                 `json:"schemaVersion"`
			Blocks        []protocol.DocBlock `json:"blocks"`
		}{SchemaVersion: 1, Blocks: dv.Blocks}, "", "  ")
		if mErr == nil {
			maker := noteMakerFromOrigin(req.Origin)
			meta := note.CommitMetaForMaker(maker, core.OptString("sync review annotations"), n.nowMS())
			_, _ = n.mgr.WriteFilesWithMeta(ctx, maker, protocol.NoteFileWriteRequest{
				ID: req.ID,
				Files: []protocol.NoteFileWriteItem{{
					Path:    protocol.TypeSpec(protocol.NoteTypeDoc).EntryPath,
					Content: string(docJSON),
				}},
				Origin: req.Origin,
			}, meta)
		}
	}
	snap, apiErr := n.BaseView(ctx, protocol.BaseViewRequest{ID: baseID, SheetId: &outcome.SheetID})
	if apiErr != nil {
		return protocol.NoteReviewSyncResult{}, apiErr
	}
	var annSummary protocol.MediaAnnotationSummary
	if s := note.DocAnnotationSummary(dv.Blocks); s != nil {
		annSummary = *s
	}
	return protocol.NoteReviewSyncResult{
		DocNoteId:          req.ID,
		BaseNoteId:         baseID,
		SheetId:            outcome.SheetID,
		CreatedBase:        createdBase,
		LinkedCount:        outcome.LinkedCount,
		UpdatedAnnotations: outcome.UpdatedAnnotations,
		UpdatedRows:        outcome.UpdatedRows,
		Summary:            annSummary,
		BaseSnapshot:       snap,
	}, nil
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
	sort.Strings(refs)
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

// CollabExport exports incremental CRDT updates or a full snapshot.
func (n *Service) CollabExport(ctx context.Context, req protocol.NoteCollabExportRequest) (protocol.NoteCollabExportResult, *protocol.ApiError) {
	res, err := n.mgr.CollabExport(ctx, req)
	if err != nil {
		return protocol.NoteCollabExportResult{}, note.AsApiError(err)
	}
	return res, nil
}

// CollabImport imports incremental CRDT updates or a snapshot into a note.
func (n *Service) CollabImport(ctx context.Context, req protocol.NoteCollabImportRequest) (protocol.NoteCollabImportResult, *protocol.ApiError) {
	res, err := n.mgr.CollabImport(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.NoteCollabImportResult{}, note.AsApiError(err)
	}
	return res, nil
}

// --- Cover, Asset Import, HTML Export, Embed Unfurl ---

// CoverSet saves, repositions, or clears a note cover image.

package notes

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (st *Page) applyCoverPresetLocked(assetOrPreset string) {
	st.CoverCleared = false
	if strings.HasPrefix(assetOrPreset, "preset:") {
		st.CoverPreset = assetOrPreset
		st.CoverCustom = ""
		if st.CoverWorld != nil {
			switch assetOrPreset {
			case "preset:morning":
				st.CoverWorld.SetTimeOfDay(engine.TimeDawn)
			case "preset:day":
				st.CoverWorld.SetTimeOfDay(engine.TimeNoon)
			case "preset:evening":
				st.CoverWorld.SetTimeOfDay(engine.TimeDusk)
			case "preset:night":
				st.CoverWorld.SetTimeOfDay(engine.TimeNight)
			case "preset:paper":
				st.CoverWorld.SetTimeOfDay(engine.TimeNoon)
			}
		}
		return
	}
	st.CoverCustom = assetOrPreset
}

func (st *Page) setCoverRPC(s *state.App, noteID, assetOrPreset string, clear bool) {
	req := protocol.NoteCoverSetRequest{
		ID: protocol.NoteId(noteID),
	}
	if clear {
		req.Clear = new(true)
	} else {
		req.AssetPath = &assetOrPreset
		src := "preset"
		if !strings.HasPrefix(assetOrPreset, "preset:") {
			src = "asset"
		}
		req.Source = &src
	}

	if clear {
		st.CoverCleared = true
		st.CoverCustom = ""
		st.LastStatusMsg = "已清除封面"
	} else {
		st.applyCoverPresetLocked(assetOrPreset)
		st.LastStatusMsg = "已切换封面 " + assetOrPreset
	}
	if st.coverPickerSig != nil {
		st.coverPickerSig.Set(false)
	}

	if s != nil && s.Bridge != nil {
		_, _ = s.Bridge.Call(context.Background(), protocol.OpNoteCoverSet, req)
	}
	st.bump(s)
}

func (st *Page) loadHistoryRPC(s *state.App, noteID string) {
	var entries []protocol.NoteHistoryEntry
	if s != nil && s.Bridge != nil {
		entries, _ = s.Bridge.Call(context.Background(), protocol.OpNoteHistoryList, protocol.NoteHistoryListRequest{
			ID:    protocol.NoteId(noteID),
			Limit: new(int64(30)),
		})
	}
	st.HistoryPreview = nil
	st.HistorySelected = ""
	st.HistoryEntries = entries
	st.dismissNoteDrawersLocked()
	st.HistoryOpen = true
	if st.moreMenuSig != nil {
		st.moreMenuSig.Set(false)
	}
	st.bump(s)
}

func (st *Page) previewHistoryRPC(s *state.App, noteID, frontiers string) {
	if s != nil && s.Bridge != nil {
		if preview, err := s.Bridge.Call(context.Background(), protocol.OpNoteHistoryPreview, protocol.NoteHistoryPreviewRequest{
			ID:        protocol.NoteId(noteID),
			Frontiers: frontiers,
		}); err == nil && preview.Frontiers != "" {
			st.HistorySelected = frontiers
			st.HistoryPreview = &preview
			st.LastStatusMsg = "正在预览修订 " + design.TruncateRunes(frontiers, 16)
			st.bump(s)
			return
		}
	}
	st.HistorySelected = frontiers
	st.HistoryPreview = nil
	st.bump(s)
}

func (st *Page) restoreHistoryRPC(s *state.App, noteID, frontiers string) {
	active := st.selectedEntryLocked()
	valid := active.ID == noteID && st.HistorySelected == frontiers && revisionText(st.HistoryPreview, noteID, frontiers) != ""
	if !valid {
		return
	}
	if s == nil || s.Bridge == nil {
		s.NotifyError(locales.NotesRestore(), fmt.Errorf("bridge unavailable"))
		return
	}
	_, err := s.Bridge.Call(context.Background(), protocol.OpNoteHistoryRestore, protocol.NoteHistoryRestoreRequest{ID: noteID, Frontiers: frontiers})
	if err != nil {
		s.NotifyError(locales.NotesRestore(), err)
		return
	}
	st.selectAndLoadNoteRPC(s, active)
}

func (st *Page) exportHTMLRPC(s *state.App, noteID string) {
	if st.moreMenuSig != nil {
		st.moreMenuSig.Set(false)
	}
	st.ExportResult = nil
	if s == nil || s.Bridge == nil {
		st.showNotice(s, noteID, locales.NotesExportFailure(), func() { st.exportHTMLRPC(s, noteID) })
		return
	}
	preset := protocol.NoteExportPresetDoc
	res, err := s.Bridge.Call(context.Background(), protocol.OpNoteExportHtml, protocol.NoteExportHtmlRequest{ID: protocol.NoteId(noteID), Preset: &preset})
	if err != nil || res.Path == "" || res.Bytes == 0 {
		st.showNotice(s, noteID, locales.NotesExportFailure(), func() { st.exportHTMLRPC(s, noteID) })
		return
	}
	dest, err := s.SaveExportFile(res.Path, res.Filename)
	st.finishExport(s, noteID, res, dest, err)
}

// The native dialog returns a destination only. Copy the server export
// atomically before reporting a successful save to the user.
func (st *Page) finishExport(s *state.App, noteID string, res protocol.NoteExportHtmlResult, dest string, err error) {
	if err == nil && dest == "" {
		st.showNotice(s, noteID, locales.NotesExportCancelled(), nil)
		return
	}
	if err == nil {
		data, readErr := os.ReadFile(res.Path)
		if readErr == nil && len(data) > 0 && uint64(len(data)) == res.Bytes {
			saved, writeErr := note.WriteExportHTMLAtomic(dest, string(data))
			if writeErr == nil {
				st.ExportResult = &saved
				st.showNotice(s, noteID, locales.NotesExportSaved(saved.Path), nil)
				return
			}
		}
	}
	st.showNotice(s, noteID, locales.NotesExportFailure(), func() { st.exportHTMLRPC(s, noteID) })
}

func sendPresenceRPC(s *state.App, noteID, blockID, status string) {
	if s == nil || s.Bridge == nil {
		return
	}
	now := time.Now().UnixMilli()
	color := "#4D7A2A"
	req := protocol.NotePresenceUpdateRequest{
		ID: protocol.NoteId(noteID),
		Presence: &protocol.NotePresence{
			ID:        "human-1",
			Name:      "你",
			Color:     &color,
			Kind:      protocol.NotePresenceKindCursor,
			NodeId:    &blockID,
			Status:    &status,
			UpdatedAt: now,
		},
	}
	_ = s.Bridge.CallVoid(context.Background(), protocol.OpNotePresenceUpdate, req)
}

func (st *Page) recordPresence(blockID string) {
	st.LastPresenceBlock = blockID
	st.PresenceUpdates++
}

func (st *Page) emitPresenceAsync(s *state.App, noteID, blockID, status string) {
	if !platform.IsAppRunning() {
		st.emitPresenceRPC(s, noteID, blockID, status)
		return
	}
	st.recordPresence(blockID)
	st.ensureTasksLocked().Go("notes-presence-"+noteID, func(_ context.Context) {
		sendPresenceRPC(s, noteID, blockID, status)
	})
}

func (st *Page) emitPresenceRPC(s *state.App, noteID, blockID, status string) {
	sendPresenceRPC(s, noteID, blockID, status)
	st.recordPresence(blockID)
}

func (st *Page) unfurlURLRPC(s *state.App, noteID, rawURL string) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return
	}
	var meta protocol.EmbedMeta
	var err error
	if s != nil && s.Bridge != nil {
		meta, err = s.Bridge.Call(context.Background(), protocol.OpNoteEmbedUnfurl, protocol.NoteEmbedUnfurlRequest{Url: u})
	} else {
		err = fmt.Errorf("bridge unavailable")
	}
	if err != nil || meta.CanonicalUrl == "" {
		title := u
		site := "Web Link"
		meta = protocol.EmbedMeta{
			Provider:     protocol.EmbedKindWeb,
			CanonicalUrl: u,
			Title:        &title,
			SiteName:     &site,
		}
	}

	st.UnfurlResults = append(st.UnfurlResults, meta)
	st.NextBlockSeq++
	blockID := fmt.Sprintf("blk_embed_%d", st.NextBlockSeq)
	embedBlock := protocol.DocBlock{
		ID: blockID,
		Kind: protocol.BlockKind{
			Type: protocol.BlockKindTypeEmbed,
			Embed: &protocol.BlockEmbed{
				Url:  meta.CanonicalUrl,
				Meta: &meta,
			},
		},
	}
	st.DocBlocks = append(st.DocBlocks, embedBlock)
	st.LastStatusMsg = "已解析链接预览: " + meta.CanonicalUrl

	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
		Op:          protocol.DocMutationOpInsertBlock,
		InsertBlock: &protocol.DocMutationInsertBlock{Block: embedBlock},
	}}, "insert embed "+meta.CanonicalUrl)
	st.emitPresenceRPC(s, noteID, blockID, "unfurl")
	st.bump(s)
}

func (st *Page) uploadAndImportAttachmentRPC(s *state.App, noteID, sourcePath string, setAsCover bool) {
	p := strings.TrimSpace(sourcePath)
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		st.showNotice(s, noteID, locales.NotesAssetInvalid(), nil)
		return
	}
	data, err := os.ReadFile(p)
	if err != nil || len(data) == 0 {
		st.showNotice(s, noteID, locales.NotesAssetInvalid(), nil)
		return
	}
	retry := func() { st.uploadAndImportAttachmentRPC(s, noteID, p, setAsCover) }
	if s == nil || s.Bridge == nil {
		st.showNotice(s, noteID, locales.NotesAssetFailed(), retry)
		return
	}
	att, err := s.Bridge.Call(context.Background(), protocol.OpAttachmentCreate, protocol.AttachmentUpload{
		Name: filepath.Base(p), Type: http.DetectContentType(data), Data: base64.StdEncoding.EncodeToString(data),
	})
	if err != nil || att.Id == "" {
		st.showNotice(s, noteID, locales.NotesAssetFailed(), retry)
		return
	}

	st.importAttachmentRPC(s, noteID, att, setAsCover, retry)
}
func (st *Page) importAttachmentRPC(s *state.App, noteID string, att protocol.Attachment, setAsCover bool, retry func()) {
	if s == nil || s.Bridge == nil {
		st.showNotice(s, noteID, locales.NotesAssetFailed(), retry)
		return
	}
	// Resolve the attachment locally for the editor preview.
	localPath := ""
	if af, fileErr := s.Bridge.Call(context.Background(), opAttachmentFile, protocol.AttachmentFileInput{Id: att.Id}); fileErr == nil {
		localPath = af.Path
	}

	// 3. note.asset.import
	origin := "human:desktop"
	impReq := protocol.NoteAssetImportRequest{
		ID:           protocol.NoteId(noteID),
		AttachmentId: &att.Id,

		SetAsCover: &setAsCover,
		Origin:     &origin,
	}
	impRes, err := s.Bridge.Call(context.Background(), protocol.OpNoteAssetImport, impReq)
	if err != nil || impRes.AssetPath == "" {
		st.showNotice(s, noteID, locales.NotesAssetFailed(), retry)
		return
	}
	assetPath := impRes.AssetPath
	st.notice = noteNotice{}
	st.AssetPanelOpen = false
	st.Attachments = append(st.Attachments, noteAttachmentItem{
		ID:        att.Id,
		Name:      att.Name,
		Mime:      att.Type,
		Size:      att.Size,
		LocalPath: localPath,
		AssetPath: assetPath,
	})
	anchor := st.assetAnchor
	st.assetAnchor = ""
	kind := protocol.MediaKindImage
	if strings.HasPrefix(att.Type, "video/") {
		kind = protocol.MediaKindVideo
	}
	if strings.HasPrefix(att.Type, "audio/") {
		kind = protocol.MediaKindAudio
	}
	mediaBlock := protocol.DocBlock{
		Kind: protocol.BlockKind{
			Type: protocol.BlockKindTypeMedia,
			Media: &protocol.BlockMedia{
				MediaKind: kind,
				Src:       assetPath,
				Caption:   &att.Name,
			},
		},
	}
	if setAsCover {
		st.applyCoverPresetLocked(assetPath)
	}
	st.LastStatusMsg = "已导入附件: " + assetPath
	// AssetImport writes the binary. The document needs its own undoable insertion.
	if !setAsCover && impRes.Note.NoteType == protocol.NoteTypeDoc {
		st.insertDocBlockAtRPC(s, noteID, anchor, mediaBlock, true)
	}
	st.AssetPathInput.Set("")
	st.bump(s)
}

func (st *Page) listNoteFilesRPC(s *state.App, noteID string) {
	var files []protocol.NoteFileMeta
	if s != nil && s.Bridge != nil {
		if res, err := s.Bridge.Call(context.Background(), protocol.OpNoteFileList, protocol.NoteFileListRequest{
			ID: protocol.NoteId(noteID),
		}); err == nil {
			files = res.Files
		}
	}
	if len(files) == 0 {
		files = []protocol.NoteFileMeta{
			{Path: "structure/doc.json", Mime: "application/json", Size: int64(len(st.currentMarkdownLocked()))},
			{Path: "manifest.json", Mime: "application/json", Size: 184},
		}
	}
	st.NoteFiles = files
	st.HistoryOpen = false
	st.FilesDrawerOpen = true
	if st.moreMenuSig != nil {
		st.moreMenuSig.Set(false)
	}
	st.bump(s)
}

func (st *Page) getNoteFileRPC(s *state.App, noteID, path string) {
	content := ""
	if s != nil && s.Bridge != nil {
		if fc, err := s.Bridge.Call(context.Background(), protocol.OpNoteFileGet, protocol.NoteFileGetRequest{
			ID:   protocol.NoteId(noteID),
			Path: path,
		}); err == nil {
			content = fc.Content
		}
	}
	if content == "" && path == "structure/doc.json" {
		content = st.currentMarkdownLocked()
	}
	st.SelectedFilePath = path
	st.LastStatusMsg = "已加载文件 " + path
	st.FileEditorDraft.Set(content)
	st.bump(s)
}

func (st *Page) writeNoteFileRPC(s *state.App, noteID, path, content, summary string) bool {
	p := strings.TrimSpace(path)
	if p == "" {
		return false
	}
	enc := protocol.NoteFileEncodingUtf8
	origin := "human:desktop"
	req := protocol.NoteFileWriteRequest{
		ID: protocol.NoteId(noteID),
		Files: []protocol.NoteFileWriteItem{{
			Path:     p,
			Content:  content,
			Encoding: &enc,
		}},
		Origin:  &origin,
		Summary: &summary,
	}
	var wr protocol.NoteFileWriteResult
	var err error
	if s != nil && s.Bridge != nil {
		wr, err = s.Bridge.Call(context.Background(), protocol.OpNoteFileWrite, req)
	} else {
		err = fmt.Errorf("bridge unavailable")
	}
	if err != nil {
		st.FileOpError = locales.NotesSaveSyncFailed() + ": " + err.Error()
		st.LastStatusMsg = st.FileOpError
		st.bump(s)
		return false
	}
	st.FileOpError = ""
	if len(wr.Files) > 0 {
		st.NoteFiles = wr.Files
	} else {
		found := false
		for i := range st.NoteFiles {
			if st.NoteFiles[i].Path == p {
				st.NoteFiles[i].Size = int64(len(content))
				found = true
				break
			}
		}
		if !found {
			st.NoteFiles = append(st.NoteFiles, protocol.NoteFileMeta{Path: p, Mime: "text/plain", Size: int64(len(content))})
		}
	}
	st.SelectedFilePath = p
	st.LastStatusMsg = locales.NotesSaveFile() + " " + p
	st.bump(s)
	return true
}

func (st *Page) deleteNoteFileRPC(s *state.App, noteID, path string) {
	origin := "human:desktop"
	summary := "delete " + path
	var err error
	if s != nil && s.Bridge != nil {
		_, err = s.Bridge.Call(context.Background(), protocol.OpNoteFileDelete, protocol.NoteFileDeleteRequest{
			ID:      protocol.NoteId(noteID),
			Path:    path,
			Origin:  &origin,
			Summary: &summary,
		})
	} else {
		err = fmt.Errorf("bridge unavailable")
	}
	st.ConfirmDeleteFilePath = ""
	if err != nil {
		st.FileOpError = locales.BoardDeleteFailed() + err.Error()
		st.LastStatusMsg = st.FileOpError
		st.bump(s)
		return
	}
	st.FileOpError = ""
	next := make([]protocol.NoteFileMeta, 0, len(st.NoteFiles))
	for _, f := range st.NoteFiles {
		if f.Path != path {
			next = append(next, f)
		}
	}
	st.NoteFiles = next
	if st.SelectedFilePath == path {
		st.SelectedFilePath = ""
		st.FileEditorDraft.Set("")
	}
	st.LastStatusMsg = locales.CommonDelete() + " " + path
	st.bump(s)
}

func (st *Page) resolveSuggestionRPC(s *state.App, noteID, sugID string, accept bool) {
	op := protocol.OpNoteSuggestionReject
	if accept {
		op = protocol.OpNoteSuggestionAccept
	}
	var err error
	if s != nil && s.Bridge != nil {
		_, err = s.Bridge.Call(context.Background(), op, protocol.NoteSuggestionAcceptInput{
			ID:         protocol.NoteId(noteID),
			Suggestion: protocol.SuggestionId(sugID),
		})
	} else {
		err = fmt.Errorf("bridge unavailable")
	}
	if err != nil {
		st.showNotice(s, noteID, locales.NotesSuggestionUnsynced(), func() { st.resolveSuggestionRPC(s, noteID, sugID, accept) })
		return
	}

	st.notice = noteNotice{}
	st.applySuggestionLocked(sugID, accept)
	if sugs, ok := st.uxLocked().ServerSuggestions[noteID]; ok {
		for i := range sugs {
			if string(sugs[i].ID) == sugID {
				if accept {
					sugs[i].Status = protocol.SuggestionStatusAccepted
				} else {
					sugs[i].Status = protocol.SuggestionStatusRejected
				}
			}
		}
		st.uxLocked().ServerSuggestions[noteID] = sugs
	}
	entry := st.selectedEntryLocked()

	if accept && entry.ID == noteID {
		st.fetchNoteDetailAndContent(s, entry, nil)
	}
	st.bump(s)
}

func (st *Page) undoOriginRPC(s *state.App, noteID string) {
	origin := st.LastAgentOrig
	st.undoLastAgentOriginLocked()
	if origin != "" && s != nil && s.Bridge != nil {
		_, _ = s.Bridge.Call(context.Background(), protocol.OpNoteHistoryUndoOrigin, protocol.NoteHistoryUndoOriginRequest{
			ID:     protocol.NoteId(noteID),
			Origin: origin,
		})
	}
	st.bump(s)
}

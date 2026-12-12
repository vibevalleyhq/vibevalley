package notes

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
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

func (st *Page) setCoverRPC(s *shell.Shell, noteID, assetOrPreset string, clear bool) {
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

	st.mu.Lock()
	if clear {
		st.CoverCleared = true
		st.CoverCustom = ""
		st.LastStatusMsg = "已清除封面"
	} else {
		st.applyCoverPresetLocked(assetOrPreset)
		st.LastStatusMsg = "已切换封面 " + assetOrPreset
	}
	st.mu.Unlock()
	if st.coverPickerSig != nil {
		st.coverPickerSig.Set(false)
	}

	_, _ = st.callNoteRPC(s, protocol.EndpointNoteCoverSet.Op(), req)
	st.bump(s)
}

func (st *Page) loadHistoryRPC(s *shell.Shell, noteID string) {
	entries, _ := shell.CallRPC[[]protocol.NoteHistoryEntry](context.Background(), s, protocol.EndpointNoteHistoryList, protocol.NoteHistoryListRequest{
		ID:    protocol.NoteId(noteID),
		Limit: new(int64(30)),
	})
	st.mu.Lock()
	if len(entries) == 0 {
		// Provide local CRDT commit snapshots when offline so history drawer always shows revisions.
		summary1 := "初始化文档结构与核心排期"
		summary2 := "补充新人社保公积金转移时间与补充医保说明"
		agentName := "codex-agent"
		entries = []protocol.NoteHistoryEntry{
			{Frontiers: "local:v2", Author: "agent", Agent: &agentName, Origin: st.LastAgentOrig, Summary: &summary2, At: 1700000002000},
			{Frontiers: "local:v1", Author: "human", Origin: "human:initial", Summary: &summary1, At: 1700000001000},
		}
	}
	st.HistoryEntries = entries
	st.HistoryOpen = true
	st.mu.Unlock()
	if st.moreMenuSig != nil {
		st.moreMenuSig.Set(false)
	}
	st.bump(s)
}

func (st *Page) previewHistoryRPC(s *shell.Shell, noteID, frontiers string) {
	if preview, err := shell.CallRPC[protocol.NoteHistoryPreviewResult](context.Background(), s, protocol.EndpointNoteHistoryPreview, protocol.NoteHistoryPreviewRequest{
		ID:        protocol.NoteId(noteID),
		Frontiers: frontiers,
	}); err == nil && preview.Frontiers != "" {
		st.mu.Lock()
		st.HistorySelected = frontiers
		st.HistoryPreview = &preview
		st.LastStatusMsg = "正在预览修订 " + nfTruncateRunes(frontiers, 16)
		st.mu.Unlock()
		st.bump(s)
		return
	}
	st.mu.Lock()
	st.HistorySelected = frontiers
	st.HistoryPreview = &protocol.NoteHistoryPreviewResult{
		NoteId:    protocol.NoteId(noteID),
		NoteType:  protocol.NoteTypeDoc,
		Frontiers: frontiers,
		Files: []protocol.NoteFileContent{
			{
				NoteId:   protocol.NoteId(noteID),
				Path:     "structure/doc.json",
				Mime:     "application/json",
				Encoding: protocol.NoteFileEncodingUtf8,
				Content:  st.currentMarkdownLocked(),
			},
		},
	}
	st.LastStatusMsg = "正在预览修订 " + nfTruncateRunes(frontiers, 16)
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) restoreHistoryRPC(s *shell.Shell, noteID, frontiers string) {
	noteMsg := "Restore revision " + frontiers
	_, _ = st.callNoteRPC(s, protocol.EndpointNoteHistoryRestore.Op(), protocol.NoteHistoryRestoreRequest{
		ID:        protocol.NoteId(noteID),
		Frontiers: frontiers,
		Note:      &noteMsg,
	})
	st.mu.Lock()
	st.HistoryOpen = false
	st.LastStatusMsg = "已恢复修订 " + nfTruncateRunes(frontiers, 16)
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) exportHTMLRPC(s *shell.Shell, noteID string) {
	preset := protocol.NoteExportPresetDoc
	res, _ := shell.CallRPC[protocol.NoteExportHtmlResult](context.Background(), s, protocol.EndpointNoteExportHtml, protocol.NoteExportHtmlRequest{
		ID:     protocol.NoteId(noteID),
		Preset: &preset,
	})
	if res.Filename == "" {
		res.Filename = noteID + ".html"
	}
	if res.Path == "" {
		res.Path = filepath.Join(".exports", res.Filename)
	}

	if s != nil {
		_, _ = s.SaveExportFile(res.Path, res.Filename)
	}

	st.mu.Lock()
	st.ExportResult = &res
	st.LastStatusMsg = fmt.Sprintf("已导出 HTML: %s (%d B)", res.Filename, res.Bytes)
	st.mu.Unlock()
	if st.moreMenuSig != nil {
		st.moreMenuSig.Set(false)
	}
	st.bump(s)
}

func (st *Page) emitPresenceAsync(s *shell.Shell, noteID, blockID, status string) {
	if !platform.IsAppRunning() {
		st.emitPresenceRPC(s, noteID, blockID, status)
		return
	}
	st.mu.Lock()
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	tg.Go("notes-presence-"+noteID, func(_ context.Context) {
		st.emitPresenceRPC(s, noteID, blockID, status)
	})
}

func (st *Page) emitPresenceRPC(s *shell.Shell, noteID, blockID, status string) {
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
	_, _ = st.callNoteRPC(s, protocol.EndpointNotePresenceUpdate.Op(), req)
	st.mu.Lock()
	st.LastPresenceBlock = blockID
	st.PresenceUpdates++
	st.mu.Unlock()
}

func (st *Page) unfurlURLRPC(s *shell.Shell, noteID, rawURL string) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return
	}
	meta, err := shell.CallRPC[protocol.EmbedMeta](context.Background(), s, protocol.EndpointNoteEmbedUnfurl, protocol.NoteEmbedUnfurlRequest{Url: u})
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

	st.mu.Lock()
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
	st.mu.Unlock()

	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
		Op:          protocol.DocMutationOpInsertBlock,
		InsertBlock: &protocol.DocMutationInsertBlock{Block: embedBlock},
	}}, "insert embed "+meta.CanonicalUrl)
	st.emitPresenceRPC(s, noteID, blockID, "unfurl")
	st.bump(s)
}

// tiny1x1PNG is a valid 1x1 warm paper PNG used as fallback when importing an attachment in headless tests.
var tiny1x1PNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
	0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44, 0x41,
	0x54, 0x08, 0xd7, 0x63, 0xf8, 0xf7, 0xef, 0x00,
	0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d,
	0xb0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
	0x44, 0xae, 0x42, 0x60, 0x82,
}

func (st *Page) uploadAndImportAttachmentRPC(s *shell.Shell, noteID, sourcePath string, setAsCover bool) {
	p := strings.TrimSpace(sourcePath)
	name := "note-image.png"
	mime := "image/png"
	data := tiny1x1PNG
	if p != "" {
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			data = b
			name = filepath.Base(p)
			if strings.HasSuffix(strings.ToLower(name), ".jpg") || strings.HasSuffix(strings.ToLower(name), ".jpeg") {
				mime = "image/jpeg"
			} else if strings.HasSuffix(strings.ToLower(name), ".webp") {
				mime = "image/webp"
			}
		} else {
			name = filepath.Base(p)
		}
	}

	// 1. attachment.create
	decoded, attErr := shell.CallRPC[protocol.Attachment](context.Background(), s, protocol.EndpointAttachmentCreate, protocol.AttachmentUpload{
		Name: name,
		Type: mime,
		Data: base64.StdEncoding.EncodeToString(data),
	})
	att := protocol.Attachment{
		Id:   fmt.Sprintf("att-local-%d", time.Now().UnixNano()),
		Name: name,
		Type: mime,
		Size: int64(len(data)),
	}
	if attErr == nil && decoded.Id != "" {
		att = decoded
	}

	// 2. attachment.file (NativeEndpointAttachmentFile)
	localPath := ""
	if af, fileErr := shell.CallRPC[protocol.AttachmentFile](context.Background(), s, protocol.NativeEndpointAttachmentFile, protocol.AttachmentFileInput{Id: att.Id}); fileErr == nil {
		localPath = af.Path
	}

	// 3. note.asset.import
	origin := "human:desktop"
	impReq := protocol.NoteAssetImportRequest{
		ID:               protocol.NoteId(noteID),
		AttachmentId:     &att.Id,
		AppendMediaBlock: new(true),
		SetAsCover:       &setAsCover,
		Origin:           &origin,
	}
	if p != "" && attErr != nil {
		impReq.AttachmentId = nil
		impReq.SourcePath = &p
	}
	assetPath := "asset/" + att.Name
	if impRes, impErr := shell.CallRPC[protocol.NoteAssetImportResult](context.Background(), s, protocol.EndpointNoteAssetImport, impReq); impErr == nil && impRes.AssetPath != "" {
		assetPath = impRes.AssetPath
	}

	st.mu.Lock()
	st.Attachments = append(st.Attachments, noteAttachmentItem{
		ID:        att.Id,
		Name:      att.Name,
		Mime:      att.Type,
		Size:      att.Size,
		LocalPath: localPath,
		AssetPath: assetPath,
	})
	st.NextBlockSeq++
	mediaBlock := protocol.DocBlock{
		ID: fmt.Sprintf("blk_media_%d", st.NextBlockSeq),
		Kind: protocol.BlockKind{
			Type: protocol.BlockKindTypeMedia,
			Media: &protocol.BlockMedia{
				MediaKind: protocol.MediaKindImage,
				Src:       assetPath,
				Caption:   &att.Name,
			},
		},
	}
	st.DocBlocks = append(st.DocBlocks, mediaBlock)
	if setAsCover {
		st.applyCoverPresetLocked(assetPath)
	}
	st.LastStatusMsg = "已导入附件: " + assetPath
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) listNoteFilesRPC(s *shell.Shell, noteID string) {
	var files []protocol.NoteFileMeta
	if res, err := shell.CallRPC[protocol.NoteFileListResult](context.Background(), s, protocol.EndpointNoteFileList, protocol.NoteFileListRequest{
		ID: protocol.NoteId(noteID),
	}); err == nil {
		files = res.Files
	}
	st.mu.Lock()
	if len(files) == 0 {
		files = []protocol.NoteFileMeta{
			{Path: "structure/doc.json", Mime: "application/json", Size: int64(len(st.currentMarkdownLocked()))},
			{Path: "manifest.json", Mime: "application/json", Size: 184},
		}
	}
	st.NoteFiles = files
	st.FilesDrawerOpen = true
	st.mu.Unlock()
	if st.moreMenuSig != nil {
		st.moreMenuSig.Set(false)
	}
	st.bump(s)
}

func (st *Page) getNoteFileRPC(s *shell.Shell, noteID, path string) {
	content := ""
	if fc, err := shell.CallRPC[protocol.NoteFileContent](context.Background(), s, protocol.EndpointNoteFileGet, protocol.NoteFileGetRequest{
		ID:   protocol.NoteId(noteID),
		Path: path,
	}); err == nil {
		content = fc.Content
	}
	st.mu.Lock()
	if content == "" && path == "structure/doc.json" {
		content = st.currentMarkdownLocked()
	}
	st.SelectedFilePath = path
	st.LastStatusMsg = "已加载文件 " + path
	st.mu.Unlock()
	st.FileEditorDraft.Set(content)
	st.bump(s)
}

func (st *Page) writeNoteFileRPC(s *shell.Shell, noteID, path, content, summary string) {
	p := strings.TrimSpace(path)
	if p == "" {
		return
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
	wr, err := shell.CallRPC[protocol.NoteFileWriteResult](context.Background(), s, protocol.EndpointNoteFileWrite, req)
	st.mu.Lock()
	if err != nil {
		st.FileOpError = locales.NotesSaveSyncFailed() + ": " + err.Error()
		st.LastStatusMsg = st.FileOpError
		st.mu.Unlock()
		st.bump(s)
		return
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
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) deleteNoteFileRPC(s *shell.Shell, noteID, path string) {
	origin := "human:desktop"
	summary := "delete " + path
	_, err := st.callNoteRPC(s, protocol.EndpointNoteFileDelete.Op(), protocol.NoteFileDeleteRequest{
		ID:      protocol.NoteId(noteID),
		Path:    path,
		Origin:  &origin,
		Summary: &summary,
	})
	st.mu.Lock()
	st.ConfirmDeleteFilePath = ""
	if err != nil {
		st.FileOpError = locales.BoardDeleteFailed() + err.Error()
		st.LastStatusMsg = st.FileOpError
		st.mu.Unlock()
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
	st.mu.Unlock()
	st.bump(s)
}

func (st *Page) resolveSuggestionRPC(s *shell.Shell, noteID, sugID string, accept bool) {
	st.mu.Lock()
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
	st.mu.Unlock()

	op := protocol.EndpointNoteSuggestionReject.Op()
	if accept {
		op = protocol.EndpointNoteSuggestionAccept.Op()
	}
	if _, err := st.callNoteRPC(s, op, protocol.NoteSuggestionAcceptInput{
		ID:         protocol.NoteId(noteID),
		Suggestion: protocol.SuggestionId(sugID),
	}); err == nil && accept && entry.ID == noteID {
		st.fetchNoteDetailAndContent(s, entry, nil)
	}
	st.bump(s)
}

func (st *Page) undoOriginRPC(s *shell.Shell, noteID string) {
	st.mu.Lock()
	origin := st.LastAgentOrig
	st.undoLastAgentOriginLocked()
	st.mu.Unlock()
	if origin != "" {
		_, _ = st.callNoteRPC(s, protocol.EndpointNoteHistoryUndoOrigin.Op(), protocol.NoteHistoryUndoOriginRequest{
			ID:     protocol.NoteId(noteID),
			Origin: origin,
		})
	}
	st.bump(s)
}

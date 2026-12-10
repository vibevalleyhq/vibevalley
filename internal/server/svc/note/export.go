package note

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/note/exporthtml"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/crdt"
)

func (n *Service) CoverSet(ctx context.Context, req protocol.NoteCoverSetRequest) (*protocol.NoteCover, *protocol.ApiError) {
	res, err := n.mgr.SetCover(ctx, req)
	if err != nil {
		return nil, note.AsApiError(err)
	}
	return res, nil
}

// OpenCover streams a note's cover image for gateway.MediaPort (GET /note/{id}/cover).
func (n *Service) OpenCover(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
	if _, err := n.mgr.Get(ctx, id); err != nil {
		return nil, note.AsApiError(err)
	}
	cover := n.mgr.Storage.Cover(id)
	if cover == nil || strings.TrimSpace(cover.Path) == "" {
		return nil, protocol.NewApiError(protocol.BizCodeNoteNotFound, "note cover not found")
	}
	info, err := os.Stat(cover.Path)
	if err != nil || info.IsDir() {
		return nil, protocol.NewApiError(protocol.BizCodeNoteNotFound, "note cover file missing")
	}
	absPath := cover.Path
	ct := cover.Mime
	if ct == "" {
		ct = "image/png"
	}
	return &gateway.MediaFile{
		ContentType: ct,
		Size:        info.Size(),
		ModTime:     info.ModTime(),
		Open: func() (io.ReadSeekCloser, error) {
			return os.Open(absPath)
		},
	}, nil
}

// AssetImport imports an image into a note's asset/ directory from a local path or attachment id.
func (n *Service) AssetImport(ctx context.Context, req protocol.NoteAssetImportRequest) (protocol.NoteAssetImportResult, *protocol.ApiError) {
	if _, err := n.mgr.Get(ctx, req.ID); err != nil {
		return protocol.NoteAssetImportResult{}, note.AsApiError(err)
	}
	var data []byte
	var origName string
	switch {
	case req.SourcePath != nil && strings.TrimSpace(*req.SourcePath) != "":
		p := strings.TrimSpace(*req.SourcePath)
		info, err := os.Stat(p)
		if err != nil || info.IsDir() {
			return protocol.NoteAssetImportResult{}, protocol.NewApiError(protocol.BizCodeNoteNotFound, "source asset path not found")
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return protocol.NoteAssetImportResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		data = b
		origName = filepath.Base(p)
	case req.AttachmentId != nil && strings.TrimSpace(*req.AttachmentId) != "":
		att, err := n.sql.Storage.FindAttachment(ctx, strings.TrimSpace(*req.AttachmentId))
		if err != nil || att == nil {
			return protocol.NoteAssetImportResult{}, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
		}
		b, _, ok, err := n.storage.Get(ctx, storage.AttachmentKey(att.Id))
		if err != nil || !ok {
			return protocol.NoteAssetImportResult{}, protocol.NewApiError(protocol.BizCodeNotFound, "attachment content missing")
		}
		data = b
		origName = att.Name
	default:
		return protocol.NoteAssetImportResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "asset.import requires sourcePath or attachmentId")
	}
	imgMime, ext, _, _, err := note.ValidateImageBytes(data, true)
	if err != nil {
		return protocol.NoteAssetImportResult{}, note.AsApiError(err)
	}
	targetPath := ""
	if req.TargetPath != nil && strings.TrimSpace(*req.TargetPath) != "" {
		targetPath = strings.TrimSpace(*req.TargetPath)
	} else {
		hash := note.SHA256Hex(data)[:12]
		stem := strings.TrimSuffix(filepath.Base(origName), filepath.Ext(origName))
		if stem == "" {
			stem = "image"
		}
		targetPath = fmt.Sprintf("asset/%s-%s.%s", stem, hash, ext)
	}
	enc := protocol.NoteFileEncodingBase64
	// Encode base64 via standard encoding inside WriteFilesWithMeta
	b64 := encodeBase64(data)
	maker := noteMakerFromOrigin(req.Origin)
	meta := note.CommitMetaForMaker(maker, core.OptString("import asset"), n.nowMS())
	wr, err := n.mgr.WriteFilesWithMeta(ctx, maker, protocol.NoteFileWriteRequest{
		ID: req.ID,
		Files: []protocol.NoteFileWriteItem{{
			Path:     targetPath,
			Content:  b64,
			Encoding: &enc,
			Mime:     &imgMime,
		}},
		Origin: req.Origin,
	}, meta)
	if err != nil {
		return protocol.NoteAssetImportResult{}, note.AsApiError(err)
	}
	var fileMeta protocol.NoteFileMeta
	for _, f := range wr.Files {
		if f.Path == targetPath {
			fileMeta = f
			break
		}
	}
	var cover *protocol.NoteCover
	if req.SetAsCover != nil && *req.SetAsCover {
		c, cErr := n.CoverSet(ctx, protocol.NoteCoverSetRequest{
			ID:        req.ID,
			AssetPath: &targetPath,
			FocalY:    req.FocalY,
			Source:    req.Source,
			Prompt:    req.Prompt,
		})
		if cErr != nil {
			return protocol.NoteAssetImportResult{}, cErr
		}
		cover = c
	}
	updatedNote, apiErr := n.Get(ctx, req.ID)
	if apiErr != nil {
		return protocol.NoteAssetImportResult{}, apiErr
	}
	return protocol.NoteAssetImportResult{
		Note:      updatedNote,
		AssetPath: targetPath,
		File:      fileMeta,
		Cover:     cover,
	}, nil
}

func (n *Service) renderHTML(ctx context.Context, req protocol.NoteExportHtmlRequest) (string, protocol.NoteExportPreset, *protocol.ApiError) {
	item, err := n.mgr.Get(ctx, req.ID)
	if err != nil {
		return "", "", note.AsApiError(err)
	}
	preset := protocol.NoteExportPresetDoc
	if req.Preset != nil && *req.Preset == protocol.NoteExportPresetSlides {
		preset = protocol.NoteExportPresetSlides
	}
	var blocks []protocol.DocBlock
	if item.NoteType == protocol.NoteTypeDoc {
		dv, err := n.mgr.DocView(ctx, req.ID)
		if err != nil {
			return "", "", note.AsApiError(err)
		}
		blocks = dv.Blocks
	} else {
		fc, err := n.mgr.Read(ctx, protocol.NoteReadRequest{ID: req.ID, Version: req.Version})
		if err != nil {
			return "", "", note.AsApiError(err)
		}
		blocks = []protocol.DocBlock{{
			ID: "blk_export",
			Kind: protocol.BlockKind{
				Type: protocol.BlockKindTypeCode,
				Code: &protocol.BlockCode{Code: fc.Content},
			},
		}}
	}
	noteDir, _ := n.mgr.Storage.NoteDir(req.ID)
	coverPath := ""
	var focalY *float64
	if item.Cover != nil {
		coverPath = item.Cover.Path
		if item.Cover.FocalY != nil {
			v := float64(*item.Cover.FocalY)
			focalY = &v
		}
	}
	assetURIs, coverDataURI := exporthtml.LoadNoteAssets(noteDir, coverPath)
	includeNotes := req.IncludeSpeakerNotes != nil && *req.IncludeSpeakerNotes
	printMode := req.Print != nil && *req.Print
	html := exporthtml.RenderDocHTML(exporthtml.DocHTMLInput{
		Title:               item.Title,
		Blocks:              blocks,
		Assets:              assetURIs,
		CoverDataURI:        coverDataURI,
		CoverFocalY:         focalY,
		Preset:              preset,
		IncludeSpeakerNotes: includeNotes,
		Print:               printMode,
	})
	return html, preset, nil
}

// ExportHtml renders and atomically writes a self-contained HTML export for a note.
func (n *Service) ExportHtml(ctx context.Context, req protocol.NoteExportHtmlRequest) (protocol.NoteExportHtmlResult, *protocol.ApiError) {
	html, preset, apiErr := n.renderHTML(ctx, req)
	if apiErr != nil {
		return protocol.NoteExportHtmlResult{}, apiErr
	}
	noteDir, err := n.mgr.Storage.NoteDir(req.ID)
	if err != nil {
		return protocol.NoteExportHtmlResult{}, note.AsApiError(err)
	}
	filename := exporthtml.ExportHTMLFilename(req.ID, preset)
	targetPath := filepath.Join(noteDir, ".exports", filename)
	res, err := exporthtml.WriteExportHTMLAtomic(targetPath, html)
	if err != nil {
		return protocol.NoteExportHtmlResult{}, note.AsApiError(err)
	}
	res.Url = exporthtml.ExportHTMLURL(req.ID, preset)
	return res, nil
}

// ExportHTMLContent renders HTML on the fly for gateway.MediaPort (GET /note/{id}/export.html).
func (n *Service) ExportHTMLContent(ctx context.Context, id string) (string, *protocol.ApiError) {
	html, _, apiErr := n.renderHTML(ctx, protocol.NoteExportHtmlRequest{ID: id})
	if apiErr != nil {
		return "", apiErr
	}
	return html, nil
}

// EmbedUnfurl unfurls external URL metadata with SSRF guards.
func (n *Service) EmbedUnfurl(ctx context.Context, req protocol.NoteEmbedUnfurlRequest) (protocol.EmbedMeta, *protocol.ApiError) {
	res, err := n.mgr.UnfurlEmbed(ctx, req.Url)
	if err != nil {
		return protocol.EmbedMeta{}, note.AsApiError(err)
	}
	return res, nil
}

// FlushCollab flushes dirty CRDT rooms to SQL (called on graceful shutdown).
func (n *Service) FlushCollab(ctx context.Context) int {
	n.mgr.FlushAllPendingWrites(ctx)
	return n.mgr.FlushAllCollabRooms(ctx)
}

// --- storesqlNoteHost: clean 1:1 bridge from internal/note.NoteHost to *store.Service ---

// SubscribeChanges registers a non-blocking listener notified when notes change (noteID or "*").
func (n *Service) SubscribeChanges() (<-chan string, func()) {
	ch := make(chan string, 16)
	n.mu.Lock()
	if n.subs == nil {
		n.subs = make(map[chan string]struct{})
	}
	n.subs[ch] = struct{}{}
	n.mu.Unlock()
	return ch, func() {
		n.mu.Lock()
		delete(n.subs, ch)
		n.mu.Unlock()
	}
}

func (n *Service) notifyChange(noteID string) {
	if noteID == "" {
		noteID = "*"
	}
	n.mu.Lock()
	for ch := range n.subs {
		select {
		case ch <- noteID:
		default:
		}
	}
	n.mu.Unlock()
}

type storesqlNoteHost struct {
	sql      *store.Service
	storage  storage.Backend
	clock    core.Clock
	tasks    *core.TaskGroup
	feed     *feed.StateFeed
	onNotify func(noteID string)
}

func (h *storesqlNoteHost) nowMS() int64 {
	return h.clock.Now().UnixMilli()
}

var _ note.NoteHost = (*storesqlNoteHost)(nil)

func (h *storesqlNoteHost) Now() int64                  { return h.nowMS() }
func (h *storesqlNoteHost) Clock() core.Clock           { return h.clock }
func (h *storesqlNoteHost) Tasks() *core.TaskGroup      { return h.tasks }
func (h *storesqlNoteHost) Fetcher() note.UnfurlFetcher { return nil }
func (h *storesqlNoteHost) MarkDirty(mask protocol.SliceMask) {
	if h.feed != nil && mask != 0 {
		h.feed.MarkDirty(mask)
	}
	if h.onNotify != nil {
		h.onNotify("*")
	}
}

func toNoteRow(r *store.NoteRow) *note.NoteRow {
	if r == nil {
		return nil
	}
	return &note.NoteRow{
		ID:                r.ID,
		Title:             r.Title,
		NoteType:          r.NoteType,
		ParentID:          r.ParentID,
		SortOrder:         r.SortOrder,
		InTree:            r.InTree,
		Preview:           r.Preview,
		ByID:              r.ByID,
		ByName:            r.ByName,
		Version:           r.Version,
		Seq:               r.Seq,
		HumanTouchedPaths: r.HumanTouchedPaths,
		CreatedAt:         r.CreatedAt,
		UpdatedAt:         r.UpdatedAt,
	}
}

func toVersionRow(v store.VersionRow) note.VersionRow {
	return note.VersionRow{
		Version:   v.Version,
		StorageID: v.StorageID,
		Size:      v.Size,
		Note:      core.OptString(v.Note),
		ByID:      v.ByID,
		ByName:    v.ByName,
		CreatedAt: v.CreatedAt,
	}
}

func (h *storesqlNoteHost) GetNote(ctx context.Context, id protocol.NoteId) (*note.NoteRow, error) {
	r, err := h.sql.Note.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return toNoteRow(r), nil
}

func (h *storesqlNoteHost) ListNotes(ctx context.Context, filter note.NoteListFilter) ([]note.NoteRow, error) {
	limit := int(filter.Limit)
	if limit <= 0 {
		limit = 200
	}
	var rows []store.NoteRow
	var err error
	switch filter.Kind {
	case note.NoteListFilterInChannel:
		rows, err = h.sql.Note.ListInChannel(ctx, filter.Channel, filter.NoteType)
	case note.NoteListFilterForIssue:
		rows, err = h.sql.Note.ListForIssue(ctx, filter.IssueID, filter.NoteType)
	case note.NoteListFilterChildren:
		rows, err = h.sql.Note.ListChildren(ctx, filter.ParentID, filter.NoteType)
	default:
		rows, err = h.sql.Note.List(ctx, filter.NoteType, limit)
	}
	if err != nil {
		return nil, err
	}
	out := make([]note.NoteRow, 0, len(rows))
	for i := range rows {
		out = append(out, *toNoteRow(&rows[i]))
	}
	return out, nil
}

func (h *storesqlNoteHost) ListVersions(ctx context.Context, noteID protocol.NoteId) ([]note.VersionRow, error) {
	rows, err := h.sql.Note.Versions(ctx, noteID)
	if err != nil {
		return nil, err
	}
	out := make([]note.VersionRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, toVersionRow(r))
	}
	return out, nil
}

func (h *storesqlNoteHost) VersionsByNoteIDs(ctx context.Context, noteIDs []protocol.NoteId) (map[protocol.NoteId][]note.VersionRow, error) {
	m, err := h.sql.Note.VersionsByNoteIDs(ctx, noteIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[protocol.NoteId][]note.VersionRow, len(m))
	for k, list := range m {
		vers := make([]note.VersionRow, 0, len(list))
		for _, v := range list {
			vers = append(vers, toVersionRow(v))
		}
		out[k] = vers
	}
	return out, nil
}

func (h *storesqlNoteHost) GetVersion(ctx context.Context, noteID protocol.NoteId, version int64) (*note.VersionRow, error) {
	v, err := h.sql.Note.Version(ctx, noteID, version)
	if err != nil || v == nil {
		return nil, err
	}
	res := toVersionRow(*v)
	return &res, nil
}

func (h *storesqlNoteHost) DeleteNote(ctx context.Context, id protocol.NoteId) error {
	return h.sql.Note.Delete(ctx, id)
}

func (h *storesqlNoteHost) CollabSnapshot(ctx context.Context, noteID protocol.NoteId) ([]byte, bool, error) {
	b, err := h.sql.Note.CollabSnapshot(ctx, noteID)
	if err != nil {
		return nil, false, err
	}
	if len(b) == 0 {
		return nil, false, nil
	}
	return b, true, nil
}

func (h *storesqlNoteHost) UpsertCollabSnapshot(ctx context.Context, noteID protocol.NoteId, snapshot []byte, at int64) error {
	return h.sql.Note.UpsertCollabSnapshot(ctx, noteID, snapshot, at)
}

func (h *storesqlNoteHost) FileChangesAfter(ctx context.Context, noteID protocol.NoteId, afterSeq int64, limit int64) ([]note.FileChangeRow, error) {
	rows, err := h.sql.Note.FileChangesAfter(ctx, noteID, afterSeq, int(limit))
	if err != nil {
		return nil, err
	}
	out := make([]note.FileChangeRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, note.FileChangeRow{
			Seq:       r.Seq,
			Frontiers: r.Frontiers,
			Actor:     r.Actor,
			Paths:     r.Paths,
			Deleted:   r.Deleted,
		})
	}
	return out, nil
}

func (h *storesqlNoteHost) StoredSuggestions(ctx context.Context, noteID protocol.NoteId, limit int64) ([]note.StoredSuggestion, error) {
	rows, err := h.sql.Note.StoredSuggestions(ctx, noteID, int(limit))
	if err != nil {
		return nil, err
	}
	out := make([]note.StoredSuggestion, 0, len(rows))
	for _, r := range rows {
		out = append(out, note.StoredSuggestion{Wire: r.Wire, Origin: r.Origin})
	}
	return out, nil
}

func (h *storesqlNoteHost) StoredSuggestion(ctx context.Context, suggestionID string) (*note.StoredSuggestion, error) {
	r, err := h.sql.Note.StoredSuggestion(ctx, suggestionID)
	if err != nil || r == nil {
		return nil, err
	}
	return &note.StoredSuggestion{Wire: r.Wire, Origin: r.Origin}, nil
}

func (h *storesqlNoteHost) AddSuggestion(ctx context.Context, sug note.StoredSuggestion) error {
	return h.sql.Note.AddSuggestion(ctx, store.StoredSuggestion{Wire: sug.Wire, Origin: sug.Origin})
}

func (h *storesqlNoteHost) ResolveSuggestion(ctx context.Context, id string, status protocol.SuggestionStatus, at int64, resolvedBy string) error {
	return h.sql.Note.ResolveSuggestion(ctx, id, status, at, resolvedBy)
}

func (h *storesqlNoteHost) CreateNote(ctx context.Context, commit note.NoteCreateCommit) error {
	verNote := ""
	if commit.Version.Note != nil {
		verNote = *commit.Version.Note
	}
	return h.sql.CreateNoteCommit(ctx, store.NoteCreateCommit{
		Note: store.NewNote{
			ID:        commit.Note.ID,
			Title:     commit.Note.Title,
			NoteType:  commit.Note.NoteType,
			ParentID:  commit.Note.ParentID,
			SortOrder: commit.Note.SortOrder,
			InTree:    commit.Note.InTree,
			Preview:   commit.Note.Preview,
			ByID:      commit.Note.ByID,
			ByName:    commit.Note.ByName,
			Version:   commit.Note.Version,
			CreatedAt: commit.Note.CreatedAt,
		},
		Version: store.NewVersion{
			NoteID:    commit.Version.NoteID,
			Version:   commit.Version.Version,
			StorageID: commit.Version.StorageID,
			Size:      commit.Version.Size,
			Note:      verNote,
			ByID:      commit.Version.ByID,
			ByName:    commit.Version.ByName,
			CreatedAt: commit.Version.CreatedAt,
		},
		DocSnapshot: commit.DocSnapshot,
		IssueID:     commit.IssueID,
		ChannelID:   commit.ChannelID,
		Actor:       commit.Actor,
		Frontiers:   commit.Frontiers,
		Paths:       commit.Paths,
		ParsedLinks: commit.ParsedLinks,
		SyncPreview: commit.SyncPreview,
		At:          commit.At,
	})
}

func (h *storesqlNoteHost) CommitNoteEdit(ctx context.Context, commit note.NoteCommitInput) (bool, error) {
	var parsedPtr *[]protocol.NoteLinkRef
	if commit.HasParsedLinks {
		cp := append([]protocol.NoteLinkRef(nil), commit.ParsedLinks...)
		parsedPtr = &cp
	}
	var acceptedRef *store.AcceptedSuggestionRef
	if commit.AcceptedSuggestion != nil {
		acceptedRef = &store.AcceptedSuggestionRef{
			SuggestionID: commit.AcceptedSuggestion.SuggestionID,
			Resolver:     commit.AcceptedSuggestion.ResolvedBy,
		}
	}
	return h.sql.CommitNoteEdit(ctx, store.NoteCommitInput{
		NoteID:             commit.NoteID,
		NoteType:           commit.NoteType,
		DocSnapshot:        commit.DocSnapshot,
		NewTitle:           commit.NewTitle,
		NewSeq:             commit.NewSeq,
		Actor:              commit.Actor,
		Frontiers:          commit.Frontiers,
		WrittenPaths:       commit.WrittenPaths,
		DeletedPaths:       commit.DeletedPaths,
		RecordHumanTouched: commit.RecordHumanTouched,
		AcceptedSuggestion: acceptedRef,
		ParsedLinks:        parsedPtr,
		Preview:            commit.Preview,
		Acceptance:         commit.Acceptance,
		At:                 commit.At,
	})
}

func (h *storesqlNoteHost) AddNoteVersion(ctx context.Context, ver note.NewVersion) error {
	verNote := ""
	if ver.Note != nil {
		verNote = *ver.Note
	}
	return h.sql.AddNoteVersion(ctx, store.NewVersion{
		NoteID:    ver.NoteID,
		Version:   ver.Version,
		StorageID: ver.StorageID,
		Size:      ver.Size,
		Note:      verNote,
		ByID:      ver.ByID,
		ByName:    ver.ByName,
		CreatedAt: ver.CreatedAt,
	})
}

func (h *storesqlNoteHost) UpdateNoteMeta(ctx context.Context, update note.NoteMetaUpdate) error {
	upd := store.NoteMetaUpdate{
		NoteID:   update.NoteID,
		NewTitle: update.NewTitle,
		InTree:   update.InTree,
		At:       update.At,
	}
	if update.HasTreeOrder {
		upd.TreeOrder = &store.NoteTreeOrderUpdate{
			ParentID:  update.ParentID,
			SortOrder: update.SortOrder,
		}
	}
	if update.HasExplicitIssue {
		explicit := update.ExplicitIssueID
		upd.ExplicitIssue = &explicit
	}
	return h.sql.UpdateNoteMeta(ctx, upd)
}

func (h *storesqlNoteHost) ResolveIssueRef(ctx context.Context, issueRef string) (string, bool, error) {
	found, err := h.sql.Issue.ResolveIDOrNumber(ctx, issueRef)
	if err != nil {
		return "", false, err
	}
	if found == nil {
		return "", false, nil
	}
	return *found, true, nil
}

func (h *storesqlNoteHost) IssueAcceptanceNote(ctx context.Context, issueRef string) (*note.IssueAcceptanceNote, error) {
	iss, err := h.sql.Issue.GetByRef(ctx, issueRef)
	if err != nil || iss == nil {
		return nil, err
	}
	return &note.IssueAcceptanceNote{
		IssueNumber: iss.Number,
		NoteID:      iss.AcceptanceNoteId,
	}, nil
}

func (h *storesqlNoteHost) IsAcceptanceNoteDispatched(ctx context.Context, noteID protocol.NoteId) (bool, error) {
	iss, err := h.sql.Issue.FindByAcceptanceNoteID(ctx, noteID)
	if err != nil || iss == nil {
		return false, err
	}
	return iss.Status == protocol.IssueStatusInProgress || iss.Status == protocol.IssueStatusInReview || iss.Status == protocol.IssueStatusDone, nil
}

func (h *storesqlNoteHost) IssueRepo(ctx context.Context, issueID string) (*string, bool, error) {
	iss, err := h.sql.Issue.Get(ctx, issueID)
	if err != nil {
		return nil, false, err
	}
	if iss == nil {
		return nil, false, nil
	}
	return iss.Repo, true, nil
}

func (h *storesqlNoteHost) ReadAttachmentForImport(ctx context.Context, attachmentID string) (*note.ImportedAttachment, error) {
	att, err := h.sql.Storage.FindAttachment(ctx, attachmentID)
	if err != nil || att == nil {
		return nil, err
	}
	data, _, ok, err := h.storage.Get(ctx, storage.AttachmentKey(attachmentID))
	if err != nil || !ok {
		return nil, err
	}
	return &note.ImportedAttachment{Filename: att.Name, Bytes: data}, nil
}

func (h *storesqlNoteHost) MediaJob(ctx context.Context, jobID string) (*protocol.MediaJob, error) {
	row, err := h.sql.Media.FindJob(ctx, jobID)
	if err != nil || row == nil {
		return nil, err
	}
	var job protocol.MediaJob
	if err := json.Unmarshal([]byte(row.Data), &job); err != nil {
		return nil, err
	}
	return &job, nil
}

func encodeBase64(b []byte) string {
	const table = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var out bytes.Buffer
	out.Grow(((len(b) + 2) / 3) * 4)
	for i := 0; i < len(b); i += 3 {
		var n uint32
		rem := len(b) - i
		n = uint32(b[i]) << 16
		if rem > 1 {
			n |= uint32(b[i+1]) << 8
		}
		if rem > 2 {
			n |= uint32(b[i+2])
		}
		out.WriteByte(table[(n>>18)&63])
		out.WriteByte(table[(n>>12)&63])
		if rem > 1 {
			out.WriteByte(table[(n>>6)&63])
		} else {
			out.WriteByte('=')
		}
		if rem > 2 {
			out.WriteByte(table[n&63])
		} else {
			out.WriteByte('=')
		}
	}
	return out.String()
}

var _ = crdt.CommitMeta{}

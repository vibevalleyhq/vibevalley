package note

import (
	"context"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/crdt"
)

// Create initializes a new managed note directory, immutable v1 snapshot, CRDT snapshot, and host record.
func (m *NoteManager) Create(ctx context.Context, maker Maker, req protocol.NoteRequest) (protocol.Note, error) {
	title, err := m.checkTitle(req.Title)
	if err != nil {
		return protocol.Note{}, err
	}
	ty := req.NoteType

	var parentID *protocol.NoteId
	if req.ParentId != nil && strings.TrimSpace(string(*req.ParentId)) != "" {
		pid := protocol.NoteId(strings.TrimSpace(string(*req.ParentId)))
		if _, err := m.row(ctx, pid); err != nil {
			return protocol.Note{}, err
		}
		parentID = &pid
	}
	var sortOrder int64
	if req.SortOrder != nil {
		sortOrder = *req.SortOrder
	}

	var initialFiles []protocol.NoteFileWriteItem
	if req.Files != nil {
		initialFiles = append(initialFiles, (*req.Files)...)
	}
	var entryContent *string
	if req.Content != nil {
		entryContent = req.Content
	} else if req.Markdown != nil {
		seeded := MarkdownEntryContent(ty, title, *req.Markdown)
		entryContent = &seeded
	}
	if entryContent != nil {
		entryPath := protocol.TypeSpec(ty).EntryPath
		hasEntry := false
		for _, f := range initialFiles {
			if f.Path == entryPath {
				hasEntry = true
				break
			}
		}
		if !hasEntry {
			enc := protocol.NoteFileEncodingUtf8
			mime := guessMIME(entryPath, []byte(*entryContent))
			initialFiles = append(initialFiles, protocol.NoteFileWriteItem{
				Path:     entryPath,
				Content:  *entryContent,
				Encoding: &enc,
				Mime:     &mime,
			})
		}
	}

	channelID := cleanOptStr(req.Channel)
	var issueID *string
	if req.Issue != nil && strings.TrimSpace(*req.Issue) != "" {
		resolved, err := m.issueIDForRef(ctx, *req.Issue)
		if err != nil {
			return protocol.Note{}, err
		}
		issueID = &resolved
	}
	inTree := true
	if req.InTree != nil {
		inTree = *req.InTree
	}

	id := protocol.NoteId(newPrefixedID("note"))
	initRes, err := m.Storage.InitDirectory(string(id), ty, title, nil, initialFiles)
	if err != nil {
		return protocol.Note{}, err
	}
	if !inTree {
		if err := m.Storage.SetManifestInTree(string(id), ty, title, boolPtr(false)); err != nil {
			_ = m.Storage.DeleteDirectory(string(id))
			return protocol.Note{}, err
		}
	}
	storageID, size, err := m.Storage.SnapshotVersion(string(id))
	if err != nil {
		_ = m.Storage.DeleteDirectory(string(id))
		return protocol.Note{}, err
	}

	at := m.host.Now()
	summary := req.Note
	if summary == nil {
		s := "Create " + title
		summary = &s
	}
	meta := CommitMetaForMaker(maker, summary, at)
	doc := NewCollabDoc()
	if err := ingestFilesIntoDoc(doc, initRes.Raw, nil); err != nil {
		_ = m.Storage.DeleteDirectory(string(id))
		return protocol.Note{}, err
	}
	if err := doc.Commit(meta); err != nil {
		_ = m.Storage.DeleteDirectory(string(id))
		return protocol.Note{}, internalErr("collab commit on create", err)
	}
	frontiersB64 := crdt.EncodeFrontiers(doc.Frontiers())
	docBytes, err := doc.ExportSnapshot()
	if err != nil {
		_ = m.Storage.DeleteDirectory(string(id))
		return protocol.Note{}, internalErr("export snapshot on create", err)
	}

	preview := ExtractNotePreview(ty, initRes.Raw)
	byName := m.actorName(maker.By)
	noteMsg := cleanOptStr(req.Note)
	paths := make([]string, len(initRes.Metas))
	for i, fm := range initRes.Metas {
		paths[i] = fm.Path
	}
	parsedLinks := ExtractNoteParsedLinks(id, title, ty, initRes.Raw)
	if err := m.host.CreateNote(ctx, NoteCreateCommit{
		Note: NewNote{
			ID:        id,
			Title:     title,
			NoteType:  ty,
			ParentID:  parentID,
			SortOrder: sortOrder,
			InTree:    inTree,
			Preview:   &preview,
			ByID:      maker.By,
			ByName:    byName,
			Version:   1,
			CreatedAt: at,
		},
		Version: NewVersion{
			NoteID:    id,
			Version:   1,
			StorageID: storageID,
			Size:      size,
			Note:      noteMsg,
			ByID:      maker.By,
			ByName:    byName,
			CreatedAt: at,
		},
		DocSnapshot: docBytes,
		IssueID:     issueID,
		ChannelID:   channelID,
		Actor:       meta.Author,
		Frontiers:   &frontiersB64,
		Paths:       paths,
		ParsedLinks: parsedLinks,
		At:          at,
	}); err != nil {
		_ = m.Storage.DeleteDirectory(string(id))
		return protocol.Note{}, err
	}
	m.cacheCreatedDoc(id, doc, at)
	m.host.MarkDirty(protocol.SliceMaskCollab)
	return m.Get(ctx, id)
}

// Version creates a new immutable version snapshot (optionally writing entry content first).
func (m *NoteManager) Version(ctx context.Context, maker Maker, req protocol.NoteVersionRequest) (protocol.Note, error) {
	meta := CommitMetaForMaker(maker, req.Note, m.host.Now())
	return m.VersionWithMeta(ctx, maker, req, meta)
}

// VersionWithMeta creates an immutable version snapshot using explicit CommitMeta.
func (m *NoteManager) VersionWithMeta(ctx context.Context, maker Maker, req protocol.NoteVersionRequest, meta crdt.CommitMeta) (protocol.Note, error) {
	m.FlushPendingWrites(ctx, req.ID)
	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	if req.Content != nil {
		entryPath := protocol.TypeSpec(row.NoteType).EntryPath
		enc := protocol.NoteFileEncodingUtf8
		mime := guessMIME(entryPath, []byte(*req.Content))
		origin := meta.Origin
		if _, err := m.WriteFilesWithMeta(ctx, maker, protocol.NoteFileWriteRequest{
			ID: row.ID,
			Files: []protocol.NoteFileWriteItem{{
				Path:     entryPath,
				Content:  *req.Content,
				Encoding: &enc,
				Mime:     &mime,
			}},
			Origin:   &origin,
			Summary:  req.Note,
			Announce: boolPtr(false),
		}, meta); err != nil {
			return protocol.Note{}, err
		}
	}

	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	defer unlock()

	fresh, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	nextVer := fresh.Version + 1
	storageID, size, err := m.Storage.SnapshotVersion(string(fresh.ID))
	if err != nil {
		return protocol.Note{}, err
	}
	at := m.host.Now()
	if err := m.host.AddNoteVersion(ctx, NewVersion{
		NoteID:    fresh.ID,
		Version:   nextVer,
		StorageID: storageID,
		Size:      size,
		Note:      cleanOptStr(req.Note),
		ByID:      maker.By,
		ByName:    m.actorName(maker.By),
		CreatedAt: at,
	}); err != nil {
		return protocol.Note{}, err
	}
	m.host.MarkDirty(protocol.SliceMaskCollab)
	return m.Get(ctx, fresh.ID)
}

// Update mutates note metadata (title, parentId, sortOrder, inTree, issue) with cycle-free PageTree checks.
func (m *NoteManager) Update(ctx context.Context, req protocol.NoteUpdateRequest) (protocol.Note, error) {
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	at := m.host.Now()

	var newTitle *string
	if req.Title != nil {
		checked, err := m.checkTitle(*req.Title)
		if err != nil {
			return protocol.Note{}, err
		}
		newTitle = &checked
	}

	hasExplicitIssue := false
	var explicitIssueID *string
	if req.Issue != nil {
		hasExplicitIssue = true
		if trimmed := strings.TrimSpace(*req.Issue); trimmed != "" {
			resolved, err := m.issueIDForRef(ctx, trimmed)
			if err != nil {
				return protocol.Note{}, err
			}
			explicitIssueID = &resolved
		}
	}

	touchTree := req.ParentId != nil || req.SortOrder != nil
	nextParent := row.ParentID
	if req.ParentId != nil {
		if trimmed := strings.TrimSpace(*req.ParentId); trimmed == "" {
			nextParent = nil
		} else {
			pid := protocol.NoteId(trimmed)
			nextParent = &pid
		}
	}
	nextSort := row.SortOrder
	if req.SortOrder != nil {
		nextSort = *req.SortOrder
	}

	if touchTree {
		allNotes, err := m.host.ListNotes(ctx, NoteListFilter{Kind: NoteListFilterAll, Limit: 100_000})
		if err != nil {
			return protocol.Note{}, err
		}
		treeMap := make(map[protocol.NoteId]PageTreeNode, len(allNotes))
		for _, n := range allNotes {
			inTree := n.InTree
			treeMap[n.ID] = PageTreeNode{ID: n.ID, ParentID: n.ParentID, SortOrder: n.SortOrder, InTree: &inTree}
		}
		if err := ValidatePageTreeMove(treeMap, row.ID, nextParent); err != nil {
			return protocol.Note{}, err
		}
	}

	targetTitle := row.Title
	if newTitle != nil {
		targetTitle = *newTitle
		if err := m.Storage.SyncManifestTitle(string(row.ID), row.NoteType, targetTitle); err != nil {
			return protocol.Note{}, err
		}
	}
	if req.InTree != nil {
		if err := m.Storage.SetManifestInTree(string(row.ID), row.NoteType, targetTitle, req.InTree); err != nil {
			return protocol.Note{}, err
		}
	}

	if err := m.host.UpdateNoteMeta(ctx, NoteMetaUpdate{
		NoteID:           row.ID,
		NewTitle:         newTitle,
		InTree:           req.InTree,
		HasTreeOrder:     touchTree,
		ParentID:         nextParent,
		SortOrder:        nextSort,
		HasExplicitIssue: hasExplicitIssue,
		ExplicitIssueID:  explicitIssueID,
		At:               at,
	}); err != nil {
		return protocol.Note{}, err
	}
	m.host.MarkDirty(protocol.SliceMaskCollab)
	return m.Get(ctx, row.ID)
}

// MoveInTree moves a note in the PageTree with cycle-free validation.
func (m *NoteManager) MoveInTree(ctx context.Context, req protocol.NoteTreeMoveRequest) (protocol.Note, error) {
	parentStr := ""
	if req.ParentId != nil {
		parentStr = string(*req.ParentId)
	}
	sortOrder := req.SortOrder
	return m.Update(ctx, protocol.NoteUpdateRequest{
		ID:        req.ID,
		ParentId:  &parentStr,
		SortOrder: &sortOrder,
	})
}

// Delete promotes any direct children to the deleted note's parent (preventing orphans),
// removes live & snapshot directories, evicts caches, and deletes the host record.
func (m *NoteManager) Delete(ctx context.Context, id protocol.NoteId) error {
	m.FlushPendingWrites(ctx, id)
	unlock, err := m.docLocks.Lock(ctx, id)
	if err != nil {
		return err
	}
	defer unlock()

	row, err := m.row(ctx, id)
	if err != nil {
		return err
	}

	// Promote direct children before deleting parent.
	allNotes, err := m.host.ListNotes(ctx, NoteListFilter{Kind: NoteListFilterAll, Limit: 100_000})
	if err != nil {
		return err
	}
	treeMap := make(map[protocol.NoteId]PageTreeNode, len(allNotes))
	for _, n := range allNotes {
		inTree := n.InTree
		treeMap[n.ID] = PageTreeNode{ID: n.ID, ParentID: n.ParentID, SortOrder: n.SortOrder, InTree: &inTree}
	}
	if plan, pErr := PlanPageTreeDelete(treeMap, row.ID); pErr == nil {
		at := m.host.Now()
		for _, childID := range plan.PromotedChildID {
			childNode := treeMap[childID]
			if err := m.host.UpdateNoteMeta(ctx, NoteMetaUpdate{
				NoteID:       childID,
				HasTreeOrder: true,
				ParentID:     plan.NewChildParent,
				SortOrder:    childNode.SortOrder,
				At:           at,
			}); err != nil {
				return err
			}
		}
	}

	m.invalidateCollabRoom(id)
	m.presenceMu.Lock()
	delete(m.presenceRooms, id)
	m.presenceMu.Unlock()

	if err := m.host.DeleteNote(ctx, id); err != nil {
		return err
	}
	if err := m.Storage.DeleteDirectory(string(id)); err != nil {
		return err
	}
	m.emitChange(id, protocol.NoteEvent{Tag: protocol.NoteEventTagReset})
	m.host.MarkDirty(protocol.SliceMaskCollab)
	return nil
}

// SetCover sets, repositions, or clears a note cover image.
func (m *NoteManager) SetCover(ctx context.Context, req protocol.NoteCoverSetRequest) (*protocol.NoteCover, error) {
	m.FlushPendingWrites(ctx, req.ID)
	unlock, err := m.docLocks.Lock(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	defer unlock()

	row, err := m.row(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return nil, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return nil, err
	}

	mutation, err := m.Storage.MutateCover(string(row.ID), row.NoteType, row.Title, row.Seq, req)
	if err != nil {
		return nil, err
	}
	if !mutation.TouchedDirectory {
		m.host.MarkDirty(protocol.SliceMaskCollab)
		return mutation.Cover, nil
	}

	freshDisk, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return nil, err
	}
	for _, fm := range mutation.WrittenFiles {
		if raw, ok := freshDisk[fm.Path]; ok {
			if err := upsertSingleFileInDoc(doc, fm.Path, fm.Mime, raw); err != nil {
				return nil, err
			}
		} else if strings.HasPrefix(fm.Path, "asset/") {
			if err := upsertAssetRefInDoc(doc, fm.Path, fm.Mime, fm.Hash); err != nil {
				return nil, err
			}
		}
	}
	for _, del := range mutation.DeletedFiles {
		_ = doc.DeleteStoreEntry(del)
	}
	summary := "Set note cover"
	if req.Clear != nil && *req.Clear {
		summary = "Clear note cover"
	}
	at := m.host.Now()
	meta := crdt.CommitMeta{
		Author:  NoteUserOrigin,
		Origin:  NoteUserOrigin,
		Summary: &summary,
		At:      at,
	}
	if _, err := m.finalizeNoteCommit(ctx, row, noteTxCommit{
		doc:          doc,
		finalFiles:   freshDisk,
		commitMeta:   &meta,
		writtenFiles: mutation.WrittenFiles,
		deletedPaths: mutation.DeletedFiles,
		at:           at,
	}); err != nil {
		m.invalidateCollabRoom(row.ID)
		return nil, err
	}
	return mutation.Cover, nil
}

// Get returns a hydrated wire protocol.Note (including versions, preview, and cover).
func (m *NoteManager) Get(ctx context.Context, id protocol.NoteId) (protocol.Note, error) {
	row, err := m.row(ctx, id)
	if err != nil {
		return protocol.Note{}, err
	}
	vers, err := m.host.ListVersions(ctx, row.ID)
	if err != nil {
		return protocol.Note{}, err
	}
	return m.hydrateNote(row, vers), nil
}

// List lists notes filtered by channel, issue, parentId, or noteType.
func (m *NoteManager) List(ctx context.Context, req protocol.NoteListRequest) ([]protocol.Note, error) {
	var filter NoteListFilter
	switch {
	case req.Channel != nil && strings.TrimSpace(*req.Channel) != "":
		filter = NoteListFilter{Kind: NoteListFilterInChannel, Channel: strings.TrimSpace(*req.Channel), NoteType: req.NoteType}
	case req.Issue != nil && strings.TrimSpace(*req.Issue) != "":
		issueID, err := m.issueIDForRef(ctx, *req.Issue)
		if err != nil {
			return nil, err
		}
		filter = NoteListFilter{Kind: NoteListFilterForIssue, IssueID: issueID, NoteType: req.NoteType}
	case req.ParentId != nil:
		filter = NoteListFilter{Kind: NoteListFilterChildren, ParentID: req.ParentId, NoteType: req.NoteType}
	default:
		filter = NoteListFilter{Kind: NoteListFilterAll, NoteType: req.NoteType, Limit: 1000}
	}
	rows, err := m.host.ListNotes(ctx, filter)
	if err != nil {
		return nil, err
	}
	ids := make([]protocol.NoteId, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	verMap, err := m.host.VersionsByNoteIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.Note, len(rows))
	for i := range rows {
		out[i] = m.hydrateNote(&rows[i], verMap[rows[i].ID])
	}
	return out, nil
}

// Read reads the primary entry file (or directory summary) of a note at live head or a version.
func (m *NoteManager) Read(ctx context.Context, req protocol.NoteReadRequest) (protocol.NoteContent, error) {
	if req.Version == nil {
		m.FlushPendingWrites(ctx, req.ID)
	}
	row, err := m.row(ctx, req.ID)
	if err != nil {
		return protocol.NoteContent{}, err
	}
	verNum := row.Version
	var storageID *string
	if req.Version != nil {
		ver, err := m.host.GetVersion(ctx, row.ID, *req.Version)
		if err != nil {
			return protocol.NoteContent{}, err
		}
		if ver == nil {
			return protocol.NoteContent{}, noteNotFoundErr(
				fmt.Sprintf("version %d of note %q not found", *req.Version, row.Title),
			)
		}
		verNum = ver.Version
		storageID = &ver.StorageID
	}
	entryPath := protocol.TypeSpec(row.NoteType).EntryPath
	fc, err := m.Storage.ReadFile(string(row.ID), row.Title, entryPath, storageID)
	if err != nil {
		return protocol.NoteContent{}, err
	}
	return protocol.NoteContent{
		Version: verNum,
		Content: fc.Content,
	}, nil
}

func (m *NoteManager) hydrateNote(row *NoteRow, vers []VersionRow) protocol.Note {
	wireVers := make([]protocol.NoteVersion, len(vers))
	for i, v := range vers {
		noteStr := ""
		if v.Note != nil {
			noteStr = *v.Note
		}
		wireVers[i] = protocol.NoteVersion{
			Version: v.Version,
			Size:    v.Size,
			Note:    noteStr,
			By:      v.ByID,
			ByName:  v.ByName,
			At:      v.CreatedAt,
		}
	}
	var preview *protocol.NotePreview
	if row.Preview != nil {
		p := *row.Preview
		m.Storage.HydratePreview(string(row.ID), &p)
		preview = &p
	} else {
		p := m.Storage.Preview(string(row.ID), row.NoteType, row.Seq)
		preview = &p
	}
	inTree := row.InTree
	return protocol.Note{
		ID:        row.ID,
		Title:     row.Title,
		NoteType:  row.NoteType,
		ParentId:  row.ParentID,
		SortOrder: row.SortOrder,
		InTree:    &inTree,
		By:        row.ByID,
		ByName:    row.ByName,
		Version:   row.Version,
		Seq:       row.Seq,
		Versions:  wireVers,
		At:        row.CreatedAt,
		Updated:   row.UpdatedAt,
		Preview:   preview,
		Cover:     m.Storage.Cover(string(row.ID)),
	}
}

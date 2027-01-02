// Package engine implements the server-side directory-backed collaborative note engine.
// It explicitly depends on store.Store (for cross-table note commits), storage.Backend,
// internal/note.Service, and optional issue-link callbacks — zero sibling domain or server imports.
package engine

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/media/storage"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/pkg/canvas"
	"vibevalley.dev/vibevalley/pkg/core"
	xid "vibevalley.dev/vibevalley/pkg/x/id"
)

// Actor identifies the caller for inline comments and live presence attribution.
type Actor struct {
	UserID      string
	Handle      string
	DisplayName string
	Kind        protocol.ActorKind
	BotID       string
	SessionID   string
}

// Deps declares the explicit, immutable dependencies of the Note engine.
type Deps struct {
	SQL               *store.Store
	Storage           storage.Backend
	Clock             core.Clock
	Home              string
	Tasks             *core.TaskGroup
	ActorOf           func(context.Context) Actor
	IssueBodyNoteID   func(ctx context.Context, issueRef string) (canonicalIssueID string, bodyNoteID string, ok bool)
	CreateWrapUpIssue func(ctx context.Context, title string, repo *string) (id string, number int64, ok bool)
	SetIssueBodyNote  func(ctx context.Context, issueID, noteID string) error
}

// Service owns directory-backed collaborative notes, CRDT history, Doc/Base/Canvas ops, links, and exports.
type Service struct {
	mu                sync.Mutex
	sql               *store.Store
	storage           storage.Backend
	clock             core.Clock
	mgr               *note.Service
	actorOf           func(context.Context) Actor
	issueBodyNoteID   func(ctx context.Context, issueRef string) (string, string, bool)
	createWrapUpIssue func(ctx context.Context, title string, repo *string) (string, int64, bool)
	setIssueBodyNote  func(ctx context.Context, issueID, noteID string) error
	subs              map[chan string]struct{}
}

// Open initializes Note Service backed by internal/note.Service and store.Store.
func Open(_ context.Context, deps Deps) *Service {
	clk := deps.Clock
	if clk == nil {
		clk = core.SystemClock{}
	}
	host := &storesqlNoteHost{
		sql:   deps.SQL,
		clock: clk,
		tasks: deps.Tasks,
	}
	ns := note.OpenNoteStorage(deps.Home, clk)
	mgr := note.OpenNoteManager(host, ns)
	return &Service{
		sql:               deps.SQL,
		storage:           deps.Storage,
		clock:             clk,
		mgr:               mgr,
		actorOf:           deps.ActorOf,
		issueBodyNoteID:   deps.IssueBodyNoteID,
		createWrapUpIssue: deps.CreateWrapUpIssue,
		setIssueBodyNote:  deps.SetIssueBodyNote,
		subs:              make(map[chan string]struct{}),
	}
}

func (n *Service) actorFrom(ctx context.Context) Actor {
	if n.actorOf != nil {
		if a := n.actorOf(ctx); a.UserID != "" || a.DisplayName != "" || a.Handle != "" {
			if a.UserID == "" {
				a.UserID = "self"
			}
			if a.Handle == "" {
				a.Handle = a.UserID
			}
			if a.DisplayName == "" {
				a.DisplayName = a.Handle
			}
			return a
		}
	}
	return Actor{UserID: "self", Handle: "self", DisplayName: "You"}
}

func (n *Service) nowMS() int64 {
	return n.clock.Now().UnixMilli()
}

// Manager exposes the underlying collaborative NoteManager for live change/suggestion/presence subscriptions.
func (n *Service) Manager() *note.Service {
	return n.mgr
}

func defaultNoteMaker() note.Maker {
	return note.Maker{From: note.NoteUserOrigin, By: note.NoteUserOrigin}
}

func noteMakerFromOrigin(origin *string) note.Maker {
	if origin != nil && strings.TrimSpace(*origin) != "" {
		o := strings.TrimSpace(*origin)
		return note.Maker{From: o, By: o}
	}
	return defaultNoteMaker()
}

// --- Core CRUD & Tree ---

// List returns notes filtered by channel, issue, noteType, or parentId.
func (n *Service) List(ctx context.Context, req protocol.NoteListRequest) ([]protocol.Note, *protocol.ApiError) {
	items, err := n.mgr.List(ctx, req)
	if err != nil {
		return nil, note.AsAPIError(err)
	}
	return protocol.NonNilSlice(items), nil
}

// Get loads a single note by id.
func (n *Service) Get(ctx context.Context, id protocol.NoteId) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.Get(ctx, id)
	if err != nil {
		return protocol.Note{}, note.AsAPIError(err)
	}
	return res, nil
}

// ContentGet reads a note's primary entry file content (optionally at an immutable snapshot version).
func (n *Service) ContentGet(ctx context.Context, req protocol.NoteReadRequest) (protocol.NoteContent, *protocol.ApiError) {
	res, err := n.mgr.Read(ctx, req)
	if err != nil {
		return protocol.NoteContent{}, note.AsAPIError(err)
	}
	return res, nil
}

// Create creates a new directory-backed note seeded with starter files for its NoteType.
func (n *Service) Create(ctx context.Context, req protocol.NoteRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.Create(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Note{}, note.AsAPIError(err)
	}
	if req.Issue != nil && strings.TrimSpace(*req.Issue) != "" && res.NoteType == protocol.NoteTypeDoc && n.issueBodyNoteID != nil && n.setIssueBodyNote != nil {
		issueRef := strings.TrimSpace(*req.Issue)
		if canonicalID, bodyNoteID, ok := n.issueBodyNoteID(ctx, issueRef); ok {
			replace := bodyNoteID == ""
			if !replace && (req.InTree == nil || *req.InTree) {
				if existing, gErr := n.mgr.Get(ctx, protocol.NoteId(bodyNoteID)); gErr == nil {
					if existing.InTree != nil && !*existing.InTree && existing.Seq <= 1 && isEmptyNotePreview(existing.Preview) {
						replace = true
					}
				}
			}
			if replace {
				if err := n.setIssueBodyNote(ctx, canonicalID, string(res.ID)); err != nil {
					return protocol.Note{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
				}
				if bodyNoteID != "" && bodyNoteID != string(res.ID) {
					if delErr := n.mgr.Delete(ctx, protocol.NoteId(bodyNoteID)); delErr != nil {
						slog.Warn("failed to delete replaced empty issue body note", "noteId", bodyNoteID, "issueId", canonicalID, "err", delErr)
					}
				}
			}
		}
	}
	return res, nil
}

func isEmptyNotePreview(p *protocol.NotePreview) bool {
	if p == nil || p.Doc == nil {
		return true
	}
	return strings.TrimSpace(p.Doc.Excerpt) == "" && (p.Doc.Heading == nil || strings.TrimSpace(*p.Doc.Heading) == "")
}

// CreateIssueBodyNote creates a real directory-backed hidden Doc note to serve as an issue's body
// before the issue row is inserted (so Issue is nil and no circular lookup occurs).
func (n *Service) CreateIssueBodyNote(ctx context.Context, title, markdown string) (string, error) {
	inTree := false
	created, apiErr := n.Create(ctx, protocol.NoteRequest{
		Title:    title,
		NoteType: protocol.NoteTypeDoc,
		Markdown: &markdown,
		InTree:   &inTree,
	})
	if apiErr != nil {
		return "", errors.New(apiErr.Message)
	}
	return string(created.ID), nil
}

// AttachNoteToIssue persists the explicit issue -> note link once the issue row exists.
func (n *Service) AttachNoteToIssue(ctx context.Context, noteID, issueID string) error {
	if _, apiErr := n.Update(ctx, protocol.NoteUpdateRequest{
		ID:    protocol.NoteId(noteID),
		Issue: &issueID,
	}); apiErr != nil {
		return errors.New(apiErr.Message)
	}
	return nil
}

// SyncIssueBodyNote updates the real Doc note backing an issue's body
// so issue markdown is never truncated to a 140-char preview stub.
func (n *Service) SyncIssueBodyNote(ctx context.Context, _, title, existingBodyNoteID, markdown string) (string, error) {
	targetID := strings.TrimSpace(existingBodyNoteID)
	if targetID == "" {
		return "", errors.New("issue has no backing body note")
	}
	content := note.MarkdownEntryContent(protocol.NoteTypeDoc, title, markdown)
	enc := protocol.NoteFileEncodingUtf8
	summary := "Sync issue body"
	if _, apiErr := n.FileWrite(ctx, protocol.NoteFileWriteRequest{
		ID:      protocol.NoteId(targetID),
		Summary: &summary,
		Files: []protocol.NoteFileWriteItem{{
			Path:     note.DocFilePath,
			Content:  content,
			Encoding: &enc,
		}},
	}); apiErr != nil {
		return targetID, errors.New(apiErr.Message)
	}
	return targetID, nil
}

// VersionCreate cuts a new immutable directory snapshot version.
func (n *Service) VersionCreate(ctx context.Context, req protocol.NoteVersionRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.Version(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Note{}, note.AsAPIError(err)
	}
	return res, nil
}

// Update modifies note metadata (title, parent, sortOrder, inTree, linked issue).
func (n *Service) Update(ctx context.Context, req protocol.NoteUpdateRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.Update(ctx, req)
	if err != nil {
		return protocol.Note{}, note.AsAPIError(err)
	}
	return res, nil
}

// Delete removes a note from SQL and disk.
func (n *Service) Delete(ctx context.Context, id protocol.NoteId) *protocol.ApiError {
	if err := n.mgr.Delete(ctx, id); err != nil {
		return note.AsAPIError(err)
	}
	return nil
}

// TreeMove moves a note in the page tree hierarchy with cycle protection.
func (n *Service) TreeMove(ctx context.Context, req protocol.NoteTreeMoveRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.MoveInTree(ctx, req)
	if err != nil {
		return protocol.Note{}, note.AsAPIError(err)
	}
	return res, nil
}

// --- Entity Links (SQL-backed via store.SQL.Link) ---

// EntityLinkList lists outgoing and incoming canonical entity_link edges.
func (n *Service) EntityLinkList(ctx context.Context, req protocol.EntityLinkListRequest) (protocol.EntityLinkListResult, *protocol.ApiError) {
	res, err := n.sql.Link.ListForEntity(ctx, req)
	if err != nil {
		return protocol.EntityLinkListResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return res, nil
}

// --- Doc Operations ---

// DocView projects a doc note's blocks, slide count, word count, and extracted links.
func (n *Service) DocView(ctx context.Context, req protocol.NoteDocViewRequest) (protocol.DocView, *protocol.ApiError) {
	res, err := n.mgr.DocView(ctx, req.ID)
	if err != nil {
		return protocol.DocView{}, note.AsAPIError(err)
	}
	return res, nil
}

// DocAppendBlock appends a DocBlock to a doc note via CRDT.
func (n *Service) DocAppendBlock(ctx context.Context, req protocol.NoteDocAppendBlockRequest) (protocol.DocView, *protocol.ApiError) {
	res, err := n.mgr.DocAppendBlock(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.DocView{}, note.AsAPIError(err)
	}
	return res, nil
}

// DocApplyOps applies incremental DocMutationOps to a doc note via CRDT.
func (n *Service) DocApplyOps(ctx context.Context, req protocol.NoteDocApplyOpsRequest) (protocol.DocView, *protocol.ApiError) {
	res, err := n.mgr.DocApplyOps(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.DocView{}, note.AsAPIError(err)
	}
	return res, nil
}

// --- Canvas Operations ---

func (n *Service) loadCanvasBoard(ctx context.Context, id protocol.NoteId) (canvas.BoardDoc, *protocol.ApiError) {
	item, err := n.mgr.Get(ctx, id)
	if err != nil {
		return canvas.BoardDoc{}, note.AsAPIError(err)
	}
	if item.NoteType != protocol.NoteTypeCanvas {
		return canvas.BoardDoc{}, protocol.NewApiError(protocol.BizCodeNoteRefused, "note is not a canvas note")
	}
	entryPath := protocol.TypeSpec(protocol.NoteTypeCanvas).EntryPath
	fc, err := n.mgr.GetFile(ctx, protocol.NoteFileGetRequest{ID: id, Path: entryPath})
	if err != nil {
		return canvas.DefaultBoardDoc(), nil
	}
	board, parseErr := canvas.ParseBoardJSON(fc.Content)
	if parseErr != nil {
		return canvas.DefaultBoardDoc(), nil
	}
	return board, nil
}

func (n *Service) saveCanvasBoard(ctx context.Context, id protocol.NoteId, board *canvas.BoardDoc, origin, summary *string) (int64, *protocol.ApiError) {
	encoded, err := canvas.EncodeBoardJSON(board)
	if err != nil {
		return 0, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	entryPath := protocol.TypeSpec(protocol.NoteTypeCanvas).EntryPath
	maker := noteMakerFromOrigin(origin)
	meta := note.CommitMetaForMaker(maker, summary, n.nowMS())
	res, err := n.mgr.WriteFilesWithMeta(ctx, maker, protocol.NoteFileWriteRequest{
		ID: id,
		Files: []protocol.NoteFileWriteItem{{
			Path:    entryPath,
			Content: encoded,
		}},
		Origin:  origin,
		Summary: summary,
	}, meta)
	if err != nil {
		return 0, note.AsAPIError(err)
	}
	return res.Seq, nil
}

// CanvasApplyTemplate applies a meeting zone template onto a canvas whiteboard.
func (n *Service) CanvasApplyTemplate(ctx context.Context, req protocol.NoteCanvasApplyTemplateRequest) (protocol.NoteCanvasApplyTemplateResult, *protocol.ApiError) {
	board, apiErr := n.loadCanvasBoard(ctx, req.ID)
	if apiErr != nil {
		return protocol.NoteCanvasApplyTemplateResult{}, apiErr
	}
	mode := protocol.WhiteboardTemplateModeApply
	if req.Mode != nil && *req.Mode != "" {
		mode = *req.Mode
	}
	zones := []string{"Topics", "Decisions", "Risks", "Action Items"}
	frameIDs := make([]string, 0, len(zones))
	createdIDs := make([]string, 0, len(zones))
	var union canvas.Rect2
	for i, z := range zones {
		w := protocol.JsNumber(480)
		h := protocol.JsNumber(340)
		alloc, err := note.AllocateFrame(&board, protocol.NoteCanvasAllocateFrameRequest{
			ID:     req.ID,
			Title:  z,
			Width:  &w,
			Height: &h,
		}, xid.Prefixed("frame"))
		if err != nil {
			return protocol.NoteCanvasApplyTemplateResult{}, note.AsAPIError(err)
		}
		frameIDs = append(frameIDs, alloc.FrameID)
		createdIDs = append(createdIDs, alloc.FrameID)
		if i == 0 {
			union = alloc.Bounds
		} else {
			union = union.Union(alloc.Bounds)
		}
	}
	seq, apiErr := n.saveCanvasBoard(ctx, req.ID, &board, req.Origin, req.Summary)
	if apiErr != nil {
		return protocol.NoteCanvasApplyTemplateResult{}, apiErr
	}
	return protocol.NoteCanvasApplyTemplateResult{
		NoteId:     req.ID,
		Seq:        seq,
		Template:   req.Template,
		Mode:       mode,
		FrameIds:   frameIDs,
		CreatedIds: createdIDs,
		MovedIds:   []string{},
		Bounds:     note.CanvasRectToWire(union),
	}, nil
}

// --- Base Operations ---

// BaseView projects a filtered, sorted, grouped, and summarized Base sheet.

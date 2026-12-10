// Package note implements the isolated directory-backed collaborative note service.
// It explicitly depends on store.Service (for cross-table note commits), storage.Backend,
// internal/note.NoteManager, and optional issue-link callbacks — zero sibling svc imports.
package note

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/store"
	"vibevalley.dev/vibevalley/kit/core"
)

// Deps declares the explicit, immutable dependencies of the Note service.
type Deps struct {
	SQL              *store.Service
	Storage          storage.Backend
	Clock            core.Clock
	Home             string
	Tasks            *core.TaskGroup
	Feed             *feed.StateFeed
	GetIssue         func(ctx context.Context, id string) (protocol.Issue, *protocol.ApiError)
	CreateIssue      func(ctx context.Context, req protocol.IssueRequest) (protocol.AppliedIssue, *protocol.ApiError)
	SetIssueBodyNote func(ctx context.Context, id, noteID string) (protocol.Issue, *protocol.ApiError)
}

// Service owns directory-backed collaborative notes, CRDT history, Doc/Base/Canvas ops, links, and exports.
type Service struct {
	mu               sync.Mutex
	sql              *store.Service
	storage          storage.Backend
	clock            core.Clock
	mgr              *note.NoteManager
	host             *storesqlNoteHost
	getIssue         func(ctx context.Context, id string) (protocol.Issue, *protocol.ApiError)
	createIssue      func(ctx context.Context, req protocol.IssueRequest) (protocol.AppliedIssue, *protocol.ApiError)
	setIssueBodyNote func(ctx context.Context, id, noteID string) (protocol.Issue, *protocol.ApiError)
	subs             map[chan string]struct{}
}

// Open initializes Note Service backed by internal/note.NoteManager and store.Service.
func Open(_ context.Context, deps Deps) *Service {
	clk := deps.Clock
	if clk == nil {
		clk = core.SystemClock{}
	}
	host := &storesqlNoteHost{
		sql:     deps.SQL,
		storage: deps.Storage,
		clock:   clk,
		tasks:   deps.Tasks,
		feed:    deps.Feed,
	}
	ns := note.OpenNoteStorage(deps.Home, clk)
	mgr := note.OpenNoteManager(host, ns)
	svc := &Service{
		sql:              deps.SQL,
		storage:          deps.Storage,
		clock:            clk,
		mgr:              mgr,
		host:             host,
		getIssue:         deps.GetIssue,
		createIssue:      deps.CreateIssue,
		setIssueBodyNote: deps.SetIssueBodyNote,
		subs:             make(map[chan string]struct{}),
	}
	host.onNotify = svc.notifyChange
	return svc
}

func (n *Service) nowMS() int64 {
	return n.clock.Now().UnixMilli()
}

func newID(prefix string) string {
	var buf [8]byte
	_, _ = rand.Read(buf[:])
	return prefix + "_" + hex.EncodeToString(buf[:])
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func attachmentKey(id string) string { return "attachments/" + id }

// Manager exposes the underlying collaborative NoteManager for live change/suggestion/presence subscriptions.
func (n *Service) Manager() *note.NoteManager {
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
		return nil, note.AsApiError(err)
	}
	return protocol.NonNilSlice(items), nil
}

// Get loads a single note by id.
func (n *Service) Get(ctx context.Context, id protocol.NoteId) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.Get(ctx, id)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return res, nil
}

// ContentGet reads a note's primary entry file content (optionally at an immutable snapshot version).
func (n *Service) ContentGet(ctx context.Context, req protocol.NoteReadRequest) (protocol.NoteContent, *protocol.ApiError) {
	res, err := n.mgr.Read(ctx, req)
	if err != nil {
		return protocol.NoteContent{}, note.AsApiError(err)
	}
	return res, nil
}

// Create creates a new directory-backed note seeded with starter files for its NoteType.
func (n *Service) Create(ctx context.Context, req protocol.NoteRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.Create(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	if req.Issue != nil && strings.TrimSpace(*req.Issue) != "" && res.NoteType == protocol.NoteTypeDoc && n.getIssue != nil && n.setIssueBodyNote != nil {
		if iss, ierr := n.getIssue(ctx, strings.TrimSpace(*req.Issue)); ierr == nil {
			if iss.BodyNoteId == "" || iss.BodyNoteId == "issue-"+iss.Id || iss.BodyNoteId == "note_iss_"+iss.Id {
				_, _ = n.setIssueBodyNote(ctx, iss.Id, string(res.ID))
			}
		}
	}
	return res, nil
}

// VersionCreate cuts a new immutable directory snapshot version.
func (n *Service) VersionCreate(ctx context.Context, req protocol.NoteVersionRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.Version(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return res, nil
}

// Update modifies note metadata (title, parent, sortOrder, inTree, linked issue).
func (n *Service) Update(ctx context.Context, req protocol.NoteUpdateRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.Update(ctx, req)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return res, nil
}

// Delete removes a note from SQL and disk.
func (n *Service) Delete(ctx context.Context, id protocol.NoteId) *protocol.ApiError {
	if err := n.mgr.Delete(ctx, id); err != nil {
		return note.AsApiError(err)
	}
	return nil
}

// PreviewDelete describes what deleting a note will do.
func (n *Service) PreviewDelete(ctx context.Context, id protocol.NoteId) (protocol.Preview, *protocol.ApiError) {
	item, err := n.mgr.Get(ctx, id)
	if err != nil {
		return protocol.Preview{}, note.AsApiError(err)
	}
	return protocol.Preview{
		Does: []string{fmt.Sprintf("Delete note %q (%s) and its directory files", item.Title, item.ID)},
	}, nil
}

// TreeMove moves a note in the page tree hierarchy with cycle protection.
func (n *Service) TreeMove(ctx context.Context, req protocol.NoteTreeMoveRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.MoveInTree(ctx, req)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return res, nil
}

// --- Entity Links (SQL-backed via store.SQL.Link) ---

// LinkList lists outgoing links and backlinks for an entity.
func (n *Service) LinkList(ctx context.Context, req protocol.EntityLinkListRequest) (protocol.EntityLinkListResult, *protocol.ApiError) {
	return n.EntityLinkList(ctx, req)
}

// EntityLinkList lists outgoing and incoming canonical entity_link edges.
func (n *Service) EntityLinkList(ctx context.Context, req protocol.EntityLinkListRequest) (protocol.EntityLinkListResult, *protocol.ApiError) {
	res, err := n.sql.Link.ListForEntity(ctx, req)
	if err != nil {
		return protocol.EntityLinkListResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return res, nil
}

// EntityLinkUpsert explicitly creates or updates a canonical cross-system link edge.
func (n *Service) EntityLinkUpsert(ctx context.Context, req protocol.EntityLinkUpsertRequest) (protocol.EntityLink, *protocol.ApiError) {
	origin := protocol.LinkOriginExplicit
	if req.Origin != nil && *req.Origin != "" {
		origin = *req.Origin
	}
	link, err := n.sql.Link.Upsert(ctx, store.CanonicalLink{
		Source:    req.Source,
		Kind:      req.Kind,
		Target:    req.Target,
		Origin:    origin,
		Reason:    req.Reason,
		CreatedBy: actor.From(ctx).ParticipantString(),
		CreatedAt: n.nowMS(),
	})
	if err != nil {
		return protocol.EntityLink{}, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	return link, nil
}

// EntityLinkDelete deletes a canonical link edge (normalizing symmetric kinds).
func (n *Service) EntityLinkDelete(ctx context.Context, req protocol.EntityLinkDeleteRequest) *protocol.ApiError {
	if err := n.sql.Link.Delete(ctx, req.Source, req.Kind, req.Target); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// --- Doc Operations ---

// DocView projects a doc note's blocks, slide count, word count, and extracted links.
func (n *Service) DocView(ctx context.Context, req protocol.NoteDocViewRequest) (protocol.DocView, *protocol.ApiError) {
	res, err := n.mgr.DocView(ctx, req.ID)
	if err != nil {
		return protocol.DocView{}, note.AsApiError(err)
	}
	return res, nil
}

// DocAppendBlock appends a DocBlock to a doc note via CRDT.
func (n *Service) DocAppendBlock(ctx context.Context, req protocol.NoteDocAppendBlockRequest) (protocol.DocView, *protocol.ApiError) {
	res, err := n.mgr.DocAppendBlock(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.DocView{}, note.AsApiError(err)
	}
	return res, nil
}

// DocApplyOps applies incremental DocMutationOps to a doc note via CRDT.
func (n *Service) DocApplyOps(ctx context.Context, req protocol.NoteDocApplyOpsRequest) (protocol.DocView, *protocol.ApiError) {
	res, err := n.mgr.DocApplyOps(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.DocView{}, note.AsApiError(err)
	}
	return res, nil
}

// --- Canvas Operations ---

// CanvasAllocateFrame allocates a non-overlapping container frame on a canvas note.
func (n *Service) CanvasAllocateFrame(ctx context.Context, req protocol.NoteCanvasAllocateFrameRequest) (protocol.NoteCanvasFrameResult, *protocol.ApiError) {
	res, err := n.mgr.CanvasAllocateFrame(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.NoteCanvasFrameResult{}, note.AsApiError(err)
	}
	return res, nil
}

// CanvasDrawFlowchart draws an auto-laid-out flowchart inside a canvas frame.
func (n *Service) CanvasDrawFlowchart(ctx context.Context, req protocol.NoteCanvasDrawFlowchartRequest) (protocol.NoteCanvasMutationResult, *protocol.ApiError) {
	res, err := n.mgr.CanvasDrawFlowchart(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, note.AsApiError(err)
	}
	return res, nil
}

// CanvasAddSticky posts a categorized sticky note into a canvas board.
func (n *Service) CanvasAddSticky(ctx context.Context, req protocol.NoteCanvasAddStickyRequest) (protocol.NoteCanvasMutationResult, *protocol.ApiError) {
	res, err := n.mgr.CanvasAddSticky(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, note.AsApiError(err)
	}
	return res, nil
}

func (n *Service) loadCanvasBoard(ctx context.Context, id protocol.NoteId) (note.CanvasBoard, *protocol.ApiError) {
	item, err := n.mgr.Get(ctx, id)
	if err != nil {
		return note.CanvasBoard{}, note.AsApiError(err)
	}
	if item.NoteType != protocol.NoteTypeCanvas {
		return note.CanvasBoard{}, protocol.NewApiError(protocol.BizCodeNoteRefused, "note is not a canvas note")
	}
	entryPath := protocol.TypeSpec(protocol.NoteTypeCanvas).EntryPath
	fc, err := n.mgr.GetFile(ctx, protocol.NoteFileGetRequest{ID: id, Path: entryPath})
	if err != nil {
		return note.DefaultCanvasBoard(), nil
	}
	board, parseErr := note.ParseCanvasBoard(fc.Content)
	if parseErr != nil {
		return note.DefaultCanvasBoard(), nil
	}
	return board, nil
}

func (n *Service) saveCanvasBoard(ctx context.Context, id protocol.NoteId, board *note.CanvasBoard, origin, summary *string) (int64, *protocol.ApiError) {
	encoded, err := note.EncodeCanvasBoard(board)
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
		return 0, note.AsApiError(err)
	}
	return res.Seq, nil
}

// CanvasPinImage pins an image card onto a canvas whiteboard.
func (n *Service) CanvasPinImage(ctx context.Context, req protocol.NoteCanvasPinImageRequest) (protocol.NoteCanvasMutationResult, *protocol.ApiError) {
	board, apiErr := n.loadCanvasBoard(ctx, req.ID)
	if apiErr != nil {
		return protocol.NoteCanvasMutationResult{}, apiErr
	}
	resolvedURI := req.Uri
	if resolvedURI == "" && req.AttachmentId != nil && *req.AttachmentId != "" {
		resolvedURI = "/attachment/" + *req.AttachmentId
	}
	mut, err := note.PinImage(&board, req, resolvedURI, newID("img"))
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, note.AsApiError(err)
	}
	seq, apiErr := n.saveCanvasBoard(ctx, req.ID, &board, req.Origin, req.Summary)
	if apiErr != nil {
		return protocol.NoteCanvasMutationResult{}, apiErr
	}
	return protocol.NoteCanvasMutationResult{
		NoteId:     req.ID,
		Seq:        seq,
		FrameId:    mut.FrameID,
		CreatedIds: protocol.NonNilSlice(mut.CreatedIDs),
		Bounds:     note.CanvasRectToWire(mut.Bounds),
	}, nil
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
	var union note.CanvasBounds
	for i, z := range zones {
		w := protocol.JsNumber(480)
		h := protocol.JsNumber(340)
		alloc, err := note.AllocateFrame(&board, protocol.NoteCanvasAllocateFrameRequest{
			ID:     req.ID,
			Title:  z,
			Width:  &w,
			Height: &h,
		}, newID("frame"))
		if err != nil {
			return protocol.NoteCanvasApplyTemplateResult{}, note.AsApiError(err)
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

// CanvasMeetingWrapUp archives a canvas board into a meeting minutes Doc and optionally creates issues for todos.
func (n *Service) CanvasMeetingWrapUp(ctx context.Context, req protocol.NoteCanvasMeetingWrapUpRequest) (protocol.NoteCanvasMeetingWrapUpResult, *protocol.ApiError) {
	boardNote, apiErr := n.Get(ctx, req.ID)
	if apiErr != nil {
		return protocol.NoteCanvasMeetingWrapUpResult{}, apiErr
	}
	board, apiErr := n.loadCanvasBoard(ctx, req.ID)
	if apiErr != nil {
		return protocol.NoteCanvasMeetingWrapUpResult{}, apiErr
	}
	summary := note.SummarizeCanvas(&board)
	md := note.RenderMeetingMinutesMarkdown(boardNote.Title, boardNote.ID, summary)
	docTitle := boardNote.Title + " — Minutes"
	if req.DocTitle != nil && strings.TrimSpace(*req.DocTitle) != "" {
		docTitle = strings.TrimSpace(*req.DocTitle)
	}
	docNote, apiErr := n.Create(ctx, protocol.NoteRequest{
		Title:    docTitle,
		NoteType: protocol.NoteTypeDoc,
		Markdown: &md,
		Channel:  req.Channel,
	})
	if apiErr != nil {
		return protocol.NoteCanvasMeetingWrapUpResult{}, apiErr
	}
	createdIssues := make([]protocol.NoteCanvasWrapUpIssue, 0)
	if req.CreateIssues != nil && *req.CreateIssues && n.createIssue != nil {
		for _, todo := range summary.Todos {
			title := strings.TrimSpace(todo.Title)
			if title == "" {
				continue
			}
			applied, err := n.createIssue(ctx, protocol.IssueRequest{
				Title: title,
				Repo:  req.Repo,
			})
			if err == nil {
				createdIssues = append(createdIssues, protocol.NoteCanvasWrapUpIssue{
					ID:     applied.Issue.Id,
					Number: applied.Issue.Number,
					Title:  applied.Issue.Title,
				})
			}
		}
	}
	return protocol.NoteCanvasMeetingWrapUpResult{
		DocId:         docNote.ID,
		DocTitle:      docNote.Title,
		CreatedIssues: createdIssues,
	}, nil
}

// CanvasPatch applies element-level upsert/delete/meta patches to a canvas board.
func (n *Service) CanvasPatch(ctx context.Context, req protocol.NoteCanvasPatchRequest) (protocol.NoteCanvasMutationResult, *protocol.ApiError) {
	board, apiErr := n.loadCanvasBoard(ctx, req.ID)
	if apiErr != nil {
		return protocol.NoteCanvasMutationResult{}, apiErr
	}
	createdIDs := make([]string, 0)
	var union note.CanvasBounds
	hasUnion := false
	for _, op := range req.Ops {
		switch op.Op {
		case protocol.CanvasPatchOpKindUpsertElement:
			if op.ValueJson == nil || strings.TrimSpace(*op.ValueJson) == "" {
				continue
			}
			var el note.CanvasElement
			if err := json.Unmarshal([]byte(*op.ValueJson), &el); err != nil {
				return protocol.NoteCanvasMutationResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid canvas element json: "+err.Error())
			}
			if strings.TrimSpace(el.ID) == "" && op.ElementId != nil {
				el.ID = strings.TrimSpace(*op.ElementId)
			}
			if strings.TrimSpace(el.ID) == "" {
				el.ID = newID("el")
			}
			board.UpsertElement(el)
			createdIDs = append(createdIDs, el.ID)
			if r, ok := el.Rect(); ok {
				if !hasUnion {
					union = r
					hasUnion = true
				} else {
					union = union.Union(r)
				}
			}
		case protocol.CanvasPatchOpKindDeleteElement:
			if op.ElementId == nil {
				continue
			}
			targetID := *op.ElementId
			next := make([]note.CanvasElement, 0, len(board.Elements))
			for _, el := range board.Elements {
				if el.ID != targetID {
					next = append(next, el)
				}
			}
			board.Elements = next
		case protocol.CanvasPatchOpKindSetMeta:
			if op.ValueJson == nil || strings.TrimSpace(*op.ValueJson) == "" {
				continue
			}
			var metaPatch struct {
				Background *string `json:"background,omitempty"`
				Theme      *string `json:"theme,omitempty"`
			}
			if json.Unmarshal([]byte(*op.ValueJson), &metaPatch) == nil {
				if metaPatch.Background != nil {
					bg := *metaPatch.Background
					board.Background = &bg
				}
				if metaPatch.Theme != nil {
					t := *metaPatch.Theme
					board.Theme = &t
				}
			}
		}
	}
	seq, apiErr := n.saveCanvasBoard(ctx, req.ID, &board, req.Origin, req.Summary)
	if apiErr != nil {
		return protocol.NoteCanvasMutationResult{}, apiErr
	}
	return protocol.NoteCanvasMutationResult{
		NoteId:     req.ID,
		Seq:        seq,
		CreatedIds: createdIDs,
		Bounds:     note.CanvasRectToWire(union),
	}, nil
}

// --- Base Operations ---

func (n *Service) loadBaseDoc(ctx context.Context, id protocol.NoteId) (note.BaseDocument, *protocol.ApiError) {
	item, err := n.mgr.Get(ctx, id)
	if err != nil {
		return note.BaseDocument{}, note.AsApiError(err)
	}
	if item.NoteType != protocol.NoteTypeBase {
		return note.BaseDocument{}, protocol.NewApiError(protocol.BizCodeNoteRefused, "note is not a base note")
	}
	entryPath := protocol.TypeSpec(protocol.NoteTypeBase).EntryPath
	fc, err := n.mgr.GetFile(ctx, protocol.NoteFileGetRequest{ID: id, Path: entryPath})
	if err != nil {
		return note.DefaultBaseDocument(), nil
	}
	doc, parseErr := note.ParseBaseDocument(fc.Content)
	if parseErr != nil {
		return note.BaseDocument{}, note.AsApiError(parseErr)
	}
	return doc, nil
}

func (n *Service) saveBaseDoc(ctx context.Context, id protocol.NoteId, doc *note.BaseDocument, origin *string, summary string) *protocol.ApiError {
	encoded, err := note.SerializeBaseDocument(doc)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	entryPath := protocol.TypeSpec(protocol.NoteTypeBase).EntryPath
	maker := noteMakerFromOrigin(origin)
	meta := note.CommitMetaForMaker(maker, strPtr(summary), n.nowMS())
	_, err = n.mgr.WriteFilesWithMeta(ctx, maker, protocol.NoteFileWriteRequest{
		ID: id,
		Files: []protocol.NoteFileWriteItem{{
			Path:    entryPath,
			Content: encoded,
		}},
		Origin:  origin,
		Summary: strPtr(summary),
	}, meta)
	if err != nil {
		return note.AsApiError(err)
	}
	return nil
}

// BaseView projects a filtered, sorted, grouped, and summarized Base sheet.
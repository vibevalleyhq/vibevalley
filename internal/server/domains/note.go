package domains

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/note/exporthtml"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/storesql"
	"vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/crdt"
)

// NoteService owns directory-backed collaborative notes, CRDT history, Doc/Base/Canvas operations,
// entity links, standalone HTML export, and cover streaming via internal/note.NoteManager + storesql.Service.
type NoteService struct {
	mu     sync.Mutex
	store  *Store
	mgr    *note.NoteManager
	host   *storesqlNoteHost
	issues *IssueService
	subs   map[chan string]struct{}
}

// OpenNote initializes NoteService backed by internal/note.NoteManager and store.SQL (*storesql.Service).
func OpenNote(ctx context.Context, store *Store) *NoteService {
	_ = ctx
	host := &storesqlNoteHost{store: store}
	ns := note.OpenNoteStorage(store.Home, store.Clock)
	mgr := note.OpenNoteManager(host, ns)
	svc := &NoteService{
		store: store,
		mgr:   mgr,
		host:  host,
		subs:  make(map[chan string]struct{}),
	}
	host.onNotify = svc.notifyChange
	return svc
}

// SetIssueService optionally connects IssueService for canvas meeting wrap-up issue creation.
func (n *NoteService) SetIssueService(issues *IssueService) {
	n.mu.Lock()
	n.issues = issues
	n.mu.Unlock()
}

// Manager exposes the underlying collaborative NoteManager for live change/suggestion/presence subscriptions.
func (n *NoteService) Manager() *note.NoteManager {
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
func (n *NoteService) List(ctx context.Context, req protocol.NoteListRequest) ([]protocol.Note, *protocol.ApiError) {
	items, err := n.mgr.List(ctx, req)
	if err != nil {
		return nil, note.AsApiError(err)
	}
	return protocol.NonNilSlice(items), nil
}

// Get loads a single note by id.
func (n *NoteService) Get(ctx context.Context, id protocol.NoteId) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.Get(ctx, id)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return res, nil
}

// ContentGet reads a note's primary entry file content (optionally at an immutable snapshot version).
func (n *NoteService) ContentGet(ctx context.Context, req protocol.NoteReadRequest) (protocol.NoteContent, *protocol.ApiError) {
	res, err := n.mgr.Read(ctx, req)
	if err != nil {
		return protocol.NoteContent{}, note.AsApiError(err)
	}
	return res, nil
}

// Create creates a new directory-backed note seeded with starter files for its NoteType.
func (n *NoteService) Create(ctx context.Context, req protocol.NoteRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.Create(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	if req.Issue != nil && strings.TrimSpace(*req.Issue) != "" && res.NoteType == protocol.NoteTypeDoc && n.issues != nil {
		if iss, ierr := n.issues.Get(ctx, strings.TrimSpace(*req.Issue)); ierr == nil {
			if iss.BodyNoteId == "" || iss.BodyNoteId == "issue-"+iss.Id || iss.BodyNoteId == "note_iss_"+iss.Id {
				_, _ = n.issues.SetBodyNote(ctx, iss.Id, string(res.ID))
			}
		}
	}
	return res, nil
}

// VersionCreate cuts a new immutable directory snapshot version.
func (n *NoteService) VersionCreate(ctx context.Context, req protocol.NoteVersionRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.Version(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return res, nil
}

// Update modifies note metadata (title, parent, sortOrder, inTree, linked issue).
func (n *NoteService) Update(ctx context.Context, req protocol.NoteUpdateRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.Update(ctx, req)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return res, nil
}

// Delete removes a note from SQL and disk.
func (n *NoteService) Delete(ctx context.Context, id protocol.NoteId) *protocol.ApiError {
	if err := n.mgr.Delete(ctx, id); err != nil {
		return note.AsApiError(err)
	}
	return nil
}

// PreviewDelete describes what deleting a note will do.
func (n *NoteService) PreviewDelete(ctx context.Context, id protocol.NoteId) (protocol.Preview, *protocol.ApiError) {
	item, err := n.mgr.Get(ctx, id)
	if err != nil {
		return protocol.Preview{}, note.AsApiError(err)
	}
	return protocol.Preview{
		Does: []string{fmt.Sprintf("Delete note %q (%s) and its directory files", item.Title, item.ID)},
	}, nil
}

// TreeMove moves a note in the page tree hierarchy with cycle protection.
func (n *NoteService) TreeMove(ctx context.Context, req protocol.NoteTreeMoveRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.MoveInTree(ctx, req)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return res, nil
}

// --- Entity Links (SQL-backed via store.SQL.Link) ---

// LinkList lists outgoing links and backlinks for an entity.
func (n *NoteService) LinkList(ctx context.Context, req protocol.EntityLinkListRequest) (protocol.EntityLinkListResult, *protocol.ApiError) {
	return n.EntityLinkList(ctx, req)
}

// EntityLinkList lists outgoing and incoming canonical entity_link edges.
func (n *NoteService) EntityLinkList(ctx context.Context, req protocol.EntityLinkListRequest) (protocol.EntityLinkListResult, *protocol.ApiError) {
	res, err := n.store.SQL.Link.ListForEntity(ctx, req)
	if err != nil {
		return protocol.EntityLinkListResult{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return res, nil
}

// EntityLinkUpsert explicitly creates or updates a canonical cross-system link edge.
func (n *NoteService) EntityLinkUpsert(ctx context.Context, req protocol.EntityLinkUpsertRequest) (protocol.EntityLink, *protocol.ApiError) {
	origin := protocol.LinkOriginExplicit
	if req.Origin != nil && *req.Origin != "" {
		origin = *req.Origin
	}
	link, err := n.store.SQL.Link.Upsert(ctx, storesql.CanonicalLink{
		Source:    req.Source,
		Kind:      req.Kind,
		Target:    req.Target,
		Origin:    origin,
		Reason:    req.Reason,
		CreatedBy: "user:self",
		CreatedAt: n.store.NowMS(),
	})
	if err != nil {
		return protocol.EntityLink{}, protocol.NewApiError(protocol.BizCodeInvalidInput, err.Error())
	}
	return link, nil
}

// EntityLinkDelete deletes a canonical link edge (normalizing symmetric kinds).
func (n *NoteService) EntityLinkDelete(ctx context.Context, req protocol.EntityLinkDeleteRequest) *protocol.ApiError {
	if err := n.store.SQL.Link.Delete(ctx, req.Source, req.Kind, req.Target); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// --- Doc Operations ---

// DocView projects a doc note's blocks, slide count, word count, and extracted links.
func (n *NoteService) DocView(ctx context.Context, req protocol.NoteDocViewRequest) (protocol.DocView, *protocol.ApiError) {
	res, err := n.mgr.DocView(ctx, req.ID)
	if err != nil {
		return protocol.DocView{}, note.AsApiError(err)
	}
	return res, nil
}

// DocAppendBlock appends a DocBlock to a doc note via CRDT.
func (n *NoteService) DocAppendBlock(ctx context.Context, req protocol.NoteDocAppendBlockRequest) (protocol.DocView, *protocol.ApiError) {
	res, err := n.mgr.DocAppendBlock(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.DocView{}, note.AsApiError(err)
	}
	return res, nil
}

// DocApplyOps applies incremental DocMutationOps to a doc note via CRDT.
func (n *NoteService) DocApplyOps(ctx context.Context, req protocol.NoteDocApplyOpsRequest) (protocol.DocView, *protocol.ApiError) {
	res, err := n.mgr.DocApplyOps(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.DocView{}, note.AsApiError(err)
	}
	return res, nil
}

// --- Canvas Operations ---

// CanvasAllocateFrame allocates a non-overlapping container frame on a canvas note.
func (n *NoteService) CanvasAllocateFrame(ctx context.Context, req protocol.NoteCanvasAllocateFrameRequest) (protocol.NoteCanvasFrameResult, *protocol.ApiError) {
	res, err := n.mgr.CanvasAllocateFrame(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.NoteCanvasFrameResult{}, note.AsApiError(err)
	}
	return res, nil
}

// CanvasDrawFlowchart draws an auto-laid-out flowchart inside a canvas frame.
func (n *NoteService) CanvasDrawFlowchart(ctx context.Context, req protocol.NoteCanvasDrawFlowchartRequest) (protocol.NoteCanvasMutationResult, *protocol.ApiError) {
	res, err := n.mgr.CanvasDrawFlowchart(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, note.AsApiError(err)
	}
	return res, nil
}

// CanvasAddSticky posts a categorized sticky note into a canvas board.
func (n *NoteService) CanvasAddSticky(ctx context.Context, req protocol.NoteCanvasAddStickyRequest) (protocol.NoteCanvasMutationResult, *protocol.ApiError) {
	res, err := n.mgr.CanvasAddSticky(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.NoteCanvasMutationResult{}, note.AsApiError(err)
	}
	return res, nil
}

func (n *NoteService) loadCanvasBoard(ctx context.Context, id protocol.NoteId) (note.CanvasBoard, *protocol.ApiError) {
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

func (n *NoteService) saveCanvasBoard(ctx context.Context, id protocol.NoteId, board *note.CanvasBoard, origin, summary *string) (int64, *protocol.ApiError) {
	encoded, err := note.EncodeCanvasBoard(board)
	if err != nil {
		return 0, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	entryPath := protocol.TypeSpec(protocol.NoteTypeCanvas).EntryPath
	maker := noteMakerFromOrigin(origin)
	meta := note.CommitMetaForMaker(maker, summary, n.store.NowMS())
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
func (n *NoteService) CanvasPinImage(ctx context.Context, req protocol.NoteCanvasPinImageRequest) (protocol.NoteCanvasMutationResult, *protocol.ApiError) {
	board, apiErr := n.loadCanvasBoard(ctx, req.ID)
	if apiErr != nil {
		return protocol.NoteCanvasMutationResult{}, apiErr
	}
	resolvedURI := req.Uri
	if resolvedURI == "" && req.AttachmentId != nil && *req.AttachmentId != "" {
		resolvedURI = "/attachment/" + *req.AttachmentId
	}
	mut, err := note.PinImage(&board, req, resolvedURI, NewID("img"))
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
func (n *NoteService) CanvasApplyTemplate(ctx context.Context, req protocol.NoteCanvasApplyTemplateRequest) (protocol.NoteCanvasApplyTemplateResult, *protocol.ApiError) {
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
		}, NewID("frame"))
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
func (n *NoteService) CanvasMeetingWrapUp(ctx context.Context, req protocol.NoteCanvasMeetingWrapUpRequest) (protocol.NoteCanvasMeetingWrapUpResult, *protocol.ApiError) {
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
	if req.CreateIssues != nil && *req.CreateIssues {
		n.mu.Lock()
		issSvc := n.issues
		n.mu.Unlock()
		if issSvc != nil {
			for _, todo := range summary.Todos {
				title := strings.TrimSpace(todo.Title)
				if title == "" {
					continue
				}
				applied, err := issSvc.Create(ctx, protocol.IssueRequest{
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
	}
	return protocol.NoteCanvasMeetingWrapUpResult{
		DocId:         docNote.ID,
		DocTitle:      docNote.Title,
		CreatedIssues: createdIssues,
	}, nil
}

// CanvasPatch applies element-level upsert/delete/meta patches to a canvas board.
func (n *NoteService) CanvasPatch(ctx context.Context, req protocol.NoteCanvasPatchRequest) (protocol.NoteCanvasMutationResult, *protocol.ApiError) {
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
				el.ID = NewID("el")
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

func (n *NoteService) loadBaseDoc(ctx context.Context, id protocol.NoteId) (note.BaseDocument, *protocol.ApiError) {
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

func (n *NoteService) saveBaseDoc(ctx context.Context, id protocol.NoteId, doc *note.BaseDocument, origin *string, summary string) *protocol.ApiError {
	encoded, err := note.SerializeBaseDocument(doc)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	entryPath := protocol.TypeSpec(protocol.NoteTypeBase).EntryPath
	maker := noteMakerFromOrigin(origin)
	meta := note.CommitMetaForMaker(maker, strPtr(summary), n.store.NowMS())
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
func (n *NoteService) BaseView(ctx context.Context, req protocol.BaseViewRequest) (protocol.BaseViewSnapshot, *protocol.ApiError) {
	res, err := n.mgr.BaseView(ctx, req)
	if err != nil {
		return protocol.BaseViewSnapshot{}, note.AsApiError(err)
	}
	return res, nil
}

// BaseUpsertRow inserts or updates a row in a base note sheet.
func (n *NoteService) BaseUpsertRow(ctx context.Context, req protocol.BaseUpsertRowRequest) (protocol.BaseViewSnapshot, *protocol.ApiError) {
	doc, apiErr := n.loadBaseDoc(ctx, req.ID)
	if apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	sheetID, _, err := note.UpsertRow(&doc, req, n.store.NowMS(), NewID("row"))
	if err != nil {
		return protocol.BaseViewSnapshot{}, note.AsApiError(err)
	}
	if apiErr := n.saveBaseDoc(ctx, req.ID, &doc, req.Origin, "upsert base row"); apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	return n.BaseView(ctx, protocol.BaseViewRequest{ID: req.ID, SheetId: &sheetID})
}

// BaseCreate creates a Base note with template/sheets and returns both Note and initial BaseViewSnapshot.
func (n *NoteService) BaseCreate(ctx context.Context, req protocol.BaseCreateRequest) (protocol.BaseCreateResult, *protocol.ApiError) {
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
func (n *NoteService) BaseColumnMutate(ctx context.Context, req protocol.BaseColumnMutateRequest) (protocol.BaseViewSnapshot, *protocol.ApiError) {
	doc, apiErr := n.loadBaseDoc(ctx, req.ID)
	if apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	sheetID, err := note.ApplyBaseColumnMutation(&doc, req, NewID)
	if err != nil {
		return protocol.BaseViewSnapshot{}, note.AsApiError(err)
	}
	if apiErr := n.saveBaseDoc(ctx, req.ID, &doc, req.Origin, "mutate base column"); apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	return n.BaseView(ctx, protocol.BaseViewRequest{ID: req.ID, SheetId: &sheetID})
}

// BaseViewMutate mutates Base sheet views, filters, sorts, or decoration.
func (n *NoteService) BaseViewMutate(ctx context.Context, req protocol.BaseViewMutateRequest) (protocol.BaseViewSnapshot, *protocol.ApiError) {
	doc, apiErr := n.loadBaseDoc(ctx, req.ID)
	if apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	sheetID, viewID, err := note.ApplyBaseViewMutation(&doc, req, NewID)
	if err != nil {
		return protocol.BaseViewSnapshot{}, note.AsApiError(err)
	}
	if apiErr := n.saveBaseDoc(ctx, req.ID, &doc, req.Origin, "mutate base view"); apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	return n.BaseView(ctx, protocol.BaseViewRequest{ID: req.ID, SheetId: &sheetID, ViewId: viewID})
}

// BaseRowMutate mutates Base rows (upsert, delete, reorder).
func (n *NoteService) BaseRowMutate(ctx context.Context, req protocol.BaseRowMutateRequest) (protocol.BaseViewSnapshot, *protocol.ApiError) {
	doc, apiErr := n.loadBaseDoc(ctx, req.ID)
	if apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	sheetID, _, _, err := note.ApplyBaseRowMutation(&doc, req, n.store.NowMS(), NewID)
	if err != nil {
		return protocol.BaseViewSnapshot{}, note.AsApiError(err)
	}
	if apiErr := n.saveBaseDoc(ctx, req.ID, &doc, req.Origin, "mutate base row"); apiErr != nil {
		return protocol.BaseViewSnapshot{}, apiErr
	}
	return n.BaseView(ctx, protocol.BaseViewRequest{ID: req.ID, SheetId: &sheetID})
}

// BaseRunAgentColumn evaluates an agent column across targeted rows and persists updated cells.
func (n *NoteService) BaseRunAgentColumn(ctx context.Context, req protocol.BaseRunAgentColumnRequest) (protocol.BaseRunAgentColumnResult, *protocol.ApiError) {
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
		row.UpdatedAt = n.store.NowMS()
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
func (n *NoteService) AnnotationUpsert(ctx context.Context, req protocol.NoteAnnotationUpsertRequest) (protocol.NoteAnnotationMutationResult, *protocol.ApiError) {
	res, err := n.mgr.UpsertAnnotation(ctx, noteMakerFromOrigin(req.Origin), req)
	if err != nil {
		return protocol.NoteAnnotationMutationResult{}, note.AsApiError(err)
	}
	return res, nil
}

// AnnotationDelete deletes a MediaAnnotation from a doc block or media note.
func (n *NoteService) AnnotationDelete(ctx context.Context, req protocol.NoteAnnotationDeleteRequest) (protocol.NoteAnnotationMutationResult, *protocol.ApiError) {
	item, err := n.mgr.Get(ctx, req.ID)
	if err != nil {
		return protocol.NoteAnnotationMutationResult{}, note.AsApiError(err)
	}
	maker := noteMakerFromOrigin(req.Origin)
	meta := note.CommitMetaForMaker(maker, strPtr("delete annotation"), n.store.NowMS())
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
func (n *NoteService) BaseSyncReview(ctx context.Context, req protocol.NoteReviewSyncRequest) (protocol.NoteReviewSyncResult, *protocol.ApiError) {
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
		baseDoc = note.DefaultReviewBaseDocument(req.SpawnIssueRepo, n.store.NowMS())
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
	outcome, err := note.ReconcileReviewChecklist(req.ID, dv.Blocks, &baseDoc, sheetID, dir, n.store.NowMS(), func() string { return NewID("row") })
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
			meta := note.CommitMetaForMaker(maker, strPtr("sync review annotations"), n.store.NowMS())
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
func (n *NoteService) TypeList(ctx context.Context) []protocol.NoteTypeInfo {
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
func (n *NoteService) TypeRead(ctx context.Context, req protocol.NoteTypeReadRequest) (protocol.NoteTypeGuide, *protocol.ApiError) {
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
func (n *NoteService) FileList(ctx context.Context, req protocol.NoteFileListRequest) (protocol.NoteFileListResult, *protocol.ApiError) {
	res, err := n.mgr.ListFiles(ctx, req)
	if err != nil {
		return protocol.NoteFileListResult{}, note.AsApiError(err)
	}
	return res, nil
}

// FileGet reads one file inside a note directory (or historical snapshot version).
func (n *NoteService) FileGet(ctx context.Context, req protocol.NoteFileGetRequest) (protocol.NoteFileContent, *protocol.ApiError) {
	res, err := n.mgr.GetFile(ctx, req)
	if err != nil {
		return protocol.NoteFileContent{}, note.AsApiError(err)
	}
	return res, nil
}

// FileWrite atomically writes files into a note directory with origin attribution and CRDT sync.
func (n *NoteService) FileWrite(ctx context.Context, req protocol.NoteFileWriteRequest) (protocol.NoteFileWriteResult, *protocol.ApiError) {
	maker := noteMakerFromOrigin(req.Origin)
	meta := note.CommitMetaForMaker(maker, req.Summary, n.store.NowMS())
	res, err := n.mgr.WriteFilesWithMeta(ctx, maker, req, meta)
	if err != nil {
		return protocol.NoteFileWriteResult{}, note.AsApiError(err)
	}
	return res, nil
}

// FileDelete deletes a file under structure/ or asset/ with CRDT sync.
func (n *NoteService) FileDelete(ctx context.Context, req protocol.NoteFileDeleteRequest) (protocol.NoteFileDeleteResult, *protocol.ApiError) {
	maker := noteMakerFromOrigin(req.Origin)
	meta := note.CommitMetaForMaker(maker, req.Summary, n.store.NowMS())
	res, err := n.mgr.DeleteFileWithMeta(ctx, maker, req, meta)
	if err != nil {
		return protocol.NoteFileDeleteResult{}, note.AsApiError(err)
	}
	return res, nil
}

// --- Suggestions & Presence ---

// SuggestionList returns open and resolved suggestions for a note.
func (n *NoteService) SuggestionList(ctx context.Context, noteID protocol.NoteId) ([]protocol.Suggestion, *protocol.ApiError) {
	res, err := n.mgr.ListSuggestions(ctx, noteID)
	if err != nil {
		return nil, note.AsApiError(err)
	}
	return protocol.NonNilSlice(res), nil
}

// SuggestionCreate records a proposed edit suggestion on a note.
func (n *NoteService) SuggestionCreate(ctx context.Context, req protocol.NoteSuggestionCreateInput) (protocol.Suggestion, *protocol.ApiError) {
	res, err := n.mgr.CreateSuggestion(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Suggestion{}, note.AsApiError(err)
	}
	return res, nil
}

// SuggestionAccept accepts a pending suggestion and applies it atomically.
func (n *NoteService) SuggestionAccept(ctx context.Context, req protocol.NoteSuggestionAcceptInput) (protocol.Suggestion, *protocol.ApiError) {
	res, err := n.mgr.AcceptSuggestion(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Suggestion{}, note.AsApiError(err)
	}
	return res, nil
}

// SuggestionReject rejects a pending suggestion.
func (n *NoteService) SuggestionReject(ctx context.Context, req protocol.NoteSuggestionAcceptInput) (protocol.Suggestion, *protocol.ApiError) {
	res, err := n.mgr.RejectSuggestion(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Suggestion{}, note.AsApiError(err)
	}
	return res, nil
}

// PresenceUpdate updates ephemeral live presence state for a note.
func (n *NoteService) PresenceUpdate(ctx context.Context, req protocol.NotePresenceUpdateRequest) *protocol.ApiError {
	_ = ctx
	if err := n.mgr.UpdatePresence(req); err != nil {
		return note.AsApiError(err)
	}
	return nil
}

// --- History & Collab ---

// HistoryList returns collaborative commit history timeline, newest first.
func (n *NoteService) HistoryList(ctx context.Context, req protocol.NoteHistoryListRequest) ([]protocol.NoteHistoryEntry, *protocol.ApiError) {
	res, err := n.mgr.HistoryList(ctx, req)
	if err != nil {
		return nil, note.AsApiError(err)
	}
	return protocol.NonNilSlice(res), nil
}

// HistoryPreview returns a read-only snapshot projection at the requested frontiers.
func (n *NoteService) HistoryPreview(ctx context.Context, req protocol.NoteHistoryPreviewRequest) (protocol.NoteHistoryPreviewResult, *protocol.ApiError) {
	res, err := n.mgr.HistoryPreview(ctx, req)
	if err != nil {
		return protocol.NoteHistoryPreviewResult{}, note.AsApiError(err)
	}
	return res, nil
}

// HistoryRestore restores a note to the snapshot at the requested frontiers.
func (n *NoteService) HistoryRestore(ctx context.Context, req protocol.NoteHistoryRestoreRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.HistoryRestore(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return res, nil
}

// HistoryFork forks a new note starting from the snapshot at the requested frontiers.
func (n *NoteService) HistoryFork(ctx context.Context, req protocol.NoteHistoryForkRequest) (protocol.Note, *protocol.ApiError) {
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
func (n *NoteService) HistoryUndoOrigin(ctx context.Context, req protocol.NoteHistoryUndoOriginRequest) (protocol.Note, *protocol.ApiError) {
	res, err := n.mgr.HistoryUndoOrigin(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return res, nil
}

// HistoryCompact compacts operation history into a shallow snapshot and returns the Note.
func (n *NoteService) HistoryCompact(ctx context.Context, req protocol.NoteHistoryCompactRequest) (protocol.Note, *protocol.ApiError) {
	if err := n.mgr.HistoryCompact(ctx, req); err != nil {
		return protocol.Note{}, note.AsApiError(err)
	}
	return n.Get(ctx, req.ID)
}

// CollabExport exports incremental CRDT updates or a full snapshot.
func (n *NoteService) CollabExport(ctx context.Context, req protocol.NoteCollabExportRequest) (protocol.NoteCollabExportResult, *protocol.ApiError) {
	res, err := n.mgr.CollabExport(ctx, req)
	if err != nil {
		return protocol.NoteCollabExportResult{}, note.AsApiError(err)
	}
	return res, nil
}

// CollabImport imports incremental CRDT updates or a snapshot into a note.
func (n *NoteService) CollabImport(ctx context.Context, req protocol.NoteCollabImportRequest) (protocol.NoteCollabImportResult, *protocol.ApiError) {
	res, err := n.mgr.CollabImport(ctx, defaultNoteMaker(), req)
	if err != nil {
		return protocol.NoteCollabImportResult{}, note.AsApiError(err)
	}
	return res, nil
}

// --- Cover, Asset Import, HTML Export, Embed Unfurl ---

// CoverSet saves, repositions, or clears a note cover image.
func (n *NoteService) CoverSet(ctx context.Context, req protocol.NoteCoverSetRequest) (*protocol.NoteCover, *protocol.ApiError) {
	res, err := n.mgr.SetCover(ctx, req)
	if err != nil {
		return nil, note.AsApiError(err)
	}
	return res, nil
}

// OpenCover streams a note's cover image for gateway.MediaPort (GET /note/{id}/cover).
func (n *NoteService) OpenCover(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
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
func (n *NoteService) AssetImport(ctx context.Context, req protocol.NoteAssetImportRequest) (protocol.NoteAssetImportResult, *protocol.ApiError) {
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
		att, err := n.store.SQL.Storage.FindAttachment(ctx, strings.TrimSpace(*req.AttachmentId))
		if err != nil || att == nil {
			return protocol.NoteAssetImportResult{}, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
		}
		b, _, ok, err := n.store.Storage.Get(ctx, attachmentStorageKey(att.Id))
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
	meta := note.CommitMetaForMaker(maker, strPtr("import asset"), n.store.NowMS())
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

func (n *NoteService) renderHTML(ctx context.Context, req protocol.NoteExportHtmlRequest) (string, protocol.NoteExportPreset, *protocol.ApiError) {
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
func (n *NoteService) ExportHtml(ctx context.Context, req protocol.NoteExportHtmlRequest) (protocol.NoteExportHtmlResult, *protocol.ApiError) {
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
func (n *NoteService) ExportHTMLContent(ctx context.Context, id string) (string, *protocol.ApiError) {
	html, _, apiErr := n.renderHTML(ctx, protocol.NoteExportHtmlRequest{ID: id})
	if apiErr != nil {
		return "", apiErr
	}
	return html, nil
}

// EmbedUnfurl unfurls external URL metadata with SSRF guards.
func (n *NoteService) EmbedUnfurl(ctx context.Context, req protocol.NoteEmbedUnfurlRequest) (protocol.EmbedMeta, *protocol.ApiError) {
	res, err := n.mgr.UnfurlEmbed(ctx, req.Url)
	if err != nil {
		return protocol.EmbedMeta{}, note.AsApiError(err)
	}
	return res, nil
}

// FlushCollab flushes dirty CRDT rooms to SQL (called on graceful shutdown).
func (n *NoteService) FlushCollab(ctx context.Context) int {
	n.mgr.FlushAllPendingWrites(ctx)
	return n.mgr.FlushAllCollabRooms(ctx)
}

// --- storesqlNoteHost: clean 1:1 bridge from internal/note.NoteHost to *storesql.Service ---

// SubscribeChanges registers a non-blocking listener notified when notes change (noteID or "*").
func (n *NoteService) SubscribeChanges() (<-chan string, func()) {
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

func (n *NoteService) notifyChange(noteID string) {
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
	store    *Store
	onNotify func(noteID string)
}

var _ note.NoteHost = (*storesqlNoteHost)(nil)

func (h *storesqlNoteHost) Now() int64                  { return h.store.NowMS() }
func (h *storesqlNoteHost) Clock() core.Clock           { return h.store.Clock }
func (h *storesqlNoteHost) Tasks() *core.TaskGroup      { return h.store.Tasks }
func (h *storesqlNoteHost) Fetcher() note.UnfurlFetcher { return nil }
func (h *storesqlNoteHost) MarkDirty(mask protocol.SliceMask) {
	if h.store != nil && h.store.Feed != nil && mask != 0 {
		h.store.Feed.MarkDirty(mask)
	}
	if h.onNotify != nil {
		h.onNotify("*")
	}
}

func toNoteRow(r *storesql.NoteRow) *note.NoteRow {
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

func toVersionRow(v storesql.VersionRow) note.VersionRow {
	return note.VersionRow{
		Version:   v.Version,
		StorageID: v.StorageID,
		Size:      v.Size,
		Note:      strPtr(v.Note),
		ByID:      v.ByID,
		ByName:    v.ByName,
		CreatedAt: v.CreatedAt,
	}
}

func (h *storesqlNoteHost) GetNote(ctx context.Context, id protocol.NoteId) (*note.NoteRow, error) {
	r, err := h.store.SQL.Note.Get(ctx, id)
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
	var rows []storesql.NoteRow
	var err error
	switch filter.Kind {
	case note.NoteListFilterInChannel:
		rows, err = h.store.SQL.Note.ListInChannel(ctx, filter.Channel, filter.NoteType)
	case note.NoteListFilterForIssue:
		rows, err = h.store.SQL.Note.ListForIssue(ctx, filter.IssueID, filter.NoteType)
	case note.NoteListFilterChildren:
		rows, err = h.store.SQL.Note.ListChildren(ctx, filter.ParentID, filter.NoteType)
	default:
		rows, err = h.store.SQL.Note.List(ctx, filter.NoteType, limit)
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
	rows, err := h.store.SQL.Note.Versions(ctx, noteID)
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
	m, err := h.store.SQL.Note.VersionsByNoteIDs(ctx, noteIDs)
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
	v, err := h.store.SQL.Note.Version(ctx, noteID, version)
	if err != nil || v == nil {
		return nil, err
	}
	res := toVersionRow(*v)
	return &res, nil
}

func (h *storesqlNoteHost) DeleteNote(ctx context.Context, id protocol.NoteId) error {
	return h.store.SQL.Note.Delete(ctx, id)
}

func (h *storesqlNoteHost) CollabSnapshot(ctx context.Context, noteID protocol.NoteId) ([]byte, bool, error) {
	b, err := h.store.SQL.Note.CollabSnapshot(ctx, noteID)
	if err != nil {
		return nil, false, err
	}
	if len(b) == 0 {
		return nil, false, nil
	}
	return b, true, nil
}

func (h *storesqlNoteHost) UpsertCollabSnapshot(ctx context.Context, noteID protocol.NoteId, snapshot []byte, at int64) error {
	return h.store.SQL.Note.UpsertCollabSnapshot(ctx, noteID, snapshot, at)
}

func (h *storesqlNoteHost) FileChangesAfter(ctx context.Context, noteID protocol.NoteId, afterSeq int64, limit int64) ([]note.FileChangeRow, error) {
	rows, err := h.store.SQL.Note.FileChangesAfter(ctx, noteID, afterSeq, int(limit))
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
	rows, err := h.store.SQL.Note.StoredSuggestions(ctx, noteID, int(limit))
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
	r, err := h.store.SQL.Note.StoredSuggestion(ctx, suggestionID)
	if err != nil || r == nil {
		return nil, err
	}
	return &note.StoredSuggestion{Wire: r.Wire, Origin: r.Origin}, nil
}

func (h *storesqlNoteHost) AddSuggestion(ctx context.Context, sug note.StoredSuggestion) error {
	return h.store.SQL.Note.AddSuggestion(ctx, storesql.StoredSuggestion{Wire: sug.Wire, Origin: sug.Origin})
}

func (h *storesqlNoteHost) ResolveSuggestion(ctx context.Context, id string, status protocol.SuggestionStatus, at int64, resolvedBy string) error {
	return h.store.SQL.Note.ResolveSuggestion(ctx, id, status, at, resolvedBy)
}

func (h *storesqlNoteHost) CreateNote(ctx context.Context, commit note.NoteCreateCommit) error {
	verNote := ""
	if commit.Version.Note != nil {
		verNote = *commit.Version.Note
	}
	return h.store.SQL.CreateNoteCommit(ctx, storesql.NoteCreateCommit{
		Note: storesql.NewNote{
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
		Version: storesql.NewVersion{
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
	var acceptedRef *storesql.AcceptedSuggestionRef
	if commit.AcceptedSuggestion != nil {
		acceptedRef = &storesql.AcceptedSuggestionRef{
			SuggestionID: commit.AcceptedSuggestion.SuggestionID,
			Resolver:     commit.AcceptedSuggestion.ResolvedBy,
		}
	}
	return h.store.SQL.CommitNoteEdit(ctx, storesql.NoteCommitInput{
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
	return h.store.SQL.AddNoteVersion(ctx, storesql.NewVersion{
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
	upd := storesql.NoteMetaUpdate{
		NoteID:   update.NoteID,
		NewTitle: update.NewTitle,
		InTree:   update.InTree,
		At:       update.At,
	}
	if update.HasTreeOrder {
		upd.TreeOrder = &storesql.NoteTreeOrderUpdate{
			ParentID:  update.ParentID,
			SortOrder: update.SortOrder,
		}
	}
	if update.HasExplicitIssue {
		explicit := update.ExplicitIssueID
		upd.ExplicitIssue = &explicit
	}
	return h.store.SQL.UpdateNoteMeta(ctx, upd)
}

func (h *storesqlNoteHost) ResolveIssueRef(ctx context.Context, issueRef string) (string, bool, error) {
	found, err := h.store.SQL.Issue.ResolveIDOrNumber(ctx, issueRef)
	if err != nil {
		return "", false, err
	}
	if found == nil {
		return "", false, nil
	}
	return *found, true, nil
}

func (h *storesqlNoteHost) IssueAcceptanceNote(ctx context.Context, issueRef string) (*note.IssueAcceptanceNote, error) {
	iss, err := h.store.SQL.Issue.GetByRef(ctx, issueRef)
	if err != nil || iss == nil {
		return nil, err
	}
	return &note.IssueAcceptanceNote{
		IssueNumber: iss.Number,
		NoteID:      iss.AcceptanceNoteId,
	}, nil
}

func (h *storesqlNoteHost) IsAcceptanceNoteDispatched(ctx context.Context, noteID protocol.NoteId) (bool, error) {
	iss, err := h.store.SQL.Issue.FindByAcceptanceNoteID(ctx, noteID)
	if err != nil || iss == nil {
		return false, err
	}
	return iss.Status == protocol.IssueStatusInProgress || iss.Status == protocol.IssueStatusInReview || iss.Status == protocol.IssueStatusDone, nil
}

func (h *storesqlNoteHost) IssueRepo(ctx context.Context, issueID string) (*string, bool, error) {
	iss, err := h.store.SQL.Issue.Get(ctx, issueID)
	if err != nil {
		return nil, false, err
	}
	if iss == nil {
		return nil, false, nil
	}
	return iss.Repo, true, nil
}

func (h *storesqlNoteHost) ReadAttachmentForImport(ctx context.Context, attachmentID string) (*note.ImportedAttachment, error) {
	att, err := h.store.SQL.Storage.FindAttachment(ctx, attachmentID)
	if err != nil || att == nil {
		return nil, err
	}
	data, _, ok, err := h.store.Storage.Get(ctx, attachmentStorageKey(attachmentID))
	if err != nil || !ok {
		return nil, err
	}
	return &note.ImportedAttachment{Filename: att.Name, Bytes: data}, nil
}

func (h *storesqlNoteHost) MediaJob(ctx context.Context, jobID string) (*protocol.MediaJob, error) {
	row, err := h.store.SQL.Media.FindJob(ctx, jobID)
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

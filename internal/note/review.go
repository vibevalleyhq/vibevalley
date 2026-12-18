package note

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/crdt"
)

// The columns of the UI review acceptance table that MediaAnnotations sync with.
const (
	ReviewColTitle      = AccColStandard
	ReviewColSeverity   = AccColSeverity
	ReviewColResult     = AccColResult
	ReviewColScreenshot = AccColMedia
	ReviewColToIssue    = AccColToIssue
)

// ReviewReconcileOutcome is the outcome of a pure bidirectional reconciliation between
// a Doc's annotations and a Base review checklist.
type ReviewReconcileOutcome struct {
	SheetID            string `json:"sheetId"`
	LinkedCount        uint32 `json:"linkedCount"`
	UpdatedAnnotations uint32 `json:"updatedAnnotations"`
	UpdatedRows        uint32 `json:"updatedRows"`
	DocChanged         bool   `json:"docChanged"`
	BaseChanged        bool   `json:"baseChanged"`
}

// BaseRowAnnotationPatch is an extracted field patch derived from a BaseRow to propagate back
// onto a linked MediaAnnotation.
type BaseRowAnnotationPatch struct {
	Title    *string
	Severity *protocol.MediaAnnotationSeverity
	Status   *protocol.MediaAnnotationStatus
	HasIssue bool
	IssueID  *protocol.IssueId
}

// DefaultReviewBaseDocument constructs a default UI review acceptance BaseDocument ready for annotation sync.
func DefaultReviewBaseDocument(spawnIssueRepo *string, now int64) BaseDocument {
	return AcceptanceBaseDocument(protocol.AcceptancePresetUiReview, nil, spawnIssueRepo, now)
}

func statusOfResult(result protocol.AcceptanceResult) protocol.MediaAnnotationStatus {
	switch result {
	case protocol.AcceptanceResultPending, protocol.AcceptanceResultFail:
		return protocol.MediaAnnotationStatusOpen
	case protocol.AcceptanceResultPass, protocol.AcceptanceResultNotApplicable:
		return protocol.MediaAnnotationStatusResolved
	default:
		return protocol.MediaAnnotationStatusOpen
	}
}

func resultForStatus(current *protocol.AcceptanceResult, status protocol.MediaAnnotationStatus) protocol.AcceptanceResult {
	if current != nil && statusOfResult(*current) == status {
		return *current
	}
	if status == protocol.MediaAnnotationStatusResolved {
		return protocol.AcceptanceResultPass
	}
	return protocol.AcceptanceResultFail
}

func findColID(sheet *protocol.BaseSheet, canonical string, kind protocol.BaseColumnKind, aliases []string) (string, bool) {
	if sheet == nil {
		return "", false
	}
	for _, c := range sheet.Columns {
		if c.ID == canonical {
			return c.ID, true
		}
	}
	for _, c := range sheet.Columns {
		if c.Kind != kind {
			continue
		}
		for _, a := range aliases {
			if eqIgnoreASCIICase(c.Name, a) {
				return c.ID, true
			}
		}
	}
	for _, c := range sheet.Columns {
		if c.Kind == kind {
			return c.ID, true
		}
	}
	return "", false
}

func findNamedColID(sheet *protocol.BaseSheet, canonical string, aliases []string) (string, bool) {
	if sheet == nil {
		return "", false
	}
	for _, c := range sheet.Columns {
		if c.ID == canonical {
			return c.ID, true
		}
	}
	for _, c := range sheet.Columns {
		for _, a := range aliases {
			if eqIgnoreASCIICase(c.Name, a) || eqIgnoreASCIICase(c.ID, a) {
				return c.ID, true
			}
		}
	}
	return "", false
}

func baseAnnotationRefEqual(a, b *protocol.BaseAnnotationRef) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if a.NoteId != b.NoteId || a.BlockId != b.BlockId || a.AnnotationId != b.AnnotationId {
		return false
	}
	if a.Number == nil && b.Number == nil {
		return true
	}
	if a.Number == nil || b.Number == nil {
		return false
	}
	return *a.Number == *b.Number
}

func cellIsTextEqual(cells map[string]protocol.BaseCellValue, colID, value string) bool {
	if cells == nil {
		return false
	}
	c, ok := cells[colID]
	return ok && c.Tag == protocol.BaseCellValueTagText && c.Text == value
}

// ApplyAnnotationToBaseRow applies a MediaAnnotation's fields onto a matching (or newly created)
// BaseRow in sheet, returning (rowID, changed).
func ApplyAnnotationToBaseRow(
	sheet *protocol.BaseSheet,
	docNoteID protocol.NoteId,
	blockID string,
	assetSrc *string,
	ann protocol.MediaAnnotation,
	now int64,
	generatedRowID string,
) (string, bool) {
	titleCol, hasTitleCol := findColID(sheet, ReviewColTitle, protocol.BaseColumnKindText, []string{"title", "标题", "标准", "name"})
	severityCol, hasSeverityCol := findNamedColID(sheet, ReviewColSeverity, []string{"severity", "严重度", "priority"})
	resultCol, hasResultCol := findNamedColID(sheet, ReviewColResult, []string{"result", "结果", "status", "状态"})
	screenshotCol, hasScreenshotCol := findColID(sheet, ReviewColScreenshot, protocol.BaseColumnKindMedia, []string{"screenshot", "截图", "附件", "media"})

	hasKindCol := false
	for _, c := range sheet.Columns {
		if c.ID == AccColKind {
			hasKindCol = true
			break
		}
	}

	num := ann.Number
	targetRef := protocol.BaseAnnotationRef{
		NoteId:       docNoteID,
		BlockId:      blockID,
		AnnotationId: ann.ID,
		Number:       &num,
	}

	existingIdx := -1
	if ann.BaseRowId != nil {
		for i := range sheet.Rows {
			if sheet.Rows[i].ID == *ann.BaseRowId {
				existingIdx = i
				break
			}
		}
	}
	if existingIdx < 0 {
		for i := range sheet.Rows {
			aref := sheet.Rows[i].AnnotationRef
			if aref != nil && aref.NoteId == docNoteID && aref.BlockId == blockID && aref.AnnotationId == ann.ID {
				existingIdx = i
				break
			}
		}
	}

	changed := false
	var row *protocol.BaseRow
	if existingIdx >= 0 {
		row = &sheet.Rows[existingIdx]
		if row.Cells == nil {
			row.Cells = map[string]protocol.BaseCellValue{}
		}
	} else {
		rowID := generatedRowID
		if ann.BaseRowId != nil && strings.TrimSpace(*ann.BaseRowId) != "" {
			rowID = strings.TrimSpace(*ann.BaseRowId)
		}
		cells := map[string]protocol.BaseCellValue{}
		if hasKindCol {
			cells[AccColKind] = TextCell(string(protocol.AcceptanceRowKindFinding))
		}
		refCopy := targetRef
		sheet.Rows = append(sheet.Rows, protocol.BaseRow{
			ID:            rowID,
			Cells:         cells,
			NoteId:        "",
			AnnotationRef: &refCopy,
			CreatedAt:     now,
			UpdatedAt:     now,
		})
		changed = true
		row = &sheet.Rows[len(sheet.Rows)-1]
	}

	if !baseAnnotationRefEqual(row.AnnotationRef, &targetRef) {
		refCopy := targetRef
		row.AnnotationRef = &refCopy
		changed = true
	}

	if hasTitleCol && !cellIsTextEqual(row.Cells, titleCol, ann.Title) {
		row.Cells[titleCol] = TextCell(ann.Title)
		changed = true
	}
	if hasSeverityCol {
		sev := string(ann.Severity)
		if !cellIsTextEqual(row.Cells, severityCol, sev) {
			row.Cells[severityCol] = TextCell(sev)
			changed = true
		}
	}
	if hasResultCol {
		var current *protocol.AcceptanceResult
		if cell, ok := row.Cells[resultCol]; ok {
			if parsed, ok := protocol.ParseAcceptanceResult(CellAsText(cell)); ok {
				current = &parsed
			}
		}
		nextVal := string(resultForStatus(current, ann.Status))
		if !cellIsTextEqual(row.Cells, resultCol, nextVal) {
			row.Cells[resultCol] = TextCell(nextVal)
			changed = true
		}
	}
	if hasScreenshotCol && assetSrc != nil {
		if src := strings.TrimSpace(*assetSrc); src != "" {
			if !cellIsTextEqual(row.Cells, screenshotCol, src) {
				row.Cells[screenshotCol] = TextCell(src)
				changed = true
			}
		}
	}
	if changed {
		row.UpdatedAt = now
	}
	return row.ID, changed
}

// ClearAnnotationRefOnBaseSheet clears AnnotationRef on any row in sheet referencing
// (docNoteID, blockID, annotationID), returning (rowID, true) if cleared.
func ClearAnnotationRefOnBaseSheet(
	sheet *protocol.BaseSheet,
	docNoteID protocol.NoteId,
	blockID string,
	annotationID string,
	now int64,
) (string, bool) {
	if sheet == nil {
		return "", false
	}
	for i := range sheet.Rows {
		aref := sheet.Rows[i].AnnotationRef
		if aref != nil && aref.NoteId == docNoteID && aref.BlockId == blockID && aref.AnnotationId == annotationID {
			sheet.Rows[i].AnnotationRef = nil
			sheet.Rows[i].UpdatedAt = now
			return sheet.Rows[i].ID, true
		}
	}
	return "", false
}

// ExtractAnnotationPatchFromBaseRow extracts review fields from a BaseRow so edits on the Base checklist
// can sync back to a linked MediaAnnotation.
func ExtractAnnotationPatchFromBaseRow(sheet *protocol.BaseSheet, row *protocol.BaseRow) BaseRowAnnotationPatch {
	var patch BaseRowAnnotationPatch
	if sheet == nil || row == nil || row.Cells == nil {
		return patch
	}
	if colID, ok := findColID(sheet, ReviewColTitle, protocol.BaseColumnKindText, []string{"title", "标题", "标准", "name"}); ok {
		if cell, exists := row.Cells[colID]; exists {
			if title := strings.TrimSpace(CellAsText(cell)); title != "" {
				patch.Title = &title
			}
		}
	}
	if colID, ok := findNamedColID(sheet, ReviewColSeverity, []string{"severity", "严重度", "priority"}); ok {
		if cell, exists := row.Cells[colID]; exists {
			if sev, ok := protocol.ParseMediaAnnotationSeverityLoose(CellAsText(cell)); ok {
				patch.Severity = &sev
			}
		}
	}
	if colID, ok := findNamedColID(sheet, ReviewColResult, []string{"result", "结果", "status", "状态"}); ok {
		if cell, exists := row.Cells[colID]; exists {
			raw := CellAsText(cell)
			if res, ok := protocol.ParseAcceptanceResult(raw); ok {
				st := statusOfResult(res)
				patch.Status = &st
			} else if st, ok := protocol.ParseMediaAnnotationStatusLoose(raw); ok {
				patch.Status = &st
			}
		}
	}
	if colID, ok := findColID(sheet, ReviewColToIssue, protocol.BaseColumnKindAgentAction, []string{"issue", "转工单"}); ok {
		if cell, exists := row.Cells[colID]; exists &&
			cell.Tag == protocol.BaseCellValueTagAgentRun &&
			cell.AgentRun != nil &&
			cell.AgentRun.SpawnedIssueId != nil {
			if issueID := strings.TrimSpace(string(*cell.AgentRun.SpawnedIssueId)); issueID != "" {
				id := protocol.IssueId(issueID)
				patch.HasIssue = true
				patch.IssueID = &id
			}
		}
	}
	return patch
}

func issueIDPtrEqual(a, b *protocol.IssueId) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// ApplyBaseRowPatchToAnnotation applies a BaseRowAnnotationPatch onto a MediaAnnotation;
// returns true if any field changed.
func ApplyBaseRowPatchToAnnotation(ann *protocol.MediaAnnotation, patch BaseRowAnnotationPatch, now int64) bool {
	if ann == nil {
		return false
	}
	changed := false
	if patch.Title != nil && ann.Title != *patch.Title {
		ann.Title = *patch.Title
		changed = true
	}
	if patch.Severity != nil && ann.Severity != *patch.Severity {
		ann.Severity = *patch.Severity
		changed = true
	}
	if patch.Status != nil && ann.Status != *patch.Status {
		ann.Status = *patch.Status
		changed = true
	}
	if patch.HasIssue && !issueIDPtrEqual(ann.IssueId, patch.IssueID) {
		if patch.IssueID != nil {
			id := *patch.IssueID
			ann.IssueId = &id
		} else {
			ann.IssueId = nil
		}
		changed = true
	}
	if changed {
		ann.UpdatedAt = new(now)
	}
	return changed
}

// ReconcileReviewChecklist bidirectionally reconciles all Media / Compare annotations in blocks
// with the target sheet of baseDoc.
func ReconcileReviewChecklist(
	docNoteID protocol.NoteId,
	blocks []protocol.DocBlock,
	baseDoc *BaseDocument,
	sheetID *string,
	direction protocol.ReviewSyncDirection,
	now int64,
	makeRowID func() string,
) (ReviewReconcileOutcome, error) {
	sheetIdx, err := findSheetIdx(baseDoc, sheetID)
	if err != nil {
		return ReviewReconcileOutcome{}, err
	}
	sheet := &baseDoc.Sheets[sheetIdx]
	effectiveSheetID := sheet.ID
	entries := CollectDocAnnotations(blocks)

	var linkedCount uint32
	var updatedAnnotations uint32
	var updatedRows uint32
	docChanged := false
	baseChanged := false

	for _, entry := range entries {
		var matchedRow *protocol.BaseRow
		if direction == protocol.ReviewSyncDirectionBaseToDoc {
			if entry.Annotation.BaseRowId != nil {
				for i := range sheet.Rows {
					if sheet.Rows[i].ID == *entry.Annotation.BaseRowId {
						cp := cloneBaseRow(sheet.Rows[i])
						matchedRow = &cp
						break
					}
				}
			}
			if matchedRow == nil {
				for i := range sheet.Rows {
					aref := sheet.Rows[i].AnnotationRef
					if aref != nil &&
						aref.NoteId == docNoteID &&
						aref.BlockId == entry.BlockID &&
						aref.AnnotationId == entry.Annotation.ID {
						cp := cloneBaseRow(sheet.Rows[i])
						matchedRow = &cp
						break
					}
				}
			}
		}

		if matchedRow != nil {
			patch := ExtractAnnotationPatchFromBaseRow(sheet, matchedRow)
			rowID := matchedRow.ID
			changed := MutateDocAnnotationByID(blocks, entry.BlockID, entry.Annotation.ID, func(ann *protocol.MediaAnnotation) bool {
				c := ApplyBaseRowPatchToAnnotation(ann, patch, now)
				if ann.BaseRowId == nil || *ann.BaseRowId != rowID {
					ann.BaseRowId = new(rowID)
					c = true
				}
				return c
			})
			if changed {
				updatedAnnotations++
				docChanged = true
			}
			for i := range sheet.Rows {
				if sheet.Rows[i].ID == rowID {
					num := entry.Annotation.Number
					wantRef := protocol.BaseAnnotationRef{
						NoteId:       docNoteID,
						BlockId:      entry.BlockID,
						AnnotationId: entry.Annotation.ID,
						Number:       &num,
					}
					if !baseAnnotationRefEqual(sheet.Rows[i].AnnotationRef, &wantRef) {
						sheet.Rows[i].AnnotationRef = &wantRef
						sheet.Rows[i].UpdatedAt = now
						updatedRows++
						baseChanged = true
					}
					break
				}
			}
		} else {
			genID := ""
			if makeRowID != nil {
				genID = makeRowID()
			} else {
				genID = NextAcceptanceRowID(sheet)
			}
			assetSrc := entry.AssetSrc
			rowID, rowChanged := ApplyAnnotationToBaseRow(sheet, docNoteID, entry.BlockID, &assetSrc, entry.Annotation, now, genID)
			if rowChanged {
				updatedRows++
				baseChanged = true
			}
			if entry.Annotation.BaseRowId == nil || *entry.Annotation.BaseRowId != rowID {
				updated := MutateDocAnnotationByID(blocks, entry.BlockID, entry.Annotation.ID, func(ann *protocol.MediaAnnotation) bool {
					ann.BaseRowId = new(rowID)
					ann.UpdatedAt = new(now)
					return true
				})
				if updated {
					updatedAnnotations++
					docChanged = true
				}
			}
		}
		linkedCount++
	}

	return ReviewReconcileOutcome{
		SheetID:            effectiveSheetID,
		LinkedCount:        linkedCount,
		UpdatedAnnotations: updatedAnnotations,
		UpdatedRows:        updatedRows,
		DocChanged:         docChanged,
		BaseChanged:        baseChanged,
	}, nil
}

// SyncDocToBase reconciles annotations from Doc blocks into a Base review checklist sheet.
func SyncDocToBase(
	docNoteID protocol.NoteId,
	blocks []protocol.DocBlock,
	baseDoc *BaseDocument,
	sheetID *string,
	now int64,
	makeRowID func() string,
) (ReviewReconcileOutcome, error) {
	return ReconcileReviewChecklist(docNoteID, blocks, baseDoc, sheetID, protocol.ReviewSyncDirectionDocToBase, now, makeRowID)
}

// SyncBaseToDoc reconciles edits from a Base review checklist sheet back onto linked Doc annotations.
func SyncBaseToDoc(
	docNoteID protocol.NoteId,
	blocks []protocol.DocBlock,
	baseDoc *BaseDocument,
	sheetID *string,
	now int64,
	makeRowID func() string,
) (ReviewReconcileOutcome, error) {
	return ReconcileReviewChecklist(docNoteID, blocks, baseDoc, sheetID, protocol.ReviewSyncDirectionBaseToDoc, now, makeRowID)
}

var reCommentMention = regexp.MustCompile(`(?:^|[\s(])@([A-Za-z0-9_.-]{1,48})`)

// CommentRecord is the domain-neutral representation of a stored inline comment or reply row.
type CommentRecord struct {
	ID          string
	NoteID      protocol.NoteId
	ParentID    *string
	BlockID     string
	Quote       string
	CursorStart *string
	CursorEnd   *string
	StartOffset uint32
	EndOffset   uint32
	AuthorID    string
	AuthorName  string
	AuthorKind  protocol.ActorRefKind
	Body        string
	Mentions    []protocol.ActorRef
	Status      protocol.NoteCommentStatus
	CreatedAt   int64
	UpdatedAt   int64
	ResolvedAt  *int64
	ResolvedBy  *string
}

// CommentAnchor holds the resolved persistent CRDT cursors, clamped offsets, and quote snippet.
type CommentAnchor struct {
	BlockID     string
	StartOffset uint32
	EndOffset   uint32
	CursorStart *string
	CursorEnd   *string
	Quote       string
}

// ParseCommentMentions extracts @handle mentions from comment markdown prose.
func ParseCommentMentions(body string) []protocol.ActorRef {
	matches := reCommentMention.FindAllStringSubmatch(body, -1)
	if len(matches) == 0 {
		return []protocol.ActorRef{}
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]protocol.ActorRef, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		handle := strings.TrimSpace(m[1])
		if handle == "" {
			continue
		}
		low := strings.ToLower(handle)
		if _, dup := seen[low]; dup {
			continue
		}
		seen[low] = struct{}{}
		kind := protocol.ActorRefKindAgent
		if low == "self" || low == "you" || low == "user" || strings.HasPrefix(low, "user:") {
			kind = protocol.ActorRefKindUser
			handle = strings.TrimPrefix(handle, "user:")
		}
		out = append(out, protocol.ActorRef{Kind: kind, Id: handle})
	}
	return out
}

func sliceRunes(s string, start, end int) string {
	runes := []rune(s)
	if start < 0 {
		start = 0
	}
	if start > len(runes) {
		start = len(runes)
	}
	if end < start {
		end = start
	}
	if end > len(runes) {
		end = len(runes)
	}
	return string(runes[start:end])
}

// AnchorCommentOnDoc computes persistent CRDT cursors and quote text for a block rune range.
func AnchorCommentOnDoc(doc *CollabDoc, blocks []protocol.DocBlock, blockID string, start, end uint32, fallbackQuote string) CommentAnchor {
	s, e := int(start), int(end)
	if e < s {
		s, e = e, s
	}
	var blockText string
	if blk := FindBlock(blocks, blockID); blk != nil {
		if txt, ok := blk.Kind.PrimaryText(); ok {
			blockText = txt
		}
	}
	runeLen := utf8.RuneCountInString(blockText)
	if blockText != "" {
		if s > runeLen {
			s = runeLen
		}
		if e > runeLen {
			e = runeLen
		}
	}
	quote := strings.TrimSpace(fallbackQuote)
	if blockText != "" && e > s {
		if extracted := sliceRunes(blockText, s, e); strings.TrimSpace(extracted) != "" {
			quote = extracted
		}
	}
	out := CommentAnchor{
		BlockID:     blockID,
		StartOffset: uint32(max(0, s)),
		EndOffset:   uint32(max(s, e)),
		Quote:       quote,
	}
	if doc != nil && blockID != "" {
		if anchor, err := doc.Raw().AnchorTextRange(blockID, s, e); err == nil {
			cs, ce := anchor.StartCursor, anchor.EndCursor
			out.CursorStart = &cs
			out.CursorEnd = &ce
		}
	}
	return out
}

// ProjectCommentThreads groups flat CommentRecords into ordered NoteCommentThreads and
// resolves each thread's CRDT cursor anchor against the live CollabDoc and block tree.
func ProjectCommentThreads(records []CommentRecord, doc *CollabDoc, blocks []protocol.DocBlock) []protocol.NoteCommentThread {
	if len(records) == 0 {
		return []protocol.NoteCommentThread{}
	}
	blockTexts := make(map[string]string, len(blocks))
	blockExists := make(map[string]bool, len(blocks))
	var indexBlocks func(list []protocol.DocBlock)
	indexBlocks = func(list []protocol.DocBlock) {
		for _, b := range list {
			blockExists[b.ID] = true
			if txt, ok := b.Kind.PrimaryText(); ok {
				blockTexts[b.ID] = txt
			}
			if b.Children != nil {
				indexBlocks(*b.Children)
			}
		}
	}
	indexBlocks(blocks)

	repliesByParent := make(map[string][]protocol.NoteCommentReply)
	roots := make([]CommentRecord, 0, len(records))
	for _, r := range records {
		if r.ParentID != nil && strings.TrimSpace(*r.ParentID) != "" {
			pid := strings.TrimSpace(*r.ParentID)
			repliesByParent[pid] = append(repliesByParent[pid], protocol.NoteCommentReply{
				ID:         r.ID,
				AuthorId:   r.AuthorID,
				AuthorName: r.AuthorName,
				AuthorKind: r.AuthorKind,
				Body:       r.Body,
				Mentions:   protocol.NonNilSlice(r.Mentions),
				CreatedAt:  r.CreatedAt,
			})
			continue
		}
		roots = append(roots, r)
	}

	out := make([]protocol.NoteCommentThread, 0, len(roots))
	for _, root := range roots {
		start := root.StartOffset
		end := root.EndOffset
		cs := root.CursorStart
		ce := root.CursorEnd
		orphaned := len(blocks) > 0 && !blockExists[root.BlockID]

		if !orphaned && doc != nil && cs != nil && ce != nil && *cs != "" && *ce != "" {
			if resolved, err := doc.Raw().ResolveTextRange(crdt.TextRangeAnchor{
				TextKey:     root.BlockID,
				StartCursor: *cs,
				EndCursor:   *ce,
			}); err == nil {
				start = uint32(max(0, resolved.Start))
				end = uint32(max(resolved.Start, resolved.End))
				ncs, nce := resolved.StartCursor, resolved.EndCursor
				cs, ce = &ncs, &nce
				if start == end && strings.TrimSpace(root.Quote) != "" && root.EndOffset > root.StartOffset {
					orphaned = true
				}
			}
		}

		// Fallback substring re-anchor if CRDT cursors were absent or block text changed offline.
		if !orphaned && len(blocks) > 0 {
			txt := blockTexts[root.BlockID]
			rLen := uint32(utf8.RuneCountInString(txt))
			if end > rLen {
				if q := strings.TrimSpace(root.Quote); q != "" && txt != "" {
					if before, _, ok := strings.Cut(txt, q); ok {
						rs := uint32(utf8.RuneCountInString(before))
						start = rs
						end = rs + uint32(utf8.RuneCountInString(q))
					} else {
						start = min(start, rLen)
						end = min(end, rLen)
						if start == end {
							orphaned = true
						}
					}
				} else {
					start = min(start, rLen)
					end = min(end, rLen)
				}
			}
		}

		out = append(out, protocol.NoteCommentThread{
			ID:          root.ID,
			NoteId:      root.NoteID,
			BlockId:     root.BlockID,
			Quote:       root.Quote,
			CursorStart: cs,
			CursorEnd:   ce,
			StartOffset: start,
			EndOffset:   end,
			Orphaned:    orphaned,
			AuthorId:    root.AuthorID,
			AuthorName:  root.AuthorName,
			AuthorKind:  root.AuthorKind,
			Body:        root.Body,
			Mentions:    protocol.NonNilSlice(root.Mentions),
			Status:      root.Status,
			CreatedAt:   root.CreatedAt,
			UpdatedAt:   root.UpdatedAt,
			ResolvedAt:  root.ResolvedAt,
			ResolvedBy:  root.ResolvedBy,
			Replies:     protocol.NonNilSlice(repliesByParent[root.ID]),
		})
	}
	return out
}

// AnchorCommentSpan loads the note's live CollabDoc + DocBlocks and anchors [start, end) on blockID.
func (m *NoteManager) AnchorCommentSpan(ctx context.Context, noteID protocol.NoteId, blockID string, start, end uint32, quote string) (CommentAnchor, error) {
	m.FlushPendingWrites(ctx, noteID)
	unlock, err := m.docLocks.Lock(ctx, noteID)
	if err != nil {
		return CommentAnchor{}, err
	}
	defer unlock()

	row, err := m.row(ctx, noteID)
	if err != nil {
		return CommentAnchor{}, err
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return CommentAnchor{}, err
	}
	doc, bootstrapped, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return CommentAnchor{}, err
	}
	if bootstrapped {
		if snap, sErr := doc.ExportSnapshot(); sErr == nil {
			_ = m.collab.UpsertCollabSnapshot(ctx, row.ID, snap, m.host.Now())
		}
	}
	blocks := doc.ExportDocBlocks()
	if len(blocks) == 0 {
		blocks = ProjectDocView(row.ID, row.Title, diskFiles).Blocks
	}
	return AnchorCommentOnDoc(doc, blocks, blockID, start, end, quote), nil
}

// ResolveComments projects stored CommentRecords against the live CollabDoc and DocBlocks of noteID.
func (m *NoteManager) ResolveComments(ctx context.Context, noteID protocol.NoteId, records []CommentRecord) ([]protocol.NoteCommentThread, error) {
	m.FlushPendingWrites(ctx, noteID)
	unlock, err := m.docLocks.Lock(ctx, noteID)
	if err != nil {
		return nil, err
	}
	defer unlock()

	row, err := m.row(ctx, noteID)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return []protocol.NoteCommentThread{}, nil
	}
	diskFiles, err := m.Storage.ReadStructureFiles(string(row.ID), nil)
	if err != nil {
		return nil, err
	}
	doc, _, err := m.loadOrBootstrapDoc(ctx, row, diskFiles)
	if err != nil {
		return ProjectCommentThreads(records, nil, ProjectDocView(row.ID, row.Title, diskFiles).Blocks), nil
	}
	blocks := doc.ExportDocBlocks()
	if len(blocks) == 0 {
		blocks = ProjectDocView(row.ID, row.Title, diskFiles).Blocks
	}
	return ProjectCommentThreads(records, doc, blocks), nil
}

// PageTreeNode is the minimal tree-topology projection for a note in the PageTree.
type PageTreeNode struct {
	ID        protocol.NoteId
	ParentID  *protocol.NoteId
	SortOrder int64
	InTree    *bool
}

// PageTreeReparentPlan describes the validated target parent and sort order for a move.
type PageTreeReparentPlan struct {
	NoteID    protocol.NoteId
	ParentID  *protocol.NoteId
	SortOrder int64
}

// PageTreeDeletePlan describes child promotions required when deleting a parent note.
type PageTreeDeletePlan struct {
	DeletedNoteID   protocol.NoteId
	NewChildParent  *protocol.NoteId
	PromotedChildID []protocol.NoteId
}

// ValidatePageTreeMove verifies that moving noteID under newParentID will not create a
// self-parenting or ancestor cycle and that newParentID exists (if non-nil).
func ValidatePageTreeMove(
	nodes map[protocol.NoteId]PageTreeNode,
	noteID protocol.NoteId,
	newParentID *protocol.NoteId,
) error {
	if _, ok := nodes[noteID]; !ok {
		return noteNotFoundErr(fmt.Sprintf("note %q not found", noteID))
	}
	if newParentID == nil || *newParentID == "" {
		return nil
	}
	target := *newParentID
	if target == noteID {
		return noteRefusedErr("note cannot be its own parent")
	}
	if _, ok := nodes[target]; !ok {
		return noteNotFoundErr(fmt.Sprintf("parent note %q not found", target))
	}

	// Walk ancestors from target up to root; if we hit noteID (or any loop), refuse.
	visited := make(map[protocol.NoteId]struct{}, 8)
	cur := target
	for {
		if cur == noteID {
			return noteRefusedErr(fmt.Sprintf("moving note %q under %q would create a cycle", noteID, target))
		}
		if _, seen := visited[cur]; seen {
			return noteRefusedErr("existing cycle detected in page tree")
		}
		visited[cur] = struct{}{}
		node, ok := nodes[cur]
		if !ok || node.ParentID == nil || *node.ParentID == "" {
			return nil
		}
		cur = *node.ParentID
	}
}

// PlanPageTreeDelete computes child promotion updates so deleting noteID never orphans its
// direct children: children are promoted to noteID's parent (or root if noteID is top-level).
func PlanPageTreeDelete(
	nodes map[protocol.NoteId]PageTreeNode,
	noteID protocol.NoteId,
) (PageTreeDeletePlan, error) {
	node, ok := nodes[noteID]
	if !ok {
		return PageTreeDeletePlan{}, noteNotFoundErr(fmt.Sprintf("note %q not found", noteID))
	}

	var promoted []protocol.NoteId
	for id, candidate := range nodes {
		if id == noteID {
			continue
		}
		if candidate.ParentID != nil && *candidate.ParentID == noteID {
			promoted = append(promoted, id)
		}
	}
	sort.Slice(promoted, func(i, j int) bool {
		a, b := nodes[promoted[i]], nodes[promoted[j]]
		if a.SortOrder != b.SortOrder {
			return a.SortOrder < b.SortOrder
		}
		return a.ID < b.ID
	})

	var newParent *protocol.NoteId
	if node.ParentID != nil && *node.ParentID != "" && *node.ParentID != noteID {
		p := *node.ParentID
		newParent = &p
	}
	return PageTreeDeletePlan{
		DeletedNoteID:   noteID,
		NewChildParent:  newParent,
		PromotedChildID: promoted,
	}, nil
}

// PageTreeDescendants returns all transitive descendant note IDs under rootID in deterministic BFS order.
func PageTreeDescendants(nodes map[protocol.NoteId]PageTreeNode, rootID protocol.NoteId) []protocol.NoteId {
	childrenByParent := make(map[protocol.NoteId][]protocol.NoteId)
	for id, n := range nodes {
		if n.ParentID != nil && *n.ParentID != "" {
			childrenByParent[*n.ParentID] = append(childrenByParent[*n.ParentID], id)
		}
	}
	for p := range childrenByParent {
		sort.Slice(childrenByParent[p], func(i, j int) bool {
			a, b := nodes[childrenByParent[p][i]], nodes[childrenByParent[p][j]]
			if a.SortOrder != b.SortOrder {
				return a.SortOrder < b.SortOrder
			}
			return a.ID < b.ID
		})
	}
	visited := map[protocol.NoteId]struct{}{rootID: {}}
	queue := append([]protocol.NoteId(nil), childrenByParent[rootID]...)
	var out []protocol.NoteId
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if _, seen := visited[cur]; seen {
			continue
		}
		visited[cur] = struct{}{}
		out = append(out, cur)
		queue = append(queue, childrenByParent[cur]...)
	}
	return out
}

// IsInPageTree returns true when a note should appear in the sidebar PageTree (defaults to true when InTree is nil).
func IsInPageTree(inTree *bool) bool {
	return inTree == nil || *inTree
}

// ExtractMarkdownLinks extracts `[[note:<id>]]`, `[[issue:<id>]]`, `![[...]]`, and standalone `#<num>`
// references from Markdown / plain text outside fenced and inline code.
func ExtractMarkdownLinks(text string) []protocol.NoteLinkRef {
	var raw []protocol.NoteLinkRef
	trimCodeAndExtract(text, &raw)
	return DedupLinks(raw)
}

func trimCodeAndExtract(text string, out *[]protocol.NoteLinkRef) {
	inFence := false
	for rawLine := range strings.SplitSeq(text, "\n") {
		rawLine = strings.TrimSuffix(rawLine, "\r")
		trimmed := strings.TrimLeft(rawLine, " \t")
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		cleaned := stripInlineCode(rawLine)
		extractLineLinks(cleaned, out)
	}
}

func stripInlineCode(line string) string {
	var b strings.Builder
	b.Grow(len(line))
	inCode := false
	for _, r := range line {
		if r == '`' {
			inCode = !inCode
			b.WriteByte(' ')
			continue
		}
		if !inCode {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func extractLineLinks(line string, out *[]protocol.NoteLinkRef) {
	i := 0
	for i < len(line) {
		isEmbed := false
		bracketStart := -1
		if strings.HasPrefix(line[i:], "![[") {
			isEmbed = true
			bracketStart = i + 3
		} else if strings.HasPrefix(line[i:], "[[") {
			bracketStart = i + 2
		}

		if bracketStart >= 0 {
			if relEnd := strings.Index(line[bracketStart:], "]]"); relEnd >= 0 {
				inner := line[bracketStart : bracketStart+relEnd]
				rel := protocol.RelationKindLink
				if isEmbed {
					rel = protocol.RelationKindEmbed
				}
				if link, ok := parseWikilinkInner(inner, rel); ok {
					*out = append(*out, link)
				}
				i = bracketStart + relEnd + 2
				continue
			}
		}

		if line[i] == '#' {
			prevOK := i == 0
			if !prevOK {
				switch line[i-1] {
				case ' ', '\t', '(', '[', ',', ':', ';':
					prevOK = true
				}
			}
			if prevOK {
				j := i + 1
				for j < len(line) && line[j] >= '0' && line[j] <= '9' {
					j++
				}
				nextOK := j == len(line) || !isASCIIAlnum(line[j])
				if j > i+1 && nextOK {
					digits := line[i+1 : j]
					*out = append(*out, protocol.NoteLinkRef{
						Kind:     protocol.EntityKindIssue,
						ID:       digits,
						Relation: protocol.RelationKindLink,
					})
					i = j
					continue
				}
			}
		}

		_, size := utf8.DecodeRuneInString(line[i:])
		if size <= 0 {
			size = 1
		}
		i += size
	}
}

func isASCIIAlnum(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func parseWikilinkInner(inner string, relation protocol.RelationKind) (protocol.NoteLinkRef, bool) {
	targetRaw := strings.TrimSpace(inner)
	var alias *string
	if left, right, ok := strings.Cut(inner, "|"); ok {
		targetRaw = strings.TrimSpace(left)
		if t := strings.TrimSpace(right); t != "" {
			alias = &t
		}
	}
	if rest, ok := strings.CutPrefix(targetRaw, "note:"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			return protocol.NoteLinkRef{Kind: protocol.EntityKindNote, ID: id, Relation: relation, Title: alias}, true
		}
	}
	if rest, ok := strings.CutPrefix(targetRaw, "issue:"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			id = strings.TrimLeft(id, "#")
			return protocol.NoteLinkRef{Kind: protocol.EntityKindIssue, ID: id, Relation: relation, Title: alias}, true
		}
	}
	if rest, ok := strings.CutPrefix(targetRaw, "channel:"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			return protocol.NoteLinkRef{Kind: protocol.EntityKindChannel, ID: id, Relation: relation, Title: alias}, true
		}
	}
	if rest, ok := strings.CutPrefix(targetRaw, "project:"); ok {
		if id := strings.TrimSpace(rest); id != "" {
			return protocol.NoteLinkRef{Kind: protocol.EntityKindProject, ID: id, Relation: relation, Title: alias}, true
		}
	}
	return protocol.NoteLinkRef{}, false
}

// DedupLinks deduplicates extracted links while promoting Link to Embed if the same (kind, id) appears as both.
func DedupLinks(items []protocol.NoteLinkRef) []protocol.NoteLinkRef {
	type linkKey struct {
		kind protocol.EntityKind
		id   string
	}
	idxByKey := make(map[linkKey]int, len(items))
	out := make([]protocol.NoteLinkRef, 0, len(items))
	for _, item := range items {
		k := linkKey{kind: item.Kind, id: item.ID}
		if idx, exists := idxByKey[k]; exists {
			if item.Relation == protocol.RelationKindEmbed {
				out[idx].Relation = protocol.RelationKindEmbed
			}
			if out[idx].Title == nil && item.Title != nil {
				out[idx].Title = item.Title
			}
		} else {
			idxByKey[k] = len(out)
			out = append(out, item)
		}
	}
	return out
}

// WikilinkSegments cuts text at its wikilinks (`[[target|alias]]` and `![[...]]`), preserving
// fenced and inline code untouched so joining Text/Raw returns the original text verbatim.
func WikilinkSegments(text string) []protocol.WikiSegment {
	var out []protocol.WikiSegment
	var plain strings.Builder
	inFence := false

	// Split inclusive of '\n'
	pos := 0
	for pos < len(text) {
		var line string
		if nl := strings.IndexByte(text[pos:], '\n'); nl >= 0 {
			line = text[pos : pos+nl+1]
			pos += nl + 1
		} else {
			line = text[pos:]
			pos = len(text)
		}

		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			plain.WriteString(line)
			continue
		}
		if inFence || !strings.Contains(line, "[[") {
			plain.WriteString(line)
			continue
		}

		rest := line
		for len(rest) > 0 {
			codeIdx := strings.IndexByte(rest, '`')
			wikiIdx := strings.Index(rest, "[[")
			if codeIdx >= 0 && (wikiIdx < 0 || codeIdx < wikiIdx) {
				after := rest[codeIdx+1:]
				end := len(rest)
				if closeTick := strings.IndexByte(after, '`'); closeTick >= 0 {
					end = codeIdx + 1 + closeTick + 1
				}
				plain.WriteString(rest[:end])
				rest = rest[end:]
				continue
			}
			if wikiIdx >= 0 {
				embed := wikiIdx > 0 && rest[wikiIdx-1] == '!'
				start := wikiIdx
				if embed {
					start = wikiIdx - 1
				}
				closeIdx := strings.Index(rest[wikiIdx+2:], "]]")
				if closeIdx < 0 {
					plain.WriteString(rest)
					break
				}
				inner := rest[wikiIdx+2 : wikiIdx+2+closeIdx]
				if strings.ContainsRune(inner, '\n') || strings.Contains(inner, "[[") {
					plain.WriteString(rest[:wikiIdx+2])
					rest = rest[wikiIdx+2:]
					continue
				}
				plain.WriteString(rest[:start])
				if plain.Len() > 0 {
					out = append(out, protocol.WikiSegment{
						Kind: protocol.WikiSegmentKindText,
						Text: plain.String(),
					})
					plain.Reset()
				}
				target := strings.TrimSpace(inner)
				var alias *string
				if left, right, ok := strings.Cut(inner, "|"); ok {
					target = strings.TrimSpace(left)
					if t := strings.TrimSpace(right); t != "" {
						alias = &t
					}
				}
				rel := protocol.RelationKindLink
				if embed {
					rel = protocol.RelationKindEmbed
				}
				var linkPtr *protocol.NoteLinkRef
				if l, ok := parseWikilinkInner(inner, rel); ok {
					linkPtr = &l
				}
				end := wikiIdx + 2 + closeIdx + 2
				out = append(out, protocol.WikiSegment{
					Kind: protocol.WikiSegmentKindWiki,
					Wiki: &protocol.WikiSegmentWiki{
						Raw:    rest[start:end],
						Target: target,
						Alias:  alias,
						Embed:  embed,
						Link:   linkPtr,
					},
				})
				rest = rest[end:]
				continue
			}
			plain.WriteString(rest)
			break
		}
	}
	if plain.Len() > 0 {
		out = append(out, protocol.WikiSegment{
			Kind: protocol.WikiSegmentKindText,
			Text: plain.String(),
		})
	}
	return out
}

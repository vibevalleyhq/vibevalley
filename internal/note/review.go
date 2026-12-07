package note

import (
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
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
		ann.UpdatedAt = int64Ptr(now)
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
					ann.BaseRowId = strPtr(rowID)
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
					ann.BaseRowId = strPtr(rowID)
					ann.UpdatedAt = int64Ptr(now)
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

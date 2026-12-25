package note

import (
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func findSheetIdx(doc *BaseDocument, sheetID *string) (int, error) {
	if doc == nil || len(doc.Sheets) == 0 {
		if sheetID != nil {
			return -1, noteNotFoundErr(fmt.Sprintf("sheet %s not found", *sheetID))
		}
		return -1, invalidInputErr("base has no sheets", nil)
	}
	if sheetID != nil {
		for i := range doc.Sheets {
			if doc.Sheets[i].ID == *sheetID {
				return i, nil
			}
		}
		return -1, noteNotFoundErr(fmt.Sprintf("sheet %s not found", *sheetID))
	}
	return 0, nil
}

func defaultCellsForColumns(columns []protocol.BaseColumn) map[string]protocol.BaseCellValue {
	cells := make(map[string]protocol.BaseCellValue)
	for _, col := range columns {
		if col.DefaultValue != nil {
			cells[col.ID] = cloneBaseCellValue(*col.DefaultValue)
		}
	}
	return cells
}

// UpsertRow inserts or updates a row in doc and returns (sheetID, rowID, err).
func upsertRow(
	doc *BaseDocument,
	req protocol.BaseUpsertRowRequest,
	now int64,
	generatedRowID string,
) (string, string, error) {
	sheetIdx, err := findSheetIdx(doc, req.SheetId)
	if err != nil {
		return "", "", err
	}
	sheet := &doc.Sheets[sheetIdx]
	sheetID := sheet.ID

	rowID := generatedRowID
	if req.RowId != nil && strings.TrimSpace(*req.RowId) != "" {
		rowID = *req.RowId
	}

	var target map[string]protocol.BaseCellValue
	for i := range sheet.Rows {
		if sheet.Rows[i].ID == rowID {
			sheet.Rows[i].UpdatedAt = now
			if sheet.Rows[i].Cells == nil {
				sheet.Rows[i].Cells = map[string]protocol.BaseCellValue{}
			}
			target = sheet.Rows[i].Cells
			break
		}
	}
	if target == nil {
		cells := defaultCellsForColumns(sheet.Columns)
		sheet.Rows = append(sheet.Rows, protocol.BaseRow{
			ID:        rowID,
			Cells:     cells,
			NoteId:    "",
			CreatedAt: now,
			UpdatedAt: now,
		})
		target = sheet.Rows[len(sheet.Rows)-1].Cells
	}

	for colID, val := range req.Cells {
		target[colID] = cloneBaseCellValue(val)
	}
	for _, colID := range req.ClearCells {
		delete(target, colID)
	}
	return sheetID, rowID, nil
}

func reorderByID[T any](items *[]T, orderedIDs []string, idOf func(T) string) {
	orig := *items
	byID := make(map[string]T, len(orig))
	origOrder := make([]string, 0, len(orig))
	for _, item := range orig {
		id := idOf(item)
		byID[id] = item
		origOrder = append(origOrder, id)
	}
	next := make([]T, 0, len(orig))
	for _, id := range orderedIDs {
		if item, ok := byID[id]; ok {
			next = append(next, item)
			delete(byID, id)
		}
	}
	for _, id := range origOrder {
		if item, ok := byID[id]; ok {
			next = append(next, item)
			delete(byID, id)
		}
	}
	*items = next
}

// ApplyBaseColumnMutation applies an add/update/upsert/delete/reorder column mutation purely in-memory.
func applyBaseColumnMutation(
	doc *BaseDocument,
	req protocol.BaseColumnMutateRequest,
	newID func(prefix string) string,
) (string, error) {
	sheetIdx, err := findSheetIdx(doc, req.SheetId)
	if err != nil {
		return "", err
	}
	sheet := &doc.Sheets[sheetIdx]
	sheetID := sheet.ID

	switch req.Op {
	case protocol.BaseMutateOpAdd:
		if req.Column == nil {
			return "", noteRefusedErr("column is required for add")
		}
		col := cloneBaseColumn(*req.Column)
		if strings.TrimSpace(col.ID) == "" {
			col.ID = newID("col")
		}
		if strings.TrimSpace(col.Name) == "" {
			return "", noteRefusedErr("column name cannot be empty")
		}
		for _, c := range sheet.Columns {
			if c.ID == col.ID {
				return "", noteRefusedErr(fmt.Sprintf("column '%s' already exists", col.ID))
			}
		}
		if col.IsPrimary != nil && *col.IsPrimary {
			for i := range sheet.Columns {
				sheet.Columns[i].IsPrimary = nil
			}
		}
		sheet.Columns = append(sheet.Columns, col)
		ensurePrimaryColumn(sheet)

	case protocol.BaseMutateOpUpdate, protocol.BaseMutateOpUpsert:
		if req.Column == nil {
			return "", noteRefusedErr("column is required for update")
		}
		col := cloneBaseColumn(*req.Column)
		targetID := col.ID
		if req.ColumnId != nil && strings.TrimSpace(*req.ColumnId) != "" {
			targetID = strings.TrimSpace(*req.ColumnId)
		}
		if targetID == "" {
			if req.Op == protocol.BaseMutateOpUpsert {
				col.ID = newID("col")
				sheet.Columns = append(sheet.Columns, col)
				ensurePrimaryColumn(sheet)
			} else {
				return "", noteRefusedErr("columnId is required for update")
			}
		} else {
			col.ID = targetID
			if strings.TrimSpace(col.Name) == "" {
				return "", noteRefusedErr("column name cannot be empty")
			}
			if col.IsPrimary != nil && *col.IsPrimary {
				for i := range sheet.Columns {
					sheet.Columns[i].IsPrimary = nil
				}
			}
			updated := false
			for i := range sheet.Columns {
				if sheet.Columns[i].ID == targetID {
					sheet.Columns[i] = col
					updated = true
					break
				}
			}
			if !updated {
				if req.Op == protocol.BaseMutateOpUpsert {
					sheet.Columns = append(sheet.Columns, col)
				} else {
					return "", noteRefusedErr(fmt.Sprintf("column '%s' not found", targetID))
				}
			}
			ensurePrimaryColumn(sheet)
		}

	case protocol.BaseMutateOpDelete:
		targetID := ""
		if req.ColumnId != nil && strings.TrimSpace(*req.ColumnId) != "" {
			targetID = strings.TrimSpace(*req.ColumnId)
		} else if req.Column != nil && strings.TrimSpace(req.Column.ID) != "" {
			targetID = strings.TrimSpace(req.Column.ID)
		}
		if targetID == "" {
			return "", noteRefusedErr("columnId is required for delete")
		}
		ensurePrimaryColumn(sheet)
		idx := -1
		for i := range sheet.Columns {
			if sheet.Columns[i].ID == targetID {
				idx = i
				break
			}
		}
		if idx < 0 {
			return "", noteRefusedErr(fmt.Sprintf("column '%s' not found", targetID))
		}
		if sheet.Columns[idx].IsPrimary != nil && *sheet.Columns[idx].IsPrimary {
			return "", noteRefusedErr("cannot delete primary column")
		}
		sheet.Columns = append(sheet.Columns[:idx], sheet.Columns[idx+1:]...)
		for i := range sheet.Rows {
			delete(sheet.Rows[i].Cells, targetID)
		}
		for i := range sheet.Views {
			v := &sheet.Views[i]
			if v.HiddenColumns != nil {
				kept := make([]string, 0, len(*v.HiddenColumns))
				for _, id := range *v.HiddenColumns {
					if id != targetID {
						kept = append(kept, id)
					}
				}
				*v.HiddenColumns = kept
			}
			if v.ColumnOrder != nil {
				kept := make([]string, 0, len(*v.ColumnOrder))
				for _, id := range *v.ColumnOrder {
					if id != targetID {
						kept = append(kept, id)
					}
				}
				*v.ColumnOrder = kept
			}
			if v.Filters != nil {
				kept := make([]protocol.BaseFilterRule, 0, len(*v.Filters))
				for _, f := range *v.Filters {
					if f.ColumnId != targetID {
						kept = append(kept, f)
					}
				}
				*v.Filters = kept
			}
			if v.Sorts != nil {
				kept := make([]protocol.BaseSortRule, 0, len(*v.Sorts))
				for _, s := range *v.Sorts {
					if s.ColumnId != targetID {
						kept = append(kept, s)
					}
				}
				*v.Sorts = kept
			}
			if v.Summaries != nil {
				kept := make([]protocol.BaseSummaryConfig, 0, len(*v.Summaries))
				for _, s := range *v.Summaries {
					if s.ColumnId != targetID {
						kept = append(kept, s)
					}
				}
				*v.Summaries = kept
			}
			if v.GroupBy != nil && *v.GroupBy == targetID {
				v.GroupBy = nil
			}
		}

	case protocol.BaseMutateOpReorder:
		if req.ColumnIds == nil {
			return "", noteRefusedErr("columnIds is required for reorder")
		}
		orderedIDs := *req.ColumnIds
		reorderByID(&sheet.Columns, orderedIDs, func(c protocol.BaseColumn) string { return c.ID })
		for i := range sheet.Views {
			if sheet.Views[i].ColumnOrder != nil {
				cp := append([]string(nil), orderedIDs...)
				sheet.Views[i].ColumnOrder = &cp
			}
		}

	default:
		return "", invalidInputErr(fmt.Sprintf("unknown base mutate op '%s'", req.Op), nil)
	}
	return sheetID, nil
}

// ApplyBaseViewMutation applies an add/update/upsert/delete/reorder view and decoration mutation purely in-memory.
func applyBaseViewMutation(
	doc *BaseDocument,
	req protocol.BaseViewMutateRequest,
	newID func(prefix string) string,
) (string, *string, error) {
	sheetIdx, err := findSheetIdx(doc, req.SheetId)
	if err != nil {
		return "", nil, err
	}
	sheet := &doc.Sheets[sheetIdx]
	sheetID := sheet.ID

	if req.SheetDecoration != nil {
		dec := *req.SheetDecoration
		sheet.Decoration = &dec
	}

	var targetViewID *string
	switch req.Op {
	case protocol.BaseMutateOpAdd:
		if req.View == nil {
			return "", nil, noteRefusedErr("view is required for add")
		}
		view := *req.View
		if strings.TrimSpace(view.ID) == "" {
			view.ID = newID("view")
		}
		if strings.TrimSpace(view.Name) == "" {
			view.Name = string(view.Kind)
		}
		for _, v := range sheet.Views {
			if v.ID == view.ID {
				return "", nil, noteRefusedErr(fmt.Sprintf("view '%s' already exists", view.ID))
			}
		}
		targetViewID = new(view.ID)
		sheet.Views = append(sheet.Views, view)

	case protocol.BaseMutateOpUpdate, protocol.BaseMutateOpUpsert:
		if req.View != nil {
			view := *req.View
			vid := view.ID
			if req.ViewId != nil && strings.TrimSpace(*req.ViewId) != "" {
				vid = strings.TrimSpace(*req.ViewId)
			}
			if vid == "" {
				vid = newID("view")
			}
			view.ID = vid
			updated := false
			for i := range sheet.Views {
				if sheet.Views[i].ID == vid {
					sheet.Views[i] = view
					updated = true
					break
				}
			}
			if !updated {
				if req.Op == protocol.BaseMutateOpUpsert {
					sheet.Views = append(sheet.Views, view)
				} else {
					return "", nil, noteRefusedErr(fmt.Sprintf("view '%s' not found", vid))
				}
			}
			targetViewID = new(vid)
		} else if req.SheetDecoration == nil {
			return "", nil, noteRefusedErr("view or sheetDecoration is required for update")
		}

	case protocol.BaseMutateOpDelete:
		vid := ""
		if req.ViewId != nil && strings.TrimSpace(*req.ViewId) != "" {
			vid = strings.TrimSpace(*req.ViewId)
		} else if req.View != nil && strings.TrimSpace(req.View.ID) != "" {
			vid = strings.TrimSpace(req.View.ID)
		}
		if vid == "" {
			return "", nil, noteRefusedErr("viewId is required for delete")
		}
		if len(sheet.Views) <= 1 {
			return "", nil, noteRefusedErr("cannot delete the last remaining view")
		}
		beforeLen := len(sheet.Views)
		kept := make([]protocol.BaseViewConfig, 0, len(sheet.Views))
		for _, v := range sheet.Views {
			if v.ID != vid {
				kept = append(kept, v)
			}
		}
		if len(kept) == beforeLen {
			return "", nil, noteRefusedErr(fmt.Sprintf("view '%s' not found", vid))
		}
		sheet.Views = kept
		if len(sheet.Views) > 0 {
			targetViewID = new(sheet.Views[0].ID)
		}

	case protocol.BaseMutateOpReorder:
		if req.View != nil {
			for idx := range sheet.Views {
				if sheet.Views[idx].ID == req.View.ID {
					item := sheet.Views[idx]
					sheet.Views = append(sheet.Views[:idx], sheet.Views[idx+1:]...)
					sheet.Views = append([]protocol.BaseViewConfig{item}, sheet.Views...)
					targetViewID = new(req.View.ID)
					break
				}
			}
		}

	default:
		return "", nil, invalidInputErr(fmt.Sprintf("unknown base mutate op '%s'", req.Op), nil)
	}
	return sheetID, targetViewID, nil
}

// ApplyBaseRowMutation applies an add/update/upsert/delete/reorder row batch mutation purely in-memory,
// validating cell constraints and returning (sheetID, touchedRowIDs, deletedDocNoteIDs, err).
func applyBaseRowMutation(
	doc *BaseDocument,
	req protocol.BaseRowMutateRequest,
	now int64,
	newID func(prefix string) string,
) (string, []string, []protocol.NoteId, error) {
	sheetIdx, err := findSheetIdx(doc, req.SheetId)
	if err != nil {
		return "", nil, nil, err
	}
	sheet := &doc.Sheets[sheetIdx]
	sheetID := sheet.ID
	ensurePrimaryColumn(sheet)

	var touchedRowIDs []string
	var deletedDocIDs []protocol.NoteId

	switch req.Op {
	case protocol.BaseMutateOpAdd, protocol.BaseMutateOpUpdate, protocol.BaseMutateOpUpsert:
		if req.Rows == nil {
			return "", nil, nil, noteRefusedErr("rows is required for add/update/upsert")
		}
		for _, item := range *req.Rows {
			id, err := applyOneBaseRow(sheet, req.Op, item, now, newID)
			if err != nil {
				return "", nil, nil, err
			}
			touchedRowIDs = append(touchedRowIDs, id)
		}

	case protocol.BaseMutateOpDelete:
		if req.RowIds == nil {
			return "", nil, nil, noteRefusedErr("rowIds is required for delete")
		}
		delSet := make(map[string]struct{}, len(*req.RowIds))
		for _, id := range *req.RowIds {
			delSet[id] = struct{}{}
		}
		kept := make([]protocol.BaseRow, 0, len(sheet.Rows))
		for _, row := range sheet.Rows {
			if _, del := delSet[row.ID]; del {
				if strings.TrimSpace(string(row.NoteId)) != "" {
					deletedDocIDs = append(deletedDocIDs, row.NoteId)
				}
			} else {
				kept = append(kept, row)
			}
		}
		sheet.Rows = kept

	case protocol.BaseMutateOpReorder:
		if req.RowIds == nil {
			return "", nil, nil, noteRefusedErr("rowIds is required for reorder")
		}
		reorderByID(&sheet.Rows, *req.RowIds, func(r protocol.BaseRow) string { return r.ID })

	default:
		return "", nil, nil, invalidInputErr(fmt.Sprintf("unknown base mutate op '%s'", req.Op), nil)
	}

	return sheetID, touchedRowIDs, deletedDocIDs, nil
}

func applyOneBaseRow(
	sheet *protocol.BaseSheet,
	op protocol.BaseMutateOp,
	item protocol.BaseRowMutateItem,
	now int64,
	newID func(prefix string) string,
) (string, error) {
	var rowIDOpt *string
	if item.RowId != nil && strings.TrimSpace(*item.RowId) != "" {
		trimmed := strings.TrimSpace(*item.RowId)
		rowIDOpt = &trimmed
	}
	existingIdx := -1
	if rowIDOpt != nil {
		for i := range sheet.Rows {
			if sheet.Rows[i].ID == *rowIDOpt {
				existingIdx = i
				break
			}
		}
	}
	if op == protocol.BaseMutateOpUpdate && existingIdx < 0 {
		missing := ""
		if rowIDOpt != nil {
			missing = *rowIDOpt
		}
		return "", noteRefusedErr(fmt.Sprintf("row '%s' not found", missing))
	}

	var merged map[string]protocol.BaseCellValue
	if existingIdx >= 0 {
		merged = make(map[string]protocol.BaseCellValue, len(sheet.Rows[existingIdx].Cells)+len(item.Cells))
		for k, v := range sheet.Rows[existingIdx].Cells {
			merged[k] = cloneBaseCellValue(v)
		}
	} else {
		merged = defaultCellsForColumns(sheet.Columns)
	}
	for k, v := range item.Cells {
		merged[k] = cloneBaseCellValue(v)
	}
	applyRowCoverAsset(sheet.Columns, item, merged)

	effRowID := newID("row")
	if rowIDOpt != nil {
		effRowID = *rowIDOpt
	}
	var checkRowID *string
	if existingIdx >= 0 {
		checkRowID = new(effRowID)
	}
	if errs := ValidateRowCells(sheet, checkRowID, merged, sheet.Rows); len(errs) > 0 {
		return "", noteRefusedErr(fmt.Sprintf("Base schema validation failed: %s", formatValidationErrors(errs)))
	}
	if existingIdx >= 0 {
		sheet.Rows[existingIdx].Cells = merged
		sheet.Rows[existingIdx].UpdatedAt = now
		return sheet.Rows[existingIdx].ID, nil
	}
	sheet.Rows = append(sheet.Rows, protocol.BaseRow{
		ID:        effRowID,
		Cells:     merged,
		NoteId:    "",
		CreatedAt: now,
		UpdatedAt: now,
	})
	return effRowID, nil
}

func applyRowCoverAsset(cols []protocol.BaseColumn, item protocol.BaseRowMutateItem, merged map[string]protocol.BaseCellValue) {
	if item.CoverAssetPath == nil || strings.TrimSpace(*item.CoverAssetPath) == "" {
		return
	}
	coverCol := ""
	if item.CoverColumnId != nil {
		for _, c := range cols {
			if c.ID == *item.CoverColumnId {
				coverCol = c.ID
				break
			}
		}
	}
	if coverCol == "" {
		for _, c := range cols {
			if c.Kind == protocol.BaseColumnKindMedia {
				coverCol = c.ID
				break
			}
		}
	}
	if coverCol != "" {
		merged[coverCol] = TextCell(strings.TrimSpace(*item.CoverAssetPath))
	}
}

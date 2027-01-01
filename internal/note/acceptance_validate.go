package note

import (
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// ReplaceStandards replaces the standard rows with standards before dispatch: a row whose text is kept
// keeps its id and verdict; findings and supplements stay where they are.
func replaceStandards(doc *BaseDocument, standards []string, now int64) {
	sheet := acceptanceSheetOf(doc)
	if sheet == nil {
		return
	}
	var old []protocol.BaseRow
	var others []protocol.BaseRow
	for _, row := range sheet.Rows {
		if accKindOf(&row) == protocol.AcceptanceRowKindStandard {
			old = append(old, row)
		} else {
			others = append(others, row)
		}
	}

	var kept []protocol.BaseRow
	for _, raw := range standards {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		matchIdx := -1
		for i := range old {
			if accTextOf(&old[i], accColStandard) == s {
				matchIdx = i
				break
			}
		}
		if matchIdx >= 0 {
			kept = append(kept, old[matchIdx])
			old = append(old[:matchIdx], old[matchIdx+1:]...)
		} else {
			kept = append(kept, acceptanceStandardRow("", s, protocol.AcceptanceRowKindStandard, now))
		}
	}

	rows := make([]protocol.BaseRow, 0, len(kept)+len(others))
	for _, row := range kept {
		if row.ID == "" {
			probeRows := make([]protocol.BaseRow, 0, len(rows)+len(others))
			probeRows = append(probeRows, rows...)
			probeRows = append(probeRows, others...)
			probe := protocol.BaseSheet{Rows: probeRows}
			row.ID = nextAcceptanceRowID(&probe)
		}
		rows = append(rows, row)
	}
	rows = append(rows, others...)
	sheet.Rows = rows
}

func isNonEmptyStandardRow(r *protocol.BaseRow) bool {
	return accKindOf(r) == protocol.AcceptanceRowKindStandard && accTextOf(r, accColStandard) != ""
}

// ValidateAcceptanceLock verifies that after does not violate the dispatch lock relative to before
// without mutating after.
func validateAcceptanceLock(before *BaseDocument, after *BaseDocument, dispatched bool) error {
	if !dispatched {
		return nil
	}
	oldSheet := acceptanceSheetOf(before)
	if oldSheet == nil {
		return nil
	}
	newSheet := acceptanceSheetOf(after)
	if newSheet == nil {
		for i := range oldSheet.Rows {
			if isNonEmptyStandardRow(&oldSheet.Rows[i]) {
				return &acceptanceEditError{
					Kind: acceptanceEditStandardRemoved,
					Row:  oldSheet.Rows[i].ID,
				}
			}
		}
		return nil
	}
	hasStdCol := false
	for _, c := range newSheet.Columns {
		if c.ID == accColStandard && c.Kind == protocol.BaseColumnKindText {
			hasStdCol = true
			break
		}
	}
	if !hasStdCol {
		return &acceptanceEditError{Kind: acceptanceEditStandardColumn}
	}
	newRowsByID := make(map[string]*protocol.BaseRow, len(newSheet.Rows))
	for i := range newSheet.Rows {
		newRowsByID[newSheet.Rows[i].ID] = &newSheet.Rows[i]
	}
	for i := range oldSheet.Rows {
		oldRow := &oldSheet.Rows[i]
		if !isNonEmptyStandardRow(oldRow) {
			continue
		}
		newRow, exists := newRowsByID[oldRow.ID]
		if !exists {
			return &acceptanceEditError{
				Kind: acceptanceEditStandardRemoved,
				Row:  oldRow.ID,
			}
		}
		if accTextOf(newRow, accColStandard) != accTextOf(oldRow, accColStandard) ||
			accKindOf(newRow) != protocol.AcceptanceRowKindStandard {
			return &acceptanceEditError{
				Kind: acceptanceEditStandardLocked,
				Row:  oldRow.ID,
			}
		}
	}
	return nil
}

// SettleAcceptanceEdit settles an edit of an acceptance table: after dispatch a standard's text and existence
// are locked and new rows marked as standards become supplements; a row whose verdict changed records
// who verified it and when.
func settleAcceptanceEdit(
	before *BaseDocument,
	after *BaseDocument,
	dispatched bool,
	verifier string,
	now int64,
) error {
	oldSheet := acceptanceSheetOf(before)
	if oldSheet == nil {
		return nil
	}
	if err := validateAcceptanceLock(before, after, dispatched); err != nil {
		return err
	}
	newSheet := acceptanceSheetOf(after)
	if newSheet == nil {
		return nil
	}

	oldRows := make(map[string]*protocol.BaseRow, len(oldSheet.Rows))
	for i := range oldSheet.Rows {
		oldRows[oldSheet.Rows[i].ID] = &oldSheet.Rows[i]
	}

	hasVerifier := false
	hasVerifiedAt := false
	for _, c := range newSheet.Columns {
		if c.ID == accColVerifier {
			hasVerifier = true
		}
		if c.ID == accColVerifiedAt {
			hasVerifiedAt = true
		}
	}

	trimmedVerifier := strings.TrimSpace(verifier)
	for i := range newSheet.Rows {
		row := &newSheet.Rows[i]
		if row.Cells == nil {
			row.Cells = map[string]protocol.BaseCellValue{}
		}
		oldRow, existed := oldRows[row.ID]
		if !existed && dispatched && accKindOf(row) == protocol.AcceptanceRowKindStandard {
			row.Cells[accColKind] = TextCell(string(protocol.AcceptanceRowKindSupplement))
		}
		var verdictChanged bool
		if existed {
			verdictChanged = accResultOf(oldRow) != accResultOf(row)
		} else {
			verdictChanged = accResultOf(row) != protocol.AcceptanceResultPending
		}
		if verdictChanged {
			if hasVerifier && trimmedVerifier != "" {
				row.Cells[accColVerifier] = TextCell(trimmedVerifier)
			}
			if hasVerifiedAt {
				row.Cells[accColVerifiedAt] = TextCell(isoDay(now))
			}
		}
	}
	return nil
}

// MergeComparePair puts pair into shots, replacing any existing pair with the same label.
func mergeComparePair(shots *[]protocol.ComparePair, pair protocol.ComparePair) {
	for i := range *shots {
		if (*shots)[i].Label == pair.Label {
			(*shots)[i] = pair
			return
		}
	}
	*shots = append(*shots, pair)
}

func acceptanceRowMut(doc *BaseDocument, rowID string) (*protocol.BaseRow, error) {
	trimmed := strings.TrimSpace(rowID)
	sheet := acceptanceSheetOf(doc)
	if sheet != nil {
		for i := range sheet.Rows {
			if sheet.Rows[i].ID == trimmed {
				return &sheet.Rows[i], nil
			}
		}
	}
	return nil, &acceptanceRowError{Row: trimmed}
}

// ApplyAcceptanceCheck writes a worker's verdict into its row: result, proof, and compare pairs.
func applyAcceptanceCheck(doc *BaseDocument, check acceptanceCheck, now int64) error {
	row, err := acceptanceRowMut(doc, check.Row)
	if err != nil {
		return err
	}
	if row.Cells == nil {
		row.Cells = map[string]protocol.BaseCellValue{}
	}
	row.Cells[AccColResult] = TextCell(string(check.Result))
	if trimmedProof := strings.TrimSpace(check.Proof); trimmedProof != "" {
		row.Cells[accColProof] = TextCell(trimmedProof)
	}
	if len(check.Compare) > 0 {
		shots := accCompareOf(row)
		for _, pair := range check.Compare {
			mergeComparePair(&shots, pair)
		}
		row.Cells[accColCompare] = protocol.BaseCellValue{
			Tag:   protocol.BaseCellValueTagCompare,
			Shots: shots,
		}
	}
	row.UpdatedAt = now
	return nil
}

// AttachCompareEvidence puts asset on one side of the row's pair named label (else its first pair,
// else a new default pair) and returns the row's pairs.
func attachCompareEvidence(
	doc *BaseDocument,
	rowID string,
	side protocol.EvidenceSide,
	label *string,
	asset string,
	now int64,
) ([]protocol.ComparePair, error) {
	row, err := acceptanceRowMut(doc, rowID)
	if err != nil {
		return nil, err
	}
	if row.Cells == nil {
		row.Cells = map[string]protocol.BaseCellValue{}
	}
	shots := accCompareOf(row)

	effectiveLabel := ""
	if label != nil {
		effectiveLabel = strings.TrimSpace(*label)
	}
	if effectiveLabel == "" && len(shots) > 0 {
		effectiveLabel = shots[0].Label
	}
	if effectiveLabel == "" {
		effectiveLabel = acceptanceT("zh", "defaultLabel")
	}

	idx := -1
	for i := range shots {
		if shots[i].Label == effectiveLabel {
			idx = i
			break
		}
	}
	if idx < 0 {
		shots = append(shots, protocol.ComparePair{
			Label:       effectiveLabel,
			Before:      nil,
			After:       "",
			Annotations: []protocol.MediaAnnotation{},
		})
		idx = len(shots) - 1
	}

	switch side {
	case protocol.EvidenceSideBefore:
		shots[idx].Before = new(asset)
	case protocol.EvidenceSideAfter:
		shots[idx].After = asset
	}

	stored := make([]protocol.ComparePair, len(shots))
	copy(stored, shots)
	row.Cells[accColCompare] = protocol.BaseCellValue{
		Tag:   protocol.BaseCellValueTagCompare,
		Shots: stored,
	}
	row.UpdatedAt = now
	return shots, nil
}

// EnsureCompareColumn ensures the table has the compare column so evidence can land on a general table too.
func ensureCompareColumn(doc *BaseDocument) {
	sheet := acceptanceSheetOf(doc)
	if sheet == nil {
		return
	}
	for _, c := range sheet.Columns {
		if c.ID == accColCompare {
			return
		}
	}
	at := len(sheet.Columns)
	for i, c := range sheet.Columns {
		if c.ID == accColProof {
			at = i + 1
			break
		}
	}
	compareCol := accCol(accColCompare, "compare", protocol.BaseColumnKindCompare, 200)
	sheet.Columns = append(sheet.Columns, protocol.BaseColumn{})
	copy(sheet.Columns[at+1:], sheet.Columns[at:])
	sheet.Columns[at] = compareCol
}

// SetRowResult sets one row's verdict as a person reviewing it, keeping everything else.
func setRowResult(doc *BaseDocument, rowID string, result protocol.AcceptanceResult, now int64) error {
	row, err := acceptanceRowMut(doc, rowID)
	if err != nil {
		return err
	}
	if row.Cells == nil {
		row.Cells = map[string]protocol.BaseCellValue{}
	}
	row.Cells[AccColResult] = TextCell(string(result))
	row.UpdatedAt = now
	return nil
}

// AddFindingRow appends a new finding row with Fail result and returns (rowID, true).
func addFindingRow(doc *BaseDocument, standard string, now int64) (string, bool) {
	sheet := acceptanceSheetOf(doc)
	if sheet == nil {
		return "", false
	}
	id := nextAcceptanceRowID(sheet)
	row := acceptanceStandardRow(id, standard, protocol.AcceptanceRowKindFinding, now)
	row.Cells[AccColResult] = TextCell(string(protocol.AcceptanceResultFail))
	sheet.Rows = append(sheet.Rows, row)
	return id, true
}

func blockEmbedsNote(block *protocol.DocBlock, noteID protocol.NoteId) bool {
	if block.Kind.Type == protocol.BlockKindTypeBaseEmbed &&
		block.Kind.BaseEmbed != nil &&
		block.Kind.BaseEmbed.NoteId == noteID {
		return true
	}
	if block.Children != nil {
		for i := range *block.Children {
			if blockEmbedsNote(&(*block.Children)[i], noteID) {
				return true
			}
		}
	}
	return false
}

func blockIDTaken(blocks []protocol.DocBlock, id string) bool {
	for i := range blocks {
		if blocks[i].ID == id {
			return true
		}
		if blocks[i].Children != nil && blockIDTaken(*blocks[i].Children, id) {
			return true
		}
	}
	return false
}

func freeAcceptanceBlockID(blocks []protocol.DocBlock, n *int) string {
	for {
		id := fmt.Sprintf("b_acc%d", *n)
		*n++
		if !blockIDTaken(blocks, id) {
			return id
		}
	}
}

// EnsureAcceptanceEmbed makes an issue body embed its acceptance table: a `![[note:id]]` prose line
// that came back from Markdown turns back into the BaseEmbed, and a body without one gets an
// acceptance criteria heading section holding it.
func ensureAcceptanceEmbed(blocks *[]protocol.DocBlock, noteID protocol.NoteId) {
	if blocks == nil {
		return
	}
	line := fmt.Sprintf("![[note:%s]]", noteID)
	list := *blocks
	for i := range list {
		if list[i].Kind.Type == protocol.BlockKindTypeProse &&
			list[i].Kind.Prose != nil &&
			strings.TrimSpace(list[i].Kind.Prose.Text) == line {
			list[i].Kind = protocol.BlockKind{
				Type: protocol.BlockKindTypeBaseEmbed,
				BaseEmbed: &protocol.BlockBaseEmbed{
					NoteId: noteID,
				},
			}
		}
	}
	for i := range list {
		if blockEmbedsNote(&list[i], noteID) {
			return
		}
	}
	n := 1
	headingID := freeAcceptanceBlockID(list, &n)
	embedID := freeAcceptanceBlockID(list, &n)
	list = append(list,
		protocol.DocBlock{
			ID: headingID,
			Kind: protocol.BlockKind{
				Type: protocol.BlockKindTypeHeading,
				Heading: &protocol.BlockHeading{
					Level: 2,
					Text:  acceptanceT("zh", "heading"),
				},
			},
		},
		protocol.DocBlock{
			ID: embedID,
			Kind: protocol.BlockKind{
				Type: protocol.BlockKindTypeBaseEmbed,
				BaseEmbed: &protocol.BlockBaseEmbed{
					NoteId: noteID,
				},
			},
		},
	)
	*blocks = list
}

// DropAcceptanceEmbed removes the acceptance embed and its preceding acceptance heading from blocks,
// for prompts that list the table's rows themselves.
func dropAcceptanceEmbed(blocks *[]protocol.DocBlock, noteID protocol.NoteId) {
	if blocks == nil {
		return
	}
	heading := acceptanceT("zh", "heading")
	line := fmt.Sprintf("![[note:%s]]", noteID)
	isEmbed := func(b *protocol.DocBlock) bool {
		if blockEmbedsNote(b, noteID) {
			return true
		}
		return b.Kind.Type == protocol.BlockKindTypeProse &&
			b.Kind.Prose != nil &&
			strings.TrimSpace(b.Kind.Prose.Text) == line
	}
	out := make([]protocol.DocBlock, 0, len(*blocks))
	for i := range *blocks {
		block := (*blocks)[i]
		if isEmbed(&block) {
			if len(out) > 0 {
				prev := out[len(out)-1]
				if prev.Kind.Type == protocol.BlockKindTypeHeading &&
					prev.Kind.Heading != nil &&
					strings.TrimSpace(prev.Kind.Heading.Text) == heading {
					out = out[:len(out)-1]
				}
			}
			continue
		}
		out = append(out, block)
	}
	*blocks = out
}

func applyAcceptanceMutationImpl(doc *BaseDocument, req protocol.IssueAcceptanceRecordInput, now int64) (string, error) {
	if doc == nil {
		return "", fmt.Errorf("acceptance document is nil")
	}
	if !isAcceptanceTableImpl(doc) {
		return "", fmt.Errorf("note is not an acceptance base table")
	}
	switch strings.TrimSpace(req.Action) {
	case "add_finding":
		std := ""
		if req.Standard != nil {
			std = strings.TrimSpace(*req.Standard)
		}
		if std == "" {
			return "", fmt.Errorf("standard is required for add_finding")
		}
		rowID, ok := addFindingRow(doc, std, now)
		if !ok {
			return "", fmt.Errorf("acceptance sheet missing")
		}
		if req.Proof != nil && strings.TrimSpace(*req.Proof) != "" {
			if row, err := acceptanceRowMut(doc, rowID); err == nil {
				if row.Cells == nil {
					row.Cells = map[string]protocol.BaseCellValue{}
				}
				row.Cells[accColProof] = TextCell(strings.TrimSpace(*req.Proof))
				row.UpdatedAt = now
			}
		}
		if req.Asset != nil && strings.TrimSpace(*req.Asset) != "" {
			side := protocol.EvidenceSideBefore
			if req.Side != nil && *req.Side != "" {
				side = *req.Side
			}
			ensureCompareColumn(doc)
			if _, err := attachCompareEvidence(doc, rowID, side, req.CompareLabel, strings.TrimSpace(*req.Asset), now); err != nil {
				return "", err
			}
		}
		return rowID, nil

	case "check_row":
		rowID := ""
		if req.RowId != nil {
			rowID = strings.TrimSpace(*req.RowId)
		}
		if rowID == "" || req.Result == nil || *req.Result == "" {
			return "", fmt.Errorf("rowId and result are required for check_row")
		}
		proof := ""
		if req.Proof != nil {
			proof = strings.TrimSpace(*req.Proof)
		}
		if err := applyAcceptanceCheck(doc, acceptanceCheck{Row: rowID, Result: *req.Result, Proof: proof}, now); err != nil {
			return "", err
		}
		if req.Asset != nil && strings.TrimSpace(*req.Asset) != "" {
			side := protocol.EvidenceSideBefore
			if *req.Result == protocol.AcceptanceResultPass {
				side = protocol.EvidenceSideAfter
			}
			if req.Side != nil && *req.Side != "" {
				side = *req.Side
			}
			ensureCompareColumn(doc)
			if _, err := attachCompareEvidence(doc, rowID, side, req.CompareLabel, strings.TrimSpace(*req.Asset), now); err != nil {
				return "", err
			}
		}
		return rowID, nil

	case "attach_compare":
		rowID := ""
		if req.RowId != nil {
			rowID = strings.TrimSpace(*req.RowId)
		}
		asset := ""
		if req.Asset != nil {
			asset = strings.TrimSpace(*req.Asset)
		}
		if rowID == "" || req.Side == nil || *req.Side == "" || asset == "" {
			return "", fmt.Errorf("rowId, side, and asset are required for attach_compare")
		}
		ensureCompareColumn(doc)
		if _, err := attachCompareEvidence(doc, rowID, *req.Side, req.CompareLabel, asset, now); err != nil {
			return "", err
		}
		return rowID, nil

	default:
		return "", fmt.Errorf("invalid acceptance action %q: expected add_finding, check_row, or attach_compare", req.Action)
	}
}

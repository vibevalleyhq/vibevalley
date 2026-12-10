package note

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	// AcceptanceSheet is the canonical sheet ID of an issue acceptance table.
	AcceptanceSheet = "sheet1"

	AccColStandard   = "c_standard"
	AccColKind       = "c_kind"
	AccColMethod     = "c_method"
	AccColResult     = "c_result"
	AccColProof      = "c_proof"
	AccColCompare    = "c_compare"
	AccColMedia      = "c_media"
	AccColModule     = "c_module"
	AccColSeverity   = "c_severity"
	AccColVerifier   = "c_verifier"
	AccColVerifiedAt = "c_verified_at"
	AccColToIssue    = "c_to_issue"
)

// AcceptanceEditErrorKind classifies why an edit to a dispatched issue's acceptance table was refused.
type AcceptanceEditErrorKind string

const (
	AcceptanceEditStandardLocked  AcceptanceEditErrorKind = "standard_locked"
	AcceptanceEditStandardRemoved AcceptanceEditErrorKind = "standard_removed"
	AcceptanceEditStandardColumn  AcceptanceEditErrorKind = "standard_column"
)

// AcceptanceEditError describes why an edit to a dispatched issue's acceptance table is refused.
type AcceptanceEditError struct {
	Kind AcceptanceEditErrorKind
	Row  string
}

func (e *AcceptanceEditError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message()
}

// Message returns the localized human-readable refusal message for e.
func (e *AcceptanceEditError) Message() string {
	if e == nil {
		return ""
	}
	switch e.Kind {
	case AcceptanceEditStandardLocked:
		return acceptanceT("zh", "locked", "row", e.Row)
	case AcceptanceEditStandardRemoved:
		return acceptanceT("zh", "removed", "row", e.Row)
	case AcceptanceEditStandardColumn:
		return acceptanceT("zh", "standardColumn")
	default:
		return string(e.Kind)
	}
}

func (e *AcceptanceEditError) Unwrap() error {
	if e == nil {
		return nil
	}
	return noteRefusedErr(e.Message())
}

// ToApiError converts e to a protocol.ApiError with BizCodeNoteRefused.
func (e *AcceptanceEditError) ToApiError() *protocol.ApiError {
	if e == nil {
		return nil
	}
	return protocol.NewApiError(protocol.BizCodeNoteRefused, e.Message())
}

// AcceptanceRowError is returned when an acceptance row mutation targets a missing row.
type AcceptanceRowError struct {
	Row string
}

func (e *AcceptanceRowError) Error() string {
	if e == nil {
		return ""
	}
	return acceptanceT("zh", "noRow", "row", e.Row)
}

func (e *AcceptanceRowError) Unwrap() error {
	if e == nil {
		return nil
	}
	return noteRefusedErr(e.Error())
}

// ToApiError converts e to a protocol.ApiError with BizCodeNoteRefused.
func (e *AcceptanceRowError) ToApiError() *protocol.ApiError {
	if e == nil {
		return nil
	}
	return protocol.NewApiError(protocol.BizCodeNoteRefused, e.Error())
}

var acceptanceCatalogZH = map[string]string{
	"title":           "验收表",
	"sheet":           "验收",
	"col.standard":    "标准",
	"col.kind":        "类型",
	"col.method":      "验证方式",
	"col.result":      "结果",
	"col.proof":       "证据",
	"col.compare":     "对比",
	"col.media":       "附件",
	"col.module":      "模块",
	"col.severity":    "严重度",
	"col.verifier":    "验证人",
	"col.verifiedAt":  "验证时间",
	"col.toIssue":     "转工单",
	"kind.standard":   "标准",
	"kind.supplement": "补充",
	"kind.finding":    "走查发现",
	"method.test":     "自动测试",
	"method.vdp":      "VDP 截图",
	"method.manual":   "人工",
	"result.pending":  "待验",
	"result.pass":     "通过",
	"result.fail":     "不通过",
	"result.na":       "不适用",
	"view.table":      "表格",
	"view.gallery":    "走查",
	"view.board":      "按结果",
	"heading":         "验收标准",
	"defaultLabel":    "默认",
	"locked":          "工单已派发，验收表第 {row} 行的「标准」不能再改；需要补充请新加一行",
	"removed":         "工单已派发，验收表第 {row} 行是派发时的标准，不能删除",
	"standardColumn":  "工单已派发，验收表的「标准」列不能删除或改类型",
	"noRow":           "验收表里没有行 {row}",
	"noTable":         "工单 #{number} 没有验收表",
	"evidenceSource":  "要给一个来源：本机图片路径（sourcePath）或附件 id（attachmentId），只给一个",
	"checkPasses":     "`{check}` 通过",
}

var acceptanceCatalogEN = map[string]string{
	"title":           "Acceptance",
	"sheet":           "Acceptance",
	"col.standard":    "Standard",
	"col.kind":        "Kind",
	"col.method":      "Verified by",
	"col.result":      "Result",
	"col.proof":       "Evidence",
	"col.compare":     "Compare",
	"col.media":       "Attachments",
	"col.module":      "Module",
	"col.severity":    "Severity",
	"col.verifier":    "Verifier",
	"col.verifiedAt":  "Verified at",
	"col.toIssue":     "To issue",
	"kind.standard":   "Standard",
	"kind.supplement": "Supplement",
	"kind.finding":    "Finding",
	"method.test":     "Automated test",
	"method.vdp":      "VDP",
	"method.manual":   "Manual",
	"result.pending":  "Pending",
	"result.pass":     "Pass",
	"result.fail":     "Fail",
	"result.na":       "N/A",
	"view.table":      "Table",
	"view.gallery":    "Review",
	"view.board":      "By result",
	"heading":         "Acceptance criteria",
	"defaultLabel":    "Default",
	"locked":          "The issue has been dispatched: the standard in acceptance row {row} can no longer change; add a new row instead",
	"removed":         "The issue has been dispatched: acceptance row {row} is a dispatched standard and cannot be deleted",
	"standardColumn":  "The issue has been dispatched: the acceptance table's Standard column cannot be deleted or retyped",
	"noRow":           "The acceptance table has no row {row}",
	"noTable":         "Issue #{number} has no acceptance table",
	"evidenceSource":  "Give exactly one source: a local image path (sourcePath) or an attachment id (attachmentId)",
	"checkPasses":     "`{check}` passes",
}

func acceptanceT(locale, key string, kv ...string) string {
	catalog := acceptanceCatalogZH
	if strings.EqualFold(locale, "en") {
		catalog = acceptanceCatalogEN
	}
	msg, ok := catalog[key]
	if !ok {
		msg = key
	}
	for i := 0; i+1 < len(kv); i += 2 {
		msg = strings.ReplaceAll(msg, "{"+kv[i]+"}", kv[i+1])
	}
	return msg
}

func accCol(id, key string, kind protocol.BaseColumnKind, width uint32) protocol.BaseColumn {
	return protocol.BaseColumn{
		ID:    id,
		Name:  acceptanceT("zh", "col."+key),
		Kind:  kind,
		Width: new(width),
	}
}

func accSelect(id, key string, width uint32, options []protocol.BaseSelectOption, defaultVal *string) protocol.BaseColumn {
	c := accCol(id, key, protocol.BaseColumnKindSelect, width)
	opts := options
	c.Options = &opts
	if defaultVal != nil {
		dv := TextCell(*defaultVal)
		c.DefaultValue = &dv
	}
	return c
}

func accOption(group, value, color string) protocol.BaseSelectOption {
	return protocol.BaseSelectOption{
		Value: value,
		Label: new(acceptanceT("zh", group+"."+value)),
		Color: new(color),
	}
}

func accPlainOption(value, label, color string) protocol.BaseSelectOption {
	return protocol.BaseSelectOption{
		Value: value,
		Label: new(label),
		Color: new(color),
	}
}

func accResultOption(result protocol.AcceptanceResult, color string) protocol.BaseSelectOption {
	return accOption("result", string(result), color)
}

func acceptanceColumns(preset protocol.AcceptancePreset, spawnIssueRepo *string) []protocol.BaseColumn {
	ui := preset == protocol.AcceptancePresetUiReview
	stdCol := accCol(AccColStandard, "standard", protocol.BaseColumnKindText, 280)
	stdCol.IsPrimary = new(true)

	kindDefault := string(protocol.AcceptanceRowKindStandard)
	resultDefault := string(protocol.AcceptanceResultPending)

	methodColors := []struct {
		method VerifyMethod
		color  string
	}{
		{VerifyMethodTest, "green"},
		{VerifyMethodVdp, "water"},
		{VerifyMethodManual, "stone"},
	}
	methodOpts := make([]protocol.BaseSelectOption, len(methodColors))
	for i, mc := range methodColors {
		methodOpts[i] = accOption("method", string(mc.method), mc.color)
	}

	out := []protocol.BaseColumn{
		stdCol,
		accSelect(
			AccColKind,
			"kind",
			110,
			[]protocol.BaseSelectOption{
				accOption("kind", string(protocol.AcceptanceRowKindStandard), "water"),
				accOption("kind", string(protocol.AcceptanceRowKindSupplement), "stone"),
				accOption("kind", string(protocol.AcceptanceRowKindFinding), "amber"),
			},
			&kindDefault,
		),
		accSelect(AccColMethod, "method", 110, methodOpts, nil),
		accSelect(
			AccColResult,
			"result",
			100,
			[]protocol.BaseSelectOption{
				accResultOption(protocol.AcceptanceResultPending, "stone"),
				accResultOption(protocol.AcceptanceResultPass, "green"),
				accResultOption(protocol.AcceptanceResultFail, "berry"),
				accResultOption(protocol.AcceptanceResultNotApplicable, "water"),
			},
			&resultDefault,
		),
		accCol(AccColProof, "proof", protocol.BaseColumnKindText, 240),
	}
	if ui {
		out = append(out, accCol(AccColCompare, "compare", protocol.BaseColumnKindCompare, 200))
	}
	out = append(out, accCol(AccColMedia, "media", protocol.BaseColumnKindMedia, 140))
	if ui {
		out = append(out,
			accCol(AccColModule, "module", protocol.BaseColumnKindText, 120),
			accSelect(
				AccColSeverity,
				"severity",
				100,
				[]protocol.BaseSelectOption{
					accPlainOption("p0", "P0", "berry"),
					accPlainOption("p1", "P1", "amber"),
					accPlainOption("p2", "P2", "water"),
					accPlainOption("ux", "UX", "stone"),
				},
				nil,
			),
		)
	}
	out = append(out,
		accCol(AccColVerifier, "verifier", protocol.BaseColumnKindText, 110),
		accCol(AccColVerifiedAt, "verifiedAt", protocol.BaseColumnKindDate, 120),
	)
	if ui {
		var cleanRepo *string
		if spawnIssueRepo != nil {
			if t := strings.TrimSpace(*spawnIssueRepo); t != "" {
				cleanRepo = &t
			}
		}
		toIssue := accCol(AccColToIssue, "toIssue", protocol.BaseColumnKindAgentAction, 160)
		toIssue.AgentConfig = &protocol.BaseAgentColumnConfig{
			PromptTemplate: fmt.Sprintf(
				"修复走查发现（{{row_id}}）：{{%s}} [{{%s}}]，模块 {{%s}}；证据：{{%s}}",
				AccColStandard, AccColSeverity, AccColModule, AccColProof,
			),
			SpawnIssueRepo: cleanRepo,
		}
		out = append(out, toIssue)
	}
	return out
}

func acceptanceViews(preset protocol.AcceptancePreset) []protocol.BaseViewConfig {
	summaries := []protocol.BaseSummaryConfig{
		{ColumnId: AccColStandard, Op: protocol.BaseSummaryOpCount},
	}
	table := protocol.BaseViewConfig{
		ID:        "v_table",
		Name:      acceptanceT("zh", "view.table"),
		Kind:      protocol.BaseViewKindTable,
		Summaries: &summaries,
	}
	board := protocol.BaseViewConfig{
		ID:      "v_board",
		Name:    acceptanceT("zh", "view.board"),
		Kind:    protocol.BaseViewKindBoard,
		GroupBy: new(AccColResult),
	}
	if preset == protocol.AcceptancePresetUiReview {
		gallery := protocol.BaseViewConfig{
			ID:   "v_gallery",
			Name: acceptanceT("zh", "view.gallery"),
			Kind: protocol.BaseViewKindGallery,
			Gallery: &protocol.BaseGalleryConfig{
				CoverColumnId: new(AccColCompare),
			},
		}
		return []protocol.BaseViewConfig{gallery, table, board}
	}
	return []protocol.BaseViewConfig{table, board}
}

func acceptanceStandardRow(id, standard string, kind protocol.AcceptanceRowKind, now int64) protocol.BaseRow {
	return protocol.BaseRow{
		ID: id,
		Cells: map[string]protocol.BaseCellValue{
			AccColStandard: TextCell(strings.TrimSpace(standard)),
			AccColKind:     TextCell(string(kind)),
			AccColResult:   TextCell(string(protocol.AcceptanceResultPending)),
		},
		NoteId:    "",
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// NextAcceptanceRowID returns the next free rN row id: short, so a brief can name it and a worker can echo it back.
func NextAcceptanceRowID(sheet *protocol.BaseSheet) string {
	taken := make(map[string]struct{}, len(sheet.Rows))
	for _, r := range sheet.Rows {
		taken[r.ID] = struct{}{}
	}
	for n := 1; ; n++ {
		id := fmt.Sprintf("r%d", n)
		if _, exists := taken[id]; !exists {
			return id
		}
	}
}

// AcceptanceBaseDocument creates a fresh acceptance table with one pending standard row per non-empty line in standards.
func AcceptanceBaseDocument(
	preset protocol.AcceptancePreset,
	standards []string,
	spawnIssueRepo *string,
	now int64,
) BaseDocument {
	sheet := protocol.BaseSheet{
		ID:      AcceptanceSheet,
		Name:    acceptanceT("zh", "sheet"),
		Columns: acceptanceColumns(preset, spawnIssueRepo),
		Rows:    []protocol.BaseRow{},
		Views:   acceptanceViews(preset),
	}
	for _, s := range standards {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			continue
		}
		id := NextAcceptanceRowID(&sheet)
		sheet.Rows = append(sheet.Rows, acceptanceStandardRow(id, trimmed, protocol.AcceptanceRowKindStandard, now))
	}
	return BaseDocument{
		Version: BaseSchemaVersion,
		Sheets:  []protocol.BaseSheet{sheet},
	}
}

func acceptanceSheetOf(doc *BaseDocument) *protocol.BaseSheet {
	if doc == nil || len(doc.Sheets) == 0 {
		return nil
	}
	for i := range doc.Sheets {
		if doc.Sheets[i].ID == AcceptanceSheet {
			return &doc.Sheets[i]
		}
	}
	return &doc.Sheets[0]
}

// IsAcceptanceSheet reports whether sheet has the fixed standard (text) and result columns.
func IsAcceptanceSheet(sheet *protocol.BaseSheet) bool {
	if sheet == nil {
		return false
	}
	hasStandard := false
	hasResult := false
	for _, c := range sheet.Columns {
		if c.ID == AccColStandard && c.Kind == protocol.BaseColumnKindText {
			hasStandard = true
		}
		if c.ID == AccColResult {
			hasResult = true
		}
	}
	return hasStandard && hasResult
}

// IsAcceptanceTable reports whether a BaseDocument is an acceptance table.
func IsAcceptanceTable(doc *BaseDocument) bool {
	return IsAcceptanceSheet(acceptanceSheetOf(doc))
}

func accTextOf(row *protocol.BaseRow, col string) string {
	if row == nil || row.Cells == nil {
		return ""
	}
	c, ok := row.Cells[col]
	if !ok {
		return ""
	}
	return strings.TrimSpace(CellAsText(c))
}

func accKindOf(row *protocol.BaseRow) protocol.AcceptanceRowKind {
	if k, ok := protocol.ParseAcceptanceRowKind(accTextOf(row, AccColKind)); ok {
		return k
	}
	return protocol.AcceptanceRowKindStandard
}

func accResultOf(row *protocol.BaseRow) protocol.AcceptanceResult {
	if r, ok := protocol.ParseAcceptanceResult(accTextOf(row, AccColResult)); ok {
		return r
	}
	return protocol.AcceptanceResultPending
}

func accCompareOf(row *protocol.BaseRow) []protocol.ComparePair {
	if row == nil || row.Cells == nil {
		return nil
	}
	c, ok := row.Cells[AccColCompare]
	if !ok || c.Tag != protocol.BaseCellValueTagCompare {
		return nil
	}
	out := make([]protocol.ComparePair, len(c.Shots))
	for i, shot := range c.Shots {
		cp := shot
		if shot.Before != nil {
			b := *shot.Before
			cp.Before = &b
		}
		if shot.Annotations != nil {
			cp.Annotations = append([]protocol.MediaAnnotation(nil), shot.Annotations...)
		}
		out[i] = cp
	}
	return out
}

// AcceptanceRows returns the acceptance table's non-empty standard rows in table order.
func AcceptanceRows(doc *BaseDocument) []protocol.AcceptanceRow {
	sheet := acceptanceSheetOf(doc)
	if sheet == nil {
		return []protocol.AcceptanceRow{}
	}
	out := make([]protocol.AcceptanceRow, 0, len(sheet.Rows))
	for i := range sheet.Rows {
		r := &sheet.Rows[i]
		std := accTextOf(r, AccColStandard)
		if std == "" {
			continue
		}
		var method *string
		if m := accTextOf(r, AccColMethod); m != "" {
			method = &m
		}
		out = append(out, protocol.AcceptanceRow{
			Id:       r.ID,
			Standard: std,
			Kind:     accKindOf(r),
			Method:   method,
			Result:   accResultOf(r),
			Proof:    accTextOf(r, AccColProof),
			Compare:  accCompareOf(r),
		})
	}
	return out
}

// AcceptanceProgress computes the tally of acceptance rows by verdict.
func AcceptanceProgress(doc *BaseDocument) protocol.AcceptanceProgress {
	var p protocol.AcceptanceProgress
	for _, row := range AcceptanceRows(doc) {
		p.Total++
		switch row.Result {
		case protocol.AcceptanceResultPending:
			p.Pending++
		case protocol.AcceptanceResultPass:
			p.Passed++
		case protocol.AcceptanceResultFail:
			p.Failed++
		case protocol.AcceptanceResultNotApplicable:
			p.NotApplicable++
		}
	}
	return p
}

// AcceptanceProgressFromDoc returns the acceptance progress of doc when it is an acceptance table, or nil otherwise.
func AcceptanceProgressFromDoc(doc *BaseDocument) *protocol.AcceptanceProgress {
	if !IsAcceptanceTable(doc) {
		return nil
	}
	p := AcceptanceProgress(doc)
	return &p
}

// AcceptanceProgressOfFiles computes the acceptance progress of a note's files when they hold an acceptance table.
func AcceptanceProgressOfFiles(ty protocol.NoteType, files map[string][]byte) *protocol.AcceptanceProgress {
	if ty != protocol.NoteTypeBase {
		return nil
	}
	rawBytes, ok := files[BaseFilePath]
	if !ok || !utf8.Valid(rawBytes) {
		return nil
	}
	doc, err := ParseBaseDocument(string(rawBytes))
	if err != nil {
		return nil
	}
	return AcceptanceProgressFromDoc(&doc)
}

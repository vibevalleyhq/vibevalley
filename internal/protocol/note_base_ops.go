package protocol

import "encoding/json"

type BaseSheet struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	Columns    []BaseColumn     `json:"columns"`
	Rows       []BaseRow        `json:"rows"`
	Views      []BaseViewConfig `json:"views"`
	Decoration *BaseDecoration  `json:"decoration,omitempty"`
}

func (s BaseSheet) MarshalJSON() ([]byte, error) {
	type alias BaseSheet
	cp := alias(s)
	cp.Columns = NonNilSlice(cp.Columns)
	cp.Rows = NonNilSlice(cp.Rows)
	cp.Views = NonNilSlice(cp.Views)
	return json.Marshal(cp)
}

type BaseSheetMeta struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	RowCount uint32 `json:"rowCount"`
}

type BaseTimelineTick struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	LeftPct float64 `json:"leftPct"`
}

type BaseTimelineBar struct {
	RowId    string  `json:"rowId"`
	StartMs  int64   `json:"startMs"`
	EndMs    int64   `json:"endMs"`
	LeftPct  float64 `json:"leftPct"`
	WidthPct float64 `json:"widthPct"`
}

type BaseTimelineSpan struct {
	DateColumnId *string            `json:"dateColumnId,omitempty"`
	MinMs        int64              `json:"minMs"`
	MaxMs        int64              `json:"maxMs"`
	Ticks        []BaseTimelineTick `json:"ticks"`
	Bars         []BaseTimelineBar  `json:"bars"`
}

func (s BaseTimelineSpan) MarshalJSON() ([]byte, error) {
	type alias BaseTimelineSpan
	cp := alias(s)
	cp.Ticks = NonNilSlice(cp.Ticks)
	cp.Bars = NonNilSlice(cp.Bars)
	return json.Marshal(cp)
}

type BaseTimeline struct {
	Week  BaseTimelineSpan `json:"week"`
	Month BaseTimelineSpan `json:"month"`
}

type BaseGroupSnapshot struct {
	Key           string         `json:"key"`
	Label         string         `json:"label"`
	RowIds        []string       `json:"rowIds"`
	Count         uint32         `json:"count"`
	Cell          *BaseCellValue `json:"cell,omitempty"`
	Uncategorized bool           `json:"uncategorized,omitempty"`
}

func (g BaseGroupSnapshot) MarshalJSON() ([]byte, error) {
	type alias BaseGroupSnapshot
	cp := alias(g)
	cp.RowIds = NonNilSlice(cp.RowIds)
	return json.Marshal(cp)
}

type BaseSummaryResult struct {
	ColumnId string        `json:"columnId"`
	Op       BaseSummaryOp `json:"op"`
	Value    string        `json:"value"`
}

type BaseViewRequest struct {
	ID      NoteId  `json:"id"`
	SheetId *string `json:"sheetId,omitempty"`
	ViewId  *string `json:"viewId,omitempty"`
	Query   *string `json:"query,omitempty"`
}

type BaseViewSnapshot struct {
	NoteId          NoteId              `json:"noteId"`
	Sheets          []BaseSheetMeta     `json:"sheets"`
	ActiveSheetId   string              `json:"activeSheetId"`
	ActiveViewId    string              `json:"activeViewId"`
	ActiveViewKind  BaseViewKind        `json:"activeViewKind"`
	ActiveView      BaseViewConfig      `json:"activeView"`
	Views           []BaseViewConfig    `json:"views"`
	Decoration      *BaseDecoration     `json:"decoration,omitempty"`
	Columns         []BaseColumn        `json:"columns"`
	PrimaryColumnId *string             `json:"primaryColumnId,omitempty"`
	Rows            []BaseRow           `json:"rows"`
	GroupColumnId   *string             `json:"groupColumnId,omitempty"`
	Groups          []BaseGroupSnapshot `json:"groups"`
	Summaries       []BaseSummaryResult `json:"summaries"`
	TotalRows       uint32              `json:"totalRows"`
	Timeline        *BaseTimeline       `json:"timeline,omitempty"`
}

func (s BaseViewSnapshot) MarshalJSON() ([]byte, error) {
	type alias BaseViewSnapshot
	cp := alias(s)
	cp.Sheets = NonNilSlice(cp.Sheets)
	cp.Views = NonNilSlice(cp.Views)
	cp.Columns = NonNilSlice(cp.Columns)
	cp.Rows = NonNilSlice(cp.Rows)
	cp.Groups = NonNilSlice(cp.Groups)
	cp.Summaries = NonNilSlice(cp.Summaries)
	return json.Marshal(cp)
}

type BaseUpsertRowRequest struct {
	ID         NoteId                   `json:"id"`
	SheetId    *string                  `json:"sheetId,omitempty"`
	RowId      *string                  `json:"rowId,omitempty"`
	Cells      map[string]BaseCellValue `json:"cells"`
	ClearCells []string                 `json:"clearCells,omitempty"`
	Origin     *string                  `json:"origin,omitempty"`
}

func (r BaseUpsertRowRequest) MarshalJSON() ([]byte, error) {
	type alias BaseUpsertRowRequest
	cp := alias(r)
	cp.Cells = NonNilMap(cp.Cells)
	return json.Marshal(cp)
}

type BaseTemplateKind string

const (
	BaseTemplateKindBlank       BaseTemplateKind = "blank"
	BaseTemplateKindBookShelf   BaseTemplateKind = "book_shelf"
	BaseTemplateKindGameLibrary BaseTemplateKind = "game_library"
	BaseTemplateKindAcceptance  BaseTemplateKind = "acceptance"
	BaseTemplateKindUiReview    BaseTemplateKind = "ui_review"
	BaseTemplateKindWatchlist   BaseTemplateKind = "watchlist"
)

var AllBaseTemplateKinds = []BaseTemplateKind{
	BaseTemplateKindBlank,
	BaseTemplateKindBookShelf,
	BaseTemplateKindGameLibrary,
	BaseTemplateKindAcceptance,
	BaseTemplateKindUiReview,
	BaseTemplateKindWatchlist,
}

func ParseBaseTemplateKind(s string) (BaseTemplateKind, bool) {
	return ParseWireEnum(s, AllBaseTemplateKinds)
}

func (k *BaseTemplateKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseTemplateKind", ParseBaseTemplateKind, k)
}

type BaseMutateOp string

const (
	BaseMutateOpAdd     BaseMutateOp = "add"
	BaseMutateOpUpdate  BaseMutateOp = "update"
	BaseMutateOpDelete  BaseMutateOp = "delete"
	BaseMutateOpReorder BaseMutateOp = "reorder"
	BaseMutateOpUpsert  BaseMutateOp = "upsert"
)

var AllBaseMutateOps = []BaseMutateOp{
	BaseMutateOpAdd,
	BaseMutateOpUpdate,
	BaseMutateOpDelete,
	BaseMutateOpReorder,
	BaseMutateOpUpsert,
}

func ParseBaseMutateOp(s string) (BaseMutateOp, bool) {
	return ParseWireEnum(s, AllBaseMutateOps)
}

func (o *BaseMutateOp) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseMutateOp", ParseBaseMutateOp, o)
}

type BaseCreateRequest struct {
	Title      string            `json:"title"`
	Template   *BaseTemplateKind `json:"template,omitempty"`
	Decoration *BaseDecoration   `json:"decoration,omitempty"`
	Sheets     *[]BaseSheet      `json:"sheets,omitempty"`
	ParentId   *NoteId           `json:"parentId,omitempty"`
	InTree     *bool             `json:"inTree,omitempty"`
	Channel    *string           `json:"channel,omitempty"`
	Issue      *string           `json:"issue,omitempty"`
	Announce   *bool             `json:"announce,omitempty"`
}

type BaseCreateResult struct {
	Note     Note             `json:"note"`
	Snapshot BaseViewSnapshot `json:"snapshot"`
}

type BaseColumnMutateRequest struct {
	ID        NoteId       `json:"id"`
	SheetId   *string      `json:"sheetId,omitempty"`
	Op        BaseMutateOp `json:"op"`
	Column    *BaseColumn  `json:"column,omitempty"`
	ColumnId  *string      `json:"columnId,omitempty"`
	ColumnIds *[]string    `json:"columnIds,omitempty"`
	Origin    *string      `json:"origin,omitempty"`
}

type BaseViewMutateRequest struct {
	ID              NoteId          `json:"id"`
	SheetId         *string         `json:"sheetId,omitempty"`
	Op              BaseMutateOp    `json:"op"`
	View            *BaseViewConfig `json:"view,omitempty"`
	ViewId          *string         `json:"viewId,omitempty"`
	SheetDecoration *BaseDecoration `json:"sheetDecoration,omitempty"`
	Origin          *string         `json:"origin,omitempty"`
}

type BaseRowMutateItem struct {
	RowId          *string                  `json:"rowId,omitempty"`
	Cells          map[string]BaseCellValue `json:"cells"`
	DocBlocks      *[]DocBlock              `json:"docBlocks,omitempty"`
	CoverAssetPath *string                  `json:"coverAssetPath,omitempty"`
	CoverColumnId  *string                  `json:"coverColumnId,omitempty"`
}

func (i BaseRowMutateItem) MarshalJSON() ([]byte, error) {
	type alias BaseRowMutateItem
	cp := alias(i)
	cp.Cells = NonNilMap(cp.Cells)
	return json.Marshal(cp)
}

type BaseRowMutateRequest struct {
	ID      NoteId               `json:"id"`
	SheetId *string              `json:"sheetId,omitempty"`
	Op      BaseMutateOp         `json:"op"`
	Rows    *[]BaseRowMutateItem `json:"rows,omitempty"`
	RowIds  *[]string            `json:"rowIds,omitempty"`
	Origin  *string              `json:"origin,omitempty"`
}

type BaseRunAgentColumnRequest struct {
	ID       NoteId    `json:"id"`
	SheetId  *string   `json:"sheetId,omitempty"`
	ColumnId string    `json:"columnId"`
	RowIds   *[]string `json:"rowIds,omitempty"`
	Origin   *string   `json:"origin,omitempty"`
}

type BaseRunAgentColumnResult struct {
	NoteId          NoteId   `json:"noteId"`
	SheetId         string   `json:"sheetId"`
	ColumnId        string   `json:"columnId"`
	Executed        uint32   `json:"executed"`
	UpdatedRowIds   []string `json:"updatedRowIds"`
	SpawnedIssueIds []string `json:"spawnedIssueIds"`
}

func (r BaseRunAgentColumnResult) MarshalJSON() ([]byte, error) {
	type alias BaseRunAgentColumnResult
	cp := alias(r)
	cp.UpdatedRowIds = NonNilSlice(cp.UpdatedRowIds)
	cp.SpawnedIssueIds = NonNilSlice(cp.SpawnedIssueIds)
	return json.Marshal(cp)
}

package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
)

type BaseColumnKind string

const (
	BaseColumnKindText        BaseColumnKind = "text"
	BaseColumnKindNumber      BaseColumnKind = "number"
	BaseColumnKindSelect      BaseColumnKind = "select"
	BaseColumnKindMultiSelect BaseColumnKind = "multiSelect"
	BaseColumnKindDate        BaseColumnKind = "date"
	BaseColumnKindCheckbox    BaseColumnKind = "checkbox"
	BaseColumnKindMedia       BaseColumnKind = "media"
	BaseColumnKindIssueRef    BaseColumnKind = "issueRef"
	BaseColumnKindAgentRef    BaseColumnKind = "agentRef"
	BaseColumnKindAgentAction BaseColumnKind = "agentAction"
	BaseColumnKindNoteRef     BaseColumnKind = "noteRef"
	BaseColumnKindFormula     BaseColumnKind = "formula"
	BaseColumnKindRating      BaseColumnKind = "rating"
	BaseColumnKindProgress    BaseColumnKind = "progress"
	BaseColumnKindUrl         BaseColumnKind = "url"
	BaseColumnKindCompare     BaseColumnKind = "compare"
)

var AllBaseColumnKinds = []BaseColumnKind{
	BaseColumnKindText, BaseColumnKindNumber, BaseColumnKindSelect, BaseColumnKindMultiSelect,
	BaseColumnKindDate, BaseColumnKindCheckbox, BaseColumnKindMedia, BaseColumnKindIssueRef,
	BaseColumnKindAgentRef, BaseColumnKindAgentAction, BaseColumnKindNoteRef, BaseColumnKindFormula,
	BaseColumnKindRating, BaseColumnKindProgress, BaseColumnKindUrl, BaseColumnKindCompare,
}

func ParseBaseColumnKind(s string) (BaseColumnKind, bool) {
	return ParseWireEnum(s, AllBaseColumnKinds)
}

func (k *BaseColumnKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseColumnKind", ParseBaseColumnKind, k)
}

type BaseViewKind string

const (
	BaseViewKindTable    BaseViewKind = "table"
	BaseViewKindBoard    BaseViewKind = "board"
	BaseViewKindGallery  BaseViewKind = "gallery"
	BaseViewKindTimeline BaseViewKind = "timeline"
)

var AllBaseViewKinds = []BaseViewKind{
	BaseViewKindTable,
	BaseViewKindBoard,
	BaseViewKindGallery,
	BaseViewKindTimeline,
}

func ParseBaseViewKind(s string) (BaseViewKind, bool) {
	return ParseWireEnum(s, AllBaseViewKinds)
}

func (k *BaseViewKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseViewKind", ParseBaseViewKind, k)
}

type BaseRowDensity string

const (
	BaseRowDensityCompact     BaseRowDensity = "compact"
	BaseRowDensityDefault     BaseRowDensity = "default"
	BaseRowDensityComfortable BaseRowDensity = "comfortable"
)

var AllBaseRowDensities = []BaseRowDensity{
	BaseRowDensityCompact,
	BaseRowDensityDefault,
	BaseRowDensityComfortable,
}

func ParseBaseRowDensity(s string) (BaseRowDensity, bool) {
	return ParseWireEnum(s, AllBaseRowDensities)
}

func (d *BaseRowDensity) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseRowDensity", ParseBaseRowDensity, d)
}

type BaseSummaryOp string

const (
	BaseSummaryOpCount         BaseSummaryOp = "count"
	BaseSummaryOpCountEmpty    BaseSummaryOp = "countEmpty"
	BaseSummaryOpCountFilled   BaseSummaryOp = "countFilled"
	BaseSummaryOpPercentFilled BaseSummaryOp = "percentFilled"
	BaseSummaryOpUnique        BaseSummaryOp = "unique"
	BaseSummaryOpSum           BaseSummaryOp = "sum"
	BaseSummaryOpAvg           BaseSummaryOp = "avg"
	BaseSummaryOpMin           BaseSummaryOp = "min"
	BaseSummaryOpMax           BaseSummaryOp = "max"
)

var AllBaseSummaryOps = []BaseSummaryOp{
	BaseSummaryOpCount, BaseSummaryOpCountEmpty, BaseSummaryOpCountFilled, BaseSummaryOpPercentFilled,
	BaseSummaryOpUnique, BaseSummaryOpSum, BaseSummaryOpAvg, BaseSummaryOpMin, BaseSummaryOpMax,
}

func ParseBaseSummaryOp(s string) (BaseSummaryOp, bool) {
	return ParseWireEnum(s, AllBaseSummaryOps)
}

func (o *BaseSummaryOp) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseSummaryOp", ParseBaseSummaryOp, o)
}

type BaseFilterOp string

const (
	BaseFilterOpEq          BaseFilterOp = "eq"
	BaseFilterOpNeq         BaseFilterOp = "neq"
	BaseFilterOpContains    BaseFilterOp = "contains"
	BaseFilterOpNotContains BaseFilterOp = "notContains"
	BaseFilterOpStartsWith  BaseFilterOp = "startsWith"
	BaseFilterOpGt          BaseFilterOp = "gt"
	BaseFilterOpGte         BaseFilterOp = "gte"
	BaseFilterOpLt          BaseFilterOp = "lt"
	BaseFilterOpLte         BaseFilterOp = "lte"
	BaseFilterOpIsAnyOf     BaseFilterOp = "isAnyOf"
	BaseFilterOpIsNoneOf    BaseFilterOp = "isNoneOf"
	BaseFilterOpBefore      BaseFilterOp = "before"
	BaseFilterOpAfter       BaseFilterOp = "after"
	BaseFilterOpIsBetween   BaseFilterOp = "isBetween"
	BaseFilterOpNotEmpty    BaseFilterOp = "notEmpty"
	BaseFilterOpEmpty       BaseFilterOp = "empty"
)

var AllBaseFilterOps = []BaseFilterOp{
	BaseFilterOpEq, BaseFilterOpNeq, BaseFilterOpContains, BaseFilterOpNotContains,
	BaseFilterOpStartsWith, BaseFilterOpGt, BaseFilterOpGte, BaseFilterOpLt,
	BaseFilterOpLte, BaseFilterOpIsAnyOf, BaseFilterOpIsNoneOf, BaseFilterOpBefore,
	BaseFilterOpAfter, BaseFilterOpIsBetween, BaseFilterOpNotEmpty, BaseFilterOpEmpty,
}

func ParseBaseFilterOp(s string) (BaseFilterOp, bool) {
	return ParseWireEnum(s, AllBaseFilterOps)
}

func (o *BaseFilterOp) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseFilterOp", ParseBaseFilterOp, o)
}

type BaseFilterConjunction string

const (
	BaseFilterConjunctionAnd BaseFilterConjunction = "and"
	BaseFilterConjunctionOr  BaseFilterConjunction = "or"
)

var AllBaseFilterConjunctions = []BaseFilterConjunction{
	BaseFilterConjunctionAnd,
	BaseFilterConjunctionOr,
}

func ParseBaseFilterConjunction(s string) (BaseFilterConjunction, bool) {
	return ParseWireEnum(s, AllBaseFilterConjunctions)
}

func (c *BaseFilterConjunction) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseFilterConjunction", ParseBaseFilterConjunction, c)
}

type BaseSelectOption struct {
	Value string  `json:"value"`
	Label *string `json:"label,omitempty"`
	Color *string `json:"color,omitempty"`
}

type BaseAgentColumnConfig struct {
	AgentId        *string `json:"agentId,omitempty"`
	PromptTemplate string  `json:"promptTemplate"`
	TargetColumnId *string `json:"targetColumnId,omitempty"`
	SpawnIssueRepo *string `json:"spawnIssueRepo,omitempty"`
}

// BaseDateRangeSeparators joins the two days of a date range written as text ("2026-01-01 -> 2026-01-05").
var BaseDateRangeSeparators = [2]string{"->", ".."}

type BaseColumnConstraints struct {
	Required          *bool       `json:"required,omitempty"`
	Unique            *bool       `json:"unique,omitempty"`
	StrictOptions     *bool       `json:"strictOptions,omitempty"`
	AllowCreateOption *bool       `json:"allowCreateOption,omitempty"`
	MaxSelected       *uint32     `json:"maxSelected,omitempty"`
	Min               *JsNumber   `json:"min,omitempty"`
	Max               *JsNumber   `json:"max,omitempty"`
	Precision         *uint32     `json:"precision,omitempty"`
	MinLen            *uint32     `json:"minLen,omitempty"`
	MaxLen            *uint32     `json:"maxLen,omitempty"`
	Pattern           *string     `json:"pattern,omitempty"`
	IncludeTime       *bool       `json:"includeTime,omitempty"`
	IsRange           *bool       `json:"isRange,omitempty"`
	MinDate           *string     `json:"minDate,omitempty"`
	MaxDate           *string     `json:"maxDate,omitempty"`
	AllowedRepo       *string     `json:"allowedRepo,omitempty"`
	AllowedNoteTypes  *[]NoteType `json:"allowedNoteTypes,omitempty"`
	RatingMax         *uint8      `json:"ratingMax,omitempty"`
}

type BaseColumn struct {
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Kind         BaseColumnKind         `json:"kind"`
	Options      *[]BaseSelectOption    `json:"options,omitempty"`
	AgentConfig  *BaseAgentColumnConfig `json:"agentConfig,omitempty"`
	Formula      *string                `json:"formula,omitempty"`
	Width        *uint32                `json:"width,omitempty"`
	IsPrimary    *bool                  `json:"isPrimary,omitempty"`
	Description  *string                `json:"description,omitempty"`
	DefaultValue *BaseCellValue         `json:"defaultValue,omitempty"`
	Constraints  *BaseColumnConstraints `json:"constraints,omitempty"`
	Frozen       *bool                  `json:"frozen,omitempty"`
}

type BaseCellValueTag string

const (
	BaseCellValueTagText      BaseCellValueTag = "text"
	BaseCellValueTagNumber    BaseCellValueTag = "number"
	BaseCellValueTagBool      BaseCellValueTag = "bool"
	BaseCellValueTagStrings   BaseCellValueTag = "strings"
	BaseCellValueTagProgress  BaseCellValueTag = "progress"
	BaseCellValueTagDateRange BaseCellValueTag = "dateRange"
	BaseCellValueTagIssueRef  BaseCellValueTag = "issueRef"
	BaseCellValueTagNoteRef   BaseCellValueTag = "noteRef"
	BaseCellValueTagAgentRef  BaseCellValueTag = "agentRef"
	BaseCellValueTagAgentRun  BaseCellValueTag = "agentRun"
	BaseCellValueTagCompare   BaseCellValueTag = "compare"
)

type BaseCellProgress struct {
	Current JsNumber  `json:"current"`
	Total   *JsNumber `json:"total,omitempty"`
}

type BaseCellDateRange struct {
	Start string  `json:"start"`
	End   *string `json:"end,omitempty"`
}

type BaseCellAgentRun struct {
	Status         string     `json:"status"`
	Summary        *string    `json:"summary,omitempty"`
	SessionId      *SessionId `json:"sessionId,omitempty"`
	SpawnedIssueId *IssueId   `json:"spawnedIssueId,omitempty"`
	UpdatedAt      int64      `json:"updatedAt"`
}

// ComparePair is one before/after pair in a compare cell.
type ComparePair struct {
	Label       string            `json:"label"`
	Before      *string           `json:"before,omitempty"`
	After       string            `json:"after"`
	Annotations []MediaAnnotation `json:"annotations,omitempty"`
}

// BaseCellValue is internally tagged by "_tag" (11 variants).
type BaseCellValue struct {
	Tag       BaseCellValueTag
	Text      string
	Number    JsNumber
	Bool      bool
	Strings   []string
	Progress  *BaseCellProgress
	DateRange *BaseCellDateRange
	IssueId   IssueId
	NoteId    NoteId
	AgentId   string
	AgentRun  *BaseCellAgentRun
	Shots     []ComparePair
}

func (v BaseCellValue) MarshalJSON() ([]byte, error) {
	switch v.Tag {
	case BaseCellValueTagText:
		return MarshalTaggedValue("_tag", v.Tag, struct {
			Value string `json:"value"`
		}{v.Text})
	case BaseCellValueTagNumber:
		return MarshalTaggedValue("_tag", v.Tag, struct {
			Value JsNumber `json:"value"`
		}{v.Number})
	case BaseCellValueTagBool:
		return MarshalTaggedValue("_tag", v.Tag, struct {
			Value bool `json:"value"`
		}{v.Bool})
	case BaseCellValueTagStrings:
		return MarshalTaggedValue("_tag", v.Tag, struct {
			Items []string `json:"items"`
		}{NonNilSlice(v.Strings)})
	case BaseCellValueTagProgress:
		return MarshalTagged("BaseCellValue", "_tag", v.Tag, v.Progress)
	case BaseCellValueTagDateRange:
		return MarshalTagged("BaseCellValue", "_tag", v.Tag, v.DateRange)
	case BaseCellValueTagIssueRef:
		return MarshalTaggedValue("_tag", v.Tag, struct {
			IssueId IssueId `json:"issueId"`
		}{v.IssueId})
	case BaseCellValueTagNoteRef:
		return MarshalTaggedValue("_tag", v.Tag, struct {
			NoteId NoteId `json:"noteId"`
		}{v.NoteId})
	case BaseCellValueTagAgentRef:
		return MarshalTaggedValue("_tag", v.Tag, struct {
			AgentId string `json:"agentId"`
		}{v.AgentId})
	case BaseCellValueTagAgentRun:
		return MarshalTagged("BaseCellValue", "_tag", v.Tag, v.AgentRun)
	case BaseCellValueTagCompare:
		return MarshalTaggedValue("_tag", v.Tag, struct {
			Shots []ComparePair `json:"shots"`
		}{NonNilSlice(v.Shots)})
	default:
		return nil, fmt.Errorf("BaseCellValue: invalid _tag %q", v.Tag)
	}
}

func (v *BaseCellValue) UnmarshalJSON(data []byte) error {
	tag, err := UnmarshalUnderscoreTag[BaseCellValueTag](data)
	if err != nil {
		return err
	}
	*v = BaseCellValue{Tag: tag}
	switch tag {
	case BaseCellValueTagText:
		var p struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		v.Text = p.Value
	case BaseCellValueTagNumber:
		var p struct {
			Value JsNumber `json:"value"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		v.Number = p.Value
	case BaseCellValueTagBool:
		var p struct {
			Value bool `json:"value"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		v.Bool = p.Value
	case BaseCellValueTagStrings:
		var p struct {
			Items []string `json:"items"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		v.Strings = p.Items
	case BaseCellValueTagProgress:
		return UnmarshalTagged(data, &v.Progress)
	case BaseCellValueTagDateRange:
		return UnmarshalTagged(data, &v.DateRange)
	case BaseCellValueTagIssueRef:
		var p struct {
			IssueId IssueId `json:"issueId"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		v.IssueId = p.IssueId
	case BaseCellValueTagNoteRef:
		var p struct {
			NoteId NoteId `json:"noteId"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		v.NoteId = p.NoteId
	case BaseCellValueTagAgentRef:
		var p struct {
			AgentId string `json:"agentId"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		v.AgentId = p.AgentId
	case BaseCellValueTagAgentRun:
		return UnmarshalTagged(data, &v.AgentRun)
	case BaseCellValueTagCompare:
		var p struct {
			Shots []ComparePair `json:"shots"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		v.Shots = p.Shots
	default:
		return fmt.Errorf("BaseCellValue: invalid _tag %q", tag)
	}
	return nil
}

// BaseRow accepts both "noteId" and alias "pageNoteId" on unmarshal, and always marshals "noteId".
type BaseRow struct {
	ID            string                   `json:"id"`
	Cells         map[string]BaseCellValue `json:"cells"`
	NoteId        NoteId                   `json:"noteId"`
	AnnotationRef *BaseAnnotationRef       `json:"annotationRef,omitempty"`
	CreatedAt     int64                    `json:"createdAt"`
	UpdatedAt     int64                    `json:"updatedAt"`
}

func (r BaseRow) MarshalJSON() ([]byte, error) {
	type alias BaseRow
	r.Cells = NonNilMap(r.Cells)
	return json.Marshal(alias(r))
}

func (r *BaseRow) UnmarshalJSON(data []byte) error {
	type alias BaseRow
	var raw struct {
		alias
		NoteId     *NoteId `json:"noteId"`
		PageNoteId *NoteId `json:"pageNoteId"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	*r = BaseRow(raw.alias)
	if raw.NoteId != nil {
		r.NoteId = *raw.NoteId
	} else if raw.PageNoteId != nil {
		r.NoteId = *raw.PageNoteId
	}
	return nil
}

type BaseFilterRule struct {
	ColumnId string       `json:"columnId"`
	Op       BaseFilterOp `json:"op"`
	Value    *string      `json:"value,omitempty"`
	Values   *[]string    `json:"values,omitempty"`
}

type BaseFilterGroup struct {
	Conjunction BaseFilterConjunction `json:"conjunction"`
	Rules       []BaseFilterRule      `json:"rules"`
	Groups      *[]BaseFilterGroup    `json:"groups,omitempty"`
}

func (g BaseFilterGroup) MarshalJSON() ([]byte, error) {
	type alias BaseFilterGroup
	cp := alias(g)
	cp.Rules = NonNilSlice(cp.Rules)
	return json.Marshal(cp)
}

type BaseSortRule struct {
	ColumnId string `json:"columnId"`
	Desc     bool   `json:"desc"`
}

type BaseSummaryConfig struct {
	ColumnId string        `json:"columnId"`
	Op       BaseSummaryOp `json:"op"`
}

type BaseDecoration struct {
	CoverAsset  *string   `json:"coverAsset,omitempty"`
	CoverFocalY *JsNumber `json:"coverFocalY,omitempty"`
	Icon        *string   `json:"icon,omitempty"`
	Accent      *string   `json:"accent,omitempty"`
	Subtitle    *string   `json:"subtitle,omitempty"`
}

type BaseGalleryAspectRatio string

const (
	BaseGalleryAspectRatioPortrait2x3   BaseGalleryAspectRatio = "2:3"
	BaseGalleryAspectRatioLandscape16x9 BaseGalleryAspectRatio = "16:9"
	BaseGalleryAspectRatioSquare1x1     BaseGalleryAspectRatio = "1:1"
	BaseGalleryAspectRatioAuto          BaseGalleryAspectRatio = "auto"
)

var AllBaseGalleryAspectRatios = []BaseGalleryAspectRatio{
	BaseGalleryAspectRatioPortrait2x3,
	BaseGalleryAspectRatioLandscape16x9,
	BaseGalleryAspectRatioSquare1x1,
	BaseGalleryAspectRatioAuto,
}

func ParseBaseGalleryAspectRatio(s string) (BaseGalleryAspectRatio, bool) {
	return ParseWireEnum(s, AllBaseGalleryAspectRatios)
}

func (r *BaseGalleryAspectRatio) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseGalleryAspectRatio", ParseBaseGalleryAspectRatio, r)
}

type BaseGalleryFit string

const (
	BaseGalleryFitCover   BaseGalleryFit = "cover"
	BaseGalleryFitContain BaseGalleryFit = "contain"
)

var AllBaseGalleryFits = []BaseGalleryFit{
	BaseGalleryFitCover,
	BaseGalleryFitContain,
}

func ParseBaseGalleryFit(s string) (BaseGalleryFit, bool) {
	return ParseWireEnum(s, AllBaseGalleryFits)
}

func (f *BaseGalleryFit) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseGalleryFit", ParseBaseGalleryFit, f)
}

type BaseGalleryCardSize string

const (
	BaseGalleryCardSizeSm BaseGalleryCardSize = "sm"
	BaseGalleryCardSizeMd BaseGalleryCardSize = "md"
	BaseGalleryCardSizeLg BaseGalleryCardSize = "lg"
)

var AllBaseGalleryCardSizes = []BaseGalleryCardSize{
	BaseGalleryCardSizeSm,
	BaseGalleryCardSizeMd,
	BaseGalleryCardSizeLg,
}

func ParseBaseGalleryCardSize(s string) (BaseGalleryCardSize, bool) {
	return ParseWireEnum(s, AllBaseGalleryCardSizes)
}

func (s *BaseGalleryCardSize) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "BaseGalleryCardSize", ParseBaseGalleryCardSize, s)
}

type BaseGalleryConfig struct {
	CoverColumnId  *string                 `json:"coverColumnId,omitempty"`
	AspectRatio    *BaseGalleryAspectRatio `json:"aspectRatio,omitempty"`
	Fit            *BaseGalleryFit         `json:"fit,omitempty"`
	CardSize       *BaseGalleryCardSize    `json:"cardSize,omitempty"`
	VisibleColumns *[]string               `json:"visibleColumns,omitempty"`
	ShowSubtitle   *bool                   `json:"showSubtitle,omitempty"`
}

type BaseViewConfig struct {
	ID              string               `json:"id"`
	Name            string               `json:"name"`
	Kind            BaseViewKind         `json:"kind"`
	GroupBy         *string              `json:"groupBy,omitempty"`
	HiddenColumns   *[]string            `json:"hiddenColumns,omitempty"`
	ColumnOrder     *[]string            `json:"columnOrder,omitempty"`
	HideEmptyGroups *bool                `json:"hideEmptyGroups,omitempty"`
	Filters         *[]BaseFilterRule    `json:"filters,omitempty"`
	FilterGroup     *BaseFilterGroup     `json:"filterGroup,omitempty"`
	Sorts           *[]BaseSortRule      `json:"sorts,omitempty"`
	Summaries       *[]BaseSummaryConfig `json:"summaries,omitempty"`
	Gallery         *BaseGalleryConfig   `json:"gallery,omitempty"`
	Decoration      *BaseDecoration      `json:"decoration,omitempty"`
	RowDensity      *BaseRowDensity      `json:"rowDensity,omitempty"`
	ShowEmptyFields *bool                `json:"showEmptyFields,omitempty"`
}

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

type CanvasGuidanceKind string

const (
	CanvasGuidanceKindFocus     CanvasGuidanceKind = "focus"
	CanvasGuidanceKindHighlight CanvasGuidanceKind = "highlight"
)

var AllCanvasGuidanceKinds = []CanvasGuidanceKind{
	CanvasGuidanceKindFocus,
	CanvasGuidanceKindHighlight,
}

func ParseCanvasGuidanceKind(s string) (CanvasGuidanceKind, bool) {
	return ParseWireEnum(s, AllCanvasGuidanceKinds)
}

func (k *CanvasGuidanceKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CanvasGuidanceKind", ParseCanvasGuidanceKind, k)
}

type ViewportRect struct {
	X    JsNumber  `json:"x"`
	Y    JsNumber  `json:"y"`
	W    JsNumber  `json:"w"`
	H    JsNumber  `json:"h"`
	Zoom *JsNumber `json:"zoom,omitempty"`
}

type CanvasGuidance struct {
	Kind       CanvasGuidanceKind `json:"kind"`
	ElementIds []string           `json:"elementIds"`
	FitAll     *bool              `json:"fitAll,omitempty"`
	Zoom       *JsNumber          `json:"zoom,omitempty"`
	DimOthers  *bool              `json:"dimOthers,omitempty"`
	Clear      *bool              `json:"clear,omitempty"`
}

func (g CanvasGuidance) MarshalJSON() ([]byte, error) {
	type alias CanvasGuidance
	cp := alias(g)
	cp.ElementIds = NonNilSlice(cp.ElementIds)
	return json.Marshal(cp)
}

type NotePresence struct {
	ID          string           `json:"id"`
	Name        string           `json:"name"`
	Color       *string          `json:"color,omitempty"`
	Avatar      *string          `json:"avatar,omitempty"`
	Kind        NotePresenceKind `json:"kind"`
	X           *JsNumber        `json:"x,omitempty"`
	Y           *JsNumber        `json:"y,omitempty"`
	W           *JsNumber        `json:"w,omitempty"`
	H           *JsNumber        `json:"h,omitempty"`
	Status      *string          `json:"status,omitempty"`
	NodeId      *string          `json:"nodeId,omitempty"`
	Offset      *uint32          `json:"offset,omitempty"`
	EndOffset   *uint32          `json:"endOffset,omitempty"`
	Selector    *string          `json:"selector,omitempty"`
	SelectedIds *[]string        `json:"selectedIds,omitempty"`
	Guidance    *CanvasGuidance  `json:"guidance,omitempty"`
	Path        *string          `json:"path,omitempty"`
	Viewport    *ViewportRect    `json:"viewport,omitempty"`
	SessionId   *SessionId       `json:"sessionId,omitempty"`
	UpdatedAt   int64            `json:"updatedAt"`
}

type NotePresenceUpdateRequest struct {
	ID       NoteId        `json:"id"`
	Presence *NotePresence `json:"presence,omitempty"`
	PeerId   *string       `json:"peerId,omitempty"`
}

type NotePresenceFollowRequest struct {
	ID NoteId `json:"id"`
}

type NotePresenceEventTag string

const (
	NotePresenceEventTagSnapshot NotePresenceEventTag = "Snapshot"
	NotePresenceEventTagUpsert   NotePresenceEventTag = "Upsert"
	NotePresenceEventTagRemove   NotePresenceEventTag = "Remove"
)

type NotePresenceEvent struct {
	Tag    NotePresenceEventTag
	Peers  []NotePresence // Snapshot
	Peer   *NotePresence  // Upsert
	PeerId string         // Remove
}

func (e NotePresenceEvent) MarshalJSON() ([]byte, error) {
	switch e.Tag {
	case NotePresenceEventTagSnapshot:
		return MarshalTaggedValue("_tag", e.Tag, struct {
			Peers []NotePresence `json:"peers"`
		}{NonNilSlice(e.Peers)})
	case NotePresenceEventTagUpsert:
		if e.Peer == nil {
			return nil, errors.New("NotePresenceEvent(Upsert): nil Peer")
		}
		return MarshalTaggedValue("_tag", e.Tag, struct {
			Peer NotePresence `json:"peer"`
		}{*e.Peer})
	case NotePresenceEventTagRemove:
		return MarshalTaggedValue("_tag", e.Tag, struct {
			PeerId string `json:"peerId"`
		}{e.PeerId})
	default:
		return nil, fmt.Errorf("NotePresenceEvent: invalid _tag %q", e.Tag)
	}
}

func (e *NotePresenceEvent) UnmarshalJSON(data []byte) error {
	var raw struct {
		Tag    NotePresenceEventTag `json:"_tag"`
		Peers  []NotePresence       `json:"peers"`
		Peer   *NotePresence        `json:"peer"`
		PeerId string               `json:"peerId"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Tag {
	case NotePresenceEventTagSnapshot:
		*e = NotePresenceEvent{Tag: raw.Tag, Peers: raw.Peers}
	case NotePresenceEventTagUpsert:
		peer := NotePresence{}
		if raw.Peer != nil {
			peer = *raw.Peer
		}
		*e = NotePresenceEvent{Tag: raw.Tag, Peer: &peer}
	case NotePresenceEventTagRemove:
		*e = NotePresenceEvent{Tag: raw.Tag, PeerId: raw.PeerId}
	default:
		return fmt.Errorf("NotePresenceEvent: invalid _tag %q", raw.Tag)
	}
	return nil
}

type NoteHistoryEntry struct {
	Frontiers string     `json:"frontiers"`
	Author    string     `json:"author"`
	Agent     *string    `json:"agent,omitempty"`
	SessionId *SessionId `json:"sessionId,omitempty"`
	Turn      *int64     `json:"turn,omitempty"`
	Origin    string     `json:"origin"`
	Summary   *string    `json:"summary,omitempty"`
	At        int64      `json:"at"`
}

type NoteHistoryListRequest struct {
	ID    NoteId `json:"id"`
	Limit *int64 `json:"limit,omitempty"`
}

type NoteHistoryPreviewRequest struct {
	ID        NoteId `json:"id"`
	Frontiers string `json:"frontiers"`
}

type NoteHistoryPreviewResult struct {
	NoteId    NoteId            `json:"noteId"`
	NoteType  NoteType          `json:"noteType"`
	Frontiers string            `json:"frontiers"`
	Entry     *NoteHistoryEntry `json:"entry,omitempty"`
	Files     []NoteFileContent `json:"files"`
}

func (r NoteHistoryPreviewResult) MarshalJSON() ([]byte, error) {
	type alias NoteHistoryPreviewResult
	cp := alias(r)
	cp.Files = NonNilSlice(cp.Files)
	return json.Marshal(cp)
}

type NoteHistoryRestoreRequest struct {
	ID        NoteId  `json:"id"`
	Frontiers string  `json:"frontiers"`
	Note      *string `json:"note,omitempty"`
}

type NoteHistoryForkRequest struct {
	ID        NoteId  `json:"id"`
	Frontiers string  `json:"frontiers"`
	Title     *string `json:"title,omitempty"`
	Channel   *string `json:"channel,omitempty"`
}

type NoteHistoryUndoOriginRequest struct {
	ID     NoteId `json:"id"`
	Origin string `json:"origin"`
}

type NoteHistoryCompactRequest struct {
	ID NoteId `json:"id"`
}

type NoteCollabExportRequest struct {
	ID            NoteId  `json:"id"`
	VersionVector *string `json:"versionVector,omitempty"`
}

type NoteCollabExportResult struct {
	NoteId        NoteId `json:"noteId"`
	Seq           int64  `json:"seq"`
	VersionVector string `json:"versionVector"`
	Frontiers     string `json:"frontiers"`
	Snapshot      bool   `json:"snapshot"`
	Update        string `json:"update"`
}

type NoteCollabImportRequest struct {
	ID                  NoteId  `json:"id"`
	Update              string  `json:"update"`
	ClientVersionVector *string `json:"clientVersionVector,omitempty"`
	Origin              *string `json:"origin,omitempty"`
	Summary             *string `json:"summary,omitempty"`
}

type NoteCollabImportResult struct {
	NoteId         NoteId         `json:"noteId"`
	Seq            int64          `json:"seq"`
	VersionVector  string         `json:"versionVector"`
	Frontiers      string         `json:"frontiers"`
	Files          []NoteFileMeta `json:"files"`
	Deleted        []string       `json:"deleted"`
	ServerUpdate   *string        `json:"serverUpdate,omitempty"`
	ServerSnapshot *bool          `json:"serverSnapshot,omitempty"`
}

func (r NoteCollabImportResult) MarshalJSON() ([]byte, error) {
	type alias NoteCollabImportResult
	cp := alias(r)
	cp.Files = NonNilSlice(cp.Files)
	cp.Deleted = NonNilSlice(cp.Deleted)
	return json.Marshal(cp)
}

// ============================================================================
// Page Tree & Unified Cross-System Entity Links
// ============================================================================

type EntityKind string

const (
	EntityKindChannel EntityKind = "channel"
	EntityKindMessage EntityKind = "message"
	EntityKindIssue   EntityKind = "issue"
	EntityKindProject EntityKind = "project"
	EntityKindNote    EntityKind = "note"
	EntityKindSession EntityKind = "session"
	EntityKindPull    EntityKind = "pull"
)

var AllEntityKinds = []EntityKind{
	EntityKindChannel,
	EntityKindMessage,
	EntityKindIssue,
	EntityKindProject,
	EntityKindNote,
	EntityKindSession,
	EntityKindPull,
}

func ParseEntityKind(s string) (EntityKind, bool) {
	return ParseWireEnum(s, AllEntityKinds)
}

func (k *EntityKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "EntityKind", ParseEntityKind, k)
}

type RelationKind string

const (
	RelationKindLink           RelationKind = "link"
	RelationKindEmbed          RelationKind = "embed"
	RelationKindMentions       RelationKind = "mentions"
	RelationKindPrimaryThread  RelationKind = "primary_thread"
	RelationKindDiscusses      RelationKind = "discusses"
	RelationKindPrimaryProject RelationKind = "primary_project"
	RelationKindInProject      RelationKind = "in_project"
	RelationKindRelated        RelationKind = "related"
	RelationKindDuplicate      RelationKind = "duplicate"
)

var AllRelationKinds = []RelationKind{
	RelationKindLink,
	RelationKindEmbed,
	RelationKindMentions,
	RelationKindPrimaryThread,
	RelationKindDiscusses,
	RelationKindPrimaryProject,
	RelationKindInProject,
	RelationKindRelated,
	RelationKindDuplicate,
}

func ParseRelationKind(s string) (RelationKind, bool) {
	return ParseWireEnum(s, AllRelationKinds)
}

func (k *RelationKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "RelationKind", ParseRelationKind, k)
}

func (k RelationKind) IsSystemSlot() bool {
	return k == RelationKindPrimaryThread || k == RelationKindPrimaryProject
}

func (k RelationKind) IsPrimarySlot() bool {
	return k == RelationKindPrimaryThread || k == RelationKindPrimaryProject
}

func (k RelationKind) IsSymmetric() bool {
	return k == RelationKindRelated
}

type LinkOrigin string

const (
	LinkOriginParsed   LinkOrigin = "parsed"
	LinkOriginExplicit LinkOrigin = "explicit"
	LinkOriginAgent    LinkOrigin = "agent"
)

var AllLinkOrigins = []LinkOrigin{
	LinkOriginParsed,
	LinkOriginExplicit,
	LinkOriginAgent,
}

func ParseLinkOrigin(s string) (LinkOrigin, bool) {
	return ParseWireEnum(s, AllLinkOrigins)
}

func (o *LinkOrigin) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "LinkOrigin", ParseLinkOrigin, o)
}

// EntityRef is an internally tagged entity reference: { "kind": "<EntityKind>", "id": "<string>" }.
type EntityRef struct {
	Kind EntityKind `json:"kind"`
	ID   string     `json:"id"`
}

func EntityRefFromParts(kind EntityKind, id string) EntityRef {
	return EntityRef{Kind: kind, ID: id}
}

func (r EntityRef) EntityKind() EntityKind { return r.Kind }

func (r EntityRef) MarshalJSON() ([]byte, error) {
	if _, ok := ParseEntityKind(string(r.Kind)); !ok {
		return nil, fmt.Errorf("EntityRef: invalid kind %q", r.Kind)
	}
	return json.Marshal(struct {
		Kind EntityKind `json:"kind"`
		ID   string     `json:"id"`
	}{Kind: r.Kind, ID: r.ID})
}

func (r *EntityRef) UnmarshalJSON(data []byte) error {
	var raw struct {
		Kind EntityKind `json:"kind"`
		ID   string     `json:"id"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if _, ok := ParseEntityKind(string(raw.Kind)); !ok {
		return fmt.Errorf("EntityRef: invalid kind %q", raw.Kind)
	}
	*r = EntityRef{Kind: raw.Kind, ID: raw.ID}
	return nil
}

type NoteLinkRef struct {
	Kind     EntityKind   `json:"kind"`
	ID       string       `json:"id"`
	Relation RelationKind `json:"relation"`
	Title    *string      `json:"title,omitempty"`
}

type WikiSegmentKind string

const (
	WikiSegmentKindText WikiSegmentKind = "text"
	WikiSegmentKindWiki WikiSegmentKind = "wiki"
)

type WikiSegmentWiki struct {
	Raw    string       `json:"raw"`
	Target string       `json:"target"`
	Alias  *string      `json:"alias,omitempty"`
	Embed  bool         `json:"embed"`
	Link   *NoteLinkRef `json:"link,omitempty"`
}

// WikiSegment is internally tagged by "kind" (text | wiki).
type WikiSegment struct {
	Kind WikiSegmentKind
	Text string
	Wiki *WikiSegmentWiki
}

func (s WikiSegment) MarshalJSON() ([]byte, error) {
	switch s.Kind {
	case WikiSegmentKindText:
		return MarshalTaggedValue("kind", s.Kind, struct {
			Text string `json:"text"`
		}{s.Text})
	case WikiSegmentKindWiki:
		return MarshalTagged("WikiSegment", "kind", s.Kind, s.Wiki)
	default:
		return nil, fmt.Errorf("WikiSegment: invalid kind %q", s.Kind)
	}
}

func (s *WikiSegment) UnmarshalJSON(data []byte) error {
	kind, err := UnmarshalKindTag[WikiSegmentKind](data)
	if err != nil {
		return err
	}
	*s = WikiSegment{Kind: kind}
	switch kind {
	case WikiSegmentKindText:
		var v struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		s.Text = v.Text
		return nil
	case WikiSegmentKindWiki:
		return UnmarshalTagged(data, &s.Wiki)
	default:
		return fmt.Errorf("WikiSegment: invalid kind %q", kind)
	}
}

type NoteTreeMoveRequest struct {
	ID        NoteId  `json:"id"`
	ParentId  *NoteId `json:"parentId,omitempty"`
	SortOrder int64   `json:"sortOrder"`
}

type EntityLink struct {
	ID         string       `json:"id"`
	SourceKind EntityKind   `json:"sourceKind"`
	SourceId   string       `json:"sourceId"`
	Kind       RelationKind `json:"kind"`
	TargetKind EntityKind   `json:"targetKind"`
	TargetId   string       `json:"targetId"`
	Origin     LinkOrigin   `json:"origin"`
	Reason     *string      `json:"reason,omitempty"`
	CreatedBy  string       `json:"createdBy"`
	Title      *string      `json:"title,omitempty"`
	NoteType   *NoteType    `json:"noteType,omitempty"`
	CreatedAt  int64        `json:"createdAt"`
}

type EntityLinkListRequest struct {
	EntityKind EntityKind    `json:"entityKind"`
	EntityId   string        `json:"entityId"`
	Kind       *RelationKind `json:"kind,omitempty"`
	Origin     *LinkOrigin   `json:"origin,omitempty"`
}

type EntityLinkListResult struct {
	Outgoing  []EntityLink `json:"outgoing"`
	Backlinks []EntityLink `json:"backlinks"`
}

func (r EntityLinkListResult) MarshalJSON() ([]byte, error) {
	type alias EntityLinkListResult
	r.Outgoing = NonNilSlice(r.Outgoing)
	r.Backlinks = NonNilSlice(r.Backlinks)
	return json.Marshal(alias(r))
}

type EntityLinkUpsertRequest struct {
	Source EntityRef    `json:"source"`
	Kind   RelationKind `json:"kind"`
	Target EntityRef    `json:"target"`
	Origin *LinkOrigin  `json:"origin,omitempty"`
	Reason *string      `json:"reason,omitempty"`
}

type EntityLinkDeleteRequest struct {
	Source EntityRef    `json:"source"`
	Kind   RelationKind `json:"kind"`
	Target EntityRef    `json:"target"`
}

// ============================================================================
// Non-Destructive Image Annotation Layer & Review Checklist Linkage
// ============================================================================

type MediaAnnotationKind string

const (
	MediaAnnotationKindPin     MediaAnnotationKind = "pin"
	MediaAnnotationKindRect    MediaAnnotationKind = "rect"
	MediaAnnotationKindArrow   MediaAnnotationKind = "arrow"
	MediaAnnotationKindCallout MediaAnnotationKind = "callout"
)

var AllMediaAnnotationKinds = []MediaAnnotationKind{
	MediaAnnotationKindPin,
	MediaAnnotationKindRect,
	MediaAnnotationKindArrow,
	MediaAnnotationKindCallout,
}

func ParseMediaAnnotationKind(s string) (MediaAnnotationKind, bool) {
	return ParseWireEnum(s, AllMediaAnnotationKinds)
}

func (k *MediaAnnotationKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaAnnotationKind", ParseMediaAnnotationKind, k)
}

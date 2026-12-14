package protocol

import (
	"encoding/json"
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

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
	switch BaseColumnKind(s) {
	case BaseColumnKindText, BaseColumnKindNumber, BaseColumnKindSelect, BaseColumnKindMultiSelect,
		BaseColumnKindDate, BaseColumnKindCheckbox, BaseColumnKindMedia, BaseColumnKindIssueRef,
		BaseColumnKindAgentRef, BaseColumnKindAgentAction, BaseColumnKindNoteRef, BaseColumnKindFormula,
		BaseColumnKindRating, BaseColumnKindProgress, BaseColumnKindUrl, BaseColumnKindCompare:
		return BaseColumnKind(s), true
	default:
		return "", false
	}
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
	switch BaseViewKind(s) {
	case BaseViewKindTable, BaseViewKindBoard, BaseViewKindGallery, BaseViewKindTimeline:
		return BaseViewKind(s), true
	default:
		return "", false
	}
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
	switch BaseRowDensity(s) {
	case BaseRowDensityCompact, BaseRowDensityDefault, BaseRowDensityComfortable:
		return BaseRowDensity(s), true
	default:
		return "", false
	}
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
	switch BaseSummaryOp(s) {
	case BaseSummaryOpCount, BaseSummaryOpCountEmpty, BaseSummaryOpCountFilled, BaseSummaryOpPercentFilled,
		BaseSummaryOpUnique, BaseSummaryOpSum, BaseSummaryOpAvg, BaseSummaryOpMin, BaseSummaryOpMax:
		return BaseSummaryOp(s), true
	default:
		return "", false
	}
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
	switch BaseFilterOp(s) {
	case BaseFilterOpEq, BaseFilterOpNeq, BaseFilterOpContains, BaseFilterOpNotContains,
		BaseFilterOpStartsWith, BaseFilterOpGt, BaseFilterOpGte, BaseFilterOpLt,
		BaseFilterOpLte, BaseFilterOpIsAnyOf, BaseFilterOpIsNoneOf, BaseFilterOpBefore,
		BaseFilterOpAfter, BaseFilterOpIsBetween, BaseFilterOpNotEmpty, BaseFilterOpEmpty:
		return BaseFilterOp(s), true
	default:
		return "", false
	}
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
	switch BaseFilterConjunction(s) {
	case BaseFilterConjunctionAnd, BaseFilterConjunctionOr:
		return BaseFilterConjunction(s), true
	default:
		return "", false
	}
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
		return json.Marshal(struct {
			Tag   BaseCellValueTag `json:"_tag"`
			Value string           `json:"value"`
		}{Tag: v.Tag, Value: v.Text})
	case BaseCellValueTagNumber:
		return json.Marshal(struct {
			Tag   BaseCellValueTag `json:"_tag"`
			Value JsNumber         `json:"value"`
		}{Tag: v.Tag, Value: v.Number})
	case BaseCellValueTagBool:
		return json.Marshal(struct {
			Tag   BaseCellValueTag `json:"_tag"`
			Value bool             `json:"value"`
		}{Tag: v.Tag, Value: v.Bool})
	case BaseCellValueTagStrings:
		return json.Marshal(struct {
			Tag   BaseCellValueTag `json:"_tag"`
			Items []string         `json:"items"`
		}{Tag: v.Tag, Items: NonNilSlice(v.Strings)})
	case BaseCellValueTagProgress:
		if v.Progress == nil {
			return nil, fmt.Errorf("BaseCellValue(progress): nil payload")
		}
		return json.Marshal(struct {
			Tag     BaseCellValueTag `json:"_tag"`
			Current JsNumber         `json:"current"`
			Total   *JsNumber        `json:"total,omitempty"`
		}{Tag: v.Tag, Current: v.Progress.Current, Total: v.Progress.Total})
	case BaseCellValueTagDateRange:
		if v.DateRange == nil {
			return nil, fmt.Errorf("BaseCellValue(dateRange): nil payload")
		}
		return json.Marshal(struct {
			Tag   BaseCellValueTag `json:"_tag"`
			Start string           `json:"start"`
			End   *string          `json:"end,omitempty"`
		}{Tag: v.Tag, Start: v.DateRange.Start, End: v.DateRange.End})
	case BaseCellValueTagIssueRef:
		return json.Marshal(struct {
			Tag     BaseCellValueTag `json:"_tag"`
			IssueId IssueId          `json:"issueId"`
		}{Tag: v.Tag, IssueId: v.IssueId})
	case BaseCellValueTagNoteRef:
		return json.Marshal(struct {
			Tag    BaseCellValueTag `json:"_tag"`
			NoteId NoteId           `json:"noteId"`
		}{Tag: v.Tag, NoteId: v.NoteId})
	case BaseCellValueTagAgentRef:
		return json.Marshal(struct {
			Tag     BaseCellValueTag `json:"_tag"`
			AgentId string           `json:"agentId"`
		}{Tag: v.Tag, AgentId: v.AgentId})
	case BaseCellValueTagAgentRun:
		if v.AgentRun == nil {
			return nil, fmt.Errorf("BaseCellValue(agentRun): nil payload")
		}
		return json.Marshal(struct {
			Tag            BaseCellValueTag `json:"_tag"`
			Status         string           `json:"status"`
			Summary        *string          `json:"summary,omitempty"`
			SessionId      *SessionId       `json:"sessionId,omitempty"`
			SpawnedIssueId *IssueId         `json:"spawnedIssueId,omitempty"`
			UpdatedAt      int64            `json:"updatedAt"`
		}{
			Tag:            v.Tag,
			Status:         v.AgentRun.Status,
			Summary:        v.AgentRun.Summary,
			SessionId:      v.AgentRun.SessionId,
			SpawnedIssueId: v.AgentRun.SpawnedIssueId,
			UpdatedAt:      v.AgentRun.UpdatedAt,
		})
	case BaseCellValueTagCompare:
		return json.Marshal(struct {
			Tag   BaseCellValueTag `json:"_tag"`
			Shots []ComparePair    `json:"shots"`
		}{Tag: v.Tag, Shots: NonNilSlice(v.Shots)})
	default:
		return nil, fmt.Errorf("BaseCellValue: invalid _tag %q", v.Tag)
	}
}

func (v *BaseCellValue) UnmarshalJSON(data []byte) error {
	var tag struct {
		Tag BaseCellValueTag `json:"_tag"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Tag {
	case BaseCellValueTagText:
		var p struct {
			Value string `json:"value"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, Text: p.Value}
		return nil
	case BaseCellValueTagNumber:
		var p struct {
			Value JsNumber `json:"value"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, Number: p.Value}
		return nil
	case BaseCellValueTagBool:
		var p struct {
			Value bool `json:"value"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, Bool: p.Value}
		return nil
	case BaseCellValueTagStrings:
		var p struct {
			Items []string `json:"items"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, Strings: p.Items}
		return nil
	case BaseCellValueTagProgress:
		var p BaseCellProgress
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, Progress: &p}
		return nil
	case BaseCellValueTagDateRange:
		var p BaseCellDateRange
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, DateRange: &p}
		return nil
	case BaseCellValueTagIssueRef:
		var p struct {
			IssueId IssueId `json:"issueId"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, IssueId: p.IssueId}
		return nil
	case BaseCellValueTagNoteRef:
		var p struct {
			NoteId NoteId `json:"noteId"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, NoteId: p.NoteId}
		return nil
	case BaseCellValueTagAgentRef:
		var p struct {
			AgentId string `json:"agentId"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, AgentId: p.AgentId}
		return nil
	case BaseCellValueTagAgentRun:
		var p BaseCellAgentRun
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, AgentRun: &p}
		return nil
	case BaseCellValueTagCompare:
		var p struct {
			Shots []ComparePair `json:"shots"`
		}
		if err := json.Unmarshal(data, &p); err != nil {
			return err
		}
		*v = BaseCellValue{Tag: tag.Tag, Shots: p.Shots}
		return nil
	default:
		return fmt.Errorf("BaseCellValue: invalid _tag %q", tag.Tag)
	}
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
	return json.Marshal(struct {
		ID            string                   `json:"id"`
		Cells         map[string]BaseCellValue `json:"cells"`
		NoteId        NoteId                   `json:"noteId"`
		AnnotationRef *BaseAnnotationRef       `json:"annotationRef,omitempty"`
		CreatedAt     int64                    `json:"createdAt"`
		UpdatedAt     int64                    `json:"updatedAt"`
	}{
		ID:            r.ID,
		Cells:         NonNilMap(r.Cells),
		NoteId:        r.NoteId,
		AnnotationRef: r.AnnotationRef,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
	})
}

func (r *BaseRow) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID            string                   `json:"id"`
		Cells         map[string]BaseCellValue `json:"cells"`
		NoteId        *NoteId                  `json:"noteId"`
		PageNoteId    *NoteId                  `json:"pageNoteId"`
		AnnotationRef *BaseAnnotationRef       `json:"annotationRef,omitempty"`
		CreatedAt     int64                    `json:"createdAt"`
		UpdatedAt     int64                    `json:"updatedAt"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	noteID := ""
	if raw.NoteId != nil {
		noteID = *raw.NoteId
	} else if raw.PageNoteId != nil {
		noteID = *raw.PageNoteId
	}
	*r = BaseRow{
		ID:            raw.ID,
		Cells:         raw.Cells,
		NoteId:        noteID,
		AnnotationRef: raw.AnnotationRef,
		CreatedAt:     raw.CreatedAt,
		UpdatedAt:     raw.UpdatedAt,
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
	switch BaseGalleryAspectRatio(s) {
	case BaseGalleryAspectRatioPortrait2x3, BaseGalleryAspectRatioLandscape16x9, BaseGalleryAspectRatioSquare1x1, BaseGalleryAspectRatioAuto:
		return BaseGalleryAspectRatio(s), true
	default:
		return "", false
	}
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
	switch BaseGalleryFit(s) {
	case BaseGalleryFitCover, BaseGalleryFitContain:
		return BaseGalleryFit(s), true
	default:
		return "", false
	}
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
	switch BaseGalleryCardSize(s) {
	case BaseGalleryCardSizeSm, BaseGalleryCardSizeMd, BaseGalleryCardSizeLg:
		return BaseGalleryCardSize(s), true
	default:
		return "", false
	}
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

type BaseDateBounds struct {
	IsRange bool    `json:"isRange"`
	Start   *string `json:"start,omitempty"`
	End     *string `json:"end,omitempty"`
}

type BaseRatingRange struct {
	Min JsNumber `json:"min"`
	Max JsNumber `json:"max"`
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
	switch BaseTemplateKind(s) {
	case BaseTemplateKindBlank,
		BaseTemplateKindBookShelf,
		BaseTemplateKindGameLibrary,
		BaseTemplateKindAcceptance,
		BaseTemplateKindUiReview,
		BaseTemplateKindWatchlist:
		return BaseTemplateKind(s), true
	default:
		return "", false
	}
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
	switch BaseMutateOp(s) {
	case BaseMutateOpAdd, BaseMutateOpUpdate, BaseMutateOpDelete, BaseMutateOpReorder, BaseMutateOpUpsert:
		return BaseMutateOp(s), true
	default:
		return "", false
	}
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

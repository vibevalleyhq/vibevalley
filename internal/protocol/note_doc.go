package protocol

import (
	"encoding/json"
	"strings"
)

type ChartKind string

const (
	ChartKindBar  ChartKind = "bar"
	ChartKindLine ChartKind = "line"
	ChartKindArea ChartKind = "area"
)

var AllChartKinds = []ChartKind{
	ChartKindBar,
	ChartKindLine,
	ChartKindArea,
}

func ParseChartKind(s string) (ChartKind, bool) {
	return ParseWireEnum(s, AllChartKinds)
}

func (k *ChartKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ChartKind", ParseChartKind, k)
}

type ColumnAlign string

const (
	ColumnAlignLeft   ColumnAlign = "left"
	ColumnAlignCenter ColumnAlign = "center"
	ColumnAlignRight  ColumnAlign = "right"
)

var AllColumnAligns = []ColumnAlign{
	ColumnAlignLeft,
	ColumnAlignCenter,
	ColumnAlignRight,
}

func ParseColumnAlign(s string) (ColumnAlign, bool) {
	return ParseWireEnum(s, AllColumnAligns)
}

func (a *ColumnAlign) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "ColumnAlign", ParseColumnAlign, a)
}

type MediaKind string

const (
	MediaKindImage MediaKind = "image"
	MediaKindAudio MediaKind = "audio"
	MediaKindVideo MediaKind = "video"
)

var AllMediaKinds = []MediaKind{
	MediaKindImage,
	MediaKindAudio,
	MediaKindVideo,
}

func ParseMediaKind(s string) (MediaKind, bool) {
	return ParseWireEnum(s, AllMediaKinds)
}

func (k *MediaKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaKind", ParseMediaKind, k)
}

// DocVocabularyMarkdown returns the closed vocabularies of doc block fields as a Markdown table.
func DocVocabularyMarkdown() string {
	var b strings.Builder
	b.WriteString("| Field | Allowed values |\n|---|---|\n")
	writeRow := func(field string, values []string) {
		b.WriteString("| ")
		b.WriteString(field)
		b.WriteString(" | ")
		for i, v := range values {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteByte('`')
			b.WriteString(v)
			b.WriteByte('`')
		}
		b.WriteString(" |\n")
	}
	toStrings := func(in []CalloutTone) []string {
		out := make([]string, len(in))
		for i, v := range in {
			out[i] = string(v)
		}
		return out
	}
	writeRow("`callout.tone`", toStrings(AllCalloutTones))
	kpiVals := make([]string, len(AllKpiTones))
	for i, v := range AllKpiTones {
		kpiVals[i] = string(v)
	}
	writeRow("`kpi.items[].tone`", kpiVals)
	chartVals := make([]string, len(AllChartKinds))
	for i, v := range AllChartKinds {
		chartVals[i] = string(v)
	}
	writeRow("`chart.kind`", chartVals)
	alignVals := make([]string, len(AllColumnAligns))
	for i, v := range AllColumnAligns {
		alignVals[i] = string(v)
	}
	writeRow("`table.alignments[]`", alignVals)
	mediaVals := make([]string, len(AllMediaKinds))
	for i, v := range AllMediaKinds {
		mediaVals[i] = string(v)
	}
	writeRow("`media.mediaKind`", mediaVals)
	issueVals := make([]string, len(AllIssueStatuses))
	for i, v := range AllIssueStatuses {
		issueVals[i] = string(v)
	}
	writeRow("`issueList.status`", issueVals)
	return b.String()
}

type DocKpiItem struct {
	Label string   `json:"label"`
	Value string   `json:"value"`
	Delta *string  `json:"delta,omitempty"`
	Tone  *KpiTone `json:"tone,omitempty"`
}

type DocChartSeries struct {
	Name string     `json:"name"`
	Data []JsNumber `json:"data"`
}

func (s DocChartSeries) MarshalJSON() ([]byte, error) {
	type alias DocChartSeries
	s.Data = NonNilSlice(s.Data)
	return json.Marshal(alias(s))
}

type BlockKindType string

const (
	BlockKindTypeProse       BlockKindType = "prose"
	BlockKindTypeHeading     BlockKindType = "heading"
	BlockKindTypeBulleted    BlockKindType = "bulleted"
	BlockKindTypeNumbered    BlockKindType = "numbered"
	BlockKindTypeTodo        BlockKindType = "todo"
	BlockKindTypeCallout     BlockKindType = "callout"
	BlockKindTypeCode        BlockKindType = "code"
	BlockKindTypeKpi         BlockKindType = "kpi"
	BlockKindTypeChart       BlockKindType = "chart"
	BlockKindTypeDiagram     BlockKindType = "diagram"
	BlockKindTypeCompare     BlockKindType = "compare"
	BlockKindTypeMedia       BlockKindType = "media"
	BlockKindTypePreview     BlockKindType = "preview"
	BlockKindTypeBaseEmbed   BlockKindType = "baseEmbed"
	BlockKindTypeIssueCard   BlockKindType = "issueCard"
	BlockKindTypeIssueList   BlockKindType = "issueList"
	BlockKindTypeColumns     BlockKindType = "columns"
	BlockKindTypeColumn      BlockKindType = "column"
	BlockKindTypePageBreak   BlockKindType = "pageBreak"
	BlockKindTypeDivider     BlockKindType = "divider"
	BlockKindTypeQuote       BlockKindType = "quote"
	BlockKindTypeToggle      BlockKindType = "toggle"
	BlockKindTypeTable       BlockKindType = "table"
	BlockKindTypeBookmark    BlockKindType = "bookmark"
	BlockKindTypeToc         BlockKindType = "toc"
	BlockKindTypeMath        BlockKindType = "math"
	BlockKindTypeSvgArtifact BlockKindType = "svgArtifact"
	BlockKindTypeEmbed       BlockKindType = "embed"
	BlockKindTypeMotionScene BlockKindType = "motionScene"
	BlockKindTypeWidget      BlockKindType = "widget"
)

type BlockText struct {
	Text string `json:"text"`
}

type BlockHeading struct {
	Level uint8  `json:"level"`
	Text  string `json:"text"`
}

type BlockTodo struct {
	Checked bool   `json:"checked"`
	Text    string `json:"text"`
}

type BlockCallout struct {
	Tone  CalloutTone `json:"tone"`
	Title *string     `json:"title,omitempty"`
	Text  string      `json:"text"`
}

type BlockCode struct {
	Language *string `json:"language,omitempty"`
	Code     string  `json:"code"`
}

type BlockKpi struct {
	Items []DocKpiItem `json:"items"`
}

func (b BlockKpi) MarshalJSON() ([]byte, error) {
	type alias BlockKpi
	b.Items = NonNilSlice(b.Items)
	return json.Marshal(alias(b))
}

type BlockChart struct {
	Title  *string          `json:"title,omitempty"`
	Kind   ChartKind        `json:"kind"`
	Labels []string         `json:"labels"`
	Series []DocChartSeries `json:"series"`
}

func (b BlockChart) MarshalJSON() ([]byte, error) {
	type alias BlockChart
	b.Labels = NonNilSlice(b.Labels)
	b.Series = NonNilSlice(b.Series)
	return json.Marshal(alias(b))
}

type BlockDiagram struct {
	Title  *string `json:"title,omitempty"`
	Source string  `json:"source"`
}

type BlockCompare struct {
	Title       *string            `json:"title,omitempty"`
	BeforeLabel string             `json:"beforeLabel"`
	AfterLabel  string             `json:"afterLabel"`
	BeforeAsset string             `json:"beforeAsset"`
	AfterAsset  string             `json:"afterAsset"`
	Annotations *[]MediaAnnotation `json:"annotations,omitempty"`
}

type BlockMedia struct {
	MediaKind   MediaKind          `json:"mediaKind"`
	Src         string             `json:"src"`
	Caption     *string            `json:"caption,omitempty"`
	Annotations *[]MediaAnnotation `json:"annotations,omitempty"`
}

type BlockPreview struct {
	Entry  string  `json:"entry"`
	Height *uint32 `json:"height,omitempty"`
	Title  *string `json:"title,omitempty"`
}

type BlockBaseEmbed struct {
	NoteId  NoteId  `json:"noteId"`
	SheetId *string `json:"sheetId,omitempty"`
	ViewId  *string `json:"viewId,omitempty"`
}

type BlockIssueCard struct {
	IssueId IssueId `json:"issueId"`
}

type BlockIssueList struct {
	Repo   *string      `json:"repo,omitempty"`
	Status *IssueStatus `json:"status,omitempty"`
	Tag    *string      `json:"tag,omitempty"`
	Limit  *uint32      `json:"limit,omitempty"`
}

type BlockColumn struct {
	WidthRatio *JsNumber `json:"widthRatio,omitempty"`
}

type BlockPageBreak struct {
	Title        *string `json:"title,omitempty"`
	SpeakerNotes *string `json:"speakerNotes,omitempty"`
}

type BlockQuote struct {
	Text        string  `json:"text"`
	Attribution *string `json:"attribution,omitempty"`
}

type BlockToggle struct {
	Title string `json:"title"`
}

type BlockTable struct {
	Headers      []string       `json:"headers"`
	Rows         [][]string     `json:"rows"`
	Alignments   *[]ColumnAlign `json:"alignments,omitempty"`
	ColumnWidths *[]uint32      `json:"columnWidths,omitempty"`
	RowHeights   *[]uint32      `json:"rowHeights,omitempty"`
}

func (b BlockTable) MarshalJSON() ([]byte, error) {
	type alias BlockTable
	b.Headers = NonNilSlice(b.Headers)
	rows := NonNilSlice(b.Rows)
	normRows := make([][]string, len(rows))
	for i, r := range rows {
		normRows[i] = NonNilSlice(r)
	}
	b.Rows = normRows
	return json.Marshal(alias(b))
}

type BlockBookmark struct {
	Url         string  `json:"url"`
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
}

type BlockToc struct {
	MaxLevel *uint8 `json:"maxLevel,omitempty"`
}

type BlockMath struct {
	Expression string `json:"expression"`
	Display    *bool  `json:"display,omitempty"`
}

type BlockSvgArtifact struct {
	Title       *string              `json:"title,omitempty"`
	SvgMarkup   string               `json:"svgMarkup"`
	Steps       *[]SvgArtifactStep   `json:"steps,omitempty"`
	Annotations *[]SvgNodeAnnotation `json:"annotations,omitempty"`
	WidgetSpec  *string              `json:"widgetSpec,omitempty"`
}

type BlockEmbed struct {
	Url     string            `json:"url"`
	Mode    *EmbedDisplayMode `json:"mode,omitempty"`
	Meta    *EmbedMeta        `json:"meta,omitempty"`
	Caption *string           `json:"caption,omitempty"`
}

type BlockMotionScene struct {
	Title          *string   `json:"title,omitempty"`
	Source         string    `json:"source"`
	DurationSecs   *JsNumber `json:"durationSecs,omitempty"`
	PosterTimeSecs *JsNumber `json:"posterTimeSecs,omitempty"`
	Height         *uint32   `json:"height,omitempty"`
	Autoplay       *bool     `json:"autoplay,omitempty"`
	LoopPlayback   *bool     `json:"loopPlayback,omitempty"`
}

type BlockWidget struct {
	WidgetId string                      `json:"widgetId"`
	Title    *string                     `json:"title,omitempty"`
	Source   *string                     `json:"source,omitempty"`
	Props    *map[string]json.RawMessage `json:"props,omitempty"`
	StateKey *string                     `json:"stateKey,omitempty"`
	Height   *uint32                     `json:"height,omitempty"`
}

// BlockKind is internally tagged by "type" (30 doc block variants).
type BlockKind struct {
	Type        BlockKindType
	Prose       *BlockText
	Heading     *BlockHeading
	Bulleted    *BlockText
	Numbered    *BlockText
	Todo        *BlockTodo
	Callout     *BlockCallout
	Code        *BlockCode
	Kpi         *BlockKpi
	Chart       *BlockChart
	Diagram     *BlockDiagram
	Compare     *BlockCompare
	Media       *BlockMedia
	Preview     *BlockPreview
	BaseEmbed   *BlockBaseEmbed
	IssueCard   *BlockIssueCard
	IssueList   *BlockIssueList
	Column      *BlockColumn
	PageBreak   *BlockPageBreak
	Quote       *BlockQuote
	Toggle      *BlockToggle
	Table       *BlockTable
	Bookmark    *BlockBookmark
	Toc         *BlockToc
	Math        *BlockMath
	SvgArtifact *BlockSvgArtifact
	Embed       *BlockEmbed
	MotionScene *BlockMotionScene
	Widget      *BlockWidget
}

// PrimaryText returns the primary editable text field for single-text BlockKinds.
func (k BlockKind) PrimaryText() (string, bool) {
	switch k.Type {
	case BlockKindTypeProse:
		if k.Prose != nil {
			return k.Prose.Text, true
		}
	case BlockKindTypeHeading:
		if k.Heading != nil {
			return k.Heading.Text, true
		}
	case BlockKindTypeBulleted:
		if k.Bulleted != nil {
			return k.Bulleted.Text, true
		}
	case BlockKindTypeNumbered:
		if k.Numbered != nil {
			return k.Numbered.Text, true
		}
	case BlockKindTypeTodo:
		if k.Todo != nil {
			return k.Todo.Text, true
		}
	case BlockKindTypeQuote:
		if k.Quote != nil {
			return k.Quote.Text, true
		}
	case BlockKindTypeCallout:
		if k.Callout != nil {
			return k.Callout.Text, true
		}
	case BlockKindTypeToggle:
		if k.Toggle != nil {
			return k.Toggle.Title, true
		}
	case BlockKindTypeCode:
		if k.Code != nil {
			return k.Code.Code, true
		}
	case BlockKindTypeMath:
		if k.Math != nil {
			return k.Math.Expression, true
		}
	case BlockKindTypeDiagram:
		if k.Diagram != nil {
			return k.Diagram.Source, true
		}
	}
	return "", false
}

// PrimaryTextKey returns the JSON field holding a block's primary text.
func (k BlockKind) PrimaryTextKey() (string, bool) {
	if _, ok := k.PrimaryText(); !ok {
		return "", false
	}
	return PrimaryTextKeyForType(string(k.Type))
}

// PrimaryTextKeyForType returns the primary text JSON key for a block's wire type name.
func PrimaryTextKeyForType(blockType string) (string, bool) {
	switch blockType {
	case "prose", "heading", "bulleted", "numbered", "todo", "quote", "callout":
		return "text", true
	case "toggle":
		return "title", true
	case "code":
		return "code", true
	case "math":
		return "expression", true
	case "diagram":
		return "source", true
	default:
		return "", false
	}
}

// PrimaryTextPtr returns a mutable pointer to the primary editable text field for single-text BlockKinds.
func (k *BlockKind) PrimaryTextPtr() *string {
	switch k.Type {
	case BlockKindTypeProse:
		if k.Prose != nil {
			return &k.Prose.Text
		}
	case BlockKindTypeHeading:
		if k.Heading != nil {
			return &k.Heading.Text
		}
	case BlockKindTypeBulleted:
		if k.Bulleted != nil {
			return &k.Bulleted.Text
		}
	case BlockKindTypeNumbered:
		if k.Numbered != nil {
			return &k.Numbered.Text
		}
	case BlockKindTypeTodo:
		if k.Todo != nil {
			return &k.Todo.Text
		}
	case BlockKindTypeQuote:
		if k.Quote != nil {
			return &k.Quote.Text
		}
	case BlockKindTypeCallout:
		if k.Callout != nil {
			return &k.Callout.Text
		}
	case BlockKindTypeToggle:
		if k.Toggle != nil {
			return &k.Toggle.Title
		}
	case BlockKindTypeCode:
		if k.Code != nil {
			return &k.Code.Code
		}
	case BlockKindTypeMath:
		if k.Math != nil {
			return &k.Math.Expression
		}
	case BlockKindTypeDiagram:
		if k.Diagram != nil {
			return &k.Diagram.Source
		}
	}
	return nil
}

// DocBlock flattens Kind into the same JSON object as id, collapsed, and children.
type DocBlock struct {
	ID        string      `json:"id"`
	Kind      BlockKind   `json:"-"`
	Collapsed *bool       `json:"collapsed,omitempty"`
	Children  *[]DocBlock `json:"children,omitempty"`
}

func (b DocBlock) MarshalJSON() ([]byte, error) {
	headBytes, err := json.Marshal(struct {
		ID        string      `json:"id"`
		Collapsed *bool       `json:"collapsed,omitempty"`
		Children  *[]DocBlock `json:"children,omitempty"`
	}{ID: b.ID, Collapsed: b.Collapsed, Children: b.Children})
	if err != nil {
		return nil, err
	}
	kindBytes, err := json.Marshal(b.Kind)
	if err != nil {
		return nil, err
	}
	return mergeJSONObjects(headBytes, kindBytes)
}

func (b *DocBlock) UnmarshalJSON(data []byte) error {
	var head struct {
		ID        string      `json:"id"`
		Collapsed *bool       `json:"collapsed,omitempty"`
		Children  *[]DocBlock `json:"children,omitempty"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return err
	}
	var kind BlockKind
	if err := json.Unmarshal(data, &kind); err != nil {
		return err
	}
	*b = DocBlock{
		ID:        head.ID,
		Kind:      kind,
		Collapsed: head.Collapsed,
		Children:  head.Children,
	}
	return nil
}

type DocView struct {
	NoteId            NoteId                  `json:"noteId"`
	Title             string                  `json:"title"`
	Blocks            []DocBlock              `json:"blocks"`
	SlideCount        uint32                  `json:"slideCount"`
	WordCount         uint32                  `json:"wordCount"`
	ExtractedLinks    []NoteLinkRef           `json:"extractedLinks"`
	AnnotationSummary *MediaAnnotationSummary `json:"annotationSummary,omitempty"`
	TitleEchoBlockId  *string                 `json:"titleEchoBlockId,omitempty"`
}

func (v DocView) MarshalJSON() ([]byte, error) {
	type alias DocView
	v.Blocks = NonNilSlice(v.Blocks)
	v.ExtractedLinks = NonNilSlice(v.ExtractedLinks)
	return json.Marshal(alias(v))
}

type NoteDocViewRequest struct {
	ID NoteId `json:"id"`
}

type NoteDocAppendBlockRequest struct {
	ID           NoteId   `json:"id"`
	Block        DocBlock `json:"block"`
	AfterBlockId *string  `json:"afterBlockId,omitempty"`
	Origin       *string  `json:"origin,omitempty"`
}

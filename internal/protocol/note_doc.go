package protocol

import (
	"encoding/json"
	"fmt"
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
	switch ChartKind(s) {
	case ChartKindBar, ChartKindLine, ChartKindArea:
		return ChartKind(s), true
	default:
		return "", false
	}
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
	switch ColumnAlign(s) {
	case ColumnAlignLeft, ColumnAlignCenter, ColumnAlignRight:
		return ColumnAlign(s), true
	default:
		return "", false
	}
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
	switch MediaKind(s) {
	case MediaKindImage, MediaKindAudio, MediaKindVideo:
		return MediaKind(s), true
	default:
		return "", false
	}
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
	return json.Marshal(struct {
		Name string     `json:"name"`
		Data []JsNumber `json:"data"`
	}{Name: s.Name, Data: NonNilSlice(s.Data)})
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

type BlockChart struct {
	Title  *string          `json:"title,omitempty"`
	Kind   ChartKind        `json:"kind"`
	Labels []string         `json:"labels"`
	Series []DocChartSeries `json:"series"`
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

func (k BlockKind) MarshalJSON() ([]byte, error) {
	switch k.Type {
	case BlockKindTypeProse:
		if k.Prose == nil {
			return nil, fmt.Errorf("BlockKind(prose): nil payload")
		}
		return json.Marshal(struct {
			Type BlockKindType `json:"type"`
			Text string        `json:"text"`
		}{Type: k.Type, Text: k.Prose.Text})
	case BlockKindTypeHeading:
		if k.Heading == nil {
			return nil, fmt.Errorf("BlockKind(heading): nil payload")
		}
		return json.Marshal(struct {
			Type  BlockKindType `json:"type"`
			Level uint8         `json:"level"`
			Text  string        `json:"text"`
		}{Type: k.Type, Level: k.Heading.Level, Text: k.Heading.Text})
	case BlockKindTypeBulleted:
		if k.Bulleted == nil {
			return nil, fmt.Errorf("BlockKind(bulleted): nil payload")
		}
		return json.Marshal(struct {
			Type BlockKindType `json:"type"`
			Text string        `json:"text"`
		}{Type: k.Type, Text: k.Bulleted.Text})
	case BlockKindTypeNumbered:
		if k.Numbered == nil {
			return nil, fmt.Errorf("BlockKind(numbered): nil payload")
		}
		return json.Marshal(struct {
			Type BlockKindType `json:"type"`
			Text string        `json:"text"`
		}{Type: k.Type, Text: k.Numbered.Text})
	case BlockKindTypeTodo:
		if k.Todo == nil {
			return nil, fmt.Errorf("BlockKind(todo): nil payload")
		}
		return json.Marshal(struct {
			Type    BlockKindType `json:"type"`
			Checked bool          `json:"checked"`
			Text    string        `json:"text"`
		}{Type: k.Type, Checked: k.Todo.Checked, Text: k.Todo.Text})
	case BlockKindTypeCallout:
		if k.Callout == nil {
			return nil, fmt.Errorf("BlockKind(callout): nil payload")
		}
		return json.Marshal(struct {
			Type  BlockKindType `json:"type"`
			Tone  CalloutTone   `json:"tone"`
			Title *string       `json:"title,omitempty"`
			Text  string        `json:"text"`
		}{Type: k.Type, Tone: k.Callout.Tone, Title: k.Callout.Title, Text: k.Callout.Text})
	case BlockKindTypeCode:
		if k.Code == nil {
			return nil, fmt.Errorf("BlockKind(code): nil payload")
		}
		return json.Marshal(struct {
			Type     BlockKindType `json:"type"`
			Language *string       `json:"language,omitempty"`
			Code     string        `json:"code"`
		}{Type: k.Type, Language: k.Code.Language, Code: k.Code.Code})
	case BlockKindTypeKpi:
		if k.Kpi == nil {
			return nil, fmt.Errorf("BlockKind(kpi): nil payload")
		}
		return json.Marshal(struct {
			Type  BlockKindType `json:"type"`
			Items []DocKpiItem  `json:"items"`
		}{Type: k.Type, Items: NonNilSlice(k.Kpi.Items)})
	case BlockKindTypeChart:
		if k.Chart == nil {
			return nil, fmt.Errorf("BlockKind(chart): nil payload")
		}
		return json.Marshal(struct {
			Type   BlockKindType    `json:"type"`
			Title  *string          `json:"title,omitempty"`
			Kind   ChartKind        `json:"kind"`
			Labels []string         `json:"labels"`
			Series []DocChartSeries `json:"series"`
		}{Type: k.Type, Title: k.Chart.Title, Kind: k.Chart.Kind, Labels: NonNilSlice(k.Chart.Labels), Series: NonNilSlice(k.Chart.Series)})
	case BlockKindTypeDiagram:
		if k.Diagram == nil {
			return nil, fmt.Errorf("BlockKind(diagram): nil payload")
		}
		return json.Marshal(struct {
			Type   BlockKindType `json:"type"`
			Title  *string       `json:"title,omitempty"`
			Source string        `json:"source"`
		}{Type: k.Type, Title: k.Diagram.Title, Source: k.Diagram.Source})
	case BlockKindTypeCompare:
		if k.Compare == nil {
			return nil, fmt.Errorf("BlockKind(compare): nil payload")
		}
		return json.Marshal(struct {
			Type        BlockKindType      `json:"type"`
			Title       *string            `json:"title,omitempty"`
			BeforeLabel string             `json:"beforeLabel"`
			AfterLabel  string             `json:"afterLabel"`
			BeforeAsset string             `json:"beforeAsset"`
			AfterAsset  string             `json:"afterAsset"`
			Annotations *[]MediaAnnotation `json:"annotations,omitempty"`
		}{
			Type:        k.Type,
			Title:       k.Compare.Title,
			BeforeLabel: k.Compare.BeforeLabel,
			AfterLabel:  k.Compare.AfterLabel,
			BeforeAsset: k.Compare.BeforeAsset,
			AfterAsset:  k.Compare.AfterAsset,
			Annotations: k.Compare.Annotations,
		})
	case BlockKindTypeMedia:
		if k.Media == nil {
			return nil, fmt.Errorf("BlockKind(media): nil payload")
		}
		return json.Marshal(struct {
			Type        BlockKindType      `json:"type"`
			MediaKind   MediaKind          `json:"mediaKind"`
			Src         string             `json:"src"`
			Caption     *string            `json:"caption,omitempty"`
			Annotations *[]MediaAnnotation `json:"annotations,omitempty"`
		}{Type: k.Type, MediaKind: k.Media.MediaKind, Src: k.Media.Src, Caption: k.Media.Caption, Annotations: k.Media.Annotations})
	case BlockKindTypePreview:
		if k.Preview == nil {
			return nil, fmt.Errorf("BlockKind(preview): nil payload")
		}
		return json.Marshal(struct {
			Type   BlockKindType `json:"type"`
			Entry  string        `json:"entry"`
			Height *uint32       `json:"height,omitempty"`
			Title  *string       `json:"title,omitempty"`
		}{Type: k.Type, Entry: k.Preview.Entry, Height: k.Preview.Height, Title: k.Preview.Title})
	case BlockKindTypeBaseEmbed:
		if k.BaseEmbed == nil {
			return nil, fmt.Errorf("BlockKind(baseEmbed): nil payload")
		}
		return json.Marshal(struct {
			Type    BlockKindType `json:"type"`
			NoteId  NoteId        `json:"noteId"`
			SheetId *string       `json:"sheetId,omitempty"`
			ViewId  *string       `json:"viewId,omitempty"`
		}{Type: k.Type, NoteId: k.BaseEmbed.NoteId, SheetId: k.BaseEmbed.SheetId, ViewId: k.BaseEmbed.ViewId})
	case BlockKindTypeIssueCard:
		if k.IssueCard == nil {
			return nil, fmt.Errorf("BlockKind(issueCard): nil payload")
		}
		return json.Marshal(struct {
			Type    BlockKindType `json:"type"`
			IssueId IssueId       `json:"issueId"`
		}{Type: k.Type, IssueId: k.IssueCard.IssueId})
	case BlockKindTypeIssueList:
		il := BlockIssueList{}
		if k.IssueList != nil {
			il = *k.IssueList
		}
		return json.Marshal(struct {
			Type   BlockKindType `json:"type"`
			Repo   *string       `json:"repo,omitempty"`
			Status *IssueStatus  `json:"status,omitempty"`
			Tag    *string       `json:"tag,omitempty"`
			Limit  *uint32       `json:"limit,omitempty"`
		}{Type: k.Type, Repo: il.Repo, Status: il.Status, Tag: il.Tag, Limit: il.Limit})
	case BlockKindTypeColumns, BlockKindTypeDivider:
		return json.Marshal(struct {
			Type BlockKindType `json:"type"`
		}{Type: k.Type})
	case BlockKindTypeColumn:
		var wr *JsNumber
		if k.Column != nil {
			wr = k.Column.WidthRatio
		}
		return json.Marshal(struct {
			Type       BlockKindType `json:"type"`
			WidthRatio *JsNumber     `json:"widthRatio,omitempty"`
		}{Type: k.Type, WidthRatio: wr})
	case BlockKindTypePageBreak:
		pb := BlockPageBreak{}
		if k.PageBreak != nil {
			pb = *k.PageBreak
		}
		return json.Marshal(struct {
			Type         BlockKindType `json:"type"`
			Title        *string       `json:"title,omitempty"`
			SpeakerNotes *string       `json:"speakerNotes,omitempty"`
		}{Type: k.Type, Title: pb.Title, SpeakerNotes: pb.SpeakerNotes})
	case BlockKindTypeQuote:
		if k.Quote == nil {
			return nil, fmt.Errorf("BlockKind(quote): nil payload")
		}
		return json.Marshal(struct {
			Type        BlockKindType `json:"type"`
			Text        string        `json:"text"`
			Attribution *string       `json:"attribution,omitempty"`
		}{Type: k.Type, Text: k.Quote.Text, Attribution: k.Quote.Attribution})
	case BlockKindTypeToggle:
		if k.Toggle == nil {
			return nil, fmt.Errorf("BlockKind(toggle): nil payload")
		}
		return json.Marshal(struct {
			Type  BlockKindType `json:"type"`
			Title string        `json:"title"`
		}{Type: k.Type, Title: k.Toggle.Title})
	case BlockKindTypeTable:
		if k.Table == nil {
			return nil, fmt.Errorf("BlockKind(table): nil payload")
		}
		rows := NonNilSlice(k.Table.Rows)
		normRows := make([][]string, len(rows))
		for i, r := range rows {
			normRows[i] = NonNilSlice(r)
		}
		return json.Marshal(struct {
			Type         BlockKindType  `json:"type"`
			Headers      []string       `json:"headers"`
			Rows         [][]string     `json:"rows"`
			Alignments   *[]ColumnAlign `json:"alignments,omitempty"`
			ColumnWidths *[]uint32      `json:"columnWidths,omitempty"`
			RowHeights   *[]uint32      `json:"rowHeights,omitempty"`
		}{
			Type:         k.Type,
			Headers:      NonNilSlice(k.Table.Headers),
			Rows:         normRows,
			Alignments:   k.Table.Alignments,
			ColumnWidths: k.Table.ColumnWidths,
			RowHeights:   k.Table.RowHeights,
		})
	case BlockKindTypeBookmark:
		if k.Bookmark == nil {
			return nil, fmt.Errorf("BlockKind(bookmark): nil payload")
		}
		return json.Marshal(struct {
			Type        BlockKindType `json:"type"`
			Url         string        `json:"url"`
			Title       *string       `json:"title,omitempty"`
			Description *string       `json:"description,omitempty"`
		}{Type: k.Type, Url: k.Bookmark.Url, Title: k.Bookmark.Title, Description: k.Bookmark.Description})
	case BlockKindTypeToc:
		var ml *uint8
		if k.Toc != nil {
			ml = k.Toc.MaxLevel
		}
		return json.Marshal(struct {
			Type     BlockKindType `json:"type"`
			MaxLevel *uint8        `json:"maxLevel,omitempty"`
		}{Type: k.Type, MaxLevel: ml})
	case BlockKindTypeMath:
		if k.Math == nil {
			return nil, fmt.Errorf("BlockKind(math): nil payload")
		}
		return json.Marshal(struct {
			Type       BlockKindType `json:"type"`
			Expression string        `json:"expression"`
			Display    *bool         `json:"display,omitempty"`
		}{Type: k.Type, Expression: k.Math.Expression, Display: k.Math.Display})
	case BlockKindTypeSvgArtifact:
		if k.SvgArtifact == nil {
			return nil, fmt.Errorf("BlockKind(svgArtifact): nil payload")
		}
		return json.Marshal(struct {
			Type        BlockKindType        `json:"type"`
			Title       *string              `json:"title,omitempty"`
			SvgMarkup   string               `json:"svgMarkup"`
			Steps       *[]SvgArtifactStep   `json:"steps,omitempty"`
			Annotations *[]SvgNodeAnnotation `json:"annotations,omitempty"`
			WidgetSpec  *string              `json:"widgetSpec,omitempty"`
		}{
			Type:        k.Type,
			Title:       k.SvgArtifact.Title,
			SvgMarkup:   k.SvgArtifact.SvgMarkup,
			Steps:       k.SvgArtifact.Steps,
			Annotations: k.SvgArtifact.Annotations,
			WidgetSpec:  k.SvgArtifact.WidgetSpec,
		})
	case BlockKindTypeEmbed:
		if k.Embed == nil {
			return nil, fmt.Errorf("BlockKind(embed): nil payload")
		}
		return json.Marshal(struct {
			Type    BlockKindType     `json:"type"`
			Url     string            `json:"url"`
			Mode    *EmbedDisplayMode `json:"mode,omitempty"`
			Meta    *EmbedMeta        `json:"meta,omitempty"`
			Caption *string           `json:"caption,omitempty"`
		}{Type: k.Type, Url: k.Embed.Url, Mode: k.Embed.Mode, Meta: k.Embed.Meta, Caption: k.Embed.Caption})
	case BlockKindTypeMotionScene:
		if k.MotionScene == nil {
			return nil, fmt.Errorf("BlockKind(motionScene): nil payload")
		}
		return json.Marshal(struct {
			Type           BlockKindType `json:"type"`
			Title          *string       `json:"title,omitempty"`
			Source         string        `json:"source"`
			DurationSecs   *JsNumber     `json:"durationSecs,omitempty"`
			PosterTimeSecs *JsNumber     `json:"posterTimeSecs,omitempty"`
			Height         *uint32       `json:"height,omitempty"`
			Autoplay       *bool         `json:"autoplay,omitempty"`
			LoopPlayback   *bool         `json:"loopPlayback,omitempty"`
		}{
			Type:           k.Type,
			Title:          k.MotionScene.Title,
			Source:         k.MotionScene.Source,
			DurationSecs:   k.MotionScene.DurationSecs,
			PosterTimeSecs: k.MotionScene.PosterTimeSecs,
			Height:         k.MotionScene.Height,
			Autoplay:       k.MotionScene.Autoplay,
			LoopPlayback:   k.MotionScene.LoopPlayback,
		})
	case BlockKindTypeWidget:
		if k.Widget == nil {
			return nil, fmt.Errorf("BlockKind(widget): nil payload")
		}
		return json.Marshal(struct {
			Type     BlockKindType               `json:"type"`
			WidgetId string                      `json:"widgetId"`
			Title    *string                     `json:"title,omitempty"`
			Source   *string                     `json:"source,omitempty"`
			Props    *map[string]json.RawMessage `json:"props,omitempty"`
			StateKey *string                     `json:"stateKey,omitempty"`
			Height   *uint32                     `json:"height,omitempty"`
		}{
			Type:     k.Type,
			WidgetId: k.Widget.WidgetId,
			Title:    k.Widget.Title,
			Source:   k.Widget.Source,
			Props:    k.Widget.Props,
			StateKey: k.Widget.StateKey,
			Height:   k.Widget.Height,
		})
	default:
		return nil, fmt.Errorf("BlockKind: invalid type %q", k.Type)
	}
}

func (k *BlockKind) UnmarshalJSON(data []byte) error {
	var tag struct {
		Type BlockKindType `json:"type"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Type {
	case BlockKindTypeProse:
		var v BlockText
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Prose: &v}
		return nil
	case BlockKindTypeHeading:
		var v BlockHeading
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Heading: &v}
		return nil
	case BlockKindTypeBulleted:
		var v BlockText
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Bulleted: &v}
		return nil
	case BlockKindTypeNumbered:
		var v BlockText
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Numbered: &v}
		return nil
	case BlockKindTypeTodo:
		var v BlockTodo
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Todo: &v}
		return nil
	case BlockKindTypeCallout:
		var v BlockCallout
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Callout: &v}
		return nil
	case BlockKindTypeCode:
		var v BlockCode
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Code: &v}
		return nil
	case BlockKindTypeKpi:
		var v BlockKpi
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Kpi: &v}
		return nil
	case BlockKindTypeChart:
		var v BlockChart
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Chart: &v}
		return nil
	case BlockKindTypeDiagram:
		var v BlockDiagram
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Diagram: &v}
		return nil
	case BlockKindTypeCompare:
		var v BlockCompare
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Compare: &v}
		return nil
	case BlockKindTypeMedia:
		var v BlockMedia
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Media: &v}
		return nil
	case BlockKindTypePreview:
		var v BlockPreview
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Preview: &v}
		return nil
	case BlockKindTypeBaseEmbed:
		var v BlockBaseEmbed
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, BaseEmbed: &v}
		return nil
	case BlockKindTypeIssueCard:
		var v BlockIssueCard
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, IssueCard: &v}
		return nil
	case BlockKindTypeIssueList:
		var v BlockIssueList
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, IssueList: &v}
		return nil
	case BlockKindTypeColumns, BlockKindTypeDivider:
		*k = BlockKind{Type: tag.Type}
		return nil
	case BlockKindTypeColumn:
		var v BlockColumn
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Column: &v}
		return nil
	case BlockKindTypePageBreak:
		var v BlockPageBreak
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, PageBreak: &v}
		return nil
	case BlockKindTypeQuote:
		var v BlockQuote
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Quote: &v}
		return nil
	case BlockKindTypeToggle:
		var v BlockToggle
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Toggle: &v}
		return nil
	case BlockKindTypeTable:
		var v BlockTable
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Table: &v}
		return nil
	case BlockKindTypeBookmark:
		var v BlockBookmark
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Bookmark: &v}
		return nil
	case BlockKindTypeToc:
		var v BlockToc
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Toc: &v}
		return nil
	case BlockKindTypeMath:
		var v BlockMath
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Math: &v}
		return nil
	case BlockKindTypeSvgArtifact:
		var v BlockSvgArtifact
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, SvgArtifact: &v}
		return nil
	case BlockKindTypeEmbed:
		var v BlockEmbed
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Embed: &v}
		return nil
	case BlockKindTypeMotionScene:
		var v BlockMotionScene
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, MotionScene: &v}
		return nil
	case BlockKindTypeWidget:
		var v BlockWidget
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*k = BlockKind{Type: tag.Type, Widget: &v}
		return nil
	default:
		return fmt.Errorf("BlockKind: invalid type %q", tag.Type)
	}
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

type DocMutationOpType string

const (
	DocMutationOpInsertBlock DocMutationOpType = "insertBlock"
	DocMutationOpUpdateBlock DocMutationOpType = "updateBlock"
	DocMutationOpMoveBlock   DocMutationOpType = "moveBlock"
	DocMutationOpDeleteBlock DocMutationOpType = "deleteBlock"
	DocMutationOpTextDiff    DocMutationOpType = "textDiff"
)

type DocMutationInsertBlock struct {
	Block        DocBlock `json:"block"`
	ParentId     *string  `json:"parentId,omitempty"`
	AfterBlockId *string  `json:"afterBlockId,omitempty"`
}

type DocMutationUpdateBlock struct {
	Block DocBlock `json:"block"`
}

type DocMutationMoveBlock struct {
	BlockId      string  `json:"blockId"`
	ParentId     *string `json:"parentId,omitempty"`
	AfterBlockId *string `json:"afterBlockId,omitempty"`
}

type DocMutationDeleteBlock struct {
	BlockId string `json:"blockId"`
}

type DocMutationTextDiff struct {
	BlockId     string `json:"blockId"`
	Offset      uint32 `json:"offset"`
	DeleteCount uint32 `json:"deleteCount"`
	Insert      string `json:"insert"`
}

// DocMutationOp is internally tagged by "op" (insertBlock | updateBlock | moveBlock | deleteBlock | textDiff).
type DocMutationOp struct {
	Op          DocMutationOpType
	InsertBlock *DocMutationInsertBlock
	UpdateBlock *DocMutationUpdateBlock
	MoveBlock   *DocMutationMoveBlock
	DeleteBlock *DocMutationDeleteBlock
	TextDiff    *DocMutationTextDiff
}

func (op DocMutationOp) MarshalJSON() ([]byte, error) {
	switch op.Op {
	case DocMutationOpInsertBlock:
		if op.InsertBlock == nil {
			return nil, fmt.Errorf("DocMutationOp(insertBlock): nil payload")
		}
		return json.Marshal(struct {
			Op           DocMutationOpType `json:"op"`
			Block        DocBlock          `json:"block"`
			ParentId     *string           `json:"parentId,omitempty"`
			AfterBlockId *string           `json:"afterBlockId,omitempty"`
		}{Op: op.Op, Block: op.InsertBlock.Block, ParentId: op.InsertBlock.ParentId, AfterBlockId: op.InsertBlock.AfterBlockId})
	case DocMutationOpUpdateBlock:
		if op.UpdateBlock == nil {
			return nil, fmt.Errorf("DocMutationOp(updateBlock): nil payload")
		}
		return json.Marshal(struct {
			Op    DocMutationOpType `json:"op"`
			Block DocBlock          `json:"block"`
		}{Op: op.Op, Block: op.UpdateBlock.Block})
	case DocMutationOpMoveBlock:
		if op.MoveBlock == nil {
			return nil, fmt.Errorf("DocMutationOp(moveBlock): nil payload")
		}
		return json.Marshal(struct {
			Op           DocMutationOpType `json:"op"`
			BlockId      string            `json:"blockId"`
			ParentId     *string           `json:"parentId,omitempty"`
			AfterBlockId *string           `json:"afterBlockId,omitempty"`
		}{Op: op.Op, BlockId: op.MoveBlock.BlockId, ParentId: op.MoveBlock.ParentId, AfterBlockId: op.MoveBlock.AfterBlockId})
	case DocMutationOpDeleteBlock:
		if op.DeleteBlock == nil {
			return nil, fmt.Errorf("DocMutationOp(deleteBlock): nil payload")
		}
		return json.Marshal(struct {
			Op      DocMutationOpType `json:"op"`
			BlockId string            `json:"blockId"`
		}{Op: op.Op, BlockId: op.DeleteBlock.BlockId})
	case DocMutationOpTextDiff:
		if op.TextDiff == nil {
			return nil, fmt.Errorf("DocMutationOp(textDiff): nil payload")
		}
		return json.Marshal(struct {
			Op          DocMutationOpType `json:"op"`
			BlockId     string            `json:"blockId"`
			Offset      uint32            `json:"offset"`
			DeleteCount uint32            `json:"deleteCount"`
			Insert      string            `json:"insert"`
		}{
			Op:          op.Op,
			BlockId:     op.TextDiff.BlockId,
			Offset:      op.TextDiff.Offset,
			DeleteCount: op.TextDiff.DeleteCount,
			Insert:      op.TextDiff.Insert,
		})
	default:
		return nil, fmt.Errorf("DocMutationOp: invalid op %q", op.Op)
	}
}

func (op *DocMutationOp) UnmarshalJSON(data []byte) error {
	var tag struct {
		Op DocMutationOpType `json:"op"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Op {
	case DocMutationOpInsertBlock:
		var v DocMutationInsertBlock
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*op = DocMutationOp{Op: tag.Op, InsertBlock: &v}
		return nil
	case DocMutationOpUpdateBlock:
		var v DocMutationUpdateBlock
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*op = DocMutationOp{Op: tag.Op, UpdateBlock: &v}
		return nil
	case DocMutationOpMoveBlock:
		var v DocMutationMoveBlock
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*op = DocMutationOp{Op: tag.Op, MoveBlock: &v}
		return nil
	case DocMutationOpDeleteBlock:
		var v DocMutationDeleteBlock
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*op = DocMutationOp{Op: tag.Op, DeleteBlock: &v}
		return nil
	case DocMutationOpTextDiff:
		var v DocMutationTextDiff
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*op = DocMutationOp{Op: tag.Op, TextDiff: &v}
		return nil
	default:
		return fmt.Errorf("DocMutationOp: invalid op %q", tag.Op)
	}
}

type NoteDocApplyOpsRequest struct {
	ID      NoteId          `json:"id"`
	Ops     []DocMutationOp `json:"ops"`
	Origin  *string         `json:"origin,omitempty"`
	Summary *string         `json:"summary,omitempty"`
}

func (r NoteDocApplyOpsRequest) MarshalJSON() ([]byte, error) {
	type alias NoteDocApplyOpsRequest
	cp := alias(r)
	cp.Ops = NonNilSlice(cp.Ops)
	return json.Marshal(cp)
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
	cp := alias(v)
	cp.Blocks = NonNilSlice(cp.Blocks)
	cp.ExtractedLinks = NonNilSlice(cp.ExtractedLinks)
	return json.Marshal(cp)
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

// ============================================================================
// Multi-Agent Collaborative Whiteboard Canvas
// ============================================================================

package markdown

import "strings"

// Document is the root of a parsed GFM Markdown AST ready for GPU layout & rendering.
type Document struct {
	Blocks []Block `json:"blocks"`
}

// BlockKind identifies the structural kind of a Block node.
type BlockKind uint8

const (
	BlockParagraph BlockKind = iota
	BlockHeading
	BlockCodeBlock
	BlockBlockquote
	BlockList
	BlockTable
	BlockThematicBreak
	BlockHTML
	BlockMath
	BlockDetails
	BlockColumns
)

// BlockMathBlock is an alias for BlockMath.
const BlockMathBlock = BlockMath

// String returns the canonical name of the block kind.
func (k BlockKind) String() string {
	switch k {
	case BlockParagraph:
		return "paragraph"
	case BlockHeading:
		return "heading"
	case BlockCodeBlock:
		return "codeBlock"
	case BlockBlockquote:
		return "blockquote"
	case BlockList:
		return "list"
	case BlockTable:
		return "table"
	case BlockThematicBreak:
		return "thematicBreak"
	case BlockHTML:
		return "html"
	case BlockMath:
		return "math"
	case BlockDetails:
		return "details"
	case BlockColumns:
		return "columns"
	default:
		return "unknown"
	}
}

// Block is a typed block-level AST node.
type Block struct {
	Kind BlockKind `json:"kind"`

	// BlockHeading (1..6).
	Level int `json:"level,omitempty"`

	// BlockParagraph, BlockHeading.
	Inlines []Inline `json:"inlines,omitempty"`

	// BlockCodeBlock.
	Unclosed bool   `json:"-"` // End of input interrupted a non-empty fence.
	Fenced   bool   `json:"fenced,omitempty"`
	Language string `json:"language,omitempty"`
	Meta     string `json:"meta,omitempty"`
	Info     string `json:"info,omitempty"`
	Code     string `json:"code,omitempty"`

	// BlockBlockquote.
	Children []Block `json:"children,omitempty"`

	// BlockList.
	Ordered bool       `json:"ordered,omitempty"`
	Start   int        `json:"start,omitempty"`
	Tight   bool       `json:"tight,omitempty"`
	Items   []ListItem `json:"items,omitempty"`

	// BlockTable.
	Alignments []TableAlign  `json:"alignments,omitempty"`
	Header     []TableCell   `json:"header,omitempty"`
	Rows       [][]TableCell `json:"rows,omitempty"`

	// BlockHTML.
	Raw string `json:"raw,omitempty"`

	// BlockMath.
	Math string `json:"math,omitempty"`

	// BlockDetails.
	Open    bool   `json:"open,omitempty"`
	Summary string `json:"summary,omitempty"`

	// BlockColumns.
	Columns []ColumnDef `json:"columns,omitempty"`
}

// ColumnDef describes a single column inside a BlockColumns container.
type ColumnDef struct {
	Width    float64 `json:"width,omitempty"`
	Children []Block `json:"children,omitempty"`
}

// ListItem is one item inside a BlockList (ordered, unordered, or GFM task list).
type ListItem struct {
	Task    bool    `json:"task,omitempty"`
	Checked bool    `json:"checked,omitempty"`
	Blocks  []Block `json:"blocks,omitempty"`
}

// TableAlign represents horizontal column alignment in a GFM table.
type TableAlign uint8

const (
	AlignNone TableAlign = iota
	AlignLeft
	AlignCenter
	AlignRight
)

// String returns the CSS/GFM alignment name.
func (a TableAlign) String() string {
	switch a {
	case AlignLeft:
		return "left"
	case AlignCenter:
		return "center"
	case AlignRight:
		return "right"
	default:
		return "none"
	}
}

// TableCell is a single header or body cell in a BlockTable.
type TableCell struct {
	Align   TableAlign `json:"align,omitempty"`
	Inlines []Inline   `json:"inlines,omitempty"`
}

// InlineKind identifies the structural kind of an Inline node.
type InlineKind uint8

const (
	InlineText InlineKind = iota
	InlineCode
	InlineStrong
	InlineEmphasis
	InlineStrikethrough
	InlineLink
	InlineImage
	InlineSoftBreak
	InlineHardBreak
	InlineRawHTML
	InlineMath
	InlineRefNode
)

// String returns the canonical name of the inline kind.
func (k InlineKind) String() string {
	switch k {
	case InlineText:
		return "text"
	case InlineCode:
		return "code"
	case InlineStrong:
		return "strong"
	case InlineEmphasis:
		return "emphasis"
	case InlineStrikethrough:
		return "strikethrough"
	case InlineLink:
		return "link"
	case InlineImage:
		return "image"
	case InlineSoftBreak:
		return "softBreak"
	case InlineHardBreak:
		return "hardBreak"
	case InlineRawHTML:
		return "rawHtml"
	case InlineMath:
		return "math"
	case InlineRefNode:
		return "ref"
	default:
		return "unknown"
	}
}

// Inline is a typed inline-level AST node.
type Inline struct {
	Kind     InlineKind `json:"kind"`
	Text     string     `json:"text,omitempty"`
	URL      string     `json:"url,omitempty"`
	Title    string     `json:"title,omitempty"`
	Alt      string     `json:"alt,omitempty"`
	Display  bool       `json:"display,omitempty"`
	AutoLink bool       `json:"autoLink,omitempty"`
	Ref      *InlineRef `json:"ref,omitempty"`
	Children []Inline   `json:"children,omitempty"`
}

// PlainText extracts the visible plain text of this inline node and its descendants.
func (in Inline) PlainText() string {
	var b strings.Builder
	in.writePlainText(&b)
	return b.String()
}

func (in Inline) writePlainText(b *strings.Builder) {
	switch in.Kind {
	case InlineText, InlineCode, InlineMath, InlineRawHTML:
		b.WriteString(in.Text)
	case InlineSoftBreak:
		b.WriteByte(' ')
	case InlineHardBreak:
		b.WriteByte('\n')
	case InlineImage:
		if in.Alt != "" {
			b.WriteString(in.Alt)
		} else {
			for _, ch := range in.Children {
				ch.writePlainText(b)
			}
		}
	case InlineRefNode:
		if in.Ref != nil {
			b.WriteString(in.Ref.Label)
		}
	default:
		for _, ch := range in.Children {
			ch.writePlainText(b)
		}
	}
}

// InlinesPlainText extracts the concatenated plain text of a slice of Inline nodes.
func InlinesPlainText(inlines []Inline) string {
	var b strings.Builder
	for _, in := range inlines {
		in.writePlainText(&b)
	}
	return b.String()
}

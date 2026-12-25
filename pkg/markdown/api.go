package markdown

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

// ImageRef represents one extracted inline prefix-matched image.
type ImageRef struct {
	// ID is the decoded image identifier following the matched prefix.
	ID string `json:"id"`
	// Alt is the trimmed, unescaped alt text.
	Alt string `json:"alt"`
	// RawURL is the original URL token from the Markdown or HTML image tag.
	RawURL string `json:"rawUrl"`
}

// ImageSegmentKind identifies whether an ImageSegment holds Markdown text or extracted images.
type ImageSegmentKind uint8

const (
	// SegmentMarkdown holds plain Markdown text between extracted image runs.
	SegmentMarkdown ImageSegmentKind = iota
	// SegmentImages holds consecutive prefix-matched images.
	SegmentImages
)

// ImageSegment is one segment produced by SplitPrefixImages.
type ImageSegment struct {
	Kind     ImageSegmentKind
	Markdown string
	Images   []ImageRef
}

// AlertKind identifies a GitHub-style blockquote alert (`> [!NOTE]`, etc.).
type AlertKind string

const (
	AlertNote      AlertKind = "note"
	AlertTip       AlertKind = "tip"
	AlertImportant AlertKind = "important"
	AlertWarning   AlertKind = "warning"
	AlertCaution   AlertKind = "caution"
)

// KpiItem is one metric entry parsed from a ```kpi fenced block.
type KpiItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Delta string `json:"delta,omitempty"`
	Tone  string `json:"tone,omitempty"`
}

// CalloutFence is a decoded ```callout fenced block.
type CalloutFence struct {
	Tone  string `json:"tone,omitempty"`
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
	Body  string `json:"body,omitempty"`
	Msg   string `json:"message,omitempty"`
}

// InlineMarkKind identifies a styling or link mark applied to an InlineSpan.
// Enum order defines canonical mark nesting from outermost to innermost:
// Link -> Bold -> Strike -> Italic -> Code.
type InlineMarkKind uint8

const (
	MarkLink InlineMarkKind = iota
	MarkBold
	MarkStrike
	MarkItalic
	MarkCode
)

// InlineMark is a single formatting or link annotation on an InlineSpan.
type InlineMark struct {
	Kind InlineMarkKind
	Href string
}

// InlineRefKind identifies the entity referenced by an inline wikilink or #123 issue mention.
type InlineRefKind uint8

const (
	RefNote InlineRefKind = iota
	RefIssue
	RefIssueNumber
	RefChannel
	RefProject
)

// InlineRef is the structured payload for a wikilink ([[note:...]], ![[issue:...]], [[#42]],
// [[channel:...]], [[project:...]]) or standalone #123 issue token.
type InlineRef struct {
	Kind  InlineRefKind `json:"kind"`
	ID    string        `json:"id"`
	Label string        `json:"label"`
	Embed bool          `json:"embed,omitempty"`
	Raw   string        `json:"raw"`
}

// InlineSpanKind identifies the variant of an InlineSpan.
type InlineSpanKind uint8

const (
	SpanText InlineSpanKind = iota
	SpanRef
	SpanHardBreak
	SpanMath
	SpanImage
)

// InlineSpan is one atomic span produced by ParseInlineSpans.
type InlineSpan struct {
	Kind    InlineSpanKind
	Text    string
	Marks   []InlineMark
	Target  *InlineRef
	Display bool   // Used by SpanMath (true for $$...$$).
	URL     string // Used by SpanImage.
	Alt     string // Used by SpanImage.
}

// Preview is a compact plain-text summary extracted from a Markdown document.
type Preview struct {
	Heading    string
	Excerpt    string
	BlockCount int
}

// TrailingOpenFence holds metadata for a fenced code block whose opening fence
// arrived at FenceStart and is currently unclosed in a streaming Markdown buffer.
type TrailingOpenFence struct {
	// FenceStart is the byte offset of the opening fence in the full Markdown source
	// (stable key for this block across incremental chunks).
	FenceStart int
	// Language is the normalized fence info language (first whitespace-delimited token, lowercase),
	// or empty if no language was specified.
	Language string
	// Info is the trimmed full info string after the opening fence characters.
	Info string
	// Body is the current body text inside the open fence (excluding opening line and any partial closer).
	Body string
	// FenceChar is '`' or '~'.
	FenceChar byte
	// FenceLen is the number of fence characters (>= 3).
	FenceLen int
}

// FenceAdvance is the result of advancing an ActiveFenceCursor over newly appended bytes.
type FenceAdvance struct {
	// Closed is true when a valid closing fence line arrived; caller should fall through to normal boundary commit.
	Closed bool
	// Open is non-nil when the fence is still open, carrying the latest body snapshot.
	Open *TrailingOpenFence
}

// ActiveFenceCursor tracks an active unclosed fenced block so subsequent appended chunks
// scan only bytes past ScanPos (O(delta)).
type ActiveFenceCursor struct {
	fenceChar  byte
	fenceLen   int
	fenceStart int
	bodyStart  int
	// scanPos is the byte offset inside the full source where the last complete '\n' inside this fence ended.
	scanPos  int
	language string
	info     string
}

// BoundaryScan is the output of ScanSafeBoundary over the uncommitted tail of a Markdown stream.
type BoundaryScan struct {
	// CommitRel is the relative byte offset inside rem up to which content is safely complete and freezeable.
	CommitRel int
	// OpenFence is non-nil when rem ends inside an unclosed top-level fenced code block.
	OpenFence *TrailingOpenFence
	// Cursor tracks OpenFence for O(delta) subsequent appends when OpenFence is non-nil.
	Cursor *ActiveFenceCursor
}

// InlinesPlainText extracts the concatenated plain text of a slice of Inline nodes.
func InlinesPlainText(inlines []Inline) string {
	return inlinesPlainTextImpl(inlines)
}

// ExtractImageIDWithPrefix extracts an image ID from `<prefix><id>` or
// `http(s)://<host><prefix><id>`, handling optional `<...>` angle brackets,
// query/fragment suffixes, and percent-encoding.
func ExtractImageIDWithPrefix(rawURL, prefix string) (string, bool) {
	return extractImageIDWithPrefixImpl(rawURL, prefix)
}

// SplitPrefixImages splits Markdown text into alternating SegmentMarkdown and SegmentImages
// segments for inline `<prefix><id>` images (both Markdown `![alt](...)` and HTML `<img src="...">`)
// outside fenced and inline code blocks.
func SplitPrefixImages(text, prefix string) []ImageSegment {
	return splitPrefixImagesImpl(text, prefix)
}

// ParseKpiFence decodes a ```kpi fenced block (JSON object `{items:[...]}`, JSON array,
// or concise `Label: Value` lines).
func ParseKpiFence(raw string) ([]KpiItem, bool) {
	return parseKpiFenceImpl(raw)
}

// ParseCalloutFence decodes a ```callout fenced block (JSON object or plain prose).
func ParseCalloutFence(raw string) (CalloutFence, bool) {
	return parseCalloutFenceImpl(raw)
}

// ExtractAlert detects a GitHub-style blockquote alert (`[!NOTE]`, `[!TIP]`, `[!IMPORTANT]`,
// `[!WARNING]`, `[!CAUTION]`) at the start of a blockquote's children and returns the alert kind
// along with the remaining body blocks.
func ExtractAlert(children []Block) (AlertKind, []Block, bool) {
	return extractAlertImpl(children)
}

// SplitStandaloneImages splits standalone `![alt](src)` lines out of BlockParagraph nodes
// (even when not separated by blank lines), while keeping `![[note:...]]` wikilink embeds in prose.
func SplitStandaloneImages(blocks []Block) []Block {
	return splitStandaloneImagesImpl(blocks)
}

// InlinesToMarkdown serializes a slice of Inline AST nodes back into Markdown syntax.
func InlinesToMarkdown(inlines []Inline) string {
	return inlinesToMarkdownImpl(inlines)
}

// Parse parses GFM Markdown source using the default concurrency-safe Parser.
func Parse(src string) *Document {
	return parseImpl(src)
}

// ParseBlocks parses GFM Markdown source into a slice of typed Block nodes using the default Parser.
func ParseBlocks(src string) []Block {
	return parseBlocksImpl(src)
}

// ParseInlineSpans parses inline Markdown into flat, structured InlineSpan runs.
//
// Handles nested and unclosed */**/*** emphasis, ~~ strikethrough, single- and multi-backtick
// inline code, $...$ / $$...$$ inline math, ![alt](url) inline images, Markdown [label](url) links
// (including formatted labels and balanced URL parentheses), wikilinks ([[note:...]],
// ![[issue:...]], [[#42]], [[channel:...]], [[project:...]]), standalone #123 issue references,
// backslash escapes, and \n hard breaks.
func ParseInlineSpans(input string) []InlineSpan {
	return parseInlineSpansImpl(input)
}

// RepairPartialJSON is an alias for HealPartialJSON matching v/markdown::repair_partial_json.
func RepairPartialJSON(raw string) (string, bool) {
	return repairPartialJSONImpl(raw)
}

// ExtractPreview parses md and extracts its first heading, a plain-text excerpt truncated
// to maxChars runes (when maxChars > 0), and its top-level/nested block count.
func ExtractPreview(md string, maxChars int) Preview {
	return extractPreviewImpl(md, maxChars)
}

// ScanSafeBoundary scans rem (which starts at absolute offset baseOffset) in O(len(rem))
// to find the furthest safe top-level block commit boundary and detect any trailing unclosed fenced block.
//
// It cleanly handles fenced code blocks (backtick/tilde), display math blocks ($$), CommonMark HTML blocks
// (types 1–5 that may contain internal blank lines), tables, lists, blockquotes, setext underlines,
// ATX headings, and incomplete trailing constructs.
func ScanSafeBoundary(rem string, baseOffset int) BoundaryScan {
	return scanSafeBoundaryImpl(rem, baseOffset)
}

// ContainsDeferredRefDef reports whether slice contains a Markdown link reference
// or footnote definition (`[id]: ...`).
func ContainsDeferredRefDef(slice string) bool {
	return containsDeferredRefDefImpl(slice)
}

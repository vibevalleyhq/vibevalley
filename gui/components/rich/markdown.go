package rich

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/genui"
	"vibevalley.dev/vibevalley/gui/components/widget"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/pkg/markdown"
)

// VvMarkdownSize selects VibeValley's calibrated Markdown typography scale.
type VvMarkdownSize uint8

const (
	// MarkdownSizeBase is standard chat/report typography (14pt body).
	MarkdownSizeBase VvMarkdownSize = iota
	// MarkdownSizeSm is compact panel/sidebar typography (13pt body).
	MarkdownSizeSm
	// MarkdownSizeDoc is editorial standalone document typography (14.5pt body).
	MarkdownSizeDoc
)

// IsDoc reports whether s is the editorial document scale.
func (s VvMarkdownSize) IsDoc() bool { return s == MarkdownSizeDoc }

// BodyPt returns the body text point size.
func (s VvMarkdownSize) BodyPt() float32 {
	switch s {
	case MarkdownSizeSm:
		return 13.0
	case MarkdownSizeDoc:
		return 14.5
	default:
		return 14.0
	}
}

// LineHeightPt returns the body line height in points.
func (s VvMarkdownSize) LineHeightPt() float32 {
	switch s {
	case MarkdownSizeSm:
		return 21.5
	case MarkdownSizeDoc:
		return 26.0
	default:
		return 24.5
	}
}

// RootGapPt returns vertical block spacing.
func (s VvMarkdownSize) RootGapPt() float32 {
	switch s {
	case MarkdownSizeSm:
		return 5.0
	case MarkdownSizeDoc:
		return 10.0
	default:
		return 7.0
	}
}

// ParagraphMyPt returns vertical margin around paragraphs, calibrated to VvMarkdownSize.
func (s VvMarkdownSize) ParagraphMyPt() float32 {
	switch s {
	case MarkdownSizeSm:
		return 3.0
	case MarkdownSizeDoc:
		return 5.0
	default:
		return 3.5
	}
}

// ListItemMyPt returns vertical margin around list items.
func (s VvMarkdownSize) ListItemMyPt() float32 {
	switch s {
	case MarkdownSizeSm:
		return 1.0
	case MarkdownSizeDoc:
		return 2.5
	default:
		return 1.5
	}
}

// HeadingPt returns the point size for heading level 1..6.
func (s VvMarkdownSize) HeadingPt(level int) float32 {
	switch level {
	case 1:
		switch s {
		case MarkdownSizeSm:
			return 17.0
		case MarkdownSizeDoc:
			return 26.0
		default:
			return 19.0
		}
	case 2:
		switch s {
		case MarkdownSizeSm:
			return 15.0
		case MarkdownSizeDoc:
			return 19.5
		default:
			return 16.5
		}
	case 3:
		switch s {
		case MarkdownSizeSm:
			return 13.5
		case MarkdownSizeDoc:
			return 16.0
		default:
			return 14.5
		}
	case 4:
		return s.BodyPt()
	case 5:
		if s == MarkdownSizeSm {
			return 12.5
		}
		return 13.5
	default:
		if s == MarkdownSizeSm {
			return 12.0
		}
		return 13.0
	}
}

// HeadingLineHeightPt returns tight calibrated display leading for heading level 1..6.
func (s VvMarkdownSize) HeadingLineHeightPt(level int) float32 {
	switch level {
	case 1:
		switch s {
		case MarkdownSizeSm:
			return 21.5
		case MarkdownSizeDoc:
			return 32.0
		default:
			return 24.5
		}
	case 2:
		switch s {
		case MarkdownSizeSm:
			return 20.0
		case MarkdownSizeDoc:
			return 25.0
		default:
			return 22.5
		}
	case 3:
		switch s {
		case MarkdownSizeSm:
			return 20.0
		case MarkdownSizeDoc:
			return 23.0
		default:
			return 22.0
		}
	default:
		return s.LineHeightPt()
	}
}

// HeadingMarginsPt returns calibrated (top, bottom, bottomPadding) margins for heading level 1..6.
func (s VvMarkdownSize) HeadingMarginsPt(level int) (mt, mb, pb float32) {
	switch level {
	case 1:
		switch s {
		case MarkdownSizeSm:
			return 10.0, 4.0, 3.0
		case MarkdownSizeDoc:
			return 6.0, 8.0, 10.0
		default:
			return 14.0, 6.0, 4.0
		}
	case 2:
		switch s {
		case MarkdownSizeSm:
			return 8.0, 3.0, 2.0
		case MarkdownSizeDoc:
			return 22.0, 5.0, 7.0
		default:
			return 12.0, 4.0, 3.0
		}
	case 3:
		switch s {
		case MarkdownSizeSm:
			return 6.0, 2.0, 0
		case MarkdownSizeDoc:
			return 16.0, 3.0, 0
		default:
			return 9.0, 3.0, 0
		}
	case 4:
		switch s {
		case MarkdownSizeSm:
			return 5.0, 1.5, 0
		case MarkdownSizeDoc:
			return 12.0, 2.0, 0
		default:
			return 7.0, 2.0, 0
		}
	case 5:
		switch s {
		case MarkdownSizeSm:
			return 4.0, 1.0, 0
		case MarkdownSizeDoc:
			return 8.0, 1.5, 0
		default:
			return 5.0, 1.0, 0
		}
	default:
		switch s {
		case MarkdownSizeSm:
			return 3.0, 1.0, 0
		case MarkdownSizeDoc:
			return 6.0, 1.0, 0
		default:
			return 4.0, 1.0, 0
		}
	}
}

// ParsedKpiItem is one metric tile decoded from a ```kpi fenced block.
type ParsedKpiItem = markdown.KpiItem

// ParsedCallout is a callout card decoded from a ```callout fenced block.
type ParsedCallout = markdown.CalloutFence

// ParseKpiBlock decodes a ```kpi fenced block via pkg/markdown.
func ParseKpiBlock(raw string) ([]ParsedKpiItem, bool) {
	return markdown.ParseKpiFence(raw)
}

// ParseCalloutBlock decodes a ```callout fenced block via pkg/markdown.
func ParseCalloutBlock(raw string) (ParsedCallout, bool) {
	return markdown.ParseCalloutFence(raw)
}

// VvLinkPressEvent is emitted when a Markdown link or note/file link is pressed.
type VvLinkPressEvent struct {
	URL string
}

// VvIssuePressEvent is emitted when an inline `#N` issue chip is pressed.
type VvIssuePressEvent struct {
	Number uint32
}

// VvMentionPressEvent is emitted when an inline `@mention` is pressed.
type VvMentionPressEvent struct {
	Name string
}

// VvNotePressEvent is emitted when an inline `[[note:id|Label]]` pill is pressed.
type VvNotePressEvent struct {
	ID    string
	Label string
	URL   string
}

// VvTaskPressEvent is emitted when a GFM task checkbox is toggled.
type VvTaskPressEvent struct {
	Index   int
	Checked bool
}

// VvMarkdownProps configures VvMarkdown / RenderMarkdown on mygo/ui.
type VvMarkdownProps struct {
	Source                                               string
	Size                                                 VvMarkdownSize
	BaseDir                                              string
	Mentions, Streaming                                  bool
	AllowGenUI, AllowWidget, Selectable, DisableCodeFold bool
	Width                                                float32
	Highlight                                            widgets.LineHighlighter
	Cache                                                *design.LayoutCache
	StreamEngine                                         *StreamDocEngine
	IssueDirectory                                       *IssueDirectory

	OnLinkPress         func(VvLinkPressEvent)
	OnIssuePress        func(VvIssuePressEvent)
	OnMentionPress      func(VvMentionPressEvent)
	OnNotePress         func(VvNotePressEvent)
	OnTaskPress         func(VvTaskPressEvent)
	OnCodeCopy          func(code string)
	OnImageCopy         func(raw []byte)
	OnImageShare        func(raw []byte, alt string)
	OnDiagramPress      func(source string)
	OnGenUIAction       func(genui.ActionEvent)
	OnWidgetStateChange func(widget.StateEvent)
	OnWidgetAction      func(widget.ActionEvent)
	OnAttachmentPress   func(VvMarkdownAttachmentImage)
}

// VvMarkdown renders rich VibeValley Markdown onto native mygo/ui GPU widgets.
func VvMarkdown(p design.Palette, props VvMarkdownProps) myui.Element {
	return RenderMarkdown(p, props)
}

// RenderMarkdown renders VibeValley Markdown supporting GFM headings, paragraphs,
// Shiki-highlighted code blocks, tables, interactive task lists, `#N` issue chips,
// `@mention` pills, `[[note:...]]` note cards, `file://` links, attachment image previews,
// KPIs, callouts, charts, Mermaid diagrams, JSON canvas, GenUI, and JS widgets.
func RenderMarkdown(p design.Palette, props VvMarkdownProps) myui.Element {
	width := props.Width
	if width <= 0 {
		width = 640
	}
	dir := props.IssueDirectory
	if dir == nil {
		dir = defaultIssueDirectory
	}

	seenIssues := make(map[uint32]bool)
	taskCounter := 0

	segments := SplitAttachmentImages(props.Source)
	root := myui.Column().Style(
		style.Gap(props.Size.RootGapPt()),
		style.Width(style.Percent(100)),
	)
	if props.Selectable {
		root = root.Selectable()
	}
	return root.Children(func() {
		if len(segments) == 0 && strings.TrimSpace(props.Source) != "" {
			renderMarkdownChunk(p, props.Source, props, dir, seenIssues, &taskCounter, width)
			return
		}
		for _, seg := range segments {
			switch seg.Kind {
			case "images":
				renderAttachmentImageStrip(p, seg.Items, props.OnAttachmentPress)
			case "markdown":
				if strings.TrimSpace(seg.Text) != "" {
					renderMarkdownChunk(p, seg.Text, props, dir, seenIssues, &taskCounter, width)
				}
			}
		}
	})
}

type mdRenderCtx struct {
	textColor    style.Color
	inListItem   bool
	inBlockquote bool
	isFirstBlock bool
	blockIdx     int
	frozen       bool
	streamEngine *StreamDocEngine
}

func renderMarkdownChunk(
	p design.Palette,
	src string,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	taskCounter *int,
	width float32,
) {
	eng := props.StreamEngine
	if eng == nil {
		eng = NewStreamDocEngine(props.Mentions, props.AllowGenUI || props.AllowWidget)
	} else {
		eng.Configure(props.Mentions, props.AllowGenUI || props.AllowWidget)
	}
	upd := eng.Update(src, props.Streaming, props.Streaming)
	for idx, sblk := range upd.Document.Blocks {
		ctx := mdRenderCtx{
			textColor:    p.Ink,
			isFirstBlock: idx == 0,
			blockIdx:     idx,
			frozen:       sblk.Frozen,
			streamEngine: eng,
		}
		renderStreamDocBlock(p, sblk, upd.OpenFence, props, dir, seenIssues, taskCounter, width, ctx)
	}
}

func renderLeafMarkdown(p design.Palette, source string, width float32) {
	RenderMarkdown(p, VvMarkdownProps{
		Source:      source,
		Size:        MarkdownSizeSm,
		AllowGenUI:  false,
		AllowWidget: false,
		Width:       width,
	})
}

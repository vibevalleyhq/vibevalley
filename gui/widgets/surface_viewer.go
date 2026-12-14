package widgets

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymd "github.com/egoist/mygo/ui/markdown"
	"vibevalley.dev/vibevalley/gui/design"
)

// PapertrailsMarkdownOptions returns MyGo's official markdown.View options styled
// with VibeValley's Papertrails typography and semantic palette tokens.
func PapertrailsMarkdownOptions(p design.Palette) *mymd.Options {
	return &mymd.Options{
		Theme: &mymd.Theme{
			FontSize:            13.5,
			Font:                design.DefaultTypography.Sans,
			CodeFont:            design.DefaultTypography.Mono,
			LineHeight:          1.55,
			CodeLineHeight:      1.4,
			Text:                p.Ink,
			Muted:               p.Muted,
			Link:                p.Accent,
			Strong:              p.Ink,
			Code:                p.Ink,
			CodeBackground:      p.CodeBg,
			CodeBlockBackground: p.CodeBg,
			CodeBlockBorder:     p.Line,
			QuoteBar:            p.LineStrong,
			QuoteText:           p.Muted,
			Rule:                p.Line,
			TableBorder:         p.Line,
			TableHeader:         p.Side,
			Checkbox:            p.Accent,
		},
	}
}

// ViewerMode selects how ViewerSurface displays its content.
type ViewerMode uint8

const (
	ViewerSource ViewerMode = iota
	ViewerDiff
	ViewerMarkdown
)

// ViewerSurfaceState holds reactive view-mode and search filter signals for ViewerSurface.
type ViewerSurfaceState struct {
	Mode        *myui.Signal[ViewerMode]
	SearchQuery *myui.Signal[string]
	ShowSearch  *myui.Signal[bool]
	Scroll      *myui.ScrollState
}

// NewViewerSurfaceState initializes reactive signals for ViewerSurface.
func NewViewerSurfaceState(initial ViewerMode) *ViewerSurfaceState {
	return &ViewerSurfaceState{
		Mode:        myui.NewSignal(initial),
		SearchQuery: myui.NewSignal(""),
		ShowSearch:  myui.NewSignal(false),
		Scroll:      myui.NewScrollState(),
	}
}

// ViewerSurfaceOptions configures the File / Diff / Markdown viewer surface.
type ViewerSurfaceOptions struct {
	FilePath    string
	Language    string
	Content     string
	OldContent  string
	DiffLines   []DiffLine
	Highlight   LineHighlighter
	LayoutCache *design.LayoutCache
	Width       float32
	OnCopy      func(text string)
	OnClose     func()
}

// ViewerSurface renders a unified File / Diff / Markdown viewer pane with header toolbar,
// reactive mode toggles, search bar, and scrollable GPU body.
func ViewerSurface(p design.Palette, state *ViewerSurfaceState, opts ViewerSurfaceOptions) myui.Element {
	if state == nil {
		state = NewViewerSurfaceState(ViewerSource)
	}
	width := opts.Width
	if width <= 0 {
		width = 680
	}

	return myui.Column().
		Label("viewer-surface").
		Style(
			style.Grow(1),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(design.DefaultRadii.MD),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// Header chrome
			myui.Row().Style(
				style.Height(36),
				style.PaddingX(10),
				style.Gap(8),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.Background(p.Side),
			).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					design.FileIcon(opts.FilePath, false, false, 14, p)
					title := opts.FilePath
					if title == "" {
						title = "Untitled"
					}
					myui.Text(title).Style(
						style.Font(design.DefaultTypography.Mono),
						style.FontSize(design.DefaultTypography.SizeXS.Size),
						style.FontWeight(design.FontWeightRegular),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
					if opts.Language != "" {
						design.Tag(opts.Language, design.TagToneNeutral, p)
					}
				})
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					design.IconToggleButton("file", 13, "Source view", false, p).OnClick(func() {
						state.Mode.Set(ViewerSource)
					})
					if opts.OldContent != "" || len(opts.DiffLines) > 0 {
						design.IconToggleButton("diff", 13, "Diff view", false, p).OnClick(func() {
							state.Mode.Set(ViewerDiff)
						})
					}
					if opts.Language == "markdown" || opts.Language == "md" || state.Mode.Peek() == ViewerMarkdown {
						design.IconToggleButton("notes", 13, "Markdown preview", false, p).OnClick(func() {
							state.Mode.Set(ViewerMarkdown)
						})
					}
					design.IconButton("search", "Find in file", false, p).OnClick(func() {
						state.ShowSearch.Set(!state.ShowSearch.Get())
					})
					if opts.OnCopy != nil {
						design.IconButton("copy", "Copy content", false, p).OnClick(func() {
							opts.OnCopy(opts.Content)
						})
					}
					if opts.OnClose != nil {
						design.IconButton("close", "Close viewer", false, p).OnClick(opts.OnClose)
					}
				})
			})
			design.Divider(p)

			myui.Show(state.ShowSearch, func() {
				myui.Box().Style(style.PaddingX(10), style.PaddingY(6), style.Background(p.Side)).Children(func() {
					design.SearchField(state.SearchQuery, "Filter / find...", p)
				})
				design.Divider(p)
			})

			sv := design.ScrollContainer(p, func() {
				myui.Box().Style(style.Padding(12)).Children(func() {
					myui.Dynamic(func() {
						switch state.Mode.Get() {
						case ViewerDiff:
							lines := opts.DiffLines
							if lines == nil {
								lines = ComputeLineDiff(opts.OldContent, opts.Content)
							}
							DiffView(p, DiffViewOptions{Lines: lines, ContextLines: 3})
						case ViewerMarkdown:
							mymd.View(opts.Content, PapertrailsMarkdownOptions(p)).Style(
								style.Width(style.Percent(100)),
								style.MaxWidth(max(float32(200), width-24)),
							)
						default:
							CodeBlock(p, CodeBlockOptions{
								Language:        opts.Language,
								Code:            opts.Content,
								Highlight:       opts.Highlight,
								ShowLineNumbers: true,
								OnCopy:          opts.OnCopy,
							})
						}
					})
				})
			})
			if state.Scroll != nil {
				sv.TrackScroll(state.Scroll)
			}
			sv.Style(style.Grow(1))
		})
}

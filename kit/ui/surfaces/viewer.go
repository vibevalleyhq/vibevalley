package surfaces

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymd "github.com/egoist/mygo/ui/markdown"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

// PapertrailsMarkdownOptions returns MyGo's official markdown.View options styled
// with VibeValley's Papertrails typography and semantic palette tokens.
func PapertrailsMarkdownOptions(p components.Palette) *mymd.Options {
	return &mymd.Options{
		Theme: &mymd.Theme{
			FontSize:            13.5,
			Font:                components.DefaultTypography.Sans,
			CodeFont:            components.DefaultTypography.Mono,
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
}

// NewViewerSurfaceState initializes reactive signals for ViewerSurface.
func NewViewerSurfaceState(initial ViewerMode) *ViewerSurfaceState {
	return &ViewerSurfaceState{
		Mode:        myui.NewSignal(initial),
		SearchQuery: myui.NewSignal(""),
		ShowSearch:  myui.NewSignal(false),
	}
}

// ViewerSurfaceOptions configures the File / Diff / Markdown viewer surface.
type ViewerSurfaceOptions struct {
	FilePath    string
	Language    string
	Content     string
	OldContent  string
	DiffLines   []widgets.DiffLine
	Highlight   widgets.LineHighlighter
	LayoutCache *components.LayoutCache
	Width       float32
	OnCopy      func(text string)
	OnClose     func()
}

// ViewerSurface renders a unified File / Diff / Markdown viewer pane with header toolbar,
// reactive mode toggles, search bar, and scrollable GPU body.
func ViewerSurface(p components.Palette, state *ViewerSurfaceState, opts ViewerSurfaceOptions) myui.Element {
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
			style.Radius(components.DefaultRadii.MD),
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
					components.FileIcon(opts.FilePath, false, false, 14, p)
					title := opts.FilePath
					if title == "" {
						title = "Untitled"
					}
					myui.Text(title).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(components.DefaultTypography.SizeXS.Size),
						style.FontWeight(500),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
					if opts.Language != "" {
						components.PillBadge(opts.Language, p)
					}
				})
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					components.IconToggleButton("file", 13, "Source view", false, p).OnClick(func() {
						state.Mode.Set(ViewerSource)
					})
					if opts.OldContent != "" || len(opts.DiffLines) > 0 {
						components.IconToggleButton("diff", 13, "Diff view", false, p).OnClick(func() {
							state.Mode.Set(ViewerDiff)
						})
					}
					if opts.Language == "markdown" || opts.Language == "md" || state.Mode.Peek() == ViewerMarkdown {
						components.IconToggleButton("notes", 13, "Markdown preview", false, p).OnClick(func() {
							state.Mode.Set(ViewerMarkdown)
						})
					}
					components.IconButton("search", "Find in file", false, p).OnClick(func() {
						state.ShowSearch.Set(!state.ShowSearch.Get())
					})
					if opts.OnCopy != nil {
						components.IconButton("copy", "Copy content", false, p).OnClick(func() {
							opts.OnCopy(opts.Content)
						})
					}
					if opts.OnClose != nil {
						components.IconButton("close", "Close viewer", false, p).OnClick(opts.OnClose)
					}
				})
			})
			components.Divider(p)

			myui.Show(state.ShowSearch, func() {
				myui.Box().Style(style.PaddingX(10), style.PaddingY(6), style.Background(p.Side)).Children(func() {
					components.SearchField(state.SearchQuery, "Filter / find...", p)
				})
				components.Divider(p)
			})

			components.ScrollContainer(p, func() {
				myui.Box().Style(style.Padding(12)).Children(func() {
					myui.Dynamic(func() {
						switch state.Mode.Get() {
						case ViewerDiff:
							lines := opts.DiffLines
							if lines == nil {
								lines = widgets.ComputeLineDiff(opts.OldContent, opts.Content)
							}
							widgets.DiffView(p, widgets.DiffViewOptions{Lines: lines, ContextLines: 3})
						case ViewerMarkdown:
							mymd.View(opts.Content, PapertrailsMarkdownOptions(p)).Style(
								style.Width(style.Percent(100)),
								style.MaxWidth(max(float32(200), width-24)),
							)
						default:
							widgets.CodeBlock(p, widgets.CodeBlockOptions{
								Language:        opts.Language,
								Code:            opts.Content,
								Highlight:       opts.Highlight,
								ShowLineNumbers: true,
								OnCopy:          opts.OnCopy,
							})
						}
					})
				})
			}).Style(style.Grow(1))
		})
}

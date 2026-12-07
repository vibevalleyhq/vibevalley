package rich

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/markdown"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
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
		return 20.5
	case MarkdownSizeDoc:
		return 24.5
	default:
		return 23.0
	}
}

// RootGapPt returns vertical block spacing.
func (s VvMarkdownSize) RootGapPt() float32 {
	switch s {
	case MarkdownSizeSm:
		return 4.0
	case MarkdownSizeDoc:
		return 10.0
	default:
		return 6.0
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

// ResolvedMarkdownImageKind classifies a resolved Markdown image destination.
type ResolvedMarkdownImageKind uint8

const (
	ResolvedImageMissing ResolvedMarkdownImageKind = iota
	ResolvedImageRemote
	ResolvedImageLocalFile
)

// ResolvedMarkdownImage is the result of resolving a Markdown image src against BaseDir.
type ResolvedMarkdownImage struct {
	Kind ResolvedMarkdownImageKind
	URI  string
	Path string
	Raw  string
}

// ResolveMarkdownImageSrc resolves a Markdown image src (remote URL, data:, asset:/, file://,
// absolute path, or relative path against baseDir) into a verified destination or Missing.
func ResolveMarkdownImageSrc(rawSrc, baseDir string) ResolvedMarkdownImage {
	trimmed := strings.TrimSpace(rawSrc)
	if trimmed == "" {
		return ResolvedMarkdownImage{Kind: ResolvedImageMissing, Raw: ""}
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "data:") ||
		strings.HasPrefix(lower, "asset:/") {
		return ResolvedMarkdownImage{Kind: ResolvedImageRemote, URI: trimmed}
	}
	if strings.HasPrefix(lower, "file://") {
		if parsed, ok := ParseFileURL(trimmed); ok {
			if found, ok := resolveReadableLocalFile(parsed.Path); ok {
				return ResolvedMarkdownImage{Kind: ResolvedImageLocalFile, Path: found, URI: found}
			}
		}
		return ResolvedMarkdownImage{Kind: ResolvedImageMissing, Raw: trimmed}
	}
	if isAbsoluteFilePath(trimmed) {
		if found, ok := resolveLocalCandidate(trimmed, ""); ok {
			return ResolvedMarkdownImage{Kind: ResolvedImageLocalFile, Path: found, URI: found}
		}
		return ResolvedMarkdownImage{Kind: ResolvedImageMissing, Raw: trimmed}
	}
	if dir := strings.TrimSpace(baseDir); dir != "" {
		if found, ok := resolveLocalCandidate(trimmed, dir); ok {
			return ResolvedMarkdownImage{Kind: ResolvedImageLocalFile, Path: found, URI: found}
		}
	}
	return ResolvedMarkdownImage{Kind: ResolvedImageMissing, Raw: trimmed}
}

func resolveReadableLocalFile(candidate string) (string, bool) {
	abs, err := filepath.Abs(candidate)
	if err != nil {
		return "", false
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	info, err := os.Stat(abs)
	if err != nil || info.IsDir() {
		return "", false
	}
	f, err := os.Open(abs)
	if err != nil {
		return "", false
	}
	_ = f.Close()
	return abs, true
}

func resolveLocalCandidate(raw, baseDir string) (string, bool) {
	join := func(seg string) string {
		if baseDir != "" {
			return filepath.Join(baseDir, seg)
		}
		return seg
	}
	if found, ok := resolveReadableLocalFile(join(raw)); ok {
		return found, true
	}
	stripped := raw
	if idx := strings.IndexAny(raw, "?#"); idx >= 0 {
		stripped = raw[:idx]
	}
	if stripped != raw {
		if found, ok := resolveReadableLocalFile(join(stripped)); ok {
			return found, true
		}
	}
	decoded := percentDecodeLossy(stripped)
	if decoded != stripped {
		if found, ok := resolveReadableLocalFile(join(decoded)); ok {
			return found, true
		}
	}
	return "", false
}

// ParsedKpiItem is one metric tile decoded from a ```kpi fenced block.
type ParsedKpiItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Delta string `json:"delta,omitempty"`
	Tone  string `json:"tone,omitempty"`
}

// ParsedCallout is a callout card decoded from a ```callout fenced block.
type ParsedCallout struct {
	Tone  string `json:"tone,omitempty"`
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
	Body  string `json:"body,omitempty"`
	Msg   string `json:"message,omitempty"`
}

// EffectiveText returns the first non-empty body field on ParsedCallout.
func (c ParsedCallout) EffectiveText() string {
	if strings.TrimSpace(c.Text) != "" {
		return c.Text
	}
	if strings.TrimSpace(c.Body) != "" {
		return c.Body
	}
	return c.Msg
}

// ParseKpiBlock decodes a ```kpi fenced block (JSON object `{items:[...]}`, JSON array,
// or concise `Label: Value` lines).
func ParseKpiBlock(raw string) ([]ParsedKpiItem, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false
	}
	var env struct {
		Items []ParsedKpiItem `json:"items"`
	}
	if err := json.Unmarshal([]byte(trimmed), &env); err == nil && len(env.Items) > 0 {
		return env.Items, true
	}
	var items []ParsedKpiItem
	if err := json.Unmarshal([]byte(trimmed), &items); err == nil && len(items) > 0 {
		return items, true
	}
	for _, line := range strings.Split(trimmed, "\n") {
		l := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "-*•"))
		if l == "" {
			continue
		}
		label, rest, ok := strings.Cut(l, ":")
		if !ok {
			label, rest, ok = strings.Cut(l, "：")
		}
		if ok {
			label = strings.TrimSpace(label)
			rest = strings.TrimSpace(rest)
			if label != "" && rest != "" {
				items = append(items, ParsedKpiItem{Label: label, Value: rest})
			}
		}
	}
	if len(items) == 0 {
		return nil, false
	}
	return items, true
}

// ParseCalloutBlock decodes a ```callout fenced block (JSON object or plain prose).
func ParseCalloutBlock(raw string) (ParsedCallout, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedCallout{}, false
	}
	var parsed ParsedCallout
	if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
		if strings.TrimSpace(parsed.EffectiveText()) != "" || strings.TrimSpace(parsed.Title) != "" {
			return parsed, true
		}
	}
	return ParsedCallout{Text: trimmed}, true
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
	Source         string
	Size           VvMarkdownSize
	BaseDir        string
	Mentions       bool
	Streaming      bool
	AllowGenUI     bool
	AllowWidget    bool
	Selectable     bool
	Width          float32
	Highlight      widgets.LineHighlighter
	Cache          *components.LayoutCache
	StreamEngine   *StreamDocEngine
	IssueDirectory *IssueDirectory
	I18n           *VvI18n

	OnLinkPress         func(VvLinkPressEvent)
	OnIssuePress        func(VvIssuePressEvent)
	OnMentionPress      func(VvMentionPressEvent)
	OnNotePress         func(VvNotePressEvent)
	OnTaskPress         func(VvTaskPressEvent)
	OnCodeCopy          func(code string)
	OnDiagramPress      func(source string)
	OnGenUIAction       func(VvGenUiActionEvent)
	OnWidgetStateChange func(VvWidgetStateEvent)
	OnWidgetAction      func(VvWidgetActionEvent)
	OnAttachmentPress   func(VvMarkdownAttachmentImage)
}

// VvMarkdown renders rich VibeValley Markdown onto native mygo/ui GPU widgets.
func VvMarkdown(p components.Palette, props VvMarkdownProps) myui.Element {
	return RenderMarkdown(p, props)
}

// RenderMarkdown renders VibeValley Markdown supporting GFM headings, paragraphs,
// Shiki-highlighted code blocks, tables, interactive task lists, `#N` issue chips,
// `@mention` pills, `[[note:...]]` note cards, `file://` links, attachment image previews,
// KPIs, callouts, charts, Mermaid diagrams, JSON canvas, GenUI, and JS widgets.
func RenderMarkdown(p components.Palette, props VvMarkdownProps) myui.Element {
	width := props.Width
	if width <= 0 {
		width = 640
	}
	dir := props.IssueDirectory
	if dir == nil {
		dir = defaultIssueDirectory
	}
	tr := props.I18n
	if tr == nil {
		tr = defaultI18n
	}

	seenIssues := make(map[uint32]bool)
	taskCounter := 0

	segments := SplitAttachmentImages(props.Source)
	return myui.Column().Style(
		style.Gap(props.Size.RootGapPt()),
		style.Width(width),
	).Children(func() {
		if len(segments) == 0 && strings.TrimSpace(props.Source) != "" {
			renderMarkdownChunk(p, props.Source, props, dir, tr, seenIssues, &taskCounter, width)
			return
		}
		for _, seg := range segments {
			switch seg.Kind {
			case "images":
				renderAttachmentImageStrip(p, seg.Items, tr, props.OnAttachmentPress)
			case "markdown":
				if strings.TrimSpace(seg.Text) != "" {
					renderMarkdownChunk(p, seg.Text, props, dir, tr, seenIssues, &taskCounter, width)
				}
			}
		}
	})
}

func renderMarkdownChunk(
	p components.Palette,
	src string,
	props VvMarkdownProps,
	dir *IssueDirectory,
	tr *VvI18n,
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
	for _, sblk := range upd.Document.Blocks {
		renderStreamDocBlock(p, sblk, upd.OpenFence, props, dir, tr, seenIssues, taskCounter, width)
	}
}

func renderStreamDocBlock(
	p components.Palette,
	sblk StreamDocBlock,
	openFence *markdown.TrailingOpenFence,
	props VvMarkdownProps,
	dir *IssueDirectory,
	tr *VvI18n,
	seenIssues map[uint32]bool,
	taskCounter *int,
	width float32,
) {
	if sblk.CustomKind == CustomLiveFence {
		body := sblk.Block.Code
		lang := sblk.LiveLang
		if openFence != nil {
			body = openFence.Body
			lang = openFence.Language
		}
		renderFencedCustomOrCode(p, lang, body, true, props, width)
		return
	}

	if sblk.CustomKind != CustomNone {
		renderFencedCustomOrCode(p, sblk.Block.Language, sblk.Block.Code, false, props, width)
		return
	}

	blk := sblk.Block
	switch blk.Kind {
	case markdown.BlockHeading:
		level := max(1, min(6, blk.Level))
		pt := props.Size.HeadingPt(level)
		weight := 600
		if level == 1 {
			weight = 700
		}
		fg := p.Ink
		if level == 6 {
			fg = p.Muted
		}
		myui.Column().Style(style.Gap(4), style.MarginTop(6)).Children(func() {
			renderRichInlines(p, blk.Inlines, pt, weight, fg, props, dir, tr, seenIssues, width)
			if props.Size.IsDoc() && (level == 1 || level == 2) {
				components.Divider(p)
			}
		})

	case markdown.BlockParagraph:
		renderRichInlines(p, blk.Inlines, props.Size.BodyPt(), 400, p.Ink, props, dir, tr, seenIssues, width)

	case markdown.BlockCodeBlock:
		widgets.CodeBlock(p, widgets.CodeBlockOptions{
			Language:        blk.Language,
			Code:            strings.TrimSuffix(blk.Code, "\n"),
			Highlight:       props.Highlight,
			ShowLineNumbers: true,
			OnCopy:          props.OnCodeCopy,
		})

	case markdown.BlockBlockquote:
		renderBlockquoteOrAlert(p, blk, props, dir, tr, seenIssues, taskCounter, width)

	case markdown.BlockList:
		renderListBlock(p, blk, props, dir, tr, seenIssues, taskCounter, width)

	case markdown.BlockTable:
		renderTableBlock(p, blk, props, dir, tr, seenIssues, width)

	case markdown.BlockThematicBreak:
		myui.Box().Style(
			style.Height(1),
			style.MarginY(6),
			style.Width(style.Percent(100)),
			style.Background(p.Line),
		)

	case markdown.BlockMath:
		myui.Box().Style(
			style.PaddingX(10),
			style.PaddingY(8),
			style.Radius(6),
			style.Background(p.CodeBg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.Text(blk.Math).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(props.Size.BodyPt()-1),
				style.TextColor(p.Ink),
			)
		})

	case markdown.BlockHTML:
		if strings.TrimSpace(blk.Raw) != "" {
			myui.Text(strings.TrimSpace(blk.Raw)).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(props.Size.BodyPt()-1.5),
				style.TextColor(p.Muted),
			)
		}
	}
}

func renderFencedCustomOrCode(
	p components.Palette,
	lang, code string,
	streaming bool,
	props VvMarkdownProps,
	width float32,
) {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "kpi":
		raw := code
		if streaming {
			if repaired, ok := markdown.RepairPartialJSON(code); ok {
				raw = repaired
			} else {
				return
			}
		}
		renderKpiBlock(p, raw)
	case "callout":
		raw := code
		if streaming {
			if repaired, ok := markdown.RepairPartialJSON(code); ok {
				raw = repaired
			} else {
				return
			}
		}
		renderCalloutBlock(p, raw)
	case "chart":
		renderChartBlock(p, code, "", width)
	case "mermaid":
		renderDiagramBlock(p, code, width, props.OnDiagramPress)
	case "canvas":
		renderCanvasBlock(p, code, width)
	case "genui":
		if props.AllowGenUI {
			VvGenUi(p, VvGenUiProps{
				Spec:      code,
				Streaming: streaming,
				Width:     width,
				OnAction:  props.OnGenUIAction,
			})
			return
		}
		widgets.CodeBlock(p, widgets.CodeBlockOptions{
			Language:        "genui",
			Code:            strings.TrimSuffix(code, "\n"),
			Highlight:       props.Highlight,
			ShowLineNumbers: true,
			OnCopy:          props.OnCodeCopy,
		})
	case "widget":
		if props.AllowWidget && !streaming {
			wProps := decodeFencedWidget(code, width, props)
			VvWidget(p, wProps)
			return
		}
		if streaming && props.AllowWidget {
			return
		}
		widgets.CodeBlock(p, widgets.CodeBlockOptions{
			Language:        "widget",
			Code:            strings.TrimSuffix(code, "\n"),
			Highlight:       props.Highlight,
			ShowLineNumbers: true,
			OnCopy:          props.OnCodeCopy,
		})
	default:
		widgets.CodeBlock(p, widgets.CodeBlockOptions{
			Language:        lang,
			Code:            strings.TrimSuffix(code, "\n"),
			Highlight:       props.Highlight,
			ShowLineNumbers: true,
			OnCopy:          props.OnCodeCopy,
		})
	}
}

func decodeFencedWidget(raw string, width float32, mdProps VvMarkdownProps) VvWidgetProps {
	out := VvWidgetProps{
		WidgetID:      "md_widget",
		Source:        raw,
		Width:         width,
		I18n:          mdProps.I18n,
		OnStateChange: mdProps.OnWidgetStateChange,
		OnAction:      mdProps.OnWidgetAction,
	}
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") {
		return out
	}
	var env struct {
		Title    string                     `json:"title"`
		Source   string                     `json:"source"`
		Props    json.RawMessage            `json:"props"`
		State    map[string]json.RawMessage `json:"state"`
		TaskMode bool                       `json:"taskMode"`
	}
	if err := json.Unmarshal([]byte(trimmed), &env); err == nil && strings.TrimSpace(env.Source) != "" {
		out.Title = env.Title
		out.Source = env.Source
		out.PropsJSON = string(env.Props)
		out.InitialState = env.State
		out.TaskMode = env.TaskMode
	}
	return out
}

func renderKpiBlock(p components.Palette, raw string) {
	items, ok := ParseKpiBlock(raw)
	if !ok {
		myui.Text(strings.TrimSpace(raw)).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(14),
			style.TextColor(p.Ink),
		)
		return
	}
	myui.Row().Style(style.Gap(8), style.Wrap(true), style.MarginY(4)).Children(func() {
		for _, item := range items {
			it := item
			myui.Column().Style(
				style.Gap(2),
				style.PaddingX(12),
				style.PaddingY(8),
				style.MinWidth(112),
				style.Radius(8),
				style.Background(p.Side),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Text(it.Label).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.TextColor(p.Muted),
				)
				myui.Text(it.Value).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(18),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				if strings.TrimSpace(it.Delta) != "" {
					myui.Text(it.Delta).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11.5),
						style.TextColor(kpiToneColor(it.Tone, p)),
					)
				}
			})
		}
	})
}

func kpiToneColor(tone string, p components.Palette) style.Color {
	switch strings.ToLower(strings.TrimSpace(tone)) {
	case "ok", "positive", "success", "good":
		return p.OkInk
	case "warn", "warning":
		return p.WarnInk
	case "bad", "danger", "error":
		return p.Berry
	case "info", "accent":
		return p.Water
	default:
		return p.Muted
	}
}

func renderCalloutBlock(p components.Palette, raw string) {
	callout, ok := ParseCalloutBlock(raw)
	if !ok {
		myui.Text(strings.TrimSpace(raw)).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(14),
			style.TextColor(p.Ink),
		)
		return
	}
	border, bg, titleFG := calloutToneColors(callout.Tone, p)
	myui.Row().Style(
		style.MarginY(4),
		style.Radius(8),
		style.Background(bg),
		style.Overflow(style.Clip),
	).Children(func() {
		myui.Box().Style(style.Width(3), style.Background(border))
		myui.Column().Style(style.Grow(1), style.Gap(4), style.PaddingX(12), style.PaddingY(10)).Children(func() {
			if strings.TrimSpace(callout.Title) != "" {
				myui.Text(callout.Title).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(titleFG),
				)
			}
			if body := callout.EffectiveText(); strings.TrimSpace(body) != "" {
				myui.Text(body).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13.5),
					style.TextColor(p.Ink),
				)
			}
		})
	})
}

func calloutToneColors(tone string, p components.Palette) (border, bg, titleFG style.Color) {
	switch strings.ToLower(strings.TrimSpace(tone)) {
	case "tip", "ok", "success", "positive":
		return p.Accent, p.OkSoft, p.OkInk
	case "warn", "warning":
		return p.Wheat, p.WarnSoft, p.WarnInk
	case "danger", "bad", "error", "caution":
		return p.Berry, p.BadSoft, p.Berry
	case "info", "note":
		return p.Water, p.Side, p.Water
	default:
		return p.LineStrong, p.Side, p.Ink
	}
}

func renderBlockquoteOrAlert(
	p components.Palette,
	blk markdown.Block,
	props VvMarkdownProps,
	dir *IssueDirectory,
	tr *VvI18n,
	seenIssues map[uint32]bool,
	taskCounter *int,
	width float32,
) {
	if alertKind, restChildren, ok := extractGitHubAlert(blk.Children); ok {
		border, bg, titleFG := calloutToneColors(alertKind, p)
		innerW := max(float32(120), width-28)
		myui.Row().Style(
			style.MarginY(4),
			style.Radius(8),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border.Alpha(0.4)),
			style.Overflow(style.Clip),
		).Children(func() {
			myui.Box().Style(style.Width(3), style.Background(border))
			myui.Column().Style(style.Grow(1), style.Gap(4), style.PaddingX(12), style.PaddingY(8)).Children(func() {
				myui.Text(strings.ToUpper(alertKind)).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.FontWeight(600),
					style.TextColor(titleFG),
				)
				for _, ch := range restChildren {
					renderStreamDocBlock(p, StreamDocBlock{Block: ch}, nil, props, dir, tr, seenIssues, taskCounter, innerW)
				}
			})
		})
		return
	}

	innerW := max(float32(120), width-20)
	barColor := p.Line
	if props.Size.IsDoc() {
		barColor = p.LineStrong
	}
	myui.Row().Style(style.Gap(10), style.MarginY(4)).Children(func() {
		myui.Box().Style(style.Width(3), style.Background(barColor), style.Radius(1.5))
		myui.Column().Style(style.Grow(1), style.Gap(6)).Children(func() {
			for _, ch := range blk.Children {
				renderStreamDocBlock(p, StreamDocBlock{Block: ch}, nil, props, dir, tr, seenIssues, taskCounter, innerW)
			}
		})
	})
}

func extractGitHubAlert(children []markdown.Block) (string, []markdown.Block, bool) {
	if len(children) == 0 || children[0].Kind != markdown.BlockParagraph || len(children[0].Inlines) == 0 {
		return "", nil, false
	}
	firstPlain := markdown.InlinesPlainText(children[0].Inlines)
	trimmed := strings.TrimSpace(firstPlain)
	for _, tag := range []struct {
		prefix string
		kind   string
	}{
		{"[!NOTE]", "note"},
		{"[!TIP]", "tip"},
		{"[!IMPORTANT]", "info"},
		{"[!WARNING]", "warning"},
		{"[!CAUTION]", "caution"},
	} {
		if strings.HasPrefix(strings.ToUpper(trimmed), tag.prefix) {
			after := strings.TrimSpace(trimmed[len(tag.prefix):])
			var rest []markdown.Block
			if after != "" {
				rest = append(rest, markdown.Block{
					Kind:    markdown.BlockParagraph,
					Inlines: []markdown.Inline{{Kind: markdown.InlineText, Text: after}},
				})
			}
			rest = append(rest, children[1:]...)
			return tag.kind, rest, true
		}
	}
	return "", nil, false
}

func renderListBlock(
	p components.Palette,
	blk markdown.Block,
	props VvMarkdownProps,
	dir *IssueDirectory,
	tr *VvI18n,
	seenIssues map[uint32]bool,
	taskCounter *int,
	width float32,
) {
	startIdx := blk.Start
	if startIdx <= 0 {
		startIdx = 1
	}
	innerW := max(float32(100), width-36)

	myui.Column().Style(style.Gap(4), style.PaddingLeft(6)).Children(func() {
		for idx, item := range blk.Items {
			it := item
			myui.Row().Style(style.Gap(8), style.Align(style.Start)).Children(func() {
				if it.Task {
					taskIdx := *taskCounter
					*taskCounter++
					checked := it.Checked
					marker := "☐"
					color := p.Muted
					if checked {
						marker = "☑"
						color = p.Accent
					}
					btn := myui.ButtonBase().Style(
						style.Width(20),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Cursor(style.CursorPointer),
					).Label(fmt.Sprintf("task-%d", taskIdx))
					if props.OnTaskPress != nil {
						btn = btn.OnClick(func() {
							props.OnTaskPress(VvTaskPressEvent{
								Index:   taskIdx,
								Checked: !checked,
							})
						})
					}
					btn.Children(func() {
						myui.Text(marker).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(props.Size.BodyPt()),
							style.TextColor(color),
							style.NoWrap(true),
						)
					})
				} else {
					marker := "•"
					if blk.Ordered {
						marker = fmt.Sprintf("%d.", startIdx+idx)
					}
					myui.Text(marker).Style(
						style.Width(20),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(props.Size.BodyPt()),
						style.TextColor(p.Muted),
						style.NoWrap(true),
					)
				}

				myui.Column().Style(style.Grow(1), style.Gap(4)).Children(func() {
					for _, childBlk := range it.Blocks {
						renderStreamDocBlock(p, StreamDocBlock{Block: childBlk}, nil, props, dir, tr, seenIssues, taskCounter, innerW)
					}
				})
			})
		}
	})
}

func renderTableBlock(
	p components.Palette,
	blk markdown.Block,
	props VvMarkdownProps,
	dir *IssueDirectory,
	tr *VvI18n,
	seenIssues map[uint32]bool,
	width float32,
) {
	tableSize := float32(13.0)
	if props.Size.IsDoc() {
		tableSize = 13.5
	}
	colCount := max(1, len(blk.Header))
	cellW := max(float32(60), (width-24)/float32(colCount))

	myui.Column().Style(
		style.MarginY(6),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(6),
		style.Overflow(style.Clip),
	).Children(func() {
		if len(blk.Header) > 0 {
			myui.Row().Style(style.Background(p.Side), style.PaddingX(10), style.PaddingY(7), style.Gap(8)).Children(func() {
				for i, cell := range blk.Header {
					align := markdownTableAlign(blk.Alignments, i)
					myui.Column().Style(style.Grow(1), style.Align(align)).Children(func() {
						renderRichInlines(p, cell.Inlines, tableSize, 600, p.Ink, props, dir, tr, seenIssues, cellW)
					})
				}
			})
		}
		for rIdx, row := range blk.Rows {
			components.Divider(p)
			rowAttrs := []style.Attr{style.PaddingX(10), style.PaddingY(6), style.Gap(8)}
			if rIdx%2 == 1 {
				rowAttrs = append(rowAttrs, style.Background(p.Hover))
			}
			myui.Row().Style(rowAttrs...).Children(func() {
				for i, cell := range row {
					align := markdownTableAlign(blk.Alignments, i)
					myui.Column().Style(style.Grow(1), style.Align(align)).Children(func() {
						renderRichInlines(p, cell.Inlines, tableSize, 400, p.Ink, props, dir, tr, seenIssues, cellW)
					})
				}
			})
		}
	})
}

func markdownTableAlign(aligns []markdown.TableAlign, idx int) style.Alignment {
	if idx < 0 || idx >= len(aligns) {
		return style.Start
	}
	switch aligns[idx] {
	case markdown.AlignCenter:
		return style.Center
	case markdown.AlignRight:
		return style.End
	default:
		return style.Start
	}
}

type inlineStyle struct {
	fontSize float32
	weight   int
	italic   bool
	strike   bool
	code     bool
	color    style.Color
}

// renderRichInlines renders a slice of kit/markdown.Inline nodes inside mygo/ui RichText so
// styled words, clickable `#N` issue chips, `@mention` pills, `[[note:...]]` cards,
// `file://` links, and standard links wrap naturally together on one baseline.
func renderRichInlines(
	p components.Palette,
	inlines []markdown.Inline,
	fontSize float32,
	weight int,
	color style.Color,
	props VvMarkdownProps,
	dir *IssueDirectory,
	tr *VvI18n,
	seenIssues map[uint32]bool,
	width float32,
) {
	if len(inlines) == 0 {
		return
	}
	baseStyle := inlineStyle{fontSize: fontSize, weight: weight, color: color}

	rt := myui.RichText(func() {
		var walk func(nodes []markdown.Inline, st inlineStyle)
		walk = func(nodes []markdown.Inline, st inlineStyle) {
			for _, n := range nodes {
				switch n.Kind {
				case markdown.InlineText:
					tokens := ScanInlineEntities(n.Text, props.Mentions)
					for _, tok := range tokens {
						switch tok.Kind {
						case InlineEntityText:
							if tok.Text != "" {
								emitInlineText(tok.Text, st, p)
							}
						case InlineEntityIssue:
							compact := seenIssues[tok.IssueNumber]
							seenIssues[tok.IssueNumber] = true
							RenderIssueChip(p, tok.IssueNumber, compact, dir, tr, func(num uint32) {
								if props.OnIssuePress != nil {
									props.OnIssuePress(VvIssuePressEvent{Number: num})
								}
							})
						case InlineEntityMention:
							renderMentionPill(p, tok.MentionName, props.OnMentionPress)
						case InlineEntityNote:
							renderNoteCardPill(p, tok.NoteID, tok.NoteLabel, props.OnNotePress, props.OnLinkPress)
						case InlineEntityFileLink:
							if tok.FileURL != nil {
								RenderFileLink(p, *tok.FileURL, "", func(u string) {
									if props.OnLinkPress != nil {
										props.OnLinkPress(VvLinkPressEvent{URL: u})
									}
								})
							}
						}
					}

				case markdown.InlineRawHTML:
					if n.Text != "" {
						emitInlineText(n.Text, st, p)
					}

				case markdown.InlineCode, markdown.InlineMath:
					cst := st
					cst.code = true
					emitInlineText(n.Text, cst, p)

				case markdown.InlineStrong:
					nst := st
					nst.weight = 700
					walk(n.Children, nst)

				case markdown.InlineEmphasis:
					nst := st
					nst.italic = true
					walk(n.Children, nst)

				case markdown.InlineStrikethrough:
					nst := st
					nst.strike = true
					nst.color = p.Muted
					walk(n.Children, nst)

				case markdown.InlineLink:
					label := markdown.InlinesPlainText(n.Children)
					if label == "" {
						label = n.URL
					}
					if parsed, ok := ParseFileURL(n.URL); ok {
						RenderFileLink(p, parsed, label, func(u string) {
							if props.OnLinkPress != nil {
								props.OnLinkPress(VvLinkPressEvent{URL: u})
							}
						})
					} else {
						renderStandardLink(p, label, n.URL, st, props.OnLinkPress)
					}

				case markdown.InlineImage:
					renderMarkdownImageInline(p, n.Alt, n.URL, props.BaseDir, tr, props.OnAttachmentPress, width)

				case markdown.InlineRefNode:
					if n.Ref != nil {
						if n.Ref.Kind == markdown.RefNote {
							renderNoteCardPill(p, n.Ref.ID, n.Ref.Label, props.OnNotePress, props.OnLinkPress)
						} else {
							renderStandardLink(p, n.Ref.Label, n.Ref.ID, st, props.OnLinkPress)
						}
					}

				case markdown.InlineSoftBreak:
					emitInlineText(" ", st, p)

				case markdown.InlineHardBreak:
					emitInlineText("\n", st, p)
				}
			}
		}

		walk(inlines, baseStyle)
	}).Style(
		style.Font(components.DefaultTypography.Sans),
		style.FontSize(fontSize),
		style.FontWeight(weight),
		style.TextColor(color),
	)
	if props.Selectable {
		rt.Selectable()
	}
}

func emitInlineText(text string, st inlineStyle, p components.Palette) {
	attrs := []style.Attr{
		style.Font(components.DefaultTypography.Sans),
		style.FontSize(st.fontSize),
		style.FontWeight(st.weight),
		style.TextColor(st.color),
	}
	if st.italic {
		attrs = append(attrs, style.Italic(true))
	}
	if st.strike {
		attrs = append(attrs, style.Strikethrough(true))
	}
	if st.code {
		attrs = append(attrs,
			style.Font(components.DefaultTypography.Mono),
			style.FontSize(max(11, st.fontSize-1)),
			style.TextColor(p.Ink),
			style.Background(p.InlineCode),
			style.Radius(4),
			style.PaddingX(4),
		)
	}
	myui.Text(text).Style(attrs...)
}

func renderMentionPill(p components.Palette, name string, onPress func(VvMentionPressEvent)) {
	display := "@" + name
	el := myui.ButtonBase().Style(
		style.PaddingX(4),
		style.PaddingY(1),
		style.Radius(4),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
	).Label(display)
	if onPress != nil {
		n := name
		el = el.OnClick(func() {
			onPress(VvMentionPressEvent{Name: n})
		})
	}
	el.Children(func() {
		myui.Text(display).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(components.DefaultTypography.SizeSM.Size),
			style.FontWeight(600),
			style.TextColor(p.Accent),
			style.NoWrap(true),
		)
	})
}

func renderNoteCardPill(
	p components.Palette,
	noteID, label string,
	onNotePress func(VvNotePressEvent),
	onLinkPress func(VvLinkPressEvent),
) {
	urlStr := "/notes/" + noteID
	el := myui.ButtonBase().Style(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.PaddingX(6),
		style.PaddingY(1),
		style.MarginX(2),
		style.Radius(4),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
	).Label(label).Tooltip(urlStr).OnClick(func() {
		if onNotePress != nil {
			onNotePress(VvNotePressEvent{ID: noteID, Label: label, URL: urlStr})
		}
		if onLinkPress != nil {
			onLinkPress(VvLinkPressEvent{URL: urlStr})
		}
	})
	el.Children(func() {
		components.Icon("note", 11, p.Muted)
		myui.Text(label).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(components.DefaultTypography.SizeXS.Size),
			style.FontWeight(500),
			style.TextColor(p.Ink),
			style.NoWrap(true),
		)
	})
}

func renderStandardLink(
	p components.Palette,
	label, href string,
	st inlineStyle,
	onLinkPress func(VvLinkPressEvent),
) {
	el := myui.Text(label).Style(
		style.Font(components.DefaultTypography.Sans),
		style.FontSize(st.fontSize),
		style.FontWeight(st.weight),
		style.TextColor(p.Ink),
		style.Underline(true),
		style.DecorationColor(p.Ink.Alpha(0.42)),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
	).Label(label).Tooltip(href)
	if onLinkPress != nil {
		u := href
		el.OnClick(func() {
			onLinkPress(VvLinkPressEvent{URL: u})
		})
	}
}

func renderMarkdownImageInline(
	p components.Palette,
	alt, rawURL, baseDir string,
	tr *VvI18n,
	onAttachment func(VvMarkdownAttachmentImage),
	width float32,
) {
	if id, ok := ExtractAttachmentID(rawURL); ok {
		renderAttachmentImageStrip(p, []VvMarkdownAttachmentImage{{ID: id, Alt: alt, RawURL: rawURL}}, tr, onAttachment)
		return
	}
	resolved := ResolveMarkdownImageSrc(rawURL, baseDir)
	switch resolved.Kind {
	case ResolvedImageLocalFile:
		if rawBytes, err := os.ReadFile(resolved.Path); err == nil {
			if imgSrc, err := myui.DecodeImage(rawBytes); err == nil && imgSrc != nil {
				w, h, hasDims := ReadLocalImageDimensions(resolved.Path)
				pw, ph := ClampPreviewSize(w, h, hasDims)
				if pw > width {
					scale := width / pw
					pw = width
					ph *= scale
				}
				myui.Box().Style(
					style.Radius(8),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Background(p.Side),
					style.Overflow(style.Clip),
				).Children(func() {
					myui.Image(func() myui.ImageSource { return imgSrc }).Style(style.Width(pw), style.Height(ph))
				})
				return
			}
		}
		renderMissingImageBadge(p, alt, resolved.Path, tr)
	case ResolvedImageRemote:
		renderImageCardFallback(p, alt, resolved.URI, "IMG")
	default:
		renderMissingImageBadge(p, alt, resolved.Raw, tr)
	}
}

func renderAttachmentImageStrip(
	p components.Palette,
	items []VvMarkdownAttachmentImage,
	tr *VvI18n,
	onPress func(VvMarkdownAttachmentImage),
) {
	myui.Row().Style(style.Gap(8), style.Wrap(true), style.MarginY(4)).Children(func() {
		for _, item := range items {
			it := item
			title := strings.TrimSpace(it.Alt)
			if title == "" {
				title = fmt.Sprintf("%s · %s", tr.T("web.base.rich.attachmentLabel"), it.ID)
			}
			el := myui.ButtonBase().Style(
				style.Direction(style.Horizontal),
				style.Align(style.Center),
				style.Gap(8),
				style.PaddingX(10),
				style.PaddingY(6),
				style.Radius(8),
				style.Background(p.Side),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Hover)),
			).Label(title).Tooltip(it.RawURL)
			if onPress != nil {
				el = el.OnClick(func() {
					onPress(it)
				})
			}
			el.Children(func() {
				components.PillBadge("IMG", p)
				myui.Text(title).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(500),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
			})
		}
	})
}

func renderImageCardFallback(p components.Palette, alt, uri, badge string) {
	title := strings.TrimSpace(alt)
	if title == "" {
		title = uri
	}
	myui.Row().Style(
		style.Gap(8),
		style.Align(style.Center),
		style.PaddingX(10),
		style.PaddingY(6),
		style.Radius(8),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		components.PillBadge(badge, p)
		myui.Text(title).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12.5),
			style.TextColor(p.Ink),
		)
	})
}

func renderMissingImageBadge(p components.Palette, alt, raw string, tr *VvI18n) {
	title := strings.TrimSpace(alt)
	if title == "" {
		title = tr.T("web.base.rich.imageMissing")
	}
	myui.Row().Style(
		style.Gap(8),
		style.Align(style.Center),
		style.PaddingX(12),
		style.PaddingY(8),
		style.Radius(8),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Text(title).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12.5),
			style.FontWeight(500),
			style.TextColor(p.Muted),
		)
		if strings.TrimSpace(raw) != "" {
			myui.Text(strings.TrimSpace(raw)).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(11.5),
				style.TextColor(p.Faint),
			)
		}
	})
}

package rich

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/cache"
	"vibevalley.dev/vibevalley/kit/markdown"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

const (
	defaultLocalImgCacheEntries = 128
	defaultLocalImgCacheBytes   = 64 << 20 // 64 MiB decoded pixel budget
	localImgWorkerCount         = 2
)

type localImgStatus uint8

const (
	localImgReady localImgStatus = iota + 1
	localImgMissing
)

type localImgCacheKey struct {
	rawSrc  string
	baseDir string
}

type cachedLocalImage struct {
	status  localImgStatus
	path    string
	src     myui.ImageSource
	w       float32
	h       float32
	hasDims bool
}

var (
	localImgCacheMu    sync.RWMutex
	localImgCache      = cache.NewSyncByteWeightedLRU[localImgCacheKey, cachedLocalImage](defaultLocalImgCacheEntries, defaultLocalImgCacheBytes)
	localImgWorkerOnce sync.Once
	localImgQueue      = make(chan localImgCacheKey, 256)
	localImgInflightMu sync.Mutex
	localImgInflight   = make(map[localImgCacheKey][]func())
	localImgDoneCond   = sync.NewCond(&localImgInflightMu)
)

func getLocalImgCache() *cache.SyncByteWeightedLRU[localImgCacheKey, cachedLocalImage] {
	localImgCacheMu.RLock()
	c := localImgCache
	localImgCacheMu.RUnlock()
	return c
}

func startLocalImgWorkers() {
	localImgWorkerOnce.Do(func() {
		for range localImgWorkerCount {
			go func() { //ward:allow bare-go bounded background local image decode worker pool (2 fixed workers)
				for key := range localImgQueue {
					entry, weight := loadLocalImageOffThread(key)
					getLocalImgCache().Insert(key, entry, weight)

					localImgInflightMu.Lock()
					waiters := localImgInflight[key]
					delete(localImgInflight, key)
					localImgDoneCond.Broadcast()
					localImgInflightMu.Unlock()

					for _, fn := range waiters {
						if fn != nil {
							fn()
						}
					}
				}
			}()
		}
	})
}

func enqueueLocalImageLoad(key localImgCacheKey, onDone func()) {
	startLocalImgWorkers()

	localImgInflightMu.Lock()
	if waiters, exists := localImgInflight[key]; exists {
		if onDone != nil {
			localImgInflight[key] = append(waiters, onDone)
		}
		localImgInflightMu.Unlock()
		return
	}
	var waiters []func()
	if onDone != nil {
		waiters = []func(){onDone}
	}
	localImgInflight[key] = waiters
	localImgInflightMu.Unlock()

	select {
	case localImgQueue <- key:
	default:
		localImgInflightMu.Lock()
		delete(localImgInflight, key)
		localImgDoneCond.Broadcast()
		localImgInflightMu.Unlock()
	}
}

func loadLocalImageOffThread(key localImgCacheKey) (cachedLocalImage, int) {
	resolved := ResolveMarkdownImageSrc(key.rawSrc, key.baseDir)
	if resolved.Kind != ResolvedImageLocalFile {
		return cachedLocalImage{status: localImgMissing, path: key.rawSrc}, 64
	}
	rawBytes, err := os.ReadFile(resolved.Path)
	if err != nil {
		return cachedLocalImage{status: localImgMissing, path: resolved.Path}, 64
	}
	imgSrc, err := myui.DecodeImage(rawBytes)
	if err != nil || imgSrc == nil {
		return cachedLocalImage{status: localImgMissing, path: resolved.Path}, 64
	}
	w, h, hasDims := imageSourceDimensions(imgSrc)
	weight := estimateImageSourceBytes(imgSrc, w, h, len(rawBytes))
	return cachedLocalImage{
		status:  localImgReady,
		path:    resolved.Path,
		src:     imgSrc,
		w:       w,
		h:       h,
		hasDims: hasDims,
	}, weight
}

func imageSourceDimensions(src myui.ImageSource) (float32, float32, bool) {
	switch v := src.(type) {
	case *myui.Bitmap:
		w, h := v.Size()
		if w > 0 && h > 0 {
			return float32(w), float32(h), true
		}
	case *myui.SVG:
		w, h := v.Size()
		if w > 0 && h > 0 {
			return w, h, true
		}
	}
	return 0, 0, false
}

func estimateImageSourceBytes(src myui.ImageSource, w, h float32, rawLen int) int {
	if _, ok := src.(*myui.Bitmap); ok && w > 0 && h > 0 {
		return max(1, int(w)*int(h)*4)
	}
	return max(64, rawLen)
}

func classifyMarkdownImageFast(rawSrc string) (ResolvedMarkdownImageKind, string) {
	trimmed := strings.TrimSpace(rawSrc)
	if trimmed == "" {
		return ResolvedImageMissing, ""
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(lower, "http://") ||
		strings.HasPrefix(lower, "data:") ||
		strings.HasPrefix(lower, "asset:/") {
		return ResolvedImageRemote, trimmed
	}
	return ResolvedImageLocalFile, trimmed
}

func currentUIContextSafe() (ctx *myui.Context) {
	defer func() {
		if recover() != nil {
			ctx = nil
		}
	}()
	return myui.Current()
}

func waitLocalImageLoadsForTest() {
	localImgInflightMu.Lock()
	for len(localImgInflight) > 0 {
		localImgDoneCond.Wait()
	}
	localImgInflightMu.Unlock()
}

func resetLocalImageCacheForTest(maxEntries, maxBytes int) {
	waitLocalImageLoadsForTest()
	localImgCacheMu.Lock()
	localImgCache = cache.NewSyncByteWeightedLRU[localImgCacheKey, cachedLocalImage](maxEntries, maxBytes)
	localImgCacheMu.Unlock()
}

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

// ParagraphMyPt returns vertical margin around paragraphs, calibrated to VvMarkdownSize.
func (s VvMarkdownSize) ParagraphMyPt() float32 {
	switch s {
	case MarkdownSizeSm:
		return 2.5
	case MarkdownSizeDoc:
		return 5.0
	default:
		return 3.0
	}
}

// ListItemMyPt returns vertical margin around list items.
func (s VvMarkdownSize) ListItemMyPt() float32 {
	switch s {
	case MarkdownSizeDoc:
		return 2.5
	default:
		return 0.5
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
	for line := range strings.SplitSeq(trimmed, "\n") {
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

	OnLinkPress         func(VvLinkPressEvent)
	OnIssuePress        func(VvIssuePressEvent)
	OnMentionPress      func(VvMentionPressEvent)
	OnNotePress         func(VvNotePressEvent)
	OnTaskPress         func(VvTaskPressEvent)
	OnCodeCopy          func(code string)
	OnImageCopy         func(raw []byte)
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

	seenIssues := make(map[uint32]bool)
	taskCounter := 0

	segments := SplitAttachmentImages(props.Source)
	return myui.Column().Style(
		style.Gap(props.Size.RootGapPt()),
		style.Width(style.Percent(100)),
	).Children(func() {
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
}

func renderMarkdownChunk(
	p components.Palette,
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
		}
		renderStreamDocBlock(p, sblk, upd.OpenFence, props, dir, seenIssues, taskCounter, width, ctx)
	}
}

func renderStreamDocBlock(
	p components.Palette,
	sblk StreamDocBlock,
	openFence *markdown.TrailingOpenFence,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	taskCounter *int,
	width float32,
	ctx mdRenderCtx,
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
		lh := props.Size.HeadingLineHeightPt(level)
		mt, mb, pb := props.Size.HeadingMarginsPt(level)
		if ctx.isFirstBlock {
			mt = 0
		}
		weight := 600
		if level == 1 {
			weight = 700
		}
		fg := p.Ink
		if level == 6 {
			fg = p.Muted
		}
		attrs := []style.Attr{
			style.Width(style.Percent(100)),
			style.MarginTop(mt),
			style.MarginBottom(mb),
		}
		if pb > 0 {
			attrs = append(attrs, style.PaddingBottom(pb))
		}
		if props.Size.IsDoc() && (level == 1 || level == 2) {
			attrs = append(attrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
		}
		myui.Column().Style(attrs...).Children(func() {
			renderRichInlines(p, blk.Inlines, pt, lh, weight, fg, props, dir, seenIssues, width)
		})

	case markdown.BlockParagraph:
		my := props.Size.ParagraphMyPt()
		if ctx.inListItem && !props.Size.IsDoc() {
			my = 0
		}
		fg := ctx.textColor
		if fg.A == 0 {
			fg = p.Ink
		}
		if my > 0 {
			myui.Box().Style(style.Width(style.Percent(100)), style.MarginY(my)).Children(func() {
				renderRichInlines(p, blk.Inlines, props.Size.BodyPt(), props.Size.LineHeightPt(), 400, fg, props, dir, seenIssues, width)
			})
		} else {
			renderRichInlines(p, blk.Inlines, props.Size.BodyPt(), props.Size.LineHeightPt(), 400, fg, props, dir, seenIssues, width)
		}

	case markdown.BlockCodeBlock:
		myui.Box().Style(style.Width(style.Percent(100)), style.MarginY(4)).Children(func() {
			widgets.CodeBlock(p, widgets.CodeBlockOptions{
				Language:        blk.Language,
				Code:            strings.TrimSuffix(blk.Code, "\n"),
				Highlight:       props.Highlight,
				ShowLineNumbers: props.Size.IsDoc(),
				FoldLines:       16,
				OnCopy:          props.OnCodeCopy,
			})
		})

	case markdown.BlockBlockquote:
		renderBlockquoteOrAlert(p, blk, props, dir, seenIssues, taskCounter, width)

	case markdown.BlockList:
		renderListBlock(p, blk, props, dir, seenIssues, taskCounter, width)

	case markdown.BlockTable:
		renderTableBlock(p, blk, props, dir, seenIssues, width)

	case markdown.BlockThematicBreak:
		my := float32(8.0)
		if props.Size.IsDoc() {
			my = 16.0
		}
		myui.Box().Style(
			style.Height(1),
			style.MarginY(my),
			style.Width(style.Percent(100)),
			style.Background(p.Line),
		)

	case markdown.BlockMath:
		myui.Box().Style(
			style.Width(style.Percent(100)),
			style.MarginY(4),
			style.PaddingX(12),
			style.PaddingY(8),
			style.Radius(6),
			style.Background(p.CodeBg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.Text(blk.Math).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(props.Size.BodyPt()-1),
				style.FixedLineHeight(props.Size.LineHeightPt()-2),
				style.TextColor(p.Ink),
			).Selectable()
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

func renderStreamingBlockPlaceholder(p components.Palette, label string) {
	myui.Row().Style(
		style.Width(style.Percent(100)),
		style.MarginY(4),
		style.Padding(8, 12, 8, 12),
		style.Gap(8),
		style.Align(style.Center),
		style.Radius(8),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		components.StatusDot(6, p.Water)
		myui.Text(label).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12),
			style.TextColor(p.Muted),
		)
	})
}

func renderFencedCustomOrCode(
	p components.Palette,
	lang, code string,
	streaming bool,
	props VvMarkdownProps,
	width float32,
) {
	foldLines := 16
	if streaming {
		// Never abruptly collapse a code block mid-generation.
		foldLines = 0
	}
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "kpi":
		raw := code
		if streaming {
			if repaired, ok := markdown.RepairPartialJSON(code); ok {
				raw = repaired
			} else {
				renderStreamingBlockPlaceholder(p, "Streaming KPI…")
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
				renderStreamingBlockPlaceholder(p, "Streaming callout…")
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
			ShowLineNumbers: props.Size.IsDoc(),
			FoldLines:       foldLines,
			OnCopy:          props.OnCodeCopy,
		})
	case "widget":
		if props.AllowWidget && !streaming {
			wProps := decodeFencedWidget(code, width, props)
			VvWidget(p, wProps)
			return
		}
		if streaming && props.AllowWidget {
			renderStreamingBlockPlaceholder(p, "Building interactive widget…")
			return
		}
		widgets.CodeBlock(p, widgets.CodeBlockOptions{
			Language:        "widget",
			Code:            strings.TrimSuffix(code, "\n"),
			Highlight:       props.Highlight,
			ShowLineNumbers: props.Size.IsDoc(),
			FoldLines:       foldLines,
			OnCopy:          props.OnCodeCopy,
		})
	default:
		widgets.CodeBlock(p, widgets.CodeBlockOptions{
			Language:        lang,
			Code:            strings.TrimSuffix(code, "\n"),
			Highlight:       props.Highlight,
			ShowLineNumbers: props.Size.IsDoc(),
			FoldLines:       foldLines,
			OnCopy:          props.OnCodeCopy,
		})
	}
}

func decodeFencedWidget(raw string, width float32, mdProps VvMarkdownProps) VvWidgetProps {
	out := VvWidgetProps{
		WidgetID:      "md_widget",
		Source:        raw,
		Width:         width,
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
		style.Width(style.Percent(100)),
		style.MarginY(4),
		style.Radius(8),
		style.Background(bg),
		style.BorderWidth(1, 1, 1, 0),
		style.BorderColor(border.Alpha(0.45)),
		style.Overflow(style.Clip),
	).Children(func() {
		myui.Box().Style(style.Width(3), style.Background(border), style.NoShrink(true))
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4), style.PaddingX(12), style.PaddingY(10)).Children(func() {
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
					style.FixedLineHeight(20),
					style.TextColor(p.Ink),
				).Selectable()
			}
		})
	})
}

func calloutToneColors(tone string, p components.Palette) (border, bg, titleFG style.Color) {
	switch strings.ToLower(strings.TrimSpace(tone)) {
	case "tip", "ok", "success", "positive":
		return p.Leaf, p.OkSoft, p.OkInk
	case "important":
		return p.Accent, p.Accent.Alpha(0.10), p.Accent
	case "warn", "warning":
		return p.Wheat, p.WarnSoft, p.WarnInk
	case "danger", "bad", "error", "caution":
		return p.Berry, p.BadSoft, p.Berry
	case "info", "note":
		return p.Water, p.Water.Alpha(0.09), p.Water
	default:
		return p.LineStrong, p.Side, p.Ink
	}
}

func alertIconName(kind string) string {
	switch kind {
	case "tip":
		return "idea"
	case "important":
		return "bolt"
	case "warning", "caution":
		return "warn"
	default:
		return "info"
	}
}

func renderBlockquoteOrAlert(
	p components.Palette,
	blk markdown.Block,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	taskCounter *int,
	width float32,
) {
	isDoc := props.Size.IsDoc()
	if alertKind, restChildren, ok := extractGitHubAlert(blk.Children); ok {
		border, bg, titleFG := calloutToneColors(alertKind, p)
		innerW := max(float32(120), width-28)
		my := float32(4)
		px, py := float32(12), float32(8)
		if isDoc {
			my, px, py = 8, 14, 12
		}
		myui.Row().Style(
			style.Width(style.Percent(100)),
			style.MarginY(my),
			style.Radius(8),
			style.Background(bg),
			style.BorderWidth(1, 1, 1, 0),
			style.BorderColor(border.Alpha(0.45)),
			style.Overflow(style.Clip),
		).Children(func() {
			myui.Box().Style(style.Width(3), style.Background(border), style.NoShrink(true))
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4), style.PaddingX(px), style.PaddingY(py)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
					components.Icon(alertIconName(alertKind), 12, titleFG)
					myui.Text(strings.ToUpper(alertKind)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11.5),
						style.FontWeight(600),
						style.TextColor(titleFG),
					)
				})
				for idx, ch := range restChildren {
					renderStreamDocBlock(p, StreamDocBlock{Block: ch}, nil, props, dir, seenIssues, taskCounter, innerW, mdRenderCtx{
						textColor:    p.Ink,
						isFirstBlock: idx == 0,
					})
				}
			})
		})
		return
	}

	innerW := max(float32(120), width-20)
	barColor := p.LineStrong
	borderL := float32(2.5)
	my, pl, pr, py, rad := float32(4), float32(12), float32(4), float32(2), float32(4)
	bg := style.Transparent
	if isDoc {
		barColor = p.LineStrong
		borderL = 3
		my, pl, pr, py, rad = 8, 14, 12, 6, 6
		bg = p.Side
	}
	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.MarginY(my),
		style.Padding(py, pr, py, pl),
		style.Gap(4),
		style.Radius(0, rad, rad, 0),
		style.Background(bg),
		style.BorderWidth(0, 0, 0, borderL),
		style.BorderColor(barColor),
	).Children(func() {
		for idx, ch := range blk.Children {
			renderStreamDocBlock(p, StreamDocBlock{Block: ch}, nil, props, dir, seenIssues, taskCounter, innerW, mdRenderCtx{
				textColor:    p.Muted,
				inBlockquote: true,
				isFirstBlock: idx == 0,
			})
		}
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
		{"[!IMPORTANT]", "important"},
		{"[!WARNING]", "warning"},
		{"[!CAUTION]", "caution"},
	} {
		if strings.HasPrefix(strings.ToUpper(trimmed), tag.prefix) {
			var rest []markdown.Block
			// Preserve inline formatting on the remainder of the first paragraph when possible.
			firstInlines := stripAlertPrefixFromInlines(children[0].Inlines, tag.prefix)
			if len(firstInlines) > 0 {
				rest = append(rest, markdown.Block{
					Kind:    markdown.BlockParagraph,
					Inlines: firstInlines,
				})
			}
			rest = append(rest, children[1:]...)
			return tag.kind, rest, true
		}
	}
	return "", nil, false
}

func stripAlertPrefixFromInlines(inlines []markdown.Inline, prefix string) []markdown.Inline {
	if len(inlines) == 0 {
		return nil
	}
	out := append([]markdown.Inline(nil), inlines...)
	if out[0].Kind == markdown.InlineText {
		lead := strings.TrimLeft(out[0].Text, " \t")
		if len(lead) >= len(prefix) && strings.EqualFold(lead[:len(prefix)], prefix) {
			rem := strings.TrimLeft(lead[len(prefix):], " \t\r\n")
			if rem == "" {
				out = out[1:]
				if len(out) > 0 && (out[0].Kind == markdown.InlineSoftBreak || out[0].Kind == markdown.InlineHardBreak) {
					out = out[1:]
				}
			} else {
				out[0].Text = rem
			}
			return out
		}
	}
	// Fallback when the prefix spanned multiple nodes.
	plain := strings.TrimSpace(markdown.InlinesPlainText(inlines))
	if len(plain) > len(prefix) {
		after := strings.TrimSpace(plain[len(prefix):])
		if after != "" {
			return []markdown.Inline{{Kind: markdown.InlineText, Text: after}}
		}
	}
	return nil
}

func renderListBlock(
	p components.Palette,
	blk markdown.Block,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	taskCounter *int,
	width float32,
) {
	startIdx := blk.Start
	if startIdx <= 0 {
		startIdx = 1
	}
	isDoc := props.Size.IsDoc()
	innerW := max(float32(100), width-36)
	listMy := float32(3.0)
	listPl := float32(0.0)
	itemGap := float32(2.0)
	if isDoc {
		listMy = 5.0
		listPl = 6.0
		itemGap = 4.0
	}

	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.MarginY(listMy),
		style.PaddingLeft(listPl),
		style.Gap(itemGap),
	).Children(func() {
		for idx, item := range blk.Items {
			it := item
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.MarginY(props.Size.ListItemMyPt()),
				style.Gap(6),
				style.Align(style.Start),
			).Children(func() {
				if it.Task {
					taskIdx := *taskCounter
					*taskCounter++
					checked := it.Checked
					boxBg := p.Page
					boxBorder := p.LineStrong
					if checked {
						boxBg = p.Accent
						boxBorder = p.Accent
					}
					btnAttrs := []style.Attr{
						style.Width(16),
						style.Height(16),
						style.MarginTop(max(0, (props.Size.LineHeightPt()-16)/2)),
						style.NoShrink(true),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(4),
						style.Background(boxBg),
						style.BorderWidth(1),
						style.BorderColor(boxBorder),
					}
					if props.OnTaskPress != nil {
						btnAttrs = append(btnAttrs, style.Cursor(style.CursorPointer), style.Hover(style.BorderColor(p.Accent)))
					}
					btn := myui.ButtonBase().Style(btnAttrs...).Label(fmt.Sprintf("task-%d", taskIdx))
					if props.OnTaskPress != nil {
						btn = btn.OnClick(func() {
							props.OnTaskPress(VvTaskPressEvent{
								Index:   taskIdx,
								Checked: !checked,
							})
						})
					}
					btn.Children(func() {
						if checked {
							components.Icon("check", 11, p.OnAccent)
						}
					})
				} else {
					marker := "•"
					markerW := float32(16)
					align := style.Center
					if blk.Ordered {
						num := startIdx + idx
						marker = fmt.Sprintf("%d.", num)
						switch {
						case num >= 100:
							markerW = 32
						case num >= 10:
							markerW = 26
						default:
							markerW = 22
						}
						align = style.End
					}
					myui.Text(marker).Style(
						style.Width(markerW),
						style.NoShrink(true),
						style.TextAlign(align),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(props.Size.BodyPt()),
						style.FixedLineHeight(props.Size.LineHeightPt()),
						style.TextColor(p.Muted),
						style.NoWrap(true),
					)
				}

				itemColor := p.Ink
				if it.Task && it.Checked {
					itemColor = p.Muted
				}
				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					for bIdx, childBlk := range it.Blocks {
						renderStreamDocBlock(p, StreamDocBlock{Block: childBlk}, nil, props, dir, seenIssues, taskCounter, innerW, mdRenderCtx{
							textColor:    itemColor,
							inListItem:   true,
							isFirstBlock: bIdx == 0,
						})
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
	seenIssues map[uint32]bool,
	width float32,
) {
	isDoc := props.Size.IsDoc()
	cellSize, headSize, cellLH := float32(13.0), float32(12.5), float32(19.5)
	cellPX, cellPY, rad, tableMy := float32(10.0), float32(6.0), float32(6.0), float32(7.0)
	if isDoc {
		cellSize, headSize, cellLH = 13.5, 13.0, 21.0
		cellPX, cellPY, rad, tableMy = 14.0, 9.0, 8.0, 10.0
	}
	colCount := len(blk.Header)
	for _, row := range blk.Rows {
		if len(row) > colCount {
			colCount = len(row)
		}
	}
	colCount = max(1, colCount)
	wideTable := colCount >= 5
	cellW := max(float32(90), (width-24)/float32(colCount))
	if wideTable {
		cellW = max(cellW, 120)
	}

	renderTableInner := func() {
		tableAttrs := []style.Attr{style.Width(style.Percent(100))}
		if wideTable {
			tableAttrs = []style.Attr{style.MinWidth(cellW * float32(colCount))}
		}
		myui.Column().Style(tableAttrs...).Children(func() {
			if len(blk.Header) > 0 {
				myui.Row().Style(
					style.Width(style.Percent(100)),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).Children(func() {
					for i := 0; i < colCount; i++ {
						align := markdownTableAlign(blk.Alignments, i)
						cellAttrs := []style.Attr{
							style.Grow(1),
							style.MinWidth(0),
							style.PaddingX(cellPX),
							style.PaddingY(cellPY),
							style.Align(align),
						}
						if i+1 < colCount {
							cellAttrs = append(cellAttrs, style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line))
						}
						myui.Column().Style(cellAttrs...).Children(func() {
							if i < len(blk.Header) {
								renderRichInlinesAligned(p, blk.Header[i].Inlines, headSize, cellLH, 600, p.Ink, align, props, dir, seenIssues, cellW)
							}
						})
					}
				})
			}
			for rIdx, row := range blk.Rows {
				rowAttrs := []style.Attr{style.Width(style.Percent(100))}
				if rIdx%2 == 1 {
					rowAttrs = append(rowAttrs, style.Background(p.Side.Alpha(0.45)))
				}
				if rIdx+1 < len(blk.Rows) {
					rowAttrs = append(rowAttrs, style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line))
				}
				myui.Row().Style(rowAttrs...).Children(func() {
					for i := 0; i < colCount; i++ {
						align := markdownTableAlign(blk.Alignments, i)
						cellAttrs := []style.Attr{
							style.Grow(1),
							style.MinWidth(0),
							style.PaddingX(cellPX),
							style.PaddingY(cellPY),
							style.Align(align),
						}
						if i+1 < colCount {
							cellAttrs = append(cellAttrs, style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line))
						}
						myui.Column().Style(cellAttrs...).Children(func() {
							if i < len(row) {
								renderRichInlinesAligned(p, row[i].Inlines, cellSize, cellLH, 400, p.Ink, align, props, dir, seenIssues, cellW)
							}
						})
					}
				})
			}
		})
	}

	myui.Column().Style(
		style.Width(style.Percent(100)),
		style.MarginY(tableMy),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Radius(rad),
		style.Overflow(style.Clip),
	).Children(func() {
		if wideTable {
			myui.ScrollView().Style(style.Width(style.Percent(100)), style.Overflow(style.Scroll)).Children(renderTableInner)
		} else {
			renderTableInner()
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
	fontSize   float32
	lineHeight float32
	weight     int
	italic     bool
	strike     bool
	code       bool
	isDoc      bool
	color      style.Color
}

// renderRichInlines renders a slice of kit/markdown.Inline nodes inside mygo/ui RichText so
// styled words, clickable `#N` issue chips, `@mention` pills, `[[note:...]]` cards,
// `file://` links, and standard links wrap naturally together on one baseline.
func renderRichInlines(
	p components.Palette,
	inlines []markdown.Inline,
	fontSize float32,
	lineHeight float32,
	weight int,
	color style.Color,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	width float32,
) {
	renderRichInlinesAligned(p, inlines, fontSize, lineHeight, weight, color, style.Start, props, dir, seenIssues, width)
}

func renderRichInlinesAligned(
	p components.Palette,
	inlines []markdown.Inline,
	fontSize float32,
	lineHeight float32,
	weight int,
	color style.Color,
	textAlign style.Alignment,
	props VvMarkdownProps,
	dir *IssueDirectory,
	seenIssues map[uint32]bool,
	width float32,
) {
	if len(inlines) == 0 {
		return
	}
	baseStyle := inlineStyle{
		fontSize:   fontSize,
		lineHeight: lineHeight,
		weight:     weight,
		isDoc:      props.Size.IsDoc(),
		color:      color,
	}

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
							RenderIssueChip(p, tok.IssueNumber, compact, dir, func(num uint32) {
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
					rawTag := strings.ToLower(strings.TrimSpace(n.Text))
					if rawTag == "<br>" || rawTag == "<br/>" || rawTag == "<br />" {
						emitInlineText("\n", st, p)
					} else if n.Text != "" {
						emitInlineText(n.Text, st, p)
					}

				case markdown.InlineCode, markdown.InlineMath:
					cst := st
					cst.code = true
					emitInlineText(n.Text, cst, p)

				case markdown.InlineStrong:
					nst := st
					if nst.weight < 600 {
						nst.weight = 600
					} else {
						nst.weight = 700
					}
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
					renderMarkdownImageInline(p, n.Alt, n.URL, props.BaseDir, props.OnAttachmentPress, props.OnImageCopy, props.OnLinkPress, width)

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
		style.Width(style.Percent(100)),
		style.TextAlign(textAlign),
		style.Font(components.DefaultTypography.Sans),
		style.FontSize(fontSize),
		style.FixedLineHeight(lineHeight),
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
	if st.lineHeight > 0 {
		attrs = append(attrs, style.FixedLineHeight(st.lineHeight))
	}
	if st.italic {
		attrs = append(attrs, style.Italic(true))
	}
	if st.strike {
		attrs = append(attrs, style.Strikethrough(true))
	}
	if st.code {
		px := float32(4.5)
		if st.isDoc {
			px = 5.5
		}
		attrs = append(attrs,
			style.Font(components.DefaultTypography.Mono),
			style.FontSize(max(11, st.fontSize-1)),
			style.TextColor(p.Ink),
			style.Background(p.InlineCode),
			style.Radius(4),
			style.Padding(1, px, 1, px),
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
	attrs := []style.Attr{
		style.Font(components.DefaultTypography.Sans),
		style.FontSize(st.fontSize),
		style.FontWeight(st.weight),
		style.TextColor(p.Link),
		style.Underline(true),
		style.DecorationColor(p.Link.Alpha(0.45)),
		style.Hover(style.Background(p.Hover)),
	}
	if onLinkPress != nil {
		attrs = append(attrs, style.Cursor(style.CursorPointer))
	}
	if st.italic {
		attrs = append(attrs, style.Italic(true))
	}
	if st.strike {
		attrs = append(attrs, style.Strikethrough(true))
	}
	if st.lineHeight > 0 {
		attrs = append(attrs, style.FixedLineHeight(st.lineHeight))
	}
	el := myui.Text(label).Style(attrs...).Label(label).Tooltip(href)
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
	onAttachment func(VvMarkdownAttachmentImage),
	onImageCopy func(raw []byte),
	onLinkPress func(VvLinkPressEvent),
	width float32,
) {
	if id, ok := ExtractAttachmentID(rawURL); ok {
		renderAttachmentImageStrip(p, []VvMarkdownAttachmentImage{{ID: id, Alt: alt, RawURL: rawURL}}, onAttachment)
		return
	}
	kind, trimmed := classifyMarkdownImageFast(rawURL)
	switch kind {
	case ResolvedImageLocalFile:
		key := localImgCacheKey{rawSrc: trimmed, baseDir: strings.TrimSpace(baseDir)}
		if entry, ok := getLocalImgCache().Get(key); ok {
			renderResolvedLocalImageEntry(p, alt, trimmed, entry, onImageCopy, width)
			return
		}
		imgSig := myui.NewSignal(0)
		uiCtx := currentUIContextSafe()
		enqueueLocalImageLoad(key, func() {
			if uiCtx != nil {
				uiCtx.Post(func() {
					imgSig.Update(func(v int) int { return v + 1 })
				})
			}
		})
		myui.Dynamic(func() {
			_ = imgSig.Get()
			if entry, ok := getLocalImgCache().Get(key); ok {
				renderResolvedLocalImageEntry(p, alt, trimmed, entry, onImageCopy, width)
				return
			}
			renderLocalImagePlaceholder(p, alt)
		})
	case ResolvedImageRemote:
		if onLinkPress != nil && trimmed != "" {
			uri := trimmed
			myui.ButtonBase().Style(style.Cursor(style.CursorPointer)).OnClick(func() {
				onLinkPress(VvLinkPressEvent{URL: uri})
			}).Children(func() {
				renderImageCardFallback(p, alt, uri, "IMG")
			})
		} else {
			renderImageCardFallback(p, alt, trimmed, "IMG")
		}
	default:
		renderMissingImageBadge(p, alt, trimmed)
	}
}

func renderResolvedLocalImageEntry(
	p components.Palette,
	alt, fallbackRaw string,
	entry cachedLocalImage,
	onImageCopy func(raw []byte),
	width float32,
) {
	if entry.status != localImgReady || entry.src == nil {
		rawLabel := entry.path
		if rawLabel == "" {
			rawLabel = fallbackRaw
		}
		renderMissingImageBadge(p, alt, rawLabel)
		return
	}
	pw, ph := ClampPreviewSize(entry.w, entry.h, entry.hasDims)
	if pw > width {
		scale := width / pw
		pw = width
		ph *= scale
	}
	imgPath := entry.path
	imgSrc := entry.src
	renderCopyBtn := func() {
		myui.Box().Style(
			style.Radius(6),
			style.Background(p.Elevated.Alpha(0.92)),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			components.CompactIconButton("copy", locales.ChatCopy(), components.CompactToneDefault, p).
				Label("md-image-copy").
				OnClick(func() {
					if raw, err := os.ReadFile(imgPath); err == nil && len(raw) > 0 {
						onImageCopy(raw)
					}
				})
		})
	}
	if onImageCopy != nil && (pw < 48 || ph < 36) {
		myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
			myui.Box().Style(
				style.Radius(8),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
				style.Background(p.Side),
				style.Overflow(style.Clip),
			).Children(func() {
				myui.Image(func() myui.ImageSource { return imgSrc }).Style(style.Width(pw), style.Height(ph))
			})
			renderCopyBtn()
		})
		return
	}
	myui.Box().Style(
		style.Position(style.Relative),
		style.Width(pw),
		style.Height(ph),
		style.Radius(8),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Background(p.Side),
		style.Overflow(style.Clip),
	).Children(func() {
		myui.Image(func() myui.ImageSource { return imgSrc }).Style(style.Width(pw), style.Height(ph))
		if onImageCopy != nil {
			myui.Box().Style(
				style.Position(style.Absolute),
				style.Top(6),
				style.Right(6),
				style.ZIndex(5),
			).Children(renderCopyBtn)
		}
	})
}

func renderLocalImagePlaceholder(p components.Palette, alt string) {
	label := strings.TrimSpace(alt)
	if label == "" {
		label = "Loading image…"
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
		components.PillBadge("IMG", p)
		myui.Text(label).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12),
			style.TextColor(p.Muted),
		)
	})
}

func renderAttachmentImageStrip(
	p components.Palette,
	items []VvMarkdownAttachmentImage,
	onPress func(VvMarkdownAttachmentImage),
) {
	myui.Row().Style(style.Gap(8), style.Wrap(true), style.MarginY(4)).Children(func() {
		for _, item := range items {
			it := item
			title := strings.TrimSpace(it.Alt)
			if title == "" {
				title = fmt.Sprintf("%s · %s", locales.WebBaseRichAttachmentLabel(), it.ID)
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

func renderMissingImageBadge(p components.Palette, alt, raw string) {
	title := strings.TrimSpace(alt)
	if title == "" {
		title = locales.WebBaseRichImageMissing()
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

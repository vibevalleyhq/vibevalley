package rich

import (
	"container/list"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/syntax"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/pkg/markdown"
)

// LiveFenceNodeName is the synthetic custom block name inserted at the tail of a
// streaming document while a fenced code/rich block is still open.
const LiveFenceNodeName = "vv_live_fence"

// ChannelMarkdownBlockLanguages is the single source of truth for rich fenced-block
// languages recognized in VibeValley Markdown.
var ChannelMarkdownBlockLanguages = []string{
	"mermaid", "canvas", "chart", "genui", "widget", "kpi", "callout",
}

// CustomNodeKind enumerates VibeValley's closed set of custom Markdown extensions.
type CustomNodeKind uint8

const (
	CustomNone CustomNodeKind = iota
	CustomIssue
	CustomMention
	CustomNote
	CustomFileLink
	CustomMermaid
	CustomCanvas
	CustomChart
	CustomGenUi
	CustomWidget
	CustomKpi
	CustomCallout
	CustomLiveFence
)

// AsName returns the canonical extension name matching crates/rich/src/markdown_base.rs.
func (k CustomNodeKind) AsName() string {
	switch k {
	case CustomIssue:
		return "vv_issue"
	case CustomMention:
		return "vv_mention"
	case CustomNote:
		return "vv_note"
	case CustomFileLink:
		return "vv_file_link"
	case CustomMermaid:
		return "vv_mermaid"
	case CustomCanvas:
		return "vv_canvas"
	case CustomChart:
		return "vv_chart"
	case CustomGenUi:
		return "vv_genui"
	case CustomWidget:
		return "vv_widget"
	case CustomKpi:
		return "vv_kpi"
	case CustomCallout:
		return "vv_callout"
	case CustomLiveFence:
		return LiveFenceNodeName
	default:
		return ""
	}
}

// ParseCustomNodeKind decodes a canonical extension name into CustomNodeKind.
func ParseCustomNodeKind(name string) (CustomNodeKind, bool) {
	switch name {
	case "vv_issue":
		return CustomIssue, true
	case "vv_mention":
		return CustomMention, true
	case "vv_note":
		return CustomNote, true
	case "vv_file_link":
		return CustomFileLink, true
	case "vv_mermaid":
		return CustomMermaid, true
	case "vv_canvas":
		return CustomCanvas, true
	case "vv_chart":
		return CustomChart, true
	case "vv_genui":
		return CustomGenUi, true
	case "vv_widget":
		return CustomWidget, true
	case "vv_kpi":
		return CustomKpi, true
	case "vv_callout":
		return CustomCallout, true
	case LiveFenceNodeName:
		return CustomLiveFence, true
	default:
		return CustomNone, false
	}
}

// CustomKindForFenceLanguage maps a fenced code block language into a CustomNodeKind,
// respecting allowGenUI (when false, genui and widget stay regular code blocks).
func CustomKindForFenceLanguage(lang string, allowGenUI bool) CustomNodeKind {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "mermaid":
		return CustomMermaid
	case "canvas":
		return CustomCanvas
	case "chart":
		return CustomChart
	case "kpi":
		return CustomKpi
	case "callout":
		return CustomCallout
	case "genui":
		if allowGenUI {
			return CustomGenUi
		}
		return CustomNone
	case "widget":
		if allowGenUI {
			return CustomWidget
		}
		return CustomNone
	default:
		return CustomNone
	}
}

// StreamDocBlock wraps a parsed kit/markdown.Block with VibeValley custom-block classification
// and live-fence metadata.
type StreamDocBlock struct {
	Block      markdown.Block
	CustomKind CustomNodeKind
	LiveSlot   int
	LiveLang   string
	Frozen     bool
}

// StreamDocument is a snapshot of top-level blocks emitted by StreamDocEngine.
type StreamDocument struct {
	Blocks []StreamDocBlock
}

// StreamDocUpdate is the output of one incremental StreamDocEngine.Update tick.
type StreamDocUpdate struct {
	Document        StreamDocument
	DocumentChanged bool
	OpenFence       *markdown.TrailingOpenFence
	BytesParsed     int
}

// StreamDocEngine is an O(n) incremental streaming Markdown engine that freezes completed
// top-level blocks and tracks open trailing fences in O(delta) time without re-parsing
// committed prefixes.
type StreamDocEngine struct {
	mentions          bool
	allowGenUI        bool
	committedPrefix   string
	frozenBlocks      []StreamDocBlock
	activeFence       *markdown.ActiveFenceCursor
	lastSourceLen     int
	lastSourceTail    [32]byte
	lastSourceTailLen int
	lastStreaming     bool
	lastDoc           StreamDocument
	lastOpenFence     *markdown.TrailingOpenFence
	hasDeferredRefs   bool
	totalBytesParsed  int
	hl                *streamHighlightState
}

// NewStreamDocEngine constructs a new incremental streaming Markdown engine.
func NewStreamDocEngine(mentions, allowGenUI bool) *StreamDocEngine {
	return &StreamDocEngine{
		mentions:   mentions,
		allowGenUI: allowGenUI,
	}
}

// TotalBytesParsed returns cumulative Markdown bytes parsed across the engine lifetime.
func (e *StreamDocEngine) TotalBytesParsed() int {
	return e.totalBytesParsed
}

// FrozenBlockCount returns the number of immutable top-level blocks currently frozen.
func (e *StreamDocEngine) FrozenBlockCount() int {
	return len(e.frozenBlocks)
}

// Reset clears all committed prefix state and frozen blocks.
func (e *StreamDocEngine) Reset() {
	e.committedPrefix = ""
	e.frozenBlocks = nil
	e.activeFence = nil
	e.lastSourceLen = 0
	e.lastSourceTailLen = 0
	e.lastStreaming = false
	e.lastDoc = StreamDocument{}
	e.lastOpenFence = nil
	e.hasDeferredRefs = false
	e.resetHighlightState()
}

// Configure updates mentions/allowGenUI flags, resetting frozen state only if they changed.
func (e *StreamDocEngine) Configure(mentions, allowGenUI bool) {
	if e.mentions != mentions || e.allowGenUI != allowGenUI {
		e.mentions = mentions
		e.allowGenUI = allowGenUI
		e.Reset()
	}
}

func (e *StreamDocEngine) recordSourceFingerprint(source string, streaming bool) {
	e.lastSourceLen = len(source)
	take := min(len(source), 32)
	copy(e.lastSourceTail[:take], source[len(source)-take:])
	e.lastSourceTailLen = take
	e.lastStreaming = streaming
}

func (e *StreamDocEngine) matchesLastSource(source string, streaming bool) bool {
	if streaming != e.lastStreaming || len(source) != e.lastSourceLen {
		return false
	}
	take := min(len(source), 32)
	if take != e.lastSourceTailLen {
		return false
	}
	for i := range take {
		if source[len(source)-take+i] != e.lastSourceTail[i] {
			return false
		}
	}
	return strings.HasPrefix(source, e.committedPrefix)
}

func (e *StreamDocEngine) parseChunk(slice string, frozen bool) []StreamDocBlock {
	if strings.TrimSpace(slice) == "" {
		return nil
	}
	e.totalBytesParsed += len(slice)
	doc := markdown.Parse(slice)
	out := make([]StreamDocBlock, 0, len(doc.Blocks))
	for _, blk := range doc.Blocks {
		kind := CustomNone
		if blk.Kind == markdown.BlockCodeBlock && blk.Fenced {
			kind = CustomKindForFenceLanguage(blk.Language, e.allowGenUI)
		}
		out = append(out, StreamDocBlock{
			Block:      blk,
			CustomKind: kind,
			Frozen:     frozen,
		})
	}
	return out
}

func cloneOpenFence(f *markdown.TrailingOpenFence) *markdown.TrailingOpenFence {
	if f == nil {
		return nil
	}
	cp := *f
	return &cp
}

// Update advances the incremental document with the latest accumulated Markdown source.
func (e *StreamDocEngine) Update(source string, streaming bool, useLiveFenceSlot bool) StreamDocUpdate {
	if e.matchesLastSource(source, streaming) {
		return StreamDocUpdate{
			Document:        e.lastDoc,
			DocumentChanged: false,
			OpenFence:       cloneOpenFence(e.lastOpenFence),
			BytesParsed:     0,
		}
	}

	beforeBytes := e.totalBytesParsed
	text := source
	if strings.ContainsRune(source, '\r') {
		text = strings.ReplaceAll(strings.ReplaceAll(source, "\r\n", "\n"), "\r", "\n")
	}

	// Non-streaming / final flush: guarantee exact equivalence with full parse.
	if !streaming {
		e.activeFence = nil
		var blocks []StreamDocBlock
		if e.committedPrefix != "" && !e.hasDeferredRefs && strings.HasPrefix(text, e.committedPrefix) {
			tail := text[len(e.committedPrefix):]
			if markdown.ContainsDeferredRefDef(tail) {
				e.hasDeferredRefs = true
				blocks = e.parseChunk(text, true)
			} else {
				tailBlocks := e.parseChunk(tail, true)
				blocks = make([]StreamDocBlock, 0, len(e.frozenBlocks)+len(tailBlocks))
				blocks = append(blocks, e.frozenBlocks...)
				blocks = append(blocks, tailBlocks...)
			}
		} else {
			blocks = e.parseChunk(text, true)
		}

		e.committedPrefix = text
		e.frozenBlocks = slices.Clone(blocks)
		doc := StreamDocument{Blocks: blocks}
		e.lastDoc = doc
		e.lastOpenFence = nil
		e.recordSourceFingerprint(source, false)
		return StreamDocUpdate{
			Document:        doc,
			DocumentChanged: true,
			OpenFence:       nil,
			BytesParsed:     e.totalBytesParsed - beforeBytes,
		}
	}

	// Fast O(delta) path when appending inside an already-open live fence slot.
	if useLiveFenceSlot && e.activeFence != nil && len(text) >= e.activeFence.ScanPos() && strings.HasPrefix(text, e.committedPrefix) {
		adv := e.activeFence.Advance(text)
		if !adv.Closed && adv.Open != nil {
			e.lastOpenFence = cloneOpenFence(adv.Open)
			e.recordSourceFingerprint(source, true)
			return StreamDocUpdate{
				Document:        e.lastDoc,
				DocumentChanged: false,
				OpenFence:       cloneOpenFence(adv.Open),
				BytesParsed:     0,
			}
		}
		e.activeFence = nil
	}

	// Verify append-only continuity against committed prefix.
	if !strings.HasPrefix(text, e.committedPrefix) {
		e.committedPrefix = ""
		e.frozenBlocks = nil
		e.activeFence = nil
		e.hasDeferredRefs = false
	}

	start := len(e.committedPrefix)
	rem := text[start:]
	scan := markdown.ScanSafeBoundary(rem, start)

	if scan.CommitRel > 0 {
		newlyCommitted := rem[:scan.CommitRel]
		if markdown.ContainsDeferredRefDef(newlyCommitted) {
			e.hasDeferredRefs = true
		}
		chunkBlocks := e.parseChunk(newlyCommitted, true)
		e.frozenBlocks = append(e.frozenBlocks, chunkBlocks...)
		e.committedPrefix += newlyCommitted
	}

	tailStart := len(e.committedPrefix)
	blocks := make([]StreamDocBlock, len(e.frozenBlocks), len(e.frozenBlocks)+4)
	copy(blocks, e.frozenBlocks)
	var openFence *markdown.TrailingOpenFence

	if scan.OpenFence != nil {
		openFence = cloneOpenFence(scan.OpenFence)
		if useLiveFenceSlot {
			blocks = append(blocks, StreamDocBlock{
				CustomKind: CustomLiveFence,
				LiveSlot:   scan.OpenFence.FenceStart,
				LiveLang:   scan.OpenFence.Language,
				Block: markdown.Block{
					Kind:     markdown.BlockCodeBlock,
					Fenced:   true,
					Language: scan.OpenFence.Language,
					Info:     scan.OpenFence.Info,
					Code:     scan.OpenFence.Body,
				},
			})
			e.activeFence = scan.Cursor
		} else {
			tailBlocks := e.parseChunk(text[tailStart:], false)
			blocks = append(blocks, tailBlocks...)
			e.activeFence = nil
		}
	} else {
		e.activeFence = nil
		tail := text[tailStart:]
		if strings.TrimSpace(tail) != "" {
			tailBlocks := e.parseChunk(tail, false)
			blocks = append(blocks, tailBlocks...)
		}
	}

	doc := StreamDocument{Blocks: blocks}
	e.lastDoc = doc
	e.lastOpenFence = cloneOpenFence(openFence)
	e.recordSourceFingerprint(source, true)

	return StreamDocUpdate{
		Document:        doc,
		DocumentChanged: true,
		OpenFence:       openFence,
		BytesParsed:     e.totalBytesParsed - beforeBytes,
	}
}

const defaultStreamDocCacheSize = 256

type streamDocCacheEntry struct {
	key    string
	engine *StreamDocEngine
}

// StreamDocEngineCache is a thread-safe bounded LRU cache of *StreamDocEngine
// instances keyed by message/event identity so completed turns parse once and
// streaming turns parse only the appended O(delta) tail.
type StreamDocEngineCache struct {
	mu      sync.Mutex
	maxSize int
	ll      *list.List
	entries map[string]*list.Element
}

// NewStreamDocEngineCache allocates a bounded LRU cache of StreamDocEngine instances.
func NewStreamDocEngineCache(maxSize int) *StreamDocEngineCache {
	if maxSize <= 0 {
		maxSize = defaultStreamDocCacheSize
	}
	return &StreamDocEngineCache{
		maxSize: maxSize,
		ll:      list.New(),
		entries: make(map[string]*list.Element, min(maxSize, 64)),
	}
}

// Get returns the cached *StreamDocEngine for key, creating one if absent and
// evicting the least-recently-used entry when capacity is exceeded.
func (c *StreamDocEngineCache) Get(key string, mentions, allowGenUI bool) *StreamDocEngine {
	if key == "" {
		return NewStreamDocEngine(mentions, allowGenUI)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if elem, ok := c.entries[key]; ok {
		c.ll.MoveToFront(elem)
		eng := elem.Value.(*streamDocCacheEntry).engine
		eng.Configure(mentions, allowGenUI)
		return eng
	}
	eng := NewStreamDocEngine(mentions, allowGenUI)
	elem := c.ll.PushFront(&streamDocCacheEntry{key: key, engine: eng})
	c.entries[key] = elem
	for c.ll.Len() > c.maxSize {
		oldest := c.ll.Back()
		if oldest == nil {
			break
		}
		c.ll.Remove(oldest)
		delete(c.entries, oldest.Value.(*streamDocCacheEntry).key)
	}
	return eng
}

// Len returns the current number of cached engines.
func (c *StreamDocEngineCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ll.Len()
}

// Clear drops all cached engines.
func (c *StreamDocEngineCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ll.Init()
	clear(c.entries)
}

var defaultStreamDocCache = NewStreamDocEngineCache(defaultStreamDocCacheSize)

// CachedStreamEngine returns a cached *StreamDocEngine from the default bounded LRU cache.
func CachedStreamEngine(key string, mentions, allowGenUI bool) *StreamDocEngine {
	return defaultStreamDocCache.Get(key, mentions, allowGenUI)
}

var streamDocEngineIDSeq atomic.Uint64

type frozenCodeKey struct {
	blockIdx int
	dark     bool
	codeLen  int
	lang     string
}

type streamHighlightState struct {
	engineID uint64
	frozen   map[frozenCodeKey][]widgets.CodeLine
	live     map[int]*syntax.StreamCodeHighlighter
}

func (e *StreamDocEngine) ensureHighlightState() *streamHighlightState {
	if e.hl == nil {
		e.hl = &streamHighlightState{
			engineID: streamDocEngineIDSeq.Add(1),
		}
	}
	return e.hl
}

func (e *StreamDocEngine) resetHighlightState() {
	if e.hl != nil {
		e.hl.frozen = nil
		e.hl.live = nil
	}
}

// HighlightCodeBlock returns cached or incrementally-highlighted CodeLines for a StreamDocEngine
// code fence, plus a stable StateKey so CodeBlock never hashes transient streaming code text.
func (e *StreamDocEngine) HighlightCodeBlock(
	blockIdx int,
	lang, code string,
	dark, frozen, streaming bool,
	fallback widgets.LineHighlighter,
) ([]widgets.CodeLine, string) {
	if e == nil {
		return nil, ""
	}
	st := e.ensureHighlightState()
	stateKey := fmt.Sprintf("sde:%d:%d", st.engineID, blockIdx)

	if frozen && !streaming {
		fk := frozenCodeKey{blockIdx: blockIdx, dark: dark, codeLen: len(code), lang: lang}
		if lines, ok := st.frozen[fk]; ok {
			return lines, stateKey
		}
		var lines []widgets.CodeLine
		if sh, ok := st.live[blockIdx]; ok {
			lines = sh.Update(lang, code, dark)
			delete(st.live, blockIdx)
		} else if fallback != nil {
			lines = fallback(lang, code, dark)
		} else if lang != "" {
			lines = syntax.ShikiHighlight(lang, code, dark)
		}
		if lines != nil {
			if st.frozen == nil {
				st.frozen = make(map[frozenCodeKey][]widgets.CodeLine, 8)
			}
			st.frozen[fk] = lines
		}
		return lines, stateKey
	}

	if lang != "" {
		if st.live == nil {
			st.live = make(map[int]*syntax.StreamCodeHighlighter, 2)
		}
		sh, ok := st.live[blockIdx]
		if !ok {
			sh = syntax.NewStreamCodeHighlighter(lang, dark)
			st.live[blockIdx] = sh
		}
		return sh.Update(lang, code, dark), stateKey
	}
	return nil, stateKey
}

func renderRichCodeBlock(
	p design.Palette,
	eng *StreamDocEngine,
	blockIdx int,
	lang, code string,
	frozen, streaming bool,
	foldLines int,
	props VvMarkdownProps,
) {
	trimmed := strings.TrimSuffix(code, "\n")
	lines, stateKey := eng.HighlightCodeBlock(blockIdx, lang, trimmed, p.Dark, frozen, streaming, props.Highlight)
	widgets.CodeBlock(p, widgets.CodeBlockOptions{
		Language:        lang,
		Code:            trimmed,
		StateKey:        stateKey,
		Lines:           lines,
		Highlight:       props.Highlight,
		ShowLineNumbers: props.Size.IsDoc(),
		FoldLines:       foldLines,
		OnCopy:          props.OnCodeCopy,
	})
}

type retainedStreamBlock struct {
	key   string
	index int
	block StreamDocBlock
}

type retainedStreamState struct {
	frozen    []retainedStreamBlock
	tail      []retainedStreamBlock
	openFence *markdown.TrailingOpenFence
}

// VvStreamingMarkdown renders a live-streaming Markdown signal with block-level GPU widget
// retention: completed (frozen) StreamDocEngine blocks are mounted via keyed myui.For so they
// are built once and never torn down or re-shaped on subsequent token deltas, while only the
// narrow active trailing block rebuilds inside a dedicated myui.Dynamic region.
func VvStreamingMarkdown(p design.Palette, srcSig *myui.Signal[string], props VvMarkdownProps) myui.Element {
	width := props.Width
	if width <= 0 {
		width = 640
	}
	dir := props.IssueDirectory
	if dir == nil {
		dir = defaultIssueDirectory
	}
	eng := props.StreamEngine
	if eng == nil {
		eng = NewStreamDocEngine(props.Mentions, props.AllowGenUI || props.AllowWidget)
	} else {
		eng.Configure(props.Mentions, props.AllowGenUI || props.AllowWidget)
	}

	var lastFrozenCount int
	var cachedFrozen []retainedStreamBlock

	stateMemo := myui.NewMemo(func() *retainedStreamState {
		src := ""
		if srcSig != nil {
			src = srcSig.Get()
		}
		if strings.TrimSpace(src) == "" {
			lastFrozenCount = 0
			cachedFrozen = nil
			return &retainedStreamState{}
		}
		upd := eng.Update(src, props.Streaming, props.Streaming)
		blocks := upd.Document.Blocks
		frozenEnd := 0
		for frozenEnd < len(blocks) && blocks[frozenEnd].Frozen {
			frozenEnd++
		}
		if frozenEnd != lastFrozenCount || (frozenEnd > 0 && len(cachedFrozen) != frozenEnd) {
			next := make([]retainedStreamBlock, frozenEnd)
			for i := range frozenEnd {
				next[i] = retainedStreamBlock{
					key:   fmt.Sprintf("f:%d:%d:%d", i, blocks[i].Block.Kind, blocks[i].CustomKind),
					index: i,
					block: blocks[i],
				}
			}
			cachedFrozen = next
			lastFrozenCount = frozenEnd
		}
		var tail []retainedStreamBlock
		if frozenEnd < len(blocks) {
			tail = make([]retainedStreamBlock, len(blocks)-frozenEnd)
			for i := frozenEnd; i < len(blocks); i++ {
				tail[i-frozenEnd] = retainedStreamBlock{
					key:   fmt.Sprintf("t:%d:%d:%d", i, blocks[i].Block.Kind, blocks[i].CustomKind),
					index: i,
					block: blocks[i],
				}
			}
		}
		return &retainedStreamState{
			frozen:    cachedFrozen,
			tail:      tail,
			openFence: upd.OpenFence,
		}
	})

	frozenCountMemo := myui.NewMemo(func() int {
		return len(stateMemo.Get().frozen)
	})

	seenIssues := make(map[uint32]bool)
	taskCounter := 0

	return myui.Column().Style(
		style.Gap(props.Size.RootGapPt()),
		style.Width(style.Percent(100)),
	).Children(func() {
		myui.For(
			func() []retainedStreamBlock {
				_ = frozenCountMemo.Get()
				return stateMemo.Peek().frozen
			},
			func(item retainedStreamBlock) string { return item.key },
			func(item retainedStreamBlock) {
				ctx := mdRenderCtx{
					textColor:    p.Ink,
					isFirstBlock: item.index == 0,
					blockIdx:     item.index,
					frozen:       true,
					streamEngine: eng,
				}
				renderStreamDocBlock(p, item.block, nil, props, dir, seenIssues, &taskCounter, width, ctx)
			},
		)
		myui.Dynamic(func() {
			st := stateMemo.Get()
			if len(st.tail) == 0 {
				return
			}
			tailSeen := make(map[uint32]bool)
			tailTasks := taskCounter
			for _, item := range st.tail {
				ctx := mdRenderCtx{
					textColor:    p.Ink,
					isFirstBlock: item.index == 0,
					blockIdx:     item.index,
					frozen:       false,
					streamEngine: eng,
				}
				renderStreamDocBlock(p, item.block, st.openFence, props, dir, tailSeen, &tailTasks, width, ctx)
			}
		})
	})
}

// BodyLetterSpacingPt returns subtle editorial tracking for CJK+Latin prose
// (inspired by WeChat / CLREQ readability). Headings and code spans keep 0.
func (s VvMarkdownSize) BodyLetterSpacingPt() float32 {
	switch s {
	case MarkdownSizeSm:
		return 0.2
	case MarkdownSizeDoc:
		return 0.35
	default:
		return 0.3
	}
}

// CJKGapPt returns the purely visual inter-script gap in points for fontSize.
func CJKGapPt(fontSize float32) float32 {
	return cjkGapPt(fontSize)
}

func cjkGapPt(fontSize float32) float32 {
	return max(float32(2.0), fontSize*0.18)
}

// CJKRun is one contiguous text segment emitted by SplitCJKAutospace.
type CJKRun = cjkRun

type cjkRun struct {
	Text     string
	PadStart bool
}

// SplitCJKAutospace splits prose at CJK<->Latin/digit boundaries without mutating underlying text.
func SplitCJKAutospace(text string, prev rune) ([]CJKRun, rune) {
	return splitCJKAutospace(text, prev)
}

// isCJKChar reports whether r is a CJK ideograph, Kana, or Hangul syllable.
// Fullwidth CJK punctuation is intentionally excluded because those glyphs already
// carry built-in half-em side bearings.
func isCJKChar(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0x3040 && r <= 0x30FF) ||
		(r >= 0x31F0 && r <= 0x31FF) ||
		(r >= 0xAC00 && r <= 0xD7AF) ||
		(r >= 0x20000 && r <= 0x2FA1F)
}

func isLatinWordRune(r rune) bool {
	return (r >= 'A' && r <= 'Z') ||
		(r >= 'a' && r <= 'z') ||
		(r >= '0' && r <= '9') ||
		(r >= 0x00C0 && r <= 0x024F)
}

func isLatinOpen(r rune) bool {
	return isLatinWordRune(r) || r == '$' || r == '€' || r == '£' || r == '¥'
}

func isLatinClose(r rune) bool {
	return isLatinWordRune(r) || r == '%' || r == '‰'
}

func needsCJKGap(prev, next rune) bool {
	if prev == 0 || next == 0 {
		return false
	}
	return (isCJKChar(prev) && isLatinOpen(next)) || (isLatinClose(prev) && isCJKChar(next))
}

// splitCJKAutospace splits prose at CJK<->Latin/digit boundaries so each run can
// receive purely visual PaddingStart without injecting Unicode spaces into the
// underlying text (preserving exact clipboard copy and search semantics).
func splitCJKAutospace(text string, prev rune) ([]cjkRun, rune) {
	if text == "" {
		return nil, prev
	}
	var runs []cjkRun
	segStart := 0
	segPad := false
	curPrev := prev
	for i := 0; i < len(text); {
		r, sz := utf8.DecodeRuneInString(text[i:])
		if r == '\n' || r == '\r' {
			curPrev = 0
			i += sz
			continue
		}
		if needsCJKGap(curPrev, r) {
			if i > segStart {
				runs = append(runs, cjkRun{Text: text[segStart:i], PadStart: segPad})
				segStart = i
				segPad = true
			} else {
				segPad = true
			}
		}
		curPrev = r
		i += sz
	}
	if len(runs) == 0 {
		return []cjkRun{{Text: text, PadStart: segPad}}, curPrev
	}
	if segStart < len(text) {
		runs = append(runs, cjkRun{Text: text[segStart:], PadStart: segPad})
	}
	return runs, curPrev
}

func emitAutospacedText(text string, st inlineStyle, p design.Palette, prevRune *rune) {
	if text == "" {
		return
	}
	gap := cjkGapPt(st.fontSize)
	if st.code {
		if prevRune != nil && isCJKChar(*prevRune) {
			myui.Box().Style(style.Width(gap), style.Height(1))
		}
		emitInlineText(text, st, p, 0)
		if prevRune != nil {
			*prevRune = 'a'
		}
		return
	}
	var prev rune
	if prevRune != nil {
		prev = *prevRune
	}
	runs, last := splitCJKAutospace(text, prev)
	if prevRune != nil {
		*prevRune = last
	}
	for _, run := range runs {
		var padStart float32
		if run.PadStart {
			padStart = gap
		}
		emitInlineText(run.Text, st, p, padStart)
	}
}

func emitInlineText(text string, st inlineStyle, p design.Palette, padStart float32) {
	attrs := []style.Attr{
		design.FontSans(),
		style.FontSize(st.fontSize),
		style.FontWeight(st.weight),
		style.TextColor(st.color),
	}
	if st.lineHeight > 0 {
		attrs = append(attrs, style.FixedLineHeight(st.lineHeight))
	}
	if st.letterSpacing != 0 && !st.code {
		attrs = append(attrs, style.LetterSpacing(st.letterSpacing))
	}
	if !st.code {
		attrs = append(attrs, style.FontFeatures("chws"))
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
			design.FontMono(),
			style.FontSize(max(11, st.fontSize-1.5)),
			style.LetterSpacing(0),
			style.TextColor(p.Ink),
			style.Background(p.InlineCode),
			style.Radius(4),
			style.Padding(1, px, 1, px),
		)
	} else if padStart > 0 {
		attrs = append(attrs, style.Padding(0, 0, 0, padStart))
	}
	myui.Text(text).Style(attrs...)
}

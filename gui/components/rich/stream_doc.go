package rich

import (
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/genui"
	"vibevalley.dev/vibevalley/pkg/markdown"
)

// LiveFenceNodeName is the synthetic custom block name inserted at the tail of a
// streaming document while a fenced code/rich block is still open.
const LiveFenceNodeName = "vv_live_fence"

// ChannelMarkdownBlockLanguages is the single source of truth for rich fenced-block
// languages recognized in VibeValley Markdown.
var ChannelMarkdownBlockLanguages = []string{
	"mermaid", "canvas", "chart", "ui", "kpi", "callout",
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
	CustomInteractiveUI
	CustomKpi
	CustomCallout
	CustomLiveFence
)

// AsName returns the canonical extension name.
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
	case CustomInteractiveUI:
		return "vv_ui"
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
	case "vv_ui":
		return CustomInteractiveUI, true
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
// respecting allowInteractiveUI (when false, ui fences stay regular code blocks).
func CustomKindForFenceLanguage(lang string, allowInteractiveUI bool) CustomNodeKind {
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
	case "ui":
		if allowInteractiveUI {
			return CustomInteractiveUI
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
	mentions         bool
	allowGenUI       bool
	committedPrefix  string
	frozenBlocks     []StreamDocBlock
	activeFence      *markdown.ActiveFenceCursor
	lastSource       string
	answerSource     string
	sessions         []*genui.Session
	lastStreaming    bool
	lastDoc          StreamDocument
	lastOpenFence    *markdown.TrailingOpenFence
	hasDeferredRefs  bool
	totalBytesParsed int
	hl               *streamHighlightState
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
	e.lastSource = ""
	e.sessions = nil
	e.answerSource = ""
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

// Track the complete reply before attachment splitting. A rewrite invalidates
// all editable blocks. A growing prefix retains their user-modified values.
func (e *StreamDocEngine) beginAnswer(source string) bool {
	rewritten := !strings.HasPrefix(source, e.answerSource)
	if rewritten {
		e.Reset()
	}
	e.answerSource = source
	return rewritten
}

func isInteractiveFenceBlock(sblk StreamDocBlock, allowInteractiveUI bool) bool {
	if !allowInteractiveUI {
		return false
	}
	return sblk.CustomKind == CustomInteractiveUI ||
		(sblk.CustomKind == CustomLiveFence && CustomKindForFenceLanguage(sblk.LiveLang, true) == CustomInteractiveUI)
}

func (e *StreamDocEngine) blockSession(slot int) *genui.Session {
	if e == nil {
		return nil
	}
	for len(e.sessions) <= slot {
		e.sessions = append(e.sessions, nil)
	}
	if e.sessions[slot] == nil {
		e.sessions[slot] = genui.NewSession()
	}
	return e.sessions[slot]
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
	if e.lastSource == source && e.lastStreaming == streaming {
		return StreamDocUpdate{
			Document:        e.lastDoc,
			DocumentChanged: false,
			OpenFence:       cloneOpenFence(e.lastOpenFence),
			BytesParsed:     0,
		}
	}

	if e.activeFence != nil && !strings.HasPrefix(source, e.lastSource) {
		e.activeFence = nil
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

		if len(blocks) > 0 && blocks[len(blocks)-1].Block.Unclosed {
			// Do not commit an unclosed trailing fence into committedPrefix; if late
			// chunks arrive after a transient idle tick, the fence must re-parse whole.
			if !strings.HasPrefix(text, e.committedPrefix) {
				e.committedPrefix = ""
				e.frozenBlocks = nil
			}
		} else {
			e.committedPrefix = text
			e.frozenBlocks = slices.Clone(blocks)
		}
		doc := StreamDocument{Blocks: blocks}
		e.lastDoc = doc
		e.lastOpenFence = nil
		e.lastSource, e.lastStreaming = source, false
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
			e.lastSource, e.lastStreaming = source, true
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
	e.lastSource, e.lastStreaming = source, true

	return StreamDocUpdate{
		Document:        doc,
		DocumentChanged: true,
		OpenFence:       openFence,
		BytesParsed:     e.totalBytesParsed - beforeBytes,
	}
}

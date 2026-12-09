package rich

import (
	"fmt"
	"hash/maphash"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/pele"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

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
	live     map[int]*widgets.StreamCodeHighlighter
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
		// If a live StreamCodeHighlighter already highlighted this block while streaming, finish it!
		if sh, ok := st.live[blockIdx]; ok {
			lines = sh.Update(lang, code, dark)
			delete(st.live, blockIdx)
		} else if fallback != nil {
			lines = fallback(lang, code, dark)
		} else if lang != "" {
			lines = widgets.ShikiHighlight(lang, code, dark)
		}
		if lines != nil {
			if st.frozen == nil {
				st.frozen = make(map[frozenCodeKey][]widgets.CodeLine, 8)
			}
			st.frozen[fk] = lines
		}
		return lines, stateKey
	}

	// Live streaming code fence: highlight incrementally with shiki.StreamHighlighter
	// without thrashing global shikiLineCache.
	if lang != "" {
		if st.live == nil {
			st.live = make(map[int]*widgets.StreamCodeHighlighter, 2)
		}
		sh, ok := st.live[blockIdx]
		if !ok {
			sh = widgets.NewStreamCodeHighlighter(lang, dark)
			st.live[blockIdx] = sh
		}
		return sh.Update(lang, code, dark), stateKey
	}
	return nil, stateKey
}

type richDiagramCacheKey struct {
	h1    uint64
	h2    uint64
	n     int
	dark  bool
	width int
}

var (
	richDiagSeedA = maphash.MakeSeed()
	richDiagSeedB = maphash.MakeSeed()
	richDiagMu    sync.RWMutex
	richDiagCache = make(map[richDiagramCacheKey]*pele.RenderResult, 64)
)

func cachedPeleRender(source string, dark bool, width float32) (*pele.RenderResult, *pele.PeleError) {
	maxW := int(max(width, 160))
	key := richDiagramCacheKey{
		h1:    maphash.String(richDiagSeedA, source),
		h2:    maphash.String(richDiagSeedB, source),
		n:     len(source),
		dark:  dark,
		width: maxW,
	}
	richDiagMu.RLock()
	if res, ok := richDiagCache[key]; ok {
		richDiagMu.RUnlock()
		return res, nil
	}
	richDiagMu.RUnlock()

	mode := pele.ThemeModeLight()
	if dark {
		mode = pele.ThemeModeDark()
	}
	maxWF := float64(maxW)
	res, perr := pele.Render(source, pele.RenderOptions{
		ThemeMode: mode,
		MaxWidth:  &maxWF,
	})
	if perr != nil || res == nil || res.SVG == "" {
		return res, perr
	}
	richDiagMu.Lock()
	if len(richDiagCache) >= 128 {
		clear(richDiagCache)
	}
	richDiagCache[key] = res
	richDiagMu.Unlock()
	return res, nil
}

func renderCachedDiagramCanvas(res *pele.RenderResult, w, h float32) {
	// Pre-warm cached Scene once and paint directly onto GPU Painter without SVG XML round-tripping.
	_ = res.Scene()
	myui.Box().
		Style(style.Width(style.Px(w)), style.Height(style.Px(h))).
		Draw(func(painter *myui.Painter, bounds myui.Rect) {
			res.Paint(painter, bounds, pele.PaintOptions{})
		})
}

func renderRichCodeBlock(
	p components.Palette,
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

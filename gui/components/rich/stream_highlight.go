package rich

import (
	"fmt"
	"strings"
	"sync/atomic"

	"vibevalley.dev/vibevalley/gui/design"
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
	frozen   map[frozenCodeKey][]design.CodeLine
	live     map[int]*design.StreamCodeHighlighter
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
	fallback design.LineHighlighter,
) ([]design.CodeLine, string) {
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
		var lines []design.CodeLine
		if sh, ok := st.live[blockIdx]; ok {
			lines = sh.Update(lang, code, dark)
			delete(st.live, blockIdx)
		} else if fallback != nil {
			lines = fallback(lang, code, dark)
		} else if lang != "" {
			lines = design.ShikiHighlight(lang, code, dark)
		}
		if lines != nil {
			if st.frozen == nil {
				st.frozen = make(map[frozenCodeKey][]design.CodeLine, 8)
			}
			st.frozen[fk] = lines
		}
		return lines, stateKey
	}

	if lang != "" {
		if st.live == nil {
			st.live = make(map[int]*design.StreamCodeHighlighter, 2)
		}
		sh, ok := st.live[blockIdx]
		if !ok {
			sh = design.NewStreamCodeHighlighter(lang, dark)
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
	design.CodeBlock(p, design.CodeBlockOptions{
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

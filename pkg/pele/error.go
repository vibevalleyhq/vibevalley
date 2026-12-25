package pele

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

func (c ErrorCode) String() string {
	switch c {
	case ErrorUnsupportedDiagram:
		return "unsupported-diagram"
	case ErrorSyntax:
		return "syntax"
	case ErrorSemantic:
		return "semantic"
	case ErrorLimit:
		return "limit"
	default:
		return "unknown"
	}
}

func newError(msg string, code ErrorCode) *Error {
	return &Error{
		Message: msg,
		Code:    code,
	}
}

func (e *Error) Error() string {
	return e.Message
}

func (e *Error) WithDetected(d Detected) *Error {
	if e.DiagramType == nil {
		dt := d.DiagramType
		e.DiagramType = &dt
	}
	if e.MermaidType == nil {
		mt := d.MermaidType
		e.MermaidType = &mt
	}
	return e
}

func (e *Error) WithDiagramType(dt DiagramType) *Error {
	e.DiagramType = &dt
	return e
}

func (e *Error) WithLocation(loc SourceLocation) *Error {
	e.Line = loc.Line
	e.Column = loc.Column
	e.Snippet = loc.Snippet
	return e
}

func (e *Error) RestoreWrittenCodes() *Error {
	if m := writtenCodes(e.Message); m != e.Message {
		e.Message = m
	}
	if s := writtenCodes(e.Snippet); s != e.Snippet {
		e.Snippet = s
	}
	return e
}

// Edit represents a byte range [From, To) in input replaced by Length bytes in output.
type intEdit struct {
	From   int
	To     int
	Length int
}

func stepInput(edits []intEdit, at int) int {
	shift := 0
	for _, edit := range edits {
		start := edit.From - shift
		if at < start {
			break
		}
		if at < start+edit.Length {
			maxDelta := max(edit.To-edit.From-1, 0)
			delta := min(at-start, maxDelta)
			return edit.From + delta
		}
		shift += (edit.To - edit.From) - edit.Length
	}
	res := at + shift
	if res < 0 {
		return 0
	}
	return res
}

func inputOffset(steps [][]intEdit, at int) int {
	for _, step := range slices.Backward(steps) {
		at = stepInput(step, at)
	}
	return at
}

// SourceMap lazily maps byte offsets in preprocessed source back to original normalized text.
type sourceMap struct {
	Parsed       string
	rawInput     string
	keepComments bool
	once         sync.Once
	original     string
	steps        [][]intEdit
}

func newSourceMap(parsed, rawInput string, keepComments bool) *sourceMap {
	return &sourceMap{
		Parsed:       parsed,
		rawInput:     rawInput,
		keepComments: keepComments,
	}
}

func (m *sourceMap) Resolve(src string, offset int) (string, int) {
	if src == m.Parsed {
		m.once.Do(func() {
			var steps [][]intEdit
			if pre, err := preprocessWithSteps(m.rawInput, &steps); err == nil {
				body := pre.WithComments
				if !m.keepComments {
					body = cleanupComments(pre.WithComments, &steps)
				}
				_ = encodeEntities(body, &steps)
			}
			m.original = normalizeLineBreaks(m.rawInput) + "\n"
			m.steps = steps
		})
		mapped := min(inputOffset(m.steps, offset), len(m.original))
		return m.original, mapped
	}
	if offset > len(src) {
		offset = len(src)
	}
	return src, offset
}

func locate(src string, offset int, origin *sourceMap) SourceLocation {
	trimmedEnd := len(strings.TrimRightFunc(src, isSpace))
	var resolvedSrc string
	var resolvedOffset int
	if trimmedEnd > 0 && offset >= trimmedEnd {
		lastCharStart := prevCharBoundary(src, trimmedEnd)
		if origin != nil {
			resolvedSrc, resolvedOffset = origin.Resolve(src, lastCharStart)
		} else {
			resolvedSrc, resolvedOffset = src, lastCharStart
		}
		resolvedOffset = nextCharBoundary(resolvedSrc, resolvedOffset)
	} else {
		if origin != nil {
			resolvedSrc, resolvedOffset = origin.Resolve(src, offset)
		} else {
			resolvedSrc = src
			resolvedOffset = min(offset, len(src))
		}
	}

	off := floorCharBoundary(resolvedSrc, resolvedOffset)
	line := 1
	lineStart := 0
	for i := range off {
		if resolvedSrc[i] == '\n' {
			line++
			lineStart = i + 1
		}
	}
	lineEnd := len(resolvedSrc)
	if rel := strings.IndexByte(resolvedSrc[off:], '\n'); rel >= 0 {
		lineEnd = off + rel
	}
	col := utf8.RuneCountInString(resolvedSrc[lineStart:off]) + 1
	text := resolvedSrc[lineStart:lineEnd]
	dashes := ""
	if col > 1 {
		dashes = strings.Repeat("-", col-1)
	}
	return SourceLocation{
		Line:    line,
		Column:  col,
		Snippet: fmt.Sprintf("%s\n%s^", text, dashes),
	}
}

func syntaxError(dt DiagramType, src string, offset int, detail string, lexical bool, origin *sourceMap) *Error {
	loc := locate(src, offset, origin)
	var msg string
	if lexical {
		msg = fmt.Sprintf("Lexical error on line %d. Unrecognized text.\n%s", loc.Line, loc.Snippet)
	} else {
		msg = fmt.Sprintf("Parse error on line %d:\n%s\n%s", loc.Line, loc.Snippet, detail)
	}
	return newError(msg, ErrorSyntax).WithDiagramType(dt).WithLocation(loc)
}

func floorCharBoundary(s string, idx int) int {
	if idx > len(s) {
		idx = len(s)
	}
	if idx < 0 {
		return 0
	}
	for idx > 0 && !utf8.RuneStart(s[idx]) {
		idx--
	}
	return idx
}

func prevCharBoundary(s string, idx int) int {
	if idx > len(s) {
		idx = len(s)
	}
	if idx == 0 {
		return 0
	}
	i := idx - 1
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}

func nextCharBoundary(s string, idx int) int {
	if idx >= len(s) {
		return len(s)
	}
	i := idx + 1
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return i
}

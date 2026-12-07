package pele

import (
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"
)

type ErrorCode int

const (
	ErrorUnsupportedDiagram ErrorCode = iota
	ErrorSyntax
	ErrorSemantic
	ErrorLimit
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

type SourceLocation struct {
	Line    int
	Column  int
	Snippet string
}

type PeleError struct {
	Message     string
	Code        ErrorCode
	DiagramType *DiagramType
	MermaidType *MermaidType
	Line        int
	Column      int
	Snippet     string
}

func NewPeleError(msg string, code ErrorCode) *PeleError {
	return &PeleError{
		Message: msg,
		Code:    code,
	}
}

func (e *PeleError) Error() string {
	return e.Message
}

func (e *PeleError) WithDetected(d Detected) *PeleError {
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

func (e *PeleError) WithDiagramType(dt DiagramType) *PeleError {
	e.DiagramType = &dt
	return e
}

func (e *PeleError) WithLocation(loc SourceLocation) *PeleError {
	e.Line = loc.Line
	e.Column = loc.Column
	e.Snippet = loc.Snippet
	return e
}

func (e *PeleError) RestoreWrittenCodes() *PeleError {
	if m := WrittenCodes(e.Message); m != e.Message {
		e.Message = m
	}
	if s := WrittenCodes(e.Snippet); s != e.Snippet {
		e.Snippet = s
	}
	return e
}

// Edit represents a byte range [From, To) in input replaced by Length bytes in output.
type Edit struct {
	From   int
	To     int
	Length int
}

func stepInput(edits []Edit, at int) int {
	shift := 0
	for _, edit := range edits {
		start := edit.From - shift
		if at < start {
			break
		}
		if at < start+edit.Length {
			maxDelta := edit.To - edit.From - 1
			if maxDelta < 0 {
				maxDelta = 0
			}
			delta := at - start
			if delta > maxDelta {
				delta = maxDelta
			}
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

func InputOffset(steps [][]Edit, at int) int {
	for i := len(steps) - 1; i >= 0; i-- {
		at = stepInput(steps[i], at)
	}
	return at
}

// SourceMap lazily maps byte offsets in preprocessed source back to original normalized text.
type SourceMap struct {
	Parsed       string
	rawInput     string
	keepComments bool
	once         sync.Once
	original     string
	steps        [][]Edit
}

func NewSourceMap(parsed, rawInput string, keepComments bool) *SourceMap {
	return &SourceMap{
		Parsed:       parsed,
		rawInput:     rawInput,
		keepComments: keepComments,
	}
}

func (m *SourceMap) Resolve(src string, offset int) (string, int) {
	if src == m.Parsed {
		m.once.Do(func() {
			var steps [][]Edit
			if pre, err := PreprocessWithSteps(m.rawInput, &steps); err == nil {
				body := pre.WithComments
				if !m.keepComments {
					body = CleanupComments(pre.WithComments, &steps)
				}
				_ = EncodeEntities(body, &steps)
			}
			m.original = NormalizeLineBreaks(m.rawInput) + "\n"
			m.steps = steps
		})
		mapped := InputOffset(m.steps, offset)
		if mapped > len(m.original) {
			mapped = len(m.original)
		}
		return m.original, mapped
	}
	if offset > len(src) {
		offset = len(src)
	}
	return src, offset
}

func Locate(src string, offset int, origin *SourceMap) SourceLocation {
	trimmedEnd := len(strings.TrimRightFunc(src, IsSpace))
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
			resolvedOffset = offset
			if resolvedOffset > len(src) {
				resolvedOffset = len(src)
			}
		}
	}

	off := floorCharBoundary(resolvedSrc, resolvedOffset)
	line := 1
	lineStart := 0
	for i := 0; i < off; i++ {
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

func SyntaxError(dt DiagramType, src string, offset int, detail string, lexical bool, origin *SourceMap) *PeleError {
	loc := Locate(src, offset, origin)
	var msg string
	if lexical {
		msg = fmt.Sprintf("Lexical error on line %d. Unrecognized text.\n%s", loc.Line, loc.Snippet)
	} else {
		msg = fmt.Sprintf("Parse error on line %d:\n%s\n%s", loc.Line, loc.Snippet, detail)
	}
	return NewPeleError(msg, ErrorSyntax).WithDiagramType(dt).WithLocation(loc)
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

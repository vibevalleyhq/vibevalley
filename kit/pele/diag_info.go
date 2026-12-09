package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const peleInfoVersion = "0.1.0"

// --- Shared package-private helpers for special diagrams (sp-prefixed to avoid collisions) ---

type spTokenStream[K comparable] struct {
	kinds  []K
	valid  []bool
	starts []int
	ends   []int
	src    string
}

type spTokenBuilder[K comparable] struct {
	kinds  []K
	valid  []bool
	starts []int
	ends   []int
	src    string
}

func spNewTokenBuilder[K comparable](src string) *spTokenBuilder[K] {
	return &spTokenBuilder[K]{src: src}
}

func (tb *spTokenBuilder[K]) push(kind K, start, end int) {
	tb.kinds = append(tb.kinds, kind)
	tb.valid = append(tb.valid, true)
	tb.starts = append(tb.starts, start)
	tb.ends = append(tb.ends, end)
}

func (tb *spTokenBuilder[K]) tryPush(kind K, end int, ok bool, p *int) bool {
	if !ok {
		return false
	}
	tb.push(kind, *p, end)
	*p = end
	return true
}

func (tb *spTokenBuilder[K]) finish() spTokenStream[K] {
	var zero K
	n := len(tb.src)
	tb.kinds = append(tb.kinds, zero)
	tb.valid = append(tb.valid, false)
	tb.starts = append(tb.starts, n)
	tb.ends = append(tb.ends, n)
	return spTokenStream[K]{
		kinds:  tb.kinds,
		valid:  tb.valid,
		starts: tb.starts,
		ends:   tb.ends,
		src:    tb.src,
	}
}

type spTokenReader[K comparable] struct {
	i       int
	tokens  spTokenStream[K]
	diagram DiagramType
	origin  *SourceMap
	nameOf  func(K) string
}

func spNewTokenReader[K comparable](tokens spTokenStream[K], diagram DiagramType, origin *SourceMap, nameOf func(K) string) *spTokenReader[K] {
	return &spTokenReader[K]{
		i:       0,
		tokens:  tokens,
		diagram: diagram,
		origin:  origin,
		nameOf:  nameOf,
	}
}

func (r *spTokenReader[K]) kind() (K, bool) {
	return r.tokens.kinds[r.i], r.tokens.valid[r.i]
}

func (r *spTokenReader[K]) hasKind(k K) bool {
	return r.tokens.valid[r.i] && r.tokens.kinds[r.i] == k
}

func (r *spTokenReader[K]) peekKindAt(idx int) (K, bool) {
	if idx < 0 || idx >= len(r.tokens.valid) {
		var zero K
		return zero, false
	}
	return r.tokens.kinds[idx], r.tokens.valid[idx]
}

func (r *spTokenReader[K]) textAt(idx int) string {
	return r.tokens.src[r.tokens.starts[idx]:r.tokens.ends[idx]]
}

func (r *spTokenReader[K]) text() string {
	return r.textAt(r.i)
}

func (r *spTokenReader[K]) take() string {
	s := r.textAt(r.i)
	r.i++
	return s
}

func (r *spTokenReader[K]) accept(kind K) bool {
	if !r.tokens.valid[r.i] || r.tokens.kinds[r.i] != kind {
		return false
	}
	r.i++
	return true
}

func (r *spTokenReader[K]) expect(kind K) (string, *PeleError) {
	if !r.tokens.valid[r.i] || r.tokens.kinds[r.i] != kind {
		return "", r.fail(fmt.Sprintf("token of type '%s'", r.nameOf(kind)))
	}
	return r.take(), nil
}

func (r *spTokenReader[K]) fail(expected string) *PeleError {
	found := "end of input"
	if r.tokens.valid[r.i] {
		found = fmt.Sprintf("`%s`", r.text())
	}
	at := r.tokens.starts[r.i]
	if !r.tokens.valid[r.i] {
		k := r.i
		for k > 0 && strings.TrimSpace(r.textAt(k-1)) == "" {
			k--
		}
		if k > 0 {
			at = r.tokens.ends[k-1]
		}
	}
	return SyntaxError(
		r.diagram,
		r.tokens.src,
		at,
		fmt.Sprintf("Expecting %s but found %s.", expected, found),
		false,
		r.origin,
	)
}

type spHiddenScanner struct {
	unclosedDescr bool
	deadYAML      bool
	deadDir       bool
}

func spScanAccTitle(src string, at int) (int, bool) {
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if !strings.HasPrefix(src[p:], "accTitle") {
		return 0, false
	}
	p += 8
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if p >= len(src) || src[p] != ':' {
		return 0, false
	}
	p++
	for p < len(src) && src[p] != '\n' && src[p] != '\r' {
		if src[p] == '%' && p+1 < len(src) && src[p+1] == '%' {
			break
		}
		p++
	}
	return p, true
}

func spScanAccDescr(src string, at int, unclosedBrace *bool) (int, bool) {
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if !strings.HasPrefix(src[p:], "accDescr") {
		return 0, false
	}
	p += 8
	q := p
	for q < len(src) && (src[q] == ' ' || src[q] == '\t') {
		q++
	}
	if q < len(src) && src[q] == ':' {
		q++
		for q < len(src) && src[q] != '\n' && src[q] != '\r' {
			if src[q] == '%' && q+1 < len(src) && src[q+1] == '%' {
				break
			}
			q++
		}
		return q, true
	}
	ws := SkipSpaces(src, p)
	if ws < len(src) && src[ws] == '{' {
		if *unclosedBrace {
			return 0, false
		}
		if rel := strings.IndexByte(src[ws+1:], '}'); rel >= 0 {
			return ws + 1 + rel + 1, true
		}
		*unclosedBrace = true
	}
	return 0, false
}

func spScanTitle(src string, at int) (int, bool) {
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if !strings.HasPrefix(src[p:], "title") {
		return 0, false
	}
	p += 5
	if p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
		for p < len(src) && src[p] != '\n' && src[p] != '\r' {
			if src[p] == '%' && p+1 < len(src) && src[p+1] == '%' {
				break
			}
			p++
		}
	}
	return p, true
}

func spScanYAMLBlock(src string, at int, dead *bool) (int, bool) {
	if *dead || !strings.HasPrefix(src[at:], "---") {
		return 0, false
	}
	p := at + 3
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	nlEnd, ok := ScanNewline(src, p)
	if !ok {
		return 0, false
	}
	cur := nlEnd
	for cur < len(src) {
		if strings.HasPrefix(src[cur:], "---") {
			after := cur + 3
			if e, ok := ScanNewline(src, after); ok {
				return e, true
			}
			if after == len(src) || isFirstRuneSpace(src[after:]) {
				return after, true
			}
		}
		rel := strings.IndexByte(src[cur:], '\n')
		if rel < 0 {
			break
		}
		cur += rel + 1
	}
	*dead = true
	return 0, false
}

func spScanDirective(src string, at int, dead *bool) (int, bool) {
	if *dead {
		return 0, false
	}
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if !strings.HasPrefix(src[p:], "%%{") {
		return 0, false
	}
	if rel := strings.Index(src[p+3:], "}%%"); rel >= 0 {
		after := p + 3 + rel + 3
		if e, ok := ScanNewline(src, after); ok {
			return e, true
		}
		if after == len(src) || isFirstRuneSpace(src[after:]) {
			return after, true
		}
	}
	*dead = true
	return 0, false
}

func spScanHidden(src string, at int, deadYAML, deadDir *bool) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	b := src[at]
	if b == ' ' || b == '\t' {
		if end, ok := spScanDirective(src, at, deadDir); ok {
			return end, true
		}
		if end, ok := ScanSingleLineComment(src, at); ok {
			return end, true
		}
		if end, ok := ScanWhitespace(src, at); ok {
			return end, true
		}
	} else if b == '-' {
		if end, ok := spScanYAMLBlock(src, at, deadYAML); ok {
			return end, true
		}
	} else if b == '%' {
		if end, ok := spScanDirective(src, at, deadDir); ok {
			return end, true
		}
		if end, ok := ScanSingleLineComment(src, at); ok {
			return end, true
		}
	}
	return 0, false
}

func spScanIDHyphen(src string, at int) (int, bool) {
	if at >= len(src) || !IsWord(rune(src[at])) {
		return 0, false
	}
	p := at + 1
	lastWord := p
	for p < len(src) && (IsWord(rune(src[p])) || src[p] == '-') {
		if IsWord(rune(src[p])) {
			lastWord = p + 1
		}
		p++
	}
	return lastWord, true
}

func (h *spHiddenScanner) tryAcc(src string, p *int, pushDescr, pushTitle func(start, end int)) bool {
	b := src[*p]
	if b == '\t' || b == ' ' || b == 'a' {
		if end, ok := spScanAccDescr(src, *p, &h.unclosedDescr); ok {
			pushDescr(*p, end)
			*p = end
			return true
		}
		if end, ok := spScanAccTitle(src, *p); ok {
			pushTitle(*p, end)
			*p = end
			return true
		}
	}
	return false
}

func (h *spHiddenScanner) tryAccAndTitle(src string, p *int, pushDescr, pushTitle, pushDiagramTitle func(start, end int)) bool {
	if h.tryAcc(src, p, pushDescr, pushTitle) {
		return true
	}
	b := src[*p]
	if b == '\t' || b == ' ' || b == 't' {
		if end, ok := spScanTitle(src, *p); ok {
			pushDiagramTitle(*p, end)
			*p = end
			return true
		}
	}
	return false
}

func (h *spHiddenScanner) tryHidden(src string, p *int) bool {
	if end, ok := spScanHidden(src, *p, &h.deadYAML, &h.deadDir); ok {
		*p = end
		return true
	}
	return false
}

func spTrimAccTitle(raw string) string {
	if raw == "" {
		return ""
	}
	return strings.TrimLeftFunc(raw, IsSpace)
}

func spTrimAccDescr(raw string) string {
	if raw == "" {
		return ""
	}
	var out strings.Builder
	out.Grow(len(raw))
	afterNL := false
	for _, ch := range raw {
		if afterNL && IsSpace(ch) && ch != '\n' {
			continue
		}
		afterNL = ch == '\n'
		out.WriteRune(ch)
	}
	return out.String()
}

func spOptFloat(p *float64, fallback float64) float64 {
	if p != nil {
		return *p
	}
	return fallback
}

func spJSNumberString(value float64) string {
	if math.IsNaN(value) {
		return "NaN"
	}
	if math.IsInf(value, 0) {
		if math.Signbit(value) {
			return "-Infinity"
		}
		return "Infinity"
	}
	if value == 0.0 {
		return "0"
	}
	abs := math.Abs(value)
	if abs < 1e-6 || abs >= 1e21 {
		s := strconv.FormatFloat(value, 'e', -1, 64)
		if at := strings.IndexByte(s, 'e'); at >= 0 {
			mant := s[:at+1]
			exp := s[at+1:]
			sign := ""
			if strings.HasPrefix(exp, "+") || strings.HasPrefix(exp, "-") {
				sign = exp[:1]
				exp = exp[1:]
			} else {
				sign = "+"
			}
			exp = strings.TrimLeft(exp, "0")
			if exp == "" {
				exp = "0"
			}
			return mant + sign + exp
		}
		return s
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func spIsASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func spIsASCIIAlnum(b byte) bool {
	return spIsASCIIAlpha(b) || (b >= '0' && b <= '9')
}

func spNextRune(src string, p int) (rune, int) {
	if p >= len(src) {
		return 0, 0
	}
	return utf8.DecodeRuneInString(src[p:])
}

// --- Info diagram implementation ---

type InfoModel struct {
	Title    string
	AccTitle string
	AccDescr string
}

func (m *InfoModel) DiagramType() DiagramType { return DiagramInfo }

type infoTok uint8

const (
	infoTokShowInfo infoTok = iota
	infoTokInfo
	infoTokAccDescr
	infoTokAccTitle
	infoTokTitle
	infoTokNewline
)

func infoTokName(k infoTok) string {
	switch k {
	case infoTokShowInfo:
		return "showInfo"
	case infoTokInfo:
		return "info"
	case infoTokAccDescr:
		return "ACC_DESCR"
	case infoTokAccTitle:
		return "ACC_TITLE"
	case infoTokTitle:
		return "TITLE"
	case infoTokNewline:
		return "NEWLINE"
	default:
		return ""
	}
}

type infoAst struct {
	title    string
	accTitle string
	accDescr string
}

func tokenizeInfo(src string, origin *SourceMap) (spTokenStream[infoTok], *PeleError) {
	tb := spNewTokenBuilder[infoTok](src)
	var hidden spHiddenScanner
	n := len(src)
	p := 0
	for p < n {
		b := src[p]
		if b == 's' {
			if end, ok := ScanKeyword(src, p, "showInfo"); tb.tryPush(infoTokShowInfo, end, ok, &p) {
				continue
			}
		}
		if b == 'i' {
			if end, ok := ScanKeyword(src, p, "info"); tb.tryPush(infoTokInfo, end, ok, &p) {
				continue
			}
		}
		if hidden.tryAccAndTitle(src, &p,
			func(s, e int) { tb.push(infoTokAccDescr, s, e) },
			func(s, e int) { tb.push(infoTokAccTitle, s, e) },
			func(s, e int) { tb.push(infoTokTitle, s, e) },
		) {
			continue
		}
		if b == '\r' || b == '\n' {
			if end, ok := ScanNewline(src, p); tb.tryPush(infoTokNewline, end, ok, &p) {
				continue
			}
		}
		if hidden.tryHidden(src, &p) {
			continue
		}
		return spTokenStream[infoTok]{}, SyntaxError(DiagramInfo, src, p, "", true, origin)
	}
	return tb.finish(), nil
}

func parseInfo(src string, origin *SourceMap) (infoAst, *PeleError) {
	tokens, err := tokenizeInfo(src, origin)
	if err != nil {
		return infoAst{}, err
	}
	r := spNewTokenReader(tokens, DiagramInfo, origin, infoTokName)
	var ast infoAst

	for r.hasKind(infoTokNewline) {
		r.i++
	}
	if _, err := r.expect(infoTokInfo); err != nil {
		return infoAst{}, err
	}
	for r.hasKind(infoTokNewline) {
		r.i++
	}
	if r.accept(infoTokShowInfo) {
		for r.hasKind(infoTokNewline) {
			r.i++
		}
	}
	for {
		kind, ok := r.kind()
		if !ok {
			break
		}
		switch kind {
		case infoTokAccDescr:
			ast.accDescr = AccDescrValue(r.take())
		case infoTokAccTitle:
			ast.accTitle = AccTitleValue(r.take())
		case infoTokTitle:
			ast.title = TitleValue(r.take())
		default:
			return infoAst{}, r.fail("a title or the end of input")
		}
		if _, ok := r.kind(); !ok {
			break
		}
		if !r.hasKind(infoTokNewline) {
			return infoAst{}, r.fail("a line break or the end of input")
		}
		for r.hasKind(infoTokNewline) {
			r.i++
		}
	}
	return ast, nil
}

func buildInfo(ast infoAst, title string) *InfoModel {
	resolvedTitle := ast.title
	if resolvedTitle == "" {
		resolvedTitle = title
	}
	return &InfoModel{
		Title:    resolvedTitle,
		AccTitle: spTrimAccTitle(ast.accTitle),
		AccDescr: spTrimAccDescr(ast.accDescr),
	}
}

func (m *InfoModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	pad := spOptFloat(ctx.Options.Padding, 8.0)

	title := LayoutLabel(m.Title, false, ctx.Measurer, size, 4000.0, TextStyleBold, ctx.Icons, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 8.0
	}
	versionText := "Pele v" + peleInfoVersion
	text := LayoutLabel(versionText, false, ctx.Measurer, size, 4000.0, TextStyleNone, ctx.Icons, nil)

	width := math.Ceil(math.Max(title.Width, text.Width) + 2.0*pad)
	height := math.Ceil(titleHeight + text.Height + 2.0*pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	verAttrs := fmt.Sprintf(` class="pele-version" fill="%s"`, ctx.Theme.Muted())
	content := LabelSVG(&title, width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons) +
		LabelSVG(&text, width/2.0, pad+titleHeight+text.Height/2.0, verAttrs, ctx.Theme, ctx.Icons)

	return ctx.FinishPlain("info", width, height, size, Accessible{
		AccTitle: m.AccTitle,
		AccDescr: m.AccDescr,
	}, content), nil
}

func registerDiag_info() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramInfo,
		Section: "info",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			ast, err := parseInfo(src, ctx.Origin)
			if err != nil {
				return nil, err
			}
			return buildInfo(ast, ctx.Title), nil
		},
	})
}

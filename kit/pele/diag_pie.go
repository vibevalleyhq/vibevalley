package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramPie,
		Section: "pie",
		ParseFn: parsePieModel,
	})
}

// --- Shared unexported Langium/Chevrotain scanner helpers for chart diagrams ---

type chartHiddenScanner struct {
	deadYAML     bool
	deadDir      bool
	unclosedDesc bool
}

func chartScanAccTitle(src string, at int) (int, bool) {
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

func chartScanAccDescr(src string, at int, unclosed *bool) (int, bool) {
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
		if *unclosed {
			return 0, false
		}
		if rel := strings.IndexByte(src[ws+1:], '}'); rel >= 0 {
			return ws + 1 + rel + 1, true
		}
		*unclosed = true
	}
	return 0, false
}

func chartScanTitle(src string, at int) (int, bool) {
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

func chartScanYAMLBlock(src string, at int, dead *bool) (int, bool) {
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
		if rel := strings.IndexByte(src[cur:], '\n'); rel >= 0 {
			cur += rel + 1
		} else {
			break
		}
	}
	*dead = true
	return 0, false
}

func chartScanDirective(src string, at int, dead *bool) (int, bool) {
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

func (h *chartHiddenScanner) scanHidden(src string, at int) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	b := src[at]
	switch b {
	case '\t', ' ':
		if end, ok := chartScanDirective(src, at, &h.deadDir); ok {
			return end, true
		}
		if end, ok := ScanSingleLineComment(src, at); ok {
			return end, true
		}
		if end, ok := ScanWhitespace(src, at); ok {
			return end, true
		}
	case '-':
		if end, ok := chartScanYAMLBlock(src, at, &h.deadYAML); ok {
			return end, true
		}
	case '%':
		if end, ok := chartScanDirective(src, at, &h.deadDir); ok {
			return end, true
		}
		if end, ok := ScanSingleLineComment(src, at); ok {
			return end, true
		}
	}
	return 0, false
}

func chartFormatJSNumber(v float64) string {
	if v == 0 {
		return "0"
	}
	if math.Trunc(v) == v && math.Abs(v) < 1e15 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func chartNextRune(s string, p int) (rune, int) {
	return utf8.DecodeRuneInString(s[p:])
}

// --- Pie Diagram ---

type PieSection struct {
	Label string
	Value float64
}

type PieModel struct {
	Title    string
	AccTitle string
	AccDescr string
	ShowData bool
	Sections []PieSection
}

func (m *PieModel) DiagramType() DiagramType { return DiagramPie }

func (m *PieModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderPie(m, ctx), nil
}

type pieTokKind uint8

const (
	pieTokEOF pieTokKind = iota
	pieTokShowData
	pieTokPie
	pieTokColon
	pieTokNumber
	pieTokAccDescr
	pieTokAccTitle
	pieTokTitle
	pieTokString
	pieTokNewline
)

func pieTokName(k pieTokKind) string {
	switch k {
	case pieTokShowData:
		return "showData"
	case pieTokPie:
		return "pie"
	case pieTokColon:
		return ":"
	case pieTokNumber:
		return "NUMBER_PIE"
	case pieTokAccDescr:
		return "ACC_DESCR"
	case pieTokAccTitle:
		return "ACC_TITLE"
	case pieTokTitle:
		return "TITLE"
	case pieTokString:
		return "STRING"
	case pieTokNewline:
		return "NEWLINE"
	default:
		return "EOF"
	}
}

type pieToken struct {
	kind  pieTokKind
	start int
	end   int
}

type pieNumberScanner struct {
	from        int
	end         int
	hasFraction bool
	fraction    int
}

func (ns *pieNumberScanner) scan(src string, p int) (int, bool) {
	at := p
	if at < len(src) && src[at] == '-' {
		at++
	}
	if at < ns.from || at >= ns.end {
		ns.from = at
		end := at
		for end < len(src) && src[end] >= '0' && src[end] <= '9' {
			end++
		}
		ns.end = end
		ns.hasFraction = false
		if end > at && end < len(src) && src[end] == '.' {
			stop := end + 1
			for stop < len(src) && src[stop] >= '0' && src[stop] <= '9' {
				stop++
			}
			length := stop - end - 1
			if length > 0 && (stop >= len(src) || src[stop] != '.') {
				ns.hasFraction = true
				ns.fraction = stop
			} else if length > 1 {
				ns.hasFraction = true
				ns.fraction = stop - 1
			}
		}
	}
	if ns.end == at {
		return 0, false
	}
	if ns.hasFraction {
		return ns.fraction, true
	}
	if at < len(src) && src[at] == '0' {
		if at+1 < len(src) && src[at+1] == '.' {
			return 0, false
		}
		return at + 1, true
	}
	if ns.end >= len(src) || src[ns.end] != '.' {
		return ns.end, true
	}
	if ns.end > at+1 {
		return ns.end - 1, true
	}
	return 0, false
}

func tokenizePie(src string, origin *SourceMap) ([]pieToken, *PeleError) {
	var tokens []pieToken
	var numScanner pieNumberScanner
	var hidden chartHiddenScanner
	n := len(src)
	p := 0
	for p < n {
		b := src[p]
		if b == ':' {
			tokens = append(tokens, pieToken{pieTokColon, p, p + 1})
			p++
			continue
		}
		if b == 's' {
			if end, ok := ScanKeyword(src, p, "showData"); ok {
				tokens = append(tokens, pieToken{pieTokShowData, p, end})
				p = end
				continue
			}
		}
		if b == 'p' {
			if end, ok := ScanKeyword(src, p, "pie"); ok {
				tokens = append(tokens, pieToken{pieTokPie, p, end})
				p = end
				continue
			}
		}
		if b == '-' || (b >= '0' && b <= '9') {
			if end, ok := numScanner.scan(src, p); ok {
				tokens = append(tokens, pieToken{pieTokNumber, p, end})
				p = end
				continue
			}
		}
		if b == ' ' || b == '\t' || b == 'a' || b == 't' {
			if end, ok := chartScanAccDescr(src, p, &hidden.unclosedDesc); ok {
				tokens = append(tokens, pieToken{pieTokAccDescr, p, end})
				p = end
				continue
			}
			if end, ok := chartScanAccTitle(src, p); ok {
				tokens = append(tokens, pieToken{pieTokAccTitle, p, end})
				p = end
				continue
			}
			if end, ok := chartScanTitle(src, p); ok {
				tokens = append(tokens, pieToken{pieTokTitle, p, end})
				p = end
				continue
			}
		}
		if b == '"' || b == '\'' {
			if end, ok := ScanString(src, p); ok {
				tokens = append(tokens, pieToken{pieTokString, p, end})
				p = end
				continue
			}
		}
		if b == '\r' || b == '\n' {
			if end, ok := ScanNewline(src, p); ok {
				tokens = append(tokens, pieToken{pieTokNewline, p, end})
				p = end
				continue
			}
		}
		if end, ok := hidden.scanHidden(src, p); ok {
			p = end
			continue
		}
		return nil, SyntaxError(DiagramPie, src, p, "", true, origin)
	}
	tokens = append(tokens, pieToken{pieTokEOF, n, n})
	return tokens, nil
}

func parsePieModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	tokens, err := tokenizePie(src, ctx.Origin)
	if err != nil {
		return nil, err
	}
	i := 0
	kind := func() pieTokKind { return tokens[i].kind }
	textAt := func(idx int) string { return src[tokens[idx].start:tokens[idx].end] }
	take := func() string {
		s := textAt(i)
		i++
		return s
	}
	fail := func(expected string) *PeleError {
		found := "end of input"
		if kind() != pieTokEOF {
			found = "`" + textAt(i) + "`"
		}
		at := tokens[i].start
		if kind() == pieTokEOF {
			k := i
			for k > 0 && strings.TrimSpace(textAt(k-1)) == "" {
				k--
			}
			if k > 0 {
				at = tokens[k-1].end
			}
		}
		return SyntaxError(DiagramPie, src, at, fmt.Sprintf("Expecting %s but found %s.", expected, found), false, ctx.Origin)
	}
	expect := func(k pieTokKind) (string, *PeleError) {
		if kind() != k {
			return "", fail(fmt.Sprintf("token of type '%s'", pieTokName(k)))
		}
		return take(), nil
	}
	endOfLine := func() *PeleError {
		if kind() == pieTokEOF {
			return nil
		}
		if kind() != pieTokNewline {
			return fail("a line break or the end of input")
		}
		for kind() == pieTokNewline {
			i++
		}
		return nil
	}

	for kind() == pieTokNewline {
		i++
	}
	if _, err := expect(pieTokPie); err != nil {
		return nil, err
	}
	showData := false
	if kind() == pieTokShowData {
		i++
		showData = true
	}

	var astTitle, astAccTitle, astAccDescr string
	var rawSections []PieSection

	for kind() != pieTokEOF {
		switch kind() {
		case pieTokNewline:
			i++
		case pieTokAccDescr:
			astAccDescr = AccDescrValue(take())
			if err := endOfLine(); err != nil {
				return nil, err
			}
		case pieTokAccTitle:
			astAccTitle = AccTitleValue(take())
			if err := endOfLine(); err != nil {
				return nil, err
			}
		case pieTokTitle:
			astTitle = TitleValue(take())
			if err := endOfLine(); err != nil {
				return nil, err
			}
		case pieTokString:
			label := StringValue(take())
			if _, err := expect(pieTokColon); err != nil {
				return nil, err
			}
			numText, err := expect(pieTokNumber)
			if err != nil {
				return nil, err
			}
			val, _ := strconv.ParseFloat(numText, 64)
			rawSections = append(rawSections, PieSection{Label: label, Value: val})
			if err := endOfLine(); err != nil {
				return nil, err
			}
		default:
			return nil, fail("a section, a title, or a line break")
		}
	}

	seen := make(map[string]struct{}, len(rawSections))
	sections := make([]PieSection, 0, len(rawSections))
	for _, sec := range rawSections {
		if sec.Value < 0 {
			return nil, NewPeleError(
				fmt.Sprintf(`"%s" has invalid value: %s. Negative values are not allowed in pie charts. All slice values must be >= 0.`,
					sec.Label, chartFormatJSNumber(sec.Value)),
				ErrorSemantic,
			).WithDiagramType(DiagramPie)
		}
		if _, dup := seen[sec.Label]; !dup {
			seen[sec.Label] = struct{}{}
			sections = append(sections, sec)
		}
	}

	resolvedTitle := astTitle
	if resolvedTitle == "" {
		resolvedTitle = ctx.Title
	}
	accTitle := ""
	if astAccTitle != "" {
		accTitle = TrimAccTitle(astAccTitle)
	}
	accDescr := ""
	if astAccDescr != "" {
		accDescr = CollapseNewlineWS(astAccDescr)
	}

	return &PieModel{
		Title:    resolvedTitle,
		AccTitle: accTitle,
		AccDescr: accDescr,
		ShowData: showData,
		Sections: sections,
	}, nil
}

// --- Pie Rendering ---

const (
	pieRadius  = 120.0
	pieSwatch  = 12.0
	pieRow     = 26.0
	pieGap     = 32.0
	pieOutside = 28.0
)

func piePoint(angle, radius float64) string {
	return fmt.Sprintf("%s,%s", Num(math.Sin(angle)*radius), Num(-math.Cos(angle)*radius))
}

func pieSlicePath(start, end, outer, inner float64) string {
	if end-start >= math.Pi*2.0-1e-9 {
		ring := func(r float64, sweep int) string {
			nr := Num(r)
			neg := Num(-r)
			return fmt.Sprintf("M0,%sA%s,%s 0 1 %d 0,%sA%s,%s 0 1 %d 0,%sZ", neg, nr, nr, sweep, nr, nr, nr, sweep, neg)
		}
		out := ring(outer, 1)
		if inner > 0 {
			out += ring(inner, 0)
		}
		return out
	}
	large := 0
	if end-start > math.Pi {
		large = 1
	}
	if inner <= 0 {
		return fmt.Sprintf("M0,0L%sA%s,%s 0 %d 1 %sZ", piePoint(start, outer), Num(outer), Num(outer), large, piePoint(end, outer))
	}
	return fmt.Sprintf("M%sA%s,%s 0 %d 1 %sL%sA%s,%s 0 %d 0 %sZ",
		piePoint(start, outer), Num(outer), Num(outer), large, piePoint(end, outer),
		piePoint(end, inner), Num(inner), Num(inner), large, piePoint(start, inner))
}

func renderPie(model *PieModel, ctx *RenderContext) Rendered {
	return FitWidth(ctx.Options, pieRadius*2.0, 140.0, func(diameter float64, tight bool) Rendered {
		return drawPie(model, ctx, diameter/2.0, tight)
	})
}

func drawPie(model *PieModel, ctx *RenderContext, radius float64, tight bool) Rendered {
	size := 16.0
	pad := 8.0
	if ctx.Options != nil {
		if ctx.Options.FontSize != nil {
			size = *ctx.Options.FontSize
		}
		if ctx.Options.Padding != nil {
			pad = *ctx.Options.Padding
		}
	}
	small := math.Round(size * 0.875)

	textPosition := 0.75
	inner := 0.0
	placed := "right"
	if ctx.Config != nil {
		pieCfg := &ctx.Config.Pie
		if pieCfg.TextPosition != nil && *pieCfg.TextPosition >= 0 && *pieCfg.TextPosition <= 1 {
			textPosition = *pieCfg.TextPosition
		}
		if pieCfg.DonutHole != nil && *pieCfg.DonutHole > 0 && *pieCfg.DonutHole <= 0.9 {
			inner = *pieCfg.DonutHole * radius
		}
		if pieCfg.LegendPosition != nil && *pieCfg.LegendPosition != "" {
			placed = *pieCfg.LegendPosition
		}
	}
	legendPosition := placed
	if tight && (placed == "left" || placed == "right") {
		legendPosition = "bottom"
	}

	entries := model.Sections
	sum := 0.0
	for _, e := range entries {
		sum += e.Value
	}

	legend := make([]Label, len(entries))
	legendWidth := 0.0
	for idx, e := range entries {
		txt := e.Label
		if model.ShowData {
			txt = fmt.Sprintf("%s [%s]", e.Label, chartFormatJSNumber(e.Value))
		}
		lbl := LayoutLabel(txt, false, ctx.Measurer, small, 4000.0, TextStyleNone, ctx.Icons, nil)
		legend[idx] = lbl
		if lbl.Width > legendWidth {
			legendWidth = lbl.Width
		}
	}
	if len(legend) > 0 {
		legendWidth += pieSwatch + 8.0
	}
	legendHeight := float64(len(legend)) * pieRow

	title := LayoutLabel(model.Title, false, ctx.Measurer, size, TitleRoom(ctx.Options), TextStyleBold, ctx.Icons, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 16.0
	}

	shares := make([]float64, len(entries))
	narrow := make([]bool, len(entries))
	anyNarrow := false
	for idx, e := range entries {
		share := 0.0
		if sum > 0 {
			s := e.Value / sum
			if s*100.0 >= 1.0 && int64(math.Round(s*100.0)) != 0 {
				share = s
			}
		}
		shares[idx] = share
		if share > 0 && share < 0.5 {
			chord := 2.0 * radius * textPosition * math.Sin(share*math.Pi)
			pct := fmt.Sprintf("%d%%", int64(math.Round(share*100.0)))
			if chord < ctx.Measurer.Width(pct, small, TextStyleNone)+6.0 {
				narrow[idx] = true
				anyNarrow = true
			}
		}
	}
	margin := 0.0
	if anyNarrow {
		margin = pieOutside
	}

	side := legendPosition == "left" || legendPosition == "right" || legendPosition == "center"
	stacked := legendPosition == "top" || legendPosition == "bottom"
	diameter := (radius + margin) * 2.0
	width := diameter
	height := diameter
	if legendPosition == "left" || legendPosition == "right" {
		if legendWidth > 0 {
			width += pieGap + legendWidth
		}
		height = math.Max(height, legendHeight)
	} else if stacked {
		width = math.Max(width, legendWidth)
		if legendHeight > 0 {
			height += 20.0 + legendHeight
		}
	}
	width = math.Max(width, title.Width)

	var cx float64
	switch legendPosition {
	case "left":
		cx = pad + legendWidth + pieGap + diameter/2.0
	case "right":
		cx = pad + diameter/2.0
	default:
		cx = pad + width/2.0
	}
	bodyTop := pad + titleHeight
	var cy float64
	if legendPosition == "top" {
		cy = bodyTop + legendHeight + 20.0 + diameter/2.0
	} else if stacked {
		cy = bodyTop + diameter/2.0
	} else {
		cy = bodyTop + height/2.0
	}

	var slices, labels, outside strings.Builder
	angle := 0.0
	rim := radius + pieOutside/2.0
	type placedBox struct{ x, y, w float64 }
	var placedOutside []placedBox
	isClear := func(x, y, w float64) bool {
		for _, o := range placedOutside {
			if math.Abs(x-o.x) < (w+o.w)/2.0+2.0 && math.Abs(y-o.y) < small+2.0 {
				return false
			}
		}
		return true
	}

	for idx, e := range entries {
		share := shares[idx]
		if share == 0 {
			continue
		}
		end := angle + share*math.Pi*2.0
		slices.WriteString(fmt.Sprintf(
			`<path class="pele-slice" data-id="%s" d="%s" fill="%s"/>`,
			EscText(e.Label),
			pieSlicePath(angle, end, radius, inner),
			ctx.Theme.SeriesColor(idx, ctx.Palette),
		))
		mid := (angle + end) / 2.0
		pctText := fmt.Sprintf("%d%%", int64(math.Round(share*100.0)))
		if narrow[idx] {
			tw := ctx.Measurer.Width(pctText, small, TextStyleNone)
			at := mid
			for step := 0; step < 360; step++ {
				if isClear(math.Sin(at)*rim, -math.Cos(at)*rim, tw) {
					break
				}
				at += 2.0 / rim
			}
			x := math.Sin(at) * rim
			y := -math.Cos(at) * rim
			placedOutside = append(placedOutside, placedBox{x, y, tw})
			outside.WriteString(fmt.Sprintf(`<text x="%s" y="%s">%s</text>`, Num(x), Num(y+small*0.35), pctText))
		} else {
			r := radius * textPosition
			ink := ctx.Palette.SeriesInkFill(idx, ctx.Theme)
			labels.WriteString(fmt.Sprintf(`<text %s%s>%s</text>`,
				XYAttrs(math.Sin(mid)*r, -math.Cos(mid)*r+small*0.35), ink, pctText))
		}
		angle = end
	}
	if slices.Len() == 0 {
		slices.WriteString(fmt.Sprintf(`<circle class="pele-slice" r="%s" fill="none" stroke="%s"/>`, Num(radius), ctx.Theme.Border()))
	}

	var lx, ly float64
	if legendPosition == "right" {
		lx = cx + diameter/2.0 + pieGap
		ly = bodyTop + (height-legendHeight)/2.0
	} else if legendPosition == "left" {
		lx = pad
		ly = bodyTop + (height-legendHeight)/2.0
	} else if side {
		lx = cx - legendWidth/2.0
		ly = cy - legendHeight/2.0
	} else {
		lx = pad + (width-legendWidth)/2.0
		if legendPosition == "top" {
			ly = bodyTop
		} else {
			ly = bodyTop + diameter + 20.0
		}
	}

	var legendOut strings.Builder
	for idx := range legend {
		lbl := &legend[idx]
		y := ly + float64(idx)*pieRow + pieRow/2.0
		legendOut.WriteString(fmt.Sprintf(
			`<g class="pele-legend-item" data-id="%s"><rect %s rx="2" fill="%s"/>%s</g>`,
			EscText(entries[idx].Label),
			RectBox(lx, y-pieSwatch/2.0, pieSwatch, pieSwatch),
			ctx.Theme.SeriesColor(idx, ctx.Palette),
			LabelSVG(lbl, lx+pieSwatch+8.0+lbl.Width/2.0, y, "", ctx.Theme, ctx.Icons),
		))
	}

	totalWidth := math.Ceil(width + 2.0*pad)
	totalHeight := math.Ceil(height + titleHeight + 2.0*pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, totalWidth/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	content.WriteString(fmt.Sprintf(
		`<g class="pele-slices" %s stroke="%s" stroke-width="1" stroke-linejoin="round">%s</g>`,
		TranslateAttr(cx, cy), ctx.Theme.Bg(), slices.String(),
	))
	if labels.Len() > 0 {
		content.WriteString(fmt.Sprintf(
			`<g class="pele-slice-labels" %s font-size="%s" text-anchor="middle" fill="%s">%s</g>`,
			TranslateAttr(cx, cy), Num(small), ctx.Theme.Bg(), labels.String(),
		))
	}
	if outside.Len() > 0 {
		content.WriteString(fmt.Sprintf(
			`<g class="pele-slice-labels" %s font-size="%s" text-anchor="middle">%s</g>`,
			TranslateAttr(cx, cy), Num(small), outside.String(),
		))
	}
	if legendOut.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-legend" font-size="%s">%s</g>`, Num(small), legendOut.String()))
	}

	return ctx.FinishPlain(
		"pie",
		totalWidth, totalHeight, size,
		Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr},
		content.String(),
	)
}

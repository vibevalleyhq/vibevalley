package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

func registerDiag_radar() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramRadar,
		Section: "radar",
		ParseFn: parseRadarModel,
	})
}

type RadarGraticule uint8

const (
	RadarGraticuleCircle RadarGraticule = iota
	RadarGraticulePolygon
)

type RadarAxis struct {
	Name  string
	Label string
}

type RadarCurve struct {
	Name    string
	Label   string
	Entries []float64
}

type RadarOptions struct {
	ShowLegend bool
	Ticks      float64
	Max        *float64
	Min        float64
	Graticule  RadarGraticule
}

type RadarModel struct {
	Title    string
	AccTitle string
	AccDescr string
	Axes     []RadarAxis
	Curves   []RadarCurve
	Options  RadarOptions
}

func (m *RadarModel) DiagramType() DiagramType { return DiagramRadar }

func (m *RadarModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderRadar(m, ctx), nil
}

const radarMaxTicks = 32.0

type rdTokKind uint8

const (
	rdTokEOF rdTokKind = iota
	rdTokRadarColon
	rdTokRadar
	rdTokShowLegend
	rdTokGraticule
	rdTokCurve
	rdTokTicks
	rdTokAxis
	rdTokMax
	rdTokMin
	rdTokColon
	rdTokComma
	rdTokOpen
	rdTokClose
	rdTokOpenBrace
	rdTokCloseBrace
	rdTokGraticuleValue
	rdTokBoolean
	rdTokAccDescr
	rdTokAccTitle
	rdTokTitle
	rdTokNumber
	rdTokString
	rdTokID
	rdTokNewline
)

func rdTokName(k rdTokKind) string {
	switch k {
	case rdTokRadarColon:
		return "radar-beta:"
	case rdTokRadar:
		return "radar-beta"
	case rdTokShowLegend:
		return "showLegend"
	case rdTokGraticule:
		return "graticule"
	case rdTokCurve:
		return "curve"
	case rdTokTicks:
		return "ticks"
	case rdTokAxis:
		return "axis"
	case rdTokMax:
		return "max"
	case rdTokMin:
		return "min"
	case rdTokColon:
		return ":"
	case rdTokComma:
		return ","
	case rdTokOpen:
		return "["
	case rdTokClose:
		return "]"
	case rdTokOpenBrace:
		return "{"
	case rdTokCloseBrace:
		return "}"
	case rdTokGraticuleValue:
		return "GRATICULE"
	case rdTokBoolean:
		return "BOOLEAN"
	case rdTokAccDescr:
		return "ACC_DESCR"
	case rdTokAccTitle:
		return "ACC_TITLE"
	case rdTokTitle:
		return "TITLE"
	case rdTokNumber:
		return "NUMBER"
	case rdTokString:
		return "STRING"
	case rdTokID:
		return "ID"
	case rdTokNewline:
		return "NEWLINE"
	default:
		return "EOF"
	}
}

type rdToken struct {
	kind  rdTokKind
	start int
	end   int
}

type rdNumberScanner struct {
	runFrom int
	runEnd  int
}

func (ns *rdNumberScanner) scan(src string, at int) (int, bool) {
	if at < ns.runFrom || at >= ns.runEnd {
		ns.runFrom = at
		e := at
		for e < len(src) && IsDigit(rune(src[e])) {
			e++
		}
		ns.runEnd = e
	}
	whole := ns.runEnd
	if whole == at {
		return 0, false
	}
	dot := whole < len(src) && src[whole] == '.'
	if dot {
		frac := whole + 1
		for frac < len(src) && IsDigit(rune(src[frac])) {
			frac++
		}
		length := frac - whole - 1
		if length > 0 && (frac >= len(src) || src[frac] != '.') {
			return frac, true
		}
		if length > 1 {
			return frac - 1, true
		}
	}
	if src[at] == '0' {
		return at + 1, true
	}
	if !dot {
		return whole, true
	}
	if whole-1 > at {
		return whole - 1, true
	}
	return 0, false
}

func rdScanIDHyphen(src string, at int) (int, bool) {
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

func rdHasNameRest(src string, at int) bool {
	p := at
	for p < len(src) && src[p] == '-' {
		p++
	}
	return p < len(src) && IsWord(rune(src[p]))
}

func rdScanTitleBeforeName(src string, at int) (int, bool) {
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
		return p, true
	}
	if rdHasNameRest(src, p) {
		return 0, false
	}
	return p, true
}

func rdScanAccDescr(src string, at int, lastBraceComputed *bool, lastBrace *int) (int, bool) {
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
		if !*lastBraceComputed {
			*lastBrace = strings.LastIndexByte(src, '}')
			*lastBraceComputed = true
		}
		if *lastBrace < 0 || ws+1 > *lastBrace {
			return 0, false
		}
		if rel := strings.IndexByte(src[ws+1:], '}'); rel >= 0 {
			return ws + 1 + rel + 1, true
		}
	}
	return 0, false
}

func rdScanOptionValue(src string, at int, prev rdTokKind, option rdTokKind, words []string) (int, bool) {
	for _, w := range words {
		if strings.HasPrefix(src[at:], w) {
			end := at + len(w)
			if prev == option || !rdHasNameRest(src, end) {
				return end, true
			}
		}
	}
	return 0, false
}

func tokenizeRadar(src string, origin *SourceMap) ([]rdToken, *PeleError) {
	var tokens []rdToken
	var numScanner rdNumberScanner
	var hidden chartHiddenScanner
	lastBraceComputed := false
	lastBrace := -1
	n := len(src)
	p := 0

	pushTok := func(k rdTokKind, end int) {
		tokens = append(tokens, rdToken{k, p, end})
		p = end
	}

	for p < n {
		b := src[p]
		prev := rdTokEOF
		if len(tokens) > 0 {
			prev = tokens[len(tokens)-1].kind
		}

		if b == 'r' {
			if strings.HasPrefix(src[p:], "radar-beta:") {
				pushTok(rdTokRadarColon, p+11)
				continue
			}
			if end, ok := ScanKeyword(src, p, "radar-beta"); ok {
				if idEnd, ok2 := rdScanIDHyphen(src, p); ok2 && idEnd > end {
					pushTok(rdTokID, idEnd)
				} else {
					pushTok(rdTokRadar, end)
				}
				continue
			}
		}

		var kwTok rdTokKind
		kwEnd := 0
		hasKW := false
		switch b {
		case 's':
			if strings.HasPrefix(src[p:], "showLegend") {
				kwTok, kwEnd, hasKW = rdTokShowLegend, p+10, true
			}
		case 'g':
			if strings.HasPrefix(src[p:], "graticule") {
				kwTok, kwEnd, hasKW = rdTokGraticule, p+9, true
			}
		case 'c':
			if strings.HasPrefix(src[p:], "curve") {
				kwTok, kwEnd, hasKW = rdTokCurve, p+5, true
			}
		case 't':
			if strings.HasPrefix(src[p:], "ticks") {
				kwTok, kwEnd, hasKW = rdTokTicks, p+5, true
			}
		case 'a':
			if strings.HasPrefix(src[p:], "axis") {
				kwTok, kwEnd, hasKW = rdTokAxis, p+4, true
			}
		case 'm':
			if strings.HasPrefix(src[p:], "max") {
				kwTok, kwEnd, hasKW = rdTokMax, p+3, true
			} else if strings.HasPrefix(src[p:], "min") {
				kwTok, kwEnd, hasKW = rdTokMin, p+3, true
			}
		}
		if hasKW {
			if idEnd, ok := rdScanIDHyphen(src, p); ok && idEnd > kwEnd {
				pushTok(rdTokID, idEnd)
			} else {
				pushTok(kwTok, kwEnd)
			}
			continue
		}

		switch b {
		case ':':
			pushTok(rdTokColon, p+1)
			continue
		case ',':
			pushTok(rdTokComma, p+1)
			continue
		case '[':
			pushTok(rdTokOpen, p+1)
			continue
		case ']':
			pushTok(rdTokClose, p+1)
			continue
		case '{':
			pushTok(rdTokOpenBrace, p+1)
			continue
		case '}':
			pushTok(rdTokCloseBrace, p+1)
			continue
		}

		if b == 'c' || b == 'p' {
			if end, ok := rdScanOptionValue(src, p, prev, rdTokGraticule, []string{"circle", "polygon"}); ok {
				pushTok(rdTokGraticuleValue, end)
				continue
			}
		}
		if b == 't' || b == 'f' {
			if end, ok := rdScanOptionValue(src, p, prev, rdTokShowLegend, []string{"true", "false"}); ok {
				pushTok(rdTokBoolean, end)
				continue
			}
		}
		if b == ' ' || b == '\t' || b == 'a' {
			if end, ok := rdScanAccDescr(src, p, &lastBraceComputed, &lastBrace); ok {
				pushTok(rdTokAccDescr, end)
				continue
			}
			if end, ok := chartScanAccTitle(src, p); ok {
				pushTok(rdTokAccTitle, end)
				continue
			}
		}
		if b == ' ' || b == '\t' || b == 't' {
			if end, ok := rdScanTitleBeforeName(src, p); ok {
				pushTok(rdTokTitle, end)
				continue
			}
		}
		if IsDigit(rune(b)) {
			if end, ok := numScanner.scan(src, p); ok {
				pushTok(rdTokNumber, end)
				continue
			}
		}
		if b == '"' || b == '\'' {
			if end, ok := ScanString(src, p); ok {
				pushTok(rdTokString, end)
				continue
			}
		}
		if IsWord(rune(b)) {
			if end, ok := rdScanIDHyphen(src, p); ok {
				pushTok(rdTokID, end)
				continue
			}
		}
		if b == '\r' || b == '\n' {
			if end, ok := ScanNewline(src, p); ok {
				pushTok(rdTokNewline, end)
				continue
			}
		}
		if end, ok := hidden.scanHidden(src, p); ok {
			p = end
			continue
		}
		return nil, SyntaxError(DiagramRadar, src, p, "", true, origin)
	}
	tokens = append(tokens, rdToken{rdTokEOF, n, n})
	return tokens, nil
}

type rdEntryAst struct {
	hasAxis bool
	axis    string
	value   float64
}

type rdCurveAst struct {
	name     string
	hasLabel bool
	label    string
	entries  []rdEntryAst
}

type rdAxisAst struct {
	name     string
	hasLabel bool
	label    string
}

func parseRadarModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	tokens, err := tokenizeRadar(src, ctx.Origin)
	if err != nil {
		return nil, err
	}
	i := 0
	kind := func() rdTokKind { return tokens[i].kind }
	textAt := func(idx int) string { return src[tokens[idx].start:tokens[idx].end] }
	take := func() string {
		s := textAt(i)
		i++
		return s
	}
	accept := func(k rdTokKind) bool {
		if kind() != k {
			return false
		}
		i++
		return true
	}
	fail := func(expected string) *PeleError {
		found := "end of input"
		if kind() != rdTokEOF {
			found = "`" + textAt(i) + "`"
		}
		at := tokens[i].start
		if kind() == rdTokEOF {
			k := i
			for k > 0 && strings.TrimSpace(textAt(k-1)) == "" {
				k--
			}
			if k > 0 {
				at = tokens[k-1].end
			}
		}
		return SyntaxError(DiagramRadar, src, at, fmt.Sprintf("Expecting %s but found %s.", expected, found), false, ctx.Origin)
	}
	expect := func(k rdTokKind) (string, *PeleError) {
		if kind() != k {
			return "", fail(fmt.Sprintf("token of type '%s'", rdTokName(k)))
		}
		return take(), nil
	}
	skipNewlines := func() {
		for kind() == rdTokNewline {
			i++
		}
	}
	endOfLine := func() *PeleError {
		if kind() == rdTokEOF {
			return nil
		}
		if kind() != rdTokNewline {
			return fail("a line break or the end of input")
		}
		skipNewlines()
		return nil
	}
	readLabel := func() (string, bool, *PeleError) {
		if !accept(rdTokOpen) {
			return "", false, nil
		}
		raw, err := expect(rdTokString)
		if err != nil {
			return "", false, err
		}
		if _, err := expect(rdTokClose); err != nil {
			return "", false, err
		}
		return StringValue(raw), true, nil
	}
	readEntry := func(detailed bool) (rdEntryAst, *PeleError) {
		if !detailed {
			s, err := expect(rdTokNumber)
			if err != nil {
				return rdEntryAst{}, err
			}
			v, perr := strconv.ParseFloat(s, 64)
			if perr != nil {
				v = math.NaN()
			}
			return rdEntryAst{value: v}, nil
		}
		axis, err := expect(rdTokID)
		if err != nil {
			return rdEntryAst{}, err
		}
		accept(rdTokColon)
		s, err := expect(rdTokNumber)
		if err != nil {
			return rdEntryAst{}, err
		}
		v, perr := strconv.ParseFloat(s, 64)
		if perr != nil {
			v = math.NaN()
		}
		return rdEntryAst{hasAxis: true, axis: axis, value: v}, nil
	}
	readCurve := func() (rdCurveAst, *PeleError) {
		name, err := expect(rdTokID)
		if err != nil {
			return rdCurveAst{}, err
		}
		lbl, hasLbl, err := readLabel()
		if err != nil {
			return rdCurveAst{}, err
		}
		if _, err := expect(rdTokOpenBrace); err != nil {
			return rdCurveAst{}, err
		}
		skipNewlines()
		if kind() != rdTokNumber && kind() != rdTokID {
			return rdCurveAst{}, fail("a number or an axis name")
		}
		detailed := kind() == rdTokID
		first, err := readEntry(detailed)
		if err != nil {
			return rdCurveAst{}, err
		}
		entries := []rdEntryAst{first}
		for accept(rdTokComma) {
			skipNewlines()
			e, err := readEntry(detailed)
			if err != nil {
				return rdCurveAst{}, err
			}
			entries = append(entries, e)
		}
		skipNewlines()
		if _, err := expect(rdTokCloseBrace); err != nil {
			return rdCurveAst{}, err
		}
		return rdCurveAst{name: name, hasLabel: hasLbl, label: lbl, entries: entries}, nil
	}
	readAxis := func() (rdAxisAst, *PeleError) {
		name, err := expect(rdTokID)
		if err != nil {
			return rdAxisAst{}, err
		}
		lbl, hasLbl, err := readLabel()
		if err != nil {
			return rdAxisAst{}, err
		}
		return rdAxisAst{name: name, hasLabel: hasLbl, label: lbl}, nil
	}
	isOptionTok := func(k rdTokKind) bool {
		return k == rdTokShowLegend || k == rdTokGraticule || k == rdTokTicks || k == rdTokMax || k == rdTokMin
	}

	opts := RadarOptions{
		ShowLegend: true,
		Ticks:      5.0,
		Min:        0.0,
		Graticule:  RadarGraticuleCircle,
	}
	readOption := func(k rdTokKind) *PeleError {
		take()
		switch k {
		case rdTokShowLegend:
			v, err := expect(rdTokBoolean)
			if err != nil {
				return err
			}
			opts.ShowLegend = v == "true"
		case rdTokGraticule:
			v, err := expect(rdTokGraticuleValue)
			if err != nil {
				return err
			}
			if v == "polygon" {
				opts.Graticule = RadarGraticulePolygon
			} else {
				opts.Graticule = RadarGraticuleCircle
			}
		case rdTokTicks:
			s, err := expect(rdTokNumber)
			if err != nil {
				return err
			}
			v, perr := strconv.ParseFloat(s, 64)
			if perr != nil {
				v = 5.0
			}
			opts.Ticks = v
		case rdTokMax:
			s, err := expect(rdTokNumber)
			if err != nil {
				return err
			}
			v, perr := strconv.ParseFloat(s, 64)
			if perr != nil {
				v = math.NaN()
			}
			opts.Max = &v
		case rdTokMin:
			s, err := expect(rdTokNumber)
			if err != nil {
				return err
			}
			v, perr := strconv.ParseFloat(s, 64)
			if perr != nil {
				v = 0.0
			}
			opts.Min = v
		}
		return nil
	}

	skipNewlines()
	if !accept(rdTokRadarColon) {
		if _, err := expect(rdTokRadar); err != nil {
			return nil, err
		}
		accept(rdTokColon)
	}
	skipNewlines()

	var astTitle, astAccTitle, astAccDescr string
	var astAxes []rdAxisAst
	var astCurves []rdCurveAst

	for kind() != rdTokEOF {
		k := kind()
		switch k {
		case rdTokNewline:
			i++
		case rdTokAccDescr:
			astAccDescr = AccDescrValue(take())
			if err := endOfLine(); err != nil {
				return nil, err
			}
		case rdTokAccTitle:
			astAccTitle = AccTitleValue(take())
			if err := endOfLine(); err != nil {
				return nil, err
			}
		case rdTokTitle:
			astTitle = TitleValue(take())
			if err := endOfLine(); err != nil {
				return nil, err
			}
		case rdTokAxis:
			i++
			for {
				a, err := readAxis()
				if err != nil {
					return nil, err
				}
				astAxes = append(astAxes, a)
				if !accept(rdTokComma) {
					break
				}
			}
		case rdTokCurve:
			i++
			for {
				c, err := readCurve()
				if err != nil {
					return nil, err
				}
				astCurves = append(astCurves, c)
				if !accept(rdTokComma) {
					break
				}
			}
		case rdTokShowLegend, rdTokTicks, rdTokMax, rdTokMin, rdTokGraticule:
			if err := readOption(k); err != nil {
				return nil, err
			}
			for accept(rdTokComma) {
				if !isOptionTok(kind()) {
					return nil, fail("an option")
				}
				if err := readOption(kind()); err != nil {
					return nil, err
				}
			}
		default:
			return nil, fail("an axis, a curve, an option, a title, or a line break")
		}
	}

	axes := make([]RadarAxis, len(astAxes))
	for idx, a := range astAxes {
		lbl := a.name
		if a.hasLabel {
			lbl = a.label
		}
		axes[idx] = RadarAxis{Name: a.name, Label: lbl}
	}

	curves := make([]RadarCurve, 0, len(astCurves))
	for _, c := range astCurves {
		var entries []float64
		if len(c.entries) == 0 || !c.entries[0].hasAxis {
			entries = make([]float64, len(c.entries))
			for idx, e := range c.entries {
				entries[idx] = e.value
			}
		} else {
			if len(axes) == 0 {
				return nil, NewPeleError("Axes must be populated before curves for reference entries", ErrorSemantic).WithDiagramType(DiagramRadar)
			}
			byAxis := make(map[string]float64, len(c.entries))
			for _, e := range c.entries {
				if e.hasAxis {
					if _, exists := byAxis[e.axis]; !exists {
						byAxis[e.axis] = e.value
					}
				}
			}
			entries = make([]float64, len(axes))
			for idx, ax := range axes {
				val, ok := byAxis[ax.Name]
				if !ok {
					return nil, NewPeleError(fmt.Sprintf("Missing entry for axis %s", ax.Label), ErrorSemantic).WithDiagramType(DiagramRadar)
				}
				entries[idx] = val
			}
		}
		lbl := c.name
		if c.hasLabel {
			lbl = c.label
		}
		curves = append(curves, RadarCurve{Name: c.name, Label: lbl, Entries: entries})
	}

	if opts.Ticks > radarMaxTicks {
		opts.Ticks = radarMaxTicks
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

	return &RadarModel{
		Title:    resolvedTitle,
		AccTitle: accTitle,
		AccDescr: accDescr,
		Axes:     axes,
		Curves:   curves,
		Options:  opts,
	}, nil
}

// --- Radar Rendering ---

const (
	rdSwatch = 12.0
	rdRow    = 26.0
	rdGap    = 24.0
)

type rdPoint struct {
	x, y float64
}

func rdOption(sec *YamlMap, key string, fallback, minVal, maxVal float64) float64 {
	if sec == nil {
		return fallback
	}
	if v, ok := getMapFloat(sec, key); ok && v >= minVal {
		return math.Min(v, maxVal)
	}
	return fallback
}

func rdRelativeRadius(value, minVal, maxVal, radius float64) float64 {
	clipped := math.Min(math.Max(value, minVal), maxVal)
	scaled := radius * (clipped - minVal)
	if !math.IsNaN(scaled) && !math.IsInf(scaled, 0) {
		return scaled / (maxVal - minVal)
	}
	return radius * ((clipped - minVal) / (maxVal - minVal))
}

func rdClosedRoundCurve(points []rdPoint, tension float64) string {
	n := len(points)
	if n == 0 {
		return ""
	}
	var d strings.Builder
	d.WriteString(fmt.Sprintf("M%s,%s", Num(points[0].x), Num(points[0].y)))
	for i := range n {
		p0 := points[(i+n-1)%n]
		p1 := points[i]
		p2 := points[(i+1)%n]
		p3 := points[(i+2)%n]
		d.WriteString(fmt.Sprintf(" C%s,%s %s,%s %s,%s",
			Num(p1.x+(p2.x-p0.x)*tension),
			Num(p1.y+(p2.y-p0.y)*tension),
			Num(p2.x-(p3.x-p1.x)*tension),
			Num(p2.y-(p3.y-p1.y)*tension),
			Num(p2.x),
			Num(p2.y),
		))
	}
	d.WriteString(" Z")
	return d.String()
}

func rdPolygonPoints(points []rdPoint) string {
	var out strings.Builder
	for i, p := range points {
		if i > 0 {
			out.WriteByte(' ')
		}
		out.WriteString(Num(p.x))
		out.WriteByte(',')
		out.WriteString(Num(p.y))
	}
	return out.String()
}

func renderRadar(model *RadarModel, ctx *RenderContext) Rendered {
	var sec *YamlMap
	if ctx.Config != nil {
		sec = ctx.Config.Section("radar")
	}
	natural := rdOption(sec, "width", 320.0, 1.0, 4000.0)
	naturalH := rdOption(sec, "height", 320.0, 1.0, 4000.0)
	return FitWidth(ctx.Options, natural, 160.0, func(width float64, tight bool) Rendered {
		return drawRadar(model, sec, ctx, width, (naturalH*width)/natural, tight)
	})
}

func drawRadar(model *RadarModel, sec *YamlMap, ctx *RenderContext, width, height float64, tight bool) Rendered {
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

	axisScale := rdOption(sec, "axisScaleFactor", 1.0, 0.0, 10.0)
	labelFactor := rdOption(sec, "axisLabelFactor", 1.05, 0.0, 10.0)
	tension := rdOption(sec, "curveTension", 0.17, 0.0, 1.0)
	radius := math.Min(width, height) / 2.0

	axes := model.Axes
	curves := model.Curves
	ticks := model.Options.Ticks
	graticule := model.Options.Graticule
	minVal := model.Options.Min
	count := len(axes)

	unit := make([]rdPoint, count)
	for i := range count {
		angle := (2.0*math.Pi*float64(i))/float64(count) - math.Pi/2.0
		unit[i] = rdPoint{x: math.Cos(angle), y: math.Sin(angle)}
	}

	maxVal := math.Inf(-1)
	if model.Options.Max != nil {
		maxVal = *model.Options.Max
	} else {
		for _, c := range curves {
			for _, v := range c.Entries {
				if v > maxVal {
					maxVal = v
				}
			}
		}
	}

	x0 := -width/2.0 - rdOption(sec, "marginLeft", 16.0, 0.0, 2000.0)
	x1 := width/2.0 + rdOption(sec, "marginRight", 16.0, 0.0, 2000.0)
	y0 := -height/2.0 - rdOption(sec, "marginTop", 16.0, 0.0, 2000.0)
	y1 := height/2.0 + rdOption(sec, "marginBottom", 16.0, 0.0, 2000.0)

	var grid strings.Builder
	for tickIdx := 0; float64(tickIdx) < ticks; tickIdx++ {
		r := math.Min(radius, (radius*float64(tickIdx+1))/ticks)
		if graticule == RadarGraticuleCircle {
			grid.WriteString(fmt.Sprintf(`<circle r="%s"/>`, Num(r)))
		} else if count > 0 {
			pts := make([]rdPoint, count)
			for i, u := range unit {
				pts[i] = rdPoint{x: u.x * r, y: u.y * r}
			}
			grid.WriteString(fmt.Sprintf(`<polygon points="%s"/>`, rdPolygonPoints(pts)))
		}
	}

	var spokes, labels strings.Builder
	for i, u := range unit {
		reach := radius * axisScale
		spokes.WriteString(fmt.Sprintf("M0,0L%s,%s", Num(u.x*reach), Num(u.y*reach)))
		lbl := LayoutLabel(axes[i].Label, false, ctx.Measurer, small, 4000.0, TextStyleNone, ctx.Icons, nil)
		at := radius*labelFactor + 6.0
		cx := u.x * at
		if u.x > 0.01 {
			cx += lbl.Width / 2.0
		} else if u.x < -0.01 {
			cx -= lbl.Width / 2.0
		}
		cy := u.y * at
		if u.y > 0.01 {
			cy += lbl.Height / 2.0
		} else if u.y < -0.01 {
			cy -= lbl.Height / 2.0
		}
		labels.WriteString(fmt.Sprintf(`<g class="pele-axis-label" data-id="%s">%s</g>`,
			EscText(axes[i].Name), LabelSVG(&lbl, cx, cy, "", ctx.Theme, ctx.Icons)))
		if cx-lbl.Width/2.0 < x0 {
			x0 = cx - lbl.Width/2.0
		}
		if cx+lbl.Width/2.0 > x1 {
			x1 = cx + lbl.Width/2.0
		}
		if cy-lbl.Height/2.0 < y0 {
			y0 = cy - lbl.Height/2.0
		}
		if cy+lbl.Height/2.0 > y1 {
			y1 = cy + lbl.Height/2.0
		}
	}

	var shapes strings.Builder
	for idx, c := range curves {
		if len(c.Entries) != count || count == 0 {
			continue
		}
		pts := make([]rdPoint, count)
		for i, v := range c.Entries {
			r := rdRelativeRadius(v, minVal, maxVal, radius)
			if math.IsNaN(r) || math.IsInf(r, 0) {
				r = 0.0
			}
			pts[i] = rdPoint{x: unit[i].x * r, y: unit[i].y * r}
		}
		color := ctx.Theme.SeriesColor(idx, ctx.Palette)
		attrs := fmt.Sprintf(` class="pele-curve" data-id="%s" fill="%s" stroke="%s"`, EscText(c.Name), color, color)
		if graticule == RadarGraticuleCircle {
			shapes.WriteString(fmt.Sprintf(`<path%s d="%s"/>`, attrs, rdClosedRoundCurve(pts, tension)))
		} else {
			shapes.WriteString(fmt.Sprintf(`<polygon%s points="%s"/>`, attrs, rdPolygonPoints(pts)))
		}
	}

	var legend []Label
	legendWidth := 0.0
	if model.Options.ShowLegend {
		legend = make([]Label, len(curves))
		for idx, c := range curves {
			lbl := LayoutLabel(c.Label, false, ctx.Measurer, small, 4000.0, TextStyleNone, ctx.Icons, nil)
			legend[idx] = lbl
			if lbl.Width > legendWidth {
				legendWidth = lbl.Width
			}
		}
	}
	legendHeight := float64(len(legend)) * rdRow
	legendX := x1 + rdGap
	legendTop := -legendHeight / 2.0
	if tight {
		legendX = -(rdSwatch + 8.0 + legendWidth) / 2.0
		legendTop = y1 + rdGap/2.0
	}
	if len(legend) > 0 {
		if tight {
			x0 = math.Min(x0, legendX)
			x1 = math.Max(x1, -legendX)
			y1 = legendTop + legendHeight
		} else {
			x1 = legendX + rdSwatch + 8.0 + legendWidth
			y0 = math.Min(y0, -legendHeight/2.0)
			y1 = math.Max(y1, legendHeight/2.0)
		}
	}

	var legendOut strings.Builder
	for idx := range legend {
		lbl := &legend[idx]
		y := legendTop + float64(idx)*rdRow + rdRow/2.0
		color := ctx.Theme.SeriesColor(idx, ctx.Palette)
		legendOut.WriteString(fmt.Sprintf(
			`<g class="pele-legend-item" data-id="%s"><rect %s rx="2" fill="%s" fill-opacity="0.4" stroke="%s"/>%s</g>`,
			EscText(curves[idx].Name),
			RectBox(legendX, y-rdSwatch/2.0, rdSwatch, rdSwatch),
			color, color,
			LabelSVG(lbl, legendX+rdSwatch+8.0+lbl.Width/2.0, y, "", ctx.Theme, ctx.Icons),
		))
	}

	title := LayoutLabel(model.Title, false, ctx.Measurer, size, TitleRoom(ctx.Options), TextStyleBold, ctx.Icons, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 8.0
	}
	bodyWidth := math.Max(x1-x0, title.Width)
	totalWidth := math.Ceil(bodyWidth + 2.0*pad)
	totalHeight := math.Ceil(y1 - y0 + titleHeight + 2.0*pad)
	origin := fmt.Sprintf("translate(%s,%s)", Num(pad+(bodyWidth-(x1-x0))/2.0-x0), Num(pad+titleHeight-y0))

	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, totalWidth/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	content.WriteString(fmt.Sprintf(`<g transform="%s">`, origin))
	if grid.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-graticule" fill="none" stroke="%s">%s</g>`, ctx.Theme.SurfaceAlt(), grid.String()))
	}
	if spokes.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<path class="pele-axes" d="%s" fill="none" stroke="%s"/>`, spokes.String(), ctx.Theme.Border()))
	}
	if shapes.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-curves" fill-opacity="0.2" stroke-width="1.5" stroke-linejoin="round">%s</g>`, shapes.String()))
	}
	if labels.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-axis-labels" font-size="%s">%s</g>`, Num(small), labels.String()))
	}
	if legendOut.Len() > 0 {
		content.WriteString(fmt.Sprintf(`<g class="pele-legend" font-size="%s">%s</g>`, Num(small), legendOut.String()))
	}
	content.WriteString("</g>")

	return ctx.FinishPlain(
		"radar",
		totalWidth, totalHeight, size,
		Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr},
		content.String(),
	)
}

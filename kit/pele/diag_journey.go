package pele

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramJourney,
		Section: "journey",
		ParseFn: parseJourneyModel,
	})
}

type JourneyTask struct {
	Task    string
	Score   float64
	People  []string
	Section string
}

type JourneyModel struct {
	Title          string
	AccTitle       string
	AccDescr       string
	Sections       []string
	Tasks          []JourneyTask
	currentSection string
}

func (m *JourneyModel) DiagramType() DiagramType { return DiagramJourney }

func (m *JourneyModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderJourney(m, ctx), nil
}

func journeyActors(tasks []JourneyTask) []string {
	seen := make(map[string]struct{})
	for _, t := range tasks {
		for _, name := range t.People {
			seen[name] = struct{}{}
		}
	}
	list := make([]string, 0, len(seen))
	for name := range seen {
		list = append(list, name)
	}
	sort.Slice(list, func(i, j int) bool {
		a := utf16.Encode([]rune(list[i]))
		b := utf16.Encode([]rune(list[j]))
		n := len(a)
		if len(b) < n {
			n = len(b)
		}
		for k := 0; k < n; k++ {
			if a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		return len(a) < len(b)
	})
	return list
}

func journeyJSNumber(raw string) float64 {
	s := strings.TrimFunc(raw, IsSpace)
	if s == "" {
		return 0.0
	}
	switch s {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		hex := s[2:]
		if hex == "" {
			return math.NaN()
		}
		for i := 0; i < len(hex); i++ {
			if !IsHex(rune(hex[i])) {
				return math.NaN()
			}
		}
		if v, err := strconv.ParseUint(hex, 16, 64); err == nil {
			return float64(v)
		}
		return math.NaN()
	}
	if strings.HasPrefix(s, "0b") || strings.HasPrefix(s, "0B") {
		bin := s[2:]
		if bin == "" {
			return math.NaN()
		}
		for i := 0; i < len(bin); i++ {
			if bin[i] != '0' && bin[i] != '1' {
				return math.NaN()
			}
		}
		if v, err := strconv.ParseUint(bin, 2, 64); err == nil {
			return float64(v)
		}
		return math.NaN()
	}
	if strings.HasPrefix(s, "0o") || strings.HasPrefix(s, "0O") {
		oct := s[2:]
		if oct == "" {
			return math.NaN()
		}
		for i := 0; i < len(oct); i++ {
			if oct[i] < '0' || oct[i] > '7' {
				return math.NaN()
			}
		}
		if v, err := strconv.ParseUint(oct, 8, 64); err == nil {
			return float64(v)
		}
		return math.NaN()
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) && c != 'e' && c != 'E' {
			return math.NaN()
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return math.NaN()
	}
	return v
}

const (
	jrTokEnd uint8 = iota
	jrTokEOF
	jrTokInvalid
	jrTokNewline
	jrTokJourney
	jrTokTitle
	jrTokAccTitle
	jrTokAccTitleValue
	jrTokAccDescr
	jrTokAccDescrValue
	jrTokAccDescrMultiline
	jrTokSection
	jrTokTaskName
	jrTokTaskData
	jrTokColon
)

func jrTokName(k uint8) string {
	switch k {
	case jrTokEnd:
		return "1"
	case jrTokEOF:
		return "EOF"
	case jrTokInvalid:
		return "INVALID"
	case jrTokNewline:
		return "NEWLINE"
	case jrTokJourney:
		return "journey"
	case jrTokTitle:
		return "title"
	case jrTokAccTitle:
		return "acc_title"
	case jrTokAccTitleValue:
		return "acc_title_value"
	case jrTokAccDescr:
		return "acc_descr"
	case jrTokAccDescrValue:
		return "acc_descr_value"
	case jrTokAccDescrMultiline:
		return "acc_descr_multiline_value"
	case jrTokSection:
		return "section"
	case jrTokTaskName:
		return "taskName"
	case jrTokTaskData:
		return "taskData"
	case jrTokColon:
		return ":"
	default:
		return "INVALID"
	}
}

var journeyAccKinds = tlAccKinds{
	accTitle:             jrTokAccTitle,
	accTitleValue:        jrTokAccTitleValue,
	accDescr:             jrTokAccDescr,
	accDescrValue:        jrTokAccDescrValue,
	accDescrMultilineVal: jrTokAccDescrMultiline,
}

func jrTextEnd(src string, from int, colon bool) int {
	e := from
	for e < len(src) {
		b := src[e]
		if b == '#' || b == '\n' || b == ';' || (colon && b == ':') {
			break
		}
		e++
	}
	return e
}

func tokenizeJourney(src string) []tlToken {
	n := len(src)
	var out []tlToken
	p := 0
	for {
		p = tlSkipTrivia(src, p)
		if p >= n {
			break
		}
		b := src[p]
		if b == '\n' {
			e := p + 1
			for e < n && src[e] == '\n' {
				e++
			}
			out = append(out, tlToken{jrTokNewline, src[p:e], p})
			p = e
			continue
		}
		if tlKeywordAt(src, p, "journey") && (p+7 >= n || !IsWord(rune(src[p+7]))) {
			out = append(out, tlToken{jrTokJourney, src[p : p+7], p})
			p += 7
			continue
		}
		if tlKeywordAt(src, p, "title") {
			e := p + 5
			for {
				ch, sz, ok := tlCharAt(src, e)
				if !ok || ch == '\n' || !IsSpace(ch) {
					break
				}
				e += sz
			}
			if e == n || src[e] == '\n' {
				p = e
				continue
			}
			if sep, sz, ok := tlCharAt(src, p+5); ok && sep != '\r' && IsSpace(sep) {
				bodyStart := p + 5 + sz
				end := jrTextEnd(src, bodyStart, false)
				if end > bodyStart {
					out = append(out, tlToken{jrTokTitle, src[p:end], p})
					p = end
					continue
				}
			}
		}
		if nextP := tlScanAccessibility(src, p, &out, journeyAccKinds); nextP != p {
			p = nextP
			continue
		}
		if tlKeywordAt(src, p, "section") {
			if sep, sz, ok := tlCharAt(src, p+7); ok && IsSpace(sep) {
				bodyStart := p + 7 + sz
				end := jrTextEnd(src, bodyStart, true)
				if end > bodyStart {
					out = append(out, tlToken{jrTokSection, src[p:end], p})
					p = end
					continue
				}
			}
		}
		if b == ':' {
			end := jrTextEnd(src, p+1, false)
			if end > p+1 {
				out = append(out, tlToken{jrTokTaskData, src[p:end], p})
				p = end
			} else {
				out = append(out, tlToken{jrTokColon, src[p : p+1], p})
				p++
			}
		} else if b == ';' {
			out = append(out, tlToken{jrTokInvalid, src[p : p+1], p})
			p++
		} else {
			_, firstLen, _ := tlCharAt(src, p)
			if firstLen <= 0 {
				firstLen = 1
			}
			end := jrTextEnd(src, p+firstLen, true)
			out = append(out, tlToken{jrTokTaskName, src[p:end], p})
			p = end
		}
	}
	if len(out) == 0 || out[len(out)-1].start < n {
		out = append(out, tlToken{jrTokEOF, "", n})
	}
	out = append(out, tlToken{jrTokEnd, "", n})
	return out
}

const journeyStatementExpected = "'EOF', 'SPACE', 'NEWLINE', 'title', 'acc_title', 'acc_descr', 'acc_descr_multiline_value', 'section', 'taskName'"

func parseJourneyModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	db := &JourneyModel{Title: ctx.Title}
	tokens := tokenizeJourney(src)
	fail := func(idx int, expected string) *PeleError {
		got := jrTokName(tokens[idx].kind)
		return SyntaxError(DiagramJourney, src, tokens[idx].start, fmt.Sprintf("Expecting %s, got '%s'", expected, got), false, ctx.Origin)
	}
	if tokens[0].kind != jrTokJourney {
		return nil, fail(0, "'journey'")
	}
	for i := 1; i < len(tokens); i++ {
		tok := tokens[i]
		switch tok.kind {
		case jrTokNewline:
		case jrTokTitle:
			db.Title = tlStripKeywordSep(tok.text, 5)
		case jrTokAccTitle:
			i++
			db.AccTitle = TrimAccTitle(strings.TrimSpace(tokens[i].text))
		case jrTokAccDescr:
			i++
			db.AccDescr = CollapseNewlineWS(strings.TrimSpace(tokens[i].text))
		case jrTokAccDescrMultiline:
			db.AccDescr = CollapseNewlineWS(strings.TrimSpace(tok.text))
		case jrTokSection:
			sec := tlStripKeywordSep(tok.text, 7)
			db.currentSection = sec
			db.Sections = append(db.Sections, sec)
		case jrTokTaskName:
			i++
			if tokens[i].kind != jrTokTaskData {
				return nil, fail(i, "'taskData'")
			}
			data := strings.TrimPrefix(tokens[i].text, ":")
			pieces := strings.Split(data, ":")
			scoreStr := pieces[0]
			var people []string
			if len(pieces) > 1 {
				for _, p := range strings.Split(pieces[1], ",") {
					people = append(people, strings.TrimSpace(p))
				}
			}
			db.Tasks = append(db.Tasks, JourneyTask{
				Task:    tok.text,
				Score:   journeyJSNumber(scoreStr),
				People:  people,
				Section: db.currentSection,
			})
		case jrTokEOF:
			return db, nil
		default:
			return nil, fail(i, journeyStatementExpected)
		}
	}
	return db, nil
}

// --- Journey Rendering ---

const (
	jrPadX      = 10.0
	jrPadY      = 8.0
	jrMinText   = 124.0
	jrMaxText   = 200.0
	jrGap       = 12.0
	jrBandPad   = 6.0
	jrGutter    = 24.0
	jrLevel     = 26.0
	jrFace      = 11.0
	jrDot       = 5.0
	jrDotStep   = 13.0
	jrLegendGap = 20.0
	jrEyes      = `<circle cx="-3.6" cy="-2.8" r="1.3"/><circle cx="3.6" cy="-2.8" r="1.3"/>`
)

type jrMood uint8

const (
	jrMoodHappy jrMood = iota
	jrMoodNeutral
	jrMoodSad
)

func jrMoodFromScore(score float64) jrMood {
	if score > 3.0 {
		return jrMoodHappy
	}
	if score < 3.0 {
		return jrMoodSad
	}
	return jrMoodNeutral
}

func jrFaceSVG(x, y float64, mood jrMood, theme *SvgTheme) string {
	cls := "neutral"
	mouth := "M-4.5,4.5H4.5"
	if mood == jrMoodHappy {
		cls = "happy"
		mouth = "M-5,2A6,6 0 0 0 5,2"
	} else if mood == jrMoodSad {
		cls = "sad"
		mouth = "M-5,6.5A6,6 0 0 1 5,6.5"
	}
	return fmt.Sprintf(
		`<g class="pele-face pele-face-%s" %s><circle r="%s" fill="%s" stroke="%s"/><g fill="%s">%s</g><path d="%s" fill="none" stroke="%s" stroke-linecap="round"/></g>`,
		cls, TranslateAttr(x, y), Num(jrFace), theme.Bg(), theme.Line(), theme.Line(), jrEyes, mouth, theme.Line(),
	)
}

func renderJourney(model *JourneyModel, ctx *RenderContext) Rendered {
	return TurnToFit(ctx.Options, func(down bool) Rendered {
		if down {
			return renderJourneyVertical(model, ctx)
		}
		return renderJourneyHorizontal(model, ctx)
	})
}

type jrLegendItem struct {
	name  string
	label Label
	x, y  float64
	h     float64
}

type jrSectionRun struct {
	start int
	count int
	label *Label
}

func renderJourneyHorizontal(model *JourneyModel, ctx *RenderContext) Rendered {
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
	tiny := math.Round(size * 0.75)
	tasks := model.Tasks
	n := len(tasks)

	var names []string
	for _, nm := range journeyActors(tasks) {
		if nm != "" {
			names = append(names, nm)
		}
	}
	actor := make(map[string]int, len(names))
	for i, nm := range names {
		actor[nm] = i
	}

	textW := jrMinText
	labels := make([]Label, n)
	widest := 0.0
	for i, t := range tasks {
		lbl := PlainLabel(t.Task, ctx.Measurer, small, textW, TextStyleNone)
		labels[i] = lbl
		if lbl.Width > widest {
			widest = lbl.Width
		}
	}
	if widest > textW {
		textW = math.Min(math.Ceil(widest), jrMaxText)
		for i, t := range tasks {
			labels[i] = FitLabel(t.Task, ctx.Measurer, small, textW, TextStyleNone)
		}
	}

	cardW := textW + 2.0*jrPadX
	pitch := cardW + jrGap
	plotW := 0.0
	if n > 0 {
		plotW = float64(n)*pitch - jrGap
	}

	lineH := math.Round(small * 1.5)
	limit := math.Max(plotW, 240.0)
	var legend []jrLegendItem
	legendW := 0.0
	legendH := 0.0
	lx := 0.0
	for _, nm := range names {
		lbl := FitLabel(nm, ctx.Measurer, small, limit-2.0*jrDot-6.0, TextStyleNone)
		w := 2.0*jrDot + 6.0 + lbl.Width
		if lx > 0 && lx+w > limit {
			lx = 0
			legendH += 4.0
		}
		y := legendH
		if lx > 0 && len(legend) > 0 {
			y = legend[len(legend)-1].y
		}
		h := math.Max(lbl.Height, lineH)
		legend = append(legend, jrLegendItem{name: nm, label: lbl, x: lx, y: y, h: h})
		lx += w
		if lx > legendW {
			legendW = lx
		}
		if y+h > legendH {
			legendH = y + h
		}
		lx += jrLegendGap
	}

	bodyW := 0.0
	if n > 0 {
		bodyW = jrGutter + plotW
	}
	title := FitLabel(model.Title, ctx.Measurer, size, math.Max(bodyW, 320.0), TextStyleBold)
	titleH := 0.0
	if title.Height > 0 {
		titleH = title.Height + 16.0
	}
	width := math.Max(bodyW, title.Width)
	if n > 0 && jrGutter+legendW > width {
		width = jrGutter + legendW
	}
	left := pad + (width-bodyW)/2.0 + jrGutter
	top := pad + titleH

	var runs []jrSectionRun
	bandH := 0.0
	for i := 0; i < n; {
		end := i + 1
		for end < n && tasks[end].Section == tasks[i].Section {
			end++
		}
		var secLbl *Label
		if tasks[i].Section != "" {
			l := FitLabel(tasks[i].Section, ctx.Measurer, small, float64(end-i)*pitch-jrGap-2.0*jrPadX, TextStyleBold)
			if bh := math.Max(l.Height, lineH) + 2.0*jrBandPad; bh > bandH {
				bandH = bh
			}
			secLbl = &l
		}
		runs = append(runs, jrSectionRun{start: i, count: end - i, label: secLbl})
		i = end
	}

	textH := lineH
	for i := range labels {
		if labels[i].Height > textH {
			textH = labels[i].Height
		}
	}
	dotsH := 0.0
	if len(names) > 0 {
		dotsH = 2.0*jrDot + 6.0
	}
	cardH := textH + dotsH + 2.0*jrPadY
	cardsY := top
	if bandH > 0 {
		cardsY += bandH + jrBandPad
	}
	chartTop := cardsY + cardH + jrFace + 16.0
	chartBottom := chartTop + 4.0*jrLevel
	right := left + plotW
	rounded := ctx.Theme.RoundedStandalone()

	var body strings.Builder
	bottom := top
	if n > 0 {
		var grid, scale strings.Builder
		for score := 5; score >= 1; score-- {
			y := chartTop + float64(5-score)*jrLevel
			grid.WriteString(fmt.Sprintf("M%s,%sH%s", Num(left-6.0), Num(y), Num(right)))
			scale.WriteString(fmt.Sprintf(`<text x="%s" y="%s">%d</text>`, Num(left-12.0), Num(y+tiny*0.35), score))
		}
		body.WriteString(fmt.Sprintf(
			`<path class="pele-grid" d="%s" fill="none" stroke="%s"/><g class="pele-scale" font-size="%s" text-anchor="end" fill="%s">%s</g>`,
			grid.String(), ctx.Theme.SurfaceAlt(), Num(tiny), ctx.Theme.Muted(), scale.String(),
		))

		var line, stems, faces strings.Builder
		cards := make([]string, n)
		smallAttr := fmt.Sprintf(` font-size="%s"`, Num(small))

		for idx, task := range tasks {
			x := left + float64(idx)*pitch
			cx := x + cardW/2.0
			score := task.Score
			level := 3.0
			if !math.IsNaN(score) {
				level = math.Max(1.0, math.Min(5.0, score))
			}
			y := chartTop + (5.0-level)*jrLevel
			if idx == 0 {
				line.WriteString(fmt.Sprintf("M%s,%s", Num(cx), Num(y)))
			} else {
				line.WriteString(fmt.Sprintf("L%s,%s", Num(cx), Num(y)))
			}
			stems.WriteString(fmt.Sprintf("M%s,%sV%s", Num(cx), Num(cardsY+cardH), Num(y-jrFace)))
			faces.WriteString(jrFaceSVG(cx, y, jrMoodFromScore(score), ctx.Theme))

			var dots strings.Builder
			var people []string
			for _, p := range task.People {
				if p != "" {
					people = append(people, p)
				}
			}
			denom := len(people) - 1
			if denom < 1 {
				denom = 1
			}
			step := math.Min(jrDotStep, (cardW-2.0*jrPadX-2.0*jrDot)/float64(denom))
			for k, nm := range people {
				offset := (float64(k) - float64(len(people)-1)/2.0) * step
				series := actor[nm]
				dots.WriteString(fmt.Sprintf(
					`<circle class="pele-actor" %s fill="%s" stroke="%s"><title>%s</title></circle>`,
					CircleBox(cx+offset, cardsY+cardH-jrPadY-jrDot, jrDot),
					ctx.Theme.SeriesColor(series, ctx.Palette),
					ctx.Theme.Surface(),
					EscText(nm),
				))
			}
			cards[idx] = fmt.Sprintf(
				`<g class="pele-node pele-task" data-id="%s"><rect %s fill="%s" stroke="%s"%s/>%s%s</g>`,
				EscText(strings.TrimSpace(task.Task)),
				RectBox(x, cardsY, cardW, cardH),
				ctx.Theme.Surface(), ctx.Theme.Border(), rounded,
				LabelSVG(&labels[idx], cx, cardsY+jrPadY+textH/2.0, smallAttr, ctx.Theme, nil),
				dots.String(),
			)
		}

		body.WriteString(fmt.Sprintf(`<path class="pele-stems" d="%s" fill="none" stroke="%s" stroke-dasharray="2 3"/>`, stems.String(), ctx.Theme.Border()))
		if n > 1 {
			body.WriteString(fmt.Sprintf(`<path class="pele-edge" d="%s" fill="none" stroke="%s" stroke-linejoin="round"/>`, line.String(), ctx.Theme.Line()))
		}
		body.WriteString(faces.String())

		secLabelAttrs := fmt.Sprintf(` font-size="%s" font-weight="%s"`, Num(small), ctx.Theme.HeadingWeight())
		for _, run := range runs {
			members := strings.Join(cards[run.start:run.start+run.count], "")
			if run.label == nil {
				body.WriteString(members)
				continue
			}
			x := left + float64(run.start)*pitch
			w := float64(run.count)*pitch - jrGap
			body.WriteString(fmt.Sprintf(
				`<g class="pele-cluster pele-section" data-id="%s"><rect %s fill="%s"%s/>%s%s</g>`,
				EscText(strings.TrimSpace(tasks[run.start].Section)),
				RectBox(x, top, w, bandH),
				ctx.Theme.SurfaceAlt(), rounded,
				LabelSVG(run.label, x+w/2.0, top+bandH/2.0, secLabelAttrs, ctx.Theme, nil),
				members,
			))
		}
		bottom = chartBottom + jrFace

		if len(legend) > 0 {
			x0 := left + (plotW-legendW)/2.0
			y0 := bottom + 16.0
			var items strings.Builder
			for idx := range legend {
				item := &legend[idx]
				cy := y0 + item.y + item.h/2.0
				series := actor[item.name]
				items.WriteString(fmt.Sprintf(
					`<g class="pele-legend-item" data-id="%s"><circle %s fill="%s"/>%s</g>`,
					EscText(item.name),
					CircleBox(x0+item.x+jrDot, cy, jrDot),
					ctx.Theme.SeriesColor(series, ctx.Palette),
					LabelSVG(&item.label, x0+item.x+2.0*jrDot+6.0+item.label.Width/2.0, cy, "", ctx.Theme, nil),
				))
			}
			body.WriteString(fmt.Sprintf(`<g class="pele-legend" font-size="%s">%s</g>`, Num(small), items.String()))
			bottom = y0 + legendH
		}
	}

	totalWidth := math.Ceil(width + 2.0*pad)
	totalHeight := math.Ceil(math.Max(bottom, pad) + pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	content := LabelSVG(&title, pad+width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, nil) + body.String()

	return ctx.FinishPlain(
		"journey",
		totalWidth, totalHeight, size,
		Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr},
		content,
	)
}

func renderJourneyVertical(model *JourneyModel, ctx *RenderContext) Rendered {
	size := 16.0
	pad := 8.0
	maxW := 320.0
	if ctx.Options != nil {
		if ctx.Options.FontSize != nil {
			size = *ctx.Options.FontSize
		}
		if ctx.Options.Padding != nil {
			pad = *ctx.Options.Padding
		}
		if ctx.Options.MaxWidth != nil {
			maxW = *ctx.Options.MaxWidth
		}
	}
	small := math.Round(size * 0.875)
	room := math.Max(140.0, maxW-2.0*pad)
	title := FitLabel(model.Title, ctx.Measurer, size, room, TextStyleBold)

	var names []string
	for _, nm := range journeyActors(model.Tasks) {
		if nm != "" {
			names = append(names, nm)
		}
	}
	actors := make(map[string]int, len(names))
	for i, nm := range names {
		actors[nm] = i
	}
	rounded := ctx.Theme.RoundedStandalone()

	y := pad
	if title.Height > 0 {
		y += title.Height + 16.0
	}
	hasSection := false
	lastSection := ""
	var body strings.Builder
	width := title.Width
	headAttrs := fmt.Sprintf(` class="pele-cluster-label" font-weight="%s"`, ctx.Theme.HeadingWeight())
	actorAttrs := fmt.Sprintf(` class="pele-journey-actor" font-size="%s"`, Num(small))

	for idx, task := range model.Tasks {
		if !hasSection || lastSection != task.Section {
			hasSection = true
			lastSection = task.Section
			head := FitLabel(task.Section, ctx.Measurer, size, room-16.0, TextStyleBold)
			if head.Height > 0 {
				body.WriteString(LabelSVG(&head, pad+8.0+head.Width/2.0, y+head.Height/2.0, headAttrs, ctx.Theme, nil))
				if head.Width+16.0 > width {
					width = head.Width + 16.0
				}
				y += head.Height + 8.0
			}
		}
		lbl := FitLabel(task.Task, ctx.Measurer, small, room-72.0, TextStyleNone)
		type personPair struct {
			name  string
			label Label
		}
		var people []personPair
		for _, nm := range task.People {
			if nm != "" {
				people = append(people, personPair{nm, FitLabel(nm, ctx.Measurer, small, room-44.0, TextStyleNone)})
			}
		}
		textH := math.Max(lbl.Height, 42.0)
		h := 2.0*jrPadY + textH
		for _, pp := range people {
			h += math.Max(16.0, pp.label.Height) + 4.0
		}
		w := math.Max(room, lbl.Width+72.0)
		body.WriteString(fmt.Sprintf(
			`<g class="pele-node pele-journey-step" data-id="%d"><rect %s fill="%s" stroke="%s"%s/>`,
			idx, RectBox(pad, y, w, h), ctx.Theme.Surface(), ctx.Theme.Border(), rounded,
		))
		body.WriteString(LabelSVG(&lbl, pad+jrPadX+lbl.Width/2.0, y+jrPadY+lbl.Height/2.0, ` class="pele-label"`, ctx.Theme, nil))
		cx := pad + w - 28.0
		body.WriteString(jrFaceSVG(cx, y+jrPadY+jrFace, jrMoodFromScore(task.Score), ctx.Theme))
		if !math.IsNaN(task.Score) {
			clamped := math.Max(1.0, math.Min(5.0, task.Score))
			body.WriteString(fmt.Sprintf(
				`<text class="pele-journey-score" %s font-size="%s" text-anchor="middle">%s</text>`,
				XYAttrs(cx, y+jrPadY+2.0*jrFace+small), Num(small), Num(clamped),
			))
		}
		py := y + jrPadY + textH + 4.0
		for i := range people {
			ph := math.Max(16.0, people[i].label.Height)
			series := actors[people[i].name]
			body.WriteString(fmt.Sprintf(
				`<circle class="pele-actor" %s fill="%s"/>%s`,
				CircleBox(pad+16.0, py+ph/2.0, jrDot),
				ctx.Theme.SeriesColor(series, ctx.Palette),
				LabelSVG(&people[i].label, pad+28.0+people[i].label.Width/2.0, py+ph/2.0, actorAttrs, ctx.Theme, nil),
			))
			py += ph + 4.0
		}
		body.WriteString("</g>")
		y += h
		if idx+1 < len(model.Tasks) {
			body.WriteString(fmt.Sprintf(`<path class="pele-edge" d="M%s,%sv16" fill="none" stroke="%s"/>`, Num(pad+w/2.0), Num(y), ctx.Theme.Line()))
		}
		y += 16.0
		if w > width {
			width = w
		}
	}

	totalWidth := math.Ceil(width + 2.0*pad)
	tailTrim := 0.0
	if len(model.Tasks) > 0 {
		tailTrim = 16.0
	}
	height := math.Ceil(math.Max(pad+title.Height, y-tailTrim) + pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	content := LabelSVG(&title, totalWidth/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, nil) + body.String()

	return ctx.FinishPlain(
		"journey",
		totalWidth, height, size,
		Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr},
		content,
	)
}

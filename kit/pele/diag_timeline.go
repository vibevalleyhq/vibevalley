package pele

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramTimeline,
		Section: "timeline",
		ParseFn: parseTimelineModel,
	})
}

// --- Shared unexported scanner helpers for timeline & journey ---

func tlCharAt(src string, p int) (rune, int, bool) {
	if p >= len(src) {
		return 0, 0, false
	}
	r, sz := utf8.DecodeRuneInString(src[p:])
	return r, sz, true
}

func tlLineEnd(src string, from int) int {
	if rel := strings.IndexByte(src[from:], '\n'); rel >= 0 {
		return from + rel
	}
	return len(src)
}

func tlKeywordAt(src string, p int, word string) bool {
	end := p + len(word)
	return end <= len(src) && strings.EqualFold(src[p:end], word)
}

func tlSkipTrivia(src string, from int) int {
	n := len(src)
	p := from
	for p < n {
		b := src[p]
		if b == '%' && (p+1 >= n || src[p+1] != '{') {
			p = tlLineEnd(src, p)
		} else if b == '\n' {
			return p
		} else if b == '#' {
			p = tlLineEnd(src, p)
		} else if ch, sz, ok := tlCharAt(src, p); ok && IsSpace(ch) {
			p += sz
			for {
				next, nsz, nok := tlCharAt(src, p)
				if !nok || !IsSpace(next) {
					break
				}
				p += nsz
			}
		} else {
			return p
		}
	}
	return p
}

func tlSkipSpace(src string, from int) int {
	p := from
	for {
		ch, sz, ok := tlCharAt(src, p)
		if !ok || !IsSpace(ch) {
			break
		}
		p += sz
	}
	return p
}

func tlStripKeywordSep(text string, prefixBytes int) string {
	if prefixBytes >= len(text) {
		return ""
	}
	rest := text[prefixBytes:]
	_, sz := utf8.DecodeRuneInString(rest)
	if sz <= 0 || sz > len(rest) {
		return ""
	}
	return rest[sz:]
}

type tlToken struct {
	kind  uint8
	text  string
	start int
}

type tlAccKinds struct {
	accTitle             uint8
	accTitleValue        uint8
	accDescr             uint8
	accDescrValue        uint8
	accDescrMultilineVal uint8
}

func tlScanAccessibility(src string, p int, out *[]tlToken, kinds tlAccKinds) int {
	descr := tlKeywordAt(src, p, "accdescr")
	if !descr && !tlKeywordAt(src, p, "acctitle") {
		return p
	}
	n := len(src)
	q := tlSkipSpace(src, p+8)
	if q < n && src[q] == ':' {
		q = tlSkipSpace(src, q+1)
		end := tlLineEnd(src, q)
		k1, k2 := kinds.accTitle, kinds.accTitleValue
		if descr {
			k1, k2 = kinds.accDescr, kinds.accDescrValue
		}
		*out = append(*out, tlToken{k1, src[p:q], p}, tlToken{k2, src[q:end], q})
		return end
	}
	if !descr || q >= n || src[q] != '{' {
		return p
	}
	q = tlSkipSpace(src, q+1)
	for q < n && src[q] != '}' {
		end := n
		if rel := strings.IndexByte(src[q:], '}'); rel >= 0 {
			end = q + rel
		}
		*out = append(*out, tlToken{kinds.accDescrMultilineVal, src[q:end], q})
		if q == n {
			return n
		}
		q = end
	}
	if q < n {
		return q + 1
	}
	return n
}

// --- Timeline Diagram ---

type TimelineDirection uint8

const (
	TimelineLR TimelineDirection = iota
	TimelineTD
)

type TimelinePeriod struct {
	Text         string
	Events       []string
	Section      string
	SectionIndex int
}

type TimelineModel struct {
	Title          string
	AccTitle       string
	AccDescr       string
	Direction      TimelineDirection
	Sections       []string
	Periods        []TimelinePeriod
	currentSection string
}

func (m *TimelineModel) DiagramType() DiagramType { return DiagramTimeline }

func (m *TimelineModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderTimeline(m, ctx), nil
}

const (
	tlTokEnd uint8 = iota
	tlTokEOF
	tlTokInvalid
	tlTokNewline
	tlTokTimeline
	tlTokTimelineLR
	tlTokTimelineTD
	tlTokTitle
	tlTokAccTitle
	tlTokAccTitleValue
	tlTokAccDescr
	tlTokAccDescrValue
	tlTokAccDescrMultiline
	tlTokSection
	tlTokPeriod
	tlTokEvent
)

func tlTokName(k uint8) string {
	switch k {
	case tlTokEnd:
		return "1"
	case tlTokEOF:
		return "EOF"
	case tlTokInvalid:
		return "INVALID"
	case tlTokNewline:
		return "NEWLINE"
	case tlTokTimeline:
		return "timeline"
	case tlTokTimelineLR:
		return "timeline_lr"
	case tlTokTimelineTD:
		return "timeline_td"
	case tlTokTitle:
		return "title"
	case tlTokAccTitle:
		return "acc_title"
	case tlTokAccTitleValue:
		return "acc_title_value"
	case tlTokAccDescr:
		return "acc_descr"
	case tlTokAccDescrValue:
		return "acc_descr_value"
	case tlTokAccDescrMultiline:
		return "acc_descr_multiline_value"
	case tlTokSection:
		return "section"
	case tlTokPeriod:
		return "period"
	case tlTokEvent:
		return "event"
	default:
		return "INVALID"
	}
}

var timelineAccKinds = tlAccKinds{
	accTitle:             tlTokAccTitle,
	accTitleValue:        tlTokAccTitleValue,
	accDescr:             tlTokAccDescr,
	accDescrValue:        tlTokAccDescrValue,
	accDescrMultilineVal: tlTokAccDescrMultiline,
}

func tokenizeTimeline(src string) []tlToken {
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
			out = append(out, tlToken{tlTokNewline, src[p:e], p})
			p = e
			continue
		}
		if tlKeywordAt(src, p, "timeline") {
			e := p + 8
			for e < n && (src[e] == ' ' || src[e] == '\t') {
				e++
			}
			lr := tlKeywordAt(src, e, "lr")
			if e > p+8 && (lr || tlKeywordAt(src, e, "td")) && (e+2 >= n || !IsWord(rune(src[e+2]))) {
				k := tlTokTimelineTD
				if lr {
					k = tlTokTimelineLR
				}
				out = append(out, tlToken{k, src[p : e+2], p})
				p = e + 2
				continue
			}
			if p+8 >= n || !IsWord(rune(src[p+8])) {
				out = append(out, tlToken{tlTokTimeline, src[p : p+8], p})
				p += 8
				continue
			}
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
				end := tlLineEnd(src, p+5+sz)
				out = append(out, tlToken{tlTokTitle, src[p:end], p})
				p = end
				continue
			}
		}
		if nextP := tlScanAccessibility(src, p, &out, timelineAccKinds); nextP != p {
			p = nextP
			continue
		}
		if tlKeywordAt(src, p, "section") {
			if sep, sz, ok := tlCharAt(src, p+7); ok && IsSpace(sep) {
				startBody := p + 7 + sz
				e := startBody
				for e < n && src[e] != ':' && src[e] != '\n' {
					e++
				}
				if e > startBody {
					out = append(out, tlToken{tlTokSection, src[p:e], p})
					p = e
					continue
				}
			}
		}
		if b != ':' {
			_, firstLen, _ := tlCharAt(src, p)
			if firstLen <= 0 {
				firstLen = 1
			}
			e := p + firstLen
			for e < n && src[e] != '#' && src[e] != ':' && src[e] != '\n' {
				e++
			}
			out = append(out, tlToken{tlTokPeriod, src[p:e], p})
			p = e
			continue
		}
		if sep, sz, ok := tlCharAt(src, p+1); ok && IsSpace(sep) {
			startBody := p + 1 + sz
			e := startBody
			for e < n {
				k := src[e]
				if k == '\n' {
					break
				}
				if k == ':' {
					if nch, _, nok := tlCharAt(src, e+1); nok && IsSpace(nch) {
						break
					}
				}
				e++
			}
			if e > startBody {
				out = append(out, tlToken{tlTokEvent, src[p:e], p})
				p = e
				continue
			}
		}
		_, step, _ := tlCharAt(src, p)
		if step <= 0 {
			step = 1
		}
		out = append(out, tlToken{tlTokInvalid, src[p : p+step], p})
		p += step
	}
	if len(out) == 0 || out[len(out)-1].start < n {
		out = append(out, tlToken{tlTokEOF, "", n})
	}
	out = append(out, tlToken{tlTokEnd, "", n})
	return out
}

const timelineStatementExpected = "'EOF', 'SPACE', 'NEWLINE', 'title', 'acc_title', 'acc_descr', 'acc_descr_multiline_value', 'section', 'period', 'event'"

func parseTimelineModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	db := &TimelineModel{
		Title:     ctx.Title,
		Direction: TimelineLR,
	}
	tokens := tokenizeTimeline(src)
	fail := func(idx int, expected string) *PeleError {
		got := tlTokName(tokens[idx].kind)
		return SyntaxError(DiagramTimeline, src, tokens[idx].start, fmt.Sprintf("Expecting %s, got '%s'", expected, got), false, ctx.Origin)
	}

	switch tokens[0].kind {
	case tlTokTimeline:
	case tlTokTimelineLR:
		db.Direction = TimelineLR
	case tlTokTimelineTD:
		db.Direction = TimelineTD
	default:
		return nil, fail(0, "'timeline', 'timeline_lr', 'timeline_td'")
	}

	for i := 1; i < len(tokens); i++ {
		tok := tokens[i]
		switch tok.kind {
		case tlTokNewline:
		case tlTokTitle:
			db.Title = tlStripKeywordSep(tok.text, 5)
		case tlTokAccTitle:
			i++
			db.AccTitle = TrimAccTitle(strings.TrimSpace(tokens[i].text))
		case tlTokAccDescr:
			i++
			db.AccDescr = CollapseNewlineWS(strings.TrimSpace(tokens[i].text))
		case tlTokAccDescrMultiline:
			db.AccDescr = CollapseNewlineWS(strings.TrimSpace(tok.text))
		case tlTokSection:
			sec := tlStripKeywordSep(tok.text, 7)
			db.currentSection = sec
			db.Sections = append(db.Sections, sec)
		case tlTokPeriod:
			db.Periods = append(db.Periods, TimelinePeriod{
				Text:         tok.text,
				Section:      db.currentSection,
				SectionIndex: len(db.Sections) - 1,
			})
		case tlTokEvent:
			if len(db.Periods) == 0 {
				return nil, NewPeleError("An event needs a time period before it.", ErrorSemantic).WithDiagramType(DiagramTimeline)
			}
			ev := tlStripKeywordSep(tok.text, 1)
			db.Periods[len(db.Periods)-1].Events = append(db.Periods[len(db.Periods)-1].Events, ev)
		case tlTokEOF:
			return db, nil
		default:
			return nil, fail(i, timelineStatementExpected)
		}
	}
	return db, nil
}

// --- Timeline Rendering ---

const (
	tlPadX        = 12.0
	tlPadY        = 8.0
	tlMinText     = 152.0
	tlMaxText     = 216.0
	tlEventTextTD = 264.0
	tlGap         = 20.0
	tlAxis        = 20.0
	tlSpine       = 14.0
	tlEventGap    = 8.0
	tlSectionGap  = 8.0
	tlTail        = 12.0
)

type tlGroup struct {
	section int
	periods []int
}

func renderTimeline(model *TimelineModel, ctx *RenderContext) Rendered {
	if model.Direction == TimelineTD {
		return drawTimeline(model, ctx, true)
	}
	return TurnToFit(ctx.Options, func(down bool) Rendered {
		return drawTimeline(model, ctx, down)
	})
}

func drawTimeline(model *TimelineModel, ctx *RenderContext, vertical bool) Rendered {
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
	multicolor := true
	if ctx.Config != nil {
		if sec := ctx.Config.Section("timeline"); sec != nil {
			if v, ok := getMapBool(sec, "disableMulticolor"); ok && v {
				multicolor = false
			}
		}
	}

	periods := model.Periods
	hasSections := len(model.Sections) > 0

	groups := make([]tlGroup, len(model.Sections))
	for s := range model.Sections {
		groups[s] = tlGroup{section: s}
	}
	leading := tlGroup{section: -1}
	for i, period := range periods {
		if period.SectionIndex >= 0 && period.SectionIndex < len(groups) {
			groups[period.SectionIndex].periods = append(groups[period.SectionIndex].periods, i)
		} else {
			leading.periods = append(leading.periods, i)
		}
	}
	if len(leading.periods) > 0 {
		groups = append([]tlGroup{leading}, groups...)
	}

	room := math.Inf(1)
	if vertical && ctx.Options != nil && ctx.Options.MaxWidth != nil && *ctx.Options.MaxWidth > 0 {
		room = *ctx.Options.MaxWidth - 2.0*pad
	}
	taken := tlAxis + tlSpine*2.0 + 4.0*tlPadX
	periodText := math.Min(tlMinText, math.Max(80.0, math.Round((room-taken)*0.38)))
	eventText := math.Min(tlEventTextTD, math.Max(110.0, room-taken-periodText))
	textW := periodText
	eventTextW := func(tw float64) float64 {
		if vertical {
			return eventText
		}
		return tw
	}

	periodLabels := make([]Label, len(periods))
	eventLabels := make([][]Label, len(periods))
	widest := 0.0
	overflow := false
	for i, p := range periods {
		lbl := PlainLabel(p.Text, ctx.Measurer, size, textW, TextStyleNone)
		periodLabels[i] = lbl
		if lbl.Width > widest {
			widest = lbl.Width
		}
		evLbls := make([]Label, len(p.Events))
		for j, e := range p.Events {
			el := PlainLabel(e, ctx.Measurer, small, eventTextW(textW), TextStyleNone)
			evLbls[j] = el
			if !vertical && el.Width > widest {
				widest = el.Width
			}
			if vertical && el.Width > eventText {
				overflow = true
			}
		}
		eventLabels[i] = evLbls
	}
	if widest > textW {
		overflow = true
	}
	if overflow {
		capW := periodText
		if math.IsInf(room, 1) {
			capW = tlMaxText
		}
		textW = math.Min(capW, math.Max(periodText, math.Ceil(widest)))
		for i, p := range periods {
			periodLabels[i] = FitLabel(p.Text, ctx.Measurer, size, textW, TextStyleNone)
			for j, e := range p.Events {
				eventLabels[i][j] = FitLabel(e, ctx.Measurer, small, eventTextW(textW), TextStyleNone)
			}
		}
	}

	lineHeight := math.Round(size * 1.5)
	smallLineHeight := math.Round(small * 1.5)
	colW := textW + 2.0*tlPadX
	eventW := eventTextW(textW) + 2.0*tlPadX
	chipHeight := func(label *Label) float64 { return math.Max(label.Height, lineHeight) + 2.0*tlPadY }
	eventHeight := func(label *Label) float64 { return math.Max(label.Height, smallLineHeight) + 2.0*tlPadY }

	seriesOf := func(g *tlGroup, periodIdx int) (int, bool) {
		if g.section >= 0 {
			return g.section, true
		}
		if hasSections {
			return 0, false
		}
		if multicolor {
			return periodIdx, true
		}
		return 0, true
	}
	colorOf := func(g *tlGroup, periodIdx int) string {
		s, ok := seriesOf(g, periodIdx)
		if !ok {
			return ctx.Theme.Muted()
		}
		return ctx.Theme.SeriesColor(s, ctx.Palette)
	}
	onColorDefault := fmt.Sprintf(` fill="%s"`, ctx.Theme.Bg())
	onColor := func(s int, hasSeries bool) string {
		if hasSeries {
			if ink := ctx.Palette.SeriesInkFill(s, ctx.Theme); ink != "" {
				return ink
			}
		}
		return onColorDefault
	}
	lineAttrs := fmt.Sprintf(` fill="none" stroke="%s"`, ctx.Theme.Border())

	hasEvents := false
	for _, ls := range eventLabels {
		if len(ls) > 0 {
			hasEvents = true
			break
		}
	}
	slots := 0
	for _, g := range groups {
		n := len(g.periods)
		if n < 1 {
			n = 1
		}
		slots += n
	}
	pitch := colW + tlGap
	drawn := len(periods) > 0
	var bodyW float64
	if vertical {
		extra := 0.0
		if hasEvents {
			extra = tlAxis + tlSpine*2.0 + eventW
		} else if drawn {
			extra = tlAxis + tlTail
		}
		bodyW = colW + extra
	} else if slots > 0 {
		extra := 0.0
		if drawn {
			extra = tlTail + EdgeArrow
		}
		bodyW = float64(slots)*pitch - tlGap + extra
	}

	title := FitLabel(model.Title, ctx.Measurer, size, math.Max(bodyW, 320.0), TextStyleBold)
	titleH := 0.0
	if title.Height > 0 {
		titleH = title.Height + 16.0
	}
	width := math.Max(bodyW, title.Width)
	left := pad + (width-bodyW)/2.0
	top := pad + titleH

	boxSVG := func(x, y, w, h float64, attrs string) string {
		return fmt.Sprintf(`<rect %s%s/>`, RectBox(x, y, w, h), ctx.Theme.Rounded(attrs))
	}
	sectionLabel := func(g *tlGroup, w float64) Label {
		return FitLabel(model.Sections[g.section], ctx.Measurer, size, w-2.0*tlPadX, TextStyleBold)
	}
	headerSVG := func(g *tlGroup, label *Label, x, y, w, h float64) string {
		s := g.section
		fill := fmt.Sprintf(` fill="%s"`, ctx.Theme.SeriesColor(s, ctx.Palette))
		labelAttrs := fmt.Sprintf(` font-weight="%s"%s`, ctx.Theme.HeadingWeight(), onColor(s, true))
		return boxSVG(x, y, w, h, fill) + LabelSVG(label, x+w/2.0, y+h/2.0, labelAttrs, ctx.Theme, nil)
	}
	periodSVG := func(idx int, g *tlGroup, color string, x, y, h float64) string {
		fill := fmt.Sprintf(` fill="%s"`, color)
		s, has := seriesOf(g, idx)
		labelAttrs := onColor(s, has)
		return boxSVG(x, y, colW, h, fill) + LabelSVG(&periodLabels[idx], x+colW/2.0, y+h/2.0, labelAttrs, ctx.Theme, nil)
	}
	eventSVG := func(label *Label, color string, x, y, h float64) string {
		fill := fmt.Sprintf(` fill="%s" fill-opacity="0.16"`, color)
		labelAttrs := fmt.Sprintf(` font-size="%s"`, Num(small))
		return fmt.Sprintf(`<g class="pele-node pele-event">%s%s</g>`,
			boxSVG(x, y, eventW, h, fill),
			LabelSVG(label, x+eventW/2.0, y+h/2.0, labelAttrs, ctx.Theme, nil),
		)
	}
	dotSVG := func(x, y float64, color string) string {
		return fmt.Sprintf(`<circle class="pele-dot" cx="%s" cy="%s" r="4" fill="%s" stroke="%s" stroke-width="2"/>`,
			Num(x), Num(y), color, ctx.Theme.Bg())
	}
	openGroup := func(g *tlGroup) string {
		if g.section >= 0 {
			return fmt.Sprintf(`<g class="pele-cluster pele-section" data-id="%s">`, EscText(strings.TrimSpace(model.Sections[g.section])))
		}
		return ""
	}
	openPeriod := func(idx int) string {
		return fmt.Sprintf(`<g class="pele-node pele-period" data-id="%s">`, EscText(strings.TrimSpace(periods[idx].Text)))
	}

	var body strings.Builder
	var axisPrefix string
	var height float64

	if vertical {
		axisX := left + colW + tlAxis
		spineX := axisX + tlSpine
		eventsX := spineX + tlSpine
		y := top
		for gi := range groups {
			g := &groups[gi]
			body.WriteString(openGroup(g))
			if g.section >= 0 {
				lbl := sectionLabel(g, bodyW)
				h := chipHeight(&lbl)
				body.WriteString(headerSVG(g, &lbl, left, y, bodyW, h))
				y += h + tlSectionGap + 4.0
			}
			for _, idx := range g.periods {
				color := colorOf(g, idx)
				h := chipHeight(&periodLabels[idx])
				first := h
				if len(eventLabels[idx]) > 0 {
					first = eventHeight(&eventLabels[idx][0])
				}
				cy := y + math.Max(h, first)/2.0
				var d strings.Builder
				d.WriteString(fmt.Sprintf("M%s,%sH%s", Num(left+colW), Num(cy), Num(axisX)))
				var cards strings.Builder
				ey := cy - first/2.0
				last := cy
				for ei := range eventLabels[idx] {
					el := &eventLabels[idx][ei]
					eh := eventHeight(el)
					last = ey + eh/2.0
					d.WriteString(fmt.Sprintf("M%s,%sH%s", Num(spineX), Num(last), Num(eventsX)))
					cards.WriteString(eventSVG(el, color, eventsX, ey, eh))
					ey += eh + tlEventGap
				}
				if cards.Len() > 0 {
					d.WriteString(fmt.Sprintf("M%s,%sH%sV%s", Num(axisX), Num(cy), Num(spineX), Num(last)))
				}
				body.WriteString(openPeriod(idx))
				body.WriteString(periodSVG(idx, g, color, left, cy-h/2.0, h))
				body.WriteString(fmt.Sprintf(`<path class="pele-edge" d="%s"%s/>`, d.String(), lineAttrs))
				body.WriteString(dotSVG(axisX, cy, color))
				body.WriteString(cards.String())
				body.WriteString("</g>")
				y = math.Max(cy+h/2.0, ey-tlEventGap) + tlGap
			}
			if len(g.periods) == 0 {
				y += tlGap - tlSectionGap - 4.0
			}
			if g.section >= 0 {
				body.WriteString("</g>")
			}
		}
		if len(groups) > 0 {
			y -= tlGap
		}
		if drawn {
			tip := y + tlTail + EdgeArrow
			axisPrefix = fmt.Sprintf(`<path class="pele-axis" d="M%s,%sV%s" fill="none" stroke="%s"/>%s`,
				Num(axisX), Num(top), Num(tip-EdgeArrow+1.0), ctx.Theme.Line(),
				Marker("arrow_point", axisX, tip, 0.0, 1.0, ctx.Theme.Line(), "none"),
			)
			y = tip
		}
		height = y + pad
	} else {
		headerH := 0.0
		sectionLabels := make([]*Label, len(groups))
		for gi := range groups {
			g := &groups[gi]
			if g.section < 0 {
				continue
			}
			span := len(g.periods)
			if span < 1 {
				span = 1
			}
			lbl := sectionLabel(g, float64(span)*pitch-tlGap)
			if ch := chipHeight(&lbl); ch > headerH {
				headerH = ch
			}
			sectionLabels[gi] = &lbl
		}
		chipH := 0.0
		for i := range periodLabels {
			if ch := chipHeight(&periodLabels[i]); ch > chipH {
				chipH = ch
			}
		}
		periodsY := top
		if hasSections {
			periodsY += headerH + tlSectionGap
		}
		axisY := periodsY + chipH
		if chipH > 0 {
			axisY += tlAxis
		}
		eventsY := axisY + tlAxis
		bottom := top + headerH
		if drawn {
			bottom = axisY + tlTail
		}
		slot := 0
		for gi := range groups {
			g := &groups[gi]
			span := len(g.periods)
			if span < 1 {
				span = 1
			}
			gx := left + float64(slot)*pitch
			body.WriteString(openGroup(g))
			if sectionLabels[gi] != nil {
				body.WriteString(headerSVG(g, sectionLabels[gi], gx, top, float64(span)*pitch-tlGap, headerH))
			}
			for k, idx := range g.periods {
				color := colorOf(g, idx)
				x := gx + float64(k)*pitch
				cx := x + colW/2.0
				stemEnd := eventsY
				if len(eventLabels[idx]) == 0 {
					stemEnd = axisY
				}
				var d strings.Builder
				d.WriteString(fmt.Sprintf("M%s,%sV%s", Num(cx), Num(periodsY+chipH), Num(stemEnd)))
				var cards strings.Builder
				ey := eventsY
				for ei := range eventLabels[idx] {
					el := &eventLabels[idx][ei]
					eh := eventHeight(el)
					if ey > eventsY {
						d.WriteString(fmt.Sprintf("M%s,%sV%s", Num(cx), Num(ey-tlEventGap), Num(ey)))
					}
					cards.WriteString(eventSVG(el, color, x, ey, eh))
					ey += eh + tlEventGap
				}
				if ey-tlEventGap > bottom {
					bottom = ey - tlEventGap
				}
				body.WriteString(openPeriod(idx))
				body.WriteString(periodSVG(idx, g, color, x, periodsY, chipH))
				body.WriteString(fmt.Sprintf(`<path class="pele-edge" d="%s"%s/>`, d.String(), lineAttrs))
				body.WriteString(dotSVG(cx, axisY, color))
				body.WriteString(cards.String())
				body.WriteString("</g>")
			}
			if g.section >= 0 {
				body.WriteString("</g>")
			}
			slot += span
		}
		if drawn {
			tip := left + bodyW
			axisPrefix = fmt.Sprintf(`<path class="pele-axis" d="M%s,%sH%s" fill="none" stroke="%s"/>%s`,
				Num(left), Num(axisY), Num(tip-EdgeArrow+1.0), ctx.Theme.Line(),
				Marker("arrow_point", tip, axisY, 1.0, 0.0, ctx.Theme.Line(), "none"),
			)
		}
		height = bottom + pad
	}

	totalWidth := math.Ceil(width + 2.0*pad)
	totalHeight := math.Ceil(math.Max(height, pad*2.0))
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	content := LabelSVG(&title, totalWidth/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, nil) + axisPrefix + body.String()

	return ctx.FinishPlain(
		"timeline",
		totalWidth, totalHeight, size,
		Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr},
		content,
	)
}

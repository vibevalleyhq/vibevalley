package pele

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf16"
)

type CynefinDomainName uint8

const (
	CynefinChaotic CynefinDomainName = iota
	CynefinClear
	CynefinComplex
	CynefinComplicated
	CynefinConfusion
)

func (d CynefinDomainName) String() string {
	switch d {
	case CynefinComplex:
		return "complex"
	case CynefinComplicated:
		return "complicated"
	case CynefinClear:
		return "clear"
	case CynefinChaotic:
		return "chaotic"
	case CynefinConfusion:
		return "confusion"
	default:
		return ""
	}
}

func cynDomainFromName(s string) (CynefinDomainName, bool) {
	switch s {
	case "complex":
		return CynefinComplex, true
	case "complicated":
		return CynefinComplicated, true
	case "clear":
		return CynefinClear, true
	case "chaotic":
		return CynefinChaotic, true
	case "confusion":
		return CynefinConfusion, true
	default:
		return 0, false
	}
}

type CynefinItem struct {
	Label string
}

type CynefinDomain struct {
	Name  CynefinDomainName
	Items []CynefinItem
}

type CynefinTransition struct {
	From  CynefinDomainName
	To    CynefinDomainName
	Label string
}

type CynefinModel struct {
	Title       string
	AccTitle    string
	AccDescr    string
	Domains     map[CynefinDomainName]CynefinDomain
	Transitions []CynefinTransition
}

func (m *CynefinModel) DiagramType() DiagramType { return DiagramCynefin }

// --- Parser ---

type cynTok uint8

const (
	cynTokKeywordColon cynTok = iota
	cynTokKeyword
	cynTokArrow
	cynTokColon
	cynTokDomain
	cynTokAccDescr
	cynTokAccTitle
	cynTokTitle
	cynTokString
	cynTokNewline
)

func cynTokName(k cynTok) string {
	switch k {
	case cynTokKeywordColon:
		return "cynefin-beta:"
	case cynTokKeyword:
		return "cynefin-beta"
	case cynTokArrow:
		return "-->"
	case cynTokColon:
		return ":"
	case cynTokDomain:
		return "DOMAIN_NAME"
	case cynTokAccDescr:
		return "ACC_DESCR"
	case cynTokAccTitle:
		return "ACC_TITLE"
	case cynTokTitle:
		return "TITLE"
	case cynTokString:
		return "STRING"
	case cynTokNewline:
		return "NEWLINE"
	default:
		return ""
	}
}

type cynDomainBlockAst struct {
	domain CynefinDomainName
	items  []string
}

type cynTransitionAst struct {
	from  CynefinDomainName
	to    CynefinDomainName
	label string
}

type cynAst struct {
	title       string
	accTitle    string
	accDescr    string
	domains     []cynDomainBlockAst
	transitions []cynTransitionAst
}

var cynDomainWords = [5]string{"complex", "complicated", "clear", "chaotic", "confusion"}

func cynScanDomain(src string, at int) (int, bool) {
	rest := src[at:]
	for _, word := range cynDomainWords {
		if strings.HasPrefix(rest, word) {
			return at + len(word), true
		}
	}
	return 0, false
}

func tokenizeCynefin(src string, origin *SourceMap) (spTokenStream[cynTok], *PeleError) {
	tb := spNewTokenBuilder[cynTok](src)
	var hidden spHiddenScanner
	n := len(src)
	p := 0
	for p < n {
		b := src[p]
		if b == 'c' {
			if strings.HasPrefix(src[p:], "cynefin-beta:") {
				tb.push(cynTokKeywordColon, p, p+13)
				p += 13
				continue
			}
			if end, ok := ScanKeyword(src, p, "cynefin-beta"); tb.tryPush(cynTokKeyword, end, ok, &p) {
				continue
			}
			if end, ok := cynScanDomain(src, p); tb.tryPush(cynTokDomain, end, ok, &p) {
				continue
			}
		}
		if b == '-' && strings.HasPrefix(src[p:], "-->") {
			tb.push(cynTokArrow, p, p+3)
			p += 3
			continue
		}
		if b == ':' {
			tb.push(cynTokColon, p, p+1)
			p++
			continue
		}
		if hidden.tryAccAndTitle(src, &p,
			func(s, e int) { tb.push(cynTokAccDescr, s, e) },
			func(s, e int) { tb.push(cynTokAccTitle, s, e) },
			func(s, e int) { tb.push(cynTokTitle, s, e) },
		) {
			continue
		}
		if b == '"' || b == '\'' {
			if end, ok := ScanString(src, p); tb.tryPush(cynTokString, end, ok, &p) {
				continue
			}
		}
		if b == '\r' || b == '\n' {
			if end, ok := ScanNewline(src, p); tb.tryPush(cynTokNewline, end, ok, &p) {
				continue
			}
		}
		if hidden.tryHidden(src, &p) {
			continue
		}
		return spTokenStream[cynTok]{}, SyntaxError(DiagramCynefin, src, p, "", true, origin)
	}
	return tb.finish(), nil
}

func cynSkipLines(r *spTokenReader[cynTok]) {
	for r.hasKind(cynTokNewline) {
		r.i++
	}
}

func cynEndOfLine(r *spTokenReader[cynTok]) *PeleError {
	if _, ok := r.kind(); !ok {
		return nil
	}
	if !r.hasKind(cynTokNewline) {
		return r.fail("a line break or the end of input")
	}
	cynSkipLines(r)
	return nil
}

func parseCynefin(src string, origin *SourceMap) (cynAst, *PeleError) {
	tokens, err := tokenizeCynefin(src, origin)
	if err != nil {
		return cynAst{}, err
	}
	r := spNewTokenReader(tokens, DiagramCynefin, origin, cynTokName)
	var ast cynAst

	cynSkipLines(r)
	if !r.hasKind(cynTokKeyword) && !r.hasKind(cynTokKeywordColon) {
		return cynAst{}, r.fail("'cynefin-beta'")
	}
	r.i++

	for {
		kind, ok := r.kind()
		if !ok {
			break
		}
		switch kind {
		case cynTokNewline:
			r.i++
		case cynTokAccDescr:
			ast.accDescr = AccDescrValue(r.take())
			if err := cynEndOfLine(r); err != nil {
				return cynAst{}, err
			}
		case cynTokAccTitle:
			ast.accTitle = AccTitleValue(r.take())
			if err := cynEndOfLine(r); err != nil {
				return cynAst{}, err
			}
		case cynTokTitle:
			ast.title = TitleValue(r.take())
			if err := cynEndOfLine(r); err != nil {
				return cynAst{}, err
			}
		case cynTokDomain:
			name, _ := cynDomainFromName(r.take())
			if r.accept(cynTokArrow) {
				toRaw, err := r.expect(cynTokDomain)
				if err != nil {
					return cynAst{}, err
				}
				to, _ := cynDomainFromName(toRaw)
				label := ""
				if r.accept(cynTokColon) {
					sRaw, err := r.expect(cynTokString)
					if err != nil {
						return cynAst{}, err
					}
					label = StringValue(sRaw)
				}
				if err := cynEndOfLine(r); err != nil {
					return cynAst{}, err
				}
				ast.transitions = append(ast.transitions, cynTransitionAst{from: name, to: to, label: label})
			} else {
				var items []string
				cynSkipLines(r)
				for r.hasKind(cynTokString) {
					items = append(items, StringValue(r.take()))
					cynSkipLines(r)
				}
				ast.domains = append(ast.domains, cynDomainBlockAst{domain: name, items: items})
			}
		default:
			return cynAst{}, r.fail("a domain, a transition, a title, or a line break")
		}
	}
	return ast, nil
}

func buildCynefin(ast cynAst, title string) *CynefinModel {
	domains := make(map[CynefinDomainName]CynefinDomain)
	for _, block := range ast.domains {
		items := make([]CynefinItem, len(block.items))
		for i, lbl := range block.items {
			items[i] = CynefinItem{Label: lbl}
		}
		domains[block.domain] = CynefinDomain{
			Name:  block.domain,
			Items: items,
		}
	}
	var transitions []CynefinTransition
	for _, t := range ast.transitions {
		if t.from == t.to {
			continue
		}
		transitions = append(transitions, CynefinTransition{
			From:  t.from,
			To:    t.to,
			Label: t.label,
		})
	}
	resolvedTitle := ast.title
	if resolvedTitle == "" {
		resolvedTitle = title
	}
	return &CynefinModel{
		Title:       resolvedTitle,
		AccTitle:    spTrimAccTitle(ast.accTitle),
		AccDescr:    spTrimAccDescr(ast.accDescr),
		Domains:     domains,
		Transitions: transitions,
	}
}

// --- Boundaries (Mulberry32 + organic waves) ---

func cynToI32(v float64) int32 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	tr := math.Trunc(v)
	rem := math.Mod(tr, 4_294_967_296.0)
	if rem < 0 {
		rem += 4_294_967_296.0
	}
	return int32(uint32(rem))
}

func cynSeededRandom(seed float64) float64 {
	t := uint32(cynToI32(seed)) + 0x6d2b79f5
	t = (t ^ (t >> 15)) * (t | 1)
	t ^= t + (t^(t>>7))*(t|61)
	return float64(t^(t>>14)) / 4_294_967_296.0
}

func cynHashString(s string) int32 {
	var hash int32
	for _, u := range utf16.Encode([]rune(s)) {
		hash = (hash << 5) - hash + int32(u)
	}
	return hash
}

func cynResolveSeed(configured float64, id string) float64 {
	if !math.IsNaN(configured) && !math.IsInf(configured, 0) && configured != 0.0 {
		return configured
	}
	return float64(cynHashString(id))
}

type cynWaveOptions struct {
	segments     int
	vertical     bool
	pointStep    float64
	controlStep  float64
	controlShift float64
	pinStart     bool
	pinEnd       bool
}

var (
	cynWaveFold = cynWaveOptions{
		segments: 7, vertical: true, pointStep: 17.0, controlStep: 31.0, controlShift: 7.0,
	}
	cynWaveHorizon = cynWaveOptions{
		segments: 7, vertical: false, pointStep: 23.0, controlStep: 37.0, controlShift: 11.0,
	}
)

func cynWave(from, to, center, seed, amplitude float64, o cynWaveOptions) []float64 {
	step := (to - from) / float64(o.segments)
	along := make([]float64, o.segments+1)
	across := make([]float64, o.segments+1)
	for i := 0; i <= o.segments; i++ {
		pinned := (i == 0 && o.pinStart) || (i == o.segments && o.pinEnd)
		along[i] = from + float64(i)*step
		if pinned {
			across[i] = center
		} else {
			across[i] = center + cynSeededRandom(seed+float64(i)*o.pointStep)*amplitude*2.0 - amplitude
		}
	}
	out := make([]float64, 0, 2+o.segments*6)
	if o.vertical {
		out = append(out, across[0], along[0])
	} else {
		out = append(out, along[0], across[0])
	}
	for i := 0; i < o.segments; i++ {
		mid := (along[i] + along[i+1]) / 2.0
		sign := 1.0
		if i%2 != 0 {
			sign = -1.0
		}
		offset := amplitude * 1.5 * sign * cynSeededRandom(seed+float64(i)*o.controlStep+o.controlShift)
		if o.vertical {
			out = append(out, across[i]+offset, mid, across[i+1]-offset, mid, across[i+1], along[i+1])
		} else {
			out = append(out, mid, across[i]+offset, mid, across[i+1]-offset, along[i+1], across[i+1])
		}
	}
	return out
}

func cynCliff(cx, top, bottom, amplitude float64) []float64 {
	h := bottom - top
	return []float64{
		cx, top,
		cx + amplitude, top + h*0.2,
		cx - amplitude*1.5, top + h*0.55,
		cx + amplitude*0.5, top + h*0.75,
		cx - amplitude, top + h*0.85,
		cx + amplitude*0.3, top + h*0.95,
		cx, bottom,
	}
}

func cynForward(curve []float64) string {
	var d strings.Builder
	for i := 2; i+5 < len(curve); i += 6 {
		d.WriteString(fmt.Sprintf("C%s,%s %s,%s %s,%s",
			Num(curve[i]), Num(curve[i+1]),
			Num(curve[i+2]), Num(curve[i+3]),
			Num(curve[i+4]), Num(curve[i+5]),
		))
	}
	return d.String()
}

func cynBackward(curve []float64) string {
	var d strings.Builder
	for i := len(curve); i >= 8; {
		i -= 6
		d.WriteString(fmt.Sprintf("C%s,%s %s,%s %s,%s",
			Num(curve[i+2]), Num(curve[i+3]),
			Num(curve[i]), Num(curve[i+1]),
			Num(curve[i-2]), Num(curve[i-1]),
		))
	}
	return d.String()
}

func cynCurvePath(curve []float64) string {
	return fmt.Sprintf("M%s,%s%s", Num(curve[0]), Num(curve[1]), cynForward(curve))
}

func cynEllipsePath(cx, cy, rx, ry float64) string {
	r := fmt.Sprintf("%s,%s", Num(rx), Num(ry))
	return fmt.Sprintf("M%s,%sA%s 0 1,1 %s,%sA%s 0 1,1 %s,%sZ",
		Num(cx-rx), Num(cy), r, Num(cx+rx), Num(cy), r, Num(cx-rx), Num(cy))
}

// --- Renderer ---

type cynQuadSpec struct {
	name  CynefinDomainName
	col   int
	row   int
	color int
}

var cynQuadrants = [4]cynQuadSpec{
	{CynefinComplex, 0, 0, 0},
	{CynefinComplicated, 1, 0, 1},
	{CynefinChaotic, 0, 1, 3},
	{CynefinClear, 1, 1, 2},
}

const (
	cynConfusionColor    = 4
	cynMaxConfusionItems = 3
	cynItemMaxWidth      = 200.0
	cynItemPadX          = 10.0
	cynItemPadY          = 4.0
	cynItemGap           = 6.0
	cynHeadGap           = 10.0
	cynMargin            = 20.0
	cynClearance         = 10.0
)

func cynDomainMeta(name CynefinDomainName) (string, string, string) {
	switch name {
	case CynefinComplex:
		return "Complex", "Probe → Sense → Respond", "Emergent Practices"
	case CynefinComplicated:
		return "Complicated", "Sense → Analyse → Respond", "Good Practices"
	case CynefinClear:
		return "Clear", "Sense → Categorise → Respond", "Best Practices"
	case CynefinChaotic:
		return "Chaotic", "Act → Sense → Respond", "Novel Practices"
	case CynefinConfusion:
		return "Confusion", "", "Disorder"
	default:
		return "", "", ""
	}
}

type cynBadge struct {
	text     string
	label    Label
	w        float64
	h        float64
	overflow bool
}

type cynBlock struct {
	name      CynefinDomainName
	title     Label
	subtitles []Label
	badges    []cynBadge
	w         float64
	h         float64
	cx        float64
	cy        float64
}

func (m *CynefinModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	small := math.Round(size * 0.8125)
	itemSize := math.Round(size * 0.875)
	pad := spOptFloat(ctx.Options.Padding, 8.0)

	showDescriptions := true
	if sec := ctx.Config.Section("cynefin"); sec != nil {
		if b, ok := getMapBool(sec, "showDomainDescriptions"); ok && !b {
			showDescriptions = false
		}
	}
	amplitude := ctx.Config.SectionFloatIn("cynefin", "boundaryAmplitude", 8.0, 0.0, 50.0)
	idPrefix := "pele"
	if ctx.Options != nil && ctx.Options.IDPrefix != "" {
		idPrefix = ctx.Options.IDPrefix
	}
	seed := cynResolveSeed(ctx.Config.SectionFloatIn("cynefin", "seed", 0.0, -1e15, 1e15), idPrefix)
	itemLine := math.Round(itemSize * 1.5)

	makeBadge := func(text string, overflow bool) cynBadge {
		lbl := LayoutLabel(text, false, ctx.Measurer, itemSize, cynItemMaxWidth, TextStyleNone, ctx.Icons, nil)
		w := lbl.Width + 2.0*cynItemPadX
		h := math.Max(lbl.Height, itemLine) + 2.0*cynItemPadY
		return cynBadge{text: text, label: lbl, w: w, h: h, overflow: overflow}
	}

	makeBlock := func(name CynefinDomainName) cynBlock {
		titleText, sub1, sub2 := cynDomainMeta(name)
		title := LayoutLabel(titleText, false, ctx.Measurer, size, 4000.0, TextStyleBold, ctx.Icons, nil)
		var subtitles []Label
		if showDescriptions {
			for _, t := range [2]string{sub1, sub2} {
				if t != "" {
					subtitles = append(subtitles, LayoutLabel(t, false, ctx.Measurer, small, 4000.0, TextStyleItalic, ctx.Icons, nil))
				}
			}
		}
		var items []CynefinItem
		if dom, ok := m.Domains[name]; ok {
			items = dom.Items
		}
		shown := len(items)
		if name == CynefinConfusion && shown > cynMaxConfusionItems {
			shown = cynMaxConfusionItems
		}
		var badges []cynBadge
		for _, item := range items[:shown] {
			badges = append(badges, makeBadge(item.Label, false))
		}
		if shown < len(items) {
			badges = append(badges, makeBadge(fmt.Sprintf("+%d more", len(items)-shown), true))
		}
		w := title.Width
		h := title.Height
		for _, s := range subtitles {
			w = math.Max(w, s.Width)
			h += s.Height
		}
		if len(badges) > 0 {
			h += cynHeadGap - cynItemGap
		}
		for _, b := range badges {
			w = math.Max(w, b.w)
			h += cynItemGap + b.h
		}
		return cynBlock{
			name:      name,
			title:     title,
			subtitles: subtitles,
			badges:    badges,
			w:         w,
			h:         h,
		}
	}

	quadrants := make([]cynBlock, 4)
	for i, q := range cynQuadrants {
		quadrants[i] = makeBlock(q.name)
	}
	confusion := makeBlock(CynefinConfusion)
	rx := math.Max(88.0, confusion.w*0.71+8.0)
	ry := math.Max(64.0, confusion.h*0.71+6.0)

	quadW := ctx.Config.SectionFloatIn("cynefin", "width", 640.0, 100.0, 10000.0) / 2.0
	quadH := ctx.Config.SectionFloatIn("cynefin", "height", 440.0, 100.0, 10000.0) / 2.0
	for _, b := range quadrants {
		quadW = math.Max(quadW, b.w+2.0*cynMargin)
		quadH = math.Max(quadH, b.h+2.0*cynMargin)
	}
	for _, b := range quadrants {
		dx := (quadW - b.w) / 2.0
		dy := (quadH - b.h) / 2.0
		ex := dx / (rx + cynClearance)
		ey := dy / (ry + cynClearance)
		if ex*ex+ey*ey >= 1.0 {
			continue
		}
		wider := b.w + 2.0*(rx+cynClearance)
		taller := b.h + 2.0*(ry+cynClearance)
		if wider*quadH <= quadW*taller {
			quadW = math.Max(quadW, wider)
		} else {
			quadH = math.Max(quadH, taller)
		}
	}

	title := LayoutLabel(m.Title, false, ctx.Measurer, size, 4000.0, TextStyleBold, ctx.Icons, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}
	width := 2.0 * quadW
	height := 2.0 * quadH
	x0 := pad
	y0 := pad + titleHeight
	cx := x0 + quadW
	cy := y0 + quadH
	right := x0 + width
	bottom := y0 + height

	foldOpt := cynWaveFold
	foldOpt.segments = 4
	foldOpt.pinEnd = true
	fold := cynWave(y0, cy, cx, seed, amplitude, foldOpt)

	westOpt := cynWaveHorizon
	westOpt.segments = 4
	westOpt.pinEnd = true
	west := cynWave(x0, cx, cy, seed+100.0, amplitude, westOpt)

	eastOpt := cynWaveHorizon
	eastOpt.segments = 4
	eastOpt.pinStart = true
	east := cynWave(cx, right, cy, seed+200.0, amplitude, eastOpt)

	drop := cynCliff(cx, cy, bottom, width*0.03)
	atPt := func(curve []float64, end bool) string {
		if end {
			return fmt.Sprintf("%s,%s", Num(curve[len(curve)-2]), Num(curve[len(curve)-1]))
		}
		return fmt.Sprintf("%s,%s", Num(curve[0]), Num(curve[1]))
	}

	regionPath := func(name CynefinDomainName) string {
		switch name {
		case CynefinComplex:
			return fmt.Sprintf("M%s,%sL%s%s%sZ", Num(x0), Num(y0), atPt(fold, false), cynForward(fold), cynBackward(west))
		case CynefinComplicated:
			return fmt.Sprintf("M%sL%s,%sL%s%s%sZ", atPt(fold, false), Num(right), Num(y0), atPt(east, true), cynBackward(east), cynBackward(fold))
		case CynefinChaotic:
			return fmt.Sprintf("M%s%s%sL%s,%sZ", atPt(west, false), cynForward(west), cynForward(drop), Num(x0), Num(bottom))
		case CynefinClear:
			return fmt.Sprintf("M%s%sL%s,%sL%s%sZ", atPt(east, false), cynForward(east), Num(right), Num(bottom), atPt(drop, true), cynBackward(drop))
		default:
			return ""
		}
	}

	var fills strings.Builder
	for _, q := range cynQuadrants {
		fills.WriteString(fmt.Sprintf(
			`<path class="pele-cynefin-region" data-id="%s" d="%s" fill="%s" fill-opacity="0.14"/>`,
			q.name.String(), regionPath(q.name), ctx.Theme.SeriesColor(q.color, ctx.Palette),
		))
	}

	boundaries := fmt.Sprintf(
		`<g class="pele-cynefin-boundaries" fill="none" stroke="%s" stroke-dasharray="6 3"><path d="%s"/><path d="%s"/><path d="%s"/><path class="pele-cynefin-cliff" d="%s" stroke="%s" stroke-width="2" stroke-dasharray="none" stroke-linecap="round"/></g>`,
		ctx.Theme.Border(), cynCurvePath(fold), cynCurvePath(west), cynCurvePath(east), cynCurvePath(drop), ctx.Theme.Line(),
	)

	oval := cynEllipsePath(cx, cy, rx, ry)
	ellipse := fmt.Sprintf(
		`<path d="%s" fill="%s"/><path class="pele-cynefin-region" data-id="confusion" d="%s" fill="%s" fill-opacity="0.18" stroke="%s" stroke-dasharray="4 2"/>`,
		oval, ctx.Theme.Bg(), oval, ctx.Theme.SeriesColor(cynConfusionColor, ctx.Palette), ctx.Theme.Border(),
	)

	rounded := ctx.Theme.RoundedStandalone()
	headingAttrs := fmt.Sprintf(` class="pele-label" font-weight="%s"`, ctx.Theme.HeadingWeight())
	subAttrs := fmt.Sprintf(` class="pele-cynefin-subtitle" font-size="%s" font-style="italic" fill="%s"`, Num(small), ctx.Theme.Muted())

	drawBlock := func(b *cynBlock) string {
		y := b.cy - b.h/2.0
		var out strings.Builder
		out.WriteString(LabelSVG(&b.title, b.cx, y+b.title.Height/2.0, headingAttrs, ctx.Theme, ctx.Icons))
		y += b.title.Height
		for i := range b.subtitles {
			s := &b.subtitles[i]
			out.WriteString(LabelSVG(s, b.cx, y+s.Height/2.0, subAttrs, ctx.Theme, ctx.Icons))
			y += s.Height
		}
		y += cynHeadGap - cynItemGap
		for i := range b.badges {
			item := &b.badges[i]
			y += cynItemGap
			cls := "pele-node"
			dataID := fmt.Sprintf(` data-id="%s"`, EscText(item.text))
			dash := ""
			fillAttr := ""
			if item.overflow {
				cls = "pele-node pele-cynefin-overflow"
				dataID = ""
				dash = ` stroke-dasharray="3 2"`
				fillAttr = fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())
			}
			itemAttrs := fmt.Sprintf(` class="pele-label" font-size="%s"%s`, Num(itemSize), fillAttr)
			out.WriteString(fmt.Sprintf(
				`<g class="%s"%s><rect %s fill="%s" stroke="%s"%s%s/>%s</g>`,
				cls, dataID, RectBox(b.cx-item.w/2.0, y, item.w, item.h),
				ctx.Theme.Bg(), ctx.Theme.Border(), dash, rounded,
				LabelSVG(&item.label, b.cx, y+item.h/2.0, itemAttrs, ctx.Theme, ctx.Icons),
			))
			y += item.h
		}
		return fmt.Sprintf(`<g class="pele-cynefin-domain" data-id="%s">%s</g>`, b.name.String(), out.String())
	}

	var domainsSVG strings.Builder
	for idx, q := range cynQuadrants {
		quadrants[idx].cx = x0 + quadW*(float64(q.col)+0.5)
		quadrants[idx].cy = y0 + quadH*(float64(q.row)+0.5)
		domainsSVG.WriteString(drawBlock(&quadrants[idx]))
	}
	confusion.cx = cx
	confusion.cy = cy
	domainsSVG.WriteString(drawBlock(&confusion))

	blockOf := func(name CynefinDomainName) *cynBlock {
		switch name {
		case CynefinComplex:
			return &quadrants[0]
		case CynefinComplicated:
			return &quadrants[1]
		case CynefinChaotic:
			return &quadrants[2]
		case CynefinClear:
			return &quadrants[3]
		default:
			return &confusion
		}
	}

	inside := func(b *cynBlock, x, y float64) bool {
		if b.name == CynefinConfusion {
			ex := (x - cx) / (rx + 4.0)
			ey := (y - cy) / (ry + 4.0)
			return ex*ex+ey*ey <= 1.0
		}
		return math.Abs(x-b.cx) <= b.w/2.0+8.0 && math.Abs(y-b.cy) <= b.h/2.0+8.0
	}

	type domainPair struct {
		a, b CynefinDomainName
	}
	var edgesSVG strings.Builder
	seen := make(map[domainPair]int)
	lineColor := ctx.Theme.Line()
	edgeLabelAttrs := fmt.Sprintf(` class="pele-edge-label" font-size="%s"`, Num(small))
	trim := MarkerTrim("arrow_point")

	for _, tr := range m.Transitions {
		if tr.From == tr.To {
			continue
		}
		from := blockOf(tr.From)
		to := blockOf(tr.To)
		pair := domainPair{tr.From, tr.To}
		if tr.From.String() >= tr.To.String() {
			pair = domainPair{tr.To, tr.From}
		}
		repeat := seen[pair]
		seen[pair] = repeat + 1

		dx := to.cx - from.cx
		dy := to.cy - from.cy
		rawLen := math.Hypot(dx, dy)
		length := rawLen
		if length == 0 {
			length = 1.0
		}
		mx := (from.cx + to.cx) / 2.0
		my := (from.cy + to.cy) / 2.0
		outward := 1.0
		if -dy*(mx-cx)+dx*(my-cy) < 0 {
			outward = -1.0
		}
		nx := (-dy / length) * outward
		ny := (dx / length) * outward
		diagonal := from.name != CynefinConfusion && to.name != CynefinConfusion && math.Abs(dx) > 1.0 && math.Abs(dy) > 1.0
		bow := length * 0.15
		if diagonal {
			bow = 2.0 * (math.Hypot(rx*nx, ry*ny) + 16.0)
		}
		bow += float64(repeat) * 56.0
		px := mx + nx*bow
		py := my + ny*bow
		point := func(t float64) (float64, float64) {
			u := 1.0 - t
			return u*u*from.cx + 2.0*u*t*px + t*t*to.cx, u*u*from.cy + 2.0*u*t*py + t*t*to.cy
		}
		crossing := func(b *cynBlock, lo, hi float64, leaving bool) float64 {
			for range 16 {
				mid := (lo + hi) / 2.0
				ptx, pty := point(mid)
				if inside(b, ptx, pty) == leaving {
					lo = mid
				} else {
					hi = mid
				}
			}
			return (lo + hi) / 2.0
		}

		const steps = 48
		step := 1
		for step <= steps {
			ptx, pty := point(float64(step) / float64(steps))
			if !inside(from, ptx, pty) {
				break
			}
			step++
		}
		if step > steps {
			continue
		}
		t0 := crossing(from, float64(step-1)/float64(steps), float64(step)/float64(steps), true)
		for step <= steps {
			ptx, pty := point(float64(step) / float64(steps))
			if inside(to, ptx, pty) {
				break
			}
			step++
		}
		t1 := 1.0
		if step <= steps {
			t1 = crossing(to, float64(step-1)/float64(steps), float64(step)/float64(steps), false)
		}

		sx, sy := point(t0)
		ex, ey := point(t1)
		blossom := func(a, b, c float64) float64 {
			return (1.0-t0)*(1.0-t1)*a + ((1.0-t0)*t1+t0*(1.0-t1))*b + t0*t1*c
		}
		qx := blossom(from.cx, px, to.cx)
		qy := blossom(from.cy, py, to.cy)
		rawEL := math.Hypot(ex-qx, ey-qy)
		el := rawEL
		if el == 0 {
			el = 1.0
		}
		ux := (ex - qx) / el
		uy := (ey - qy) / el
		head := Marker("arrow_point", ex, ey, ux, uy, lineColor, "")
		ex -= ux * trim
		ey -= uy * trim

		textSVG := ""
		if tr.Label != "" {
			lbl := LayoutLabel(tr.Label, false, ctx.Measurer, small, cynItemMaxWidth, TextStyleNone, ctx.Icons, nil)
			lx, ly := point((t0 + t1) / 2.0)
			away := (math.Abs(nx)*lbl.Width)/2.0 + (math.Abs(ny)*lbl.Height)/2.0 + 6.0
			half := lbl.Width/2.0 + 4.0
			tx := math.Min(math.Max(right-half, x0+half), math.Max(x0+half, lx+nx*away))
			textSVG = LabelSVG(&lbl, tx, ly+ny*away, edgeLabelAttrs, ctx.Theme, ctx.Icons)
		}

		edgesSVG.WriteString(fmt.Sprintf(
			`<g class="pele-edge" data-id="%s-%s"><path d="M%s,%sQ%s,%s %s,%s" fill="none" stroke="%s"/>%s%s</g>`,
			tr.From.String(), tr.To.String(),
			Num(sx), Num(sy), Num(qx), Num(qy), Num(ex), Num(ey),
			lineColor, head, textSVG,
		))
	}

	totalWidth := math.Ceil(math.Max(width, title.Width) + 2.0*pad)
	totalHeight := math.Ceil(height + titleHeight + 2.0*pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, x0+width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	content.WriteString(fmt.Sprintf(`<g class="pele-cynefin-regions">%s</g>`, fills.String()))
	content.WriteString(boundaries)
	content.WriteString(ellipse)
	content.WriteString(domainsSVG.String())
	PushGroup(&content, "pele-edges", edgesSVG.String())

	return ctx.FinishPlain("cynefin", totalWidth, totalHeight, size, Accessible{
		AccTitle: m.AccTitle,
		AccDescr: m.AccDescr,
	}, content.String()), nil
}

func registerDiag_cynefin() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramCynefin,
		Section: "cynefin",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			ast, err := parseCynefin(src, ctx.Origin)
			if err != nil {
				return nil, err
			}
			return buildCynefin(ast, ctx.Title), nil
		},
	})
}

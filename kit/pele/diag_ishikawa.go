package pele

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

type IshikawaNode struct {
	Text     string
	Children []*IshikawaNode
}

type IshikawaModel struct {
	Title string
	Root  *IshikawaNode
}

func (m *IshikawaModel) DiagramType() DiagramType { return DiagramIshikawa }

// --- Lexer & Parser ---

type ishiTok uint8

const (
	ishiTokEnd ishiTok = iota
	ishiTokEof
	ishiTokSpaceline
	ishiTokNl
	ishiTokIshikawa
	ishiTokSpacelist
	ishiTokText
)

func ishiTokName(t ishiTok) string {
	switch t {
	case ishiTokEnd:
		return "$end"
	case ishiTokEof:
		return "EOF"
	case ishiTokSpaceline:
		return "SPACELINE"
	case ishiTokNl:
		return "NL"
	case ishiTokIshikawa:
		return "ISHIKAWA"
	case ishiTokSpacelist:
		return "SPACELIST"
	case ishiTokText:
		return "TEXT"
	default:
		return ""
	}
}

type ishiTokens struct {
	types  []ishiTok
	starts []int
	ends   []int
}

func ishiKeywordLen(src string, at int) int {
	const word = "ishikawa-beta"
	n := len(src)
	k := 0
	for k < 13 && at+k < n {
		c := src[at+k]
		w := word[k]
		if c != w && !(c >= 'A' && c <= 'Z' && c+32 == w) {
			break
		}
		k++
	}
	if k == 13 && (at+13 >= n || !IsWord(rune(src[at+13]))) {
		return 13
	}
	if k >= 8 && (at+8 >= n || !IsWord(rune(src[at+8]))) {
		return 8
	}
	return 0
}

func tokenizeIshikawa(src string) ishiTokens {
	var types []ishiTok
	var starts, ends []int
	n := len(src)
	i := 0
	for i < n {
		j := i
		lastBreak := -1
		for j < n {
			ch, sz := utf8.DecodeRuneInString(src[j:])
			if !IsSpace(ch) {
				break
			}
			if ch == '\n' {
				lastBreak = j
			}
			j += sz
		}
		var tok ishiTok
		var end int
		if j+1 < n && src[j] == '%' && src[j+1] == '%' {
			e := j + 2
			for e < n {
				ch, sz := utf8.DecodeRuneInString(src[e:])
				if IsLineEnd(ch) {
					break
				}
				e += sz
			}
			tok = ishiTokSpaceline
			end = e
		} else if j == i {
			if kwLen := ishiKeywordLen(src, i); kwLen > 0 {
				tok = ishiTokIshikawa
				end = i + kwLen
			} else {
				rel := strings.IndexByte(src[i:], '\n')
				if rel < 0 {
					end = n
				} else {
					end = i + rel
				}
				tok = ishiTokText
			}
		} else if lastBreak >= 0 {
			if lastBreak > i {
				tok = ishiTokSpaceline
				end = lastBreak + 1
			} else {
				tok = ishiTokNl
				end = i + 1
			}
		} else {
			tok = ishiTokSpacelist
			end = j
		}
		types = append(types, tok)
		starts = append(starts, i)
		ends = append(ends, end)
		i = end
	}
	types = append(types, ishiTokEof, ishiTokEnd)
	starts = append(starts, n, n)
	ends = append(ends, n, n)
	return ishiTokens{types: types, starts: starts, ends: ends}
}

type ishiStackEntry struct {
	level int
	node  *IshikawaNode
}

type ishiDb struct {
	title     string
	stack     []ishiStackEntry
	baseLevel int
	hasBase   bool
}

func (db *ishiDb) addNode(rawLevel int, text string) {
	node := &IshikawaNode{Text: text}
	if len(db.stack) == 0 {
		db.stack = append(db.stack, ishiStackEntry{level: 0, node: node})
		return
	}
	if !db.hasBase {
		db.baseLevel = rawLevel
		db.hasBase = true
	}
	level := rawLevel - db.baseLevel + 1
	if level < 1 {
		level = 1
	}
	for len(db.stack) > 1 && db.stack[len(db.stack)-1].level >= level {
		finished := db.stack[len(db.stack)-1].node
		db.stack = db.stack[:len(db.stack)-1]
		parent := db.stack[len(db.stack)-1].node
		parent.Children = append(parent.Children, finished)
	}
	db.stack = append(db.stack, ishiStackEntry{level: level, node: node})
}

func (db *ishiDb) finish() *IshikawaModel {
	for len(db.stack) > 1 {
		finished := db.stack[len(db.stack)-1].node
		db.stack = db.stack[:len(db.stack)-1]
		parent := db.stack[len(db.stack)-1].node
		parent.Children = append(parent.Children, finished)
	}
	var root *IshikawaNode
	if len(db.stack) > 0 {
		root = db.stack[0].node
	}
	return &IshikawaModel{
		Title: db.title,
		Root:  root,
	}
}

const ishiStop = "'SPACELINE', 'NL', 'EOF'"

func parseIshikawa(src string, db *ishiDb, origin *SourceMap) *PeleError {
	tokens := tokenizeIshikawa(src)
	types := tokens.types
	starts := tokens.starts
	ends := tokens.ends
	i := 0

	fail := func(idx int, expected string) *PeleError {
		return SyntaxError(
			DiagramIshikawa, src, starts[idx],
			fmt.Sprintf("Expecting %s, got '%s'", expected, ishiTokName(types[idx])),
			false, origin,
		)
	}

	if types[i] == ishiTokSpaceline {
		i++
		for types[i] == ishiTokSpaceline || types[i] == ishiTokNl {
			i++
		}
		if types[i] != ishiTokIshikawa {
			return fail(i, "'SPACELINE', 'NL', 'ISHIKAWA'")
		}
	} else if types[i] != ishiTokIshikawa {
		return fail(i, "'SPACELINE', 'ISHIKAWA'")
	}
	i++
	if types[i] == ishiTokNl {
		i++
	}

	for {
		tok := types[i]
		if tok == ishiTokText || (tok == ishiTokSpacelist && types[i+1] == ishiTokText) {
			textIdx := i
			if tok != ishiTokText {
				textIdx = i + 1
			}
			i = textIdx + 1
			if types[i] != ishiTokSpaceline && types[i] != ishiTokNl && types[i] != ishiTokEof {
				return fail(i, ishiStop)
			}
			indent := 0
			if tok != ishiTokText {
				indent = utf8.RuneCountInString(src[starts[textIdx-1]:ends[textIdx-1]])
			}
			db.addNode(indent, strings.TrimSpace(src[starts[textIdx]:ends[textIdx]]))
		} else if tok == ishiTokSpaceline || tok == ishiTokSpacelist {
			i++
			if types[i] != ishiTokSpaceline && types[i] != ishiTokNl && types[i] != ishiTokEof {
				exp := ishiStop
				if tok == ishiTokSpacelist {
					exp = "'SPACELINE', 'NL', 'EOF', 'TEXT'"
				}
				return fail(i, exp)
			}
		} else {
			return fail(i, "'SPACELINE', 'SPACELIST', 'TEXT'")
		}
		i++
		for types[i] == ishiTokNl || types[i] == ishiTokEof {
			i++
		}
		if types[i] == ishiTokEnd {
			return nil
		}
	}
}

// --- Renderer ---

const (
	ishiSlant    = 0.5
	ishiFirstRow = 14.0
	ishiRowGap   = 6.0
	ishiBoneEnd  = 8.0
	ishiTwigStep = 22.0
	ishiStub     = 18.0
	ishiTextGap  = 5.0
	ishiPairGap  = 26.0
	ishiHeadGap  = 34.0
	ishiTail     = 28.0
	ishiBoxPadX  = 10.0
	ishiBoxPadY  = 5.0
)

type ishiBone struct {
	label   Label
	depth   int
	parent  int // -1 if none
	slot    int
	kids    int
	rise    float64
	at      float64
	textEnd float64
}

type ishiCategory struct {
	node  *IshikawaNode
	label Label
	boxW  float64
	boxH  float64
	bones []ishiBone
	rise  float64
	reach float64
}

type ishiFrame struct {
	node   *IshikawaNode
	depth  int
	parent int
	slot   int
	bone   int // -1 if none
}

func ishiArrange(node *IshikawaNode, up bool, measurer TextMeasurer, size, small float64, ctx *RenderContext) ishiCategory {
	label := LayoutLabel(node.Text, false, measurer, size, 180.0, TextStyleNone, ctx.Icons, nil)
	lineHeight := math.Round(small * 1.5)
	var bones []ishiBone
	var rows []int
	var stack []ishiFrame

	push := func(children []*IshikawaNode, depth, parent int) {
		n := len(children)
		for slot := n - 1; slot >= 0; slot-- {
			idx := slot
			if up {
				idx = n - 1 - slot
			}
			stack = append(stack, ishiFrame{
				node:   children[idx],
				depth:  depth,
				parent: parent,
				slot:   slot,
				bone:   -1,
			})
		}
	}
	push(node.Children, 2, -1)

	for len(stack) > 0 {
		frame := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if frame.bone >= 0 {
			rows = append(rows, frame.bone)
			continue
		}
		index := len(bones)
		bones = append(bones, ishiBone{
			label:  LayoutLabel(frame.node.Text, false, measurer, small, 200.0, TextStyleNone, ctx.Icons, nil),
			depth:  frame.depth,
			parent: frame.parent,
			slot:   frame.slot,
			kids:   len(frame.node.Children),
		})
		children := frame.node.Children
		depth := frame.depth
		if depth%2 == 0 {
			rows = append(rows, index)
		} else {
			frame.bone = index
			stack = append(stack, frame)
		}
		push(children, depth+1, index)
	}

	rise := ishiFirstRow
	for _, index := range rows {
		h := math.Max(bones[index].label.Height, lineHeight) + ishiRowGap
		bones[index].rise = rise + h/2.0
		rise += h
	}

	boxW := label.Width + 2.0*ishiBoxPadX
	reach := boxW / 2.0
	for idx := range bones {
		depth := bones[idx].depth
		parentIdx := bones[idx].parent
		slot := bones[idx].slot
		kids := bones[idx].kids
		var at, textEnd float64
		if depth%2 == 0 {
			if parentIdx >= 0 {
				at = bones[parentIdx].at
			}
			span := ishiStub
			if kids > 0 {
				span = float64(kids+1) * ishiTwigStep
			}
			textEnd = at - span - ishiTextGap
		} else {
			p := &bones[parentIdx]
			at = p.at - float64(p.kids-slot)*ishiTwigStep
			textEnd = at - ishiTextGap
		}
		bones[idx].at = at
		bones[idx].textEnd = textEnd
		if bones[idx].label.Width-textEnd > reach {
			reach = bones[idx].label.Width - textEnd
		}
	}

	return ishiCategory{
		node:  node,
		label: label,
		boxW:  boxW,
		boxH:  label.Height + 2.0*ishiBoxPadY,
		bones: bones,
		rise:  rise + ishiBoneEnd,
		reach: reach,
	}
}

func (m *IshikawaModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return TurnToFit(ctx.Options, func(down bool) Rendered {
		if down {
			return m.drawVertical(ctx)
		}
		return m.drawFishbone(ctx)
	}), nil
}

func (m *IshikawaModel) drawFishbone(ctx *RenderContext) Rendered {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	small := math.Round(size * 0.875)
	pad := spOptFloat(ctx.Options.Padding, 8.0)
	length := math.Hypot(ishiSlant, 1.0)

	title := LayoutLabel(m.Title, false, ctx.Measurer, size, 4000.0, TextStyleBold, ctx.Icons, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}

	body := ""
	minX, maxX, minY, maxY := 0.0, 0.0, 0.0, 0.0

	if m.Root != nil {
		root := m.Root
		head := LayoutLabel(root.Text, false, ctx.Measurer, size, 200.0, TextStyleBold, ctx.Icons, nil)
		headH := math.Max(head.Height+24.0, 48.0)
		headW := head.Width + 24.0 + headH/2.0

		categories := make([]ishiCategory, len(root.Children))
		for i, node := range root.Children {
			cat := ishiArrange(node, i%2 == 0, ctx.Measurer, size, small, ctx)
			if headH/2.0+14.0 > cat.rise {
				cat.rise = headH/2.0 + 14.0
			}
			categories[i] = cat
		}

		xs := make([]float64, 0, len(categories)+1)
		x := -ishiHeadGap
		for i := 0; i < len(categories); i += 2 {
			if i > 0 {
				room := 0.0
				for side := 0; side < 2; side++ {
					if i-2+side < len(categories) {
						before := &categories[i-2+side]
						nextHalf := 0.0
						if i+side < len(categories) {
							nextHalf = categories[i+side].boxW / 2.0
						}
						if before.reach+nextHalf > room {
							room = before.reach + nextHalf
						}
					}
				}
				x -= room + ishiPairGap
			}
			xs = append(xs, x, x)
		}
		tail := -ishiHeadGap
		if len(categories) > 0 {
			tail = x - ishiTail
		}

		maxX = headW
		minX = tail
		minY = -headH / 2.0
		maxY = headH / 2.0

		rounded := ctx.Theme.RoundedStandalone()
		lineColor := ctx.Theme.Line()
		mutedAttr := fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted())

		var groups strings.Builder
		for idx := range categories {
			cat := &categories[idx]
			sign := 1.0
			if idx%2 == 0 {
				sign = -1.0
			}
			ax := xs[idx]
			px := func(at, rise float64) float64 { return ax + at - rise*ishiSlant }
			endX := px(0.0, cat.rise)
			endY := sign * cat.rise
			trim := EdgeArrow - 1.0
			var d strings.Builder
			d.WriteString(fmt.Sprintf("M%s,%sL%s,%s",
				Num(ax-(ishiSlant/length)*trim), Num((sign*trim)/length), Num(endX), Num(endY)))
			var texts strings.Builder
			for bi := range cat.bones {
				bone := &cat.bones[bi]
				y := sign * bone.rise
				if bone.depth%2 == 0 {
					d.WriteString(fmt.Sprintf("M%s,%sH%s",
						Num(px(bone.at, bone.rise)), Num(y), Num(px(bone.textEnd+ishiTextGap, bone.rise))))
				} else {
					from := cat.bones[bone.parent].rise
					d.WriteString(fmt.Sprintf("M%s,%sL%s,%s",
						Num(px(bone.at, from)), Num(sign*from), Num(px(bone.at, bone.rise)), Num(y)))
				}
				right := px(bone.textEnd, bone.rise)
				attr := ""
				if bone.depth > 2 {
					attr = mutedAttr
				}
				texts.WriteString(LabelSVG(&bone.label, right-bone.label.Width/2.0, y, attr, ctx.Theme, ctx.Icons))
				if right-bone.label.Width < minX {
					minX = right - bone.label.Width
				}
			}
			boxY := endY + sign*(cat.boxH/2.0)
			minX = math.Min(minX, endX-cat.boxW/2.0)
			maxX = math.Max(maxX, endX+cat.boxW/2.0)
			minY = math.Min(minY, boxY-cat.boxH/2.0)
			maxY = math.Max(maxY, boxY+cat.boxH/2.0)

			groups.WriteString(fmt.Sprintf(
				`<g class="pele-ishikawa-category" data-id="%s"><path class="pele-ishikawa-bones" d="%s" fill="none" stroke="%s"/>%s<rect %s fill="%s" stroke="%s"%s/>%s`,
				EscText(cat.node.Text), d.String(), lineColor,
				Marker("arrow_point", ax, 0.0, ishiSlant/length, -sign/length, lineColor, ""),
				RectBox(endX-cat.boxW/2.0, boxY-cat.boxH/2.0, cat.boxW, cat.boxH),
				ctx.Theme.Surface(), ctx.Theme.Border(), rounded,
				LabelSVG(&cat.label, endX, boxY, ` class="pele-label"`, ctx.Theme, ctx.Icons),
			))
			if texts.Len() > 0 {
				groups.WriteString(fmt.Sprintf(`<g class="pele-ishikawa-causes" font-size="%s">%s</g>`, Num(small), texts.String()))
			}
			groups.WriteString("</g>")
		}

		r := headH / 2.0
		headAttrs := fmt.Sprintf(` class="pele-label" font-weight="%s"`, ctx.Theme.HeadingWeight())
		body = fmt.Sprintf(
			`<path class="pele-ishikawa-spine" d="M%s,0H%s" fill="none" stroke="%s"/>%s%s<g class="pele-ishikawa-head" data-id="%s"><path d="M0,%sH%sA%s,%s 0 0 1 %s,%sH0Z" fill="%s" stroke="%s" stroke-linejoin="round"/>%s</g>`,
			Num(tail), Num(-(EdgeArrow - 1.0)), lineColor,
			Marker("arrow_point", 0.0, 0.0, 1.0, 0.0, lineColor, ""),
			groups.String(), EscText(root.Text),
			Num(-r), Num(headW-r), Num(r), Num(r), Num(headW-r), Num(r),
			ctx.Theme.Surface(), ctx.Theme.Border(),
			LabelSVG(&head, 12.0+head.Width/2.0, 0.0, headAttrs, ctx.Theme, ctx.Icons),
		)
	}

	inner := math.Max(maxX-minX, title.Width)
	width := math.Ceil(inner + 2.0*pad)
	height := math.Ceil(maxY - minY + titleHeight + 2.0*pad)
	ox := pad + (inner-(maxX-minX))/2.0 - minX
	oy := pad + titleHeight - minY

	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	if body != "" {
		content.WriteString(fmt.Sprintf(`<g transform="translate(%s,%s)">%s</g>`, Num(ox), Num(oy), body))
	}
	return ctx.FinishPlain("ishikawa", width, height, size, Accessible{}, content.String())
}

func (m *IshikawaModel) drawVertical(ctx *RenderContext) Rendered {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	small := math.Round(size * 0.875)
	pad := spOptFloat(ctx.Options.Padding, 8.0)
	room := math.Max(140.0, spOptFloat(ctx.Options.MaxWidth, 320.0)-2.0*pad)
	title := LayoutLabel(m.Title, false, ctx.Measurer, size, TitleRoom(ctx.Options), TextStyleBold, ctx.Icons, nil)

	type entry struct {
		node       *IshikawaNode
		depth      int
		parent     int
		x, y, w, h float64
	}
	type pending struct {
		node   *IshikawaNode
		depth  int
		parent int
	}

	var order []entry
	var stack []pending
	if m.Root != nil {
		stack = append(stack, pending{m.Root, 0, -1})
	}
	maxDepth := 0
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		idx := len(order)
		order = append(order, entry{node: cur.node, depth: cur.depth, parent: cur.parent})
		if cur.depth > maxDepth {
			maxDepth = cur.depth
		}
		for i := len(cur.node.Children) - 1; i >= 0; i-- {
			stack = append(stack, pending{cur.node.Children[i], cur.depth + 1, idx})
		}
	}

	denom := maxDepth
	if denom < 1 {
		denom = 1
	}
	indent := math.Min(20.0, math.Max(2.0, (room-120.0)/float64(denom)))
	y := pad
	if title.Height > 0 {
		y += title.Height + 12.0
	}
	width := title.Width
	var nodesSVG, edgesSVG strings.Builder

	for idx := range order {
		depth := order[idx].depth
		x := pad + float64(depth)*indent
		labelRoom := math.Max(60.0, room-float64(depth)*indent-20.0)
		fs := small
		st := TextStyleNone
		if depth < 2 {
			fs = size
			st = TextStyleBold
		}
		rawLbl := LayoutLabel(order[idx].node.Text, false, ctx.Measurer, fs, labelRoom, st, ctx.Icons, nil)
		lbl := BreakLabel(rawLbl, ctx.Measurer, labelRoom)
		w := lbl.Width + 20.0
		h := lbl.Height + 12.0
		order[idx].x = x
		order[idx].y = y
		order[idx].w = w
		order[idx].h = h
		curY := y
		y += h + 12.0
		if x-pad+w > width {
			width = x - pad + w
		}

		cls := "pele-ishikawa-cause"
		if depth == 0 {
			cls = "pele-ishikawa-head"
		} else if depth == 1 {
			cls = "pele-ishikawa-category"
		}
		nodesSVG.WriteString(fmt.Sprintf(`<g class="pele-node %s" data-id="%s">`, cls, EscText(order[idx].node.Text)))
		if depth < 2 {
			rx := 4
			if depth == 0 {
				rx = 12
			}
			nodesSVG.WriteString(fmt.Sprintf(
				`<rect %s rx="%d" fill="%s" stroke="%s"/>`,
				RectBox(x, curY, w, h), rx, ctx.Theme.Surface(), ctx.Theme.Border(),
			))
		}
		var lblAttrs strings.Builder
		lblAttrs.WriteString(` class="pele-label"`)
		if depth < 2 {
			lblAttrs.WriteString(fmt.Sprintf(` font-weight="%s"`, ctx.Theme.HeadingWeight()))
		}
		if depth > 1 {
			lblAttrs.WriteString(fmt.Sprintf(` font-size="%s"`, Num(small)))
		}
		nodesSVG.WriteString(LabelSVG(&lbl, x+w/2.0, curY+h/2.0, lblAttrs.String(), ctx.Theme, ctx.Icons))
		nodesSVG.WriteString("</g>")

		if order[idx].parent >= 0 {
			p := &order[order[idx].parent]
			gx := p.x + indent/2.0
			edgesSVG.WriteString(fmt.Sprintf(
				`<path class="pele-edge" d="M%s,%sV%sH%s" fill="none" stroke="%s"/>`,
				Num(gx), Num(p.y+p.h), Num(curY+h/2.0), Num(x), ctx.Theme.Border(),
			))
		}
	}

	totalWidth := math.Ceil(width + 2.0*pad)
	totalHeight := math.Ceil(math.Max(pad+title.Height, y-12.0) + pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	content := LabelSVG(&title, totalWidth/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons) +
		edgesSVG.String() + nodesSVG.String()
	return ctx.FinishPlain("ishikawa", totalWidth, totalHeight, size, Accessible{}, content)
}

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramIshikawa,
		Section: "ishikawa",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			db := &ishiDb{title: ctx.Title}
			if err := parseIshikawa(src, db, ctx.Origin); err != nil {
				return nil, err
			}
			return db.finish(), nil
		},
	})
}

package pele

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"
)

func registerDiag_mindmap() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramMindmap,
		Section: "mindmap",
		Math:    true,
		ParseFn: parseMindmapModel,
	})
}

type MindmapNodeShape uint8

const (
	MindmapShapeDefault MindmapNodeShape = iota
	MindmapShapeRoundedRect
	MindmapShapeRect
	MindmapShapeCircle
	MindmapShapeCloud
	MindmapShapeBang
	MindmapShapeHexagon
)

type MindmapNode struct {
	ID         int
	NodeID     string
	Level      int
	Descr      string
	Shape      MindmapNodeShape
	Children   []int
	IsRoot     bool
	HasSection bool
	Section    int
	Class      string
	Icon       string
}

type MindmapModel struct {
	Title string
	Nodes []MindmapNode
}

func (m *MindmapModel) DiagramType() DiagramType { return DiagramMindmap }

func (m *MindmapModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderMindmap(m, ctx), nil
}

func mindmapGetShapeType(start, end string) MindmapNodeShape {
	switch start {
	case "[":
		return MindmapShapeRect
	case "(":
		if end == ")" {
			return MindmapShapeRoundedRect
		}
		return MindmapShapeCloud
	case "((":
		return MindmapShapeCircle
	case ")":
		return MindmapShapeCloud
	case "))":
		return MindmapShapeBang
	case "{{":
		return MindmapShapeHexagon
	default:
		return MindmapShapeDefault
	}
}

type mmTokKind uint8

const (
	mmTokEnd mmTokKind = iota
	mmTokError
	mmTokSpaceline
	mmTokNL
	mmTokEOF
	mmTokKeyword
	mmTokSpacelist
	mmTokIcon
	mmTokClass
	mmTokNodeDStart
	mmTokNodeID
	mmTokNodeDescr
	mmTokNodeDEnd
	mmTokShapeData
)

func mmTokName(k mmTokKind) string {
	switch k {
	case mmTokEnd:
		return "1"
	case mmTokError:
		return "INVALID"
	case mmTokSpaceline:
		return "SPACELINE"
	case mmTokNL:
		return "NL"
	case mmTokEOF:
		return "EOF"
	case mmTokKeyword:
		return "MINDMAP"
	case mmTokSpacelist:
		return "SPACELIST"
	case mmTokIcon:
		return "ICON"
	case mmTokClass:
		return "CLASS"
	case mmTokNodeDStart:
		return "NODE_DSTART"
	case mmTokNodeID:
		return "NODE_ID"
	case mmTokNodeDescr:
		return "NODE_DESCR"
	case mmTokNodeDEnd:
		return "NODE_DEND"
	case mmTokShapeData:
		return "SHAPE_DATA"
	default:
		return "INVALID"
	}
}

type mmLexState uint8

const (
	mmStateInitial mmLexState = iota
	mmStateClass
	mmStateIcon
	mmStateNode
	mmStateNStr
	mmStateNStr2
)

type mmToken struct {
	kind  mmTokKind
	text  string
	start int
}

func mmLetters(src string, p int, word string) bool {
	if p+len(word) > len(src) {
		return false
	}
	for k := 0; k < len(word); k++ {
		if (src[p+k] | 32) != word[k] {
			return false
		}
	}
	return true
}

func mmScanSpace(src string, from int) int {
	p := from
	for p < len(src) {
		r, sz := utf8.DecodeRuneInString(src[p:])
		if !IsSpace(r) {
			break
		}
		p += sz
	}
	return p
}

func mmScanLine(src string, from int) (int, bool) {
	p := from
	for p < len(src) {
		r, sz := utf8.DecodeRuneInString(src[p:])
		if IsLineEnd(r) {
			break
		}
		p += sz
	}
	return p, p > from
}

func mmScanID(src string, from int) (int, bool) {
	p := from
	for p < len(src) {
		b := src[p]
		if b == '(' || b == '[' || b == '\n' || b == ')' || b == '{' || b == '}' {
			break
		}
		p++
	}
	return p, p > from
}

func mmScanDescr(src string, from int) (int, bool) {
	p := from
	for p < len(src) {
		b := src[p]
		if b == ')' || b == ']' || b == '(' || b == '}' {
			break
		}
		p++
	}
	return p, p > from
}

func mmScanMD(src string, from int) (int, bool) {
	p := from
	for p < len(src) {
		b := src[p]
		if b == '`' || b == '"' {
			break
		}
		p++
	}
	return p, p > from
}

func tokenizeMindmap(src string) []mmToken {
	n := len(src)
	var out []mmToken
	state := mmStateInitial
	p := 0
	nextBreak := -1

	put := func(k mmTokKind, text string, start int) {
		out = append(out, mmToken{kind: k, text: text, start: start})
	}

	for p < n {
		c := src[p]
		var d byte
		if p+1 < n {
			d = src[p+1]
		}
		switch state {
		case mmStateInitial:
			w := p
			if c <= 32 || c >= 128 {
				w = mmScanSpace(src, p)
			}
			if w+1 < n && src[w] == '%' && src[w+1] == '%' {
				end, ok := mmScanLine(src, w)
				if !ok {
					end = w
				}
				put(mmTokSpaceline, src[p:end], p)
				p = end
				state = mmStateInitial
			} else if w > p {
				nb := nextBreak
				if nb < p {
					if rel := strings.IndexByte(src[p:], '\n'); rel >= 0 {
						nb = p + rel
					} else {
						nb = n
					}
					nextBreak = nb
				}
				if nb >= w {
					put(mmTokSpacelist, src[p:w], p)
					p = w
				} else if rel := strings.LastIndexByte(src[p:w], '\n'); rel > 0 {
					end := p + rel + 1
					put(mmTokSpaceline, src[p:end], p)
					p = end
				} else {
					put(mmTokNL, src[p:p+1], p)
					p++
				}
				state = mmStateInitial
			} else if mmLetters(src, p, "mindmap") && (p+7 >= n || !IsWord(rune(src[p+7]))) {
				end := p + 7
				put(mmTokKeyword, src[p:end], p)
				p = end
				state = mmStateInitial
			} else if c == ':' && d == ':' && p+2 < n && src[p+2] == ':' {
				p += 3
				state = mmStateClass
			} else if c == ':' && d == ':' && mmLetters(src, p+2, "icon") && p+6 < n && src[p+6] == '(' {
				p += 7
				state = mmStateIcon
			} else if (c == '-' && d == ')') || (c == '(' && (d == '-' || d == '(')) || ((c == ')' || c == '{') && d == c) {
				end := p + 2
				put(mmTokNodeDStart, src[p:end], p)
				p = end
				state = mmStateNode
			} else if c == ')' || c == '(' || c == '[' {
				end := p + 1
				put(mmTokNodeDStart, src[p:end], p)
				p = end
				state = mmStateNode
			} else if end, ok := mmScanID(src, p); ok {
				put(mmTokNodeID, src[p:end], p)
				p = end
				state = mmStateInitial
			} else {
				goto done
			}
		case mmStateNode:
			if c == '"' {
				if d == '`' {
					state = mmStateNStr2
					p += 2
				} else {
					state = mmStateNStr
					p++
				}
			} else if c == ')' || c == '(' {
				l := 1
				if d == c || (c == '(' && d == '-') {
					l = 2
				}
				end := p + l
				put(mmTokNodeDEnd, src[p:end], p)
				p = end
				state = mmStateInitial
			} else if c == ']' {
				end := p + 1
				put(mmTokNodeDEnd, src[p:end], p)
				p = end
				state = mmStateInitial
			} else if (c == '}' && d == '}') || (c == '-' && d == ')') {
				end := p + 2
				put(mmTokNodeDEnd, src[p:end], p)
				p = end
				state = mmStateInitial
			} else {
				var end int
				if c == '}' {
					var ok bool
					end, ok = mmScanLine(src, p)
					if !ok {
						end = p
					}
				} else {
					var ok bool
					end, ok = mmScanDescr(src, p)
					if !ok {
						end = p
					}
				}
				put(mmTokNodeDescr, src[p:end], p)
				p = end
				state = mmStateNode
			}
		case mmStateNStr:
			if c == '"' {
				p++
				state = mmStateNode
			} else {
				end := n
				if rel := strings.IndexByte(src[p:], '"'); rel >= 0 {
					end = p + rel
				}
				put(mmTokNodeDescr, src[p:end], p)
				p = end
				state = mmStateNStr
			}
		case mmStateNStr2:
			if c == '`' && d == '"' {
				p += 2
				state = mmStateNode
			} else if end, ok := mmScanMD(src, p); ok {
				put(mmTokNodeDescr, src[p:end], p)
				p = end
				state = mmStateNStr2
			} else {
				goto done
			}
		case mmStateClass:
			if end, ok := mmScanLine(src, p); ok {
				put(mmTokClass, src[p:end], p)
				p = end
				state = mmStateInitial
			} else if c == '\n' {
				p++
				state = mmStateInitial
			} else {
				goto done
			}
		case mmStateIcon:
			if c == ')' {
				p++
				state = mmStateInitial
			} else {
				end := n
				if rel := strings.IndexByte(src[p:], ')'); rel >= 0 {
					end = p + rel
				}
				put(mmTokIcon, src[p:end], p)
				p = end
				state = mmStateIcon
			}
		}
	}
done:
	if p < n {
		put(mmTokError, "", p)
	} else {
		if state == mmStateInitial {
			put(mmTokEOF, "", n)
		}
		put(mmTokEnd, "", n)
	}
	return out
}

const (
	mmSectionsCount = 11
	mmStopExpected  = "'SPACELINE', 'NL', 'EOF'"
)

func mmIsStop(k mmTokKind) bool {
	return k == mmTokSpaceline || k == mmTokNL || k == mmTokEOF
}

func mmIsStart(k mmTokKind) bool {
	return k == mmTokSpaceline || k == mmTokSpacelist || k == mmTokIcon ||
		k == mmTokClass || k == mmTokNodeDStart || k == mmTokNodeID
}

func parseMindmapModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	tokens := tokenizeMindmap(src)
	model := &MindmapModel{Title: ctx.Title}
	baseLevel := 0
	var open []int

	addNode := func(rawLevel int, id, descr string, shape MindmapNodeShape) *PeleError {
		isRoot := len(model.Nodes) == 0
		if isRoot {
			baseLevel = rawLevel
		}
		level := rawLevel - baseLevel
		depth := len(open)
		for depth > 0 && model.Nodes[open[depth-1]].Level >= level {
			depth--
		}
		parentIdx := -1
		if depth > 0 {
			parentIdx = open[depth-1]
		}
		if parentIdx < 0 && !isRoot {
			return NewPeleError(
				fmt.Sprintf(`There can be only one root. No parent could be found for ("%s")`, descr),
				ErrorSemantic,
			).WithDiagramType(DiagramMindmap)
		}
		newID := len(model.Nodes)
		hasSec := false
		sec := 0
		if parentIdx >= 0 {
			p := &model.Nodes[parentIdx]
			if p.IsRoot {
				hasSec = true
				sec = len(p.Children) % mmSectionsCount
			} else if p.HasSection {
				hasSec = true
				sec = p.Section
			}
			p.Children = append(p.Children, newID)
		}
		model.Nodes = append(model.Nodes, MindmapNode{
			ID:         newID,
			NodeID:     id,
			Level:      level,
			Descr:      descr,
			Shape:      shape,
			IsRoot:     isRoot,
			HasSection: hasSec,
			Section:    sec,
		})
		open = append(open[:depth], newID)
		return nil
	}

	decorateNode := func(icon, class string) {
		if len(model.Nodes) == 0 {
			return
		}
		last := &model.Nodes[len(model.Nodes)-1]
		if icon != "" {
			last.Icon = icon
		}
		if class != "" {
			last.Class = class
		}
	}

	fail := func(idx int, expected string) *PeleError {
		t := tokens[idx].kind
		if t == mmTokError {
			return SyntaxError(DiagramMindmap, src, tokens[idx].start, "", true, ctx.Origin)
		}
		return SyntaxError(DiagramMindmap, src, tokens[idx].start,
			fmt.Sprintf("Expecting %s, got '%s'", expected, mmTokName(t)), false, ctx.Origin)
	}

	i := 0
	if tokens[i].kind == mmTokSpaceline {
		i++
		for tokens[i].kind == mmTokSpaceline || tokens[i].kind == mmTokNL {
			i++
		}
		if tokens[i].kind != mmTokKeyword {
			return nil, fail(i, "'SPACELINE', 'NL', 'MINDMAP'")
		}
	} else if tokens[i].kind != mmTokKeyword {
		return nil, fail(i, "'SPACELINE', 'MINDMAP'")
	}
	i++
	first := "'SPACELINE', 'NL', 'SPACELIST', 'ICON', 'CLASS', 'NODE_DSTART', 'NODE_ID'"
	if tokens[i].kind == mmTokNL {
		i++
		first = "'SPACELINE', 'SPACELIST', 'ICON', 'CLASS', 'NODE_DSTART', 'NODE_ID'"
	}

	for {
		t := tokens[i].kind
		level := 0
		indented := t == mmTokSpacelist
		if indented {
			level = utf8.RuneCountInString(tokens[i].text)
			i++
			t = tokens[i].kind
		}
		if t == mmTokNodeID || t == mmTokNodeDStart {
			hasID := false
			id := ""
			descr := ""
			nodeType := MindmapShapeDefault
			if t == mmTokNodeID {
				hasID = true
				id = tokens[i].text
				i++
			}
			if tokens[i].kind == mmTokNodeDStart {
				start := tokens[i].text
				i++
				if tokens[i].kind != mmTokNodeDescr {
					return nil, fail(i, "'NODE_DESCR'")
				}
				descr = tokens[i].text
				i++
				if tokens[i].kind != mmTokNodeDEnd {
					return nil, fail(i, "'NODE_DEND'")
				}
				end := tokens[i].text
				i++
				if !mmIsStop(tokens[i].kind) {
					return nil, fail(i, mmStopExpected)
				}
				nodeType = mindmapGetShapeType(start, end)
			} else {
				if !mmIsStop(tokens[i].kind) {
					return nil, fail(i, mmStopExpected+", 'NODE_DSTART'")
				}
				descr = id
			}
			if !hasID {
				id = descr
			}
			if err := addNode(level, id, descr, nodeType); err != nil {
				return nil, err
			}
		} else if t == mmTokIcon || t == mmTokClass {
			text := tokens[i].text
			i++
			if !mmIsStop(tokens[i].kind) {
				return nil, fail(i, mmStopExpected)
			}
			if t == mmTokIcon {
				decorateNode(text, "")
			} else {
				decorateNode("", text)
			}
		} else if indented {
			if !mmIsStop(t) {
				return nil, fail(i, mmStopExpected+", 'ICON', 'CLASS', 'NODE_DSTART', 'NODE_ID'")
			}
		} else if t == mmTokSpaceline {
			i++
			if !mmIsStop(tokens[i].kind) {
				return nil, fail(i, mmStopExpected)
			}
		} else {
			return nil, fail(i, first)
		}

		i++
		for tokens[i].kind == mmTokNL || tokens[i].kind == mmTokEOF {
			i++
		}
		if tokens[i].kind == mmTokEnd {
			return model, nil
		}
		if !mmIsStart(tokens[i].kind) {
			return nil, fail(i, mmStopExpected+", 'SPACELIST', 'ICON', 'CLASS', 'NODE_DSTART', 'NODE_ID'")
		}
	}
}

// --- Mindmap Rendering ---

const (
	mmGapX       = 36.0
	mmGapY       = 8.0
	mmGroupGap   = 18.0
	mmBranchGapX = 52.0
	mmBranchGapY = 28.0
	mmTextPad    = 6.0
	mmPillPad    = 12.0
	mmTint       = 0.22
	mmIconGap    = 6.0
	mmIndent     = 28.0
	mmStem       = 12.0
	mmBend       = 8.0
	mmRowGap     = 10.0
)

func mmShapeFor(ns MindmapNodeShape, isRoot bool) (ShapeKind, bool) {
	switch ns {
	case MindmapShapeDefault:
		if isRoot {
			return ShapeStadium, true
		}
		return ShapeRect, false
	case MindmapShapeRoundedRect:
		return ShapeRounded, true
	case MindmapShapeRect:
		return ShapeRect, true
	case MindmapShapeCircle:
		return ShapeCircle, true
	case MindmapShapeCloud:
		return ShapeCloud, true
	case MindmapShapeBang:
		return ShapeBang, true
	case MindmapShapeHexagon:
		return ShapeHex, true
	default:
		return ShapeRect, false
	}
}

func mmShapeClassName(sk ShapeKind) string {
	switch sk {
	case ShapeStadium:
		return "stadium"
	case ShapeRounded:
		return "rounded"
	case ShapeRect:
		return "rect"
	case ShapeCircle:
		return "circle"
	case ShapeCloud:
		return "cloud"
	case ShapeBang:
		return "bang"
	case ShapeHex:
		return "hex"
	default:
		return "rect"
	}
}

func mmLeftLabel(label *Label, left, cy float64, ctx *RenderContext) string {
	if len(label.Lines) < 2 {
		return LabelSVG(label, left+label.Width/2.0, cy, ` class="pele-label"`, ctx.Theme, ctx.Icons)
	}
	var out strings.Builder
	top := cy - label.Height/2.0
	for k := range label.Lines {
		single := label.SingleLine(k)
		out.WriteString(LabelSVG(&single, left+label.Widths[k]/2.0, top+label.LineMiddle(k), ` class="pele-label"`, ctx.Theme, ctx.Icons))
	}
	return out.String()
}

func renderMindmap(model *MindmapModel, ctx *RenderContext) Rendered {
	return TurnToFit(ctx.Options, func(down bool) Rendered {
		return drawMindmap(model, ctx, down)
	})
}

func drawMindmap(model *MindmapModel, ctx *RenderContext, down bool) Rendered {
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
	wrap := 200.0
	if ctx.Config != nil {
		if sec := ctx.Config.Section("mindmap"); sec != nil {
			if v, ok := getMapFloat(sec, "maxNodeWidth"); ok && !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0 {
				wrap = math.Min(v, 2000.0)
			}
		}
	}
	glyph := size * 1.25

	nodes := model.Nodes
	n := len(nodes)
	parent := make([]int, n)
	depth := make([]int, n)
	for i, node := range nodes {
		for _, childID := range node.Children {
			parent[childID] = i
			depth[childID] = depth[i] + 1
		}
	}

	room := math.Inf(1)
	if down && ctx.Options != nil && ctx.Options.MaxWidth != nil && *ctx.Options.MaxWidth > 0 {
		room = *ctx.Options.MaxWidth - 2.0*pad
	}

	labels := make([]Label, n)
	shapes := make([]ShapeKind, n)
	hasShape := make([]bool, n)
	w := make([]float64, n)
	h := make([]float64, n)
	dy := make([]float64, n)
	anchor := make([]float64, n)
	drawn := make([]bool, n)

	for i, node := range nodes {
		if node.Icon != "" && ctx.Icons != nil && ctx.Icons(node.Icon) != "" {
			drawn[i] = true
		}
		iconRoom := 0.0
		if drawn[i] {
			iconRoom = glyph + mmIconGap
		}
		fit := math.Min(wrap, math.Max(72.0, room-float64(depth[i])*mmIndent-2.0*mmTextPad-iconRoom))
		lbl := LayoutLabel(node.Descr, true, ctx.Measurer, size, fit, TextStyleNone, ctx.Icons, ctx.Math)
		tw := lbl.Width
		if drawn[i] {
			tw += glyph
			if lbl.Width > 0 {
				tw += mmIconGap
			}
		}
		th := math.Max(lbl.Height, math.Round(size*1.5))
		sk, ok := mmShapeFor(node.Shape, i == 0)
		if down && i == 0 && !(ok && (sk == ShapeRect || sk == ShapeRounded)) {
			sk = ShapeStadium
			ok = true
		}
		shapes[i] = sk
		hasShape[i] = ok
		if ok {
			s := CalcShapeSize(sk, tw, th)
			w[i] = s.W
			h[i] = s.H
			dy[i] = s.DY
			anchor[i] = s.H / 2.0
		} else {
			pill := len(node.Children) > 0
			padW := mmTextPad
			extraH := 0.0
			if pill {
				padW = mmPillPad
				extraH = 6.0
			}
			w[i] = tw + 2.0*padW
			h[i] = th + extraH
			anchor[i] = h[i] / 2.0
		}
		labels[i] = lbl
	}

	extent := make([]float64, n)
	rel := make([]float64, n)
	own := make([]float64, n)
	kids := make([]float64, n)

	stackChildren := func(list []int, from, to int, gap float64) (float64, float64) {
		yy := 0.0
		last := 0.0
		for k := from; k < to; k++ {
			c := list[k]
			rel[c] = yy
			grouped := len(nodes[c].Children) > 0 || (k+1 < to && len(nodes[list[k+1]].Children) > 0)
			if grouped {
				last = math.Max(gap, mmGroupGap)
			} else {
				last = gap
			}
			yy += extent[c] + last
		}
		stacked := yy - last
		a := list[from]
		b := list[to-1]
		mid := (rel[a] + own[a] + anchor[a] + rel[b] + own[b] + anchor[b]) / 2.0
		return stacked, mid
	}

	for i := n - 1; i >= 1; i-- {
		children := nodes[i].Children
		if len(children) == 0 {
			extent[i] = h[i]
			continue
		}
		stacked, mid := stackChildren(children, 0, len(children), mmGapY)
		top := mid - anchor[i]
		low := math.Min(top, 0.0)
		extent[i] = math.Max(stacked, top+h[i]) - low
		own[i] = top - low
		kids[i] = -low
	}

	x := make([]float64, n)
	y := make([]float64, n)
	band := make([]float64, n)
	side := make([]int8, n)
	trunk := make([]float64, n)

	if down {
		row := 0.0
		for i := range n {
			if i > 0 && parent[i] == 0 {
				row += mmRowGap
			}
			x[i] = float64(depth[i])*mmIndent + w[i]/2.0
			y[i] = row
			row += h[i] + mmRowGap
		}
	} else if n > 0 {
		branches := nodes[0].Children
		count := len(branches)
		total := 0.0
		for _, id := range branches {
			total += extent[id]
		}
		split := count
		best := math.Inf(1)
		right := 0.0
		for k := 1; k < count; k++ {
			right += extent[branches[k-1]]
			diff := math.Abs(2.0*right - total + float64(2*k-count)*mmBranchGapY)
			if diff < best {
				best = diff
				split = k
			}
		}
		type sliceSpec struct {
			from, to int
			dir      int8
		}
		for _, sp := range []sliceSpec{{0, split, 1}, {split, count, -1}} {
			if sp.from >= sp.to {
				continue
			}
			_, middle := stackChildren(branches, sp.from, sp.to, mmBranchGapY)
			for _, c := range branches[sp.from:sp.to] {
				band[c] = rel[c] - middle
				side[c] = sp.dir
			}
		}
		y[0] = -h[0] / 2.0
		for i := range n {
			if i > 0 {
				y[i] = band[i] + own[i]
			}
			for _, c := range nodes[i].Children {
				if i > 0 {
					side[c] = side[i]
					band[c] = band[i] + kids[i] + rel[c]
				}
				gapX := mmBranchGapX
				if i > 0 {
					gapX = mmGapX
				}
				x[c] = x[i] + float64(side[c])*(w[i]/2.0+gapX+w[c]/2.0)
			}
		}
	}

	minX, maxX, minY, maxY := 0.0, 0.0, 0.0, 0.0
	var out, edges, body strings.Builder
	color := ""

	flush := func(sec int) {
		if body.Len() == 0 {
			return
		}
		out.WriteString(fmt.Sprintf(
			`<g class="pele-branch pele-section-%d"><g class="pele-edges" fill="none" stroke="%s" stroke-width="1.5">%s</g>%s</g>`,
			sec, color, edges.String(), body.String(),
		))
		edges.Reset()
		body.Reset()
	}

	rootShapeAttrs := ctx.Theme.ShapeAttrs()
	rootLineAttrs := ctx.Theme.LineAttrs()

	for k := 1; k <= n; k++ {
		i := k % n
		node := &nodes[i]
		lbl := &labels[i]
		cx := x[i]
		top := y[i]
		if cx-w[i]/2.0 < minX {
			minX = cx - w[i]/2.0
		}
		if cx+w[i]/2.0 > maxX {
			maxX = cx + w[i]/2.0
		}
		if top < minY {
			minY = top
		}
		if top+h[i] > maxY {
			maxY = top + h[i]
		}

		if i == 0 || parent[i] == 0 {
			prevSec := 0
			if nodes[k-1].HasSection {
				prevSec = nodes[k-1].Section
			}
			flush(prevSec)
		}
		if i > 0 && down {
			if parent[i] == 0 {
				sec := 0
				if node.HasSection {
					sec = node.Section
				}
				color = ctx.Theme.SeriesColor(sec, ctx.Palette)
			}
			p := parent[i]
			stem := mmStem
			if p == 0 {
				stem = math.Min(math.Max(mmStem, h[0]/2.0), mmIndent-mmBend)
			}
			x1 := x[p] - w[p]/2.0 + math.Min(stem, w[p]/2.0)
			y1 := y[p] + h[p]
			if trunk[p] != 0 {
				y1 = trunk[p]
			}
			left := cx - w[i]/2.0
			inset := 0.0
			if hasShape[i] {
				inset = ShapeInset(shapes[i], w[i], h[i], 3, 0.0)
			}
			x2 := left + inset
			y2 := top + anchor[i]
			bend := math.Max(0.0, math.Min(mmBend, math.Min(x2-x1, y2-y1)))
			trunk[p] = y2 - bend
			edges.WriteString(fmt.Sprintf(
				`<path class="pele-edge" d="M%s,%sV%sQ%s,%s %s,%sH%s"/>`,
				Num(x1), Num(y1), Num(y2-bend), Num(x1), Num(y2), Num(x1+bend), Num(y2), Num(x2),
			))
		} else if i > 0 {
			if parent[i] == 0 {
				sec := 0
				if node.HasSection {
					sec = node.Section
				}
				color = ctx.Theme.SeriesColor(sec, ctx.Palette)
			}
			p := parent[i]
			dir := float64(side[i])
			var fromSide int32 = 3
			if side[i] > 0 {
				fromSide = 1
			}
			pInset := 0.0
			if hasShape[p] {
				pInset = ShapeInset(shapes[p], w[p], h[p], fromSide, 0.0)
			}
			x1 := x[p] + dir*(w[p]/2.0-pInset)
			y1 := y[p] + anchor[p]
			near := cx - (dir*w[i])/2.0
			cInset := 0.0
			if hasShape[i] {
				cInset = dir * ShapeInset(shapes[i], w[i], h[i], 4-fromSide, 0.0)
			}
			x2 := near + cInset
			y2 := top + anchor[i]
			mid := Num((x1 + x2) / 2.0)
			edges.WriteString(fmt.Sprintf(
				`<path class="pele-edge" d="M%s,%sC%s,%s %s,%s %s,%s"/>`,
				Num(x1), Num(y1), mid, Num(y1), mid, Num(y2), Num(x2), Num(y2),
			))
		}

		pill := !hasShape[i] && len(node.Children) > 0
		tint := fmt.Sprintf(` fill="%s" fill-opacity="%s" stroke="%s"`, color, Num(mmTint), color)
		var inner strings.Builder
		if hasShape[i] {
			if i > 0 {
				inner.WriteString(DrawShape(shapes[i], w[i], h[i], tint, fmt.Sprintf(` stroke="%s"`, color), ctx.Theme))
			} else {
				inner.WriteString(DrawShape(shapes[i], w[i], h[i], rootShapeAttrs, rootLineAttrs, ctx.Theme))
			}
		} else if pill {
			inner.WriteString(fmt.Sprintf(`<rect %s rx="%s"%s/>`, RectBox(-w[i]/2.0, -h[i]/2.0, w[i], h[i]), Num(h[i]/2.0), tint))
		}

		shift := 0.0
		if drawn[i] && node.Icon != "" {
			extra := 0.0
			if lbl.Width > 0 {
				extra = mmIconGap
			}
			shift = (glyph + extra) / 2.0
			inner.WriteString(IconSVG(node.Icon, -shift-lbl.Width/2.0, dy[i]-glyph/2.0, glyph, ctx.Icons))
		}

		shapeCls := "text"
		if hasShape[i] {
			shapeCls = mmShapeClassName(shapes[i])
		} else if pill {
			shapeCls = "branch"
		}
		rootCls := ""
		if i == 0 {
			rootCls = " pele-root"
		}
		extraCls := ClassNames(node.Class)
		var lblSVG string
		if down && !hasShape[i] {
			lblSVG = mmLeftLabel(lbl, shift-lbl.Width/2.0, dy[i], ctx)
		} else {
			lblSVG = LabelSVG(lbl, shift, dy[i], ` class="pele-label"`, ctx.Theme, ctx.Icons)
		}
		group := fmt.Sprintf(
			`<g class="pele-node pele-shape-%s%s%s" data-id="%s" %s>%s%s</g>`,
			shapeCls, rootCls, extraCls, EscText(node.NodeID), TranslateAttr(cx, top+h[i]/2.0), inner.String(), lblSVG,
		)
		if i > 0 {
			body.WriteString(group)
		} else {
			out.WriteString(group)
		}
	}

	title := TitleLabel(model.Title, ctx.Measurer, size, TitleRoom(ctx.Options))
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 16.0
	}
	width := math.Max(maxX-minX, title.Width)
	totalWidth := math.Ceil(width + 2.0*pad)
	totalHeight := math.Ceil(maxY - minY + titleHeight + 2.0*pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	content := fmt.Sprintf(
		`%s<g %s>%s</g>`,
		LabelSVG(&title, totalWidth/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons),
		TranslateAttr(pad-minX+(width-maxX+minX)/2.0, pad+titleHeight-minY),
		out.String(),
	)

	return ctx.FinishPlain("mindmap", totalWidth, totalHeight, size, Accessible{}, content)
}

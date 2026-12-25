package pele

import (
	"fmt"
	"strings"
)

// --- Railroad Track Layout & SVG Renderer ---

type rrLayout struct {
	w, up, down float64
	node        *rrNode
	children    []*rrLayout
}

func rrMeasure(n *rrNode, ctx *renderContext, size float64) *rrLayout {
	if n == nil {
		return &rrLayout{w: 20, up: 10, down: 10, node: &rrNode{kind: rrSkip}}
	}
	const boxH = 26.0
	const gap = 14.0
	const padX = 12.0

	switch n.kind {
	case rrTerm, rrNonTerm, rrSpecial:
		tw := ctx.Measurer.Width(n.text, size, TextStyleNone)
		return &rrLayout{w: max(32.0, tw+padX*2), up: boxH / 2, down: boxH / 2, node: n}
	case rrSkip:
		return &rrLayout{w: 20, up: 10, down: 10, node: n}
	case rrSeq:
		l := &rrLayout{node: n, up: 12, down: 12}
		for i, ch := range n.items {
			cl := rrMeasure(ch, ctx, size)
			l.children = append(l.children, cl)
			if i > 0 {
				l.w += gap
			}
			l.w += cl.w
			l.up = max(l.up, cl.up)
			l.down = max(l.down, cl.down)
		}
		return l
	case rrChoice:
		l := &rrLayout{node: n}
		maxW := 24.0
		totalDown := 0.0
		for i, ch := range n.items {
			cl := rrMeasure(ch, ctx, size)
			l.children = append(l.children, cl)
			maxW = max(maxW, cl.w)
			if i == 0 {
				l.up = cl.up
				totalDown = cl.down
			} else {
				totalDown += 12.0 + cl.up + cl.down
			}
		}
		l.w = maxW + 44.0
		l.down = max(12.0, totalDown)
		return l
	case rrOpt:
		ch := rrMeasure(n.items[0], ctx, size)
		return &rrLayout{w: ch.w + 40.0, up: ch.up + 18.0, down: ch.down, node: n, children: []*rrLayout{ch}}
	case rrZeroMore:
		ch := rrMeasure(n.items[0], ctx, size)
		return &rrLayout{w: ch.w + 44.0, up: ch.up + 18.0, down: ch.down + 18.0, node: n, children: []*rrLayout{ch}}
	case rrOneMore, rrRepeat:
		ch := rrMeasure(n.items[0], ctx, size)
		extraDown := 20.0
		if n.badge != "" {
			extraDown = 26.0
		}
		return &rrLayout{w: ch.w + 40.0, up: ch.up, down: ch.down + extraDown, node: n, children: []*rrLayout{ch}}
	default:
		return &rrLayout{w: 24, up: 12, down: 12, node: n}
	}
}

func rrDraw(out *strings.Builder, l *rrLayout, x, y float64, ctx *renderContext, size float64) {
	lineCol := ctx.Theme.Line()
	const gap = 14.0
	const r = 8.0

	switch l.node.kind {
	case rrSkip:
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`,
			intNum(x), intNum(y), intNum(x+l.w), intNum(y), lineCol))
	case rrTerm, rrNonTerm, rrSpecial:
		h := l.up + l.down
		rx := "3"
		fill := ctx.Theme.Surface()
		dash := ""
		weight := ""
		switch l.node.kind {
		case rrTerm:
			rx = intNum(h / 2.0)
			fill = ctx.Theme.SeriesColor(0, ctx.Palette)
			weight = ` font-weight="600"`
		case rrSpecial:
			dash = ` stroke-dasharray="4 3"`
			fill = ctx.Theme.Bg()
		}
		op := "1"
		if l.node.kind == rrTerm {
			op = "0.24"
		}
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="%s" fill="%s" fill-opacity="%s" stroke="%s" stroke-width="1.4"%s/>`,
			intNum(x), intNum(y-l.up), intNum(l.w), intNum(h), rx, fill, op, ctx.Theme.Border(), dash))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s"%s fill="%s">%s</text>`,
			intNum(x+l.w/2.0), intNum(y), intNum(size), weight, ctx.Theme.Fg(), escText(l.node.text)))
	case rrSeq:
		cx := x
		for i, ch := range l.children {
			if i > 0 {
				out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`,
					intNum(cx), intNum(y), intNum(cx+gap), intNum(y), lineCol))
				cx += gap
			}
			rrDraw(out, ch, cx, y, ctx, size)
			cx += ch.w
		}
	case rrChoice:
		innerX := x + 22.0
		innerW := l.w - 44.0
		cy := y
		for i, ch := range l.children {
			if i == 0 {
				out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`,
					intNum(x), intNum(y), intNum(innerX), intNum(y), lineCol))
				rrDraw(out, ch, innerX, y, ctx, size)
				out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`,
					intNum(innerX+ch.w), intNum(y), intNum(x+l.w), intNum(y), lineCol))
				cy = y + ch.down
			} else {
				by := cy + 12.0 + ch.up
				out.WriteString(fmt.Sprintf(`<path d="M %s %s Q %s %s %s %s L %s %s Q %s %s %s %s" fill="none" stroke="%s" stroke-width="1.6"/>`,
					intNum(x+4), intNum(y), intNum(x+12), intNum(y), intNum(x+12), intNum(y+r), intNum(x+12), intNum(by-r), intNum(x+12), intNum(by), intNum(innerX), intNum(by), lineCol))
				rrDraw(out, ch, innerX, by, ctx, size)
				out.WriteString(fmt.Sprintf(`<path d="M %s %s H %s Q %s %s %s %s L %s %s Q %s %s %s %s" fill="none" stroke="%s" stroke-width="1.6"/>`,
					intNum(innerX+ch.w), intNum(by), intNum(innerX+innerW), intNum(x+l.w-12), intNum(by), intNum(x+l.w-12), intNum(by-r), intNum(x+l.w-12), intNum(y+r), intNum(x+l.w-12), intNum(y), intNum(x+l.w-4), intNum(y), lineCol))
				cy = by + ch.down
			}
		}
	case rrOpt:
		ch := l.children[0]
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`, intNum(x), intNum(y), intNum(x+20), intNum(y), lineCol))
		rrDraw(out, ch, x+20, y, ctx, size)
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`, intNum(x+20+ch.w), intNum(y), intNum(x+l.w), intNum(y), lineCol))
		by := y - ch.up - 12.0
		out.WriteString(fmt.Sprintf(`<path d="M %s %s C %s %s, %s %s, %s %s H %s C %s %s, %s %s, %s %s" fill="none" stroke="%s" stroke-width="1.5"/>`,
			intNum(x+4), intNum(y), intNum(x+12), intNum(y), intNum(x+12), intNum(by), intNum(x+20), intNum(by), intNum(x+20+ch.w), intNum(x+l.w-12), intNum(by), intNum(x+l.w-12), intNum(y), intNum(x+l.w-4), intNum(y), lineCol))
	case rrZeroMore, rrOneMore, rrRepeat:
		ch := l.children[0]
		padL := (l.w - ch.w) / 2.0
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`, intNum(x), intNum(y), intNum(x+padL), intNum(y), lineCol))
		rrDraw(out, ch, x+padL, y, ctx, size)
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`, intNum(x+padL+ch.w), intNum(y), intNum(x+l.w), intNum(y), lineCol))
		if l.node.kind == rrZeroMore {
			topY := y - ch.up - 12.0
			out.WriteString(fmt.Sprintf(`<path d="M %s %s C %s %s, %s %s, %s %s H %s C %s %s, %s %s, %s %s" fill="none" stroke="%s" stroke-width="1.5"/>`,
				intNum(x+4), intNum(y), intNum(x+12), intNum(y), intNum(x+12), intNum(topY), intNum(x+padL), intNum(topY), intNum(x+padL+ch.w), intNum(x+l.w-12), intNum(topY), intNum(x+l.w-12), intNum(y), intNum(x+l.w-4), intNum(y), lineCol))
		}
		botY := y + ch.down + 12.0
		out.WriteString(fmt.Sprintf(`<path d="M %s %s C %s %s, %s %s, %s %s H %s C %s %s, %s %s, %s %s" fill="none" stroke="%s" stroke-width="1.5"/>`,
			intNum(x+padL+ch.w+8), intNum(y), intNum(x+l.w-8), intNum(y), intNum(x+l.w-8), intNum(botY), intNum(x+padL+ch.w), intNum(botY), intNum(x+padL), intNum(x+8), intNum(botY), intNum(x+8), intNum(y), intNum(x+padL-8), intNum(y), lineCol))
		if l.node.badge != "" {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
				intNum(x+l.w/2.0), intNum(botY+12), intNum(size*0.8), ctx.Theme.Muted(), escText(l.node.badge)))
		}
	}
}

func (m *railroadModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	pad := spOptFloat(ctx.Options.Padding, 16.0)

	layouts := make([]*rrLayout, len(m.rules))
	maxW := 160.0
	y := pad
	ruleYs := make([]float64, len(m.rules))
	for i, rule := range m.rules {
		l := rrMeasure(rule.root, ctx, size)
		layouts[i] = l
		ruleYs[i] = y
		maxW = max(maxW, l.w+56.0)
		y += 22.0 + l.up + l.down + 20.0
	}

	totalW := maxW + pad*2
	totalH := max(y+pad, pad*2+40.0)

	var out strings.Builder
	for i, rule := range m.rules {
		l := layouts[i]
		ry := ruleYs[i]
		out.WriteString(fmt.Sprintf(`<g class="pele-rr-rule"><text x="%s" y="%s" font-size="%s" font-weight="700" fill="%s">%s</text>`,
			intNum(pad), intNum(ry+14), intNum(size*1.02), ctx.Theme.Fg(), escText(rule.name)))
		trackY := ry + 22.0 + l.up
		sx := pad + 10.0
		ex := sx + 16.0 + l.w + 16.0
		out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="4" fill="%s"/>`, intNum(sx), intNum(trackY), ctx.Theme.Line()))
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`, intNum(sx+4), intNum(trackY), intNum(sx+16), intNum(trackY), ctx.Theme.Line()))
		rrDraw(&out, l, sx+16, trackY, ctx, size)
		out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.6"/>`, intNum(sx+16+l.w), intNum(trackY), intNum(ex-4), intNum(trackY), ctx.Theme.Line()))
		out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="4" fill="%s" stroke="%s" stroke-width="1.6"/>`, intNum(ex), intNum(trackY), ctx.Theme.Bg(), ctx.Theme.Line()))
		out.WriteString(`</g>`)
	}

	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("railroad", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

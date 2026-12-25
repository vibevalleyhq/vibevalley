package pele

import (
	"fmt"
	"strconv"
	"strings"
)

func registerDiag_packet() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramPacket,
		Section: "packet",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
			return parsePacketModel(src, ctx)
		},
	})
}

type packetField struct {
	start, end int
	label      string
}

type packetModel struct {
	title, accTitle, accDescr string
	bitsPerRow                int
	descending                bool
	fields                    []packetField
}

func (m *packetModel) DiagramType() DiagramType { return DiagramPacket }

func parsePacketModel(src string, ctx *parseContext) (diagramModel, *Error) {
	m := &packetModel{
		title:      ctx.Title,
		bitsPerRow: 32,
	}
	if sec := ctx.Config.Section("packet"); sec != nil {
		if v, ok := sec.Get("bitsPerRow"); ok {
			if f, ok := v.AsFloat(); ok && f >= 4 {
				m.bitsPerRow = int(f)
			}
		}
		if v, ok := sec.Get("bitOrder"); ok {
			if s, ok := v.AsStr(); ok && strings.EqualFold(strings.TrimSpace(s), "descending") {
				m.descending = true
			}
		}
	}

	started := false
	nextBit := 0
	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "packet") {
				started = true
				continue
			}
			return nil, syntaxError(DiagramPacket, src, 0, "Expected packet header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := accTitleValue(line); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := accDescrValue(line); v != "" {
				m.accDescr = v
			}
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "title ") {
			m.title = strings.Trim(strings.TrimSpace(line[len("title "):]), `"`)
			continue
		}

		spec, lblRaw, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		spec = strings.TrimSpace(spec)
		label := strings.Trim(strings.TrimSpace(lblRaw), `"'`)

		var start, end int
		if after, isRel := strings.CutPrefix(spec, "+"); isRel {
			n, err := strconv.Atoi(strings.TrimSpace(after))
			if err != nil || n <= 0 {
				return nil, newError("packet field bit count must be positive", ErrorSemantic).WithDiagramType(DiagramPacket)
			}
			start = nextBit
			end = nextBit + n - 1
		} else if loStr, hiStr, hasDash := strings.Cut(spec, "-"); hasDash {
			lo, err1 := strconv.Atoi(strings.TrimSpace(loStr))
			hi, err2 := strconv.Atoi(strings.TrimSpace(hiStr))
			if err1 != nil || err2 != nil {
				return nil, syntaxError(DiagramPacket, src, 0, "Invalid bit range: "+spec, false, ctx.Origin)
			}
			if hi < lo {
				return nil, newError("packet bit range end before start: "+spec, ErrorSemantic).WithDiagramType(DiagramPacket)
			}
			if lo != nextBit {
				return nil, newError(fmt.Sprintf("packet bit range %d-%d is not contiguous with expected bit %d", lo, hi, nextBit), ErrorSemantic).WithDiagramType(DiagramPacket)
			}
			start, end = lo, hi
		} else {
			b, err := strconv.Atoi(spec)
			if err != nil {
				continue
			}
			if b != nextBit {
				return nil, newError(fmt.Sprintf("packet bit %d is not contiguous with expected bit %d", b, nextBit), ErrorSemantic).WithDiagramType(DiagramPacket)
			}
			start, end = b, b
		}
		m.fields = append(m.fields, packetField{start: start, end: end, label: label})
		nextBit = end + 1
	}
	if !started {
		return nil, syntaxError(DiagramPacket, src, 0, "Expected packet header", false, ctx.Origin)
	}
	return m, nil
}

func (m *packetModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.82
	pad := spOptFloat(ctx.Options.Padding, 16.0)

	bpr := max(4, m.bitsPerRow)
	bitW := 20.0
	if ctx.Options.MaxWidth != nil && *ctx.Options.MaxWidth > 120 {
		bitW = min(bitW, max(8.0, (*ctx.Options.MaxWidth-pad*2)/float64(bpr)))
	}
	rowW := float64(bpr) * bitW
	rowH := 42.0
	rowGap := 22.0

	maxRow := 0
	for _, f := range m.fields {
		maxRow = max(maxRow, f.end/bpr)
	}
	nRows := maxRow + 1

	var out strings.Builder
	for fi, f := range m.fields {
		col := ctx.Theme.SeriesColor(fi, ctx.Palette)
		cur := f.start
		for cur <= f.end {
			row := cur / bpr
			rowEnd := (row+1)*bpr - 1
			segEnd := min(f.end, rowEnd)
			colStart := cur % bpr
			colSpan := segEnd - cur + 1

			var x float64
			if m.descending {
				x = pad + float64(bpr-colStart-colSpan)*bitW
			} else {
				x = pad + float64(colStart)*bitW
			}
			w := float64(colSpan) * bitW
			y := pad + 16.0 + float64(row)*(rowH+rowGap)

			out.WriteString(fmt.Sprintf(`<g class="pele-packet-field"><rect x="%s" y="%s" width="%s" height="%s" rx="2" fill="%s" fill-opacity="0.18" stroke="%s" stroke-width="1.2"/>`,
				intNum(x), intNum(y), intNum(w), intNum(rowH), col, ctx.Theme.Border()))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
				intNum(x+w/2.0), intNum(y+rowH/2.0), intNum(small), ctx.Theme.Fg(), escText(f.label)))
			// Bit index annotations above corners
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">%d</text>`,
				intNum(x+2), intNum(y-4), intNum(small*0.78), ctx.Theme.Muted(), cur))
			if segEnd > cur {
				out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="end" font-size="%s" fill="%s">%d</text>`,
					intNum(x+w-2), intNum(y-4), intNum(small*0.78), ctx.Theme.Muted(), segEnd))
			}
			out.WriteString(`</g>`)
			cur = segEnd + 1
		}
	}

	totalW := rowW + pad*2
	totalH := pad*2 + 16.0 + float64(nRows)*rowH + float64(max(0, nRows-1))*rowGap
	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("packet", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

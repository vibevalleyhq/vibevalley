package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

type PacketBlock struct {
	Start uint64
	End   uint64
	Bits  uint64
	Label string
}

type PacketModel struct {
	Title      string
	AccTitle   string
	AccDescr   string
	BitsPerRow uint64
	Rows       [][]PacketBlock
}

func (m *PacketModel) DiagramType() DiagramType { return DiagramPacket }

const packetMaxRows = 10_000

type packetTok uint8

const (
	packetTokPacketBeta packetTok = iota
	packetTokPacket
	packetTokDash
	packetTokPlus
	packetTokColon
	packetTokAccDescr
	packetTokAccTitle
	packetTokTitle
	packetTokInt
	packetTokString
	packetTokNewline
)

func packetTokName(k packetTok) string {
	switch k {
	case packetTokPacketBeta:
		return "packet-beta"
	case packetTokPacket:
		return "packet"
	case packetTokDash:
		return "-"
	case packetTokPlus:
		return "+"
	case packetTokColon:
		return ":"
	case packetTokAccDescr:
		return "ACC_DESCR"
	case packetTokAccTitle:
		return "ACC_TITLE"
	case packetTokTitle:
		return "TITLE"
	case packetTokInt:
		return "INT"
	case packetTokString:
		return "STRING"
	case packetTokNewline:
		return "NEWLINE"
	default:
		return ""
	}
}

type packetBlockAst struct {
	start *float64
	end   *float64
	bits  *float64
	label string
}

type packetAst struct {
	title    string
	accTitle string
	accDescr string
	blocks   []packetBlockAst
}

func packetScanInt(src string, at int) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	first := src[at]
	if first == '0' {
		return at + 1, true
	}
	if first < '1' || first > '9' {
		return 0, false
	}
	end := at + 1
	for end < len(src) && src[end] >= '0' && src[end] <= '9' {
		end++
	}
	if end < len(src) && src[end] == '.' {
		if end > at+1 {
			return end - 1, true
		}
		return 0, false
	}
	return end, true
}

func tokenizePacket(src string, origin *SourceMap) (spTokenStream[packetTok], *PeleError) {
	tb := spNewTokenBuilder[packetTok](src)
	var hidden spHiddenScanner
	n := len(src)
	p := 0
	for p < n {
		b := src[p]
		if b == 'p' {
			if strings.HasPrefix(src[p:], "packet-beta") {
				end := p + 11
				tb.push(packetTokPacketBeta, p, end)
				p = end
				continue
			}
			if end, ok := ScanKeyword(src, p, "packet"); tb.tryPush(packetTokPacket, end, ok, &p) {
				continue
			}
		}
		if b == '-' {
			if end, ok := spScanYAMLBlock(src, p, &hidden.deadYAML); ok && end > p+1 {
				p = end
				continue
			}
			tb.push(packetTokDash, p, p+1)
			p++
			continue
		}
		if b == '+' || b == ':' {
			tok := packetTokColon
			if b == '+' {
				tok = packetTokPlus
			}
			tb.push(tok, p, p+1)
			p++
			continue
		}
		if hidden.tryAccAndTitle(src, &p,
			func(s, e int) { tb.push(packetTokAccDescr, s, e) },
			func(s, e int) { tb.push(packetTokAccTitle, s, e) },
			func(s, e int) { tb.push(packetTokTitle, s, e) },
		) {
			continue
		}
		if b >= '0' && b <= '9' {
			if end, ok := packetScanInt(src, p); tb.tryPush(packetTokInt, end, ok, &p) {
				continue
			}
		}
		if b == '"' || b == '\'' {
			if end, ok := ScanString(src, p); tb.tryPush(packetTokString, end, ok, &p) {
				continue
			}
		}
		if b == '\r' || b == '\n' {
			if end, ok := ScanNewline(src, p); tb.tryPush(packetTokNewline, end, ok, &p) {
				continue
			}
		}
		if b == '\t' || b == ' ' {
			if end, ok := ScanWhitespace(src, p); ok {
				p = end
				continue
			}
		}
		if b == '\t' || b == ' ' || b == '%' {
			if end, ok := spScanDirective(src, p, &hidden.deadDir); ok {
				p = end
				continue
			}
			if end, ok := ScanSingleLineComment(src, p); ok {
				p = end
				continue
			}
		}
		return spTokenStream[packetTok]{}, SyntaxError(DiagramPacket, src, p, "", true, origin)
	}
	return tb.finish(), nil
}

func packetEndOfLine(r *spTokenReader[packetTok]) *PeleError {
	if _, ok := r.kind(); !ok {
		return nil
	}
	if !r.hasKind(packetTokNewline) {
		return r.fail("a line break or the end of input")
	}
	for r.hasKind(packetTokNewline) {
		r.i++
	}
	return nil
}

func packetParseF64(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return math.Inf(1)
	}
	return v
}

func parsePacket(src string, origin *SourceMap) (packetAst, *PeleError) {
	tokens, err := tokenizePacket(src, origin)
	if err != nil {
		return packetAst{}, err
	}
	r := spNewTokenReader(tokens, DiagramPacket, origin, packetTokName)
	var ast packetAst

	for r.hasKind(packetTokNewline) {
		r.i++
	}
	if !r.accept(packetTokPacketBeta) {
		if _, err := r.expect(packetTokPacket); err != nil {
			return packetAst{}, err
		}
	}
	for {
		kind, ok := r.kind()
		if !ok {
			break
		}
		switch kind {
		case packetTokNewline:
			r.i++
		case packetTokAccDescr:
			ast.accDescr = AccDescrValue(r.take())
			if err := packetEndOfLine(r); err != nil {
				return packetAst{}, err
			}
		case packetTokAccTitle:
			ast.accTitle = AccTitleValue(r.take())
			if err := packetEndOfLine(r); err != nil {
				return packetAst{}, err
			}
		case packetTokTitle:
			ast.title = TitleValue(r.take())
			if err := packetEndOfLine(r); err != nil {
				return packetAst{}, err
			}
		case packetTokInt, packetTokPlus:
			var block packetBlockAst
			if r.accept(packetTokPlus) {
				raw, err := r.expect(packetTokInt)
				if err != nil {
					return packetAst{}, err
				}
				v := packetParseF64(raw)
				block.bits = &v
			} else {
				v := packetParseF64(r.take())
				block.start = &v
				if r.accept(packetTokDash) {
					raw, err := r.expect(packetTokInt)
					if err != nil {
						return packetAst{}, err
					}
					ev := packetParseF64(raw)
					block.end = &ev
				}
			}
			if _, err := r.expect(packetTokColon); err != nil {
				return packetAst{}, err
			}
			strRaw, err := r.expect(packetTokString)
			if err != nil {
				return packetAst{}, err
			}
			block.label = StringValue(strRaw)
			ast.blocks = append(ast.blocks, block)
			if err := packetEndOfLine(r); err != nil {
				return packetAst{}, err
			}
		default:
			return packetAst{}, r.fail("a field, a title, or a line break")
		}
	}
	return ast, nil
}

func packetOption(cfg *DiagramConfig, key string, fallback, minVal, maxVal float64) float64 {
	if cfg == nil {
		return fallback
	}
	sec := cfg.Section("packet")
	if sec == nil {
		return fallback
	}
	if v, ok := getMapFloat(sec, key); ok && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= minVal {
		return math.Min(v, maxVal)
	}
	return fallback
}

func packetInvalid(message string) *PeleError {
	return NewPeleError(message, ErrorSemantic).WithDiagramType(DiagramPacket)
}

func packetFormatNum(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "Infinity"
	}
	if math.Trunc(v) == v && math.Abs(v) < 1e15 {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func buildPacket(ast packetAst, cfg *DiagramConfig, title string) (*PacketModel, *PeleError) {
	bitsPerRow := uint64(math.Floor(packetOption(cfg, "bitsPerRow", 32.0, 1.0, 4096.0)))
	bprF := float64(bitsPerRow)
	var rows [][]PacketBlock
	lastBit := -1.0
	var word []PacketBlock
	row := uint64(1)

	for _, block := range ast.blocks {
		if block.start != nil && block.end != nil && *block.end < *block.start {
			return nil, packetInvalid(fmt.Sprintf(
				"Packet block %s - %s is invalid. End must be greater than start.",
				packetFormatNum(*block.start),
				packetFormatNum(*block.end),
			))
		}
		start := lastBit + 1.0
		if block.start != nil {
			start = *block.start
		}
		if start != lastBit+1.0 {
			endDisp := start
			if block.end != nil {
				endDisp = *block.end
			}
			return nil, packetInvalid(fmt.Sprintf(
				"Packet block %s - %s is not contiguous. It should start from %s.",
				packetFormatNum(start),
				packetFormatNum(endDisp),
				packetFormatNum(lastBit+1.0),
			))
		}
		if block.bits != nil && *block.bits == 0.0 {
			return nil, packetInvalid(fmt.Sprintf(
				"Packet block %s is invalid. Cannot have a zero bit field.",
				packetFormatNum(start),
			))
		}
		var end float64
		if block.end != nil {
			end = *block.end
		} else {
			bitsVal := 1.0
			if block.bits != nil {
				bitsVal = *block.bits
			}
			end = start + bitsVal - 1.0
		}
		bits := end - start + 1.0
		if block.bits != nil {
			bits = *block.bits
		}
		lastBit = end

		for len(word) <= int(bitsPerRow)+1 && len(rows) < packetMaxRows {
			rowEnd := float64(row)*bprF - 1.0
			if end <= rowEnd {
				word = append(word, PacketBlock{
					Start: uint64(start),
					End:   uint64(end),
					Bits:  uint64(bits),
					Label: block.label,
				})
				if end == rowEnd {
					rows = append(rows, word)
					word = nil
					row++
				}
				break
			}
			word = append(word, PacketBlock{
				Start: uint64(start),
				End:   uint64(rowEnd),
				Bits:  uint64(rowEnd - start),
				Label: block.label,
			})
			rows = append(rows, word)
			word = nil
			row++
			start = rowEnd + 1.0
			bits = end - start
		}
	}
	if len(word) > 0 {
		rows = append(rows, word)
	}
	resolvedTitle := ast.title
	if resolvedTitle == "" {
		resolvedTitle = title
	}
	return &PacketModel{
		Title:      resolvedTitle,
		AccTitle:   spTrimAccTitle(ast.accTitle),
		AccDescr:   spTrimAccDescr(ast.accDescr),
		BitsPerRow: bitsPerRow,
		Rows:       rows,
	}, nil
}

type packetFitKey struct {
	label string
	maxW  uint64
}

type packetFitCached struct {
	fitted Fitted
	ok     bool
}

func (m *PacketModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return TurnToFit(ctx.Options, func(down bool) Rendered {
		return m.draw(ctx, down)
	}), nil
}

func (m *PacketModel) draw(ctx *RenderContext, down bool) Rendered {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	labelSize := math.Round(size * 0.875)
	bitSize := math.Round(size * 0.625)
	pad := spOptFloat(ctx.Options.Padding, 8.0)

	packetSec := ctx.Config.Section("packet")
	rowHeight := packetOption(ctx.Config, "rowHeight", 32.0, 1.0, 400.0)
	bitWidth := packetOption(ctx.Config, "bitWidth", 32.0, 1.0, 400.0)
	paddingX := packetOption(ctx.Config, "paddingX", 5.0, 0.0, 400.0)
	paddingY := packetOption(ctx.Config, "paddingY", 5.0, 0.0, 400.0)
	showBits := true
	if packetSec != nil {
		if b, ok := getMapBool(packetSec, "showBits"); ok && !b {
			showBits = false
		}
	}
	descending := false
	if packetSec != nil {
		if s, ok := getMapStr(packetSec, "bitOrder"); ok && s == "descending" {
			descending = true
		}
	}

	bitsPerRow := m.BitsPerRow
	rows := m.Rows
	if down {
		maxW := spOptFloat(ctx.Options.MaxWidth, 320.0)
		count := math.Max(1.0, math.Floor((maxW-2.0*pad)/math.Min(bitWidth, 18.0)))
		pow2 := uint64(1) << uint(math.Floor(math.Log2(count)))
		bpr := pow2
		if bpr < 8 {
			bpr = 8
		}
		if bpr < bitsPerRow {
			bitsPerRow = bpr
		}
		last := uint64(0)
		if len(m.Rows) > 0 && len(m.Rows[len(m.Rows)-1]) > 0 {
			lastRow := m.Rows[len(m.Rows)-1]
			last = lastRow[len(lastRow)-1].End
		}
		if (last+1+bitsPerRow-1)/bitsPerRow > packetMaxRows {
			bitsPerRow = m.BitsPerRow
		}
		bitWidth = math.Min(bitWidth, math.Max(18.0, (maxW-2.0*pad)/float64(bitsPerRow)))

		isPiece := func(b PacketBlock) bool { return b.Bits == b.End-b.Start }
		var whole []PacketBlock
		for _, r := range m.Rows {
			for _, block := range r {
				merge := false
				if len(whole) > 0 {
					prev := whole[len(whole)-1]
					merge = isPiece(prev) && isPiece(block) &&
						prev.Label == block.Label &&
						block.Start == prev.End+1 &&
						block.Start%m.BitsPerRow == 0
				}
				if merge {
					prev := &whole[len(whole)-1]
					prev.End = block.End
					prev.Bits = prev.End - prev.Start
				} else {
					whole = append(whole, block)
				}
			}
		}
		var built [][]PacketBlock
		for _, block := range whole {
			start := block.Start
			for start <= block.End {
				rowEnd := ((start/bitsPerRow)+1)*bitsPerRow - 1
				end := block.End
				if rowEnd < end {
					end = rowEnd
				}
				idx := int(start / bitsPerRow)
				for len(built) <= idx {
					built = append(built, nil)
				}
				built[idx] = append(built[idx], PacketBlock{
					Start: start,
					End:   end,
					Bits:  block.Bits,
					Label: block.Label,
				})
				start = end + 1
			}
		}
		rows = built
	}

	var downLabels [][]Label
	if down {
		downLabels = make([][]Label, len(rows))
		for ri, row := range rows {
			rowLabels := make([]Label, len(row))
			for bi, block := range row {
				room := math.Max(1.0, float64(block.End-block.Start+1)*bitWidth-math.Min(paddingX, bitWidth-1.0)-6.0)
				decoded := DecodeEntities(block.Label)
				rowLabels[bi] = LiteralLabel(strings.TrimSpace(decoded), ctx.Measurer, labelSize, room, TextStyleNone)
			}
			downLabels[ri] = rowLabels
		}
	}

	numbers := 0.0
	if showBits {
		numbers = bitSize + 4.0
	}
	rowHeights := make([]float64, len(rows))
	for ri := range rows {
		h := rowHeight
		if down {
			for _, lbl := range downLabels[ri] {
				if lbl.Height+10.0 > h {
					h = lbl.Height + 10.0
				}
			}
		}
		rowHeights[ri] = h
	}
	tops := make([]float64, len(rowHeights))
	rowsHeight := 0.0
	for i, h := range rowHeights {
		tops[i] = rowsHeight
		rowsHeight += numbers + h + paddingY
	}
	if len(rows) > 0 {
		rowsHeight -= paddingY
	}

	gap := math.Min(paddingX, bitWidth-1.0)
	width := 0.0
	if len(rows) > 0 {
		width = float64(bitsPerRow)*bitWidth - gap
	}
	titleMaxW := 4000.0
	if down {
		titleMaxW = TitleRoom(ctx.Options)
	}
	title := LayoutLabel(m.Title, false, ctx.Measurer, size, titleMaxW, TextStyleBold, ctx.Icons, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height
		if rowsHeight > 0 {
			titleHeight += 12.0
		}
	}

	minFont := math.Round(size * 0.5)
	fitsCache := make(map[packetFitKey]packetFitCached)

	left := pad + math.Max(0.0, (title.Width-width)/2.0)
	var fields, bitsSVG strings.Builder
	rounded := ctx.Theme.RoundedStandalone()

	for idx, row := range rows {
		y := pad + tops[idx] + numbers
		rh := rowHeights[idx]
		for bi, block := range row {
			count := block.End - block.Start + 1
			first := block.Start % bitsPerRow
			col := first
			if descending {
				col = bitsPerRow - first - count
			}
			x := left + float64(col)*bitWidth
			w := float64(count)*bitWidth - gap

			fields.WriteString(fmt.Sprintf(
				`<g class="pele-node" data-id="%d-%d"><rect %s fill="%s" stroke="%s"%s/>`,
				block.Start, block.End, RectBox(x, y, w, rh), ctx.Theme.Surface(), ctx.Theme.Border(), rounded,
			))
			if down {
				fields.WriteString(LabelSVG(&downLabels[idx][bi], x+w/2.0, y+rh/2.0, "", ctx.Theme, ctx.Icons))
			} else {
				maxW := w - 6.0
				key := packetFitKey{label: block.Label, maxW: math.Float64bits(maxW)}
				cached, found := fitsCache[key]
				if !found {
					decoded := DecodeEntities(block.Label)
					f, ok := FitText(strings.TrimSpace(decoded), maxW, labelSize, minFont, ctx.Measurer, TextStyleNone)
					cached = packetFitCached{fitted: f, ok: ok}
					fitsCache[key] = cached
				}
				if cached.ok && cached.fitted.Size <= rh {
					fsAttr := ""
					if math.Abs(cached.fitted.Size-labelSize) >= 1e-12 {
						fsAttr = fmt.Sprintf(` font-size="%s"`, Num(cached.fitted.Size))
					}
					fields.WriteString(fmt.Sprintf(
						`<text %s%s>%s</text>`,
						XYAttrs(x+w/2.0, y+rh/2.0+cached.fitted.Size*0.35), fsAttr, Esc(cached.fitted.Text),
					))
				}
			}
			fields.WriteString("</g>")

			if !showBits {
				continue
			}
			leading := block.Start
			trailing := block.End
			if descending {
				leading, trailing = block.End, block.Start
			}
			if count == 1 {
				bitsSVG.WriteString(fmt.Sprintf(`<text %s text-anchor="middle">%d</text>`, XYAttrs(x+w/2.0, y-4.0), leading))
			} else {
				bitsSVG.WriteString(fmt.Sprintf(
					`<text %s>%d</text><text x="%s" y="%s" text-anchor="end">%d</text>`,
					XYAttrs(x, y-4.0), leading, Num(x+w), Num(y-4.0), trailing,
				))
			}
		}
	}

	totalWidth := math.Ceil(math.Max(width, title.Width) + 2.0*pad)
	totalHeight := math.Ceil(rowsHeight + titleHeight + 2.0*pad)
	var content strings.Builder
	if fields.Len() > 0 {
		content.WriteString(fmt.Sprintf(
			`<g class="pele-packet-fields" font-size="%s" text-anchor="middle">%s</g>`,
			Num(labelSize), fields.String(),
		))
	}
	if bitsSVG.Len() > 0 {
		content.WriteString(fmt.Sprintf(
			`<g class="pele-packet-bits" font-size="%s" fill="%s">%s</g>`,
			Num(bitSize), ctx.Theme.Muted(), bitsSVG.String(),
		))
	}
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	content.WriteString(LabelSVG(&title, totalWidth/2.0, totalHeight-pad-title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))

	return ctx.FinishPlain("packet", totalWidth, totalHeight, size, Accessible{
		AccTitle: m.AccTitle,
		AccDescr: m.AccDescr,
	}, content.String())
}

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramPacket,
		Section: "packet",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			ast, err := parsePacket(src, ctx.Origin)
			if err != nil {
				return nil, err
			}
			return buildPacket(ast, ctx.Config, ctx.Title)
		},
	})
}

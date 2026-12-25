package pele

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

func registerDiag_venn() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramVenn,
		Section: "venn",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
			return parseVennModel(src, ctx)
		},
	})
}

type vennSet struct {
	id    string
	label string
	size  float64
	texts []string
}

type vennUnion struct {
	ids   []string
	label string
	size  float64
	texts []string
}

type vennModel struct {
	title, accTitle, accDescr string
	sets                      []*vennSet
	setIdx                    map[string]int
	unions                    []*vennUnion
	styles                    map[string]map[string]string
}

func (m *vennModel) DiagramType() DiagramType { return DiagramVenn }

func vennKey(ids []string) string {
	cp := slices.Clone(ids)
	slices.Sort(cp)
	return strings.Join(cp, ",")
}

func vennParseBracketLabel(s string) (head, label string, size float64) {
	// Handles: `A["Frontend"]: 20`, `A,B["Fullstack"]: 6`, `A: 10`, `A`
	size = 10.0
	if before, after, ok := strings.Cut(s, ":"); ok {
		if v, err := strconv.ParseFloat(strings.TrimSpace(after), 64); err == nil && v > 0 {
			size = v
		}
		s = strings.TrimSpace(before)
	}
	if idx := strings.Index(s, "["); idx >= 0 {
		if end := strings.LastIndex(s, "]"); end > idx {
			label = strings.Trim(strings.TrimSpace(s[idx+1:end]), `"`)
			s = strings.TrimSpace(s[:idx])
		}
	}
	return strings.TrimSpace(s), label, size
}

func vennSplitStyleProps(s string) map[string]string {
	props := map[string]string{}
	depth := 0
	start := 0
	flush := func(seg string) {
		if k, v, ok := strings.Cut(strings.TrimSpace(seg), ":"); ok {
			props[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				flush(s[start:i])
				start = i + 1
			}
		}
	}
	flush(s[start:])
	return props
}

func parseVennModel(src string, ctx *parseContext) (diagramModel, *Error) {
	m := &vennModel{
		title:  ctx.Title,
		setIdx: map[string]int{},
		styles: map[string]map[string]string{},
	}
	started := false
	var curTexts *[]string

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "venn") {
				started = true
				continue
			}
			return nil, syntaxError(DiagramVenn, src, 0, "Expected venn header", false, ctx.Origin)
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
		fields := strings.Fields(line)
		kw := strings.ToLower(fields[0])
		rest := strings.TrimSpace(line[len(fields[0]):])

		switch kw {
		case "title":
			m.title = strings.Trim(rest, `"`)
		case "set":
			id, lbl, sz := vennParseBracketLabel(rest)
			if id == "" {
				continue
			}
			if lbl == "" {
				lbl = id
			}
			if idx, ok := m.setIdx[id]; ok {
				s := m.sets[idx]
				s.label, s.size = lbl, sz
				curTexts = &s.texts
			} else {
				s := &vennSet{id: id, label: lbl, size: sz}
				m.setIdx[id] = len(m.sets)
				m.sets = append(m.sets, s)
				curTexts = &s.texts
			}
		case "union":
			idsPart, lbl, sz := vennParseBracketLabel(rest)
			var ids []string
			for part := range strings.SplitSeq(idsPart, ",") {
				if id := strings.TrimSpace(part); id != "" {
					ids = append(ids, id)
				}
			}
			if len(ids) < 2 {
				return nil, newError("union requires multiple identifiers", ErrorSemantic).WithDiagramType(DiagramVenn)
			}
			var unknown []string
			for _, id := range ids {
				if _, ok := m.setIdx[id]; !ok {
					unknown = append(unknown, id)
				}
			}
			if len(unknown) > 0 {
				return nil, newError("unknown set identifier: "+strings.Join(unknown, ", "), ErrorSemantic).WithDiagramType(DiagramVenn)
			}
			u := &vennUnion{ids: ids, label: lbl, size: sz}
			m.unions = append(m.unions, u)
			curTexts = &u.texts
		case "text":
			if curTexts == nil {
				return nil, newError("text requires set", ErrorSemantic).WithDiagramType(DiagramVenn)
			}
			id, lbl, _ := vennParseBracketLabel(rest)
			if lbl == "" {
				lbl = strings.Trim(id, `"`)
			}
			if lbl != "" {
				*curTexts = append(*curTexts, lbl)
			}
		case "style":
			if len(fields) >= 3 {
				target := fields[1]
				propStr := strings.TrimSpace(rest[len(target):])
				var ids []string
				for part := range strings.SplitSeq(target, ",") {
					if id := strings.TrimSpace(part); id != "" {
						ids = append(ids, id)
					}
				}
				key := vennKey(ids)
				if m.styles[key] == nil {
					m.styles[key] = map[string]string{}
				}
				maps.Copy(m.styles[key], vennSplitStyleProps(propStr))
			}
		}
	}
	if !started {
		return nil, syntaxError(DiagramVenn, src, 0, "Expected venn header", false, ctx.Origin)
	}
	return m, nil
}

func (m *vennModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 14.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 20.0)

	n := len(m.sets)
	if n == 0 {
		return ctx.Finish("venn", 200, 100, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, "", nil), nil
	}

	maxSz := 1.0
	for _, s := range m.sets {
		if s.size > maxSz {
			maxSz = s.size
		}
	}

	type circle struct {
		x, y, r float64
		lx, ly  float64
	}
	circles := make([]circle, n)
	baseR := 115.0
	cx, cy := 260.0, pad+165.0

	switch n {
	case 1:
		circles[0] = circle{x: cx, y: cy, r: baseR, lx: cx, ly: cy}
	case 2:
		r0 := baseR * math.Sqrt(m.sets[0].size/maxSz)
		r1 := baseR * math.Sqrt(m.sets[1].size/maxSz)
		sep := (r0 + r1) * 0.58
		circles[0] = circle{x: cx - sep/2, y: cy, r: r0, lx: cx - sep/2 - r0*0.32, ly: cy}
		circles[1] = circle{x: cx + sep/2, y: cy, r: r1, lx: cx + sep/2 + r1*0.32, ly: cy}
	default:
		ringR := baseR * 0.62
		cy += 24.0
		for i, s := range m.sets {
			ang := -math.Pi/2.0 + 2.0*math.Pi*float64(i)/float64(n)
			r := baseR * math.Sqrt(max(0.35, s.size/maxSz))
			x := cx + ringR*math.Cos(ang)
			y := cy + ringR*math.Sin(ang)
			circles[i] = circle{
				x: x, y: y, r: r,
				lx: x + r*0.38*math.Cos(ang),
				ly: y + r*0.38*math.Sin(ang),
			}
		}
	}

	// Bounding box normalization
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, c := range circles {
		minX = min(minX, c.x-c.r)
		minY = min(minY, c.y-c.r)
		maxX = max(maxX, c.x+c.r)
		maxY = max(maxY, c.y+c.r)
	}
	dx := pad - minX
	dy := pad - minY
	for i := range circles {
		circles[i].x += dx
		circles[i].y += dy
		circles[i].lx += dx
		circles[i].ly += dy
	}
	totalW := (maxX - minX) + pad*2
	totalH := (maxY - minY) + pad*2

	var out strings.Builder
	// Draw circles
	for i, s := range m.sets {
		c := circles[i]
		fill := ctx.Theme.SeriesColor(i, ctx.Palette)
		opacity := "0.32"
		stroke := fill
		if st := m.styles[vennKey([]string{s.id})]; st != nil {
			if f := st["fill"]; f != "" {
				fill = f
			}
			if op := st["fill-opacity"]; op != "" {
				opacity = op
			}
			if sk := st["stroke"]; sk != "" {
				stroke = sk
			}
		}
		out.WriteString(fmt.Sprintf(`<circle class="pele-venn-set" data-id="%s" cx="%s" cy="%s" r="%s" fill="%s" fill-opacity="%s" stroke="%s" stroke-width="2"/>`,
			escText(s.id), intNum(c.x), intNum(c.y), intNum(c.r), escText(fill), escText(opacity), escText(stroke)))
	}

	// Set labels + nested texts
	for i, s := range m.sets {
		c := circles[i]
		y0 := c.ly - float64(len(s.texts))*8.0
		out.WriteString(fmt.Sprintf(`<text class="pele-venn-label" x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="700" fill="%s">%s</text>`,
			intNum(c.lx), intNum(y0), intNum(size), ctx.Theme.Fg(), escText(s.label)))
		for j, txt := range s.texts {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
				intNum(c.lx), intNum(y0+float64(j+1)*16.0), intNum(small), ctx.Theme.Muted(), escText(txt)))
		}
	}

	// Union labels positioned at centroid of member circles
	for _, u := range m.unions {
		var ux, uy float64
		for _, id := range u.ids {
			c := circles[m.setIdx[id]]
			ux += c.x
			uy += c.y
		}
		ux /= float64(len(u.ids))
		uy /= float64(len(u.ids))
		fill := ctx.Theme.Fg()
		if st := m.styles[vennKey(u.ids)]; st != nil {
			if f := st["color"]; f != "" {
				fill = f
			}
		}
		if u.label != "" {
			out.WriteString(fmt.Sprintf(`<text class="pele-venn-union" x="%s" y="%s" text-anchor="middle" font-size="%s" font-weight="600" fill="%s">%s</text>`,
				intNum(ux), intNum(uy), intNum(small), escText(fill), escText(u.label)))
		}
		for j, txt := range u.texts {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
				intNum(ux), intNum(uy+float64(j+1)*15.0), intNum(small*0.9), ctx.Theme.Muted(), escText(txt)))
		}
	}

	titled := withTitle(m.title, ctx.Measurer, size*1.1, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("venn", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

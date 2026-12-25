package pele

import (
	"fmt"
	"slices"
	"strings"
)

func registerDiag_eventmodeling() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramEventModeling,
		Section: "eventmodeling",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
			return parseEventModelingModel(src, ctx)
		},
	})
}

type emBox struct {
	id       string
	frame    string // tf | rf
	kind     string // ui | cmd | evt | rmo | pcr
	entity   string
	name     string
	props    string
	dataRef  string
	targets  []string
	colIndex int
}

type emNote struct {
	targetID string
	body     string
}

type emGWT struct {
	targetID string
	given    []string
	when     []string
	then     []string
}

type eventModelingModel struct {
	title, accTitle, accDescr string
	entities                  []string
	boxes                     []*emBox
	byID                      map[string]*emBox
	dataBlocks                map[string]string
	notes                     []emNote
	gwts                      []*emGWT
}

func (m *eventModelingModel) DiagramType() DiagramType { return DiagramEventModeling }

func emStripBlockComments(src string) string {
	var out strings.Builder
	for i := 0; i < len(src); {
		if i+1 < len(src) && src[i] == '/' && src[i+1] == '*' {
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				break
			}
			// Preserve newlines for clean line scanning
			for _, ch := range src[i : i+2+end+2] {
				if ch == '\n' {
					out.WriteByte('\n')
				}
			}
			i += end + 4
			continue
		}
		out.WriteByte(src[i])
		i++
	}
	return out.String()
}

func parseEventModelingModel(src string, ctx *parseContext) (diagramModel, *Error) {
	clean := emStripBlockComments(src)
	m := &eventModelingModel{
		title:      ctx.Title,
		byID:       map[string]*emBox{},
		dataBlocks: map[string]string{},
	}

	lines := strings.Split(clean, "\n")
	started := false
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "eventmodeling") {
				started = true
				continue
			}
			return nil, syntaxError(DiagramEventModeling, src, 0, "Expected eventmodeling header", false, ctx.Origin)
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
		switch kw {
		case "title":
			m.title = strings.Trim(strings.TrimSpace(line[len(fields[0]):]), `"`)
		case "entity":
			if len(fields) >= 2 && !slices.Contains(m.entities, fields[1]) {
				m.entities = append(m.entities, fields[1])
			}
		case "data":
			// `data Name [`lang`] { ... }`
			if len(fields) >= 2 {
				name := fields[1]
				var body strings.Builder
				if _, afterRaw, ok := strings.Cut(line, "{"); ok {
					after := strings.TrimSpace(afterRaw)
					if before, ok := strings.CutSuffix(after, "}"); ok {
						body.WriteString(strings.TrimSpace(before))
					} else {
						if after != "" {
							body.WriteString(after + "\n")
						}
						for i+1 < len(lines) {
							i++
							ln := strings.TrimSpace(lines[i])
							if ln == "}" {
								break
							}
							body.WriteString(ln + "\n")
						}
					}
				}
				m.dataBlocks[name] = strings.TrimSpace(body.String())
			}
		case "note":
			if len(fields) >= 2 {
				target := fields[1]
				var body strings.Builder
				if _, afterRaw, ok := strings.Cut(line, "{"); ok {
					after := strings.TrimSpace(afterRaw)
					if before, ok := strings.CutSuffix(after, "}"); ok {
						body.WriteString(strings.TrimSpace(before))
					} else {
						if after != "" {
							body.WriteString(after + "\n")
						}
						for i+1 < len(lines) {
							i++
							ln := strings.TrimSpace(lines[i])
							if ln == "}" {
								break
							}
							body.WriteString(ln + " ")
						}
					}
				}
				m.notes = append(m.notes, emNote{targetID: target, body: strings.TrimSpace(body.String())})
			}
		case "gwt":
			target := ""
			if len(fields) >= 2 {
				target = fields[1]
			}
			spec := &emGWT{targetID: target}
			for i+1 < len(lines) {
				next := strings.TrimSpace(lines[i+1])
				if next == "" {
					break
				}
				nf := strings.Fields(next)
				nkw := strings.ToLower(nf[0])
				if nkw == "given" || nkw == "when" || nkw == "then" {
					rest := strings.TrimSpace(next[len(nf[0]):])
					switch nkw {
					case "given":
						spec.given = append(spec.given, rest)
					case "when":
						spec.when = append(spec.when, rest)
					case "then":
						spec.then = append(spec.then, rest)
					}
					i++
					continue
				}
				break
			}
			m.gwts = append(m.gwts, spec)
		case "tf", "rf":
			if len(fields) < 3 {
				continue
			}
			id := fields[1]
			if _, dup := m.byID[id]; dup {
				return nil, newError("duplicate event modeling id: "+id, ErrorSemantic).WithDiagramType(DiagramEventModeling)
			}
			// Extract inline `{ props }` and `[[DataRef]]` before splitting tokens
			rest := strings.TrimSpace(line[strings.Index(line, id)+len(id):])
			props := ""
			if lb := strings.Index(rest, "{"); lb >= 0 {
				if rb := strings.LastIndex(rest, "}"); rb > lb {
					props = strings.TrimSpace(rest[lb+1 : rb])
					rest = strings.TrimSpace(rest[:lb] + " " + rest[rb+1:])
				}
			}
			dataRef := ""
			if lb := strings.Index(rest, "[["); lb >= 0 {
				if rb := strings.Index(rest[lb+2:], "]]"); rb >= 0 {
					dataRef = strings.TrimSpace(rest[lb+2 : lb+2+rb])
					rest = strings.TrimSpace(rest[:lb] + " " + rest[lb+2+rb+2:])
				}
			}
			// Split `->> target` relations
			parts := strings.Split(rest, "->>")
			headFields := strings.Fields(strings.TrimSpace(parts[0]))
			kind := "evt"
			rawName := ""
			if len(headFields) >= 2 {
				k := strings.ToLower(headFields[0])
				switch k {
				case "ui", "cmd", "evt", "rmo", "pcr":
					kind = k
					rawName = strings.Join(headFields[1:], " ")
				default:
					rawName = strings.Join(headFields, " ")
				}
			} else if len(headFields) == 1 {
				rawName = headFields[0]
			}
			entity, name := "", rawName
			if e, n, ok := strings.Cut(rawName, "."); ok {
				entity, name = e, n
			}
			var targets []string
			for _, p := range parts[1:] {
				for tf := range strings.FieldsSeq(p) {
					targets = append(targets, tf)
				}
			}
			box := &emBox{
				id:       id,
				frame:    kw,
				kind:     kind,
				entity:   entity,
				name:     name,
				props:    props,
				dataRef:  dataRef,
				targets:  targets,
				colIndex: len(m.boxes),
			}
			m.boxes = append(m.boxes, box)
			m.byID[id] = box
		}
	}
	if !started {
		return nil, syntaxError(DiagramEventModeling, src, 0, "Expected eventmodeling header", false, ctx.Origin)
	}
	return m, nil
}

func emLaneForKind(kind string) (row int, label string) {
	switch kind {
	case "ui":
		return 0, "UI / Wireframes"
	case "cmd", "pcr":
		return 1, "Commands / Processors"
	case "rmo":
		return 2, "Read Models"
	default:
		return 3, "Domain Events"
	}
}

func emColorForKind(ctx *renderContext, kind string) string {
	switch kind {
	case "ui":
		return ctx.Theme.Surface()
	case "cmd":
		return ctx.Theme.SeriesColor(0, ctx.Palette)
	case "evt":
		return ctx.Theme.SeriesColor(1, ctx.Palette)
	case "rmo":
		return ctx.Theme.SeriesColor(2, ctx.Palette)
	default:
		return ctx.Theme.SeriesColor(3, ctx.Palette)
	}
}

func (m *eventModelingModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.82
	pad := spOptFloat(ctx.Options.Padding, 16.0)

	laneLabels := []string{"UI / Wireframes", "Commands / Processors", "Read Models", "Domain Events"}
	laneLabelW := 136.0
	colW, colGap := 132.0, 28.0
	rowH := 78.0
	cols := max(1, len(m.boxes))

	gridX := pad + laneLabelW
	gridY := pad
	gridW := float64(cols)*colW + float64(cols-1)*colGap + 24.0
	gridH := float64(len(laneLabels)) * rowH

	type boxPos struct {
		x, y, w, h float64
	}
	posByID := make(map[string]boxPos, len(m.boxes))
	for i, b := range m.boxes {
		laneRow, _ := emLaneForKind(b.kind)
		bx := gridX + 12.0 + float64(i)*(colW+colGap)
		by := gridY + float64(laneRow)*rowH + 13.0
		posByID[b.id] = boxPos{x: bx, y: by, w: colW, h: rowH - 26.0}
	}

	// Extra height below swimlanes for notes & Given / When / Then specs
	extraY := gridY + gridH + 18.0
	extraH := 0.0
	if len(m.notes) > 0 {
		extraH += float64(len(m.notes))*36.0 + 12.0
	}
	if len(m.gwts) > 0 {
		for _, g := range m.gwts {
			linesCount := 1 + len(g.given) + len(g.when) + len(g.then)
			extraH += float64(linesCount)*18.0 + 24.0
		}
	}

	totalW := pad + laneLabelW + gridW + pad
	totalH := extraY + extraH + pad

	var out strings.Builder
	// Swimlane rows
	for r, lbl := range laneLabels {
		ry := gridY + float64(r)*rowH
		bg := ctx.Theme.Surface()
		if r%2 == 1 {
			bg = ctx.Theme.Bg()
		}
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" fill="%s" stroke="%s" stroke-width="1"/>`,
			intNum(pad), intNum(ry), intNum(laneLabelW+gridW), intNum(rowH), bg, ctx.Theme.Border()))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="600" fill="%s" dominant-baseline="central">%s</text>`,
			intNum(pad+10), intNum(ry+rowH/2.0), intNum(small), ctx.Theme.Muted(), escText(lbl)))
	}

	// Relations (drawn under boxes)
	for _, b := range m.boxes {
		srcPos := posByID[b.id]
		for _, tid := range b.targets {
			dstPos, ok := posByID[tid]
			if !ok {
				continue
			}
			sx, sy := srcPos.x+srcPos.w/2.0, srcPos.y+srcPos.h/2.0
			ex, ey := dstPos.x+dstPos.w/2.0, dstPos.y+dstPos.h/2.0
			if ex < sx {
				sx = srcPos.x
				ex = dstPos.x + dstPos.w
			} else if ex > sx {
				sx = srcPos.x + srcPos.w
				ex = dstPos.x
			}
			mx := (sx + ex) / 2.0
			pathD := fmt.Sprintf("M %s %s C %s %s, %s %s, %s %s",
				intNum(sx), intNum(sy), intNum(mx), intNum(sy), intNum(mx), intNum(ey), intNum(ex), intNum(ey))
			out.WriteString(fmt.Sprintf(`<path d="%s" fill="none" stroke="%s" stroke-width="1.5"/>%s`,
				pathD, ctx.Theme.Line(), marker("arrow", ex, ey, ex-mx, 0, ctx.Theme.Line(), ctx.Theme.Bg())))
		}
	}

	// Boxes
	for _, b := range m.boxes {
		p := posByID[b.id]
		fill := emColorForKind(ctx, b.kind)
		out.WriteString(fmt.Sprintf(`<g class="pele-em-box pele-em-%s" data-id="%s">`, escText(b.kind), escText(b.id)))
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" fill-opacity="0.28" stroke="%s" stroke-width="1.5"/>`,
			intNum(p.x), intNum(p.y), intNum(p.w), intNum(p.h), fill, ctx.Theme.Border()))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">%s · %s</text>`,
			intNum(p.x+8), intNum(p.y+15), intNum(small*0.85), ctx.Theme.Muted(), escText(b.id), escText(strings.ToUpper(b.kind))))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="600" fill="%s">%s</text>`,
			intNum(p.x+8), intNum(p.y+33), intNum(small), ctx.Theme.Fg(), escText(b.name)))
		if b.dataRef != "" {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">[%s]</text>`,
				intNum(p.x+8), intNum(p.y+46), intNum(small*0.78), ctx.Theme.Accent(), escText(b.dataRef)))
		}
		out.WriteString(`</g>`)
	}

	// Notes & Given / When / Then cards
	cy := extraY
	for _, n := range m.notes {
		out.WriteString(fmt.Sprintf(`<g class="pele-em-note"><rect x="%s" y="%s" width="%s" height="28" rx="4" fill="%s" stroke="%s" stroke-dasharray="4 2"/>`,
			intNum(pad), intNum(cy), intNum(laneLabelW+gridW), ctx.Theme.Surface(), ctx.Theme.Border()))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s" dominant-baseline="central">Note (%s): %s</text></g>`,
			intNum(pad+10), intNum(cy+14), intNum(small), ctx.Theme.Fg(), escText(n.targetID), escText(n.body)))
		cy += 36.0
	}
	for _, g := range m.gwts {
		rows := 1 + len(g.given) + len(g.when) + len(g.then)
		h := float64(rows)*18.0 + 16.0
		out.WriteString(fmt.Sprintf(`<g class="pele-em-gwt"><rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" stroke="%s"/>`,
			intNum(pad), intNum(cy), intNum(laneLabelW+gridW), intNum(h), ctx.Theme.Surface(), ctx.Theme.Border()))
		ty := cy + 18.0
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="700" fill="%s">Given / When / Then (%s)</text>`,
			intNum(pad+10), intNum(ty), intNum(small), ctx.Theme.Fg(), escText(g.targetID)))
		ty += 18.0
		for _, s := range g.given {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">Given %s</text>`, intNum(pad+18), intNum(ty), intNum(small*0.92), ctx.Theme.Muted(), escText(s)))
			ty += 18.0
		}
		for _, s := range g.when {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">When %s</text>`, intNum(pad+18), intNum(ty), intNum(small*0.92), ctx.Theme.Fg(), escText(s)))
			ty += 18.0
		}
		for _, s := range g.then {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">Then %s</text>`, intNum(pad+18), intNum(ty), intNum(small*0.92), ctx.Theme.Accent(), escText(s)))
			ty += 18.0
		}
		out.WriteString(`</g>`)
		cy += h + 10.0
	}

	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("eventmodeling", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

package pele

import (
	"fmt"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func registerDiag_er() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramEr,
		Section: "er",
		Math:    true,
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
			return parseErDiagram(src, ctx)
		},
	})
}

type erAttribute struct {
	Type    string
	Name    string
	Keys    []string
	Comment string
}

type erEntity struct {
	ID         string
	Alias      string
	Attributes []erAttribute
	Classes    []string
	Styles     []string
}

type erCard uint8

const (
	erZeroOrOne erCard = iota
	erOnlyOne
	erZeroOrMore
	erOneOrMore
)

type erRelationship struct {
	EntityA     string
	EntityB     string
	CardA       erCard
	CardB       erCard
	Identifying bool
	Role        string
}

type erDb struct {
	Title         string
	AccTitle      string
	AccDescr      string
	Direction     string
	Entities      []*erEntity
	EntityByID    map[string]*erEntity
	Relationships []erRelationship
	ClassDefs     map[string]*flowClassDef
}

func (db *erDb) DiagramType() DiagramType { return DiagramEr }

func (db *erDb) ensureEntity(id string) *erEntity {
	if e, ok := db.EntityByID[id]; ok {
		return e
	}
	e := &erEntity{ID: id}
	db.Entities = append(db.Entities, e)
	db.EntityByID[id] = e
	return e
}

func (db *erDb) HitGraph() extractedModelGraph {
	nodes := make(map[string]modelNodeMeta, len(db.Entities))
	for _, e := range db.Entities {
		lbl := e.Alias
		if lbl == "" {
			lbl = e.ID
		}
		nodes[e.ID] = modelNodeMeta{ID: e.ID, Label: lbl}
	}
	edges := make([]modelEdgeMeta, 0, len(db.Relationships))
	for i, r := range db.Relationships {
		edges = append(edges, modelEdgeMeta{
			ID:     fmt.Sprintf("er-rel-%d", i),
			FromID: r.EntityA,
			ToID:   r.EntityB,
			Label:  r.Role,
		})
	}
	return extractedModelGraph{Nodes: nodes, Edges: edges}
}

func parseErDiagram(src string, ctx *parseContext) (*erDb, *Error) {
	db := &erDb{
		Title:      ctx.Title,
		Direction:  "TB",
		EntityByID: make(map[string]*erEntity),
		ClassDefs:  make(map[string]*flowClassDef),
	}
	lines := strings.Split(src, "\n")
	started := false
	var activeEnt *erEntity

	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(line, "erDiagram") {
				started = true
				continue
			}
			return nil, syntaxError(DiagramEr, src, 0, "Expected erDiagram header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := accTitleValue(line); v != "" {
				db.AccTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := accDescrValue(line); v != "" {
				db.AccDescr = v
			}
			continue
		}
		if rest, ok := cutKeyword(line, "direction"); ok {
			if dir := normalizeFlowDir(strings.TrimSpace(rest)); dir != "" {
				db.Direction = dir
			}
			continue
		}
		if line == "}" {
			activeEnt = nil
			continue
		}
		if activeEnt != nil {
			if attr, ok := parseErAttribute(line); ok {
				activeEnt.Attributes = append(activeEnt.Attributes, attr)
			}
			continue
		}
		if rest, ok := cutKeyword(line, "classDef"); ok {
			idx := strings.IndexAny(rest, " \t")
			if idx > 0 {
				name := strings.TrimSpace(rest[:idx])
				db.ClassDefs[name] = &flowClassDef{ID: name, Styles: splitStyleDecls(strings.TrimSpace(rest[idx+1:]))}
			}
			continue
		}
		if rest, ok := cutKeyword(line, "style"); ok {
			idx := strings.IndexAny(rest, " \t")
			if idx > 0 {
				e := db.ensureEntity(strings.TrimSpace(rest[:idx]))
				e.Styles = append(e.Styles, splitStyleDecls(strings.TrimSpace(rest[idx+1:]))...)
			}
			continue
		}
		if rest, ok := cutKeyword(line, "class"); ok {
			idx := strings.LastIndexAny(rest, " \t")
			if idx > 0 {
				clsName := strings.TrimSpace(rest[idx+1:])
				for id := range strings.SplitSeq(rest[:idx], ",") {
					if id = strings.TrimSpace(id); id != "" {
						e := db.ensureEntity(id)
						e.Classes = append(e.Classes, clsName)
					}
				}
			}
			continue
		}
		// Entity block: `CUSTOMER [alias] {`
		if before, ok := strings.CutSuffix(line, "{"); ok {
			head := strings.TrimSpace(before)
			id, alias := parseErEntityHeader(head)
			if id != "" {
				ent := db.ensureEntity(id)
				if alias != "" {
					ent.Alias = alias
				}
				activeEnt = ent
			}
			continue
		}
		// Relationship: `CUSTOMER ||--o{ ORDER : places`
		if rel, ok := parseErRelationship(line, db); ok {
			if len(db.Relationships) >= ctx.MaxEdges {
				return nil, newError(fmt.Sprintf("Maximum number of edges (%d) exceeded.", ctx.MaxEdges), ErrorLimit).WithDiagramType(DiagramEr)
			}
			db.Relationships = append(db.Relationships, rel)
			continue
		}
		// Standalone entity declaration
		id, alias := parseErEntityHeader(line)
		if id != "" {
			ent := db.ensureEntity(id)
			if alias != "" {
				ent.Alias = alias
			}
		}
	}
	return db, nil
}

func parseErEntityHeader(head string) (string, string) {
	if b := strings.IndexByte(head, '['); b > 0 && strings.HasSuffix(head, "]") {
		return strings.Trim(strings.TrimSpace(head[:b]), "\""), unquoteFlowText(strings.TrimSpace(head[b+1 : len(head)-1]))
	}
	return strings.Trim(strings.TrimSpace(head), "\""), ""
}

func parseErAttribute(line string) (erAttribute, bool) {
	comment := ""
	if q1 := strings.IndexByte(line, '"'); q1 >= 0 {
		if q2 := strings.LastIndexByte(line, '"'); q2 > q1 {
			comment = line[q1+1 : q2]
			line = strings.TrimSpace(line[:q1])
		}
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return erAttribute{}, false
	}
	attr := erAttribute{
		Type:    fields[0],
		Name:    fields[1],
		Comment: comment,
	}
	for _, tok := range fields[2:] {
		for k := range strings.SplitSeq(tok, ",") {
			if k = strings.TrimSpace(k); k != "" {
				attr.Keys = append(attr.Keys, k)
			}
		}
	}
	return attr, true
}

func parseErRelationship(line string, db *erDb) (erRelationship, bool) {
	head, role, hasColon := strings.Cut(line, ":")
	if !hasColon {
		return erRelationship{}, false
	}
	role = unquoteFlowText(strings.TrimSpace(role))
	// Find `--` or `..` connector
	identifying := true
	connIdx := strings.Index(head, "--")
	if connIdx < 0 {
		connIdx = strings.Index(head, "..")
		identifying = false
	}
	if connIdx < 2 {
		return erRelationship{}, false
	}
	leftAll := strings.TrimSpace(head[:connIdx])
	rightAll := strings.TrimSpace(head[connIdx+2:])
	leftSplit := strings.LastIndexAny(leftAll, " \t")
	rightSplit := strings.IndexAny(rightAll, " \t")
	if leftSplit <= 0 || rightSplit <= 0 {
		return erRelationship{}, false
	}
	entA := strings.Trim(strings.TrimSpace(leftAll[:leftSplit]), "\"")
	cardAStr := strings.TrimSpace(leftAll[leftSplit+1:])
	cardBStr := strings.TrimSpace(rightAll[:rightSplit])
	entB := strings.Trim(strings.TrimSpace(rightAll[rightSplit+1:]), "\"")
	if entA == "" || entB == "" {
		return erRelationship{}, false
	}
	db.ensureEntity(entA)
	db.ensureEntity(entB)
	return erRelationship{
		EntityA:     entA,
		EntityB:     entB,
		CardA:       parseErCard(cardAStr),
		CardB:       parseErCard(cardBStr),
		Identifying: identifying,
		Role:        role,
	}, true
}

func parseErCard(s string) erCard {
	hasMany := strings.ContainsAny(s, "{}")
	hasZero := strings.ContainsRune(s, 'o') || strings.ContainsRune(s, '0')
	if hasMany {
		if hasZero {
			return erZeroOrMore
		}
		return erOneOrMore
	}
	if hasZero {
		return erZeroOrOne
	}
	return erOnlyOne
}

// --- ER Diagram Renderer ---

func (db *erDb) Render(ctx *renderContext) (intRendered, *Error) {
	size := 14.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	attrSize := math.Max(size-1.5, 11.0)
	attrMeasurer := ctx.Measurer
	if ctx.Options != nil && ctx.Options.HasMonospace(MonoAttributes) {
		attrMeasurer = monoMeasurer{Inner: ctx.Measurer}
	}

	type erBox struct {
		titleLbl intLabel
		w, h     float64
		headH    float64
		rowH     float64
		colTypeW float64
		colNameW float64
		colKeyW  float64
		style    resolvedStyle
	}

	cnodes := make([]layout.CNode, len(db.Entities))
	idxByID := make(map[string]int, len(db.Entities))
	boxes := make([]erBox, len(db.Entities))

	for i, ent := range db.Entities {
		idxByID[ent.ID] = i
		compiled := compileFlowClasses(ent.Classes, db.ClassDefs)
		st := resolveCombinedStyle(compiled, ent.Styles)
		titleText := ent.Alias
		if titleText == "" {
			titleText = ent.ID
		}
		titleLbl := layoutLabel(titleText, false, ctx.Measurer, size, 260.0, TextStyleBold, ctx.Icons, ctx.Math)
		headH := math.Max(titleLbl.Height+14.0, 34.0)
		rowH := math.Round(attrSize*1.5) + 6.0
		var colTypeW, colNameW, colKeyW float64
		for _, a := range ent.Attributes {
			colTypeW = math.Max(colTypeW, attrMeasurer.Width(a.Type, attrSize, TextStyleNone))
			colNameW = math.Max(colNameW, attrMeasurer.Width(a.Name, attrSize, TextStyleNone))
			if len(a.Keys) > 0 {
				colKeyW = math.Max(colKeyW, attrMeasurer.Width(strings.Join(a.Keys, ","), attrSize, TextStyleBold))
			}
		}
		rowTotalW := 0.0
		if len(ent.Attributes) > 0 {
			rowTotalW = colTypeW + colNameW + 32.0
			if colKeyW > 0 {
				rowTotalW += colKeyW + 14.0
			}
		}
		w := math.Max(math.Max(titleLbl.Width+28.0, rowTotalW), 110.0)
		h := headH + float64(len(ent.Attributes))*rowH
		boxes[i] = erBox{
			titleLbl: titleLbl, w: w, h: h, headH: headH, rowH: rowH,
			colTypeW: colTypeW, colNameW: colNameW, colKeyW: colKeyW, style: st,
		}
		c := layout.NewCNode(w, h, -1)
		c.Seq = i
		c.Span = math.Max(0, w-24.0)
		cnodes[i] = c
	}

	var cedges []layout.CEdge
	var relLabels []intLabel
	for _, rel := range db.Relationships {
		s, ok1 := idxByID[rel.EntityA]
		d, ok2 := idxByID[rel.EntityB]
		if !ok1 || !ok2 {
			continue
		}
		lbl := layoutLabel(rel.Role, false, ctx.Measurer, attrSize, 200.0, TextStyleNone, ctx.Icons, ctx.Math)
		relLabels = append(relLabels, lbl)
		lw, lh := 0.0, 0.0
		if lbl.Width > 0 {
			lw, lh = lbl.Width+10.0, lbl.Height+4.0
		}
		cedges = append(cedges, layout.NewCEdge(s, d, 1, lw, lh))
	}

	rootDir := layout.Direction(db.Direction)
	opt := layout.DefaultLayeredOptions()
	opt.NodeSep = 54.0
	opt.RankSep = 68.0
	opt.HeadRoom = 14.0
	res := layout.CompoundLayout(cnodes, cedges, rootDir, opt)
	framed := frameCompoundLayout(cnodes, cedges, res, db.Title, size+2.0, 4000.0, ctx)

	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))

	var edgesOut, labelsOut strings.Builder
	for i, rel := range db.Relationships {
		if i >= len(cedges) || len(cedges[i].Route) < 6 {
			continue
		}
		ce := &cedges[i]
		path := routePath(ce.Route, "", 12.0, 12.0, nil, nil)
		dashAttr := ""
		if !rel.Identifying {
			dashAttr = ` stroke-dasharray="4 3"`
		}
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge" data-id="er-rel-%d"><path d="%s"%s/>%s%s</g>`,
			i, path.D, dashAttr,
			erCardMarker(rel.CardA, path.SX, path.SY, path.SDX, path.SDY, ctx.Theme),
			erCardMarker(rel.CardB, path.EX, path.EY, path.EDX, path.EDY, ctx.Theme),
		))
		if relLabels[i].Width > 0 {
			labelsOut.WriteString(edgeLabelSVG(fmt.Sprintf("er-rel-%d", i), &relLabels[i], ce.LabelX, ce.LabelY, "", ctx.Theme, ctx.Icons))
		}
	}
	appendEdgeLayers(&content, "", edgesOut.String(), "", labelsOut.String(), &attrSize, ctx.Theme)

	var nodesOut strings.Builder
	for i, ent := range db.Entities {
		c := &cnodes[i]
		b := &boxes[i]
		x0, y0 := -b.w/2.0, -b.h/2.0
		var box strings.Builder
		box.WriteString(fmt.Sprintf(`<rect %s%s fill="%s" stroke="%s"%s/>`,
			rectBox(x0, y0, b.w, b.h), ctx.Theme.RoundedStandalone(), ctx.Theme.Surface(), ctx.Theme.Border(), b.style.Shape))
		box.WriteString(labelSVG(&b.titleLbl, 0, y0+b.headH/2.0, b.style.Text, ctx.Theme, ctx.Icons))
		for ri, attr := range ent.Attributes {
			ry := y0 + b.headH + float64(ri)*b.rowH
			if ri%2 == 1 {
				box.WriteString(fmt.Sprintf(`<rect %s fill="%s" fill-opacity="0.45"/>`, rectBox(x0+1, ry, b.w-2, b.rowH), ctx.Theme.SurfaceAlt()))
			}
			box.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-opacity="0.5"/>`,
				intNum(x0), intNum(ry), intNum(x0+b.w), intNum(ry), ctx.Theme.Border()))
			ty := ry + b.rowH/2.0 + attrSize*0.35
			box.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
				intNum(x0+10.0), intNum(ty), intNum(attrSize), ctx.Theme.Muted(), intEsc(attr.Type)))
			box.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s">%s</text>`,
				intNum(x0+20.0+b.colTypeW), intNum(ty), intNum(attrSize), intEsc(attr.Name)))
			if len(attr.Keys) > 0 {
				box.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="bold" text-anchor="end" fill="%s">%s</text>`,
					intNum(x0+b.w-10.0), intNum(ty), intNum(attrSize-1.0), ctx.Theme.Accent(), intEsc(strings.Join(attr.Keys, ","))))
			}
		}
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-er-entity" data-id="%s" %s>%s</g>`,
			escText(ent.ID), translateAttr(c.X, c.Y), box.String()))
	}
	content.WriteString(fmt.Sprintf(`<g class="pele-nodes">%s</g>`, nodesOut.String()))

	return ctx.FinishPlain("er", framed.Width, framed.Height, size, accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, content.String()), nil
}

func erCardMarker(card erCard, x, y, dx, dy float64, theme *SvgTheme) string {
	nx, ny := -dy, dx
	line := func(dist, half float64) string {
		px, py := x-dx*dist, y-dy*dist
		return fmt.Sprintf("M%s,%sL%s,%s", intNum(px-nx*half), intNum(py-ny*half), intNum(px+nx*half), intNum(py+ny*half))
	}
	crow := func() string {
		bx, by := x-dx*10.0, y-dy*10.0
		return fmt.Sprintf("M%s,%sL%s,%sM%s,%sL%s,%sM%s,%sL%s,%s",
			intNum(bx), intNum(by), intNum(x), intNum(y),
			intNum(bx), intNum(by), intNum(x+nx*6.0), intNum(y+ny*6.0),
			intNum(bx), intNum(by), intNum(x-nx*6.0), intNum(y-ny*6.0))
	}
	circle := func(dist float64) string {
		return fmt.Sprintf(`<circle class="pele-marker" cx="%s" cy="%s" r="3.5" fill="%s" stroke="%s"/>`,
			intNum(x-dx*dist), intNum(y-dy*dist), theme.Bg(), theme.Line())
	}
	switch card {
	case erOnlyOne:
		return fmt.Sprintf(`<path class="pele-marker" d="%s%s" fill="none" stroke="%s"/>`, line(5.0, 5.5), line(9.0, 5.5), theme.Line())
	case erZeroOrOne:
		return fmt.Sprintf(`<path class="pele-marker" d="%s" fill="none" stroke="%s"/>%s`, line(5.0, 5.5), theme.Line(), circle(11.0))
	case erOneOrMore:
		return fmt.Sprintf(`<path class="pele-marker" d="%s%s" fill="none" stroke="%s"/>`, crow(), line(10.0, 5.5), theme.Line())
	case erZeroOrMore:
		return fmt.Sprintf(`<path class="pele-marker" d="%s" fill="none" stroke="%s"/>%s`, crow(), theme.Line(), circle(13.0))
	default:
		return ""
	}
}

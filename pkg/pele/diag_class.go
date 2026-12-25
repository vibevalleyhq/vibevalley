package pele

import (
	"fmt"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func registerDiag_class() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramClass,
		Section: "class",
		Math:    true,
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
			return parseClassDiagram(src, ctx)
		},
	})
}

type classNode struct {
	ID          string
	Label       string
	Annotations []string
	Members     []string
	Methods     []string
	Classes     []string
	Styles      []string
	Link        string
	Tooltip     string
	Namespace   string
}

type classRelEnd uint8

const (
	classRelNone classRelEnd = iota
	classRelAggregation
	classRelExtension
	classRelComposition
	classRelDependency
	classRelLollipop
)

type classRelation struct {
	ID1    string
	ID2    string
	Card1  string
	Card2  string
	End1   classRelEnd
	End2   classRelEnd
	Dashed bool
	Title  string
}

type classNote struct {
	ID   string
	For  string
	Text string
}

type classDb struct {
	Title      string
	AccTitle   string
	AccDescr   string
	Direction  string
	Classes    []*classNode
	ClassByID  map[string]*classNode
	Namespaces []string
	Relations  []classRelation
	Notes      []classNote
	ClassDefs  map[string]*flowClassDef
}

func (db *classDb) DiagramType() DiagramType { return DiagramClass }

func (db *classDb) ensureClass(id string) *classNode {
	if c, ok := db.ClassByID[id]; ok {
		return c
	}
	c := &classNode{
		ID:    id,
		Label: parseGenericTypes(id),
	}
	db.Classes = append(db.Classes, c)
	db.ClassByID[id] = c
	return c
}

func (db *classDb) HitGraph() extractedModelGraph {
	nodes := make(map[string]modelNodeMeta, len(db.Classes))
	for _, c := range db.Classes {
		nodes[c.ID] = modelNodeMeta{ID: c.ID, Label: c.Label, Link: c.Link}
	}
	edges := make([]modelEdgeMeta, 0, len(db.Relations))
	for i, rel := range db.Relations {
		edges = append(edges, modelEdgeMeta{
			ID:     fmt.Sprintf("class-rel-%d", i),
			FromID: rel.ID1,
			ToID:   rel.ID2,
			Label:  rel.Title,
		})
	}
	return extractedModelGraph{Nodes: nodes, Edges: edges}
}

func parseClassDiagram(src string, ctx *parseContext) (*classDb, *Error) {
	db := &classDb{
		Title:     ctx.Title,
		Direction: "TB",
		ClassByID: make(map[string]*classNode),
		ClassDefs: make(map[string]*flowClassDef),
	}
	lines := strings.Split(src, "\n")
	started := false
	var activeClass *classNode
	activeNamespace := ""
	nsSeen := make(map[string]bool)

	for li := range lines {
		line := strings.TrimSpace(lines[li])
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(line, "classDiagram") {
				started = true
				continue
			}
			return nil, syntaxError(DiagramClass, src, 0, "Expected classDiagram header", false, ctx.Origin)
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
			if activeClass != nil {
				activeClass = nil
			} else if activeNamespace != "" {
				activeNamespace = ""
			}
			continue
		}
		if activeClass != nil {
			addClassBodyLine(activeClass, line)
			continue
		}
		if rest, ok := cutKeyword(line, "namespace"); ok {
			ns := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "{"))
			if ns != "" {
				activeNamespace = ns
				if !nsSeen[ns] {
					nsSeen[ns] = true
					db.Namespaces = append(db.Namespaces, ns)
				}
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
				c := db.ensureClass(strings.TrimSpace(rest[:idx]))
				c.Styles = append(c.Styles, splitStyleDecls(strings.TrimSpace(rest[idx+1:]))...)
			}
			continue
		}
		if rest, ok := cutKeyword(line, "cssClass"); ok {
			fields := strings.Fields(rest)
			if len(fields) >= 2 {
				clsName := strings.Trim(fields[1], "\"")
				for id := range strings.SplitSeq(strings.Trim(fields[0], "\""), ",") {
					if id = strings.TrimSpace(id); id != "" {
						c := db.ensureClass(id)
						c.Classes = append(c.Classes, clsName)
					}
				}
			}
			continue
		}
		if rest, ok := cutKeyword(line, "link"); ok || strings.HasPrefix(line, "click ") {
			r := strings.TrimSpace(strings.TrimPrefix(line, "click "))
			if ok {
				r = strings.TrimSpace(rest)
			}
			tokens := splitClickTokens(r)
			if len(tokens) >= 2 {
				c := db.ensureClass(tokens[0])
				if len(tokens) >= 3 && strings.EqualFold(tokens[1], "href") {
					c.Link = safeURL(unquoteFlowText(tokens[2]))
				} else {
					c.Link = safeURL(unquoteFlowText(tokens[1]))
				}
			}
			continue
		}
		if rest, ok := cutKeywordCI(line, "note"); ok {
			parseClassNote(strings.TrimSpace(rest), db)
			continue
		}
		// Annotation: `<<interface>> Animal`
		if strings.HasPrefix(line, "<<") {
			if closeIdx := strings.Index(line, ">>"); closeIdx > 2 {
				ann := strings.TrimSpace(line[2:closeIdx])
				target := strings.TrimSpace(line[closeIdx+2:])
				if target != "" {
					c := db.ensureClass(target)
					c.Annotations = append(c.Annotations, ann)
					if activeNamespace != "" && c.Namespace == "" {
						c.Namespace = activeNamespace
					}
				}
				continue
			}
		}
		// Class declaration: `class Animal["Label"] {`
		if rest, ok := cutKeyword(line, "class"); ok {
			rest = strings.TrimSpace(rest)
			opens := strings.HasSuffix(rest, "{")
			if opens {
				rest = strings.TrimSpace(strings.TrimSuffix(rest, "{"))
			}
			idPart := rest
			labelOverride := ""
			if bStart := strings.IndexByte(rest, '['); bStart > 0 && strings.HasSuffix(rest, "]") {
				idPart = strings.TrimSpace(rest[:bStart])
				labelOverride = unquoteFlowText(strings.TrimSpace(rest[bStart+1 : len(rest)-1]))
			}
			idPart, clsSuffix, hasCls := strings.Cut(idPart, ":::")
			id := strings.TrimSpace(idPart)
			if id != "" {
				c := db.ensureClass(id)
				if labelOverride != "" {
					c.Label = labelOverride
				}
				if hasCls {
					c.Classes = append(c.Classes, strings.TrimSpace(clsSuffix))
				}
				if activeNamespace != "" && c.Namespace == "" {
					c.Namespace = activeNamespace
				}
				if opens {
					activeClass = c
				}
			}
			continue
		}
		// Relation line
		if rel, ok := parseClassRelation(line, db); ok {
			if len(db.Relations) >= ctx.MaxEdges {
				return nil, newError(fmt.Sprintf("Maximum number of edges (%d) exceeded.", ctx.MaxEdges), ErrorLimit).WithDiagramType(DiagramClass)
			}
			if activeNamespace != "" {
				if db.ClassByID[rel.ID1].Namespace == "" {
					db.ClassByID[rel.ID1].Namespace = activeNamespace
				}
				if db.ClassByID[rel.ID2].Namespace == "" {
					db.ClassByID[rel.ID2].Namespace = activeNamespace
				}
			}
			db.Relations = append(db.Relations, rel)
			continue
		}
		// Inline member: `BankAccount : +String owner`
		if colon := strings.IndexByte(line, ':'); colon > 0 && !strings.Contains(line, ":::") {
			id := strings.TrimSpace(line[:colon])
			member := strings.TrimSpace(line[colon+1:])
			if id != "" && member != "" {
				c := db.ensureClass(id)
				if activeNamespace != "" && c.Namespace == "" {
					c.Namespace = activeNamespace
				}
				addClassBodyLine(c, member)
			}
		}
	}
	return db, nil
}

func addClassBodyLine(c *classNode, line string) {
	if strings.HasPrefix(line, "<<") && strings.HasSuffix(line, ">>") && len(line) > 4 {
		c.Annotations = append(c.Annotations, strings.TrimSpace(line[2:len(line)-2]))
		return
	}
	formatted := parseGenericTypes(line)
	if strings.ContainsRune(formatted, '(') && strings.ContainsRune(formatted, ')') {
		c.Methods = append(c.Methods, formatted)
	} else {
		c.Members = append(c.Members, formatted)
	}
}

func parseClassNote(rest string, db *classDb) {
	// `note for ClassA "text"` or `note "text"`
	target := ""
	text := ""
	if strings.HasPrefix(strings.ToLower(rest), "for ") {
		after := strings.TrimSpace(rest[4:])
		if q := strings.IndexByte(after, '"'); q > 0 {
			target = strings.TrimSpace(after[:q])
			text = unquoteFlowText(strings.TrimSpace(after[q:]))
		}
	} else if strings.HasPrefix(rest, "\"") {
		text = unquoteFlowText(rest)
	}
	if text != "" {
		db.Notes = append(db.Notes, classNote{
			ID:   fmt.Sprintf("__class_note_%d", len(db.Notes)),
			For:  target,
			Text: text,
		})
	}
}

type classRelOp struct {
	sym    string
	end1   classRelEnd
	end2   classRelEnd
	dashed bool
}

var classRelOps = []classRelOp{
	{"<|..", classRelExtension, classRelNone, true},
	{"..|>", classRelNone, classRelExtension, true},
	{"<|--", classRelExtension, classRelNone, false},
	{"--|>", classRelNone, classRelExtension, false},
	{"*--", classRelComposition, classRelNone, false},
	{"--*", classRelNone, classRelComposition, false},
	{"*..", classRelComposition, classRelNone, true},
	{"..*", classRelNone, classRelComposition, true},
	{"o--", classRelAggregation, classRelNone, false},
	{"--o", classRelNone, classRelAggregation, false},
	{"o..", classRelAggregation, classRelNone, true},
	{"..o", classRelNone, classRelAggregation, true},
	{"<-->", classRelDependency, classRelDependency, false},
	{"<..>", classRelDependency, classRelDependency, true},
	{"-->", classRelNone, classRelDependency, false},
	{"<--", classRelDependency, classRelNone, false},
	{"..>", classRelNone, classRelDependency, true},
	{"<..", classRelDependency, classRelNone, true},
	{"()--", classRelLollipop, classRelNone, false},
	{"--()", classRelNone, classRelLollipop, false},
	{"--", classRelNone, classRelNone, false},
	{"..", classRelNone, classRelNone, true},
}

func parseClassRelation(line string, db *classDb) (classRelation, bool) {
	head, title, _ := strings.Cut(line, ":")
	title = strings.TrimSpace(title)
	for _, op := range classRelOps {
		idx := strings.Index(head, op.sym)
		if idx <= 0 {
			continue
		}
		leftPart := strings.TrimSpace(head[:idx])
		rightPart := strings.TrimSpace(head[idx+len(op.sym):])
		id1, card1 := splitClassEndAndCard(leftPart, true)
		id2, card2 := splitClassEndAndCard(rightPart, false)
		if id1 == "" || id2 == "" {
			continue
		}
		db.ensureClass(id1)
		db.ensureClass(id2)
		return classRelation{
			ID1:    id1,
			ID2:    id2,
			Card1:  card1,
			Card2:  card2,
			End1:   op.end1,
			End2:   op.end2,
			Dashed: op.dashed,
			Title:  title,
		}, true
	}
	return classRelation{}, false
}

func splitClassEndAndCard(part string, cardAtEnd bool) (string, string) {
	if cardAtEnd {
		if q := strings.IndexByte(part, '"'); q > 0 {
			return strings.TrimSpace(part[:q]), unquoteFlowText(strings.TrimSpace(part[q:]))
		}
		return part, ""
	}
	if strings.HasPrefix(part, "\"") {
		if endQ := strings.IndexByte(part[1:], '"'); endQ >= 0 {
			return strings.TrimSpace(part[endQ+2:]), part[1 : 1+endQ]
		}
	}
	return part, ""
}

// --- Class Diagram Renderer ---

func (db *classDb) Render(ctx *renderContext) (intRendered, *Error) {
	size := 14.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	memberSize := math.Max(size-1.5, 11.0)
	memberMeasurer := ctx.Measurer
	if ctx.Options != nil && ctx.Options.HasMonospace(MonoMembers) {
		memberMeasurer = monoMeasurer{Inner: ctx.Measurer}
	}

	type classBoxMetrics struct {
		titleLbl   intLabel
		annLbls    []intLabel
		memberLbls []intLabel
		methodLbls []intLabel
		headH      float64
		membersH   float64
		methodsH   float64
		w, h       float64
		style      resolvedStyle
	}

	var cnodes []layout.CNode
	idxByID := make(map[string]int)

	// Namespace group nodes first
	nsIndex := make(map[string]int)
	for _, ns := range db.Namespaces {
		lbl := layoutLabel(ns, false, ctx.Measurer, size, 300.0, TextStyleBold, nil, nil)
		c := groupCNode(nil, 20.0, lbl.Height+18.0, 20.0, lbl.Width+28.0)
		nsIndex[ns] = len(cnodes)
		cnodes = append(cnodes, c)
	}

	metrics := make([]classBoxMetrics, len(db.Classes))
	for i, cls := range db.Classes {
		compiled := compileFlowClasses(cls.Classes, db.ClassDefs)
		st := resolveCombinedStyle(compiled, cls.Styles)
		titleLbl := layoutLabel(cls.Label, false, ctx.Measurer, size, 260.0, TextStyleBold, ctx.Icons, ctx.Math)
		maxW := math.Max(titleLbl.Width+28.0, 110.0)
		headH := titleLbl.Height + 14.0
		var annLbls []intLabel
		for _, a := range cls.Annotations {
			al := layoutLabel("«"+a+"»", false, ctx.Measurer, memberSize, 260.0, TextStyleItalic, nil, nil)
			annLbls = append(annLbls, al)
			maxW = math.Max(maxW, al.Width+24.0)
			headH += al.Height + 2.0
		}
		var memLbls []intLabel
		memH := 0.0
		if len(cls.Members) > 0 {
			memH = 12.0
			for _, m := range cls.Members {
				ml := layoutLabel(m, false, memberMeasurer, memberSize, 320.0, TextStyleNone, nil, nil)
				memLbls = append(memLbls, ml)
				maxW = math.Max(maxW, ml.Width+24.0)
				memH += ml.Height + 2.0
			}
		}
		var methLbls []intLabel
		methH := 0.0
		if len(cls.Methods) > 0 {
			methH = 12.0
			for _, m := range cls.Methods {
				ml := layoutLabel(m, false, memberMeasurer, memberSize, 320.0, TextStyleNone, nil, nil)
				methLbls = append(methLbls, ml)
				maxW = math.Max(maxW, ml.Width+24.0)
				methH += ml.Height + 2.0
			}
		}
		totalH := headH + memH + methH
		if memH == 0 && methH == 0 {
			totalH = math.Max(totalH, 40.0)
		}
		metrics[i] = classBoxMetrics{
			titleLbl: titleLbl, annLbls: annLbls, memberLbls: memLbls, methodLbls: methLbls,
			headH: headH, membersH: memH, methodsH: methH, w: maxW, h: totalH, style: st,
		}
		parent := int32(-1)
		if cls.Namespace != "" {
			if p, ok := nsIndex[cls.Namespace]; ok {
				parent = int32(p)
			}
		}
		c := layout.NewCNode(maxW, totalH, parent)
		c.Seq = len(cnodes)
		c.Span = math.Max(0, maxW-24.0)
		idxByID[cls.ID] = len(cnodes)
		cnodes = append(cnodes, c)
	}

	noteStartIdx := len(cnodes)
	noteLabels := make([]intLabel, len(db.Notes))
	for i, note := range db.Notes {
		nl := layoutLabel(note.Text, false, ctx.Measurer, memberSize, 220.0, TextStyleNone, ctx.Icons, ctx.Math)
		noteLabels[i] = nl
		c := layout.NewCNode(nl.Width+24.0, nl.Height+18.0, -1)
		c.Seq = len(cnodes)
		idxByID[note.ID] = len(cnodes)
		cnodes = append(cnodes, c)
	}

	var cedges []layout.CEdge
	var relLabels []intLabel
	for _, rel := range db.Relations {
		s, ok1 := idxByID[rel.ID1]
		d, ok2 := idxByID[rel.ID2]
		if !ok1 || !ok2 {
			continue
		}
		lbl := layoutLabel(rel.Title, false, ctx.Measurer, memberSize, 200.0, TextStyleNone, ctx.Icons, ctx.Math)
		relLabels = append(relLabels, lbl)
		lw, lh := 0.0, 0.0
		if lbl.Width > 0 {
			lw, lh = lbl.Width+10.0, lbl.Height+4.0
		}
		cedges = append(cedges, layout.NewCEdge(s, d, 1, lw, lh))
	}
	for i, note := range db.Notes {
		if note.For != "" {
			if target, ok := idxByID[note.For]; ok {
				cedges = append(cedges, layout.NewCEdge(noteStartIdx+i, target, 1, 0, 0))
			}
		}
	}

	rootDir := layout.Direction(db.Direction)
	opt := layout.DefaultLayeredOptions()
	opt.NodeSep = 48.0
	opt.RankSep = 60.0
	opt.HeadRoom = 12.0
	res := layout.CompoundLayout(cnodes, cedges, rootDir, opt)
	framed := frameCompoundLayout(cnodes, cedges, res, db.Title, size+2.0, 4000.0, ctx)

	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))

	// Namespaces
	for ni, ns := range db.Namespaces {
		c := &cnodes[ni]
		lbl := layoutLabel(ns, false, ctx.Measurer, size, 300.0, TextStyleBold, nil, nil)
		content.WriteString(fmt.Sprintf(
			`<g class="pele-cluster" data-id="%s"><rect %s rx="4" fill="%s" fill-opacity="0.4" stroke="%s"/>%s</g>`,
			escText(ns), rectBox(c.X-c.W/2.0, c.Y-c.H/2.0, c.W, c.H), ctx.Theme.SurfaceAlt(), ctx.Theme.Border(),
			labelSVG(&lbl, c.X, c.Y-c.H/2.0+lbl.Height/2.0+6.0, fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted()), ctx.Theme, nil),
		))
	}

	// Relations
	var edgesOut, labelsOut strings.Builder
	for i, rel := range db.Relations {
		if i >= len(cedges) || len(cedges[i].Route) < 6 {
			continue
		}
		ce := &cedges[i]
		trim1 := classMarkerTrim(rel.End1)
		trim2 := classMarkerTrim(rel.End2)
		path := routePath(ce.Route, "", trim1, trim2, nil, nil)
		dashAttr := ""
		if rel.Dashed {
			dashAttr = ` stroke-dasharray="4 3"`
		}
		edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge" data-id="class-rel-%d"><path d="%s"%s/>%s%s</g>`,
			i, path.D, dashAttr,
			classMarkerSVG(rel.End1, path.SX, path.SY, path.SDX, path.SDY, ctx.Theme),
			classMarkerSVG(rel.End2, path.EX, path.EY, path.EDX, path.EDY, ctx.Theme),
		))
		if relLabels[i].Width > 0 {
			labelsOut.WriteString(edgeLabelSVG(fmt.Sprintf("class-rel-%d", i), &relLabels[i], ce.LabelX, ce.LabelY, "", ctx.Theme, ctx.Icons))
		}
	}
	for i := len(db.Relations); i < len(cedges); i++ {
		if len(cedges[i].Route) >= 6 {
			path := routePath(cedges[i].Route, "", 0, 0, nil, nil)
			edgesOut.WriteString(fmt.Sprintf(`<g class="pele-edge"><path d="%s" stroke-dasharray="3 3"/></g>`, path.D))
		}
	}
	appendEdgeLayers(&content, "", edgesOut.String(), "", labelsOut.String(), &memberSize, ctx.Theme)

	// Class boxes
	var nodesOut strings.Builder
	var links []LinkInfo
	for i, cls := range db.Classes {
		c := &cnodes[idxByID[cls.ID]]
		m := &metrics[i]
		x0, y0 := -m.w/2.0, -m.h/2.0
		var box strings.Builder
		box.WriteString(fmt.Sprintf(`<rect %s%s fill="%s" stroke="%s"%s/>`,
			rectBox(x0, y0, m.w, m.h), ctx.Theme.RoundedStandalone(), ctx.Theme.Surface(), ctx.Theme.Border(), m.style.Shape))
		curY := y0 + 6.0
		for ai := range m.annLbls {
			box.WriteString(labelSVG(&m.annLbls[ai], 0, curY+m.annLbls[ai].Height/2.0, fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted()), ctx.Theme, nil))
			curY += m.annLbls[ai].Height + 2.0
		}
		box.WriteString(labelSVG(&m.titleLbl, 0, curY+m.titleLbl.Height/2.0, m.style.Text, ctx.Theme, ctx.Icons))
		curY = y0 + m.headH
		if m.membersH > 0 {
			box.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s"/>`, intNum(x0), intNum(curY), intNum(x0+m.w), intNum(curY), ctx.Theme.Border()))
			my := curY + 6.0
			for mi := range m.memberLbls {
				box.WriteString(leftLabelSVG(&m.memberLbls[mi], x0+10.0, my, "", ctx.Theme))
				my += m.memberLbls[mi].Height + 2.0
			}
			curY += m.membersH
		}
		if m.methodsH > 0 {
			box.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s"/>`, intNum(x0), intNum(curY), intNum(x0+m.w), intNum(curY), ctx.Theme.Border()))
			my := curY + 6.0
			for mi := range m.methodLbls {
				box.WriteString(leftLabelSVG(&m.methodLbls[mi], x0+10.0, my, "", ctx.Theme))
				my += m.methodLbls[mi].Height + 2.0
			}
		}
		inner := box.String()
		if cls.Link != "" {
			inner = linked(inner, cls.Link, cls.ID, &links, ctx.Options, "")
		}
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-node pele-class" data-id="%s" %s>%s</g>`,
			escText(cls.ID), translateAttr(c.X, c.Y), inner))
	}

	// Notes
	for i, note := range db.Notes {
		c := &cnodes[noteStartIdx+i]
		nodesOut.WriteString(fmt.Sprintf(`<g class="pele-note" data-id="%s" %s><rect %s rx="3" fill="%s" stroke="%s"/>%s</g>`,
			escText(note.ID), translateAttr(c.X, c.Y), rectBox(-c.W/2.0, -c.H/2.0, c.W, c.H),
			ctx.Theme.SurfaceAlt(), ctx.Theme.Border(), labelSVG(&noteLabels[i], 0, 0, "", ctx.Theme, ctx.Icons)))
	}
	content.WriteString(fmt.Sprintf(`<g class="pele-nodes">%s</g>`, nodesOut.String()))

	return ctx.Finish("class", framed.Width, framed.Height, size, accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, content.String(), links), nil
}

func classMarkerTrim(end classRelEnd) float64 {
	switch end {
	case classRelExtension:
		return 11.0
	case classRelComposition, classRelAggregation:
		return 14.0
	case classRelDependency:
		return 8.0
	case classRelLollipop:
		return 9.0
	default:
		return 0
	}
}

func classMarkerSVG(end classRelEnd, x, y, dx, dy float64, theme *SvgTheme) string {
	nx, ny := -dy, dx
	switch end {
	case classRelExtension:
		bx, by := x-dx*11.0, y-dy*11.0
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%sZ" fill="%s" stroke="%s"/>`,
			intNum(x), intNum(y), intNum(bx+nx*6.0), intNum(by+ny*6.0), intNum(bx-nx*6.0), intNum(by-ny*6.0), theme.Bg(), theme.Line())
	case classRelComposition, classRelAggregation:
		mx, my := x-dx*7.0, y-dy*7.0
		bx, by := x-dx*14.0, y-dy*14.0
		fill := theme.Line()
		if end == classRelAggregation {
			fill = theme.Bg()
		}
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%sL%s,%sZ" fill="%s" stroke="%s"/>`,
			intNum(x), intNum(y), intNum(mx+nx*4.5), intNum(my+ny*4.5), intNum(bx), intNum(by), intNum(mx-nx*4.5), intNum(my-ny*4.5), fill, theme.Line())
	case classRelDependency:
		bx, by := x-dx*8.0, y-dy*8.0
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%s" fill="none" stroke="%s"/>`,
			intNum(bx+nx*5.0), intNum(by+ny*5.0), intNum(x), intNum(y), intNum(bx-nx*5.0), intNum(by-ny*5.0), theme.Line())
	case classRelLollipop:
		return fmt.Sprintf(`<circle class="pele-marker" cx="%s" cy="%s" r="4.5" fill="%s" stroke="%s"/>`,
			intNum(x-dx*4.5), intNum(y-dy*4.5), theme.Bg(), theme.Line())
	default:
		return ""
	}
}

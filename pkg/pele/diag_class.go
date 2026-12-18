package pele

import (
	"fmt"
	"math"
	"strings"

	"vibevalley.dev/vibevalley/pkg/pele/layout"
)

func registerDiag_class() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramClass,
		Section: "class",
		Math:    true,
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseClassDiagram(src, ctx)
		},
	})
}

type ClassNode struct {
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

type ClassRelEnd uint8

const (
	ClassRelNone ClassRelEnd = iota
	ClassRelAggregation
	ClassRelExtension
	ClassRelComposition
	ClassRelDependency
	ClassRelLollipop
)

type ClassRelation struct {
	ID1    string
	ID2    string
	Card1  string
	Card2  string
	End1   ClassRelEnd
	End2   ClassRelEnd
	Dashed bool
	Title  string
}

type ClassNote struct {
	ID   string
	For  string
	Text string
}

type ClassDb struct {
	Title      string
	AccTitle   string
	AccDescr   string
	Direction  string
	Classes    []*ClassNode
	ClassByID  map[string]*ClassNode
	Namespaces []string
	Relations  []ClassRelation
	Notes      []ClassNote
	ClassDefs  map[string]*FlowClassDef
}

func (db *ClassDb) DiagramType() DiagramType { return DiagramClass }

func (db *ClassDb) ensureClass(id string) *ClassNode {
	if c, ok := db.ClassByID[id]; ok {
		return c
	}
	c := &ClassNode{
		ID:    id,
		Label: ParseGenericTypes(id),
	}
	db.Classes = append(db.Classes, c)
	db.ClassByID[id] = c
	return c
}

func (db *ClassDb) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(db.Classes))
	for _, c := range db.Classes {
		nodes[c.ID] = ModelNodeMeta{ID: c.ID, Label: c.Label, Link: c.Link}
	}
	edges := make([]ModelEdgeMeta, 0, len(db.Relations))
	for i, rel := range db.Relations {
		edges = append(edges, ModelEdgeMeta{
			ID:     fmt.Sprintf("class-rel-%d", i),
			FromID: rel.ID1,
			ToID:   rel.ID2,
			Label:  rel.Title,
		})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

type classParserState struct {
	db          *ClassDb
	ctx         *ParseContext
	activeClass *ClassNode
	activeNs    string
	nsSeen      map[string]bool
}

func (s *classParserState) assignClassNamespace(c *ClassNode) {
	if s.activeNs != "" && c.Namespace == "" {
		c.Namespace = s.activeNs
	}
}

func (s *classParserState) handleMetaLine(line string) bool {
	if strings.HasPrefix(line, "accTitle") {
		if v := AccTitleValue(line); v != "" {
			s.db.AccTitle = v
		}
		return true
	}
	if strings.HasPrefix(line, "accDescr") {
		if v := AccDescrValue(line); v != "" {
			s.db.AccDescr = v
		}
		return true
	}
	if rest, ok := cutKeyword(line, "direction"); ok {
		if dir := normalizeFlowDir(strings.TrimSpace(rest)); dir != "" {
			s.db.Direction = dir
		}
		return true
	}
	return false
}

func parseClassDefSpec(rest string, db *ClassDb) {
	idx := strings.IndexAny(rest, " \t")
	if idx <= 0 {
		return
	}
	name := strings.TrimSpace(rest[:idx])
	db.ClassDefs[name] = &FlowClassDef{ID: name, Styles: splitStyleDecls(strings.TrimSpace(rest[idx+1:]))}
}

func parseClassStyleSpec(rest string, db *ClassDb) {
	idx := strings.IndexAny(rest, " \t")
	if idx <= 0 {
		return
	}
	c := db.ensureClass(strings.TrimSpace(rest[:idx]))
	c.Styles = append(c.Styles, splitStyleDecls(strings.TrimSpace(rest[idx+1:]))...)
}

func parseClassCSSSpec(rest string, db *ClassDb) {
	fields := strings.Fields(rest)
	if len(fields) < 2 {
		return
	}
	clsName := strings.Trim(fields[1], "\"")
	for id := range strings.SplitSeq(strings.Trim(fields[0], "\""), ",") {
		if id = strings.TrimSpace(id); id != "" {
			c := db.ensureClass(id)
			c.Classes = append(c.Classes, clsName)
		}
	}
}

func parseClassLinkSpec(r string, db *ClassDb) {
	tokens := splitClickTokens(r)
	if len(tokens) < 2 {
		return
	}
	c := db.ensureClass(tokens[0])
	if len(tokens) >= 3 && strings.EqualFold(tokens[1], "href") {
		c.Link = SafeURL(unquoteFlowText(tokens[2]))
	} else {
		c.Link = SafeURL(unquoteFlowText(tokens[1]))
	}
}

func (s *classParserState) handleDirectiveLine(line string) bool {
	if rest, ok := cutKeyword(line, "namespace"); ok {
		ns := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "{"))
		if ns != "" {
			s.activeNs = ns
			if !s.nsSeen[ns] {
				s.nsSeen[ns] = true
				s.db.Namespaces = append(s.db.Namespaces, ns)
			}
		}
		return true
	}
	if rest, ok := cutKeyword(line, "classDef"); ok {
		parseClassDefSpec(rest, s.db)
		return true
	}
	if rest, ok := cutKeyword(line, "style"); ok {
		parseClassStyleSpec(rest, s.db)
		return true
	}
	if rest, ok := cutKeyword(line, "cssClass"); ok {
		parseClassCSSSpec(rest, s.db)
		return true
	}
	if rest, ok := cutKeyword(line, "link"); ok || strings.HasPrefix(line, "click ") {
		r := strings.TrimSpace(strings.TrimPrefix(line, "click "))
		if ok {
			r = strings.TrimSpace(rest)
		}
		parseClassLinkSpec(r, s.db)
		return true
	}
	if rest, ok := cutKeywordCI(line, "note"); ok {
		parseClassNote(strings.TrimSpace(rest), s.db)
		return true
	}
	return false
}

func (s *classParserState) handleAnnotationLine(line string) bool {
	if !strings.HasPrefix(line, "<<") {
		return false
	}
	closeIdx := strings.Index(line, ">>")
	if closeIdx <= 2 {
		return false
	}
	ann := strings.TrimSpace(line[2:closeIdx])
	target := strings.TrimSpace(line[closeIdx+2:])
	if target != "" {
		c := s.db.ensureClass(target)
		c.Annotations = append(c.Annotations, ann)
		s.assignClassNamespace(c)
	}
	return true
}

func parseClassDeclSpec(rest string) (id, labelOverride, clsSuffix string, hasCls, opens bool) {
	rest = strings.TrimSpace(rest)
	opens = strings.HasSuffix(rest, "{")
	if opens {
		rest = strings.TrimSpace(strings.TrimSuffix(rest, "{"))
	}
	idPart := rest
	if bStart := strings.IndexByte(rest, '['); bStart > 0 && strings.HasSuffix(rest, "]") {
		idPart = strings.TrimSpace(rest[:bStart])
		labelOverride = unquoteFlowText(strings.TrimSpace(rest[bStart+1 : len(rest)-1]))
	}
	idPart, clsSuffix, hasCls = strings.Cut(idPart, ":::")
	id = strings.TrimSpace(idPart)
	return id, labelOverride, clsSuffix, hasCls, opens
}

func (s *classParserState) handleClassDeclLine(line string) bool {
	rest, ok := cutKeyword(line, "class")
	if !ok {
		return false
	}
	id, labelOverride, clsSuffix, hasCls, opens := parseClassDeclSpec(rest)
	if id != "" {
		c := s.db.ensureClass(id)
		if labelOverride != "" {
			c.Label = labelOverride
		}
		if hasCls {
			c.Classes = append(c.Classes, strings.TrimSpace(clsSuffix))
		}
		s.assignClassNamespace(c)
		if opens {
			s.activeClass = c
		}
	}
	return true
}

func (s *classParserState) handleRelationOrMemberLine(line string) *PeleError {
	if rel, ok := parseClassRelation(line, s.db); ok {
		if len(s.db.Relations) >= s.ctx.MaxEdges {
			return NewPeleError(fmt.Sprintf("Maximum number of edges (%d) exceeded.", s.ctx.MaxEdges), ErrorLimit).WithDiagramType(DiagramClass)
		}
		if s.activeNs != "" {
			if s.db.ClassByID[rel.ID1].Namespace == "" {
				s.db.ClassByID[rel.ID1].Namespace = s.activeNs
			}
			if s.db.ClassByID[rel.ID2].Namespace == "" {
				s.db.ClassByID[rel.ID2].Namespace = s.activeNs
			}
		}
		s.db.Relations = append(s.db.Relations, rel)
		return nil
	}
	if colon := strings.IndexByte(line, ':'); colon > 0 && !strings.Contains(line, ":::") {
		id := strings.TrimSpace(line[:colon])
		member := strings.TrimSpace(line[colon+1:])
		if id != "" && member != "" {
			c := s.db.ensureClass(id)
			s.assignClassNamespace(c)
			addClassBodyLine(c, member)
		}
	}
	return nil
}

func (s *classParserState) handleLine(line string) *PeleError {
	if s.handleMetaLine(line) {
		return nil
	}
	if line == "}" {
		if s.activeClass != nil {
			s.activeClass = nil
		} else if s.activeNs != "" {
			s.activeNs = ""
		}
		return nil
	}
	if s.activeClass != nil {
		addClassBodyLine(s.activeClass, line)
		return nil
	}
	if s.handleDirectiveLine(line) || s.handleAnnotationLine(line) || s.handleClassDeclLine(line) {
		return nil
	}
	return s.handleRelationOrMemberLine(line)
}

func parseClassDiagram(src string, ctx *ParseContext) (*ClassDb, *PeleError) {
	s := &classParserState{
		db: &ClassDb{
			Title:     ctx.Title,
			Direction: "TB",
			ClassByID: make(map[string]*ClassNode),
			ClassDefs: make(map[string]*FlowClassDef),
		},
		ctx:    ctx,
		nsSeen: make(map[string]bool),
	}
	lines := strings.Split(src, "\n")
	started := false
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
			return nil, SyntaxError(DiagramClass, src, 0, "Expected classDiagram header", false, ctx.Origin)
		}
		if err := s.handleLine(line); err != nil {
			return nil, err
		}
	}
	return s.db, nil
}

func addClassBodyLine(c *ClassNode, line string) {
	if strings.HasPrefix(line, "<<") && strings.HasSuffix(line, ">>") && len(line) > 4 {
		c.Annotations = append(c.Annotations, strings.TrimSpace(line[2:len(line)-2]))
		return
	}
	formatted := ParseGenericTypes(line)
	if strings.ContainsRune(formatted, '(') && strings.ContainsRune(formatted, ')') {
		c.Methods = append(c.Methods, formatted)
	} else {
		c.Members = append(c.Members, formatted)
	}
}

func parseClassNote(rest string, db *ClassDb) {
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
		db.Notes = append(db.Notes, ClassNote{
			ID:   fmt.Sprintf("__class_note_%d", len(db.Notes)),
			For:  target,
			Text: text,
		})
	}
}

type classRelOp struct {
	sym    string
	end1   ClassRelEnd
	end2   ClassRelEnd
	dashed bool
}

var classRelOps = []classRelOp{
	{"<|..", ClassRelExtension, ClassRelNone, true},
	{"..|>", ClassRelNone, ClassRelExtension, true},
	{"<|--", ClassRelExtension, ClassRelNone, false},
	{"--|>", ClassRelNone, ClassRelExtension, false},
	{"*--", ClassRelComposition, ClassRelNone, false},
	{"--*", ClassRelNone, ClassRelComposition, false},
	{"*..", ClassRelComposition, ClassRelNone, true},
	{"..*", ClassRelNone, ClassRelComposition, true},
	{"o--", ClassRelAggregation, ClassRelNone, false},
	{"--o", ClassRelNone, ClassRelAggregation, false},
	{"o..", ClassRelAggregation, ClassRelNone, true},
	{"..o", ClassRelNone, ClassRelAggregation, true},
	{"<-->", ClassRelDependency, ClassRelDependency, false},
	{"<..>", ClassRelDependency, ClassRelDependency, true},
	{"-->", ClassRelNone, ClassRelDependency, false},
	{"<--", ClassRelDependency, ClassRelNone, false},
	{"..>", ClassRelNone, ClassRelDependency, true},
	{"<..", ClassRelDependency, ClassRelNone, true},
	{"()--", ClassRelLollipop, ClassRelNone, false},
	{"--()", ClassRelNone, ClassRelLollipop, false},
	{"--", ClassRelNone, ClassRelNone, false},
	{"..", ClassRelNone, ClassRelNone, true},
}

func parseClassRelation(line string, db *ClassDb) (ClassRelation, bool) {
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
		return ClassRelation{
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
	return ClassRelation{}, false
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

func (db *ClassDb) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := 14.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	memberSize := math.Max(size-1.5, 11.0)
	memberMeasurer := ctx.Measurer
	if ctx.Options != nil && ctx.Options.HasMonospace(MonoMembers) {
		memberMeasurer = MonoMeasurer{Inner: ctx.Measurer}
	}

	type classBoxMetrics struct {
		titleLbl   Label
		annLbls    []Label
		memberLbls []Label
		methodLbls []Label
		headH      float64
		membersH   float64
		methodsH   float64
		w, h       float64
		style      ResolvedStyle
	}

	var cnodes []layout.CNode
	idxByID := make(map[string]int)

	// Namespace group nodes first
	nsIndex := make(map[string]int)
	for _, ns := range db.Namespaces {
		lbl := LayoutLabel(ns, false, ctx.Measurer, size, 300.0, TextStyleBold, nil, nil)
		c := GroupCNode(nil, 20.0, lbl.Height+18.0, 20.0, lbl.Width+28.0)
		nsIndex[ns] = len(cnodes)
		cnodes = append(cnodes, c)
	}

	metrics := make([]classBoxMetrics, len(db.Classes))
	for i, cls := range db.Classes {
		compiled := compileFlowClasses(cls.Classes, db.ClassDefs)
		st := ResolveCombinedStyle(compiled, cls.Styles)
		titleLbl := LayoutLabel(cls.Label, false, ctx.Measurer, size, 260.0, TextStyleBold, ctx.Icons, ctx.Math)
		maxW := math.Max(titleLbl.Width+28.0, 110.0)
		headH := titleLbl.Height + 14.0
		var annLbls []Label
		for _, a := range cls.Annotations {
			al := LayoutLabel("«"+a+"»", false, ctx.Measurer, memberSize, 260.0, TextStyleItalic, nil, nil)
			annLbls = append(annLbls, al)
			maxW = math.Max(maxW, al.Width+24.0)
			headH += al.Height + 2.0
		}
		var memLbls []Label
		memH := 0.0
		if len(cls.Members) > 0 {
			memH = 12.0
			for _, m := range cls.Members {
				ml := LayoutLabel(m, false, memberMeasurer, memberSize, 320.0, TextStyleNone, nil, nil)
				memLbls = append(memLbls, ml)
				maxW = math.Max(maxW, ml.Width+24.0)
				memH += ml.Height + 2.0
			}
		}
		var methLbls []Label
		methH := 0.0
		if len(cls.Methods) > 0 {
			methH = 12.0
			for _, m := range cls.Methods {
				ml := LayoutLabel(m, false, memberMeasurer, memberSize, 320.0, TextStyleNone, nil, nil)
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
	noteLabels := make([]Label, len(db.Notes))
	for i, note := range db.Notes {
		nl := LayoutLabel(note.Text, false, ctx.Measurer, memberSize, 220.0, TextStyleNone, ctx.Icons, ctx.Math)
		noteLabels[i] = nl
		c := layout.NewCNode(nl.Width+24.0, nl.Height+18.0, -1)
		c.Seq = len(cnodes)
		idxByID[note.ID] = len(cnodes)
		cnodes = append(cnodes, c)
	}

	var cedges []layout.CEdge
	var relLabels []Label
	for _, rel := range db.Relations {
		s, ok1 := idxByID[rel.ID1]
		d, ok2 := idxByID[rel.ID2]
		if !ok1 || !ok2 {
			continue
		}
		lbl := LayoutLabel(rel.Title, false, ctx.Measurer, memberSize, 200.0, TextStyleNone, ctx.Icons, ctx.Math)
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
	framed := FrameCompoundLayout(cnodes, cedges, res, db.Title, size+2.0, 4000.0, ctx)

	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))

	// Namespaces
	for ni, ns := range db.Namespaces {
		c := &cnodes[ni]
		lbl := LayoutLabel(ns, false, ctx.Measurer, size, 300.0, TextStyleBold, nil, nil)
		fmt.Fprintf(&content, `<g class="pele-cluster" data-id="%s"><rect %s rx="4" fill="%s" fill-opacity="0.4" stroke="%s"/>%s</g>`,
			EscText(ns), RectBox(c.X-c.W/2.0, c.Y-c.H/2.0, c.W, c.H), ctx.Theme.SurfaceAlt(), ctx.Theme.Border(),
			LabelSVG(&lbl, c.X, c.Y-c.H/2.0+lbl.Height/2.0+6.0, fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted()), ctx.Theme, nil))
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
		path := RoutePath(ce.Route, "", trim1, trim2, nil, nil)
		dashAttr := ""
		if rel.Dashed {
			dashAttr = ` stroke-dasharray="4 3"`
		}
		fmt.Fprintf(&edgesOut, `<g class="pele-edge" data-id="class-rel-%d"><path d="%s"%s/>%s%s</g>`,
			i, path.D, dashAttr,
			classMarkerSVG(rel.End1, path.SX, path.SY, path.SDX, path.SDY, ctx.Theme),
			classMarkerSVG(rel.End2, path.EX, path.EY, path.EDX, path.EDY, ctx.Theme))
		if relLabels[i].Width > 0 {
			labelsOut.WriteString(EdgeLabelSVG(fmt.Sprintf("class-rel-%d", i), &relLabels[i], ce.LabelX, ce.LabelY, "", ctx.Theme, ctx.Icons))
		}
	}
	for i := len(db.Relations); i < len(cedges); i++ {
		if len(cedges[i].Route) >= 6 {
			path := RoutePath(cedges[i].Route, "", 0, 0, nil, nil)
			fmt.Fprintf(&edgesOut, `<g class="pele-edge"><path d="%s" stroke-dasharray="3 3"/></g>`, path.D)
		}
	}
	AppendEdgeLayers(&content, "", edgesOut.String(), "", labelsOut.String(), &memberSize, ctx.Theme)

	// Class boxes
	var nodesOut strings.Builder
	var links []LinkInfo
	for i, cls := range db.Classes {
		c := &cnodes[idxByID[cls.ID]]
		m := &metrics[i]
		x0, y0 := -m.w/2.0, -m.h/2.0
		var box strings.Builder
		fmt.Fprintf(&box, `<rect %s%s fill="%s" stroke="%s"%s/>`,
			RectBox(x0, y0, m.w, m.h), ctx.Theme.RoundedStandalone(), ctx.Theme.Surface(), ctx.Theme.Border(), m.style.Shape)
		curY := y0 + 6.0
		for ai := range m.annLbls {
			box.WriteString(LabelSVG(&m.annLbls[ai], 0, curY+m.annLbls[ai].Height/2.0, fmt.Sprintf(` fill="%s"`, ctx.Theme.Muted()), ctx.Theme, nil))
			curY += m.annLbls[ai].Height + 2.0
		}
		box.WriteString(LabelSVG(&m.titleLbl, 0, curY+m.titleLbl.Height/2.0, m.style.Text, ctx.Theme, ctx.Icons))
		curY = y0 + m.headH
		if m.membersH > 0 {
			fmt.Fprintf(&box, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s"/>`, Num(x0), Num(curY), Num(x0+m.w), Num(curY), ctx.Theme.Border())
			my := curY + 6.0
			for mi := range m.memberLbls {
				box.WriteString(LeftLabelSVG(&m.memberLbls[mi], x0+10.0, my, "", ctx.Theme))
				my += m.memberLbls[mi].Height + 2.0
			}
			curY += m.membersH
		}
		if m.methodsH > 0 {
			fmt.Fprintf(&box, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s"/>`, Num(x0), Num(curY), Num(x0+m.w), Num(curY), ctx.Theme.Border())
			my := curY + 6.0
			for mi := range m.methodLbls {
				box.WriteString(LeftLabelSVG(&m.methodLbls[mi], x0+10.0, my, "", ctx.Theme))
				my += m.methodLbls[mi].Height + 2.0
			}
		}
		inner := box.String()
		if cls.Link != "" {
			inner = Linked(inner, cls.Link, cls.ID, &links, ctx.Options, "")
		}
		fmt.Fprintf(&nodesOut, `<g class="pele-node pele-class" data-id="%s" %s>%s</g>`,
			EscText(cls.ID), TranslateAttr(c.X, c.Y), inner)
	}

	// Notes
	for i, note := range db.Notes {
		c := &cnodes[noteStartIdx+i]
		fmt.Fprintf(&nodesOut, `<g class="pele-note" data-id="%s" %s><rect %s rx="3" fill="%s" stroke="%s"/>%s</g>`,
			EscText(note.ID), TranslateAttr(c.X, c.Y), RectBox(-c.W/2.0, -c.H/2.0, c.W, c.H),
			ctx.Theme.SurfaceAlt(), ctx.Theme.Border(), LabelSVG(&noteLabels[i], 0, 0, "", ctx.Theme, ctx.Icons))
	}
	fmt.Fprintf(&content, `<g class="pele-nodes">%s</g>`, nodesOut.String())

	return ctx.Finish("class", framed.Width, framed.Height, size, Accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, content.String(), links), nil
}

func classMarkerTrim(end ClassRelEnd) float64 {
	switch end {
	case ClassRelExtension:
		return 11.0
	case ClassRelComposition, ClassRelAggregation:
		return 14.0
	case ClassRelDependency:
		return 8.0
	case ClassRelLollipop:
		return 9.0
	default:
		return 0
	}
}

func classMarkerSVG(end ClassRelEnd, x, y, dx, dy float64, theme *SvgTheme) string {
	nx, ny := -dy, dx
	switch end {
	case ClassRelExtension:
		bx, by := x-dx*11.0, y-dy*11.0
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%sZ" fill="%s" stroke="%s"/>`,
			Num(x), Num(y), Num(bx+nx*6.0), Num(by+ny*6.0), Num(bx-nx*6.0), Num(by-ny*6.0), theme.Bg(), theme.Line())
	case ClassRelComposition, ClassRelAggregation:
		mx, my := x-dx*7.0, y-dy*7.0
		bx, by := x-dx*14.0, y-dy*14.0
		fill := theme.Line()
		if end == ClassRelAggregation {
			fill = theme.Bg()
		}
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%sL%s,%sZ" fill="%s" stroke="%s"/>`,
			Num(x), Num(y), Num(mx+nx*4.5), Num(my+ny*4.5), Num(bx), Num(by), Num(mx-nx*4.5), Num(my-ny*4.5), fill, theme.Line())
	case ClassRelDependency:
		bx, by := x-dx*8.0, y-dy*8.0
		return fmt.Sprintf(`<path class="pele-marker" d="M%s,%sL%s,%sL%s,%s" fill="none" stroke="%s"/>`,
			Num(bx+nx*5.0), Num(by+ny*5.0), Num(x), Num(y), Num(bx-nx*5.0), Num(by-ny*5.0), theme.Line())
	case ClassRelLollipop:
		return fmt.Sprintf(`<circle class="pele-marker" cx="%s" cy="%s" r="4.5" fill="%s" stroke="%s"/>`,
			Num(x-dx*4.5), Num(y-dy*4.5), theme.Bg(), theme.Line())
	default:
		return ""
	}
}

func registerDiag_er() {
	RegisterBuiltin(DiagramSpec{
		Type:    DiagramEr,
		Section: "er",
		Math:    true,
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseErDiagram(src, ctx)
		},
	})
}

type ErAttribute struct {
	Type    string
	Name    string
	Keys    []string
	Comment string
}

type ErEntity struct {
	ID         string
	Alias      string
	Attributes []ErAttribute
	Classes    []string
	Styles     []string
}

type ErCard uint8

const (
	ErZeroOrOne ErCard = iota
	ErOnlyOne
	ErZeroOrMore
	ErOneOrMore
)

type ErRelationship struct {
	EntityA     string
	EntityB     string
	CardA       ErCard
	CardB       ErCard
	Identifying bool
	Role        string
}

type ErDb struct {
	Title         string
	AccTitle      string
	AccDescr      string
	Direction     string
	Entities      []*ErEntity
	EntityByID    map[string]*ErEntity
	Relationships []ErRelationship
	ClassDefs     map[string]*FlowClassDef
}

func (db *ErDb) DiagramType() DiagramType { return DiagramEr }

func (db *ErDb) ensureEntity(id string) *ErEntity {
	if e, ok := db.EntityByID[id]; ok {
		return e
	}
	e := &ErEntity{ID: id}
	db.Entities = append(db.Entities, e)
	db.EntityByID[id] = e
	return e
}

func (db *ErDb) HitGraph() ExtractedModelGraph {
	nodes := make(map[string]ModelNodeMeta, len(db.Entities))
	for _, e := range db.Entities {
		lbl := e.Alias
		if lbl == "" {
			lbl = e.ID
		}
		nodes[e.ID] = ModelNodeMeta{ID: e.ID, Label: lbl}
	}
	edges := make([]ModelEdgeMeta, 0, len(db.Relationships))
	for i, r := range db.Relationships {
		edges = append(edges, ModelEdgeMeta{
			ID:     fmt.Sprintf("er-rel-%d", i),
			FromID: r.EntityA,
			ToID:   r.EntityB,
			Label:  r.Role,
		})
	}
	return ExtractedModelGraph{Nodes: nodes, Edges: edges}
}

func parseErDiagram(src string, ctx *ParseContext) (*ErDb, *PeleError) {
	db := &ErDb{
		Title:      ctx.Title,
		Direction:  "TB",
		EntityByID: make(map[string]*ErEntity),
		ClassDefs:  make(map[string]*FlowClassDef),
	}
	lines := strings.Split(src, "\n")
	started := false
	var activeEnt *ErEntity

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
			return nil, SyntaxError(DiagramEr, src, 0, "Expected erDiagram header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				db.AccTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := AccDescrValue(line); v != "" {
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
				db.ClassDefs[name] = &FlowClassDef{ID: name, Styles: splitStyleDecls(strings.TrimSpace(rest[idx+1:]))}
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
				return nil, NewPeleError(fmt.Sprintf("Maximum number of edges (%d) exceeded.", ctx.MaxEdges), ErrorLimit).WithDiagramType(DiagramEr)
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

func parseErAttribute(line string) (ErAttribute, bool) {
	comment := ""
	if q1 := strings.IndexByte(line, '"'); q1 >= 0 {
		if q2 := strings.LastIndexByte(line, '"'); q2 > q1 {
			comment = line[q1+1 : q2]
			line = strings.TrimSpace(line[:q1])
		}
	}
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return ErAttribute{}, false
	}
	attr := ErAttribute{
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

func parseErRelationship(line string, db *ErDb) (ErRelationship, bool) {
	head, role, hasColon := strings.Cut(line, ":")
	if !hasColon {
		return ErRelationship{}, false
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
		return ErRelationship{}, false
	}
	leftAll := strings.TrimSpace(head[:connIdx])
	rightAll := strings.TrimSpace(head[connIdx+2:])
	leftSplit := strings.LastIndexAny(leftAll, " \t")
	rightSplit := strings.IndexAny(rightAll, " \t")
	if leftSplit <= 0 || rightSplit <= 0 {
		return ErRelationship{}, false
	}
	entA := strings.Trim(strings.TrimSpace(leftAll[:leftSplit]), "\"")
	cardAStr := strings.TrimSpace(leftAll[leftSplit+1:])
	cardBStr := strings.TrimSpace(rightAll[:rightSplit])
	entB := strings.Trim(strings.TrimSpace(rightAll[rightSplit+1:]), "\"")
	if entA == "" || entB == "" {
		return ErRelationship{}, false
	}
	db.ensureEntity(entA)
	db.ensureEntity(entB)
	return ErRelationship{
		EntityA:     entA,
		EntityB:     entB,
		CardA:       parseErCard(cardAStr),
		CardB:       parseErCard(cardBStr),
		Identifying: identifying,
		Role:        role,
	}, true
}

func parseErCard(s string) ErCard {
	hasMany := strings.ContainsAny(s, "{}")
	hasZero := strings.ContainsRune(s, 'o') || strings.ContainsRune(s, '0')
	if hasMany {
		if hasZero {
			return ErZeroOrMore
		}
		return ErOneOrMore
	}
	if hasZero {
		return ErZeroOrOne
	}
	return ErOnlyOne
}

// --- ER Diagram Renderer ---

func (db *ErDb) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := 14.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	attrSize := math.Max(size-1.5, 11.0)
	attrMeasurer := ctx.Measurer
	if ctx.Options != nil && ctx.Options.HasMonospace(MonoAttributes) {
		attrMeasurer = MonoMeasurer{Inner: ctx.Measurer}
	}

	type erBox struct {
		titleLbl Label
		w, h     float64
		headH    float64
		rowH     float64
		colTypeW float64
		colNameW float64
		colKeyW  float64
		style    ResolvedStyle
	}

	cnodes := make([]layout.CNode, len(db.Entities))
	idxByID := make(map[string]int, len(db.Entities))
	boxes := make([]erBox, len(db.Entities))

	for i, ent := range db.Entities {
		idxByID[ent.ID] = i
		compiled := compileFlowClasses(ent.Classes, db.ClassDefs)
		st := ResolveCombinedStyle(compiled, ent.Styles)
		titleText := ent.Alias
		if titleText == "" {
			titleText = ent.ID
		}
		titleLbl := LayoutLabel(titleText, false, ctx.Measurer, size, 260.0, TextStyleBold, ctx.Icons, ctx.Math)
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
	var relLabels []Label
	for _, rel := range db.Relationships {
		s, ok1 := idxByID[rel.EntityA]
		d, ok2 := idxByID[rel.EntityB]
		if !ok1 || !ok2 {
			continue
		}
		lbl := LayoutLabel(rel.Role, false, ctx.Measurer, attrSize, 200.0, TextStyleNone, ctx.Icons, ctx.Math)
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
	framed := FrameCompoundLayout(cnodes, cedges, res, db.Title, size+2.0, 4000.0, ctx)

	var content strings.Builder
	content.WriteString(framed.TitleSVG(ctx))

	var edgesOut, labelsOut strings.Builder
	for i, rel := range db.Relationships {
		if i >= len(cedges) || len(cedges[i].Route) < 6 {
			continue
		}
		ce := &cedges[i]
		path := RoutePath(ce.Route, "", 12.0, 12.0, nil, nil)
		dashAttr := ""
		if !rel.Identifying {
			dashAttr = ` stroke-dasharray="4 3"`
		}
		fmt.Fprintf(&edgesOut, `<g class="pele-edge" data-id="er-rel-%d"><path d="%s"%s/>%s%s</g>`,
			i, path.D, dashAttr,
			erCardMarker(rel.CardA, path.SX, path.SY, path.SDX, path.SDY, ctx.Theme),
			erCardMarker(rel.CardB, path.EX, path.EY, path.EDX, path.EDY, ctx.Theme))
		if relLabels[i].Width > 0 {
			labelsOut.WriteString(EdgeLabelSVG(fmt.Sprintf("er-rel-%d", i), &relLabels[i], ce.LabelX, ce.LabelY, "", ctx.Theme, ctx.Icons))
		}
	}
	AppendEdgeLayers(&content, "", edgesOut.String(), "", labelsOut.String(), &attrSize, ctx.Theme)

	var nodesOut strings.Builder
	for i, ent := range db.Entities {
		c := &cnodes[i]
		b := &boxes[i]
		x0, y0 := -b.w/2.0, -b.h/2.0
		var box strings.Builder
		fmt.Fprintf(&box, `<rect %s%s fill="%s" stroke="%s"%s/>`,
			RectBox(x0, y0, b.w, b.h), ctx.Theme.RoundedStandalone(), ctx.Theme.Surface(), ctx.Theme.Border(), b.style.Shape)
		box.WriteString(LabelSVG(&b.titleLbl, 0, y0+b.headH/2.0, b.style.Text, ctx.Theme, ctx.Icons))
		for ri, attr := range ent.Attributes {
			ry := y0 + b.headH + float64(ri)*b.rowH
			if ri%2 == 1 {
				fmt.Fprintf(&box, `<rect %s fill="%s" fill-opacity="0.45"/>`, RectBox(x0+1, ry, b.w-2, b.rowH), ctx.Theme.SurfaceAlt())
			}
			fmt.Fprintf(&box, `<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-opacity="0.5"/>`,
				Num(x0), Num(ry), Num(x0+b.w), Num(ry), ctx.Theme.Border())
			ty := ry + b.rowH/2.0 + attrSize*0.35
			fmt.Fprintf(&box, `<text x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
				Num(x0+10.0), Num(ty), Num(attrSize), ctx.Theme.Muted(), Esc(attr.Type))
			fmt.Fprintf(&box, `<text x="%s" y="%s" font-size="%s">%s</text>`,
				Num(x0+20.0+b.colTypeW), Num(ty), Num(attrSize), Esc(attr.Name))
			if len(attr.Keys) > 0 {
				fmt.Fprintf(&box, `<text x="%s" y="%s" font-size="%s" font-weight="bold" text-anchor="end" fill="%s">%s</text>`,
					Num(x0+b.w-10.0), Num(ty), Num(attrSize-1.0), ctx.Theme.Accent(), Esc(strings.Join(attr.Keys, ",")))
			}
		}
		fmt.Fprintf(&nodesOut, `<g class="pele-node pele-er-entity" data-id="%s" %s>%s</g>`,
			EscText(ent.ID), TranslateAttr(c.X, c.Y), box.String())
	}
	fmt.Fprintf(&content, `<g class="pele-nodes">%s</g>`, nodesOut.String())

	return ctx.FinishPlain("er", framed.Width, framed.Height, size, Accessible{AccTitle: db.AccTitle, AccDescr: db.AccDescr}, content.String()), nil
}

func erCardMarker(card ErCard, x, y, dx, dy float64, theme *SvgTheme) string {
	nx, ny := -dy, dx
	line := func(dist, half float64) string {
		px, py := x-dx*dist, y-dy*dist
		return fmt.Sprintf("M%s,%sL%s,%s", Num(px-nx*half), Num(py-ny*half), Num(px+nx*half), Num(py+ny*half))
	}
	crow := func() string {
		bx, by := x-dx*10.0, y-dy*10.0
		return fmt.Sprintf("M%s,%sL%s,%sM%s,%sL%s,%sM%s,%sL%s,%s",
			Num(bx), Num(by), Num(x), Num(y),
			Num(bx), Num(by), Num(x+nx*6.0), Num(y+ny*6.0),
			Num(bx), Num(by), Num(x-nx*6.0), Num(y-ny*6.0))
	}
	circle := func(dist float64) string {
		return fmt.Sprintf(`<circle class="pele-marker" cx="%s" cy="%s" r="3.5" fill="%s" stroke="%s"/>`,
			Num(x-dx*dist), Num(y-dy*dist), theme.Bg(), theme.Line())
	}
	switch card {
	case ErOnlyOne:
		return fmt.Sprintf(`<path class="pele-marker" d="%s%s" fill="none" stroke="%s"/>`, line(5.0, 5.5), line(9.0, 5.5), theme.Line())
	case ErZeroOrOne:
		return fmt.Sprintf(`<path class="pele-marker" d="%s" fill="none" stroke="%s"/>%s`, line(5.0, 5.5), theme.Line(), circle(11.0))
	case ErOneOrMore:
		return fmt.Sprintf(`<path class="pele-marker" d="%s%s" fill="none" stroke="%s"/>`, crow(), line(10.0, 5.5), theme.Line())
	case ErZeroOrMore:
		return fmt.Sprintf(`<path class="pele-marker" d="%s" fill="none" stroke="%s"/>%s`, crow(), theme.Line(), circle(13.0))
	default:
		return ""
	}
}

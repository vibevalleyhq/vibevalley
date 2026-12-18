package pele

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func registerDiag_git() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramGitGraph,
		Section: "gitGraph",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseGitGraphModel(src, ctx)
		},
	})
}

type gitBranch struct {
	name  string
	order int
	head  int // commit index, -1 if empty
}

type gitCommit struct {
	id         string
	tag        string
	kind       string // NORMAL | REVERSE | HIGHLIGHT
	branch     string
	parents    []int
	cherryFrom int // -1 if none
	seq        int
}

type gitGraphModel struct {
	title, accTitle, accDescr string
	dir                       string // LR | TB | BT
	branches                  []*gitBranch
	branchByName              map[string]*gitBranch
	commits                   []*gitCommit
	commitByID                map[string]int
}

func (m *gitGraphModel) DiagramType() DiagramType { return DiagramGitGraph }

func gitParseKV(s string) map[string]string {
	out := map[string]string{}
	for i := 0; i < len(s); {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		start := i
		for i < len(s) && s[i] != ':' && s[i] != ' ' && s[i] != '\t' {
			i++
		}
		key := strings.ToLower(strings.TrimSpace(s[start:i]))
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) || s[i] != ':' {
			continue
		}
		i++ // skip ':'
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		var val string
		if s[i] == '"' || s[i] == '\'' {
			q := s[i]
			i++
			vs := i
			for i < len(s) && s[i] != q {
				i++
			}
			val = s[vs:i]
			if i < len(s) {
				i++
			}
		} else {
			vs := i
			for i < len(s) && s[i] != ' ' && s[i] != '\t' {
				i++
			}
			val = s[vs:i]
		}
		if key != "" {
			out[key] = val
		}
	}
	return out
}

func parseGitGraphModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	mainBranch := &gitBranch{name: "main", order: 0, head: -1}
	m := &gitGraphModel{
		title:        ctx.Title,
		dir:          "LR",
		branches:     []*gitBranch{mainBranch},
		branchByName: map[string]*gitBranch{"main": mainBranch},
		commitByID:   map[string]int{},
	}
	cur := mainBranch
	started := false
	autoSeq := 0

	addCommit := func(id, tag, kind string, parents []int, cherryFrom int) *gitCommit {
		if id == "" {
			autoSeq++
			id = fmt.Sprintf("c%d", autoSeq)
		}
		if kind == "" {
			kind = "NORMAL"
		}
		c := &gitCommit{
			id:         id,
			tag:        tag,
			kind:       strings.ToUpper(kind),
			branch:     cur.name,
			parents:    parents,
			cherryFrom: cherryFrom,
			seq:        len(m.commits),
		}
		idx := len(m.commits)
		m.commits = append(m.commits, c)
		m.commitByID[id] = idx
		cur.head = idx
		return c
	}

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			low := strings.ToLower(line)
			if strings.HasPrefix(low, "gitgraph") {
				started = true
				rest := strings.TrimSpace(strings.TrimSuffix(line[len("gitGraph"):], ":"))
				switch strings.ToUpper(rest) {
				case "TB", "TD":
					m.dir = "TB"
				case "BT":
					m.dir = "BT"
				default:
					m.dir = "LR"
				}
				continue
			}
			return nil, SyntaxError(DiagramGitGraph, src, 0, "Expected gitGraph header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := AccDescrValue(line); v != "" {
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
		case "commit":
			kv := gitParseKV(rest)
			var parents []int
			if cur.head >= 0 {
				parents = []int{cur.head}
			}
			addCommit(kv["id"], kv["tag"], kv["type"], parents, -1)
		case "branch":
			if len(fields) < 2 {
				continue
			}
			name := strings.Trim(fields[1], `"`)
			if _, exists := m.branchByName[name]; exists {
				return nil, NewPeleError("branch already exists: "+name, ErrorSemantic).WithDiagramType(DiagramGitGraph)
			}
			order := len(m.branches)
			kv := gitParseKV(strings.TrimSpace(rest[len(fields[1]):]))
			if os, ok := kv["order"]; ok {
				if v, err := strconv.Atoi(os); err == nil {
					order = v
				}
			}
			b := &gitBranch{name: name, order: order, head: cur.head}
			m.branches = append(m.branches, b)
			m.branchByName[name] = b
			cur = b
		case "checkout", "switch":
			if len(fields) < 2 {
				continue
			}
			name := strings.Trim(fields[1], `"`)
			b, ok := m.branchByName[name]
			if !ok {
				return nil, NewPeleError("unknown branch: "+name, ErrorSemantic).WithDiagramType(DiagramGitGraph)
			}
			cur = b
		case "merge":
			if len(fields) < 2 {
				continue
			}
			name := strings.Trim(fields[1], `"`)
			if name == cur.name {
				return nil, NewPeleError("cannot merge branch into itself: "+name, ErrorSemantic).WithDiagramType(DiagramGitGraph)
			}
			other, ok := m.branchByName[name]
			if !ok {
				return nil, NewPeleError("unknown merge branch: "+name, ErrorSemantic).WithDiagramType(DiagramGitGraph)
			}
			kv := gitParseKV(strings.TrimSpace(rest[len(fields[1]):]))
			var parents []int
			if cur.head >= 0 {
				parents = append(parents, cur.head)
			}
			if other.head >= 0 && other.head != cur.head {
				parents = append(parents, other.head)
			}
			addCommit(kv["id"], kv["tag"], kv["type"], parents, -1)
		case "cherry-pick":
			kv := gitParseKV(rest)
			srcID := kv["id"]
			srcIdx, ok := m.commitByID[srcID]
			if !ok {
				return nil, NewPeleError("unknown cherry-pick commit: "+srcID, ErrorSemantic).WithDiagramType(DiagramGitGraph)
			}
			var parents []int
			if cur.head >= 0 {
				parents = []int{cur.head}
			}
			addCommit("cp-"+srcID, kv["tag"], "NORMAL", parents, srcIdx)
		}
	}
	if !started {
		return nil, SyntaxError(DiagramGitGraph, src, 0, "Expected gitGraph header", false, ctx.Origin)
	}
	return m, nil
}

func (m *gitGraphModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.82
	pad := spOptFloat(ctx.Options.Padding, 20.0)

	ordered := slices.Clone(m.branches)
	slices.SortStableFunc(ordered, func(a, b *gitBranch) int {
		if a.order != b.order {
			return a.order - b.order
		}
		return 0
	})
	laneOf := make(map[string]int, len(ordered))
	for i, b := range ordered {
		laneOf[b.name] = i
	}

	nCommits := max(1, len(m.commits))
	nBranches := max(1, len(ordered))
	vertical := m.dir == "TB" || m.dir == "BT"

	const step = 68.0
	const laneGap = 56.0
	const labelSpace = 96.0

	pos := make([][2]float64, len(m.commits))
	var totalW, totalH float64
	if !vertical {
		totalW = pad*2 + labelSpace + float64(nCommits)*step + 24.0
		totalH = pad*2 + float64(nBranches)*laneGap + 28.0
		for i, c := range m.commits {
			lane := laneOf[c.branch]
			pos[i] = [2]float64{
				pad + labelSpace + float64(i)*step + 24.0,
				pad + 24.0 + float64(lane)*laneGap,
			}
		}
	} else {
		totalW = pad*2 + float64(nBranches)*laneGap + 80.0
		totalH = pad*2 + 48.0 + float64(nCommits)*step + 24.0
		for i, c := range m.commits {
			lane := laneOf[c.branch]
			idx := i
			if m.dir == "BT" {
				idx = len(m.commits) - 1 - i
			}
			pos[i] = [2]float64{
				pad + 44.0 + float64(lane)*laneGap,
				pad + 44.0 + float64(idx)*step,
			}
		}
	}

	var out strings.Builder
	// Branch guide rails & badges
	for i, b := range ordered {
		col := ctx.Theme.SeriesColor(i, ctx.Palette)
		if !vertical {
			y := pad + 24.0 + float64(i)*laneGap
			out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-opacity="0.35" stroke-width="2" stroke-dasharray="3 3"/>`,
				Num(pad+labelSpace), Num(y), Num(totalW-pad), Num(y), col))
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="22" rx="4" fill="%s" fill-opacity="0.22" stroke="%s"/>`,
				Num(pad), Num(y-11), Num(labelSpace-12), col, col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%s</text>`,
				Num(pad+(labelSpace-12)/2), Num(y), Num(small), ctx.Theme.Fg(), EscText(b.name)))
		} else {
			x := pad + 44.0 + float64(i)*laneGap
			out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-opacity="0.35" stroke-width="2" stroke-dasharray="3 3"/>`,
				Num(x), Num(pad+28), Num(x), Num(totalH-pad), col))
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="50" height="20" rx="4" fill="%s" fill-opacity="0.22" stroke="%s"/>`,
				Num(x-25), Num(pad), col, col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%s</text>`,
				Num(x), Num(pad+10), Num(small*0.9), ctx.Theme.Fg(), EscText(b.name)))
		}
	}

	// Commit parent edges & cherry-pick links
	for i, c := range m.commits {
		dst := pos[i]
		col := ctx.Theme.SeriesColor(laneOf[c.branch], ctx.Palette)
		for _, pIdx := range c.parents {
			src := pos[pIdx]
			mx, my := (src[0]+dst[0])/2.0, (src[1]+dst[1])/2.0
			var d string
			if !vertical {
				d = fmt.Sprintf("M %s %s C %s %s, %s %s, %s %s", Num(src[0]), Num(src[1]), Num(mx), Num(src[1]), Num(mx), Num(dst[1]), Num(dst[0]), Num(dst[1]))
			} else {
				d = fmt.Sprintf("M %s %s C %s %s, %s %s, %s %s", Num(src[0]), Num(src[1]), Num(src[0]), Num(my), Num(dst[0]), Num(my), Num(dst[0]), Num(dst[1]))
			}
			out.WriteString(fmt.Sprintf(`<path d="%s" fill="none" stroke="%s" stroke-width="2.5"/>`, d, col))
		}
		if c.cherryFrom >= 0 {
			src := pos[c.cherryFrom]
			out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5" stroke-dasharray="4 3"/>`,
				Num(src[0]), Num(src[1]), Num(dst[0]), Num(dst[1]), ctx.Theme.Accent()))
		}
	}

	// Commit dots, labels, and tags
	for i, c := range m.commits {
		p := pos[i]
		col := ctx.Theme.SeriesColor(laneOf[c.branch], ctx.Palette)
		out.WriteString(fmt.Sprintf(`<g class="pele-git-commit" data-id="%s">`, EscText(c.id)))
		switch c.kind {
		case "HIGHLIGHT":
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="16" height="16" rx="3" fill="%s" stroke="%s" stroke-width="2"/>`,
				Num(p[0]-8), Num(p[1]-8), col, ctx.Theme.Bg()))
		case "REVERSE":
			out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="8" fill="%s" stroke="%s" stroke-width="2"/>`, Num(p[0]), Num(p[1]), ctx.Theme.Bg(), col))
			out.WriteString(fmt.Sprintf(`<path d="M %s %s L %s %s M %s %s L %s %s" stroke="%s" stroke-width="1.6"/>`,
				Num(p[0]-4), Num(p[1]-4), Num(p[0]+4), Num(p[1]+4), Num(p[0]+4), Num(p[1]-4), Num(p[0]-4), Num(p[1]+4), col))
		default:
			out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="7.5" fill="%s" stroke="%s" stroke-width="2"/>`, Num(p[0]), Num(p[1]), col, ctx.Theme.Bg()))
		}
		if !vertical {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
				Num(p[0]), Num(p[1]+21), Num(small*0.9), ctx.Theme.Muted(), EscText(c.id)))
			if c.tag != "" {
				tw := ctx.Measurer.Width(c.tag, small*0.85, TextStyleNone) + 12
				out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="16" rx="3" fill="%s" stroke="%s"/>`,
					Num(p[0]-tw/2), Num(p[1]-28), Num(tw), ctx.Theme.Surface(), ctx.Theme.Border()))
				out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
					Num(p[0]), Num(p[1]-20), Num(small*0.85), ctx.Theme.Fg(), EscText(c.tag)))
			}
		} else {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
				Num(p[0]+14), Num(p[1]), Num(small*0.9), ctx.Theme.Muted(), EscText(c.id)))
			if c.tag != "" {
				out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">[%s]</text>`,
					Num(p[0]+14), Num(p[1]-14), Num(small*0.82), ctx.Theme.Accent(), EscText(c.tag)))
			}
		}
		out.WriteString(`</g>`)
	}

	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("gitGraph", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_timeline() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramTimeline,
		Section: "timeline",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseTimelineModel(src, ctx)
		},
	})
}

type tlPeriod struct {
	label  string
	events []string
}

type tlSection struct {
	name    string
	periods []*tlPeriod
}

type timelineModel struct {
	title, accTitle, accDescr string
	sections                  []*tlSection
}

func (m *timelineModel) DiagramType() DiagramType { return DiagramTimeline }

func parseTimelineModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &timelineModel{title: ctx.Title}
	started := false
	var curSec *tlSection
	var curPer *tlPeriod

	ensureSec := func() *tlSection {
		if curSec == nil {
			curSec = &tlSection{}
			m.sections = append(m.sections, curSec)
		}
		return curSec
	}

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "timeline") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramTimeline, src, 0, "Expected timeline header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := AccDescrValue(line); v != "" {
				m.accDescr = v
			}
			continue
		}
		low := strings.ToLower(line)
		if strings.HasPrefix(low, "title ") {
			m.title = strings.Trim(strings.TrimSpace(line[len("title "):]), `"`)
			continue
		}
		if strings.HasPrefix(low, "section ") {
			curSec = &tlSection{name: strings.TrimSpace(line[len("section "):])}
			m.sections = append(m.sections, curSec)
			curPer = nil
			continue
		}
		if rest, ok := strings.CutPrefix(line, ":"); ok {
			if curPer != nil {
				for part := range strings.SplitSeq(rest, ":") {
					if ev := strings.TrimSpace(part); ev != "" {
						curPer.events = append(curPer.events, ev)
					}
				}
			}
			continue
		}
		parts := strings.Split(line, ":")
		per := &tlPeriod{label: strings.TrimSpace(parts[0])}
		for _, p := range parts[1:] {
			if ev := strings.TrimSpace(p); ev != "" {
				per.events = append(per.events, ev)
			}
		}
		ensureSec().periods = append(curSec.periods, per)
		curPer = per
	}
	if !started {
		return nil, SyntaxError(DiagramTimeline, src, 0, "Expected timeline header", false, ctx.Origin)
	}
	return m, nil
}

func (m *timelineModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.86
	pad := spOptFloat(ctx.Options.Padding, 18.0)

	const colW = 152.0
	const colGap = 16.0
	const secGap = 24.0
	const secH = 34.0
	const perH = 36.0
	const evH = 34.0
	const evGap = 10.0

	hasSecHeader := false
	maxEv := 0
	for _, s := range m.sections {
		if s.name != "" {
			hasSecHeader = true
		}
		for _, p := range s.periods {
			maxEv = max(maxEv, len(p.events))
		}
	}

	perY := pad
	if hasSecHeader {
		perY += secH + 14.0
	}
	axisY := perY + perH + 14.0
	evStartY := axisY + 18.0

	var out strings.Builder
	curX := pad
	for si, sec := range m.sections {
		col := ctx.Theme.SeriesColor(si, ctx.Palette)
		nPer := max(1, len(sec.periods))
		secW := float64(nPer)*colW + float64(nPer-1)*colGap

		if sec.name != "" {
			out.WriteString(fmt.Sprintf(`<g class="pele-timeline-section"><rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" fill-opacity="0.22" stroke="%s" stroke-width="1.3"/>`,
				Num(curX), Num(pad), Num(secW), Num(secH), col, col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text></g>`,
				Num(curX+secW/2.0), Num(pad+secH/2.0), Num(size), ctx.Theme.Fg(), EscText(sec.name)))
		}

		for pi, per := range sec.periods {
			px := curX + float64(pi)*(colW+colGap)
			out.WriteString(fmt.Sprintf(`<g class="pele-timeline-period"><rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" stroke="%s" stroke-width="1.3"/>`,
				Num(px), Num(perY), Num(colW), Num(perH), ctx.Theme.Surface(), col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%s</text></g>`,
				Num(px+colW/2.0), Num(perY+perH/2.0), Num(small), ctx.Theme.Fg(), EscText(per.label)))

			if len(per.events) > 0 {
				stemEnd := evStartY + float64(len(per.events)-1)*(evH+evGap) + evH/2.0
				out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="3 3" stroke-width="1.2"/>`,
					Num(px+colW/2.0), Num(axisY), Num(px+colW/2.0), Num(stemEnd), ctx.Theme.Border()))
			}
			for ei, ev := range per.events {
				ey := evStartY + float64(ei)*(evH+evGap)
				out.WriteString(fmt.Sprintf(`<g class="pele-timeline-event"><rect x="%s" y="%s" width="%s" height="%s" rx="5" fill="%s" fill-opacity="0.14" stroke="%s" stroke-width="1"/>`,
					Num(px+6), Num(ey), Num(colW-12), Num(evH), col, ctx.Theme.Border()))
				out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" fill="%s">%s</text></g>`,
					Num(px+colW/2.0), Num(ey+evH/2.0), Num(small*0.92), ctx.Theme.Fg(), EscText(ev)))
			}
		}
		curX += secW + secGap
	}

	totalW := max(240.0, curX-secGap+pad)
	// Horizontal timeline bar with arrowhead
	out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="2"/>%s`,
		Num(pad), Num(axisY), Num(totalW-pad), Num(axisY), ctx.Theme.Line(),
		Marker("arrow", totalW-pad, axisY, 1, 0, ctx.Theme.Line(), ctx.Theme.Bg())))

	totalH := evStartY + float64(max(1, maxEv))*(evH+evGap) + pad
	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("timeline", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_journey() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramJourney,
		Section: "journey",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseJourneyModel(src, ctx)
		},
	})
}

type journeyTask struct {
	name   string
	score  int
	actors []string
}

type journeySection struct {
	name  string
	tasks []journeyTask
}

type journeyModel struct {
	title, accTitle, accDescr string
	sections                  []*journeySection
	actors                    []string
}

func (m *journeyModel) DiagramType() DiagramType { return DiagramJourney }

func parseJourneyModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &journeyModel{title: ctx.Title}
	started := false
	var curSec *journeySection

	ensureSec := func() *journeySection {
		if curSec == nil {
			curSec = &journeySection{}
			m.sections = append(m.sections, curSec)
		}
		return curSec
	}

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "journey") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramJourney, src, 0, "Expected journey header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := AccDescrValue(line); v != "" {
				m.accDescr = v
			}
			continue
		}
		low := strings.ToLower(line)
		if strings.HasPrefix(low, "title ") {
			m.title = strings.Trim(strings.TrimSpace(line[len("title "):]), `"`)
			continue
		}
		if strings.HasPrefix(low, "section ") {
			curSec = &journeySection{name: strings.TrimSpace(line[len("section "):])}
			m.sections = append(m.sections, curSec)
			continue
		}
		// Task: `Install CLI: 5: Dev, CI`
		parts := strings.Split(line, ":")
		if len(parts) >= 2 {
			score, err := strconv.Atoi(strings.TrimSpace(parts[1]))
			if err != nil {
				score = 3
			}
			score = min(5, max(1, score))
			var actors []string
			if len(parts) >= 3 {
				for a := range strings.SplitSeq(parts[2], ",") {
					if name := strings.TrimSpace(a); name != "" {
						actors = append(actors, name)
						if !slices.Contains(m.actors, name) {
							m.actors = append(m.actors, name)
						}
					}
				}
			}
			ensureSec().tasks = append(curSec.tasks, journeyTask{
				name:   strings.TrimSpace(parts[0]),
				score:  score,
				actors: actors,
			})
		}
	}
	if !started {
		return nil, SyntaxError(DiagramJourney, src, 0, "Expected journey header", false, ctx.Origin)
	}
	return m, nil
}

func (m *journeyModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.85
	pad := spOptFloat(ctx.Options.Padding, 18.0)

	const taskW = 148.0
	const taskGap = 16.0
	const secGap = 22.0
	const secH = 34.0
	const taskH = 44.0
	const trackH = 140.0

	legendW := 0.0
	if len(m.actors) > 0 {
		legendW = 112.0
	}
	startX := pad + legendW
	taskY := pad + secH + 14.0
	trackTop := taskY + taskH + 22.0
	trackBot := trackTop + trackH
	midY := (trackTop + trackBot) / 2.0

	actorColor := func(name string) string {
		idx := max(0, slices.Index(m.actors, name))
		return ctx.Theme.SeriesColor(idx, ctx.Palette)
	}

	var out strings.Builder
	// Actor legend on the left
	for i, a := range m.actors {
		ly := pad + 20.0 + float64(i)*22.0
		out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="6" fill="%s"/>`, Num(pad+8), Num(ly), actorColor(a)))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
			Num(pad+20), Num(ly), Num(small), ctx.Theme.Fg(), EscText(a)))
	}

	curX := startX
	type scorePt struct {
		x, y  float64
		score int
	}
	var pts []scorePt

	for si, sec := range m.sections {
		col := ctx.Theme.SeriesColor(si, ctx.Palette)
		nTasks := max(1, len(sec.tasks))
		secW := float64(nTasks)*taskW + float64(nTasks-1)*taskGap

		if sec.name != "" {
			out.WriteString(fmt.Sprintf(`<g class="pele-journey-section"><rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" fill-opacity="0.22" stroke="%s" stroke-width="1.3"/>`,
				Num(curX), Num(pad), Num(secW), Num(secH), col, col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text></g>`,
				Num(curX+secW/2.0), Num(pad+secH/2.0), Num(size), ctx.Theme.Fg(), EscText(sec.name)))
		}

		for ti, tk := range sec.tasks {
			tx := curX + float64(ti)*(taskW+taskGap)
			cx := tx + taskW/2.0
			sy := trackBot - float64(tk.score-1)/4.0*trackH
			pts = append(pts, scorePt{x: cx, y: sy, score: tk.score})

			out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-dasharray="3 3" stroke-width="1.1"/>`,
				Num(cx), Num(taskY+taskH), Num(cx), Num(trackBot), ctx.Theme.Border()))
			out.WriteString(fmt.Sprintf(`<g class="pele-journey-task"><rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" stroke="%s" stroke-width="1.2"/>`,
				Num(tx), Num(taskY), Num(taskW), Num(taskH), ctx.Theme.Surface(), ctx.Theme.Border()))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
				Num(cx), Num(taskY+taskH/2.0), Num(small), ctx.Theme.Fg(), EscText(tk.name)))

			for ai, a := range tk.actors {
				out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="5" fill="%s" stroke="%s" stroke-width="1.2"/>`,
					Num(tx+12+float64(ai)*12), Num(taskY), actorColor(a), ctx.Theme.Bg()))
			}
			out.WriteString(`</g>`)
		}
		curX += secW + secGap
	}

	totalW := max(260.0, curX-secGap+pad)
	// Horizontal midline across score track
	out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5"/>`,
		Num(startX), Num(midY), Num(totalW-pad), Num(midY), ctx.Theme.Line()))

	// Score polyline + mood circles
	if len(pts) > 1 {
		var path strings.Builder
		for i, p := range pts {
			cmd := "L"
			if i == 0 {
				cmd = "M"
			}
			path.WriteString(fmt.Sprintf("%s %s %s ", cmd, Num(p.x), Num(p.y)))
		}
		out.WriteString(fmt.Sprintf(`<path d="%s" fill="none" stroke="%s" stroke-width="2"/>`, strings.TrimSpace(path.String()), ctx.Theme.Accent()))
	}
	for _, p := range pts {
		out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="10" fill="%s" stroke="%s" stroke-width="1.6"/>`,
			Num(p.x), Num(p.y), ctx.Theme.Surface(), ctx.Theme.Accent()))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%d</text>`,
			Num(p.x), Num(p.y), Num(small*0.85), ctx.Theme.Fg(), p.score))
	}

	totalH := trackBot + 24.0 + pad
	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("journey", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

func registerDiag_kanban() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramKanban,
		Section: "kanban",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			return parseKanbanModel(src, ctx)
		},
	})
}

type kanbanCard struct {
	id       string
	label    string
	assigned string
	ticket   string
	priority string
}

type kanbanCol struct {
	id    string
	title string
	cards []*kanbanCard
}

type kanbanModel struct {
	title, accTitle, accDescr string
	ticketBaseURL             string
	cols                      []*kanbanCol
}

func (m *kanbanModel) DiagramType() DiagramType { return DiagramKanban }

func kanbanIndent(raw string) int {
	n := 0
	for _, r := range raw {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 4
		} else {
			break
		}
	}
	return n
}

func kanbanParseNode(line string) (id, label string, meta map[string]string) {
	meta = map[string]string{}
	if idx := strings.Index(line, "@{"); idx >= 0 {
		if end := strings.LastIndex(line, "}"); end > idx {
			inner := line[idx+2 : end]
			for pair := range strings.SplitSeq(inner, ",") {
				if k, v, ok := strings.Cut(pair, ":"); ok {
					meta[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `"'`)
				}
			}
			line = strings.TrimSpace(line[:idx])
		}
	}
	if lb := strings.Index(line, "["); lb >= 0 {
		if rb := strings.LastIndex(line, "]"); rb > lb {
			id = strings.TrimSpace(line[:lb])
			label = strings.Trim(strings.TrimSpace(line[lb+1:rb]), `"'`)
			return id, label, meta
		}
	}
	id = strings.Trim(strings.TrimSpace(line), `"'`)
	return id, id, meta
}

func parseKanbanModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	m := &kanbanModel{title: ctx.Title}
	if sec := ctx.Config.Section("kanban"); sec != nil {
		if v, ok := sec.Get("ticketBaseUrl"); ok {
			if s, ok := v.AsStr(); ok {
				m.ticketBaseURL = s
			}
		}
	}

	started := false
	colIndent := -1
	var curCol *kanbanCol

	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "kanban") {
				started = true
				continue
			}
			return nil, SyntaxError(DiagramKanban, src, 0, "Expected kanban header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				m.accTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if v := AccDescrValue(line); v != "" {
				m.accDescr = v
			}
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "title ") {
			m.title = strings.Trim(strings.TrimSpace(line[len("title "):]), `"`)
			continue
		}

		ind := kanbanIndent(rawLine)
		id, label, meta := kanbanParseNode(line)
		if colIndent < 0 || ind <= colIndent {
			colIndent = ind
			curCol = &kanbanCol{id: id, title: label}
			m.cols = append(m.cols, curCol)
		} else if curCol != nil {
			curCol.cards = append(curCol.cards, &kanbanCard{
				id:       id,
				label:    label,
				assigned: meta["assigned"],
				ticket:   meta["ticket"],
				priority: meta["priority"],
			})
		}
	}
	if !started {
		return nil, SyntaxError(DiagramKanban, src, 0, "Expected kanban header", false, ctx.Origin)
	}
	return m, nil
}

func kanbanPriorityColor(ctx *RenderContext, prio string) string {
	switch strings.ToLower(strings.TrimSpace(prio)) {
	case "very high", "high":
		return ctx.Theme.Critical()
	case "low", "very low":
		return ctx.Theme.Muted()
	default:
		return ctx.Theme.Accent()
	}
}

func (m *kanbanModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	size := spOptFloat(ctx.Options.FontSize, 13.0)
	small := size * 0.82
	pad := spOptFloat(ctx.Options.Padding, 16.0)

	const colW = 210.0
	const colGap = 16.0
	const cardPad = 10.0
	const colHeaderH = 34.0

	maxColH := 100.0
	colHeights := make([]float64, len(m.cols))
	for i, col := range m.cols {
		h := colHeaderH + 10.0
		for _, card := range col.cards {
			ch := 42.0
			if card.assigned != "" || card.ticket != "" || card.priority != "" {
				ch += 18.0
			}
			h += ch + 10.0
		}
		colHeights[i] = max(84.0, h)
		maxColH = max(maxColH, colHeights[i])
	}

	nCols := max(1, len(m.cols))
	totalW := pad*2 + float64(nCols)*colW + float64(nCols-1)*colGap
	totalH := pad*2 + maxColH

	var out strings.Builder
	var links []LinkInfo

	for i, col := range m.cols {
		cx := pad + float64(i)*(colW+colGap)
		cy := pad
		accent := ctx.Theme.SeriesColor(i, ctx.Palette)
		out.WriteString(fmt.Sprintf(`<g class="pele-kanban-col" data-id="%s">`, EscText(col.id)))
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="8" fill="%s" stroke="%s" stroke-width="1.2"/>`,
			Num(cx), Num(cy), Num(colW), Num(maxColH), ctx.Theme.Surface(), ctx.Theme.Border()))
		out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="4" rx="2" fill="%s"/>`,
			Num(cx), Num(cy), Num(colW), accent))
		out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="700" fill="%s">%s</text>`,
			Num(cx+12), Num(cy+22), Num(size), ctx.Theme.Fg(), EscText(col.title)))

		cardY := cy + colHeaderH + 6.0
		for _, card := range col.cards {
			hasMeta := card.assigned != "" || card.ticket != "" || card.priority != ""
			cardH := 42.0
			if hasMeta {
				cardH += 18.0
			}
			cardX := cx + cardPad
			cardW := colW - cardPad*2

			out.WriteString(fmt.Sprintf(`<g class="pele-kanban-card" data-id="%s">`, EscText(card.id)))
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="6" fill="%s" stroke="%s" stroke-width="1"/>`,
				Num(cardX), Num(cardY), Num(cardW), Num(cardH), ctx.Theme.Bg(), ctx.Theme.Border()))
			if card.priority != "" {
				out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="3.5" height="%s" rx="1.5" fill="%s"/>`,
					Num(cardX), Num(cardY+4), Num(cardH-8), kanbanPriorityColor(ctx, card.priority)))
			}
			lbl := LayoutLabel(card.label, false, ctx.Measurer, size*0.92, cardW-18, TextStyleNone, nil, nil)
			out.WriteString(LabelSVG(&lbl, cardX+10+lbl.Width/2.0, cardY+19, fmt.Sprintf(` font-size="%s" fill="%s"`, Num(size*0.92), ctx.Theme.Fg()), ctx.Theme, ctx.Icons))

			if hasMeta {
				my := cardY + cardH - 10.0
				mx := cardX + 10.0
				if card.ticket != "" {
					if m.ticketBaseURL != "" {
						href := SanitizeURL(strings.ReplaceAll(m.ticketBaseURL, "#TICKET#", card.ticket))
						links = append(links, LinkInfo{ID: card.id, Href: href})
						out.WriteString(fmt.Sprintf(`<a href="%s"><text x="%s" y="%s" font-size="%s" font-weight="600" fill="%s">%s</text></a>`,
							EscText(href), Num(mx), Num(my), Num(small*0.9), ctx.Theme.Accent(), EscText(card.ticket)))
					} else {
						out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" font-weight="600" fill="%s">%s</text>`,
							Num(mx), Num(my), Num(small*0.9), ctx.Theme.Accent(), EscText(card.ticket)))
					}
					mx += ctx.Measurer.Width(card.ticket, small*0.9, TextStyleNone) + 10.0
				}
				if card.assigned != "" {
					out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" font-size="%s" fill="%s">%s</text>`,
						Num(mx), Num(my), Num(small*0.88), ctx.Theme.Muted(), EscText(card.assigned)))
				}
			}
			out.WriteString(`</g>`)
			cardY += cardH + 10.0
		}
		out.WriteString(`</g>`)
	}

	titled := WithTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("kanban", titled.Width, titled.Height, size, Accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, links), nil
}

package pele

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func registerDiag_git() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramGitGraph,
		Section: "gitGraph",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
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

func parseGitGraphModel(src string, ctx *parseContext) (diagramModel, *Error) {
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
			return nil, syntaxError(DiagramGitGraph, src, 0, "Expected gitGraph header", false, ctx.Origin)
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
				return nil, newError("branch already exists: "+name, ErrorSemantic).WithDiagramType(DiagramGitGraph)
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
				return nil, newError("unknown branch: "+name, ErrorSemantic).WithDiagramType(DiagramGitGraph)
			}
			cur = b
		case "merge":
			if len(fields) < 2 {
				continue
			}
			name := strings.Trim(fields[1], `"`)
			if name == cur.name {
				return nil, newError("cannot merge branch into itself: "+name, ErrorSemantic).WithDiagramType(DiagramGitGraph)
			}
			other, ok := m.branchByName[name]
			if !ok {
				return nil, newError("unknown merge branch: "+name, ErrorSemantic).WithDiagramType(DiagramGitGraph)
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
				return nil, newError("unknown cherry-pick commit: "+srcID, ErrorSemantic).WithDiagramType(DiagramGitGraph)
			}
			var parents []int
			if cur.head >= 0 {
				parents = []int{cur.head}
			}
			addCommit("cp-"+srcID, kv["tag"], "NORMAL", parents, srcIdx)
		}
	}
	if !started {
		return nil, syntaxError(DiagramGitGraph, src, 0, "Expected gitGraph header", false, ctx.Origin)
	}
	return m, nil
}

func (m *gitGraphModel) Render(ctx *renderContext) (intRendered, *Error) {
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
				intNum(pad+labelSpace), intNum(y), intNum(totalW-pad), intNum(y), col))
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="22" rx="4" fill="%s" fill-opacity="0.22" stroke="%s"/>`,
				intNum(pad), intNum(y-11), intNum(labelSpace-12), col, col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%s</text>`,
				intNum(pad+(labelSpace-12)/2), intNum(y), intNum(small), ctx.Theme.Fg(), escText(b.name)))
		} else {
			x := pad + 44.0 + float64(i)*laneGap
			out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-opacity="0.35" stroke-width="2" stroke-dasharray="3 3"/>`,
				intNum(x), intNum(pad+28), intNum(x), intNum(totalH-pad), col))
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="50" height="20" rx="4" fill="%s" fill-opacity="0.22" stroke="%s"/>`,
				intNum(x-25), intNum(pad), col, col))
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">%s</text>`,
				intNum(x), intNum(pad+10), intNum(small*0.9), ctx.Theme.Fg(), escText(b.name)))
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
				d = fmt.Sprintf("M %s %s C %s %s, %s %s, %s %s", intNum(src[0]), intNum(src[1]), intNum(mx), intNum(src[1]), intNum(mx), intNum(dst[1]), intNum(dst[0]), intNum(dst[1]))
			} else {
				d = fmt.Sprintf("M %s %s C %s %s, %s %s, %s %s", intNum(src[0]), intNum(src[1]), intNum(src[0]), intNum(my), intNum(dst[0]), intNum(my), intNum(dst[0]), intNum(dst[1]))
			}
			out.WriteString(fmt.Sprintf(`<path d="%s" fill="none" stroke="%s" stroke-width="2.5"/>`, d, col))
		}
		if c.cherryFrom >= 0 {
			src := pos[c.cherryFrom]
			out.WriteString(fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="1.5" stroke-dasharray="4 3"/>`,
				intNum(src[0]), intNum(src[1]), intNum(dst[0]), intNum(dst[1]), ctx.Theme.Accent()))
		}
	}

	// Commit dots, labels, and tags
	for i, c := range m.commits {
		p := pos[i]
		col := ctx.Theme.SeriesColor(laneOf[c.branch], ctx.Palette)
		out.WriteString(fmt.Sprintf(`<g class="pele-git-commit" data-id="%s">`, escText(c.id)))
		switch c.kind {
		case "HIGHLIGHT":
			out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="16" height="16" rx="3" fill="%s" stroke="%s" stroke-width="2"/>`,
				intNum(p[0]-8), intNum(p[1]-8), col, ctx.Theme.Bg()))
		case "REVERSE":
			out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="8" fill="%s" stroke="%s" stroke-width="2"/>`, intNum(p[0]), intNum(p[1]), ctx.Theme.Bg(), col))
			out.WriteString(fmt.Sprintf(`<path d="M %s %s L %s %s M %s %s L %s %s" stroke="%s" stroke-width="1.6"/>`,
				intNum(p[0]-4), intNum(p[1]-4), intNum(p[0]+4), intNum(p[1]+4), intNum(p[0]+4), intNum(p[1]-4), intNum(p[0]-4), intNum(p[1]+4), col))
		default:
			out.WriteString(fmt.Sprintf(`<circle cx="%s" cy="%s" r="7.5" fill="%s" stroke="%s" stroke-width="2"/>`, intNum(p[0]), intNum(p[1]), col, ctx.Theme.Bg()))
		}
		if !vertical {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" font-size="%s" fill="%s">%s</text>`,
				intNum(p[0]), intNum(p[1]+21), intNum(small*0.9), ctx.Theme.Muted(), escText(c.id)))
			if c.tag != "" {
				tw := ctx.Measurer.Width(c.tag, small*0.85, TextStyleNone) + 12
				out.WriteString(fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="16" rx="3" fill="%s" stroke="%s"/>`,
					intNum(p[0]-tw/2), intNum(p[1]-28), intNum(tw), ctx.Theme.Surface(), ctx.Theme.Border()))
				out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
					intNum(p[0]), intNum(p[1]-20), intNum(small*0.85), ctx.Theme.Fg(), escText(c.tag)))
			}
		} else {
			out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" dominant-baseline="central" font-size="%s" fill="%s">%s</text>`,
				intNum(p[0]+14), intNum(p[1]), intNum(small*0.9), ctx.Theme.Muted(), escText(c.id)))
			if c.tag != "" {
				out.WriteString(fmt.Sprintf(`<text x="%s" y="%s" dominant-baseline="central" font-size="%s" font-weight="600" fill="%s">[%s]</text>`,
					intNum(p[0]+14), intNum(p[1]-14), intNum(small*0.82), ctx.Theme.Accent(), escText(c.tag)))
			}
		}
		out.WriteString(`</g>`)
	}

	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, totalW, totalH, out.String(), ctx.Theme)
	return ctx.Finish("gitGraph", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}

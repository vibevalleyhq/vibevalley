package pele

import (
	"math"
	"strconv"
	"strings"
)

type LinkTargetKind uint8

const (
	LinkTargetNone LinkTargetKind = iota
	LinkTargetIssue
	LinkTargetNote
	LinkTargetURL
)

// DiagramLinkTarget is a structured link target extracted from click hrefs or inline labels.
type DiagramLinkTarget struct {
	Kind   LinkTargetKind
	Issue  uint32
	NoteID string
	Alias  string
	URL    string
}

type DiagramNodeHit struct {
	ID         string
	Label      string
	X, Y, W, H float64 // Normalized [0.0, 1.0]
	LinkTarget *DiagramLinkTarget
}

type DiagramEdgeHit struct {
	ID         string
	FromID     string
	ToID       string
	Label      string
	X, Y, W, H float64
	Points     [][2]float64 // Normalized [0.0, 1.0]
}

type DiagramConnectivity struct {
	UpstreamNodes   []int
	DownstreamNodes []int
	UpstreamEdges   []int
	DownstreamEdges []int
}

type DiagramHitMap struct {
	Width      float64
	Height     float64
	Nodes      []DiagramNodeHit
	Edges      []DiagramEdgeHit
	Upstream   map[string][]int
	Downstream map[string][]int
}

// HitGraphProvider can be implemented by parsed diagram models to expose logical graph topology.
type HitGraphProvider interface {
	HitGraph() ExtractedModelGraph
}

type ModelNodeMeta struct {
	ID    string
	Label string
	Link  string
}

type ModelEdgeMeta struct {
	ID     string
	FromID string
	ToID   string
	Label  string
}

type ExtractedModelGraph struct {
	Nodes map[string]ModelNodeMeta
	Edges []ModelEdgeMeta
}

// HitTestNode returns the index of the smallest-area node whose normalized [0,1] box contains (nx, ny).
func (h *DiagramHitMap) HitTestNode(nx, ny float64) (int, bool) {
	if h == nil || math.IsNaN(nx) || math.IsInf(nx, 0) || math.IsNaN(ny) || math.IsInf(ny, 0) {
		return -1, false
	}
	bestIdx := -1
	bestArea := math.Inf(1)
	for idx, node := range h.Nodes {
		if nx >= node.X && nx <= node.X+node.W && ny >= node.Y && ny <= node.Y+node.H {
			area := node.W * node.H
			if bestIdx < 0 || area < bestArea {
				bestIdx = idx
				bestArea = area
			}
		}
	}
	return bestIdx, bestIdx >= 0
}

func (h *DiagramHitMap) DirectConnected(nodeID string) DiagramConnectivity {
	nodeIdxByID := make(map[string]int, len(h.Nodes))
	for i, n := range h.Nodes {
		nodeIdxByID[n.ID] = i
	}
	var res DiagramConnectivity
	seenUp := make(map[int]struct{})
	seenDown := make(map[int]struct{})

	for _, ei := range h.Upstream[nodeID] {
		res.UpstreamEdges = append(res.UpstreamEdges, ei)
		if ni, ok := nodeIdxByID[h.Edges[ei].FromID]; ok {
			if _, dup := seenUp[ni]; !dup {
				seenUp[ni] = struct{}{}
				res.UpstreamNodes = append(res.UpstreamNodes, ni)
			}
		}
	}
	for _, ei := range h.Downstream[nodeID] {
		res.DownstreamEdges = append(res.DownstreamEdges, ei)
		if ni, ok := nodeIdxByID[h.Edges[ei].ToID]; ok {
			if _, dup := seenDown[ni]; !dup {
				seenDown[ni] = struct{}{}
				res.DownstreamNodes = append(res.DownstreamNodes, ni)
			}
		}
	}
	return res
}

func (h *DiagramHitMap) TransitiveConnected(nodeID string) DiagramConnectivity {
	nodeIdxByID := make(map[string]int, len(h.Nodes))
	for i, n := range h.Nodes {
		nodeIdxByID[n.ID] = i
	}
	upEdges, upNodes := bfsWalkHitMap(nodeID, h.Upstream, h.Edges, nodeIdxByID, true)
	downEdges, downNodes := bfsWalkHitMap(nodeID, h.Downstream, h.Edges, nodeIdxByID, false)
	return DiagramConnectivity{
		UpstreamNodes:   upNodes,
		DownstreamNodes: downNodes,
		UpstreamEdges:   upEdges,
		DownstreamEdges: downEdges,
	}
}

func bfsWalkHitMap(startID string, adj map[string][]int, edges []DiagramEdgeHit, nodeIdxByID map[string]int, walkUpstream bool) ([]int, []int) {
	visitedNodes := map[string]struct{}{startID: {}}
	visitedEdges := make(map[int]struct{})
	var outEdges, outNodes []int
	queue := []string{startID}

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ei := range adj[cur] {
			if _, seen := visitedEdges[ei]; !seen {
				visitedEdges[ei] = struct{}{}
				outEdges = append(outEdges, ei)
			}
			neighbor := edges[ei].ToID
			if walkUpstream {
				neighbor = edges[ei].FromID
			}
			if _, seen := visitedNodes[neighbor]; !seen {
				visitedNodes[neighbor] = struct{}{}
				if ni, ok := nodeIdxByID[neighbor]; ok {
					outNodes = append(outNodes, ni)
				}
				queue = append(queue, neighbor)
			}
		}
	}
	return outEdges, outNodes
}

// ParseLinkTarget parses `#12`, `[[note:<id>]]`, `[[note:<id>|alias]]`, `/notes/<id>`, `/issues/<n>`, or URLs.
func ParseLinkTarget(raw string) *DiagramLinkTarget {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if start := strings.Index(trimmed, "[[note:"); start >= 0 {
		after := trimmed[start+len("[[note:"):]
		if end := strings.Index(after, "]]"); end >= 0 {
			inner := after[:end]
			rawID, rawAlias, hasPipe := strings.Cut(inner, "|")
			rawID = strings.TrimSpace(rawID)
			alias := ""
			if hasPipe {
				alias = strings.TrimSpace(rawAlias)
			}
			if rawID != "" {
				return &DiagramLinkTarget{Kind: LinkTargetNote, NoteID: rawID, Alias: alias}
			}
		}
	}
	if rest, ok := strings.CutPrefix(trimmed, "/notes/"); ok {
		if idx := strings.IndexAny(rest, "?#"); idx >= 0 {
			rest = rest[:idx]
		}
		id := strings.TrimSpace(rest)
		if id != "" {
			return &DiagramLinkTarget{Kind: LinkTargetNote, NoteID: id}
		}
	}
	if rest, ok := strings.CutPrefix(trimmed, "/issues/"); ok {
		i := 0
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i > 0 {
			if num, err := strconv.ParseUint(rest[:i], 10, 32); err == nil {
				return &DiagramLinkTarget{Kind: LinkTargetIssue, Issue: uint32(num)}
			}
		}
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		return &DiagramLinkTarget{Kind: LinkTargetURL, URL: trimmed}
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] == '#' {
			prevOK := i == 0 || !isASCIIAlphaNum(trimmed[i-1])
			if !prevOK {
				continue
			}
			j := i + 1
			for j < len(trimmed) && trimmed[j] >= '0' && trimmed[j] <= '9' {
				j++
			}
			if j > i+1 {
				nextOK := j >= len(trimmed) || !isASCIIAlphaNum(trimmed[j])
				if nextOK {
					if num, err := strconv.ParseUint(trimmed[i+1:j], 10, 32); err == nil {
						return &DiagramLinkTarget{Kind: LinkTargetIssue, Issue: uint32(num)}
					}
				}
			}
		}
	}
	return nil
}

func isASCIIAlphaNum(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func BuildDiagramHitMap(model DiagramModel, svg string, width, height float64, links []LinkInfo) DiagramHitMap {
	w := math.Max(width, 1.0)
	h := math.Max(height, 1.0)
	var graph ExtractedModelGraph
	if p, ok := model.(HitGraphProvider); ok {
		graph = p.HitGraph()
	}
	linkByID := make(map[string]string, len(links))
	for _, l := range links {
		linkByID[l.ID] = l.Href
	}

	svgNodes, svgEdges := scanSVGElements(svg)
	nodes := make([]DiagramNodeHit, 0, len(svgNodes))
	for _, sn := range svgNodes {
		var meta ModelNodeMeta
		hasMeta := false
		if graph.Nodes != nil {
			meta, hasMeta = graph.Nodes[sn.id]
		}
		label := sn.label
		if hasMeta {
			if decoded := DecodeEntities(meta.Label); decoded != "" {
				label = decoded
			}
		}
		var target *DiagramLinkTarget
		if href, ok := linkByID[sn.id]; ok {
			target = ParseLinkTarget(href)
		}
		if target == nil && hasMeta && meta.Link != "" {
			target = ParseLinkTarget(meta.Link)
		}
		if target == nil {
			target = ParseLinkTarget(label)
		}
		x0 := clamp01(sn.minX / w)
		y0 := clamp01(sn.minY / h)
		x1 := clamp01(sn.maxX / w)
		y1 := clamp01(sn.maxY / h)
		nodes = append(nodes, DiagramNodeHit{
			ID:         sn.id,
			Label:      label,
			X:          x0,
			Y:          y0,
			W:          math.Max(x1-x0, 0),
			H:          math.Max(y1-y0, 0),
			LinkTarget: target,
		})
	}

	svgEdgeByID := make(map[string]*svgEdgeGeom, len(svgEdges))
	for i := range svgEdges {
		svgEdgeByID[svgEdges[i].id] = &svgEdges[i]
	}
	edges := make([]DiagramEdgeHit, 0, len(graph.Edges))
	upstream := make(map[string][]int)
	downstream := make(map[string][]int)

	for idx, me := range graph.Edges {
		geom := svgEdgeByID[me.ID]
		if geom == nil && idx < len(svgEdges) {
			geom = &svgEdges[idx]
		}
		var x0, y0, ew, eh float64
		var pts [][2]float64
		if geom != nil {
			x0 = clamp01(geom.minX / w)
			y0 = clamp01(geom.minY / h)
			x1 := clamp01(geom.maxX / w)
			y1 := clamp01(geom.maxY / h)
			ew = math.Max(x1-x0, 0)
			eh = math.Max(y1-y0, 0)
			pts = make([][2]float64, len(geom.points))
			for pi, pt := range geom.points {
				pts[pi] = [2]float64{clamp01(pt[0] / w), clamp01(pt[1] / h)}
			}
		}
		edgeIdx := len(edges)
		downstream[me.FromID] = append(downstream[me.FromID], edgeIdx)
		upstream[me.ToID] = append(upstream[me.ToID], edgeIdx)
		edges = append(edges, DiagramEdgeHit{
			ID:     me.ID,
			FromID: me.FromID,
			ToID:   me.ToID,
			Label:  DecodeEntities(me.Label),
			X:      x0,
			Y:      y0,
			W:      ew,
			H:      eh,
			Points: pts,
		})
	}

	return DiagramHitMap{
		Width:      w,
		Height:     h,
		Nodes:      nodes,
		Edges:      edges,
		Upstream:   upstream,
		Downstream: downstream,
	}
}

type svgNodeGeom struct {
	id                     string
	label                  string
	minX, minY, maxX, maxY float64
}

type svgEdgeGeom struct {
	id                     string
	minX, minY, maxX, maxY float64
	points                 [][2]float64
}

func scanSVGElements(svg string) ([]svgNodeGeom, []svgEdgeGeom) {
	var nodes []svgNodeGeom
	var edges []svgEdgeGeom
	pos := 0
	for {
		rel := strings.Index(svg[pos:], "<g ")
		if rel < 0 {
			break
		}
		start := pos + rel
		tagEndRel := strings.IndexByte(svg[start:], '>')
		if tagEndRel < 0 {
			break
		}
		openTag := svg[start : start+tagEndRel+1]
		classAttr := xmlAttrValue(openTag, "class")
		isNode := hasClassToken(classAttr, "pele-node")
		isEdge := hasClassToken(classAttr, "pele-edge")
		if !isNode && !isEdge {
			pos = start + 3
			continue
		}
		groupEnd, ok := findMatchingGEnd(svg, start)
		if !ok {
			pos = start + 3
			continue
		}
		inner := svg[start+tagEndRel+1 : groupEnd]
		id := xmlAttrValue(openTag, "data-id")
		if isNode && id != "" {
			tx, ty := parseSVGTranslate(xmlAttrValue(openTag, "transform"))
			if lx0, ly0, lx1, ly1, ok := shapeBoundsInFragment(inner); ok {
				nodes = append(nodes, svgNodeGeom{
					id:    id,
					label: extractXMLTextContent(inner),
					minX:  lx0 + tx,
					minY:  ly0 + ty,
					maxX:  lx1 + tx,
					maxY:  ly1 + ty,
				})
			}
		} else if isEdge && id != "" {
			if d, ok := firstSVGPathD(inner); ok {
				pts := parseSVGPathPoints(d)
				if minX, minY, maxX, maxY, ok := pointsBounds2D(pts); ok {
					edges = append(edges, svgEdgeGeom{
						id: id, minX: minX, minY: minY, maxX: maxX, maxY: maxY, points: pts,
					})
				}
			}
		}
		pos = groupEnd + 4
	}
	return nodes, edges
}

func findMatchingGEnd(svg string, start int) (int, bool) {
	depth := 0
	i := start
	for i < len(svg) {
		rest := svg[i:]
		nextOpen := -1
		searchFrom := 0
		for {
			o := strings.Index(rest[searchFrom:], "<g")
			if o < 0 {
				break
			}
			o += searchFrom
			if o+2 < len(rest) && (rest[o+2] == ' ' || rest[o+2] == '\t' || rest[o+2] == '\n' || rest[o+2] == '>') {
				nextOpen = o
				break
			}
			searchFrom = o + 2
		}
		nextClose := strings.Index(rest, "</g>")
		if nextOpen >= 0 && (nextClose < 0 || nextOpen < nextClose) {
			depth++
			i += nextOpen + 2
		} else if nextClose >= 0 {
			if depth > 0 {
				depth--
			}
			if depth == 0 {
				return i + nextClose, true
			}
			i += nextClose + 4
		} else {
			return 0, false
		}
	}
	return 0, false
}

func hasClassToken(classes, target string) bool {
	for _, c := range strings.Fields(classes) {
		if c == target {
			return true
		}
	}
	return false
}

func xmlAttrValue(tag, name string) string {
	needle := " " + name + `="`
	idx := strings.Index(tag, needle)
	if idx < 0 {
		return ""
	}
	start := idx + len(needle)
	end := strings.IndexByte(tag[start:], '"')
	if end < 0 {
		return ""
	}
	return xmlUnescape(tag[start : start+end])
}

func xmlUnescape(s string) string {
	if !strings.ContainsRune(s, '&') {
		return s
	}
	r := strings.NewReplacer("&quot;", "\"", "&apos;", "'", "&lt;", "<", "&gt;", ">", "&amp;", "&")
	return r.Replace(s)
}

func parseSVGTranslate(transform string) (float64, float64) {
	idx := strings.Index(transform, "translate(")
	if idx < 0 {
		return 0, 0
	}
	rest := transform[idx+len("translate("):]
	end := strings.IndexByte(rest, ')')
	if end < 0 {
		return 0, 0
	}
	nums := parseNumberList(rest[:end])
	if len(nums) >= 2 {
		return nums[0], nums[1]
	}
	if len(nums) == 1 {
		return nums[0], 0
	}
	return 0, 0
}

func shapeBoundsInFragment(frag string) (float64, float64, float64, float64, bool) {
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	found := false
	extend := func(x0, y0, x1, y1 float64) {
		if !math.IsNaN(x0) && !math.IsInf(x0, 0) && !math.IsNaN(y0) && !math.IsInf(y0, 0) &&
			!math.IsNaN(x1) && !math.IsInf(x1, 0) && !math.IsNaN(y1) && !math.IsInf(y1, 0) {
			minX = math.Min(minX, math.Min(x0, x1))
			minY = math.Min(minY, math.Min(y0, y1))
			maxX = math.Max(maxX, math.Max(x0, x1))
			maxY = math.Max(maxY, math.Max(y0, y1))
			found = true
		}
	}
	for _, tag := range iterXMLTags(frag) {
		switch {
		case strings.HasPrefix(tag, "<rect "):
			x, _ := xmlAttrFloat(tag, "x")
			y, _ := xmlAttrFloat(tag, "y")
			w, okW := xmlAttrFloat(tag, "width")
			h, okH := xmlAttrFloat(tag, "height")
			if okW && okH {
				extend(x, y, x+w, y+h)
			}
		case strings.HasPrefix(tag, "<circle "):
			cx, _ := xmlAttrFloat(tag, "cx")
			cy, _ := xmlAttrFloat(tag, "cy")
			if r, ok := xmlAttrFloat(tag, "r"); ok {
				extend(cx-r, cy-r, cx+r, cy+r)
			}
		case strings.HasPrefix(tag, "<ellipse "):
			cx, _ := xmlAttrFloat(tag, "cx")
			cy, _ := xmlAttrFloat(tag, "cy")
			rx, okX := xmlAttrFloat(tag, "rx")
			ry, okY := xmlAttrFloat(tag, "ry")
			if okX && okY {
				extend(cx-rx, cy-ry, cx+rx, cy+ry)
			}
		case strings.HasPrefix(tag, "<polygon "):
			if pts := xmlAttrValue(tag, "points"); pts != "" {
				nums := parseNumberList(pts)
				for i := 0; i+1 < len(nums); i += 2 {
					extend(nums[i], nums[i+1], nums[i], nums[i+1])
				}
			}
		case strings.HasPrefix(tag, "<path "):
			if d := xmlAttrValue(tag, "d"); d != "" {
				pts := parseSVGPathPoints(d)
				if px0, py0, px1, py1, ok := pointsBounds2D(pts); ok {
					extend(px0, py0, px1, py1)
				}
			}
		}
	}
	return minX, minY, maxX, maxY, found
}

func iterXMLTags(frag string) []string {
	var tags []string
	pos := 0
	for {
		rel := strings.IndexByte(frag[pos:], '<')
		if rel < 0 {
			break
		}
		start := pos + rel
		endRel := strings.IndexByte(frag[start:], '>')
		if endRel < 0 {
			break
		}
		tags = append(tags, frag[start:start+endRel+1])
		pos = start + endRel + 1
	}
	return tags
}

func xmlAttrFloat(tag, name string) (float64, bool) {
	v := strings.TrimSpace(xmlAttrValue(tag, name))
	if v == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

func firstSVGPathD(frag string) (string, bool) {
	for _, tag := range iterXMLTags(frag) {
		if strings.HasPrefix(tag, "<path ") {
			if d := xmlAttrValue(tag, "d"); d != "" {
				return d, true
			}
		}
	}
	return "", false
}

func parseSVGPathPoints(d string) [][2]float64 {
	var pts [][2]float64
	i := 0
	cmd := byte('M')
	cx, cy := 0.0, 0.0
	for i < len(d) {
		for i < len(d) && (d[i] == ' ' || d[i] == '\t' || d[i] == '\n' || d[i] == '\r' || d[i] == ',') {
			i++
		}
		if i >= len(d) {
			break
		}
		if IsLetter(rune(d[i])) {
			cmd = d[i]
			i++
			continue
		}
		v1, next1, ok := readPathNumber(d, i)
		if !ok {
			i++
			continue
		}
		i = next1
		switch cmd {
		case 'H':
			cx = v1
			pts = append(pts, [2]float64{cx, cy})
		case 'h':
			cx += v1
			pts = append(pts, [2]float64{cx, cy})
		case 'V':
			cy = v1
			pts = append(pts, [2]float64{cx, cy})
		case 'v':
			cy += v1
			pts = append(pts, [2]float64{cx, cy})
		case 'M', 'L', 'T':
			if v2, n2, ok := readPathNumber(d, i); ok {
				i = n2
				cx, cy = v1, v2
				pts = append(pts, [2]float64{cx, cy})
				if cmd == 'M' {
					cmd = 'L'
				}
			}
		case 'm', 'l', 't':
			if v2, n2, ok := readPathNumber(d, i); ok {
				i = n2
				cx += v1
				cy += v2
				pts = append(pts, [2]float64{cx, cy})
				if cmd == 'm' {
					cmd = 'l'
				}
			}
		case 'C':
			y1, i2, ok1 := readPathNumber(d, i)
			x2, i3, ok2 := readPathNumber(d, i2)
			y2, i4, ok3 := readPathNumber(d, i3)
			x, i5, ok4 := readPathNumber(d, i4)
			y, i6, ok5 := readPathNumber(d, i5)
			if ok1 && ok2 && ok3 && ok4 && ok5 {
				i = i6
				midX := 0.125*cx + 0.375*v1 + 0.375*x2 + 0.125*x
				midY := 0.125*cy + 0.375*y1 + 0.375*y2 + 0.125*y
				pts = append(pts, [2]float64{midX, midY}, [2]float64{x, y})
				cx, cy = x, y
			}
		case 'Q', 'S':
			_, n1, ok1 := readPathNumber(d, i)
			x, n2, ok2 := readPathNumber(d, n1)
			y, n3, ok3 := readPathNumber(d, n2)
			if ok1 && ok2 && ok3 {
				i = n3
				cx, cy = x, y
				pts = append(pts, [2]float64{cx, cy})
			}
		case 'A':
			_, n1, ok1 := readPathNumber(d, i)
			_, n2, ok2 := readPathNumber(d, n1)
			_, n3, ok3 := readPathNumber(d, n2)
			_, n4, ok4 := readPathNumber(d, n3)
			x, n5, ok5 := readPathNumber(d, n4)
			y, n6, ok6 := readPathNumber(d, n5)
			if ok1 && ok2 && ok3 && ok4 && ok5 && ok6 {
				i = n6
				cx, cy = x, y
				pts = append(pts, [2]float64{cx, cy})
			}
		}
	}
	return pts
}

func readPathNumber(s string, start int) (float64, int, bool) {
	for start < len(s) && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r' || s[start] == ',') {
		start++
	}
	if start >= len(s) {
		return 0, start, false
	}
	end := start
	if s[end] == '+' || s[end] == '-' {
		end++
	}
	hasDigit := false
	hasDot := false
	for end < len(s) {
		b := s[end]
		if b >= '0' && b <= '9' {
			hasDigit = true
			end++
		} else if b == '.' && !hasDot {
			hasDot = true
			end++
		} else {
			break
		}
	}
	if !hasDigit {
		return 0, start, false
	}
	val, err := strconv.ParseFloat(s[start:end], 64)
	if err != nil {
		return 0, start, false
	}
	return val, end, true
}

func parseNumberList(s string) []float64 {
	var out []float64
	i := 0
	for {
		v, next, ok := readPathNumber(s, i)
		if !ok {
			break
		}
		out = append(out, v)
		i = next
	}
	return out
}

func pointsBounds2D(pts [][2]float64) (float64, float64, float64, float64, bool) {
	if len(pts) == 0 {
		return 0, 0, 0, 0, false
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		if p[0] < minX {
			minX = p[0]
		}
		if p[0] > maxX {
			maxX = p[0]
		}
		if p[1] < minY {
			minY = p[1]
		}
		if p[1] > maxY {
			maxY = p[1]
		}
	}
	return minX, minY, maxX, maxY, true
}

func extractXMLTextContent(frag string) string {
	var out strings.Builder
	inTag := false
	for _, ch := range frag {
		switch ch {
		case '<':
			inTag = true
		case '>':
			inTag = false
			if out.Len() > 0 && !strings.HasSuffix(out.String(), " ") {
				out.WriteByte(' ')
			}
		default:
			if !inTag {
				out.WriteRune(ch)
			}
		}
	}
	return xmlUnescape(strings.TrimSpace(out.String()))
}

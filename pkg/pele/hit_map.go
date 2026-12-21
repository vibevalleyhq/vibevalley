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
	if _, after, ok := strings.Cut(trimmed, "[[note:"); ok {
		after := after
		if before, _, ok := strings.Cut(after, "]]"); ok {
			inner := before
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

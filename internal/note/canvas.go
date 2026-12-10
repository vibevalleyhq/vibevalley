package note

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/canvas"
	"vibevalley.dev/vibevalley/pkg/crdt"
)

// BoardFilePath is the canonical entry file path for NoteTypeCanvas notes.
const BoardFilePath = "structure/board.json"

var canvasFrameFillCycle = []string{"water", "leaf", "sun", "peach", "berry", "side"}

// ElementPatch records one element-level CRDT mutation on `elements/<id>`.
type ElementPatch struct {
	ID  string
	Raw json.RawMessage
}

// AllocatedFrame is the result of AllocateFrame.
type AllocatedFrame struct {
	FrameID string
	Bounds  canvas.Rect2
	Changed []ElementPatch
}

// CanvasMutation is the result of AddSticky / DrawFlowchart / PinImage.
type CanvasMutation struct {
	FrameID    *string
	CreatedIDs []string
	Bounds     canvas.Rect2
	Changed    []ElementPatch
}

// CanvasFrameSummary summarizes one container frame for meeting wrap-up.
type CanvasFrameSummary struct {
	ID         string
	Title      string
	ChildCount int
}

// CanvasStickySummary summarizes one categorized sticky note for meeting wrap-up.
type CanvasStickySummary struct {
	ID       string
	Category protocol.CanvasStickyCategory
	Title    string
	Body     *string
	FrameID  *string
}

// CanvasImageSummary summarizes one pinned image card.
type CanvasImageSummary struct {
	ID      string
	Alt     *string
	URI     string
	FrameID *string
}

// CanvasFlowEdgeSummary summarizes one bound flowchart arrow.
type CanvasFlowEdgeSummary struct {
	FromTitle string
	ToTitle   string
	Label     *string
}

// CanvasMeetingSummary aggregates board contents into structured meeting minutes data.
type CanvasMeetingSummary struct {
	Frames        []CanvasFrameSummary
	Topics        []CanvasStickySummary
	Decisions     []CanvasStickySummary
	Risks         []CanvasStickySummary
	Todos         []CanvasStickySummary
	FlowNodes     []string
	FlowEdges     []CanvasFlowEdgeSummary
	Images        []CanvasImageSummary
	TotalElements int
}

// CanvasRectToWire converts a canvas.Rect2 to a protocol.CanvasRect.
func CanvasRectToWire(r canvas.Rect2) protocol.CanvasRect {
	return protocol.CanvasRect{
		X: protocol.JsNumber(canvas.Round1(r.X)),
		Y: protocol.JsNumber(canvas.Round1(r.Y)),
		W: protocol.JsNumber(canvas.Round1(r.W)),
		H: protocol.JsNumber(canvas.Round1(r.H)),
	}
}

func upsertCanvasAndPatch(doc *canvas.BoardDoc, el canvas.ElementRecord, changed *[]ElementPatch) {
	doc.UpsertElement(el)
	*changed = append(*changed, ElementPatch{ID: string(el.ID), Raw: canvas.EncodeElementRaw(&el)})
}

func stickyStyle(cat protocol.CanvasStickyCategory) (fill string, badge string) {
	switch cat {
	case protocol.CanvasStickyCategoryDecision:
		return "leaf", "结论"
	case protocol.CanvasStickyCategoryRisk:
		return "berry", "风险"
	case protocol.CanvasStickyCategoryTodo:
		return "sun", "待办"
	default:
		return "water", "议题"
	}
}

func optElementID(s *string) *canvas.ElementID {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	id := canvas.ElementID(strings.TrimSpace(*s))
	return &id
}

func optIDStr(id *canvas.ElementID) *string {
	if id == nil || strings.TrimSpace(string(*id)) == "" {
		return nil
	}
	s := strings.TrimSpace(string(*id))
	return &s
}

// AllocateFrame allocates a guaranteed non-overlapping Frame container on doc.
func AllocateFrame(doc *canvas.BoardDoc, req protocol.NoteCanvasAllocateFrameRequest, generatedID string) (AllocatedFrame, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return AllocatedFrame{}, invalidInputErr("frame title must not be empty", nil)
	}
	frameID := generatedID
	if req.FrameId != nil && strings.TrimSpace(*req.FrameId) != "" {
		frameID = strings.TrimSpace(*req.FrameId)
	}
	if rect, ok := doc.ElementRect(frameID); ok {
		return AllocatedFrame{FrameID: frameID, Bounds: rect}, nil
	}

	w := canvas.AutoDefaultFrameW
	if req.Width != nil {
		w = math.Max(240, math.Min(2400, float64(*req.Width)))
	}
	h := canvas.AutoDefaultFrameH
	if req.Height != nil {
		h = math.Max(180, math.Min(1800, float64(*req.Height)))
	}
	placement := string(protocol.CanvasFramePlacementAuto)
	if req.Placement != nil {
		placement = string(*req.Placement)
	}
	rect := canvas.FindFrameRect(doc, w, h, placement, req.NearElementId)
	fillStr := canvasFrameFillCycle[doc.ContainerCount()%len(canvasFrameFillCycle)]
	if req.Fill != nil && strings.TrimSpace(*req.Fill) != "" {
		fillStr = strings.TrimSpace(*req.Fill)
	}
	el := canvas.NewElementRecord(canvas.ElementID(frameID), &canvas.ContainerElement{
		X:     canvas.Round1(rect.X),
		Y:     canvas.Round1(rect.Y),
		W:     canvas.Round1(rect.W),
		H:     canvas.Round1(rect.H),
		Title: title,
		Fill:  canvas.WbFillFromWire(fillStr),
	})
	el.Z = 1
	var changed []ElementPatch
	upsertCanvasAndPatch(doc, el, &changed)
	return AllocatedFrame{FrameID: frameID, Bounds: rect, Changed: changed}, nil
}

// AddSticky places a categorized sticky note inside a target frame or near an element without overlapping.
func AddSticky(doc *canvas.BoardDoc, req protocol.NoteCanvasAddStickyRequest, generatedID string) (CanvasMutation, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return CanvasMutation{}, invalidInputErr("sticky title must not be empty", nil)
	}
	cat := req.Category
	if cat == "" {
		cat = protocol.CanvasStickyCategoryTopic
	}
	var parentID *string
	var rect canvas.Rect2
	if req.FrameId != nil && strings.TrimSpace(*req.FrameId) != "" {
		fid := strings.TrimSpace(*req.FrameId)
		fr, ok := doc.ElementRect(fid)
		if !ok {
			return CanvasMutation{}, noteNotFoundErr(fmt.Sprintf("target frame '%s' not found on board", fid))
		}
		parentID = &fid
		kids := doc.ChildRects(fid)
		startX := canvas.Round1(fr.X + canvas.AutoFramePad)
		startY := canvas.Round1(fr.Y + canvas.AutoFrameHeaderH + canvas.AutoFramePad)
		cand := canvas.Rect2{X: startX, Y: startY, W: canvas.AutoStickyW, H: canvas.AutoStickyH}
		maxRight := math.Max(fr.Right()-canvas.AutoFramePad, startX+canvas.AutoStickyW)
		if placed, ok := canvas.ScanNonOverlapping(cand, kids, canvas.AutoItemGap, startX, maxRight); ok {
			rect = placed
		} else {
			rect = canvas.ResolveNonOverlapping(cand, kids, canvas.AutoItemGap, maxRight)
		}
	} else {
		top := doc.TopLevelRects()
		obstacles := make([]canvas.Rect2, len(top))
		for i, t := range top {
			obstacles[i] = t.Rect
		}
		cand := canvas.Rect2{X: canvas.AutoOriginX, Y: canvas.AutoOriginY, W: canvas.AutoStickyW, H: canvas.AutoStickyH}
		if req.NearElementId != nil && strings.TrimSpace(*req.NearElementId) != "" {
			nid := strings.TrimSpace(*req.NearElementId)
			anchor, ok := doc.ElementRect(nid)
			if !ok {
				return CanvasMutation{}, noteNotFoundErr(fmt.Sprintf("nearElementId '%s' not found on board", nid))
			}
			cand = canvas.Rect2{X: canvas.Round1(anchor.Right() + canvas.AutoItemGap), Y: anchor.Y, W: canvas.AutoStickyW, H: canvas.AutoStickyH}
		}
		rect = canvas.ResolveNonOverlapping(cand, obstacles, canvas.AutoItemGap, canvas.AutoMaxRowWidth)
	}

	fillStr, badge := stickyStyle(cat)
	body := ""
	if req.Body != nil {
		body = strings.TrimSpace(*req.Body)
	}
	el := canvas.NewElementRecord(canvas.ElementID(generatedID), &canvas.ShapeElement{
		X:           canvas.Round1(rect.X),
		Y:           canvas.Round1(rect.Y),
		W:           canvas.Round1(rect.W),
		H:           canvas.Round1(rect.H),
		Shape:       canvas.ShapeSticky,
		Title:       title,
		Body:        body,
		Fill:        canvas.WbFillFromWire(fillStr),
		StrokeStyle: canvas.StrokeSolid,
		Category:    new(string(cat)),
		Badge:       new(badge),
		Align:       canvas.TextAlignCenter,
	})
	el.Z = 10
	el.ParentID = optElementID(parentID)
	var changed []ElementPatch
	upsertCanvasAndPatch(doc, el, &changed)
	return CanvasMutation{
		FrameID:    parentID,
		CreatedIDs: []string{generatedID},
		Bounds:     rect,
		Changed:    changed,
	}, nil
}

// DrawFlowchart lays out nodes in topological layers and creates bound arrows on doc.
func DrawFlowchart(doc *canvas.BoardDoc, req protocol.NoteCanvasDrawFlowchartRequest, nextID func(prefix string) string) (CanvasMutation, error) {
	if len(req.Nodes) == 0 {
		return CanvasMutation{}, invalidInputErr("drawFlowchart requires at least one node", nil)
	}
	nodeIdx := make(map[string]int, len(req.Nodes))
	for i, n := range req.Nodes {
		id := strings.TrimSpace(n.ID)
		if id == "" {
			return CanvasMutation{}, invalidInputErr(fmt.Sprintf("flowchart node at index %d has an empty id", i), nil)
		}
		if _, dup := nodeIdx[id]; dup {
			return CanvasMutation{}, invalidInputErr(fmt.Sprintf("duplicate flowchart node id '%s'", id), nil)
		}
		nodeIdx[id] = i
	}
	adj := make([][]int, len(req.Nodes))
	inDeg := make([]int, len(req.Nodes))
	for i, e := range req.Edges {
		fromIdx, ok := nodeIdx[strings.TrimSpace(e.From)]
		if !ok {
			return CanvasMutation{}, invalidInputErr(fmt.Sprintf("flowchart edge %d references unknown 'from' node '%s'", i, e.From), nil)
		}
		toIdx, ok := nodeIdx[strings.TrimSpace(e.To)]
		if !ok {
			return CanvasMutation{}, invalidInputErr(fmt.Sprintf("flowchart edge %d references unknown 'to' node '%s'", i, e.To), nil)
		}
		adj[fromIdx] = append(adj[fromIdx], toIdx)
		inDeg[toIdx]++
	}

	layer := make([]int, len(req.Nodes))
	queue := make([]int, 0, len(req.Nodes))
	for i, deg := range inDeg {
		if deg == 0 {
			queue = append(queue, i)
		}
	}
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		for _, v := range adj[u] {
			if layer[u]+1 > layer[v] {
				layer[v] = layer[u] + 1
			}
			inDeg[v]--
			if inDeg[v] == 0 {
				queue = append(queue, v)
			}
		}
	}
	maxLayer := 0
	for _, l := range layer {
		if l > maxLayer {
			maxLayer = l
		}
	}
	byLayer := make([][]int, maxLayer+1)
	for i, l := range layer {
		byLayer[l] = append(byLayer[l], i)
	}

	dir := protocol.CanvasFlowDirectionLr
	if req.Direction != nil {
		dir = *req.Direction
	}

	baseX, baseY := canvas.AutoOriginX, canvas.AutoOriginY
	var frameID *string
	if req.FrameId != nil && strings.TrimSpace(*req.FrameId) != "" {
		fid := strings.TrimSpace(*req.FrameId)
		fr, ok := doc.ElementRect(fid)
		if !ok {
			return CanvasMutation{}, noteNotFoundErr(fmt.Sprintf("target frame '%s' not found on board", fid))
		}
		frameID = &fid
		baseX = canvas.Round1(fr.X + canvas.AutoFramePad)
		baseY = canvas.Round1(fr.Y + canvas.AutoFrameHeaderH + canvas.AutoFramePad)
	}

	var changed []ElementPatch
	var createdIDs []string
	boardIDByInput := make(map[string]string, len(req.Nodes))
	var union canvas.Rect2
	hasUnion := false

	for li, group := range byLayer {
		for gi, ni := range group {
			n := req.Nodes[ni]
			nw := canvas.AutoNodeW
			if n.W != nil {
				nw = math.Max(120, float64(*n.W))
			}
			nh := canvas.AutoNodeH
			if n.H != nil {
				nh = math.Max(64, float64(*n.H))
			}
			var x, y float64
			if dir == protocol.CanvasFlowDirectionTb {
				x = canvas.Round1(baseX + float64(gi)*(canvas.AutoNodeW+canvas.AutoFlowColGap))
				y = canvas.Round1(baseY + float64(li)*(canvas.AutoNodeH+canvas.AutoFlowRowGap))
			} else {
				x = canvas.Round1(baseX + float64(li)*(canvas.AutoNodeW+canvas.AutoFlowColGap))
				y = canvas.Round1(baseY + float64(gi)*(canvas.AutoNodeH+canvas.AutoFlowRowGap))
			}
			elID := nextID("fn")
			boardIDByInput[strings.TrimSpace(n.ID)] = elID
			body := ""
			if n.Body != nil {
				body = strings.TrimSpace(*n.Body)
			}
			fillStr := "paper"
			if n.Fill != nil && strings.TrimSpace(*n.Fill) != "" {
				fillStr = strings.TrimSpace(*n.Fill)
			}
			shape := canvas.ShapeRounded
			if n.Shape != nil && strings.TrimSpace(*n.Shape) != "" {
				shape = canvas.ParseShapeKind(*n.Shape)
			}
			el := canvas.NewElementRecord(canvas.ElementID(elID), &canvas.ShapeElement{
				X:           x,
				Y:           y,
				W:           nw,
				H:           nh,
				Shape:       shape,
				Title:       n.Title,
				Body:        body,
				Fill:        canvas.WbFillFromWire(fillStr),
				StrokeStyle: canvas.StrokeSolid,
				Badge:       n.Badge,
				Align:       canvas.TextAlignCenter,
			})
			el.Z = 10
			el.ParentID = optElementID(frameID)
			upsertCanvasAndPatch(doc, el, &changed)
			createdIDs = append(createdIDs, elID)
			r := canvas.Rect2{X: x, Y: y, W: nw, H: nh}
			if !hasUnion {
				union = r
				hasUnion = true
			} else {
				union = union.Union(r)
			}
		}
	}

	for _, e := range req.Edges {
		arrowID := nextID("fa")
		var label *string
		if e.Label != nil && *e.Label != "" {
			label = new(*e.Label)
		}
		arrow := canvas.NewElementRecord(canvas.ElementID(arrowID), &canvas.ArrowElement{
			From:        canvas.BoundEndpoint(canvas.ElementID(boardIDByInput[strings.TrimSpace(e.From)]), nil),
			To:          canvas.BoundEndpoint(canvas.ElementID(boardIDByInput[strings.TrimSpace(e.To)]), nil),
			Label:       label,
			Curve:       canvas.ArrowSmooth,
			Style:       canvas.StrokeSolid,
			StartHead:   canvas.ArrowHeadNone,
			EndHead:     canvas.ArrowHeadArrow,
		})
		arrow.Z = 15
		arrow.ParentID = optElementID(frameID)
		upsertCanvasAndPatch(doc, arrow, &changed)
		createdIDs = append(createdIDs, arrowID)
	}

	return CanvasMutation{
		FrameID:    frameID,
		CreatedIDs: createdIDs,
		Bounds:     union,
		Changed:    changed,
	}, nil
}

// PinImage places an image card on doc inside an optional frame without overlapping.
func PinImage(doc *canvas.BoardDoc, req protocol.NoteCanvasPinImageRequest, resolvedURI, generatedID string) (CanvasMutation, error) {
	uri := strings.TrimSpace(resolvedURI)
	if uri == "" {
		return CanvasMutation{}, invalidInputErr("pinImage requires a non-empty 'uri' or 'attachmentId'", nil)
	}
	w := canvas.AutoImageW
	if req.W != nil {
		w = math.Max(120, math.Min(1200, float64(*req.W)))
	}
	h := canvas.AutoImageH
	if req.H != nil {
		h = math.Max(90, math.Min(1000, float64(*req.H)))
	}
	var parentID *string
	var rect canvas.Rect2
	if req.FrameId != nil && strings.TrimSpace(*req.FrameId) != "" {
		fid := strings.TrimSpace(*req.FrameId)
		fr, ok := doc.ElementRect(fid)
		if !ok {
			return CanvasMutation{}, noteNotFoundErr(fmt.Sprintf("target frame '%s' not found on board", fid))
		}
		parentID = &fid
		kids := doc.ChildRects(fid)
		startX := canvas.Round1(fr.X + canvas.AutoFramePad)
		startY := canvas.Round1(fr.Y + canvas.AutoFrameHeaderH + canvas.AutoFramePad)
		cand := canvas.Rect2{X: startX, Y: startY, W: w, H: h}
		rect = canvas.ResolveNonOverlapping(cand, kids, canvas.AutoItemGap, math.Max(fr.Right()-canvas.AutoFramePad, startX+w))
	} else {
		top := doc.TopLevelRects()
		obstacles := make([]canvas.Rect2, len(top))
		for i, t := range top {
			obstacles[i] = t.Rect
		}
		cand := canvas.Rect2{X: canvas.AutoOriginX, Y: canvas.AutoOriginY, W: w, H: h}
		rect = canvas.ResolveNonOverlapping(cand, obstacles, canvas.AutoItemGap, canvas.AutoMaxRowWidth)
	}
	el := canvas.NewElementRecord(canvas.ElementID(generatedID), &canvas.ImageElement{
		X:   rect.X,
		Y:   rect.Y,
		W:   rect.W,
		H:   rect.H,
		URI: uri,
		Alt: req.Alt,
	})
	el.Z = 8
	el.ParentID = optElementID(parentID)
	var changed []ElementPatch
	upsertCanvasAndPatch(doc, el, &changed)
	return CanvasMutation{
		FrameID:    parentID,
		CreatedIDs: []string{generatedID},
		Bounds:     rect,
		Changed:    changed,
	}, nil
}

// SyncCanvasPatchesIntoDoc seeds all board elements into CollabDoc entries (`board/meta` + `elements/<id>`)
// and applies changed elements as property-level LWWMap patches.
func SyncCanvasPatchesIntoDoc(collab *CollabDoc, doc *canvas.BoardDoc, changed []ElementPatch) error {
	if err := patchEntryRaw(collab, "board/meta", canvas.EncodeBoardMetaRaw(doc)); err != nil {
		return err
	}
	existing := collab.ProjectSnapshot().Entries
	patched := make(map[string]struct{}, len(changed))
	for _, p := range changed {
		patched[p.ID] = struct{}{}
		path := "elements/" + p.ID
		if len(p.Raw) == 0 || string(p.Raw) == "null" {
			if err := collab.Raw().EntryDelete(path); err != nil {
				return err
			}
		} else {
			if err := patchEntryRaw(collab, path, p.Raw); err != nil {
				return err
			}
		}
	}
	for i := range doc.Elements {
		el := &doc.Elements[i]
		id := string(el.ID)
		if _, ok := patched[id]; ok {
			continue
		}
		path := "elements/" + id
		if _, ok := existing[path]; !ok {
			if err := patchEntryRaw(collab, path, canvas.EncodeElementRaw(el)); err != nil {
				return err
			}
		}
	}
	return nil
}

// SyncCanvasFullIntoDoc reconciles all CRDT entries (`board/meta` + `elements/*`) to match doc.
func SyncCanvasFullIntoDoc(collab *CollabDoc, doc *canvas.BoardDoc) error {
	if err := patchEntryRaw(collab, "board/meta", canvas.EncodeBoardMetaRaw(doc)); err != nil {
		return err
	}
	existing := collab.ProjectSnapshot().Entries
	live := make(map[string]struct{}, len(doc.Elements))
	for i := range doc.Elements {
		el := &doc.Elements[i]
		path := "elements/" + string(el.ID)
		if err := patchEntryRaw(collab, path, canvas.EncodeElementRaw(el)); err != nil {
			return err
		}
		live[path] = struct{}{}
	}
	for path := range existing {
		if strings.HasPrefix(path, "elements/") {
			if _, ok := live[path]; !ok {
				if err := collab.Raw().EntryDelete(path); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func patchEntryRaw(collab *CollabDoc, path string, raw json.RawMessage) error {
	var val crdt.Value
	if err := json.Unmarshal(raw, &val); err != nil {
		return err
	}
	return collab.Raw().EntryPatchJSON(path, val)
}

// ProjectCanvasFromSnapshot projects a typed *canvas.BoardDoc from a CollabDoc snapshot's `elements/*` + `board/meta`.
func ProjectCanvasFromSnapshot(snap crdt.DocSnapshot) (*canvas.BoardDoc, bool) {
	hasElements := false
	for k := range snap.Entries {
		if strings.HasPrefix(k, "elements/") {
			hasElements = true
			break
		}
	}
	_, hasMeta := snap.Entries["board/meta"]
	if !hasElements && !hasMeta {
		return nil, false
	}

	board := canvas.DefaultBoardDoc()
	if metaVal, ok := snap.Entries["board/meta"]; ok && metaVal.Kind == crdt.KindMap {
		if rawMeta, err := metaVal.MarshalJSON(); err == nil {
			var decoded struct {
				Grid       json.RawMessage `json:"grid"`
				Theme      *string         `json:"theme"`
				Background *string         `json:"background"`
				Viewport   json.RawMessage `json:"viewport"`
			}
			if json.Unmarshal(rawMeta, &decoded) == nil {
				if len(decoded.Grid) > 0 {
					board.Meta.Grid = canvas.GridStyleFromRaw(decoded.Grid)
				}
				if decoded.Theme != nil {
					board.Theme = decoded.Theme
				}
				if decoded.Background != nil {
					board.Meta.Background = decoded.Background
				}
				if len(decoded.Viewport) > 0 {
					board.Viewport = canvas.ViewportFromRaw(decoded.Viewport)
				}
			}
		}
	}

	keys := make([]string, 0, len(snap.Entries))
	for k := range snap.Entries {
		if strings.HasPrefix(k, "elements/") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		id := strings.TrimPrefix(k, "elements/")
		val := snap.Entries[k]
		if val.Kind != crdt.KindMap {
			continue
		}
		raw, err := val.MarshalJSON()
		if err != nil {
			continue
		}
		if el, err := canvas.DecodeElementRaw(id, 0, raw); err == nil {
			board.Elements = append(board.Elements, el)
		}
	}
	board.SortByZ()
	return &board, true
}

// SummarizeCanvas extracts frames, categorized stickies, flowchart nodes/edges, and pinned images.
func SummarizeCanvas(doc *canvas.BoardDoc) CanvasMeetingSummary {
	summary := CanvasMeetingSummary{TotalElements: len(doc.Elements)}
	childCounts := make(map[string]int)
	nodeTitles := make(map[string]string, len(doc.Elements))
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if el.ParentID != nil && strings.TrimSpace(string(*el.ParentID)) != "" {
			childCounts[strings.TrimSpace(string(*el.ParentID))]++
		}
		nodeTitles[string(el.ID)] = el.DisplayTitle()
	}

	for i := range doc.Elements {
		el := &doc.Elements[i]
		id := string(el.ID)
		parentID := optIDStr(el.ParentID)
		title := el.DisplayTitle()
		switch k := el.Kind.(type) {
		case *canvas.ContainerElement:
			summary.Frames = append(summary.Frames, CanvasFrameSummary{
				ID:         id,
				Title:      title,
				ChildCount: childCounts[id],
			})
		case *canvas.ImageElement:
			summary.Images = append(summary.Images, CanvasImageSummary{
				ID:      id,
				Alt:     cleanOptStr(k.Alt),
				URI:     strings.TrimSpace(k.URI),
				FrameID: parentID,
			})
		case *canvas.ArrowElement:
			if k.From.Bound && k.To.Bound && strings.TrimSpace(string(k.From.ID)) != "" && strings.TrimSpace(string(k.To.ID)) != "" {
				fid := strings.TrimSpace(string(k.From.ID))
				tid := strings.TrimSpace(string(k.To.ID))
				fromTitle := nodeTitles[fid]
				if fromTitle == "" {
					fromTitle = fid
				}
				toTitle := nodeTitles[tid]
				if toTitle == "" {
					toTitle = tid
				}
				var lbl *string
				if k.Label != nil {
					if t := strings.TrimSpace(*k.Label); t != "" {
						lbl = &t
					}
				}
				summary.FlowEdges = append(summary.FlowEdges, CanvasFlowEdgeSummary{
					FromTitle: fromTitle,
					ToTitle:   toTitle,
					Label:     lbl,
				})
			}
		case *canvas.ShapeElement:
			hasCat := k.Category != nil && strings.TrimSpace(*k.Category) != ""
			if k.Shape == canvas.ShapeSticky || hasCat {
				cat := inferCanvasStickyCategory(k)
				var body *string
				if t := strings.TrimSpace(k.Body); t != "" {
					body = &t
				}
				sticky := CanvasStickySummary{
					ID:       id,
					Category: cat,
					Title:    title,
					Body:     body,
					FrameID:  parentID,
				}
				switch cat {
				case protocol.CanvasStickyCategoryDecision:
					summary.Decisions = append(summary.Decisions, sticky)
				case protocol.CanvasStickyCategoryRisk:
					summary.Risks = append(summary.Risks, sticky)
				case protocol.CanvasStickyCategoryTodo:
					summary.Todos = append(summary.Todos, sticky)
				default:
					summary.Topics = append(summary.Topics, sticky)
				}
			} else if title != "" {
				summary.FlowNodes = append(summary.FlowNodes, title)
			}
		case *canvas.TextElement:
			if title != "" {
				summary.FlowNodes = append(summary.FlowNodes, title)
			}
		}
	}
	return summary
}

func inferCanvasStickyCategory(k *canvas.ShapeElement) protocol.CanvasStickyCategory {
	if k.Category != nil {
		if c, ok := protocol.ParseCanvasStickyCategory(strings.ToLower(strings.TrimSpace(*k.Category))); ok {
			return c
		}
	}
	if k.Badge != nil {
		switch strings.TrimSpace(*k.Badge) {
		case "结论", "Decision", "decision":
			return protocol.CanvasStickyCategoryDecision
		case "风险", "Risk", "risk":
			return protocol.CanvasStickyCategoryRisk
		case "待办", "Todo", "todo", "TODO":
			return protocol.CanvasStickyCategoryTodo
		case "议题", "Topic", "topic":
			return protocol.CanvasStickyCategoryTopic
		}
	}
	switch strings.ToLower(strings.TrimSpace(k.Fill.String())) {
	case "leaf":
		return protocol.CanvasStickyCategoryDecision
	case "berry":
		return protocol.CanvasStickyCategoryRisk
	case "sun":
		return protocol.CanvasStickyCategoryTodo
	default:
		return protocol.CanvasStickyCategoryTopic
	}
}

// RenderMeetingMinutesMarkdown renders a structured Markdown meeting minutes document from summary.
func RenderMeetingMinutesMarkdown(boardTitle, boardNoteID string, summary CanvasMeetingSummary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s · Meeting Minutes\n\n", boardTitle)
	fmt.Fprintf(&b, "Source whiteboard: [[note:%s]]\n\n", boardNoteID)
	writeSection := func(heading string, items []CanvasStickySummary) {
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(&b, "## %s\n\n", heading)
		for _, item := range items {
			fmt.Fprintf(&b, "- **%s**", item.Title)
			if item.Body != nil && *item.Body != "" {
				fmt.Fprintf(&b, " — %s", *item.Body)
			}
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	writeSection("Topics", summary.Topics)
	writeSection("Decisions", summary.Decisions)
	writeSection("Risks", summary.Risks)
	writeSection("Action Items", summary.Todos)
	if len(summary.FlowEdges) > 0 {
		b.WriteString("## Flow\n\n")
		for _, e := range summary.FlowEdges {
			if e.Label != nil && *e.Label != "" {
				fmt.Fprintf(&b, "- %s --(%s)--> %s\n", e.FromTitle, *e.Label, e.ToTitle)
			} else {
				fmt.Fprintf(&b, "- %s --> %s\n", e.FromTitle, e.ToTitle)
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

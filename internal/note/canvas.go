package note

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/crdt"
)

// BoardFilePath is the canonical entry path for NoteTypeCanvas.
const BoardFilePath = "structure/board.json"

const (
	canvasOriginX        = 48.0
	canvasOriginY        = 48.0
	canvasFrameGap       = 64.0
	canvasFrameHeaderH   = 52.0
	canvasFramePad       = 28.0
	canvasMaxRowWidth    = 1800.0
	canvasDefaultFrameW  = 760.0
	canvasDefaultFrameH  = 420.0
	canvasDefaultNodeW   = 228.0
	canvasDefaultNodeH   = 104.0
	canvasDefaultStickyW = 220.0
	canvasDefaultStickyH = 112.0
	canvasDefaultImageW  = 280.0
	canvasDefaultImageH  = 196.0
	canvasFlowColGap     = 76.0
	canvasFlowRowGap     = 40.0
	canvasItemGap        = 24.0
)

var canvasFrameFillCycle = []string{"water", "leaf", "sun", "lavender", "peach"}

// CanvasBounds is a headless 2D bounding box in whiteboard world coordinates.
type CanvasBounds struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

func (r CanvasBounds) Right() float64  { return r.X + r.W }
func (r CanvasBounds) Bottom() float64 { return r.Y + r.H }

func (r CanvasBounds) IntersectsWithMargin(o CanvasBounds, margin float64) bool {
	return r.X < o.Right()+margin && r.Right()+margin > o.X && r.Y < o.Bottom()+margin && r.Bottom()+margin > o.Y
}

func (r CanvasBounds) Union(o CanvasBounds) CanvasBounds {
	x := math.Min(r.X, o.X)
	y := math.Min(r.Y, o.Y)
	right := math.Max(r.Right(), o.Right())
	bottom := math.Max(r.Bottom(), o.Bottom())
	return CanvasBounds{X: x, Y: y, W: math.Max(right-x, 0), H: math.Max(bottom-y, 0)}
}

// CanvasViewport represents the board's saved camera viewport.
type CanvasViewport struct {
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Zoom float64 `json:"zoom"`
}

// CanvasArrowEndpoint represents either a bound element endpoint or a free point.
type CanvasArrowEndpoint struct {
	ID   string   `json:"id,omitempty"`
	Side string   `json:"side,omitempty"`
	X    *float64 `json:"x,omitempty"`
	Y    *float64 `json:"y,omitempty"`
}

// CanvasElement is a lossless, strongly-typed representation of a `structure/board.json` element
// (zero mygo/ui dependency so headless server binaries stay UI-free).
type CanvasElement struct {
	ID          string                     `json:"id"`
	Type        string                     `json:"type"`
	Z           int32                      `json:"z,omitempty"`
	ParentID    *string                    `json:"parentId,omitempty"`
	X           float64                    `json:"x,omitempty"`
	Y           float64                    `json:"y,omitempty"`
	W           float64                    `json:"w,omitempty"`
	H           float64                    `json:"h,omitempty"`
	Shape       string                     `json:"shape,omitempty"`
	Variant     string                     `json:"variant,omitempty"`
	Title       string                     `json:"title,omitempty"`
	Label       string                     `json:"label,omitempty"`
	Text        string                     `json:"text,omitempty"`
	Body        string                     `json:"body,omitempty"`
	Fill        string                     `json:"fill,omitempty"`
	Stroke      *string                    `json:"stroke,omitempty"`
	StrokeStyle string                     `json:"strokeStyle,omitempty"`
	Badge       *string                    `json:"badge,omitempty"`
	Align       string                     `json:"align,omitempty"`
	Category    string                     `json:"category,omitempty"`
	URI         string                     `json:"uri,omitempty"`
	Alt         *string                    `json:"alt,omitempty"`
	From        *CanvasArrowEndpoint       `json:"from,omitempty"`
	To          *CanvasArrowEndpoint       `json:"to,omitempty"`
	Curve       string                     `json:"curve,omitempty"`
	StartHead   string                     `json:"startHead,omitempty"`
	EndHead     string                     `json:"endHead,omitempty"`
	Collapsed   bool                       `json:"collapsed,omitempty"`
	Extra       map[string]json.RawMessage `json:"-"`
}

var canvasElementKnownKeys = map[string]struct{}{
	"id": {}, "type": {}, "z": {}, "parentId": {}, "x": {}, "y": {}, "w": {}, "h": {},
	"shape": {}, "variant": {}, "title": {}, "label": {}, "text": {}, "body": {},
	"fill": {}, "stroke": {}, "strokeStyle": {}, "badge": {}, "align": {}, "category": {},
	"uri": {}, "alt": {}, "from": {}, "to": {}, "curve": {}, "startHead": {}, "endHead": {},
	"collapsed": {},
}

func (el CanvasElement) DisplayTitle() string {
	for _, s := range []string{el.Title, el.Label, el.Text} {
		if t := strings.TrimSpace(s); t != "" {
			return t
		}
	}
	return ""
}

func (el CanvasElement) Rect() (CanvasBounds, bool) {
	if el.Type == "arrow" || el.Type == "path" {
		return CanvasBounds{}, false
	}
	w := el.W
	if w <= 0 {
		w = 40
	}
	h := el.H
	if h <= 0 {
		h = 24
	}
	return CanvasBounds{X: el.X, Y: el.Y, W: w, H: h}, true
}

func (el CanvasElement) MarshalJSON() ([]byte, error) {
	type alias CanvasElement
	base, err := json.Marshal(alias(el))
	if err != nil {
		return nil, err
	}
	if len(el.Extra) == 0 {
		return base, nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(base, &obj); err != nil {
		return nil, err
	}
	for k, v := range el.Extra {
		if _, known := canvasElementKnownKeys[k]; !known {
			obj[k] = v
		}
	}
	return json.Marshal(obj)
}

func (el *CanvasElement) UnmarshalJSON(data []byte) error {
	type alias CanvasElement
	var dec alias
	if err := json.Unmarshal(data, &dec); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var extra map[string]json.RawMessage
	for k, v := range raw {
		if _, known := canvasElementKnownKeys[k]; !known {
			if extra == nil {
				extra = make(map[string]json.RawMessage)
			}
			extra[k] = v
		}
	}
	*el = CanvasElement(dec)
	el.Extra = extra
	return nil
}

// CanvasBoard is the headless server domain model for `structure/board.json`.
type CanvasBoard struct {
	Version    int64                      `json:"version"`
	Grid       json.RawMessage            `json:"grid,omitempty"`
	Theme      *string                    `json:"theme,omitempty"`
	Background *string                    `json:"background,omitempty"`
	Viewport   CanvasViewport             `json:"viewport"`
	Elements   []CanvasElement            `json:"-"`
	Extra      map[string]json.RawMessage `json:"-"`
}

// DefaultCanvasBoard constructs an empty default CanvasBoard.
func DefaultCanvasBoard() CanvasBoard {
	warm := "warm"
	return CanvasBoard{
		Version:  1,
		Grid:     json.RawMessage(`"architectural"`),
		Theme:    &warm,
		Viewport: CanvasViewport{X: 0, Y: 0, Zoom: 1},
	}
}

// ParseCanvasBoard parses `structure/board.json` into a CanvasBoard.
func ParseCanvasBoard(raw string) (CanvasBoard, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DefaultCanvasBoard(), nil
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal([]byte(trimmed), &rawMap); err != nil {
		return CanvasBoard{}, invalidInputErr("invalid board JSON", err)
	}
	if rawMap == nil {
		return CanvasBoard{}, invalidInputErr("board JSON root must be an object", nil)
	}
	board := DefaultCanvasBoard()
	for k, v := range rawMap {
		tv := bytes.TrimSpace(v)
		switch k {
		case "version":
			var ver int64
			if json.Unmarshal(tv, &ver) == nil && ver > 0 {
				board.Version = ver
			}
		case "grid":
			board.Grid = tv
		case "theme":
			var s string
			if json.Unmarshal(tv, &s) == nil {
				board.Theme = &s
			}
		case "background":
			var s string
			if json.Unmarshal(tv, &s) == nil {
				board.Background = &s
			}
		case "viewport":
			var vp CanvasViewport
			if json.Unmarshal(tv, &vp) == nil {
				if vp.Zoom <= 0 {
					vp.Zoom = 1
				}
				board.Viewport = vp
			}
		case "elements":
			var elemsMap map[string]json.RawMessage
			if json.Unmarshal(tv, &elemsMap) == nil {
				keys := make([]string, 0, len(elemsMap))
				for id := range elemsMap {
					keys = append(keys, id)
				}
				sort.Strings(keys)
				for _, id := range keys {
					var el CanvasElement
					if json.Unmarshal(elemsMap[id], &el) == nil {
						if strings.TrimSpace(el.ID) == "" {
							el.ID = id
						}
						board.Elements = append(board.Elements, el)
					}
				}
			}
		default:
			if board.Extra == nil {
				board.Extra = make(map[string]json.RawMessage)
			}
			board.Extra[k] = tv
		}
	}
	board.SortByZ()
	return board, nil
}

// EncodeCanvasBoard serializes board into canonical pretty `structure/board.json`.
func EncodeCanvasBoard(board *CanvasBoard) (string, error) {
	obj := make(map[string]json.RawMessage, len(board.Extra)+6)
	for k, v := range board.Extra {
		obj[k] = v
	}
	ver := board.Version
	if ver <= 0 {
		ver = 1
	}
	obj["version"], _ = json.Marshal(ver)
	if len(board.Grid) > 0 {
		obj["grid"] = board.Grid
	} else {
		obj["grid"] = json.RawMessage(`"architectural"`)
	}
	if board.Theme != nil {
		obj["theme"], _ = json.Marshal(*board.Theme)
	}
	if board.Background != nil {
		obj["background"], _ = json.Marshal(*board.Background)
	}
	vp := board.Viewport
	if vp.Zoom <= 0 {
		vp.Zoom = 1
	}
	obj["viewport"], _ = json.Marshal(vp)
	elems := make(map[string]json.RawMessage, len(board.Elements))
	for i := range board.Elements {
		el := &board.Elements[i]
		raw, err := json.Marshal(el)
		if err != nil {
			return "", internalErr("marshal canvas element", err)
		}
		elems[el.ID] = raw
	}
	obj["elements"], _ = json.Marshal(elems)
	out, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return "", internalErr("serialize board JSON", err)
	}
	return string(out) + "\n", nil
}

func (b *CanvasBoard) SortByZ() {
	sort.SliceStable(b.Elements, func(i, j int) bool {
		if b.Elements[i].Z != b.Elements[j].Z {
			return b.Elements[i].Z < b.Elements[j].Z
		}
		return b.Elements[i].ID < b.Elements[j].ID
	})
}

func (b *CanvasBoard) UpsertElement(el CanvasElement) {
	for i := range b.Elements {
		if b.Elements[i].ID == el.ID {
			b.Elements[i] = el
			return
		}
	}
	b.Elements = append(b.Elements, el)
}

func (b *CanvasBoard) ElementRect(id string) (CanvasBounds, bool) {
	for i := range b.Elements {
		if b.Elements[i].ID == id {
			return b.Elements[i].Rect()
		}
	}
	return CanvasBounds{}, false
}

func (b *CanvasBoard) ContainerCount() int {
	n := 0
	for i := range b.Elements {
		if b.Elements[i].Type == "container" {
			n++
		}
	}
	return n
}

type canvasTopLevelEntry struct {
	id          string
	isContainer bool
	rect        CanvasBounds
}

func (b *CanvasBoard) topLevelRects() []canvasTopLevelEntry {
	var out []canvasTopLevelEntry
	for i := range b.Elements {
		el := &b.Elements[i]
		if el.ParentID != nil && strings.TrimSpace(*el.ParentID) != "" {
			continue
		}
		if r, ok := el.Rect(); ok {
			out = append(out, canvasTopLevelEntry{
				id:          el.ID,
				isContainer: el.Type == "container",
				rect:        r,
			})
		}
	}
	return out
}

func (b *CanvasBoard) childRects(frameID string) []CanvasBounds {
	var out []CanvasBounds
	for i := range b.Elements {
		el := &b.Elements[i]
		if el.ParentID != nil && strings.TrimSpace(*el.ParentID) == frameID {
			if r, ok := el.Rect(); ok {
				out = append(out, r)
			}
		}
	}
	return out
}

// ElementPatch is one `(elementID, rawJSON)` mutation emitted for CollabDoc CRDT sync.
type ElementPatch struct {
	ID  string
	Raw json.RawMessage
}

// AllocatedFrame is the result of AllocateFrame.
type AllocatedFrame struct {
	FrameID string
	Bounds  CanvasBounds
	Changed []ElementPatch
}

// CanvasMutation is the result of flowchart, sticky, or pinned image placement.
type CanvasMutation struct {
	FrameID    *string
	CreatedIDs []string
	Bounds     CanvasBounds
	Changed    []ElementPatch
}

// CanvasFrameSummary summarizes one whiteboard frame container.
type CanvasFrameSummary struct {
	ID         string
	Title      string
	ChildCount int
}

// CanvasStickySummary summarizes one categorized whiteboard sticky note.
type CanvasStickySummary struct {
	ID       string
	Category protocol.CanvasStickyCategory
	Title    string
	Body     *string
	FrameID  *string
}

// CanvasImageSummary summarizes one pinned image on the board.
type CanvasImageSummary struct {
	ID      string
	Alt     *string
	URI     string
	FrameID *string
}

// CanvasFlowEdgeSummary summarizes one connected flowchart arrow.
type CanvasFlowEdgeSummary struct {
	FromTitle string
	ToTitle   string
	Label     *string
}

// CanvasMeetingSummary is the semantic meeting digest extracted from a CanvasBoard.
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

func canvasRound1(v float64) float64 { return math.Round(v*10.0) / 10.0 }

// CanvasRectToWire converts a CanvasBounds to a protocol.CanvasRect.
func CanvasRectToWire(r CanvasBounds) protocol.CanvasRect {
	return protocol.CanvasRect{
		X: protocol.JsNumber(canvasRound1(r.X)),
		Y: protocol.JsNumber(canvasRound1(r.Y)),
		W: protocol.JsNumber(canvasRound1(r.W)),
		H: protocol.JsNumber(canvasRound1(r.H)),
	}
}

func upsertCanvasAndPatch(doc *CanvasBoard, el CanvasElement, changed *[]ElementPatch) {
	raw, _ := json.Marshal(el)
	*changed = append(*changed, ElementPatch{ID: el.ID, Raw: raw})
	doc.UpsertElement(el)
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

func scanNonOverlapping(cur CanvasBounds, obstacles []CanvasBounds, margin, startX, maxRowRight float64) (CanvasBounds, bool) {
	for i := 0; i < 256; i++ {
		hasBlocker := false
		blockerRight := 0.0
		blockerBottom := 0.0
		for _, o := range obstacles {
			if cur.IntersectsWithMargin(o, margin) {
				if !hasBlocker || o.Right() > blockerRight {
					blockerRight = o.Right()
				}
				if !hasBlocker || o.Bottom() > blockerBottom {
					blockerBottom = o.Bottom()
				}
				hasBlocker = true
			}
		}
		if !hasBlocker {
			return cur, true
		}
		nextX := canvasRound1(blockerRight + margin)
		if nextX+cur.W <= maxRowRight {
			cur.X = nextX
		} else {
			cur.X = startX
			cur.Y = canvasRound1(blockerBottom + margin)
		}
	}
	return cur, false
}

func resolveNonOverlapping(candidate CanvasBounds, obstacles []CanvasBounds, margin, maxRowRight float64) CanvasBounds {
	overlaps := false
	for _, o := range obstacles {
		if candidate.IntersectsWithMargin(o, margin) {
			overlaps = true
			break
		}
	}
	if !overlaps {
		return candidate
	}
	if placed, ok := scanNonOverlapping(candidate, obstacles, margin, canvasOriginX, maxRowRight); ok {
		return placed
	}
	maxBottom := canvasOriginY
	for _, o := range obstacles {
		if o.Bottom() > maxBottom {
			maxBottom = o.Bottom()
		}
	}
	return CanvasBounds{X: canvasOriginX, Y: canvasRound1(maxBottom + margin), W: candidate.W, H: candidate.H}
}

func findFrameRect(doc *CanvasBoard, w, h float64, placement protocol.CanvasFramePlacement, nearElementID *string) CanvasBounds {
	top := doc.topLevelRects()
	obstacles := make([]CanvasBounds, len(top))
	for i, t := range top {
		obstacles[i] = t.rect
	}
	if len(obstacles) == 0 {
		return CanvasBounds{X: canvasOriginX, Y: canvasOriginY, W: w, H: h}
	}
	var anchor *CanvasBounds
	if nearElementID != nil && strings.TrimSpace(*nearElementID) != "" {
		if r, ok := doc.ElementRect(strings.TrimSpace(*nearElementID)); ok {
			anchor = &r
		}
	}

	var candidate CanvasBounds
	switch placement {
	case protocol.CanvasFramePlacementBelow:
		if anchor != nil {
			candidate = CanvasBounds{X: anchor.X, Y: canvasRound1(anchor.Bottom() + canvasFrameGap), W: w, H: h}
		} else {
			minX := math.Inf(1)
			maxBottom := canvasOriginY
			for _, r := range obstacles {
				if r.X < minX {
					minX = r.X
				}
				if r.Bottom() > maxBottom {
					maxBottom = r.Bottom()
				}
			}
			if minX < canvasOriginX || math.IsInf(minX, 1) {
				minX = canvasOriginX
			}
			candidate = CanvasBounds{X: minX, Y: canvasRound1(maxBottom + canvasFrameGap), W: w, H: h}
		}
	case protocol.CanvasFramePlacementRightOf:
		if anchor != nil {
			candidate = CanvasBounds{X: canvasRound1(anchor.Right() + canvasFrameGap), Y: anchor.Y, W: w, H: h}
		} else {
			rightmost := obstacles[0]
			for _, r := range obstacles[1:] {
				if r.Right() > rightmost.Right() {
					rightmost = r
				}
			}
			candidate = CanvasBounds{X: canvasRound1(rightmost.Right() + canvasFrameGap), Y: rightmost.Y, W: w, H: h}
		}
	default:
		if anchor != nil {
			candidate = CanvasBounds{X: canvasRound1(anchor.Right() + canvasFrameGap), Y: anchor.Y, W: w, H: h}
		} else {
			var frames []CanvasBounds
			for _, t := range top {
				if t.isContainer {
					frames = append(frames, t.rect)
				}
			}
			if len(frames) == 0 {
				maxBottom := canvasOriginY
				for _, r := range obstacles {
					if r.Bottom() > maxBottom {
						maxBottom = r.Bottom()
					}
				}
				candidate = CanvasBounds{X: canvasOriginX, Y: canvasRound1(maxBottom + 36.0), W: w, H: h}
			} else {
				lastRowY := frames[0].Y
				for _, r := range frames[1:] {
					if r.Y > lastRowY {
						lastRowY = r.Y
					}
				}
				rowRight := canvasOriginX
				rowBottom := canvasOriginY
				for _, r := range frames {
					if math.Abs(r.Y-lastRowY) <= 120.0 {
						if r.Right() > rowRight {
							rowRight = r.Right()
						}
						if r.Bottom() > rowBottom {
							rowBottom = r.Bottom()
						}
					}
				}
				nextX := canvasRound1(rowRight + canvasFrameGap)
				if nextX+w <= canvasMaxRowWidth {
					y := lastRowY
					if y < canvasOriginY {
						y = canvasOriginY
					}
					candidate = CanvasBounds{X: nextX, Y: y, W: w, H: h}
				} else {
					candidate = CanvasBounds{X: canvasOriginX, Y: canvasRound1(rowBottom + canvasFrameGap), W: w, H: h}
				}
			}
		}
	}
	return resolveNonOverlapping(candidate, obstacles, canvasFrameGap, canvasMaxRowWidth)
}

// AllocateFrame allocates a guaranteed non-overlapping Frame container on doc.
func AllocateFrame(doc *CanvasBoard, req protocol.NoteCanvasAllocateFrameRequest, generatedID string) (AllocatedFrame, error) {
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

	w := canvasDefaultFrameW
	if req.Width != nil {
		w = math.Max(240, math.Min(2400, float64(*req.Width)))
	}
	h := canvasDefaultFrameH
	if req.Height != nil {
		h = math.Max(180, math.Min(1800, float64(*req.Height)))
	}
	placement := protocol.CanvasFramePlacementAuto
	if req.Placement != nil {
		placement = *req.Placement
	}
	rect := findFrameRect(doc, w, h, placement, req.NearElementId)
	fill := canvasFrameFillCycle[doc.ContainerCount()%len(canvasFrameFillCycle)]
	if req.Fill != nil && strings.TrimSpace(*req.Fill) != "" {
		fill = strings.TrimSpace(*req.Fill)
	}
	el := CanvasElement{
		ID:    frameID,
		Type:  "container",
		Z:     1,
		X:     canvasRound1(rect.X),
		Y:     canvasRound1(rect.Y),
		W:     canvasRound1(rect.W),
		H:     canvasRound1(rect.H),
		Title: title,
		Fill:  fill,
	}
	var changed []ElementPatch
	upsertCanvasAndPatch(doc, el, &changed)
	return AllocatedFrame{FrameID: frameID, Bounds: rect, Changed: changed}, nil
}

// AddSticky places a categorized sticky note inside a target frame or near an element without overlapping.
func AddSticky(doc *CanvasBoard, req protocol.NoteCanvasAddStickyRequest, generatedID string) (CanvasMutation, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return CanvasMutation{}, invalidInputErr("sticky title must not be empty", nil)
	}
	cat := req.Category
	if cat == "" {
		cat = protocol.CanvasStickyCategoryTopic
	}
	var parentID *string
	var rect CanvasBounds
	if req.FrameId != nil && strings.TrimSpace(*req.FrameId) != "" {
		fid := strings.TrimSpace(*req.FrameId)
		fr, ok := doc.ElementRect(fid)
		if !ok {
			return CanvasMutation{}, noteNotFoundErr(fmt.Sprintf("target frame '%s' not found on board", fid))
		}
		parentID = &fid
		kids := doc.childRects(fid)
		startX := canvasRound1(fr.X + canvasFramePad)
		startY := canvasRound1(fr.Y + canvasFrameHeaderH + canvasFramePad)
		cand := CanvasBounds{X: startX, Y: startY, W: canvasDefaultStickyW, H: canvasDefaultStickyH}
		maxRight := math.Max(fr.Right()-canvasFramePad, startX+canvasDefaultStickyW)
		if placed, ok := scanNonOverlapping(cand, kids, canvasItemGap, startX, maxRight); ok {
			rect = placed
		} else {
			rect = resolveNonOverlapping(cand, kids, canvasItemGap, maxRight)
		}
	} else {
		top := doc.topLevelRects()
		obstacles := make([]CanvasBounds, len(top))
		for i, t := range top {
			obstacles[i] = t.rect
		}
		cand := CanvasBounds{X: canvasOriginX, Y: canvasOriginY, W: canvasDefaultStickyW, H: canvasDefaultStickyH}
		if req.NearElementId != nil && strings.TrimSpace(*req.NearElementId) != "" {
			nid := strings.TrimSpace(*req.NearElementId)
			anchor, ok := doc.ElementRect(nid)
			if !ok {
				return CanvasMutation{}, noteNotFoundErr(fmt.Sprintf("nearElementId '%s' not found on board", nid))
			}
			cand = CanvasBounds{X: canvasRound1(anchor.Right() + canvasItemGap), Y: anchor.Y, W: canvasDefaultStickyW, H: canvasDefaultStickyH}
		}
		rect = resolveNonOverlapping(cand, obstacles, canvasItemGap, canvasMaxRowWidth)
	}

	fill, badge := stickyStyle(cat)
	body := ""
	if req.Body != nil {
		body = strings.TrimSpace(*req.Body)
	}
	el := CanvasElement{
		ID:          generatedID,
		Type:        "shape",
		Z:           10,
		ParentID:    parentID,
		X:           canvasRound1(rect.X),
		Y:           canvasRound1(rect.Y),
		W:           canvasRound1(rect.W),
		H:           canvasRound1(rect.H),
		Shape:       "sticky",
		Title:       title,
		Body:        body,
		Fill:        fill,
		StrokeStyle: "solid",
		Badge:       strPtr(badge),
		Align:       "center",
		Category:    string(cat),
	}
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
func DrawFlowchart(doc *CanvasBoard, req protocol.NoteCanvasDrawFlowchartRequest, nextID func(prefix string) string) (CanvasMutation, error) {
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

	baseX, baseY := canvasOriginX, canvasOriginY
	var frameID *string
	if req.FrameId != nil && strings.TrimSpace(*req.FrameId) != "" {
		fid := strings.TrimSpace(*req.FrameId)
		fr, ok := doc.ElementRect(fid)
		if !ok {
			return CanvasMutation{}, noteNotFoundErr(fmt.Sprintf("target frame '%s' not found on board", fid))
		}
		frameID = &fid
		baseX = canvasRound1(fr.X + canvasFramePad)
		baseY = canvasRound1(fr.Y + canvasFrameHeaderH + canvasFramePad)
	}

	var changed []ElementPatch
	var createdIDs []string
	boardIDByInput := make(map[string]string, len(req.Nodes))
	var union CanvasBounds
	hasUnion := false

	for li, group := range byLayer {
		for gi, ni := range group {
			n := req.Nodes[ni]
			nw := canvasDefaultNodeW
			if n.W != nil {
				nw = math.Max(120, float64(*n.W))
			}
			nh := canvasDefaultNodeH
			if n.H != nil {
				nh = math.Max(64, float64(*n.H))
			}
			var x, y float64
			if dir == protocol.CanvasFlowDirectionTb {
				x = canvasRound1(baseX + float64(gi)*(canvasDefaultNodeW+canvasFlowColGap))
				y = canvasRound1(baseY + float64(li)*(canvasDefaultNodeH+canvasFlowRowGap))
			} else {
				x = canvasRound1(baseX + float64(li)*(canvasDefaultNodeW+canvasFlowColGap))
				y = canvasRound1(baseY + float64(gi)*(canvasDefaultNodeH+canvasFlowRowGap))
			}
			elID := nextID("fn")
			boardIDByInput[strings.TrimSpace(n.ID)] = elID
			body := ""
			if n.Body != nil {
				body = strings.TrimSpace(*n.Body)
			}
			fill := "paper"
			if n.Fill != nil && strings.TrimSpace(*n.Fill) != "" {
				fill = strings.TrimSpace(*n.Fill)
			}
			shape := "rounded"
			if n.Shape != nil && strings.TrimSpace(*n.Shape) != "" {
				shape = strings.TrimSpace(*n.Shape)
			}
			el := CanvasElement{
				ID:          elID,
				Type:        "shape",
				Z:           10,
				ParentID:    frameID,
				X:           x,
				Y:           y,
				W:           nw,
				H:           nh,
				Shape:       shape,
				Title:       n.Title,
				Body:        body,
				Fill:        fill,
				StrokeStyle: "solid",
				Badge:       n.Badge,
				Align:       "center",
			}
			upsertCanvasAndPatch(doc, el, &changed)
			createdIDs = append(createdIDs, elID)
			r := CanvasBounds{X: x, Y: y, W: nw, H: nh}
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
		label := ""
		if e.Label != nil {
			label = *e.Label
		}
		arrow := CanvasElement{
			ID:          arrowID,
			Type:        "arrow",
			Z:           15,
			ParentID:    frameID,
			From:        &CanvasArrowEndpoint{ID: boardIDByInput[strings.TrimSpace(e.From)], Side: "auto"},
			To:          &CanvasArrowEndpoint{ID: boardIDByInput[strings.TrimSpace(e.To)], Side: "auto"},
			Label:       label,
			Curve:       "curved",
			StrokeStyle: "solid",
			StartHead:   "none",
			EndHead:     "arrow",
		}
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
func PinImage(doc *CanvasBoard, req protocol.NoteCanvasPinImageRequest, resolvedURI, generatedID string) (CanvasMutation, error) {
	uri := strings.TrimSpace(resolvedURI)
	if uri == "" {
		return CanvasMutation{}, invalidInputErr("pinImage requires a non-empty 'uri' or 'attachmentId'", nil)
	}
	w := canvasDefaultImageW
	if req.W != nil {
		w = math.Max(120, math.Min(1200, float64(*req.W)))
	}
	h := canvasDefaultImageH
	if req.H != nil {
		h = math.Max(90, math.Min(1000, float64(*req.H)))
	}
	var parentID *string
	var rect CanvasBounds
	if req.FrameId != nil && strings.TrimSpace(*req.FrameId) != "" {
		fid := strings.TrimSpace(*req.FrameId)
		fr, ok := doc.ElementRect(fid)
		if !ok {
			return CanvasMutation{}, noteNotFoundErr(fmt.Sprintf("target frame '%s' not found on board", fid))
		}
		parentID = &fid
		kids := doc.childRects(fid)
		startX := canvasRound1(fr.X + canvasFramePad)
		startY := canvasRound1(fr.Y + canvasFrameHeaderH + canvasFramePad)
		cand := CanvasBounds{X: startX, Y: startY, W: w, H: h}
		rect = resolveNonOverlapping(cand, kids, canvasItemGap, math.Max(fr.Right()-canvasFramePad, startX+w))
	} else {
		top := doc.topLevelRects()
		obstacles := make([]CanvasBounds, len(top))
		for i, t := range top {
			obstacles[i] = t.rect
		}
		cand := CanvasBounds{X: canvasOriginX, Y: canvasOriginY, W: w, H: h}
		rect = resolveNonOverlapping(cand, obstacles, canvasItemGap, canvasMaxRowWidth)
	}
	el := CanvasElement{
		ID:       generatedID,
		Type:     "image",
		Z:        8,
		ParentID: parentID,
		X:        rect.X,
		Y:        rect.Y,
		W:        rect.W,
		H:        rect.H,
		URI:      uri,
		Alt:      req.Alt,
	}
	var changed []ElementPatch
	upsertCanvasAndPatch(doc, el, &changed)
	return CanvasMutation{
		FrameID:    parentID,
		CreatedIDs: []string{generatedID},
		Bounds:     rect,
		Changed:    changed,
	}, nil
}

func encodeBoardMetaRaw(board *CanvasBoard) json.RawMessage {
	meta := struct {
		Grid       json.RawMessage `json:"grid,omitempty"`
		Theme      *string         `json:"theme,omitempty"`
		Background *string         `json:"background,omitempty"`
		Viewport   CanvasViewport  `json:"viewport"`
	}{
		Grid:       board.Grid,
		Theme:      board.Theme,
		Background: board.Background,
		Viewport:   board.Viewport,
	}
	if len(meta.Grid) == 0 {
		meta.Grid = json.RawMessage(`"architectural"`)
	}
	if meta.Viewport.Zoom <= 0 {
		meta.Viewport.Zoom = 1
	}
	raw, _ := json.Marshal(meta)
	return raw
}

// SyncCanvasPatchesIntoDoc seeds all board elements into CollabDoc entries (`board/meta` + `elements/<id>`)
// and applies changed elements as property-level LWWMap patches.
func SyncCanvasPatchesIntoDoc(collab *CollabDoc, doc *CanvasBoard, changed []ElementPatch) error {
	if err := patchEntryRaw(collab, "board/meta", encodeBoardMetaRaw(doc)); err != nil {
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
		if _, ok := patched[el.ID]; ok {
			continue
		}
		path := "elements/" + el.ID
		if _, ok := existing[path]; !ok {
			raw, _ := json.Marshal(el)
			if err := patchEntryRaw(collab, path, raw); err != nil {
				return err
			}
		}
	}
	return nil
}

// SyncCanvasFullIntoDoc reconciles all CRDT entries (`board/meta` + `elements/*`) to match doc.
func SyncCanvasFullIntoDoc(collab *CollabDoc, doc *CanvasBoard) error {
	if err := patchEntryRaw(collab, "board/meta", encodeBoardMetaRaw(doc)); err != nil {
		return err
	}
	existing := collab.ProjectSnapshot().Entries
	live := make(map[string]struct{}, len(doc.Elements))
	for i := range doc.Elements {
		el := &doc.Elements[i]
		path := "elements/" + el.ID
		raw, _ := json.Marshal(el)
		if err := patchEntryRaw(collab, path, raw); err != nil {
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

// ProjectCanvasFromSnapshot projects a typed CanvasBoard from a CollabDoc snapshot's `elements/*` + `board/meta`.
func ProjectCanvasFromSnapshot(snap crdt.DocSnapshot) (*CanvasBoard, bool) {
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

	board := DefaultCanvasBoard()
	if metaVal, ok := snap.Entries["board/meta"]; ok && metaVal.Kind == crdt.KindMap {
		if rawMeta, err := metaVal.MarshalJSON(); err == nil {
			var decoded struct {
				Grid       json.RawMessage `json:"grid"`
				Theme      *string         `json:"theme"`
				Background *string         `json:"background"`
				Viewport   *CanvasViewport `json:"viewport"`
			}
			if json.Unmarshal(rawMeta, &decoded) == nil {
				if len(decoded.Grid) > 0 {
					board.Grid = decoded.Grid
				}
				if decoded.Theme != nil {
					board.Theme = decoded.Theme
				}
				if decoded.Background != nil {
					board.Background = decoded.Background
				}
				if decoded.Viewport != nil {
					board.Viewport = *decoded.Viewport
					if board.Viewport.Zoom <= 0 {
						board.Viewport.Zoom = 1
					}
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
		var el CanvasElement
		if json.Unmarshal(raw, &el) == nil {
			if strings.TrimSpace(el.ID) == "" {
				el.ID = id
			}
			board.Elements = append(board.Elements, el)
		}
	}
	board.SortByZ()
	return &board, true
}

// SummarizeCanvas extracts frames, categorized stickies, flowchart nodes/edges, and pinned images.
func SummarizeCanvas(doc *CanvasBoard) CanvasMeetingSummary {
	summary := CanvasMeetingSummary{TotalElements: len(doc.Elements)}
	childCounts := make(map[string]int)
	nodeTitles := make(map[string]string, len(doc.Elements))
	for i := range doc.Elements {
		el := &doc.Elements[i]
		if el.ParentID != nil && strings.TrimSpace(*el.ParentID) != "" {
			childCounts[strings.TrimSpace(*el.ParentID)]++
		}
		nodeTitles[el.ID] = el.DisplayTitle()
	}

	for i := range doc.Elements {
		el := &doc.Elements[i]
		parentID := cleanOptStr(el.ParentID)
		title := el.DisplayTitle()
		switch el.Type {
		case "container":
			summary.Frames = append(summary.Frames, CanvasFrameSummary{
				ID:         el.ID,
				Title:      title,
				ChildCount: childCounts[el.ID],
			})
		case "image":
			summary.Images = append(summary.Images, CanvasImageSummary{
				ID:      el.ID,
				Alt:     cleanOptStr(el.Alt),
				URI:     strings.TrimSpace(el.URI),
				FrameID: parentID,
			})
		case "arrow":
			if el.From != nil && el.To != nil && strings.TrimSpace(el.From.ID) != "" && strings.TrimSpace(el.To.ID) != "" {
				fid := strings.TrimSpace(el.From.ID)
				tid := strings.TrimSpace(el.To.ID)
				fromTitle := nodeTitles[fid]
				if fromTitle == "" {
					fromTitle = fid
				}
				toTitle := nodeTitles[tid]
				if toTitle == "" {
					toTitle = tid
				}
				var lbl *string
				if t := strings.TrimSpace(el.Label); t != "" {
					lbl = &t
				}
				summary.FlowEdges = append(summary.FlowEdges, CanvasFlowEdgeSummary{
					FromTitle: fromTitle,
					ToTitle:   toTitle,
					Label:     lbl,
				})
			}
		case "shape":
			if el.Shape == "sticky" || strings.TrimSpace(el.Category) != "" {
				cat := inferCanvasStickyCategory(el)
				var body *string
				if t := strings.TrimSpace(el.Body); t != "" {
					body = &t
				}
				sticky := CanvasStickySummary{
					ID:       el.ID,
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
		case "text":
			if title != "" {
				summary.FlowNodes = append(summary.FlowNodes, title)
			}
		}
	}
	return summary
}

func inferCanvasStickyCategory(el *CanvasElement) protocol.CanvasStickyCategory {
	if c, ok := protocol.ParseCanvasStickyCategory(strings.ToLower(strings.TrimSpace(el.Category))); ok {
		return c
	}
	if el.Badge != nil {
		switch strings.TrimSpace(*el.Badge) {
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
	switch strings.ToLower(strings.TrimSpace(el.Fill)) {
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

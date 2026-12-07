package whiteboard

import "strings"

// PresenceColor identifies one of the 6 collaborator palette accents.
type PresenceColor string

const (
	PresenceCoral    PresenceColor = "coral"
	PresenceTeal     PresenceColor = "teal"
	PresenceBlue     PresenceColor = "blue"
	PresenceLeaf     PresenceColor = "leaf"
	PresenceWheat    PresenceColor = "wheat"
	PresenceLavender PresenceColor = "lavender"
)

// AllPresenceColors lists all 6 collaborator palette colors.
var AllPresenceColors = [6]PresenceColor{
	PresenceCoral,
	PresenceTeal,
	PresenceBlue,
	PresenceLeaf,
	PresenceWheat,
	PresenceLavender,
}

// PresenceColorFromWire normalizes a wire presence color name.
func PresenceColorFromWire(raw string) PresenceColor {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "teal":
		return PresenceTeal
	case "blue", "water":
		return PresenceBlue
	case "leaf", "green":
		return PresenceLeaf
	case "wheat", "amber", "sun":
		return PresenceWheat
	case "lavender", "purple", "accent":
		return PresenceLavender
	default:
		return PresenceCoral
	}
}

// String returns the wire name for c.
func (c PresenceColor) String() string {
	if c == "" {
		return string(PresenceCoral)
	}
	return string(c)
}

// PresenceColorForActorID deterministically assigns one of 6 high-contrast
// collaborator palette colors from an actor/agent ID using FNV-1a 64-bit.
func PresenceColorForActorID(actorID string) PresenceColor {
	var h uint64 = 14695981039346656037
	for i := 0; i < len(actorID); i++ {
		h ^= uint64(actorID[i])
		h *= 1099511628211
	}
	return AllPresenceColors[int(h%uint64(len(AllPresenceColors)))]
}

// PresenceKind classifies how a collaborator presence is rendered.
type PresenceKind string

const (
	PresenceKindCursor      PresenceKind = "cursor"
	PresenceKindBlockCursor PresenceKind = "block_cursor"
	PresenceKindSelection   PresenceKind = "selection"
	PresenceKindHighlight   PresenceKind = "highlight"
	PresenceKindClaim       PresenceKind = "claim"
	PresenceKindViewport    PresenceKind = "viewport"
)

// PresenceKindFromWire normalizes a wire presence kind.
func PresenceKindFromWire(raw string) PresenceKind {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "block_cursor", "blockcursor":
		return PresenceKindBlockCursor
	case "selection":
		return PresenceKindSelection
	case "highlight":
		return PresenceKindHighlight
	case "claim":
		return PresenceKindClaim
	case "viewport":
		return PresenceKindViewport
	default:
		return PresenceKindCursor
	}
}

// String returns the canonical wire string for k.
func (k PresenceKind) String() string {
	if k == "" {
		return string(PresenceKindCursor)
	}
	return string(k)
}

// PresenceViewport describes a remote collaborator's visible world viewport.
type PresenceViewport struct {
	X    float64  `json:"x"`
	Y    float64  `json:"y"`
	W    float64  `json:"w"`
	H    float64  `json:"h"`
	Zoom *float64 `json:"zoom,omitempty"`
}

// Clone returns a deep copy of PresenceViewport.
func (v PresenceViewport) Clone() PresenceViewport {
	out := v
	out.Zoom = cloneF64Ptr(v.Zoom)
	return out
}

// Rect returns the finite positive rectangle for v, or false if invalid.
func (v PresenceViewport) Rect() (Rect2, bool) {
	if isFinite(v.X) && isFinite(v.Y) && isFinite(v.W) && isFinite(v.H) && v.W > 1.0 && v.H > 1.0 {
		return Rect2{X: v.X, Y: v.Y, W: v.W, H: v.H}, true
	}
	return ZeroRect, false
}

// Center returns the midpoint of the viewport.
func (v PresenceViewport) Center() Point2 {
	return Point2{X: v.X + v.W*0.5, Y: v.Y + v.H*0.5}
}

// Presence represents a live collaborator cursor, selection, highlight, claim, or viewport.
type Presence struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Color       PresenceColor     `json:"color"`
	CustomColor *string           `json:"custom_color,omitempty"`
	Kind        PresenceKind      `json:"kind"`
	X           float64           `json:"x"`
	Y           float64           `json:"y"`
	W           *float64          `json:"w,omitempty"`
	H           *float64          `json:"h,omitempty"`
	Status      *string           `json:"status,omitempty"`
	SelectedIDs []ElementID       `json:"selected_ids"`
	Viewport    *PresenceViewport `json:"viewport,omitempty"`
	UpdatedAt   *int64            `json:"updated_at,omitempty"`
	HasCursor   bool              `json:"has_cursor"`
	HideLabel   bool              `json:"hide_label"`
	Rev         int64             `json:"rev"`
}

// DefaultPresence constructs a Presence with canonical defaults (HasCursor = true, Coral, Cursor).
func DefaultPresence() Presence {
	return Presence{
		Color:     PresenceCoral,
		Kind:      PresenceKindCursor,
		HasCursor: true,
	}
}

// Clone returns a deep copy of Presence.
func (p Presence) Clone() Presence {
	out := p
	out.CustomColor = cloneStrPtr(p.CustomColor)
	out.W = cloneF64Ptr(p.W)
	out.H = cloneF64Ptr(p.H)
	out.Status = cloneStrPtr(p.Status)
	if p.SelectedIDs != nil {
		out.SelectedIDs = append([]ElementID(nil), p.SelectedIDs...)
	}
	if p.Viewport != nil {
		vp := p.Viewport.Clone()
		out.Viewport = &vp
	}
	if p.UpdatedAt != nil {
		v := *p.UpdatedAt
		out.UpdatedAt = &v
	}
	return out
}

// RegionRect returns the explicit highlight/selection/claim rectangle if present and valid.
func (p *Presence) RegionRect() (Rect2, bool) {
	if p.W == nil || p.H == nil {
		return ZeroRect, false
	}
	w, h := *p.W, *p.H
	if !isFinite(w) || w <= 1.0 || !isFinite(h) || h <= 1.0 {
		return ZeroRect, false
	}
	if !isFinite(p.X) || !isFinite(p.Y) || p.Kind == PresenceKindViewport {
		return ZeroRect, false
	}
	return Rect2{X: p.X, Y: p.Y, W: w, H: h}, true
}

// FocusPoint returns the world-space center of attention for p.
func (p *Presence) FocusPoint() Point2 {
	if p.Viewport != nil {
		if r, ok := p.Viewport.Rect(); ok {
			return r.Center()
		}
	}
	if r, ok := p.RegionRect(); ok {
		return r.Center()
	}
	return Point2{X: p.X, Y: p.Y}
}

// CanvasGuidance tracks collaborative camera guidance: following an actor,
// focusing an element or world region, and highlighting target elements.
type CanvasGuidance struct {
	FollowActorID  *string     `json:"followActorId,omitempty"`
	FocusRect      *Rect2      `json:"focusRect,omitempty"`
	FocusElementID *ElementID  `json:"focusElementId,omitempty"`
	HighlightIDs   []ElementID `json:"highlightIds,omitempty"`
	Banner         string      `json:"banner,omitempty"`
}

// Follow sets the guidance state to follow actorID (empty string clears follow).
func (g *CanvasGuidance) Follow(actorID string) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		g.FollowActorID = nil
		return
	}
	g.FollowActorID = &actorID
}

// ClearFollow disables actor following.
func (g *CanvasGuidance) ClearFollow() {
	g.FollowActorID = nil
}

// FocusElement targets a specific element and highlights it.
func (g *CanvasGuidance) FocusElement(id ElementID, banner string) {
	g.FocusElementID = &id
	g.FocusRect = nil
	g.HighlightIDs = []ElementID{id}
	g.Banner = banner
}

// FocusRegion targets an arbitrary world rectangle.
func (g *CanvasGuidance) FocusRegion(rect Rect2, banner string) {
	r := rect
	g.FocusRect = &r
	g.FocusElementID = nil
	g.Banner = banner
}

// SetHighlights sets the highlighted element IDs for guidance overlays.
func (g *CanvasGuidance) SetHighlights(ids ...ElementID) {
	if len(ids) == 0 {
		g.HighlightIDs = nil
		return
	}
	g.HighlightIDs = append([]ElementID(nil), ids...)
}

// Clear resets all guidance targets.
func (g *CanvasGuidance) Clear() {
	g.FollowActorID = nil
	g.FocusRect = nil
	g.FocusElementID = nil
	g.HighlightIDs = nil
	g.Banner = ""
}

// ResolveCamera computes the target camera for the current guidance state, if any.
func (g *CanvasGuidance) ResolveCamera(ctrl *WhiteboardController) (Camera, bool) {
	if ctrl == nil {
		return Camera{}, false
	}
	if g.FollowActorID != nil {
		actor := *g.FollowActorID
		for i := range ctrl.Doc.Presences {
			p := &ctrl.Doc.Presences[i]
			if p.ID == actor || p.Name == actor {
				return ctrl.ComputeFollowCamera(p), true
			}
		}
	}
	if g.FocusElementID != nil {
		if r, ok := ctrl.Lookup[*g.FocusElementID]; ok {
			cam := ctrl.Camera
			cam.FitBounds(r, ctrl.ViewportW, ctrl.ViewportH, 72.0, 1.8)
			return cam, true
		}
	}
	if g.FocusRect != nil {
		cam := ctrl.Camera
		cam.FitBounds(*g.FocusRect, ctrl.ViewportW, ctrl.ViewportH, 48.0, 1.8)
		return cam, true
	}
	return Camera{}, false
}

// ApplyGuidance applies g to ctrl, updating follow actor or smoothly panning to focus.
func (g *CanvasGuidance) ApplyGuidance(ctrl *WhiteboardController, animate bool) []ControllerEffect {
	if ctrl == nil {
		return nil
	}
	if g.FollowActorID != nil {
		return ctrl.RunAction(BoardAction{Kind: ActionFollowActor, Actor: cloneStrPtr(g.FollowActorID)})
	}
	if target, ok := g.ResolveCamera(ctrl); ok {
		return ctrl.PanCameraTo(target, animate)
	}
	return nil
}

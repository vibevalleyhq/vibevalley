package platform

import (
	"math"
	"sort"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// IslandRect is a screen-space rectangle in logical points (origin bottom-left on macOS AppKit,
// matching apps/island/Sources/IslandCore/Geometry.swift).
type IslandRect struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

func (r IslandRect) MinX() float64 { return r.X }
func (r IslandRect) MaxX() float64 { return r.X + r.W }
func (r IslandRect) MidX() float64 { return r.X + r.W/2 }
func (r IslandRect) MinY() float64 { return r.Y }
func (r IslandRect) MaxY() float64 { return r.Y + r.H }
func (r IslandRect) MidY() float64 { return r.Y + r.H/2 }

// Contains reports whether point (px, py) lies inside or on the boundary of r.
func (r IslandRect) Contains(px, py float64) bool {
	return px >= r.MinX() && px <= r.MaxX() && py >= r.MinY() && py <= r.MaxY()
}

// ScreenShape describes display geometry needed to anchor the Dynamic Island.
type ScreenShape struct {
	Frame         IslandRect
	Notch         *IslandRect
	MenuBarHeight float64
}

// Exact layout constants matching apps/island/Sources/IslandCore/Geometry.swift.
const (
	IslandWing                  float64 = 116
	IslandMinimalWing           float64 = 64
	IslandTabWidth              float64 = 250
	IslandMinimalTabWidth       float64 = 172
	IslandOpenWidth             float64 = 440
	IslandRowHeight             float64 = 46
	IslandOverflowFooterHeight  float64 = 24
	IslandOpenPadding           float64 = 10
	IslandMaxRows               int     = 6
	IslandClosedEarRadius       float64 = 7
	IslandOpenEarRadius         float64 = 11
	IslandCanvasHorizontalBleed float64 = 32
	IslandCanvasBottomBleed     float64 = 34
	IslandHoverIntentDelay              = 65 * time.Millisecond
	IslandCloseGraceDelay               = 260 * time.Millisecond
)

// ComputeNotch derives the hardware camera notch rectangle from top menu bar insets.
func ComputeNotch(frame IslandRect, topInset, leftWidth, rightWidth float64) *IslandRect {
	width := frame.W - leftWidth - rightWidth
	if topInset <= 0 || width <= 0 {
		return nil
	}
	return &IslandRect{
		X: frame.MinX() + leftWidth,
		Y: frame.MaxY() - topInset,
		W: width,
		H: topInset,
	}
}

// IslandStripHeight returns the collapsed top strip height (notch height or clamped 24..32pt menu bar).
func IslandStripHeight(s ScreenShape) float64 {
	if s.Notch != nil {
		return s.Notch.H
	}
	h := s.MenuBarHeight
	if h < 24 {
		h = 24
	}
	if h > 32 {
		h = 32
	}
	return h
}

// IslandOpenLines returns the number of lines rendered when expanded (rows, or 1 idle line when strip.idle is set).
func IslandOpenLines(g protocol.HostIslandGlance) int {
	if len(g.Rows) > 0 {
		return len(g.Rows)
	}
	if g.Strip.Idle != "" {
		return 1
	}
	return 0
}

// IslandOverflowCount returns how many tracked items exceed IslandMaxRows.
func IslandOverflowCount(g protocol.HostIslandGlance) int {
	total := len(g.Rows)
	if sum := g.Working + g.Waiting; sum > total {
		total = sum
	}
	visible := len(g.Rows)
	if visible > IslandMaxRows {
		visible = IslandMaxRows
	}
	if total <= visible {
		return 0
	}
	return total - visible
}

// CompactAvatars picks up to limit rows for the collapsed left-wing avatar cluster using the
// exact 6-tier priority order and agentId deduplication from Geometry.swift.
func CompactAvatars(rows []protocol.HostIslandGlanceRow, limit int) []protocol.HostIslandGlanceRow {
	if limit <= 0 || len(rows) == 0 {
		return nil
	}
	type indexed struct {
		idx  int
		rank int
		row  protocol.HostIslandGlanceRow
	}
	rankOf := func(r protocol.HostIslandGlanceRow) int {
		hasAvatar := r.AvatarPath != nil && *r.AvatarPath != ""
		hasAgent := (r.AgentName != nil && *r.AgentName != "") || (r.AgentId != nil && *r.AgentId != "")
		isWorking := r.Tone == "working"
		switch {
		case isWorking && hasAvatar:
			return 0
		case isWorking && !hasAvatar && hasAgent:
			return 1
		case !isWorking && hasAvatar:
			return 2
		case !isWorking && !hasAvatar && hasAgent:
			return 3
		case isWorking:
			return 4
		default:
			return 5
		}
	}

	ordered := make([]indexed, len(rows))
	for i, r := range rows {
		ordered[i] = indexed{idx: i, rank: rankOf(r), row: r}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].rank != ordered[j].rank {
			return ordered[i].rank < ordered[j].rank
		}
		return ordered[i].idx < ordered[j].idx
	})

	picked := make([]protocol.HostIslandGlanceRow, 0, limit)
	seenAgents := make(map[string]bool)
	pickedIssues := make(map[string]bool)

	for _, item := range ordered {
		if len(picked) >= limit {
			break
		}
		if item.row.AgentId != nil && *item.row.AgentId != "" {
			if seenAgents[*item.row.AgentId] {
				continue
			}
			seenAgents[*item.row.AgentId] = true
		}
		picked = append(picked, item.row)
		pickedIssues[item.row.Issue] = true
	}
	if len(picked) < limit {
		for _, item := range ordered {
			if len(picked) >= limit {
				break
			}
			if pickedIssues[item.row.Issue] {
				continue
			}
			picked = append(picked, item.row)
			pickedIssues[item.row.Issue] = true
		}
	}
	return picked
}

// IslandHitFrame computes the pointer hit region bleeding past the screen's top bezel so
// a cursor resting against the camera notch still hovers the island.
func IslandHitFrame(panelFrame IslandRect, shape ScreenShape, open bool) IslandRect {
	const horizPad = 4.0
	bottomPad := 4.0
	if open {
		bottomPad = 6.0
	}
	topEdge := math.Max(panelFrame.MaxY(), shape.Frame.MaxY()) + 4.0
	minY := panelFrame.MinY() - bottomPad
	h := topEdge - minY
	if h < 0 {
		h = 0
	}
	return IslandRect{
		X: panelFrame.MinX() - horizPad,
		Y: minY,
		W: panelFrame.W + horizPad*2,
		H: h,
	}
}

// IslandFrame computes the exact closed or expanded pill frame centered on the notch (or screen).
func IslandFrame(s ScreenShape, open bool, rows int, compactStyle protocol.HostIslandCompactStyle, hasOverflow bool) IslandRect {
	strip := IslandStripHeight(s)
	activeWing := IslandWing
	activeTab := IslandTabWidth
	if compactStyle == protocol.HostIslandCompactStyleMinimalBar {
		activeWing = IslandMinimalWing
		activeTab = IslandMinimalTabWidth
	}
	closedWidth := activeTab
	if s.Notch != nil {
		closedWidth = s.Notch.W + 2*activeWing
	}

	shown := rows
	if shown < 0 {
		shown = 0
	}
	if shown > IslandMaxRows {
		shown = IslandMaxRows
	}
	isExpanded := open && shown > 0
	width := closedWidth
	if isExpanded && IslandOpenWidth > width {
		width = IslandOpenWidth
	}
	footer := 0.0
	if isExpanded && hasOverflow {
		footer = IslandOverflowFooterHeight
	}
	height := strip
	if isExpanded {
		height = strip + IslandOpenPadding + float64(shown)*IslandRowHeight + footer + IslandOpenPadding
	}
	midX := s.Frame.MidX()
	if s.Notch != nil {
		midX = s.Notch.MidX()
	}
	return IslandRect{
		X: math.Round(midX - width/2),
		Y: s.Frame.MaxY() - height,
		W: width,
		H: height,
	}
}

// IslandCanvasFrame returns the stable transparent canvas frame anchored to the top bezel,
// sized for maximum expansion plus horizontal/bottom bleed so springs & shadows never clip.
func IslandCanvasFrame(s ScreenShape) IslandRect {
	maxExpanded := IslandFrame(s, true, IslandMaxRows, protocol.HostIslandCompactStyleAvatarsAndAction, true)
	width := maxExpanded.W + 2*IslandCanvasHorizontalBleed
	height := maxExpanded.H + IslandCanvasBottomBleed
	midX := s.Frame.MidX()
	if s.Notch != nil {
		midX = s.Notch.MidX()
	}
	return IslandRect{
		X: math.Round(midX - width/2),
		Y: s.Frame.MaxY() - height,
		W: width,
		H: height,
	}
}

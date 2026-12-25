package island

import (
	"math"

	"cmp"
	"slices"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

func (r Rect) MinX() float64 { return r.X }
func (r Rect) MaxX() float64 { return r.X + r.W }
func (r Rect) MidX() float64 { return r.X + r.W/2 }
func (r Rect) MinY() float64 { return r.Y }
func (r Rect) MaxY() float64 { return r.Y + r.H }
func (r Rect) MidY() float64 { return r.Y + r.H/2 }

// Contains reports whether point (px, py) lies inside or on the boundary of r.
func (r Rect) Contains(px, py float64) bool {
	return px >= r.MinX() && px <= r.MaxX() && py >= r.MinY() && py <= r.MaxY()
}

// ComputeNotch derives the hardware camera notch rectangle from top menu bar insets.
func computeNotchImpl(frame Rect, topInset, leftWidth, rightWidth float64) *Rect {
	width := frame.W - leftWidth - rightWidth
	if topInset <= 0 || width <= 0 {
		return nil
	}
	return &Rect{
		X: frame.MinX() + leftWidth,
		Y: frame.MaxY() - topInset,
		W: width,
		H: topInset,
	}
}

// StripHeight returns the collapsed top strip height (notch height or clamped 24..32pt menu bar).
func islandStripHeightImpl(s ScreenShape) float64 {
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
func islandOpenLines(g hostproto.HostIslandGlance) int {
	if len(g.Rows) > 0 {
		return len(g.Rows)
	}
	if g.Strip.Idle != "" {
		return 1
	}
	return 0
}

// OverflowCount returns how many tracked items exceed IslandMaxRows.
func islandOverflowCountImpl(g hostproto.HostIslandGlance) int {
	total := len(g.Rows)
	if sum := g.Working + g.Waiting; sum > total {
		total = sum
	}
	visible := min(len(g.Rows), islandMaxRows)
	if total <= visible {
		return 0
	}
	return total - visible
}

// CompactAvatars picks up to limit rows for the collapsed left-wing avatar cluster using the
// exact 6-tier priority order and agentId deduplication from Geometry.swift.
func compactAvatarsImpl(rows []hostproto.HostIslandGlanceRow, limit int) []hostproto.HostIslandGlanceRow {
	if limit <= 0 || len(rows) == 0 {
		return nil
	}
	type indexed struct {
		idx  int
		rank int
		row  hostproto.HostIslandGlanceRow
	}
	rankOf := func(r hostproto.HostIslandGlanceRow) int {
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
	slices.SortStableFunc(ordered, func(a, b indexed) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.idx, b.idx))
	})

	picked := make([]hostproto.HostIslandGlanceRow, 0, limit)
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

// HitFrame computes the pointer hit region bleeding past the screen's top bezel so
// a cursor resting against the camera notch still hovers the island.
func islandHitFrameImpl(panelFrame Rect, shape ScreenShape, open bool) Rect {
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
	return Rect{
		X: panelFrame.MinX() - horizPad,
		Y: minY,
		W: panelFrame.W + horizPad*2,
		H: h,
	}
}

// Frame computes the exact closed or expanded pill frame centered on the notch (or screen).
func islandFrameImpl(s ScreenShape, open bool, rows int, compactStyle hostproto.HostIslandCompactStyle, hasOverflow bool) Rect {
	strip := StripHeight(s)
	activeWing := islandWing
	activeTab := IslandTabWidth
	if compactStyle == hostproto.HostIslandCompactStyleMinimalBar {
		activeWing = islandMinimalWing
		activeTab = IslandMinimalTabWidth
	}
	closedWidth := activeTab
	if s.Notch != nil {
		closedWidth = s.Notch.W + 2*activeWing
	}

	shown := min(max(rows, 0), islandMaxRows)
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
	return Rect{
		X: math.Round(midX - width/2),
		Y: s.Frame.MaxY() - height,
		W: width,
		H: height,
	}
}

// CanvasFrame returns the stable transparent canvas frame anchored to the top bezel,
// sized for maximum expansion plus horizontal/bottom bleed so springs & shadows never clip.
func islandCanvasFrameImpl(s ScreenShape) Rect {
	maxExpanded := Frame(s, true, islandMaxRows, hostproto.HostIslandCompactStyleAvatarsAndAction, true)
	width := maxExpanded.W + 2*islandCanvasHorizontalBleed
	height := maxExpanded.H + islandCanvasBottomBleed
	midX := s.Frame.MidX()
	if s.Notch != nil {
		midX = s.Notch.MidX()
	}
	return Rect{
		X: math.Round(midX - width/2),
		Y: s.Frame.MaxY() - height,
		W: width,
		H: height,
	}
}

package pixel

import (
	"fmt"
	"hash/fnv"
	"math"
	"strings"
)

// MaxPlotBeds is the maximum number of active farm plot beds displayed in the lower terraced garden.
const MaxPlotBeds = 24

// DioramaWorld holds the simulation state of the floating Jiangnan pixel courtyard.
type DioramaWorld struct {
	TimeOfDay     TimeOfDay
	CameraPreset  CameraPreset
	CamPanX       float32
	CamPanY       float32
	CamZoom       float32
	targetPanX    float32
	targetPanY    float32
	targetZoom    float32
	SimTime       float32
	RainEnabled   bool
	Plots         []PlotBed
	Helpers       []HelperActor
	Props         []PropInstance
	Hovered       *DioramaHit
	Selected      *DioramaHit
	TotalHarvests uint32
	motionSettled bool
}

// NewDioramaWorld creates an empty 6-plot Jiangnan pixel courtyard ready for live slice sync.
func NewDioramaWorld() *DioramaWorld {
	return &DioramaWorld{
		TimeOfDay:    TimeNoon,
		CameraPreset: CameraOverview,
		CamZoom:      1.0,
		targetZoom:   1.0,
		Plots:        buildPlotGrid(6),
		Helpers:      defaultHelpers(),
	}
}

// NewDemoWorld creates a populated demo courtyard used for opening splash backdrops and tests.
func NewDemoWorld() *DioramaWorld {
	w := NewDioramaWorld()
	demo := [6]struct {
		stage PlotStage
		title string
	}{
		{StageGrowing, "工单 · 频道修复"},
		{StageFlowering, "工单 · 待验收"},
		{StageSeeding, "工单 · 排期中"},
		{StageWaiting, "工单 · 待确认"},
		{StageHarvested, "工单 · 已合入"},
		{StageEmpty, "空地预约"},
	}
	for i, d := range demo {
		if i < len(w.Plots) {
			w.Plots[i].Stage = d.stage
			w.Plots[i].Title = d.title
		}
	}
	return w
}

// VillagePlotGrid computes (cols, rows) layout for totalBeds in [6..MaxPlotBeds].
func VillagePlotGrid(totalBeds int) (int, int) {
	count := clampInt(totalBeds, 6, MaxPlotBeds)
	switch {
	case count <= 6:
		return 3, 2
	case count <= 9:
		return 3, 3
	case count <= 12:
		return 4, 3
	case count <= 16:
		return 4, 4
	case count <= 20:
		return 5, 4
	default:
		return 6, 4
	}
}

// SetTimeOfDay changes the atmospheric mood.
func (w *DioramaWorld) SetTimeOfDay(tod TimeOfDay, _ bool) {
	w.TimeOfDay = tod
	w.motionSettled = false
}

// SetRain enables or disables Jiangnan rain streaks.
func (w *DioramaWorld) SetRain(enabled bool) {
	w.RainEnabled = enabled
	w.motionSettled = false
}

// ToggleRain toggles rain streaks and returns the new state.
func (w *DioramaWorld) ToggleRain() bool {
	w.RainEnabled = !w.RainEnabled
	w.motionSettled = false
	return w.RainEnabled
}

// SetCameraPreset updates the target camera framing, snapping immediately if snap is true.
func (w *DioramaWorld) SetCameraPreset(preset CameraPreset, snap bool) {
	w.CameraPreset = preset
	px, py, zoom := preset.PanAndZoom()
	w.targetPanX = px
	w.targetPanY = py
	w.targetZoom = zoom
	w.motionSettled = false
	if snap {
		w.CamPanX = px
		w.CamPanY = py
		w.CamZoom = zoom
	}
}

// ResetCamera smoothly returns to the Overview preset and clears selection.
func (w *DioramaWorld) ResetCamera() {
	w.SetCameraPreset(CameraOverview, false)
	w.Selected = nil
}

// Pan translates the camera in art-space units.
func (w *DioramaWorld) Pan(dx, dy float32) {
	scale := 1.0 / max(w.CamZoom, float32(0.75))
	w.targetPanX = clampF32(w.targetPanX+dx*scale*0.45, -150.0, 150.0)
	w.targetPanY = clampF32(w.targetPanY+dy*scale*0.45, -95.0, 95.0)
	w.CamPanX = w.targetPanX
	w.CamPanY = w.targetPanY
	w.motionSettled = false
}

// ZoomAt adjusts camera zoom level.
func (w *DioramaWorld) ZoomAt(delta, _, _ float32) {
	next := clampF32(w.targetZoom*(1.0+delta*0.12), 0.85, 2.2)
	w.targetZoom = next
	w.CamZoom = next
	w.motionSettled = false
}

// SettleAll snaps camera targets and marks the world motion settled.
func (w *DioramaWorld) SettleAll() {
	w.CamPanX = w.targetPanX
	w.CamPanY = w.targetPanY
	w.CamZoom = w.targetZoom
	w.motionSettled = true
}

// IsStaticSettled reports whether the world has no pending animation or camera movement.
func (w *DioramaWorld) IsStaticSettled() bool {
	return w.motionSettled && !w.IsCameraMoving()
}

// HasActiveMotion reports whether the world should keep advancing frames.
func (w *DioramaWorld) HasActiveMotion() bool {
	return !w.motionSettled || w.IsCameraMoving()
}

// StepIfActive steps simulation only when active motion exists.
func (w *DioramaWorld) StepIfActive(dt float32) bool {
	if w.IsStaticSettled() {
		return false
	}
	w.Step(dt, true)
	return true
}

// IsCameraMoving reports whether camera interpolation is still converging.
func (w *DioramaWorld) IsCameraMoving() bool {
	return absF32(w.CamPanX-w.targetPanX) > 0.2 ||
		absF32(w.CamPanY-w.targetPanY) > 0.2 ||
		absF32(w.CamZoom-w.targetZoom) > 0.005
}

// Step advances actor patrol, crop sway, particles, and smooth camera interpolation.
func (w *DioramaWorld) Step(dt float32, animate bool) {
	dt = clampF32(dt, 0.0, 0.1)
	if animate {
		w.SimTime += dt
		for i := range w.Helpers {
			h := &w.Helpers[i]
			if len(h.Waypoints) == 0 {
				continue
			}
			if !h.Working {
				wp := h.Waypoints[h.WPIndex%len(h.Waypoints)]
				du := wp.U - h.U
				dv := wp.V - h.V
				dist := float32(math.Sqrt(float64(du*du + dv*dv)))
				if dist <= 0.08 {
					h.U = wp.U
					h.V = wp.V
					h.H = wp.H
					h.WPIndex = (h.WPIndex + 1) % len(h.Waypoints)
					h.Working = true
					h.WaitTimer = 1.6 + float32(i%3)*0.7
				} else {
					step := min(dist, h.Speed*dt)
					h.U += (du / dist) * step
					h.V += (dv / dist) * step
					h.H += (wp.H - h.H) * min(dt*6.0, float32(1.0))
					sxDelta := du - dv
					if absF32(sxDelta) > 0.02 {
						if sxDelta >= 0.0 {
							h.DirX = 1
						} else {
							h.DirX = -1
						}
					}
					h.Phase = fractF32(h.Phase + dt*1.65)
				}
			} else {
				h.Phase = fractF32(h.Phase + dt*0.8)
				h.WaitTimer -= dt
				if h.WaitTimer <= 0.0 {
					h.Working = false
				}
			}
		}
	}

	lerp := float32(1.0)
	if animate {
		lerp = min(dt*10.0, float32(1.0))
	}
	w.CamPanX += (w.targetPanX - w.CamPanX) * lerp
	w.CamPanY += (w.targetPanY - w.CamPanY) * lerp
	w.CamZoom += (w.targetZoom - w.CamZoom) * lerp
}

// ApplyDomainSync applies a host YardSnapshotSync idempotently to the courtyard world.
func (w *DioramaWorld) ApplyDomainSync(sync *YardSnapshotSync) {
	if sync == nil {
		return
	}
	if sync.TimeOfDay != nil {
		w.TimeOfDay = *sync.TimeOfDay
	}
	targetBeds := clampInt(len(sync.Plots), 6, MaxPlotBeds)
	if len(w.Plots) != targetBeds {
		w.Plots = buildPlotGrid(targetBeds)
	}
	for i := range w.Plots {
		w.Plots[i].Stage = StageEmpty
		w.Plots[i].Title = ""
	}
	for _, item := range sync.Plots {
		if item.Index >= 0 && item.Index < len(w.Plots) {
			if item.Locked != nil && *item.Locked {
				w.Plots[item.Index].Stage = StageLocked
			} else {
				w.Plots[item.Index].Stage = item.Stage
			}
			w.Plots[item.Index].Title = item.Title
		}
	}

	if len(sync.Helpers) > 0 {
		nextHelpers := make([]HelperActor, 0, len(sync.Helpers))
		for idx, h := range sync.Helpers {
			var existing *HelperActor
			for j := range w.Helpers {
				if w.Helpers[j].ID == h.ID {
					existing = &w.Helpers[j]
					break
				}
			}
			spot := "study"
			if h.DefaultSpot != nil && *h.DefaultSpot != "" {
				spot = *h.DefaultSpot
			}
			wps := helperWaypoints(w.Plots, h.HomePlot, spot, idx)
			u0, v0, h0 := wps[0].U, wps[0].V, wps[0].H
			wpIdx := 1
			dirX := int32(1)
			phase := fractF32(float32(idx) * 0.25)
			waitTimer := 0.8 + float32(idx)*0.4
			working := h.HomePlot != nil
			if existing != nil {
				u0, v0, h0 = existing.U, existing.V, existing.H
				wpIdx = existing.WPIndex
				dirX = existing.DirX
				phase = existing.Phase
				waitTimer = existing.WaitTimer
				working = existing.Working
			}
			name := h.ID
			if h.Name != nil && *h.Name != "" {
				name = *h.Name
			}
			role := "worker"
			if h.Role != nil && *h.Role != "" {
				role = *h.Role
			}
			isOrch := strings.EqualFold(role, "orchestrator")
			speed := float32(1.12)
			if isOrch {
				speed = 1.05
			}
			var homePlotCopy *int
			if h.HomePlot != nil {
				v := *h.HomePlot
				homePlotCopy = &v
			}
			nextHelpers = append(nextHelpers, HelperActor{
				ID:          h.ID,
				Name:        name,
				Role:        role,
				HomePlot:    homePlotCopy,
				DefaultSpot: spot,
				U:           u0,
				V:           v0,
				H:           h0,
				Waypoints:   wps,
				WPIndex:     wpIdx,
				DirX:        dirX,
				Phase:       phase,
				WaitTimer:   waitTimer,
				Working:     working,
				Speed:       speed,
				HasHat:      !isOrch && h.HomePlot != nil,
				Colors:      ChibiSwatches[idx%len(ChibiSwatches)],
			})
		}
		w.Helpers = nextHelpers
	}

	props := make([]PropInstance, 0, len(sync.Decorations))
	for idx, d := range sync.Decorations {
		props = append(props, PropInstance{
			ID:    "shop_deco_" + d.ID,
			Asset: d.Asset,
			U:     clampF32(3.8+float32(idx%4)*0.85, 0.8, 10.2),
			V:     clampF32(2.6+float32(idx/4)*0.65, 1.2, 4.0),
		})
	}
	w.Props = props
	w.motionSettled = false
}

// InteractPlot executes a semantic plot interaction and returns the outcome + PlayerIntent.
func (w *DioramaWorld) InteractPlot(index int) (*PlotActionOutcome, error) {
	if index < 0 || index >= len(w.Plots) {
		return nil, &DioramaError{Kind: ErrInvalidPlotIndex, Index: index, Count: len(w.Plots)}
	}
	plot := &w.Plots[index]
	prevStage := plot.Stage
	title := plot.Title
	if title == "" {
		title = fmt.Sprintf("地块 #%d", index+1)
	}

	var (
		nextStage    PlotStage
		harvestDelta uint32
		sound        SoundKind
		intent       PlayerIntent
		summary      string
	)
	switch prevStage {
	case StageFlowering:
		plot.HarvestCount++
		w.TotalHarvests++
		nextStage = StageHarvested
		harvestDelta = 1
		sound = SoundHarvestChime
		intent = PlayerIntent{Intent: IntentHarvestPlot, Index: index, Title: title, HarvestCount: plot.HarvestCount}
		summary = fmt.Sprintf("收获「%s」", title)
	case StageWaiting:
		nextStage = StageWaiting
		sound = SoundAlertSoft
		intent = PlayerIntent{Intent: IntentResolveAskingPlot, Index: index, Title: title}
		summary = fmt.Sprintf("查看待确认工单「%s」", title)
	case StageBroken:
		nextStage = StageBroken
		sound = SoundAlertSoft
		intent = PlayerIntent{Intent: IntentRepairPlot, Index: index, Title: title}
		summary = fmt.Sprintf("排查异常工单「%s」", title)
	case StageWeedy:
		nextStage = StageGrowing
		sound = SoundCardTap
		intent = PlayerIntent{Intent: IntentCleanWeedsPlot, Index: index, Title: title}
		summary = fmt.Sprintf("清理田垄「%s」", title)
	case StageEmpty, StageHarvested, StageLocked:
		nextStage = prevStage
		sound = SoundCardTap
		intent = PlayerIntent{Intent: IntentSeedPlot, Index: index, Title: title}
		summary = fmt.Sprintf("在 #%d 播种新工单", index+1)
	default: // StageSeeding, StageGrowing
		nextStage = prevStage
		sound = SoundCardTap
		intent = PlayerIntent{Intent: IntentSeedPlot, Index: index, Title: title}
		summary = fmt.Sprintf("查看进行中工单「%s」", title)
	}
	plot.Stage = nextStage
	return &PlotActionOutcome{
		Index:        index,
		PrevStage:    prevStage,
		NextStage:    nextStage,
		HarvestDelta: harvestDelta,
		HarvestCount: plot.HarvestCount,
		Summary:      summary,
		Sound:        sound,
		Intent:       intent,
	}, nil
}

// Pick performs exact 2:1 isometric hit-testing from normalized viewport coordinates (nx, ny) in [0, 1].
func (w *DioramaWorld) Pick(nx, ny, viewW, viewH float32) DioramaHit {
	ax, ay := ViewportNormToArt(nx, ny, viewW, viewH, w.CamPanX, w.CamPanY, w.CamZoom)

	// 1. Chibi teammates first (screen-space sprite bounds).
	for i := range w.Helpers {
		h := &w.Helpers[i]
		sx, sy := IsoF(h.U, h.V, h.H)
		if ax >= sx-8.0 && ax <= sx+8.0 && ay >= sy-20.0 && ay <= sy+3.0 {
			return DioramaHit{Kind: HitHelper, ID: h.ID, Name: h.Name}
		}
	}

	// 2. Isometric diamond farm plots.
	guFarm, gvFarm := ScreenToIso(ax, ay, 6.0)
	for i := range w.Plots {
		plot := &w.Plots[i]
		if guFarm >= plot.U-0.10 && guFarm <= plot.U+plot.DU+0.10 &&
			gvFarm >= plot.V-0.10 && gvFarm <= plot.V+plot.DV+0.10 {
			title := plot.Title
			if title == "" {
				title = fmt.Sprintf("地块 #%d", plot.Index+1)
			}
			return DioramaHit{
				Kind:  HitPlot,
				Index: plot.Index,
				Stage: plot.Stage,
				Title: title,
			}
		}
	}

	// 3. Upper courtyard buildings & canal bridge.
	for _, b := range Buildings {
		gu, gv := ScreenToIso(ax, ay, b.H+14.0)
		if gu >= b.U-0.25 && gu <= b.U+b.DU+0.25 && gv >= b.V-0.25 && gv <= b.V+b.DV+0.25 {
			return DioramaHit{
				Kind:  HitBuilding,
				ID:    b.ID,
				Label: b.Label,
				Opens: b.Opens,
			}
		}
	}

	return DioramaHit{Kind: HitGround}
}

// ProjectAnchors projects active plot HUD anchors into normalized viewport coordinates [0, 1].
func (w *DioramaWorld) ProjectAnchors(viewW, viewH float32) []ScreenAnchor {
	anchors := make([]ScreenAnchor, 0, len(w.Plots))
	for i := range w.Plots {
		plot := &w.Plots[i]
		badge, tone, urgent := plot.Stage.Badge()
		if badge == "" || plot.Title == "" {
			continue
		}
		ax, ay := IsoF(plot.U+plot.DU*0.5, plot.V+plot.DV*0.5, plot.H+18.0)
		nx, ny := ArtToViewportNorm(ax, ay, viewW, viewH, w.CamPanX, w.CamPanY, w.CamZoom)
		if nx >= 0.04 && nx <= 0.96 && ny >= 0.06 && ny <= 0.94 {
			idx := plot.Index
			anchors = append(anchors, ScreenAnchor{
				Kind:      "plot",
				ID:        fmt.Sprintf("plot-%d", plot.Index),
				Label:     plot.Title,
				Badge:     badge,
				Tone:      tone,
				X:         nx,
				Y:         ny,
				PlotIndex: &idx,
				Urgent:    urgent,
			})
		}
	}
	return anchors
}

// StaticLayoutFingerprint hashes static baked courtyard geometry.
func (w *DioramaWorld) StaticLayoutFingerprint() uint64 {
	h := fnv.New64a()
	hashString(h, string(w.TimeOfDay))
	hashInt(h, len(w.Plots))
	hashInt(h, len(w.Props))
	for i := range w.Plots {
		st := w.Plots[i].Stage
		hashBool(h, st == StageWaiting || st == StageBroken)
		hashBool(h, st == StageEmpty || st == StageLocked)
		hashBool(h, st == StageHarvested)
		hashBool(h, st == StageLocked)
	}
	return h.Sum64()
}

// FrameFingerprint hashes the full dynamic frame (quantized at 30Hz ticks).
func (w *DioramaWorld) FrameFingerprint() uint64 {
	h := fnv.New64a()
	hashUint64(h, w.StaticLayoutFingerprint())
	hashBool(h, w.RainEnabled)
	hashInt64(h, int64(math.Round(float64(w.SimTime*30.0))))
	hashInt(h, int(roundI32(w.CamPanX)))
	hashInt(h, int(roundI32(w.CamPanY)))
	hashInt(h, int(roundI32(w.CamZoom*100.0)))
	for i := range w.Plots {
		hashString(h, string(w.Plots[i].Stage))
	}
	hashInt(h, len(w.Helpers))
	for i := range w.Helpers {
		hl := &w.Helpers[i]
		hashInt(h, int(roundI32(hl.U*20.0)))
		hashInt(h, int(roundI32(hl.V*20.0)))
		hashBool(h, hl.Working)
	}
	if w.Hovered != nil {
		hashHit(h, w.Hovered)
	}
	if w.Selected != nil {
		hashHit(h, w.Selected)
	}
	return h.Sum64()
}

func buildPlotGrid(count int) []PlotBed {
	cols, rows := VillagePlotGrid(count)
	total := clampInt(count, 6, MaxPlotBeds)
	if total == 6 {
		coords := [6][2]float32{
			{0.60, 5.70}, {2.85, 5.70}, {5.10, 5.70},
			{0.60, 8.10}, {2.85, 8.10}, {5.10, 8.10},
		}
		beds := make([]PlotBed, 6)
		for i, c := range coords {
			beds[i] = PlotBed{
				Index: i, U: c[0], V: c[1], DU: 1.85, DV: 1.85, H: 4.0, Stage: StageEmpty,
			}
		}
		return beds
	}

	const (
		u0    float32 = 0.55
		v0    float32 = 5.60
		spanU float32 = 6.45
		spanV float32 = 4.45
		gap   float32 = 0.24
	)
	du := max((spanU-gap*float32(cols-1))/float32(cols), float32(0.7))
	dv := max((spanV-gap*float32(rows-1))/float32(rows), float32(0.7))
	beds := make([]PlotBed, total)
	for idx := 0; idx < total; idx++ {
		r := idx / cols
		c := idx % cols
		beds[idx] = PlotBed{
			Index: idx,
			U:     u0 + float32(c)*(du+gap),
			V:     v0 + float32(r)*(dv+gap),
			DU:    du,
			DV:    dv,
			H:     4.0,
			Stage: StageEmpty,
		}
	}
	return beds
}

func helperWaypoints(plots []PlotBed, homePlot *int, spot string, idx int) []Waypoint {
	if homePlot != nil && *homePlot >= 0 && *homePlot < len(plots) {
		p := plots[*homePlot]
		uLeft := max(p.U-0.18, float32(0.35))
		uRight := min(p.U+p.DU+0.12, float32(7.05))
		vTop := max(p.V-0.16, float32(5.1))
		vBot := min(p.V+p.DV+0.12, float32(10.2))
		return []Waypoint{
			{uRight, vTop, 4.0},
			{uRight, vBot, 4.0},
			{uLeft, vBot, 4.0},
			{uLeft, vTop, 4.0},
		}
	}
	switch spot {
	case "workshop", "radio":
		return []Waypoint{{7.1, 3.9, 10.0}, {9.4, 3.9, 10.0}, {9.8, 3.4, 10.0}, {7.1, 3.9, 10.0}}
	case "bench", "canal":
		return []Waypoint{{6.8, 5.2, 4.0}, {6.9, 7.6, 4.0}, {6.9, 9.4, 4.0}, {6.8, 7.2, 4.0}}
	default:
		offset := float32(idx%3) * 0.45
		return []Waypoint{
			{4.2 + offset, 3.8, 10.0},
			{5.8 + offset, 3.8, 10.0},
			{5.8 + offset, 2.1, 10.0},
			{4.2 + offset, 2.1, 10.0},
		}
	}
}

func defaultHelpers() []HelperActor {
	p0, p1 := 0, 1
	return []HelperActor{
		{
			ID: "ag-orch", Name: "主助手", Role: "orchestrator", DefaultSpot: "study",
			U: 4.6, V: 3.7, H: 10.0,
			Waypoints: []Waypoint{{4.4, 3.8, 10.0}, {6.0, 3.8, 10.0}, {6.0, 2.0, 10.0}, {4.4, 2.0, 10.0}},
			WPIndex: 1, DirX: 1, Phase: 0.0, WaitTimer: 0.8, Working: false, Speed: 1.05, HasHat: false,
			Colors: ChibiSwatches[0],
		},
		{
			ID: "ag-worker-1", Name: "W-01", Role: "worker", HomePlot: &p0, DefaultSpot: "plot",
			U: 2.55, V: 6.2, H: 4.0,
			Waypoints: []Waypoint{{2.6, 5.5, 4.0}, {2.6, 7.8, 4.0}, {0.4, 7.8, 4.0}, {0.4, 5.5, 4.0}},
			WPIndex: 1, DirX: -1, Phase: 0.25, WaitTimer: 1.5, Working: true, Speed: 1.15, HasHat: true,
			Colors: ChibiSwatches[1],
		},
		{
			ID: "ag-worker-2", Name: "W-02", Role: "worker", DefaultSpot: "workshop",
			U: 7.4, V: 3.9, H: 10.0,
			Waypoints: []Waypoint{{7.1, 3.9, 10.0}, {9.4, 3.9, 10.0}, {9.8, 3.5, 10.0}, {7.1, 3.9, 10.0}},
			WPIndex: 1, DirX: 1, Phase: 0.5, WaitTimer: 1.1, Working: false, Speed: 1.0, HasHat: false,
			Colors: ChibiSwatches[2],
		},
		{
			ID: "ag-worker-3", Name: "W-03", Role: "worker", HomePlot: &p1, DefaultSpot: "plot",
			U: 4.8, V: 6.4, H: 4.0,
			Waypoints: []Waypoint{{4.85, 5.5, 4.0}, {4.85, 7.8, 4.0}, {2.7, 7.8, 4.0}, {2.7, 5.5, 4.0}},
			WPIndex: 1, DirX: -1, Phase: 0.75, WaitTimer: 1.3, Working: false, Speed: 0.92, HasHat: false,
			Colors: ChibiSwatches[3],
		},
	}
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

type byteWriter interface {
	Write([]byte) (int, error)
}

func hashString(w byteWriter, s string) {
	var b [4]byte
	n := uint32(len(s))
	b[0], b[1], b[2], b[3] = byte(n), byte(n>>8), byte(n>>16), byte(n>>24)
	_, _ = w.Write(b[:])
	_, _ = w.Write([]byte(s))
}

func hashInt(w byteWriter, v int) {
	hashInt64(w, int64(v))
}

func hashInt64(w byteWriter, v int64) {
	hashUint64(w, uint64(v))
}

func hashUint64(w byteWriter, v uint64) {
	var b [8]byte
	for i := 0; i < 8; i++ {
		b[i] = byte(v >> (8 * i))
	}
	_, _ = w.Write(b[:])
}

func hashBool(w byteWriter, v bool) {
	if v {
		_, _ = w.Write([]byte{1})
	} else {
		_, _ = w.Write([]byte{0})
	}
}

func hashHit(w byteWriter, hit *DioramaHit) {
	hashString(w, string(hit.Kind))
	hashInt(w, hit.Index)
	hashString(w, string(hit.Stage))
	hashString(w, hit.ID)
}

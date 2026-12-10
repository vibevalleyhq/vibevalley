package island

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/gui/design"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	"vibevalley.dev/vibevalley/pkg/cache"
)

// Exact Dynamic Island color palette aligned with design/tokens.json & IslandVisuals.swift.
var (
	IslandCream       = style.RGB(0xEE, 0xDC, 0xB2)
	IslandDim         = style.RGB(0xA8, 0x9A, 0x7A)
	IslandAvatarPaper = style.RGB(0xFF, 0xFA, 0xF0)
	IslandBarkDark    = style.RGB(0x2F, 0x1F, 0x13)
	IslandLeaf        = style.RGB(0x74, 0xA0, 0x46)
	IslandWheat       = style.RGB(0xE5, 0xA9, 0x3C)
	IslandBerry       = style.RGB(0xC8, 0x4A, 0x3A)
	IslandWater       = style.RGB(0x4F, 0x8F, 0xBD)
	IslandPitchBlack  = style.RGB(0x00, 0x00, 0x00)
)

// IslandToneColor maps working/waiting/stuck tones to Papertrails semantic pigments.
func IslandToneColor(tone string) style.Color {
	switch tone {
	case "waiting":
		return IslandWheat
	case "stuck":
		return IslandBerry
	default:
		return IslandLeaf
	}
}

// IslandRingColor resolves an optional row ringTone override ("leaf", "wheat", "berry", "water",
// or #RRGGBB hex) before falling back to IslandToneColor(row.Tone).
func IslandRingColor(row hostproto.HostIslandGlanceRow) style.Color {
	if row.RingTone != nil {
		raw := strings.TrimSpace(*row.RingTone)
		switch strings.ToLower(raw) {
		case "leaf":
			return IslandLeaf
		case "wheat":
			return IslandWheat
		case "berry":
			return IslandBerry
		case "water":
			return IslandWater
		default:
			if c, ok := parseIslandHexColor(raw); ok {
				return c
			}
		}
	}
	return IslandToneColor(row.Tone)
}

func parseIslandHexColor(raw string) (style.Color, bool) {
	hex := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(hex) != 6 {
		return style.Color{}, false
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return style.Color{}, false
	}
	return style.RGB(uint8((v>>16)&0xFF), uint8((v>>8)&0xFF), uint8(v&0xFF)), true
}

// IslandActivityIcon maps HostIslandActivityKind to a gui/design vector icon name.
func IslandActivityIcon(kind hostproto.HostIslandActivityKind) string {
	switch kind {
	case hostproto.HostIslandActivityKindEditing:
		return "edit"
	case hostproto.HostIslandActivityKindRunningCmd:
		return "terminal"
	case hostproto.HostIslandActivityKindThinking:
		return "idea"
	case hostproto.HostIslandActivityKindSearching:
		return "search"
	case hostproto.HostIslandActivityKindAsking:
		return "info"
	case hostproto.HostIslandActivityKindReviewing:
		return "check"
	case hostproto.HostIslandActivityKindError:
		return "warn"
	default:
		return "settings"
	}
}

// NotchIslandPath constructs the exact organic Apple Dynamic Island silhouette with concave
// top "liquid ears" (kEar = 0.55228) and continuous-curvature bottom corners (kBottom = 0.60),
// matching NotchIslandShape in IslandVisuals.swift 1:1.
func NotchIslandPath(r myui.Rect, bottomRadius, earRadius float32) *myui.Path {
	e := earRadius
	if e < 0 {
		e = 0
	}
	if maxH := r.H * 0.36; e > maxH {
		e = maxH
	}
	if maxW := r.W * 0.12; e > maxW {
		e = maxW
	}
	bodyW := r.W - 2*e
	if bodyW < 0 {
		bodyW = 0
	}
	b := bottomRadius
	if b < 0 {
		b = 0
	}
	if maxB := bodyW * 0.5; b > maxB {
		b = maxB
	}
	if maxH := r.H - e; maxH >= 0 && b > maxH {
		b = maxH
	} else if maxH < 0 {
		b = 0
	}

	const kEar float32 = 0.55228
	const kBottom float32 = 0.60

	minX, minY := r.X, r.Y
	maxX, maxY := r.X+r.W, r.Y+r.H

	p := &myui.Path{}
	p.MoveTo(minX, minY)
	p.LineTo(maxX, minY)
	if e > 0 {
		p.CubeTo(
			maxX-e*kEar, minY,
			maxX-e, minY+e*(1-kEar),
			maxX-e, minY+e,
		)
	}
	p.LineTo(maxX-e, maxY-b)
	if b > 0 {
		p.CubeTo(
			maxX-e, maxY-b*(1-kBottom),
			maxX-e-b*(1-kBottom), maxY,
			maxX-e-b, maxY,
		)
	}
	p.LineTo(minX+e+b, maxY)
	if b > 0 {
		p.CubeTo(
			minX+e+b*(1-kBottom), maxY,
			minX+e, maxY-b*(1-kBottom),
			minX+e, maxY-b,
		)
	}
	p.LineTo(minX+e, minY+e)
	if e > 0 {
		p.CubeTo(
			minX+e, minY+e*(1-kEar),
			minX+e*kEar, minY,
			minX, minY,
		)
	}
	p.Close()
	return p
}

// ObsidianAuraShaderSource is the cross-platform Kage fragment shader matching ObsidianAuraView:
// keeps the top notch bezel pitch-black while softly drifting semantic warm light along the lower curve.
const ObsidianAuraShaderSource = `//kage:unit pixels
package main

var Time float
var Intensity float
var Expanded float
var Accent vec4

func Fragment(dstPos vec4, pos vec2) vec4 {
	sz := rectSize()
	uv := vec2(0.5, 0.5)
	if sz.x > 0.0 && sz.y > 0.0 {
		uv = pos / sz
	}

	// Keep the top notch bezel seam pure pitch-black so hardware integration stays invisible.
	vertical := clamp((uv.y - 0.28) / 0.72, 0.0, 1.0)
	vertical = vertical * vertical

	t := Time * 0.55
	driftX := 0.5 + 0.16*sin(t)
	driftY := 0.52
	if Expanded > 0.5 {
		driftY = 0.62 + 0.08*cos(t*0.8)
	}

	dx := uv.x - driftX
	dy := uv.y - driftY
	radial := exp(-(dx*dx*2.4 + dy*dy*3.2))

	edgeGlow := vertical * (0.45 + 0.55*radial) * clamp(Intensity, 0.0, 1.0)
	softCore := 0.0
	if Expanded > 0.5 {
		softCore = 0.032 * radial * vertical
	}

	cream := vec3(0.933, 0.863, 0.698)
	rgb := Accent.rgb*edgeGlow + cream*softCore
	return vec4(rgb, 1.0)
}
`

// ObsidianAuraShader holds the compiled Kage shader and cached uniform handles.
type ObsidianAuraShader struct {
	Shader    *shader.Shader
	Time      shader.Uniform
	Intensity shader.Uniform
	Expanded  shader.Uniform
	Accent    shader.Uniform
}

var (
	auraShaderOnce sync.Once
	auraShaderInst *ObsidianAuraShader
	auraShaderErr  error
)

// CompileObsidianAuraShader compiles (once) the cross-platform mygo/ui/shader obsidian aura shader.
func CompileObsidianAuraShader() (*ObsidianAuraShader, error) {
	auraShaderOnce.Do(func() {
		sh, err := shader.Compile(ObsidianAuraShaderSource)
		if err != nil {
			auraShaderErr = err
			return
		}
		auraShaderInst = &ObsidianAuraShader{
			Shader:    sh,
			Time:      sh.Uniform("Time"),
			Intensity: sh.Uniform("Intensity"),
			Expanded:  sh.Uniform("Expanded"),
			Accent:    sh.Uniform("Accent"),
		}
	})
	return auraShaderInst, auraShaderErr
}

// WaveformBarFractions computes the exact 3-bar harmonic amplitudes from LivingWaveformView in IslandVisuals.swift.
func WaveformBarFractions(kind hostproto.HostIslandActivityKind, tSec float64, active, reduceMotion bool) [3]float32 {
	if !active || reduceMotion {
		return [3]float32{0.46, 0.88, 0.60}
	}
	var freqs, phases [3]float64
	switch kind {
	case hostproto.HostIslandActivityKindEditing:
		freqs = [3]float64{5.6, 7.2, 4.7}
		phases = [3]float64{0.0, 1.3, 2.5}
	case hostproto.HostIslandActivityKindRunningCmd:
		freqs = [3]float64{4.4, 4.4, 4.4}
		phases = [3]float64{0.0, 1.15, 2.3}
	case hostproto.HostIslandActivityKindThinking:
		freqs = [3]float64{2.0, 2.5, 1.7}
		phases = [3]float64{0.0, 0.8, 1.9}
	case hostproto.HostIslandActivityKindSearching:
		freqs = [3]float64{3.6, 3.6, 3.6}
		phases = [3]float64{0.0, 0.9, 1.8}
	default:
		freqs = [3]float64{3.2, 4.2, 2.8}
		phases = [3]float64{0.2, 1.4, 2.7}
	}
	var out [3]float32
	for i := range 3 {
		wave := 0.5 + 0.5*math.Sin(tSec*freqs[i]+phases[i])
		harm := 0.5 + 0.5*math.Cos(tSec*(freqs[i]*0.63)+phases[i]*1.7)
		out[i] = float32(0.28 + 0.72*(wave*0.72+harm*0.28))
	}
	return out
}

// DrawLivingWaveform paints the 3-bar organic activity equalizer directly onto a mygo/ui Painter.
func DrawLivingWaveform(p *myui.Painter, bounds myui.Rect, kind hostproto.HostIslandActivityKind, color style.Color, tSec float64, active, reduceMotion bool) {
	fracs := WaveformBarFractions(kind, tSec, active, reduceMotion)
	const barW float32 = 2.0
	const gap float32 = 1.8
	totalW := barW*3 + gap*2
	startX := bounds.X + (bounds.W-totalW)/2
	maxH := bounds.H
	if maxH <= 0 {
		maxH = 10
	}
	for i := range 3 {
		h := maxH * fracs[i]
		if h < 2.5 {
			h = 2.5
		}
		x := startX + float32(i)*(barW+gap)
		y := bounds.Y + (bounds.H-h)/2
		p.Fill(myui.Rect{X: x, Y: y, W: barW, H: h}, color, barW/2)
	}
}

// DrawAlertRippleDot paints the alert dot with concentric expanding radar ripple.
func DrawAlertRippleDot(p *myui.Painter, bounds myui.Rect, color style.Color, dotSize float32, tSec float64, active, reduceMotion bool) {
	cx := bounds.X + bounds.W/2
	cy := bounds.Y + bounds.H/2
	r := dotSize / 2
	if active && !reduceMotion {
		phase := float32(math.Mod(tSec/1.65, 1.0))
		rippleR := r * (1.0 + 1.45*phase)
		alpha := float32(0.7 * (1.0 - float64(phase)))
		if alpha > 0.01 {
			ring := (&myui.Path{}).Circle(cx, cy, rippleR)
			p.StrokePath(ring, 1.2, color.Alpha(alpha))
		}
	} else {
		// Subtle resting radar halo so snapshot / reduced-motion captures still read as an alert dot.
		ring := (&myui.Path{}).Circle(cx, cy, r*1.75)
		p.StrokePath(ring, 1.0, color.Alpha(0.38))
	}
	dot := (&myui.Path{}).Circle(cx, cy, r)
	p.FillPath(dot, color)
}

const islandAvatarCacheCap = 64

var (
	islandAvatarCacheMu sync.Mutex
	islandAvatarCache   = cache.NewLRU[string, *myui.Bitmap](islandAvatarCacheCap)
)

func canonicalIslandAvatarStem(rawPath string) string {
	clean := filepath.Clean(strings.TrimSpace(rawPath))
	if clean == "" || clean == "." {
		return ""
	}
	ext := filepath.Ext(clean)
	return strings.TrimSuffix(clean, ext)
}

func loadCachedIslandAvatar(path string) *myui.Bitmap {
	stem := canonicalIslandAvatarStem(path)
	if stem == "" {
		return nil
	}
	islandAvatarCacheMu.Lock()
	if hit, ok := islandAvatarCache.Get(stem); ok {
		islandAvatarCacheMu.Unlock()
		return hit
	}
	islandAvatarCacheMu.Unlock()

	raw, err := os.ReadFile(path)
	if err != nil {
		islandAvatarCacheMu.Lock()
		islandAvatarCache.Insert(stem, nil)
		islandAvatarCacheMu.Unlock()
		return nil
	}
	bmp, err := myui.DecodeBitmapScaled(raw, 64)
	if err != nil {
		islandAvatarCacheMu.Lock()
		islandAvatarCache.Insert(stem, nil)
		islandAvatarCacheMu.Unlock()
		return nil
	}
	islandAvatarCacheMu.Lock()
	islandAvatarCache.Insert(stem, bmp)
	islandAvatarCacheMu.Unlock()
	return bmp
}

// IslandViewModel holds all visual state for rendering the pure-Go Dynamic Island.
type IslandViewModel struct {
	Glance       hostproto.HostIslandGlance
	Open         bool
	HasNotch     bool
	NotchWidth   float32
	StripHeight  float32
	NowMs        int64
	AnimTimeSec  float64
	ReduceMotion bool
	SnapshotMode bool
	Pulse        GlancePulse
}

// IslandGlanceActions wires user interactions on the pure-Go Dynamic Island.
type IslandGlanceActions struct {
	OnStripTap  func()
	OnOpenIssue func(issueID string)
}

// IslandGlancePrefersChinese reports whether the host-supplied strip/row text is in Chinese.
func IslandGlancePrefersChinese(g hostproto.HostIslandGlance) bool {
	samples := []string{g.Strip.Working, g.Strip.Waiting, g.Strip.Idle}
	if len(g.Rows) > 0 {
		samples = append(samples, g.Rows[0].Doing, g.Rows[0].ActivityDetail)
	}
	for _, s := range samples {
		for _, r := range s {
			if (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF) {
				return true
			}
		}
	}
	return false
}

// IslandRowCTALabel returns the localized action pill label for a waiting/stuck island row.
func IslandRowCTALabel(row hostproto.HostIslandGlanceRow, g hostproto.HostIslandGlance) string {
	if IslandGlancePrefersChinese(g) {
		if row.Tone == "stuck" {
			return "去处理"
		}
		return "去拍板"
	}
	if row.Tone == "stuck" {
		return "Handle"
	}
	return "Decide"
}

// IslandOverflowLabel returns the localized overflow footer label for items beyond IslandMaxRows.
func IslandOverflowLabel(overflow int, g hostproto.HostIslandGlance) string {
	if IslandGlancePrefersChinese(g) {
		return fmt.Sprintf("还有 +%d 项", overflow)
	}
	return fmt.Sprintf("+%d more", overflow)
}

func islandLeadAlertColor(g hostproto.HostIslandGlance) style.Color {
	for _, r := range g.Rows {
		if r.Tone == "stuck" {
			return IslandBerry
		}
	}
	if g.Waiting > 0 {
		return IslandWheat
	}
	for _, r := range g.Rows {
		if r.NeedsHuman || r.Tone == "waiting" {
			return IslandWheat
		}
	}
	return IslandLeaf
}

// RenderIslandGlanceView renders the full-parity pure-Go Dynamic Island (concave liquid ears,
// Kage obsidian aura shader, all 3 compact styles, living 3-bar waveforms, alert ripple dots,
// Papertrails avatars, tactile expanded rows, overflow footer, and calm zen idle state).
func RenderIslandGlanceView(vm IslandViewModel, actions IslandGlanceActions) myui.Element {
	reduce := vm.ReduceMotion || vm.SnapshotMode || design.MotionDisabled()
	stripH := vm.StripHeight
	if stripH < 24 {
		stripH = 28
	}
	openLines := IslandOpenLines(vm.Glance)
	isExpanded := vm.Open && openLines > 0
	earR := float32(IslandClosedEarRadius)
	bottomR := float32(14)
	if isExpanded {
		earR = float32(IslandOpenEarRadius)
		bottomR = float32(22)
	}

	accent := islandLeadAlertColor(vm.Glance)
	auraIntensity := float32(0.08)
	if vm.Glance.Waiting > 0 || vm.Pulse.Kind == PulseUrgentArrived {
		auraIntensity = 0.24
	} else if isExpanded {
		auraIntensity = 0.16
	}

	auraShader, _ := CompileObsidianAuraShader()
	p := design.DarkPalette

	padL := earR + 2
	padR := earR + 2
	padB := float32(6)
	insetX := float32(0)
	insetB := float32(0)
	if vm.SnapshotMode {
		// Match Swift VibeValleyIsland --snapshot exact solid pill geometry inside 443x42 / 490x190:
		// closed solid shell: x=8..435 (insetX=1 + earR=7), y=0..32 (insetB=10)
		// open solid shell:   x=16..474 (insetX=5 + earR=11), y=0..168 (insetB=22)
		if isExpanded {
			insetX = 5
			insetB = 22
			padL = insetX + earR
			padR = insetX + earR
			padB = insetB
		} else {
			insetX = 1
			insetB = 10
			padL = insetX + earR
			padR = insetX + earR
			padB = insetB
		}
	}

	return myui.Box().
		Label("dynamic-island-shell").
		Style(
			style.Grow(1),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Padding(0, padR, padB, padL),
			style.Overflow(style.Clip),
		).
		Draw(func(painter *myui.Painter, bounds myui.Rect) {
			pillBounds := myui.Rect{
				X: bounds.X + insetX,
				Y: bounds.Y,
				W: bounds.W - insetX*2,
				H: bounds.H - insetB,
			}
			if vm.SnapshotMode {
				// Clear canvas to pure obsidian black matching transparent-black RGBA PNG backdrop.
				painter.Fill(bounds, IslandPitchBlack, 0)
			}
			pillPath := NotchIslandPath(pillBounds, bottomR, earR)
			painter.FillPath(pillPath, IslandPitchBlack)

			if auraShader != nil && auraShader.Shader != nil {
				expandedVal := float32(0.0)
				if isExpanded {
					expandedVal = 1.0
				}
				vals := auraShader.Shader.NewValues().
					Float(auraShader.Time, float32(vm.AnimTimeSec)).
					Float(auraShader.Intensity, auraIntensity).
					Float(auraShader.Expanded, expandedVal).
					Color(auraShader.Accent, accent)
				auraShader.Shader.FillPath(painter, pillPath, shader.Options{Values: vals})
			}

			// Specular obsidian rim along bottom edge.
			rimAlpha := float32(0.14)
			if isExpanded {
				rimAlpha = 0.20
			}
			painter.StrokePath(pillPath, 0.75, IslandCream.Alpha(rimAlpha))

			if !reduce && (vm.Glance.Working > 0 || vm.Glance.Waiting > 0) {
				painter.AnimationFrameRate(30)
			}
		}).
		Children(func() {
			myui.Column().
				Style(style.Grow(1), style.Width(style.Percent(100))).
				Children(func() {
					renderIslandTopStrip(vm, stripH, isExpanded, reduce, actions)
					if isExpanded {
						renderIslandExpandedBody(vm, p, reduce, actions)
					}
				})
		})
}

func renderIslandTopStrip(vm IslandViewModel, stripH float32, isExpanded, reduce bool, actions IslandGlanceActions) {
	styleKind := vm.Glance.CompactStyle
	if styleKind == "" {
		styleKind = hostproto.HostIslandCompactStyleAvatarsAndAction
	}
	myui.ButtonBase().
		Label("island-strip").
		Style(
			style.Direction(style.Horizontal),
			style.Height(stripH),
			style.PaddingX(12),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			if actions.OnStripTap != nil {
				actions.OnStripTap()
			}
		}).
		Children(func() {
			switch styleKind {
			case hostproto.HostIslandCompactStyleCountDots:
				renderCountDotsStrip(vm, reduce)
			case hostproto.HostIslandCompactStyleMinimalBar:
				renderMinimalBarStrip(vm, reduce)
			default:
				renderAvatarsAndActionStrip(vm, isExpanded, reduce)
			}
		})
}

func renderAvatarsAndActionStrip(vm IslandViewModel, isExpanded, reduce bool) {
	// Left wing: up to 2 deduplicated overlapping Papertrails avatars + optional "+N" overflow badge
	avatars := CompactAvatars(vm.Glance.Rows, 2)
	totalItems := max(len(vm.Glance.Rows), vm.Glance.Working+vm.Glance.Waiting)
	myui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
		if len(avatars) == 0 {
			myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(IslandDim.Alpha(0.5)))
		} else {
			myui.Row().Style(style.Align(style.Center)).Children(func() {
				for idx, row := range avatars {
					if idx > 0 {
						myui.Box().Style(style.MarginLeft(-5)).Children(func() {
							renderIslandAvatar(row, 21, false, true)
						})
					} else {
						renderIslandAvatar(row, 21, false, false)
					}
				}
			})
			if extra := totalItems - len(avatars); extra > 0 {
				myui.Box().
					Style(
						style.Height(18),
						style.PaddingX(6),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(9),
						style.Background(style.RGBA(255, 255, 255, 0.14)),
						style.BorderWidth(1),
						style.BorderColor(style.RGBA(255, 255, 255, 0.16)),
					).
					Children(func() {
						myui.Textf("+%d", extra).Style(
							style.Font(design.DefaultTypography.Mono),
							style.FontSize(10),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(IslandCream),
							style.NoWrap(true),
						)
					})
			}
		}
		if vm.Glance.Waiting == 0 && vm.Glance.Strip.Working != "" {
			myui.Text(vm.Glance.Strip.Working).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(IslandCream),
				style.NoWrap(true),
			)
		}
	})

	// Center notch spacer
	if vm.HasNotch && vm.NotchWidth > 0 {
		myui.Box().Style(style.Width(vm.NotchWidth), style.NoShrink(true))
	}

	// Right wing: amber pill alert ("1 项等你确认") OR living 3-bar activity waveform + verb
	myui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
		if vm.Glance.Waiting > 0 {
			alertColor := islandLeadAlertColor(vm.Glance)
			label := vm.Glance.Strip.Waiting
			if label == "" {
				label = fmt.Sprintf("%d waiting", vm.Glance.Waiting)
			}
			myui.Row().
				Style(
					style.Height(22),
					style.PaddingX(8),
					style.Gap(5),
					style.Align(style.Center),
					style.Radius(99),
					style.Background(alertColor.Alpha(0.14)),
					style.BorderWidth(1),
					style.BorderColor(alertColor.Alpha(0.45)),
				).
				Children(func() {
					myui.Box().
						Label("island-alert-ripple").
						Style(style.Width(10), style.Height(10)).
						Draw(func(painter *myui.Painter, r myui.Rect) {
							DrawAlertRippleDot(painter, r, alertColor, 5.5, vm.AnimTimeSec, !vm.SnapshotMode, reduce)
						})
					myui.Text(label).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(alertColor),
						style.NoWrap(true),
					)
				})
		} else if len(vm.Glance.Rows) > 0 {
			lead := vm.Glance.Rows[0]
			leadColor := IslandRingColor(lead)
			myui.Box().
				Label("island-living-waveform").
				Style(style.Width(12), style.Height(10)).
				Draw(func(painter *myui.Painter, r myui.Rect) {
					DrawLivingWaveform(painter, r, lead.ActivityKind, leadColor, vm.AnimTimeSec, lead.Tone == "working" && !vm.SnapshotMode, reduce)
				})
			detail := lead.ActivityDetail
			if detail == "" {
				detail = lead.Doing
			}
			if detail != "" {
				myui.Text(detail).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(IslandDim),
					style.NoWrap(true),
				)
			}
		} else if !isExpanded {
			myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(IslandDim.Alpha(0.45)))
		}
	})
}

func renderCountDotsStrip(vm IslandViewModel, reduce bool) {
	myui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
		limit := min(len(vm.Glance.Rows), 4)
		if limit == 0 {
			myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(IslandDim.Alpha(0.5)))
		} else {
			for i := range limit {
				myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(IslandRingColor(vm.Glance.Rows[i])))
			}
		}
		myui.Text(vm.Glance.Strip.Working).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(11),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(IslandCream),
			style.NoWrap(true),
		)
	})
	if vm.Glance.Waiting > 0 {
		alertColor := islandLeadAlertColor(vm.Glance)
		myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			myui.Box().Style(style.Width(11), style.Height(11)).Draw(func(painter *myui.Painter, r myui.Rect) {
				DrawAlertRippleDot(painter, r, alertColor, 5, vm.AnimTimeSec, !vm.SnapshotMode, reduce)
			})
			myui.Text(vm.Glance.Strip.Waiting).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(alertColor),
				style.NoWrap(true),
			)
		})
	}
}

func renderMinimalBarStrip(vm IslandViewModel, reduce bool) {
	leadColor := IslandDim.Alpha(0.45)
	leadKind := hostproto.HostIslandActivityKindWorking
	if len(vm.Glance.Rows) > 0 {
		leadColor = IslandRingColor(vm.Glance.Rows[0])
		leadKind = vm.Glance.Rows[0].ActivityKind
	}
	myui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
		if vm.Glance.Working > 0 {
			myui.Box().Style(style.Width(11), style.Height(9)).Draw(func(painter *myui.Painter, r myui.Rect) {
				DrawLivingWaveform(painter, r, leadKind, leadColor, vm.AnimTimeSec, !vm.SnapshotMode, reduce)
			})
		} else {
			myui.Box().Style(style.Width(14), style.Height(3.5), style.Radius(2), style.Background(leadColor))
		}
		myui.Textf("%d", vm.Glance.Working+vm.Glance.Waiting).Style(
			style.Font(design.DefaultTypography.Mono),
			style.FontSize(10.5),
			style.FontWeight(design.FontWeightMedium),
			style.TextColor(IslandCream),
		)
	})
	if vm.Glance.Waiting > 0 {
		alertColor := islandLeadAlertColor(vm.Glance)
		myui.Box().Style(style.Width(11), style.Height(11)).Draw(func(painter *myui.Painter, r myui.Rect) {
			DrawAlertRippleDot(painter, r, alertColor, 5.5, vm.AnimTimeSec, !vm.SnapshotMode, reduce)
		})
	} else if len(vm.Glance.Rows) > 0 {
		myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(IslandLeaf))
	}
}

func renderIslandExpandedBody(vm IslandViewModel, p design.Palette, reduce bool, actions IslandGlanceActions) {
	myui.Column().
		Label("island-expanded-body").
		Style(style.PaddingTop(4), style.PaddingX(8), style.PaddingBottom(6), style.Gap(5)).
		Children(func() {
			// Subtle obsidian divider under top strip matching Swift VibeValleyIsland
			myui.Box().Style(style.Height(1), style.Width(style.Percent(100)), style.MarginBottom(2), style.Background(IslandCream.Alpha(0.09)))
			if len(vm.Glance.Rows) == 0 {
				// Calm zen idle line
				idleText := vm.Glance.Strip.Idle
				if idleText == "" {
					idleText = "All clear — quiet courtyard"
				}
				myui.Row().
					Label("island-zen-idle").
					Style(
						style.Height(float32(IslandRowHeight)),
						style.PaddingX(12),
						style.Gap(8),
						style.Align(style.Center),
						style.Justify(style.Center),
					).
					Children(func() {
						design.Icon("idea", 13, IslandLeaf)
						myui.Text(idleText).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(IslandDim),
						)
					})
				return
			}

			shown := min(len(vm.Glance.Rows), IslandMaxRows)
			for i := range shown {
				row := vm.Glance.Rows[i]
				renderIslandExpandedRow(row, vm, p, reduce, actions)
			}

			if overflow := IslandOverflowCount(vm.Glance); overflow > 0 {
				myui.ButtonBase().
					Label("island-overflow-footer").
					Style(
						style.Direction(style.Horizontal),
						style.Height(float32(IslandOverflowFooterHeight)),
						style.Gap(8),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(8),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(IslandCream.Alpha(0.08))),
					).
					OnClick(func() {
						if actions.OnOpenIssue != nil {
							actions.OnOpenIssue("inbox")
						}
					}).
					Children(func() {
						myui.Box().Style(style.Width(20), style.Height(1), style.Background(IslandDim.Alpha(0.30)))
						myui.Text(IslandOverflowLabel(overflow, vm.Glance)).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(IslandDim),
						)
						myui.Box().Style(style.Width(20), style.Height(1), style.Background(IslandDim.Alpha(0.30)))
					})
			}
		})
}

func renderIslandExpandedRow(row hostproto.HostIslandGlanceRow, vm IslandViewModel, _ design.Palette, reduce bool, actions IslandGlanceActions) {
	accent := IslandRingColor(row)
	railH := float32(6)
	railAlpha := float32(0.25)
	if row.NeedsHuman {
		railH = 16
		railAlpha = 0.85
	}
	rowBg := style.Transparent
	rowBorder := style.Transparent
	if row.NeedsHuman {
		rowBg = accent.Alpha(0.09)
		rowBorder = accent.Alpha(0.30)
	}
	attrs := []style.Attr{
		style.Direction(style.Horizontal),
		style.Height(float32(IslandRowHeight)),
		style.PaddingX(9),
		style.Gap(10),
		style.Align(style.Center),
		style.Radius(12),
		style.Background(rowBg),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(IslandCream.Alpha(0.09))),
	}
	if rowBorder.A > 0 {
		attrs = append(attrs, style.BorderWidth(1), style.BorderColor(rowBorder))
	}
	myui.ButtonBase().
		Label("island-row-" + row.Issue).
		Style(attrs...).
		OnClick(func() {
			if actions.OnOpenIssue != nil {
				actions.OnOpenIssue(row.Issue)
			}
		}).
		Children(func() {
			// Left semantic accent rail (prominent on waiting/needsHuman rows)
			if row.NeedsHuman {
				myui.Box().Style(
					style.Width(2.5),
					style.Height(railH),
					style.Radius(1.5),
					style.NoShrink(true),
					style.Background(accent.Alpha(railAlpha)),
				)
			} else {
				myui.Box().Style(style.Width(2.5), style.NoShrink(true))
			}

			// Circular Papertrails avatar
			renderIslandAvatar(row, 29, row.ShowRuntimeBadge, false)

			// Title + agent metadata + inline activity waveform/icon + verb
			myui.Column().Style(style.Grow(1), style.Gap(2), style.Overflow(style.Clip)).Children(func() {
				myui.Row().Style(style.Gap(5), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
					if row.AgentName != nil && *row.AgentName != "" {
						myui.Text(*row.AgentName).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(IslandCream),
							style.NoWrap(true),
						)
					}
					if row.AgentCode != nil && *row.AgentCode != "" {
						myui.Box().Style(
							style.PaddingX(4.5),
							style.PaddingY(1),
							style.Radius(4),
							style.Background(style.RGBA(255, 255, 255, 0.10)),
						).Children(func() {
							myui.Text(*row.AgentCode).Style(
								style.Font(design.DefaultTypography.Mono),
								style.FontSize(9.5),
								style.TextColor(IslandDim),
								style.NoWrap(true),
							)
						})
					}
					if row.Number > 0 {
						myui.Textf("#%d", row.Number).Style(
							style.Font(design.DefaultTypography.Mono),
							style.FontSize(10.5),
							style.TextColor(IslandDim),
							style.NoWrap(true),
						)
					}
					maxTitleRunes := 21
					if row.NeedsHuman || row.Tone != "working" {
						maxTitleRunes = 14
					}
					myui.Text(truncateIslandRunes(row.Title, maxTitleRunes)).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(IslandCream.Alpha(0.92)),
						style.NoWrap(true),
					)
				})

				myui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
					if row.NeedsHuman || row.Tone != "working" {
						design.StatusDot(8, accent)
					} else {
						myui.Box().Style(style.Width(11), style.Height(9), style.NoShrink(true)).Draw(func(painter *myui.Painter, r myui.Rect) {
							DrawLivingWaveform(painter, r, row.ActivityKind, accent, vm.AnimTimeSec, !vm.SnapshotMode, reduce)
						})
					}
					detail := row.ActivityDetail
					if detail == "" {
						detail = row.Doing
					}
					detailColor := IslandDim
					if row.NeedsHuman {
						detailColor = accent
					}
					myui.Text(detail).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(detailColor),
						style.NoWrap(true),
					)
					if row.SinceMs != nil && *row.SinceMs > 0 && vm.NowMs > *row.SinceMs {
						elapsed := int((vm.NowMs - *row.SinceMs) / 1000)
						myui.Text(FormatElapsed(elapsed)).Style(
							style.Font(design.DefaultTypography.Mono),
							style.FontSize(10),
							style.TextColor(IslandDim.Alpha(0.8)),
							style.NoWrap(true),
						)
					}
				})
			})

			// Right indicator: localized amber/berry CTA pill on waiting/stuck rows, subtle chevron on working rows
			if row.NeedsHuman || row.Tone != "working" {
				ctaText := IslandRowCTALabel(row, vm.Glance)
				myui.Row().
					Style(
						style.Height(24),
						style.PaddingX(10),
						style.Gap(4),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(99),
						style.Background(accent),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Text(ctaText).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(IslandBarkDark),
							style.NoWrap(true),
						)
						design.Icon("open", 11, IslandBarkDark)
					})
			} else {
				design.Icon("next", 12, IslandDim.Alpha(0.75))
			}
		})
}

func truncateIslandRunes(s string, maxRunes int) string {
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return "…"
	}
	return string(rs[:maxRunes-1]) + "…"
}

func renderIslandAvatar(row hostproto.HostIslandGlanceRow, size float32, showRuntimeBadge, cutoutCollar bool) {
	ring := IslandRingColor(row)
	var bmp *myui.Bitmap
	if row.AvatarPath != nil && *row.AvatarPath != "" {
		bmp = loadCachedIslandAvatar(*row.AvatarPath)
	}
	var runtimeBmp *myui.Bitmap
	if showRuntimeBadge && row.RuntimeIconPath != nil && *row.RuntimeIconPath != "" {
		runtimeBmp = loadCachedIslandAvatar(*row.RuntimeIconPath)
	}

	outerBorder := ring
	borderW := float32(1.6)
	if cutoutCollar {
		borderW = 2.0
	}

	paperBg := IslandAvatarPaper
	switch row.Tone {
	case "waiting":
		paperBg = style.RGB(0xFC, 0xF2, 0xD9)
	case "stuck":
		paperBg = style.RGB(0xFA, 0xE6, 0xE2)
	default:
		paperBg = style.RGB(0xE8, 0xF1, 0xDC)
	}

	myui.Box().
		Style(
			style.Width(size),
			style.Height(size),
			style.NoShrink(true),
			style.Radius(size/2),
			style.Background(paperBg),
			style.BorderWidth(borderW),
			style.BorderColor(outerBorder),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Overflow(style.Clip),
		).
		Draw(func(painter *myui.Painter, r myui.Rect) {
			if bmp != nil {
				clip := (&myui.Path{}).Circle(r.X+r.W/2, r.Y+r.H/2, (r.W-3)/2)
				painter.ClipPath(clip, func() {
					painter.Image(bmp, myui.Rect{X: r.X + 1.5, Y: r.Y + 1.5, W: r.W - 3, H: r.H - 3}, myui.Cover)
				})
			}
			if runtimeBmp != nil {
				badgeR := myui.Rect{X: r.X + r.W - 11, Y: r.Y + r.H - 11, W: 11, H: 11}
				painter.Fill(badgeR, IslandAvatarPaper, 5.5)
				painter.Image(runtimeBmp, myui.Rect{X: badgeR.X + 1.5, Y: badgeR.Y + 1.5, W: 8, H: 8}, myui.Contain)
			}
		}).
		Children(func() {
			if bmp != nil {
				return
			}
			if mono := AgentMonogram(row); mono != "" {
				myui.Text(mono).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(size*0.46),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(IslandBarkDark),
					style.NoWrap(true),
				)
			} else {
				design.Icon(IslandActivityIcon(row.ActivityKind), size*0.44, ring)
			}
		})
}

// SnapshotIsland renders deterministic headless closed.png, open.png, and frames.txt
// into outDir using myui.NewTester — matching apps/island's --snapshot QA harness.
func SnapshotIsland(glance hostproto.HostIslandGlance, outDir string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	screen := ScreenShape{
		Frame:         IslandRect{X: 0, Y: 0, W: 1512, H: 982},
		Notch:         &IslandRect{X: 660, Y: 944, W: 192, H: 38},
		MenuBarHeight: 38,
	}
	openLines := IslandOpenLines(glance)
	hasOverflow := IslandOverflowCount(glance) > 0
	closedRect := IslandFrame(screen, false, openLines, glance.CompactStyle, hasOverflow)
	openRect := IslandFrame(screen, true, openLines, glance.CompactStyle, hasOverflow)
	canvasRect := IslandCanvasFrame(screen)

	renderAndSave := func(name string, canvasW, canvasH int, open bool) error {
		w := canvasW
		h := canvasH
		if w < 120 {
			w = 120
		}
		if h < 28 {
			h = 28
		}
		vm := IslandViewModel{
			Glance:       glance,
			Open:         open,
			HasNotch:     screen.Notch != nil,
			NotchWidth:   float32(screen.Notch.W),
			StripHeight:  32,
			NowMs:        1700000060000,
			AnimTimeSec:  1.2,
			ReduceMotion: true,
			SnapshotMode: true,
		}
		tester := myui.NewTester(func() {
			RenderIslandGlanceView(vm, IslandGlanceActions{})
		}, float32(w), float32(h))
		tester.Frame()
		img := tester.Image()
		f, err := os.Create(filepath.Join(outDir, name))
		if err != nil {
			return err
		}
		encodeErr := png.Encode(f, img)
		closeErr := f.Close()
		if encodeErr != nil {
			return encodeErr
		}
		return closeErr
	}

	// Match Swift VibeValleyIsland --snapshot logical canvas sizes (443x42 closed, 490x190 open).
	closedW := 443
	closedH := 42
	openW := 490
	openH := 190
	if err := renderAndSave("closed.png", closedW, closedH, false); err != nil {
		return err
	}
	if err := renderAndSave("open.png", openW, openH, true); err != nil {
		return err
	}

	framesTxt := fmt.Sprintf(
		"closed: x=%.0f y=%.0f w=%.0f h=%.0f\nopen: x=%.0f y=%.0f w=%.0f h=%.0f\ncanvas: x=%.0f y=%.0f w=%.0f h=%.0f\nrows: %d working: %d waiting: %d overflow: %d\n",
		closedRect.X, closedRect.Y, closedRect.W, closedRect.H,
		openRect.X, openRect.Y, openRect.W, openRect.H,
		canvasRect.X, canvasRect.Y, canvasRect.W, canvasRect.H,
		len(glance.Rows), glance.Working, glance.Waiting, IslandOverflowCount(glance),
	)
	return os.WriteFile(filepath.Join(outDir, "frames.txt"), []byte(framesTxt), 0o644)
}

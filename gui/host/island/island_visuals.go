package island

import (
	"fmt"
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
	if row.CtaLabel != nil && strings.TrimSpace(*row.CtaLabel) != "" {
		return strings.TrimSpace(*row.CtaLabel)
	}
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

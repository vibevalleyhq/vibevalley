package chat

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// VoiceState is the phase of a live voice conversation.
type VoiceState string

const (
	VoiceIdle      VoiceState = "idle"
	VoiceListening VoiceState = "listening"
	VoiceThinking  VoiceState = "thinking"
	VoiceSpeaking  VoiceState = "speaking"
)

// VoiceOrbProps configures the R2 VoiceOrb GPU-drawn concentric orb.
type VoiceOrbProps struct {
	State VoiceState
	// Level is the audio level in [0,1]; LevelFn, when set, is polled every painted frame instead
	// (it must not read signals; pass an atomic or Peek-based reader).
	Level   float32
	LevelFn func() float32
	// Size is the box edge in DIPs; zero means 96.
	Size float32
}

// VoiceConversationBarProps configures the R2 VoiceConversationBar live voice strip.
type VoiceConversationBarProps struct {
	State VoiceState
	Muted bool
	// Levels are recent audio levels (oldest first); empty draws a synthetic waveform for State.
	Levels []float32
	// LevelFn is the live level polled every frame (see VoiceOrbProps.LevelFn).
	LevelFn func() float32
	// Transcript is the live caption; only its tail is shown, truncated to two lines.
	Transcript string
	// TranscriptSig optionally replaces Transcript with a live signal.
	TranscriptSig *myui.Signal[string]
	OnMute        func()
	OnEnd         func()
}

var (
	agentFlowVoiceBar = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(12),
		style.Padding(8, 12),
		style.Radius(design.DefaultRadii.LG),
		style.BorderWidth(1),
	)
	agentFlowVoiceCaption = style.Of(
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(design.DefaultTypography.SizeXS.Size),
		style.LineHeight(design.DefaultTypography.SizeXS.LineHeight),
		style.MaxLines(2),
	)
	agentFlowRoundBtn = style.Of(
		style.Width(32),
		style.Height(32),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(design.DefaultRadii.Full),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
)

func agentFlowVoiceInk(st VoiceState, p design.Palette) style.Color {
	switch st {
	case VoiceListening:
		return p.Water
	case VoiceThinking:
		return p.VioletInk
	case VoiceSpeaking:
		return p.Accent
	}
	return p.Faint
}

func agentFlowVoiceName(st VoiceState, muted bool) string {
	switch {
	case muted:
		return "Muted"
	case st == VoiceListening:
		return "Listening…"
	case st == VoiceThinking:
		return "Thinking…"
	case st == VoiceSpeaking:
		return "Speaking…"
	}
	return "Ready"
}

func agentFlowClamp01(v float32) float32 { return min(max(v, 0), 1) }

// agentFlowTail keeps the last n runes of s, prefixed with an ellipsis when it cut something.
func agentFlowTail(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n:])
}

// VoiceOrb draws a breathing concentric orb: idle breathes slowly, listening and speaking send rings outward
// with the audio level, thinking orbits three beads. Motion is static when design.MotionDisabled() is set.
func VoiceOrb(props VoiceOrbProps, p design.Palette) myui.Element {
	size := props.Size
	if size <= 0 {
		size = 96
	}
	var smooth float32
	return myui.Box().Label("voice-orb").Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		lv := props.Level
		if props.LevelFn != nil {
			lv = props.LevelFn()
		}
		lv = agentFlowClamp01(lv)
		if lv > smooth {
			smooth += (lv - smooth) * 0.5
		} else {
			smooth += (lv - smooth) * 0.12
		}
		agentFlowDrawOrb(pt, r, props.State, smooth, p)
	})
}

func agentFlowDrawOrb(pt *myui.Painter, r myui.Rect, st VoiceState, lv float32, p design.Palette) {
	cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
	R := min(r.W, r.H) * 0.5
	ink := agentFlowVoiceInk(st, p)
	ph := agentPhase(pt, 2800*time.Millisecond)
	breath := float32(0.5 + 0.5*math.Sin(ph*2*math.Pi))
	active := st == VoiceListening || st == VoiceSpeaking
	core := R * (0.48 + 0.04*breath + 0.2*lv)
	if st == VoiceIdle {
		core = R * (0.45 + 0.05*breath)
	}
	square := func(rad float32) myui.Rect { return myui.Rect{X: cx - rad, Y: cy - rad, W: 2 * rad, H: 2 * rad} }
	// Ambient glow.
	pt.FillRadialGradient(square(R), myui.RadialGradient{Radius: R, Stops: []myui.GradientStop{
		{Color: ink.Alpha(0.30 + 0.25*lv), At: 0.25}, {Color: ink.Alpha(0), At: 1},
	}}, R)
	// Concentric rings: expanding with level when active, faint and still otherwise.
	for k := range 3 {
		f := float32(math.Mod(ph*float64(1+k%2)+float64(k)/3, 1))
		if st == VoiceIdle || st == VoiceThinking || design.MotionDisabled() {
			f = float32(k+1) / 4
		}
		rad := core + (R-core)*f*(0.75+0.25*lv)
		alpha := (1 - f) * (0.18 + 0.5*lv)
		if !active {
			alpha = (1 - f) * 0.22
		}
		var ring myui.Path
		ring.Circle(cx, cy, rad)
		pt.StrokePath(&ring, 1.3, ink.Alpha(alpha))
	}
	// Core with an off-center highlight.
	white := style.RGB(255, 255, 255)
	pt.FillRadialGradient(square(core), myui.RadialGradient{Center: myui.Point{X: 0.38, Y: 0.34}, Radius: core * 1.25, Stops: []myui.GradientStop{
		{Color: ink.Mix(white, 0.55), At: 0}, {Color: ink, At: 0.55}, {Color: ink.Mix(p.Ink, 0.25), At: 1},
	}}, core)
	if st != VoiceThinking {
		return
	}
	for k := range 3 {
		ang := ph*2*math.Pi*1.0 + float64(k)*2*math.Pi/3
		var bead myui.Path
		bead.Circle(cx+float32(math.Cos(ang))*R*0.8, cy+float32(math.Sin(ang))*R*0.8, R*0.07)
		pt.FillPath(&bead, ink.Alpha(0.9-0.2*float32(k)))
	}
}

// VoiceConversationBar renders the live voice strip: mini orb, state label, caption tail, waveform, mute and end.
func VoiceConversationBar(props VoiceConversationBarProps, p design.Palette) myui.Element {
	caption := func() myui.Element {
		el := myui.Text(agentFlowTail(props.Transcript, 160))
		if props.TranscriptSig != nil {
			sig := props.TranscriptSig
			el = myui.Text(func() string { return agentFlowTail(sig.Get(), 160) })
		}
		return el.Label("voice-transcript").Style(agentFlowVoiceCaption, style.TextColor(p.Muted), style.MinWidth(0))
	}
	return myui.Row().Label("voice-bar").BaseStyle(agentFlowVoiceBar, style.Background(p.Elevated), style.BorderColor(p.Line)).Children(func() {
		state := props.State
		if props.Muted {
			state = VoiceIdle
		}
		VoiceOrb(VoiceOrbProps{State: state, Level: 0, LevelFn: props.LevelFn, Size: 40}, p)
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			agentShimmerText(agentFlowVoiceName(props.State, props.Muted), agentLabelAttrs, p.Ink, agentFlowVoiceInk(props.State, p), props.State == VoiceThinking && !props.Muted)
			if props.Transcript != "" || props.TranscriptSig != nil {
				caption()
			}
		})
		myui.Box().Label("voice-wave").Style(style.Width(96), style.Height(28), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
			lv := float32(0)
			if props.LevelFn != nil {
				lv = props.LevelFn()
			}
			agentFlowDrawWave(pt, r, props, agentFlowClamp01(lv), p)
		})
		mute := myui.ButtonBase().Label("voice-mute").Tooltip(map[bool]string{true: "Unmute", false: "Mute"}[props.Muted]).BaseStyle(
			agentFlowRoundBtn,
			style.Background(map[bool]style.Color{true: p.BadSoft, false: p.Page}[props.Muted]),
			style.BorderColor(map[bool]style.Color{true: p.Berry.Alpha(0.5), false: p.Line}[props.Muted]),
			style.Hover(style.BorderColor(p.LineStrong)),
			style.FocusVisible(style.BorderColor(p.Focus)),
		).AccessSelected(props.Muted)
		if props.OnMute != nil {
			mute.OnClick(props.OnMute)
		}
		mute.Children(func() {
			if props.Muted {
				agentFlowGlyph("micOff", 14, p.Berry, false)
				return
			}
			agentFlowGlyph("mic", 14, p.Ink, false)
		})
		end := design.Button("End", design.ButtonOptions{Tone: design.ButtonDanger, Size: design.ControlSizeSM, LeadingIcon: "stop"}, p).Label("voice-end")
		if props.OnEnd != nil {
			end.OnClick(props.OnEnd)
		}
	})
}

// agentFlowDrawWave paints centered bars from Levels or a synthetic wave for the state.
func agentFlowDrawWave(pt *myui.Painter, r myui.Rect, props VoiceConversationBarProps, live float32, p design.Palette) {
	const bw, gap = 3, 3
	n := max(int((r.W+gap)/(bw+gap)), 1)
	ink := agentFlowVoiceInk(props.State, p)
	if props.Muted {
		ink = p.Faint
	}
	ph := agentPhase(pt, 1400*time.Millisecond)
	cy := r.Y + r.H*0.5
	for i := range n {
		var v float32
		switch {
		case props.Muted:
			v = 0.04
		case len(props.Levels) > 0:
			v = agentFlowClamp01(props.Levels[i*len(props.Levels)/n])
		default:
			env := math.Sin(math.Pi * (float64(i) + 0.5) / float64(n))
			wave := 0.5 + 0.5*math.Sin(ph*2*math.Pi+float64(i)*0.55)
			switch props.State {
			case VoiceListening:
				v = float32(env * wave * float64(0.25+0.75*live))
			case VoiceSpeaking:
				v = float32(env * (0.3 + 0.7*wave) * float64(0.5+0.5*live))
			case VoiceThinking:
				v = float32(0.08 + 0.1*math.Pow(0.5+0.5*math.Sin(ph*2*math.Pi-float64(i)*0.4), 3))
			default:
				v = 0.05
			}
		}
		h := max(3, v*r.H)
		x := r.X + float32(i)*(bw+gap)
		a := float32(0.35 + 0.65*v)
		pt.Fill(myui.Rect{X: x, Y: cy - h*0.5, W: bw, H: h}, ink.Alpha(a), bw*0.5)
	}
}

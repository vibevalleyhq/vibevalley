package chat

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// ComposerLoaderProps configures ComposerLoader. With Body nil it is the standalone status strip;
// with Body set it wraps the composer card in an orbiting rim light while Active.
type ComposerLoaderProps struct {
	Label         string
	Stage         string
	Progress      float32
	Indeterminate bool
	OnCancel      func()

	// Body is the wrapped composer content (rim-light mode).
	Body func()
	// Active turns the rim light on; ActiveSig, when set, overrides it reactively. The light
	// fades in and out over ~220ms.
	Active    bool
	ActiveSig *myui.Signal[bool]
	// Radius is the wrapped card's corner radius (default 16).
	Radius float32
}

// QueuedPrompt is one prompt waiting in a session's pending queue.
// When Paused is true (e.g. restored across app restart), it will not auto-drain until manually triggered.
type QueuedPrompt struct {
	SendKey     string   `json:"sendKey,omitempty"`
	ID          string   `json:"id,omitempty"`
	Text        string   `json:"text,omitempty"`
	Attachments []string `json:"attachments,omitempty"`
	AttachNames []string `json:"attachNames,omitempty"`
	Paused      bool     `json:"paused,omitempty"`
}

// QueuedPromptsBarProps configures the queue strip shown above the composer.
type QueuedPromptsBarProps struct {
	Items    []QueuedPrompt
	OnSteer  func(id string)
	OnRemove func(id string)
	OnClear  func()
}

// ComposerStatusTabProps configures the skirt that hangs under the composer card.
type ComposerStatusTabProps struct {
	Branch     string
	Added      int
	Removed    int
	Project    string
	ContextPct int
	OnBranch   func()
	OnProject  func()
	OnContext  func()
}

var (
	composerSkirtBase = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(14),
		style.Padding(8, 14, 6, 14),
		style.MarginX(14),
		style.MarginTop(-2),
		style.Radius(0, 0, 10, 10),
		style.BorderWidth(1),
	)
	composerTabBtn = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(5),
		style.Padding(1, 4),
		style.Radius(design.DefaultRadii.SM),
		style.Cursor(style.CursorPointer),
	)
	composerQueueRow = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(8),
		style.Padding(3, 4),
		style.Radius(design.DefaultRadii.SM),
	)
)

// ComposerLoader renders either the loading strip shown above a composer (Body nil) or, with
// Body set, a rim-light wrapper: a ~120° multi-stop light band orbits the card perimeter with
// a ~14px inward bloom.
func ComposerLoader(props ComposerLoaderProps, p design.Palette) myui.Element {
	if props.Body != nil {
		return composerRimLight(props, p)
	}
	return composerLoaderStrip(props, p)
}

func composerLoaderStrip(props ComposerLoaderProps, p design.Palette) myui.Element {
	label := props.Label
	if label == "" {
		label = "Generating response…"
	}
	return myui.Column().Role(myui.RoleStatus).Label("composer-loader").BaseStyle(
		agentBlockCardBase,
		style.Padding(8, 12),
		style.Gap(6),
		style.Background(p.Side),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().BaseStyle(agentFullRow).Style(style.Justify(style.SpaceBetween)).Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
				design.Spinner(13, p.Accent)
				agentShimmerText(label, agentLabelAttrs, p.Muted, p.Ink, true)
				if props.Stage != "" {
					design.Tag(props.Stage, design.TagToneNeutral, p)
				}
			})
			if props.OnCancel != nil {
				design.Button("Stop", design.ButtonOptions{
					Tone:        design.ButtonGhost,
					Size:        design.ControlSizeSM,
					LeadingIcon: "stop",
				}, p).Label("composer-loader-cancel").OnClick(props.OnCancel)
			}
		})
		design.Progress(props.Progress, props.Indeterminate, p)
	})
}

// agentRimPoint maps s in [0,1) to a point on a rounded-rect perimeter, clockwise from the top
// edge's start.
func agentRimPoint(r myui.Rect, rad float32, s float64) (float32, float32) {
	rad = min(rad, r.W*0.5, r.H*0.5)
	w, h := r.W-2*rad, r.H-2*rad
	arc := float32(math.Pi/2) * rad
	d := float32(s-math.Floor(s)) * (2*w + 2*h + 4*arc)
	right, bottom := r.X+r.W, r.Y+r.H
	type leg struct {
		length, x, y, dx, dy float32
		cx, cy, a0           float32
	}
	legs := [...]leg{
		{w, r.X + rad, r.Y, 1, 0, 0, 0, 0},
		{arc, 0, 0, 0, 0, right - rad, r.Y + rad, -math.Pi / 2},
		{h, right, r.Y + rad, 0, 1, 0, 0, 0},
		{arc, 0, 0, 0, 0, right - rad, bottom - rad, 0},
		{w, right - rad, bottom, -1, 0, 0, 0, 0},
		{arc, 0, 0, 0, 0, r.X + rad, bottom - rad, math.Pi / 2},
		{h, r.X, bottom - rad, 0, -1, 0, 0, 0},
		{arc, 0, 0, 0, 0, r.X + rad, r.Y + rad, math.Pi},
	}
	for _, l := range legs {
		if d > l.length {
			d -= l.length
			continue
		}
		if l.dx != 0 || l.dy != 0 {
			return l.x + l.dx*d, l.y + l.dy*d
		}
		a := float64(l.a0) + float64(d/max(rad, 0.001))
		return l.cx + rad*float32(math.Cos(a)), l.cy + rad*float32(math.Sin(a))
	}
	return r.X + rad, r.Y
}

// composerRimPaint paints the orbiting band (a ~120° multi-stop conic sweep) along the card's
// rounded-rect perimeter, plus a ~14px inward bloom, at fade level in [0,1].
func composerRimPaint(pt *myui.Painter, r myui.Rect, rad float32, ph float64, level float32, p design.Palette) {
	const band = 1.0 / 3.0
	cols := [...]style.Color{p.Water, p.Accent, p.VioletInk, p.Wheat}
	sweep := func(alpha float32) myui.ConicGradient {
		stops := make([]myui.GradientStop, 0, len(cols)+3)
		stops = append(stops, myui.GradientStop{Color: cols[0].Alpha(0), At: 0})
		for i, c := range cols {
			lobe := float32(0.4 + 0.6*math.Sin(math.Pi*(float64(i)+0.5)/float64(len(cols))))
			stops = append(stops, myui.GradientStop{Color: c.Alpha(alpha * lobe), At: band * (float32(i) + 0.5) / float32(len(cols))})
		}
		last := cols[len(cols)-1].Alpha(0)
		stops = append(stops, myui.GradientStop{Color: last, At: band}, myui.GradientStop{Color: last, At: 1})
		return myui.ConicGradient{Stops: stops, Angle: float32(ph * 360)}
	}
	const pts = 160
	var ring myui.Path
	for i := range pts {
		x, y := agentRimPoint(r, rad, float64(i)/pts)
		if i == 0 {
			ring.MoveTo(x, y)
		} else {
			ring.LineTo(x, y)
		}
	}
	ring.Close()
	pt.Clip(r, rad, func() {
		for _, layer := range [...]struct{ width, alpha float32 }{{30, 0.05}, {22, 0.07}, {14, 0.1}, {7, 0.16}} {
			pt.StrokePathConicGradient(&ring, layer.width, sweep(layer.alpha*level))
		}
	})
	pt.StrokePathConicGradient(&ring, 2.4, sweep(level))
}

func composerRimLight(props ComposerLoaderProps, p design.Palette) myui.Element {
	rad := props.Radius
	if rad <= 0 {
		rad = 16
	}
	target := func() float32 {
		on := props.Active
		if props.ActiveSig != nil {
			on = props.ActiveSig.Peek()
		}
		if on {
			return 1
		}
		return 0
	}
	level := target()
	var last time.Time
	el := myui.Column().Label("composer-rim-light").Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.Radius(rad),
	).DrawOver(func(pt *myui.Painter, r myui.Rect) {
		now := pt.Now()
		goal := target()
		switch {
		case design.MotionDisabled():
			level = goal
		case !last.IsZero():
			step := float32(min(now.Sub(last), 64*time.Millisecond)) / float32(220*time.Millisecond)
			if level < goal {
				level = min(goal, level+step)
			} else {
				level = max(goal, level-step)
			}
		}
		last = now
		if level != goal {
			pt.AnimationFrame()
		}
		if level <= 0.003 {
			last = time.Time{}
			return
		}
		ph := 0.12
		if goal > 0 {
			ph = agentPhase(pt, 3200*time.Millisecond)
		}
		composerRimPaint(pt, r, rad, ph, level, p)
	}).Children(props.Body)
	if props.ActiveSig != nil {
		myui.Effect(func() {
			props.ActiveSig.Get()
			el.Repaint()
		})
	}
	return el
}

// QueuedPromptsBar lists prompts queued behind the running turn, each with a "Steer" action to
// send it now and a remove button.
func QueuedPromptsBar(props QueuedPromptsBarProps, p design.Palette) myui.Element {
	return myui.Column().Label("queued-prompts").BaseStyle(
		agentBlockCardBase, style.Padding(6, 8), style.Gap(2),
		style.Background(p.Side), style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().BaseStyle(agentFullRow).Style(style.PaddingX(4)).Children(func() {
			design.Icon("wait", design.IconSizeXS, p.Faint)
			agentCaption(fmt.Sprintf("Queued · %d", len(props.Items)), p.Muted).Style(style.Grow(1))
			if props.OnClear != nil {
				design.LinkButton("Clear", design.LinkButtonOptions{Subtle: true}, p).Label("queued-clear").OnClick(props.OnClear)
			}
		})
		for i, it := range props.Items {
			myui.Row().BaseStyle(composerQueueRow, style.Hover(style.Background(p.Hover))).Children(func() {
				agentMono(fmt.Sprintf("%d", i+1), p.Faint)
				agentLabel(it.Text, p.Ink).Style(style.Grow(1), style.MinWidth(0))
				if props.OnSteer != nil {
					design.Button("Steer", design.ButtonOptions{Tone: design.ButtonGhost, Size: design.ControlSizeSM, LeadingIcon: "send"}, p).
						Label("queued-steer-" + it.ID).OnClick(func() { props.OnSteer(it.ID) })
				}
				if props.OnRemove != nil {
					design.IconButton("close", "Remove", false, p).Label("queued-remove-" + it.ID).OnClick(func() { props.OnRemove(it.ID) })
				}
			})
		}
	})
}

func composerTabButton(label string, on func(), body func(), p design.Palette) {
	row := myui.ButtonBase().Label(label).Style(composerTabBtn, style.Hover(style.Background(p.Hover)), style.FocusVisible(style.BorderColor(p.Focus)))
	if on != nil {
		row.OnClick(on)
	}
	row.Children(body)
}

// ComposerStatusTab renders the skirt hanging under the composer card: git branch with
// +added/−removed, the project folder, and a mini context-usage dial.
func ComposerStatusTab(props ComposerStatusTabProps, p design.Palette) myui.Element {
	return myui.Row().Label("composer-status-tab").BaseStyle(
		composerSkirtBase, style.Background(p.Side), style.BorderColor(p.Line),
	).Children(func() {
		composerTabButton("status-branch", props.OnBranch, func() {
			design.Icon("branch", design.IconSizeXS, p.Muted)
			agentLabel(props.Branch, p.Ink).Style(style.MaxWidth(160))
			if props.Added+props.Removed > 0 {
				agentDiffStats(props.Added, props.Removed, p)
			}
		}, p)
		composerTabButton("status-project", props.OnProject, func() {
			design.Icon("folder", design.IconSizeXS, p.Muted)
			agentLabel(props.Project, p.Muted).Style(style.MaxWidth(160))
		}, p)
		agentSpacer()
		composerTabButton("status-context", props.OnContext, func() {
			design.ProgressDial(float32(props.ContextPct)/100, 12, p.Accent)
			agentCaption(fmt.Sprintf("%d%%", min(max(props.ContextPct, 0), 100)), p.Muted)
		}, p)
	})
}

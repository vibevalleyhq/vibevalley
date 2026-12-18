package chat

import (
	"fmt"
	"hash/fnv"
	"math"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// SearchSourceItem is the canonical alias for one retrieved source in SearchSourceList.
type SearchSourceItem = WebSearchSource

// SearchSourceListProps configures SearchSourceList: clickable web source cards (with domain pill,
// title, and snippet) and/or grouped workspace code-match cards.
type SearchSourceListProps struct {
	Query        string
	Dir          string
	Glob         string
	Sources      []SearchSourceItem
	CodeGroups   []SearchMatchGroup
	HasWorkspace bool
	OnOpenURL    func(url string)
	OnOpenSource func(SearchSourceItem)
	OnOpenFile   func(path string)
	// LabelPrefix overrides the default "search-source" element label prefix.
	LabelPrefix string
}

// WebSearchSource describes one retrieved source in SearchSourceList and InlineCitation.
type WebSearchSource struct {
	Title   string
	Domain  string
	Snippet string
	URL     string
}

var (
	agentFlowSourceCard = style.Of(
		style.Direction(style.Vertical),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(8, 10),
		style.Gap(2),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
	)
	agentFlowBadgeLetter = style.Of(
		agentCaptionAttrs,
		style.FontWeight(design.FontWeightMedium),
	)
	searchListRootStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Gap(6),
	)
	searchMetaChipRowStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Wrap(true),
		style.Align(style.Center),
		style.Gap(6),
	)
	searchCodeGroupCard = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Radius(6),
		style.BorderWidth(1),
		style.Overflow(style.Clip),
	)
	searchCodeGroupHeader = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.Align(style.Center),
		style.Gap(6),
		style.Padding(5, 8, 5, 8),
		style.Cursor(style.CursorPointer),
	)
	searchCodeMatchBody = style.Of(
		style.Width(style.Percent(100)),
		style.Padding(4, 8, 6, 8),
		style.Gap(3),
		style.BorderWidth(1, 0, 0, 0),
	)
	searchCodeMatchRow = style.Of(
		style.Direction(style.Horizontal),
		style.Gap(8),
		style.Align(style.Start),
		style.Width(style.Percent(100)),
	)
	searchCodeLineNoStyle = style.Of(
		agentMonoAttrs,
		style.Width(36),
		style.NoShrink(true),
		style.FontSize(10.5),
	)
	searchDomainPillStyle = style.Of(
		style.Padding(1, 6, 1, 6),
		style.Radius(4),
		style.BorderWidth(1),
		style.NoShrink(true),
	)
)

// SearchSourceList renders clean domain-pill web source cards and/or grouped workspace code matches.
func SearchSourceList(props SearchSourceListProps, p design.Palette) myui.Element {
	prefix := props.LabelPrefix
	if prefix == "" {
		prefix = "search-source"
	}
	return myui.Column().Label(prefix + "-list").BaseStyle(searchListRootStyle).Children(func() {
		if props.Query != "" || props.Dir != "" || props.Glob != "" {
			myui.Row().BaseStyle(searchMetaChipRowStyle).Children(func() {
				if props.Query != "" {
					renderToolMetaChip(p, locales.ChatPattern()+props.Query, true, p.Ink, p.Side)
				}
				if props.Dir != "" {
					renderToolMetaChip(p, "dir: "+props.Dir, true, p.Muted, p.Side)
				}
				if props.Glob != "" {
					renderToolMetaChip(p, "glob: "+props.Glob, true, p.Muted, p.Side)
				}
			})
		}
		if len(props.Sources) > 0 {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
				for idx, src := range props.Sources {
					item := src
					renderSearchSourceCard(prefix, idx, item, props.OnOpenSource, props.OnOpenURL, p)
				}
			})
		}
		if len(props.CodeGroups) > 0 {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
				for idx, grp := range props.CodeGroups {
					g := grp
					renderSearchCodeGroup(prefix, idx, g, props.HasWorkspace, props.OnOpenFile, p)
				}
			})
		}
	})
}

func renderSearchSourceCard(prefix string, idx int, s SearchSourceItem, onOpenSource func(SearchSourceItem), onOpenURL func(string), p design.Palette) {
	row := myui.ButtonBase().Label(fmt.Sprintf("%s-item-%d", prefix, idx)).BaseStyle(
		agentFlowSourceCard,
		style.Background(p.Side),
		style.BorderColor(p.Line),
		style.Hover(style.BorderColor(p.LineStrong)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	).OnClick(func() {
		if onOpenSource != nil {
			onOpenSource(s)
			return
		}
		if s.URL != "" {
			if onOpenURL != nil {
				onOpenURL(s.URL)
			} else if c := myui.Current(); c != nil {
				c.OpenURL(s.URL)
			}
		}
	})
	row.Children(func() {
		myui.Row().BaseStyle(agentFlowHeaderRow).Style(style.Gap(6)).Children(func() {
			if s.Domain != "" {
				agentFlowSiteBadge(s.Domain, 16, p)
			} else {
				renderToolMetaChip(p, strconv.Itoa(idx+1), true, p.Muted, p.Page)
			}
			myui.Text(s.Title).Style(agentLabelAttrs, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0))
			if s.Domain != "" {
				myui.Box().BaseStyle(searchDomainPillStyle, style.Background(p.Page), style.BorderColor(p.Line)).Children(func() {
					myui.Text(s.Domain).Style(agentMonoAttrs, style.TextColor(p.Faint))
				})
			}
		})
		if s.Snippet != "" {
			agentBody(s.Snippet, p.Muted, 2)
		}
	})
}

func renderSearchCodeGroup(prefix string, idx int, g SearchMatchGroup, hasWorkspace bool, onOpenFile func(string), p design.Palette) {
	myui.Column().
		Label(fmt.Sprintf("%s-group-%d", prefix, idx)).
		BaseStyle(searchCodeGroupCard, style.Background(p.Side), style.BorderColor(p.Line)).
		Children(func() {
			myui.ButtonBase().
				BaseStyle(searchCodeGroupHeader, style.Hover(style.Background(p.Hover))).
				OnClick(func() {
					if hasWorkspace && onOpenFile != nil {
						onOpenFile(g.FilePath)
					}
				}).
				Children(func() {
					design.FileIcon(g.FilePath, false, false, 12.5, p)
					design.Text(g.FilePath, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					if len(g.Matches) > 0 {
						myui.Textf("%d", len(g.Matches)).Style(agentMonoAttrs, style.FontSize(10.5), style.TextColor(p.Faint))
					}
				})
			if len(g.Matches) > 0 {
				myui.Column().
					BaseStyle(searchCodeMatchBody, style.Background(p.Page), style.BorderColor(p.Line)).
					Children(func() {
						for _, m := range g.Matches {
							myui.Row().BaseStyle(searchCodeMatchRow).Children(func() {
								if m.Line > 0 {
									myui.Textf("L%d", m.Line).Style(searchCodeLineNoStyle, style.TextColor(p.Faint))
								}
								design.Text(TruncateRunes(m.Text, 120), design.RoleCode, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0))
							})
						}
					})
			}
		})
}

// agentFlowSiteBadge draws a rounded colored square with the first letter of domain; the color is a stable hash.
func agentFlowSiteBadge(domain string, size float32, p design.Palette) myui.Element {
	host := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), "www.")
	letter := "?"
	for _, r := range host {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			letter = strings.ToUpper(string(r))
			break
		}
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(host))
	palette := [...]style.Color{p.Accent, p.Leaf, p.Water, p.Berry, p.VioletInk, p.InfoInk, p.Bark, p.WarnInk}
	bg := palette[h.Sum32()%uint32(len(palette))]
	return myui.Box().Label("site-badge").Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		pt.Fill(r, bg, min(r.W, r.H)*0.28)
		lay := pt.ShapeText(letter, agentFlowBadgeLetter, 0)
		pt.Text(lay, r.X+(r.W-lay.Width)*0.5, r.Y+(r.H-lay.Height)*0.5, p.OnAccent)
	})
}

// ---------------------------------------------------------------------------
// InlineCitation
// ---------------------------------------------------------------------------

// InlineCitationProps configures the R2 InlineCitation numbered source chip.
type InlineCitationProps struct {
	// Index is the 1-based citation number shown in the chip.
	Index  int
	Source WebSearchSource
	OnOpen func(WebSearchSource)
	// Open is an optional caller-owned popover state; nil keeps a private signal.
	Open *myui.Signal[bool]
}

var agentFlowCiteChip = style.Of(
	style.MinWidth(18),
	style.Height(18),
	style.PaddingX(5),
	style.NoShrink(true),
	style.Align(style.Center),
	style.Justify(style.Center),
	style.Radius(design.DefaultRadii.Full),
	style.Cursor(style.CursorPointer),
)

// InlineCitation renders a "[1]" chip that opens a source card (domain, title, snippet, open action) on click.
func InlineCitation(props InlineCitationProps, p design.Palette) myui.Element {
	open := props.Open
	if open == nil {
		open = myui.NewSignal(false)
	}
	src := props.Source
	num := strconv.Itoa(props.Index)
	tip := src.Domain
	if tip == "" {
		tip = src.Title
	}
	chip := myui.ButtonBase().Label("inline-citation-"+num).Tooltip(tip).AccessSelected(open).BaseStyle(
		agentFlowCiteChip,
		style.Background(p.Accent.Alpha(0.14)),
		style.Hover(style.Background(p.Accent.Alpha(0.26))),
		style.FocusVisible(style.BorderColor(p.Focus)),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
	).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		myui.Text("["+num+"]").Style(agentCaptionAttrs, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Accent))
	})
	design.Popover(chip, open, design.PopoverOptions{Width: 280}, func() {
		myui.Column().Label("inline-citation-card-"+num).Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6), style.Padding(4)).Children(func() {
			myui.Row().BaseStyle(agentFlowHeaderRow).Style(style.Gap(6)).Children(func() {
				agentFlowSiteBadge(src.Domain, 16, p)
				myui.Text(src.Domain).Style(agentMonoAttrs, style.TextColor(p.Faint), style.Grow(1), style.MinWidth(0))
				myui.Text("["+num+"]").Style(agentCaptionAttrs, style.TextColor(p.Accent), style.NoShrink(true))
			})
			myui.Text(src.Title).Style(agentTitleAttrs, style.TextColor(p.Ink), style.SingleLine(false), style.MaxLines(2), style.MinWidth(0))
			if src.Snippet != "" {
				agentBody(src.Snippet, p.Muted, 4)
			}
			btn := design.Button("Open source", design.ButtonOptions{Tone: design.ButtonSecondary, Size: design.ControlSizeSM, TrailingIcon: "open"}, p).Label("inline-citation-open-" + num)
			btn.OnClick(func() {
				if props.OnOpen != nil {
					props.OnOpen(src)
				}
				open.Set(false)
			})
		})
	}, p)
	return chip
}

// agentFlowPen builds a path in a 16×16 design grid scaled to the painted box; flip mirrors it vertically.
type agentFlowPen struct {
	path   myui.Path
	ox, oy float32
	s      float32
	flip   bool
}

func (g *agentFlowPen) pt(x, y float32) (float32, float32) {
	if g.flip {
		y = 16 - y
	}
	return g.ox + x*g.s, g.oy + y*g.s
}

func (g *agentFlowPen) Move(x, y float32) *agentFlowPen {
	px, py := g.pt(x, y)
	g.path.MoveTo(px, py)
	return g
}

func (g *agentFlowPen) Line(x, y float32) *agentFlowPen {
	px, py := g.pt(x, y)
	g.path.LineTo(px, py)
	return g
}

func (g *agentFlowPen) Quad(cx, cy, x, y float32) *agentFlowPen {
	ax, ay := g.pt(cx, cy)
	bx, by := g.pt(x, y)
	g.path.QuadTo(ax, ay, bx, by)
	return g
}

// agentFlowGlyph draws one of flag, thumbUp, thumbDown, mic, micOff on a size×size box; filled adds a soft body tint.
func agentFlowGlyph(kind string, size float32, c style.Color, filled bool) myui.Element {
	return myui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		s := min(r.W, r.H) / 16
		pen := func() *agentFlowPen {
			g := &agentFlowPen{ox: r.X + (r.W-16*s)/2, oy: r.Y + (r.H-16*s)/2, s: s, flip: kind == "thumbDown"}
			g.path.Cap(myui.RoundCap).Join(myui.RoundJoin)
			return g
		}
		stroke := func(g *agentFlowPen, tint bool) {
			if tint {
				pt.FillPath(&g.path, c.Alpha(0.3))
			}
			pt.StrokePath(&g.path, 1.3, c)
		}
		switch kind {
		case "flag":
			pole := pen().Move(4, 14).Line(4, 2)
			stroke(pole, false)
			stroke(pen().Move(4, 3).Line(13, 3).Line(10.5, 6.2).Line(13, 9.4).Line(4, 9.4), true)
		case "mic", "micOff":
			capsule := pen().Move(6, 4).Quad(6, 1.5, 8, 1.5).Quad(10, 1.5, 10, 4).Line(10, 6.5).Quad(10, 9, 8, 9).Quad(6, 9, 6, 6.5).Line(6, 4)
			stroke(capsule, filled || kind == "micOff")
			stand := pen().Move(3.5, 7.5).Quad(3.5, 12, 8, 12).Quad(12.5, 12, 12.5, 7.5).Move(8, 12).Line(8, 14.5).Move(5.5, 14.5).Line(10.5, 14.5)
			stroke(stand, false)
			if kind == "micOff" {
				pt.StrokePath(&pen().Move(2.5, 2.5).Line(13.5, 13.5).path, 1.6, c)
			}
		default:
			thumb := pen().Move(5.5, 7).Line(8, 2.5).Quad(9.6, 2.5, 9.6, 4.2).Line(9.1, 6.4).Line(12.4, 6.4).Quad(13.9, 6.4, 13.7, 7.8).Line(13, 12.2).Quad(12.8, 13.5, 11.6, 13.5).Line(5.5, 13.5).Line(5.5, 7)
			stroke(thumb, filled)
			stroke(pen().Move(2.2, 7).Line(5.5, 7).Line(5.5, 13.5).Line(2.2, 13.5).Line(2.2, 7), filled)
		}
	})
}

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
		design.FontSans(),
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

// ---------------------------------------------------------------------------
// Plan steps & Risk levels (shared with PlanReviewCard & ToolApprovalCard)
// ---------------------------------------------------------------------------

// PlanStep is one line of the pre-execution checklist inside PlanReviewCard.
type PlanStep struct {
	Title  string
	Detail string
	State  AgentStepState
	Files  []string
}

// RiskLevel grades how dangerous a confirmed tool action is.
type RiskLevel string

const (
	RiskLow    RiskLevel = "low"
	RiskMedium RiskLevel = "medium"
	RiskHigh   RiskLevel = "high"
)

var (
	agentFlowHeaderRow = agentFullRow
	agentFlowFileChip  = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.MinWidth(0),
		style.MaxWidth(220),
		style.PaddingX(6),
		style.PaddingY(2),
		style.Radius(design.DefaultRadii.SM),
	)
	agentFlowGlyphBtn = style.Of(
		style.Width(26),
		style.Height(26),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
	agentFlowCaptionCenter = style.Of(
		style.MinWidth(26),
		style.TextAlign(style.Center),
	)
)

func agentFlowPlanRow(i int, st PlanStep, last bool, p design.Palette) {
	ink := p.Ink
	if st.State == AgentStepPending || st.State == "" {
		ink = p.Muted
	}
	agentSpineRow(st.State, last, p, func() {
		agentShimmerText(st.Title, agentLabelAttrs, ink, p.Accent, st.State == AgentStepRunning)
		if st.Detail != "" {
			agentBody(st.Detail, p.Muted, 2)
		}
		if len(st.Files) > 0 {
			myui.Row().Style(style.Wrap(true), style.Gap(4), style.Width(style.Percent(100)), style.PaddingTop(2)).Children(func() {
				for _, f := range st.Files {
					myui.Row().BaseStyle(agentFlowFileChip, style.Background(p.Hover)).Children(func() {
						design.FileIcon(f, false, false, 12, p)
						myui.Text(path.Base(f)).Style(agentMonoAttrs, style.TextColor(p.Muted), style.MinWidth(0))
					})
				}
			})
		}
	}).Label(fmt.Sprintf("plan-step-%d", i))
}

// ---------------------------------------------------------------------------
// CheckpointBar
// ---------------------------------------------------------------------------

// CheckpointScope selects what CheckpointBar restores.
type CheckpointScope string

const (
	CheckpointCode CheckpointScope = "code"
	CheckpointChat CheckpointScope = "chat"
	CheckpointBoth CheckpointScope = "both"
)

// CheckpointBarKind selects whether CheckpointBar renders a checkpoint or context-compaction divider.
type CheckpointBarKind string

const (
	CheckpointBarCheckpoint CheckpointBarKind = "checkpoint"
	CheckpointBarCompacted  CheckpointBarKind = "compacted"
)

// CheckpointBarProps configures CheckpointBar: a horizontal timeline checkpoint & context-compaction
// divider with icon, summary/saved-tokens pill, timestamp, and hover-revealed Restore action.
type CheckpointBarProps struct {
	Kind         CheckpointBarKind
	Title        string
	Summary      string
	Time         string
	RestoreLabel string
	OnRestore    func(CheckpointScope)
	// TestLabel overrides the default "checkpoint-bar" element label.
	TestLabel string
}

var (
	checkpointBarRow = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(8),
		style.PaddingY(4),
	)
	checkpointBarActions = style.Of(
		style.Direction(style.Horizontal),
		style.Gap(2),
		style.NoShrink(true),
		style.Opacity(0.4),
		style.GroupHover(style.Opacity(1)),
		style.FocusWithin(style.Opacity(1)),
	)
	checkpointBarSummaryPill = style.Of(
		style.Padding(1, 7, 1, 7),
		style.Radius(design.DefaultRadii.Full),
		style.BorderWidth(1),
		style.NoShrink(true),
	)
)

// CheckpointBar renders a horizontal timeline checkpoint or context-compaction divider with icon,
// optional summary/saved-tokens pill, timestamp, and hover-revealed Restore button.
func CheckpointBar(props CheckpointBarProps, p design.Palette) myui.Element {
	title := props.Title
	if title == "" {
		if props.Kind == CheckpointBarCompacted {
			title = "Context compacted"
		} else {
			title = "Checkpoint"
		}
	}
	if props.Time != "" {
		title += " · " + props.Time
	}
	elemLabel := props.TestLabel
	if elemLabel == "" {
		elemLabel = "checkpoint-bar"
	}
	rule := func() {
		myui.Box().Style(style.Grow(1), style.MinWidth(12), style.Height(1), style.Background(p.Line))
	}
	return myui.Row().Group().Label(elemLabel).BaseStyle(checkpointBarRow).Children(func() {
		rule()
		if props.Kind == CheckpointBarCompacted {
			design.Icon("collapse", 12, p.Faint)
		} else {
			agentFlowGlyph("flag", 12, p.Faint, false)
		}
		myui.Text(title).Style(agentCaptionAttrs, style.TextColor(p.Muted), style.NoShrink(true))
		if props.Summary != "" {
			myui.Box().BaseStyle(checkpointBarSummaryPill, style.Background(p.Side), style.BorderColor(p.Line)).Children(func() {
				myui.Text(props.Summary).Style(agentCaptionAttrs, style.TextColor(p.Faint))
			})
		}
		if props.OnRestore != nil {
			restoreLbl := props.RestoreLabel
			if restoreLbl == "" {
				restoreLbl = "Restore"
			}
			myui.Row().BaseStyle(checkpointBarActions).Children(func() {
				design.Button(restoreLbl, design.ButtonOptions{Tone: design.ButtonGhost, Size: design.ControlSizeSM, LeadingIcon: "retry"}, p).
					Label("checkpoint-bar-restore").
					OnClick(func() { props.OnRestore(CheckpointBoth) })
			})
		}
		rule()
	})
}

// ---------------------------------------------------------------------------
// BranchPicker + FeedbackBar
// ---------------------------------------------------------------------------

// BranchPickerProps configures the R2 BranchPicker "‹ 2/3 ›" response variant switch.
type BranchPickerProps struct {
	// Index is 1-based and clamped to [1, Total].
	Index  int
	Total  int
	OnPrev func()
	OnNext func()
}

// BranchPicker renders the compact response-branch pager; the arrows dim at either end.
func BranchPicker(props BranchPickerProps, p design.Palette) myui.Element {
	total := max(props.Total, 1)
	idx := min(max(props.Index, 1), total)
	arrow := func(icon, label string, enabled bool, fn func()) {
		opacity := float32(0.35)
		if enabled {
			opacity = 1
		}
		b := myui.ButtonBase().Label(label).BaseStyle(agentFlowGlyphBtn, style.Width(20), style.Height(20), style.Opacity(opacity),
			style.Hover(style.Background(p.Hover)), style.FocusVisible(style.BorderColor(p.Focus)))
		if enabled && fn != nil {
			b.OnClick(fn)
		}
		b.Children(func() { design.Icon(icon, design.IconSizeXS, p.Muted) })
	}
	return myui.Row().Label("branch-picker").Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
		arrow("previous", "branch-prev", idx > 1, props.OnPrev)
		myui.Text(fmt.Sprintf("%d/%d", idx, total)).Label("branch-position").Style(agentCaptionAttrs, agentFlowCaptionCenter, style.TextColor(p.Muted))
		arrow("next", "branch-next", idx < total, props.OnNext)
	})
}

// FeedbackChoice is the rating FeedbackBar currently shows.
type FeedbackChoice string

const (
	FeedbackNone FeedbackChoice = ""
	FeedbackUp   FeedbackChoice = "up"
	FeedbackDown FeedbackChoice = "down"
)

// FeedbackBarProps configures the R2 FeedbackBar message action row.
type FeedbackBarProps struct {
	// Selected is the caller-owned rating; clicking a thumb toggles it. Nil keeps a private signal.
	Selected *myui.Signal[FeedbackChoice]
	// Copied is an optional caller-owned flag that swaps the copy icon for a check.
	Copied  *myui.Signal[bool]
	OnUp    func()
	OnDown  func()
	OnCopy  func()
	OnRetry func()
}

// FeedbackBar renders thumbs up/down, copy and retry actions under an assistant message.
func FeedbackBar(props FeedbackBarProps, p design.Palette) myui.Element {
	sel := props.Selected
	if sel == nil {
		sel = myui.NewSignal(FeedbackNone)
	}
	btn := func(label, tip string, glyph func(), onClick func()) {
		myui.ButtonBase().Label(label).Tooltip(tip).BaseStyle(agentFlowGlyphBtn,
			style.Hover(style.Background(p.Hover)), style.FocusVisible(style.BorderColor(p.Focus)),
		).OnClick(onClick).Children(glyph)
	}
	thumb := func(kind string, choice FeedbackChoice) func() {
		on := myui.NewMemo(func() bool { return sel.Get() == choice })
		return func() {
			myui.Show(on, func() { agentFlowGlyph(kind, 14, p.Accent, true) }, func() { agentFlowGlyph(kind, 14, p.Muted, false) })
		}
	}
	rate := func(choice FeedbackChoice, cb func()) func() {
		return func() {
			next := choice
			if sel.Peek() == choice {
				next = FeedbackNone
			}
			sel.Set(next)
			if cb != nil {
				cb()
			}
		}
	}
	call := func(cb func()) func() {
		return func() {
			if cb != nil {
				cb()
			}
		}
	}
	return myui.Row().Label("feedback-bar").Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
		btn("feedback-up", "Good response", thumb("thumbUp", FeedbackUp), rate(FeedbackUp, props.OnUp))
		btn("feedback-down", "Bad response", thumb("thumbDown", FeedbackDown), rate(FeedbackDown, props.OnDown))
		btn("feedback-copy", "Copy", func() {
			if props.Copied == nil {
				design.Icon("copy", design.IconSizeSM, p.Muted)
				return
			}
			myui.Show(props.Copied, func() { design.Icon("check", design.IconSizeSM, p.Leaf) }, func() { design.Icon("copy", design.IconSizeSM, p.Muted) })
		}, call(props.OnCopy))
		btn("feedback-retry", "Retry", func() { design.Icon("retry", design.IconSizeSM, p.Muted) }, call(props.OnRetry))
	})
}

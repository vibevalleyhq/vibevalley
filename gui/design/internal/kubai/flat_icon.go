// Copyright (c) 2026 Kubai087 and the Kubai Icons contributors (MIT License)
// Copyright (c) 2026 yldm-tech (MIT License)
package kubai

import (
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
)

type motion struct {
	span  float64
	loops bool
	at    func(float64) layers
}

type scene struct {
	SVG   string
	Fx    []spec
	Ghost []string
	Moves map[string]spec
	Ms    float64
	Cuts  [][]cut
	// V is a line scene's variant and G the stroke width its geometry was drawn at.
	V string
	G float64
	// Tone is the semantic colour of the icon's corner badge, on the first scene only.
	Tone string
	motion
}

// Variant is how a line icon is drawn. Two-tone icons have no variants.
type Variant int

const (
	// Outline draws lines in one color.
	Outline Variant = iota
	// LineDuo draws the inner and key parts in the light tone, under the dark lines.
	LineDuo
	// Fill fills closed shapes and knocks out their details.
	Fill
	// SolidTint draws the dark lines over areas filled in a light tone.
	SolidTint
)

var variantNames = [...]string{"outline", "line-duo", "fill", "solid-tint"}

// RegularWidth is the stroke width a line icon is drawn at unless asked otherwise.
const RegularWidth = 2

// StrokeWidth is the stroke width a line icon is drawn at for w: any width above 0, else RegularWidth.
func StrokeWidth(w float64) float64 {
	if !(w > 0) || math.IsInf(w, 1) {
		return RegularWidth
	}
	return math.Round(w*1000) / 1000
}

// Paint is the colors an icon is drawn in, as #RRGGBB, plus optional overall Alpha (0 or 1 = opaque).
type Paint struct {
	Ink, Light, Fill, Badge string
	Alpha                   float64
}

// Icon holds a single lazy definition.
type Icon struct {
	once   sync.Once
	name   string
	scenes []scene
}

func (d *Icon) Name() string { return d.name }

// Load decodes a base64-encoded raw-deflate JSON blob into d once.
func Load(d *Icon, name, blob string) *Icon {
	d.once.Do(func() {
		d.name = name
		r := flate.NewReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(blob)))
		defer r.Close()
		if err := json.NewDecoder(r).Decode(&d.scenes); err != nil {
			panic(err)
		}
		for i := range d.scenes {
			s := &d.scenes[i]
			if s.V != "" {
				s.motion = lineMotion(s, s.V == "fill")
				continue
			}
			s.span = s.Ms
			if s.span == 0 {
				s.span = 480
				for _, p := range s.Moves {
					for k := range rest {
						s.span = max(s.span, 480+110*float64(len(array(p[k]))-1))
					}
				}
			}
		}
	})
	return d
}

// Player is owned by a single view. Shared icon definitions never retain frames.
type Player struct {
	s           *scene
	width       float64
	start       time.Time
	stopAt      float64
	on, running bool
	from        layers
}

// Running reports whether a hover animation is currently in flight.
func (p *Player) Running() bool { return p.running }

func (d *Icon) scene(v Variant, w float64) *scene {
	if d.scenes[0].V == "" {
		return &d.scenes[0]
	}
	name := variantNames[0]
	if v > 0 && int(v) < len(variantNames) {
		name = variantNames[v]
	}
	var best *scene
	for i := range d.scenes {
		if s := &d.scenes[i]; s.V == name && (best == nil || math.Abs(s.G-w) < math.Abs(best.G-w)) {
			best = s
		}
	}
	return best
}

// Set chooses the scene for variant v at stroke width w and updates hover state at now.
func (p *Player) Set(d *Icon, v Variant, w float64, on, still bool, now time.Time) {
	w = StrokeWidth(w)
	s := d.scene(v, w)
	if p.s != s {
		*p = Player{s: s}
	}
	p.width = w
	if still {
		p.running = false
		p.on = on
		p.from = nil
		return
	}
	if on == p.on {
		return
	}
	if s.at == nil {
		p.from, _ = p.pose(now)
		p.running = true
		p.start = now
	} else if on && (!s.loops || !p.running) {
		p.running = true
		p.start = now
	} else if !on && s.loops && p.running {
		elapsed := float64(now.Sub(p.start)) / float64(time.Millisecond)
		p.stopAt = math.Ceil(max(elapsed, 1)/s.span) * s.span
	}
	p.on = on
}

func (p *Player) Timing() (float64, bool) { return p.s.span, p.s.loops }

func (p *Player) pose(now time.Time) (layers, bool) {
	s := p.s
	t := max(0, float64(now.Sub(p.start))/float64(time.Millisecond))
	if s.at == nil {
		duration := s.span
		if !p.on {
			duration = 360
		}
		if !p.running {
			t = duration
		}
		p.running = t < duration
		return s.duo(t, p.from, p.on), p.running
	}
	if !p.running {
		return s.atRest(), false
	}
	if s.loops {
		if !p.on && t >= p.stopAt {
			p.running = false
		}
	} else if t >= s.span {
		p.running = false
	}
	if !p.running {
		return s.atRest(), false
	}
	return s.at(t), true
}

func (s *scene) atRest() layers {
	if !s.loops {
		return s.at(s.span)
	}
	l := layers{}
	for _, k := range s.Ghost {
		l[k] = pose{"a": 0}
	}
	return l
}

// RestSVG renders the resting pose SVG markup for caching.
func (d *Icon) RestSVG(v Variant, w float64, c Paint) []byte {
	w = StrokeWidth(w)
	s := d.scene(v, w)
	var l layers
	if s.at == nil {
		l = s.duo(360, nil, false)
	} else {
		l = s.atRest()
	}
	return []byte(s.render(l, c, w))
}

func (p *Player) Frame(now time.Time, c Paint) ([]byte, bool) {
	l, more := p.pose(now)
	return []byte(p.s.render(l, c, p.width)), more
}

var widthSlot = regexp.MustCompile(`@sw\{([^;}]+);([^}]+)\}`)

func widths(svg string, s float64) string {
	return widthSlot.ReplaceAllStringFunc(svg, func(slot string) string {
		m := widthSlot.FindStringSubmatch(slot)
		a, _ := strconv.ParseFloat(m[1], 64)
		b, _ := strconv.ParseFloat(m[2], 64)
		return num(a*s + b)
	})
}

func num(x float64) string { return strconv.FormatFloat(math.Round(x*1000)/1000, 'f', -1, 64) }

func (s *scene) render(l layers, c Paint, width float64) string {
	size, origin := 24, 12.
	if s.at == nil {
		size, origin = 16, 8
	}
	var b strings.Builder
	if c.Alpha > 0 && c.Alpha < 1 {
		fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" fill="none" opacity="%s">`, size, size, size, size, num(c.Alpha))
	} else {
		fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" fill="none">`, size, size, size, size)
	}
	svg := strings.NewReplacer("@ink", c.Ink, "@light", c.Light, "@fill", c.Fill, "@badge", c.Badge).Replace(s.SVG)
	if s.V != "" {
		svg = widths(svg, width)
	}
	var clip string
	for {
		before, after, ok := strings.Cut(svg, "@{")
		b.WriteString(before)
		if !ok {
			break
		}
		var k string
		k, svg, _ = strings.Cut(after, "}")
		v := l[k]
		if v == nil {
			continue
		}
		x, y := v.g("ox", origin), v.g("oy", origin)
		scale := v.g("s", 1)
		fmt.Fprintf(&b, ` transform="translate(%s %s) rotate(%s) scale(%s %s) translate(%s %s)"`, num(x+v["x"]), num(y+v["y"]), num(v["r"]), num(scale*v.g("sx", 1)), num(scale*v.g("sy", 1)), num(-x), num(-y))
		if a, ok := v["a"]; ok {
			fmt.Fprintf(&b, ` opacity="%s"`, num(clamp(a)))
		}
		if w, ok := v["w"]; ok {
			fmt.Fprintf(&b, ` stroke-dasharray="%s 2"`, num(clamp(w)))
			if w < .01 {
				b.WriteString(` stroke-opacity="0"`)
			}
		}
		_, cx := v["clip"]
		_, cy := v["clipY"]
		if cx || cy {
			b.WriteString(` clip-path="url(#scan)"`)
			clip = fmt.Sprintf(`<defs><clipPath id="scan"><rect x="-6" y="-6" width="%s" height="%s"/></clipPath></defs>`, num(6+v.g("clip", 30)), num(6+v.g("clipY", 30)))
		}
	}
	b.WriteString("</svg>")
	result := b.String()
	if strings.Contains(result, "@d{") {
		result = dashes(result, l)
	}
	if len(s.Cuts) > 0 {
		var defs string
		result, defs = s.clips(result, l, origin, width)
		if defs != "" {
			clip += "<defs>" + defs + "</defs>"
		}
	}
	if clip != "" {
		result = strings.Replace(result, ">", ">"+clip, 1)
	}
	if strings.Contains(result, "@[") {
		result = bend(result, l)
	}
	return result
}

// PaintFromColor builds a Paint from a MyGo style.Color, preserving its alpha channel
// and mixing light/fill tones automatically.
func PaintFromColor(c style.Color, light, fill, badge style.Color, semanticBadge bool, ic *Icon) Paint {
	r, g, b := int(c.R), int(c.G), int(c.B)
	hex := func(col style.Color) string {
		return fmt.Sprintf("#%02X%02X%02X", col.R, col.G, col.B)
	}
	mix := func(share int) string {
		m := func(v int) int { return int(math.Round(float64(v*share+255*(100-share)) / 100)) }
		return fmt.Sprintf("#%02X%02X%02X", m(r), m(g), m(b))
	}
	alpha := 1.0
	if c.A < 255 {
		alpha = float64(c.A) / 255.0
	}
	p := Paint{
		Ink:   hex(c),
		Light: mix(42),
		Fill:  mix(20),
		Badge: hex(c),
		Alpha: alpha,
	}
	if light != (style.Color{}) {
		p.Light = hex(light)
	}
	if fill != (style.Color{}) {
		p.Fill = hex(fill)
	}
	if badge != (style.Color{}) {
		p.Badge = hex(badge)
	}
	if semanticBadge && ic != nil && len(ic.scenes) > 0 && ic.scenes[0].Tone != "" {
		p.Badge = ic.scenes[0].Tone
	}
	return p
}

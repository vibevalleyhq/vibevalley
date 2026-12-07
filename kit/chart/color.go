package chart

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// RGB represents a concrete sRGB color with 8-bit channels.
type RGB struct {
	R uint8
	G uint8
	B uint8
}

// NewRGB constructs an RGB color.
func NewRGB(r, g, b uint8) RGB {
	return RGB{R: r, G: g, B: b}
}

// ToHex formats the color as `#rrggbb`.
func (c RGB) ToHex() string {
	return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
}

// RelativeLuminance returns WCAG 2.1 relative luminance in `[0.0, 1.0]`.
func (c RGB) RelativeLuminance() float64 {
	channel := func(v uint8) float64 {
		s := float64(v) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
}

// ContrastRatio returns WCAG 2.1 contrast ratio against another color (`1.0` to `21.0`).
func (c RGB) ContrastRatio(other RGB) float64 {
	l1 := c.RelativeLuminance()
	l2 := other.RelativeLuminance()
	hi, lo := l1, l2
	if l2 > l1 {
		hi, lo = l2, l1
	}
	return (hi + 0.05) / (lo + 0.05)
}

// ContrastInk picks whichever of darkInk or lightInk yields higher WCAG contrast on c.
func (c RGB) ContrastInk(darkInk, lightInk string) string {
	dark, ok := ParseRGB(darkInk)
	if !ok {
		dark = NewRGB(0x1c, 0x19, 0x17)
	}
	light, ok := ParseRGB(lightInk)
	if !ok {
		light = NewRGB(0xfc, 0xfc, 0xfb)
	}
	if c.ContrastRatio(dark) >= c.ContrastRatio(light) {
		return darkInk
	}
	return lightInk
}

// Lerp linearly interpolates between c and other for t in `[0.0, 1.0]`.
func (c RGB) Lerp(other RGB, t float64) RGB {
	t = clampFloat(t, 0.0, 1.0)
	mix := func(a, b uint8) uint8 {
		v := math.Round(float64(a) + (float64(b)-float64(a))*t)
		return uint8(clampFloat(v, 0.0, 255.0))
	}
	return NewRGB(mix(c.R, other.R), mix(c.G, other.G), mix(c.B, other.B))
}

// InterpolateRamp interpolates across an ordered multi-stop palette for t in `[0.0, 1.0]`.
func InterpolateRamp(stops []RGB, t float64) RGB {
	if len(stops) == 0 {
		return NewRGB(0x74, 0xa0, 0x46)
	}
	if len(stops) == 1 {
		return stops[0]
	}
	clamped := clampFloat(t, 0.0, 1.0)
	scaled := clamped * float64(len(stops)-1)
	idx := int(math.Floor(scaled))
	if idx > len(stops)-2 {
		idx = len(stops) - 2
	}
	localT := scaled - float64(idx)
	return stops[idx].Lerp(stops[idx+1], localT)
}

// ParseRGB parses `#rgb`, `#rrggbb`, `rgb(r, g, b)`, `rgba(r, g, b, a)`, or common SVG named colors.
func ParseRGB(input string) (RGB, bool) {
	s := strings.TrimSpace(input)
	if hex, ok := strings.CutPrefix(s, "#"); ok {
		switch len(hex) {
		case 3:
			r, okR := parseHexNibble(hex[0])
			g, okG := parseHexNibble(hex[1])
			b, okB := parseHexNibble(hex[2])
			if okR && okG && okB {
				return NewRGB(r*17, g*17, b*17), true
			}
			return RGB{}, false
		case 6:
			r, errR := strconv.ParseUint(hex[0:2], 16, 8)
			g, errG := strconv.ParseUint(hex[2:4], 16, 8)
			b, errB := strconv.ParseUint(hex[4:6], 16, 8)
			if errR == nil && errG == nil && errB == nil {
				return NewRGB(uint8(r), uint8(g), uint8(b)), true
			}
			return RGB{}, false
		default:
			return RGB{}, false
		}
	}

	lower := strings.ToLower(s)
	if inner, ok := strings.CutPrefix(lower, "rgb("); ok {
		if inner, ok = strings.CutSuffix(inner, ")"); ok {
			parts := strings.Split(inner, ",")
			if len(parts) == 3 {
				r, errR := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 8)
				g, errG := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 8)
				b, errB := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 8)
				if errR == nil && errG == nil && errB == nil {
					return NewRGB(uint8(r), uint8(g), uint8(b)), true
				}
			}
			return RGB{}, false
		}
	}

	if inner, ok := strings.CutPrefix(lower, "rgba("); ok {
		if inner, ok = strings.CutSuffix(inner, ")"); ok {
			parts := strings.Split(inner, ",")
			if len(parts) == 4 {
				r, errR := strconv.ParseUint(strings.TrimSpace(parts[0]), 10, 8)
				g, errG := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 8)
				b, errB := strconv.ParseUint(strings.TrimSpace(parts[2]), 10, 8)
				a, errA := strconv.ParseFloat(strings.TrimSpace(parts[3]), 64)
				if errR == nil && errG == nil && errB == nil && errA == nil && isFinite(a) && a >= 0.0 && a <= 1.0 {
					return NewRGB(uint8(r), uint8(g), uint8(b)), true
				}
			}
			return RGB{}, false
		}
	}

	return namedColorRGB(lower)
}

// ValidateColor validates a user-supplied color string against a strict safe SVG color subset.
// Rejects CSS variables, `url(...)`, `color-mix(...)`, quotes, semicolons, and script payloads.
func ValidateColor(field, value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return errInvalidColor(field, value, "color cannot be empty")
	}
	if len(trimmed) > 64 {
		return errInvalidColor(field, value, "color exceeds maximum length of 64 characters")
	}
	if _, ok := ParseRGB(trimmed); ok {
		return nil
	}
	return errInvalidColor(field, value, "expected #rgb, #rrggbb, rgb(r,g,b), rgba(r,g,b,a), or a standard SVG color name")
}

// CanonicalHex canonicalizes a validated color into `#rrggbb`.
func CanonicalHex(value string) (string, bool) {
	rgb, ok := ParseRGB(value)
	if !ok {
		return "", false
	}
	return rgb.ToHex(), true
}

func parseHexNibble(b byte) (uint8, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

func namedColorRGB(name string) (RGB, bool) {
	switch name {
	case "black":
		return NewRGB(0x00, 0x00, 0x00), true
	case "white":
		return NewRGB(0xff, 0xff, 0xff), true
	case "red":
		return NewRGB(0xff, 0x00, 0x00), true
	case "green":
		return NewRGB(0x00, 0x80, 0x00), true
	case "blue":
		return NewRGB(0x00, 0x00, 0xff), true
	case "yellow":
		return NewRGB(0xff, 0xff, 0x00), true
	case "orange":
		return NewRGB(0xff, 0xa5, 0x00), true
	case "purple":
		return NewRGB(0x80, 0x00, 0x80), true
	case "pink":
		return NewRGB(0xff, 0xc0, 0xcb), true
	case "cyan", "aqua":
		return NewRGB(0x00, 0xff, 0xff), true
	case "magenta", "fuchsia":
		return NewRGB(0xff, 0x00, 0xff), true
	case "gray", "grey":
		return NewRGB(0x80, 0x80, 0x80), true
	case "darkgray", "darkgrey":
		return NewRGB(0xa9, 0xa9, 0xa9), true
	case "lightgray", "lightgrey":
		return NewRGB(0xd3, 0xd3, 0xd3), true
	case "silver":
		return NewRGB(0xc0, 0xc0, 0xc0), true
	case "maroon":
		return NewRGB(0x80, 0x00, 0x00), true
	case "olive":
		return NewRGB(0x80, 0x80, 0x00), true
	case "lime":
		return NewRGB(0x00, 0xff, 0x00), true
	case "teal":
		return NewRGB(0x00, 0x80, 0x80), true
	case "navy":
		return NewRGB(0x00, 0x00, 0x80), true
	case "indigo":
		return NewRGB(0x4b, 0x00, 0x82), true
	case "violet":
		return NewRGB(0xee, 0x82, 0xee), true
	case "gold":
		return NewRGB(0xff, 0xd7, 0x00), true
	case "coral":
		return NewRGB(0xff, 0x7f, 0x50), true
	case "crimson":
		return NewRGB(0xdc, 0x14, 0x3c), true
	case "tomato":
		return NewRGB(0xff, 0x63, 0x47), true
	case "salmon":
		return NewRGB(0xfa, 0x80, 0x72), true
	case "brown":
		return NewRGB(0xa5, 0x2a, 0x2a), true
	case "chocolate":
		return NewRGB(0xd2, 0x69, 0x1e), true
	case "sienna":
		return NewRGB(0xa0, 0x52, 0x2d), true
	case "tan":
		return NewRGB(0xd2, 0xb4, 0x8c), true
	case "wheat":
		return NewRGB(0xf5, 0xde, 0xb3), true
	case "beige":
		return NewRGB(0xf5, 0xf5, 0xdc), true
	case "ivory":
		return NewRGB(0xff, 0xff, 0xf0), true
	case "khaki":
		return NewRGB(0xf0, 0xe6, 0x8c), true
	case "steelblue":
		return NewRGB(0x46, 0x82, 0xb4), true
	case "royalblue":
		return NewRGB(0x41, 0x69, 0xe1), true
	case "dodgerblue":
		return NewRGB(0x1e, 0x90, 0xff), true
	case "skyblue":
		return NewRGB(0x87, 0xce, 0xeb), true
	case "slateblue":
		return NewRGB(0x6a, 0x5a, 0xcd), true
	case "slategray", "slategrey":
		return NewRGB(0x70, 0x80, 0x90), true
	case "forestgreen":
		return NewRGB(0x22, 0x8b, 0x22), true
	case "seagreen":
		return NewRGB(0x2e, 0x8b, 0x57), true
	case "mediumseagreen":
		return NewRGB(0x3c, 0xb3, 0x71), true
	case "darkgreen":
		return NewRGB(0x00, 0x64, 0x00), true
	case "darkblue":
		return NewRGB(0x00, 0x00, 0x8b), true
	case "darkred":
		return NewRGB(0x8b, 0x00, 0x00), true
	case "darkorange":
		return NewRGB(0xff, 0x8c, 0x00), true
	case "turquoise":
		return NewRGB(0x40, 0xe0, 0xd0), true
	case "plum":
		return NewRGB(0xdd, 0xa0, 0xdd), true
	case "orchid":
		return NewRGB(0xda, 0x70, 0xd6), true
	case "amber":
		return NewRGB(0xff, 0xbf, 0x00), true
	default:
		return RGB{}, false
	}
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

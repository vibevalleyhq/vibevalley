package components_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type tokensFile struct {
	Semantic struct {
		Light map[string]json.RawMessage `json:"light"`
		Dark  map[string]json.RawMessage `json:"dark"`
	} `json:"semantic"`
	Geometry struct {
		Radius        map[string]float32    `json:"radius"`
		ControlHeight map[string]float32    `json:"controlHeight"`
		FontFamily    map[string]string     `json:"fontFamily"`
		FontSize      map[string][2]float32 `json:"fontSize"`
	} `json:"geometry"`
	Motion struct {
		Duration map[string]int        `json:"duration"`
		Ease     map[string][4]float32 `json:"ease"`
	} `json:"motion"`
}

func parseHexColor(t *testing.T, raw json.RawMessage) style.Color {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("unmarshal color %s: %v", string(raw), err)
	}
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	switch len(s) {
	case 6:
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			t.Fatalf("parse rgb %q: %v", s, err)
		}
		return style.RGB(uint8((v>>16)&0xff), uint8((v>>8)&0xff), uint8(v&0xff))
	case 8:
		v, err := strconv.ParseUint(s, 16, 32)
		if err != nil {
			t.Fatalf("parse rgba %q: %v", s, err)
		}
		return style.RGBA(uint8((v>>24)&0xff), uint8((v>>16)&0xff), uint8((v>>8)&0xff), float32(uint8(v&0xff))/255.0)
	default:
		t.Fatalf("unsupported hex color %q", s)
		return style.Color{}
	}
}

func assertColorEqual(t *testing.T, name string, got, want style.Color) {
	t.Helper()
	if got.R != want.R || got.G != want.G || got.B != want.B || got.A != want.A {
		t.Errorf("%s mismatch: got RGBA(%d,%d,%d,%d), want RGBA(%d,%d,%d,%d)",
			name, got.R, got.G, got.B, got.A, want.R, want.G, want.B, want.A)
	}
}

func TestTokensJSONParity(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "design", "tokens.json"))
	if err != nil {
		t.Fatalf("read design/tokens.json: %v", err)
	}
	var tf tokensFile
	if err := json.Unmarshal(raw, &tf); err != nil {
		t.Fatalf("unmarshal design/tokens.json: %v", err)
	}

	// Geometry: Radii
	for k, got := range map[string]float32{
		"xs":   components.DefaultRadii.XS,
		"sm":   components.DefaultRadii.SM,
		"md":   components.DefaultRadii.MD,
		"lg":   components.DefaultRadii.LG,
		"xl":   components.DefaultRadii.XL,
		"full": components.DefaultRadii.Full,
	} {
		if want := tf.Geometry.Radius[k]; got != want {
			t.Errorf("DefaultRadii.%s = %v, tokens.json = %v", k, got, want)
		}
	}

	// Geometry: ControlHeights
	for k, got := range map[string]float32{
		"compact": components.DefaultControlHeights.Compact,
		"control": components.DefaultControlHeights.Control,
		"input":   components.DefaultControlHeights.Input,
	} {
		if want := tf.Geometry.ControlHeight[k]; got != want {
			t.Errorf("DefaultControlHeights.%s = %v, tokens.json = %v", k, got, want)
		}
	}

	// Geometry: FontFamily (no PingFang SC)
	if strings.Contains(tf.Geometry.FontFamily["sans"], "PingFang SC") {
		t.Errorf("design/tokens.json fontFamily.sans must not contain PingFang SC")
	}
	if components.DefaultTypography.Sans != tf.Geometry.FontFamily["sans"] {
		t.Errorf("Typography.Sans mismatch: got %q, want %q", components.DefaultTypography.Sans, tf.Geometry.FontFamily["sans"])
	}
	if components.DefaultTypography.Mono != tf.Geometry.FontFamily["mono"] {
		t.Errorf("Typography.Mono mismatch: got %q, want %q", components.DefaultTypography.Mono, tf.Geometry.FontFamily["mono"])
	}
	if components.DefaultTypography.TerminalMono != tf.Geometry.FontFamily["terminalMono"] {
		t.Errorf("Typography.TerminalMono mismatch: got %q, want %q", components.DefaultTypography.TerminalMono, tf.Geometry.FontFamily["terminalMono"])
	}

	// Geometry: FontSize
	for k, got := range map[string]components.TextScale{
		"2xs":  components.DefaultTypography.Size2XS,
		"xs":   components.DefaultTypography.SizeXS,
		"sm":   components.DefaultTypography.SizeSM,
		"base": components.DefaultTypography.SizeBase,
		"lg":   components.DefaultTypography.SizeLG,
		"xl":   components.DefaultTypography.SizeXL,
		"2xl":  components.DefaultTypography.Size2XL,
		"3xl":  components.DefaultTypography.Size3XL,
	} {
		want := tf.Geometry.FontSize[k]
		if got.Size != want[0] || math.Abs(float64(got.LineHeight-want[1])) > 1e-4 {
			t.Errorf("Typography.%s = %+v, tokens.json = %+v", k, got, want)
		}
	}

	// Motion
	if components.DefaultMotion.Fast != time.Duration(tf.Motion.Duration["fast"])*time.Millisecond ||
		components.DefaultMotion.Normal != time.Duration(tf.Motion.Duration["normal"])*time.Millisecond ||
		components.DefaultMotion.Slow != time.Duration(tf.Motion.Duration["slow"])*time.Millisecond {
		t.Errorf("DefaultMotion durations mismatch with tokens.json")
	}
	if components.DefaultMotion.Out != components.MotionCurve(tf.Motion.Ease["out"]) ||
		components.DefaultMotion.In != components.MotionCurve(tf.Motion.Ease["in"]) ||
		components.DefaultMotion.InOut != components.MotionCurve(tf.Motion.Ease["in-out"]) ||
		components.DefaultMotion.Spring != components.MotionCurve(tf.Motion.Ease["spring"]) {
		t.Errorf("DefaultMotion curves mismatch with tokens.json")
	}

	checkPalette := func(mode string, m map[string]json.RawMessage, p components.Palette) {
		pairs := map[string]style.Color{
			"rail":               p.Rail,
			"on-rail":            p.OnRail,
			"rail-active":        p.RailActive,
			"side":               p.Side,
			"well":               p.Well,
			"track":              p.Track,
			"page":               p.Page,
			"card":               p.Card,
			"elevated":           p.Elevated,
			"hover":              p.Hover,
			"selected":           p.Selected,
			"scrim":              p.Scrim,
			"code-bg":            p.CodeBg,
			"code-ink":           p.CodeInk,
			"inline-code":        p.InlineCode,
			"line":               p.Line,
			"line-strong":        p.LineStrong,
			"focus":              p.Focus,
			"ink":                p.Ink,
			"muted":              p.Muted,
			"faint":              p.Faint,
			"bark":               p.Bark,
			"bark-dark":          p.BarkDark,
			"paper-cream":        p.PaperCream,
			"accent":             p.Accent,
			"accent-hover":       p.AccentHover,
			"on-accent":          p.OnAccent,
			"leaf":               p.Leaf,
			"wheat":              p.Wheat,
			"berry":              p.Berry,
			"water":              p.Water,
			"link":               p.Link,
			"idle":               p.Idle,
			"toggle-off":         p.ToggleOff,
			"ok-soft":            p.OkSoft,
			"ok-ink":             p.OkInk,
			"bad-soft":           p.BadSoft,
			"warn-soft":          p.WarnSoft,
			"warn-ink":           p.WarnInk,
			"info-soft":          p.InfoSoft,
			"info-ink":           p.InfoInk,
			"violet-soft":        p.VioletSoft,
			"violet-ink":         p.VioletInk,
			"overlay-bg":         p.OverlayBg,
			"overlay-ink":        p.OverlayInk,
			"tag-neutral-bg":     p.TagNeutralBg,
			"tag-neutral-border": p.TagNeutralBorder,
			"float":              p.Float,
			"raise":              p.Raise,
			"shell-border":       p.ShellBorder,
			"added-bg":           p.AddedBg,
			"removed-bg":         p.RemovedBg,
			"match-bg":           p.MatchBg,
		}
		for key, got := range pairs {
			rawVal, ok := m[key]
			if !ok {
				t.Errorf("%s.%s missing from design/tokens.json", mode, key)
				continue
			}
			assertColorEqual(t, mode+"."+key, got, parseHexColor(t, rawVal))
		}
		var peers []json.RawMessage
		if err := json.Unmarshal(m["peer-palette"], &peers); err != nil || len(peers) != len(p.PeerPalette) {
			t.Fatalf("%s.peer-palette invalid: err=%v len=%d", mode, err, len(peers))
		}
		for i, rawPeer := range peers {
			assertColorEqual(t, mode+".peer-palette", p.PeerPalette[i], parseHexColor(t, rawPeer))
		}
	}

	checkPalette("light", tf.Semantic.Light, components.LightPalette)
	checkPalette("dark", tf.Semantic.Dark, components.DarkPalette)
}

func relativeLuminance(c style.Color) float64 {
	ch := func(b uint8) float64 {
		s := float64(b) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func wcagContrast(fg, bg style.Color) float64 {
	l1 := relativeLuminance(fg)
	l2 := relativeLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestPaletteWCAGContrast(t *testing.T) {
	// UI graphic contrast >= 3.0:1 (ToggleSwitch thumb vs off/on tracks in both light and dark).
	uiChecks := []struct {
		name string
		fg   style.Color
		bg   style.Color
		min  float64
	}{
		{"light toggle thumb on off-track", components.LightPalette.OnAccent, components.LightPalette.ToggleOff, 3.0},
		{"light toggle thumb on on-track", components.LightPalette.OnAccent, components.LightPalette.Accent, 3.0},
		{"dark toggle thumb on off-track", components.DarkPalette.OnAccent, components.DarkPalette.ToggleOff, 3.0},
		{"dark toggle thumb on on-track", components.DarkPalette.OnAccent, components.DarkPalette.Accent, 3.0},
		{"light keyframe WarnInk on Page", components.LightPalette.WarnInk, components.LightPalette.Page, 4.5},
		{"light board OkInk on Page", components.LightPalette.OkInk, components.LightPalette.Page, 4.5},
		{"light Muted on Page", components.LightPalette.Muted, components.LightPalette.Page, 4.5},
		{"light Muted on white QR box", components.LightPalette.Muted, style.RGB(255, 255, 255), 4.5},
		{"dark Ink on Elevated", components.DarkPalette.Ink, components.DarkPalette.Elevated, 4.5},
		{"dark Muted on Page", components.DarkPalette.Muted, components.DarkPalette.Page, 4.5},
	}
	for _, tc := range uiChecks {
		got := wcagContrast(tc.fg, tc.bg)
		if got < tc.min {
			t.Errorf("%s contrast = %.2f:1, want >= %.1f:1", tc.name, got, tc.min)
		}
	}
}

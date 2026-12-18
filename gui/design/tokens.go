package design

import (
	"os"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/locales"
)

// SemanticTone names a semantic color token aligned with design/tokens.json.
type SemanticTone string

const (
	TonePage        SemanticTone = "page"
	ToneSide        SemanticTone = "side"
	ToneElevated    SemanticTone = "elevated"
	ToneInk         SemanticTone = "ink"
	ToneMuted       SemanticTone = "muted"
	ToneFaint       SemanticTone = "faint"
	ToneLine        SemanticTone = "line"
	ToneLineStrong  SemanticTone = "line-strong"
	ToneHover       SemanticTone = "hover"
	ToneSelected    SemanticTone = "selected"
	ToneFocus       SemanticTone = "focus"
	ToneAccent      SemanticTone = "accent"
	ToneAccentHover SemanticTone = "accent-hover"
	ToneLeaf        SemanticTone = "leaf"
	ToneWheat       SemanticTone = "wheat"
	ToneBerry       SemanticTone = "berry"
	ToneWater       SemanticTone = "water"
	ToneLink        SemanticTone = "link"
	ToneBark        SemanticTone = "bark"
	ToneOkSoft      SemanticTone = "ok-soft"
	ToneOkInk       SemanticTone = "ok-ink"
	ToneBadSoft     SemanticTone = "bad-soft"
	ToneWarnSoft    SemanticTone = "warn-soft"
	ToneWarnInk     SemanticTone = "warn-ink"
	ToneScrim       SemanticTone = "scrim"
	ToneRail        SemanticTone = "rail"
	ToneOnRail      SemanticTone = "on-rail"
	ToneIdle        SemanticTone = "idle"
	ToneCodeBg      SemanticTone = "code-bg"
	ToneCodeInk     SemanticTone = "code-ink"
	ToneFloat       SemanticTone = "float"
	ToneRaise       SemanticTone = "raise"
)

// TagTone names a semantic status badge / pill tone.
type TagTone string

const (
	TagToneOk      TagTone = "ok"
	TagToneBad     TagTone = "bad"
	TagToneWait    TagTone = "wait"
	TagToneInfo    TagTone = "info"
	TagToneNeutral TagTone = "neutral"
)

// MotionTier represents VibeValley's 3-tier motion cadence.
type MotionTier uint8

const (
	MotionFast MotionTier = iota
	MotionNormal
	MotionSlow
)

// MotionCurve defines a cubic-bezier easing control quadruple (x1, y1, x2, y2).
type MotionCurve [4]float32

// MotionTokens stores durations and easing curves aligned with design/tokens.json.
type MotionTokens struct {
	Fast   time.Duration
	Normal time.Duration
	Slow   time.Duration
	Out    MotionCurve
	In     MotionCurve
	InOut  MotionCurve
	Spring MotionCurve
}

// DefaultMotion holds VibeValley's canonical motion tokens.
var DefaultMotion = MotionTokens{
	Fast:   120 * time.Millisecond,
	Normal: 180 * time.Millisecond,
	Slow:   280 * time.Millisecond,
	Out:    MotionCurve{0.2, 0.0, 0.0, 1.0},
	In:     MotionCurve{0.4, 0.0, 1.0, 1.0},
	InOut:  MotionCurve{0.4, 0.0, 0.2, 1.0},
	Spring: MotionCurve{0.34, 1.4, 0.64, 1.0},
}

var motionOverride atomic.Int32 // 0 = follow system/environment, 1 = force disabled, 2 = force enabled
var systemReduceMotion atomic.Bool

// SetSystemReduceMotion forwards the desktop preference to custom animations.
func SetSystemReduceMotion(reduce bool) {
	systemReduceMotion.Store(reduce)
}

// MotionDisabled reports whether custom animations are suppressed.
func MotionDisabled() bool {
	switch motionOverride.Load() {
	case 1:
		return true
	case 2:
		return false
	default:
		v := os.Getenv("VIBEVALLEY_NO_ANIMATION")
		return systemReduceMotion.Load() || v == "1" || v == "true"
	}
}

// SetMotionDisabled overrides animation suppression for tests or user settings.
func SetMotionDisabled(disabled bool) {
	if disabled {
		motionOverride.Store(1)
	} else {
		motionOverride.Store(2)
	}
}

// ResetMotionOverride restores the current system and environment defaults.
func ResetMotionOverride() {
	motionOverride.Store(0)
}

// Duration returns the effective animation duration for a tier (0 when motion is disabled).
func (m MotionTokens) Duration(tier MotionTier) time.Duration {
	if MotionDisabled() {
		return 0
	}
	switch tier {
	case MotionFast:
		return m.Fast
	case MotionSlow:
		return m.Slow
	default:
		return m.Normal
	}
}

// Animation builds a mygo/ui Animation from the given motion tier and cubic-bezier curve.
// When MotionDisabled() is true, Duration is 0 so transitions settle immediately.
func (m MotionTokens) Animation(tier MotionTier, curve MotionCurve) myui.Animation {
	d := m.Duration(tier)
	if d <= 0 {
		return myui.Animation{}
	}
	return myui.Animation{
		Duration: d,
		Ease:     myui.CubicBezier(curve[0], curve[1], curve[2], curve[3]),
	}
}

// Transition builds a mygo/ui style transition attribute honoring MotionDisabled().
// When motion is disabled, it returns myui.Animate(nil) for instant 0ms state changes.
func (m MotionTokens) Transition(tier MotionTier, curve MotionCurve, configure func(*myui.Transition)) style.Attr {
	if MotionDisabled() {
		return myui.Animate(nil)
	}
	tr := &myui.Transition{
		Animation: m.Animation(tier, curve),
	}
	if configure != nil {
		configure(tr)
	}
	return myui.Animate(tr)
}

// RadiusTokens holds corner radii in DIPs aligned with design/tokens.json.
type RadiusTokens struct {
	XS   float32
	SM   float32
	MD   float32
	LG   float32
	XL   float32
	Full float32
}

// ControlHeightTokens holds standard interactive control heights in DIPs.
type ControlHeightTokens struct {
	Compact float32
	Control float32
	Input   float32
}

// TextScale represents one typography step (font size in DIPs and line height multiplier).
type TextScale struct {
	Size       float32
	LineHeight float32
}

// TypographyTokens holds VibeValley's cross-platform font stacks and scale.
type TypographyTokens struct {
	Sans         string
	Mono         string
	TerminalMono string
	Size2XS      TextScale
	SizeXS       TextScale
	SizeSM       TextScale
	SizeBase     TextScale
	SizeLG       TextScale
	SizeXL       TextScale
	Size2XL      TextScale
	Size3XL      TextScale
}

// DefaultRadii matches design/tokens.json geometry.radius.
var DefaultRadii = RadiusTokens{
	XS:   3,
	SM:   4,
	MD:   6,
	LG:   8,
	XL:   12,
	Full: 999,
}

// DefaultControlHeights matches design/tokens.json geometry.controlHeight.
var DefaultControlHeights = ControlHeightTokens{
	Compact: 24,
	Control: 28,
	Input:   32,
}

// Semantic font weights for desktop UI typography.
// Under macOS CoreText font smoothing, Regular (400) is the default for body, nav,
// buttons, tags, and form labels; Medium (500) is for headings, primary CTAs, and
// active emphasis; reserve Semibold (600) strictly for XL+ page titles and large KPIs.
const (
	FontWeightRegular  = 400
	FontWeightMedium   = 500
	FontWeightSemibold = 600
)

// DefaultTypography provides cross-platform CJK-safe font fallback stacks and scales.
// Leading with system-ui without an explicit PingFang SC entry lets macOS CoreText
// cascade natively to the lighter optical .PingFangUITextSC UI face (instead of the
// ~10-11% heavier print PingFangSC-Medium/Semibold face), while Windows and Linux
// fall back cleanly to Microsoft YaHei / Noto Sans CJK SC.
var DefaultTypography = TypographyTokens{
	Sans:         "system-ui, -apple-system, Microsoft YaHei, Noto Sans CJK SC, sans-serif",
	Mono:         "Menlo, Consolas, JetBrains Mono, ui-monospace, SFMono-Regular, monospace",
	TerminalMono: "Maple Mono NF CN, Menlo, Consolas, ui-monospace, monospace",
	Size2XS:      TextScale{Size: 11, LineHeight: 1.2727},
	SizeXS:       TextScale{Size: 12, LineHeight: 1.3333},
	SizeSM:       TextScale{Size: 13, LineHeight: 1.5385},
	SizeBase:     TextScale{Size: 14, LineHeight: 1.5714},
	SizeLG:       TextScale{Size: 16, LineHeight: 1.5},
	SizeXL:       TextScale{Size: 20, LineHeight: 1.4},
	Size2XL:      TextScale{Size: 24, LineHeight: 1.3333},
	Size3XL:      TextScale{Size: 30, LineHeight: 1.2},
}

// TextStyle builds a standard sans typography style attribute slice from a TextScale,
// semantic weight (FontWeightRegular/FontWeightMedium/FontWeightSemibold), and color.
func TextStyle(scale TextScale, weight int, color style.Color) []style.Attr {
	if weight <= 0 {
		weight = FontWeightRegular
	}
	attrs := []style.Attr{
		style.Font(DefaultTypography.Sans),
		style.FontSize(scale.Size),
		style.FontWeight(style.Weight(weight)),
		style.TextColor(color),
	}
	if scale.LineHeight > 0 {
		attrs = append(attrs, style.LineHeight(scale.LineHeight))
	}
	return attrs
}

// TabularTextStyle builds a sans typography style attribute slice with tabular numerals ("tnum")
// for aligned KPIs, counts, progress readouts, and timestamps.
func TabularTextStyle(scale TextScale, weight int, color style.Color) []style.Attr {
	attrs := TextStyle(scale, weight, color)
	return append(attrs, style.FontFeatures("tnum"))
}

// TerminalPalette holds foreground, background, cursor, selection, and 16 ANSI colors.
type TerminalPalette struct {
	Foreground style.Color
	Background style.Color
	Cursor     style.Color
	Selection  style.Color
	ANSI       [16]style.Color
}

// ThemePaper is VibeValley's canonical warm-paper design system theme identifier.
const ThemePaper = "paper"

// Palette holds all resolved semantic colors for a single appearance mode (light or dark).
type Palette struct {
	Name             string
	Dark             bool
	Epoch            uint64
	Rail             style.Color
	OnRail           style.Color
	RailActive       style.Color
	Side             style.Color
	Well             style.Color
	Track            style.Color
	Page             style.Color
	Card             style.Color
	Elevated         style.Color
	Hover            style.Color
	Selected         style.Color
	Scrim            style.Color
	CodeBg           style.Color
	CodeInk          style.Color
	InlineCode       style.Color
	Line             style.Color
	LineStrong       style.Color
	Focus            style.Color
	Ink              style.Color
	Muted            style.Color
	Faint            style.Color
	Bark             style.Color
	BarkDark         style.Color
	PaperCream       style.Color
	Accent           style.Color
	AccentHover      style.Color
	OnAccent         style.Color
	Leaf             style.Color
	Wheat            style.Color
	Berry            style.Color
	Water            style.Color
	Link             style.Color
	Idle             style.Color
	ToggleOff        style.Color
	OkSoft           style.Color
	OkInk            style.Color
	BadSoft          style.Color
	WarnSoft         style.Color
	WarnInk          style.Color
	InfoSoft         style.Color
	InfoInk          style.Color
	VioletSoft       style.Color
	VioletInk        style.Color
	OverlayBg        style.Color
	OverlayInk       style.Color
	TagNeutralBg     style.Color
	TagNeutralBorder style.Color
	Float            style.Color
	Raise            style.Color
	ShellBorder      style.Color
	AddedBg          style.Color
	RemovedBg        style.Color
	MatchBg          style.Color
	PeerPalette      [4]style.Color
	Syntax           [16]style.Color
	Terminal         TerminalPalette
}

func hexRGBA(hex uint32, alpha uint8) style.Color {
	r := uint8((hex >> 16) & 0xff)
	g := uint8((hex >> 8) & 0xff)
	b := uint8(hex & 0xff)
	return style.RGBA(r, g, b, float32(alpha)/255.0)
}

func hexRGB(hex uint32) style.Color {
	return style.RGB(uint8((hex>>16)&0xff), uint8((hex>>8)&0xff), uint8(hex&0xff))
}

// LightPalette is VibeValley's canonical `paper` warm-paper light palette synchronized with design/tokens.json & theme.json.
var LightPalette = Palette{
	Name:             ThemePaper,
	Dark:             false,
	Epoch:            1,
	Rail:             hexRGB(0xefeeeb),
	OnRail:           hexRGB(0x1c1917),
	RailActive:       hexRGBA(0x1c1917, 0x17),
	Side:             hexRGB(0xf6f5f3),
	Well:             hexRGB(0xf6f5f3),
	Track:            hexRGB(0xf6f5f3),
	Page:             hexRGB(0xfcfcfb),
	Card:             hexRGB(0xfcfcfb),
	Elevated:         hexRGB(0xfcfcfb),
	Hover:            hexRGBA(0x1c1917, 0x0a),
	Selected:         hexRGBA(0x1c1917, 0x11),
	Scrim:            hexRGBA(0x1c1917, 0x40),
	CodeBg:           hexRGB(0xf3f1ee),
	CodeInk:          hexRGB(0x1c1917),
	InlineCode:       hexRGB(0xf3f1ee),
	Line:             hexRGBA(0x1c1917, 0x14),
	LineStrong:       hexRGBA(0x1c1917, 0x24),
	Focus:            hexRGB(0x779174),
	Ink:              hexRGB(0x1c1917),
	Muted:            hexRGB(0x5e5852),
	Faint:            hexRGB(0x716a64),
	Bark:             hexRGB(0x5e5852),
	BarkDark:         hexRGB(0x2f1f13),
	PaperCream:       hexRGB(0xfffaf0),
	Accent:           hexRGB(0x587255),
	AccentHover:      hexRGB(0x4a6248),
	OnAccent:         hexRGB(0xfcfcfb),
	Leaf:             hexRGB(0x6a8567),
	Wheat:            hexRGB(0xe5a93c),
	Berry:            hexRGB(0xa83a2c),
	Water:            hexRGB(0x2c6aa3),
	Link:             hexRGB(0x1c1917),
	Idle:             hexRGB(0xaca59e),
	ToggleOff:        hexRGB(0x7d7871),
	OkSoft:           hexRGB(0xedf1ec),
	OkInk:            hexRGB(0x455e43),
	BadSoft:          hexRGB(0xf8e4e0),
	WarnSoft:         hexRGB(0xfbf0d9),
	WarnInk:          hexRGB(0x94531f),
	InfoSoft:         hexRGBA(0x2c6aa3, 0x24),
	InfoInk:          hexRGB(0x2c6aa3),
	VioletSoft:       hexRGB(0xefe9f7),
	VioletInk:        hexRGB(0x6e3ca6),
	OverlayBg:        hexRGBA(0x1c1917, 0xd9),
	OverlayInk:       hexRGB(0xfcfcfb),
	TagNeutralBg:     hexRGBA(0x1c1917, 0x0a),
	TagNeutralBorder: hexRGBA(0x1c1917, 0x14),
	Float:            hexRGBA(0x1c1917, 0x24),
	Raise:            hexRGBA(0x1c1917, 0x14),
	ShellBorder:      hexRGB(0xe6e4e0),
	AddedBg:          hexRGB(0xedf1ec),
	RemovedBg:        hexRGB(0xf8e4e0),
	MatchBg:          hexRGB(0xfbf0d9),
	PeerPalette: [4]style.Color{
		hexRGB(0x587255), hexRGB(0x2c6aa3), hexRGB(0x94531f), hexRGB(0x7e42b8),
	},
	Syntax: [16]style.Color{
		hexRGB(0xa83a2c), hexRGB(0x7e42b8), hexRGB(0x94531f), hexRGB(0x1c1917),
		hexRGB(0x2c6aa3), hexRGB(0x2c6aa3), hexRGB(0x3f7329), hexRGB(0x2c6aa3),
		hexRGB(0x716a64), hexRGB(0x1c1917), hexRGB(0x5e5852), hexRGB(0x94531f),
		hexRGB(0x3f7329), hexRGB(0x2c6aa3), hexRGB(0x7e42b8), hexRGB(0x1f7a72),
	},
	Terminal: TerminalPalette{
		Foreground: hexRGB(0x1c1917),
		Background: hexRGB(0xfcfcfb),
		Cursor:     hexRGB(0x1c1917),
		Selection:  hexRGB(0xd6e4f2),
		ANSI: [16]style.Color{
			hexRGB(0x1c1917), hexRGB(0xa83a2c), hexRGB(0x3f7329), hexRGB(0xb45d0e),
			hexRGB(0x2c6aa3), hexRGB(0x7e42b8), hexRGB(0x1f7a72), hexRGB(0x5e5852),
			hexRGB(0x716a64), hexRGB(0xc74d3d), hexRGB(0x538c38), hexRGB(0xcf741c),
			hexRGB(0x3b80bf), hexRGB(0x9658d1), hexRGB(0x28948a), hexRGB(0xa9a49e),
		},
	},
}

// DarkPalette is VibeValley's canonical `paper` warm-charcoal dark palette synchronized with design/tokens.json & theme.json.
var DarkPalette = Palette{
	Name:             ThemePaper,
	Dark:             true,
	Epoch:            2,
	Rail:             hexRGB(0x11100f),
	OnRail:           hexRGB(0xecebe8),
	RailActive:       hexRGBA(0xecebe8, 0x1f),
	Side:             hexRGB(0x151412),
	Well:             hexRGB(0x151412),
	Track:            hexRGB(0x151412),
	Page:             hexRGB(0x191816),
	Card:             hexRGB(0x22201d),
	Elevated:         hexRGB(0x22201d),
	Hover:            hexRGBA(0xecebe8, 0x14),
	Selected:         hexRGBA(0xecebe8, 0x20),
	Scrim:            hexRGBA(0x000000, 0x80),
	CodeBg:           hexRGB(0x0e0d0c),
	CodeInk:          hexRGB(0xe7e5e2),
	InlineCode:       hexRGB(0x262421),
	Line:             hexRGBA(0xecebe8, 0x1f),
	LineStrong:       hexRGBA(0xecebe8, 0x33),
	Focus:            hexRGB(0x9bb597),
	Ink:              hexRGB(0xecebe8),
	Muted:            hexRGB(0xb0aba4),
	Faint:            hexRGB(0x928c85),
	Bark:             hexRGB(0xb0aba4),
	BarkDark:         hexRGB(0x2f1f13),
	PaperCream:       hexRGB(0xfffaf0),
	Accent:           hexRGB(0x8ba687),
	AccentHover:      hexRGB(0x9bb597),
	OnAccent:         hexRGB(0x191816),
	Leaf:             hexRGB(0x8fa98b),
	Wheat:            hexRGB(0xe5a93c),
	Berry:            hexRGB(0xe88272),
	Water:            hexRGB(0x6aa6dc),
	Link:             hexRGB(0xecebe8),
	Idle:             hexRGB(0x75706a),
	ToggleOff:        hexRGB(0x75706a),
	OkSoft:           hexRGB(0x222921),
	OkInk:            hexRGB(0xafc4ac),
	BadSoft:          hexRGB(0x3d211c),
	WarnSoft:         hexRGB(0x382b16),
	WarnInk:          hexRGB(0xe6ac67),
	InfoSoft:         hexRGBA(0x6aa6dc, 0x24),
	InfoInk:          hexRGB(0x6aa6dc),
	VioletSoft:       hexRGB(0x2d233a),
	VioletInk:        hexRGB(0xc9a7eb),
	OverlayBg:        hexRGBA(0x0e0d0c, 0xe6),
	OverlayInk:       hexRGB(0xecebe8),
	TagNeutralBg:     hexRGBA(0xecebe8, 0x14),
	TagNeutralBorder: hexRGBA(0xecebe8, 0x1f),
	Float:            hexRGBA(0x000000, 0x66),
	Raise:            hexRGBA(0x000000, 0x59),
	ShellBorder:      hexRGB(0x34312d),
	AddedBg:          hexRGB(0x222921),
	RemovedBg:        hexRGB(0x3d211c),
	MatchBg:          hexRGB(0x382b16),
	PeerPalette: [4]style.Color{
		hexRGB(0x9bb597), hexRGB(0x8bc0ed), hexRGB(0xf0be63), hexRGB(0xc9a7eb),
	},
	Syntax: [16]style.Color{
		hexRGB(0xc9a7eb), hexRGB(0x6aa6dc), hexRGB(0xf0be63), hexRGB(0xecebe8),
		hexRGB(0x8bc0ed), hexRGB(0xe5a93c), hexRGB(0x7fae4f), hexRGB(0xf0be63),
		hexRGB(0x8b867f), hexRGB(0x5bbfb2), hexRGB(0xa9a49e), hexRGB(0xf0be63),
		hexRGB(0xe47d6d), hexRGB(0x6aa6dc), hexRGB(0xc9a7eb), hexRGB(0x5bbfb2),
	},
	Terminal: TerminalPalette{
		Foreground: hexRGB(0xecebe8),
		Background: hexRGB(0x191816),
		Cursor:     hexRGB(0xecebe8),
		Selection:  hexRGB(0x2d3746),
		ANSI: [16]style.Color{
			hexRGB(0x282623), hexRGB(0xe47d6d), hexRGB(0x7fae4f), hexRGB(0xe5a93c),
			hexRGB(0x6aa6dc), hexRGB(0xc9a7eb), hexRGB(0x5bbfb2), hexRGB(0xd6d3ce),
			hexRGB(0x7d7871), hexRGB(0xf09a8c), hexRGB(0x9ac56d), hexRGB(0xf0be63),
			hexRGB(0x8bc0ed), hexRGB(0xdcc2f5), hexRGB(0x7fd4c9), hexRGB(0xf6f5f3),
		},
	},
}

// PaperLight and PaperDark are canonical aliases for the `paper` theme light and dark palettes.
var (
	PaperLight = LightPalette
	PaperDark  = DarkPalette
)

// PaperPalette returns the `paper` theme palette for light or dark mode.
func PaperPalette(dark bool) Palette {
	if dark {
		return PaperDark
	}
	return PaperLight
}

// PaletteForMode returns LightPalette or DarkPalette for the canonical `paper` theme.
func PaletteForMode(dark bool) Palette {
	return PaperPalette(dark)
}

// Tone resolves a SemanticTone to its concrete color in p.
func (p Palette) Tone(t SemanticTone) (style.Color, bool) {
	switch t {
	case TonePage:
		return p.Page, true
	case ToneSide:
		return p.Side, true
	case ToneElevated:
		return p.Elevated, true
	case ToneInk:
		return p.Ink, true
	case ToneMuted:
		return p.Muted, true
	case ToneFaint:
		return p.Faint, true
	case ToneLine:
		return p.Line, true
	case ToneLineStrong:
		return p.LineStrong, true
	case ToneHover:
		return p.Hover, true
	case ToneSelected:
		return p.Selected, true
	case ToneFocus:
		return p.Focus, true
	case ToneAccent:
		return p.Accent, true
	case ToneAccentHover:
		return p.AccentHover, true
	case ToneLeaf:
		return p.Leaf, true
	case ToneWheat:
		return p.Wheat, true
	case ToneBerry:
		return p.Berry, true
	case ToneWater:
		return p.Water, true
	case ToneLink:
		return p.Link, true
	case ToneBark:
		return p.Bark, true
	case ToneOkSoft:
		return p.OkSoft, true
	case ToneOkInk:
		return p.OkInk, true
	case ToneBadSoft:
		return p.BadSoft, true
	case ToneWarnSoft:
		return p.WarnSoft, true
	case ToneWarnInk:
		return p.WarnInk, true
	case ToneScrim:
		return p.Scrim, true
	case ToneRail:
		return p.Rail, true
	case ToneOnRail:
		return p.OnRail, true
	case ToneIdle:
		return p.Idle, true
	case ToneCodeBg:
		return p.CodeBg, true
	case ToneCodeInk:
		return p.CodeInk, true
	case ToneFloat:
		return p.Float, true
	case ToneRaise:
		return p.Raise, true
	default:
		return style.Color{}, false
	}
}

// TagColors returns (background, foreground) colors for a TagTone badge.
func (p Palette) TagColors(tone TagTone) (bg, fg style.Color) {
	switch tone {
	case TagToneOk:
		return p.OkSoft, p.OkInk
	case TagToneBad:
		return p.BadSoft, p.Berry
	case TagToneWait:
		return p.WarnSoft, p.WarnInk
	case TagToneInfo:
		if p.InfoSoft.A > 0 && p.InfoInk.A > 0 {
			return p.InfoSoft, p.InfoInk
		}
		return p.Water.Alpha(0.14), p.Water
	default:
		if p.TagNeutralBg.A > 0 {
			return p.TagNeutralBg, p.Muted
		}
		return p.Hover, p.Muted
	}
}

func (p Palette) scrollbarStyle() myui.ScrollbarStyle {
	return myui.ScrollbarStyle{
		ThumbWidth: 4,
		Radius:     2,
		Thumb:      p.Faint.Alpha(0.35),
		Hover:      p.Muted.Alpha(0.6),
		Active:     p.Muted.Alpha(0.8),
	}
}

// ToMyGoTheme builds a *myui.Theme synchronized with VibeValley's palette.
func (p Palette) ToMyGoTheme() *myui.Theme {
	return &myui.Theme{
		Dark:           p.Dark,
		ScrollbarStyle: p.scrollbarStyle(),
		Background:     p.Page,
		Surface:        p.Elevated,
		SurfaceHover:   p.Hover,
		SurfacePressed: p.Selected,
		Border:         p.Line,
		BorderStrong:   p.LineStrong,
		Text:           p.Ink,
		TextMuted:      p.Muted,
		Accent:         p.Accent,
		AccentHover:    p.AccentHover,
		AccentPressed:  p.AccentHover,
		AccentText:     p.OnAccent,
		InactiveAccent: p.Muted,
		Danger:         p.Berry,
		Warning:        p.Wheat,
		Success:        p.Leaf,
		Selection:      p.Terminal.Selection,
		Focus:          p.Focus,
		Radius:         DefaultRadii.MD,
		Font:           DefaultTypography.Sans,
		FontSize:       DefaultTypography.SizeSM.Size,
	}
}

// ApplyTheme applies VibeValley's palette and animation policy to the current mygo/ui window Context.
func ApplyTheme(p Palette) {
	c := myui.Current()
	c.SetTheme(p.ToMyGoTheme())
	if MotionDisabled() {
		c.DisableAnimations()
	}
}

// TextRole identifies a semantic typography slot in the Papertrails design system.
// Every text element in pages and components should choose a role instead of
// assembling ad-hoc Font/FontSize/FontWeight/TextColor tuples.
type TextRole uint8

const (
	// RoleBody is the default 13px regular text for UI copy, nav items, form labels, and list rows.
	RoleBody TextRole = iota
	// RolePageTitle is the 24px semibold page-level display title.
	RolePageTitle
	// RoleTitle is the 16px medium dialog, drawer, or main panel title.
	RoleTitle
	// RoleHeading is the 13px medium card, section, or toolbar heading.
	RoleHeading
	// RoleMuted is the 12px regular secondary text for hints, subtitles, and descriptions.
	RoleMuted
	// RoleCaption is the 11px regular faint text for section overlines, timestamps, and metadata.
	RoleCaption
	// RoleCode is the 12px regular monospace text for inline code, paths, and identifiers.
	RoleCode
	// RoleMetric is the 20px semibold tabular-numeral readout for KPI values.
	RoleMetric
)

// TextAttrs returns the canonical style attributes for a semantic TextRole.
func TextAttrs(role TextRole, p Palette) []style.Attr {
	switch role {
	case RolePageTitle:
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.Size2XL.Size),
			style.LineHeight(DefaultTypography.Size2XL.LineHeight),
			style.FontWeight(FontWeightSemibold),
			style.TextColor(p.Ink),
		}
	case RoleTitle:
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeLG.Size),
			style.LineHeight(DefaultTypography.SizeLG.LineHeight),
			style.FontWeight(FontWeightMedium),
			style.TextColor(p.Ink),
		}
	case RoleHeading:
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.FontWeight(FontWeightMedium),
			style.TextColor(p.Ink),
		}
	case RoleMuted:
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeXS.Size),
			style.FontWeight(FontWeightRegular),
			style.TextColor(p.Muted),
		}
	case RoleCaption:
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.Size2XS.Size),
			style.FontWeight(FontWeightRegular),
			style.TextColor(p.Faint),
		}
	case RoleCode:
		return []style.Attr{
			style.Font(DefaultTypography.Mono),
			style.FontSize(DefaultTypography.SizeXS.Size),
			style.FontWeight(FontWeightRegular),
			style.TextColor(p.Ink),
		}
	case RoleMetric:
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeXL.Size),
			style.FontWeight(FontWeightSemibold),
			style.FontFeatures("tnum"),
			style.TextColor(p.Ink),
		}
	default: // RoleBody
		return []style.Attr{
			style.Font(DefaultTypography.Sans),
			style.FontSize(DefaultTypography.SizeSM.Size),
			style.FontWeight(FontWeightRegular),
			style.TextColor(p.Ink),
		}
	}
}

// Text renders a semantic Papertrails text element. Optional extra attributes
// are appended after the role defaults to allow targeted overrides (color, layout, alignment).
func Text(s string, role TextRole, p Palette, extra ...style.Attr) myui.Element {
	attrs := TextAttrs(role, p)
	if len(extra) > 0 {
		attrs = append(attrs, extra...)
	}
	return myui.Text(s).Style(attrs...)
}

// Ellipsis renders a single-line ellipsis-truncated semantic text element.
func Ellipsis(s string, role TextRole, p Palette, extra ...style.Attr) myui.Element {
	attrs := TextAttrs(role, p)
	if len(extra) > 0 {
		attrs = append(attrs, extra...)
	}
	return EllipsisText(s, attrs...)
}

// FontSans returns the canonical sans-serif font-family style attribute from DefaultTypography.
func FontSans() style.Attr { return style.Font(DefaultTypography.Sans) }

// FontMono returns the canonical monospace font-family style attribute from DefaultTypography.
func FontMono() style.Attr { return style.Font(DefaultTypography.Mono) }

// FontTerminalMono returns the canonical terminal monospace font-family style attribute.
func FontTerminalMono() style.Attr { return style.Font(DefaultTypography.TerminalMono) }

// Environment bundles per-window shared UI resources (active theme palette, dismissible layer stack,
// per-frame scratch arena, and retained text layout cache).
type Environment struct {
	Palette     Palette
	Layers      *LayerStack
	Arena       *FrameArena
	LayoutCache *LayoutCache
}

// NewEnvironment creates a default window Environment for light or dark mode.
func NewEnvironment(dark bool) *Environment {
	return &Environment{
		Palette:     PaletteForMode(dark),
		Layers:      NewLayerStack(),
		Arena:       NewFrameArena(),
		LayoutCache: NewLayoutCache(1024, 16*1024*1024),
	}
}

// BeginFrame applies the environment palette/animation policy and resets the per-frame arena.
func (e *Environment) BeginFrame() {
	if e.Arena != nil {
		e.Arena.Reset()
	}
	ApplyTheme(e.Palette)
}

// SetDark switches between VibeValley's LightPalette and DarkPalette.
func (e *Environment) SetDark(dark bool) {
	e.Palette = PaletteForMode(dark)
}

// OnKeyOutsideText attaches a key handler to el that fires fn only when mods+key
// match AND keyboard focus is NOT currently in a text-editing element.
// Unlike Element.OnShortcut (which unconditionally returns true and causes macOS
// Cocoa to drop printable characters like '/' and '?'), this returns false while
// editing text so normal typing and IME composition are never swallowed.
func OnKeyOutsideText(el myui.Element, mods myui.Modifiers, key myui.Key, fn func()) myui.Element {
	return OnKeyOutsideTextIf(el, mods, key, nil, fn)
}

// OnKeyOutsideTextIf behaves like OnKeyOutsideText with an optional extraSkip
// predicate (for example, a component's own IsInputFocused signal).
func OnKeyOutsideTextIf(el myui.Element, mods myui.Modifiers, key myui.Key, extraSkip func() bool, fn func()) myui.Element {
	return el.OnKey(func(k myui.KeyEvent) bool {
		if k.Mods != mods || k.Key != key {
			return false
		}
		if c := myui.Current(); c != nil && c.FocusTakesText() {
			return false
		}
		if extraSkip != nil && extraSkip() {
			return false
		}
		if fn != nil {
			fn()
			return true
		}
		return false
	})
}

// RelativeAgo renders a localized, compact age for timestamps in milliseconds.
func RelativeAgo(tsMs, nowMs int64) string {
	if tsMs <= 0 {
		return ""
	}
	diff := nowMs - tsMs
	if diff < 60_000 {
		return locales.DashboardJustNow()
	}
	mins := diff / 60_000
	if mins < 60 {
		return locales.DashboardDmAgo(int(mins))
	}
	hours := mins / 60
	if hours < 24 {
		return locales.DashboardDhAgo(int(hours))
	}
	days := hours / 24
	return locales.DashboardDdAgo(int(days))
}

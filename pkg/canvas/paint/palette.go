package paint

import (
	"strconv"
	"strings"
	"vibevalley.dev/vibevalley/pkg/canvas"

	"github.com/egoist/mygo/style"
)

// FillTone bundles fill, border, and foreground ink colors for a whiteboard surface.
type FillTone struct {
	Fill   style.Color
	Border style.Color
	Ink    style.Color
}

// WhiteboardPalette holds the complete light or dark semantic color palette for GPU painting.
type WhiteboardPalette struct {
	Page              style.Color
	Side              style.Color
	Ink               style.Color
	Muted             style.Color
	Faint             style.Color
	Line              style.Color
	Accent            style.Color
	GridMinor         style.Color
	GridMajor         style.Color
	GridDot           style.Color
	TimelineStart     style.Color
	TimelineMid       style.Color
	TimelineEnd       style.Color
	TimelineHalo      style.Color
	PillBg            style.Color
	PillInk           style.Color
	MinorNodeBg       style.Color
	MinorNodeBorder   style.Color
	HighlightBg       style.Color
	HighlightInk      style.Color
	ArrowDefault      style.Color
	ArrowLabelBg      style.Color
	ContainerBg       style.Color
	ContainerBorder   style.Color
	ContainerHeaderBg style.Color
	TableHeaderBg     style.Color
	Selection         style.Color
	SelectionSoft     style.Color
	SnapGuide         style.Color
	CardShadow        style.Color
	ToneDefault       FillTone
	ToneSun           FillTone
	TonePeach         FillTone
	ToneLeaf          FillTone
	ToneWater         FillTone
	ToneLavender      FillTone
	ToneBerry         FillTone
	ToneSide          FillTone
	StickySun         FillTone
	StickyPeach       FillTone
	StickyLeaf        FillTone
	StickyWater       FillTone
	StickyLavender    FillTone
	StickyBerry       FillTone
	StickySide        FillTone
	PillSide          FillTone
	PillLavender      FillTone
	PresenceCoral     style.Color
	PresenceTeal      style.Color
	PresenceBlue      style.Color
	PresenceLeaf      style.Color
	PresenceWheat     style.Color
	PresenceLavender  style.Color
}

func rgbHex(v uint32) style.Color {
	return style.RGB(uint8(v>>16), uint8(v>>8), uint8(v))
}

func rgbaHex(v uint32) style.Color {
	return style.RGBA(uint8(v>>24), uint8(v>>16), uint8(v>>8), float32(v&0xff)/255.0)
}

// PaletteForMode returns the light or dark WhiteboardPalette.
func PaletteForMode(dark bool) WhiteboardPalette {
	if dark {
		return DarkWhiteboardPalette()
	}
	return LightWhiteboardPalette()
}

// LightWhiteboardPalette returns the warm editorial light palette matching v-whiteboard.
func LightWhiteboardPalette() WhiteboardPalette {
	ink := rgbHex(0x1c1917)
	return WhiteboardPalette{
		Page:              rgbHex(0xfcfcfb),
		Side:              rgbHex(0xf6f5f3),
		Ink:               ink,
		Muted:             rgbHex(0x5e5852),
		Faint:             rgbHex(0x716a64),
		Line:              rgbaHex(0x1c191714),
		Accent:            rgbHex(0x4d7a2a),
		GridMinor:         rgbaHex(0x1c19170b),
		GridMajor:         rgbaHex(0x1c191716),
		GridDot:           rgbaHex(0x1c191726),
		TimelineStart:     rgbHex(0xdd6f57),
		TimelineMid:       rgbHex(0xec9658),
		TimelineEnd:       rgbHex(0xe5864c),
		TimelineHalo:      rgbaHex(0xfcfcfbcc),
		PillBg:            rgbHex(0xd86c51),
		PillInk:           rgbHex(0xfefefe),
		MinorNodeBg:       rgbHex(0xfcfcfb),
		MinorNodeBorder:   rgbHex(0xd4cdc3),
		HighlightBg:       rgbHex(0xe0ebf9),
		HighlightInk:      rgbHex(0x2c5ea8),
		ArrowDefault:      rgbHex(0x8a8178),
		ArrowLabelBg:      rgbaHex(0xfcfcfbe8),
		ContainerBg:       rgbaHex(0xffffffb8),
		ContainerBorder:   rgbHex(0xe5e1db),
		ContainerHeaderBg: rgbHex(0xebe6de),
		TableHeaderBg:     rgbHex(0xf3f0eb),
		Selection:         rgbHex(0x2c6aa3),
		SelectionSoft:     rgbaHex(0x2c6aa320),
		SnapGuide:         rgbHex(0xdd6f57),
		CardShadow:        rgbaHex(0x1c19171a),
		ToneDefault:       FillTone{Fill: rgbHex(0xfffdf9), Border: rgbHex(0xded8ce), Ink: ink},
		ToneSun:           FillTone{Fill: rgbHex(0xffe57f), Border: rgbHex(0xe8c456), Ink: ink},
		TonePeach:         FillTone{Fill: rgbHex(0xf9ba7b), Border: rgbHex(0xe29a57), Ink: ink},
		ToneLeaf:          FillTone{Fill: rgbHex(0xcce6b6), Border: rgbHex(0x9ac17a), Ink: ink},
		ToneWater:         FillTone{Fill: rgbHex(0xcde2f8), Border: rgbHex(0x94bae2), Ink: ink},
		ToneLavender:      FillTone{Fill: rgbHex(0xdfd4f8), Border: rgbHex(0xb39de4), Ink: ink},
		ToneBerry:         FillTone{Fill: rgbHex(0xf8d0ca), Border: rgbHex(0xde9a90), Ink: ink},
		ToneSide:          FillTone{Fill: rgbHex(0xf6f5f3), Border: rgbHex(0xd8d2c7), Ink: ink},
		StickySun:         FillTone{Fill: rgbHex(0xf7d02c), Border: rgbHex(0xe0b918), Ink: ink},
		StickyPeach:       FillTone{Fill: rgbHex(0xf8b16e), Border: rgbHex(0xde9450), Ink: rgbHex(0x241911)},
		StickyLeaf:        FillTone{Fill: rgbHex(0x6ed16f), Border: rgbHex(0x55b856), Ink: rgbHex(0x152015)},
		StickyWater:       FillTone{Fill: rgbHex(0x69aef4), Border: rgbHex(0x4f95dc), Ink: rgbHex(0x141d26)},
		StickyLavender:    FillTone{Fill: rgbHex(0xb39bf2), Border: rgbHex(0x957bd9), Ink: rgbHex(0x1d172c)},
		StickyBerry:       FillTone{Fill: rgbHex(0xf080ae), Border: rgbHex(0xd76594), Ink: rgbHex(0x23141c)},
		StickySide:        FillTone{Fill: rgbHex(0xd8d6d2), Border: rgbHex(0xc5c2bc), Ink: ink},
		PillSide:          FillTone{Fill: rgbHex(0xd6d5d2), Border: rgbHex(0xc4c2be), Ink: ink},
		PillLavender:      FillTone{Fill: rgbHex(0xb5a2f2), Border: rgbHex(0x947de0), Ink: ink},
		PresenceCoral:     rgbHex(0xc8561f),
		PresenceTeal:      rgbHex(0x1a7f74),
		PresenceBlue:      rgbHex(0x2c6aa3),
		PresenceLeaf:      rgbHex(0x4d7a2a),
		PresenceWheat:     rgbHex(0xc48b20),
		PresenceLavender:  rgbHex(0x7c52a8),
	}
}

// DarkWhiteboardPalette returns the dark palette matching v-whiteboard.
func DarkWhiteboardPalette() WhiteboardPalette {
	ink := rgbHex(0xecebe8)
	return WhiteboardPalette{
		Page:              rgbHex(0x191816),
		Side:              rgbHex(0x151412),
		Ink:               ink,
		Muted:             rgbHex(0xb0aba4),
		Faint:             rgbHex(0x928c85),
		Line:              rgbaHex(0xecebe81f),
		Accent:            rgbHex(0x7fae4f),
		GridMinor:         rgbaHex(0xecebe80a),
		GridMajor:         rgbaHex(0xecebe814),
		GridDot:           rgbaHex(0xecebe824),
		TimelineStart:     rgbHex(0xe48369),
		TimelineMid:       rgbHex(0xef9f64),
		TimelineEnd:       rgbHex(0xe8925c),
		TimelineHalo:      rgbaHex(0x151413aa),
		PillBg:            rgbHex(0xd87158),
		PillInk:           rgbHex(0xfcfcfb),
		MinorNodeBg:       rgbHex(0x262421),
		MinorNodeBorder:   rgbHex(0x524d47),
		HighlightBg:       rgbHex(0x263952),
		HighlightInk:      rgbHex(0x8ec1f2),
		ArrowDefault:      rgbHex(0x9e978f),
		ArrowLabelBg:      rgbaHex(0x1b1a18e8),
		ContainerBg:       rgbaHex(0x1d1c19cc),
		ContainerBorder:   rgbHex(0x3a3732),
		ContainerHeaderBg: rgbHex(0x262420),
		TableHeaderBg:     rgbHex(0x23211e),
		Selection:         rgbHex(0x6aa6dc),
		SelectionSoft:     rgbaHex(0x6aa6dc28),
		SnapGuide:         rgbHex(0xe48369),
		CardShadow:        rgbaHex(0x00000048),
		ToneDefault:       FillTone{Fill: rgbHex(0x23211e), Border: rgbHex(0x3e3a35), Ink: ink},
		ToneSun:           FillTone{Fill: rgbHex(0x4a3d1f), Border: rgbHex(0x8a6f2e), Ink: rgbHex(0xf9ecc2)},
		TonePeach:         FillTone{Fill: rgbHex(0x4d3121), Border: rgbHex(0x9e633f), Ink: rgbHex(0xfadbc4)},
		ToneLeaf:          FillTone{Fill: rgbHex(0x253b25), Border: rgbHex(0x4d7a44), Ink: rgbHex(0xd7eec7)},
		ToneWater:         FillTone{Fill: rgbHex(0x1f344b), Border: rgbHex(0x4a7bad), Ink: rgbHex(0xd2e7fc)},
		ToneLavender:      FillTone{Fill: rgbHex(0x322848), Border: rgbHex(0x7861aa), Ink: rgbHex(0xe7defc)},
		ToneBerry:         FillTone{Fill: rgbHex(0x492825), Border: rgbHex(0xa85b52), Ink: rgbHex(0xfad8d2)},
		ToneSide:          FillTone{Fill: rgbHex(0x1b1a18), Border: rgbHex(0x383530), Ink: ink},
		StickySun:         FillTone{Fill: rgbHex(0x5b4814), Border: rgbHex(0x9d7b22), Ink: rgbHex(0xfceeae)},
		StickyPeach:       FillTone{Fill: rgbHex(0x59351a), Border: rgbHex(0xab6b39), Ink: rgbHex(0xffe2c7)},
		StickyLeaf:        FillTone{Fill: rgbHex(0x1f4a24), Border: rgbHex(0x458c4d), Ink: rgbHex(0xd7f6d9)},
		StickyWater:       FillTone{Fill: rgbHex(0x1b3b5c), Border: rgbHex(0x4482bf), Ink: rgbHex(0xd8ecff)},
		StickyLavender:    FillTone{Fill: rgbHex(0x382b59), Border: rgbHex(0x7c63bd), Ink: rgbHex(0xe9e0ff)},
		StickyBerry:       FillTone{Fill: rgbHex(0x542239), Border: rgbHex(0xa64d75), Ink: rgbHex(0xffdce9)},
		StickySide:        FillTone{Fill: rgbHex(0x2d2c28), Border: rgbHex(0x47453f), Ink: ink},
		PillSide:          FillTone{Fill: rgbHex(0x2c2b28), Border: rgbHex(0x45423d), Ink: ink},
		PillLavender:      FillTone{Fill: rgbHex(0x3d2e66), Border: rgbHex(0x7d64c2), Ink: rgbHex(0xefeaff)},
		PresenceCoral:     rgbHex(0xd96d3d),
		PresenceTeal:      rgbHex(0x3ab2a4),
		PresenceBlue:      rgbHex(0x6aa6dc),
		PresenceLeaf:      rgbHex(0x8dbb5c),
		PresenceWheat:     rgbHex(0xe5a93c),
		PresenceLavender:  rgbHex(0xb48ef5),
	}
}

// Tone returns the FillTone for fill.
func (p *WhiteboardPalette) Tone(fill canvas.WbFill) FillTone {
	switch fill {
	case "", canvas.FillDefault:
		return p.ToneDefault
	case canvas.FillSun:
		return p.ToneSun
	case canvas.FillPeach:
		return p.TonePeach
	case canvas.FillLeaf:
		return p.ToneLeaf
	case canvas.FillWater:
		return p.ToneWater
	case canvas.FillLavender:
		return p.ToneLavender
	case canvas.FillBerry:
		return p.ToneBerry
	case canvas.FillSide:
		return p.ToneSide
	default:
		if c, ok := ParseHexColor(string(fill)); ok {
			return FillTone{Fill: c, Border: p.ToneDefault.Border, Ink: p.Ink}
		}
		return p.ToneDefault
	}
}

// BadgeColors returns (background, ink) for a card badge pill matching fill.
func (p *WhiteboardPalette) BadgeColors(fill canvas.WbFill) (style.Color, style.Color) {
	switch fill {
	case canvas.FillBerry:
		return p.PillBg, p.PillInk
	case canvas.FillLeaf:
		return p.ToneLeaf.Border, p.ToneLeaf.Ink
	case canvas.FillWater:
		return p.ToneWater.Border, p.ToneWater.Ink
	case canvas.FillSun:
		return p.ToneSun.Border, p.ToneSun.Ink
	case canvas.FillPeach:
		return p.TonePeach.Border, p.TonePeach.Ink
	case canvas.FillLavender:
		return p.ToneLavender.Border, p.ToneLavender.Ink
	default:
		return p.ContainerHeaderBg, p.Ink
	}
}

// ShapeTone returns the surface tone for shape and fill.
func (p *WhiteboardPalette) ShapeTone(shape canvas.ShapeKind, fill canvas.WbFill) FillTone {
	if shape == canvas.ShapeSticky {
		switch fill {
		case canvas.FillSun:
			return p.StickySun
		case canvas.FillPeach:
			return p.StickyPeach
		case canvas.FillLeaf:
			return p.StickyLeaf
		case canvas.FillWater:
			return p.StickyWater
		case canvas.FillLavender:
			return p.StickyLavender
		case canvas.FillBerry:
			return p.StickyBerry
		case canvas.FillSide:
			return p.StickySide
		default:
			return p.Tone(fill)
		}
	}
	if shape == canvas.ShapePill || shape == canvas.ShapeRounded {
		switch fill {
		case canvas.FillSide:
			return p.PillSide
		case canvas.FillLavender:
			return p.PillLavender
		default:
			return p.Tone(fill)
		}
	}
	return p.Tone(fill)
}

// PresenceColorValue returns the style.Color for a collaborator PresenceColor.
func (p *WhiteboardPalette) PresenceColorValue(color canvas.PresenceColor) style.Color {
	switch color {
	case canvas.PresenceTeal:
		return p.PresenceTeal
	case canvas.PresenceBlue:
		return p.PresenceBlue
	case canvas.PresenceLeaf:
		return p.PresenceLeaf
	case canvas.PresenceWheat:
		return p.PresenceWheat
	case canvas.PresenceLavender:
		return p.PresenceLavender
	default:
		return p.PresenceCoral
	}
}

// ResolvePresenceColor resolves CustomColor if valid, else PresenceColorValue.
func (p *WhiteboardPalette) ResolvePresenceColor(pr *canvas.Presence) style.Color {
	if pr.CustomColor != nil {
		if c, ok := ParseHexColor(*pr.CustomColor); ok {
			return c
		}
	}
	return p.PresenceColorValue(pr.Color)
}

// ParseHexColor parses #RGB, #RRGGBB, or #RRGGBBAA into a style.Color.
func ParseHexColor(raw string) (style.Color, bool) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "#") {
		return style.Color{}, false
	}
	hex := trimmed[1:]
	switch len(hex) {
	case 6:
		v, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return style.Color{}, false
		}
		return rgbHex(uint32(v)), true
	case 8:
		v, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return style.Color{}, false
		}
		return rgbaHex(uint32(v)), true
	case 3:
		r, err1 := strconv.ParseUint(hex[0:1], 16, 8)
		g, err2 := strconv.ParseUint(hex[1:2], 16, 8)
		b, err3 := strconv.ParseUint(hex[2:3], 16, 8)
		if err1 != nil || err2 != nil || err3 != nil {
			return style.Color{}, false
		}
		return style.RGB(uint8(r*17), uint8(g*17), uint8(b*17)), true
	default:
		return style.Color{}, false
	}
}

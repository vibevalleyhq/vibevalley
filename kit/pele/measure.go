package pele

import (
	"strconv"
	"sync"
)

// Advance widths of printable ASCII in thousandths of an em, two base-36 digits each (Arial).
const (
	regularPacked = "7q7q9vfgfgopij5b9999atg87q997q7qfgfgfgfgfgfgfgfgfgfg7q7qg8g8g8fgs7ijijk2k2ijgzlmk27qdwijfgn5k2lmijlmk2ijgzk2ijq8ijijgz7q7q7qd1fg99fgfgdwfgfg7qfgfg6666dw66n5fgfgfgfg99dw7qfgdwk2dwdwdw9a789ag8"
	boldPacked    = "7q99d6fgfgopk26m9999atg87q997q7qfgfgfgfgfgfgfgfgfgfg9999g8g8g8gzr3k2k2k2k2ijgzlmk27qfgk2gzn5k2lmijlmk2ijgzk2ijq8ijijgz997q99g8fg99fggzfggzfg99gzgz7q7qfg7qopgzgzgzgzatfg99gzfglmfgfgdwat7satg8"
	smallerRatio  = 1.2
)

// TextStyle is a bitmask of inline font/decoration flags.
type TextStyle uint8

const (
	TextStyleNone      TextStyle = 0
	TextStyleBold      TextStyle = 1
	TextStyleItalic    TextStyle = 2
	TextStyleMono      TextStyle = 4
	TextStyleSub       TextStyle = 8
	TextStyleSup       TextStyle = 16
	TextStyleUnderline TextStyle = 32
)

func (s TextStyle) Contains(other TextStyle) bool {
	return (s & other) == other
}

func (s TextStyle) Intersects(other TextStyle) bool {
	return (s & other) != 0
}

func (s TextStyle) IsEmpty() bool {
	return s == 0
}

// TextMeasurer is a pluggable text width measurement interface.
type TextMeasurer interface {
	Width(text string, size float64, style TextStyle) float64
}

// MonoMeasurer wraps a TextMeasurer and forces monospace measurement.
type MonoMeasurer struct {
	Inner TextMeasurer
}

func (m MonoMeasurer) Width(text string, size float64, style TextStyle) float64 {
	return m.Inner.Width(text, size, style|TextStyleMono)
}

func unpackMetrics(packed string) [95]uint16 {
	var out [95]uint16
	for i := 0; i < 95; i++ {
		if i*2+2 <= len(packed) {
			v, _ := strconv.ParseUint(packed[i*2:i*2+2], 36, 16)
			out[i] = uint16(v)
		}
	}
	return out
}

var (
	metricsOnce  sync.Once
	regularTable [95]uint16
	boldTable    [95]uint16
)

func ensureMetricsTables() {
	metricsOnce.Do(func() {
		regularTable = unpackMetrics(regularPacked)
		boldTable = unpackMetrics(boldPacked)
	})
}

func isWideCodepoint(c rune) bool {
	return (c >= 0x1100 && c <= 0x115f) ||
		(c >= 0x2e80 && c <= 0xa4cf) ||
		(c >= 0xac00 && c <= 0xd7a3) ||
		(c >= 0xf900 && c <= 0xfaff) ||
		(c >= 0xfe30 && c <= 0xfe4f) ||
		(c >= 0xff00 && c <= 0xff60) ||
		(c >= 0xffe0 && c <= 0xffe6) ||
		c >= 0x10000
}

func isZeroWidthCodepoint(c rune) bool {
	return c == 0xad ||
		(c >= 0x300 && c <= 0x36f) ||
		(c >= 0x200b && c <= 0x200f) ||
		(c >= 0xfe00 && c <= 0xfe0f) ||
		c == 0xfeff
}

// MetricsMeasurer uses deterministic ASCII + CJK advance tables.
type MetricsMeasurer struct{}

// DefaultMeasurer is the singleton deterministic TextMeasurer.
var DefaultMeasurer TextMeasurer = MetricsMeasurer{}

func (MetricsMeasurer) Width(text string, size float64, style TextStyle) float64 {
	ensureMetricsTables()
	mono := style.Contains(TextStyleMono)
	eff := size
	if style.Intersects(TextStyleSub | TextStyleSup) {
		eff = size / smallerRatio
	}
	table := &regularTable
	if style.Contains(TextStyleBold) {
		table = &boldTable
	}
	var units float64
	for _, ch := range text {
		if ch < 32 {
			continue
		}
		if ch < 127 {
			if mono {
				units += 600.0
			} else {
				units += float64(table[ch-32])
			}
		} else if isZeroWidthCodepoint(ch) {
			continue
		} else if isWideCodepoint(ch) {
			if mono {
				units += 1200.0
			} else {
				units += 1000.0
			}
		} else {
			if mono {
				units += 600.0
			} else {
				units += 580.0
			}
		}
	}
	return (units * eff) / 1000.0
}

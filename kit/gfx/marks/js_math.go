// Package marks provides pure-Go hand-drawn rough geometry primitives and
// bit-identical IEEE-754 Dolly marks (cel, hatch, smooth, specks, squiggle, wob, path ops).
package marks

import "math"

// PathVerb raw values shared with path streams and rasterizers.
const (
	PathVerbMove  float64 = 1.0
	PathVerbLine  float64 = 2.0
	PathVerbQuad  float64 = 3.0
	PathVerbCubic float64 = 4.0
	PathVerbClose float64 = 5.0
)

// JSInt32 evaluates ECMAScript ToInt32 (`x | 0`).
func JSInt32(x float64) int32 {
	if math.Abs(x) < 2147483648.0 {
		return int32(math.Trunc(x))
	}
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return 0
	}
	m := math.Mod(math.Trunc(x), 4294967296.0)
	if m < 0 {
		m += 4294967296.0
	}
	return int32(uint32(m))
}

// JSSeedTerm computes the loop-invariant seed term for JSHash.
func JSSeedTerm(seed float64) uint32 {
	return uint32(JSInt32(seed*4096.0)) * 0x85EBCA77
}

// JSHashU32 computes raw 32-bit hash bits matching JSHashInt.
func JSHashU32(k int32, seedTerm uint32) uint32 {
	a := uint32(k)*0x9E3779B1 + seedTerm
	a ^= a >> 15
	a *= 0x2C1B3C6D
	a ^= a >> 12
	a *= 0x297A2D39
	a ^= a >> 15
	return a
}

// JSHashInt maps integer k and precomputed seedTerm to [0, 1).
func JSHashInt(k int32, seedTerm uint32) float64 {
	return float64(JSHashU32(k, seedTerm)) / 4294967296.0
}

// JSHashFast hashes float64 k (via JSInt32) with precomputed seedTerm.
func JSHashFast(k float64, seedTerm uint32) float64 {
	return JSHashInt(JSInt32(k), seedTerm)
}

// JSHash maps k and seed to [0, 1).
func JSHash(k, seed float64) float64 {
	return JSHashInt(JSInt32(k), JSSeedTerm(seed))
}

// JSNoise1Fast computes smooth 1D value noise in [-1, 1] using a precomputed seedTerm.
func JSNoise1Fast(x float64, seedTerm uint32) float64 {
	i := math.Floor(x)
	f := x - i
	u := f * f * (3.0 - 2.0*f)
	a := JSHashFast(i, seedTerm)*2.0 - 1.0
	b := JSHashFast(i+1.0, seedTerm)*2.0 - 1.0
	return a + (b-a)*u
}

// JSNoise1 computes smooth 1D value noise in [-1, 1].
func JSNoise1(x, seed float64) float64 {
	return JSNoise1Fast(x, JSSeedTerm(seed))
}

// JSMax implements ECMAScript Math.max for two arguments (NaN wins, +0 beats -0).
func JSMax(a, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.NaN()
	}
	if a > b {
		return a
	}
	if b > a {
		return b
	}
	if a == 0.0 && !math.Signbit(a) {
		return a
	}
	return b
}

// JSMin implements ECMAScript Math.min for two arguments (NaN wins, -0 beats +0).
func JSMin(a, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.NaN()
	}
	if a < b {
		return a
	}
	if b < a {
		return b
	}
	if a == 0.0 && math.Signbit(a) {
		return a
	}
	return b
}

// JSHypot implements ECMAScript Math.hypot(a, b).
func JSHypot(a, b float64) float64 {
	return math.Hypot(a, b)
}

// JSRound implements ECMAScript Math.round (ties toward +infinity).
func JSRound(v float64) float64 {
	i := math.Ceil(v)
	if i-v > 0.5 {
		return i - 1.0
	}
	return i
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// JSRng is core.js's seeded generator of [0, 1) floats.
type JSRng struct {
	A uint32
}

// NewJSRng creates a JSRng initialized from seed.
func NewJSRng(seed float64) JSRng {
	return JSRng{A: uint32(JSInt32(seed * 1000003.0))}
}

// Next returns the next deterministic float in [0, 1).
func (r *JSRng) Next() float64 {
	r.A += 0x6D2B79F5
	t := (r.A ^ (r.A >> 15)) * (1 | r.A)
	t = (t + (t^(t>>7))*(61|t)) ^ t
	return float64(t^(t>>14)) / 4294967296.0
}

// Mulberry32 is the hand-marks Mulberry32 generator using ECMAScript ToUint32 seeding.
type Mulberry32 struct {
	a uint32
}

// NewMulberry32 creates a Mulberry32 PRNG seeded with seed.
func NewMulberry32(seed float64) Mulberry32 {
	x := seed * 1000003.0
	if !isFinite(x) {
		return Mulberry32{a: 0}
	}
	m := math.Mod(math.Trunc(x), 4294967296.0)
	if m < 0 {
		m += 4294967296.0
	}
	return Mulberry32{a: uint32(m)}
}

// Next returns the next deterministic float in [0, 1).
func (r *Mulberry32) Next() float64 {
	r.a += 0x6D2B79F5
	t := (r.a ^ (r.a >> 15)) * (1 | r.a)
	t = (t + (t^(t>>7))*(61|t)) ^ t
	return float64(t^(t>>14)) / 4294967296.0
}

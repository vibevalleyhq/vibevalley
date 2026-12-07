package dsp

import (
	"math"
	"math/bits"
)

// Complex32 is a single-precision complex number.
type Complex32 struct {
	Re float32
	Im float32
}

// Conj returns the complex conjugate.
func (c Complex32) Conj() Complex32 {
	return Complex32{Re: c.Re, Im: -c.Im}
}

// Mul multiplies two Complex32 numbers.
func (c Complex32) Mul(rhs Complex32) Complex32 {
	return Complex32{
		Re: c.Re*rhs.Re - c.Im*rhs.Im,
		Im: c.Re*rhs.Im + c.Im*rhs.Re,
	}
}

// Complex64 is a double-precision complex number.
type Complex64 struct {
	Re float64
	Im float64
}

// Conj returns the complex conjugate.
func (c Complex64) Conj() Complex64 {
	return Complex64{Re: c.Re, Im: -c.Im}
}

// Mul multiplies two Complex64 numbers.
func (c Complex64) Mul(rhs Complex64) Complex64 {
	return Complex64{
		Re: c.Re*rhs.Re - c.Im*rhs.Im,
		Im: c.Re*rhs.Im + c.Im*rhs.Re,
	}
}

func isPowerOfTwo(n int) bool {
	return n >= 1 && (n&(n-1)) == 0
}

// FftPlan32 is a precomputed radix-2 Cooley-Tukey complex FFT plan in float32.
type FftPlan32 struct {
	n           int
	bitRev      []int
	twiddlesFwd []Complex32
	twiddlesInv []Complex32
}

// NewFftPlan32 builds a float32 complex FFT plan of power-of-two size n.
func NewFftPlan32(n int) *FftPlan32 {
	if !isPowerOfTwo(n) {
		panic("dsp: FFT size must be a power of 2")
	}
	log2n := bits.TrailingZeros(uint(n))
	bitRev := make([]int, n)
	for i := 0; i < n; i++ {
		x := i
		r := 0
		for b := 0; b < log2n; b++ {
			r = (r << 1) | (x & 1)
			x >>= 1
		}
		bitRev[i] = r
	}
	twFwd := make([]Complex32, n)
	twInv := make([]Complex32, n)
	for half := 1; half < n; half <<= 1 {
		step := math.Pi / float64(half)
		for k := 0; k < half; k++ {
			s, c := math.Sincos(float64(k) * step)
			twFwd[half+k] = Complex32{Re: float32(c), Im: float32(-s)}
			twInv[half+k] = Complex32{Re: float32(c), Im: float32(s)}
		}
	}
	return &FftPlan32{
		n:           n,
		bitRev:      bitRev,
		twiddlesFwd: twFwd,
		twiddlesInv: twInv,
	}
}

// Len returns the FFT size.
func (p *FftPlan32) Len() int {
	return p.n
}

// Forward performs an in-place forward complex FFT.
func (p *FftPlan32) Forward(buf []Complex32) {
	p.transform(buf, p.twiddlesFwd)
}

// InverseUnscaled performs an in-place unscaled inverse complex FFT.
func (p *FftPlan32) InverseUnscaled(buf []Complex32) {
	p.transform(buf, p.twiddlesInv)
}

// Inverse performs an in-place inverse complex FFT scaled by 1/N.
func (p *FftPlan32) Inverse(buf []Complex32) {
	p.transform(buf, p.twiddlesInv)
	scale := 1.0 / float32(p.n)
	for i := range buf {
		buf[i].Re *= scale
		buf[i].Im *= scale
	}
}

func (p *FftPlan32) transform(buf []Complex32, twiddles []Complex32) {
	n := p.n
	for i, j := range p.bitRev {
		if i < j {
			buf[i], buf[j] = buf[j], buf[i]
		}
	}
	if n < 2 {
		return
	}
	// Stage half == 1: tw[0] = (1, 0), no complex multiply needed.
	for start := 0; start < n; start += 2 {
		a := buf[start]
		b := buf[start+1]
		buf[start] = Complex32{Re: a.Re + b.Re, Im: a.Im + b.Im}
		buf[start+1] = Complex32{Re: a.Re - b.Re, Im: a.Im - b.Im}
	}
	for half := 2; half < n; half <<= 1 {
		step := half << 1
		tw := twiddles[half:step]
		for start := 0; start < n; start += step {
			for k := 0; k < half; k++ {
				i0 := start + k
				i1 := i0 + half
				a := buf[i0]
				b := buf[i1].Mul(tw[k])
				buf[i0] = Complex32{Re: a.Re + b.Re, Im: a.Im + b.Im}
				buf[i1] = Complex32{Re: a.Re - b.Re, Im: a.Im - b.Im}
			}
		}
	}
}

// FftPlan64 is a precomputed radix-2 Cooley-Tukey complex FFT plan in float64.
type FftPlan64 struct {
	n           int
	bitRev      []int
	twiddlesFwd []Complex64
	twiddlesInv []Complex64
}

// NewFftPlan64 builds a float64 complex FFT plan of power-of-two size n.
func NewFftPlan64(n int) *FftPlan64 {
	if !isPowerOfTwo(n) {
		panic("dsp: FFT size must be a power of 2")
	}
	log2n := bits.TrailingZeros(uint(n))
	bitRev := make([]int, n)
	for i := 0; i < n; i++ {
		x := i
		r := 0
		for b := 0; b < log2n; b++ {
			r = (r << 1) | (x & 1)
			x >>= 1
		}
		bitRev[i] = r
	}
	twFwd := make([]Complex64, n)
	twInv := make([]Complex64, n)
	for half := 1; half < n; half <<= 1 {
		step := math.Pi / float64(half)
		for k := 0; k < half; k++ {
			s, c := math.Sincos(float64(k) * step)
			twFwd[half+k] = Complex64{Re: c, Im: -s}
			twInv[half+k] = Complex64{Re: c, Im: s}
		}
	}
	return &FftPlan64{
		n:           n,
		bitRev:      bitRev,
		twiddlesFwd: twFwd,
		twiddlesInv: twInv,
	}
}

// Len returns the FFT size.
func (p *FftPlan64) Len() int {
	return p.n
}

// Forward performs an in-place forward complex FFT.
func (p *FftPlan64) Forward(buf []Complex64) {
	p.transform(buf, p.twiddlesFwd)
}

// Inverse performs an in-place inverse complex FFT scaled by 1/N.
func (p *FftPlan64) Inverse(buf []Complex64) {
	p.transform(buf, p.twiddlesInv)
	scale := 1.0 / float64(p.n)
	for i := range buf {
		buf[i].Re *= scale
		buf[i].Im *= scale
	}
}

func (p *FftPlan64) transform(buf []Complex64, twiddles []Complex64) {
	n := p.n
	for i, j := range p.bitRev {
		if i < j {
			buf[i], buf[j] = buf[j], buf[i]
		}
	}
	for half := 1; half < n; half <<= 1 {
		step := half << 1
		tw := twiddles[half:step]
		for start := 0; start < n; start += step {
			for k := 0; k < half; k++ {
				i0 := start + k
				i1 := i0 + half
				a := buf[i0]
				b := buf[i1].Mul(tw[k])
				buf[i0] = Complex64{Re: a.Re + b.Re, Im: a.Im + b.Im}
				buf[i1] = Complex64{Re: a.Re - b.Re, Im: a.Im - b.Im}
			}
		}
	}
}

// RealFftPlan32 is a real-to-complex / complex-to-real FFT plan (float32) of size N
// using an N/2-point complex FFT.
// Forward produces N/2 + 1 bins matching exact DFT sum_{n=0}^{N-1} x[n] e^{-j 2*pi*k*n/N}.
// Inverse consumes N/2 + 1 bins and writes N real samples scaled by 1/N.
type RealFftPlan32 struct {
	n     int
	half  int
	cfft  *FftPlan32
	twFwd []Complex32
	twInv []Complex32
}

// NewRealFftPlan32 builds a RealFftPlan32 of power-of-two size n >= 4.
func NewRealFftPlan32(n int) *RealFftPlan32 {
	if !isPowerOfTwo(n) || n < 4 {
		panic("dsp: RealFFT size must be power of 2 >= 4")
	}
	half := n / 2
	cfft := NewFftPlan32(half)
	twFwd := make([]Complex32, half)
	twInv := make([]Complex32, half)
	step := 2.0 * math.Pi / float64(n)
	for k := 0; k < half; k++ {
		s, c := math.Sincos(float64(k) * step)
		twFwd[k] = Complex32{Re: float32(c), Im: float32(-s)}
		twInv[k] = Complex32{Re: float32(c), Im: float32(s)}
	}
	return &RealFftPlan32{
		n:     n,
		half:  half,
		cfft:  cfft,
		twFwd: twFwd,
		twInv: twInv,
	}
}

// Len returns N.
func (p *RealFftPlan32) Len() int { return p.n }

// HalfLen returns N/2.
func (p *RealFftPlan32) HalfLen() int { return p.half }

// Forward performs a forward real FFT: len(input)==N, len(scratch)==N/2, len(outBins)==N/2+1.
func (p *RealFftPlan32) Forward(input []float32, scratch []Complex32, outBins []Complex32) {
	m := p.half
	for k := 0; k < m; k++ {
		scratch[k] = Complex32{Re: input[2*k], Im: input[2*k+1]}
	}
	p.cfft.Forward(scratch)

	z0 := scratch[0]
	outBins[0] = Complex32{Re: z0.Re + z0.Im, Im: 0}
	outBins[m] = Complex32{Re: z0.Re - z0.Im, Im: 0}

	quarter := m / 2
	for k := 1; k < quarter; k++ {
		mk := m - k
		zk := scratch[k]
		zmk := scratch[mk].Conj()
		fe := Complex32{Re: 0.5 * (zk.Re + zmk.Re), Im: 0.5 * (zk.Im + zmk.Im)}
		fo := Complex32{Re: 0.5 * (zk.Im - zmk.Im), Im: -0.5 * (zk.Re - zmk.Re)}
		rot := fo.Mul(p.twFwd[k])
		outBins[k] = Complex32{Re: fe.Re + rot.Re, Im: fe.Im + rot.Im}

		feMK := fe.Conj()
		rotMK := fo.Conj().Mul(p.twFwd[mk])
		outBins[mk] = Complex32{Re: feMK.Re + rotMK.Re, Im: feMK.Im + rotMK.Im}
	}
	zq := scratch[quarter]
	outBins[quarter] = Complex32{Re: zq.Re, Im: -zq.Im}
}

// Inverse performs an inverse real FFT: len(inBins)==N/2+1, len(scratch)==N/2, len(output)==N.
func (p *RealFftPlan32) Inverse(inBins []Complex32, scratch []Complex32, output []float32) {
	m := p.half
	x0 := inBins[0].Re
	xm := inBins[m].Re
	scratch[0] = Complex32{Re: 0.5 * (x0 + xm), Im: 0.5 * (x0 - xm)}

	quarter := m / 2
	for k := 1; k < quarter; k++ {
		mk := m - k
		xk := inBins[k]
		xmkC := inBins[mk].Conj()
		fe := Complex32{Re: 0.5 * (xk.Re + xmkC.Re), Im: 0.5 * (xk.Im + xmkC.Im)}
		diff := Complex32{Re: 0.5 * (xk.Re - xmkC.Re), Im: 0.5 * (xk.Im - xmkC.Im)}
		fo := diff.Mul(p.twInv[k])
		scratch[k] = Complex32{Re: fe.Re - fo.Im, Im: fe.Im + fo.Re}
		scratch[mk] = Complex32{Re: fe.Re + fo.Im, Im: -fe.Im + fo.Re}
	}
	xq := inBins[quarter]
	scratch[quarter] = Complex32{Re: xq.Re, Im: -xq.Im}

	p.cfft.Inverse(scratch)
	for k, z := range scratch {
		output[2*k] = z.Re
		output[2*k+1] = z.Im
	}
}

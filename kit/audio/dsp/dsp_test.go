package dsp

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSimdHelpersMatchScalarAcrossLengths(t *testing.T) {
	lengths := []int{0, 1, 3, 4, 7, 8, 15, 1025}
	for _, n := range lengths {
		a := make([]float32, n)
		b := make([]float32, n)
		for i := 0; i < n; i++ {
			a[i] = float32(math.Sin(float64(i)*0.37))*2.5 - 0.1
			b[i] = float32(math.Cos(float64(i)*0.19))*1.7 + 0.3
		}
		if got, want := PeakAbsF32(a), peakAbsF32Scalar(a); got != want {
			t.Fatalf("len=%d PeakAbsF32=%v want %v", n, got, want)
		}
		if got, want := PeakAbsStereoF32(a, b), peakAbsStereoF32Scalar(a, b); got != want {
			t.Fatalf("len=%d PeakAbsStereoF32=%v want %v", n, got, want)
		}

		dSimd := append([]float32(nil), a...)
		dScalar := append([]float32(nil), a...)
		AddIntoF32(dSimd, b)
		addIntoF32Scalar(dScalar, b)
		for i := range dSimd {
			if absF32(dSimd[i]-dScalar[i]) >= 1e-6 {
				t.Fatalf("len=%d AddIntoF32[%d]=%v want %v", n, i, dSimd[i], dScalar[i])
			}
		}

		mSimd := append([]float32(nil), a...)
		mScalar := append([]float32(nil), a...)
		MulAddIntoF32(mSimd, b, 0.73)
		mulAddIntoF32Scalar(mScalar, b, 0.73)
		for i := range mSimd {
			if absF32(mSimd[i]-mScalar[i]) >= 1e-6 {
				t.Fatalf("len=%d MulAddIntoF32[%d]=%v want %v", n, i, mSimd[i], mScalar[i])
			}
		}

		sSimd := make([]float32, n)
		sScalar := make([]float32, n)
		AddArraysIntoF32(sSimd, a, b)
		addArraysIntoF32Scalar(sScalar, a, b)
		for i := range sSimd {
			if sSimd[i] != sScalar[i] {
				t.Fatalf("len=%d AddArraysIntoF32[%d]=%v want %v", n, i, sSimd[i], sScalar[i])
			}
		}
	}
}

func TestCodesRoundTrip(t *testing.T) {
	for raw := int32(0); raw <= 7; raw++ {
		nk, ok := NodeKindFromInt32(raw)
		if !ok || nk.String() == "unknown" {
			t.Fatalf("NodeKindFromInt32(%d) failed", raw)
		}
		bt, ok := BiquadTypeFromInt32(raw)
		if !ok || bt.String() == "unknown" {
			t.Fatalf("BiquadTypeFromInt32(%d) failed", raw)
		}
	}
	if _, ok := NodeKindFromInt32(99); ok {
		t.Fatal("expected invalid NodeKind")
	}
	for raw := int32(0); raw <= 11; raw++ {
		pc, ok := ParamCodeFromInt32(raw)
		if !ok || pc.String() == "unknown" {
			t.Fatalf("ParamCodeFromInt32(%d) failed", raw)
		}
	}
	for raw := int32(0); raw <= 4; raw++ {
		op, ok := AutomationOpFromInt32(raw)
		if !ok || op.String() == "unknown" {
			t.Fatalf("AutomationOpFromInt32(%d) failed", raw)
		}
	}
	for raw := int32(0); raw <= 3; raw++ {
		ot, ok := OscillatorTypeFromInt32(raw)
		if !ok || ot.String() == "unknown" {
			t.Fatalf("OscillatorTypeFromInt32(%d) failed", raw)
		}
	}
}

func TestWavEncodingDecodingAndValidation(t *testing.T) {
	// 16-bit PCM header, clamping, NaN handling, rounding parity with Rust wav.rs
	left := []float32{0.0, 1.0, -1.0, 1.5, -1.5, float32(math.NaN()), 0.5 / 32767.0}
	right := []float32{0.5, -0.5, 0.25, -0.25, 0.0, float32(math.Inf(1)), -0.5 / 32767.0}
	raw, err := EncodeWavI16(left, right, 48000)
	if err != nil {
		t.Fatalf("EncodeWavI16 failed: %v", err)
	}
	if len(raw) != 44+len(left)*4 {
		t.Fatalf("unexpected wav len %d", len(raw))
	}
	if string(raw[0:4]) != "RIFF" || string(raw[8:16]) != "WAVEfmt " || string(raw[36:40]) != "data" {
		t.Fatal("unexpected WAV header tags")
	}
	dec, err := DecodeWavPCM16(raw)
	if err != nil {
		t.Fatalf("DecodeWavPCM16 failed: %v", err)
	}
	if dec.SampleRate != 48000 || dec.Channels != 2 || len(dec.Samples) != len(left)*2 {
		t.Fatalf("unexpected decoded metadata: %+v", dec)
	}
	wantL := []int16{0, 32767, -32767, 32767, -32767, 0, 1}
	for i, w := range wantL {
		if dec.Samples[i*2] != w {
			t.Fatalf("frame %d left=%d want %d", i, dec.Samples[i*2], w)
		}
	}
	if dec.Samples[5*2+1] != 0 || dec.Samples[6*2+1] != -1 {
		t.Fatalf("unexpected right edge samples: %d, %d", dec.Samples[5*2+1], dec.Samples[6*2+1])
	}

	// 32-bit IEEE float exact bit preservation
	fl := []float32{0.25, -0.75, 0.12345679}
	fr := []float32{-0.5, 0.875, -0.9876543}
	fRaw, err := EncodeWavF32(fl, fr, 48000)
	if err != nil {
		t.Fatalf("EncodeWavF32 failed: %v", err)
	}
	fDec, err := DecodeWavF32(fRaw)
	if err != nil {
		t.Fatalf("DecodeWavF32 failed: %v", err)
	}
	if !fDec.IsFloat || fDec.BitsPerSample != 32 || fDec.Channels != 2 || fDec.SampleRate != 48000 {
		t.Fatalf("unexpected float wav metadata: %+v", fDec)
	}
	for i := range fl {
		if math.Float32bits(fDec.Samples[i*2]) != math.Float32bits(fl[i]) ||
			math.Float32bits(fDec.Samples[i*2+1]) != math.Float32bits(fr[i]) {
			t.Fatalf("float32 round-trip bit mismatch at frame %d", i)
		}
	}

	// Mono PCM16 round-trip
	mono := []int16{0, 1000, -1000, 32767, -32768}
	mWav := EncodeWavPCM16(24000, 1, mono)
	mDec, err := DecodeWavPCM16(mWav)
	if err != nil {
		t.Fatalf("mono DecodeWavPCM16 failed: %v", err)
	}
	if mDec.SampleRate != 24000 || mDec.Channels != 1 || len(mDec.Samples) != len(mono) {
		t.Fatalf("mono metadata mismatch: %+v", mDec)
	}
	for i := range mono {
		if mDec.Samples[i] != mono[i] {
			t.Fatalf("mono sample %d=%d want %d", i, mDec.Samples[i], mono[i])
		}
	}

	// Extra odd-sized JUNK chunk before data chunk
	var withJunk bytes.Buffer
	withJunk.Write(mWav[:36])
	withJunk.WriteString("JUNK")
	_ = binary.Write(&withJunk, binary.LittleEndian, uint32(3))
	withJunk.Write([]byte{1, 2, 3, 0}) // 3 bytes + 1 pad byte
	withJunk.Write(mWav[36:])
	jBytes := withJunk.Bytes()
	binary.LittleEndian.PutUint32(jBytes[4:8], uint32(len(jBytes)-8))
	jDec, err := DecodeWavPCM16(jBytes)
	if err != nil || len(jDec.Samples) != len(mono) {
		t.Fatalf("WAV with JUNK chunk decode failed: err=%v dec=%+v", err, jDec)
	}

	// File writing round-trip
	tmpDir := t.TempDir()
	i16Path := filepath.Join(tmpDir, "test_i16.wav")
	f32Path := filepath.Join(tmpDir, "test_f32.wav")
	if err := WriteWavI16(i16Path, fl, fr, 48000); err != nil {
		t.Fatalf("WriteWavI16 failed: %v", err)
	}
	if err := WriteWavF32(f32Path, fl, fr, 48000); err != nil {
		t.Fatalf("WriteWavF32 failed: %v", err)
	}
	diskBytes, err := os.ReadFile(f32Path)
	if err != nil {
		t.Fatalf("read f32 wav: %v", err)
	}
	diskDec, err := DecodeWavF32(diskBytes)
	if err != nil || len(diskDec.Samples) != len(fl)*2 {
		t.Fatalf("disk f32 decode failed: %v", err)
	}

	// Validation errors
	if _, err := DecodeWavPCM16([]byte("short")); err == nil {
		t.Fatal("expected error for short WAV")
	}
	if _, err := DecodeWavPCM16([]byte("NOT_RIFF_WAV_DATA_12345")); err == nil {
		t.Fatal("expected error for invalid magic")
	}
	if _, err := DecodeWavPCM16(fRaw); err == nil {
		t.Fatal("expected error decoding float32 WAV with DecodeWavPCM16")
	}
	if err := WriteWavHeader(&bytes.Buffer{}, 2, 48000, 16, false, 1<<31); err == nil {
		t.Fatal("expected 4 GiB RIFF limit error")
	}
}

func TestAudioParamAutomation(t *testing.T) {
	p := NewAudioParam(0.25)
	p.SetValueAtTime(0.5, 0.01)
	p.LinearRampToValueAtTime(1.5, 0.03)
	p.ExponentialRampToValueAtTime(0.1, 0.06)
	p.SetTargetAtTime(0.8, 0.065, 0.012)
	p.SetValueAtTime(0.4, 0.09)

	rate := 48000.0
	quantum := 128
	buf := make([]float32, quantum)
	eval := p.MakeEvaluator(quantum)
	for startFrame := 0; startFrame < 5120; startFrame += quantum {
		t0 := float64(startFrame) / rate
		eval.Render(t0, quantum, rate, buf)
		for i, val := range buf {
			expected := float32(p.ComputedValue(t0 + float64(i)/rate))
			if absF32(val-expected) >= 1e-4 {
				t.Fatalf("frame %d: got %v want %v", startFrame+i, val, expected)
			}
		}
	}

	// Ramp after SetTarget and same-time tie-break
	p2 := NewAudioParam(0.0)
	p2.SetValueAtTime(2.0, 0.0)
	p2.SetTargetAtTime(0.0, 1.0, 10.0)
	p2.LinearRampToValueAtTime(6.0, 3.0)
	if p2.ComputedValue(1.0) != 2.0 {
		t.Fatalf("t=1 got %v want 2", p2.ComputedValue(1.0))
	}
	if math.Abs(p2.ComputedValue(2.0)-4.0) >= 1e-9 {
		t.Fatalf("t=2 got %v want 4", p2.ComputedValue(2.0))
	}
	if p2.ComputedValue(3.0) != 6.0 {
		t.Fatalf("t=3 got %v want 6", p2.ComputedValue(3.0))
	}

	tie := NewAudioParam(0.0)
	tie.SetValueAtTime(1.0, 1.0)
	tie.SetValueAtTime(2.0, 1.0)
	if tie.ComputedValue(1.0) != 2.0 {
		t.Fatalf("tie break got %v want 2", tie.ComputedValue(1.0))
	}
}

func TestBusAndSpeakerMixing(t *testing.T) {
	b := SilentBus(2, 64)
	if !b.IsSilent || b.ChannelCount() != 2 || b.Count() != 64 {
		t.Fatalf("unexpected SilentBus: silent=%v ch=%d count=%d", b.IsSilent, b.ChannelCount(), b.Count())
	}
	b.Prepare(4, 128, true)
	if b.IsSilent || b.ChannelCount() != 4 || b.Count() != 128 {
		t.Fatalf("unexpected Prepare: silent=%v ch=%d count=%d", b.IsSilent, b.ChannelCount(), b.Count())
	}

	dst := make([]float32, 4)
	// 4 -> 2
	src4 := []float32{1.0, 0.5, 0.25, 0.75}
	MixSpeakersPlanar(src4, 1, 4, dst, 1, 2, 1, false)
	if absF32(dst[0]-0.625) >= 1e-6 || absF32(dst[1]-0.625) >= 1e-6 {
		t.Fatalf("4->2 mismatch: %v", dst[:2])
	}
	// 1 -> 2
	MixSpeakersPlanar([]float32{0.4}, 1, 1, dst, 1, 2, 1, false)
	if absF32(dst[0]-0.4) >= 1e-6 || absF32(dst[1]-0.4) >= 1e-6 {
		t.Fatalf("1->2 mismatch: %v", dst[:2])
	}
	// 6 -> 1
	src6 := []float32{1.0, 1.0, 0.5, 0.9, 0.2, 0.4}
	MixSpeakersPlanar(src6, 1, 6, dst, 1, 1, 1, false)
	want := frac1Sqrt2F32*2.0 + 0.5 + 0.5*0.6
	if absF32(dst[0]-want) >= 1e-6 {
		t.Fatalf("6->1 got %v want %v", dst[0], want)
	}

	// Vector length parity against scalar single-sample invocations
	count := 131
	stride := 136
	pairs := [][2]int{{1, 2}, {1, 4}, {1, 6}, {2, 4}, {2, 6}, {4, 6}, {2, 1}, {4, 1}, {6, 1}, {4, 2}, {6, 2}, {6, 4}, {2, 2}}
	for _, pair := range pairs {
		sc, dc := pair[0], pair[1]
		src := make([]float32, sc*stride)
		for c := 0; c < sc; c++ {
			for i := 0; i < count; i++ {
				src[c*stride+i] = float32(math.Sin(float64(i)*0.13+float64(c)*0.7)) * 0.5
			}
		}
		d := make([]float32, dc*stride)
		for c := 0; c < dc; c++ {
			for i := 0; i < count; i++ {
				d[c*stride+i] = float32(math.Cos(float64(i)*0.09-float64(c)*0.3)) * 0.2
			}
		}
		dRef := append([]float32(nil), d...)
		MixSpeakersPlanar(src, stride, sc, d, stride, dc, count, true)
		sOne := make([]float32, sc)
		dOne := make([]float32, dc)
		for i := 0; i < count; i++ {
			for c := 0; c < sc; c++ {
				sOne[c] = src[c*stride+i]
			}
			for c := 0; c < dc; c++ {
				dOne[c] = dRef[c*stride+i]
			}
			MixSpeakersPlanar(sOne, 1, sc, dOne, 1, dc, 1, true)
			for c := 0; c < dc; c++ {
				if absF32(d[c*stride+i]-dOne[c]) >= 1e-6 {
					t.Fatalf("sc=%d dc=%d c=%d i=%d got %v want %v", sc, dc, c, i, d[c*stride+i], dOne[c])
				}
			}
		}
	}
}

func TestFFTRoundTripAndDFTParity(t *testing.T) {
	n := 64
	plan := NewRealFftPlan32(n)
	input := make([]float32, n)
	for i := range input {
		input[i] = float32(math.Sin(0.37*float64(i)) + 0.5*math.Cos(0.19*float64(i)))
	}
	scratch := make([]Complex32, n/2)
	bins := make([]Complex32, n/2+1)
	plan.Forward(input, scratch, bins)

	for k, actual := range bins {
		re, im := 0.0, 0.0
		for idx, x := range input {
			angle := -2.0 * math.Pi * float64(k) * float64(idx) / float64(n)
			re += float64(x) * math.Cos(angle)
			im += float64(x) * math.Sin(angle)
		}
		if math.Abs(float64(actual.Re)-re) >= 1e-4 || math.Abs(float64(actual.Im)-im) >= 1e-4 {
			t.Fatalf("bin %d mismatch: got (%v,%v) want (%v,%v)", k, actual.Re, actual.Im, re, im)
		}
	}

	recovered := make([]float32, n)
	plan.Inverse(bins, scratch, recovered)
	for i := range input {
		if absF32(input[i]-recovered[i]) >= 1e-5 {
			t.Fatalf("real FFT roundtrip[%d]: %v vs %v", i, input[i], recovered[i])
		}
	}

	// Complex FFT64 roundtrip
	n64 := 128
	plan64 := NewFftPlan64(n64)
	orig := make([]Complex64, n64)
	for i := range orig {
		orig[i] = Complex64{Re: math.Sin(float64(i) * 0.2), Im: math.Cos(float64(i) * 0.13)}
	}
	buf := append([]Complex64(nil), orig...)
	plan64.Forward(buf)
	plan64.Inverse(buf)
	for i := range orig {
		if math.Abs(orig[i].Re-buf[i].Re) >= 1e-12 || math.Abs(orig[i].Im-buf[i].Im) >= 1e-12 {
			t.Fatalf("FFT64 roundtrip[%d] mismatch", i)
		}
	}
}

func TestBiquadCookbookAll8Types(t *testing.T) {
	mag := func(c BiquadCoefficients, w float64) float64 {
		re, im := c.Response(w)
		return math.Hypot(re, im)
	}
	sr := 48000.0
	for _, q := range []float64{0.3, 1.0, 5.0, 12.0} {
		lp := ComputeBiquadCoefficients(BiquadLowpass, 1000.0, q, 0.0, sr)
		if math.Abs(mag(lp, 0.0)-1.0) >= 1e-9 || mag(lp, math.Pi) >= 1e-9 {
			t.Fatalf("lowpass q=%v failed", q)
		}
		hp := ComputeBiquadCoefficients(BiquadHighpass, 1000.0, q, 0.0, sr)
		if mag(hp, 0.0) >= 1e-9 || math.Abs(mag(hp, math.Pi)-1.0) >= 1e-9 {
			t.Fatalf("highpass q=%v failed", q)
		}
	}
	w0 := 2.0 * math.Pi * 1000.0 / sr
	bp := ComputeBiquadCoefficients(BiquadBandpass, 1000.0, 2.0, 0.0, sr)
	if mag(bp, 0.0) >= 1e-6 || mag(bp, math.Pi) >= 1e-6 || !(mag(bp, w0) > mag(bp, w0*2.0) && mag(bp, w0) > mag(bp, w0*0.5)) {
		t.Fatal("bandpass response failed")
	}
	notch := ComputeBiquadCoefficients(BiquadNotch, 1000.0, 2.0, 0.0, sr)
	if mag(notch, w0) >= 0.2 || math.Abs(mag(notch, 0.0)-1.0) >= 1e-6 || math.Abs(mag(notch, math.Pi)-1.0) >= 1e-6 {
		t.Fatal("notch response failed")
	}
	ap := ComputeBiquadCoefficients(BiquadAllpass, 1000.0, 1.0, 0.0, sr)
	for k := 1; k < 10; k++ {
		if math.Abs(mag(ap, float64(k)*0.3)-1.0) >= 1e-6 {
			t.Fatalf("allpass magnitude not unity at k=%d", k)
		}
	}
	pk0 := ComputeBiquadCoefficients(BiquadPeaking, 1200.0, 1.0, 0.0, sr)
	if math.Abs(mag(pk0, 0.5)-1.0) >= 1e-9 {
		t.Fatal("peaking 0dB not unity")
	}
	ls := ComputeBiquadCoefficients(BiquadLowshelf, 500.0, 1.0, 12.0, sr)
	if !(mag(ls, 0.0) > 3.5 && math.Abs(mag(ls, math.Pi)-1.0) < 0.05) {
		t.Fatal("lowshelf response failed")
	}
	hs := ComputeBiquadCoefficients(BiquadHighshelf, 4000.0, 1.0, 12.0, sr)
	if !(mag(hs, math.Pi) > 3.5 && math.Abs(mag(hs, 0.0)-1.0) < 0.05) {
		t.Fatal("highshelf response failed")
	}

	// Stereo block processing parity against BiquadState
	count := 131
	inBuf := make([]float32, count*2)
	for i := 0; i < count; i++ {
		inBuf[i] = float32(math.Sin(float64(i)*0.17)) * 0.6
		inBuf[count+i] = float32(math.Cos(float64(i)*0.29)) * 0.5
	}
	for ftype := BiquadLowpass; ftype <= BiquadAllpass; ftype++ {
		node := NewBiquadNode()
		node.FilterType = ftype
		node.Frequency.SetValue(1200.0)
		node.Q.SetValue(1.5)
		node.Gain.SetValue(6.0)
		fe := node.Frequency.MakeEvaluator(count)
		qe := node.Q.MakeEvaluator(count)
		ge := node.Gain.MakeEvaluator(count)
		de := node.Detune.MakeEvaluator(count)
		out := make([]float32, count*2)
		node.ProcessBlock(inBuf, count, 2, false, out, count, count, 0, sr, &fe, &qe, &ge, &de)

		coeffs := ComputeBiquadCoefficients(ftype, 1200.0, 1.5, 6.0, sr)
		var stL, stR BiquadState
		for i := 0; i < count; i++ {
			refL := float32(stL.Process(float64(inBuf[i]), coeffs))
			refR := float32(stR.Process(float64(inBuf[count+i]), coeffs))
			if absF32(out[i]-refL) >= 1e-6 || absF32(out[count+i]-refR) >= 1e-6 {
				t.Fatalf("biquad type=%v sample=%d mismatch", ftype, i)
			}
		}
	}
}

func TestOscillatorHarmonicAccuracyAndNaNSafety(t *testing.T) {
	sr := 48000.0
	count := 2048
	cases := []struct {
		typ  OscillatorType
		freq float64
	}{
		{OscSine, 440.0},
		{OscSquare, 220.0},
		{OscSawtooth, 110.0},
		{OscTriangle, 330.0},
	}
	for _, tc := range cases {
		st := NewOscillatorState()
		actual := make([]float32, count)
		st.RenderConstant(tc.typ, tc.freq, sr, actual)

		nyquist := sr * 0.5
		rawHarmonics := min(max(int(nyquist/tc.freq), 1), oscMaxHarmonics)
		bucket := ((rawHarmonics + 3) / 4) * 4
		if tc.typ == OscSine {
			bucket = 1
		}

		maxErr := 0.0
		for i, sample := range actual {
			phase := math.Mod(float64(i+1)*tc.freq/sr, 1.0)
			theta := 2.0 * math.Pi * phase
			var expected float64
			switch tc.typ {
			case OscSine:
				expected = math.Sin(theta)
			case OscSquare:
				for k := 1; k <= bucket; k += 2 {
					expected += (4.0 / (math.Pi * float64(k))) * math.Sin(float64(k)*theta)
				}
			case OscSawtooth:
				for k := 1; k <= bucket; k++ {
					sign := 1.0
					if k%2 == 0 {
						sign = -1.0
					}
					expected += (2.0 / math.Pi) * sign / float64(k) * math.Sin(float64(k)*theta)
				}
			case OscTriangle:
				sign := 1.0
				for k := 1; k <= bucket; k += 2 {
					expected += (8.0 / (math.Pi * math.Pi)) * sign / float64(k*k) * math.Sin(float64(k)*theta)
					sign = -sign
				}
			}
			if err := math.Abs(float64(sample) - expected); err > maxErr {
				maxErr = err
			}
		}
		tol := 3e-3
		if tc.typ == OscSine {
			tol = 1e-5
		}
		if maxErr >= tol {
			t.Fatalf("%v maxErr=%v >= %v", tc.typ, maxErr, tol)
		}
	}

	// NaN / Inf / negative safety
	st := NewOscillatorState()
	for _, p := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -1e-30, 1.0 - 1e-17, 1.0} {
		st.SetPhase(p)
		ph := st.Phase()
		if math.IsNaN(ph) || math.IsInf(ph, 0) || ph < 0.0 || ph >= 1.0 {
			t.Fatalf("invalid phase %v after SetPhase(%v)", ph, p)
		}
	}
	out := make([]float32, 64)
	for _, freq := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), sr - 1e-11, -1e-30, 1e-300} {
		for _, typ := range []OscillatorType{OscSine, OscSawtooth} {
			st.RenderConstant(typ, freq, sr, out)
			for _, x := range out {
				if !compIsFinite(x) {
					t.Fatalf("non-finite output for freq=%v", freq)
				}
			}
		}
	}
	nasty := []float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1)), float32(sr), -1e-30, 440.0, 1e-30}
	fmOut := make([]float32, len(nasty))
	for _, typ := range []OscillatorType{OscSine, OscSawtooth} {
		st.Render(typ, nasty, sr, fmOut)
		for _, x := range fmOut {
			if !compIsFinite(x) {
				t.Fatalf("non-finite FM output for type=%v", typ)
			}
		}
	}
}

func TestPannerEqualPowerAndStereoLaws(t *testing.T) {
	l, r := PannerGains(0.0, false)
	if math.Abs(l-r) >= 1e-12 || math.Abs(l*l+r*r-1.0) >= 1e-9 || math.Abs(l-1.0/math.Sqrt2) >= 1e-9 {
		t.Fatalf("mono center pan gains wrong: (%v, %v)", l, r)
	}
	sl, sr := ApplyPannerStereo(0.0, 0.4, 0.6)
	if math.Abs(sl-0.4) >= 1e-9 || math.Abs(sr-0.6) >= 1e-9 {
		t.Fatalf("stereo center pan wrong: (%v, %v)", sl, sr)
	}
	pl, pr := ApplyPannerStereo(0.5, 1.0, 0.0)
	gl, gr := PannerGains(0.5, true)
	if math.Abs(pl-gl) >= 1e-9 || math.Abs(pr-gr) >= 1e-9 {
		t.Fatalf("stereo right pan wrong: (%v, %v) vs (%v, %v)", pl, pr, gl, gr)
	}
}

func TestBufferSourceInvertedStopAndLooping(t *testing.T) {
	node := NewBufferSourceNode()
	ch := make([]float32, 256)
	fillF32(ch, 0.5)
	node.Buffer = NewSampleBufferFromChannels([][]float32{ch}, 48000.0)
	node.ScheduleStart(100, 0.0, 48000.0)
	node.ScheduleStop(50)
	rEval := node.PlaybackRate.MakeEvaluator(128)
	dEval := node.Detune.MakeEvaluator(128)
	out := make([]float32, 128)
	silent := node.ProcessBlock(out, 128, 128, 0, 48000.0, &rEval, &dEval)
	if !silent || !node.IsExhausted {
		t.Fatalf("expected silent & exhausted on inverted window, got silent=%v exhausted=%v", silent, node.IsExhausted)
	}

	// Looping ramp buffer
	loopNode := NewBufferSourceNode()
	ramp := []float32{0.1, 0.2, 0.3, 0.4}
	loopNode.Buffer = NewSampleBufferFromChannels([][]float32{ramp}, 48000.0)
	loopNode.LoopEnabled = true
	loopNode.ScheduleStart(0, 0.0, 48000.0)
	rEval2 := loopNode.PlaybackRate.MakeEvaluator(16)
	dEval2 := loopNode.Detune.MakeEvaluator(16)
	out2 := make([]float32, 16)
	if loopNode.ProcessBlock(out2, 16, 16, 0, 48000.0, &rEval2, &dEval2) {
		t.Fatal("looping buffer source unexpectedly silent")
	}
	for i := 0; i < 16; i++ {
		if out2[i] != ramp[i%4] {
			t.Fatalf("loop[%d]=%v want %v", i, out2[i], ramp[i%4])
		}
	}

	// CubicHermite midpoint on linear ramp
	if got := CubicHermite(0, 1, 2, 3, 0.5); absF32(got-1.5) >= 1e-6 {
		t.Fatalf("CubicHermite=%v want 1.5", got)
	}
}

func TestCompressorAttenuatesLoudMoreThanQuiet(t *testing.T) {
	rms := func(xs []float32) float32 {
		var s float32
		for _, x := range xs {
			s += x * x
		}
		return float32(math.Sqrt(float64(s) / float64(len(xs))))
	}
	runSine := func(amp float32) []float32 {
		sr := 48000.0
		comp := NewDynamicsCompressor(sr, 2)
		n := int(0.5 * sr)
		sig := make([]float32, n)
		for i := range sig {
			sig[i] = amp * float32(math.Sin(2.0*math.Pi*300.0*float64(i)/sr))
		}
		out := make([]float32, n)
		outR := make([]float32, 128)
		for i := 0; i < n; i += 128 {
			cnt := min(128, n-i)
			sl := sig[i : i+cnt]
			comp.ProcessStereoRaw(sl, sl, out[i:i+cnt], outR[:cnt], cnt, -24.0, 30.0, 12.0, 0.003, 0.25)
		}
		return out
	}

	quiet := runSine(0.05)
	loud := runSine(0.9)
	quietTail := quiet[len(quiet)*3/4:]
	loudTail := loud[len(loud)*3/4:]
	if !(rms(quietTail)/0.05 > rms(loudTail)/0.9) {
		t.Fatalf("expected compression: quiet gain=%v loud gain=%v", rms(quietTail)/0.05, rms(loudTail)/0.9)
	}
	hot := runSine(1.0)
	for i, x := range hot {
		if !compIsFinite(x) || absF32(x) >= 1.5 {
			t.Fatalf("hot sample %d out of bounds: %v", i, x)
		}
	}
}

func TestConvolverUPOLSMatchesDirectConvolution(t *testing.T) {
	directConvolve := func(input, kernel []float32) []float32 {
		out := make([]float32, len(input))
		for n := range input {
			var s float32
			limit := min(len(kernel), n+1)
			for k := 0; k < limit; k++ {
				s += input[n-k] * kernel[k]
			}
			out[n] = s
		}
		return out
	}

	blockSize := 256
	partitions := 10
	irLen := blockSize*partitions - 37
	ir := make([]float32, irLen)
	for i := range ir {
		ir[i] = float32((math.Sin(float64(i)*0.27) + 0.35*math.Cos(float64(i)*0.083)) * math.Exp(-float64(i)/420.0))
	}
	n := blockSize * 20
	input := make([]float32, n)
	for i := range input {
		if i < blockSize*12 || i >= blockSize*14 {
			input[i] = float32(0.45*math.Sin(float64(i)*0.19) + 0.3*math.Cos(float64(i)*0.041))
		}
	}

	engine := NewConvolutionEngine(ir, blockSize)
	chunk := 128
	produced := make([]float32, n)
	for off := 0; off < n; off += chunk {
		ln := min(chunk, n-off)
		engine.Process(input[off:off+ln], produced[off:off+ln])
	}
	ref := directConvolve(input, ir)
	latency := blockSize - chunk
	var maxErr float32
	for i := 0; i < n-latency; i++ {
		if e := absF32(produced[i+latency] - ref[i]); e > maxErr {
			maxErr = e
		}
	}
	if maxErr >= 2e-3 {
		t.Fatalf("UPOLS maxErr=%v >= 2e-3", maxErr)
	}

	// Normalization scale hand-computed parity
	ch := make([]float32, 100)
	fillF32(ch, 0.1)
	scale := ConvolverNormalizationScale([][]float32{ch}, 44100.0)
	expected := float32((1.0 / 0.1) * 0.00125)
	if absF32(scale-expected)/expected >= 1e-3 {
		t.Fatalf("scale=%v want %v", scale, expected)
	}
	silent := make([]float32, 50)
	sScale := ConvolverNormalizationScale([][]float32{silent}, 44100.0)
	if !compIsFinite(sScale) || sScale <= 0 {
		t.Fatalf("invalid silent scale=%v", sScale)
	}
}

func TestLoudnessOversamplerLimiterAndListen(t *testing.T) {
	sineWave := func(freq, levelDB, seconds float64) ([]float32, []float32) {
		a := math.Pow(10.0, levelDB/20.0)
		n := int(seconds * SampleRate)
		x := make([]float32, n)
		for i := range x {
			x[i] = float32(a * math.Sin(2.0*math.Pi*freq*float64(i)/SampleRate))
		}
		return x, append([]float32(nil), x...)
	}

	// EBU Tech 3341 integrated loudness (-23 LUFS and -20 LUFS)
	for _, level := range []float64{-23.0, -20.0} {
		l, r := sineWave(1000.0, level, 10.0)
		measured, ok := LoudnessIntegrated(l, r, 0, -1)
		if !ok || math.Abs(measured-level) >= 0.1 {
			t.Fatalf("LoudnessIntegrated level=%v got (%v, %v)", level, measured, ok)
		}
	}

	// 4x True Peak
	nTP := 48000
	xTP := make([]float32, nTP)
	for i := range xTP {
		xTP[i] = float32(0.5 * math.Sin(2.0*math.Pi*12000.0*float64(i)/48000.0+math.Pi/4.0))
	}
	tp := LoudnessTruePeak(xTP, xTP, 0, -1)
	if math.Abs(tp-20.0*math.Log10(0.5)) >= 0.3 {
		t.Fatalf("TruePeak=%v want ~%v", tp, 20.0*math.Log10(0.5))
	}

	// Oversampler envelope matches phases
	nEnv := 20000
	envL := make([]float32, nEnv)
	envR := make([]float32, nEnv)
	for i := 0; i < nEnv; i++ {
		ts := float64(i) / 48000.0
		envL[i] = float32(0.6*math.Sin(2.0*math.Pi*9500.0*ts+0.4) + 0.3*math.Sin(2.0*math.Pi*310.0*ts))
		envR[i] = float32(0.5*math.Cos(2.0*math.Pi*11200.0*ts+0.9) - 0.25*math.Sin(2.0*math.Pi*520.0*ts))
	}
	actualEnv := OversamplerEnvelope(envL, envR)
	lp := OversamplerPhases(envL)
	rp := OversamplerPhases(envR)
	tail := nEnv - 6
	var maxDiff float32
	for i := 0; i < nEnv; i++ {
		ref := maxF32(absF32(envL[i]), absF32(envR[i]))
		if i < tail {
			for p := 0; p < 4; p++ {
				ref = maxF32(ref, maxF32(absF32(lp[p][i+6]), absF32(rp[p][i+6])))
			}
		}
		if d := absF32(actualEnv[i] - ref); d > maxDiff {
			maxDiff = d
		}
	}
	if maxDiff >= 1e-6 {
		t.Fatalf("OversamplerEnvelope maxDiff=%v", maxDiff)
	}

	// Limiter holds ceiling
	limL, limR := sineWave(440.0, -20.0, 2.0)
	for i := 40000; i < 50000; i++ {
		limL[i] *= 10.0
		limR[i] *= 10.0
	}
	ceiling := float32(math.Pow(10.0, -3.0/20.0))
	outL, outR, limited := LimiterLimited(limL, limR, ceiling, 0.005, 0.05)
	if !limited {
		t.Fatal("expected LimiterLimited to engage")
	}
	rep := MeasureLoudness(outL, outR)
	if rep.TruePeakDBTP > -3.0+0.05 {
		t.Fatalf("limited true peak %v exceeded -3 dBTP", rep.TruePeakDBTP)
	}

	// HannWindow
	w := HannWindow(8)
	wantHann := []float32{0.0, 0.14644662, 0.5, 0.8535534, 1.0, 0.8535534, 0.5, 0.14644662}
	for i := range wantHann {
		if absF32(w[i]-wantHann[i]) >= 1e-6 {
			t.Fatalf("HannWindow[%d]=%v want %v", i, w[i], wantHann[i])
		}
	}

	// DetectOnsets on synthetic impulses
	rate := 48000.0
	mono := make([]float32, int(rate*2.0))
	targets := []float64{0.3, 0.55, 0.9, 1.2, 1.5}
	for _, tgt := range targets {
		start := int(tgt * rate)
		for k := 0; k < 800 && start+k < len(mono); k++ {
			env := float32(math.Exp(-float64(k) / 160.0))
			s := float32(math.Sin(float64(k)*0.25)*0.8 + math.Sin(float64(k)*0.7)*0.4)
			mono[start+k] += env * s
		}
	}
	onsets := DetectOnsets(mono, rate)
	if len(onsets) != len(targets) {
		t.Fatalf("DetectOnsets got %v want %d targets", onsets, len(targets))
	}
	for _, tgt := range targets {
		found := false
		for _, o := range onsets {
			if math.Abs(o-tgt) < 0.015 {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("missing onset near %v in %v", tgt, onsets)
		}
	}

	// SpectrogramRGBA 1 kHz tone
	sine1k := make([]float32, int(rate))
	for i := range sine1k {
		sine1k[i] = float32(math.Sin(2.0 * math.Pi * 1000.0 * float64(i) / rate))
	}
	width, height := 32, 64
	pixels, ok := SpectrogramRGBA(sine1k, sine1k, rate, 0.0, 1.0, width, height)
	if !ok || len(pixels) != width*height*4 {
		t.Fatalf("SpectrogramRGBA failed: ok=%v len=%d", ok, len(pixels))
	}
	col := width / 2
	maxRow, maxSum := 0, uint32(0)
	for r := 0; r < height; r++ {
		o := (r*width + col) * 4
		sum := uint32(pixels[o]) + uint32(pixels[o+1]) + uint32(pixels[o+2])
		if sum > maxSum {
			maxSum = sum
			maxRow = r
		}
	}
	if maxSum <= 500 || maxRow <= 10 || maxRow >= height-10 {
		t.Fatalf("unexpected 1kHz spectrogram peak: row=%d sum=%d", maxRow, maxSum)
	}
}

func TestProjectSoundParseAndRender(t *testing.T) {
	if got := SiblingWavPath("/tmp/out/v1.2.wav", "effects"); got != filepath.Join("/tmp/out", "v1.2.effects.wav") {
		t.Fatalf("SiblingWavPath=%q", got)
	}
	if got := SiblingWavPath("/tmp/out/page.mp4", "sound"); got != filepath.Join("/tmp/out", "page.sound.wav") {
		t.Fatalf("SiblingWavPath=%q", got)
	}

	specJSON := `{
		"voice": [{ "src": "vo.wav", "draw": null, "at": 0.6, "gain": 0, "fadeIn": 0, "fadeOut": 0, "from": 0.1, "length": 0.3, "loop": false, "duck": null }],
		"music": [{ "src": null, "draw": 0, "at": 0, "gain": -3, "fadeIn": 0, "fadeOut": 0, "from": 0, "length": null, "loop": false, "duck": 8 }],
		"effects": [],
		"events": 1,
		"master": { "loudness": -20, "peak": -3 }
	}`
	spec, err := ParseProjectSoundJSON(specJSON)
	if err != nil {
		t.Fatalf("ParseProjectSoundJSON failed: %v", err)
	}
	if len(spec.Voice) != 1 || len(spec.Music) != 1 || spec.Music[0].Duck == nil || *spec.Music[0].Duck != 8.0 {
		t.Fatalf("unexpected parsed spec: %+v", spec)
	}

	makeSine := func(freq float64, level float32, secs float64) StereoSource {
		n := int(secs * SampleRate)
		ch := make([]float32, n)
		for i := range ch {
			ch[i] = level * float32(math.Sin(2.0*math.Pi*freq*float64(i)/SampleRate))
		}
		return StereoSource{Left: ch, Right: append([]float32(nil), ch...)}
	}
	vo := makeSine(880.0, 0.5, 0.5)
	mu := makeSine(220.0, 0.4, 1.5)
	ev := makeSine(3000.0, 0.3, 1.5)

	dir := t.TempDir()
	base := filepath.Join(dir, "v1.2.mp4")
	out, err := RenderProjectSound(
		spec,
		1.5,
		base,
		true,
		true,
		[]FileSource{{Key: "vo.wav", Source: vo}},
		[]DrawnClipSource{{DrawIndex: 0, Source: mu}},
		&ev,
	)
	if err != nil {
		t.Fatalf("RenderProjectSound failed: %v", err)
	}
	if _, err := os.Stat(out.MasterPath); err != nil {
		t.Fatalf("master wav missing: %v", err)
	}
	if len(out.StemPaths) != 3 || len(out.Waves) != 4 || len(out.Waves["master"]) != 2000 {
		t.Fatalf("unexpected render output: stems=%d waves=%d", len(out.StemPaths), len(out.Waves))
	}

	// Empty project sound returns typed error
	emptySpec, err := ParseProjectSoundJSON(`{"voice":[],"music":[],"effects":[],"events":0,"master":{"loudness":null,"peak":-1}}`)
	if err != nil {
		t.Fatalf("parse empty spec: %v", err)
	}
	_, err = RenderProjectSound(emptySpec, 1.0, filepath.Join(dir, "empty.mp4"), false, true, nil, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "nothing in it") {
		t.Fatalf("expected empty project sound error, got %v", err)
	}
}

func TestAudioGraphRenderingCyclesAndStreaming(t *testing.T) {
	// Spec validation
	if err := ValidateGraphSpec(0, 128, 48000.0, "ctx"); err == nil {
		t.Fatal("expected error for 0 channels")
	}
	if err := ValidateGraphSpec(2, 128, 100.0, "ctx"); err == nil {
		t.Fatal("expected error for invalid sampleRate")
	}

	// Sine -> Gain -> Destination
	sr := 48000.0
	g := NewAudioGraph(2, int(sr), sr)
	osc := g.CreateNode(NodeOscillator)
	if err := g.SetOscillatorType(osc, OscSine); err != nil {
		t.Fatal(err)
	}
	pFreq, _ := g.Param(osc, ParamFrequency)
	pFreq.SetValue(440.0)
	gain := g.CreateNode(NodeGain)
	pGain, _ := g.Param(gain, ParamGain)
	pGain.SetValue(0.5)
	_ = g.Connect(osc, gain)
	_ = g.Connect(gain, DestinationID)
	_ = g.ScheduleStart(osc, 0.0, 0.0)

	res := g.Render()
	if len(res) != 2 || len(res[0]) != int(sr) {
		t.Fatalf("unexpected render shape: %dx%d", len(res), len(res[0]))
	}
	var sumSq float64
	for _, x := range res[0] {
		sumSq += float64(x) * float64(x)
	}
	rms := math.Sqrt(sumSq / float64(len(res[0])))
	wantRMS := 0.5 / math.Sqrt2
	if math.Abs(rms-wantRMS) >= 0.01 {
		t.Fatalf("RMS=%v want %v", rms, wantRMS)
	}

	// Error prefixes match Rust
	if err := g.SetLoop(gain, true); err == nil || !strings.HasPrefix(err.Error(), "loop: node ") {
		t.Fatalf("unexpected SetLoop error: %v", err)
	}
	if err := g.Connect(gain, 999); err == nil || !strings.HasPrefix(err.Error(), "connect: no node 999") {
		t.Fatalf("unexpected Connect error: %v", err)
	}

	// Feedback delay cycle geometric decay
	delaySamples := 480
	total := 4800
	gd := NewAudioGraph(1, total, sr)
	bufID := gd.CreateBuffer(1, total, sr)
	impulse := make([]float32, total)
	impulse[0] = 1.0
	if err := gd.FillBufferChannel(bufID, 0, impulse); err != nil {
		t.Fatal(err)
	}
	src := gd.CreateNode(NodeBufferSource)
	_ = gd.SetSourceBuffer(src, gd.Buffer(bufID))
	delay, err := gd.CreateDelay(1.0)
	if err != nil {
		t.Fatal(err)
	}
	pDelay, _ := gd.Param(delay, ParamDelayTime)
	pDelay.SetValue(float64(delaySamples) / sr)
	fb := gd.CreateNode(NodeGain)
	pFb, _ := gd.Param(fb, ParamGain)
	pFb.SetValue(0.5)

	_ = gd.Connect(src, delay)
	_ = gd.Connect(delay, fb)
	_ = gd.Connect(fb, delay)
	_ = gd.Connect(delay, DestinationID)
	_ = gd.ScheduleStart(src, 0.0, 0.0)

	outDelay := gd.Render()
	for k := 1; k <= 6; k++ {
		expected := float32(math.Pow(0.5, float64(k-1)))
		actual := outDelay[0][k*delaySamples]
		if absF32(actual-expected) >= 1e-4 {
			t.Fatalf("feedback echo %d: got %v want %v", k, actual, expected)
		}
	}

	// Full multi-node pipeline with Biquad, Panner, Compressor, Convolver, and Param modulation
	full := NewAudioGraph(2, 4096, sr)
	carrier := full.CreateNode(NodeOscillator)
	lfo := full.CreateNode(NodeOscillator)
	lfoGain := full.CreateNode(NodeGain)
	flt := full.CreateNode(NodeBiquad)
	pan := full.CreateNode(NodePanner)
	comp := full.CreateNode(NodeCompressor)
	conv := full.CreateNode(NodeConvolver)

	pLfoFreq, _ := full.Param(lfo, ParamFrequency)
	pLfoFreq.SetValue(10.0)
	pLfoGain, _ := full.Param(lfoGain, ParamGain)
	pLfoGain.SetValue(50.0)
	_ = full.Connect(lfo, lfoGain)
	if err := full.ConnectParam(lfoGain, carrier, ParamFrequency); err != nil {
		t.Fatal(err)
	}
	_ = full.SetBiquadType(flt, BiquadLowpass)
	pFltFreq, _ := full.Param(flt, ParamFrequency)
	pFltFreq.SetValue(1200.0)
	pPan, _ := full.Param(pan, ParamPan)
	pPan.SetValue(0.3)

	irID := full.CreateBuffer(1, 256, sr)
	irData := make([]float32, 256)
	irData[0] = 1.0
	_ = full.FillBufferChannel(irID, 0, irData)
	_ = full.SetSourceBuffer(conv, full.Buffer(irID))
	_ = full.SetNormalize(conv, false)

	_ = full.Connect(carrier, flt)
	_ = full.Connect(flt, pan)
	_ = full.Connect(pan, comp)
	_ = full.Connect(comp, conv)
	_ = full.Connect(conv, DestinationID)
	_ = full.ScheduleStart(carrier, 0.0, 0.0)
	_ = full.ScheduleStart(lfo, 0.0, 0.0)

	renderedID := full.RenderToBuffer()
	renderedBuf := full.Buffer(renderedID)
	if renderedBuf == nil || renderedBuf.NumberOfChannels() != 2 || renderedBuf.Length() != 4096 {
		t.Fatal("RenderToBuffer failed")
	}
	ch0 := renderedBuf.CopyChannel(0)
	if PeakAbsF32(ch0) < 1e-4 {
		t.Fatal("expected non-silent multi-node graph output")
	}
}

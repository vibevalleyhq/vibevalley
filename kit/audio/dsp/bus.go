package dsp

import "math"

const frac1Sqrt2F32 = float32(1.0 / math.Sqrt2)

// Bus holds a multi-channel planar audio block with silence tracking.
type Bus struct {
	Channels [][]float32
	IsSilent bool
}

// NewBus allocates a non-silent Bus with max(1, channelCount) channels of count samples.
func NewBus(channelCount, count int) *Bus {
	n := max(channelCount, 1)
	chs := make([][]float32, n)
	for i := range chs {
		chs[i] = make([]float32, count)
	}
	return &Bus{Channels: chs, IsSilent: false}
}

// SilentBus allocates a Bus marked as silent.
func SilentBus(channelCount, count int) *Bus {
	b := NewBus(channelCount, count)
	b.IsSilent = true
	return b
}

// ChannelCount returns the number of channels in the bus.
func (b *Bus) ChannelCount() int {
	return len(b.Channels)
}

// Count returns the frame count per channel.
func (b *Bus) Count() int {
	if len(b.Channels) == 0 {
		return 0
	}
	return len(b.Channels[0])
}

// Prepare resizes the bus to channelCount x count, optionally zeroing samples, and marks it non-silent.
func (b *Bus) Prepare(channelCount, count int, zero bool) {
	n := max(channelCount, 1)
	b.IsSilent = false
	if len(b.Channels) > n {
		b.Channels = b.Channels[:n]
	}
	for i := range b.Channels {
		if len(b.Channels[i]) != count {
			b.Channels[i] = resizeF32(b.Channels[i], count)
		}
		if zero {
			clear(b.Channels[i])
		}
	}
	for len(b.Channels) < n {
		b.Channels = append(b.Channels, make([]float32, count))
	}
}

// SetSilent resizes the bus to channelCount x count and marks it silent.
func (b *Bus) SetSilent(channelCount, count int) {
	n := max(channelCount, 1)
	b.IsSilent = true
	if len(b.Channels) > n {
		b.Channels = b.Channels[:n]
	}
	for i := range b.Channels {
		if len(b.Channels[i]) != count {
			b.Channels[i] = resizeF32(b.Channels[i], count)
		}
	}
	for len(b.Channels) < n {
		b.Channels = append(b.Channels, make([]float32, count))
	}
}

func resizeF32(s []float32, n int) []float32 {
	if cap(s) >= n {
		prev := len(s)
		s = s[:n]
		if n > prev {
			clear(s[prev:])
		}
		return s
	}
	out := make([]float32, n)
	copy(out, s)
	return out
}

func addScaledSum2(dst, a, b []float32, scale float32) {
	n := min(len(dst), min(len(a), len(b)))
	i := 0
	for i+4 <= n {
		d := dst[i : i+4 : i+4]
		sa := a[i : i+4 : i+4]
		sb := b[i : i+4 : i+4]
		d[0] += scale * (sa[0] + sb[0])
		d[1] += scale * (sa[1] + sb[1])
		d[2] += scale * (sa[2] + sb[2])
		d[3] += scale * (sa[3] + sb[3])
		i += 4
	}
	for ; i < n; i++ {
		dst[i] += scale * (a[i] + b[i])
	}
}

func addScaledSum4(dst, a, b, c, dIn []float32, scale float32) {
	n := min(len(dst), min(len(a), min(len(b), min(len(c), len(dIn)))))
	for i := 0; i < n; i++ {
		dst[i] += scale * (a[i] + b[i] + c[i] + dIn[i])
	}
}

func addChPlusScaledSum2(dst, ch, a, b []float32, scale float32) {
	n := min(len(dst), min(len(ch), min(len(a), len(b))))
	for i := 0; i < n; i++ {
		dst[i] += ch[i] + scale*(a[i]+b[i])
	}
}

func addChPlusScaled(dst, ch, s []float32, scale float32) {
	n := min(len(dst), min(len(ch), len(s)))
	for i := 0; i < n; i++ {
		dst[i] += ch[i] + scale*s[i]
	}
}

func addSurround6To1(dst, l, r, c, sl, sr []float32) {
	n := min(len(dst), min(len(l), min(len(r), min(len(c), min(len(sl), len(sr))))))
	for i := 0; i < n; i++ {
		dst[i] += frac1Sqrt2F32*(l[i]+r[i]) + c[i] + 0.5*(sl[i]+sr[i])
	}
}

// MixSpeakersPlanar mixes srcChannels planar channels into dstChannels planar channels
// using Web Audio "speakers" up-mixing and down-mixing rules, either overwriting
// (accumulate == false) or adding (accumulate == true).
func MixSpeakersPlanar(src []float32, srcStride, srcChannels int, dst []float32, dstStride, dstChannels, count int, accumulate bool) {
	if count == 0 || srcChannels == 0 || dstChannels == 0 {
		return
	}

	if !accumulate {
		for c := 0; c < dstChannels; c++ {
			clear(dst[c*dstStride : c*dstStride+count])
		}
	}

	if srcChannels == dstChannels {
		for c := 0; c < dstChannels; c++ {
			s := src[c*srcStride : c*srcStride+count]
			d := dst[c*dstStride : c*dstStride+count]
			if accumulate {
				AddIntoF32(d, s)
			} else {
				copy(d, s)
			}
		}
		return
	}

	switch {
	case srcChannels == 1 && (dstChannels == 2 || dstChannels == 4):
		s0 := src[:count]
		for c := 0; c < 2; c++ {
			AddIntoF32(dst[c*dstStride:c*dstStride+count], s0)
		}
	case srcChannels == 1 && dstChannels == 6:
		s0 := src[:count]
		AddIntoF32(dst[2*dstStride:2*dstStride+count], s0)
	case srcChannels == 2 && (dstChannels == 4 || dstChannels == 6):
		for c := 0; c < 2; c++ {
			s := src[c*srcStride : c*srcStride+count]
			d := dst[c*dstStride : c*dstStride+count]
			AddIntoF32(d, s)
		}
	case srcChannels == 4 && dstChannels == 6:
		pairs := [4][2]int{{0, 0}, {1, 1}, {2, 4}, {3, 5}}
		for _, pair := range pairs {
			s := src[pair[0]*srcStride : pair[0]*srcStride+count]
			d := dst[pair[1]*dstStride : pair[1]*dstStride+count]
			AddIntoF32(d, s)
		}
	case srcChannels == 2 && dstChannels == 1:
		s0 := src[:count]
		s1 := src[srcStride : srcStride+count]
		addScaledSum2(dst[:count], s0, s1, 0.5)
	case srcChannels == 4 && dstChannels == 1:
		s0 := src[:count]
		s1 := src[srcStride : srcStride+count]
		s2 := src[2*srcStride : 2*srcStride+count]
		s3 := src[3*srcStride : 3*srcStride+count]
		addScaledSum4(dst[:count], s0, s1, s2, s3, 0.25)
	case srcChannels == 6 && dstChannels == 1:
		l := src[:count]
		r := src[srcStride : srcStride+count]
		c := src[2*srcStride : 2*srcStride+count]
		sl := src[4*srcStride : 4*srcStride+count]
		sr := src[5*srcStride : 5*srcStride+count]
		addSurround6To1(dst[:count], l, r, c, sl, sr)
	case srcChannels == 4 && dstChannels == 2:
		l := src[:count]
		r := src[srcStride : srcStride+count]
		sl := src[2*srcStride : 2*srcStride+count]
		sr := src[3*srcStride : 3*srcStride+count]
		addScaledSum2(dst[:count], l, sl, 0.5)
		addScaledSum2(dst[dstStride:dstStride+count], r, sr, 0.5)
	case srcChannels == 6 && dstChannels == 2:
		l := src[:count]
		r := src[srcStride : srcStride+count]
		c := src[2*srcStride : 2*srcStride+count]
		sl := src[4*srcStride : 4*srcStride+count]
		sr := src[5*srcStride : 5*srcStride+count]
		addChPlusScaledSum2(dst[:count], l, c, sl, frac1Sqrt2F32)
		addChPlusScaledSum2(dst[dstStride:dstStride+count], r, c, sr, frac1Sqrt2F32)
	case srcChannels == 6 && dstChannels == 4:
		l := src[:count]
		r := src[srcStride : srcStride+count]
		c := src[2*srcStride : 2*srcStride+count]
		sl := src[4*srcStride : 4*srcStride+count]
		sr := src[5*srcStride : 5*srcStride+count]
		addChPlusScaled(dst[:count], l, c, frac1Sqrt2F32)
		addChPlusScaled(dst[dstStride:dstStride+count], r, c, frac1Sqrt2F32)
		AddIntoF32(dst[2*dstStride:2*dstStride+count], sl)
		AddIntoF32(dst[3*dstStride:3*dstStride+count], sr)
	default:
		copyCh := min(srcChannels, dstChannels)
		for c := 0; c < copyCh; c++ {
			s := src[c*srcStride : c*srcStride+count]
			d := dst[c*dstStride : c*dstStride+count]
			AddIntoF32(d, s)
		}
	}
}

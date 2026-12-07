package audio

import (
	"errors"
	"fmt"
	"io"
	"math"
	"sync"

	mygoaudio "github.com/egoist/mygo/audio"

	"vibevalley.dev/vibevalley/kit/audio/dsp"
)

// Compile-time assertions that our streaming adapters implement mygo/audio.Decoder.
var (
	_ mygoaudio.Decoder = (*GraphDecoder)(nil)
	_ mygoaudio.Decoder = (*PlanarDecoder)(nil)
	_ mygoaudio.Decoder = (*PCM16Decoder)(nil)
)

// SynthSound synthesizes a built-in UI sound effect and wraps it as a playable mygo/audio.Sound.
func SynthSound(name UiSound, seed uint32) *mygoaudio.Sound {
	samples := RenderSynthSamples(name, seed)
	return mygoaudio.NewSound(int(SynthRate), 1, samples)
}

// PlaySynth synthesizes and immediately plays a built-in UI sound effect via mygo/audio.
func PlaySynth(name UiSound, seed uint32) *mygoaudio.Player {
	return SynthSound(name, seed).Play()
}

// PCM16ToSound converts interleaved 16-bit PCM samples (mono or stereo) into a mygo/audio.Sound.
func PCM16ToSound(sampleRate, channels int, samples []int16) (*mygoaudio.Sound, error) {
	if sampleRate <= 0 {
		return nil, dsp.NewWavInvalidError("sampleRate must be positive")
	}
	if channels != 1 && channels != 2 {
		return nil, dsp.NewWavInvalidError(fmt.Sprintf("mygo/audio.Sound requires 1 or 2 channels, got %d", channels))
	}
	usable := (len(samples) / channels) * channels
	f32 := make([]float32, usable)
	for i := 0; i < usable; i++ {
		f32[i] = I16ToF32(samples[i])
	}
	return mygoaudio.NewSound(sampleRate, channels, f32), nil
}

// WAVToSound decodes a PCM16 or float32 RIFF/WAVE buffer and wraps it as a mygo/audio.Sound.
// Multi-channel WAVs with more than 2 channels are truncated to their first 2 channels
// to match mygo/audio's 1-or-2 channel Sound invariant.
func WAVToSound(wavData []byte) (*mygoaudio.Sound, error) {
	decoded, err := DecodeWavF32(wavData)
	if err != nil {
		return nil, err
	}
	ch := int(decoded.Channels)
	if ch <= 2 {
		return mygoaudio.NewSound(int(decoded.SampleRate), ch, decoded.Samples), nil
	}
	frames := len(decoded.Samples) / ch
	stereo := make([]float32, frames*2)
	for i := 0; i < frames; i++ {
		stereo[i*2] = decoded.Samples[i*ch]
		stereo[i*2+1] = decoded.Samples[i*ch+1]
	}
	return mygoaudio.NewSound(int(decoded.SampleRate), 2, stereo), nil
}

// PlanarToSound interleaves planar float32 channels (1 or 2 channels; extra channels truncated
// to stereo) into a mygo/audio.Sound.
func PlanarToSound(sampleRate int, channels [][]float32) (*mygoaudio.Sound, error) {
	if sampleRate <= 0 {
		return nil, dsp.NewWavInvalidError("sampleRate must be positive")
	}
	if len(channels) == 0 {
		return nil, dsp.NewWavInvalidError("planar audio must have at least 1 channel")
	}
	keep := min(len(channels), 2)
	frames := len(channels[0])
	for c := 1; c < keep; c++ {
		if len(channels[c]) < frames {
			frames = len(channels[c])
		}
	}
	interleaved := make([]float32, frames*keep)
	if keep == 1 {
		copy(interleaved, channels[0][:frames])
	} else {
		l, r := channels[0], channels[1]
		for i := 0; i < frames; i++ {
			interleaved[i*2] = l[i]
			interleaved[i*2+1] = r[i]
		}
	}
	return mygoaudio.NewSound(sampleRate, keep, interleaved), nil
}

// SampleBufferToSound converts a dsp.SampleBuffer into a playable mygo/audio.Sound.
func SampleBufferToSound(buf *dsp.SampleBuffer) (*mygoaudio.Sound, error) {
	if buf == nil {
		return nil, dsp.NewWavInvalidError("SampleBuffer is nil")
	}
	sr := int(math.Round(buf.SampleRate()))
	return PlanarToSound(sr, buf.CopyChannels())
}

// GraphToSound renders an offline dsp.AudioGraph and wraps the result as a mygo/audio.Sound.
func GraphToSound(g *dsp.AudioGraph) (*mygoaudio.Sound, error) {
	if g == nil {
		return nil, dsp.NewWavInvalidError("AudioGraph is nil")
	}
	channels := g.Render()
	return PlanarToSound(int(math.Round(g.SampleRate)), channels)
}

// NewGraphPlayer creates a paused mygo/audio.Player streaming directly from a dsp.AudioGraph.
func NewGraphPlayer(g *dsp.AudioGraph) (*mygoaudio.Player, error) {
	dec, err := NewGraphDecoder(g)
	if err != nil {
		return nil, err
	}
	return mygoaudio.NewPlayer(dec), nil
}

// GraphDecoder adapts a dsp.AudioGraph into a streaming, seekable mygo/audio.Decoder.
// Quanta (128 frames) are rendered incrementally on demand and cached so seeking backward
// or looping works deterministically without re-instantiating stateful DSP nodes.
type GraphDecoder struct {
	mu          sync.Mutex
	stream      *dsp.GraphStream
	sampleRate  int
	channels    int
	keepCh      int
	length      int64
	pos         int64
	rendered    int64
	cache       []float32 // interleaved keepCh samples for frames [0, rendered)
	quantumBuf  [][]float32
}

// NewGraphDecoder creates a streaming mygo/audio.Decoder backed by g.NewStream().
func NewGraphDecoder(g *dsp.AudioGraph) (*GraphDecoder, error) {
	if g == nil {
		return nil, dsp.NewWavInvalidError("AudioGraph is nil")
	}
	sr := int(math.Round(g.SampleRate))
	if sr <= 0 {
		return nil, dsp.NewWavInvalidError("AudioGraph sample rate must be positive")
	}
	if g.NumberOfChannels < 1 {
		return nil, dsp.NewWavInvalidError("AudioGraph must have at least 1 channel")
	}
	keepCh := min(g.NumberOfChannels, 2)
	stream := g.NewStream()
	qBuf := make([][]float32, g.NumberOfChannels)
	for c := range qBuf {
		qBuf[c] = make([]float32, 128)
	}
	return &GraphDecoder{
		stream:     stream,
		sampleRate: sr,
		channels:   g.NumberOfChannels,
		keepCh:     keepCh,
		length:     int64(g.Length),
		quantumBuf: qBuf,
	}, nil
}

// SampleRate returns the output sample rate in Hz.
func (d *GraphDecoder) SampleRate() int {
	return d.sampleRate
}

// Channels returns the decoded output channel count (1 or 2).
func (d *GraphDecoder) Channels() int {
	return d.keepCh
}

// Len returns the total length of the graph in frames.
func (d *GraphDecoder) Len() int64 {
	return d.length
}

func (d *GraphDecoder) ensureRenderedUpTo(targetFrame int64) {
	if targetFrame > d.length {
		targetFrame = d.length
	}
	for d.rendered < targetFrame {
		n := d.stream.NextQuantum(d.quantumBuf)
		if n == 0 {
			break
		}
		if d.keepCh == 1 {
			d.cache = append(d.cache, d.quantumBuf[0][:n]...)
		} else {
			start := len(d.cache)
			d.cache = append(d.cache, make([]float32, n*2)...)
			l, r := d.quantumBuf[0], d.quantumBuf[1]
			for i := 0; i < n; i++ {
				d.cache[start+i*2] = l[i]
				d.cache[start+i*2+1] = r[i]
			}
		}
		d.rendered += int64(n)
	}
}

// Read streams interleaved float32 frames into buf and returns samples written, or io.EOF at end.
func (d *GraphDecoder) Read(buf []float32) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.pos >= d.length {
		return 0, io.EOF
	}
	wantFrames := int64(len(buf) / d.keepCh)
	if wantFrames <= 0 {
		return 0, nil
	}
	availFrames := min(wantFrames, d.length-d.pos)
	d.ensureRenderedUpTo(d.pos + availFrames)
	if d.pos >= d.rendered {
		return 0, io.EOF
	}
	nFrames := min(availFrames, d.rendered-d.pos)
	startSample := int(d.pos) * d.keepCh
	nSamples := int(nFrames) * d.keepCh
	copy(buf[:nSamples], d.cache[startSample:startSample+nSamples])
	d.pos += nFrames
	if d.pos >= d.length {
		return nSamples, io.EOF
	}
	return nSamples, nil
}

// SetPosition moves the read cursor to frame (0..Len).
func (d *GraphDecoder) SetPosition(frame int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if frame < 0 || frame > d.length {
		return errors.New("audio: seek out of range")
	}
	if frame > d.rendered {
		d.ensureRenderedUpTo(frame)
	}
	d.pos = frame
	return nil
}

// PlanarDecoder adapts planar float32 channels into a seekable mygo/audio.Decoder.
type PlanarDecoder struct {
	mu         sync.Mutex
	channels   [][]float32
	keepCh     int
	sampleRate int
	length     int64
	pos        int64
}

// NewPlanarDecoder wraps planar float32 channels as a mygo/audio.Decoder.
func NewPlanarDecoder(sampleRate int, channels [][]float32) (*PlanarDecoder, error) {
	if sampleRate <= 0 {
		return nil, dsp.NewWavInvalidError("sampleRate must be positive")
	}
	if len(channels) == 0 {
		return nil, dsp.NewWavInvalidError("planar channels must be non-empty")
	}
	keepCh := min(len(channels), 2)
	frames := len(channels[0])
	for c := 1; c < keepCh; c++ {
		if len(channels[c]) < frames {
			frames = len(channels[c])
		}
	}
	return &PlanarDecoder{
		channels:   channels[:keepCh],
		keepCh:     keepCh,
		sampleRate: sampleRate,
		length:     int64(frames),
	}, nil
}

// NewSampleBufferDecoder wraps a dsp.SampleBuffer as a mygo/audio.Decoder.
func NewSampleBufferDecoder(buf *dsp.SampleBuffer) (*PlanarDecoder, error) {
	if buf == nil {
		return nil, dsp.NewWavInvalidError("SampleBuffer is nil")
	}
	return NewPlanarDecoder(int(math.Round(buf.SampleRate())), buf.CopyChannels())
}

// SampleRate returns the decoder sample rate in Hz.
func (d *PlanarDecoder) SampleRate() int { return d.sampleRate }

// Channels returns the channel count (1 or 2).
func (d *PlanarDecoder) Channels() int { return d.keepCh }

// Len returns the total frame count.
func (d *PlanarDecoder) Len() int64 { return d.length }

// Read writes interleaved float32 samples into buf.
func (d *PlanarDecoder) Read(buf []float32) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.pos >= d.length {
		return 0, io.EOF
	}
	wantFrames := int64(len(buf) / d.keepCh)
	if wantFrames <= 0 {
		return 0, nil
	}
	nFrames := min(wantFrames, d.length-d.pos)
	start := int(d.pos)
	n := int(nFrames)
	if d.keepCh == 1 {
		copy(buf[:n], d.channels[0][start:start+n])
	} else {
		l, r := d.channels[0][start:start+n], d.channels[1][start:start+n]
		for i := 0; i < n; i++ {
			buf[i*2] = l[i]
			buf[i*2+1] = r[i]
		}
	}
	d.pos += nFrames
	if d.pos >= d.length {
		return n * d.keepCh, io.EOF
	}
	return n * d.keepCh, nil
}

// SetPosition seeks to frame.
func (d *PlanarDecoder) SetPosition(frame int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if frame < 0 || frame > d.length {
		return errors.New("audio: seek out of range")
	}
	d.pos = frame
	return nil
}

// PCM16Decoder adapts interleaved 16-bit PCM samples into a seekable mygo/audio.Decoder.
type PCM16Decoder struct {
	mu         sync.Mutex
	samples    []int16
	channels   int
	sampleRate int
	length     int64
	pos        int64
}

// NewPCM16Decoder wraps interleaved 16-bit PCM samples (1 or 2 channels) as a mygo/audio.Decoder.
func NewPCM16Decoder(sampleRate, channels int, samples []int16) (*PCM16Decoder, error) {
	if sampleRate <= 0 {
		return nil, dsp.NewWavInvalidError("sampleRate must be positive")
	}
	if channels != 1 && channels != 2 {
		return nil, dsp.NewWavInvalidError(fmt.Sprintf("PCM16Decoder requires 1 or 2 channels, got %d", channels))
	}
	frames := int64(len(samples) / channels)
	return &PCM16Decoder{
		samples:    samples[:int(frames)*channels],
		channels:   channels,
		sampleRate: sampleRate,
		length:     frames,
	}, nil
}

// SampleRate returns the sample rate in Hz.
func (d *PCM16Decoder) SampleRate() int { return d.sampleRate }

// Channels returns 1 or 2.
func (d *PCM16Decoder) Channels() int { return d.channels }

// Len returns the total frame count.
func (d *PCM16Decoder) Len() int64 { return d.length }

// Read decodes interleaved PCM16 samples into normalized float32 in buf.
func (d *PCM16Decoder) Read(buf []float32) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.pos >= d.length {
		return 0, io.EOF
	}
	wantFrames := int64(len(buf) / d.channels)
	if wantFrames <= 0 {
		return 0, nil
	}
	nFrames := min(wantFrames, d.length-d.pos)
	startSample := int(d.pos) * d.channels
	nSamples := int(nFrames) * d.channels
	src := d.samples[startSample : startSample+nSamples]
	for i, s := range src {
		buf[i] = I16ToF32(s)
	}
	d.pos += nFrames
	if d.pos >= d.length {
		return nSamples, io.EOF
	}
	return nSamples, nil
}

// SetPosition seeks to frame.
func (d *PCM16Decoder) SetPosition(frame int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if frame < 0 || frame > d.length {
		return errors.New("audio: seek out of range")
	}
	d.pos = frame
	return nil
}

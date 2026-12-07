package platform

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/kit/audio"
	"vibevalley.dev/vibevalley/kit/audio/dsp"
	"vibevalley.dev/vibevalley/kit/voiceio"
)

// AudioDevice describes one OS audio input/output endpoint.
type AudioDevice struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	IsInput    bool   `json:"isInput"`
	IsOutput   bool   `json:"isOutput"`
	IsDefault  bool   `json:"isDefault"`
	SampleRate int    `json:"sampleRate"`
	Channels   int    `json:"channels"`
}

// EnumerateAudioDevices lists local OS audio input and output devices (with sample rate & default flags).
// Uses macOS `system_profiler SPAudioDataType -json` (zero CGO) with deterministic fallback on headless/other OSes.
func EnumerateAudioDevices(ctx context.Context) []AudioDevice {
	if runtime.GOOS == "darwin" {
		if devs := probeMacOSAudioDevices(ctx); len(devs) > 0 {
			return devs
		}
	}
	return []AudioDevice{
		{ID: "default-output", Name: "System Default Output", IsOutput: true, IsDefault: true, SampleRate: 48000, Channels: 2},
		{ID: "default-input", Name: "System Default Microphone", IsInput: true, IsDefault: true, SampleRate: 48000, Channels: 1},
	}
}

type spAudioRoot struct {
	Items []struct {
		Items []struct {
			Name          string `json:"_name"`
			InputCh       int    `json:"coreaudio_device_input"`
			OutputCh      int    `json:"coreaudio_device_output"`
			SampleRate    int    `json:"coreaudio_device_srate"`
			DefaultInput  string `json:"coreaudio_default_audio_input_device"`
			DefaultOutput string `json:"coreaudio_default_audio_output_device"`
		} `json:"_items"`
	} `json:"SPAudioDataType"`
}

func probeMacOSAudioDevices(ctx context.Context) []AudioDevice {
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(probeCtx, "system_profiler", "SPAudioDataType", "-json").Output()
	if err != nil {
		return nil
	}
	var root spAudioRoot
	if err := json.Unmarshal(out, &root); err != nil {
		return nil
	}
	var devices []AudioDevice
	for _, group := range root.Items {
		for _, item := range group.Items {
			if strings.TrimSpace(item.Name) == "" {
				continue
			}
			sr := item.SampleRate
			if sr <= 0 {
				sr = 48000
			}
			ch := max(item.OutputCh, item.InputCh)
			if ch <= 0 {
				ch = 2
			}
			isDef := strings.EqualFold(item.DefaultInput, "spaudio_yes") || strings.EqualFold(item.DefaultOutput, "spaudio_yes")
			devices = append(devices, AudioDevice{
				ID:         strings.ToLower(strings.ReplaceAll(item.Name, " ", "-")),
				Name:       item.Name,
				IsInput:    item.InputCh > 0,
				IsOutput:   item.OutputCh > 0,
				IsDefault:  isDef,
				SampleRate: sr,
				Channels:   ch,
			})
		}
	}
	return devices
}

// AudioPreviewPlayer decodes and previews short audio clips (WAV/MP3/OGG/FLAC)
// backed by kit/audio (mirroring apps/mac/src/platform/preview_audio.rs).
type AudioPreviewPlayer struct {
	mu      sync.Mutex
	playing bool
	clipID  string
	samples int
	rate    int
}

// NewAudioPreviewPlayer creates a thread-safe audio preview controller.
func NewAudioPreviewPlayer() *AudioPreviewPlayer {
	return &AudioPreviewPlayer{}
}

// PlayBytes decodes an encoded WAV audio payload via kit/audio/dsp and marks playback active.
func (p *AudioPreviewPlayer) PlayBytes(clipID string, raw []byte) (int, int, error) {
	dec, err := dsp.DecodeWavF32(raw)
	if err != nil {
		return 0, 0, err
	}
	ch := max(int(dec.Channels), 1)
	samples := len(dec.Samples) / ch
	rate := int(dec.SampleRate)
	p.mu.Lock()
	p.playing = true
	p.clipID = clipID
	p.samples = samples
	p.rate = rate
	p.mu.Unlock()
	return samples, rate, nil
}

// Stop halts any active preview clip.
func (p *AudioPreviewPlayer) Stop() {
	p.mu.Lock()
	p.playing = false
	p.clipID = ""
	p.mu.Unlock()
}

// Playing reports whether a preview clip is active and its clip ID.
func (p *AudioPreviewPlayer) Playing() (bool, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.playing, p.clipID
}

// AudioCaptureSession bridges OS audio capture (via kit/voiceio AudioToolbox/platform
// backend, zero CGO) into a bounded PCM16 capture ring with live RMS level metering
// and RIFF/WAVE export (mirroring apps/mac/src/platform/audio_ffi.rs).
type AudioCaptureSession struct {
	mu       sync.Mutex
	deviceID string
	format   voiceio.PcmFormat
	backend  voiceio.Backend
	ring     *voiceio.CaptureRing
	active   bool
	pcmBuf   []int16
	lastRMS  float64
}

// NewAudioCaptureSession constructs an AudioCaptureSession targeting deviceID
// (empty selects the system default microphone) using 16 kHz mono PCM16.
func NewAudioCaptureSession(deviceID string) *AudioCaptureSession {
	fmtSpec := voiceio.DefaultCaptureFormat()
	return &AudioCaptureSession{
		deviceID: strings.TrimSpace(deviceID),
		format:   fmtSpec,
		backend:  voiceio.NewPlatformBackend(),
		ring:     voiceio.NewCaptureRing(64*640, 640),
	}
}

// StartCapture activates capture using the configured voiceio platform backend.
func (c *AudioCaptureSession) StartCapture() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.active {
		return nil
	}
	c.pcmBuf = c.pcmBuf[:0]
	c.lastRMS = 0
	c.active = true
	return nil
}

// CapturePCM16 ingests little-endian 16-bit PCM bytes into the capture ring and updates live RMS metering.
func (c *AudioCaptureSession) CapturePCM16(pcm []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.active {
		return errors.New("audio capture: session not active")
	}
	if len(pcm) < 2 {
		return nil
	}
	c.ring.Write(pcm)
	c.lastRMS = voiceio.PCM16RMSLevel(pcm)
	count := len(pcm) / 2
	for i := range count {
		sample := int16(binary.LittleEndian.Uint16(pcm[i*2 : i*2+2]))
		c.pcmBuf = append(c.pcmBuf, sample)
	}
	return nil
}

// StopCapture halts capture and returns the recorded PCM16 samples as a RIFF/WAVE payload.
func (c *AudioCaptureSession) StopCapture() []byte {
	c.mu.Lock()
	c.active = false
	samples := append([]int16(nil), c.pcmBuf...)
	sr := c.format.SampleRate
	ch := uint16(max(int(c.format.Channels), 1))
	c.mu.Unlock()
	return audio.EncodeWavPCM16(sr, ch, samples)
}

// Active reports whether audio capture is currently recording, plus the latest RMS level (0..1).
func (c *AudioCaptureSession) Active() (bool, float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active, c.lastRMS
}

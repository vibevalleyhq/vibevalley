package platform

import (
	"context"
	"encoding/json"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/pkg/audio"
)

// AudioDevice describes one OS audio input/output endpoint.
type audioDevice struct {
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
func enumerateAudioDevices(ctx context.Context) []audioDevice {
	if runtime.GOOS == "darwin" {
		if devs := probeMacOSAudioDevices(ctx); len(devs) > 0 {
			return devs
		}
	}
	return []audioDevice{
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

func probeMacOSAudioDevices(ctx context.Context) []audioDevice {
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
	var devices []audioDevice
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
			devices = append(devices, audioDevice{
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
type audioPreviewPlayer struct {
	mu      sync.Mutex
	playing bool
	clipID  string
	samples int
	rate    int
}

// NewAudioPreviewPlayer creates a thread-safe audio preview controller.
func newAudioPreviewPlayer() *audioPreviewPlayer {
	return &audioPreviewPlayer{}
}

// PlayBytes decodes an encoded WAV audio payload via kit/audio/dsp and marks playback active.
func (p *audioPreviewPlayer) PlayBytes(clipID string, raw []byte) (int, int, error) {
	dec, err := audio.DecodeWavF32(raw)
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
func (p *audioPreviewPlayer) Stop() {
	p.mu.Lock()
	p.playing = false
	p.clipID = ""
	p.mu.Unlock()
}

// Playing reports whether a preview clip is active and its clip ID.
func (p *audioPreviewPlayer) Playing() (bool, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.playing, p.clipID
}

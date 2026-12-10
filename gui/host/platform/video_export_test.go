package platform

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/pkg/dolly"
)

func sampleExportSpec() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width:      new(160.0),
		Height:     new(90.0),
		FPS:        new(10.0),
		Duration:   new(0.5),
		Background: "#F9F7F2",
		Audio: []dolly.DollyAudioCue{
			{ID: "chime", Src: "synth:click", Start: 0.05, Duration: 0.2, Gain: 0.6},
		},
		Root: dolly.DollyNode{
			Kind: "node",
			Children: []dolly.DollyNode{
				{
					Kind: "rect", ID: "box",
					X: &dolly.AnimNumber{Keyframes: []dolly.Keyframe{{T: 0, Value: 10}, {T: 0.5, Value: 70}}},
					Y: dolly.StaticNum(20), Width: new(60.0), Height: new(44.0), Radius: dolly.StaticNum(8),
					Fill: &dolly.DollyPaint{Color: "#4D7A2A"},
				},
			},
		},
	}
}

func TestVideoExportMP4HardwareOrSoftwareFFmpeg(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out", "demo.mp4")
	var progressCount int
	var lastPhase string

	res, err := ExportMP4(context.Background(), VideoExportRequest{
		Spec:    sampleExportSpec(),
		OutPath: out,
		Width:   160,
		Height:  90,
		FPS:     10,
		OnProgress: func(p VideoExportProgress) {
			progressCount++
			lastPhase = p.Phase
		},
	})
	if err != nil {
		t.Fatalf("ExportMP4: %v", err)
	}
	if res.Frames != 5 || res.Bytes < 256 || len(res.SHA256) != 64 {
		t.Fatalf("unexpected MP4 export result: %+v", res)
	}
	if progressCount < 5 || lastPhase != "done" {
		t.Fatalf("unexpected progress callbacks: count=%d lastPhase=%q", progressCount, lastPhase)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read exported mp4: %v", err)
	}
	if len(raw) < 12 || string(raw[4:8]) != "ftyp" {
		t.Fatalf("exported MP4 missing ISO BMFF ftyp box: first 16 bytes=%x", raw[:min(16, len(raw))])
	}
}

func TestVideoExportMOVWithAudioPCM(t *testing.T) {
	out := filepath.Join(t.TempDir(), "with-audio.mov")
	pcm := make([]int16, 44100/2)
	for i := range pcm {
		pcm[i] = int16(8000 * math.Sin(2*math.Pi*440*float64(i)/44100.0))
	}
	res, err := ExportVideo(context.Background(), VideoExportRequest{
		Spec:            sampleExportSpec(),
		OutPath:         out,
		Width:           160,
		Height:          90,
		FPS:             10,
		Format:          VideoFormatMOV,
		AudioPCM:        pcm,
		AudioSampleRate: 44100,
		AudioChannels:   1,
	})
	if err != nil {
		t.Fatalf("ExportVideo MOV: %v", err)
	}
	if res.Format != VideoFormatMOV || res.Frames != 5 || res.Bytes < 256 {
		t.Fatalf("unexpected MOV result: %+v", res)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read exported mov: %v", err)
	}
	if len(raw) < 12 || string(raw[4:8]) != "ftyp" {
		t.Fatalf("exported MOV missing ftyp header")
	}
}

func TestVideoExportPureGoFallbackMP4AVIAndGIF(t *testing.T) {
	dir := t.TempDir()

	// Pure-Go MP4 fallback (no ffmpeg)
	mp4Out := filepath.Join(dir, "fallback.mp4")
	mp4Res, err := ExportMP4(context.Background(), VideoExportRequest{
		Spec:                    sampleExportSpec(),
		OutPath:                 mp4Out,
		Width:                   160,
		Height:                  90,
		FPS:                     10,
		DisableExternalEncoders: true,
	})
	if err != nil {
		t.Fatalf("pure-Go MP4 fallback: %v", err)
	}
	if mp4Res.Codec != "mjpeg-mp4-purego" || mp4Res.Frames != 5 {
		t.Fatalf("unexpected pure-Go MP4 result: %+v", mp4Res)
	}
	mp4Raw, _ := os.ReadFile(mp4Out)
	if len(mp4Raw) < 16 || string(mp4Raw[4:8]) != "ftyp" || !bytes.Contains(mp4Raw, []byte("moov")) {
		t.Fatalf("pure-Go MP4 missing ftyp/moov boxes")
	}

	// Pure-Go AVI MJPEG fallback
	aviOut := filepath.Join(dir, "fallback.avi")
	aviRes, err := ExportVideo(context.Background(), VideoExportRequest{
		Spec:                    sampleExportSpec(),
		OutPath:                 aviOut,
		Width:                   160,
		Height:                  90,
		FPS:                     10,
		Format:                  VideoFormatAVI,
		DisableExternalEncoders: true,
	})
	if err != nil {
		t.Fatalf("pure-Go AVI export: %v", err)
	}
	if aviRes.Codec != "mjpeg-avi-purego" {
		t.Fatalf("unexpected AVI codec: %q", aviRes.Codec)
	}
	aviRaw, _ := os.ReadFile(aviOut)
	if len(aviRaw) < 12 || string(aviRaw[:4]) != "RIFF" || string(aviRaw[8:12]) != "AVI " {
		t.Fatalf("invalid RIFF AVI header")
	}

	// Pure-Go Animated GIF export
	gifOut := filepath.Join(dir, "fallback.gif")
	gifRes, err := ExportVideo(context.Background(), VideoExportRequest{
		Spec:                    sampleExportSpec(),
		OutPath:                 gifOut,
		Width:                   120,
		Height:                  80,
		FPS:                     10,
		Format:                  VideoFormatGIF,
		DisableExternalEncoders: true,
	})
	if err != nil {
		t.Fatalf("pure-Go GIF export: %v", err)
	}
	if gifRes.Codec != "gif-purego" {
		t.Fatalf("unexpected GIF codec: %q", gifRes.Codec)
	}
	gifRaw, _ := os.ReadFile(gifOut)
	if len(gifRaw) < 6 || string(gifRaw[:6]) != "GIF89a" {
		t.Fatalf("invalid GIF89a header")
	}
}

func TestVideoExportProjectDirScriptAndCancellationAndLimits(t *testing.T) {
	dir := t.TempDir()
	projDir := filepath.Join(dir, "demo-project")
	if _, err := dolly.InitProjectDir(projDir, "Export Smoke"); err != nil {
		t.Fatalf("InitProjectDir: %v", err)
	}
	out := filepath.Join(dir, "project.mp4")
	res, err := ExportMP4(context.Background(), VideoExportRequest{
		ProjectDir:              projDir,
		OutPath:                 out,
		Width:                   161, // odd -> aligned to even 160
		Height:                  91,  // odd -> aligned to even 90
		FPS:                     10,
		DurationSecs:            0.3,
		DisableExternalEncoders: true,
	})
	if err != nil {
		t.Fatalf("ExportMP4 project dir: %v", err)
	}
	if res.Width != 160 || res.Height != 90 || res.Frames != 3 {
		t.Fatalf("expected even-aligned 160x90 x 3 frames, got %+v", res)
	}

	// Context cancellation aborts cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ExportMP4(ctx, VideoExportRequest{
		Spec:                    sampleExportSpec(),
		OutPath:                 filepath.Join(dir, "canceled.mp4"),
		DisableExternalEncoders: true,
	}); err == nil {
		t.Fatalf("expected error on canceled context")
	}

	// Frame limit guard rejects oversized exports.
	if _, err := ExportMP4(context.Background(), VideoExportRequest{
		Spec:         sampleExportSpec(),
		OutPath:      filepath.Join(dir, "too-long.mp4"),
		FPS:          60,
		DurationSecs: 600,
	}); err == nil {
		t.Fatalf("expected error when exceeding MaxExportFrames")
	}
}

func TestVideoExportInlineScriptAndWAVAudioMixdown(t *testing.T) {
	dir := t.TempDir()
	script := `
		scene(({ rect, text, useTime, ease }) => {
			const t = useTime();
			const x = 10 + ease.outCubic(Math.min(1, t / 0.4)) * 60;
			return {
				width: 160,
				height: 90,
				fps: 10,
				duration: 0.4,
				audio: [{ id: "bell", src: "synth:click", start: 0.05, duration: 0.15, gain: 0.5 }],
				root: {
					kind: "node",
					children: [
						rect({ id: "pill", x, y: 20, width: 64, height: 36, radius: 10, fill: "#2C6AA3" }),
						text("Hi", { id: "txt", x: x + 16, y: 42, fontSize: 14, fill: "#FFFFFF" })
					]
				}
			};
		});
	`
	out := filepath.Join(dir, "inline-script.mp4")
	res, err := ExportMP4(context.Background(), VideoExportRequest{
		Script:  script,
		OutPath: out,
		Width:   160,
		Height:  90,
		FPS:     10,
	})
	if err != nil {
		t.Fatalf("ExportMP4 inline script: %v", err)
	}
	if res.Frames != 4 || res.Bytes < 256 {
		t.Fatalf("unexpected inline script MP4 result: %+v", res)
	}
}

func TestVideoExportValidationErrors(t *testing.T) {
	if _, err := ExportVideo(context.Background(), VideoExportRequest{}); err == nil {
		t.Fatalf("expected error when OutPath is empty")
	}
	if _, err := ExportVideo(context.Background(), VideoExportRequest{OutPath: filepath.Join(t.TempDir(), "x.mp4")}); err == nil {
		t.Fatalf("expected error when spec/script/projectDir are all empty")
	}
}

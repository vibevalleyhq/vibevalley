package platform

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/pkg/motion"
)

const sampleExportTSX = `import { makeProject } from "vv:motion"
import { scene2d, Rect, Txt } from "vv:motion/2d"

const mainScene = scene2d({ name: "main" }, ({ view, timeline }) => {
  view.add(
    <Rect id="box" x={10} y={20} width={60} height={44} radius={8} fill="#4D7A2A">
      <Txt id="lbl" text="Hi" fontSize={14} fill="#FFFFFF" />
    </Rect>
  )
  timeline.wait(0.5)
})

export default makeProject({
  title: "Export Smoke",
  width: 160,
  height: 90,
  fps: 10,
  background: "#F9F7F2",
  scenes: [mainScene],
})
`

func sampleExportProject(t *testing.T) *motion.Project {
	t.Helper()
	proj, err := motion.CompileProjectSource(context.Background(), "", "project.tsx", sampleExportTSX)
	if err != nil {
		t.Fatalf("CompileProjectSource: %v", err)
	}
	t.Cleanup(func() { proj.Close() })
	return proj
}

func TestVideoExportMP4HardwareOrSoftwareFFmpeg(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out", "demo.mp4")
	var progressCount int
	var lastPhase string

	res, err := ExportMP4(context.Background(), VideoExportRequest{
		Project:      sampleExportProject(t),
		OutPath:      out,
		Width:        160,
		Height:       90,
		FPS:          10,
		DurationSecs: 0.5,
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
		Project:         sampleExportProject(t),
		OutPath:         out,
		Width:           160,
		Height:          90,
		FPS:             10,
		DurationSecs:    0.5,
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
	proj := sampleExportProject(t)

	// Pure-Go MP4 fallback (no ffmpeg)
	mp4Out := filepath.Join(dir, "fallback.mp4")
	mp4Res, err := ExportMP4(context.Background(), VideoExportRequest{
		Project:                 proj,
		OutPath:                 mp4Out,
		Width:                   160,
		Height:                  90,
		FPS:                     10,
		DurationSecs:            0.5,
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
		Project:                 proj,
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
		Project:                 proj,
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
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir project dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "project.tsx"), []byte(sampleExportTSX), 0o600); err != nil {
		t.Fatalf("write project.tsx: %v", err)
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

	proj := sampleExportProject(t)

	// Context cancellation aborts cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ExportMP4(ctx, VideoExportRequest{
		Project:                 proj,
		OutPath:                 filepath.Join(dir, "canceled.mp4"),
		DisableExternalEncoders: true,
	}); err == nil {
		t.Fatalf("expected error on canceled context")
	}

	// Frame limit guard rejects oversized exports.
	if _, err := ExportMP4(context.Background(), VideoExportRequest{
		Project:      proj,
		OutPath:      filepath.Join(dir, "too-long.mp4"),
		FPS:          60,
		DurationSecs: 600,
	}); err == nil {
		t.Fatalf("expected error when exceeding MaxExportFrames")
	}
}

func TestVideoExportInlineScript(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "inline-script.mp4")
	res, err := ExportMP4(context.Background(), VideoExportRequest{
		Script:       sampleExportTSX,
		OutPath:      out,
		Width:        160,
		Height:       90,
		FPS:          10,
		DurationSecs: 0.4,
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
		t.Fatalf("expected error when project/script/projectDir are all empty")
	}
}

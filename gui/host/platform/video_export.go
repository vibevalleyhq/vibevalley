package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/motion"
)

// MaxExportFrames caps a single export at 5 minutes @ 30fps.
const MaxExportFrames = 30 * 300

// VideoExportFormat identifies the target output container format.
type VideoExportFormat string

const (
	VideoFormatMP4 VideoExportFormat = "mp4"
	VideoFormatMOV VideoExportFormat = "mov"
	VideoFormatAVI VideoExportFormat = "avi"
	VideoFormatGIF VideoExportFormat = "gif"
)

// VideoExportProgress reports live export status for UI progress bars.
type VideoExportProgress struct {
	Frame       int     `json:"frame"`
	TotalFrames int     `json:"totalFrames"`
	Percent     float64 `json:"percent"`
	ElapsedSecs float64 `json:"elapsedSecs"`
	Codec       string  `json:"codec"`
	Phase       string  `json:"phase"` // "prepare" | "render" | "finalize" | "done"
}

// VideoExportRequest parameterizes a motion video export job.
type VideoExportRequest struct {
	ProjectDir              string
	Entry                   string
	Project                 *motion.Project
	Script                  string
	OutPath                 string
	Width                   int
	Height                  int
	FPS                     float64
	DurationSecs            float64
	Dark                    bool
	Format                  VideoExportFormat
	AudioPCM                []int16
	AudioSampleRate         uint32
	AudioChannels           uint16
	AudioWAVPath            string
	DisableExternalEncoders bool
	OnProgress              func(VideoExportProgress)
}

// VideoExportResult is the verified receipt for an exported video file.
type VideoExportResult struct {
	Path                string            `json:"path"`
	Format              VideoExportFormat `json:"format"`
	Codec               string            `json:"codec"`
	HardwareAccelerated bool              `json:"hardwareAccelerated"`
	Bytes               int64             `json:"bytes"`
	SHA256              string            `json:"sha256"`
	Width               int               `json:"width"`
	Height              int               `json:"height"`
	FPS                 float64           `json:"fps"`
	Frames              int               `json:"frames"`
	DurationSecs        float64           `json:"durationSecs"`
	HasAudio            bool              `json:"hasAudio"`
}

func inferExportFormat(req VideoExportRequest) VideoExportFormat {
	if req.Format != "" {
		return req.Format
	}
	switch strings.ToLower(filepath.Ext(req.OutPath)) {
	case ".mov":
		return VideoFormatMOV
	case ".avi":
		return VideoFormatAVI
	case ".gif":
		return VideoFormatGIF
	default:
		return VideoFormatMP4
	}
}

func ensureEvenExportDim(raw, fallback int) int {
	v := raw
	if v <= 0 {
		v = fallback
	}
	v = max(64, min(3840, v))
	even := v &^ 1
	return max(64, even)
}

// ExportMP4 exports a motion project/script to an H.264 (or pure-Go MJPEG fallback) `.mp4` file.
func ExportMP4(ctx context.Context, req VideoExportRequest) (*VideoExportResult, error) {
	if req.Format == "" {
		req.Format = VideoFormatMP4
	}
	return ExportVideo(ctx, req)
}

// ExportVideo renders a motion project, TSX script, or project directory frame-by-frame into MP4, MOV, AVI, or GIF.
func ExportVideo(ctx context.Context, req VideoExportRequest) (*VideoExportResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(req.OutPath) == "" {
		return nil, errors.New("video_export: outPath is required")
	}
	startTime := time.Now()
	format := inferExportFormat(req)

	// 1. Resolve motion.Project from Project, inline TSX Script, or ProjectDir.
	proj := req.Project
	ownsProj := false
	if proj == nil {
		if scriptSrc := strings.TrimSpace(req.Script); scriptSrc != "" {
			entry := strings.TrimSpace(req.Entry)
			if entry == "" {
				entry = "project.tsx"
			}
			var err error
			proj, err = motion.CompileProjectSource(ctx, req.ProjectDir, entry, scriptSrc)
			if err != nil {
				return nil, fmt.Errorf("video_export: compile script: %w", err)
			}
			ownsProj = true
		} else if dir := strings.TrimSpace(req.ProjectDir); dir != "" {
			var err error
			if entry := strings.TrimSpace(req.Entry); entry != "" {
				proj, err = motion.CompileProjectFile(ctx, dir, entry)
			} else {
				proj, err = motion.OpenProjectContext(ctx, dir)
			}
			if err != nil {
				return nil, fmt.Errorf("video_export: open project: %w", err)
			}
			ownsProj = true
		}
	}
	if proj == nil {
		return nil, errors.New("video_export: project, script, or projectDir is required")
	}
	if ownsProj {
		defer proj.Close()
	}

	defaultW := 960
	defaultH := 540
	defaultFPS := 30.0
	defaultDur := 3.0
	if proj.Stage.Width > 0 {
		defaultW = proj.Stage.Width
	}
	if proj.Stage.Height > 0 {
		defaultH = proj.Stage.Height
	}
	if proj.Stage.FPS >= 1 {
		defaultFPS = proj.Stage.FPS
	}
	if proj.Stage.Duration > 0 {
		defaultDur = proj.Stage.Duration
	}

	width := ensureEvenExportDim(req.Width, defaultW)
	height := ensureEvenExportDim(req.Height, defaultH)
	fps := req.FPS
	if fps <= 0 || math.IsNaN(fps) || math.IsInf(fps, 0) {
		fps = defaultFPS
	}
	fps = max(1.0, min(60.0, math.Round(fps)))

	dur := req.DurationSecs
	if dur <= 0 || math.IsNaN(dur) || math.IsInf(dur, 0) {
		dur = defaultDur
	}
	totalFrames := max(1, int(math.Round(dur*fps)))
	if totalFrames > MaxExportFrames {
		return nil, fmt.Errorf("video_export: %d frames exceeds limit of %d", totalFrames, MaxExportFrames)
	}

	if dir := filepath.Dir(req.OutPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("video_export: mkdir %q: %w", dir, err)
		}
	}

	// 2. Prepare optional audio WAV mixdown using pkg/audio.
	audioPath, cleanupAudio, err := prepareAudioMixdown(req, proj, dur)
	if err != nil {
		return nil, err
	}
	defer cleanupAudio()
	hasAudio := audioPath != ""

	renderFrame := func(frameIdx int) (*image.RGBA, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		tSecs := float64(frameIdx) / fps
		return proj.RenderStill(tSecs, width, height)
	}

	emitProgress := func(frame int, codec, phase string) {
		if req.OnProgress == nil {
			return
		}
		pct := 0.0
		if totalFrames > 0 {
			pct = min(100.0, float64(frame)*100.0/float64(totalFrames))
		}
		req.OnProgress(VideoExportProgress{
			Frame:       frame,
			TotalFrames: totalFrames,
			Percent:     pct,
			ElapsedSecs: time.Since(startTime).Seconds(),
			Codec:       codec,
			Phase:       phase,
		})
	}

	// 3. Choose encoder: ffmpeg hardware/software H.264 for MP4/MOV, or pure-Go fallback.
	var (
		usedCodec string
		hwAccel   bool
	)
	ffPath, ffEncs := probeFFmpeg()
	useFFmpeg := !req.DisableExternalEncoders && ffPath != "" && (format == VideoFormatMP4 || format == VideoFormatMOV)

	if useFFmpeg {
		codec, hw := selectFFmpegCodec(ffEncs)
		emitProgress(0, codec, "prepare")
		err := encodeWithFFmpeg(ctx, ffPath, codec, format, req.OutPath, audioPath, width, height, fps, totalFrames, renderFrame, func(f int) {
			emitProgress(f, codec, "render")
		})
		if err != nil && hw && ctx.Err() == nil {
			fallbackCodec := "mpeg4"
			if strings.Contains(ffEncs, "libx264") {
				fallbackCodec = "libx264"
			}
			codec, hw = fallbackCodec, false
			err = encodeWithFFmpeg(ctx, ffPath, codec, format, req.OutPath, audioPath, width, height, fps, totalFrames, renderFrame, func(f int) {
				emitProgress(f, codec, "render")
			})
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			useFFmpeg = false
		} else {
			usedCodec = codec
			hwAccel = hw
		}
	}

	if !useFFmpeg {
		switch format {
		case VideoFormatGIF:
			usedCodec = "gif-purego"
			emitProgress(0, usedCodec, "prepare")
			if err := encodeAnimatedGIF(ctx, req.OutPath, fps, totalFrames, renderFrame, func(f int) {
				emitProgress(f, usedCodec, "render")
			}); err != nil {
				return nil, err
			}
			hasAudio = false
		case VideoFormatAVI:
			usedCodec = "mjpeg-avi-purego"
			emitProgress(0, usedCodec, "prepare")
			if err := encodeMJPEGAVI(ctx, req.OutPath, width, height, fps, totalFrames, renderFrame, func(f int) {
				emitProgress(f, usedCodec, "render")
			}); err != nil {
				return nil, err
			}
			hasAudio = false
		default:
			usedCodec = "mjpeg-mp4-purego"
			emitProgress(0, usedCodec, "prepare")
			if err := encodePureGoMJPEGMP4(ctx, req.OutPath, format, width, height, fps, totalFrames, renderFrame, func(f int) {
				emitProgress(f, usedCodec, "render")
			}); err != nil {
				return nil, err
			}
			hasAudio = false
		}
	}

	emitProgress(totalFrames, usedCodec, "finalize")

	rawOut, err := os.ReadFile(req.OutPath)
	if err != nil {
		return nil, fmt.Errorf("video_export: read output: %w", err)
	}
	sum := sha256.Sum256(rawOut)
	emitProgress(totalFrames, usedCodec, "done")

	return &VideoExportResult{
		Path:                req.OutPath,
		Format:              format,
		Codec:               usedCodec,
		HardwareAccelerated: hwAccel,
		Bytes:               int64(len(rawOut)),
		SHA256:              hex.EncodeToString(sum[:]),
		Width:               width,
		Height:              height,
		FPS:                 fps,
		Frames:              totalFrames,
		DurationSecs:        float64(totalFrames) / fps,
		HasAudio:            hasAudio,
	}, nil
}

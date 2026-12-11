package platform

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/pkg/audio"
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

var (
	ffmpegProbeOnce sync.Once
	ffmpegPathCache string
	ffmpegEncCache  string
)

func probeFFmpeg() (string, string) {
	ffmpegProbeOnce.Do(func() {
		p, err := exec.LookPath("ffmpeg")
		if err != nil {
			return
		}
		ffmpegPathCache = p
		out, err := exec.Command(p, "-hide_banner", "-encoders").CombinedOutput()
		if err == nil {
			ffmpegEncCache = string(out)
		}
	})
	return ffmpegPathCache, ffmpegEncCache
}

func selectFFmpegCodec(encoders string) (codec string, hwAccel bool) {
	if runtime.GOOS == "darwin" && strings.Contains(encoders, "h264_videotoolbox") {
		return "h264_videotoolbox", true
	}
	if strings.Contains(encoders, "libx264") {
		return "libx264", false
	}
	return "mpeg4", false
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

func prepareAudioMixdown(req VideoExportRequest, proj *motion.Project, durationSecs float64) (string, func(), error) {
	noop := func() {}
	if strings.TrimSpace(req.AudioWAVPath) != "" {
		return req.AudioWAVPath, noop, nil
	}
	if len(req.AudioPCM) > 0 {
		sr := req.AudioSampleRate
		if sr == 0 {
			sr = 44100
		}
		ch := req.AudioChannels
		if ch == 0 {
			ch = 1
		}
		wavBytes := audio.EncodeWavPCM16(sr, ch, req.AudioPCM)
		return writeTempWAV(wavBytes)
	}
	if proj == nil || len(proj.Audio) == 0 {
		return "", noop, nil
	}
	const sampleRate = uint32(44100)
	totalSamples := max(1, int(math.Round(durationSecs*float64(sampleRate))))
	mix := make([]float64, totalSamples)
	anyCue := false
	for _, clip := range proj.Audio {
		gain := math.Pow(10, clip.GainDB/20.0)
		if gain <= 0 {
			gain = 1.0
		}
		startIdx := max(0, int(math.Round(clip.Start*float64(sampleRate))))
		if startIdx >= totalSamples {
			continue
		}
		srcPath := clip.FullPath
		if srcPath == "" {
			srcPath = clip.Src
			if srcPath != "" && !filepath.IsAbs(srcPath) && req.ProjectDir != "" {
				srcPath = filepath.Join(req.ProjectDir, srcPath)
			}
		}
		if srcPath == "" {
			continue
		}
		raw, err := os.ReadFile(srcPath)
		if err != nil {
			continue
		}
		dec, err := audio.DecodeWavPCM16(raw)
		if err != nil || len(dec.Samples) == 0 {
			continue
		}
		step := max(1, int(dec.Channels))
		for i := 0; i < len(dec.Samples); i += step {
			dst := startIdx + i/step
			if dst >= totalSamples {
				break
			}
			mix[dst] += float64(audio.I16ToF32(dec.Samples[i])) * gain
		}
		anyCue = true
	}
	if !anyCue {
		return "", noop, nil
	}
	pcm := make([]int16, totalSamples)
	for i, v := range mix {
		pcm[i] = audio.F32ToI16(float32(max(-1.0, min(1.0, v))))
	}
	return writeTempWAV(audio.EncodeWavPCM16(sampleRate, 1, pcm))
}

func writeTempWAV(wavBytes []byte) (string, func(), error) {
	f, err := os.CreateTemp("", "motion-audio-*.wav")
	if err != nil {
		return "", func() {}, fmt.Errorf("video_export: temp wav: %w", err)
	}
	path := f.Name()
	if _, err := f.Write(wavBytes); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return "", func() {}, fmt.Errorf("video_export: write temp wav: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", func() {}, err
	}
	return path, func() { _ = os.Remove(path) }, nil
}

func encodeWithFFmpeg(
	ctx context.Context,
	ffmpegPath, codec string,
	format VideoExportFormat,
	outPath, audioPath string,
	width, height int,
	fps float64,
	totalFrames int,
	renderFrame func(int) (*image.RGBA, error),
	onFrame func(int),
) error {
	args := []string{
		"-y",
		"-hide_banner",
		"-loglevel", "error",
		"-f", "rawvideo",
		"-pixel_format", "rgba",
		"-video_size", fmt.Sprintf("%dx%d", width, height),
		"-framerate", strconv.Itoa(int(math.Round(fps))),
		"-i", "pipe:0",
	}
	if audioPath != "" {
		args = append(args, "-i", audioPath)
	}
	args = append(args, "-c:v", codec)
	if codec == "libx264" {
		args = append(args, "-preset", "fast", "-crf", "20")
	} else if codec == "h264_videotoolbox" {
		args = append(args, "-b:v", "6M")
	}
	args = append(args, "-pix_fmt", "yuv420p")
	if audioPath != "" {
		args = append(args, "-c:a", "aac", "-b:a", "128k", "-shortest")
	}
	if format == VideoFormatMP4 || format == VideoFormatMOV {
		args = append(args, "-movflags", "+faststart")
	}
	args = append(args, outPath)

	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("video_export: ffmpeg stdin: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("video_export: start ffmpeg: %w", err)
	}

	var writeErr error
	for f := range totalFrames {
		img, err := renderFrame(f)
		if err != nil {
			writeErr = err
			break
		}
		if _, err := stdin.Write(img.Pix); err != nil {
			writeErr = err
			break
		}
		onFrame(f + 1)
	}
	_ = stdin.Close()
	waitErr := cmd.Wait()
	if writeErr != nil {
		return writeErr
	}
	if waitErr != nil {
		return fmt.Errorf("video_export: ffmpeg (%s): %w: %s", codec, waitErr, strings.TrimSpace(stderr.String()))
	}
	return nil
}

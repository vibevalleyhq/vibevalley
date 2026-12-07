package platform

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/kit/audio"
	"vibevalley.dev/vibevalley/kit/dolly"
)

// MaxExportFrames caps a single export at 5 minutes @ 30fps matching apps/mac/src/platform/video_export.rs.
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

// VideoExportRequest parameterizes a Dolly video export job.
type VideoExportRequest struct {
	ProjectDir              string
	Entry                   string
	Spec                    *dolly.DollySceneSpec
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

// ExportMP4 exports a Dolly scene/project to an H.264 (or pure-Go MJPEG fallback) `.mp4` file.
func ExportMP4(ctx context.Context, req VideoExportRequest) (*VideoExportResult, error) {
	if req.Format == "" {
		req.Format = VideoFormatMP4
	}
	return ExportVideo(ctx, req)
}

// ExportVideo renders a Dolly scene, script, or project frame-by-frame into MP4, MOV, AVI, or GIF.
func ExportVideo(ctx context.Context, req VideoExportRequest) (*VideoExportResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(req.OutPath) == "" {
		return nil, errors.New("video_export: outPath is required")
	}
	startTime := time.Now()
	format := inferExportFormat(req)

	// 1. Resolve source (Spec, inline Script, or ProjectDir).
	var (
		spec       = req.Spec
		scriptSrc  = strings.TrimSpace(req.Script)
		defaultW   = 960
		defaultH   = 540
		defaultFPS = 30.0
		defaultDur = 3.0
	)
	if spec == nil && scriptSrc == "" && strings.TrimSpace(req.ProjectDir) != "" {
		snap, err := dolly.ScanProjectSnapshot(req.ProjectDir)
		if err != nil {
			return nil, fmt.Errorf("video_export: scan project: %w", err)
		}
		if snap.Manifest.Width > 0 {
			defaultW = int(snap.Manifest.Width)
		}
		if snap.Manifest.Height > 0 {
			defaultH = int(snap.Manifest.Height)
		}
		if snap.Manifest.FPS > 0 {
			defaultFPS = snap.Manifest.FPS
		}
		if snap.Manifest.DurationSecs > 0 {
			defaultDur = snap.Manifest.DurationSecs
		}
		entry := strings.TrimSpace(req.Entry)
		if entry == "" {
			entry = snap.ActiveEntry
		}
		if entry == "" {
			return nil, errors.New("video_export: no playable Dolly scene found in project")
		}
		raw, err := os.ReadFile(filepath.Join(req.ProjectDir, entry))
		if err != nil {
			return nil, fmt.Errorf("video_export: read scene %q: %w", entry, err)
		}
		scriptSrc = string(raw)
	}
	if spec == nil && scriptSrc == "" {
		return nil, errors.New("video_export: spec, script, or projectDir is required")
	}

	if spec == nil {
		// Probe t=0 to extract width/height/duration/audio cues and detect JSON vs dynamic JS.
		parsed, isScript, err := dolly.ValidateSource(scriptSrc)
		if err != nil {
			return nil, fmt.Errorf("video_export: validate source: %w", err)
		}
		if !isScript {
			spec = parsed
			scriptSrc = ""
		} else {
			ev0, err := dolly.EvaluateScript(ctx, scriptSrc, 0, req.Dark, dolly.DefaultRuntimeLimits())
			if err != nil {
				return nil, fmt.Errorf("video_export: evaluate initial frame: %w", err)
			}
			if ev0.Spec != nil {
				spec = ev0.Spec
			}
			if ev0.Width > 0 {
				defaultW = int(math.Round(ev0.Width))
			}
			if ev0.Height > 0 {
				defaultH = int(math.Round(ev0.Height))
			}
			if ev0.DurationSecs > 0 {
				defaultDur = ev0.DurationSecs
			}
		}
	}

	if spec != nil {
		if spec.Width != nil && *spec.Width > 0 {
			defaultW = int(math.Round(*spec.Width))
		}
		if spec.Height != nil && *spec.Height > 0 {
			defaultH = int(math.Round(*spec.Height))
		}
		if spec.FPS != nil && *spec.FPS >= 1 {
			defaultFPS = *spec.FPS
		}
		if spec.Duration != nil && *spec.Duration > 0 {
			defaultDur = *spec.Duration
		}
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

	// 2. Prepare optional audio WAV mixdown using kit/audio.
	audioPath, cleanupAudio, err := prepareAudioMixdown(req, spec, dur)
	if err != nil {
		return nil, err
	}
	defer cleanupAudio()
	hasAudio := audioPath != ""

	renderFrame := func(frameIdx int) (*image.RGBA, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		frameSpec := spec
		if scriptSrc != "" {
			tSecs := float64(frameIdx) / fps
			ev, err := dolly.EvaluateScript(ctx, scriptSrc, tSecs, req.Dark, dolly.DefaultRuntimeLimits())
			if err != nil {
				return nil, fmt.Errorf("video_export: script frame %d: %w", frameIdx, err)
			}
			frameSpec = ev.Spec
		}
		return dolly.RenderRGBA(frameSpec, frameIdx, fps, width, height, req.Dark)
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
			// Retry with software libx264/mpeg4 if hardware encoder unavailable in sandbox/CI.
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
			// Fall through to pure-Go container encoder if ffmpeg invocation fails.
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

func prepareAudioMixdown(req VideoExportRequest, spec *dolly.DollySceneSpec, durationSecs float64) (string, func(), error) {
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
	if spec == nil || len(spec.Audio) == 0 {
		return "", noop, nil
	}
	const sampleRate = uint32(44100)
	totalSamples := max(1, int(math.Round(durationSecs*float64(sampleRate))))
	mix := make([]float64, totalSamples)
	anyCue := false
	for _, cue := range spec.Audio {
		if cue.Muted {
			continue
		}
		gain := cue.Gain
		if gain <= 0 {
			gain = 1.0
		}
		startIdx := max(0, int(math.Round(cue.Start*float64(sampleRate))))
		if startIdx >= totalSamples {
			continue
		}
		if cue.Src != "" && !strings.HasPrefix(cue.Src, "synth:") {
			srcPath := cue.Src
			if !filepath.IsAbs(srcPath) && req.ProjectDir != "" {
				srcPath = filepath.Join(req.ProjectDir, srcPath)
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
			continue
		}
		// Synthesize subtle deterministic chime cue for synth:* cues.
		cueDur := cue.Duration
		if cueDur <= 0 {
			cueDur = 0.25
		}
		n := min(totalSamples-startIdx, int(math.Round(cueDur*float64(sampleRate))))
		for i := range n {
			t := float64(i) / float64(sampleRate)
			env := math.Exp(-t * 10.0)
			mix[startIdx+i] += math.Sin(2.0*math.Pi*523.25*t) * env * 0.25 * gain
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
	f, err := os.CreateTemp("", "dolly-audio-*.wav")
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

func encodeAnimatedGIF(
	ctx context.Context,
	outPath string,
	fps float64,
	totalFrames int,
	renderFrame func(int) (*image.RGBA, error),
	onFrame func(int),
) error {
	delay := max(2, int(math.Round(100.0/fps)))
	anim := &gif.GIF{
		Image: make([]*image.Paletted, 0, totalFrames),
		Delay: make([]int, 0, totalFrames),
	}
	for f := range totalFrames {
		if err := ctx.Err(); err != nil {
			return err
		}
		img, err := renderFrame(f)
		if err != nil {
			return err
		}
		pal := image.NewPaletted(img.Bounds(), palette.Plan9)
		draw.FloydSteinberg.Draw(pal, img.Bounds(), img, image.Point{})
		anim.Image = append(anim.Image, pal)
		anim.Delay = append(anim.Delay, delay)
		onFrame(f + 1)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, anim); err != nil {
		return fmt.Errorf("video_export: gif encode: %w", err)
	}
	return os.WriteFile(outPath, buf.Bytes(), 0o644)
}

func encodeMJPEGAVI(
	ctx context.Context,
	outPath string,
	width, height int,
	fps float64,
	totalFrames int,
	renderFrame func(int) (*image.RGBA, error),
	onFrame func(int),
) error {
	frames := make([][]byte, 0, totalFrames)
	for f := range totalFrames {
		if err := ctx.Err(); err != nil {
			return err
		}
		img, err := renderFrame(f)
		if err != nil {
			return err
		}
		var jb bytes.Buffer
		if err := jpeg.Encode(&jb, img, &jpeg.Options{Quality: 85}); err != nil {
			return fmt.Errorf("video_export: jpeg frame %d: %w", f, err)
		}
		frames = append(frames, jb.Bytes())
		onFrame(f + 1)
	}

	// Build RIFF AVI MJPEG stream.
	var movi bytes.Buffer
	movi.WriteString("movi")
	var idx1 bytes.Buffer
	offset := uint32(4)
	maxChunk := uint32(0)
	for _, jf := range frames {
		sz := uint32(len(jf))
		if sz > maxChunk {
			maxChunk = sz
		}
		movi.WriteString("00dc")
		_ = binary.Write(&movi, binary.LittleEndian, sz)
		movi.Write(jf)
		if sz%2 == 1 {
			movi.WriteByte(0)
		}
		idx1.WriteString("00dc")
		_ = binary.Write(&idx1, binary.LittleEndian, uint32(0x10)) // AVIIF_KEYFRAME
		_ = binary.Write(&idx1, binary.LittleEndian, offset)
		_ = binary.Write(&idx1, binary.LittleEndian, sz)
		padded := sz + (sz % 2)
		offset += 8 + padded
	}

	usPerFrame := uint32(math.Round(1_000_000.0 / fps))
	var avih bytes.Buffer
	_ = binary.Write(&avih, binary.LittleEndian, [14]uint32{
		usPerFrame,
		maxChunk * uint32(fps),
		0,
		0x10, // AVIF_HASINDEX
		uint32(len(frames)),
		0,
		1,
		maxChunk,
		uint32(width),
		uint32(height),
		0, 0, 0, 0,
	})

	var strh bytes.Buffer
	strh.WriteString("vids")
	strh.WriteString("MJPG")
	_ = binary.Write(&strh, binary.LittleEndian, [12]uint32{
		0, 0, 0, 1, uint32(math.Round(fps)), 0, uint32(len(frames)), maxChunk, 0, 0,
		uint32(width) | (uint32(height) << 16), 0,
	})

	var strf bytes.Buffer
	_ = binary.Write(&strf, binary.LittleEndian, uint32(40))
	_ = binary.Write(&strf, binary.LittleEndian, int32(width))
	_ = binary.Write(&strf, binary.LittleEndian, int32(height))
	_ = binary.Write(&strf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&strf, binary.LittleEndian, uint16(24))
	strf.WriteString("MJPG")
	_ = binary.Write(&strf, binary.LittleEndian, uint32(width*height*3))
	_ = binary.Write(&strf, binary.LittleEndian, [4]uint32{0, 0, 0, 0})

	var strl bytes.Buffer
	strl.WriteString("strl")
	writeRIFFChunk(&strl, "strh", strh.Bytes())
	writeRIFFChunk(&strl, "strf", strf.Bytes())

	var hdrl bytes.Buffer
	hdrl.WriteString("hdrl")
	writeRIFFChunk(&hdrl, "avih", avih.Bytes())
	writeRIFFChunk(&hdrl, "LIST", strl.Bytes())

	var body bytes.Buffer
	body.WriteString("AVI ")
	writeRIFFChunk(&body, "LIST", hdrl.Bytes())
	writeRIFFChunk(&body, "LIST", movi.Bytes())
	writeRIFFChunk(&body, "idx1", idx1.Bytes())

	var out bytes.Buffer
	writeRIFFChunk(&out, "RIFF", body.Bytes())
	return os.WriteFile(outPath, out.Bytes(), 0o644)
}

func writeRIFFChunk(dst *bytes.Buffer, fourCC string, payload []byte) {
	dst.WriteString(fourCC)
	_ = binary.Write(dst, binary.LittleEndian, uint32(len(payload)))
	dst.Write(payload)
	if len(payload)%2 == 1 {
		dst.WriteByte(0)
	}
}

// encodePureGoMJPEGMP4 writes a valid ISO BMFF (.mp4 / .mov) container carrying MJPEG video samples
// with ftyp, mdat, and moov/trak/stbl boxes when no external ffmpeg binary is present.
func encodePureGoMJPEGMP4(
	ctx context.Context,
	outPath string,
	format VideoExportFormat,
	width, height int,
	fps float64,
	totalFrames int,
	renderFrame func(int) (*image.RGBA, error),
	onFrame func(int),
) error {
	jpegs := make([][]byte, 0, totalFrames)
	for f := range totalFrames {
		if err := ctx.Err(); err != nil {
			return err
		}
		img, err := renderFrame(f)
		if err != nil {
			return err
		}
		var jb bytes.Buffer
		if err := jpeg.Encode(&jb, img, &jpeg.Options{Quality: 85}); err != nil {
			return fmt.Errorf("video_export: mp4 jpeg frame %d: %w", f, err)
		}
		jpegs = append(jpegs, jb.Bytes())
		onFrame(f + 1)
	}

	brand := "isom"
	if format == VideoFormatMOV {
		brand = "qt  "
	}
	var ftypBody bytes.Buffer
	ftypBody.WriteString(brand)
	_ = binary.Write(&ftypBody, binary.BigEndian, uint32(512))
	ftypBody.WriteString("isomiso2mp41")
	ftypBox := makeMP4Box("ftyp", ftypBody.Bytes())

	mdatHeaderSize := uint32(8)
	baseOffset := uint32(len(ftypBox)) + mdatHeaderSize
	var mdatBody bytes.Buffer
	offsets := make([]uint32, len(jpegs))
	sizes := make([]uint32, len(jpegs))
	cur := baseOffset
	for i, jf := range jpegs {
		offsets[i] = cur
		sizes[i] = uint32(len(jf))
		mdatBody.Write(jf)
		cur += uint32(len(jf))
	}
	mdatBox := makeMP4Box("mdat", mdatBody.Bytes())

	timescale := uint32(math.Round(fps)) * 100
	sampleDelta := uint32(100)
	duration := uint32(len(jpegs)) * sampleDelta

	moovBox := buildMP4Moov(width, height, timescale, duration, sampleDelta, sizes, offsets)

	var out bytes.Buffer
	out.Write(ftypBox)
	out.Write(mdatBox)
	out.Write(moovBox)
	return os.WriteFile(outPath, out.Bytes(), 0o644)
}

func makeMP4Box(kind string, body []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(8+len(body)))
	b.WriteString(kind)
	b.Write(body)
	return b.Bytes()
}

func makeMP4FullBox(kind string, version byte, flags uint32, body []byte) []byte {
	var full bytes.Buffer
	_ = binary.Write(&full, binary.BigEndian, (uint32(version)<<24)|(flags&0xFFFFFF))
	full.Write(body)
	return makeMP4Box(kind, full.Bytes())
}

func buildMP4Moov(width, height int, timescale, duration, sampleDelta uint32, sizes, offsets []uint32) []byte {
	identityMatrix := [9]uint32{0x00010000, 0, 0, 0, 0x00010000, 0, 0, 0, 0x40000000}

	var mvhd bytes.Buffer
	_ = binary.Write(&mvhd, binary.BigEndian, uint32(0)) // creation
	_ = binary.Write(&mvhd, binary.BigEndian, uint32(0)) // mod
	_ = binary.Write(&mvhd, binary.BigEndian, timescale)
	_ = binary.Write(&mvhd, binary.BigEndian, duration)
	_ = binary.Write(&mvhd, binary.BigEndian, uint32(0x00010000)) // rate 1.0
	_ = binary.Write(&mvhd, binary.BigEndian, uint16(0x0100))     // volume 1.0
	mvhd.Write(make([]byte, 10))
	_ = binary.Write(&mvhd, binary.BigEndian, identityMatrix)
	mvhd.Write(make([]byte, 24))
	_ = binary.Write(&mvhd, binary.BigEndian, uint32(2)) // next_track_ID
	mvhdBox := makeMP4FullBox("mvhd", 0, 0, mvhd.Bytes())

	var tkhd bytes.Buffer
	_ = binary.Write(&tkhd, binary.BigEndian, uint32(0)) // creation
	_ = binary.Write(&tkhd, binary.BigEndian, uint32(0)) // mod
	_ = binary.Write(&tkhd, binary.BigEndian, uint32(1)) // track_ID
	_ = binary.Write(&tkhd, binary.BigEndian, uint32(0))
	_ = binary.Write(&tkhd, binary.BigEndian, duration)
	tkhd.Write(make([]byte, 16))
	_ = binary.Write(&tkhd, binary.BigEndian, identityMatrix)
	_ = binary.Write(&tkhd, binary.BigEndian, uint32(width)<<16)
	_ = binary.Write(&tkhd, binary.BigEndian, uint32(height)<<16)
	tkhdBox := makeMP4FullBox("tkhd", 0, 3, tkhd.Bytes())

	var mdhd bytes.Buffer
	_ = binary.Write(&mdhd, binary.BigEndian, uint32(0))
	_ = binary.Write(&mdhd, binary.BigEndian, uint32(0))
	_ = binary.Write(&mdhd, binary.BigEndian, timescale)
	_ = binary.Write(&mdhd, binary.BigEndian, duration)
	_ = binary.Write(&mdhd, binary.BigEndian, uint16(0x55C4))
	_ = binary.Write(&mdhd, binary.BigEndian, uint16(0))
	mdhdBox := makeMP4FullBox("mdhd", 0, 0, mdhd.Bytes())

	var hdlr bytes.Buffer
	_ = binary.Write(&hdlr, binary.BigEndian, uint32(0))
	hdlr.WriteString("vide")
	hdlr.Write(make([]byte, 12))
	hdlr.WriteString("Dolly Video\x00")
	hdlrBox := makeMP4FullBox("hdlr", 0, 0, hdlr.Bytes())

	vmhdBox := makeMP4FullBox("vmhd", 0, 1, make([]byte, 8))
	urlBox := makeMP4FullBox("url ", 0, 1, nil)
	var dref bytes.Buffer
	_ = binary.Write(&dref, binary.BigEndian, uint32(1))
	dref.Write(urlBox)
	dinfBox := makeMP4Box("dinf", makeMP4FullBox("dref", 0, 0, dref.Bytes()))

	// VisualSampleEntry for Photo-JPEG ("jpeg")
	var jpegEntry bytes.Buffer
	jpegEntry.Write(make([]byte, 6))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint16(1)) // data_reference_index
	jpegEntry.Write(make([]byte, 16))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint16(width))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint16(height))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint32(0x00480000)) // 72dpi
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint32(0x00480000))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint32(0))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint16(1))
	jpegEntry.Write(make([]byte, 32))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint16(0x0018))
	_ = binary.Write(&jpegEntry, binary.BigEndian, int16(-1))
	var stsd bytes.Buffer
	_ = binary.Write(&stsd, binary.BigEndian, uint32(1))
	stsd.Write(makeMP4Box("jpeg", jpegEntry.Bytes()))
	stsdBox := makeMP4FullBox("stsd", 0, 0, stsd.Bytes())

	var stts bytes.Buffer
	_ = binary.Write(&stts, binary.BigEndian, uint32(1))
	_ = binary.Write(&stts, binary.BigEndian, uint32(len(sizes)))
	_ = binary.Write(&stts, binary.BigEndian, sampleDelta)
	sttsBox := makeMP4FullBox("stts", 0, 0, stts.Bytes())

	var stsc bytes.Buffer
	_ = binary.Write(&stsc, binary.BigEndian, uint32(1))
	_ = binary.Write(&stsc, binary.BigEndian, uint32(1))
	_ = binary.Write(&stsc, binary.BigEndian, uint32(1))
	_ = binary.Write(&stsc, binary.BigEndian, uint32(1))
	stscBox := makeMP4FullBox("stsc", 0, 0, stsc.Bytes())

	var stsz bytes.Buffer
	_ = binary.Write(&stsz, binary.BigEndian, uint32(0))
	_ = binary.Write(&stsz, binary.BigEndian, uint32(len(sizes)))
	for _, s := range sizes {
		_ = binary.Write(&stsz, binary.BigEndian, s)
	}
	stszBox := makeMP4FullBox("stsz", 0, 0, stsz.Bytes())

	var stco bytes.Buffer
	_ = binary.Write(&stco, binary.BigEndian, uint32(len(offsets)))
	for _, o := range offsets {
		_ = binary.Write(&stco, binary.BigEndian, o)
	}
	stcoBox := makeMP4FullBox("stco", 0, 0, stco.Bytes())

	var stbl bytes.Buffer
	stbl.Write(stsdBox)
	stbl.Write(sttsBox)
	stbl.Write(stscBox)
	stbl.Write(stszBox)
	stbl.Write(stcoBox)
	stblBox := makeMP4Box("stbl", stbl.Bytes())

	var minf bytes.Buffer
	minf.Write(vmhdBox)
	minf.Write(dinfBox)
	minf.Write(stblBox)
	minfBox := makeMP4Box("minf", minf.Bytes())

	var mdia bytes.Buffer
	mdia.Write(mdhdBox)
	mdia.Write(hdlrBox)
	mdia.Write(minfBox)
	mdiaBox := makeMP4Box("mdia", mdia.Bytes())

	var trak bytes.Buffer
	trak.Write(tkhdBox)
	trak.Write(mdiaBox)
	trakBox := makeMP4Box("trak", trak.Bytes())

	var moov bytes.Buffer
	moov.Write(mvhdBox)
	moov.Write(trakBox)
	return makeMP4Box("moov", moov.Bytes())
}

package platform

import (
	"bytes"
	"context"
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

	"vibevalley.dev/vibevalley/pkg/audio"
	"vibevalley.dev/vibevalley/pkg/motion"
)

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

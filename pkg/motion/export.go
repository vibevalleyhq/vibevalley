package motion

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
	"time"

	"github.com/egoist/mygo/plugins/render"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ExportOptions configures direct hardware MP4/MOV video export via mygo/plugins/render.
type ExportOptions struct {
	Width      int
	Height     int
	FPS        float64
	StartSecs  float64
	Duration   float64
	Codec      render.Codec
	OnProgress func(frame, total int)
}

// ExportReceipt summarizes a completed direct TSX -> MP4 export.
type ExportReceipt struct {
	Path         string
	Bytes        int64
	SHA256       string
	Width        int
	Height       int
	FPS          float64
	Frames       int
	DurationSecs float64
	HasAudio     bool
}

// RenderStill renders a single frame of proj at tSecs into an RGBA image via mygo/plugins/render.
func (p *Project) RenderStill(tSecs float64, width, height int) (*image.RGBA, error) {
	if p == nil {
		return nil, fmt.Errorf("motion: nil project")
	}
	if width <= 0 {
		width = p.Stage.Width
	}
	if height <= 0 {
		height = p.Stage.Height
	}
	// Pre-evaluate reactive JS frame outside mygo/ui's render lock so Target.load(layer)
	// and Layer.pixels() can safely use full-fidelity GPU render.Still without deadlocking.
	if p.reactiveRT != nil {
		_, _ = p.evalReactiveFrame(tSecs, false)
	}
	fps := nonZero(p.Stage.FPS, 60)
	comp := render.Composition{
		Width:  max(16, width),
		Height: max(16, height),
		FPS:    fps,
		Frames: 1,
		View: func(_ render.Frame) {
			ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Draw(func(painter *ui.Painter, r ui.Rect) {
				p.Paint(painter, r, tSecs)
			})
		},
	}
	return render.Still(comp, 0, render.Options{})
}

// RenderThumb renders an aspect-preserving thumbnail fitting within maxW x maxH.
func (p *Project) RenderThumb(tSecs float64, maxW, maxH int) (*image.RGBA, error) {
	if p == nil {
		return nil, fmt.Errorf("motion: nil project")
	}
	sw := float64(max(1, p.Stage.Width))
	sh := float64(max(1, p.Stage.Height))
	s := min(float64(max(16, maxW))/sw, float64(max(16, maxH))/sh)
	if s > 1 {
		s = 1
	}
	return p.RenderStill(tSecs, max(16, int(math.Round(sw*s))), max(16, int(math.Round(sh*s))))
}

// ExportVideo encodes proj directly to MP4/MOV via mygo/plugins/render hardware video encoding
// with muxed project audio tracks (zero external motion/ffmpeg binaries).
func (p *Project) ExportVideo(ctx context.Context, outPath string, opts ExportOptions) (*ExportReceipt, error) {
	if p == nil {
		return nil, fmt.Errorf("motion: nil project")
	}
	if outPath == "" {
		return nil, fmt.Errorf("motion: empty outPath")
	}
	w := opts.Width
	if w <= 0 {
		w = p.Stage.Width
	}
	h := opts.Height
	if h <= 0 {
		h = p.Stage.Height
	}
	w = max(64, w) &^ 1
	h = max(64, h) &^ 1
	fps := nonZero(opts.FPS, nonZero(p.Stage.FPS, 60))
	startSecs := max(0.0, opts.StartSecs)
	dur := opts.Duration
	if dur <= 0 {
		dur = max(0.5, p.Stage.Duration-startSecs)
	}
	totalFrames := max(1, int(math.Round(dur*fps)))

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, fmt.Errorf("motion export mkdir: %w", err)
	}

	var primarySound *render.Sound
	var audioOffset time.Duration
	if audioPath, clipStart, _ := p.PrimaryAudioClip(); audioPath != "" {
		if snd, err := render.OpenSound(audioPath); err == nil {
			primarySound = snd
			audioOffset = time.Duration(max(0.0, startSecs-clipStart) * float64(time.Second))
		}
	}

	pipe := p.startParallelExportPipeline(ctx, startSecs, fps, totalFrames)
	defer pipe.close()

	comp := render.Composition{
		Width:  w,
		Height: h,
		FPS:    fps,
		Frames: totalFrames,
		View: func(f render.Frame) {
			if primarySound != nil {
				f.Audio(primarySound, render.AudioOptions{
					Volume: 1.0,
					Start:  audioOffset,
				})
			}
			ui.Dynamic(func() {
				idx := f.Index()
				tNow := startSecs + float64(idx)/fps
				preFrame := pipe.take(idx)
				ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Draw(func(painter *ui.Painter, r ui.Rect) {
					if preFrame != nil {
						p.paintReactiveFrame(painter, r, preFrame, tNow)
						return
					}
					p.Paint(painter, r, tNow)
				})
			})
		},
	}

	ro := render.Options{Codec: opts.Codec}
	if opts.OnProgress != nil {
		ro.Progress = func(pr render.Progress) {
			opts.OnProgress(pr.Frame, pr.Frames)
		}
	}
	if err := render.Video(ctx, comp, outPath, ro); err != nil {
		if errors.Is(err, errors.ErrUnsupported) {
			ro.Encoder = render.FFmpeg
			if ffErr := render.Video(ctx, comp, outPath, ro); ffErr == nil {
				err = nil
			}
		}
		if err != nil {
			return nil, fmt.Errorf("motion render.Video: %w", err)
		}
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	return &ExportReceipt{
		Path:         outPath,
		Bytes:        int64(len(data)),
		SHA256:       hex.EncodeToString(sum[:]),
		Width:        w,
		Height:       h,
		FPS:          fps,
		Frames:       totalFrames,
		DurationSecs: float64(totalFrames) / fps,
		HasAudio:     primarySound != nil,
	}, nil
}

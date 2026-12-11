package motion

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

type videoMeta struct {
	Width    int
	Height   int
	Duration float64
	FPS      float64
}

type videoFrameKey struct {
	path  string
	frame int
	w, h  int
}

type videoLRUEntry struct {
	key videoFrameKey
	bm  *ui.Bitmap
}

type videoDecoderCache struct {
	mu    sync.Mutex
	metas map[string]videoMeta
	lru   []videoLRUEntry
}

const maxCachedVideoFrames = 48

func newVideoDecoderCache() *videoDecoderCache {
	return &videoDecoderCache{
		metas: make(map[string]videoMeta),
	}
}

func (vc *videoDecoderCache) probe(fullPath string) videoMeta {
	vc.mu.Lock()
	if m, ok := vc.metas[fullPath]; ok {
		vc.mu.Unlock()
		return m
	}
	vc.mu.Unlock()

	m := videoMeta{Width: 1920, Height: 1080, Duration: 10, FPS: 30}
	out, err := exec.Command(
		"ffprobe", "-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=width,height,r_frame_rate,duration",
		"-of", "json", fullPath,
	).Output()
	if err == nil {
		var parsed struct {
			Streams []struct {
				Width    int    `json:"width"`
				Height   int    `json:"height"`
				FPS      string `json:"r_frame_rate"`
				Duration string `json:"duration"`
			} `json:"streams"`
		}
		if json.Unmarshal(out, &parsed) == nil && len(parsed.Streams) > 0 {
			st := parsed.Streams[0]
			if st.Width > 0 && st.Height > 0 {
				m.Width = st.Width
				m.Height = st.Height
			}
			if d, err := strconv.ParseFloat(st.Duration, 64); err == nil && d > 0 {
				m.Duration = d
			}
			if num, den, ok := strings.Cut(st.FPS, "/"); ok {
				n, e1 := strconv.ParseFloat(num, 64)
				d, e2 := strconv.ParseFloat(den, 64)
				if e1 == nil && e2 == nil && d > 0 && n > 0 {
					m.FPS = n / d
				}
			}
		}
	}

	vc.mu.Lock()
	vc.metas[fullPath] = m
	vc.mu.Unlock()
	return m
}

func (vc *videoDecoderCache) decodeFrame(fullPath string, tSecs float64, reqW, reqH int) *ui.Bitmap {
	meta := vc.probe(fullPath)
	fps := meta.FPS
	if fps <= 0 {
		fps = 30
	}
	if tSecs < 0 {
		tSecs = 0
	}
	if meta.Duration > 0 && tSecs > meta.Duration-0.02 {
		tSecs = math.Max(0, meta.Duration-0.02)
	}
	frameIdx := int(math.Round(tSecs * fps))
	w, h := reqW, reqH
	if w <= 0 || h <= 0 {
		w, h = meta.Width, meta.Height
	}
	// Cap decode dimensions to preview-friendly 960px long edge for snappy scrubbing.
	if maxEdge := max(w, h); maxEdge > 960 {
		s := 960.0 / float64(maxEdge)
		w = max(2, int(math.Round(float64(w)*s))&^1)
		h = max(2, int(math.Round(float64(h)*s))&^1)
	}

	key := videoFrameKey{path: fullPath, frame: frameIdx, w: w, h: h}
	vc.mu.Lock()
	for i := range vc.lru {
		if vc.lru[i].key == key {
			ent := vc.lru[i]
			copy(vc.lru[i:], vc.lru[i+1:])
			vc.lru[len(vc.lru)-1] = ent
			vc.mu.Unlock()
			return ent.bm
		}
	}
	vc.mu.Unlock()

	var stdout bytes.Buffer
	cmd := exec.Command(
		"ffmpeg", "-v", "error",
		"-ss", fmt.Sprintf("%.4f", float64(frameIdx)/fps),
		"-i", fullPath,
		"-frames:v", "1",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", w, h),
		"-",
	)
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil || stdout.Len() < w*h*4 {
		return nil
	}

	img := &image.RGBA{
		Pix:    stdout.Bytes()[:w*h*4],
		Stride: w * 4,
		Rect:   image.Rect(0, 0, w, h),
	}
	bm := ui.NewBitmap(img)

	vc.mu.Lock()
	if len(vc.lru) >= maxCachedVideoFrames {
		copy(vc.lru, vc.lru[1:])
		vc.lru[len(vc.lru)-1] = videoLRUEntry{key: key, bm: bm}
	} else {
		vc.lru = append(vc.lru, videoLRUEntry{key: key, bm: bm})
	}
	vc.mu.Unlock()
	return bm
}

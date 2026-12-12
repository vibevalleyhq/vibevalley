package motion

import (
	"context"
	"image"
	"math"
	"sync"

	"github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/pkg/core"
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
	img *image.RGBA
	bm  *ui.Bitmap
}

type videoDecoderCache struct {
	mu      sync.Mutex
	assets  map[string]*platformVideoAsset
	lru     []videoLRUEntry
	freeImg []*image.RGBA
	streams []*platformVideoStream
}

const (
	maxCachedVideoFrames = 80
	maxVideoStreams      = 24
	maxStreamSkipFrames  = 6
	minSafeEvictDistance = 20
)

func newVideoDecoderCache() *videoDecoderCache {
	return &videoDecoderCache{
		assets: make(map[string]*platformVideoAsset),
	}
}

func (vc *videoDecoderCache) Close() {
	if vc == nil {
		return
	}
	vc.mu.Lock()
	streams := vc.streams
	assets := vc.assets
	vc.streams = nil
	vc.assets = nil
	vc.lru = nil
	vc.freeImg = nil
	vc.mu.Unlock()
	for _, ps := range streams {
		ps.close()
	}
	for _, pa := range assets {
		pa.close()
	}
}

func (vc *videoDecoderCache) getAsset(fullPath string) *platformVideoAsset {
	vc.mu.Lock()
	if vc.assets == nil {
		vc.assets = make(map[string]*platformVideoAsset)
	}
	if pa, ok := vc.assets[fullPath]; ok {
		vc.mu.Unlock()
		return pa
	}
	vc.mu.Unlock()

	pa := openPlatformVideoAsset(fullPath)
	if pa == nil {
		pa = &platformVideoAsset{
			meta: videoMeta{Width: 1920, Height: 1080, Duration: 10, FPS: 30},
		}
	}

	vc.mu.Lock()
	if existing, ok := vc.assets[fullPath]; ok {
		vc.mu.Unlock()
		pa.close()
		return existing
	}
	vc.assets[fullPath] = pa
	vc.mu.Unlock()
	return pa
}

func (vc *videoDecoderCache) probe(fullPath string) videoMeta {
	return vc.getAsset(fullPath).meta
}

func (vc *videoDecoderCache) resolveFrameKey(fullPath string, tSecs float64, reqW, reqH int) (videoFrameKey, *platformVideoAsset, float64) {
	pa := vc.getAsset(fullPath)
	meta := pa.meta
	fps := max(meta.FPS, 30.0)
	if tSecs < 0 {
		tSecs = 0
	}
	if meta.Duration > 0 && tSecs > meta.Duration-0.02 {
		tSecs = math.Max(0, meta.Duration-0.02)
	}
	frameIdx := int(math.Floor(tSecs*fps + 1e-4))
	w, h := reqW, reqH
	if w <= 0 || h <= 0 {
		w, h = meta.Width, meta.Height
	}
	if maxEdge := max(w, h); maxEdge > 1280 {
		s := 1280.0 / float64(maxEdge)
		w = int(math.Round(float64(w) * s))
		h = int(math.Round(float64(h) * s))
	}
	w = max(2, (w+1)&^1)
	h = max(2, (h+1)&^1)
	return videoFrameKey{path: fullPath, frame: frameIdx, w: w, h: h}, pa, fps
}

func (vc *videoDecoderCache) acquireScratchRGBA(w, h int) *image.RGBA {
	vc.mu.Lock()
	for i := len(vc.freeImg) - 1; i >= 0; i-- {
		im := vc.freeImg[i]
		if im.Rect.Dx() == w && im.Rect.Dy() == h {
			vc.freeImg = append(vc.freeImg[:i], vc.freeImg[i+1:]...)
			vc.mu.Unlock()
			return im
		}
	}
	vc.mu.Unlock()
	return image.NewRGBA(image.Rect(0, 0, w, h))
}

func (vc *videoDecoderCache) recycleScratchRGBA(im *image.RGBA) {
	if im == nil {
		return
	}
	vc.mu.Lock()
	if len(vc.freeImg) < 32 {
		vc.freeImg = append(vc.freeImg, im)
	}
	vc.mu.Unlock()
}

func (vc *videoDecoderCache) checkoutStream(key videoFrameKey) *platformVideoStream {
	vc.mu.Lock()
	defer vc.mu.Unlock()

	bestIdx := -1
	bestDelta := maxStreamSkipFrames + 1
	for i, ps := range vc.streams {
		if ps.path == key.path && ps.w == key.w && ps.h == key.h {
			delta := key.frame - ps.curFrame
			if delta >= 0 && delta <= maxStreamSkipFrames && delta < bestDelta {
				bestDelta = delta
				bestIdx = i
			}
		}
	}
	if bestIdx >= 0 {
		ps := vc.streams[bestIdx]
		vc.streams = append(vc.streams[:bestIdx], vc.streams[bestIdx+1:]...)
		return ps
	}
	return nil
}

func (vc *videoDecoderCache) checkinStream(ps *platformVideoStream) {
	if ps == nil {
		return
	}
	var evicted *platformVideoStream
	vc.mu.Lock()
	if len(vc.streams) >= maxVideoStreams {
		evicted = vc.streams[0]
		vc.streams = append(vc.streams[1:], ps)
	} else {
		vc.streams = append(vc.streams, ps)
	}
	vc.mu.Unlock()
	if evicted != nil {
		evicted.close()
	}
}

func (vc *videoDecoderCache) decodeToRGBA(key videoFrameKey, pa *platformVideoAsset, fps float64) *image.RGBA {
	ps := vc.checkoutStream(key)
	if ps == nil {
		ps = startPlatformVideoStream(pa, key.path, key.frame, key.w, key.h, fps)
		if ps == nil {
			return nil
		}
	}
	img := vc.acquireScratchRGBA(key.w, key.h)
	if !readPlatformStreamFrame(ps, key.frame, img) {
		vc.recycleScratchRGBA(img)
		ps.close()
		return nil
	}
	vc.checkinStream(ps)
	return img
}

// storeDecodedBitmap must only be called on the UI/Painter goroutine because it creates or updates *ui.Bitmap.
func (vc *videoDecoderCache) storeDecodedBitmap(key videoFrameKey, img *image.RGBA) *ui.Bitmap {
	if img == nil {
		return nil
	}
	vc.mu.Lock()
	for i := range vc.lru {
		if vc.lru[i].key == key {
			ent := vc.lru[i]
			copy(vc.lru[i:], vc.lru[i+1:])
			vc.lru[len(vc.lru)-1] = ent
			if len(vc.freeImg) < 32 {
				vc.freeImg = append(vc.freeImg, img)
			}
			vc.mu.Unlock()
			return ent.bm
		}
	}

	// Reuse an evicted matching-size *ui.Bitmap via bm.Update(img) once the LRU reaches steady state,
	// avoiding per-frame Metal texture allocation while keeping recently drawn entries untouched.
	var reusedBM *ui.Bitmap
	var oldImg *image.RGBA
	if len(vc.lru) >= maxCachedVideoFrames {
		safeLimit := max(1, len(vc.lru)-minSafeEvictDistance)
		reuseIdx := -1
		for i := range safeLimit {
			if vc.lru[i].key.w == key.w && vc.lru[i].key.h == key.h {
				reuseIdx = i
				break
			}
		}
		if reuseIdx >= 0 {
			reusedBM = vc.lru[reuseIdx].bm
			oldImg = vc.lru[reuseIdx].img
			copy(vc.lru[reuseIdx:], vc.lru[reuseIdx+1:])
			vc.lru = vc.lru[:len(vc.lru)-1]
		} else {
			oldImg = vc.lru[0].img
			copy(vc.lru, vc.lru[1:])
			vc.lru = vc.lru[:len(vc.lru)-1]
		}
	}
	if oldImg != nil && len(vc.freeImg) < 32 {
		vc.freeImg = append(vc.freeImg, oldImg)
	}
	vc.mu.Unlock()

	var bm *ui.Bitmap
	if reusedBM != nil {
		reusedBM.Update(img)
		bm = reusedBM
	} else {
		bm = ui.NewBitmap(img)
	}

	vc.mu.Lock()
	vc.lru = append(vc.lru, videoLRUEntry{key: key, img: img, bm: bm})
	vc.mu.Unlock()
	return bm
}

func (vc *videoDecoderCache) lookupLRU(key videoFrameKey) *ui.Bitmap {
	vc.mu.Lock()
	defer vc.mu.Unlock()
	for i := range vc.lru {
		if vc.lru[i].key == key {
			ent := vc.lru[i]
			copy(vc.lru[i:], vc.lru[i+1:])
			vc.lru[len(vc.lru)-1] = ent
			return ent.bm
		}
	}
	return nil
}

func (vc *videoDecoderCache) decodeFrame(fullPath string, tSecs float64, reqW, reqH int) *ui.Bitmap {
	key, pa, fps := vc.resolveFrameKey(fullPath, tSecs, reqW, reqH)
	if bm := vc.lookupLRU(key); bm != nil {
		return bm
	}
	img := vc.decodeToRGBA(key, pa, fps)
	return vc.storeDecodedBitmap(key, img)
}

type pendingVideoDecode struct {
	key videoFrameKey
	pa  *platformVideoAsset
	fps float64
	img *image.RGBA
}

func collectVideoCmds(cmds []DrawCmd, out *[]*DrawCmd) {
	for i := range cmds {
		c := &cmds[i]
		if c.Op == "video" && c.ImgSrc != "" {
			*out = append(*out, c)
		}
		if len(c.Children) > 0 {
			collectVideoCmds(c.Children, out)
		}
	}
}

func collectNodeVideos(n *ReactiveNode, visibleOut, hiddenOut *[]*DrawCmd, ancestorHidden bool) {
	if n == nil {
		return
	}
	hidden := ancestorHidden || n.Opacity <= 0.001
	if len(n.DrawCmds) > 0 {
		if hidden {
			collectVideoCmds(n.DrawCmds, hiddenOut)
		} else {
			collectVideoCmds(n.DrawCmds, visibleOut)
		}
	}
	for _, ch := range n.Children {
		collectNodeVideos(ch, visibleOut, hiddenOut, hidden)
	}
}

func canonicalVideoReqSize(meta videoMeta, dw, dh float64) (int, int) {
	w := int(math.Round(dw))
	h := int(math.Round(dh))
	if w <= 0 || h <= 0 {
		w, h = meta.Width, meta.Height
	}
	return w, h
}

func (vc *videoDecoderCache) prewarmStreamAsync(key videoFrameKey, pa *platformVideoAsset, fps float64) {
	vc.mu.Lock()
	for _, ps := range vc.streams {
		if ps.path == key.path && ps.w == key.w && ps.h == key.h {
			delta := key.frame - ps.curFrame
			if delta >= -6 && delta <= maxStreamSkipFrames {
				vc.mu.Unlock()
				return
			}
		}
	}
	vc.mu.Unlock()

	if ps := startPlatformVideoStream(pa, key.path, key.frame, key.w, key.h, fps); ps != nil {
		vc.checkinStream(ps)
	}
}

func (p *Project) prewarmVideoCmd(cmd *DrawCmd, leadSecs float64) {
	if p == nil || cmd == nil || cmd.ImgSrc == "" {
		return
	}
	p.assetMu.Lock()
	if p.videoCache == nil {
		p.videoCache = newVideoDecoderCache()
	}
	vc := p.videoCache
	p.assetMu.Unlock()

	full := resolveAssetPath(p.Dir, cmd.ImgSrc)
	meta := vc.probe(full)
	reqW, reqH := canonicalVideoReqSize(meta, cmd.DW, cmd.DH)
	vt := max(0.0, cmd.VideoTime-max(0.0, leadSecs))
	key, pa, fps := vc.resolveFrameKey(full, vt, reqW, reqH)
	vc.prewarmStreamAsync(key, pa, fps)
}

// predecodeReactiveVideos warms upcoming hidden video streams asynchronously and decodes visible
// in-frame video clips concurrently via native hardware AVAssetReader lookahead rings.
func (p *Project) predecodeReactiveVideos(frame *ReactiveFrame) {
	if p == nil || frame == nil {
		return
	}
	var cmds, hiddenCmds []*DrawCmd
	for _, layer := range frame.Layers {
		collectNodeVideos(layer.Root, &cmds, &hiddenCmds, false)
	}
	if len(cmds) == 0 && len(hiddenCmds) == 0 {
		return
	}

	p.assetMu.Lock()
	if p.videoCache == nil {
		p.videoCache = newVideoDecoderCache()
	}
	vc := p.videoCache
	p.assetMu.Unlock()

	for _, cmd := range hiddenCmds {
		full := resolveAssetPath(p.Dir, cmd.ImgSrc)
		meta := vc.probe(full)
		reqW, reqH := canonicalVideoReqSize(meta, cmd.DW, cmd.DH)
		key, pa, fps := vc.resolveFrameKey(full, cmd.VideoTime, reqW, reqH)
		vc.prewarmStreamAsync(key, pa, fps)
	}

	if len(cmds) < 2 {
		return
	}

	var jobs []pendingVideoDecode
	seen := make(map[videoFrameKey]struct{}, len(cmds))
	for _, cmd := range cmds {
		full := resolveAssetPath(p.Dir, cmd.ImgSrc)
		meta := vc.probe(full)
		reqW, reqH := canonicalVideoReqSize(meta, cmd.DW, cmd.DH)
		key, pa, fps := vc.resolveFrameKey(full, cmd.VideoTime, reqW, reqH)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if vc.lookupLRU(key) != nil {
			continue
		}
		jobs = append(jobs, pendingVideoDecode{key: key, pa: pa, fps: fps})
	}
	if len(jobs) == 0 {
		return
	}
	if len(jobs) == 1 {
		jobs[0].img = vc.decodeToRGBA(jobs[0].key, jobs[0].pa, jobs[0].fps)
		vc.storeDecodedBitmap(jobs[0].key, jobs[0].img)
		return
	}

	tg := core.NewTaskGroup(context.Background())
	var wg sync.WaitGroup
	wg.Add(len(jobs))
	for i := range jobs {
		idx := i
		tg.Go("motion-avreader-decode", func(_ context.Context) {
			defer wg.Done()
			jobs[idx].img = vc.decodeToRGBA(jobs[idx].key, jobs[idx].pa, jobs[idx].fps)
		})
	}
	wg.Wait()

	for i := range jobs {
		if jobs[i].img != nil {
			vc.storeDecodedBitmap(jobs[i].key, jobs[i].img)
		}
	}
}

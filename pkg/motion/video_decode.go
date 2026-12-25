package motion

import (
	"context"
	"image"
	"math"
	"sync"
	"time"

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

type videoPredecodedEntry struct {
	key videoFrameKey
	img *image.RGBA
}

type videoDecoderCache struct {
	mu         sync.Mutex
	assets     map[string]*platformVideoAsset
	lru        []videoLRUEntry
	predecoded []videoPredecodedEntry
	freeImg    []*image.RGBA
	streams    []*platformVideoStream
	tg         *core.TaskGroup
}

const (
	maxCachedVideoFrames = 80
	maxPredecodedFrames  = 16
	maxVideoStreams      = 24
	maxStreamSkipFrames  = 6
	minSafeEvictDistance = 20
	liveVideoReadBudget  = 2 * time.Millisecond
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
	tg := vc.tg
	vc.streams = nil
	vc.assets = nil
	vc.lru = nil
	vc.predecoded = nil
	vc.freeImg = nil
	vc.tg = nil
	vc.mu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(500 * time.Millisecond)
	}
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
	img, _ := vc.decodeToRGBATimeout(key, pa, fps, 0)
	return img
}

func (vc *videoDecoderCache) decodeToRGBATimeout(key videoFrameKey, pa *platformVideoAsset, fps float64, timeout time.Duration) (*image.RGBA, bool) {
	ps := vc.checkoutStream(key)
	if ps == nil {
		ps = startPlatformVideoStream(pa, key.path, key.frame, key.w, key.h, fps)
		if ps == nil {
			return nil, false
		}
	}
	img := vc.acquireScratchRGBA(key.w, key.h)
	ok, timedOut := readPlatformStreamFrameTimeout(ps, key.frame, img, timeout)
	if !ok {
		vc.recycleScratchRGBA(img)
		if timedOut {
			// Keep the background AVAssetReader running so the next frame picks up the decoded buffer.
			vc.checkinStream(ps)
			return nil, true
		}
		ps.close()
		return nil, false
	}
	vc.checkinStream(ps)
	return img, false
}

func (vc *videoDecoderCache) hasFrameOrPredecoded(key videoFrameKey) bool {
	vc.mu.Lock()
	defer vc.mu.Unlock()
	for i := range vc.lru {
		if vc.lru[i].key == key {
			return true
		}
	}
	for i := range vc.predecoded {
		if vc.predecoded[i].key == key {
			return true
		}
	}
	return false
}

func (vc *videoDecoderCache) storePredecodedRGBA(key videoFrameKey, img *image.RGBA) {
	if img == nil {
		return
	}
	vc.mu.Lock()
	for i := range vc.predecoded {
		if vc.predecoded[i].key == key {
			if len(vc.freeImg) < 32 {
				vc.freeImg = append(vc.freeImg, img)
			}
			vc.mu.Unlock()
			return
		}
	}
	if len(vc.predecoded) >= maxPredecodedFrames {
		evicted := vc.predecoded[0].img
		copy(vc.predecoded, vc.predecoded[1:])
		vc.predecoded = vc.predecoded[:len(vc.predecoded)-1]
		if evicted != nil && len(vc.freeImg) < 32 {
			vc.freeImg = append(vc.freeImg, evicted)
		}
	}
	vc.predecoded = append(vc.predecoded, videoPredecodedEntry{key: key, img: img})
	vc.mu.Unlock()
}

func (vc *videoDecoderCache) drainPredecoded() []videoPredecodedEntry {
	vc.mu.Lock()
	if len(vc.predecoded) == 0 {
		vc.mu.Unlock()
		return nil
	}
	out := append([]videoPredecodedEntry(nil), vc.predecoded...)
	vc.predecoded = vc.predecoded[:0]
	vc.mu.Unlock()
	return out
}

func (vc *videoDecoderCache) lookupNearestLRU(path string, targetFrame, w, h int) *ui.Bitmap {
	vc.mu.Lock()
	defer vc.mu.Unlock()
	var best *ui.Bitmap
	bestDist := int(^uint(0) >> 1)
	for i := len(vc.lru) - 1; i >= 0; i-- {
		ent := &vc.lru[i]
		if ent.key.path != path || ent.key.w != w || ent.key.h != h || ent.bm == nil {
			continue
		}
		dist := ent.key.frame - targetFrame
		if dist < 0 {
			dist = -dist
		}
		if dist < bestDist {
			bestDist = dist
			best = ent.bm
		}
	}
	return best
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

func (vc *videoDecoderCache) decodeFrameLive(fullPath string, tSecs float64, reqW, reqH int) *ui.Bitmap {
	vc.mu.Lock()
	hasAsset := vc.assets != nil && vc.assets[fullPath] != nil
	var tg *core.TaskGroup
	if !hasAsset {
		if vc.tg == nil {
			vc.tg = core.NewTaskGroup(context.Background())
		}
		tg = vc.tg
	}
	vc.mu.Unlock()
	if !hasAsset {
		// Never run cold AVURLAsset disk/track probing synchronously on the UI Draw thread;
		// probe & stream start on a managed background worker so playback stays responsive.
		tg.Go("motion-video-probe", func(ctx context.Context) {
			if ctx.Err() != nil {
				return
			}
			key, pa, fps := vc.resolveFrameKey(fullPath, tSecs, reqW, reqH)
			vc.prewarmStreamAsync(key, pa, fps)
		})
		return nil
	}
	key, pa, fps := vc.resolveFrameKey(fullPath, tSecs, reqW, reqH)
	if bm := vc.lookupLRU(key); bm != nil {
		return bm
	}
	img, timedOut := vc.decodeToRGBATimeout(key, pa, fps, liveVideoReadBudget)
	if img != nil {
		return vc.storeDecodedBitmap(key, img)
	}
	if timedOut {
		return vc.lookupNearestLRU(fullPath, key.frame, key.w, key.h)
	}
	return nil
}

// flushPredecodedVideoBitmaps promotes background-decoded RGBA buffers into GPU bitmaps on the UI goroutine.
func (p *Project) flushPredecodedVideoBitmaps() {
	if p == nil {
		return
	}
	p.assetMu.Lock()
	vc := p.videoCache
	p.assetMu.Unlock()
	if vc == nil {
		return
	}
	for _, ent := range vc.drainPredecoded() {
		vc.storeDecodedBitmap(ent.key, ent.img)
	}
}

// predecodeReactiveVideoRGBAs decodes visible video frames into CPU RGBA buffers off the main thread.
func (p *Project) predecodeReactiveVideoRGBAs(frame *reactiveFrame) {
	if p == nil || frame == nil || p.closed.Load() {
		return
	}
	var cmds, hiddenCmds []*drawCmd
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
	seen := make(map[videoFrameKey]struct{}, len(cmds))
	for _, cmd := range cmds {
		if p.closed.Load() {
			return
		}
		full := resolveAssetPath(p.Dir, cmd.ImgSrc)
		meta := vc.probe(full)
		reqW, reqH := canonicalVideoReqSize(meta, cmd.DW, cmd.DH)
		key, pa, fps := vc.resolveFrameKey(full, cmd.VideoTime, reqW, reqH)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		if vc.hasFrameOrPredecoded(key) {
			continue
		}
		if img := vc.decodeToRGBA(key, pa, fps); img != nil {
			vc.storePredecodedRGBA(key, img)
		}
	}
}

type pendingVideoDecode struct {
	key videoFrameKey
	pa  *platformVideoAsset
	fps float64
	img *image.RGBA
}

func collectVideoCmds(cmds []drawCmd, out *[]*drawCmd) {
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

func collectNodeVideos(n *reactiveNode, visibleOut, hiddenOut *[]*drawCmd, ancestorHidden bool) {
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

func (p *Project) prewarmVideoCmd(cmd *drawCmd, leadSecs float64) {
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
func (p *Project) predecodeReactiveVideos(frame *reactiveFrame) {
	if p == nil || frame == nil {
		return
	}
	var cmds, hiddenCmds []*drawCmd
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

//go:build darwin && !ios

package motion_test

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/native"
	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	ringSlabSlots = 4
	ringSlabBytes = 64 << 20
)

type oversizeEntry struct {
	slab    slabBuf
	epoch   uint64
	blobOff uint64
}

type texPoolKey struct {
	w, h    uint16
	pf      uintptr
	mip     bool
	samples uint8
	usage   uintptr
	storage uintptr
}

type texDim struct {
	w, h int
	mips bool
	key  texPoolKey
}

type pooledTexRef struct {
	key texPoolKey
	id  objc.ID
}

type slabBuf struct {
	buf  objc.ID
	ptr  unsafe.Pointer
	cap  int
	used int
}

type slabSlice struct {
	buf objc.ID
	off uintptr
}

// MetalSession executes a loaded Motion IR bundle on Apple Metal with
// pooled textures, persistent 256B-aligned Metal buffer slabs, and zero-copy IOSurface presentation.
type MetalSession struct {
	mu                 sync.Mutex
	slotMu             sync.Mutex
	eng                *metalEngine
	stream             *IRGPUStream
	renderPipes        map[uint32]objc.ID
	imageDefs          map[uint32]IRGPUImageDef
	staticImages       map[uint32]objc.ID
	staticDims         map[uint32]texDim
	staticLinear       map[uint32]objc.ID
	texPool            map[texPoolKey][]objc.ID
	slabRing           [ringSlabSlots]slabBuf
	slabRingEpoch      [ringSlabSlots]uint64
	slabBlobs          [ringSlabSlots]map[uint64]slabSlice
	frameEpoch         uint64
	gpuCompletedEpoch  uint64
	completedEpoch     atomic.Uint64
	activeSlab         int
	oversizeBlobs      map[uint64]slabSlice
	oversizeInUse      []oversizeEntry
	oversizeFree       []slabBuf
	blurKernels        map[float32]objc.ID
	clipAtlas          objc.ID
	clipAtlasH         int
	readBuf            objc.ID
	readBufLen         int
	scratch            *frameExecState
	surfSlots          []uintptr
	surfClock          uint64
	nativeTex          *native.Texture
	lastPresentedFrame int
	playheadFrame      atomic.Int64
	statHits           atomic.Uint64
	statInflightSkips  atomic.Uint64
	statSyncFallbacks  atomic.Uint64
	prefetchMu         sync.Mutex
	prefetchReq        int
	prefetchCh         chan struct{}
	prefetchTG         *core.TaskGroup
	prefetchStarted    bool
	prewarmOnce        sync.Once
	closed             bool
}

// NewMetalSession compiles the bundle's MSL shaders and uploads its static source image textures.
func NewMetalSession(prog *IRGPUProgram, stream *IRGPUStream) (*MetalSession, error) {
	eng, err := getMetalEngine()
	if err != nil {
		return nil, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	pool := objcAutoreleasePoolPush()
	defer objcAutoreleasePoolPop(pool)

	s := &MetalSession{
		eng:                eng,
		stream:             stream,
		renderPipes:        make(map[uint32]objc.ID, len(prog.Shaders)),
		imageDefs:          make(map[uint32]IRGPUImageDef, len(prog.Images)),
		staticImages:       make(map[uint32]objc.ID, len(prog.Images)),
		staticDims:         make(map[uint32]texDim, len(prog.Images)),
		staticLinear:       make(map[uint32]objc.ID),
		texPool:            make(map[texPoolKey][]objc.ID, 32),
		oversizeBlobs:      make(map[uint64]slabSlice),
		blurKernels:        make(map[float32]objc.ID),
		lastPresentedFrame: -1,
		prefetchReq:        -1,
	}
	s.playheadFrame.Store(-1)
	for i := range ringSlabSlots {
		s.slabBlobs[i] = make(map[uint64]slabSlice, 256)
	}
	s.scratch = &frameExecState{
		s:           s,
		e:           eng,
		textures:    make(map[uint32]objc.ID, 32),
		texDims:     make(map[uint32]texDim, 32),
		depths:      make(map[uint32]objc.ID, 8),
		depthKeys:   make(map[uint32]texPoolKey, 8),
		linearViews: make(map[uint32]objc.ID, 8),
	}

	for _, sh := range prog.Shaders {
		pipe, err := eng.makeRenderPipeline(sh)
		if err != nil {
			s.Close()
			return nil, err
		}
		s.renderPipes[sh.ID] = pipe
	}

	// Register static source image descriptors for lazy on-demand GPU upload (<20µs upfront).
	for _, im := range prog.Images {
		s.imageDefs[im.ID] = im
	}

	return s, nil
}

// ensureStaticImageLocked lazily uploads a static source texture the first time a frame references it.
// Caller must hold s.mu on a locked OS thread with an active autorelease pool.
func (s *MetalSession) ensureStaticImageLocked(id uint32) objc.ID {
	if tex, ok := s.staticImages[id]; ok && tex != 0 {
		return tex
	}
	im, ok := s.imageDefs[id]
	if !ok {
		return 0
	}
	raw, err := s.stream.Blob(im.BlobOffset, im.BlobLength)
	if err != nil {
		return 0
	}
	pf, bpp, usage := staticImageFormatSpec(im.Format)
	tex := s.eng.makeTexture(im.Width, im.Height, pf, im.Mipmapped, usage, mtlStorageModeShared)
	if tex == 0 {
		return 0
	}
	if len(raw) >= im.Width*im.Height*bpp {
		reg := mtlRegion{
			Origin: mtlOrigin{0, 0, 0},
			Size:   mtlSize{uintptr(im.Width), uintptr(im.Height), 1},
		}
		objc.Send[struct{}](tex, s.eng.sel.replaceRegion, reg, uintptr(0), unsafe.Pointer(&raw[0]), uintptr(im.Width*bpp))
		runtime.KeepAlive(raw)
	}
	hasMips := im.Mipmapped && objc.Send[uintptr](tex, s.eng.sel.mipmapLevelCount) > 1
	if hasMips {
		// Finish mipmap generation before any active frame encoder samples this texture.
		cb := objc.Send[objc.ID](s.eng.queue, s.eng.sel.commandBuffer)
		be := objc.Send[objc.ID](cb, s.eng.sel.blitCommandEncoder)
		objc.Send[struct{}](be, s.eng.sel.generateMipmapsForTexture, tex)
		objc.Send[struct{}](be, s.eng.sel.endEncoding)
		objc.Send[struct{}](cb, s.eng.sel.commit)
		objc.Send[struct{}](cb, s.eng.sel.waitUntilCompleted)
	}
	s.staticImages[im.ID] = tex
	s.staticDims[im.ID] = texDim{w: im.Width, h: im.Height, mips: hasMips}
	return tex
}

// PrewarmStaticImages uploads all static source textures in one batched pass with a single
// reusable CPU staging buffer and a single Metal mipmap blit command buffer so scene cuts
// never stall mid-playback.
func (s *MetalSession) PrewarmStaticImages() {
	if s == nil || s.eng == nil || s.stream == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	var missing []IRGPUImageDef
	maxRaw := 0
	for id, im := range s.imageDefs {
		if tex, ok := s.staticImages[id]; ok && tex != 0 {
			continue
		}
		rawLen, _, _, err := s.stream.BlobSize(im.BlobOffset, im.BlobLength)
		if err != nil || rawLen <= 0 {
			continue
		}
		if rawLen > maxRaw {
			maxRaw = rawLen
		}
		missing = append(missing, im)
	}
	if len(missing) == 0 || maxRaw <= 0 {
		return
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objcAutoreleasePoolPush()
	defer objcAutoreleasePoolPop(pool)

	scratch := make([]byte, maxRaw)
	var needMips []objc.ID
	for _, im := range missing {
		rawLen, _, _, err := s.stream.BlobSize(im.BlobOffset, im.BlobLength)
		if err != nil || rawLen <= 0 || rawLen > len(scratch) {
			continue
		}
		if err := s.stream.BlobInto(im.BlobOffset, im.BlobLength, scratch[:rawLen]); err != nil {
			continue
		}
		pf, bpp, usage := staticImageFormatSpec(im.Format)
		tex := s.eng.makeTexture(im.Width, im.Height, pf, im.Mipmapped, usage, mtlStorageModeShared)
		if tex == 0 {
			continue
		}
		if rawLen >= im.Width*im.Height*bpp {
			reg := mtlRegion{
				Origin: mtlOrigin{0, 0, 0},
				Size:   mtlSize{uintptr(im.Width), uintptr(im.Height), 1},
			}
			objc.Send[struct{}](tex, s.eng.sel.replaceRegion, reg, uintptr(0), unsafe.Pointer(&scratch[0]), uintptr(im.Width*bpp))
		}
		hasMips := im.Mipmapped && objc.Send[uintptr](tex, s.eng.sel.mipmapLevelCount) > 1
		if hasMips {
			needMips = append(needMips, tex)
		}
		s.staticImages[im.ID] = tex
		s.staticDims[im.ID] = texDim{w: im.Width, h: im.Height, mips: hasMips}
	}
	runtime.KeepAlive(scratch)

	if len(needMips) > 0 {
		cb := objc.Send[objc.ID](s.eng.queue, s.eng.sel.commandBuffer)
		be := objc.Send[objc.ID](cb, s.eng.sel.blitCommandEncoder)
		for _, tex := range needMips {
			objc.Send[struct{}](be, s.eng.sel.generateMipmapsForTexture, tex)
		}
		objc.Send[struct{}](be, s.eng.sel.endEncoding)
		objc.Send[struct{}](cb, s.eng.sel.commit)
		objc.Send[struct{}](cb, s.eng.sel.waitUntilCompleted)
	}
}

func (s *MetalSession) publishCompletedEpoch(epoch uint64) {
	for {
		cur := s.completedEpoch.Load()
		if epoch <= cur {
			return
		}
		if s.completedEpoch.CompareAndSwap(cur, epoch) {
			return
		}
	}
}

func (s *MetalSession) syncCompletedEpochLocked() {
	if ep := s.completedEpoch.Load(); ep > s.gpuCompletedEpoch {
		s.gpuCompletedEpoch = ep
	}
	if len(s.oversizeInUse) == 0 {
		return
	}
	kept := s.oversizeInUse[:0]
	for _, e := range s.oversizeInUse {
		if e.epoch <= s.gpuCompletedEpoch {
			delete(s.oversizeBlobs, e.blobOff)
			e.slab.used = 0
			s.oversizeFree = append(s.oversizeFree, e.slab)
		} else {
			kept = append(kept, e)
		}
	}
	s.oversizeInUse = kept
}

// Close releases Metal resources owned by this session.
func (s *MetalSession) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.eng == nil {
		return
	}
	s.closed = true
	rel := s.eng.sel.release

	s.slotMu.Lock()
	s.slotMu.Unlock()

	for k, list := range s.texPool {
		for _, id := range list {
			if id != 0 {
				objc.Send[struct{}](id, rel)
			}
		}
		delete(s.texPool, k)
	}
	// Release lazily uploaded static textures so idle background films hold 0 MB of static VRAM.
	for k, id := range s.staticLinear {
		if id != 0 {
			objc.Send[struct{}](id, rel)
		}
		delete(s.staticLinear, k)
	}
	for k, id := range s.staticImages {
		if id != 0 {
			objc.Send[struct{}](id, rel)
		}
		delete(s.staticImages, k)
	}
	clear(s.staticDims)
	for i := range s.slabRing {
		if s.slabRing[i].buf != 0 {
			objc.Send[struct{}](s.slabRing[i].buf, rel)
			s.slabRing[i] = slabBuf{}
		}
		s.slabRingEpoch[i] = 0
		clear(s.slabBlobs[i])
	}
	for _, e := range s.oversizeInUse {
		if e.slab.buf != 0 {
			objc.Send[struct{}](e.slab.buf, rel)
		}
	}
	s.oversizeInUse = nil
	for _, sl := range s.oversizeFree {
		if sl.buf != 0 {
			objc.Send[struct{}](sl.buf, rel)
		}
	}
	s.oversizeFree = nil
	clear(s.oversizeBlobs)

	if s.clipAtlas != 0 {
		objc.Send[struct{}](s.clipAtlas, rel)
		s.clipAtlas = 0
		s.clipAtlasH = 0
	}
	for k, id := range s.renderPipes {
		if id != 0 {
			objc.Send[struct{}](id, rel)
		}
		delete(s.renderPipes, k)
	}
	for k, id := range s.staticLinear {
		if id != 0 {
			objc.Send[struct{}](id, rel)
		}
		delete(s.staticLinear, k)
	}
	for k, id := range s.staticImages {
		if id != 0 {
			objc.Send[struct{}](id, rel)
		}
		delete(s.staticImages, k)
	}
	for k, id := range s.blurKernels {
		if id != 0 {
			objc.Send[struct{}](id, rel)
		}
		delete(s.blurKernels, k)
	}
	if s.readBuf != 0 {
		objc.Send[struct{}](s.readBuf, rel)
		s.readBuf = 0
		s.readBufLen = 0
	}
}

// TrimPools releases idle pooled intermediate textures and excess IOSurface slots
// when a bundle leaves active Studio playback so VRAM stays lean across 70+ films.
func (s *MetalSession) acquireTex(k texPoolKey) (objc.ID, bool) {
	if list := s.texPool[k]; len(list) > 0 {
		last := len(list) - 1
		id := list[last]
		s.texPool[k] = list[:last]
		return id, true
	}
	if k.samples > 1 {
		return s.eng.makeTexture3D(k.pf, int(k.w), int(k.h), int(k.samples), k.usage, k.storage), false
	}
	return s.eng.makeTexture(int(k.w), int(k.h), k.pf, k.mip, k.usage, k.storage), false
}

func (s *MetalSession) releaseTex(k texPoolKey, id objc.ID) {
	if id == 0 {
		return
	}
	bpp := 4
	switch k.pf {
	case mtlPixelFormatRGBA16Float:
		bpp = 8
	case mtlPixelFormatRGBA32Float:
		bpp = 16
	}
	texBytes := max(1, int(k.w)) * max(1, int(k.h)) * bpp
	maxKeep := min(48, max(4, (256<<20)/texBytes))
	list := s.texPool[k]
	if len(list) >= maxKeep {
		objc.Send[struct{}](id, s.eng.sel.release)
		return
	}
	s.texPool[k] = append(list, id)
}

func (s *MetalSession) blobSlice(off uint64, ln uint32) (objc.ID, uintptr, error) {
	if ln == 0 {
		return s.eng.emptyBuf, 0, nil
	}
	if sl, ok := s.oversizeBlobs[off]; ok {
		for i := range s.oversizeInUse {
			if s.oversizeInUse[i].blobOff == off {
				s.oversizeInUse[i].epoch = s.frameEpoch
				break
			}
		}
		return sl.buf, sl.off, nil
	}
	for i := range ringSlabSlots {
		if sl, ok := s.slabBlobs[i][off]; ok {
			s.slabRingEpoch[i] = s.frameEpoch
			return sl.buf, sl.off, nil
		}
	}
	rawLen, _, _, err := s.stream.BlobSize(off, ln)
	if err != nil {
		return 0, 0, err
	}
	if rawLen == 0 {
		return s.eng.emptyBuf, 0, nil
	}
	const align = 256
	need := (rawLen + align - 1) &^ (align - 1)
	if need == 0 {
		need = align
	}

	s.syncCompletedEpochLocked()

	// Reusable oversize buffer pool for rare bursts exceeding 4x64MB in-flight capacity.
	allocOversize := func() (objc.ID, uintptr, error) {
		var chosen slabBuf
		bestIdx := -1
		for i, cand := range s.oversizeFree {
			if cand.cap >= need && (bestIdx < 0 || cand.cap < s.oversizeFree[bestIdx].cap) {
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			chosen = s.oversizeFree[bestIdx]
			s.oversizeFree = append(s.oversizeFree[:bestIdx], s.oversizeFree[bestIdx+1:]...)
		} else {
			allocCap := (need + (16<<20) - 1) &^ ((16 << 20) - 1)
			buf := objc.Send[objc.ID](s.eng.device, s.eng.sel.newBufferWithLength, uintptr(allocCap), mtlResourceStorageModeShared)
			if buf == 0 {
				return 0, 0, fmt.Errorf("allocate oversize Metal slab (%d bytes)", allocCap)
			}
			chosen = slabBuf{
				buf: buf,
				ptr: objc.Send[unsafe.Pointer](buf, s.eng.sel.contents),
				cap: allocCap,
			}
		}
		dst := unsafe.Slice((*byte)(chosen.ptr), rawLen)
		if err := s.stream.BlobInto(off, ln, dst); err != nil {
			s.oversizeFree = append(s.oversizeFree, chosen)
			return 0, 0, err
		}
		chosen.used = need
		s.oversizeInUse = append(s.oversizeInUse, oversizeEntry{slab: chosen, epoch: s.frameEpoch, blobOff: off})
		sl := slabSlice{buf: chosen.buf, off: 0}
		s.oversizeBlobs[off] = sl
		return sl.buf, sl.off, nil
	}
	if need > ringSlabBytes {
		return allocOversize()
	}

	slab := &s.slabRing[s.activeSlab]
	if slab.buf == 0 {
		buf := objc.Send[objc.ID](s.eng.device, s.eng.sel.newBufferWithLength, uintptr(ringSlabBytes), mtlResourceStorageModeShared)
		if buf == 0 {
			return 0, 0, fmt.Errorf("allocate Metal ring slab (%d bytes)", ringSlabBytes)
		}
		slab.buf = buf
		slab.ptr = objc.Send[unsafe.Pointer](buf, s.eng.sel.contents)
		slab.cap = ringSlabBytes
		slab.used = 0
		s.slabRingEpoch[s.activeSlab] = s.frameEpoch
	} else if slab.used+need > slab.cap {
		nextIdx := -1
		for k := 1; k < ringSlabSlots; k++ {
			cand := (s.activeSlab + k) % ringSlabSlots
			if s.slabRing[cand].buf == 0 || s.slabRingEpoch[cand] <= s.gpuCompletedEpoch {
				nextIdx = cand
				break
			}
		}
		if nextIdx < 0 {
			return allocOversize()
		}
		s.activeSlab = nextIdx
		clear(s.slabBlobs[nextIdx])
		slab = &s.slabRing[nextIdx]
		if slab.buf == 0 {
			buf := objc.Send[objc.ID](s.eng.device, s.eng.sel.newBufferWithLength, uintptr(ringSlabBytes), mtlResourceStorageModeShared)
			if buf == 0 {
				return 0, 0, fmt.Errorf("allocate Metal ring slab (%d bytes)", ringSlabBytes)
			}
			slab.buf = buf
			slab.ptr = objc.Send[unsafe.Pointer](buf, s.eng.sel.contents)
			slab.cap = ringSlabBytes
		}
		slab.used = 0
		s.slabRingEpoch[nextIdx] = s.frameEpoch
	} else {
		s.slabRingEpoch[s.activeSlab] = s.frameEpoch
	}

	alignedOff := slab.used
	slab.used += need
	dst := unsafe.Slice((*byte)(unsafe.Add(slab.ptr, alignedOff)), rawLen)
	if err := s.stream.BlobInto(off, ln, dst); err != nil {
		return 0, 0, err
	}
	sl := slabSlice{buf: slab.buf, off: uintptr(alignedOff)}
	s.slabBlobs[s.activeSlab][off] = sl
	return sl.buf, sl.off, nil
}

func (st *frameExecState) blobSlice(off uint64, ln uint32) (objc.ID, uintptr, error) {
	return st.s.blobSlice(off, ln)
}

func (st *frameExecState) texSize(id uint32) (int, int, bool) {
	if d, ok := st.texDims[id]; ok {
		return d.w, d.h, d.mips
	}
	if d, ok := st.s.staticDims[id]; ok {
		return d.w, d.h, d.mips
	}
	if im, ok := st.s.imageDefs[id]; ok {
		return im.Width, im.Height, im.Mipmapped
	}
	tex := st.resolveTex(id)
	w := int(objc.Send[uintptr](tex, st.e.sel.width))
	h := int(objc.Send[uintptr](tex, st.e.sel.height))
	mips := objc.Send[uintptr](tex, st.e.sel.mipmapLevelCount) > 1
	return w, h, mips
}

//go:build darwin && !ios

package motion

import (
	"context"
	"image"
	"math"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/nativeabi"
)

type avCMTime struct {
	Value     int64
	Timescale int32
	Flags     uint32
	Epoch     int64
}

type avCMTimeRange struct {
	Start    avCMTime
	Duration avCMTime
}

type avCGSize struct {
	Width  float64
	Height float64
}

type avVImageBuffer struct {
	Data     unsafe.Pointer
	Height   uintptr
	Width    uintptr
	RowBytes uintptr
}

const (
	avPixelFormatBGRA     int64  = 0x42475241 // kCVPixelFormatType_32BGRA
	avCVLockReadOnly      uint64 = 1
	avReaderStatusReading int    = 1
	avVImageDoNotTile     uint32 = 16
	avLookaheadFrames     int    = 3
)

type avDecHostAPI struct {
	once       sync.Once
	vtWarmOnce sync.Once
	ok         bool
	libs       []*nativeabi.Library

	poolPush func() uintptr
	poolPop  func(uintptr)
	cfRel    func(uintptr)

	msgBool         func(objc.ID, objc.SEL) bool
	msgBoolObj      func(objc.ID, objc.SEL, objc.ID) bool
	msgSetBool      func(objc.ID, objc.SEL, bool)
	msgInt          func(objc.ID, objc.SEL) int
	msgFloat32      func(objc.ID, objc.SEL) float32
	msgSize         func(objc.ID, objc.SEL) avCGSize
	msgCMTime       func(objc.ID, objc.SEL) avCMTime
	msgTransform    func(objc.ID, objc.SEL) cgAffineTransform
	msgSetTimeRange func(objc.ID, objc.SEL, avCMTimeRange)

	cmMakeSeconds func(float64, int32) avCMTime
	cmGetSeconds  func(avCMTime) float64
	cmGetImageBuf func(uintptr) uintptr
	cmGetPTS      func(uintptr) avCMTime
	posInf        avCMTime

	cvLock   func(uintptr, uint64) int32
	cvUnlock func(uintptr, uint64) int32
	cvBase   func(uintptr) unsafe.Pointer
	cvStride func(uintptr) uintptr
	cvWidth  func(uintptr) uintptr
	cvHeight func(uintptr) uintptr

	vImagePermute func(*avVImageBuffer, *avVImageBuffer, *uint8, uint32) int

	clsNSURL           objc.ID
	clsNSString        objc.ID
	clsNSNumber        objc.ID
	clsNSDictionary    objc.ID
	clsAVURLAsset      objc.ID
	clsAVAssetReader   objc.ID
	clsAVTrackOutput   objc.ID
	keyMediaTypeVideo  objc.ID
	keyPixelFormatType objc.ID
	keyPixelBufWidth   objc.ID
	keyPixelBufHeight  objc.ID

	selAlloc                  objc.SEL
	selRelease                objc.SEL
	selFileURLWithPath        objc.SEL
	selStringWithUTF8         objc.SEL
	selNumberWithLongLong     objc.SEL
	selDictWithObjectsForKeys objc.SEL
	selInitWithURLOptions     objc.SEL
	selTracksWithMediaType    objc.SEL
	selCount                  objc.SEL
	selObjectAtIndex          objc.SEL
	selNaturalSize            objc.SEL
	selPreferredTransform     objc.SEL
	selNominalFrameRate       objc.SEL
	selMinFrameDuration       objc.SEL
	selDuration               objc.SEL
	selInitWithAssetError     objc.SEL
	selInitWithTrackSettings  objc.SEL
	selSetAlwaysCopiesSample  objc.SEL
	selCanAddOutput           objc.SEL
	selAddOutput              objc.SEL
	selSetTimeRange           objc.SEL
	selStartReading           objc.SEL
	selCancelReading          objc.SEL
	selStatus                 objc.SEL
	selCopyNextSampleBuffer   objc.SEL
}

var avDec avDecHostAPI

func avNativePtr(a uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&a))
}

func (a *avDecHostAPI) init() bool {
	a.once.Do(func() {
		objcLib, err := nativeabi.Open("/usr/lib/libobjc.A.dylib")
		if err != nil {
			return
		}
		foundLib, err := nativeabi.Open("/System/Library/Frameworks/Foundation.framework/Foundation")
		if err != nil {
			return
		}
		avLib, err := nativeabi.Open("/System/Library/Frameworks/AVFoundation.framework/AVFoundation")
		if err != nil {
			return
		}
		cmLib, err := nativeabi.Open("/System/Library/Frameworks/CoreMedia.framework/CoreMedia")
		if err != nil {
			return
		}
		cvLib, err := nativeabi.Open("/System/Library/Frameworks/CoreVideo.framework/CoreVideo")
		if err != nil {
			return
		}
		cfLib, err := nativeabi.Open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
		if err != nil {
			return
		}
		accLib, err := nativeabi.Open("/System/Library/Frameworks/Accelerate.framework/Accelerate")
		if err != nil {
			return
		}
		a.libs = []*nativeabi.Library{objcLib, foundLib, avLib, cmLib, cvLib, cfLib, accLib}

		msgSend, ok := objcLib.Sym("objc_msgSend")
		if !ok {
			return
		}
		stretSend := msgSend
		if runtime.GOARCH == "amd64" {
			if s, sOK := objcLib.Sym("objc_msgSend_stret"); sOK {
				stretSend = s
			}
		}

		if !nativeabi.RegisterAddr(&a.msgBool, msgSend) ||
			!nativeabi.RegisterAddr(&a.msgBoolObj, msgSend) ||
			!nativeabi.RegisterAddr(&a.msgSetBool, msgSend) ||
			!nativeabi.RegisterAddr(&a.msgInt, msgSend) ||
			!nativeabi.RegisterAddr(&a.msgFloat32, msgSend) ||
			!nativeabi.RegisterAddr(&a.msgSize, msgSend) ||
			!nativeabi.RegisterAddr(&a.msgSetTimeRange, msgSend) ||
			!nativeabi.RegisterAddr(&a.msgCMTime, stretSend) ||
			!nativeabi.RegisterAddr(&a.msgTransform, stretSend) {
			return
		}

		objcLib.Bind(&a.poolPush, "objc_autoreleasePoolPush")
		objcLib.Bind(&a.poolPop, "objc_autoreleasePoolPop")
		cfLib.Bind(&a.cfRel, "CFRelease")

		cmLib.Bind(&a.cmMakeSeconds, "CMTimeMakeWithSeconds")
		cmLib.Bind(&a.cmGetSeconds, "CMTimeGetSeconds")
		cmLib.Bind(&a.cmGetImageBuf, "CMSampleBufferGetImageBuffer")
		cmLib.Bind(&a.cmGetPTS, "CMSampleBufferGetPresentationTimeStamp")
		if infSym, iOK := cmLib.Sym("kCMTimePositiveInfinity"); iOK {
			a.posInf = *(*avCMTime)(avNativePtr(infSym))
		} else {
			a.posInf = avCMTime{Flags: 1 | 4}
		}

		cvLib.Bind(&a.cvLock, "CVPixelBufferLockBaseAddress")
		cvLib.Bind(&a.cvUnlock, "CVPixelBufferUnlockBaseAddress")
		cvLib.Bind(&a.cvBase, "CVPixelBufferGetBaseAddress")
		cvLib.Bind(&a.cvStride, "CVPixelBufferGetBytesPerRow")
		cvLib.Bind(&a.cvWidth, "CVPixelBufferGetWidth")
		cvLib.Bind(&a.cvHeight, "CVPixelBufferGetHeight")

		accLib.Bind(&a.vImagePermute, "vImagePermuteChannels_ARGB8888")

		for _, lib := range a.libs {
			if !lib.OK() {
				return
			}
		}

		loadKey := func(lib *nativeabi.Library, sym string) (objc.ID, bool) {
			p, kOK := lib.Sym(sym)
			if !kOK {
				return 0, false
			}
			return *(*objc.ID)(avNativePtr(p)), true
		}
		var kOK bool
		if a.keyMediaTypeVideo, kOK = loadKey(avLib, "AVMediaTypeVideo"); !kOK {
			return
		}
		if a.keyPixelFormatType, kOK = loadKey(cvLib, "kCVPixelBufferPixelFormatTypeKey"); !kOK {
			return
		}
		if a.keyPixelBufWidth, kOK = loadKey(cvLib, "kCVPixelBufferWidthKey"); !kOK {
			return
		}
		if a.keyPixelBufHeight, kOK = loadKey(cvLib, "kCVPixelBufferHeightKey"); !kOK {
			return
		}

		a.clsNSURL = objc.ID(objc.GetClass("NSURL"))
		a.clsNSString = objc.ID(objc.GetClass("NSString"))
		a.clsNSNumber = objc.ID(objc.GetClass("NSNumber"))
		a.clsNSDictionary = objc.ID(objc.GetClass("NSDictionary"))
		a.clsAVURLAsset = objc.ID(objc.GetClass("AVURLAsset"))
		a.clsAVAssetReader = objc.ID(objc.GetClass("AVAssetReader"))
		a.clsAVTrackOutput = objc.ID(objc.GetClass("AVAssetReaderTrackOutput"))
		if a.clsNSURL == 0 || a.clsNSString == 0 || a.clsNSNumber == 0 || a.clsNSDictionary == 0 ||
			a.clsAVURLAsset == 0 || a.clsAVAssetReader == 0 || a.clsAVTrackOutput == 0 {
			return
		}

		a.selAlloc = objc.RegisterName("alloc")
		a.selRelease = objc.RegisterName("release")
		a.selFileURLWithPath = objc.RegisterName("fileURLWithPath:")
		a.selStringWithUTF8 = objc.RegisterName("stringWithUTF8String:")
		a.selNumberWithLongLong = objc.RegisterName("numberWithLongLong:")
		a.selDictWithObjectsForKeys = objc.RegisterName("dictionaryWithObjects:forKeys:count:")
		a.selInitWithURLOptions = objc.RegisterName("initWithURL:options:")
		a.selTracksWithMediaType = objc.RegisterName("tracksWithMediaType:")
		a.selCount = objc.RegisterName("count")
		a.selObjectAtIndex = objc.RegisterName("objectAtIndex:")
		a.selNaturalSize = objc.RegisterName("naturalSize")
		a.selPreferredTransform = objc.RegisterName("preferredTransform")
		a.selNominalFrameRate = objc.RegisterName("nominalFrameRate")
		a.selMinFrameDuration = objc.RegisterName("minFrameDuration")
		a.selDuration = objc.RegisterName("duration")
		a.selInitWithAssetError = objc.RegisterName("initWithAsset:error:")
		a.selInitWithTrackSettings = objc.RegisterName("initWithTrack:outputSettings:")
		a.selSetAlwaysCopiesSample = objc.RegisterName("setAlwaysCopiesSampleData:")
		a.selCanAddOutput = objc.RegisterName("canAddOutput:")
		a.selAddOutput = objc.RegisterName("addOutput:")
		a.selSetTimeRange = objc.RegisterName("setTimeRange:")
		a.selStartReading = objc.RegisterName("startReading")
		a.selCancelReading = objc.RegisterName("cancelReading")
		a.selStatus = objc.RegisterName("status")
		a.selCopyNextSampleBuffer = objc.RegisterName("copyNextSampleBuffer")

		a.ok = true
	})
	return a.ok
}

func avNSString(s string) objc.ID {
	return avDec.clsNSString.Send(avDec.selStringWithUTF8, s)
}

func avNSInt(n int64) objc.ID {
	return avDec.clsNSNumber.Send(avDec.selNumberWithLongLong, n)
}

func avNSDict(keys, vals []objc.ID) objc.ID {
	return avDec.clsNSDictionary.Send(
		avDec.selDictWithObjectsForKeys,
		unsafe.Pointer(&vals[0]),
		unsafe.Pointer(&keys[0]),
		uintptr(len(keys)),
	)
}

type platformVideoAsset struct {
	meta videoMeta
}

func (pa *platformVideoAsset) close() {}

func openPlatformVideoAsset(fullPath string) *platformVideoAsset {
	if !avDec.init() {
		return nil
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := avDec.poolPush()
	defer avDec.poolPop(pool)

	url := avDec.clsNSURL.Send(avDec.selFileURLWithPath, avNSString(fullPath))
	if url == 0 {
		return nil
	}
	asset := avDec.clsAVURLAsset.Send(avDec.selAlloc).Send(avDec.selInitWithURLOptions, url, uintptr(0))
	if asset == 0 {
		return nil
	}
	defer asset.Send(avDec.selRelease)

	tracks := asset.Send(avDec.selTracksWithMediaType, avDec.keyMediaTypeVideo)
	if tracks == 0 || uintptr(tracks.Send(avDec.selCount)) == 0 {
		return nil
	}
	track := tracks.Send(avDec.selObjectAtIndex, uintptr(0))
	if track == 0 {
		return nil
	}

	meta := videoMeta{Width: 1920, Height: 1080, Duration: 10, FPS: 30}
	sz := avDec.msgSize(track, avDec.selNaturalSize)
	w := int(math.Round(math.Abs(sz.Width)))
	h := int(math.Round(math.Abs(sz.Height)))
	xf := avDec.msgTransform(track, avDec.selPreferredTransform)
	if math.Abs(xf.a) < 0.1 && math.Abs(xf.b) > 0.9 {
		w, h = h, w
	}
	if w > 0 && h > 0 {
		meta.Width = w
		meta.Height = h
	}
	if fps := float64(avDec.msgFloat32(track, avDec.selNominalFrameRate)); fps > 0.5 && fps < 480 {
		meta.FPS = fps
	}
	if minDur := avDec.cmGetSeconds(avDec.msgCMTime(track, avDec.selMinFrameDuration)); !math.IsNaN(minDur) && minDur > 1.0/240.0 && minDur < 0.25 {
		if minFPS := 1.0 / minDur; minFPS > meta.FPS && minFPS <= 120.5 {
			meta.FPS = math.Round(minFPS*100) / 100
		}
	}
	dur := avDec.cmGetSeconds(avDec.msgCMTime(asset, avDec.selDuration))
	if !math.IsNaN(dur) && !math.IsInf(dur, 0) && dur > 0 {
		meta.Duration = dur
	}
	// Pre-connect macOS VTDecoderXPCService once at project open / probe time so first video fade-in never stalls playback.
	avDec.vtWarmOnce.Do(func() {
		var nsErr objc.ID
		r := avDec.clsAVAssetReader.Send(avDec.selAlloc).Send(avDec.selInitWithAssetError, asset, unsafe.Pointer(&nsErr))
		if r != 0 {
			keys := []objc.ID{avDec.keyPixelFormatType, avDec.keyPixelBufWidth, avDec.keyPixelBufHeight}
			vals := []objc.ID{avNSInt(avPixelFormatBGRA), avNSInt(64), avNSInt(64)}
			out := avDec.clsAVTrackOutput.Send(avDec.selAlloc).Send(avDec.selInitWithTrackSettings, track, avNSDict(keys, vals))
			if out != 0 {
				if avDec.msgBoolObj(r, avDec.selCanAddOutput, out) {
					r.Send(avDec.selAddOutput, out)
					if avDec.msgBool(r, avDec.selStartReading) {
						if sb := uintptr(out.Send(avDec.selCopyNextSampleBuffer)); sb != 0 {
							avDec.cfRel(sb)
						}
						r.Send(avDec.selCancelReading)
					}
				}
				out.Send(avDec.selRelease)
			}
			r.Send(avDec.selRelease)
		}
	})
	return &platformVideoAsset{meta: meta}
}

func computeAspectCoverDims(srcW, srcH, dstW, dstH int) (int, int) {
	if srcW <= 0 || srcH <= 0 {
		return dstW, dstH
	}
	srcAspect := float64(srcW) / float64(srcH)
	dstAspect := float64(dstW) / float64(dstH)
	decW, decH := dstW, dstH
	if srcAspect > dstAspect*1.01 {
		decH = dstH
		decW = max(dstW, (int(math.Round(float64(dstH)*srcAspect))+1)&^1)
	} else if dstAspect > srcAspect*1.01 {
		decW = dstW
		decH = max(dstH, (int(math.Round(float64(dstW)/srcAspect))+1)&^1)
	}
	return decW, decH
}

type avDecodedFrame struct {
	pts float64
	img *image.RGBA
}

type platformVideoStream struct {
	path      string
	w, h      int
	decW      int
	decH      int
	fps       float64
	curFrame  int
	hasCur    bool
	cur       avDecodedFrame
	hasPeek   bool
	peek      avDecodedFrame
	framesCh  chan avDecodedFrame
	freeCh    chan *image.RGBA
	stopCh    chan struct{}
	doneCh    chan struct{}
	closeOnce sync.Once
	tg        *core.TaskGroup
}

func (ps *platformVideoStream) close() {
	if ps == nil {
		return
	}
	ps.closeOnce.Do(func() {
		close(ps.stopCh)
		<-ps.doneCh
	})
}

func (ps *platformVideoStream) recycleImg(img *image.RGBA) {
	if img == nil {
		return
	}
	select {
	case ps.freeCh <- img:
	default:
	}
}

// startPlatformVideoStream spawns a dedicated hardware VideoToolbox AVAssetReader worker with its own
// AVURLAsset file stream and a 3-frame lookahead ring so playback consumes already-decoded frames with 0 UI stalls.
func startPlatformVideoStream(pa *platformVideoAsset, fullPath string, startFrame, w, h int, fps float64) *platformVideoStream {
	if pa == nil || !avDec.init() {
		return nil
	}
	decW, decH := computeAspectCoverDims(pa.meta.Width, pa.meta.Height, w, h)
	ps := &platformVideoStream{
		path:     fullPath,
		w:        w,
		h:        h,
		decW:     decW,
		decH:     decH,
		fps:      fps,
		curFrame: startFrame - 1,
		framesCh: make(chan avDecodedFrame, avLookaheadFrames),
		freeCh:   make(chan *image.RGBA, avLookaheadFrames+2),
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
		tg:       core.NewTaskGroup(context.Background()),
	}
	for range avLookaheadFrames + 2 {
		ps.freeCh <- image.NewRGBA(image.Rect(0, 0, w, h))
	}

	targetStartT := max(0.0, float64(startFrame)/fps-0.25/fps)
	ps.tg.Go("motion-avstream-reader", func(_ context.Context) {
		defer close(ps.doneCh)
		defer close(ps.framesCh)

		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		initPool := avDec.poolPush()
		url := avDec.clsNSURL.Send(avDec.selFileURLWithPath, avNSString(fullPath))
		if url == 0 {
			avDec.poolPop(initPool)
			return
		}
		asset := avDec.clsAVURLAsset.Send(avDec.selAlloc).Send(avDec.selInitWithURLOptions, url, uintptr(0))
		if asset == 0 {
			avDec.poolPop(initPool)
			return
		}
		defer func() {
			p := avDec.poolPush()
			asset.Send(avDec.selRelease)
			avDec.poolPop(p)
		}()

		tracks := asset.Send(avDec.selTracksWithMediaType, avDec.keyMediaTypeVideo)
		if tracks == 0 || uintptr(tracks.Send(avDec.selCount)) == 0 {
			avDec.poolPop(initPool)
			return
		}
		track := tracks.Send(avDec.selObjectAtIndex, uintptr(0))
		if track == 0 {
			avDec.poolPop(initPool)
			return
		}

		var nsErr objc.ID
		reader := avDec.clsAVAssetReader.Send(avDec.selAlloc).Send(avDec.selInitWithAssetError, asset, unsafe.Pointer(&nsErr))
		if reader == 0 {
			avDec.poolPop(initPool)
			return
		}
		defer func() {
			p := avDec.poolPush()
			if avDec.msgInt(reader, avDec.selStatus) == avReaderStatusReading {
				reader.Send(avDec.selCancelReading)
			}
			reader.Send(avDec.selRelease)
			avDec.poolPop(p)
		}()

		keys := []objc.ID{avDec.keyPixelFormatType, avDec.keyPixelBufWidth, avDec.keyPixelBufHeight}
		vals := []objc.ID{avNSInt(avPixelFormatBGRA), avNSInt(int64(decW)), avNSInt(int64(decH))}
		settings := avNSDict(keys, vals)

		output := avDec.clsAVTrackOutput.Send(avDec.selAlloc).Send(avDec.selInitWithTrackSettings, track, settings)
		if output == 0 {
			avDec.poolPop(initPool)
			return
		}
		defer func() {
			p := avDec.poolPush()
			output.Send(avDec.selRelease)
			avDec.poolPop(p)
		}()

		avDec.msgSetBool(output, avDec.selSetAlwaysCopiesSample, false)
		if !avDec.msgBoolObj(reader, avDec.selCanAddOutput, output) {
			avDec.poolPop(initPool)
			return
		}
		reader.Send(avDec.selAddOutput, output)
		avDec.msgSetTimeRange(reader, avDec.selSetTimeRange, avCMTimeRange{
			Start:    avDec.cmMakeSeconds(targetStartT, 60000),
			Duration: avDec.posInf,
		})
		started := avDec.msgBool(reader, avDec.selStartReading)
		avDec.poolPop(initPool)
		if !started {
			return
		}

		for {
			select {
			case <-ps.stopCh:
				return
			default:
			}

			stepPool := avDec.poolPush()
			sbuf := uintptr(output.Send(avDec.selCopyNextSampleBuffer))
			if sbuf == 0 {
				avDec.poolPop(stepPool)
				return
			}
			pts := avDec.cmGetSeconds(avDec.cmGetPTS(sbuf))
			pb := avDec.cmGetImageBuf(sbuf)

			var img *image.RGBA
			select {
			case img = <-ps.freeCh:
			default:
				img = image.NewRGBA(image.Rect(0, 0, w, h))
			}

			ok := copyCVPixelBufferCenterCropRGBA(pb, img.Pix, w, h)
			avDec.cfRel(sbuf)
			avDec.poolPop(stepPool)

			if !ok {
				ps.recycleImg(img)
				continue
			}

			select {
			case ps.framesCh <- avDecodedFrame{pts: pts, img: img}:
			case <-ps.stopCh:
				return
			}
		}
	})

	return ps
}

var bgraToRGBAPermute = [4]uint8{2, 1, 0, 3}

func copyCVPixelBufferCenterCropRGBA(pb uintptr, dstPix []byte, dstW, dstH int) bool {
	if pb == 0 || len(dstPix) < dstW*dstH*4 {
		return false
	}
	if avDec.cvLock(pb, avCVLockReadOnly) != 0 {
		return false
	}
	defer avDec.cvUnlock(pb, avCVLockReadOnly)

	base := avDec.cvBase(pb)
	stride := int(avDec.cvStride(pb))
	srcW := int(avDec.cvWidth(pb))
	srcH := int(avDec.cvHeight(pb))
	if base == nil || stride <= 0 || srcW <= 0 || srcH <= 0 {
		return false
	}

	cropW := min(dstW, srcW)
	cropH := min(dstH, srcH)
	offX := max(0, (srcW-cropW)/2)
	offY := max(0, (srcH-cropH)/2)
	srcPtr := unsafe.Add(base, offY*stride+offX*4)

	srcBuf := avVImageBuffer{
		Data:     srcPtr,
		Height:   uintptr(cropH),
		Width:    uintptr(cropW),
		RowBytes: uintptr(stride),
	}
	dstBuf := avVImageBuffer{
		Data:     unsafe.Pointer(&dstPix[0]),
		Height:   uintptr(cropH),
		Width:    uintptr(cropW),
		RowBytes: uintptr(dstW * 4),
	}
	flags := uint32(0)
	if cropW*cropH < 512*512 {
		flags = avVImageDoNotTile
	}
	if avDec.vImagePermute(&srcBuf, &dstBuf, &bgraToRGBAPermute[0], flags) == 0 && cropW == dstW && cropH == dstH {
		return true
	}

	srcBytes := unsafe.Slice((*byte)(base), srcH*stride)
	for y := range dstH {
		sy := min(srcH-1, offY+y)
		sRow := sy * stride
		dRow := y * dstW * 4
		for x := range dstW {
			sx := min(srcW-1, offX+x)
			si := sRow + sx*4
			di := dRow + x*4
			dstPix[di+0] = srcBytes[si+2]
			dstPix[di+1] = srcBytes[si+1]
			dstPix[di+2] = srcBytes[si+0]
			dstPix[di+3] = srcBytes[si+3]
		}
	}
	return true
}

func (ps *platformVideoStream) pullNextTimeout(timeout time.Duration) (avDecodedFrame, bool, bool) {
	if ps.hasPeek {
		f := ps.peek
		ps.peek = avDecodedFrame{}
		ps.hasPeek = false
		return f, true, false
	}
	if timeout <= 0 {
		f, ok := <-ps.framesCh
		return f, ok, false
	}
	select {
	case f, ok := <-ps.framesCh:
		return f, ok, false
	default:
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case f, ok := <-ps.framesCh:
		return f, ok, false
	case <-timer.C:
		return avDecodedFrame{}, false, true
	}
}

func readPlatformStreamFrame(ps *platformVideoStream, targetFrame int, dst *image.RGBA) bool {
	ok, _ := readPlatformStreamFrameTimeout(ps, targetFrame, dst, 0)
	return ok
}

func readPlatformStreamFrameTimeout(ps *platformVideoStream, targetFrame int, dst *image.RGBA, timeout time.Duration) (ok bool, timedOut bool) {
	if ps == nil || dst == nil {
		return false, false
	}
	targetT := float64(targetFrame) / ps.fps
	tol := 0.48 / ps.fps
	var deadline time.Time
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}
	remTimeout := func() time.Duration {
		if timeout <= 0 {
			return 0
		}
		if d := time.Until(deadline); d > 0 {
			return d
		}
		return time.Nanosecond
	}

	if !ps.hasCur {
		first, ok, to := ps.pullNextTimeout(remTimeout())
		if to {
			return false, true
		}
		if !ok {
			return false, false
		}
		ps.cur = first
		ps.hasCur = true
	}

	for ps.cur.pts < targetT-tol {
		next, ok, to := ps.pullNextTimeout(remTimeout())
		if to {
			return false, true
		}
		if !ok {
			break
		}
		if !math.IsNaN(next.pts) && next.pts > targetT+tol {
			ps.peek = next
			ps.hasPeek = true
			break
		}
		ps.recycleImg(ps.cur.img)
		ps.cur = next
	}

	if !ps.hasCur || ps.cur.img == nil || len(ps.cur.img.Pix) != len(dst.Pix) {
		return false, false
	}
	copy(dst.Pix, ps.cur.img.Pix)
	ps.curFrame = targetFrame
	return true, false
}

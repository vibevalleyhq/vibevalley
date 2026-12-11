//go:build darwin && !ios

package motion_test

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const (
	mtlPixelFormatInvalid        uintptr = 0
	mtlPixelFormatR8Unorm        uintptr = 10
	mtlPixelFormatRG8Unorm       uintptr = 30
	mtlPixelFormatRGBA8Unorm     uintptr = 70
	mtlPixelFormatRGBA8UnormSRGB uintptr = 71
	mtlPixelFormatRGBA16Float   uintptr = 115
	mtlPixelFormatRGBA32Float   uintptr = 125
	mtlPixelFormatDepth32Float  uintptr = 252

	mtlTextureUsageShaderRead      uintptr = 1
	mtlTextureUsageShaderWrite     uintptr = 2
	mtlTextureUsageRenderTarget    uintptr = 4
	mtlTextureUsagePixelFormatView uintptr = 0x0010

	mtlTextureType2D            uintptr = 2
	mtlTextureType2DMultisample uintptr = 4

	mtlStorageModeShared     uintptr = 0
	mtlStorageModePrivate    uintptr = 2
	mtlStorageModeMemoryless uintptr = 3

	mtlResourceStorageModeShared uintptr = 0

	mtlDataTypeBool uintptr = 53

	mtlSamplerFilterNearest uintptr = 0
	mtlSamplerFilterLinear  uintptr = 1

	mtlSamplerMipNotMipmapped uintptr = 0
	mtlSamplerMipLinear       uintptr = 2

	mtlSamplerAddrClampToEdge uintptr = 0
	mtlSamplerAddrClampToZero uintptr = 4

	mtlLoadActionDontCare uintptr = 0
	mtlLoadActionLoad     uintptr = 1
	mtlLoadActionClear    uintptr = 2

	mtlStoreActionDontCare           uintptr = 0
	mtlStoreActionStore              uintptr = 1
	mtlStoreActionMultisampleResolve uintptr = 2

	mtlPrimitiveTypePoint    uintptr = 0
	mtlPrimitiveTypeTriangle uintptr = 3
	mtlIndexTypeUInt32       uintptr = 1

	mtlCompareFunctionLess      uintptr = 1
	mtlCompareFunctionLessEqual uintptr = 3
	mtlCompareFunctionAlways    uintptr = 7

	mtlCullModeNone  uintptr = 0
	mtlCullModeFront uintptr = 1
	mtlCullModeBack  uintptr = 2

	mtlWindingClockwise        uintptr = 0
	mtlWindingCounterClockwise uintptr = 1

	mtlVertexFormatFloat2 uintptr = 29
	mtlVertexFormatFloat3 uintptr = 30

	mtlBlendFactorZero                uintptr = 0
	mtlBlendFactorOne                 uintptr = 1
	mtlBlendFactorOneMinusSourceColor uintptr = 3
	mtlBlendFactorSourceAlpha         uintptr = 4
	mtlBlendFactorOneMinusSourceAlpha uintptr = 5
	mtlBlendFactorDestinationColor    uintptr = 6

	mtlBlendOpAdd uintptr = 0
	mtlBlendOpMax uintptr = 4

	mtlMathModeSafe uintptr = 0

	mpsImageEdgeModeZero uintptr = 0
)

type mtlOrigin struct {
	X, Y, Z uintptr
}

type mtlSize struct {
	Width, Height, Depth uintptr
}

type mtlRegion struct {
	Origin mtlOrigin
	Size   mtlSize
}

type mtlClearColor struct {
	Red, Green, Blue, Alpha float64
}

type mpsOffset struct {
	X, Y, Z int64
}

type nsRange struct {
	Location, Length uintptr
}

var (
	metalInitOnce sync.Once
	metalShared   *metalEngine
	metalInitErr  error

	objcAutoreleasePoolPush func() uintptr
	objcAutoreleasePoolPop  func(uintptr)
	mtlCreateDefaultDevice  func() objc.ID
)

type metalSels struct {
	alloc                       objc.SEL
	init                        objc.SEL
	release                     objc.SEL
	retain                      objc.SEL
	respondsToSelector          objc.SEL
	stringWithUTF8String        objc.SEL
	utf8String                  objc.SEL
	localizedDescription        objc.SEL
	newCommandQueue             objc.SEL
	newLibraryWithSource        objc.SEL
	newFunctionWithName         objc.SEL
	newFunctionWithNameConst    objc.SEL
	newComputePipelineState     objc.SEL
	newRenderPipelineState      objc.SEL
	newSamplerState             objc.SEL
	newTextureWithDescriptor    objc.SEL
	newTextureWithIOSurface     objc.SEL
	dictionaryWithCapacity      objc.SEL
	setObjectForKey             objc.SEL
	numberWithInt               objc.SEL
	numberWithUnsignedInt       objc.SEL
	newBufferWithLength         objc.SEL
	newBufferWithBytes          objc.SEL
	contents                    objc.SEL
	length                      objc.SEL
	width                       objc.SEL
	height                      objc.SEL
	mipmapLevelCount            objc.SEL
	setMathMode                 objc.SEL
	setFastMathEnabled          objc.SEL
	setConstantValue            objc.SEL
	setMinFilter                objc.SEL
	setMagFilter                objc.SEL
	setMipFilter                objc.SEL
	setSAddressMode             objc.SEL
	setTAddressMode             objc.SEL
	setMaxAnisotropy            objc.SEL
	tex2DDescriptor             objc.SEL
	setUsage                    objc.SEL
	setStorageMode              objc.SEL
	replaceRegion               objc.SEL
	commandBuffer               objc.SEL
	computeCommandEncoder       objc.SEL
	blitCommandEncoder          objc.SEL
	renderCommandEncoder        objc.SEL
	endEncoding                 objc.SEL
	commit                      objc.SEL
	waitUntilCompleted          objc.SEL
	status                      objc.SEL
	error                       objc.SEL
	setComputePipelineState     objc.SEL
	setTextureAtIndex           objc.SEL
	setTexturesWithRange        objc.SEL
	setBufferOffsetAtIndex      objc.SEL
	setBytesLengthAtIndex       objc.SEL
	setSamplerStateAtIndex      objc.SEL
	dispatchThreadgroups        objc.SEL
	copyFromTexToTex            objc.SEL
	copyFromTexToBuf            objc.SEL
	generateMipmapsForTexture   objc.SEL
	renderPassDescriptor        objc.SEL
	colorAttachments            objc.SEL
	objectAtIndexedSubscript    objc.SEL
	setTexture                  objc.SEL
	setLoadAction               objc.SEL
	setStoreAction              objc.SEL
	setClearColor               objc.SEL
	setVertexFunction           objc.SEL
	setFragmentFunction         objc.SEL
	setPixelFormat              objc.SEL
	setBlendingEnabled          objc.SEL
	setSourceRGBBlendFactor     objc.SEL
	setDestRGBBlendFactor       objc.SEL
	setSourceAlphaBlendFactor   objc.SEL
	setDestAlphaBlendFactor     objc.SEL
	setRGBBlendOperation        objc.SEL
	setAlphaBlendOperation      objc.SEL
	setRenderPipelineState         objc.SEL
	setVertexBytesAtIndex          objc.SEL
	setVertexBufferAtIndex         objc.SEL
	setFragmentBytesAtIndex        objc.SEL
	setFragmentBufferAtIndex       objc.SEL
	setFragmentTextureAtIndex      objc.SEL
	setFragmentSamplerAtIndex      objc.SEL
	drawPrimitives                 objc.SEL
	drawPrimitivesInstanced        objc.SEL
	drawIndexedPrimitives          objc.SEL
	drawIndexedPrimitivesInstanced objc.SEL
	newDepthStencilState           objc.SEL
	setDepthCompareFunction        objc.SEL
	setDepthWriteEnabled           objc.SEL
	setDepthAttachmentPixelFormat  objc.SEL
	depthAttachment                objc.SEL
	setClearDepth                  objc.SEL
	setDepthStencilState           objc.SEL
	setDepthBias                   objc.SEL
	newTextureView                 objc.SEL
	newTextureViewLevels           objc.SEL
	setResolveTexture              objc.SEL
	setTextureType                 objc.SEL
	setSampleCount                 objc.SEL
	setRasterSampleCount           objc.SEL
	setVertexDescriptor            objc.SEL
	vertexDescriptor               objc.SEL
	attributes                     objc.SEL
	layouts                        objc.SEL
	setFormat                      objc.SEL
	setOffset                      objc.SEL
	setBufferIndex                 objc.SEL
	setStride                      objc.SEL
	setCompareFunction             objc.SEL
	setCullMode                    objc.SEL
	setFrontFacingWinding          objc.SEL
	mpsBlurInit                    objc.SEL
	mpsSetEdgeMode                 objc.SEL
	mpsSetClipRect                 objc.SEL
	mpsSetOffset                   objc.SEL
	mpsEncodeToCmdBuf              objc.SEL
}

type metalEngine struct {
	sel           metalSels
	clsRenderPass objc.ID
	clsTexDesc    objc.ID
	device        objc.ID
	queue         objc.ID
	rasterLib     objc.ID
	fineMu        sync.Mutex
	fineSlots     [16]objc.ID
	maskPipe      objc.ID
	clearPipe     objc.ID
	fillTexPipe   objc.ID
	warpPipe      objc.ID
	colorPipe     objc.ID
	applyMaskP    objc.ID
	drawDiscsP    objc.ID
	smpLinear     objc.ID
	smpNearest    objc.ID
	smpLinZero    objc.ID
	smpMip        objc.ID
	blankTex      objc.ID
	blankMask     objc.ID
	emptyBuf      objc.ID
	gpuMu         sync.Mutex
	adaptiveCopyP objc.ID
	adaptiveAddP  objc.ID
	meshDepthOff  objc.ID
	meshDepthOn   objc.ID
	videoPipe     objc.ID
	s3dMu         sync.Mutex
	s3d           *metal3DState
}

func getMetalEngine() (*metalEngine, error) {
	metalInitOnce.Do(func() {
		metalShared, metalInitErr = initMetalEngine()
	})
	return metalShared, metalInitErr
}

func initMetalEngine() (*metalEngine, error) {
	objcLib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, fmt.Errorf("dlopen libobjc: %w", err)
	}
	purego.RegisterLibFunc(&objcAutoreleasePoolPush, objcLib, "objc_autoreleasePoolPush")
	purego.RegisterLibFunc(&objcAutoreleasePoolPop, objcLib, "objc_autoreleasePoolPop")

	if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
		return nil, fmt.Errorf("dlopen Foundation: %w", err)
	}
	metalLib, err := purego.Dlopen("/System/Library/Frameworks/Metal.framework/Metal", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, fmt.Errorf("dlopen Metal: %w", err)
	}
	if _, err := purego.Dlopen("/System/Library/Frameworks/MetalPerformanceShaders.framework/MetalPerformanceShaders", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
		return nil, fmt.Errorf("dlopen MetalPerformanceShaders: %w", err)
	}
	purego.RegisterLibFunc(&mtlCreateDefaultDevice, metalLib, "MTLCreateSystemDefaultDevice")

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	pool := objcAutoreleasePoolPush()
	defer objcAutoreleasePoolPop(pool)

	dev := mtlCreateDefaultDevice()
	if dev == 0 {
		return nil, fmt.Errorf("MTLCreateSystemDefaultDevice returned nil")
	}

	e := &metalEngine{
		device:        dev,
		clsRenderPass: objc.ID(objc.GetClass("MTLRenderPassDescriptor")),
		clsTexDesc:    objc.ID(objc.GetClass("MTLTextureDescriptor")),
	}
	e.initSelectors()

	e.queue = objc.Send[objc.ID](dev, e.sel.newCommandQueue)
	if e.queue == 0 {
		return nil, fmt.Errorf("Metal newCommandQueue returned nil")
	}

	lib, err := e.compileLibrary(rasterMetalSource, false)
	if err != nil {
		return nil, fmt.Errorf("compile Raster.metal: %w", err)
	}
	e.rasterLib = lib

	if e.maskPipe, err = e.makeComputePipeline(lib, "maskk", 0); err != nil {
		return nil, err
	}
	if e.clearPipe, err = e.makeComputePipeline(lib, "clearTex", 0); err != nil {
		return nil, err
	}
	if e.fillTexPipe, err = e.makeComputePipeline(lib, "fillTex", 0); err != nil {
		return nil, err
	}
	if e.warpPipe, err = e.makeComputePipeline(lib, "warp", 0); err != nil {
		return nil, err
	}
	if e.colorPipe, err = e.makeComputePipeline(lib, "colorFilter", 0); err != nil {
		return nil, err
	}
	if e.applyMaskP, err = e.makeComputePipeline(lib, "applyMask", 0); err != nil {
		return nil, err
	}
	if e.drawDiscsP, err = e.makeComputePipeline(lib, "drawDiscs", 0); err != nil {
		return nil, err
	}

	e.smpLinear = e.makeSampler(mtlSamplerFilterLinear, mtlSamplerMipNotMipmapped, mtlSamplerAddrClampToEdge, 1)
	e.smpNearest = e.makeSampler(mtlSamplerFilterNearest, mtlSamplerMipNotMipmapped, mtlSamplerAddrClampToEdge, 1)
	e.smpLinZero = e.makeSampler(mtlSamplerFilterLinear, mtlSamplerMipNotMipmapped, mtlSamplerAddrClampToZero, 1)
	e.smpMip = e.makeSampler(mtlSamplerFilterLinear, mtlSamplerMipLinear, mtlSamplerAddrClampToEdge, 16)

	e.blankTex = e.makeTexture(1, 1, mtlPixelFormatRGBA8Unorm, false, mtlTextureUsageShaderRead, mtlStorageModeShared)
	e.blankMask = e.makeTexture(1, 1, mtlPixelFormatR8Unorm, false, mtlTextureUsageShaderRead, mtlStorageModeShared)
	e.emptyBuf = objc.Send[objc.ID](dev, e.sel.newBufferWithLength, uintptr(64), mtlResourceStorageModeShared)

	return e, nil
}

func (e *metalEngine) initSelectors() {
	r := objc.RegisterName
	e.sel = metalSels{
		alloc:                     r("alloc"),
		init:                      r("init"),
		release:                   r("release"),
		retain:                    r("retain"),
		respondsToSelector:        r("respondsToSelector:"),
		stringWithUTF8String:      r("stringWithUTF8String:"),
		utf8String:                r("UTF8String"),
		localizedDescription:      r("localizedDescription"),
		newCommandQueue:           r("newCommandQueue"),
		newLibraryWithSource:      r("newLibraryWithSource:options:error:"),
		newFunctionWithName:       r("newFunctionWithName:"),
		newFunctionWithNameConst:  r("newFunctionWithName:constantValues:error:"),
		newComputePipelineState:   r("newComputePipelineStateWithFunction:error:"),
		newRenderPipelineState:    r("newRenderPipelineStateWithDescriptor:error:"),
		newSamplerState:           r("newSamplerStateWithDescriptor:"),
		newTextureWithDescriptor:  r("newTextureWithDescriptor:"),
		newTextureWithIOSurface:   r("newTextureWithDescriptor:iosurface:plane:"),
		dictionaryWithCapacity:    r("dictionaryWithCapacity:"),
		setObjectForKey:           r("setObject:forKey:"),
		numberWithInt:             r("numberWithInt:"),
		numberWithUnsignedInt:     r("numberWithUnsignedInt:"),
		newBufferWithLength:       r("newBufferWithLength:options:"),
		newBufferWithBytes:        r("newBufferWithBytes:length:options:"),
		contents:                  r("contents"),
		length:                    r("length"),
		width:                     r("width"),
		height:                    r("height"),
		mipmapLevelCount:          r("mipmapLevelCount"),
		setMathMode:               r("setMathMode:"),
		setFastMathEnabled:        r("setFastMathEnabled:"),
		setConstantValue:          r("setConstantValue:type:atIndex:"),
		setMinFilter:              r("setMinFilter:"),
		setMagFilter:              r("setMagFilter:"),
		setMipFilter:              r("setMipFilter:"),
		setSAddressMode:           r("setSAddressMode:"),
		setTAddressMode:           r("setTAddressMode:"),
		setMaxAnisotropy:          r("setMaxAnisotropy:"),
		tex2DDescriptor:           r("texture2DDescriptorWithPixelFormat:width:height:mipmapped:"),
		setUsage:                  r("setUsage:"),
		setStorageMode:            r("setStorageMode:"),
		replaceRegion:             r("replaceRegion:mipmapLevel:withBytes:bytesPerRow:"),
		commandBuffer:             r("commandBuffer"),
		computeCommandEncoder:     r("computeCommandEncoder"),
		blitCommandEncoder:        r("blitCommandEncoder"),
		renderCommandEncoder:      r("renderCommandEncoderWithDescriptor:"),
		endEncoding:               r("endEncoding"),
		commit:                    r("commit"),
		waitUntilCompleted:        r("waitUntilCompleted"),
		status:                    r("status"),
		error:                     r("error"),
		setComputePipelineState:   r("setComputePipelineState:"),
		setTextureAtIndex:         r("setTexture:atIndex:"),
		setTexturesWithRange:      r("setTextures:withRange:"),
		setBufferOffsetAtIndex:    r("setBuffer:offset:atIndex:"),
		setBytesLengthAtIndex:     r("setBytes:length:atIndex:"),
		setSamplerStateAtIndex:    r("setSamplerState:atIndex:"),
		dispatchThreadgroups:      r("dispatchThreadgroups:threadsPerThreadgroup:"),
		copyFromTexToTex:          r("copyFromTexture:sourceSlice:sourceLevel:sourceOrigin:sourceSize:toTexture:destinationSlice:destinationLevel:destinationOrigin:"),
		copyFromTexToBuf:          r("copyFromTexture:sourceSlice:sourceLevel:sourceOrigin:sourceSize:toBuffer:destinationOffset:destinationBytesPerRow:destinationBytesPerImage:"),
		generateMipmapsForTexture: r("generateMipmapsForTexture:"),
		renderPassDescriptor:      r("renderPassDescriptor"),
		colorAttachments:          r("colorAttachments"),
		objectAtIndexedSubscript:  r("objectAtIndexedSubscript:"),
		setTexture:                r("setTexture:"),
		setLoadAction:             r("setLoadAction:"),
		setStoreAction:            r("setStoreAction:"),
		setClearColor:             r("setClearColor:"),
		setVertexFunction:         r("setVertexFunction:"),
		setFragmentFunction:       r("setFragmentFunction:"),
		setPixelFormat:            r("setPixelFormat:"),
		setBlendingEnabled:        r("setBlendingEnabled:"),
		setSourceRGBBlendFactor:   r("setSourceRGBBlendFactor:"),
		setDestRGBBlendFactor:     r("setDestinationRGBBlendFactor:"),
		setSourceAlphaBlendFactor: r("setSourceAlphaBlendFactor:"),
		setDestAlphaBlendFactor:   r("setDestinationAlphaBlendFactor:"),
		setRGBBlendOperation:      r("setRgbBlendOperation:"),
		setAlphaBlendOperation:    r("setAlphaBlendOperation:"),
		setRenderPipelineState:         r("setRenderPipelineState:"),
		setVertexBytesAtIndex:          r("setVertexBytes:length:atIndex:"),
		setVertexBufferAtIndex:         r("setVertexBuffer:offset:atIndex:"),
		setFragmentBytesAtIndex:        r("setFragmentBytes:length:atIndex:"),
		setFragmentBufferAtIndex:       r("setFragmentBuffer:offset:atIndex:"),
		setFragmentTextureAtIndex:      r("setFragmentTexture:atIndex:"),
		setFragmentSamplerAtIndex:      r("setFragmentSamplerState:atIndex:"),
		drawPrimitives:                 r("drawPrimitives:vertexStart:vertexCount:"),
		drawPrimitivesInstanced:        r("drawPrimitives:vertexStart:vertexCount:instanceCount:"),
		drawIndexedPrimitives:          r("drawIndexedPrimitives:indexCount:indexType:indexBuffer:indexBufferOffset:"),
		drawIndexedPrimitivesInstanced: r("drawIndexedPrimitives:indexCount:indexType:indexBuffer:indexBufferOffset:instanceCount:"),
		newDepthStencilState:           r("newDepthStencilStateWithDescriptor:"),
		setDepthCompareFunction:        r("setDepthCompareFunction:"),
		setDepthWriteEnabled:           r("setDepthWriteEnabled:"),
		setDepthAttachmentPixelFormat:  r("setDepthAttachmentPixelFormat:"),
		depthAttachment:                r("depthAttachment"),
		setClearDepth:                  r("setClearDepth:"),
		setDepthStencilState:           r("setDepthStencilState:"),
		setDepthBias:                   r("setDepthBias:slopeScale:clamp:"),
		newTextureView:                 r("newTextureViewWithPixelFormat:"),
		newTextureViewLevels:           r("newTextureViewWithPixelFormat:textureType:levels:slices:"),
		setResolveTexture:              r("setResolveTexture:"),
		setTextureType:                 r("setTextureType:"),
		setSampleCount:                 r("setSampleCount:"),
		setRasterSampleCount:           r("setRasterSampleCount:"),
		setVertexDescriptor:            r("setVertexDescriptor:"),
		vertexDescriptor:               r("vertexDescriptor"),
		attributes:                     r("attributes"),
		layouts:                        r("layouts"),
		setFormat:                      r("setFormat:"),
		setOffset:                      r("setOffset:"),
		setBufferIndex:                 r("setBufferIndex:"),
		setStride:                      r("setStride:"),
		setCompareFunction:             r("setCompareFunction:"),
		setCullMode:                    r("setCullMode:"),
		setFrontFacingWinding:          r("setFrontFacingWinding:"),
		mpsBlurInit:                    r("initWithDevice:sigma:"),
		mpsSetEdgeMode:                 r("setEdgeMode:"),
		mpsSetClipRect:                 r("setClipRect:"),
		mpsSetOffset:                   r("setOffset:"),
		mpsEncodeToCmdBuf:              r("encodeToCommandBuffer:sourceTexture:destinationTexture:"),
	}
}

func (e *metalEngine) nsString(s string) objc.ID {
	cls := objc.GetClass("NSString")
	b := append([]byte(s), 0)
	id := objc.Send[objc.ID](objc.ID(cls), e.sel.stringWithUTF8String, &b[0])
	runtime.KeepAlive(b)
	return id
}

func (e *metalEngine) nsErrorString(nsErr objc.ID) string {
	if nsErr == 0 {
		return "unknown Metal error"
	}
	desc := objc.Send[objc.ID](nsErr, e.sel.localizedDescription)
	if desc == 0 {
		return "unknown Metal error"
	}
	cptr := objc.Send[*byte](desc, e.sel.utf8String)
	if cptr == nil {
		return "unknown Metal error"
	}
	var out []byte
	for p := cptr; *p != 0; p = (*byte)(unsafe.Add(unsafe.Pointer(p), 1)) {
		out = append(out, *p)
		if len(out) > 4096 {
			break
		}
	}
	return string(out)
}

func (e *metalEngine) compileLibrary(src string, safeMath bool) (objc.ID, error) {
	nsSrc := e.nsString(src)
	var opts objc.ID
	if safeMath {
		cls := objc.GetClass("MTLCompileOptions")
		opts = objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), e.sel.alloc), e.sel.init)
		defer objc.Send[struct{}](opts, e.sel.release)
		if objc.Send[bool](opts, e.sel.respondsToSelector, e.sel.setMathMode) {
			objc.Send[struct{}](opts, e.sel.setMathMode, mtlMathModeSafe)
		} else {
			objc.Send[struct{}](opts, e.sel.setFastMathEnabled, false)
		}
	}
	var nsErr objc.ID
	lib := objc.Send[objc.ID](e.device, e.sel.newLibraryWithSource, nsSrc, opts, &nsErr)
	if lib == 0 {
		return 0, fmt.Errorf("MSL compile failed: %s", e.nsErrorString(nsErr))
	}
	return lib, nil
}

func (e *metalEngine) makeComputePipeline(lib objc.ID, name string, constVals objc.ID) (objc.ID, error) {
	nsName := e.nsString(name)
	var fn objc.ID
	var nsErr objc.ID
	if constVals != 0 {
		fn = objc.Send[objc.ID](lib, e.sel.newFunctionWithNameConst, nsName, constVals, &nsErr)
	} else {
		fn = objc.Send[objc.ID](lib, e.sel.newFunctionWithName, nsName)
	}
	if fn == 0 {
		return 0, fmt.Errorf("Metal function %q not found: %s", name, e.nsErrorString(nsErr))
	}
	defer objc.Send[struct{}](fn, e.sel.release)
	pipe := objc.Send[objc.ID](e.device, e.sel.newComputePipelineState, fn, &nsErr)
	if pipe == 0 {
		return 0, fmt.Errorf("Metal compute pipeline %q failed: %s", name, e.nsErrorString(nsErr))
	}
	return pipe, nil
}

func (e *metalEngine) finePipeline(features int) (objc.ID, error) {
	idx := features & 15
	e.fineMu.Lock()
	defer e.fineMu.Unlock()
	if e.fineSlots[idx] != 0 {
		return e.fineSlots[idx], nil
	}
	cls := objc.GetClass("MTLFunctionConstantValues")
	cv := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), e.sel.alloc), e.sel.init)
	defer objc.Send[struct{}](cv, e.sel.release)
	bits := [4]int{1, 2, 4, 8}
	for i, bit := range bits {
		var b uint8
		if (idx & bit) != 0 {
			b = 1
		}
		objc.Send[struct{}](cv, e.sel.setConstantValue, unsafe.Pointer(&b), mtlDataTypeBool, uintptr(i))
	}
	p, err := e.makeComputePipeline(e.rasterLib, "fine", cv)
	if err != nil {
		return 0, err
	}
	e.fineSlots[idx] = p
	return p, nil
}

func (e *metalEngine) makeRenderPipeline(def IRGPUShaderDef) (objc.ID, error) {
	lib, err := e.compileLibrary(def.LibraryMSL, def.SafeMath)
	if err != nil {
		return 0, fmt.Errorf("shader %d (%s): %w", def.ID, def.Kind, err)
	}
	defer objc.Send[struct{}](lib, e.sel.release)

	vfn := objc.Send[objc.ID](lib, e.sel.newFunctionWithName, e.nsString(def.VertexFn))
	if vfn == 0 {
		return 0, fmt.Errorf("shader %d missing vertex %q", def.ID, def.VertexFn)
	}
	defer objc.Send[struct{}](vfn, e.sel.release)

	ffn := objc.Send[objc.ID](lib, e.sel.newFunctionWithName, e.nsString(def.FragmentFn))
	if ffn == 0 {
		return 0, fmt.Errorf("shader %d missing fragment %q", def.ID, def.FragmentFn)
	}
	defer objc.Send[struct{}](ffn, e.sel.release)

	cls := objc.GetClass("MTLRenderPipelineDescriptor")
	desc := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), e.sel.alloc), e.sel.init)
	defer objc.Send[struct{}](desc, e.sel.release)

	objc.Send[struct{}](desc, e.sel.setVertexFunction, vfn)
	objc.Send[struct{}](desc, e.sel.setFragmentFunction, ffn)

	atts := objc.Send[objc.ID](desc, e.sel.colorAttachments)
	att0 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(0))
	objc.Send[struct{}](att0, e.sel.setPixelFormat, pixelFormatFromName(def.Format))
	configureBlendAttachment(e, att0, def.Blend)
	if def.Format2 != "" {
		att1 := objc.Send[objc.ID](atts, e.sel.objectAtIndexedSubscript, uintptr(1))
		objc.Send[struct{}](att1, e.sel.setPixelFormat, pixelFormatFromName(def.Format2))
		configureBlendAttachment(e, att1, def.Blend)
	}
	if def.HasDepth {
		objc.Send[struct{}](desc, e.sel.setDepthAttachmentPixelFormat, mtlPixelFormatDepth32Float)
	}

	var nsErr objc.ID
	pipe := objc.Send[objc.ID](e.device, e.sel.newRenderPipelineState, desc, &nsErr)
	if pipe == 0 {
		return 0, fmt.Errorf("shader %d render pipeline failed: %s", def.ID, e.nsErrorString(nsErr))
	}
	return pipe, nil
}

func configureBlendAttachment(e *metalEngine, att objc.ID, blend int) {
	if blend <= 0 {
		return // replace
	}
	objc.Send[struct{}](att, e.sel.setBlendingEnabled, true)
	var srcRGB, dstRGB, srcA, dstA, op uintptr
	op = mtlBlendOpAdd
	switch blend {
	case 1: // normal
		srcRGB, dstRGB = mtlBlendFactorOne, mtlBlendFactorOneMinusSourceAlpha
		srcA, dstA = mtlBlendFactorOne, mtlBlendFactorOneMinusSourceAlpha
	case 2: // add
		srcRGB, dstRGB = mtlBlendFactorOne, mtlBlendFactorOne
		srcA, dstA = mtlBlendFactorOne, mtlBlendFactorOne
	case 3: // screen
		srcRGB, dstRGB = mtlBlendFactorOne, mtlBlendFactorOneMinusSourceColor
		srcA, dstA = mtlBlendFactorOne, mtlBlendFactorOneMinusSourceAlpha
	case 4: // multiply
		srcRGB, dstRGB = mtlBlendFactorDestinationColor, mtlBlendFactorOneMinusSourceAlpha
		srcA, dstA = mtlBlendFactorZero, mtlBlendFactorOne
	case 5: // max
		srcRGB, dstRGB = mtlBlendFactorOne, mtlBlendFactorOne
		srcA, dstA = mtlBlendFactorOne, mtlBlendFactorOne
		op = mtlBlendOpMax
	default:
		srcRGB, dstRGB = mtlBlendFactorOne, mtlBlendFactorOneMinusSourceAlpha
		srcA, dstA = mtlBlendFactorOne, mtlBlendFactorOneMinusSourceAlpha
	}
	objc.Send[struct{}](att, e.sel.setSourceRGBBlendFactor, srcRGB)
	objc.Send[struct{}](att, e.sel.setDestRGBBlendFactor, dstRGB)
	objc.Send[struct{}](att, e.sel.setSourceAlphaBlendFactor, srcA)
	objc.Send[struct{}](att, e.sel.setDestAlphaBlendFactor, dstA)
	objc.Send[struct{}](att, e.sel.setRGBBlendOperation, op)
	objc.Send[struct{}](att, e.sel.setAlphaBlendOperation, op)
}

func (e *metalEngine) makeSampler(filter, mip, addr, aniso uintptr) objc.ID {
	cls := objc.GetClass("MTLSamplerDescriptor")
	sd := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), e.sel.alloc), e.sel.init)
	defer objc.Send[struct{}](sd, e.sel.release)
	objc.Send[struct{}](sd, e.sel.setMinFilter, filter)
	objc.Send[struct{}](sd, e.sel.setMagFilter, filter)
	objc.Send[struct{}](sd, e.sel.setMipFilter, mip)
	objc.Send[struct{}](sd, e.sel.setSAddressMode, addr)
	objc.Send[struct{}](sd, e.sel.setTAddressMode, addr)
	if aniso > 1 {
		objc.Send[struct{}](sd, e.sel.setMaxAnisotropy, aniso)
	}
	return objc.Send[objc.ID](e.device, e.sel.newSamplerState, sd)
}

func (e *metalEngine) makeTexture(w, h int, pf uintptr, mipmapped bool, usage, storage uintptr) objc.ID {
	desc := objc.Send[objc.ID](e.clsTexDesc, e.sel.tex2DDescriptor, pf, uintptr(max(1, w)), uintptr(max(1, h)), mipmapped)
	objc.Send[struct{}](desc, e.sel.setUsage, usage)
	objc.Send[struct{}](desc, e.sel.setStorageMode, storage)
	return objc.Send[objc.ID](e.device, e.sel.newTextureWithDescriptor, desc)
}

func (e *metalEngine) makeBufferFromBytes(data []byte) objc.ID {
	if len(data) == 0 {
		return e.emptyBuf
	}
	buf := objc.Send[objc.ID](e.device, e.sel.newBufferWithBytes, unsafe.Pointer(&data[0]), uintptr(len(data)), mtlResourceStorageModeShared)
	runtime.KeepAlive(data)
	return buf
}

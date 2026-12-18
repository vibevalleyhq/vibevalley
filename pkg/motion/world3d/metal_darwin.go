//go:build darwin && !ios

package world3d

import (
	"encoding/base64"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/pkg/nativeabi"
)

const (
	s3dPFInvalid      uintptr = 0
	s3dPFRGBA8Unorm   uintptr = 70
	s3dPFRGBA8sRGB    uintptr = 71
	s3dPFRGBA16Float  uintptr = 115
	s3dPFDepth32Float uintptr = 252

	s3dTexType2D   uintptr = 2
	s3dTexType2DMS uintptr = 4

	s3dUsageShaderRead  uintptr = 1
	s3dUsageShaderWrite uintptr = 2
	s3dUsageRenderTgt   uintptr = 4
	s3dUsagePFView      uintptr = 16

	s3dStorageShared     uintptr = 0
	s3dStoragePrivate    uintptr = 2
	s3dStorageMemoryless uintptr = 3

	s3dLoadDontCare  uintptr = 0
	s3dLoadLoad      uintptr = 1
	s3dLoadClear     uintptr = 2
	s3dStoreDontCare uintptr = 0
	s3dStoreStore    uintptr = 1
	s3dStoreResolve  uintptr = 2

	s3dFilterLinear     uintptr = 1
	s3dMipNotMipmapped  uintptr = 0
	s3dMipLinear        uintptr = 2
	s3dAddrClampToEdge  uintptr = 0
	s3dCmpLessEqual     uintptr = 3
	s3dCmpAlways        uintptr = 7
	s3dBlendOne         uintptr = 1
	s3dBlendSrcAlpha    uintptr = 4
	s3dBlendOneMinusSA  uintptr = 5
	s3dVtxFmtFloat2     uintptr = 29
	s3dVtxFmtFloat3     uintptr = 30
	s3dCullNone         uintptr = 0
	s3dCullBack         uintptr = 2
	s3dWindCW           uintptr = 0
	s3dWindCCW          uintptr = 1
	s3dPrimPoint        uintptr = 0
	s3dPrimTriangle     uintptr = 3
	s3dIndexUInt32      uintptr = 1
	s3dBufStorageShared uintptr = 0
)

type s3dMTLOrigin struct{ X, Y, Z uintptr }
type s3dMTLSize struct{ Width, Height, Depth uintptr }
type s3dMTLRegion struct {
	Origin s3dMTLOrigin
	Size   s3dMTLSize
}
type s3dMTLClearColor struct{ R, G, B, A float64 }

type s3dProgramDesc struct {
	vert    string
	frag    string
	vtxDesc bool
}

var s3dProgTable = [21]s3dProgramDesc{
	0:  {"meshVertex", "physicalFragment", true},
	1:  {"meshPBRVertex", "physicalPBRFragment", true},
	2:  {"meshVertex", "basicFragment", true},
	3:  {"meshPBRVertex", "shadowCatcherFragment", true},
	4:  {"instancedMeshVertex", "instancedPhysicalFragment", true},
	5:  {"instancedMeshVertex", "instancedBasicFragment", true},
	6:  {"spriteVertex", "basicFragment", true},
	7:  {"skyVertex", "skyFragment", true},
	8:  {"dustVertex", "dustFragment", true},
	9:  {"shadowVertex", "", true},
	10: {"instancedShadowVertex", "", true},
	11: {"quadVertex", "highPassFragment", false},
	12: {"quadVertex", "blurFragment", false},
	13: {"quadVertex", "compositeFragment", false},
	14: {"quadVertex", "copyFragment", false},
	15: {"quadVertex", "outputFragment", false},
	16: {"quadVertex", "outputTransparentFragment", false},
	17: {"quadVertex", "gradeFragment", false},
	18: {"quadVertex", "gradeTransparentFragment", false},
	19: {"quadVertex", "outputGradeFragment", false},
	20: {"quadVertex", "outputGradeTransparentFragment", false},
}

type s3dGPUMesh struct {
	posBuf   objc.ID
	normBuf  objc.ID
	uvBuf    objc.ID
	idxBuf   objc.ID
	elemCnt  int
	hasIndex bool
	center   [3]float64
}

type s3dGPUTex struct {
	srgb   objc.ID
	linear objc.ID
}

type s3dGPUInstBuf struct {
	tr   objc.ID
	col  objc.ID
	hasC bool
	cnt  int
}

type s3dEnvKey struct {
	preset int
	sigma  uint64
}

type s3dReadbackSlot struct {
	img *image.RGBA
	bm  *ui.Bitmap
}

type s3dTargetSet struct {
	w, h    int
	msaa    objc.ID
	depth   objc.ID
	read    objc.ID
	output  objc.ID
	written objc.ID
	bright  objc.ID
	bloomH  [5]objc.ID
	bloomV  [5]objc.ID
	slotIdx int
	slots   [4]s3dReadbackSlot
}

type s3dMetalABI struct {
	clsNSString   objc.Class
	clsTexDesc    objc.Class
	clsRenderPass objc.Class

	selAlloc           objc.SEL
	selInit            objc.SEL
	selRelease         objc.SEL
	selStringUTF8      objc.SEL
	selUTF8String      objc.SEL
	selLocalizedDesc   objc.SEL
	selNewCmdQueue     objc.SEL
	selNewLibWithSrc   objc.SEL
	selNewFnWithName   objc.SEL
	selNewRenderPipe   objc.SEL
	selNewComputePipe  objc.SEL
	selNewSamplerState objc.SEL
	selNewDepthState   objc.SEL
	selNewBufWithBytes objc.SEL
	selNewTexWithDesc  objc.SEL
	selNewTexViewPF    objc.SEL
	selTex2DDesc       objc.SEL
	selSetUsage        objc.SEL
	selSetStorageMode  objc.SEL
	selSetTexType      objc.SEL
	selSetSampleCount  objc.SEL
	selReplaceRegion   objc.SEL
	selGetBytes        objc.SEL
	selCmdBuffer       objc.SEL
	selCommit          objc.SEL
	selWaitCompleted   objc.SEL
	selRenderPassDesc  objc.SEL
	selColorAtts       objc.SEL
	selDepthAtt        objc.SEL
	selObjAtIdx        objc.SEL
	selSetTexture      objc.SEL
	selSetResolveTex   objc.SEL
	selSetLoadAction   objc.SEL
	selSetStoreAction  objc.SEL
	selSetClearColor   objc.SEL
	selSetClearDepth   objc.SEL
	selRenderEnc       objc.SEL
	selComputeEnc      objc.SEL
	selBlitEnc         objc.SEL
	selEndEncoding     objc.SEL
	selGenMipmaps      objc.SEL
	selSetRenderPipe   objc.SEL
	selSetComputePipe  objc.SEL
	selSetDepthState   objc.SEL
	selSetCullMode     objc.SEL
	selSetFrontWinding objc.SEL
	selSetVertFn       objc.SEL
	selSetFragFn       objc.SEL
	selSetVertDesc     objc.SEL
	selSetRasterSample objc.SEL
	selSetPixelFormat  objc.SEL
	selSetDepthPF      objc.SEL
	selSetBlendEnabled objc.SEL
	selSetSrcRGB       objc.SEL
	selSetDstRGB       objc.SEL
	selSetSrcAlpha     objc.SEL
	selSetDstAlpha     objc.SEL
	selAttributes      objc.SEL
	selLayouts         objc.SEL
	selSetFormat       objc.SEL
	selSetBufferIndex  objc.SEL
	selSetOffset       objc.SEL
	selSetStride       objc.SEL
	selSetMinFilter    objc.SEL
	selSetMagFilter    objc.SEL
	selSetMipFilter    objc.SEL
	selSetSAddr        objc.SEL
	selSetTAddr        objc.SEL
	selSetCompareFn    objc.SEL
	selSetDepthCmpFn   objc.SEL
	selSetDepthWrite   objc.SEL
	selSetVertBytes    objc.SEL
	selSetFragBytes    objc.SEL
	selSetVertBuf      objc.SEL
	selSetFragTex      objc.SEL
	selSetFragSmp      objc.SEL
	selSetCompTex      objc.SEL
	selSetCompBytes    objc.SEL
	selSetCompSmp      objc.SEL
	selDispatchTG      objc.SEL
	selDrawPrim        objc.SEL
	selDrawPrimInst    objc.SEL
	selDrawIdx         objc.SEL
	selDrawIdxInst     objc.SEL
}

type s3dMetalEngine struct {
	mu            sync.Mutex
	device        objc.ID
	queue         objc.ID
	lib           objc.ID
	vertexDesc    objc.ID
	linearClamp   objc.ID
	trilinear     objc.ID
	shadowSampler objc.ID
	blankTex      objc.ID
	blankDepth    objc.ID
	shadowMap     objc.ID
	depthStates   [4]objc.ID
	pipelines     map[uint64]objc.ID
	computePipes  map[string]objc.ID
	envs          map[s3dEnvKey]objc.ID
	meshes        map[uint64]*s3dGPUMesh
	instBufs      map[uint64]s3dGPUInstBuf
	textures      map[uint64]*s3dGPUTex
	spriteMesh    *s3dGPUMesh
	skyMesh       *s3dGPUMesh
	targets       *s3dTargetSet
	s3dMetalABI
}

func newS3DMetalABI() s3dMetalABI {
	return s3dMetalABI{
		clsNSString:        objc.GetClass("NSString"),
		clsTexDesc:         objc.GetClass("MTLTextureDescriptor"),
		clsRenderPass:      objc.GetClass("MTLRenderPassDescriptor"),
		selAlloc:           objc.RegisterName("alloc"),
		selInit:            objc.RegisterName("init"),
		selRelease:         objc.RegisterName("release"),
		selStringUTF8:      objc.RegisterName("stringWithUTF8String:"),
		selUTF8String:      objc.RegisterName("UTF8String"),
		selLocalizedDesc:   objc.RegisterName("localizedDescription"),
		selNewCmdQueue:     objc.RegisterName("newCommandQueue"),
		selNewLibWithSrc:   objc.RegisterName("newLibraryWithSource:options:error:"),
		selNewFnWithName:   objc.RegisterName("newFunctionWithName:"),
		selNewRenderPipe:   objc.RegisterName("newRenderPipelineStateWithDescriptor:error:"),
		selNewComputePipe:  objc.RegisterName("newComputePipelineStateWithFunction:error:"),
		selNewSamplerState: objc.RegisterName("newSamplerStateWithDescriptor:"),
		selNewDepthState:   objc.RegisterName("newDepthStencilStateWithDescriptor:"),
		selNewBufWithBytes: objc.RegisterName("newBufferWithBytes:length:options:"),
		selNewTexWithDesc:  objc.RegisterName("newTextureWithDescriptor:"),
		selNewTexViewPF:    objc.RegisterName("newTextureViewWithPixelFormat:"),
		selTex2DDesc:       objc.RegisterName("texture2DDescriptorWithPixelFormat:width:height:mipmapped:"),
		selSetUsage:        objc.RegisterName("setUsage:"),
		selSetStorageMode:  objc.RegisterName("setStorageMode:"),
		selSetTexType:      objc.RegisterName("setTextureType:"),
		selSetSampleCount:  objc.RegisterName("setSampleCount:"),
		selReplaceRegion:   objc.RegisterName("replaceRegion:mipmapLevel:withBytes:bytesPerRow:"),
		selGetBytes:        objc.RegisterName("getBytes:bytesPerRow:fromRegion:mipmapLevel:"),
		selCmdBuffer:       objc.RegisterName("commandBuffer"),
		selCommit:          objc.RegisterName("commit"),
		selWaitCompleted:   objc.RegisterName("waitUntilCompleted"),
		selRenderPassDesc:  objc.RegisterName("renderPassDescriptor"),
		selColorAtts:       objc.RegisterName("colorAttachments"),
		selDepthAtt:        objc.RegisterName("depthAttachment"),
		selObjAtIdx:        objc.RegisterName("objectAtIndexedSubscript:"),
		selSetTexture:      objc.RegisterName("setTexture:"),
		selSetResolveTex:   objc.RegisterName("setResolveTexture:"),
		selSetLoadAction:   objc.RegisterName("setLoadAction:"),
		selSetStoreAction:  objc.RegisterName("setStoreAction:"),
		selSetClearColor:   objc.RegisterName("setClearColor:"),
		selSetClearDepth:   objc.RegisterName("setClearDepth:"),
		selRenderEnc:       objc.RegisterName("renderCommandEncoderWithDescriptor:"),
		selComputeEnc:      objc.RegisterName("computeCommandEncoder"),
		selBlitEnc:         objc.RegisterName("blitCommandEncoder"),
		selEndEncoding:     objc.RegisterName("endEncoding"),
		selGenMipmaps:      objc.RegisterName("generateMipmapsForTexture:"),
		selSetRenderPipe:   objc.RegisterName("setRenderPipelineState:"),
		selSetComputePipe:  objc.RegisterName("setComputePipelineState:"),
		selSetDepthState:   objc.RegisterName("setDepthStencilState:"),
		selSetCullMode:     objc.RegisterName("setCullMode:"),
		selSetFrontWinding: objc.RegisterName("setFrontFacingWinding:"),
		selSetVertFn:       objc.RegisterName("setVertexFunction:"),
		selSetFragFn:       objc.RegisterName("setFragmentFunction:"),
		selSetVertDesc:     objc.RegisterName("setVertexDescriptor:"),
		selSetRasterSample: objc.RegisterName("setRasterSampleCount:"),
		selSetPixelFormat:  objc.RegisterName("setPixelFormat:"),
		selSetDepthPF:      objc.RegisterName("setDepthAttachmentPixelFormat:"),
		selSetBlendEnabled: objc.RegisterName("setBlendingEnabled:"),
		selSetSrcRGB:       objc.RegisterName("setSourceRGBBlendFactor:"),
		selSetDstRGB:       objc.RegisterName("setDestinationRGBBlendFactor:"),
		selSetSrcAlpha:     objc.RegisterName("setSourceAlphaBlendFactor:"),
		selSetDstAlpha:     objc.RegisterName("setDestinationAlphaBlendFactor:"),
		selAttributes:      objc.RegisterName("attributes"),
		selLayouts:         objc.RegisterName("layouts"),
		selSetFormat:       objc.RegisterName("setFormat:"),
		selSetBufferIndex:  objc.RegisterName("setBufferIndex:"),
		selSetOffset:       objc.RegisterName("setOffset:"),
		selSetStride:       objc.RegisterName("setStride:"),
		selSetMinFilter:    objc.RegisterName("setMinFilter:"),
		selSetMagFilter:    objc.RegisterName("setMagFilter:"),
		selSetMipFilter:    objc.RegisterName("setMipFilter:"),
		selSetSAddr:        objc.RegisterName("setSAddressMode:"),
		selSetTAddr:        objc.RegisterName("setTAddressMode:"),
		selSetCompareFn:    objc.RegisterName("setCompareFunction:"),
		selSetDepthCmpFn:   objc.RegisterName("setDepthCompareFunction:"),
		selSetDepthWrite:   objc.RegisterName("setDepthWriteEnabled:"),
		selSetVertBytes:    objc.RegisterName("setVertexBytes:length:atIndex:"),
		selSetFragBytes:    objc.RegisterName("setFragmentBytes:length:atIndex:"),
		selSetVertBuf:      objc.RegisterName("setVertexBuffer:offset:atIndex:"),
		selSetFragTex:      objc.RegisterName("setFragmentTexture:atIndex:"),
		selSetFragSmp:      objc.RegisterName("setFragmentSamplerState:atIndex:"),
		selSetCompTex:      objc.RegisterName("setTexture:atIndex:"),
		selSetCompBytes:    objc.RegisterName("setBytes:length:atIndex:"),
		selSetCompSmp:      objc.RegisterName("setSamplerState:atIndex:"),
		selDispatchTG:      objc.RegisterName("dispatchThreadgroups:threadsPerThreadgroup:"),
		selDrawPrim:        objc.RegisterName("drawPrimitives:vertexStart:vertexCount:"),
		selDrawPrimInst:    objc.RegisterName("drawPrimitives:vertexStart:vertexCount:instanceCount:"),
		selDrawIdx:         objc.RegisterName("drawIndexedPrimitives:indexCount:indexType:indexBuffer:indexBufferOffset:"),
		selDrawIdxInst:     objc.RegisterName("drawIndexedPrimitives:indexCount:indexType:indexBuffer:indexBufferOffset:instanceCount:"),
	}
}

var (
	s3dABIOnce     sync.Once
	s3dMetalLib    *nativeabi.Library
	s3dCreateDevFn func() objc.ID
	s3dMetalABIErr error

	s3dEngineOnce sync.Once
	s3dEngineInst *s3dMetalEngine
	s3dEngineErr  error
)

func init() {
	nativeabi.RegisterProbe("motion.world3d", func() nativeabi.ProbeReport {
		_ = initS3DMetalABI()
		if s3dMetalLib == nil {
			rep := nativeabi.ProbeReport{Subsystem: "motion.world3d", Available: false, Degraded: true}
			if s3dMetalABIErr != nil {
				rep.Detail = s3dMetalABIErr.Error()
			}
			return rep
		}
		return nativeabi.Summarize("motion.world3d", s3dMetalLib)
	})
}

func initS3DMetalABI() error {
	s3dABIOnce.Do(func() {
		lib, err := nativeabi.Open("/System/Library/Frameworks/Metal.framework/Metal")
		if err != nil {
			s3dMetalABIErr = err
			return
		}
		lib.Bind(&s3dCreateDevFn, "MTLCreateSystemDefaultDevice")
		s3dMetalLib = lib
		if !lib.OK() {
			s3dMetalABIErr = lib.Err()
		}
	})
	return s3dMetalABIErr
}

func getS3DMetalEngine() (*s3dMetalEngine, error) {
	s3dEngineOnce.Do(func() {
		s3dEngineInst, s3dEngineErr = initS3DMetalEngine()
	})
	return s3dEngineInst, s3dEngineErr
}

func initS3DMetalEngine() (*s3dMetalEngine, error) {
	if err := initS3DMetalABI(); err != nil {
		return nil, err
	}
	dev := s3dCreateDevFn()
	if dev == 0 {
		return nil, errors.New("no Metal device")
	}
	e := &s3dMetalEngine{
		device:       dev,
		pipelines:    make(map[uint64]objc.ID, 32),
		computePipes: make(map[string]objc.ID, 4),
		envs:         make(map[s3dEnvKey]objc.ID, 4),
		meshes:       make(map[uint64]*s3dGPUMesh, 64),
		textures:     make(map[uint64]*s3dGPUTex, 32),
		s3dMetalABI:  newS3DMetalABI(),
	}
	e.queue = objc.Send[objc.ID](dev, e.selNewCmdQueue)
	var nsErr objc.ID
	e.lib = objc.Send[objc.ID](dev, e.selNewLibWithSrc, e.nsString(scene3DMetalSource), objc.ID(0), &nsErr)
	if e.lib == 0 {
		return nil, fmt.Errorf("compile Scene3D.metal: %s", e.nsErrStr(nsErr))
	}
	e.initDescriptors()
	e.spriteMesh = e.uploadMesh(s3dSpriteQuad())
	e.skyMesh = e.uploadMesh(s3dSphere(300, 32, 16))
	return e, nil
}

func (e *s3dMetalEngine) nsString(s string) objc.ID {
	b := append([]byte(s), 0)
	return objc.Send[objc.ID](objc.ID(e.clsNSString), e.selStringUTF8, &b[0])
}

func (e *s3dMetalEngine) nsErrStr(nsErr objc.ID) string {
	if nsErr == 0 {
		return "unknown error"
	}
	desc := objc.Send[objc.ID](nsErr, e.selLocalizedDesc)
	if desc == 0 {
		return "unknown error"
	}
	p := objc.Send[*byte](desc, e.selUTF8String)
	if p == nil {
		return "unknown error"
	}
	var out []byte
	for i := range uintptr(2048) {
		c := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
		if c == 0 {
			break
		}
		out = append(out, c)
	}
	return string(out)
}

func (e *s3dMetalEngine) initDescriptors() {
	vdCls := objc.GetClass("MTLVertexDescriptor")
	vd := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(vdCls), e.selAlloc), e.selInit)
	attrs := objc.Send[objc.ID](vd, e.selAttributes)
	lays := objc.Send[objc.ID](vd, e.selLayouts)
	specs := [3]struct{ idx, fm, st uintptr }{
		{0, s3dVtxFmtFloat3, 12},
		{1, s3dVtxFmtFloat3, 12},
		{2, s3dVtxFmtFloat2, 8},
	}
	for _, sp := range specs {
		a := objc.Send[objc.ID](attrs, e.selObjAtIdx, sp.idx)
		objc.Send[struct{}](a, e.selSetFormat, sp.fm)
		objc.Send[struct{}](a, e.selSetBufferIndex, 10+sp.idx)
		objc.Send[struct{}](a, e.selSetOffset, uintptr(0))
		l := objc.Send[objc.ID](lays, e.selObjAtIdx, 10+sp.idx)
		objc.Send[struct{}](l, e.selSetStride, sp.st)
	}
	e.vertexDesc = vd

	makeSmp := func(mip, cmp uintptr) objc.ID {
		cls := objc.GetClass("MTLSamplerDescriptor")
		sd := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), e.selAlloc), e.selInit)
		defer objc.Send[struct{}](sd, e.selRelease)
		objc.Send[struct{}](sd, e.selSetMinFilter, s3dFilterLinear)
		objc.Send[struct{}](sd, e.selSetMagFilter, s3dFilterLinear)
		objc.Send[struct{}](sd, e.selSetMipFilter, mip)
		objc.Send[struct{}](sd, e.selSetSAddr, s3dAddrClampToEdge)
		objc.Send[struct{}](sd, e.selSetTAddr, s3dAddrClampToEdge)
		if cmp != 0 {
			objc.Send[struct{}](sd, e.selSetCompareFn, cmp)
		}
		return objc.Send[objc.ID](e.device, e.selNewSamplerState, sd)
	}
	e.linearClamp = makeSmp(s3dMipNotMipmapped, 0)
	e.trilinear = makeSmp(s3dMipLinear, 0)
	e.shadowSampler = makeSmp(s3dMipNotMipmapped, s3dCmpLessEqual)

	makeDepth := func(test, write bool) objc.ID {
		cls := objc.GetClass("MTLDepthStencilDescriptor")
		d := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), e.selAlloc), e.selInit)
		defer objc.Send[struct{}](d, e.selRelease)
		cmp := s3dCmpAlways
		if test {
			cmp = s3dCmpLessEqual
		}
		objc.Send[struct{}](d, e.selSetDepthCmpFn, cmp)
		objc.Send[struct{}](d, e.selSetDepthWrite, write)
		return objc.Send[objc.ID](e.device, e.selNewDepthState, d)
	}
	e.depthStates = [4]objc.ID{
		0: makeDepth(false, false),
		1: makeDepth(true, false),
		2: makeDepth(false, true),
		3: makeDepth(true, true),
	}

	e.blankTex = e.makeTex(s3dPFRGBA8Unorm, 1, 1, 1, false, s3dUsageShaderRead, s3dStorageShared)
	white := [4]byte{255, 255, 255, 255}
	objc.Send[struct{}](e.blankTex, e.selReplaceRegion, s3dMTLRegion{Size: s3dMTLSize{1, 1, 1}}, uintptr(0), unsafe.Pointer(&white[0]), uintptr(4))
	e.blankDepth = e.makeTex(s3dPFDepth32Float, 1, 1, 1, false, s3dUsageRenderTgt|s3dUsageShaderRead, s3dStoragePrivate)
}

func (e *s3dMetalEngine) makeTex(pf uintptr, w, h, samples int, mip bool, usage, storage uintptr) objc.ID {
	desc := objc.Send[objc.ID](objc.ID(e.clsTexDesc), e.selTex2DDesc, pf, uintptr(max(1, w)), uintptr(max(1, h)), mip)
	objc.Send[struct{}](desc, e.selSetUsage, usage)
	objc.Send[struct{}](desc, e.selSetStorageMode, storage)
	if samples > 1 {
		objc.Send[struct{}](desc, e.selSetTexType, s3dTexType2DMS)
		objc.Send[struct{}](desc, e.selSetSampleCount, uintptr(samples))
	}
	return objc.Send[objc.ID](e.device, e.selNewTexWithDesc, desc)
}

func (e *s3dMetalEngine) newBuf(ptr unsafe.Pointer, n int) objc.ID {
	if n <= 0 || ptr == nil {
		var z [16]byte
		return objc.Send[objc.ID](e.device, e.selNewBufWithBytes, unsafe.Pointer(&z[0]), uintptr(16), s3dBufStorageShared)
	}
	return objc.Send[objc.ID](e.device, e.selNewBufWithBytes, ptr, uintptr(n), s3dBufStorageShared)
}

func (e *s3dMetalEngine) uploadMesh(g s3dGeoData) *s3dGPUMesh {
	m := &s3dGPUMesh{center: g.center}
	if len(g.pos) > 0 {
		m.posBuf = e.newBuf(unsafe.Pointer(&g.pos[0]), len(g.pos)*4)
	} else {
		m.posBuf = e.newBuf(nil, 0)
	}
	if len(g.norm) > 0 {
		m.normBuf = e.newBuf(unsafe.Pointer(&g.norm[0]), len(g.norm)*4)
	} else {
		m.normBuf = e.newBuf(nil, 0)
	}
	if len(g.uv) > 0 {
		m.uvBuf = e.newBuf(unsafe.Pointer(&g.uv[0]), len(g.uv)*4)
	} else {
		m.uvBuf = e.newBuf(nil, 0)
	}
	if len(g.idx) > 0 {
		m.idxBuf = e.newBuf(unsafe.Pointer(&g.idx[0]), len(g.idx)*4)
		m.elemCnt = len(g.idx)
		m.hasIndex = true
	} else {
		m.elemCnt = len(g.pos) / 3
	}
	return m
}

func (e *s3dMetalEngine) releaseMesh(m *s3dGPUMesh) {
	if m == nil {
		return
	}
	for _, b := range []objc.ID{m.posBuf, m.normBuf, m.uvBuf, m.idxBuf} {
		if b != 0 {
			objc.Send[struct{}](b, e.selRelease)
		}
	}
}

func (e *s3dMetalEngine) pipeline(prog uint8, pf uintptr, samples int, depth bool, blend uint8) (objc.ID, error) {
	var db uint64
	if depth {
		db = 1
	}
	key := uint64(prog) | (uint64(blend) << 8) | (db << 10) | (uint64(samples&0x1F) << 11) | (uint64(pf) << 16)
	if p, ok := e.pipelines[key]; ok {
		return p, nil
	}
	info := s3dProgTable[prog]
	vfn := objc.Send[objc.ID](e.lib, e.selNewFnWithName, e.nsString(info.vert))
	if vfn == 0 {
		return 0, fmt.Errorf("missing vertex %s", info.vert)
	}
	defer objc.Send[struct{}](vfn, e.selRelease)
	var ffn objc.ID
	if info.frag != "" {
		ffn = objc.Send[objc.ID](e.lib, e.selNewFnWithName, e.nsString(info.frag))
		if ffn == 0 {
			return 0, fmt.Errorf("missing fragment %s", info.frag)
		}
		defer objc.Send[struct{}](ffn, e.selRelease)
	}
	cls := objc.GetClass("MTLRenderPipelineDescriptor")
	desc := objc.Send[objc.ID](objc.Send[objc.ID](objc.ID(cls), e.selAlloc), e.selInit)
	defer objc.Send[struct{}](desc, e.selRelease)
	objc.Send[struct{}](desc, e.selSetVertFn, vfn)
	if ffn != 0 {
		objc.Send[struct{}](desc, e.selSetFragFn, ffn)
	}
	if info.vtxDesc {
		objc.Send[struct{}](desc, e.selSetVertDesc, e.vertexDesc)
	}
	objc.Send[struct{}](desc, e.selSetRasterSample, uintptr(samples))
	att0 := objc.Send[objc.ID](objc.Send[objc.ID](desc, e.selColorAtts), e.selObjAtIdx, uintptr(0))
	objc.Send[struct{}](att0, e.selSetPixelFormat, pf)
	if depth {
		objc.Send[struct{}](desc, e.selSetDepthPF, s3dPFDepth32Float)
	}
	if pf != s3dPFInvalid {
		switch blend {
		case 1:
			objc.Send[struct{}](att0, e.selSetBlendEnabled, true)
			objc.Send[struct{}](att0, e.selSetSrcRGB, s3dBlendSrcAlpha)
			objc.Send[struct{}](att0, e.selSetDstRGB, s3dBlendOneMinusSA)
			objc.Send[struct{}](att0, e.selSetSrcAlpha, s3dBlendOne)
			objc.Send[struct{}](att0, e.selSetDstAlpha, s3dBlendOneMinusSA)
		case 2:
			objc.Send[struct{}](att0, e.selSetBlendEnabled, true)
			objc.Send[struct{}](att0, e.selSetSrcRGB, s3dBlendSrcAlpha)
			objc.Send[struct{}](att0, e.selSetDstRGB, s3dBlendOne)
			objc.Send[struct{}](att0, e.selSetSrcAlpha, s3dBlendSrcAlpha)
			objc.Send[struct{}](att0, e.selSetDstAlpha, s3dBlendOne)
		}
	}
	var nsErr objc.ID
	p := objc.Send[objc.ID](e.device, e.selNewRenderPipe, desc, &nsErr)
	if p == 0 {
		return 0, fmt.Errorf("pipeline %d: %s", prog, e.nsErrStr(nsErr))
	}
	e.pipelines[key] = p
	return p, nil
}

func (e *s3dMetalEngine) computePipe(name string) (objc.ID, error) {
	if p, ok := e.computePipes[name]; ok {
		return p, nil
	}
	fn := objc.Send[objc.ID](e.lib, e.selNewFnWithName, e.nsString(name))
	if fn == 0 {
		return 0, fmt.Errorf("missing kernel %s", name)
	}
	defer objc.Send[struct{}](fn, e.selRelease)
	var nsErr objc.ID
	p := objc.Send[objc.ID](e.device, e.selNewComputePipe, fn, &nsErr)
	if p == 0 {
		return 0, fmt.Errorf("compute %s: %s", name, e.nsErrStr(nsErr))
	}
	e.computePipes[name] = p
	return p, nil
}

func (e *s3dMetalEngine) uploadRGBA(img *image.RGBA, premultiplied bool) *s3dGPUTex {
	if img == nil {
		return nil
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	pix := make([]byte, w*h*4)
	for y := range h {
		srcRow := img.Pix[y*img.Stride:]
		dstRow := pix[y*w*4:]
		for x := range w {
			so, do := x*4, x*4
			r, g, bl, a := srcRow[so], srcRow[so+1], srcRow[so+2], srcRow[so+3]
			if premultiplied && a > 0 && a < 255 {
				ia := int(a)
				r = byte(min(255, (int(r)*255+ia/2)/ia))
				g = byte(min(255, (int(g)*255+ia/2)/ia))
				bl = byte(min(255, (int(bl)*255+ia/2)/ia))
			}
			dstRow[do], dstRow[do+1], dstRow[do+2], dstRow[do+3] = r, g, bl, a
		}
	}
	tex := e.makeTex(s3dPFRGBA8sRGB, w, h, 1, true, s3dUsageShaderRead|s3dUsagePFView, s3dStorageShared)
	objc.Send[struct{}](tex, e.selReplaceRegion, s3dMTLRegion{Size: s3dMTLSize{uintptr(w), uintptr(h), 1}}, uintptr(0), unsafe.Pointer(&pix[0]), uintptr(w*4))
	cb := objc.Send[objc.ID](e.queue, e.selCmdBuffer)
	if be := objc.Send[objc.ID](cb, e.selBlitEnc); be != 0 {
		objc.Send[struct{}](be, e.selGenMipmaps, tex)
		objc.Send[struct{}](be, e.selEndEncoding)
	}
	objc.Send[struct{}](cb, e.selCommit)
	objc.Send[struct{}](cb, e.selWaitCompleted)
	lin := objc.Send[objc.ID](tex, e.selNewTexViewPF, s3dPFRGBA8Unorm)
	return &s3dGPUTex{srgb: tex, linear: lin}
}

func s3dHashTex(ts *TexSpec) uint64 {
	h := fnv.New64a()
	if ts.Key != "" {
		_, _ = h.Write([]byte("K:"))
		_, _ = h.Write([]byte(ts.Key))
		return h.Sum64()
	}
	_, _ = h.Write([]byte(ts.Kind))
	var buf [16]byte
	buf[0], buf[1], buf[2], buf[3] = byte(ts.W), byte(ts.W>>8), byte(ts.W>>16), byte(ts.W>>24)
	buf[4], buf[5], buf[6], buf[7] = byte(ts.H), byte(ts.H>>8), byte(ts.H>>16), byte(ts.H>>24)
	_, _ = h.Write(buf[:8])
	if ts.ImgSrc != "" {
		_, _ = h.Write([]byte(ts.ImgSrc))
	}
	if len(ts.Cmds) > 0 {
		_, _ = h.Write(ts.Cmds)
	}
	return h.Sum64()
}

func (e *s3dMetalEngine) ensureTexture(ts *TexSpec, raster LayerRasterizer) *s3dGPUTex {
	if ts == nil || ts.ID <= 0 {
		return nil
	}
	key := s3dHashTex(ts)
	if existing, ok := e.textures[key]; ok {
		return existing
	}
	var gt *s3dGPUTex
	switch ts.Kind {
	case "cached":
		return nil
	case "rgba64":
		if ts.W > 0 && ts.H > 0 && ts.RGBA64 != "" {
			if raw, err := base64.StdEncoding.DecodeString(ts.RGBA64); err == nil && len(raw) >= ts.W*ts.H*4 {
				img := &image.RGBA{Pix: raw[:ts.W*ts.H*4], Stride: ts.W * 4, Rect: image.Rect(0, 0, ts.W, ts.H)}
				gt = e.uploadRGBA(img, true)
			}
		}
	case "layer":
		if ts.W > 0 && ts.H > 0 {
			if raster != nil {
				if img, err := raster(ts.W, ts.H, ts.Cmds); err == nil && img != nil {
					gt = e.uploadRGBA(img, true)
				}
			}
		}
	case "image":
		if ts.ImgSrc != "" {
			if f, err := os.Open(ts.ImgSrc); err == nil {
				decoded, _, derr := image.Decode(f)
				_ = f.Close()
				if derr == nil && decoded != nil {
					b := decoded.Bounds()
					rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
					for y := 0; y < b.Dy(); y++ {
						for x := 0; x < b.Dx(); x++ {
							r, g, bl, a := decoded.At(b.Min.X+x, b.Min.Y+y).RGBA()
							o := y*rgba.Stride + x*4
							rgba.Pix[o], rgba.Pix[o+1], rgba.Pix[o+2], rgba.Pix[o+3] = byte(r>>8), byte(g>>8), byte(bl>>8), byte(a>>8)
						}
					}
					gt = e.uploadRGBA(rgba, true)
				}
			}
		}
	}
	if gt != nil {
		e.textures[key] = gt
	}
	return gt
}

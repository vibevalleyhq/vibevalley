package motion_test

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"math"
	"sort"
	"sync"
)

// MIRMagic is the 4-byte file magic at offset 0 of stream.ir.bin.
var MIRMagic = [4]byte{'M', 'I', 'R', '1'}

// Motion IR GPU binary command opcodes.
const (
	IRGPUOpEnsureTexture     uint8 = 1
	IRGPUOpReleaseTexture    uint8 = 2
	IRGPUOpClearTex          uint8 = 3
	IRGPUOpFillTex           uint8 = 4
	IRGPUOpEncodeMasks       uint8 = 5
	IRGPUOpDispatchFine      uint8 = 6
	IRGPUOpDrawDiscs         uint8 = 7
	IRGPUOpMPSBlur           uint8 = 8
	IRGPUOpWarp              uint8 = 9
	IRGPUOpColorFilter       uint8 = 10
	IRGPUOpApplyMask         uint8 = 11
	IRGPUOpBlitCopy          uint8 = 12
	IRGPUOpGenerateMips      uint8 = 13
	IRGPUOpRenderPass        uint8 = 14
	IRGPUOpSetMainOutput     uint8 = 15
	IRGPUOpClearDepth        uint8 = 16
	IRGPUOpRenderPassMRT     uint8 = 17
	IRGPUOpDrawMesh          uint8 = 18
	IRGPUOpDrawLines         uint8 = 19
	IRGPUOpAdaptiveAccum     uint8 = 20
	IRGPUOpScene3D           uint8 = 21
	IRGPUOpCanvasToTexture3D uint8 = 22
	IRGPUOpVideoYCbCr        uint8 = 23
)

// Motion IR GPU virtual texture pixel formats.
const (
	IRGPUPixelRGBA8Unorm     uint8 = 0
	IRGPUPixelRGBA16Float    uint8 = 1
	IRGPUPixelRGBA32Float    uint8 = 2
	IRGPUPixelRGBA8UnormSRGB uint8 = 3
	IRGPUPixelR8Unorm        uint8 = 4
	IRGPUPixelRG8Unorm       uint8 = 5
)

// IRGPUProgram declares the compiled GPU shader/image table and binary command stream
// for a Motion IR .film bundle.
type IRGPUProgram struct {
	RenderWidth  int             `json:"renderWidth"`
	RenderHeight int             `json:"renderHeight"`
	TotalFrames  int             `json:"totalFrames"`
	StreamFile   string          `json:"streamFile"`
	Shaders      []IRGPUShaderDef `json:"shaders,omitempty"`
	Images       []IRGPUImageDef  `json:"images,omitempty"`
}

// IRGPUShaderDef declares one compiled Metal render pipeline (ShaderLayer, GPUPass, shaderCopy, or loader).
type IRGPUShaderDef struct {
	ID         uint32 `json:"id"`
	Kind       string `json:"kind"` // "shaderLayer" | "gpuPass" | "shaderCopy" | "gpuLoader"
	LibraryMSL string `json:"libraryMsl"`
	VertexFn   string `json:"vertexFn"`
	FragmentFn string `json:"fragmentFn"`
	Format     string `json:"format"`            // "unorm" | "half" | "float" | "display"
	Format2    string `json:"format2,omitempty"` // optional 2nd MRT color attachment format
	Blend      int    `json:"blend"`             // 0=replace, 1=normal, 2=add, 3=screen, 4=multiply, 5=max
	SafeMath   bool   `json:"safeMath,omitempty"`
	HasDepth   bool   `json:"hasDepth,omitempty"`
}

// IRGPUImageDef declares one static image texture stored in stream.ir.bin's blob section.
// Note: these are source assets (Img, rasterized SVG, PaperNoise.png, DataTexture, baked PMREM), NOT pre-rendered frames.
type IRGPUImageDef struct {
	ID         uint32 `json:"id"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Format     uint8  `json:"format,omitempty"` // 0=rgba8Unorm, 1=rgba16Float, 2=rgba32Float, 3=rgba8Unorm_srgb
	Mipmapped  bool   `json:"mipmapped,omitempty"`
	BlobOffset uint64 `json:"blobOffset"`
	BlobLength uint32 `json:"blobLength"`
}

// IRGPUFrameIndexEntry locates one frame's command list and optional outline JSON inside stream.ir.bin.
type IRGPUFrameIndexEntry struct {
	CmdOffset     uint64
	CmdLength     uint32
	OutlineOffset uint64
	OutlineLength uint32
}

// IRGPUStream holds a validated, zero-copy memory-backed view of stream.ir.bin.
type IRGPUStream struct {
	Width          int
	Height         int
	TotalFrames    int
	Data           []byte
	Frames         []IRGPUFrameIndexEntry
	RecordedFrames []int
	OutlineFrames  []int
	outlineCache   sync.Map
	unmap          func()
}

// OpenIRGPUStream opens and validates a MIR1 binary stream file.
// Uses read-only memory mapping on unix (falling back to os.ReadFile) so frame playback
// performs zero synchronous disk syscalls during UI rendering.
func OpenIRGPUStream(path string) (*IRGPUStream, error) {
	data, unmap, err := mapOrReadFile(path)
	if err != nil {
		return nil, &DollyError{Kind: "ir_gpu", Message: fmt.Sprintf("open %s", path), Cause: err}
	}
	s, err := ParseIRGPUStream(data)
	if err != nil {
		if unmap != nil {
			unmap()
		}
		return nil, err
	}
	s.unmap = unmap
	return s, nil
}

// ParseIRGPUStream validates an in-memory MIR1 binary stream buffer.
func ParseIRGPUStream(data []byte) (*IRGPUStream, error) {
	if len(data) < 32 {
		return nil, &DollyError{Kind: "ir_gpu", Message: "stream.ir.bin shorter than 32-byte header"}
	}
	if data[0] != MIRMagic[0] || data[1] != MIRMagic[1] || data[2] != MIRMagic[2] || data[3] != MIRMagic[3] {
		return nil, &DollyError{Kind: "ir_gpu", Message: "invalid MIR1 magic header"}
	}
	ver := binary.LittleEndian.Uint32(data[4:8])
	if ver != 2 {
		return nil, &DollyError{Kind: "ir_gpu", Message: fmt.Sprintf("unsupported MIR1 binary version %d", ver)}
	}
	w := int(binary.LittleEndian.Uint32(data[8:12]))
	h := int(binary.LittleEndian.Uint32(data[12:16]))
	total := int(binary.LittleEndian.Uint32(data[16:20]))
	// bytes 20..24 reserved
	indexOff := binary.LittleEndian.Uint64(data[24:32])
	if w <= 0 || h <= 0 || total <= 0 {
		return nil, &DollyError{Kind: "ir_gpu", Message: fmt.Sprintf("invalid MIR1 header dimensions %dx%d frames=%d", w, h, total)}
	}
	indexBytes := uint64(total) * 24
	if indexOff > uint64(len(data)) || indexBytes > uint64(len(data))-indexOff {
		return nil, &DollyError{Kind: "ir_gpu", Message: "MIR1 frame index out of bounds"}
	}
	frames := make([]IRGPUFrameIndexEntry, total)
	recorded := make([]int, 0, min(total, 1024))
	outlines := make([]int, 0, min(total, 256))
	pos := int(indexOff)
	for i := range total {
		e := IRGPUFrameIndexEntry{
			CmdOffset:     binary.LittleEndian.Uint64(data[pos : pos+8]),
			CmdLength:     binary.LittleEndian.Uint32(data[pos+8 : pos+12]),
			OutlineOffset: binary.LittleEndian.Uint64(data[pos+12 : pos+20]),
			OutlineLength: binary.LittleEndian.Uint32(data[pos+20 : pos+24]),
		}
		frames[i] = e
		if e.CmdLength > 0 {
			recorded = append(recorded, i)
		}
		if e.OutlineLength > 0 {
			outlines = append(outlines, i)
		}
		pos += 24
	}
	return &IRGPUStream{
		Width:          w,
		Height:         h,
		TotalFrames:    total,
		Data:           data,
		Frames:         frames,
		RecordedFrames: recorded,
		OutlineFrames:  outlines,
	}, nil
}

// Close releases any memory mapping held by the stream.
func (s *IRGPUStream) Close() {
	if s == nil {
		return
	}
	if s.unmap != nil {
		s.unmap()
		s.unmap = nil
	}
	s.Data = nil
}

// BlobSize returns the uncompressed byte length, whether the blob is LZ4-compressed,
// and the raw payload slice inside s.Data without allocating.
func (s *IRGPUStream) BlobSize(offset uint64, length uint32) (int, bool, []byte, error) {
	if length == 0 {
		return 0, false, nil, nil
	}
	compressed := (length & MIRBlobLZ4Flag) != 0
	diskLen := uint64(length &^ MIRBlobLZ4Flag)
	if s == nil || offset > uint64(len(s.Data)) || diskLen > uint64(len(s.Data))-offset {
		return 0, false, nil, &DollyError{Kind: "ir_gpu", Message: fmt.Sprintf("blob out of bounds: off=%d len=%d", offset, diskLen)}
	}
	if !compressed {
		return int(diskLen), false, s.Data[offset : offset+diskLen], nil
	}
	if diskLen < 4 {
		return 0, true, nil, &DollyError{Kind: "ir_gpu", Message: fmt.Sprintf("lz4 blob shorter than 4-byte rawLen header: off=%d len=%d", offset, diskLen)}
	}
	rawLen := int(binary.LittleEndian.Uint32(s.Data[offset : offset+4]))
	return rawLen, true, s.Data[offset+4 : offset+diskLen], nil
}

// BlobInto copies or LZ4-decompresses a stream blob directly into dst (zero intermediate heap allocs).
func (s *IRGPUStream) BlobInto(offset uint64, length uint32, dst []byte) error {
	rawLen, compressed, payload, err := s.BlobSize(offset, length)
	if err != nil {
		return err
	}
	if rawLen == 0 {
		return nil
	}
	if len(dst) < rawLen {
		return &DollyError{Kind: "ir_gpu", Message: fmt.Sprintf("blob dst too small: have=%d need=%d", len(dst), rawLen)}
	}
	if !compressed {
		copy(dst[:rawLen], payload)
		return nil
	}
	n, err := LZ4DecompressBlock(payload, dst[:rawLen])
	if err != nil {
		return &DollyError{Kind: "ir_gpu", Message: fmt.Sprintf("lz4 decode blob off=%d", offset), Cause: err}
	}
	if n != rawLen {
		return &DollyError{Kind: "ir_gpu", Message: fmt.Sprintf("lz4 decode size mismatch off=%d: got=%d want=%d", offset, n, rawLen)}
	}
	return nil
}

// Blob returns a slice of the stream's deduplicated blob table (zero-copy when uncompressed,
// decoded on the fly when MIRBlobLZ4Flag is set).
func (s *IRGPUStream) Blob(offset uint64, length uint32) ([]byte, error) {
	rawLen, compressed, payload, err := s.BlobSize(offset, length)
	if err != nil || rawLen == 0 {
		return nil, err
	}
	if !compressed {
		return payload, nil
	}
	out := make([]byte, rawLen)
	n, err := LZ4DecompressBlock(payload, out)
	if err != nil {
		return nil, &DollyError{Kind: "ir_gpu", Message: fmt.Sprintf("lz4 decode blob off=%d", offset), Cause: err}
	}
	if n != rawLen {
		return nil, &DollyError{Kind: "ir_gpu", Message: fmt.Sprintf("lz4 decode size mismatch off=%d: got=%d want=%d", offset, n, rawLen)}
	}
	return out, nil
}

// ResolveFrameIndex maps frameIdx to the nearest recorded frame index in O(log R) time
// (handling both dense full-film streams and sparse check-frame streams). Returns -1 if empty.
func (s *IRGPUStream) ResolveFrameIndex(frameIdx int) int {
	if s == nil || len(s.RecordedFrames) == 0 {
		return -1
	}
	idx := max(0, min(frameIdx, len(s.Frames)-1))
	if s.Frames[idx].CmdLength > 0 {
		return idx
	}
	pos := sort.SearchInts(s.RecordedFrames, idx)
	if pos < len(s.RecordedFrames) && s.RecordedFrames[pos] == idx {
		return idx
	}
	if pos > 0 {
		return s.RecordedFrames[pos-1]
	}
	return s.RecordedFrames[0]
}

// NextRecordedFrames returns up to limit distinct recorded frame indices strictly after afterFrameIdx.
func (s *IRGPUStream) NextRecordedFrames(afterFrameIdx, limit int) []int {
	if s == nil || len(s.RecordedFrames) == 0 || limit <= 0 {
		return nil
	}
	pos := sort.SearchInts(s.RecordedFrames, afterFrameIdx+1)
	if pos >= len(s.RecordedFrames) {
		return nil
	}
	end := min(len(s.RecordedFrames), pos+limit)
	return s.RecordedFrames[pos:end]
}

// FrameCommands resolves the nearest recorded frame index at or before frameIdx (supports both
// dense full-film streams and sparse check-frame streams) and returns its command byte slice.
func (s *IRGPUStream) FrameCommands(frameIdx int) ([]byte, int, error) {
	if s == nil || len(s.Frames) == 0 {
		return nil, 0, &DollyError{Kind: "ir_gpu", Message: "empty MIR1 stream"}
	}
	idx := s.ResolveFrameIndex(frameIdx)
	if idx < 0 {
		return nil, 0, &DollyError{Kind: "ir_gpu", Message: "no recorded frames in MIR1 stream"}
	}
	e := s.Frames[idx]
	cmds, err := s.Blob(e.CmdOffset, e.CmdLength)
	return cmds, idx, err
}

// FrameOutline decodes and caches the nearest recorded outline snapshot at or before frameIdx.
func (s *IRGPUStream) FrameOutline(frameIdx int) []IROutlineItem {
	if s == nil || len(s.OutlineFrames) == 0 {
		return nil
	}
	idx := max(0, min(frameIdx, len(s.Frames)-1))
	pos := sort.SearchInts(s.OutlineFrames, idx)
	var target int
	if pos < len(s.OutlineFrames) && s.OutlineFrames[pos] == idx {
		target = idx
	} else if pos > 0 {
		target = s.OutlineFrames[pos-1]
	} else {
		target = s.OutlineFrames[0]
	}
	if cached, ok := s.outlineCache.Load(target); ok {
		return cached.([]IROutlineItem)
	}
	e := s.Frames[target]
	raw, err := s.Blob(e.OutlineOffset, e.OutlineLength)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var items []IROutlineItem
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	s.outlineCache.Store(target, items)
	return items
}

// BGRAPremulToStraightNRGBA converts premultiplied BGRA8 (Metal GCanvas layout) to straight RGBA8
// (*image.NRGBA) using the exact rounding formula of Dolly's dolly-raster/src/image_io.rs.
func BGRAPremulToStraightNRGBA(bgra []byte, w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	dst := img.Pix
	n := w * h * 4
	if len(bgra) < n {
		n = len(bgra) &^ 3
	}
	for o := 0; o < n; o += 4 {
		b := bgra[o]
		g := bgra[o+1]
		r := bgra[o+2]
		a := bgra[o+3]
		switch a {
		case 255:
			dst[o] = r
			dst[o+1] = g
			dst[o+2] = b
			dst[o+3] = 255
		case 0:
			dst[o] = 0
			dst[o+1] = 0
			dst[o+2] = 0
			dst[o+3] = 0
		default:
			af := float64(a)
			dst[o] = clampU8Round(float64(r) * 255.0 / af)
			dst[o+1] = clampU8Round(float64(g) * 255.0 / af)
			dst[o+2] = clampU8Round(float64(b) * 255.0 / af)
			dst[o+3] = a
		}
	}
	return img
}

// BGRAPremulToPremulRGBA converts premultiplied BGRA8 to Go's premultiplied *image.RGBA.
func BGRAPremulToPremulRGBA(bgra []byte, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	dst := img.Pix
	n := w * h * 4
	if len(bgra) < n {
		n = len(bgra) &^ 3
	}
	for o := 0; o < n; o += 4 {
		dst[o] = bgra[o+2]
		dst[o+1] = bgra[o+1]
		dst[o+2] = bgra[o]
		dst[o+3] = bgra[o+3]
	}
	return img
}

func clampU8Round(v float64) uint8 {
	r := math.Round(v)
	if r <= 0 {
		return 0
	}
	if r >= 255 {
		return 255
	}
	return uint8(r)
}

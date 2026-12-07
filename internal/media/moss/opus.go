package moss

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

var (
	// ErrNativeMLD1Unsupported is returned on platforms where dynamic purego loading is unavailable.
	ErrNativeMLD1Unsupported = errors.New("moss: native purego MLD1 library loading is unsupported on this platform")
	// ErrCodecClosed is returned when EncodePCM16 or DecodeToPCM16 is called on a closed codec.
	ErrCodecClosed = errors.New("moss: audio codec is closed")
)

// AudioCodec abstracts PCM16 <-> Opus (or PCM16 passthrough) frame transcoding without CGo.
type AudioCodec interface {
	EncodePCM16(ctx context.Context, pcm16 []byte) ([]byte, error)
	DecodeToPCM16(ctx context.Context, packet []byte) ([]byte, error)
	SampleRate() uint32
	Channels() uint16
	Profile() AudioProfile
	Close(ctx context.Context) error
}

// WasmOpusConfig configures a wazero-backed Opus WASM codec or pure-Go PCM16 fallback.
type WasmOpusConfig struct {
	// WasmBytes holds compiled opus.wasm bytes (provided by caller or embedded via //go:embed).
	// When empty, NewAudioCodec falls back to PCM16PassthroughCodec.
	WasmBytes []byte
	// SampleRate defaults to 16000 when zero.
	SampleRate uint32
	// Channels defaults to 1 (mono) when zero.
	Channels uint16
	// Bitrate defaults to 24000 when zero (or 16000 for AudioProfileLow).
	Bitrate uint32
	// Profile defaults to AudioProfileDefault when empty.
	Profile AudioProfile
	// MaxOutputBytes caps the per-call scratch buffer allocated in WASM linear memory (default 8192).
	MaxOutputBytes uint32
	// Export name overrides; empty names fall back to standard defaults:
	// alloc/malloc, free, opus_encode/encode, opus_decode/decode.
	AllocExport  string
	FreeExport   string
	EncodeExport string
	DecodeExport string
}

func (c WasmOpusConfig) normalized() WasmOpusConfig {
	if c.SampleRate == 0 {
		c.SampleRate = 16_000
	}
	if c.Channels == 0 {
		c.Channels = 1
	}
	if c.Profile == "" {
		c.Profile = AudioProfileDefault
	}
	if c.Bitrate == 0 {
		if c.Profile == AudioProfileLow {
			c.Bitrate = 16_000
		} else {
			c.Bitrate = 24_000
		}
	}
	if c.MaxOutputBytes == 0 {
		c.MaxOutputBytes = 8192
	}
	return c
}

// NewAudioCodec creates a wazero-backed WasmOpusCodec when cfg.WasmBytes is provided,
// or falls back cleanly to PCM16PassthroughCodec when no WASM binary is supplied.
func NewAudioCodec(ctx context.Context, cfg WasmOpusConfig) (AudioCodec, error) {
	cfg = cfg.normalized()
	if len(cfg.WasmBytes) == 0 {
		return NewPCM16PassthroughCodec(cfg.SampleRate, cfg.Channels, cfg.Profile), nil
	}
	return NewWasmOpusCodec(ctx, cfg)
}

// PCM16PassthroughCodec is a zero-dependency pure-Go AudioCodec fallback used when no
// opus.wasm binary is loaded.
type PCM16PassthroughCodec struct {
	sampleRate uint32
	channels   uint16
	profile    AudioProfile
	mu         sync.RWMutex
	closed     bool
}

// NewPCM16PassthroughCodec creates a pure-Go PCM16 fallback codec.
func NewPCM16PassthroughCodec(sampleRate uint32, channels uint16, profile AudioProfile) *PCM16PassthroughCodec {
	if sampleRate == 0 {
		sampleRate = 16_000
	}
	if channels == 0 {
		channels = 1
	}
	if profile == "" {
		profile = AudioProfileDefault
	}
	return &PCM16PassthroughCodec{
		sampleRate: sampleRate,
		channels:   channels,
		profile:    profile,
	}
}

func (c *PCM16PassthroughCodec) EncodePCM16(ctx context.Context, pcm16 []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.RLock()
	closed := c.closed
	c.mu.RUnlock()
	if closed {
		return nil, ErrCodecClosed
	}
	if len(pcm16) == 0 || len(pcm16)%2 != 0 {
		return nil, newLimit("pcm16 frame", len(pcm16), "non-empty even byte length")
	}
	out := make([]byte, len(pcm16))
	copy(out, pcm16)
	return out, nil
}

func (c *PCM16PassthroughCodec) DecodeToPCM16(ctx context.Context, packet []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.RLock()
	closed := c.closed
	c.mu.RUnlock()
	if closed {
		return nil, ErrCodecClosed
	}
	if len(packet) == 0 || len(packet)%2 != 0 {
		return nil, newLimit("pcm16 packet", len(packet), "non-empty even byte length")
	}
	out := make([]byte, len(packet))
	copy(out, packet)
	return out, nil
}

func (c *PCM16PassthroughCodec) SampleRate() uint32    { return c.sampleRate }
func (c *PCM16PassthroughCodec) Channels() uint16      { return c.channels }
func (c *PCM16PassthroughCodec) Profile() AudioProfile { return c.profile }

func (c *PCM16PassthroughCodec) Close(_ context.Context) error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	return nil
}

// WasmOpusCodec runs an Opus encoder/decoder WebAssembly module via wazero with CGO_ENABLED=0.
//
// Expected WASM exports (overrideable via WasmOpusConfig):
//   - memory: linear memory
//   - alloc(size i32) -> i32 (or malloc)
//   - free(ptr i32) (optional)
//   - opus_encode(inPtr i32, inLen i32, outPtr i32, outCap i32) -> i32 (or encode)
//   - opus_decode(inPtr i32, inLen i32, outPtr i32, outCap i32) -> i32 (or decode)
//
// Negative return values from encode/decode indicate a codec error code.
type WasmOpusCodec struct {
	mu             sync.Mutex
	runtime        wazero.Runtime
	mod            api.Module
	allocFn        api.Function
	freeFn         api.Function
	encodeFn       api.Function
	decodeFn       api.Function
	sampleRate     uint32
	channels       uint16
	bitrate        uint32
	profile        AudioProfile
	maxOutputBytes uint32
	closed         bool
}

// NewWasmOpusCodec compiles and instantiates the supplied opus.wasm module inside wazero.
func NewWasmOpusCodec(ctx context.Context, cfg WasmOpusConfig) (*WasmOpusCodec, error) {
	cfg = cfg.normalized()
	if len(cfg.WasmBytes) == 0 {
		return nil, newLimit("opus.wasm", 0, "non-empty WebAssembly module")
	}
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithCloseOnContextDone(true))
	compiled, err := rt.CompileModule(ctx, cfg.WasmBytes)
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("moss: compile opus wasm: %w", err)
	}
	mod, err := rt.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithName("moss-opus"))
	if err != nil {
		_ = rt.Close(ctx)
		return nil, fmt.Errorf("moss: instantiate opus wasm: %w", err)
	}
	if mod.Memory() == nil {
		_ = rt.Close(ctx)
		return nil, errors.New("moss: opus wasm module does not export linear memory")
	}

	allocFn := findExport(mod, cfg.AllocExport, "alloc", "malloc")
	freeFn := findExport(mod, cfg.FreeExport, "free")
	encodeFn := findExport(mod, cfg.EncodeExport, "opus_encode", "encode")
	decodeFn := findExport(mod, cfg.DecodeExport, "opus_decode", "decode")

	if allocFn == nil {
		_ = rt.Close(ctx)
		return nil, errors.New("moss: opus wasm module missing alloc/malloc export")
	}
	if encodeFn == nil && decodeFn == nil {
		_ = rt.Close(ctx)
		return nil, errors.New("moss: opus wasm module missing opus_encode/opus_decode exports")
	}

	return &WasmOpusCodec{
		runtime:        rt,
		mod:            mod,
		allocFn:        allocFn,
		freeFn:         freeFn,
		encodeFn:       encodeFn,
		decodeFn:       decodeFn,
		sampleRate:     cfg.SampleRate,
		channels:       cfg.Channels,
		bitrate:        cfg.Bitrate,
		profile:        cfg.Profile,
		maxOutputBytes: cfg.MaxOutputBytes,
	}, nil
}

func findExport(mod api.Module, preferred string, fallbacks ...string) api.Function {
	if preferred != "" {
		if fn := mod.ExportedFunction(preferred); fn != nil {
			return fn
		}
	}
	for _, name := range fallbacks {
		if fn := mod.ExportedFunction(name); fn != nil {
			return fn
		}
	}
	return nil
}

func (c *WasmOpusCodec) callTransform(ctx context.Context, fn api.Function, op string, input []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(input) == 0 {
		return nil, newLimit(op+" input", 0, "1 byte or more")
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, ErrCodecClosed
	}
	if fn == nil {
		return nil, fmt.Errorf("moss: opus wasm module does not export %s", op)
	}

	mem := c.mod.Memory()
	inLen := uint32(len(input))
	outCap := c.maxOutputBytes
	if outCap < inLen {
		outCap = inLen
	}

	inRes, err := c.allocFn.Call(ctx, uint64(inLen))
	if err != nil || len(inRes) == 0 {
		return nil, fmt.Errorf("moss: wasm alloc input failed: %w", err)
	}
	inPtr := uint32(inRes[0])
	if c.freeFn != nil {
		defer func() { _, _ = c.freeFn.Call(ctx, uint64(inPtr)) }()
	}

	outRes, err := c.allocFn.Call(ctx, uint64(outCap))
	if err != nil || len(outRes) == 0 {
		return nil, fmt.Errorf("moss: wasm alloc output failed: %w", err)
	}
	outPtr := uint32(outRes[0])
	if c.freeFn != nil {
		defer func() { _, _ = c.freeFn.Call(ctx, uint64(outPtr)) }()
	}

	if !mem.Write(inPtr, input) {
		return nil, fmt.Errorf("moss: wasm memory write out of range (ptr=%d len=%d)", inPtr, inLen)
	}

	res, err := fn.Call(ctx, uint64(inPtr), uint64(inLen), uint64(outPtr), uint64(outCap))
	if err != nil || len(res) == 0 {
		return nil, fmt.Errorf("moss: wasm %s call failed: %w", op, err)
	}
	written := int32(res[0])
	if written < 0 {
		return nil, fmt.Errorf("moss: wasm %s returned error code %d", op, written)
	}
	if uint32(written) > outCap {
		return nil, fmt.Errorf("moss: wasm %s returned length %d exceeding cap %d", op, written, outCap)
	}
	raw, ok := mem.Read(outPtr, uint32(written))
	if !ok {
		return nil, fmt.Errorf("moss: wasm memory read out of range (ptr=%d len=%d)", outPtr, written)
	}
	out := make([]byte, len(raw))
	copy(out, raw)
	return out, nil
}

// EncodePCM16 encodes one PCM16 frame through the WASM Opus module.
func (c *WasmOpusCodec) EncodePCM16(ctx context.Context, pcm16 []byte) ([]byte, error) {
	if len(pcm16) == 0 || len(pcm16)%2 != 0 {
		return nil, newLimit("pcm16 frame", len(pcm16), "non-empty even byte length")
	}
	return c.callTransform(ctx, c.encodeFn, "opus_encode", pcm16)
}

// DecodeToPCM16 decodes one Opus packet to PCM16 through the WASM Opus module.
func (c *WasmOpusCodec) DecodeToPCM16(ctx context.Context, packet []byte) ([]byte, error) {
	return c.callTransform(ctx, c.decodeFn, "opus_decode", packet)
}

func (c *WasmOpusCodec) SampleRate() uint32    { return c.sampleRate }
func (c *WasmOpusCodec) Channels() uint16      { return c.channels }
func (c *WasmOpusCodec) Profile() AudioProfile { return c.profile }

// Close releases the underlying wazero Runtime and module resources.
func (c *WasmOpusCodec) Close(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	return c.runtime.Close(ctx)
}

// EncodeMLD1FromPCM16 encodes multiple PCM16 frames with codec and packs them into an MLD1 table.
func EncodeMLD1FromPCM16(ctx context.Context, codec AudioCodec, pcmFrames [][]byte) ([]byte, error) {
	if codec == nil {
		return nil, errors.New("moss: codec is nil")
	}
	if err := limitCount("mld1 frames", len(pcmFrames), 1, mld1MaxFrames); err != nil {
		return nil, err
	}
	packets := make([][]byte, len(pcmFrames))
	for i, pcm := range pcmFrames {
		pkt, err := codec.EncodePCM16(ctx, pcm)
		if err != nil {
			return nil, err
		}
		packets[i] = pkt
	}
	return EncodeMLD1Packet(packets)
}

// DecodeMLD1ToPCM16 unpacks an MLD1 table and decodes each Opus packet into PCM16 frames.
func DecodeMLD1ToPCM16(ctx context.Context, codec AudioCodec, mld1 []byte) ([][]byte, error) {
	if codec == nil {
		return nil, errors.New("moss: codec is nil")
	}
	packets, err := DecodeMLD1Packet(mld1)
	if err != nil {
		return nil, err
	}
	pcmFrames := make([][]byte, len(packets))
	for i, pkt := range packets {
		pcm, err := codec.DecodeToPCM16(ctx, pkt)
		if err != nil {
			return nil, err
		}
		pcmFrames[i] = pcm
	}
	return pcmFrames, nil
}

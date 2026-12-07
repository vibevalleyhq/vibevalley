//go:build darwin || linux

package moss

import (
	"errors"
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
)

// NativeMLD1Hook optionally binds a native shared library exporting C ABI MLD1/Opus
// encode/decode functions via purego (zero CGo).
type NativeMLD1Hook struct {
	mu      sync.Mutex
	handle  uintptr
	closed  bool
	encodeF func(inPtr *byte, inLen int32, outPtr *byte, outCap int32) int32
	decodeF func(inPtr *byte, inLen int32, outPtr *byte, outCap int32) int32
}

// LoadNativeMLD1 dynamically opens a shared library via purego.Dlopen and resolves
// optional `mld1_encode_frame` and `mld1_decode_frame` symbols without CGo.
func LoadNativeMLD1(libPath string) (*NativeMLD1Hook, error) {
	if libPath == "" {
		return nil, errors.New("moss: empty native MLD1 library path")
	}
	handle, err := purego.Dlopen(libPath, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, fmt.Errorf("moss: dlopen %q: %w", libPath, err)
	}
	hook := &NativeMLD1Hook{handle: handle}
	if _, err := purego.Dlsym(handle, "mld1_encode_frame"); err == nil {
		purego.RegisterLibFunc(&hook.encodeF, handle, "mld1_encode_frame")
	}
	if _, err := purego.Dlsym(handle, "mld1_decode_frame"); err == nil {
		purego.RegisterLibFunc(&hook.decodeF, handle, "mld1_decode_frame")
	}
	if hook.encodeF == nil && hook.decodeF == nil {
		_ = purego.Dlclose(handle)
		return nil, fmt.Errorf("moss: native library %q exports neither mld1_encode_frame nor mld1_decode_frame", libPath)
	}
	return hook, nil
}

// EncodeFrame invokes the bound native mld1_encode_frame symbol.
func (h *NativeMLD1Hook) EncodeFrame(pcm16 []byte, outCap int) ([]byte, error) {
	if len(pcm16) == 0 {
		return nil, newLimit("pcm16 frame", 0, "1 byte or more")
	}
	if outCap <= 0 {
		outCap = len(pcm16)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrCodecClosed
	}
	if h.encodeF == nil {
		return nil, errors.New("moss: native library does not export mld1_encode_frame")
	}
	out := make([]byte, outCap)
	n := h.encodeF(&pcm16[0], int32(len(pcm16)), &out[0], int32(len(out)))
	if n < 0 {
		return nil, fmt.Errorf("moss: native mld1_encode_frame failed with code %d", n)
	}
	if int(n) > len(out) {
		return nil, fmt.Errorf("moss: native mld1_encode_frame returned %d > cap %d", n, len(out))
	}
	return out[:n], nil
}

// DecodeFrame invokes the bound native mld1_decode_frame symbol.
func (h *NativeMLD1Hook) DecodeFrame(packet []byte, outCap int) ([]byte, error) {
	if len(packet) == 0 {
		return nil, newLimit("mld1 packet", 0, "1 byte or more")
	}
	if outCap <= 0 {
		outCap = 4096
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrCodecClosed
	}
	if h.decodeF == nil {
		return nil, errors.New("moss: native library does not export mld1_decode_frame")
	}
	out := make([]byte, outCap)
	n := h.decodeF(&packet[0], int32(len(packet)), &out[0], int32(len(out)))
	if n < 0 {
		return nil, fmt.Errorf("moss: native mld1_decode_frame failed with code %d", n)
	}
	if int(n) > len(out) {
		return nil, fmt.Errorf("moss: native mld1_decode_frame returned %d > cap %d", n, len(out))
	}
	return out[:n], nil
}

// Close releases the dynamically opened native library handle.
func (h *NativeMLD1Hook) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil
	}
	h.closed = true
	if h.handle != 0 {
		return purego.Dlclose(h.handle)
	}
	return nil
}

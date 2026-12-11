package motion_test

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/motion"
)

type IROutlineItem = motion.OutlineItem

// DollyError is a lightweight error wrapper used by the test-only `.film` MIR1 loader.
type DollyError struct {
	Kind    string
	Message string
	Cause   error
}

func (e *DollyError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("filmref %s: %s: %v", e.Kind, e.Message, e.Cause)
	}
	return fmt.Sprintf("filmref %s: %s", e.Kind, e.Message)
}

func (e *DollyError) Unwrap() error { return e.Cause }

type filmRefStage struct {
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	FPS      float64 `json:"fps"`
	Duration float64 `json:"duration"`
}

type filmRefClip struct {
	ID       string  `json:"id"`
	Start    float64 `json:"start"`
	Duration float64 `json:"duration"`
}

type filmRefIR struct {
	Stage filmRefStage  `json:"stage"`
	Clips []filmRefClip `json:"clips,omitempty"`
	GPU   *IRGPUProgram `json:"gpu,omitempty"`
}

// filmRefBundle is a read-only test-reference `.film` (MIR1) bundle loader used solely by parity tests.
type filmRefBundle struct {
	Dir           string
	IR            *filmRefIR
	GPUStream     *IRGPUStream
	GPUMetal      *MetalSession
	gpuStreamPath string
	gpuMu         sync.Mutex
	gpuInitErr    error
}

func loadFilmRefBundle(dir string) (*filmRefBundle, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, &DollyError{Kind: "bundle", Message: "empty bundle directory"}
	}
	irPath := filepath.Join(dir, "film.ir.json")
	raw, err := os.ReadFile(irPath)
	if err != nil {
		return nil, &DollyError{Kind: "bundle", Message: fmt.Sprintf("read %s", irPath), Cause: err}
	}
	var ir filmRefIR
	if err := json.Unmarshal(raw, &ir); err != nil {
		return nil, &DollyError{Kind: "bundle", Message: "parse film.ir.json", Cause: err}
	}
	streamPath := ""
	if ir.GPU != nil && ir.GPU.StreamFile != "" {
		streamPath = filepath.Join(dir, filepath.FromSlash(ir.GPU.StreamFile))
	}
	return &filmRefBundle{
		Dir:           dir,
		IR:            &ir,
		gpuStreamPath: streamPath,
	}, nil
}

func (b *filmRefBundle) EnsureGPU() (*IRGPUStream, *MetalSession, error) {
	if b == nil || b.IR == nil || b.IR.GPU == nil {
		return nil, nil, &DollyError{Kind: "ir_gpu", Message: "bundle has no GPU program"}
	}
	b.gpuMu.Lock()
	defer b.gpuMu.Unlock()
	if b.GPUMetal != nil && b.GPUStream != nil {
		return b.GPUStream, b.GPUMetal, nil
	}
	if b.gpuInitErr != nil {
		return nil, nil, b.gpuInitErr
	}
	st, err := OpenIRGPUStream(b.gpuStreamPath)
	if err != nil {
		b.gpuInitErr = err
		return nil, nil, err
	}
	sess, err := NewMetalSession(b.IR.GPU, st)
	if err != nil {
		st.Close()
		b.gpuInitErr = err
		return nil, nil, err
	}
	b.GPUStream = st
	b.GPUMetal = sess
	return st, sess, nil
}

func (b *filmRefBundle) Close() {
	if b == nil {
		return
	}
	b.gpuMu.Lock()
	defer b.gpuMu.Unlock()
	if b.GPUMetal != nil {
		b.GPUMetal.Close()
		b.GPUMetal = nil
	}
	if b.GPUStream != nil {
		b.GPUStream.Close()
		b.GPUStream = nil
	}
}

func renderFilmRefFrameNRGBA(b *filmRefBundle, frameIdx int) (*image.NRGBA, error) {
	if b == nil || b.IR == nil {
		return nil, &DollyError{Kind: "bundle", Message: "nil bundle"}
	}
	_, sess, err := b.EnsureGPU()
	if err != nil {
		return nil, err
	}
	bgra, w, h, err := sess.RenderFrameBGRA(frameIdx)
	if err != nil {
		return nil, err
	}
	return BGRAPremulToStraightNRGBA(bgra, w, h), nil
}

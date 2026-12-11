//go:build !darwin || ios

package motion_test

import (
	"image"

	"github.com/egoist/mygo/ui"
)

// MetalSession is a non-macOS stub for Motion IR GPU execution.
type MetalSession struct{}

// NewMetalSession returns an unsupported-platform error on non-macOS targets.
func NewMetalSession(_ *IRGPUProgram, _ *IRGPUStream) (*MetalSession, error) {
	return nil, &DollyError{Kind: "ir_gpu", Message: "Motion IR Metal execution requires macOS"}
}

// RenderFrameBGRA returns an unsupported-platform error on non-macOS targets.
func (s *MetalSession) RenderFrameBGRA(_ int) ([]byte, int, int, error) {
	return nil, 0, 0, &DollyError{Kind: "ir_gpu", Message: "Motion IR Metal execution requires macOS"}
}

// RenderFrameThumbRGBA returns an unsupported-platform error on non-macOS targets.
func (s *MetalSession) RenderFrameThumbRGBA(_, _, _ int) (*image.RGBA, error) {
	return nil, &DollyError{Kind: "ir_gpu", Message: "Motion IR Metal execution requires macOS"}
}

// Close is a no-op on non-macOS targets.
func (s *MetalSession) Close() {}

// PresentBundleGPUFrame returns nil on non-macOS targets.
func PresentBundleGPUFrame(_ *Bundle, _ int) ui.ImageSource { return nil }

// PresentBundleGPUFrameLive returns nil on non-macOS targets.
func PresentBundleGPUFrameLive(_ *Bundle, _ int, _ bool) ui.ImageSource { return nil }

// BundleGPUStats returns zeros on non-macOS targets.
func BundleGPUStats(_ *Bundle) (hits, inflightSkips, syncFallbacks uint64, totalSlots int) {
	return 0, 0, 0, 0
}

// PrefetchBundleGPU is a no-op on non-macOS targets.
func PrefetchBundleGPU(_ *Bundle, _ float64) {}

// PrewarmBundleGPU is a no-op on non-macOS targets.
func PrewarmBundleGPU(_ *Bundle, _ float64) {}

// TrimBundleGPU is a no-op on non-macOS targets.
func TrimBundleGPU(_ *Bundle) {}

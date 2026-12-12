//go:build !darwin || ios

package motion

import (
	"image"
	"time"
)

type platformVideoAsset struct {
	meta videoMeta
}

func (pa *platformVideoAsset) close() {}

type platformVideoStream struct {
	path     string
	w, h     int
	fps      float64
	curFrame int
}

func (ps *platformVideoStream) close() {}

func openPlatformVideoAsset(_ string) *platformVideoAsset {
	return &platformVideoAsset{
		meta: videoMeta{Width: 1920, Height: 1080, Duration: 10, FPS: 30},
	}
}

func startPlatformVideoStream(_ *platformVideoAsset, _ string, _, _, _ int, _ float64) *platformVideoStream {
	return nil
}

func readPlatformStreamFrame(_ *platformVideoStream, _ int, _ *image.RGBA) bool {
	return false
}

func readPlatformStreamFrameTimeout(_ *platformVideoStream, _ int, _ *image.RGBA, _ time.Duration) (bool, bool) {
	return false, false
}

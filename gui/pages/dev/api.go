package dev

import myui "github.com/egoist/mygo/ui"

// Page owns UI state for the DevTools inspector route on the MyGo main thread.
type Page struct {
	rev         *myui.Signal[uint64]
	Tab         string // "slices" | "layers" | "cache" | "vdp" | "rpc"
	targetID    *myui.Signal[string]
	pathInput   *myui.Signal[string]
	lastOutput  string
	rpcDelayMS  uint32
	sliceDelayM uint32
}

// New constructs a DevTools page defaulted to the 6-slice tab.
func New() *Page {
	return newPage()
}

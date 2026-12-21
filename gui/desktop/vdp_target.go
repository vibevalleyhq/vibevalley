package desktop

import (
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/client/vdp"
)

func (s *Shell) VDPBridge() *bridge.Bridge { return s.Bridge }

func (s *Shell) VDPAppVersion() string { return s.UpdateSnapshot().CurrentVersion }

func (s *Shell) VDPShellState() vdp.ShellStateSnapshot {
	layers := 0
	if s.Env != nil && s.Env.Layers != nil {
		layers = s.Env.Layers.Len()
	}
	return vdp.ShellStateSnapshot{
		Route:         string(s.CurrentRoute()),
		SubRoute:      s.CurrentSubRoute(),
		Theme:         s.ThemeChoice,
		SidebarOpen:   s.SidebarOpen(),
		SplitPaneOpen: s.SplitPaneOpen(),
		Opening:       s.OpeningVisible,
		LayerCount:    layers,
	}
}

func (s *Shell) VDPQuit() {
	if s.OnQuit != nil {
		s.OnQuit()
	}
}

func (s *Shell) VDPUpdateStateJSON() any {
	return s.UpdateSnapshot().ToProtocol()
}

func (s *Shell) VDPSetDioramaClock(ms *int64) {
	s.DioramaClockMS = ms
	s.Bump()
}

func (s *Shell) VDPMetricsJSON(w, h float32) any {
	perfSnap := platform.GlobalPerfTrace().Snapshot()
	var lastFrame *float64
	if perfSnap.P50FrameMS > 0 {
		v := perfSnap.P50FrameMS
		lastFrame = &v
	}
	var epoch uint64
	if s.Bridge != nil {
		epoch = s.Bridge.Epoch()
	}
	layers := 0
	if s.Env != nil && s.Env.Layers != nil {
		layers = s.Env.Layers.Len()
	}
	return struct {
		Width             float32                        `json:"width"`
		Height            float32                        `json:"height"`
		ScaleFactor       float32                        `json:"scaleFactor"`
		ThemeDark         bool                           `json:"themeDark"`
		LastFrameMs       *float64                       `json:"lastFrameMs,omitempty"`
		Epoch             uint64                         `json:"epoch"`
		LayerCount        int                            `json:"layerCount"`
		Route             string                         `json:"route"`
		PerfTrace         platform.PerfSnapshot          `json:"perf"`
		HitchCount        uint64                         `json:"hitchCount"`
		FootprintBytes    uint64                         `json:"footprintBytes"`
		MemStatsHeapAlloc uint64                         `json:"memStatsHeapAlloc"`
		Memory            platform.ProcessMemorySnapshot `json:"memory"`
	}{
		Width:             w,
		Height:            h,
		ScaleFactor:       1.0,
		ThemeDark:         s.IsDark(),
		LastFrameMs:       lastFrame,
		Epoch:             epoch,
		LayerCount:        layers,
		Route:             string(s.CurrentRoute()),
		PerfTrace:         perfSnap,
		HitchCount:        perfSnap.HitchCount,
		FootprintBytes:    perfSnap.Memory.PhysFootprintBytes,
		MemStatsHeapAlloc: perfSnap.Memory.GoHeapAllocBytes,
		Memory:            perfSnap.Memory,
	}
}

func (s *Shell) VDPTerminalGridJSON(termID string) (any, bool) {
	return s.TerminalGrid(termID)
}

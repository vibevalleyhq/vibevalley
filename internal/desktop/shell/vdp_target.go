package shell

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/client/vdp"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

func (s *Shell) VDPBridge() *bridge.Bridge { return s.Bridge }

func (s *Shell) VDPAppVersion() string { return s.UpdateSnapshot().CurrentVersion }

func (s *Shell) VDPMainWindow() *mygo.Window {
	if s.Host == nil {
		return nil
	}
	return s.Host.MainWindow()
}

func (s *Shell) VDPInvalidate() {
	if s.Host != nil {
		s.Host.Invalidate()
	}
}

func (s *Shell) VDPShellState() vdp.ShellStateSnapshot {
	layers := 0
	if s.Env != nil && s.Env.Layers != nil {
		layers = s.Env.Layers.Len()
	}
	return vdp.ShellStateSnapshot{
		Route:         string(s.Route),
		SubRoute:      s.SubRoute,
		Theme:         s.ThemeChoice,
		SidebarOpen:   s.SidebarOpen,
		SplitPaneOpen: s.SplitPaneOpen,
		Opening:       s.OpeningVisible,
		LayerCount:    layers,
	}
}

func (s *Shell) VDPOpenPane(kind string, params json.RawMessage) error {
	var handled bool
	var hookErr error
	if kind != "" {
		handled, hookErr = s.OpenVDPPane(kind, params)
	}
	if !handled && hookErr == nil {
		switch strings.ToLower(strings.TrimSpace(kind)) {
		case "terminal", "diff", "file", "files", "git", "trajectory", "chat", "changes", "branches", "commits":
			if s.Route != RouteProjects {
				s.Navigate(string(RouteProjects))
			}
			s.SplitPaneOpen = true
			s.Bump()
		default:
			s.SplitPaneOpen = true
			s.Bump()
		}
	}
	return hookErr
}

func (s *Shell) VDPClosePane(kind string, tabID *uint64, titleContains string) error {
	handled, hookErr := s.CloseVDPPane(kind, tabID, titleContains)
	if !handled && hookErr == nil {
		s.SplitPaneOpen = false
		s.Bump()
	}
	return hookErr
}

func (s *Shell) VDPDispatchAction(raw json.RawMessage) (bool, error) {
	var act hostproto.HostAction
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &act)
	}
	if act.Type == "" {
		return false, nil
	}
	return s.DispatchVDPAction(act)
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
		ThemeDark:         s.ThemeChoice == "dark",
		LastFrameMs:       lastFrame,
		Epoch:             epoch,
		LayerCount:        layers,
		Route:             string(s.Route),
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

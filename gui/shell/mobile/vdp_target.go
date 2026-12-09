package shell

import (
	"context"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/client/vdp"
)

func (s *Shell) VDPBridge() *bridge.Bridge { return s.Store.Bridge }

func (s *Shell) VDPAppVersion() string { return s.AppVersion }

func (s *Shell) RunOnUI(_ context.Context, fn func()) error {
	s.Store.DispatchUI(fn)
	return nil
}

func (s *Shell) VDPShellState() vdp.ShellStateSnapshot {
	theme := "light"
	if s.Store.Dark.Peek() {
		theme = "dark"
	}
	layers := 0
	if s.Store.Env != nil && s.Store.Env.Layers != nil {
		layers = s.Store.Env.Layers.Len()
	}
	return vdp.ShellStateSnapshot{
		Route:      s.RouteName(),
		Theme:      theme,
		LayerCount: layers,
	}
}

func (s *Shell) SetTheme(theme string) {
	s.Store.SetDark(theme == "dark")
}

func (s *Shell) VDPQuit() {
	s.mu.RLock()
	q := s.onQuit
	s.mu.RUnlock()
	if q != nil {
		q()
	}
}

func (s *Shell) VDPUpdateStateJSON() any {
	return struct {
		Tag string `json:"_tag"`
	}{Tag: "disabled"}
}

func (s *Shell) VDPSetDioramaClock(_ *int64) {}

func (s *Shell) VDPMetricsJSON(w, h float32) any {
	var epoch uint64
	if s.Store.Bridge != nil {
		epoch = s.Store.Bridge.Epoch()
	}
	return struct {
		Width       float32 `json:"width"`
		Height      float32 `json:"height"`
		ScaleFactor float32 `json:"scaleFactor"`
		ThemeDark   bool    `json:"themeDark"`
		Epoch       uint64  `json:"epoch"`
		Route       string  `json:"route"`
	}{
		Width:       w,
		Height:      h,
		ScaleFactor: 1.0,
		ThemeDark:   s.Store.Dark.Peek(),
		Epoch:       epoch,
		Route:       s.RouteName(),
	}
}

func (s *Shell) VDPTerminalGridJSON(_ string) (any, bool) {
	return nil, false
}

func (s *Shell) SendTerminalInput(_ string, _ bool) (bool, error) {
	return false, nil
}

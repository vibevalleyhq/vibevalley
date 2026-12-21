package mobile

import (
	"vibevalley.dev/vibevalley/internal/client/vdp"
)

func (a *App) VDPAppVersion() string { return a.AppVersion }

func (a *App) VDPShellState() vdp.ShellStateSnapshot {
	theme := "light"
	if a.IsDark() {
		theme = "dark"
	}
	layers := 0
	if a.Env != nil && a.Env.Layers != nil {
		layers = a.Env.Layers.Len()
	}
	return vdp.ShellStateSnapshot{
		Route:      a.RouteName(),
		Theme:      theme,
		LayerCount: layers,
	}
}

func (a *App) VDPQuit() {
	if q := a.onQuit.Load(); q != nil && *q != nil {
		(*q)()
	}
}

func (a *App) VDPMetricsJSON(w, h float32) any {
	var epoch uint64
	if a.Bridge != nil {
		epoch = a.Bridge.Epoch()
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
		ThemeDark:   a.IsDark(),
		Epoch:       epoch,
		Route:       a.RouteName(),
	}
}

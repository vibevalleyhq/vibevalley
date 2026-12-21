package mobile

import (
	"context"

	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/client/vdp"
)

func (a *App) VDPBridge() *bridge.Bridge { return a.Store.Bridge }

func (a *App) VDPAppVersion() string { return a.AppVersion }

func (a *App) RunOnUI(_ context.Context, fn func()) error {
	a.Store.DispatchUI(fn)
	return nil
}

func (a *App) VDPShellState() vdp.ShellStateSnapshot {
	theme := "light"
	if a.Store.Dark.Peek() {
		theme = "dark"
	}
	layers := 0
	if a.Store.Env != nil && a.Store.Env.Layers != nil {
		layers = a.Store.Env.Layers.Len()
	}
	return vdp.ShellStateSnapshot{
		Route:      a.RouteName(),
		Theme:      theme,
		LayerCount: layers,
	}
}

func (a *App) SetTheme(theme string) {
	a.Store.SetDark(theme == "dark")
}

func (a *App) VDPQuit() {
	if q := a.onQuit.Load(); q != nil && *q != nil {
		(*q)()
	}
}

func (a *App) VDPUpdateStateJSON() any {
	return struct {
		Tag string `json:"_tag"`
	}{Tag: "disabled"}
}

func (a *App) VDPSetDioramaClock(_ *int64) {}

func (a *App) VDPMetricsJSON(w, h float32) any {
	var epoch uint64
	if a.Store.Bridge != nil {
		epoch = a.Store.Bridge.Epoch()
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
		ThemeDark:   a.Store.Dark.Peek(),
		Epoch:       epoch,
		Route:       a.RouteName(),
	}
}

func (a *App) VDPTerminalGridJSON(_ string) (any, bool) {
	return nil, false
}

func (a *App) SendTerminalInput(_ string, _ bool) (bool, error) {
	return false, nil
}

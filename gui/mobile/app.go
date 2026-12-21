// Package mobile implements VibeValley's pure-Go native mobile client (shell, native
// ui.Router SystemStack navigation, touch primitives, VDP target, and all 6 screens)
// for iOS, iPadOS, Android, and headless tests.
package mobile

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const (
	TabInbox = 0
	TabChat  = 1
	TabBoard = 2
	TabNotes = 3
	TabFarm  = 4
)

// Options configures a VibeValley Mobile App instance.
type Options struct {
	ConfigDir   string
	AppVersion  string
	Dark        bool
	PairURL     string
	RemoteURL   string
	RemoteToken string
	PostUI      func(func())
}

// App coordinates VibeValley Mobile's reactive slice store, native ui.Router
// SystemStack navigation, pairing credentials, VDP target, and all 6 touch screens.
type App struct {
	Store      *state.Store
	Tasks      *kitcore.TaskGroup
	Router     *myui.Router
	ConfigDir  string
	AppVersion string
	FarmStage  *rich.FarmStage

	PairingSheetOpen *myui.Signal[bool]
	PairingBusy      *myui.Signal[bool]
	PairingNotice    *myui.Signal[string]
	ServerName       *myui.Signal[string]

	PairServerURL          *myui.Signal[string]
	PairCode               *myui.Signal[string]
	PairDeviceName         *myui.Signal[string]
	DirectToken            *myui.Signal[string]
	pairedURL, pairedToken string

	SelectedChannel *myui.Signal[string]

	inbox *inboxScreen
	chat  *chatScreen
	board *boardScreen
	notes *notesScreen
	farm  *farmScreen

	issueSource  int
	mainWin      atomic.Pointer[mygo.Window]
	onQuit       atomic.Pointer[func()]
	scrollStates map[string]*myui.ScrollState

	bootOpts Options
}

// NewApp creates an initialized VibeValley Mobile App ready for headless testing or native GPU mounting.
func NewApp(opts Options) *App {
	if opts.ConfigDir == "" {
		opts.ConfigDir = device.ConfigDir()
	}
	if opts.AppVersion == "" {
		opts.AppVersion = "0.9.0"
	}
	st := state.NewStore(opts.Dark, opts.PostUI)
	defaultURL := strings.TrimSpace(opts.RemoteURL)
	router := myui.NewRouter("/inbox")
	router.SystemStack = true

	return &App{
		Store:            st,
		Tasks:            kitcore.NewTaskGroup(context.Background()),
		Router:           router,
		ConfigDir:        opts.ConfigDir,
		AppVersion:       opts.AppVersion,
		FarmStage:        rich.NewFarmStage(),
		PairingSheetOpen: myui.NewSignal(false),
		PairingBusy:      myui.NewSignal(false),
		PairingNotice:    myui.NewSignal(""),
		ServerName:       myui.NewSignal(""),
		PairServerURL:    myui.NewSignal(defaultURL),
		PairCode:         myui.NewSignal(""),
		PairDeviceName:   myui.NewSignal(device.DefaultDeviceName()),
		DirectToken:      myui.NewSignal(""),
		SelectedChannel:  myui.NewSignal(""),
		inbox:            newInboxScreen(),
		chat:             newChatScreen(),
		board:            newBoardScreen(),
		notes:            newNotesScreen(),
		farm:             newFarmScreen(),
		bootOpts:         opts,
	}
}

// ScrollState returns a persistent ScrollState scoped to this mobile App instance and key name.
// Must be called on the UI main thread.
func (a *App) ScrollState(name string) *myui.ScrollState {
	if a == nil {
		return myui.NewScrollState()
	}
	if a.scrollStates == nil {
		a.scrollStates = make(map[string]*myui.ScrollState)
	}
	if st, ok := a.scrollStates[name]; ok && st != nil {
		return st
	}
	st := myui.NewScrollState()
	a.scrollStates[name] = st
	return st
}

// BindWindow attaches the native MyGo window so background callbacks post onto win.Update.
func (a *App) BindWindow(win *mygo.Window) {
	a.mainWin.Store(win)
	if win != nil {
		a.Store.SetPostUI(func(fn func()) {
			win.Update(fn)
		})
	}
}

// SetOnQuit registers an optional callback invoked by VDPQuit.
func (a *App) SetOnQuit(fn func()) {
	if fn == nil {
		a.onQuit.Store(nil)
		return
	}
	a.onQuit.Store(&fn)
}

// Bootstrap auto-connects using explicit flags/env vars, deep links, or saved workstation credentials.
func (a *App) Bootstrap() {
	pairLink := strings.TrimSpace(a.bootOpts.PairURL)
	if pairLink == "" {
		pairLink, _ = env.VarTrimmed("VIBEVALLEY_PAIR_URL")
	}
	if pairLink != "" {
		a.HandleOpenURL(pairLink)
		return
	}

	remURL := strings.TrimSpace(a.bootOpts.RemoteURL)
	if remURL == "" {
		remURL, _ = env.VarTrimmed("VIBEVALLEY_REMOTE_URL")
	}
	remTok := strings.TrimSpace(a.bootOpts.RemoteToken)
	if remTok == "" {
		remTok, _ = env.VarTrimmed("VIBEVALLEY_REMOTE_TOKEN")
	}
	if remURL != "" && remTok != "" {
		a.ConnectWithTokenAsync(remURL, remTok, "")
		return
	}

	if saved, ok := device.LoadPairedWorkstation(a.ConfigDir); ok {
		a.PairServerURL.Set(saved.ServerURL)
		a.ServerName.Set(saved.ServerName)
		if saved.DeviceName != "" {
			a.PairDeviceName.Set(saved.DeviceName)
		}
		a.rememberPair(saved.ServerURL, saved.Token, saved.ServerName)
		a.Reconnect()
		return
	}

	a.Store.Bridge.SetStatus(bridge.ConnFailed, locales.MobilePairTitle())
}

// HandleOpenURL handles `vibevalley://pair?url=...&code=...` deep links at launch or while running.
func (a *App) HandleOpenURL(rawURL string) {
	srvURL, code, err := bridge.ParsePairURL(rawURL)
	if err != nil {
		slog.Warn("mobile rejected deep link URL", "err", err)
		a.Store.DispatchUI(func() {
			a.PairingNotice.Set(err.Error())
			a.PairingSheetOpen.Set(true)
		})
		return
	}
	slog.Info("mobile accepted pair deep link", "hasCode", code != "")
	a.Store.DispatchUI(func() {
		a.PairServerURL.Set(srvURL)
		if code != "" {
			a.PairCode.Set(code)
		}
	})
	if code != "" {
		a.RedeemPairCodeAsync(srvURL, code, a.PairDeviceName.Peek())
	}
}

// RedeemPairCodeAsync exchanges a 6-character pairing code on TaskGroup, persists credentials, and connects SSE.
func (a *App) RedeemPairCodeAsync(serverURL, code, deviceName string) {
	if a.PairingBusy.Peek() {
		return
	}
	a.PairingBusy.Set(true)
	a.PairingNotice.Set("")
	_ = a.Tasks.Go("mobile-pair-exchange", func(ctx context.Context) {
		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		res, err := bridge.ExchangePairCode(reqCtx, serverURL, code, deviceName, device.CurrentPlatform())
		if err != nil {
			slog.Warn("mobile pair code exchange failed", "server", serverURL, "err", err)
			//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
			a.Store.DispatchUI(func() {
				a.PairingBusy.Set(false)
				a.PairingNotice.Set(err.Error())
			})
			return
		}
		_ = device.SavePairedWorkstation(a.ConfigDir, device.PairedWorkstation{
			ServerURL:  strings.TrimRight(strings.TrimSpace(serverURL), "/"),
			Token:      res.Token,
			ServerName: res.ServerName,
			DeviceName: res.Device.Name,
			DeviceID:   res.Device.Id,
		})
		attachErr := a.Store.Bridge.AttachRemote(ctx, serverURL, res.Token)
		if attachErr != nil {
			slog.Warn("mobile remote slice hydrate failed", "server", serverURL, "err", attachErr)
		} else {
			slog.Info("mobile workstation paired and hydrated", "server", serverURL, "device", res.Device.Id)
		}
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		a.Store.DispatchUI(func() {
			a.PairingBusy.Set(false)
			a.rememberPair(serverURL, res.Token, res.ServerName)
			if attachErr != nil {
				a.PairingNotice.Set(attachErr.Error())
				return
			}

			a.PairingNotice.Set("")
			a.PairingSheetOpen.Set(false)
			if myui.Untrack(a.Router.Path) == "/pairing" {
				a.Router.Replace("/inbox")
			}
			device.HapticSuccess()
		})
	})
}

// ConnectWithTokenAsync attaches the Bridge directly using an existing paired device Bearer token.
func (a *App) ConnectWithTokenAsync(serverURL, token, serverName string) {
	if a.PairingBusy.Peek() {
		return
	}
	a.PairingBusy.Set(true)
	a.PairingNotice.Set("")
	deviceName := a.PairDeviceName.Peek()
	_ = a.Tasks.Go("mobile-connect-remote", func(ctx context.Context) {
		whoName := serverName
		if who, err := bridge.FetchWhoami(ctx, serverURL, token); err == nil && who.ServerName != "" {
			whoName = who.ServerName
		}
		err := a.Store.Bridge.AttachRemote(ctx, serverURL, token)
		if err == nil {
			_ = device.SavePairedWorkstation(a.ConfigDir, device.PairedWorkstation{
				ServerURL:  strings.TrimRight(strings.TrimSpace(serverURL), "/"),
				Token:      token,
				ServerName: whoName,
				DeviceName: deviceName,
			})
		}
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		a.Store.DispatchUI(func() {
			a.PairingBusy.Set(false)
			if err != nil {
				a.PairingNotice.Set(err.Error())
				return
			}
			a.rememberPair(serverURL, token, whoName)
			a.PairingSheetOpen.Set(false)
			if myui.Untrack(a.Router.Path) == "/pairing" {
				a.Router.Replace("/inbox")
			}
		})
	})
}

// Keep credentials bound to the workstation that issued them. Editing the
// pairing form must never redirect a saved token to a different server.
func (a *App) rememberPair(urlStr, token, name string) {
	a.pairedURL, a.pairedToken = urlStr, token
	a.PairServerURL.Set(urlStr)
	a.ServerName.Set(name)
	a.PairCode.Set("")
	a.DirectToken.Set("")
}

// Reconnect re-attaches using the last paired workstation credentials.
func (a *App) Reconnect() {
	if a.pairedURL != "" && a.pairedToken != "" {
		a.ConnectWithTokenAsync(a.pairedURL, a.pairedToken, a.ServerName.Peek())
	}
}

// Disconnect detaches the remote SSE session, clears persisted credentials, and routes to /pairing.
func (a *App) Disconnect() {
	a.Store.Bridge.Close()
	_ = device.ClearPairedWorkstation(a.ConfigDir)
	a.Store.Bridge.SetStatus(bridge.ConnFailed, locales.MobilePairTitle())
	a.pairedURL, a.pairedToken = "", ""
	a.ServerName.Set("")
	a.SelectedChannel.Set("")
	a.PairCode.Set("")
	a.DirectToken.Set("")
	a.PairingSheetOpen.Set(false)
	a.Router.Replace("/pairing")
}

func (a *App) needsPairing(conn bridge.ConnectionStatus) bool {
	return conn != bridge.ConnReady && (conn == bridge.ConnFailed || a.Store.Bridge.RemoteURL() == "" || a.PairingBusy.Peek())
}

type mobileViewTheme struct {
	dark      bool
	locale    protocol.Locale
	localeTag string
}

// View renders the root mobile GPU interface backed by native ui.Router (SystemStack = true).
func (a *App) View() {
	myui.DynamicOn(func() mobileViewTheme {
		_ = a.Store.Rev.Get()
		return mobileViewTheme{
			dark:      a.Store.Dark.Get(),
			locale:    a.Store.Locale.Get(),
			localeTag: locales.MobileTabInbox(),
		}
	}, func(theme mobileViewTheme) {
		a.Store.Env.SetDark(theme.dark)
		a.Store.Env.BeginFrame()
		p := a.Store.Env.Palette

		myui.Watch(func() bool {
			conn := a.Store.ConnStatus.Get()
			_ = a.PairingBusy.Get()
			return a.needsPairing(conn)
		}, func(unpaired, _ bool) {
			path := myui.Untrack(a.Router.Path)
			if unpaired && path != "/pairing" {
				a.Router.Replace("/pairing")
			} else if !unpaired && path == "/pairing" {
				a.Router.Replace("/inbox")
			}
		})

		tabSel := myui.NewSignal(tabForPathOrDefault(myui.Untrack(a.Router.Path)))
		myui.Watch(a.Router.Path, func(path, _ string) {
			if tab, ok := tabForPath(path); ok {
				tabSel.Set(tab)
			}
		})
		myui.Watch(tabSel.Get, func(tab, _ int) {
			if cur, ok := tabForPath(myui.Untrack(a.Router.Path)); ok && cur != tab {
				a.Router.Replace(tabPath(tab))
				device.HapticSelection()
			}
		})

		showChrome := myui.NewMemo(func() bool {
			return a.Router.Path() != "/pairing"
		})
		showTabs := myui.NewMemo(func() bool {
			path := a.Router.Path()
			return path != "/pairing" && !isDetailPath(path)
		})

		myui.Column().
			Label("mobile-root").
			Style(
				style.Width(style.Fill),
				style.Height(style.Fill),
				style.Background(p.Page),
			).
			Children(func() {
				if !a.Router.InSystemStack() {
					myui.Show(showChrome, func() {
						myui.Dynamic(func() {
							conn := a.Store.ConnStatus.Get()
							srvName := a.ServerName.Get()
							title := a.Router.Title()
							if title == "" {
								title = a.tabTitle(tabForPathOrDefault(a.Router.Path()))
							}
							if srvName != "" && conn == bridge.ConnReady {
								title = title + " · " + srvName
							}
							TopBar(
								title,
								func() {
									dotCol := p.WarnInk
									if conn == bridge.ConnReady {
										dotCol = p.Leaf
									} else if conn == bridge.ConnFailed {
										dotCol = p.Berry
									}
									design.StatusDot(8, dotCol)
								},
								func() {
									IconButton("settings", locales.MobileTabConnect(), false, p).
										Key("mobile-open-workstation").
										OnClick(func() {
											a.PairingSheetOpen.Update(func(v bool) bool { return !v })
										})
								},
								p,
							)
						})
					})
				}

				myui.Show(showChrome, func() {
					myui.Dynamic(func() {
						conn := a.Store.ConnStatus.Get()
						connErr := a.Store.ConnError.Get()
						bannerState := rich.ConnectionBannerConnecting
						switch conn {
						case bridge.ConnReady:
							bannerState = rich.ConnectionBannerReady
						case bridge.ConnFailed:
							bannerState = rich.ConnectionBannerFailed
						}
						rich.ConnectionBanner(bannerState, connErr, func() {
							a.PairingSheetOpen.Set(true)
						}, locales.MobileTabConnect(), p)
					})
				})

				a.Router.View(func(rt *myui.Route) {
					a.renderRoute(rt, p)
				}).Label("mobile-content")

				myui.Show(showTabs, func() {
					myui.Dynamic(func() {
						unread := a.Store.UnreadInboxCount()
						BottomTabs(tabSel, []TabSpec{
							{ID: "inbox", Label: locales.MobileTabInbox(), Icon: "inbox", Badge: unread},
							{ID: "chat", Label: locales.MobileTabChat(), Icon: "chat"},
							{ID: "board", Label: locales.MobileTabBoard(), Icon: "issues"},
							{ID: "notes", Label: locales.MobileTabNotes(), Icon: "notes"},
							{ID: "farm", Label: locales.MobileTabFarm(), Icon: "farm"},
						}, p)
					})
				})

				myui.Show(showChrome, func() {
					BottomSheet(a.PairingSheetOpen, locales.MobileTabConnect(), []float32{0.72, 0.94}, p, func() {
						a.renderPairing(p)
					})
				})
			})
	})
}

// Close stops background tasks and closes the underlying Bridge.
func (a *App) Close() {
	if a == nil {
		return
	}
	if a.Tasks != nil {
		_ = a.Tasks.Shutdown(2 * time.Second)
	}
	if a.Store != nil {
		a.Store.Close()
	}
}

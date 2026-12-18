// Package shell implements VibeValley Mobile's touch navigation shell (bottom tabs,
// pairing/connection lifecycle, deep-link handling for `vibevalley://pair`, and VDP target).
package shell

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blocks"
	farmcomp "vibevalley.dev/vibevalley/gui/components/farm"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/device"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"

	"vibevalley.dev/vibevalley/locales"
)

const (
	TabInbox = 0
	TabChat  = 1
	TabBoard = 2
	TabNotes = 3
	TabFarm  = 4
)

// Options configures a mobile client Shell instance.
type Options struct {
	ConfigDir   string
	AppVersion  string
	Dark        bool
	PairURL     string
	RemoteURL   string
	RemoteToken string
	PostUI      func(func())
}

// Shell coordinates reactive slice state, bottom-tab routing, pairing credentials,
// and background TaskGroup operations for VibeValley Mobile.
type Shell struct {
	Store      *state.Store
	Env        *design.Environment
	Tasks      *kitcore.TaskGroup
	ConfigDir  string
	AppVersion string
	FarmStage  *farmcomp.FarmStage

	ActiveTab        *myui.Signal[int]
	PairingSheetOpen *myui.Signal[bool]
	PairingBusy      *myui.Signal[bool]
	PairingNotice    *myui.Signal[string]
	ServerName       *myui.Signal[string]

	PairServerURL          *myui.Signal[string]
	PairCode               *myui.Signal[string]
	PairDeviceName         *myui.Signal[string]
	DirectToken            *myui.Signal[string]
	pairedURL, pairedToken string

	SelectedChannel  *myui.Signal[string]
	ChannelFromInbox *myui.Signal[bool]
	SelectedIssueID  *myui.Signal[string]
	IssueDetailOpen  *myui.Signal[bool]
	issueSource      int

	RenderTab     func(s *Shell, tab int)
	RenderPairing func(s *Shell)

	mu           sync.RWMutex
	mainWin      *mygo.Window
	onQuit       func()
	scrollStates map[string]*myui.ScrollState

	bootOpts Options
}

// New creates an initialized mobile Shell ready for headless testing or native GPU mounting.
func New(opts Options) *Shell {
	if opts.ConfigDir == "" {
		opts.ConfigDir = device.ConfigDir()
	}
	if opts.AppVersion == "" {
		opts.AppVersion = "0.9.0"
	}
	st := state.NewStore(opts.Dark, opts.PostUI)
	st.OnLocaleChange = core.SetLocale
	defaultURL := strings.TrimSpace(opts.RemoteURL)
	sh := &Shell{
		Store:            st,
		Env:              design.NewEnvironment(opts.Dark),
		Tasks:            kitcore.NewTaskGroup(context.Background()),
		ConfigDir:        opts.ConfigDir,
		AppVersion:       opts.AppVersion,
		FarmStage:        farmcomp.NewFarmStage(),
		ActiveTab:        myui.NewSignal(TabInbox),
		PairingSheetOpen: myui.NewSignal(false),
		PairingBusy:      myui.NewSignal(false),
		PairingNotice:    myui.NewSignal(""),
		ServerName:       myui.NewSignal(""),
		PairServerURL:    myui.NewSignal(defaultURL),
		PairCode:         myui.NewSignal(""),
		PairDeviceName:   myui.NewSignal(device.DefaultDeviceName()),
		DirectToken:      myui.NewSignal(""),
		SelectedChannel:  myui.NewSignal(""),
		ChannelFromInbox: myui.NewSignal(false),
		SelectedIssueID:  myui.NewSignal(""),
		IssueDetailOpen:  myui.NewSignal(false),
		bootOpts:         opts,
	}
	return sh
}

// ScrollState returns a persistent ScrollState scoped to this mobile Shell instance and key name.
func (s *Shell) ScrollState(name string) *myui.ScrollState {
	if s == nil {
		return myui.NewScrollState()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scrollStates == nil {
		s.scrollStates = make(map[string]*myui.ScrollState)
	}
	if st, ok := s.scrollStates[name]; ok && st != nil {
		return st
	}
	st := myui.NewScrollState()
	s.scrollStates[name] = st
	return st
}

// BindWindow attaches the native MyGo window so background callbacks post onto win.Update.
func (s *Shell) BindWindow(win *mygo.Window) {
	s.mu.Lock()
	s.mainWin = win
	s.mu.Unlock()
	if win != nil {
		s.Store.SetPostUI(func(fn func()) {
			win.Update(fn)
		})
	}
}

// Bootstrap auto-connects using explicit flags/env vars, deep links, or saved workstation credentials.
func (s *Shell) Bootstrap() {
	pairLink := strings.TrimSpace(s.bootOpts.PairURL)
	if pairLink == "" {
		pairLink, _ = env.VarTrimmed("VIBEVALLEY_PAIR_URL")
	}
	if pairLink != "" {
		s.HandleOpenURL(pairLink)
		return
	}

	remURL := strings.TrimSpace(s.bootOpts.RemoteURL)
	if remURL == "" {
		remURL, _ = env.VarTrimmed("VIBEVALLEY_REMOTE_URL")
	}
	remTok := strings.TrimSpace(s.bootOpts.RemoteToken)
	if remTok == "" {
		remTok, _ = env.VarTrimmed("VIBEVALLEY_REMOTE_TOKEN")
	}
	if remURL != "" && remTok != "" {
		s.ConnectWithTokenAsync(remURL, remTok, "")
		return
	}

	if saved, ok := device.LoadPairedWorkstation(s.ConfigDir); ok {
		s.PairServerURL.Set(saved.ServerURL)
		s.ServerName.Set(saved.ServerName)
		if saved.DeviceName != "" {
			s.PairDeviceName.Set(saved.DeviceName)
		}
		s.rememberPair(saved.ServerURL, saved.Token, saved.ServerName)
		s.Reconnect()
		return
	}

	s.Store.Bridge.SetStatus(bridge.ConnFailed, locales.MobilePairTitle())
}

// HandleOpenURL handles `vibevalley://pair?url=...&code=...` deep links at launch or while running.
func (s *Shell) HandleOpenURL(rawURL string) {
	srvURL, code, err := bridge.ParsePairURL(rawURL)
	if err != nil {
		slog.Warn("mobile rejected deep link URL", "err", err)
		s.Store.DispatchUI(func() {
			s.PairingNotice.Set(err.Error())
			s.PairingSheetOpen.Set(true)
		})
		return
	}
	slog.Info("mobile accepted pair deep link", "hasCode", code != "")
	s.Store.DispatchUI(func() {
		s.PairServerURL.Set(srvURL)
		if code != "" {
			s.PairCode.Set(code)
		}
	})
	if code != "" {
		s.RedeemPairCodeAsync(srvURL, code, s.PairDeviceName.Peek())
	}
}

// RedeemPairCodeAsync exchanges a 6-character pairing code on TaskGroup, persists credentials, and connects SSE.
func (s *Shell) RedeemPairCodeAsync(serverURL, code, deviceName string) {
	if s.PairingBusy.Peek() {
		return
	}
	s.PairingBusy.Set(true)
	s.PairingNotice.Set("")
	_ = s.Tasks.Go("mobile-pair-exchange", func(ctx context.Context) {
		reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		res, err := bridge.ExchangePairCode(reqCtx, serverURL, code, deviceName, device.CurrentPlatform())
		if err != nil {
			slog.Warn("mobile pair code exchange failed", "server", serverURL, "err", err)
			//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
			s.Store.DispatchUI(func() {
				s.PairingBusy.Set(false)
				s.PairingNotice.Set(err.Error())
			})
			return
		}
		_ = device.SavePairedWorkstation(s.ConfigDir, device.PairedWorkstation{
			ServerURL:  strings.TrimRight(strings.TrimSpace(serverURL), "/"),
			Token:      res.Token,
			ServerName: res.ServerName,
			DeviceName: res.Device.Name,
			DeviceID:   res.Device.Id,
		})
		attachErr := s.Store.Bridge.AttachRemote(ctx, serverURL, res.Token)
		if attachErr != nil {
			slog.Warn("mobile remote slice hydrate failed", "server", serverURL, "err", attachErr)
		} else {
			slog.Info("mobile workstation paired and hydrated", "server", serverURL, "device", res.Device.Id)
		}
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
			s.PairingBusy.Set(false)
			s.rememberPair(serverURL, res.Token, res.ServerName)
			if attachErr != nil {
				s.PairingNotice.Set(attachErr.Error())
				return
			}

			s.PairingNotice.Set("")
			s.PairingSheetOpen.Set(false)
			device.HapticSuccess()
		})
	})
}

// ConnectWithTokenAsync attaches the Bridge directly using an existing paired device Bearer token.
func (s *Shell) ConnectWithTokenAsync(serverURL, token, serverName string) {
	if s.PairingBusy.Peek() {
		return
	}
	s.PairingBusy.Set(true)
	s.PairingNotice.Set("")
	deviceName := s.PairDeviceName.Peek()
	_ = s.Tasks.Go("mobile-connect-remote", func(ctx context.Context) {
		whoName := serverName
		if who, err := bridge.FetchWhoami(ctx, serverURL, token); err == nil && who.ServerName != "" {
			whoName = who.ServerName
		}
		err := s.Store.Bridge.AttachRemote(ctx, serverURL, token)
		if err == nil {
			_ = device.SavePairedWorkstation(s.ConfigDir, device.PairedWorkstation{
				ServerURL:  strings.TrimRight(strings.TrimSpace(serverURL), "/"),
				Token:      token,
				ServerName: whoName,
				DeviceName: deviceName,
			})
		}
		//ward:allow off-thread-signal dispatched onto UI loop via Store.DispatchUI
		s.Store.DispatchUI(func() {
			s.PairingBusy.Set(false)
			if err != nil {
				s.PairingNotice.Set(err.Error())
				return
			}
			s.rememberPair(serverURL, token, whoName)
			s.PairingSheetOpen.Set(false)
		})
	})
}

// Keep credentials bound to the workstation that issued them. Editing the
// pairing form must never redirect a saved token to a different server.
func (s *Shell) rememberPair(url, token, name string) {
	s.pairedURL, s.pairedToken = url, token
	s.PairServerURL.Set(url)
	s.ServerName.Set(name)
	s.PairCode.Set("")
	s.DirectToken.Set("")
}

func (s *Shell) Reconnect() {
	if s.pairedURL != "" && s.pairedToken != "" {
		s.ConnectWithTokenAsync(s.pairedURL, s.pairedToken, s.ServerName.Peek())
	}
}

// Disconnect detaches the remote SSE session and clears persisted credentials.
func (s *Shell) Disconnect() {
	s.Store.Bridge.Close()
	_ = device.ClearPairedWorkstation(s.ConfigDir)
	s.Store.Bridge.SetStatus(bridge.ConnFailed, locales.MobilePairTitle())
	s.pairedURL, s.pairedToken = "", ""
	s.ServerName.Set("")
	s.SelectedChannel.Set("")
	s.ChannelFromInbox.Set(false)
	s.IssueDetailOpen.Set(false)
	s.SelectedIssueID.Set("")
	s.ActiveTab.Set(TabInbox)
	s.PairCode.Set("")
	s.DirectToken.Set("")
	s.PairingSheetOpen.Set(true)
}

// RouteName returns the canonical route slug for the active mobile tab.
func (s *Shell) RouteName() string {
	switch s.ActiveTab.Peek() {
	case TabInbox:
		return "/inbox"
	case TabChat:
		return "/channels"
	case TabBoard:
		return "/board"
	case TabNotes:
		return "/notes"
	case TabFarm:
		return "/farm"
	default:
		return "/inbox"
	}
}

// Navigate switches the active mobile tab by route slug or tab name.
func (s *Shell) Navigate(route string) {
	clean := "/" + strings.Trim(strings.ToLower(strings.TrimSpace(route)), "/")
	switch clean {
	case "/inbox":
		s.ActiveTab.Set(TabInbox)
	case "/chat", "/channels":
		s.ActiveTab.Set(TabChat)
	case "/board", "/issues":
		s.ActiveTab.Set(TabBoard)
	case "/notes":
		s.ActiveTab.Set(TabNotes)
	case "/farm":
		s.ActiveTab.Set(TabFarm)
	case "/pair", "/connect", "/settings":
		s.PairingSheetOpen.Set(true)
	}
	device.HapticSelection()
	s.Store.MarkDirty()
}

// OpenIssue selects issueID, opens the detail page, and jumps to the Board tab.
func (s *Shell) OpenIssue(issueID string) {
	if strings.TrimSpace(issueID) == "" {
		return
	}
	if !s.IssueDetailOpen.Peek() || s.ActiveTab.Peek() != TabBoard {
		s.issueSource = s.ActiveTab.Peek()
	}
	s.SelectedIssueID.Set(issueID)
	s.ActiveTab.Set(TabBoard)
	s.IssueDetailOpen.Set(true)
	device.HapticSelection()
}

// IssueBackLabel names the page restored by CloseIssue.
func (s *Shell) IssueBackLabel() string { return locales.MobileReturnTo(s.tabTitle(s.issueSource)) }

// CloseIssue restores the originating list, including the active Board lane.
func (s *Shell) CloseIssue() {
	s.IssueDetailOpen.Set(false)
	s.SelectedIssueID.Set("")
	s.ActiveTab.Set(s.issueSource)
}

// OpenChannel selects channelID and jumps to the Chat tab.
func (s *Shell) OpenChannel(channelID string) {
	if strings.TrimSpace(channelID) != "" {
		s.SelectedChannel.Set(channelID)
	}
	s.ChannelFromInbox.Set(s.ActiveTab.Peek() == TabInbox)
	s.ActiveTab.Set(TabChat)
	device.HapticSelection()
}

func (s *Shell) CloseChannel() { s.ChannelFromInbox.Set(false); s.ActiveTab.Set(TabInbox) }

// View renders the root mobile GPU interface (TopBar, active tab or pairing screen, BottomTabs, and Pairing Sheet).
func (s *Shell) View() {
	myui.Dynamic(func() {
		_ = s.Store.Locale.Get()
		dark := s.Store.Dark.Get()
		s.Env.SetDark(dark)
		s.Env.BeginFrame()
		p := s.Env.Palette

		conn := s.Store.ConnStatus.Get()
		connErr := s.Store.ConnError.Get()
		tab := s.ActiveTab.Get()
		srvName := s.ServerName.Get()

		myui.Column().
			Label("mobile-root").
			Style(
				style.Width(style.Fill),
				style.Height(style.Fill),
				style.Background(p.Page),
			).
			Children(func() {
				if conn != bridge.ConnReady && (conn == bridge.ConnFailed || s.Store.Bridge.RemoteURL() == "" || s.PairingBusy.Peek()) {
					if s.RenderPairing != nil {
						s.RenderPairing(s)
					}
					return
				}
				title := s.tabTitle(tab)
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
								s.PairingSheetOpen.Update(func(v bool) bool { return !v })
							})
					},
					p,
				)

				bannerState := blocks.ConnectionBannerConnecting
				bannerMsg := locales.MobileConnectingWorkstation()
				switch conn {
				case bridge.ConnReady:
					bannerState = blocks.ConnectionBannerReady
				case bridge.ConnFailed:
					bannerState = blocks.ConnectionBannerFailed
					if connErr != "" {
						bannerMsg = connErr
					}
				}
				blocks.ConnectionBanner(bannerState, bannerMsg, func() {
					s.PairingSheetOpen.Set(true)
				}, locales.MobileTabConnect(), p)

				myui.Column().
					Label("mobile-content").
					Style(style.Grow(1), style.Width(style.Fill), style.MinHeight(0)).
					Children(func() {
						if s.RenderTab != nil {
							s.RenderTab(s, tab)
						}
					})

				myui.Dynamic(func() {
					unread := s.Store.UnreadInboxCount()
					BottomTabs(s.ActiveTab, []TabSpec{
						{ID: "inbox", Label: locales.MobileTabInbox(), Icon: "inbox", Badge: unread},
						{ID: "chat", Label: locales.MobileTabChat(), Icon: "chat"},
						{ID: "board", Label: locales.MobileTabBoard(), Icon: "issues"},
						{ID: "notes", Label: locales.MobileTabNotes(), Icon: "notes"},
						{ID: "farm", Label: locales.MobileTabFarm(), Icon: "farm"},
					}, p)
				})

				if s.RenderPairing != nil {
					BottomSheet(s.PairingSheetOpen, locales.MobileTabConnect(), []float32{0.72, 0.94}, p, func() {
						s.RenderPairing(s)
					})
				}
			})
	})
}

func (s *Shell) tabTitle(tab int) string {
	switch tab {
	case TabInbox:
		return locales.MobileTabInbox()
	case TabChat:
		return locales.MobileTabChat()
	case TabBoard:
		return locales.MobileTabBoard()
	case TabNotes:
		return locales.MobileTabNotes()
	case TabFarm:
		return locales.MobileTabFarm()
	default:
		return "VibeValley"
	}
}

// Close stops background tasks and closes the underlying Bridge.
func (s *Shell) Close() {
	if s.Tasks != nil {
		_ = s.Tasks.Shutdown(2 * time.Second)
	}
	if s.Store != nil {
		s.Store.Close()
	}
}

var _ = protocol.SliceKindInbox

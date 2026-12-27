package desktop

import (
	"context"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/island"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Only transient UI state lives here. A successful RPC never substitutes for
// the inbox projection. Requiring a new slice prevents stale reset confirmations.
type computerPanel struct {
	feedback      island.ComputerFeedback
	minSeq        int64
	minUpdatedAt  int64
	awaitingSlice bool
	details       bool
	confirm       bool
	confirmSeq    int64
}

func (panel computerPanel) busy() bool {
	return panel.feedback == island.ComputerStopping || panel.feedback == island.ComputerResetting || panel.feedback == island.ComputerChecking
}

func (panel computerPanel) presentation(inbox *protocol.InboxSlice, connected bool) island.ComputerFeedback {
	if !connected && !panel.busy() && panel.feedback != island.ComputerStopUnknown && (inbox.ComputerTakeover != nil || panel.feedback != island.ComputerIdle) {
		return island.ComputerStateUnknown
	}
	return panel.feedback
}

// Called by both island and window refreshes. Wire data may arrive before
// the RPC callback, after a timeout, or with a reconnect.
func (s *Shell) computerSnapshot() (*protocol.InboxSlice, computerPanel, bool) {
	connected := false
	if s.Bridge != nil {
		status, _ := s.Bridge.Status()
		connected = status == bridge.ConnReady
	}
	var inbox *protocol.InboxSlice
	var snap computerPanel
	s.WithLock(func() {
		var inboxVal protocol.InboxSlice
		if s.Store != nil && s.Store.Inbox != nil {
			inboxVal = s.Store.Inbox.Peek()
		}
		inbox = &inboxVal
		panel := &s.computer
		stopped := inbox.ComputerTakeover != nil && inbox.ComputerTakeover.Tripped
		staleReset := panel.awaitingSlice && stopped && panel.minUpdatedAt > 0 && inbox.ComputerTakeover.UpdatedAt <= panel.minUpdatedAt
		if !panel.busy() && connected && inbox.Seq >= panel.minSeq && !staleReset && (panel.awaitingSlice || stopped) {
			panel.feedback = island.ComputerIdle
			panel.awaitingSlice = false
			panel.minUpdatedAt = 0
		}
		if !connected || !stopped || panel.confirmSeq != inbox.Seq {
			panel.confirm = false
		}
		if panel.feedback == island.ComputerIdle && inbox.ComputerTakeover == nil {
			panel.details = false
		}
		snap = *panel
	})
	return inbox, snap, connected
}

func (s *Shell) showComputerDetails(confirm bool) {
	inbox, panel, connected := s.computerSnapshot()
	s.WithLock(func() {
		s.computer.details = true
		s.computer.confirm = confirm && connected && panel.feedback == island.ComputerIdle && inbox.ComputerTakeover != nil && inbox.ComputerTakeover.Tripped
		s.computer.confirmSeq = inbox.Seq
	})
	s.BumpChrome()
}

func (s *Shell) closeComputerDetails() bool {
	open := false
	s.WithLock(func() {
		open = s.computer.details
		s.computer.details, s.computer.confirm = false, false
	})
	if open {
		s.BumpChrome()
	}
	return open
}

func (s *Shell) requestComputerAction(action string) {
	inbox, panel, connected := s.computerSnapshot()
	if panel.busy() {
		return
	}
	pending := island.ComputerStopping
	switch action {
	case "trip":
		if connected && inbox.ComputerTakeover != nil && inbox.ComputerTakeover.Tripped && panel.feedback == island.ComputerIdle {
			return
		}
	case "reset":
		if !panel.confirm || !connected || panel.feedback != island.ComputerIdle {
			return
		}
		pending = island.ComputerResetting
	case "status":
		pending = island.ComputerChecking
	default:
		return
	}
	s.WithLock(func() {
		s.computer = computerPanel{feedback: pending, minSeq: inbox.Seq + 1}
	})
	s.BumpChrome()
	s.SyncIsland()
	s.RunAsync("desktop-input-"+action, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, 3*time.Second)
		result, err := s.Bridge.Call(ctx, protocol.OpComputerKillSwitch, protocol.ComputerKillSwitchInput{Action: action})
		cancel()
		s.UpdateOnMain(func() {
			valid := err == nil && result.UpdatedAt > 0
			if action == "trip" {
				valid = valid && result.Tripped
			}
			if action == "reset" {
				valid = valid && !result.Tripped
			}
			s.WithLock(func() {
				s.computer.feedback = island.ComputerStateUnknown
				if action == "trip" {
					s.computer.feedback = island.ComputerStopUnknown
				}
				// A new inbox update can still predate the request on the server.
				if valid {
					s.computer.minUpdatedAt = max(s.computer.minUpdatedAt, result.UpdatedAt)
				}
				s.computer.awaitingSlice = valid && !result.Tripped
			})
			now, current, online := s.computerSnapshot()
			s.BumpChrome()
			s.SyncIsland()
			if valid && online && current.feedback == island.ComputerIdle && now.ComputerTakeover == nil {
				if action == "reset" {
					s.NotifyInfo(locales.ComputerControlCleared(), "")
				} else if action == "status" {
					s.NotifyInfo(locales.ComputerControlInactive(), "")
				}
			}
		})
	})
}

func (s *Shell) renderComputerControl(p design.Palette) {
	myui.Dynamic(func() {
		_ = s.ChromeRev.Get()
		if s.Store.Inbox != nil {
			_ = s.Store.Inbox.Get()
		}
		_ = s.Store.ConnStatus.Get()
		inbox, panel, connected := s.computerSnapshot()
		feedback := panel.presentation(inbox, connected)
		row := island.ComputerControl(inbox, feedback, i18n.Locale())
		if row.Issue == "" {
			return
		}
		check := feedback == island.ComputerStopUnknown || feedback == island.ComputerStateUnknown
		myui.Column().Style(style.NoShrink(true), style.Width(style.Percent(100)), style.Padding(7, 14), style.Gap(5), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
				myui.ButtonBase().Label(locales.ComputerControlDetails()).Style(
					style.Grow(1), style.MinWidth(0), style.Gap(2), style.Direction(style.Vertical), style.Justify(style.Center),
					style.Padding(4), style.Radius(5), style.Hover(style.Background(p.Hover)), style.FocusVisible(style.Background(p.Hover)),
				).OnClick(func() {
					if panel.details {
						s.closeComputerDetails()
					} else {
						s.showComputerDetails(false)
					}
				}).Children(func() {
					design.Text(row.Title, design.RoleHeading, p)
					desc := row.ActivityDetail
					if row.Issue == island.ComputerResume {
						desc += " · " + locales.ComputerControlExplanation()
					}
					design.Text(desc, design.RoleMuted, p)
				})
				if check {
					design.ActionButton(locales.ComputerControlCheck(), design.ButtonSecondary, p).OnClick(func() { s.requestComputerAction("status") })
				}
				if row.CtaLabel != nil {
					if row.Issue == island.ComputerStop {
						design.ActionButton(*row.CtaLabel, design.ButtonDanger, p).OnClick(func() { s.requestComputerAction("trip") })
					} else if !panel.confirm {
						design.ActionButton(*row.CtaLabel, design.ButtonSecondary, p).OnClick(func() { s.showComputerDetails(true) })
					}
				}
			})
			if panel.confirm {
				design.Text(locales.ComputerControlConfirmHint(), design.RoleBody, p)
				myui.Row().Style(style.Gap(8), style.Justify(style.End)).Children(func() {
					design.ActionButton(locales.CommonCancel(), design.ButtonSecondary, p).OnClick(func() { s.closeComputerDetails() })
					design.ActionButton(locales.ComputerControlConfirm(), design.ButtonPrimary, p).OnClick(func() { s.requestComputerAction("reset") })
				})
			} else if panel.details {
				design.Text(locales.ComputerControlDescription(), design.RoleBody, p)
			}
		})
	})
}

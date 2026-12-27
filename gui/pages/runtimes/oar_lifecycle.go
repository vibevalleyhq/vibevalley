package runtimes

import (
	"context"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type runtimeOarLifecycle struct {
	busyAction  string // "" | "install" | "upgrade" | "login" | "logout"
	message     string
	isError     bool
	pendingAuth bool
	loginURL    string
	deviceCode  string
	needsCode   bool
}

func oarAuthCodeSignalForRuntime(st *Page, rtID string) *myui.Signal[string] {
	if st.oarAuthCodeSigs == nil {
		st.oarAuthCodeSigs = make(map[string]*myui.Signal[string])
	}
	if sig, ok := st.oarAuthCodeSigs[rtID]; ok && sig != nil {
		return sig
	}
	sig := myui.NewSignal("")
	st.oarAuthCodeSigs[rtID] = sig
	return sig
}

func snapshotOarLifecycle(st *Page, rtID string) runtimeOarLifecycle {
	return st.oarLifecycle[rtID]
}

func updateOarLifecycle(st *Page, rtID string, fn func(*runtimeOarLifecycle)) {
	if st.oarLifecycle == nil {
		st.oarLifecycle = make(map[string]runtimeOarLifecycle)
	}
	cur := st.oarLifecycle[rtID]
	fn(&cur)
	st.oarLifecycle[rtID] = cur
}

func stopOarLoginPoll(st *Page, rtID string) {
	if cancel, ok := st.oarLoginCancels[rtID]; ok {
		if cancel != nil {
			cancel()
		}
		delete(st.oarLoginCancels, rtID)
	}
}

func applyRuntimeUpdate(st *Page, updated *protocol.RuntimeInfo) {
	if updated == nil || strings.TrimSpace(updated.Id) == "" {
		return
	}
	replaced := false
	for i := range st.runtimes {
		if strings.EqualFold(st.runtimes[i].Id, updated.Id) {
			st.runtimes[i] = *updated
			replaced = true
			break
		}
	}
	if !replaced {
		st.runtimes = append(st.runtimes, *updated)
	}
}

func runOarInstallAsync(s *state.App, st *Page, rtID string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(rtID) == "" {
		return
	}
	updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
		l.busyAction = "install"
		l.message = locales.RuntimesRunningVendorInstaller()
		l.isError = false
	})
	st.bump(s)

	s.CallOp("runtimes-install-"+rtID, 3*time.Minute, protocol.OpRuntimeInstall, protocol.RuntimeLifecycleInput{Id: rtID}, func(res protocol.RuntimeInstallResult, err error) {
		if err != nil {
			updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
				l.busyAction = ""
				l.message = err.Error()
				l.isError = true
			})
			st.bump(s)
			return
		}
		applyRuntimeUpdate(st, res.Runtime)
		updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
			l.busyAction = ""
			switch res.Kind {
			case "installed":
				l.message = locales.RuntimesInstalledAndReady()
				l.isError = false
			case "already_installed":
				l.message = locales.RuntimesAlreadyInstalled()
				l.isError = false
			default:
				msg := strings.TrimSpace(res.Detail)
				if msg == "" {
					msg = strings.TrimSpace(res.Output)
				}
				if msg == "" {
					msg = locales.RuntimesInstallFailed() + res.Kind
				}
				l.message = msg
				l.isError = true
			}
		})
		st.bump(s)
	})
}

func runOarUpgradeAsync(s *state.App, st *Page, rtID string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(rtID) == "" {
		return
	}
	updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
		l.busyAction = "upgrade"
		l.message = locales.RuntimesUpgradingRuntimeCLI()
		l.isError = false
	})
	st.bump(s)

	s.CallOp("runtimes-upgrade-"+rtID, 3*time.Minute, protocol.OpRuntimeUpgrade, protocol.RuntimeLifecycleInput{Id: rtID}, func(res protocol.RuntimeUpgradeResult, err error) {
		if err != nil {
			updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
				l.busyAction = ""
				l.message = err.Error()
				l.isError = true
			})
			st.bump(s)
			return
		}
		applyRuntimeUpdate(st, res.Runtime)
		updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
			l.busyAction = ""
			switch res.Kind {
			case "upgraded":
				ver := strings.TrimSpace(res.To)
				if ver == "" {
					ver = strings.TrimSpace(res.Version)
				}
				if ver != "" {
					l.message = locales.RuntimesUpgradedTo() + ver
				} else {
					l.message = locales.RuntimesUpgradeComplete()
				}
				l.isError = false
			case "current", "unchanged":
				l.message = locales.RuntimesAlreadyUpToDate()
				l.isError = false
			default:
				msg := strings.TrimSpace(res.Detail)
				if msg == "" {
					msg = locales.RuntimesUpgradeFailed() + res.Kind
				}
				l.message = msg
				l.isError = true
			}
		})
		st.bump(s)
	})
}

func startOarLoginAsync(s *state.App, st *Page, rtID string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(rtID) == "" {
		return
	}
	updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
		l.busyAction = "login"
		l.message = locales.RuntimesStartingSignInFlow()
		l.isError = false
	})
	st.bump(s)

	openBrowser := true
	req := protocol.RuntimeAuthLoginInput{Id: rtID, Action: "start", OpenBrowser: &openBrowser}
	s.CallOp("runtimes-login-start-"+rtID, 15*time.Second, protocol.OpRuntimeAuthLogin, req, func(res protocol.RuntimeAuthLoginResult, err error) {
		applyOarLoginResult(s, st, rtID, res, err)
		if err == nil && res.Kind == "pending" && s.IsLiveUI() {
			pollOarLoginUntilSettled(s, st, rtID)
		}
	})
}

func submitOarLoginCodeAsync(s *state.App, st *Page, rtID, code string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(code) == "" {
		return
	}
	updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
		l.busyAction = "login"
		l.message = locales.RuntimesSubmittingAuthorizationCode()
		l.isError = false
	})
	st.bump(s)

	req := protocol.RuntimeAuthLoginInput{Id: rtID, Action: "submit_code", Code: strings.TrimSpace(code)}
	s.CallOp("runtimes-login-code-"+rtID, 20*time.Second, protocol.OpRuntimeAuthLogin, req, func(res protocol.RuntimeAuthLoginResult, err error) {
		if sig := oarAuthCodeSignalForRuntime(st, rtID); sig != nil && err == nil {
			sig.Set("")
		}
		applyOarLoginResult(s, st, rtID, res, err)
	})
}

func cancelOarLoginAsync(s *state.App, st *Page, rtID string) {
	if s == nil || s.Bridge == nil {
		return
	}
	stopOarLoginPoll(st, rtID)
	req := protocol.RuntimeAuthLoginInput{Id: rtID, Action: "cancel"}
	s.CallOp("runtimes-login-cancel-"+rtID, 10*time.Second, protocol.OpRuntimeAuthLogin, req, func(_ protocol.RuntimeAuthLoginResult, _ error) {
		updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
			l.busyAction = ""
			l.pendingAuth = false
			l.loginURL = ""
			l.deviceCode = ""
			l.needsCode = false
			l.message = locales.RuntimesSignInCancelled()
			l.isError = false
		})
		st.bump(s)
	})
}

func runOarLogoutAsync(s *state.App, st *Page, rtID string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(rtID) == "" {
		return
	}
	stopOarLoginPoll(st, rtID)
	updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
		l.busyAction = "logout"
		l.message = locales.RuntimesSigningOut()
		l.isError = false
	})
	st.bump(s)

	s.CallOp("runtimes-logout-"+rtID, 20*time.Second, protocol.OpRuntimeAuthLogout, protocol.RuntimeLifecycleInput{Id: rtID}, func(res protocol.RuntimeAuthLogoutResult, err error) {
		if err != nil {
			updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
				l.busyAction = ""
				l.message = err.Error()
				l.isError = true
			})
			st.bump(s)
			return
		}
		applyRuntimeUpdate(st, res.Runtime)
		updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
			l.busyAction = ""
			l.pendingAuth = false
			l.loginURL = ""
			l.deviceCode = ""
			l.needsCode = false
			if res.Kind == "logged_out" {
				l.message = locales.RuntimesSignedOut()
				l.isError = false
			} else {
				msg := strings.TrimSpace(res.Detail)
				if msg == "" {
					msg = locales.RuntimesSignOutFailed() + res.Kind
				}
				l.message = msg
				l.isError = true
			}
		})
		st.bump(s)
	})
}

func applyOarLoginResult(s *state.App, st *Page, rtID string, res protocol.RuntimeAuthLoginResult, err error) {
	if err != nil {
		stopOarLoginPoll(st, rtID)
		updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
			l.busyAction = ""
			l.pendingAuth = false
			l.message = err.Error()
			l.isError = true
		})
		st.bump(s)
		return
	}
	applyRuntimeUpdate(st, res.Runtime)
	if res.Kind != "pending" {
		stopOarLoginPoll(st, rtID)
	}
	updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
		l.busyAction = ""
		switch res.Kind {
		case "pending":
			l.pendingAuth = true
			if res.LoginURL != "" {
				l.loginURL = res.LoginURL
			}
			if res.DeviceCode != "" {
				l.deviceCode = res.DeviceCode
			}
			l.needsCode = res.NeedsCode
			l.message = locales.RuntimesFinishSignInInYour()
			l.isError = false
		case "logged_in":
			l.pendingAuth = false
			l.loginURL = ""
			l.deviceCode = ""
			l.needsCode = false
			l.message = locales.RuntimesSignedIn()
			l.isError = false
		case "cancelled":
			l.pendingAuth = false
			l.loginURL = ""
			l.deviceCode = ""
			l.needsCode = false
			l.message = locales.RuntimesSignInCancelled()
			l.isError = false
		default:
			l.pendingAuth = false
			msg := strings.TrimSpace(res.Detail)
			if msg == "" {
				msg = locales.RuntimesSignInFailed() + res.Kind
			}
			l.message = msg
			l.isError = true
		}
	})
	st.bump(s)
}

func pollOarLoginUntilSettled(s *state.App, st *Page, rtID string) {
	if s == nil || s.Bridge == nil {
		return
	}
	stopOarLoginPoll(st, rtID)
	if st.oarLoginCancels == nil {
		st.oarLoginCancels = make(map[string]context.CancelFunc)
	}
	pollCtx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	st.oarLoginCancels[rtID] = cancel

	s.Tasks().Go("runtime-login-poll-"+rtID, func(parentCtx context.Context) {
		defer cancel()
		ticker := time.NewTicker(1500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-parentCtx.Done():
				return
			case <-pollCtx.Done():
				return
			case <-ticker.C:
			}
			ctx, reqCancel := context.WithTimeout(pollCtx, 5*time.Second)
			res, err := s.Bridge.Call(ctx, protocol.OpRuntimeAuthLogin, protocol.RuntimeAuthLoginInput{ //cse:allow sync-ui-rpc executed on background TaskGroup polling goroutine
				Id:     rtID,
				Action: "status",
			})
			reqCancel()
			if err != nil {
				continue
			}
			if res.Kind != "pending" {
				s.UpdateOnMain(func() {
					applyOarLoginResult(s, st, rtID, res, nil)
					if res.Kind == "logged_in" {
						refreshSingleRuntime(s, st, rtID)
					}
				})
				return
			}
			if res.LoginURL != "" || res.DeviceCode != "" || res.NeedsCode {
				s.UpdateOnMain(func() {
					applyOarLoginResult(s, st, rtID, res, nil)
				})
			}
		}
	})
}

package runtimes

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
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
	st.mu.Lock()
	defer st.mu.Unlock()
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
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.oarLifecycle[rtID]
}

func updateOarLifecycle(st *Page, rtID string, fn func(*runtimeOarLifecycle)) {
	st.mu.Lock()
	if st.oarLifecycle == nil {
		st.oarLifecycle = make(map[string]runtimeOarLifecycle)
	}
	cur := st.oarLifecycle[rtID]
	fn(&cur)
	st.oarLifecycle[rtID] = cur
	st.mu.Unlock()
}

func applyRuntimeUpdate(s *shell.Shell, st *Page, updated *protocol.RuntimeInfo) {
	if updated == nil || strings.TrimSpace(updated.Id) == "" {
		return
	}
	st.mu.Lock()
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
	st.mu.Unlock()
	if s != nil && s.Store != nil && s.Store.Catalog != nil {
		s.Store.Catalog.UpsertRuntime(*updated)
	}
}

func runOarInstallAsync(s *shell.Shell, st *Page, rtID string, zh bool) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(rtID) == "" {
		return
	}
	updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
		l.busyAction = "install"
		l.message = design.PickLocale(zh, "正在执行官方安装…", "Running vendor installer…")
		l.isError = false
	})
	s.MarkDirty()

	shell.RequestServer(s, "runtime-install-"+rtID, 3*time.Minute, protocol.EndpointRuntimeInstall, protocol.RuntimeLifecycleInput{Id: rtID}, func(res protocol.RuntimeInstallResult, err error) {
		if err != nil {
			updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
				l.busyAction = ""
				l.message = err.Error()
				l.isError = true
			})
			s.MarkDirty()
			return
		}
		applyRuntimeUpdate(s, st, res.Runtime)
		updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
			l.busyAction = ""
			switch res.Kind {
			case "installed":
				l.message = design.PickLocale(zh, "安装完成并已就绪", "Installed and ready")
				l.isError = false
			case "already_installed":
				l.message = design.PickLocale(zh, "已安装，无需重复安装", "Already installed")
				l.isError = false
			default:
				msg := strings.TrimSpace(res.Detail)
				if msg == "" {
					msg = strings.TrimSpace(res.Output)
				}
				if msg == "" {
					msg = design.PickLocale(zh, "安装失败: ", "Install failed: ") + res.Kind
				}
				l.message = msg
				l.isError = true
			}
		})
		s.MarkDirty()
	})
}

func lastOutputLine(output string) string {
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	for _, rawLine := range slices.Backward(lines) {
		if line := strings.TrimSpace(rawLine); line != "" {
			return line
		}
	}
	return ""
}

func runUpgradeAllInstalledAsync(s *shell.Shell, st *Page, list []protocol.RuntimeInfo, zh bool) {
	if s == nil || s.Bridge == nil {
		return
	}
	started := 0
	for _, rt := range list {
		sum := computeRuntimeLifecycleSummary(rt)
		if !sum.installed || sum.upgradeCmd == "" {
			continue
		}
		if snapshotOarLifecycle(st, rt.Id).busyAction != "" {
			continue
		}
		runOarUpgradeAsync(s, st, rt.Id, zh)
		started++
	}
	if started == 0 {
		s.NotifyInfo(
			design.PickLocale(zh, "暂无可更新运行时", "No upgradable runtimes"),
			design.PickLocale(zh, "已安装的外部 CLI 运行时均未在可更新状态或正在升级中。", "No installed CLI runtimes can be upgraded right now."),
		)
	}
}

func anyRuntimeUpgrading(st *Page, list []protocol.RuntimeInfo) bool {
	for _, rt := range list {
		if snapshotOarLifecycle(st, rt.Id).busyAction == "upgrade" {
			return true
		}
	}
	return false
}

func hasUpgradableRuntime(list []protocol.RuntimeInfo) bool {
	for _, rt := range list {
		sum := computeRuntimeLifecycleSummary(rt)
		if sum.installed && sum.upgradeCmd != "" {
			return true
		}
	}
	return false
}

func runOarUpgradeAsync(s *shell.Shell, st *Page, rtID string, zh bool) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(rtID) == "" {
		return
	}
	if snapshotOarLifecycle(st, rtID).busyAction != "" {
		return
	}
	updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
		l.busyAction = "upgrade"
		l.message = design.PickLocale(zh, "正在升级 CLI…", "Upgrading runtime CLI…")
		l.isError = false
	})
	s.MarkDirty()

	shell.RequestServer(s, "runtime-upgrade-"+rtID, 3*time.Minute, protocol.EndpointRuntimeUpgrade, protocol.RuntimeLifecycleInput{Id: rtID}, func(res protocol.RuntimeUpgradeResult, err error) {
		if err != nil {
			updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
				l.busyAction = ""
				l.message = err.Error()
				l.isError = true
			})
			s.NotifyError(design.PickLocale(zh, "运行时升级失败", "Runtime upgrade failed"), errors.New(rtID+": "+err.Error()))
			s.MarkDirty()
			return
		}
		applyRuntimeUpdate(s, st, res.Runtime)
		var notifyMsg string
		var notifyErr bool
		updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
			l.busyAction = ""
			switch res.Kind {
			case "upgraded":
				ver := strings.TrimSpace(res.To)
				if ver == "" {
					ver = strings.TrimSpace(res.Version)
				}
				if ver != "" {
					l.message = design.PickLocale(zh, "已升级至 ", "Upgraded to ") + ver
				} else {
					l.message = design.PickLocale(zh, "升级完成", "Upgrade complete")
				}
				l.isError = false
			case "current", "unchanged":
				l.message = design.PickLocale(zh, "已是最新版本", "Already up to date")
				l.isError = false
			default:
				msg := strings.TrimSpace(res.Detail)
				if msg == "" {
					msg = lastOutputLine(res.Output)
				}
				if msg == "" {
					msg = design.PickLocale(zh, "升级失败: ", "Upgrade failed: ") + res.Kind
				}
				l.message = msg
				l.isError = true
			}
			notifyMsg = l.message
			notifyErr = l.isError
		})
		if notifyErr {
			s.NotifyError(design.PickLocale(zh, "运行时升级失败", "Runtime upgrade failed"), errors.New(rtID+": "+notifyMsg))
		} else if notifyMsg != "" {
			s.NotifyInfo(rtID, notifyMsg)
		}
		s.MarkDirty()
	})
}

func startOarLoginAsync(s *shell.Shell, st *Page, rtID string, zh bool) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(rtID) == "" {
		return
	}
	updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
		l.busyAction = "login"
		l.message = design.PickLocale(zh, "正在拉起登录流程…", "Starting sign-in flow…")
		l.isError = false
	})
	s.MarkDirty()

	openBrowser := true
	req := protocol.RuntimeAuthLoginInput{Id: rtID, Action: "start", OpenBrowser: &openBrowser}
	shell.RequestServer(s, "runtime-login-start-"+rtID, 15*time.Second, protocol.EndpointRuntimeAuthLogin, req, func(res protocol.RuntimeAuthLoginResult, err error) {
		applyOarLoginResult(s, st, rtID, res, err, zh)
		if err == nil && res.Kind == "pending" && platform.IsAppRunning() {
			pollOarLoginUntilSettled(s, st, rtID, zh)
		}
	})
}

func submitOarLoginCodeAsync(s *shell.Shell, st *Page, rtID, code string, zh bool) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(code) == "" {
		return
	}
	updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
		l.busyAction = "login"
		l.message = design.PickLocale(zh, "正在提交授权码…", "Submitting authorization code…")
		l.isError = false
	})
	s.MarkDirty()

	req := protocol.RuntimeAuthLoginInput{Id: rtID, Action: "submit_code", Code: strings.TrimSpace(code)}
	shell.RequestServer(s, "runtime-login-code-"+rtID, 20*time.Second, protocol.EndpointRuntimeAuthLogin, req, func(res protocol.RuntimeAuthLoginResult, err error) {
		if sig := oarAuthCodeSignalForRuntime(st, rtID); sig != nil && err == nil {
			sig.Set("")
		}
		applyOarLoginResult(s, st, rtID, res, err, zh)
	})
}

func cancelOarLoginAsync(s *shell.Shell, st *Page, rtID string, zh bool) {
	if s == nil || s.Bridge == nil {
		return
	}
	req := protocol.RuntimeAuthLoginInput{Id: rtID, Action: "cancel"}
	shell.RequestServer(s, "runtime-login-cancel-"+rtID, 10*time.Second, protocol.EndpointRuntimeAuthLogin, req, func(_ protocol.RuntimeAuthLoginResult, _ error) {
		updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
			l.busyAction = ""
			l.pendingAuth = false
			l.loginURL = ""
			l.deviceCode = ""
			l.needsCode = false
			l.message = design.PickLocale(zh, "已取消登录", "Sign-in cancelled")
			l.isError = false
		})
		s.MarkDirty()
	})
}

func runOarLogoutAsync(s *shell.Shell, st *Page, rtID string, zh bool) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(rtID) == "" {
		return
	}
	updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
		l.busyAction = "logout"
		l.message = design.PickLocale(zh, "正在退出登录…", "Signing out…")
		l.isError = false
	})
	s.MarkDirty()

	shell.RequestServer(s, "runtime-logout-"+rtID, 20*time.Second, protocol.EndpointRuntimeAuthLogout, protocol.RuntimeLifecycleInput{Id: rtID}, func(res protocol.RuntimeAuthLogoutResult, err error) {
		if err != nil {
			updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
				l.busyAction = ""
				l.message = err.Error()
				l.isError = true
			})
			s.MarkDirty()
			return
		}
		applyRuntimeUpdate(s, st, res.Runtime)
		updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
			l.busyAction = ""
			l.pendingAuth = false
			l.loginURL = ""
			l.deviceCode = ""
			l.needsCode = false
			if res.Kind == "logged_out" {
				l.message = design.PickLocale(zh, "已退出登录", "Signed out")
				l.isError = false
			} else {
				msg := strings.TrimSpace(res.Detail)
				if msg == "" {
					msg = design.PickLocale(zh, "退出失败: ", "Sign-out failed: ") + res.Kind
				}
				l.message = msg
				l.isError = true
			}
		})
		s.MarkDirty()
	})
}

func applyOarLoginResult(s *shell.Shell, st *Page, rtID string, res protocol.RuntimeAuthLoginResult, err error, zh bool) {
	if err != nil {
		updateOarLifecycle(st, rtID, func(l *runtimeOarLifecycle) {
			l.busyAction = ""
			l.pendingAuth = false
			l.message = err.Error()
			l.isError = true
		})
		s.MarkDirty()
		return
	}
	applyRuntimeUpdate(s, st, res.Runtime)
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
			l.message = design.PickLocale(zh, "请在浏览器完成授权登录", "Finish sign-in in your browser")
			l.isError = false
		case "logged_in":
			l.pendingAuth = false
			l.loginURL = ""
			l.deviceCode = ""
			l.needsCode = false
			l.message = design.PickLocale(zh, "登录成功", "Signed in")
			l.isError = false
		case "cancelled":
			l.pendingAuth = false
			l.loginURL = ""
			l.deviceCode = ""
			l.needsCode = false
			l.message = design.PickLocale(zh, "已取消登录", "Sign-in cancelled")
			l.isError = false
		default:
			l.pendingAuth = false
			msg := strings.TrimSpace(res.Detail)
			if msg == "" {
				msg = design.PickLocale(zh, "登录未完成: ", "Sign-in failed: ") + res.Kind
			}
			l.message = msg
			l.isError = true
		}
	})
	s.MarkDirty()
}

func pollOarLoginUntilSettled(s *shell.Shell, st *Page, rtID string, zh bool) {
	s.RunBackground("runtime-login-poll-"+rtID, func(parentCtx context.Context) {
		ticker := time.NewTicker(1500 * time.Millisecond)
		defer ticker.Stop()
		deadline := time.Now().Add(3 * time.Minute)
		for time.Now().Before(deadline) {
			select {
			case <-parentCtx.Done():
				return
			case <-ticker.C:
			}
			if !snapshotOarLifecycle(st, rtID).pendingAuth {
				return
			}
			ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
			res, err := shell.CallServer[protocol.RuntimeAuthLoginResult](ctx, s, protocol.EndpointRuntimeAuthLogin, protocol.RuntimeAuthLoginInput{
				Id:     rtID,
				Action: "status",
			})
			cancel()
			if err != nil {
				continue
			}
			if res.Kind != "pending" {
				s.UpdateOnMain(func() {
					applyOarLoginResult(s, st, rtID, res, nil, zh)
					if res.Kind == "logged_in" {
						refreshSingleRuntime(s, st, rtID)
					}
				})
				return
			}
			if res.LoginURL != "" || res.DeviceCode != "" || res.NeedsCode {
				s.UpdateOnMain(func() {
					applyOarLoginResult(s, st, rtID, res, nil, zh)
				})
			}
		}
	})
}

package agent

import (
	"context"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func (a *Service) resolveRuntimeLifecycleContext(id string) (normID string, rt RuntimePort, settings protocol.RuntimeSettings) {
	normID = NormalizeRuntimeAlias(id)
	a.mu.Lock()
	rt = a.runtime
	settings = a.runtimeSettingsForLocked(normID)
	a.mu.Unlock()
	return normID, rt, settings
}

func (a *Service) refreshProbeAfterLifecycle(ctx context.Context, normID string, rt RuntimePort, settings protocol.RuntimeSettings) *protocol.RuntimeInfo {
	if rt != nil {
		_, _ = rt.ProbeRuntime(ctx, normID, settings, true)
	}
	a.bumpDomain(protocol.StampRuntimes)
	a.notifySlices(ctx, protocol.SliceMaskSessions)
	info := a.runtimeInfoFor(normID, settings, rt)
	return &info
}

// RuntimeInstall invokes OAR's official vendor installer for id and refreshes its runtime info.
func (a *Service) RuntimeInstall(ctx context.Context, id string) (protocol.RuntimeInstallResult, *protocol.ApiError) {
	if strings.TrimSpace(id) == "" {
		return protocol.RuntimeInstallResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "runtime id is required")
	}
	normID, rt, settings := a.resolveRuntimeLifecycleContext(id)
	if rt == nil {
		return protocol.RuntimeInstallResult{
			Kind:   "unsupported",
			Reason: "live_runtime_unavailable",
			Detail: "live runtime installer is unavailable in this server mode",
		}, nil
	}
	res := rt.InstallRuntime(ctx, normID, settings)
	if res.Kind == "installed" || res.Kind == "already_installed" {
		res.Runtime = a.refreshProbeAfterLifecycle(ctx, normID, rt, settings)
	}
	return res, nil
}

// RuntimeUpgrade invokes OAR's native CLI upgrade command for id and refreshes its runtime info.
func (a *Service) RuntimeUpgrade(ctx context.Context, id string) (protocol.RuntimeUpgradeResult, *protocol.ApiError) {
	if strings.TrimSpace(id) == "" {
		return protocol.RuntimeUpgradeResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "runtime id is required")
	}
	normID, rt, settings := a.resolveRuntimeLifecycleContext(id)
	if rt == nil {
		return protocol.RuntimeUpgradeResult{
			Kind:   "unsupported",
			Reason: "live_runtime_unavailable",
			Detail: "live runtime upgrader is unavailable in this server mode",
		}, nil
	}
	res := rt.UpgradeRuntime(ctx, normID, settings)
	if res.Kind == "upgraded" || res.Kind == "current" {
		res.Runtime = a.refreshProbeAfterLifecycle(ctx, normID, rt, settings)
	}
	return res, nil
}

// RuntimeAuthLogin manages OAR's headless CLI login flow (start / status / submit_code / cancel).
func (a *Service) RuntimeAuthLogin(ctx context.Context, req protocol.RuntimeAuthLoginInput) (protocol.RuntimeAuthLoginResult, *protocol.ApiError) {
	if strings.TrimSpace(req.Id) == "" {
		return protocol.RuntimeAuthLoginResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "runtime id is required")
	}
	normID, rt, settings := a.resolveRuntimeLifecycleContext(req.Id)
	if rt == nil {
		return protocol.RuntimeAuthLoginResult{
			Kind:   "unsupported",
			Reason: "live_runtime_unavailable",
			Detail: "live runtime authentication is unavailable in this server mode",
		}, nil
	}
	req.Id = normID
	res := rt.AuthLoginRuntime(ctx, req, settings, func(settledID string, loggedIn bool) {
		if !loggedIn {
			return
		}
		probeCtx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		_ = a.refreshProbeAfterLifecycle(probeCtx, settledID, rt, settings)
	})
	if res.Kind == "logged_in" {
		res.Runtime = a.refreshProbeAfterLifecycle(ctx, normID, rt, settings)
	}
	return res, nil
}

// RuntimeAuthLogout signs out of a runtime's native CLI and refreshes its runtime info.
func (a *Service) RuntimeAuthLogout(ctx context.Context, id string) (protocol.RuntimeAuthLogoutResult, *protocol.ApiError) {
	if strings.TrimSpace(id) == "" {
		return protocol.RuntimeAuthLogoutResult{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "runtime id is required")
	}
	normID, rt, settings := a.resolveRuntimeLifecycleContext(id)
	if rt == nil {
		return protocol.RuntimeAuthLogoutResult{
			Kind:   "unsupported",
			Reason: "live_runtime_unavailable",
			Detail: "live runtime authentication is unavailable in this server mode",
		}, nil
	}
	res := rt.AuthLogoutRuntime(ctx, normID, settings)
	if res.Kind == "logged_out" {
		res.Runtime = a.refreshProbeAfterLifecycle(ctx, normID, rt, settings)
	}
	return res, nil
}

package runtimebridge

import (
	"context"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/oar"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

type runtimeLoginFlow struct {
	mu         sync.Mutex
	cancel     context.CancelFunc
	codeCh     chan string
	eventReady chan struct{}
	eventOnce  sync.Once
	done       chan struct{}

	kind       string // "pending" | "logged_in" | "failed" | "cancelled" | "unsupported"
	loginURL   string
	deviceCode string
	needsCode  bool
	account    string
	plan       string
	reason     string
	detail     string
}

func (f *runtimeLoginFlow) signalReady() {
	f.eventOnce.Do(func() { close(f.eventReady) })
}

func (f *runtimeLoginFlow) snapshot() protocol.RuntimeAuthLoginResult {
	f.mu.Lock()
	defer f.mu.Unlock()
	return protocol.RuntimeAuthLoginResult{
		Kind:       f.kind,
		LoginURL:   f.loginURL,
		DeviceCode: f.deviceCode,
		NeedsCode:  f.needsCode,
		Account:    f.account,
		Plan:       f.plan,
		Reason:     f.reason,
		Detail:     f.detail,
	}
}

func runtimeSettingsEnvVars(settings protocol.RuntimeSettings) []oarcore.EnvVar {
	if len(settings.Env) == 0 {
		return nil
	}
	out := make([]oarcore.EnvVar, 0, len(settings.Env))
	for k, v := range settings.Env {
		if strings.TrimSpace(k) == "" {
			continue
		}
		out = append(out, oarcore.EnvVar{Key: k, Value: v})
	}
	return out
}

func runtimeSupportsManualCode(normID string) bool {
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(normID)), "acp:")
	return bare == "claude" || bare == "opencode"
}

// InstallRuntime runs OAR's official vendor installer for id and invalidates cached probes on completion.
func (b *Bridge) InstallRuntime(ctx context.Context, id string, settings protocol.RuntimeSettings) protocol.RuntimeInstallResult {
	EnsureUserToolPath()
	norm := b.NormalizeRuntimeID(id)
	rt := b.resolveRuntime(norm)
	if rt == nil {
		return protocol.RuntimeInstallResult{
			Kind:   "unsupported",
			Reason: "unknown_runtime",
			Detail: "unknown runtime " + id,
		}
	}
	applyBinPathOverride(norm, settings.BinPath)
	res := oar.InstallRuntime(ctx, rt, oar.InstallOptions{})
	if res.Kind == "installed" || res.Kind == "already_installed" {
		b.BumpCredentialGen()
	}
	return protocol.RuntimeInstallResult{
		Kind:       res.Kind,
		Output:     res.Output,
		ExitCode:   res.ExitCode,
		FailReason: string(res.FailReason),
		Reason:     string(res.Reason),
		Detail:     res.Detail,
	}
}

// UpgradeRuntime runs OAR's native CLI upgrade command for id and invalidates cached probes on completion.
func (b *Bridge) UpgradeRuntime(ctx context.Context, id string, settings protocol.RuntimeSettings) protocol.RuntimeUpgradeResult {
	EnsureUserToolPath()
	norm := b.NormalizeRuntimeID(id)
	rt := b.resolveRuntime(norm)
	if rt == nil {
		return protocol.RuntimeUpgradeResult{
			Kind:   "unsupported",
			Reason: "unknown_runtime",
			Detail: "unknown runtime " + id,
		}
	}
	applyBinPathOverride(norm, settings.BinPath)
	res := oar.UpgradeRuntime(ctx, rt, oar.UpgradeOptions{})
	if res.Kind == "upgraded" {
		b.BumpCredentialGen()
	}
	return protocol.RuntimeUpgradeResult{
		Kind:     res.Kind,
		From:     res.From,
		To:       res.To,
		Version:  res.Version,
		Output:   res.Output,
		ExitCode: res.ExitCode,
		Reason:   res.Reason,
		Detail:   res.Detail,
	}
}

// AuthLoginRuntime starts, polls, submits a manual code to, or cancels an OAR headless CLI login flow.
func (b *Bridge) AuthLoginRuntime(
	ctx context.Context,
	req protocol.RuntimeAuthLoginInput,
	settings protocol.RuntimeSettings,
	onSettled func(normID string, loggedIn bool),
) protocol.RuntimeAuthLoginResult {
	EnsureUserToolPath()
	norm := b.NormalizeRuntimeID(req.Id)
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "start"
	}

	b.loginMu.Lock()
	if b.loginFlows == nil {
		b.loginFlows = make(map[string]*runtimeLoginFlow)
	}
	existing := b.loginFlows[norm]
	b.loginMu.Unlock()

	switch action {
	case "status":
		if existing == nil {
			return protocol.RuntimeAuthLoginResult{Kind: "idle"}
		}
		return existing.snapshot()

	case "cancel":
		if existing != nil {
			existing.cancel()
			b.loginMu.Lock()
			if b.loginFlows[norm] == existing {
				delete(b.loginFlows, norm)
			}
			b.loginMu.Unlock()
		}
		return protocol.RuntimeAuthLoginResult{Kind: "cancelled"}

	case "submit_code":
		code := strings.TrimSpace(req.Code)
		if existing == nil {
			return protocol.RuntimeAuthLoginResult{Kind: "failed", Reason: "no_active_login", Detail: "no active login session for " + norm}
		}
		if code == "" {
			return protocol.RuntimeAuthLoginResult{Kind: "failed", Reason: "empty_code", Detail: "authorization code is required"}
		}
		select {
		case existing.codeCh <- code:
		default:
		}
		select {
		case <-existing.done:
		case <-time.After(1500 * time.Millisecond):
		case <-ctx.Done():
		}
		return existing.snapshot()
	}

	// "start": cancel any prior flow for this runtime and launch a fresh OAR LoginRuntime goroutine.
	rt := b.resolveRuntime(norm)
	if rt == nil {
		return protocol.RuntimeAuthLoginResult{Kind: "unsupported", Reason: "unknown_runtime", Detail: "unknown runtime " + req.Id}
	}
	applyBinPathOverride(norm, settings.BinPath)
	if existing != nil {
		existing.cancel()
	}

	flowCtx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	flow := &runtimeLoginFlow{
		cancel:     cancel,
		codeCh:     make(chan string, 1),
		eventReady: make(chan struct{}),
		done:       make(chan struct{}),
		kind:       "pending",
		needsCode:  runtimeSupportsManualCode(norm),
	}
	b.loginMu.Lock()
	b.loginFlows[norm] = flow
	b.loginMu.Unlock()

	openBrowser := true
	if req.OpenBrowser != nil {
		openBrowser = *req.OpenBrowser
	}
	opts := oar.LoginOptions{
		Env:         runtimeSettingsEnvVars(settings),
		OpenBrowser: &openBrowser,
		Timeout:     3 * time.Minute,
		Region:      strings.TrimSpace(req.Region),
	}
	interaction := oar.LoginInteraction{
		OnEvent: func(ev oar.LoginEvent) error {
			flow.mu.Lock()
			switch ev.Kind {
			case "auth_url":
				if u := strings.TrimSpace(ev.URL); u != "" {
					flow.loginURL = u
					flow.signalReady()
				}
			case "device_code":
				if u := strings.TrimSpace(ev.VerificationURI); u != "" {
					flow.loginURL = u
				}
				if c := strings.TrimSpace(ev.UserCode); c != "" {
					flow.deviceCode = c
				}
				if flow.loginURL != "" || flow.deviceCode != "" {
					flow.signalReady()
				}
			case "info":
				if msg := strings.TrimSpace(ev.Message); msg != "" && flow.detail == "" {
					flow.detail = msg
				}
			}
			flow.mu.Unlock()
			return nil
		},
		PromptManualCode: func(promptCtx context.Context) (string, error) {
			flow.mu.Lock()
			flow.needsCode = true
			flow.mu.Unlock()
			flow.signalReady()
			select {
			case code := <-flow.codeCh:
				return code, nil
			case <-promptCtx.Done():
				return "", promptCtx.Err()
			}
		},
	}

	run := func(_ context.Context) {
		defer cancel()
		defer close(flow.done)
		res := oar.LoginRuntime(flowCtx, rt, interaction, opts)
		flow.mu.Lock()
		flow.kind = res.Kind
		flow.reason = res.Reason
		if res.Detail != "" {
			flow.detail = res.Detail
		}
		if res.Account != nil {
			flow.account = res.Account.Email
			if flow.account == "" {
				flow.account = res.Account.AccountID
			}
			flow.plan = res.Account.Plan
		}
		flow.mu.Unlock()
		flow.signalReady()

		if res.Kind == "logged_in" {
			b.BumpCredentialGen()
		}
		if onSettled != nil {
			onSettled(norm, res.Kind == "logged_in")
		}
	}
	if b.tasks != nil {
		b.tasks.Go("runtime-login-"+norm, run)
	} else {
		go run(flowCtx) //ward:allow bare-go
	}

	// Wait briefly for the first auth_url/device_code challenge or immediate completion.
	select {
	case <-flow.eventReady:
	case <-flow.done:
	case <-time.After(1500 * time.Millisecond):
	case <-ctx.Done():
	}
	return flow.snapshot()
}

// AuthLogoutRuntime signs out of a runtime's native CLI and invalidates cached probes.
func (b *Bridge) AuthLogoutRuntime(ctx context.Context, id string, settings protocol.RuntimeSettings) protocol.RuntimeAuthLogoutResult {
	EnsureUserToolPath()
	norm := b.NormalizeRuntimeID(id)
	rt := b.resolveRuntime(norm)
	if rt == nil {
		return protocol.RuntimeAuthLogoutResult{Kind: "unsupported", Reason: "unknown_runtime", Detail: "unknown runtime " + id}
	}
	applyBinPathOverride(norm, settings.BinPath)
	res := oar.LogoutRuntime(ctx, rt, oar.LogoutOptions{
		Env: runtimeSettingsEnvVars(settings),
	})
	if res.Kind == "logged_out" {
		b.BumpCredentialGen()
	}
	return protocol.RuntimeAuthLogoutResult{
		Kind:   res.Kind,
		Reason: res.Reason,
		Detail: res.Detail,
	}
}

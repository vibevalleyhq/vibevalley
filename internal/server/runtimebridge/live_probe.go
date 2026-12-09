package runtimebridge

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	agentprofile "vibevalley.dev/vibevalley/internal/agent/profile"
	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

const (
	installProbeTimeout = 10 * time.Second
	usageProbeTimeout   = 25 * time.Second
	modelProbeTimeout   = 30 * time.Second
	egressCountryTTL    = 5 * time.Minute
	egressProbeTimeout  = 3 * time.Second
	egressTraceURL      = "https://www.cloudflare.com/cdn-cgi/trace"
)

func needsOverseasQuotaGuard(runtimeID string) bool {
	bare := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(runtimeID)), "acp:")
	switch bare {
	case "antigravity", "claude", "codex", "grok":
		return true
	default:
		return false
	}
}

func isRestrictedQuotaCountry(code string) bool {
	switch strings.ToUpper(strings.TrimSpace(code)) {
	case "CN", "HK", "MO":
		return true
	default:
		return false
	}
}

func parseTraceCountry(body string) string {
	for line := range strings.SplitSeq(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if loc, ok := strings.CutPrefix(trimmed, "loc="); ok {
			cc := strings.ToUpper(strings.TrimSpace(loc))
			if len(cc) == 2 && cc[0] >= 'A' && cc[0] <= 'Z' && cc[1] >= 'A' && cc[1] <= 'Z' {
				return cc
			}
		}
	}
	return ""
}

func (b *Bridge) detectEgressCountry(ctx context.Context) string {
	b.egressMu.Lock()
	if !b.egressCheckedAt.IsZero() && time.Since(b.egressCheckedAt) < egressCountryTTL {
		cc := b.egressCountry
		b.egressMu.Unlock()
		return cc
	}
	if ch := b.egressWait; ch != nil {
		b.egressMu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return ""
		}
		b.egressMu.Lock()
		cc := b.egressCountry
		b.egressMu.Unlock()
		return cc
	}
	waitCh := make(chan struct{})
	b.egressWait = waitCh
	fn := b.DetectEgressCountry
	b.egressMu.Unlock()

	var cc string
	if fn != nil {
		cc = strings.ToUpper(strings.TrimSpace(fn(ctx)))
	} else if !b.fakeMode {
		tCtx, cancel := context.WithTimeout(ctx, egressProbeTimeout)
		req, err := http.NewRequestWithContext(tCtx, http.MethodGet, egressTraceURL, nil)
		if err == nil {
			resp, err := (&http.Client{Timeout: egressProbeTimeout}).Do(req)
			if err == nil {
				if resp.StatusCode >= 200 && resp.StatusCode < 300 {
					if raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 4096)); rerr == nil {
						cc = parseTraceCountry(string(raw))
					}
				}
				_ = resp.Body.Close()
			}
		}
		cancel()
	}

	b.egressMu.Lock()
	b.egressCheckedAt = time.Now()
	b.egressCountry = cc
	b.egressWait = nil
	close(waitCh)
	b.egressMu.Unlock()
	return cc
}

// ProbeRuntime probes one runtime's installation, account usage, and (optionally) models.
// Installation runs first (10s); when available, AccountUsage (25s) and ListModels (30s)
// run concurrently with independent contexts derived directly from ctx.
func (b *Bridge) ProbeRuntime(ctx context.Context, id string, settings protocol.RuntimeSettings, includeModels bool) (protocol.RuntimeInfo, bool) {
	EnsureUserToolPath()
	norm := b.NormalizeRuntimeID(id)
	rt := b.resolveRuntime(norm)
	if rt == nil {
		return protocol.RuntimeInfo{}, false
	}
	applyBinPathOverride(norm, settings.BinPath)

	if !includeModels {
		if cached, hit := b.tryCachedRuntimeProbe(norm, settings); hit {
			b.probeMu.Lock()
			b.probeCache[norm] = cached
			b.probeMu.Unlock()
			return cached, true
		}
	}

	instCtx, instCancel := context.WithTimeout(ctx, installProbeTimeout)
	inst := convertRuntimeInstallation(rt.Installation(instCtx), norm)
	instCancel()

	var modelsPtr *[]protocol.ModelEntry
	var usagePtr *protocol.AccountUsage

	if inst.Status == protocol.InstallationStatusAvailable {
		b.probeMu.RLock()
		cachedModels, hasCachedModels := b.modelsCache[norm]
		b.probeMu.RUnlock()
		shouldProbeModels := includeModels || (!hasCachedModels && !rt.ProbesStartAgent())

		var wg sync.WaitGroup
		wg.Go(func() {
			if needsOverseasQuotaGuard(norm) {
				if cc := b.detectEgressCountry(ctx); isRestrictedQuotaCountry(cc) {
					val := protocol.NewAccountUsageUnavailable(protocol.AccountUsageUnavailable{
						Reason: "Skipped in region " + cc,
					})
					usagePtr = &val
					return
				}
			}
			usageCtx, uCancel := context.WithTimeout(ctx, usageProbeTimeout)
			defer uCancel()
			if u, err := rt.AccountUsage(usageCtx); err == nil {
				if converted := convertAccountUsage(u); converted != nil {
					usagePtr = converted
				}
			}
		})

		if shouldProbeModels {
			wg.Go(func() {
				modCtx, mCancel := context.WithTimeout(ctx, modelProbeTimeout)
				defer mCancel()
				if ms, err := rt.ListModels(modCtx); err == nil && len(ms) > 0 {
					converted := convertModelEntries(ms)
					b.probeMu.Lock()
					b.modelsCache[norm] = converted
					b.probeMu.Unlock()
					cp := append([]protocol.ModelEntry(nil), converted...)
					modelsPtr = &cp
				}
			})
		} else if hasCachedModels && len(cachedModels) > 0 {
			cp := append([]protocol.ModelEntry(nil), cachedModels...)
			modelsPtr = &cp
		}

		wg.Wait()
	}

	localID := protocol.LocalMachineId
	info := protocol.RuntimeInfo{
		Id:           norm,
		MachineId:    &localID,
		Preset:       agentprofile.PresetOf(norm, b.locale),
		Support:      agentprofile.SupportOf(norm, b.locale),
		Installation: inst,
		Models:       modelsPtr,
		Usage:        usagePtr,
		Settings:     settings,
		CheckedAt:    b.clock.Now().UnixMilli(),
	}
	info.Quota = agentprofile.QuotaOf(info.Usage)
	info.Stop = agentprofile.MoneyStop(&info, b.locale)

	b.probeMu.Lock()
	b.probeCache[norm] = info
	b.probeMu.Unlock()
	b.savePersistedRuntimeProbe(ctx, norm, info)
	return info, true
}

// ProbeAllRuntimes probes all registered runtimes concurrently.
func (b *Bridge) ProbeAllRuntimes(ctx context.Context, settings map[string]protocol.RuntimeSettings) map[string]protocol.RuntimeInfo {
	EnsureUserToolPath()
	rts := b.Registry.List()
	out := make(map[string]protocol.RuntimeInfo, len(rts))
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, rt := range rts {
		wireID := b.NormalizeRuntimeID(rt.ID())
		if wireID == "demo" || wireID == "scripted" || wireID == "fake" {
			continue
		}
		s := settings[wireID]
		wg.Go(func() {
			info, ok := b.ProbeRuntime(ctx, wireID, s, false)
			if ok {
				mu.Lock()
				out[wireID] = info
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return out
}

func convertAccountUsage(u oarcore.AccountUsage) *protocol.AccountUsage {
	switch u.Kind {
	case oarcore.AccountUsageAvailable:
		windows := make([]protocol.UsageWindow, 0, len(u.Windows))
		for _, w := range u.Windows {
			var resets *int64
			if w.ResetsAt != nil && strings.TrimSpace(*w.ResetsAt) != "" {
				if ts, err := time.Parse(time.RFC3339, strings.TrimSpace(*w.ResetsAt)); err == nil {
					ms := ts.UnixMilli()
					resets = &ms
				}
			}
			windows = append(windows, protocol.UsageWindow{
				Label:       w.Label,
				UsedPercent: protocol.JsNumber(w.UsedRatio * 100.0),
				ResetsAt:    resets,
			})
		}
		val := protocol.NewAccountUsageOk(protocol.AccountUsageOk{
			Subscription: u.Plan,
			Windows:      windows,
		})
		return &val
	case oarcore.AccountUsageReauthRequired:
		val := protocol.NewAccountUsageLoginRequired()
		return &val
	case oarcore.AccountUsageUnsupported:
		reason := strings.TrimSpace(u.Reason)
		if reason == "" {
			reason = "quota_unavailable"
		}
		val := protocol.NewAccountUsageUnavailable(protocol.AccountUsageUnavailable{
			Reason: reason,
		})
		return &val
	default:
		return nil
	}
}

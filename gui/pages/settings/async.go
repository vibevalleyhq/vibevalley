package settings

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type settingsAsyncKey struct {
	stamp int64
	rev   uint64
}

type providerAsyncKey struct {
	stamp int64
	rev   uint64
}

type ghAsyncKey struct {
	stamp int64
	rev   uint64
}

type skillsAsyncKey struct {
	skillsStamp int64
	agentsStamp int64
	rev         uint64
}

type skillsAsyncData struct {
	skills []protocol.Skill
	agents []protocol.Agent
}

type agentsAsyncKey struct {
	stamp int64
	rev   uint64
}

type voiceProviderMeta struct {
	id  string
	rev int64
}

type voiceCatalogAsyncKey struct {
	providersStamp int64
	settingsStamp  int64
	providerID     string
	revision       int64
	reloadRev      uint64
}

type mcpAsyncKey struct {
	runtimesStamp int64
	host          protocol.McpHostId
	rev           uint64
}

type mcpAsyncData struct {
	list    *protocol.McpListResult
	host    protocol.McpHostId
	servers []protocol.McpServerEntry
	cfgPath string
}

func isBridgeUnattachedErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return msg == "bridge: embedded server not ready" || msg == "bridge: remote transport not connected"
}

func bumpRev(sig *myui.Signal[uint64]) {
	if sig != nil {
		sig.Set(sig.Peek() + 1)
	}
}

func stampGetter(s *state.App, sel func(*protocol.DomainStamps) int64) func() int64 {
	if s == nil || s.Store == nil || s.Store.Stamps == nil {
		return func() int64 { return 0 }
	}
	return s.Store.Stamps.Select(sel).Get
}

func appBridge(s *state.App) *bridge.Bridge {
	if s == nil {
		return nil
	}
	return s.Bridge
}

func (pg *Page) newSettingsAsync(s *state.App) *myui.Async[protocol.SettingsStatus] {
	settingsStamp := stampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Settings })
	reloadRev := pg.extra.settingsReloadRev
	b := appBridge(s)
	return myui.NewAsync(func() settingsAsyncKey {
		return settingsAsyncKey{
			stamp: settingsStamp(),
			rev:   reloadRev.Get(),
		}
	}, func(parentCtx context.Context, _ settingsAsyncKey) (protocol.SettingsStatus, error) {
		if b == nil {
			return protocol.SettingsStatus{}, nil
		}
		ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
		defer cancel()
		st, err := b.Call(ctx, protocol.OpSettingGet, protocol.NoInput{})
		if err != nil {
			if isBridgeUnattachedErr(err) {
				return protocol.SettingsStatus{}, nil
			}
			return protocol.SettingsStatus{}, err
		}
		return st, nil
	})
}

func (pg *Page) newProvidersAsync(s *state.App) *myui.Async[protocol.ProviderStatus] {
	providersStamp := stampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Providers })
	reloadRev := pg.extra.providerReloadRev
	b := appBridge(s)
	return myui.NewAsync(func() providerAsyncKey {
		return providerAsyncKey{
			stamp: providersStamp(),
			rev:   reloadRev.Get(),
		}
	}, func(parentCtx context.Context, _ providerAsyncKey) (protocol.ProviderStatus, error) {
		if b == nil {
			return protocol.ProviderStatus{}, nil
		}
		ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
		defer cancel()
		ps, err := b.Call(ctx, protocol.OpProviderGet, protocol.NoInput{})
		if err != nil {
			if isBridgeUnattachedErr(err) {
				return protocol.ProviderStatus{}, nil
			}
			return protocol.ProviderStatus{}, err
		}
		return ps, nil
	})
}

func (pg *Page) newInstalledFontsAsync() *myui.Async[[]string] {
	return myui.NewAsync(nil, func(_ context.Context, _ struct{}) ([]string, error) {
		families := myui.FontFamilies()
		mono := make([]string, 0, len(families))
		for _, f := range families {
			if f.Monospaced && f.Name != "" {
				mono = append(mono, f.Name)
			}
		}
		return mono, nil
	})
}

func (pg *Page) applyLoadedProviderStatus(s *state.App, ps protocol.ProviderStatus) {
	if hasProviderStatus(ps) {
		pg.applyProviderStatus(&ps, false)
		pg.bump(s)
	}
}

// MountProviderSync mounts a single reactive myui.NewAsync subscription for ProviderStatus
// keyed on (DomainStamps.Providers, providerReloadRev) so workbench routes (/projects,
// /channels, /runtimes, /settings) share one live provider readiness source.
func (pg *Page) MountProviderSync(s *state.App) {
	if pg == nil || s == nil {
		return
	}
	providersAsync := pg.newProvidersAsync(s)
	pg.extra.shellProvidersAsync = providersAsync
	myui.OnCleanup(func() {
		if pg.extra.shellProvidersAsync == providersAsync {
			pg.extra.shellProvidersAsync = nil
		}
	})
	myui.Errored(func(error, func()) {}, func() {
		myui.WatchFunc(providersAsync.Get, func(ps, _ protocol.ProviderStatus) {
			pg.applyLoadedProviderStatus(s, ps)
		}, nil)
	})
}

func (pg *Page) newGitHubAsync(s *state.App) *myui.Async[protocol.GitHubStatus] {
	settingsStamp := stampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Settings })
	reloadRev := pg.extra.ghReloadRev
	b := appBridge(s)
	return myui.NewAsync(func() ghAsyncKey {
		return ghAsyncKey{
			stamp: settingsStamp(),
			rev:   reloadRev.Get(),
		}
	}, func(parentCtx context.Context, _ ghAsyncKey) (protocol.GitHubStatus, error) {
		if b == nil {
			return protocol.GitHubStatus{}, nil
		}
		ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
		defer cancel()
		gs, err := b.Call(ctx, protocol.OpGithubGet, protocol.NoInput{})
		if err != nil {
			if isBridgeUnattachedErr(err) {
				return protocol.GitHubStatus{}, nil
			}
			return protocol.GitHubStatus{}, err
		}
		return gs, nil
	})
}

func (pg *Page) newSkillsAsync(s *state.App) *myui.Async[skillsAsyncData] {
	skillsStamp := stampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Skills })
	agentsStamp := stampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Agents })
	reloadRev := pg.extra.skillsReloadRev
	b := appBridge(s)
	return myui.NewAsync(func() skillsAsyncKey {
		return skillsAsyncKey{
			skillsStamp: skillsStamp(),
			agentsStamp: agentsStamp(),
			rev:         reloadRev.Get(),
		}
	}, func(parentCtx context.Context, _ skillsAsyncKey) (skillsAsyncData, error) {
		if b == nil {
			return skillsAsyncData{}, nil
		}
		ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
		defer cancel()
		list, err := b.Call(ctx, protocol.OpSkillList, protocol.NoInput{})
		if err != nil {
			if isBridgeUnattachedErr(err) {
				return skillsAsyncData{}, nil
			}
			return skillsAsyncData{}, err
		}
		agents, aErr := b.Call(ctx, protocol.OpAgentList, protocol.NoInput{})
		if aErr != nil && !isBridgeUnattachedErr(aErr) {
			// Skills catalog remains usable even if agent roster lookup fails.
			agents = nil
		}
		return skillsAsyncData{skills: list, agents: agents}, nil
	})
}

func (pg *Page) newIslandAgentsAsync(s *state.App) *myui.Async[[]protocol.Agent] {
	agentsStamp := stampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Agents })
	reloadRev := pg.extra.agentsReloadRev
	b := appBridge(s)
	return myui.NewAsync(func() agentsAsyncKey {
		return agentsAsyncKey{
			stamp: agentsStamp(),
			rev:   reloadRev.Get(),
		}
	}, func(parentCtx context.Context, _ agentsAsyncKey) ([]protocol.Agent, error) {
		if b == nil {
			return nil, nil
		}
		ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
		defer cancel()
		agents, err := b.Call(ctx, protocol.OpAgentList, protocol.NoInput{})
		if err != nil {
			if isBridgeUnattachedErr(err) {
				return nil, nil
			}
			return nil, err
		}
		return agents, nil
	})
}

func (pg *Page) newVoiceCatalogAsync(s *state.App) *myui.Async[[]string] {
	providersStamp := stampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Providers })
	settingsStamp := stampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Settings })
	providerMeta := pg.extra.providerStore.Select(func(ps *protocol.ProviderStatus) voiceProviderMeta {
		pid := ""
		if ps.Speech != nil && ps.Speech.Provider != "" {
			pid = ps.Speech.Provider
		} else {
			for _, item := range ps.Providers {
				if item.Kind == protocol.ProviderKindMoss {
					pid = item.Id
					break
				}
			}
		}
		if pid == "" {
			pid = "moss"
		}
		rev := ps.Revision
		if rev <= 0 {
			rev = 1
		}
		return voiceProviderMeta{id: pid, rev: rev}
	})
	reloadRev := pg.extra.voiceCatalogReloadRev
	b := appBridge(s)
	return myui.NewAsync(func() voiceCatalogAsyncKey {
		meta := providerMeta.Get()
		return voiceCatalogAsyncKey{
			providersStamp: providersStamp(),
			settingsStamp:  settingsStamp(),
			providerID:     meta.id,
			revision:       meta.rev,
			reloadRev:      reloadRev.Get(),
		}
	}, func(parentCtx context.Context, key voiceCatalogAsyncKey) ([]string, error) {
		if b == nil {
			return nil, nil
		}
		ctx, cancel := context.WithTimeout(parentCtx, 5*time.Second)
		defer cancel()
		listing, err := b.Call(ctx, protocol.OpProviderVoiceList, protocol.ProviderVoiceRequest{
			Provider: key.providerID,
			Revision: key.revision,
		})
		if err != nil {
			if isBridgeUnattachedErr(err) {
				return nil, nil
			}
			return nil, err
		}
		names := make([]string, 0, len(listing.Voices))
		for _, v := range listing.Voices {
			if strings.TrimSpace(v.Name) != "" {
				names = append(names, v.Name)
			} else if v.Id != "" {
				names = append(names, v.Id)
			}
		}
		return names, nil
	})
}

func (pg *Page) newMcpAsync(s *state.App) *myui.Async[mcpAsyncData] {
	runtimesStamp := stampGetter(s, func(d *protocol.DomainStamps) int64 { return d.Runtimes })
	hostSig := pg.extra.mcpSelectedHost
	reloadRev := pg.extra.mcpReloadRev
	repoSig := pg.extra.mcpRepoPath
	b := appBridge(s)
	return myui.NewAsync(func() mcpAsyncKey {
		host := hostSig.Get()
		if host == "" {
			host = protocol.McpHostIdClaude
		}
		return mcpAsyncKey{
			runtimesStamp: runtimesStamp(),
			host:          host,
			rev:           reloadRev.Get(),
		}
	}, func(parentCtx context.Context, key mcpAsyncKey) (mcpAsyncData, error) {
		if b == nil {
			return mcpAsyncData{host: key.host}, nil
		}
		ctx, cancel := context.WithTimeout(parentCtx, 10*time.Second)
		defer cancel()
		in := protocol.McpListInput{}
		if repo := strings.TrimSpace(repoSig.Peek()); repo != "" {
			in.RepoPath = &repo
		}
		listRes, err := b.Call(ctx, protocol.OpRuntimeMcpList, in)
		if err != nil {
			if isBridgeUnattachedErr(err) {
				return mcpAsyncData{host: key.host}, nil
			}
			return mcpAsyncData{}, err
		}
		out := mcpAsyncData{
			list: &listRes,
			host: key.host,
		}
		srvRes, sErr := b.Call(ctx, protocol.OpRuntimeMcpServerList, protocol.McpServerListInput{Host: key.host})
		if sErr == nil {
			out.servers = srvRes.Servers
			if srvRes.ConfigPath != nil {
				out.cfgPath = *srvRes.ConfigPath
			}
		}
		return out, nil
	})
}

func renderAsyncLoadingCard(p design.Palette, zh bool, section string) {
	myui.Row().
		Label("settings-async-loading-"+section).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(14, 16, 14, 16),
			style.Gap(10),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.Spinner(14, p.Muted)
			design.Text(tr(zh, "Loading settings data…", "正在加载配置数据…"), design.RoleMuted, p)
		})
}

func renderAsyncErrorCard(p design.Palette, zh bool, section string, err error, reset func()) {
	msg := tr(zh, "Failed to load data.", "加载失败，请重试。")
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		msg = err.Error()
	}
	myui.Row().
		Label("settings-async-error-"+section).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 16, 12, 16),
			style.Gap(12),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.WarnSoft),
			style.BorderWidth(1),
			style.BorderColor(p.Berry),
		).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
				design.Icon("warn", 14, p.Berry)
				design.Text(msg, design.RoleMuted, p, style.TextColor(p.Berry), style.Grow(1), style.MinWidth(0))
			})
			design.ActionButton(tr(zh, "Retry", "重试"), design.ButtonSecondary, p).
				Label("settings-async-retry-" + section).
				OnClick(reset)
		})
}

func renderAsyncPendingPill(p design.Palette, zh bool, section string) {
	myui.Row().
		Label("settings-async-pending-"+section).
		Style(style.Gap(6), style.Align(style.Center)).
		Children(func() {
			design.Spinner(12, p.Muted)
			design.Text(tr(zh, "Updating…", "正在同步…"), design.RoleCaption, p, style.TextColor(p.Muted))
		})
}

func (pg *Page) renderAsyncSection(
	s *state.App,
	p design.Palette,
	section string,
	isPending func() bool,
	onWatch func(),
	render func(),
) {
	zh := isZhLocale(s)
	myui.Errored(func(err error, reset func()) {
		renderAsyncErrorCard(p, zh, section, err, reset)
	}, func() {
		myui.Loading(func() {
			renderAsyncLoadingCard(p, zh, section)
		}, func() {
			if onWatch != nil {
				onWatch()
			}
			myui.Show(isPending, func() {
				renderAsyncPendingPill(p, zh, section)
			})
			myui.Dynamic(func() {
				pg.trackSignals(s)
				render()
			})
		})
	})
}

func renderAsyncPanel[T any](
	pg *Page,
	s *state.App,
	p design.Palette,
	section string,
	data *myui.Async[T],
	onResolve func(T),
	render func(T),
) {
	var watch func()
	if onResolve != nil {
		watch = func() {
			myui.WatchFunc(data.Get, func(v, _ T) {
				onResolve(v)
			}, nil)
		}
	}
	pg.renderAsyncSection(
		s, p, section,
		func() bool { return myui.IsPending(func() { _ = data.Get() }) },
		watch,
		func() {
			v := data.Get()
			render(v)
		},
	)
}

func (pg *Page) mountSettingsStatusAsync(s *state.App, p design.Palette, data *myui.Async[protocol.SettingsStatus]) {
	zh := isZhLocale(s)
	myui.Errored(func(err error, reset func()) {
		myui.Box().Style(style.Width(style.Percent(100)), style.PaddingTop(10), settingsGutter()).Children(func() {
			myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(float32(design.PageWidthProse))).Children(func() {
				renderAsyncErrorCard(p, zh, "status", err, reset)
			})
		})
	}, func() {
		myui.Loading(func() {
			myui.Row().
				Label("settings-async-loading-status").
				Style(style.Width(style.Percent(100)), style.PaddingTop(8), settingsGutter(), style.Gap(6), style.Align(style.Center)).
				Children(func() {
					design.Spinner(12, p.Muted)
					design.Text(tr(zh, "Loading settings…", "正在加载设置…"), design.RoleCaption, p, style.TextColor(p.Muted))
				})
		}, func() {
			myui.WatchFunc(data.Get, func(st, _ protocol.SettingsStatus) {
				pg.applySettingsStatus(&st, false)
				pg.bump(s)
			}, nil)
			myui.Show(func() bool {
				return myui.IsPending(func() { _ = data.Get() })
			}, func() {
				myui.Row().
					Label("settings-async-pending-status").
					Style(style.Width(style.Percent(100)), style.PaddingTop(6), settingsGutter(), style.Gap(6), style.Align(style.Center)).
					Children(func() {
						design.Spinner(12, p.Muted)
						design.Text(tr(zh, "Syncing settings…", "正在同步设置…"), design.RoleCaption, p, style.TextColor(p.Muted))
					})
			})
		})
	})
}

func (pg *Page) mountProviderStatusAsync(s *state.App, p design.Palette, data *myui.Async[protocol.ProviderStatus], owned bool) {
	zh := isZhLocale(s)
	myui.Errored(func(err error, reset func()) {
		myui.Box().Style(style.Width(style.Percent(100)), style.PaddingTop(10), settingsGutter()).Children(func() {
			myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(float32(design.PageWidthProse))).Children(func() {
				renderAsyncErrorCard(p, zh, "providers", err, reset)
			})
		})
	}, func() {
		myui.Loading(func() {
			myui.Row().
				Label("settings-async-loading-providers").
				Style(style.Width(style.Percent(100)), style.PaddingTop(8), settingsGutter(), style.Gap(6), style.Align(style.Center)).
				Children(func() {
					design.Spinner(12, p.Muted)
					design.Text(tr(zh, "Loading providers…", "正在加载服务商…"), design.RoleCaption, p, style.TextColor(p.Muted))
				})
		}, func() {
			myui.WatchFunc(data.Get, func(ps, _ protocol.ProviderStatus) {
				if owned {
					pg.applyLoadedProviderStatus(s, ps)
				}
			}, nil)
			myui.Show(func() bool {
				return myui.IsPending(func() { _ = data.Get() })
			}, func() {
				myui.Row().
					Label("settings-async-pending-providers").
					Style(style.Width(style.Percent(100)), style.PaddingTop(6), settingsGutter(), style.Gap(6), style.Align(style.Center)).
					Children(func() {
						design.Spinner(12, p.Muted)
						design.Text(tr(zh, "Syncing providers…", "正在同步服务商…"), design.RoleCaption, p, style.TextColor(p.Muted))
					})
			})
		})
	})
}

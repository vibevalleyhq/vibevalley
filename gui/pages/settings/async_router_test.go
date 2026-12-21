package settings

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type gatedSettingsTransport struct {
	*settingsMockTransport
	gateMu  sync.Mutex
	failOps map[string]error
	gates   map[string]chan struct{}
}

func newGatedSettingsTransport() *gatedSettingsTransport {
	return &gatedSettingsTransport{
		settingsMockTransport: newSettingsMockTransport(),
		failOps:               make(map[string]error),
		gates:                 make(map[string]chan struct{}),
	}
}

func (g *gatedSettingsTransport) blockOp(op string) chan struct{} {
	ch := make(chan struct{})
	g.gateMu.Lock()
	g.gates[op] = ch
	g.gateMu.Unlock()
	return ch
}

func (g *gatedSettingsTransport) setFail(op string, err error) {
	g.gateMu.Lock()
	if err == nil {
		delete(g.failOps, op)
	} else {
		g.failOps[op] = err
	}
	g.gateMu.Unlock()
}

func (g *gatedSettingsTransport) Call(ctx context.Context, op string, payload json.RawMessage) (bridge.CallReply, error) {
	g.gateMu.Lock()
	ch := g.gates[op]
	failErr := g.failOps[op]
	g.gateMu.Unlock()

	if ch != nil {
		select {
		case <-ch:
		case <-ctx.Done():
			return bridge.CallReply{}, ctx.Err()
		}
	}
	if failErr != nil {
		return bridge.CallReply{}, failErr
	}
	return g.settingsMockTransport.Call(ctx, op, payload)
}

func newGatedHarness(t *testing.T) (*Page, *state.App, *gatedSettingsTransport) {
	t.Helper()
	tr := newGatedSettingsTransport()
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	b.SetStatus(bridge.ConnReady, "")
	sh := state.NewApp(b, false)
	sh.Locale = protocol.LocaleZh
	pg := New()
	sh.RouteView = func(*myui.Route) { pg.Render(sh) }
	t.Cleanup(func() {
		pg.Close()
		sh.Close()
		b.Close()
	})
	return pg, sh, tr
}

func TestSettingsNativeAsyncLoadingErroredRetryAndPending(t *testing.T) {
	cases := []struct {
		tab         string
		op          string
		loadingLbl  string
		errorLbl    string
		retryLbl    string
		pendingLbl  string
		panelLbl    string
		bumpStamps  func() protocol.DomainStamps
	}{
		{
			tab:        "github",
			op:         protocol.OpGithubGet.Op(),
			loadingLbl: "settings-async-loading-github",
			errorLbl:   "settings-async-error-github",
			retryLbl:   "settings-async-retry-github",
			pendingLbl: "settings-async-pending-github",
			panelLbl:   "settings-github-panel",
			bumpStamps: func() protocol.DomainStamps { return protocol.DomainStamps{Settings: 1} },
		},
		{
			tab:        "skills",
			op:         protocol.OpSkillList.Op(),
			loadingLbl: "settings-async-loading-skills",
			errorLbl:   "settings-async-error-skills",
			retryLbl:   "settings-async-retry-skills",
			pendingLbl: "settings-async-pending-skills",
			panelLbl:   "settings-skills-panel",
			bumpStamps: func() protocol.DomainStamps { return protocol.DomainStamps{Skills: 1} },
		},
		{
			tab:        "island-agents",
			op:         protocol.OpAgentList.Op(),
			loadingLbl: "settings-async-loading-island-agents",
			errorLbl:   "settings-async-error-island-agents",
			retryLbl:   "settings-async-retry-island-agents",
			pendingLbl: "settings-async-pending-island-agents",
			panelLbl:   "settings-island-agents-panel",
			bumpStamps: func() protocol.DomainStamps { return protocol.DomainStamps{Agents: 1} },
		},
		{
			tab:        "voice",
			op:         protocol.OpProviderVoiceList.Op(),
			loadingLbl: "settings-async-loading-voice",
			errorLbl:   "settings-async-error-voice",
			retryLbl:   "settings-async-retry-voice",
			pendingLbl: "settings-async-pending-voice",
			panelLbl:   "settings-voice-panel",
			bumpStamps: func() protocol.DomainStamps { return protocol.DomainStamps{Providers: 1} },
		},
		{
			tab:        "mcp",
			op:         protocol.OpRuntimeMcpList.Op(),
			loadingLbl: "settings-async-loading-mcp",
			errorLbl:   "settings-async-error-mcp",
			retryLbl:   "settings-async-retry-mcp",
			pendingLbl: "settings-async-pending-mcp",
			panelLbl:   "settings-mcp-panel",
			bumpStamps: func() protocol.DomainStamps { return protocol.DomainStamps{Runtimes: 1} },
		},
	}

	for _, tc := range cases {
		t.Run(tc.tab, func(t *testing.T) {
			_, sh, tr := newGatedHarness(t)
			gate1 := tr.blockOp(tc.op)
			tr.setFail(tc.op, errors.New("rpc unavailable"))

			sh.Navigate("/settings/" + tc.tab)
			tt := myui.NewTester(sh.View, 1280, 900)
			defer tt.Close()
			tt.Frame()

			// 1. Initial load shows myui.Loading fallback while fetch is blocked.
			if _, ok := tt.Find(tc.loadingLbl); !ok {
				t.Fatalf("expected loading fallback %q while %s is in flight", tc.loadingLbl, tc.op)
			}

			// 2. Release gate with failure -> myui.Errored displays error card + Retry button.
			close(gate1)
			waitForSettingsAsync(t, tt, func() bool {
				_, ok := tt.Find(tc.errorLbl)
				return ok
			})
			if _, ok := tt.Find(tc.errorLbl); !ok {
				t.Fatalf("expected error boundary %q after failed fetch", tc.errorLbl)
			}

			// 3. Clear failure & click Retry -> reset() refetches and renders real panel.
			tr.setFail(tc.op, nil)
			tr.gateMu.Lock()
			delete(tr.gates, tc.op)
			tr.gateMu.Unlock()
			if err := tt.Click(tc.retryLbl); err != nil {
				t.Fatalf("click retry %q: %v", tc.retryLbl, err)
			}
			waitForSettingsAsync(t, tt, func() bool {
				_, ok := tt.Find(tc.panelLbl)
				return ok
			})
			if _, ok := tt.Find(tc.panelLbl); !ok {
				t.Fatalf("expected resolved panel %q after retry", tc.panelLbl)
			}

			// 4. Stamp bump with blocked fetch -> keeps content visible AND shows myui.IsPending pill.
			gate2 := tr.blockOp(tc.op)
			var bundle protocol.SliceBundle
			bundle.Ops.Seq = 2
			bundle.Ops.Stamps = tc.bumpStamps()
			sh.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
			sh.BumpSlice(protocol.SliceMaskOps)
			waitForSettingsAsync(t, tt, func() bool {
				_, ok := tt.Find(tc.pendingLbl)
				return ok
			})
			if _, ok := tt.Find(tc.pendingLbl); !ok {
				t.Fatalf("expected pending indicator %q during stamp refresh", tc.pendingLbl)
			}
			if _, ok := tt.Find(tc.panelLbl); !ok {
				t.Fatalf("expected existing panel %q to stay visible while pending", tc.panelLbl)
			}

			close(gate2)
			waitForSettingsAsync(t, tt, func() bool {
				_, pending := tt.Find(tc.pendingLbl)
				return !pending
			})
			assertNoReactiveIssues(t, tt)
		})
	}

	// Shell-level SettingsStatus (setting.get) myui.Loading -> myui.Errored -> Retry -> myui.IsPending.
	t.Run("settings-status", func(t *testing.T) {
		pg, sh, tr := newGatedHarness(t)
		op := protocol.OpSettingGet.Op()
		gate1 := tr.blockOp(op)
		tr.setFail(op, errors.New("settings rpc failed"))

		sh.Navigate("/settings/general")
		tt := myui.NewTester(sh.View, 1280, 900)
		defer tt.Close()
		tt.Frame()

		if _, ok := tt.Find("settings-async-loading-status"); !ok {
			t.Fatal("expected settings-async-loading-status while setting.get is blocked")
		}

		close(gate1)
		waitForSettingsAsync(t, tt, func() bool {
			_, ok := tt.Find("settings-async-error-status")
			return ok
		})
		if _, ok := tt.Find("settings-async-error-status"); !ok {
			t.Fatal("expected settings-async-error-status after failed setting.get")
		}

		tr.setFail(op, nil)
		tr.gateMu.Lock()
		delete(tr.gates, op)
		tr.gateMu.Unlock()
		if err := tt.Click("settings-async-retry-status"); err != nil {
			t.Fatalf("click settings-async-retry-status: %v", err)
		}
		waitForSettingsAsync(t, tt, func() bool {
			return pg.extra.profileDisplayName.Peek() == "Alice"
		})
		if got := pg.extra.profileDisplayName.Peek(); got != "Alice" {
			t.Fatalf("expected profile synced after retry, got %q", got)
		}

		gate2 := tr.blockOp(op)
		var bundle protocol.SliceBundle
		bundle.Ops.Seq = 2
		bundle.Ops.Stamps = protocol.DomainStamps{Settings: 1}
		sh.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
		sh.BumpSlice(protocol.SliceMaskOps)
		waitForSettingsAsync(t, tt, func() bool {
			_, ok := tt.Find("settings-async-pending-status")
			return ok
		})
		if _, ok := tt.Find("settings-async-pending-status"); !ok {
			t.Fatal("expected settings-async-pending-status during stamp refresh")
		}
		close(gate2)
		waitForSettingsAsync(t, tt, func() bool {
			_, pending := tt.Find("settings-async-pending-status")
			return !pending
		})
		assertNoReactiveIssues(t, tt)
	})

	// Shell-level ProviderStatus (provider.get) myui.Loading -> myui.Errored -> Retry -> myui.IsPending.
	t.Run("providers-status", func(t *testing.T) {
		pg, sh, tr := newGatedHarness(t)
		op := protocol.OpProviderGet.Op()
		gate1 := tr.blockOp(op)
		tr.setFail(op, errors.New("providers rpc failed"))

		sh.Navigate("/settings/providers")
		tt := myui.NewTester(sh.View, 1280, 900)
		defer tt.Close()
		tt.Frame()

		if _, ok := tt.Find("settings-async-loading-providers"); !ok {
			t.Fatal("expected settings-async-loading-providers while provider.get is blocked")
		}

		close(gate1)
		waitForSettingsAsync(t, tt, func() bool {
			_, ok := tt.Find("settings-async-error-providers")
			return ok
		})
		if _, ok := tt.Find("settings-async-error-providers"); !ok {
			t.Fatal("expected settings-async-error-providers after failed provider.get")
		}

		tr.setFail(op, nil)
		tr.gateMu.Lock()
		delete(tr.gates, op)
		tr.gateMu.Unlock()
		if err := tt.Click("settings-async-retry-providers"); err != nil {
			t.Fatalf("click settings-async-retry-providers: %v", err)
		}
		waitForSettingsAsync(t, tt, func() bool {
			return len(pg.extra.providerStore.Peek().Providers) > 0
		})
		if len(pg.extra.providerStore.Peek().Providers) == 0 {
			t.Fatal("expected providers hydrated after retry")
		}

		gate2 := tr.blockOp(op)
		var bundle protocol.SliceBundle
		bundle.Ops.Seq = 2
		bundle.Ops.Stamps = protocol.DomainStamps{Providers: 1}
		sh.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
		sh.BumpSlice(protocol.SliceMaskOps)
		waitForSettingsAsync(t, tt, func() bool {
			_, ok := tt.Find("settings-async-pending-providers")
			return ok
		})
		if _, ok := tt.Find("settings-async-pending-providers"); !ok {
			t.Fatal("expected settings-async-pending-providers during stamp refresh")
		}
		close(gate2)
		waitForSettingsAsync(t, tt, func() bool {
			_, pending := tt.Find("settings-async-pending-providers")
			return !pending
		})
		assertNoReactiveIssues(t, tt)
	})
}

func TestSettingsNestedRouterShellMountsSidebarOnce(t *testing.T) {
	pg, sh, _ := newMigrationHarness(t)
	router := myui.NewRouter("/settings/general")
	router.Transition = myui.PageNone
	sh.Store.Router = router
	sh.Navigate("/settings/general")

	shellMounts := 0
	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			router.View(func(r *myui.Route) {
				if r.Match("/settings/{section...}") {
					shellMounts++
					pg.RenderShell(sh, func() {
						r.View(func(sub *myui.Route) {
							switch {
							case sub.Match("/{section}"):
								pg.RenderSection(sh, sub.Param("section"))
							default:
								pg.RenderSection(sh, "general")
							}
						})
					})
				}
			})
		})
	}, 1280, 900)
	defer tt.Close()

	waitForSettingsAsync(t, tt, func() bool {
		_, ok := tt.Find("settings-general")
		return ok
	})
	if shellMounts != 1 {
		t.Fatalf("expected RenderShell mounted once, got %d", shellMounts)
	}

	// Focus search box inside the persistent sidebar.
	if err := tt.Focus("settings-search-input"); err != nil {
		t.Fatalf("focus settings-search-input: %v", err)
	}
	if !tt.Focused("settings-search-input") {
		t.Fatal("expected settings-search-input focused")
	}

	// Swap routes across multiple sections inside the nested myui.Router outlet.
	for _, step := range []struct {
		path      string
		wantTab   string
		wantPanel string
	}{
		{"/settings/github", "github", "settings-github-panel"},
		{"/settings/skills", "skills", "settings-skills-panel"},
		{"/settings/voice", "voice", "settings-voice-panel"},
		{"/settings/island-agents", "island-agents", "settings-island-agents-panel"},
		{"/settings/providers", "providers", "settings-providers"},
	} {
		sh.Navigate(step.path)
		waitForSettingsAsync(t, tt, func() bool {
			_, ok := tt.Find(step.wantPanel)
			return ok
		})
		if pg.ActiveTab(sh) != step.wantTab {
			t.Fatalf("route %s: pg.ActiveTab = %q, want %q", step.path, pg.ActiveTab(sh), step.wantTab)
		}
		if _, ok := tt.Find(step.wantPanel); !ok {
			t.Fatalf("route %s: expected panel %q", step.path, step.wantPanel)
		}
		// Sidebar search input MUST stay mounted and focused across section swaps.
		if !tt.Focused("settings-search-input") {
			t.Fatalf("route %s: settings-search-input lost focus (sidebar was rebuilt!)", step.path)
		}
	}

	// Also verify clicking a sidebar item updates the nested router cleanly.
	if err := tt.Click("settings-memory"); err != nil {
		t.Fatalf("click settings-memory: %v", err)
	}
	waitForSettingsAsync(t, tt, func() bool {
		_, ok := tt.Find("settings-memory-panel")
		return ok
	})
	if pg.ActiveTab(sh) != "memory" || router.Location() != "/settings/memory" {
		t.Fatalf("sidebar click: pg.ActiveTab=%q router.Location()=%q, want memory / /settings/memory", pg.ActiveTab(sh), router.Location())
	}
	if shellMounts != 1 {
		t.Fatalf("expected RenderShell to mount exactly once across all route swaps, got %d", shellMounts)
	}

	assertNoReactiveIssues(t, tt)
}

func TestSettingsPageRenderUsesNestedRouterOutlet(t *testing.T) {
	pg, sh, _ := newMigrationHarness(t)
	sh.Navigate("/settings/general")

	tt := myui.NewTester(sh.View, 1280, 900)
	defer tt.Close()

	waitForSettingsAsync(t, tt, func() bool {
		_, ok := tt.Find("settings-general")
		return ok
	})

	if err := tt.Focus("settings-search-input"); err != nil {
		t.Fatalf("focus settings-search-input: %v", err)
	}
	if !tt.Focused("settings-search-input") {
		t.Fatal("expected settings-search-input focused")
	}

	for _, step := range []struct {
		path      string
		wantTab   string
		wantPanel string
	}{
		{"/settings/models", "models", "settings-models"},
		{"/settings/providers", "providers", "settings-providers"},
		{"/settings/github", "github", "settings-github-panel"},
		{"/settings/connectors", "connectors", "settings-connectors"},
	} {
		sh.Navigate(step.path)
		waitForSettingsAsync(t, tt, func() bool {
			_, ok := tt.Find(step.wantPanel)
			return ok
		})
		if pg.ActiveTab(sh) != step.wantTab {
			t.Fatalf("route %s: pg.ActiveTab = %q, want %q", step.path, pg.ActiveTab(sh), step.wantTab)
		}
		if _, ok := tt.Find(step.wantPanel); !ok {
			t.Fatalf("route %s: expected panel %q", step.path, step.wantPanel)
		}
		if !tt.Focused("settings-search-input") {
			t.Fatalf("route %s: settings-search-input lost focus across pg.Render nested router swap", step.path)
		}
	}

	assertNoReactiveIssues(t, tt)
}

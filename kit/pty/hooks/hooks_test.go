package hooks_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/kit/pty/hooks"
)

func TestDefaultConfigAllHooksOff(t *testing.T) {
	var cfg hooks.TerminalHooksConfig
	if cfg.IsWorkspaceHookEnabled("/work/repo", "idegraph") {
		t.Fatal("idegraph must be off by default")
	}
	resolved := cfg.ResolveForTab("/work/repo", hooks.TabHookOverrides{})
	if !resolved.IsEmpty() {
		t.Fatalf("expected empty resolved hooks, got %+v", resolved)
	}
	if vars := resolved.ScopedEnvVars(); len(vars) != 0 {
		t.Fatalf("expected no scoped env vars, got %+v", vars)
	}
}

func TestWorkspaceAndTabTogglesComposeAndNormalize(t *testing.T) {
	var cfg hooks.TerminalHooksConfig
	repo := filepath.Join(string(filepath.Separator), "work", "alpha")
	repoTrailing := repo + string(filepath.Separator)

	cfg.SetWorkspaceHookEnabled(repoTrailing, "idegraph", true)
	if !cfg.IsWorkspaceHookEnabled(repo, "idegraph") {
		t.Fatal("expected normalized workspace key to match")
	}

	inherited := cfg.ResolveForTab(repo, hooks.TabHookOverrides{})
	if !slices.Equal(inherited.ActiveIDs(), []string{"idegraph"}) {
		t.Fatalf("unexpected active ids: %v", inherited.ActiveIDs())
	}
	if inherited.Active[0].Source != hooks.HookSourceWorkspace {
		t.Fatalf("expected workspace source, got %v", inherited.Active[0].Source)
	}

	var tabOff hooks.TabHookOverrides
	tabOff.SetEnabled("idegraph", true, false)
	if tabOff.IsEmpty() {
		t.Fatal("expected tabOff non-empty")
	}
	if resolvedOff := cfg.ResolveForTab(repo, tabOff); !resolvedOff.IsEmpty() {
		t.Fatalf("expected disabled hook, got %+v", resolvedOff)
	}

	tabOff.SetEnabled("idegraph", true, true)
	if !tabOff.IsEmpty() {
		t.Fatal("matching workspace default must clear override")
	}

	cfg.SetWorkspaceHookEnabled(repo, "idegraph", false)
	var tabOn hooks.TabHookOverrides
	tabOn.SetEnabled("idegraph", false, true)
	resolvedOn := cfg.ResolveForTab(repo, tabOn)
	if !slices.Equal(resolvedOn.ActiveIDs(), []string{"idegraph"}) {
		t.Fatalf("unexpected active ids: %v", resolvedOn.ActiveIDs())
	}
	if resolvedOn.Active[0].Source != hooks.HookSourceTab {
		t.Fatalf("expected tab source, got %v", resolvedOn.Active[0].Source)
	}

	vars := resolvedOn.ScopedEnvVars()
	want := []hooks.EnvVar{
		{Key: hooks.EnvIdegraphHook, Value: "1"},
		{Key: hooks.EnvIdegraphScoped, Value: "1"},
		{Key: hooks.EnvIdegraphWorkspace, Value: repo},
		{Key: hooks.EnvActiveHooks, Value: "idegraph"},
		{Key: hooks.EnvHookIdegraph, Value: "1"},
	}
	for _, kv := range want {
		if !slices.Contains(vars, kv) {
			t.Fatalf("missing expected env var %+v in %+v", kv, vars)
		}
	}
}

func TestCustomHookRoundTripsAndRejectsReservedKeys(t *testing.T) {
	var cfg hooks.TerminalHooksConfig
	id, ok := cfg.UpsertCustomHook(hooks.TerminalHookTemplate{
		ID:          "My Tool!",
		Label:       "My Tool",
		Description: "Custom dev hook",
		Env: map[string]string{
			"MY_TOOL_MODE": "scoped",
			"PATH":         "/evil",
			"ZDOTDIR":      "/evil",
		},
		PrependPathDirs: []string{"/opt/my-tool/bin"},
		Shims: []hooks.PathShimSpec{
			{Name: "../escape", Script: "#!/bin/sh\necho bad\n"},
			{Name: "my-tool", Script: "#!/bin/sh\necho CUSTOM_SHIM_OK\n"},
		},
		ZshScript: "export MY_ZSH_HOOK=active\n",
	})
	if !ok || id != "my-tool" {
		t.Fatalf("unexpected id=%q ok=%v", id, ok)
	}

	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded hooks.TerminalHooksConfig
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(decoded.CustomHooks) != 1 || !decoded.CustomHooks[0].Equal(cfg.CustomHooks[0]) {
		t.Fatalf("round-trip mismatch: %+v vs %+v", decoded, cfg)
	}

	var tab hooks.TabHookOverrides
	tab.SetEnabled("my-tool", false, true)
	resolved := decoded.ResolveForTab("", tab)
	vars := resolved.ScopedEnvVars()
	if !slices.Contains(vars, hooks.EnvVar{Key: "MY_TOOL_MODE", Value: "scoped"}) {
		t.Fatalf("missing MY_TOOL_MODE in %+v", vars)
	}
	for _, kv := range vars {
		if kv.Key == "PATH" || kv.Key == "ZDOTDIR" {
			t.Fatalf("reserved key leaked: %+v", kv)
		}
	}
	if hooks.IsValidShimName("../escape") || !hooks.IsValidShimName("my-tool") {
		t.Fatal("shim name validation failed")
	}
}

func TestShellIntegrationScripts(t *testing.T) {
	for _, tc := range []struct {
		path string
		kind hooks.ShellKind
	}{
		{"/bin/zsh", hooks.ShellZsh},
		{"-zsh", hooks.ShellZsh},
		{"/usr/bin/bash", hooks.ShellBash},
		{"/opt/homebrew/bin/fish", hooks.ShellFish},
		{"pwsh.exe", hooks.ShellPwsh},
		{"powershell.exe", hooks.ShellPwsh},
		{"/bin/sh", hooks.ShellUnknown},
	} {
		if got := hooks.DetectShellKind(tc.path); got != tc.kind {
			t.Errorf("DetectShellKind(%q) = %q, want %q", tc.path, got, tc.kind)
		}
	}

	for _, kind := range []hooks.ShellKind{hooks.ShellZsh, hooks.ShellBash, hooks.ShellFish, hooks.ShellPwsh} {
		script := hooks.ShellIntegrationScript(kind)
		if !strings.Contains(script, "133;A") || !strings.Contains(script, "133;B") || !strings.Contains(script, "133;D") {
			t.Errorf("shell %s script missing OSC 133 marks", kind)
		}
		if !strings.Contains(script, "]7;file://") {
			t.Errorf("shell %s script missing OSC 7 cwd reporting", kind)
		}
	}

	status := hooks.StatusFromResolved(
		hooks.ResolvedTerminalHooks{},
		hooks.ResolvedTerminalHooks{
			Active: []hooks.ActiveHookInfo{
				{ID: "idegraph", Label: "idegraph", Source: hooks.HookSourceTab},
				{ID: "extra", Label: "extra", Source: hooks.HookSourceWorkspace},
			},
			Templates: []hooks.TerminalHookTemplate{hooks.PresetIdegraph.Template()},
		},
	)
	if !status.PendingRestart {
		t.Fatal("expected pending restart when desired differs from active")
	}
	label, ok := hooks.HookBadgeLabel(status)
	if !ok || label != "idegraph +1" {
		t.Fatalf("unexpected badge label %q ok=%v", label, ok)
	}
	if csv := hooks.HookNamesCSV(status.DesiredHooks); csv != "idegraph, extra" {
		t.Fatalf("unexpected csv %q", csv)
	}
	if hooks.ClassifyHookToggleAction(true, true) != hooks.HookActionPendingRestart {
		t.Fatal("expected PendingRestart when foreground process running")
	}
	if hooks.ClassifyHookToggleAction(true, false) != hooks.HookActionRespawnNow {
		t.Fatal("expected RespawnNow when idle")
	}
}

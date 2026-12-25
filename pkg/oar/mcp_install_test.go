package oar

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/pkg/oar/mcp"
)

func testStdioHostCfg(name, cmd string, args ...string) HostMCPConfig {
	return HostMCPConfig{
		Name: name,
		Transport: HostMCPTransport{
			Type:    HostTransportStdio,
			Command: cmd,
			Args:    args,
			Env:     map[string]string{},
		},
	}
}

func withHostEnv(cfg HostMCPConfig, k, v string) HostMCPConfig {
	if cfg.Transport.Env == nil {
		cfg.Transport.Env = map[string]string{}
	}
	cfg.Transport.Env[k] = v
	return cfg
}

func TestMcpHostIdParseAndDisplayRoundTrip(t *testing.T) {
	for _, host := range AllMcpHostIds {
		parsed, ok := parseMcpHostId(host.String())
		if !ok || parsed != host {
			t.Fatalf("ParseMcpHostId(%q) = (%q, %v), want %q", host.String(), parsed, ok, host)
		}
	}
	for raw, want := range map[string]MCPHostID{
		"agy":             McpHostAntigravity,
		"acp:antigravity": McpHostAntigravity,
		"claude-code":     McpHostClaude,
	} {
		got, ok := parseMcpHostId(raw)
		if !ok || got != want {
			t.Fatalf("ParseMcpHostId(%q) = (%q, %v), want %q", raw, got, ok, want)
		}
	}
	if _, ok := parseMcpHostId("unknown"); ok {
		t.Fatalf("expected unknown host to fail parse")
	}
}

func TestMcpInstallFullLifecycleAcrossAllHosts(t *testing.T) {
	home := t.TempDir()
	legacyStdio := withHostEnv(
		testStdioHostCfg("vibevalley", "/usr/local/bin/vibevalley", "mcp", "--channel", "alpha"),
		"VIBEVALLEY_CHANNEL", "alpha",
	)
	desiredHTTP := mcp.NewStreamableHTTPConfig("vibevalley", "http://127.0.0.1:8789/mcp", true).
		WithHeader("Authorization", "Bearer tok-123").
		WithHeader("MCP-Protocol-Version", mcp.ProtocolStateless)
	driftedHTTP := mcp.NewStreamableHTTPConfig("vibevalley", "http://127.0.0.1:8790/mcp", true).
		WithHeader("Authorization", "Bearer tok-123").
		WithHeader("MCP-Protocol-Version", mcp.ProtocolStateless)

	store := userMcpStore(home, false)
	desiredHostCfg := hostMcpConfigFromServerConfig(&desiredHTTP)
	driftedHostCfg := hostMcpConfigFromServerConfig(&driftedHTTP)
	for _, host := range AllMcpHostIds {
		rep := store.probeReport(host, &desiredHostCfg)
		if rep.State.Kind != McpStateNotInstalled || rep.Installed || rep.SupportsStdio || !rep.SupportsHTTP {
			t.Fatalf("unexpected initial report for %s: %+v", rep.ID, rep)
		}
	}

	for _, host := range AllMcpHostIds {
		if _, err := upsertHostMcpEntryIn(home, host, nil, &legacyStdio, true); err != nil {
			t.Fatalf("upsert legacy stdio on %s: %v", host, err)
		}
		if runtime.GOOS != "windows" {
			info, err := os.Stat(host.ConfigPath(home))
			if err != nil {
				t.Fatal(err)
			}
			if mode := info.Mode().Perm(); mode != 0o600 {
				t.Fatalf("host=%s wrote mode %o, want 0600", host, mode)
			}
		}

		drift := store.probeReport(host, &desiredHostCfg)
		if drift.State.Kind != McpStateOutdated || drift.State.Current == nil || drift.State.Current.Type != HostTransportStdio || !strings.Contains(drift.State.Reason, "legacy stdio") {
			t.Fatalf("host=%s expected legacy stdio outdated, got %+v", host, drift.State)
		}

		installed, err := store.install(host, &desiredHTTP, false)
		if err != nil {
			t.Fatalf("install http on %s: %v", host, err)
		}
		wantTransport := hostMcpTransportFromSpec(desiredHTTP.Transport)
		if installed.State.Kind != McpStateInstalled || installed.State.Transport == nil || !installed.State.Transport.Equal(wantTransport) {
			t.Fatalf("host=%s expected installed %+v, got %+v", host, wantTransport, installed.State)
		}

		urlDrift := store.probeReport(host, &driftedHostCfg)
		if urlDrift.State.Kind != McpStateOutdated || !strings.Contains(urlDrift.State.Reason, "url differs") {
			t.Fatalf("host=%s expected url drift, got %+v", host, urlDrift.State)
		}

		removed, err := store.uninstall(host, "vibevalley")
		if err != nil {
			t.Fatalf("uninstall on %s: %v", host, err)
		}
		if removed.State.Kind != McpStateNotInstalled {
			t.Fatalf("host=%s expected NotInstalled after uninstall, got %+v", host, removed.State)
		}
		if st := store.probeReport(host, &desiredHostCfg).State.Kind; st != McpStateNotInstalled {
			t.Fatalf("host=%s expected NotInstalled, got %s", host, st)
		}
	}
}

func TestMcpInstallPreservesSiblingsAndSettingsInJSONHosts(t *testing.T) {
	home := t.TempDir()

	agyPath := McpHostAntigravity.ConfigPath(home)
	_ = os.MkdirAll(filepath.Dir(agyPath), 0o700)
	_ = os.WriteFile(agyPath, []byte(`{
  "customFlag": true,
  "mcpServers": {
    "github": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-github"],
      "env": { "GITHUB_TOKEN": "keep-me" }
    }
  }
}
`), 0o600)

	claudePath := McpHostClaude.ConfigPath(home)
	_ = os.WriteFile(claudePath, []byte(`{
  "numStartups": 42,
  "projects": { "/work/demo": { "allowedTools": ["Read"] } },
  "mcpServers": {
    "postgres": {
      "type": "http",
      "url": "http://127.0.0.1:9999/mcp",
      "headers": { "X-Custom": "yes" }
    }
  }
}
`), 0o600)

	cursorPath := McpHostCursor.ConfigPath(home)
	_ = os.MkdirAll(filepath.Dir(cursorPath), 0o700)
	_ = os.WriteFile(cursorPath, []byte(`{
  "mcpServers": {
    "linear": { "url": "https://mcp.linear.app/mcp" }
  }
}
`), 0o600)

	vv := mcp.NewStreamableHTTPConfig("vibevalley", "http://127.0.0.1:8789/mcp", true).
		WithHeader("Authorization", "Bearer vv-token")

	store := userMcpStore(home, false)
	for _, host := range []MCPHostID{McpHostAntigravity, McpHostClaude, McpHostCursor} {
		rep, err := store.install(host, &vv, false)
		if err != nil || rep.State.Kind != McpStateInstalled {
			t.Fatalf("install on %s failed: rep=%+v err=%v", host, rep, err)
		}
	}

	rawClaude, _ := os.ReadFile(claudePath)
	var claudeDoc struct {
		NumStartups int `json:"numStartups"`
		McpServers  map[string]struct {
			Type    string            `json:"type"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(rawClaude, &claudeDoc); err != nil {
		t.Fatal(err)
	}
	if claudeDoc.NumStartups != 42 ||
		claudeDoc.McpServers["postgres"].URL != "http://127.0.0.1:9999/mcp" ||
		claudeDoc.McpServers["vibevalley"].Type != "http" ||
		claudeDoc.McpServers["vibevalley"].Headers["Authorization"] != "Bearer vv-token" {
		t.Fatalf("unexpected claude doc: %+v", claudeDoc)
	}

	for _, host := range []MCPHostID{McpHostAntigravity, McpHostClaude, McpHostCursor} {
		if _, err := store.uninstall(host, "vibevalley"); err != nil {
			t.Fatal(err)
		}
	}
	rawAgy, _ := os.ReadFile(agyPath)
	if !strings.Contains(string(rawAgy), `"customFlag": true`) || !strings.Contains(string(rawAgy), `"keep-me"`) || strings.Contains(string(rawAgy), `"vibevalley"`) {
		t.Fatalf("unexpected agy after uninstall: %s", rawAgy)
	}
}

func TestMcpInstallPreservesCodexTomlCommentsAndMultilineDecoys(t *testing.T) {
	home := t.TempDir()
	codexPath := McpHostCodex.ConfigPath(home)
	_ = os.MkdirAll(filepath.Dir(codexPath), 0o700)

	original := `# Top comment stays intact
developer_instructions = """
# Not a comment
[mcp_servers.vibevalley]
command = "decoy"
"""

[mcp_servers.other]
command = "python3"
args = ["-c", "print('ok')"]
note = '''
[mcp_servers.vibevalley]
url = "http://127.0.0.1:9999/fake"
'''

[mcp_servers.other.env]
MULTILINE = """
line one
[not.a.table]
line two
"""
`
	if err := os.WriteFile(codexPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}

	desired := mcp.NewStreamableHTTPConfig("vibevalley", "http://127.0.0.1:8789/mcp", true).
		WithHeader("X-Keep", "line1\nline2\n# keep")
	store := userMcpStore(home, false)
	desiredHostCfg := hostMcpConfigFromServerConfig(&desired)
	if st := store.probeReport(McpHostCodex, &desiredHostCfg).State.Kind; st != McpStateNotInstalled {
		t.Fatalf("decoy inside multiline string must not match: got %s", st)
	}

	installed, err := store.install(McpHostCodex, &desired, false)
	if err != nil {
		t.Fatal(err)
	}
	wantTr := hostMcpTransportFromSpec(desired.Transport)
	if installed.State.Kind != McpStateInstalled || !installed.State.Transport.Equal(wantTr) {
		t.Fatalf("unexpected install state: %+v", installed.State)
	}
	afterInstall, _ := os.ReadFile(codexPath)
	for _, needle := range []string{"# Top comment stays intact", `command = "decoy"`, `url = "http://127.0.0.1:9999/fake"`, "[not.a.table]"} {
		if !strings.Contains(string(afterInstall), needle) {
			t.Fatalf("missing %q after install:\n%s", needle, afterInstall)
		}
	}

	otherTr, found, err := hostDocGet(McpHostCodex, codexPath, "other")
	if err != nil || !found || otherTr.Command != "python3" || !strings.Contains(otherTr.Env["MULTILINE"], "[not.a.table]") {
		t.Fatalf("sibling corrupted: found=%v err=%v tr=%+v", found, err, otherTr)
	}

	removed, err := store.uninstall(McpHostCodex, "vibevalley")
	if err != nil || removed.State.Kind != McpStateNotInstalled {
		t.Fatalf("uninstall failed: rep=%+v err=%v", removed, err)
	}
	afterRemove, _ := os.ReadFile(codexPath)
	if !strings.Contains(string(afterRemove), `command = "decoy"`) || !strings.Contains(string(afterRemove), `url = "http://127.0.0.1:9999/fake"`) {
		t.Fatalf("decoy multiline content damaged on remove:\n%s", afterRemove)
	}
}

func TestMcpInstallRefusesCorruptConfigAndRendersSnippets(t *testing.T) {
	home := t.TempDir()
	claudePath := McpHostClaude.ConfigPath(home)
	_ = os.WriteFile(claudePath, []byte("{ not valid json"), 0o600)

	cfg := mcp.NewStreamableHTTPConfig("vibevalley", "http://127.0.0.1:8789/mcp", true)
	store := userMcpStore(home, false)
	_, err := store.install(McpHostClaude, &cfg, false)
	var me *MCPInstallError
	if err == nil || !strings.Contains(err.Error(), "invalid config") {
		t.Fatalf("expected InvalidConfig error, got %v", err)
	}
	_ = me
	raw, _ := os.ReadFile(claudePath)
	if string(raw) != "{ not valid json" {
		t.Fatalf("corrupt file must not be overwritten")
	}
	hostCfg := hostMcpConfigFromServerConfig(&cfg)
	if st := store.probeReport(McpHostClaude, &hostCfg).State.Kind; st != McpStateUnsupported {
		t.Fatalf("expected Unsupported on corrupt config, got %s", st)
	}

	// RenderMCPSnippet across all 4 hosts.
	if s := RenderMCPSnippet(McpHostClaude, &cfg); !strings.Contains(s, `"type": "http"`) || !strings.Contains(s, `"url": "http://127.0.0.1:8789/mcp"`) {
		t.Fatalf("unexpected claude snippet: %s", s)
	}
	if s := RenderMCPSnippet(McpHostCursor, &cfg); strings.Contains(s, `"type"`) || !strings.Contains(s, `"url": "http://127.0.0.1:8789/mcp"`) {
		t.Fatalf("unexpected cursor snippet: %s", s)
	}
	if s := RenderMCPSnippet(McpHostAntigravity, &cfg); !strings.Contains(s, `"httpUrl": "http://127.0.0.1:8789/mcp"`) {
		t.Fatalf("unexpected agy snippet: %s", s)
	}
	if s := RenderMCPSnippet(McpHostCodex, &cfg); !strings.Contains(s, "[mcp_servers.vibevalley]") || !strings.Contains(s, `url = "http://127.0.0.1:8789/mcp"`) {
		t.Fatalf("unexpected codex snippet: %s", s)
	}
}

func TestMcpHostInventoryCRUDAndEnableToggleAndProjectScope(t *testing.T) {
	home := t.TempDir()
	for _, host := range AllMcpHostIds {
		list, err := listHostMcpServersIn(home, host)
		if err != nil || len(list) != 0 {
			t.Fatalf("host=%s expected empty list, got %v err=%v", host, list, err)
		}
	}

	// Claude root disabledMcpServers
	claudePath := McpHostClaude.ConfigPath(home)
	_ = os.WriteFile(claudePath, []byte(`{
  "numStartups": 7,
  "disabledMcpServers": ["sentry"],
  "mcpServers": {
    "sentry": { "type": "http", "url": "https://mcp.sentry.dev/mcp" }
  }
}`), 0o600)
	cl, err := listHostMcpServersIn(home, McpHostClaude)
	if err != nil || len(cl) != 1 || cl[0].Name != "sentry" || cl[0].Enabled {
		t.Fatalf("unexpected claude list: %+v err=%v", cl, err)
	}
	en, err := setHostMcpServerEnabledIn(home, McpHostClaude, "sentry", true)
	if err != nil || !en.Enabled {
		t.Fatalf("expected enabled sentry, got %+v err=%v", en, err)
	}

	for _, host := range AllMcpHostIds {
		entry := withHostEnv(testStdioHostCfg("context7", "npx", "-y", "@upstash/context7-mcp"), "API_KEY", "k1")
		created, err := upsertHostMcpEntryIn(home, host, nil, &entry, true)
		if err != nil || !created.Enabled {
			t.Fatalf("host=%s create failed: %+v err=%v", host, created, err)
		}
		dis, err := setHostMcpServerEnabledIn(home, host, "context7", false)
		if err != nil || dis.Enabled {
			t.Fatalf("host=%s disable failed: %+v err=%v", host, dis, err)
		}
		reen, err := setHostMcpServerEnabledIn(home, host, "context7", true)
		if err != nil || !reen.Enabled {
			t.Fatalf("host=%s re-enable failed: %+v err=%v", host, reen, err)
		}
		prev := "context7"
		renamedCfg := mcp.NewStreamableHTTPConfig("context7-http", "https://mcp.context7.com/mcp", true).
			WithHeader("Authorization", "Bearer tok")
		renamedHC := hostMcpConfigFromServerConfig(&renamedCfg)
		renamed, err := upsertHostMcpEntryIn(home, host, &prev, &renamedHC, false)
		if err != nil || renamed.Name != "context7-http" || renamed.Enabled {
			t.Fatalf("host=%s rename failed: %+v err=%v", host, renamed, err)
		}
		if err := removeHostMcpServerIn(home, host, "context7-http"); err != nil {
			t.Fatalf("host=%s remove failed: %v", host, err)
		}
		if _, err := setHostMcpServerEnabledIn(home, host, "does-not-exist", true); err == nil {
			t.Fatalf("host=%s expected ServerNotFound error", host)
		}
	}

	// Project-scoped install + .git/info/exclude + legacy global detection
	projHome := t.TempDir()
	repo := t.TempDir()
	_ = os.MkdirAll(filepath.Join(repo, ".git", "info"), 0o700)
	desired := mcp.NewStreamableHTTPConfig("vibevalley", "http://127.0.0.1:8790/mcp", true)

	for _, host := range AllMcpHostIds {
		rep, err := installProjectMcpHostIn(&projHome, repo, host, &desired, true, false)
		if err != nil || rep.State.Kind != McpStateInstalled {
			t.Fatalf("project install host=%s failed: %+v err=%v", host, rep, err)
		}
		if pathExists(host.ConfigPath(projHome)) {
			t.Fatalf("$HOME must never be written by project install (%s)", host)
		}
	}
	// Idempotent exclude check.
	if _, err := installProjectMcpHostIn(&projHome, repo, McpHostClaude, &desired, true, false); err != nil {
		t.Fatal(err)
	}
	excludeRaw, _ := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	excludeLines := strings.Split(string(excludeRaw), "\n")
	for _, host := range AllMcpHostIds {
		rel := host.ProjectConfigRelPath()
		count := 0
		for _, l := range excludeLines {
			if strings.TrimSpace(l) == rel {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("expected 1 exclude line for %s, got %d in %q", rel, count, string(excludeRaw))
		}
	}

	// Legacy global detection & cleanup.
	legacy := testStdioHostCfg("vibevalley", "vibevalley", "mcp")
	sibling := testStdioHostCfg("github", "npx", "-y", "@modelcontextprotocol/server-github")
	for _, host := range []MCPHostID{McpHostClaude, McpHostCodex} {
		_, _ = upsertHostMcpEntryIn(projHome, host, nil, &sibling, true)
		_, _ = upsertHostMcpEntryIn(projHome, host, nil, &legacy, true)
	}
	detected := detectLegacyGlobalMcpHostsIn(projHome, "vibevalley")
	if !slices.Equal(detected, []MCPHostID{McpHostClaude, McpHostCodex}) {
		t.Fatalf("unexpected legacy detected: %v", detected)
	}
	for _, host := range detected {
		if err := removeHostMcpServerIn(projHome, host, "vibevalley"); err != nil {
			t.Fatal(err)
		}
	}
	if rem := detectLegacyGlobalMcpHostsIn(projHome, "vibevalley"); len(rem) != 0 {
		t.Fatalf("expected empty after cleanup, got %v", rem)
	}
	for _, host := range []MCPHostID{McpHostClaude, McpHostCodex} {
		srvs, err := listHostMcpServersIn(projHome, host)
		if err != nil || len(srvs) != 1 || srvs[0].Name != "github" {
			t.Fatalf("sibling must survive cleanup on %s: %+v err=%v", host, srvs, err)
		}
	}
}

func TestMcpHostPiConfigPathsAndEnabledField(t *testing.T) {
	for _, alias := range []string{"pi", "pi-agent", "pi-coding-agent"} {
		got, ok := parseMcpHostId(alias)
		if !ok || got != McpHostPi {
			t.Fatalf("ParseMcpHostId(%q) = (%q, %v), want %q", alias, got, ok, McpHostPi)
		}
	}

	home := t.TempDir()
	repo := t.TempDir()
	if got := McpHostPi.ConfigPath(home); !strings.HasSuffix(filepath.ToSlash(got), "/.pi/agent/mcp.json") {
		t.Fatalf("unexpected Pi user config path: %q", got)
	}
	if got := McpHostPi.ProjectConfigPath(repo); !strings.HasSuffix(filepath.ToSlash(got), "/.pi/mcp.json") {
		t.Fatalf("unexpected Pi project config path: %q", got)
	}

	cfg := mcp.NewStreamableHTTPConfig("vibevalley", "http://127.0.0.1:8789/mcp", true).
		WithHeader("Authorization", "!echo Bearer test")

	rep, err := installProjectMcpHostIn(&home, repo, McpHostPi, &cfg, false, false)
	if err != nil {
		t.Fatalf("InstallProjectMcpHostIn(pi): %v", err)
	}
	if rep.State.Kind != McpStateInstalled {
		t.Fatalf("expected installed, got %+v", rep.State)
	}

	// Verify user-level toggle writes Pi's native `"enabled": false` instead of `"disabled": true`.
	piHC := hostMcpConfigFromServerConfig(&cfg)
	if _, err := upsertHostMcpEntryIn(home, McpHostPi, nil, &piHC, true); err != nil {
		t.Fatalf("UpsertHostMcpEntryIn(pi): %v", err)
	}
	disabledSrv, err := setHostMcpServerEnabledIn(home, McpHostPi, "vibevalley", false)
	if err != nil || disabledSrv.Enabled {
		t.Fatalf("SetHostMcpServerEnabledIn(pi, false): srv=%+v err=%v", disabledSrv, err)
	}
	rawBytes, err := os.ReadFile(McpHostPi.ConfigPath(home))
	if err != nil {
		t.Fatalf("read Pi mcp.json: %v", err)
	}
	raw := string(rawBytes)
	if !strings.Contains(raw, `"enabled": false`) || strings.Contains(raw, `"disabled"`) {
		t.Fatalf("Pi mcp.json must use enabled:false rather than disabled:true, got:\n%s", raw)
	}
	if !strings.Contains(raw, `"!echo Bearer test"`) {
		t.Fatalf("Pi mcp.json must preserve dynamic !command header, got:\n%s", raw)
	}
}

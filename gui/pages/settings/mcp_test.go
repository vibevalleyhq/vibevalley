package settings

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type mcpSettingsTestTransport struct {
	mu        sync.Mutex
	repoDir   string
	bundle    protocol.SliceBundle
	installed map[protocol.McpHostId]bool
	servers   map[protocol.McpHostId][]protocol.McpServerEntry
	calls     []connectorRPCCall
}

func newMcpSettingsTestTransport(t *testing.T) *mcpSettingsTestTransport {
	t.Helper()
	return &mcpSettingsTestTransport{
		repoDir:   t.TempDir(),
		bundle:    protocol.SliceBundle{Seq: 1},
		installed: map[protocol.McpHostId]bool{},
		servers:   map[protocol.McpHostId][]protocol.McpServerEntry{},
	}
}

func (tr *mcpSettingsTestTransport) Call(_ context.Context, op string, payload json.RawMessage) (bridge.CallReply, error) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.calls = append(tr.calls, connectorRPCCall{
		Op:      op,
		Payload: append(json.RawMessage(nil), payload...),
	})
	tr.bundle.Seq++
	encode := func(v any) (bridge.CallReply, error) {
		raw, err := json.Marshal(v)
		return bridge.CallReply{Seq: tr.bundle.Seq, Payload: raw}, err
	}
	httpURL := "http://127.0.0.1:49999/mcp"

	hostInfo := func(h protocol.McpHostId, repo string) protocol.McpHostInfo {
		cfgPath := filepath.Join(repo, "."+string(h), "mcp.json")
		st := protocol.McpInstallStatusNotInstalled()
		if tr.installed[h] {
			st = protocol.McpInstallStatusInstalled(protocol.McpServerTransportKindStreamableHttp)
		}
		snip := `{"mcpServers":{"vibevalley":{"type":"http","url":"` + httpURL + `"}}}`
		return protocol.McpHostInfo{
			Id:           h,
			Label:        string(h),
			Installed:    tr.installed[h],
			ConfigPath:   &cfgPath,
			Status:       st,
			SupportsHttp: true,
			HttpSnippet:  &snip,
		}
	}

	switch op {
	case protocol.EndpointRuntimeMcpList.Op():
		var in protocol.McpListInput
		_ = json.Unmarshal(payload, &in)
		repo := tr.repoDir
		if in.RepoPath != nil && *in.RepoPath != "" {
			repo = *in.RepoPath
		}
		var hosts []protocol.McpHostInfo
		for _, h := range protocol.AllMcpHostIds {
			hosts = append(hosts, hostInfo(h, repo))
		}
		return encode(protocol.McpListResult{
			ServerName: "vibevalley",
			HttpUrl:    &httpURL,
			RepoPath:   &repo,
			Hosts:      hosts,
		})
	case protocol.EndpointRuntimeMcpInstall.Op():
		var in protocol.McpInstallInput
		_ = json.Unmarshal(payload, &in)
		repo := tr.repoDir
		if in.RepoPath != nil && *in.RepoPath != "" {
			repo = *in.RepoPath
		}
		tr.installed[in.Host] = true
		return encode(hostInfo(in.Host, repo))
	case protocol.EndpointRuntimeMcpUninstall.Op():
		var in protocol.McpUninstallInput
		_ = json.Unmarshal(payload, &in)
		repo := tr.repoDir
		if in.RepoPath != nil && *in.RepoPath != "" {
			repo = *in.RepoPath
		}
		tr.installed[in.Host] = false
		return encode(hostInfo(in.Host, repo))
	case protocol.EndpointRuntimeMcpServerList.Op():
		var in protocol.McpServerListInput
		_ = json.Unmarshal(payload, &in)
		cfg := filepath.Join(tr.repoDir, "."+string(in.Host), "mcp.json")
		return encode(protocol.McpServerListResult{
			Host:       in.Host,
			ConfigPath: &cfg,
			Servers:    append([]protocol.McpServerEntry(nil), tr.servers[in.Host]...),
		})
	case protocol.EndpointRuntimeMcpServerSave.Op():
		var in protocol.McpServerSaveInput
		_ = json.Unmarshal(payload, &in)
		cfg := filepath.Join(tr.repoDir, "."+string(in.Host), "mcp.json")
		entry := protocol.McpServerEntry{
			Host:       in.Host,
			Name:       in.Name,
			Transport:  in.Transport,
			Command:    in.Command,
			Args:       in.Args,
			Env:        in.Env,
			Url:        in.Url,
			Headers:    in.Headers,
			Enabled:    in.Enabled,
			ConfigPath: cfg,
		}
		var updated []protocol.McpServerEntry
		for _, cur := range tr.servers[in.Host] {
			if cur.Name != in.Name {
				updated = append(updated, cur)
			}
		}
		updated = append(updated, entry)
		tr.servers[in.Host] = updated
		return encode(protocol.McpServerListResult{Host: in.Host, ConfigPath: &cfg, Servers: updated})
	case protocol.EndpointRuntimeMcpServerToggle.Op():
		var in protocol.McpServerToggleInput
		_ = json.Unmarshal(payload, &in)
		cfg := filepath.Join(tr.repoDir, "."+string(in.Host), "mcp.json")
		for i := range tr.servers[in.Host] {
			if tr.servers[in.Host][i].Name == in.Name {
				tr.servers[in.Host][i].Enabled = in.Enabled
			}
		}
		return encode(protocol.McpServerListResult{Host: in.Host, ConfigPath: &cfg, Servers: tr.servers[in.Host]})
	case protocol.EndpointRuntimeMcpServerRemove.Op():
		var in protocol.McpServerRemoveInput
		_ = json.Unmarshal(payload, &in)
		cfg := filepath.Join(tr.repoDir, "."+string(in.Host), "mcp.json")
		var kept []protocol.McpServerEntry
		for _, cur := range tr.servers[in.Host] {
			if cur.Name != in.Name {
				kept = append(kept, cur)
			}
		}
		tr.servers[in.Host] = kept
		return encode(protocol.McpServerListResult{Host: in.Host, ConfigPath: &cfg, Servers: kept})
	}
	return encode(struct{}{})
}

func (tr *mcpSettingsTestTransport) SnapshotBundle() protocol.SliceBundle {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return tr.bundle
}

func (tr *mcpSettingsTestTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func TestSettingsMcpPanelHostInstallAndCustomServers(t *testing.T) {
	tr := newMcpSettingsTestTransport(t)
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	defer b.Close()
	b.SetStatus(bridge.ConnReady, "")

	sh := shell.NewShell(b, platform.NewHost(), false)
	sh.Locale = protocol.LocaleEn
	wb := New()
	sh.ReactiveMainView = true
	sh.RenderMainView = func(s *shell.Shell) { wb.Render(s) }
	sh.Navigate("/settings/mcp")

	tester := myui.NewTester(sh.View, 1280, 1400)
	defer tester.Close()
	tester.Frame()

	for _, lbl := range []string{
		"settings-mcp-panel",
		"settings-mcp-refresh",
		"settings-mcp-install-claude",
		"settings-mcp-uninstall-claude",
		"settings-mcp-server-add",
	} {
		if _, ok := tester.Find(lbl); !ok {
			t.Fatalf("expected MCP settings control %q", lbl)
		}
	}

	// Refresh in isolated temp repo dir -> HTTP endpoint appears and host state loads.
	if err := wb.RefreshMcpSettings(sh, tr.repoDir); err != nil {
		t.Fatalf("RefreshMcpSettings: %v", err)
	}
	tester.Frame()
	if !tester.HasText("http://127.0.0.1:49999/mcp") {
		t.Fatalf("expected bound MCP HTTP URL displayed in panel")
	}

	// Click Install for claude -> propagates isolated repoPath and marks installed.
	if err := tester.Click("settings-mcp-install-claude"); err != nil {
		t.Fatalf("click settings-mcp-install-claude: %v", err)
	}
	tester.Frame()
	if !tr.installed[protocol.McpHostIdClaude] {
		t.Fatalf("expected claude host marked installed")
	}

	// Add custom stdio MCP server via UI form, toggle it disabled, then remove it.
	if err := tester.Click("settings-mcp-server-add"); err != nil {
		t.Fatalf("click settings-mcp-server-add: %v", err)
	}
	tester.Frame()
	ex := wb.extra
	ex.mcpServerName.Set("filesystem")
	ex.mcpServerCommand.Set("npx")
	ex.mcpServerArgs.Set("-y @modelcontextprotocol/server-filesystem")
	if err := tester.Click("settings-mcp-server-save"); err != nil {
		t.Fatalf("click settings-mcp-server-save: %v", err)
	}
	tester.Frame()
	if len(tr.servers[protocol.McpHostIdClaude]) != 1 || tr.servers[protocol.McpHostIdClaude][0].Name != "filesystem" {
		t.Fatalf("expected saved custom server 'filesystem', got %+v", tr.servers[protocol.McpHostIdClaude])
	}

	if err := tester.Click("settings-mcp-server-toggle-filesystem"); err != nil {
		t.Fatalf("click toggle server: %v", err)
	}
	tester.Frame()
	if tr.servers[protocol.McpHostIdClaude][0].Enabled {
		t.Fatalf("expected server disabled after toggle")
	}

	if err := tester.Click("settings-mcp-server-remove-filesystem"); err != nil {
		t.Fatalf("click remove server: %v", err)
	}
	tester.Frame()
	if len(tr.servers[protocol.McpHostIdClaude]) != 0 {
		t.Fatalf("expected server removed, got %+v", tr.servers[protocol.McpHostIdClaude])
	}

	// Click Uninstall -> passes isolated repoPath (not $HOME) and clears install state.
	if err := tester.Click("settings-mcp-uninstall-claude"); err != nil {
		t.Fatalf("click settings-mcp-uninstall-claude: %v", err)
	}
	tester.Frame()
	if tr.installed[protocol.McpHostIdClaude] {
		t.Fatalf("expected claude host uninstalled")
	}
}

func TestSettingsMcpAsyncLoadNoDeadlock(t *testing.T) {
	tr := newMcpSettingsTestTransport(t)
	cmd := "npx"
	tr.servers[protocol.McpHostIdClaude] = []protocol.McpServerEntry{{
		Host:      protocol.McpHostIdClaude,
		Name:      "context7",
		Transport: protocol.McpServerTransportKindStdio,
		Command:   &cmd,
		Enabled:   true,
	}}

	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	defer b.Close()
	b.SetStatus(bridge.ConnReady, "")

	sh := shell.NewShell(b, platform.NewHost(), false)
	sh.Locale = protocol.LocaleZh
	wb := New()
	sh.ReactiveMainView = true
	sh.RenderMainView = func(s *shell.Shell) { wb.Render(s) }
	defer wb.Close()

	sh.Navigate("/settings/general")
	tester := myui.NewTester(sh.View, 1280, 1000)
	defer tester.Close()
	tester.Frame()

	// Navigate to MCP tab via the Settings sidebar item, just like clicking "MCP" in the app.
	if err := tester.Click("settings-mcp"); err != nil {
		t.Fatalf("click settings-mcp: %v", err)
	}
	tester.Frame()

	wakeCh, unsub := wb.ensureTasks().SubscribeWake()
	defer unsub()

	// Exercise the live-app async TaskGroup loader that previously self-deadlocked on wb.extraMu.
	done := make(chan struct{})
	go func() { //ward:allow bare-go
		wb.startMcpSettingsLoad(sh)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("startMcpSettingsLoad deadlocked on UI thread")
	}

	select {
	case <-wakeCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for settings-mcp-load background task")
	}

	sh.MarkDirty()
	tester.Frame()
	if !tester.HasText("http://127.0.0.1:49999/mcp") {
		t.Fatalf("expected MCP HTTP URL populated by async loader")
	}
	if !tester.HasText("context7") {
		t.Fatalf("expected configured MCP server populated by async loader")
	}
}

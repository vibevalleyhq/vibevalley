package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

func TestRuntimeMcpProjectInstallListUninstall(t *testing.T) {
	ctx := context.Background()
	tg := kitcore.NewTaskGroup(ctx)
	defer tg.Shutdown(time.Second)

	home := t.TempDir()
	repoDir := filepath.Join(home, "repos", "demo")
	if err := os.MkdirAll(filepath.Join(repoDir, ".git", "info"), 0o755); err != nil {
		t.Fatal(err)
	}

	host := newFakeRuntimeHost(tg)
	cfg := RuntimeConfigUnder(home)
	cfg.ReposDir = filepath.Join(home, "repos")

	rt, _, err := Open(ctx, host, &RuntimeDriver{}, cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer rt.Close(ctx)
	rt.SetMCPURL("http://127.0.0.1:9999/mcp")

	list := rt.ListMcpHostsEndpoint(protocol.McpListInput{})
	if list.ServerName != "vibevalley" || list.HttpUrl == nil || *list.HttpUrl != "http://127.0.0.1:9999/mcp" {
		t.Fatalf("unexpected mcp list header: %+v", list)
	}
	if len(list.Hosts) != 4 {
		t.Fatalf("expected 4 MCP hosts, got %d", len(list.Hosts))
	}

	gitExclude := true
	installed, apiErr := rt.InstallMcpHostEndpoint(protocol.McpInstallInput{
		Host:       protocol.McpHostIdClaude,
		RepoPath:   &repoDir,
		GitExclude: &gitExclude,
	})
	if apiErr != nil {
		t.Fatalf("InstallMcpHostEndpoint: %v", apiErr)
	}
	if installed.Status.Kind != protocol.McpInstallStatusKindInstalled {
		t.Fatalf("expected installed status, got %+v", installed.Status)
	}

	uninstalled, apiErr := rt.UninstallMcpHostEndpoint(protocol.McpUninstallInput{
		Host:     protocol.McpHostIdClaude,
		RepoPath: &repoDir,
	})
	if apiErr != nil {
		t.Fatalf("UninstallMcpHostEndpoint: %v", apiErr)
	}
	if uninstalled.Status.Kind != protocol.McpInstallStatusKindNotInstalled {
		t.Fatalf("expected notInstalled after uninstall, got %+v", uninstalled.Status)
	}
}

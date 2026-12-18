package compat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/gui/testkit"
	"vibevalley.dev/vibevalley/internal/client/vdp"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
)

type vdpShellState struct {
	Route string `json:"route"`
}

func postVDPShellState(t *testing.T, info *vdpproto.VdpEndpointInfo) (vdpShellState, error) {
	t.Helper()
	req, err := http.NewRequest(
		http.MethodPost,
		fmt.Sprintf("http://127.0.0.1:%d/vdp", info.Port),
		strings.NewReader(`{"id":"1","method":"Shell.getState"}`),
	)
	if err != nil {
		return vdpShellState{}, err
	}
	req.Header.Set("Authorization", "Bearer "+info.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return vdpShellState{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return vdpShellState{}, fmt.Errorf("VDP status %d", resp.StatusCode)
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return vdpShellState{}, err
	}
	if envelope.Error != nil {
		return vdpShellState{}, fmt.Errorf("VDP error: %s", envelope.Error.Message)
	}
	var st vdpShellState
	if err := json.Unmarshal(envelope.Result, &st); err != nil {
		return vdpShellState{}, err
	}
	return st, nil
}

// TestAutomationAlphaSmoke drives a real built VibeValley binary over MyGo's
// native plugins/automation Unix socket and VDP domain gate. It is opt-in via
// VV_AUTOMATION_APP (e.g. `make smoke-alpha`) so default `go test ./...` stays
// completely offline and fast.
func TestAutomationAlphaSmoke(t *testing.T) {
	appBin := strings.TrimSpace(os.Getenv("VV_AUTOMATION_APP"))
	if appBin == "" {
		t.Skip("set VV_AUTOMATION_APP=/path/to/vibevalley (or run `make smoke-alpha`) to run real-app automation smoke test")
	}
	if _, err := os.Stat(appBin); err != nil {
		t.Fatalf("VV_AUTOMATION_APP %q not found: %v", appBin, err)
	}

	tmpDir := t.TempDir()
	homeDir := filepath.Join(tmpDir, "home")
	workDir := filepath.Join(tmpDir, "work")
	sockPath := filepath.Join(tmpDir, "app.sock")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Poison shell_layout.json with sidebarOpen=false to prove the real binary
	// recovers the left navigation rail on startup.
	poisoned := `{"sidebarOpen":false,"splitPaneOpen":false,"splitRatio":0.5}`
	if err := os.WriteFile(filepath.Join(homeDir, "shell_layout.json"), []byte(poisoned), 0o600); err != nil {
		t.Fatal(err)
	}

	var logBuf bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, appBin)
	cmd.Env = append(os.Environ(),
		"VIBEVALLEY_HOME="+homeDir,
		"VIBEVALLEY_WORK_ROOT="+workDir,
		"MYGO_AUTOMATION="+sockPath,
		"VIBEVALLEY_DEBUG_PORT=0",
	)
	cmd.Stdout = &logBuf
	cmd.Stderr = &logBuf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", appBin, err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
		if t.Failed() {
			t.Logf("app output:\n%s", logBuf.String())
		}
	})

	cli, wins, err := testkit.WaitAutomationReady(ctx, sockPath)
	if err != nil {
		t.Fatalf("WaitAutomationReady: %v", err)
	}
	defer func() { _ = cli.Close() }()
	winID := wins[0].ID

	// Wait for the main shell rail keys to mount (past initial boot/connecting view).
	var tree *testkit.AutomationTree
	railReady := false
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		_ = cli.Idle(winID, 2000)
		tr, terr := cli.Tree(winID)
		if terr == nil {
			if _, ok := testkit.FindNodeByKey(tr, "rail-dashboard"); ok {
				tree = tr
				railReady = true
				break
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !railReady {
		t.Fatalf("left navigation rail (rail-dashboard) did not appear within 20s; last tree=%+v", tree)
	}

	// Verify core left-rail buttons exist with non-zero bounds.
	for _, key := range []string{"rail-dashboard", "rail-/board", "rail-/notes", "rail-/settings"} {
		node, ok := testkit.FindNodeByKey(tree, key)
		if !ok {
			t.Fatalf("missing rail node %q in real-app accessibility tree", key)
		}
		if node.Bounds.Width <= 0 || node.Bounds.Height <= 0 {
			t.Fatalf("rail node %q has non-positive bounds: %+v", key, node.Bounds)
		}
	}

	// Discover VDP debug.json and verify route navigation via real UI clicks.
	vdpInfo, ok := vdp.ReadDebugEndpoint(homeDir)
	if !ok || vdpInfo.Port == 0 {
		t.Fatalf("VDP debug.json not discovered in %s", homeDir)
	}

	for _, step := range []struct {
		key       string
		wantRoute string
	}{
		{key: "rail-/board", wantRoute: "/board"},
		{key: "rail-/notes", wantRoute: "/notes"},
	} {
		if err := cli.ActByKey(winID, step.key, "press"); err != nil {
			t.Fatalf("ActByKey(%q, press): %v", step.key, err)
		}
		if err := cli.Idle(winID, 5000); err != nil {
			t.Fatalf("Idle after %q: %v", step.key, err)
		}
		st, err := postVDPShellState(t, vdpInfo)
		if err != nil {
			t.Fatalf("VDP Shell.getState after %q: %v", step.key, err)
		}
		if st.Route != step.wantRoute {
			t.Fatalf("route after clicking %q = %q, want %q", step.key, st.Route, step.wantRoute)
		}
	}

	// Capture a live screenshot and verify it is a valid non-blank PNG.
	pngBytes, w, h, err := cli.CapturePNG(winID)
	if err != nil {
		t.Fatalf("CapturePNG: %v", err)
	}
	assertValidNonBlankPNG(t, "alpha-smoke-notes", pngBytes, 400, 300)
	t.Logf("alpha smoke passed: captured %dx%d PNG (%d bytes)", w, h, len(pngBytes))
}

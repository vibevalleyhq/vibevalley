package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

func TestAuthConfigSaveLoadRemoveAnd0600(t *testing.T) {
	home := t.TempDir()
	if cfg, fail := LoadAuth(home); fail != nil || cfg != nil {
		t.Fatalf("expected nil auth on empty home, got %+v %v", cfg, fail)
	}
	if removed, fail := RemoveAuth(home); fail != nil || removed {
		t.Fatalf("expected removed=false on empty home")
	}

	rawTok := "vv_dev_secret_token_9876543210"
	cfg := AuthConfig{
		Server:     "HTTP://100.64.0.5:8890/",
		Token:      core.NewSecret(rawTok),
		DeviceID:   "dev_abc",
		DeviceName: "workstation",
		ServerName: "Studio",
		Scope:      "remote:default",
	}
	// Ensure in-memory JSON/fmt never leaks raw token.
	if strings.Contains(fmt.Sprintf("%+v", cfg), rawTok) {
		t.Fatalf("AuthConfig fmt leaked token")
	}
	if b, _ := json.Marshal(cfg); strings.Contains(string(b), rawTok) {
		t.Fatalf("AuthConfig json.Marshal leaked token: %s", string(b))
	}

	savedPath, fail := SaveAuth(home, cfg)
	if fail != nil {
		t.Fatalf("SaveAuth: %v", fail)
	}
	if savedPath != AuthPath(home) {
		t.Fatalf("unexpected auth path: %s", savedPath)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(savedPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("auth.json must be 0600, got %o", info.Mode().Perm())
		}
		// Overwriting looser permissions must restore 0600.
		_ = os.Chmod(savedPath, 0o644)
		if _, fail := SaveAuth(home, cfg); fail != nil {
			t.Fatalf("second SaveAuth: %v", fail)
		}
		info2, _ := os.Stat(savedPath)
		if info2.Mode().Perm() != 0o600 {
			t.Fatalf("overwritten auth.json must keep 0600, got %o", info2.Mode().Perm())
		}
	}

	loaded, fail := LoadAuth(home)
	if fail != nil || loaded == nil {
		t.Fatalf("LoadAuth failed: %v", fail)
	}
	if loaded.Server != "http://100.64.0.5:8890" || loaded.Token.Expose() != rawTok || loaded.DeviceID != "dev_abc" {
		t.Fatalf("unexpected loaded auth: %+v", loaded)
	}
	if removed, fail := RemoveAuth(home); fail != nil || !removed {
		t.Fatalf("RemoveAuth failed: %v %v", removed, fail)
	}
}

func TestNormalizeURLAndParsePairURL(t *testing.T) {
	if got, fail := NormalizeServerURL("100.64.0.5:8890"); fail != nil || got != "http://100.64.0.5:8890" {
		t.Fatalf("got %q %v", got, fail)
	}
	if got, fail := NormalizeServerURL("HTTP://Example.COM:80/"); fail != nil || got != "http://example.com" {
		t.Fatalf("got %q %v", got, fail)
	}
	if got, fail := NormalizeServerURL("https://mac.ts.net:443///"); fail != nil || got != "https://mac.ts.net" {
		t.Fatalf("got %q %v", got, fail)
	}
	if !SameServer("http://100.64.0.5:8890", "HTTP://100.64.0.5:8890/") {
		t.Fatalf("expected SameServer true")
	}
	if SameServer("http://100.64.0.5:8890", "https://100.64.0.5:8890") {
		t.Fatalf("expected SameServer false across schemes")
	}
	for _, bad := range []string{"", "ftp://example.com", "http://user:pass@100.64.0.5:8890", "http://example.com?a=1"} {
		if _, fail := NormalizeServerURL(bad); fail == nil {
			t.Fatalf("expected failure for %q", bad)
		}
	}

	parsed, fail := ParsePairURL("vibevalley://pair?url=http%3A%2F%2F100.64.0.5%3A8890%2F&code=ABC234")
	if fail != nil || parsed.Server != "http://100.64.0.5:8890" || parsed.Code != "ABC234" || parsed.Scope != "" {
		t.Fatalf("unexpected pair url: %+v %v", parsed, fail)
	}
	parsed2, fail := ParsePairURL("vibevalley://pair/?url=https://mac.ts.net:8890&code=XYZ789&scope=remote:runtime")
	if fail != nil || parsed2.Scope != "remote:runtime" {
		t.Fatalf("unexpected pair url with scope: %+v %v", parsed2, fail)
	}
	for _, bad := range []string{
		"",
		"https://pair?url=http://127.0.0.1:8890&code=ABC234",
		"vibevalley://other?url=http://127.0.0.1:8890&code=ABC234",
		"vibevalley://pair/extra?url=http://127.0.0.1:8890&code=ABC234",
		"vibevalley://pair?url=http://127.0.0.1:8890",
		"vibevalley://pair?code=ABC234",
	} {
		if _, fail := ParsePairURL(bad); fail == nil {
			t.Fatalf("expected pair URL error for %q", bad)
		}
	}
}

func TestTargetResolutionPrecedenceAndTokenIsolation(t *testing.T) {
	stored := &AuthConfig{
		Server: "http://100.64.0.5:8890",
		Token:  core.NewSecret("vv_dev_stored_token_123456"),
	}
	announced := &AnnouncedServer{
		URL:   "http://127.0.0.1:8791",
		PID:   42,
		Token: core.NewSecret("vv_local_announced_token"),
	}
	fallback := "http://127.0.0.1:8790"

	// 1. Default: auth.json beats server.json.
	r := ResolveTarget(TargetInputs{StoredAuth: stored, AnnouncedServer: announced, Fallback: fallback})
	if r.Server != "http://100.64.0.5:8890" || r.ServerSource != ServerSourceAuthFile || r.Token.Expose() != "vv_dev_stored_token_123456" || r.TokenSource != TokenSourceAuthFile {
		t.Fatalf("case 1 mismatch: %+v", r)
	}

	// 2. Without auth.json: server.json wins and attaches local token.
	r = ResolveTarget(TargetInputs{AnnouncedServer: announced, Fallback: fallback})
	if r.Server != "http://127.0.0.1:8791" || r.ServerSource != ServerSourceServerJson || r.Token.Expose() != "vv_local_announced_token" || r.TokenSource != TokenSourceServerJson {
		t.Fatalf("case 2 mismatch: %+v", r)
	}

	// 3. --server matching normalized auth.json server keeps stored token.
	r = ResolveTarget(TargetInputs{FlagServer: "HTTP://100.64.0.5:8890/", StoredAuth: stored, Fallback: fallback})
	if r.ServerSource != ServerSourceFlag || r.TokenSource != TokenSourceAuthFile || r.Token.Expose() != "vv_dev_stored_token_123456" {
		t.Fatalf("case 3 mismatch: %+v", r)
	}

	// 4. --server differing from auth.json NEVER leaks stored token!
	r = ResolveTarget(TargetInputs{FlagServer: "http://127.0.0.1:8790", StoredAuth: stored, Fallback: fallback})
	if r.HasToken || r.TokenSource != TokenSourceNone {
		t.Fatalf("case 4 leaked token to different server: %+v", r)
	}

	// 5. Explicit --token attaches even to a different --server and beats env token.
	r = ResolveTarget(TargetInputs{
		FlagServer: "http://other.host:8890",
		FlagToken:  core.NewSecret("vv_flag_tok"),
		EnvToken:   core.NewSecret("vv_env_tok"),
		StoredAuth: stored,
		Fallback:   fallback,
	})
	if r.Token.Expose() != "vv_flag_tok" || r.TokenSource != TokenSourceFlag {
		t.Fatalf("case 5 mismatch: %+v", r)
	}

	// Loopback detection.
	if !IsLoopbackURL("http://127.0.0.1:8790") || !IsLoopbackURL("http://LOCALHOST:8790") || !IsLoopbackURL("http://[::1]:8790") {
		t.Fatalf("loopback URL not detected")
	}
	if IsLoopbackURL("https://api.example.com") || IsLoopbackURL("http://192.168.1.5:8790") {
		t.Fatalf("non-loopback URL misclassified")
	}
}

func TestEndToEndCLICommandsAndSSE(t *testing.T) {
	var mu sync.Mutex
	var lastAuth string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		lastAuth = r.Header.Get("Authorization")
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/health":
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"ok":true,"version":"1.0.0-go"}}`))
		case "/api/v1/remote/pair/exchange":
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"token":"vv_dev_paired_tok_001122","serverName":"Mac Studio","device":{"id":"dev_1","name":"laptop","platform":"cli","scope":"remote:default"}}}`))
		case "/api/v1/remote/whoami":
			if r.Header.Get("Authorization") != "Bearer vv_dev_paired_tok_001122" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"bizCode":401,"message":"unauthorized"}`))
				return
			}
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"caller":"device:dev_1","serverName":"Mac Studio","version":"1.0.0-go","device":{"id":"dev_1","name":"laptop","platform":"cli","scope":"remote:default"}}}`))
		case "/api/v1/remote/device/revoke":
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":null}`))
		case "/api/v1/remote/status":
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"enabled":true,"listening":true,"url":"http://127.0.0.1:8890","bindAddr":"127.0.0.1","port":8890,"tailscaleOnline":false,"devices":[]}}`))
		case "/api/v1/runtime/list":
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":[{"id":"claude","installation":{"status":"available","path":"/usr/bin/claude"}}]}`))
		case "/api/v1/issue/list":
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":[{"id":"iss_1","title":"Migrate CLI"}]}`))
		case "/api/v1/issue/delete/preview":
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"does":["delete issue iss_1"]}}`))
		case "/api/v1/slice/board":
			if r.URL.Query().Get("once") == "1" {
				_, _ = w.Write([]byte(`{"seq":42,"issues":[]}`))
				return
			}
			sw, err := kitnet.NewSSEWriter(w)
			if err != nil {
				return
			}
			_ = sw.Send(kitnet.SSEEvent{ID: "42", Data: `{"seq":42,"issues":[]}`})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"bizCode":404,"message":"not found"}`))
		}
	}))
	defer srv.Close()

	home := t.TempDir()
	runCmd := func(args ...string) (int, string, string) {
		var outBuf, errBuf bytes.Buffer
		code := Run(context.Background(), args, RunOptions{
			Home:  home,
			Out:   &outBuf,
			Err:   &errBuf,
			Stdin: strings.NewReader(""),
		})
		return code, outBuf.String(), errBuf.String()
	}

	// 1. Pair login via --code writes 0600 auth.json.
	code, out, errOut := runCmd("auth", "login", srv.URL, "--code", "ABC234", "--json")
	if code != ExitOK {
		t.Fatalf("auth login failed (%d): stdout=%s stderr=%s", code, out, errOut)
	}
	if !strings.Contains(out, `"deviceId":"dev_1"`) || strings.Contains(out, "vv_dev_paired_tok_001122") {
		t.Fatalf("unexpected auth login output: %s", out)
	}

	// 2. auth whoami uses saved auth.json automatically.
	code, out, errOut = runCmd("auth", "whoami", "--json")
	if code != ExitOK || !strings.Contains(out, `"authenticated":true`) {
		t.Fatalf("auth whoami failed (%d): out=%s err=%s", code, out, errOut)
	}

	// 3. state --slice board --json (snapshot) & doctor --json (uses SSE).
	code, out, errOut = runCmd("state", "--slice", "board", "--json")
	if code != ExitOK || !strings.Contains(out, `"seq":42`) {
		t.Fatalf("state snapshot failed (%d): out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = runCmd("doctor", "--timeout", "2", "--json")
	if code != ExitOK || !strings.Contains(out, `"check":"state"`) || !strings.Contains(out, `"ok":true`) {
		t.Fatalf("doctor failed (%d): out=%s err=%s", code, out, errOut)
	}

	// 4. issue list & dry-run preview.
	code, out, errOut = runCmd("issue", "list", "--json")
	if code != ExitOK || !strings.Contains(out, "Migrate CLI") {
		t.Fatalf("issue list failed (%d): out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = runCmd("--dry-run", "issue", "delete", "#1")
	if code != ExitOK || !strings.Contains(out, "delete issue iss_1") {
		t.Fatalf("dry-run issue delete failed (%d): out=%s err=%s", code, out, errOut)
	}

	// 5. remote status & auth logout --revoke.
	code, out, errOut = runCmd("remote", "status")
	if code != ExitOK || !strings.Contains(out, "remote  enabled  listening") {
		t.Fatalf("remote status failed (%d): out=%s err=%s", code, out, errOut)
	}
	code, out, errOut = runCmd("auth", "logout", "--revoke", "--json")
	if code != ExitOK || !strings.Contains(out, `"revoked":true`) || !strings.Contains(out, `"removed":true`) {
		t.Fatalf("auth logout --revoke failed (%d): out=%s err=%s", code, out, errOut)
	}

	// 6. Unknown flag returns ExitUsage (2) with JSON error on stderr.
	code, _, errOut = runCmd("issue", "list", "--no-such-flag")
	if code != ExitUsage || !strings.Contains(errOut, `"UnrecognizedOption"`) {
		t.Fatalf("expected ExitUsage/UnrecognizedOption, got code=%d err=%s", code, errOut)
	}

	// 7. SSE client directly with timeout + Bearer token check.
	c := NewClientFromParts(ClientParts{
		Home:       home,
		FlagServer: srv.URL,
		FlagToken:  core.NewSecret("vv_sse_tok"),
		Output:     NewOutput(true, &bytes.Buffer{}, &bytes.Buffer{}),
	})
	var seen []string
	if fail := c.SSE(context.Background(), "/api/v1/slice/board", 2*time.Second, func(data string) (bool, *Failure) {
		seen = append(seen, data)
		return false, nil
	}); fail != nil {
		t.Fatalf("SSE failed: %v", fail)
	}
	if len(seen) != 1 || !strings.Contains(seen[0], `"seq":42`) {
		t.Fatalf("unexpected SSE payloads: %v", seen)
	}
	mu.Lock()
	gotAuth := lastAuth
	mu.Unlock()
	if gotAuth != "Bearer vv_sse_tok" {
		t.Fatalf("SSE missing Bearer header, got %q", gotAuth)
	}

	// 8. Verify server.json discovery works when auth.json is absent.
	_ = os.WriteFile(filepath.Join(home, ServerFileName), []byte(fmt.Sprintf(`{"url":%q,"pid":123,"token":"vv_local_tok"}`, srv.URL)), 0o600)
	ann := LoadAnnouncedServer(home)
	if ann == nil || ann.URL != srv.URL || ann.Token.Expose() != "vv_local_tok" {
		t.Fatalf("LoadAnnouncedServer failed: %+v", ann)
	}
}

func TestChannelPortAndHomeMatchEnvSSOT(t *testing.T) {
	t.Setenv("VIBEVALLEY_HOME", "")
	for _, ch := range []env.ReleaseChannel{
		env.ReleaseChannelRelease,
		env.ReleaseChannelBeta,
		env.ReleaseChannelAlpha,
		env.ReleaseChannelDev,
	} {
		t.Setenv("VIBEVALLEY_CHANNEL", ch.AsStr())
		if got := CurrentChannel(); got != ch.AsStr() {
			t.Fatalf("channel %s: CurrentChannel() = %q, want %q", ch, got, ch.AsStr())
		}
		if got := DefaultPort(); got != int(ch.DefaultPort()) {
			t.Fatalf("channel %s: DefaultPort() = %d, want %d", ch, got, ch.DefaultPort())
		}
		if got, want := HomeDir(), env.Home(); got != want {
			t.Fatalf("channel %s: HomeDir() = %q, want %q", ch, got, want)
		}
	}
}

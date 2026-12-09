package env

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
)

func TestEnvRegistryMatchesCanonicalVars(t *testing.T) {
	seen := make(map[string]bool)
	for _, spec := range EnvRegistry {
		if spec.Name == "" || len(spec.Scopes) == 0 || spec.Description == "" {
			t.Fatalf("malformed spec: %+v", spec)
		}
		if seen[spec.Name] {
			t.Fatalf("duplicate EnvRegistry entry: %s", spec.Name)
		}
		seen[spec.Name] = true
	}
	managed := make(map[string]bool)
	for _, c := range CanonicalEnvVars {
		if strings.HasPrefix(c, "VIBEVALLEY_") || strings.HasPrefix(c, "DEEPSEEK_") || c == "GITHUB_TOKEN" {
			if !seen[c] {
				t.Fatalf("CanonicalEnvVars %s missing from EnvRegistry", c)
			}
			managed[c] = true
		}
	}
	for _, spec := range EnvRegistry {
		if !managed[spec.Name] {
			t.Fatalf("EnvRegistry %s missing from CanonicalEnvVars", spec.Name)
		}
	}
}

func TestFromLookupValidAndErrors(t *testing.T) {
	vals := map[string]string{
		"DEEPSEEK_API_KEY":                  " sk-secret-123456 ",
		"DEEPSEEK_BASE_URL":                 "https://api.deepseek.test///",
		"GITHUB_TOKEN":                      "ghp_abcdef123456",
		"VIBEVALLEY_AGENT_STARTERS":         " docs , backend , ",
		"VIBEVALLEY_GITHUB_PR_POLL_SECONDS": "45",
		"VIBEVALLEY_DEBUG":                  " true ",
		"VIBEVALLEY_PORT":                   "8791",
		"VIBEVALLEY_REMOTE_ALLOW_LAN":       "1",
		"VIBEVALLEY_CHANNEL":                "alpha",
	}
	e, err := FromLookup(func(k string) (string, bool) {
		v, ok := vals[k]
		return v, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	if e.DeepSeekAPIKey.Expose() != "sk-secret-123456" {
		t.Fatalf("unexpected key: %s", e.DeepSeekAPIKey.Expose())
	}
	if e.DeepSeekBaseURL == nil || *e.DeepSeekBaseURL != "https://api.deepseek.test" {
		t.Fatalf("unexpected base URL: %v", e.DeepSeekBaseURL)
	}
	if e.GitHubToken == nil || e.GitHubToken.Expose() != "ghp_abcdef123456" {
		t.Fatalf("unexpected gh token")
	}
	if len(e.AgentStarters) != 2 || e.AgentStarters[0] != "docs" || e.AgentStarters[1] != "backend" {
		t.Fatalf("unexpected starters: %v", e.AgentStarters)
	}
	if e.GitHubPRPollSeconds != 45 || !e.Debug || e.Port == nil || *e.Port != 8791 || !e.RemoteAllowLan || e.RemoteAllowAll {
		t.Fatalf("unexpected decoded env: %+v", e)
	}

	for _, tc := range []struct {
		k, v string
	}{
		{"VIBEVALLEY_GITHUB_PR_POLL_SECONDS", "not-a-number"},
		{"VIBEVALLEY_PORT", "99999"},
		{"VIBEVALLEY_DEBUG", "maybe"},
		{"VIBEVALLEY_CHANNEL", "nightly"},
	} {
		_, err := FromLookup(func(k string) (string, bool) {
			if k == tc.k {
				return tc.v, true
			}
			return "", false
		})
		if err == nil {
			t.Fatalf("expected error for %s=%s", tc.k, tc.v)
		}
	}
}

func TestChannelAndPaths(t *testing.T) {
	appExe := "/Applications/VibeValley.app/Contents/MacOS/vibevalley-mac"
	cargoExe := "/Users/dev/vibevalley/target/debug/vibevalley-server"
	plistRel := `<plist><dict><key>VibeValleyVersion</key><string>1.2.3</string></dict></plist>`
	plistBeta := `<plist><dict><key>VibeValleyVersion</key><string>1.2.3-beta.4</string></dict></plist>`
	plistAlpha := `<plist><dict><key>CFBundleShortVersionString</key><string>0.4.0-alpha.2</string></dict></plist>`
	plistDev := `<plist><dict><key>VibeValleyVersion</key><string>0.0.0</string></dict></plist>`

	if got := ChannelFrom(nil, &appExe, &plistRel); got != ReleaseChannelRelease {
		t.Fatalf("want release, got %s", got)
	}
	if got := ChannelFrom(nil, &appExe, &plistBeta); got != ReleaseChannelBeta {
		t.Fatalf("want beta, got %s", got)
	}
	if got := ChannelFrom(nil, &appExe, &plistAlpha); got != ReleaseChannelAlpha {
		t.Fatalf("want alpha, got %s", got)
	}
	if got := ChannelFrom(nil, &appExe, &plistDev); got != ReleaseChannelDev {
		t.Fatalf("want dev, got %s", got)
	}
	if got := ChannelFrom(nil, &cargoExe, &plistRel); got != ReleaseChannelDev {
		t.Fatalf("want dev for unpackaged, got %s", got)
	}
	override := "final"
	if got := ChannelFrom(&override, &cargoExe, nil); got != ReleaseChannelRelease {
		t.Fatalf("want release for override, got %s", got)
	}

	if got := HomeFrom("", "/Users/tester", ReleaseChannelRelease); got != filepath.Join("/Users/tester", ".vibevalley") {
		t.Fatalf("unexpected home: %s", got)
	}
	if got := WorkRootFrom("", "/Users/tester"); got != filepath.Join("/Users/tester", "vibevalley-dev") {
		t.Fatalf("unexpected work root: %s", got)
	}
	if got := DesktopAppSupportStateDBPathForOS("darwin", "/Users/u", "", ""); !strings.HasSuffix(filepath.ToSlash(got), "Library/Application Support/VibeValley/state.db") {
		t.Fatalf("unexpected darwin state.db: %s", got)
	}
	if got := DesktopAppSupportStateDBPathForOS("windows", `C:\Users\u`, `C:\Users\u\AppData\Roaming`, ""); !strings.Contains(got, "VibeValley") {
		t.Fatalf("unexpected windows state.db: %s", got)
	}
	if got := DesktopAppSupportStateDBPathForOS("linux", "/home/u", "", "/xdg"); got != filepath.Join("/xdg", "vibevalley", "state.db") {
		t.Fatalf("unexpected linux state.db: %s", got)
	}
}

func TestAnnounceLockAuthAndSettings(t *testing.T) {
	dir := t.TempDir()

	// Announce + 0600 + cleanup
	a, err := Announce(dir, "http://127.0.0.1:8790", "vv_local_secret123")
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(a.Path())
		if err != nil {
			t.Fatal(err)
		}
		if mode := st.Mode().Perm(); mode != 0o600 {
			t.Fatalf("server.json mode = %o, want 0600", mode)
		}
	}
	info, ok := AnnouncedInfo(dir)
	if !ok || info.Url != "http://127.0.0.1:8790" || info.Token == nil || info.Token.Expose() != "vv_local_secret123" {
		t.Fatalf("unexpected announced info: %+v %v", info, ok)
	}
	_ = a.Close()
	if _, ok := AnnouncedInfo(dir); ok {
		t.Fatal("expected server.json removed on close")
	}

	// Auth save/load/remove with 0600
	cfg := AuthConfig{
		Server:     "127.0.0.1:8787/",
		Token:      protocol.NewSecret("vv_dev_0123456789"),
		DeviceId:   "dev-1",
		DeviceName: "Mac",
	}
	authPath, err := SaveAuth(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(authPath)
		if err != nil {
			t.Fatal(err)
		}
		if mode := st.Mode().Perm(); mode != 0o600 {
			t.Fatalf("auth.json mode = %o, want 0600", mode)
		}
	}
	loaded, err := LoadAuth(dir)
	if err != nil || loaded == nil || loaded.Server != "http://127.0.0.1:8787" || loaded.Token.Expose() != "vv_dev_0123456789" {
		t.Fatalf("unexpected loaded auth: %+v %v", loaded, err)
	}
	removed, err := RemoveAuth(dir)
	if err != nil || !removed {
		t.Fatalf("expected auth removed: %v %v", removed, err)
	}

	// Pair URL
	pair, err := ParsePairURL("vibevalley://pair?url=https://box.tail.ts.net:8788/&code=ABC123&scope=remote:default")
	if err != nil || pair.Server != "https://box.tail.ts.net:8788" || pair.Code != "ABC123" || pair.Scope == nil || *pair.Scope != "remote:default" {
		t.Fatalf("unexpected pair: %+v %v", pair, err)
	}

	// Lock
	lock1, err := AcquireLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireLock(dir); !IsAlreadyLocked(err) {
		t.Fatalf("expected AlreadyLocked, got %v", err)
	}
	_ = lock1.Close()
	lock2, err := AcquireLock(dir)
	if err != nil {
		t.Fatalf("expected lock after release: %v", err)
	}
	_ = lock2.Close()

	// Settings
	if SavedLocale(dir) != protocol.LocaleZh {
		t.Fatal("default locale should be zh")
	}
	_ = os.WriteFile(filepath.Join(dir, SettingsFile), []byte(`{"locale":"en","deepseekApiKey":" sk-key-1 "}`), 0o600)
	if SavedLocale(dir) != protocol.LocaleEn {
		t.Fatal("expected en")
	}
	if k, ok := SavedDeepSeekKey(dir); !ok || k != "sk-key-1" {
		t.Fatalf("unexpected key: %q %v", k, ok)
	}

	// Debug endpoint
	vdp := vdpproto.VdpEndpointInfo{
		ProtocolVersion:  vdpproto.VdpProtocolVersion,
		Pid:              uint32(os.Getpid()),
		Channel:          "dev",
		AppVersion:       "0.1.0",
		Home:             dir,
		Port:             9222,
		HttpUrl:          "http://127.0.0.1:9222",
		AutomationSocket: "/tmp/vv-auto.sock",
		Token:            "tok",
		StartedAt:        100,
	}
	g, err := WriteDebugEndpoint(dir, vdp)
	if err != nil {
		t.Fatal(err)
	}
	gotVdp, ok := ReadDebugEndpoint(dir)
	if !ok || gotVdp.Port != 9222 || gotVdp.AutomationSocket != "/tmp/vv-auto.sock" {
		t.Fatalf("unexpected vdp: %+v %v", gotVdp, ok)
	}
	_ = g.Close()
	if _, ok := ReadDebugEndpoint(dir); ok {
		t.Fatal("expected debug.json removed")
	}

	// Ensure stale PID ignored
	stale := vdp
	stale.Pid = 1 << 22
	raw, _ := json.Marshal(stale)
	_ = os.WriteFile(DebugJSONPath(dir), raw, 0o600)
	if _, ok := ReadDebugEndpoint(dir); ok {
		t.Fatal("stale PID should not be read")
	}
}

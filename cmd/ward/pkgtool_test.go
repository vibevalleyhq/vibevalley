package main

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPkgToolHelpers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	// 1. resolveTerminalLib
	manifestPath := filepath.Join(dir, "mygo-plugin.json")
	if err := os.WriteFile(manifestPath, []byte(`{"libraries":[{"files":{"darwin-arm64":{"name":"libghostty-vt.dylib","sha256":"abc123","url":"https://example.com/lib.dylib"}}}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	name, sha, dlURL, err := resolveTerminalLib(manifestPath, "darwin-arm64")
	if err != nil || name != "libghostty-vt.dylib" || sha != "abc123" || dlURL != "https://example.com/lib.dylib" {
		t.Fatalf("resolveTerminalLib = (%q, %q, %q, %v)", name, sha, dlURL, err)
	}

	// 2. resolveChannelMeta reads mygo.json and maps channel -> bundle/id/version
	mygoJSON := filepath.Join(dir, "mygo.json")
	if err := os.WriteFile(mygoJSON, []byte(`{"version":"1.2.3"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if m, err := resolveChannelMeta(mygoJSON, "release"); err != nil || m.BundleName != "VibeValley" || m.BundleID != "dev.vibevalley.app" || m.DefaultVersion != "1.2.3" {
		t.Fatalf("release meta = %+v, %v", m, err)
	}
	if m, err := resolveChannelMeta(mygoJSON, "beta"); err != nil || m.BundleName != "VibeValley-Beta" || m.BundleID != "dev.vibevalley.app.beta" || m.DefaultVersion != "1.2.3-beta.1" {
		t.Fatalf("beta meta = %+v, %v", m, err)
	}
	if m, err := resolveChannelMeta(mygoJSON, "alpha"); err != nil || m.BundleName != "VibeValley-Alpha" || m.BundleID != "dev.vibevalley.app.alpha" || m.DefaultVersion != "0.0.1-alpha.1" {
		t.Fatalf("alpha meta = %+v, %v", m, err)
	}
	if _, err := resolveChannelMeta(mygoJSON, "nightly"); err == nil {
		t.Fatalf("expected error for unsupported channel")
	}

	// 3. computeNextAlphaVersion
	feedPath := filepath.Join(dir, "release.json")
	if v := computeNextAlphaVersion(feedPath); v != "0.0.1-alpha.1" {
		t.Fatalf("missing feed next alpha = %q", v)
	}
	if err := os.WriteFile(feedPath, []byte(`{"version":"0.0.1-alpha.4"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if v := computeNextAlphaVersion(feedPath); v != "0.0.1-alpha.5" {
		t.Fatalf("incremented next alpha = %q", v)
	}

	// 4. writeReleaseManifest accepts valid .app zip
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	zipName := "VibeValley-0.0.1-alpha.5-arm64.zip"
	zipPath := filepath.Join(outDir, zipName)
	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("VibeValley-Alpha.app/Contents/Info.plist")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte(`<plist><dict></dict></plist>`))
	_ = zw.Close()
	_ = zf.Close()
	st, err := os.Stat(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeReleaseManifest(outDir, "0.0.1-alpha.5", "arm64", zipName, "https://example.com/release"); err != nil {
		t.Fatalf("writeReleaseManifest: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(outDir, "release.json"))
	if err != nil {
		t.Fatalf("read release.json: %v", err)
	}
	var got pkgReleaseManifest
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal release.json: %v", err)
	}
	if got.Version != "0.0.1-alpha.5" || len(got.Builds) != 1 || got.Builds[0].Size != st.Size() || len(got.Builds[0].SHA512) != 128 {
		t.Fatalf("unexpected manifest: %+v", got)
	}

	// 5. writeReleaseManifest rejects symlink archives before publishing release.json
	badDir := filepath.Join(dir, "bad-out")
	if err := os.MkdirAll(badDir, 0o755); err != nil {
		t.Fatal(err)
	}
	badZipName := "VibeValley-0.0.1-alpha.6-arm64.zip"
	bf, err := os.Create(filepath.Join(badDir, badZipName))
	if err != nil {
		t.Fatal(err)
	}
	bw := zip.NewWriter(bf)
	hdr := &zip.FileHeader{Name: "VibeValley-Alpha.app/Contents/MacOS/vibevalley-cli"}
	hdr.SetMode(os.ModeSymlink | 0o777)
	ew, err := bw.CreateHeader(hdr)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = ew.Write([]byte("vibevalley"))
	_ = bw.Close()
	_ = bf.Close()
	err = writeReleaseManifest(badDir, "0.0.1-alpha.6", "arm64", badZipName, "")
	if err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("expected symbolic link rejection, got %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(badDir, "release.json")); !os.IsNotExist(statErr) {
		t.Fatalf("release.json must not be written when archive fails validation")
	}

	// 6. Kong CLI dispatch supports both legacy single-dash and standard double-dash flags.
	if code := runCLI([]string{"pkg", "channel-meta", "-mygo-json", mygoJSON, "-channel", "release"}); code != 0 {
		t.Fatalf("legacy pkg channel-meta failed with exit %d", code)
	}
	if code := runCLI([]string{"pkg", "channel-meta", "--mygo-json=" + mygoJSON, "--channel=beta"}); code != 0 {
		t.Fatalf("double-dash pkg channel-meta failed with exit %d", code)
	}
	if code := runCLI([]string{"pkg", "terminal-lib", "-manifest", manifestPath, "-target", "darwin-arm64"}); code != 0 {
		t.Fatalf("legacy pkg terminal-lib failed with exit %d", code)
	}
	if code := runCLI([]string{"pkg", "terminal-lib", "--manifest", manifestPath, "--target", "darwin-arm64"}); code != 0 {
		t.Fatalf("double-dash pkg terminal-lib failed with exit %d", code)
	}
	if code := runCLI([]string{"pkg", "next-alpha", "-feed", feedPath}); code != 0 {
		t.Fatalf("legacy pkg next-alpha failed with exit %d", code)
	}
	if code := runCLI([]string{"pkg"}); code != 2 {
		t.Fatalf("expected exit 2 for missing pkg subcommand, got %d", code)
	}
	if code := runCLI([]string{"nonexistent-subcmd"}); code != 2 {
		t.Fatalf("expected exit 2 for unknown subcommand, got %d", code)
	}
}

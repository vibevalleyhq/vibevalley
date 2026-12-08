package main

import (
	"encoding/json"
	"os"
	"path/filepath"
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

	// 2. resolveDefaultChannelVersion reads mygo.json
	mygoJSON := filepath.Join(dir, "mygo.json")
	if err := os.WriteFile(mygoJSON, []byte(`{"version":"1.2.3"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if v, err := resolveDefaultChannelVersion(mygoJSON, "release"); err != nil || v != "1.2.3" {
		t.Fatalf("release version = %q, %v", v, err)
	}
	if v, err := resolveDefaultChannelVersion(mygoJSON, "beta"); err != nil || v != "1.2.3-beta.1" {
		t.Fatalf("beta version = %q, %v", v, err)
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

	// 4. writeReleaseManifest
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	zipName := "VibeValley-0.0.1-alpha.5-arm64.zip"
	if err := os.WriteFile(filepath.Join(outDir, zipName), []byte("fake-zip-bytes"), 0o644); err != nil {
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
	if got.Version != "0.0.1-alpha.5" || len(got.Builds) != 1 || got.Builds[0].Size != int64(len("fake-zip-bytes")) || len(got.Builds[0].SHA512) != 128 {
		t.Fatalf("unexpected manifest: %+v", got)
	}
}

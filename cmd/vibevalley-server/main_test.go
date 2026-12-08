package main

import (
	"os"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/internal/server/storage"
)

func TestParseStorageURL(t *testing.T) {
	t.Parallel()
	home := t.TempDir()

	cfg, err := parseStorageURL("file:///tmp/vv-attachments", home)
	if err != nil || cfg.Kind != storage.KindLocalFS || cfg.Root != "/tmp/vv-attachments" {
		t.Fatalf("file:// parseStorageURL = (%+v, %v)", cfg, err)
	}

	cfg, err = parseStorageURL("file://", home)
	if err != nil || cfg.Kind != storage.KindLocalFS || cfg.Root != filepath.Join(home, "attachments") {
		t.Fatalf("empty file:// parseStorageURL = (%+v, %v)", cfg, err)
	}

	cfg, err = parseStorageURL("memory://", home)
	if err != nil || cfg.Kind != storage.KindMemory {
		t.Fatalf("memory:// parseStorageURL = (%+v, %v)", cfg, err)
	}

	cfg, err = parseStorageURL("s3://my-bucket/prefix/path", home)
	if err != nil || cfg.Kind != storage.KindS3 || cfg.S3 == nil || cfg.S3.Bucket != "my-bucket" || cfg.S3.Prefix != "prefix/path" {
		t.Fatalf("s3:// parseStorageURL = (%+v, %v)", cfg, err)
	}

	if _, err := parseStorageURL("ftp://example.com/bucket", home); err == nil {
		t.Fatalf("expected error for unsupported storage scheme")
	}
}

func TestFlagPassed(t *testing.T) {
	orig := os.Args
	t.Cleanup(func() { os.Args = orig })

	os.Args = []string{"vibevalley-server", "--port=9090", "--debug"}
	if !flagPassed("--port") {
		t.Fatalf("expected --port=9090 to match --port")
	}
	if !flagPassed("--debug") {
		t.Fatalf("expected --debug to match")
	}
	if flagPassed("--fake") {
		t.Fatalf("did not expect --fake to match")
	}
}

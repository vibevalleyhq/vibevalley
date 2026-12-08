package storage

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/kit/core"
)

func TestLocalAndMemoryBackends(t *testing.T) {
	ctx := context.Background()
	clk := core.NewManualClock(1_700_000_000_000)

	backends := []struct {
		name string
		b    Backend
	}{
		{"memory", NewMemoryBackend(clk)},
	}
	local, err := Open(LocalConfig(t.TempDir()), clk)
	if err != nil {
		t.Fatal(err)
	}
	backends = append(backends, struct {
		name string
		b    Backend
	}{"local", local})

	for _, tc := range backends {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.b.Put(ctx, "../escape", []byte("x"), "text/plain"); !errors.Is(err, ErrInvalidKey) {
				t.Fatalf("expected ErrInvalidKey, got %v", err)
			}
			meta, err := tc.b.Put(ctx, "att/hello.txt", []byte("hello world"), "text/plain")
			if err != nil || meta.Size != 11 {
				t.Fatalf("Put failed: %+v %v", meta, err)
			}
			data, _, ok, err := tc.b.Get(ctx, "att/hello.txt")
			if err != nil || !ok || string(data) != "hello world" {
				t.Fatalf("Get failed: %q %v %v", string(data), ok, err)
			}
			rc, _, ok, err := tc.b.Open(ctx, "att/hello.txt")
			if err != nil || !ok {
				t.Fatalf("Open failed: %v %v", ok, err)
			}
			_, _ = rc.Seek(6, io.SeekStart)
			tail, _ := io.ReadAll(rc)
			_ = rc.Close()
			if string(tail) != "world" {
				t.Fatalf("Range seek mismatch: %q", string(tail))
			}

			items, err := tc.b.List(ctx, "att")
			if err != nil || len(items) != 1 || items[0].Key != "att/hello.txt" {
				t.Fatalf("List mismatch: %+v %v", items, err)
			}
			deleted, err := tc.b.Delete(ctx, "att/hello.txt")
			if err != nil || !deleted {
				t.Fatalf("Delete failed: %v %v", deleted, err)
			}
		})
	}

	// Retention sweep test.
	mem := NewMemoryBackend(clk)
	_, _ = mem.Put(ctx, "staging/old.bin", []byte("old"), "application/octet-stream")
	clk.Advance(2 * time.Hour)
	_, _ = mem.Put(ctx, "staging/new.bin", []byte("new"), "application/octet-stream")
	swept, err := SweepOlderThan(ctx, mem, "staging", time.Hour, clk)
	if err != nil || swept != 1 {
		t.Fatalf("expected 1 swept object, got %d %v", swept, err)
	}
}

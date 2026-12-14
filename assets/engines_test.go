package assets_test

import (
	"bytes"
	"testing"

	"vibevalley.dev/vibevalley/assets"
)

func TestEngineLogoPNGsEmbedded(t *testing.T) {
	pngMagic := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}
	for _, rt := range []string{"claude", "codex", "dsh", "deepseek-harness", "opencode", "antigravity", "agy", "cursor", "kimi", "grok", "vivian"} {
		b := assets.EngineLogoPNG(rt)
		if len(b) < len(pngMagic) || !bytes.Equal(b[:len(pngMagic)], pngMagic) {
			t.Fatalf("expected valid embedded PNG for runtime %q, got %d bytes", rt, len(b))
		}
	}
	if list := assets.ListEngineLogos(); len(list) < 10 {
		t.Fatalf("expected >= 10 embedded engine logos, got %d (%v)", len(list), list)
	}
}

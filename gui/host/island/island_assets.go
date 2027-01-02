package island

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/internal/env"
)

// assetStore materializes embedded Papertrails avatar and engine icon PNGs to disk
// with content-hashed filenames so the out-of-process Swift island helper can load
// them via NSImage(contentsOfFile:) without partial writes or stale caches.
type assetStore struct {
	mu    sync.Mutex
	dir   string
	paths map[string]string
}

func newAssetStore(dir string) *assetStore {
	return &assetStore{
		dir:   strings.TrimSpace(dir),
		paths: make(map[string]string),
	}
}

func (s *assetStore) AvatarPath(stem string) string {
	if s == nil {
		return ""
	}
	clean := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(stem)), ".png")
	if clean == "" {
		return ""
	}
	key := "avatar:" + clean

	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.paths[key]; ok {
		return cached
	}
	raw, err := assets.ReadAvatar(clean)
	if err != nil || len(raw) == 0 {
		s.paths[key] = ""
		return ""
	}
	dst := s.materializeLocked("avatar", clean, raw)
	s.paths[key] = dst
	return dst
}

func (s *assetStore) EngineIconPath(runtime string) string {
	if s == nil {
		return ""
	}
	stem := assets.ResolveEngineStem(runtime)
	if stem == "" {
		return ""
	}
	key := "engine:" + stem

	s.mu.Lock()
	defer s.mu.Unlock()
	if cached, ok := s.paths[key]; ok {
		return cached
	}
	raw := assets.EngineLogoPNG(stem)
	if len(raw) == 0 {
		s.paths[key] = ""
		return ""
	}
	dst := s.materializeLocked("engine", stem, raw)
	s.paths[key] = dst
	return dst
}

func (s *assetStore) resolveDir() string {
	if s.dir != "" {
		return s.dir
	}
	return filepath.Join(env.Home(), "cache", "island-assets")
}

func (s *assetStore) materializeLocked(kind, stem string, raw []byte) string {
	sum := sha256.Sum256(raw)
	hex8 := hex.EncodeToString(sum[:4])
	name := fmt.Sprintf("%s-%s-%s.png", kind, sanitizeAssetStem(stem), hex8)
	dir := s.resolveDir()
	if dst, err := writeMaterializedFile(dir, name, raw); err == nil {
		return dst
	}
	if s.dir == "" {
		fallback := filepath.Join(os.TempDir(), "vibevalley-island-assets")
		if dst, err := writeMaterializedFile(fallback, name, raw); err == nil {
			return dst
		}
	}
	return ""
}

func sanitizeAssetStem(stem string) string {
	var b strings.Builder
	b.Grow(len(stem))
	for i := 0; i < len(stem); i++ {
		c := stem[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "asset"
	}
	return b.String()
}

func writeMaterializedFile(dir, name string, raw []byte) (string, error) {
	dst := filepath.Join(dir, name)
	if info, err := os.Stat(dst); err == nil && !info.IsDir() && info.Size() == int64(len(raw)) {
		return dst, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-island-*.png")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return "", err
	}
	cleanup = false
	return dst, nil
}

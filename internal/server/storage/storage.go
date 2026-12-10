// Package storage implements content-addressed attachment and media object storage
// supporting LocalFS, in-memory (tests), and S3-compatible backends (via kit/net.S3Client)
// with byte-range streaming and retention sweeping.
package storage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

// Kind identifies the active storage backend.
type Kind string

const (
	KindLocalFS Kind = "local_fs"
	KindMemory  Kind = "memory"
	KindS3      Kind = "s3"
)

// Config configures a Storage backend.
type Config struct {
	Kind Kind
	Root string
	S3   *kitnet.S3Config
}

// LocalConfig returns a LocalFS storage Config rooted at dir.
func LocalConfig(root string) Config {
	return Config{Kind: KindLocalFS, Root: root}
}

// MemoryConfig returns an in-memory storage Config for tests.
func MemoryConfig() Config {
	return Config{Kind: KindMemory}
}

// ObjectMeta describes a stored binary object.
type ObjectMeta struct {
	Key            string `json:"key"`
	Size           int64  `json:"size"`
	ContentType    string `json:"contentType,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
	LastModifiedMS int64  `json:"lastModifiedMs,omitempty"`
}

// ErrInvalidKey is returned for empty or path-traversal object keys.
var ErrInvalidKey = errors.New("invalid storage object key")

// NormalizeKey validates and cleans a logical object key (rejecting ".." or absolute paths).
func NormalizeKey(key string) (string, error) {
	trimmed := strings.Trim(strings.TrimSpace(strings.ReplaceAll(key, "\\", "/")), "/")
	if trimmed == "" || strings.HasPrefix(trimmed, "/") {
		return "", fmt.Errorf("%w: %q", ErrInvalidKey, key)
	}
	for seg := range strings.SplitSeq(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("%w: %q", ErrInvalidKey, key)
		}
	}
	return trimmed, nil
}

// Backend is the narrow object storage interface used by server attachments & media.
type Backend interface {
	Kind() Kind
	Put(ctx context.Context, key string, data []byte, contentType string) (ObjectMeta, error)
	Get(ctx context.Context, key string) ([]byte, ObjectMeta, bool, error)
	Open(ctx context.Context, key string) (io.ReadSeekCloser, ObjectMeta, bool, error)
	Head(ctx context.Context, key string) (ObjectMeta, bool, error)
	Delete(ctx context.Context, key string) (bool, error)
	List(ctx context.Context, prefix string) ([]ObjectMeta, error)
}

// Open constructs a Backend from cfg.
func Open(cfg Config, clock core.Clock) (Backend, error) {
	if clock == nil {
		clock = core.DefaultClock()
	}
	switch cfg.Kind {
	case KindMemory:
		return NewMemoryBackend(clock), nil
	case KindS3:
		if cfg.S3 == nil {
			return nil, errors.New("S3 storage config missing S3 settings")
		}
		client, err := kitnet.NewS3Client(*cfg.S3)
		if err != nil {
			return nil, err
		}
		client.WithClock(clock)
		return &S3Backend{client: client}, nil
	default:
		if strings.TrimSpace(cfg.Root) == "" {
			return nil, errors.New("local storage root must not be empty")
		}
		absRoot, err := filepath.Abs(cfg.Root)
		if err != nil {
			return nil, err
		}
		absRoot = filepath.Clean(absRoot)
		if err := os.MkdirAll(absRoot, 0o755); err != nil {
			return nil, err
		}
		canonRoot := absRoot
		if resolved, err := filepath.EvalSymlinks(absRoot); err == nil {
			canonRoot = filepath.Clean(resolved)
		}
		osRoot, err := os.OpenRoot(canonRoot)
		if err != nil {
			return nil, err
		}
		return &LocalFSBackend{rootDir: absRoot, root: osRoot, clock: clock}, nil
	}
}

// ── LocalFS backend ──────────────────────────────────────────────────────────

type LocalFSBackend struct {
	rootDir string
	root    *os.Root
	clock   core.Clock
	tmpSeq  atomic.Uint64
}

func (l *LocalFSBackend) Kind() Kind { return KindLocalFS }

// Close releases the underlying os.Root directory handle.
func (l *LocalFSBackend) Close() error {
	if l == nil || l.root == nil {
		return nil
	}
	return l.root.Close()
}

// LocalPath resolves key to its rooted on-disk path beneath LocalFSBackend's root directory.
func (l *LocalFSBackend) LocalPath(key string) (string, error) {
	_, rel, err := l.resolve(key)
	if err != nil {
		return "", err
	}
	return filepath.Join(l.rootDir, rel), nil
}

// PutStream streams r into a temp file under the destination directory, computes SHA-256
// on the fly without buffering the whole object in RAM, and atomically renames it into place.
func (l *LocalFSBackend) PutStream(_ context.Context, key string, r io.Reader, contentType string) (ObjectMeta, error) {
	norm, rel, err := l.resolve(key)
	if err != nil {
		return ObjectMeta{}, err
	}
	tmp, tmpRel, err := l.createTempFor(rel)
	if err != nil {
		return ObjectMeta{}, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = l.root.Remove(tmpRel)
		}
	}()

	h := sha256.New()
	n, copyErr := io.Copy(tmp, io.TeeReader(r, h))
	closeErr := tmp.Close()
	if copyErr != nil {
		return ObjectMeta{}, copyErr
	}
	if closeErr != nil {
		return ObjectMeta{}, closeErr
	}
	if err := l.root.Rename(tmpRel, rel); err != nil {
		return ObjectMeta{}, err
	}
	cleanup = false
	return ObjectMeta{
		Key:            norm,
		Size:           n,
		ContentType:    contentType,
		SHA256:         hex.EncodeToString(h.Sum(nil)),
		LastModifiedMS: l.clock.NowMS(),
	}, nil
}

func (l *LocalFSBackend) createTempFor(rel string) (*os.File, string, error) {
	dir := filepath.Dir(rel)
	if dir != "" && dir != "." {
		if err := l.root.MkdirAll(dir, 0o755); err != nil {
			return nil, "", err
		}
	}
	name := fmt.Sprintf(".upload-%d-%d.tmp", os.Getpid(), l.tmpSeq.Add(1))
	tmpRel := name
	if dir != "" && dir != "." {
		tmpRel = filepath.Join(dir, name)
	}
	f, err := l.root.OpenFile(tmpRel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return nil, "", err
	}
	return f, tmpRel, nil
}

func (l *LocalFSBackend) resolve(key string) (string, string, error) {
	norm, err := NormalizeKey(key)
	if err != nil {
		return "", "", err
	}
	return norm, filepath.FromSlash(norm), nil
}

func (l *LocalFSBackend) Put(_ context.Context, key string, data []byte, contentType string) (ObjectMeta, error) {
	norm, rel, err := l.resolve(key)
	if err != nil {
		return ObjectMeta{}, err
	}
	tmp, tmpRel, err := l.createTempFor(rel)
	if err != nil {
		return ObjectMeta{}, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = l.root.Remove(tmpRel)
		}
	}()
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil {
		return ObjectMeta{}, writeErr
	}
	if closeErr != nil {
		return ObjectMeta{}, closeErr
	}
	if err := l.root.Rename(tmpRel, rel); err != nil {
		return ObjectMeta{}, err
	}
	cleanup = false
	return ObjectMeta{
		Key:            norm,
		Size:           int64(len(data)),
		ContentType:    contentType,
		SHA256:         core.SHA256Hex(data),
		LastModifiedMS: l.clock.NowMS(),
	}, nil
}

func (l *LocalFSBackend) Get(_ context.Context, key string) ([]byte, ObjectMeta, bool, error) {
	norm, rel, err := l.resolve(key)
	if err != nil {
		return nil, ObjectMeta{}, false, err
	}
	f, err := l.root.Open(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ObjectMeta{}, false, nil
		}
		return nil, ObjectMeta{}, false, err
	}
	defer func() { _ = f.Close() }()
	info, _ := f.Stat()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, ObjectMeta{}, false, err
	}
	var lm int64
	if info != nil {
		lm = info.ModTime().UnixMilli()
	}
	return data, ObjectMeta{
		Key:            norm,
		Size:           int64(len(data)),
		SHA256:         core.SHA256Hex(data),
		LastModifiedMS: lm,
	}, true, nil
}

func (l *LocalFSBackend) Open(_ context.Context, key string) (io.ReadSeekCloser, ObjectMeta, bool, error) {
	norm, rel, err := l.resolve(key)
	if err != nil {
		return nil, ObjectMeta{}, false, err
	}
	f, err := l.root.Open(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ObjectMeta{}, false, nil
		}
		return nil, ObjectMeta{}, false, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, ObjectMeta{}, false, err
	}
	return f, ObjectMeta{
		Key:            norm,
		Size:           info.Size(),
		LastModifiedMS: info.ModTime().UnixMilli(),
	}, true, nil
}

func (l *LocalFSBackend) Head(_ context.Context, key string) (ObjectMeta, bool, error) {
	norm, rel, err := l.resolve(key)
	if err != nil {
		return ObjectMeta{}, false, err
	}
	info, err := l.root.Stat(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ObjectMeta{}, false, nil
		}
		return ObjectMeta{}, false, err
	}
	return ObjectMeta{
		Key:            norm,
		Size:           info.Size(),
		LastModifiedMS: info.ModTime().UnixMilli(),
	}, true, nil
}

func (l *LocalFSBackend) Delete(_ context.Context, key string) (bool, error) {
	_, rel, err := l.resolve(key)
	if err != nil {
		return false, err
	}
	err = l.root.Remove(rel)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

func (l *LocalFSBackend) List(_ context.Context, prefix string) ([]ObjectMeta, error) {
	normPrefix := strings.Trim(strings.TrimSpace(strings.ReplaceAll(prefix, "\\", "/")), "/")
	var out []ObjectMeta
	err := fs.WalkDir(l.root.FS(), ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return walkErr
		}
		if normPrefix != "" && !strings.HasPrefix(p, normPrefix) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		out = append(out, ObjectMeta{
			Key:            p,
			Size:           info.Size(),
			LastModifiedMS: info.ModTime().UnixMilli(),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b ObjectMeta) int { return strings.Compare(a.Key, b.Key) })
	return out, nil
}

// ── Memory backend ───────────────────────────────────────────────────────────

type memObject struct {
	data []byte
	meta ObjectMeta
}

type bytesReadSeekCloser struct {
	*bytes.Reader
}

func (bytesReadSeekCloser) Close() error { return nil }

type MemoryBackend struct {
	mu    sync.RWMutex
	clock core.Clock
	items map[string]memObject
}

func NewMemoryBackend(clock core.Clock) *MemoryBackend {
	if clock == nil {
		clock = core.DefaultClock()
	}
	return &MemoryBackend{
		clock: clock,
		items: make(map[string]memObject),
	}
}

func (m *MemoryBackend) Kind() Kind { return KindMemory }

func (m *MemoryBackend) Put(_ context.Context, key string, data []byte, contentType string) (ObjectMeta, error) {
	norm, err := NormalizeKey(key)
	if err != nil {
		return ObjectMeta{}, err
	}
	cp := slices.Clone(data)
	meta := ObjectMeta{
		Key:            norm,
		Size:           int64(len(cp)),
		ContentType:    contentType,
		SHA256:         core.SHA256Hex(cp),
		LastModifiedMS: m.clock.NowMS(),
	}
	m.mu.Lock()
	m.items[norm] = memObject{data: cp, meta: meta}
	m.mu.Unlock()
	return meta, nil
}

func (m *MemoryBackend) Get(_ context.Context, key string) ([]byte, ObjectMeta, bool, error) {
	norm, err := NormalizeKey(key)
	if err != nil {
		return nil, ObjectMeta{}, false, err
	}
	m.mu.RLock()
	obj, ok := m.items[norm]
	m.mu.RUnlock()
	if !ok {
		return nil, ObjectMeta{}, false, nil
	}
	return slices.Clone(obj.data), obj.meta, true, nil
}

func (m *MemoryBackend) Open(_ context.Context, key string) (io.ReadSeekCloser, ObjectMeta, bool, error) {
	norm, err := NormalizeKey(key)
	if err != nil {
		return nil, ObjectMeta{}, false, err
	}
	m.mu.RLock()
	obj, ok := m.items[norm]
	m.mu.RUnlock()
	if !ok {
		return nil, ObjectMeta{}, false, nil
	}
	return bytesReadSeekCloser{bytes.NewReader(obj.data)}, obj.meta, true, nil
}

func (m *MemoryBackend) Head(_ context.Context, key string) (ObjectMeta, bool, error) {
	norm, err := NormalizeKey(key)
	if err != nil {
		return ObjectMeta{}, false, err
	}
	m.mu.RLock()
	obj, ok := m.items[norm]
	m.mu.RUnlock()
	return obj.meta, ok, nil
}

func (m *MemoryBackend) Delete(_ context.Context, key string) (bool, error) {
	norm, err := NormalizeKey(key)
	if err != nil {
		return false, err
	}
	m.mu.Lock()
	_, ok := m.items[norm]
	delete(m.items, norm)
	m.mu.Unlock()
	return ok, nil
}

func (m *MemoryBackend) List(_ context.Context, prefix string) ([]ObjectMeta, error) {
	normPrefix := strings.Trim(strings.TrimSpace(strings.ReplaceAll(prefix, "\\", "/")), "/")
	m.mu.RLock()
	var out []ObjectMeta
	for k, obj := range m.items {
		if normPrefix == "" || strings.HasPrefix(k, normPrefix) {
			out = append(out, obj.meta)
		}
	}
	m.mu.RUnlock()
	slices.SortFunc(out, func(a, b ObjectMeta) int { return strings.Compare(a.Key, b.Key) })
	return out, nil
}

// ── S3 backend ───────────────────────────────────────────────────────────────

type S3Backend struct {
	client *kitnet.S3Client
}

func (s *S3Backend) Kind() Kind { return KindS3 }

func (s *S3Backend) Put(ctx context.Context, key string, data []byte, contentType string) (ObjectMeta, error) {
	meta, err := s.client.Put(ctx, key, data, contentType)
	if err != nil {
		return ObjectMeta{}, err
	}
	return ObjectMeta{
		Key:            meta.Key,
		Size:           int64(meta.Size),
		ContentType:    meta.ContentType,
		SHA256:         core.SHA256Hex(data),
		LastModifiedMS: meta.LastModifiedMS,
	}, nil
}

func (s *S3Backend) Get(ctx context.Context, key string) ([]byte, ObjectMeta, bool, error) {
	data, ok, err := s.client.Get(ctx, key)
	if err != nil || !ok {
		return nil, ObjectMeta{}, ok, err
	}
	return data, ObjectMeta{Key: key, Size: int64(len(data)), SHA256: core.SHA256Hex(data)}, true, nil
}

func (s *S3Backend) Open(ctx context.Context, key string) (io.ReadSeekCloser, ObjectMeta, bool, error) {
	meta, ok, err := s.Head(ctx, key)
	if err != nil || !ok {
		return nil, ObjectMeta{}, ok, err
	}
	return &s3RangeReadSeekCloser{
		ctx:    ctx,
		client: s.client,
		key:    key,
		size:   meta.Size,
		http:   &http.Client{Timeout: 60 * time.Second},
	}, meta, true, nil
}

type s3RangeReadSeekCloser struct {
	ctx    context.Context
	client *kitnet.S3Client
	key    string
	size   int64
	offset int64
	http   *http.Client
}

func (r *s3RangeReadSeekCloser) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.offset >= r.size {
		return 0, io.EOF
	}
	end := min(r.offset+int64(len(p))-1, r.size-1)
	presigned, err := r.client.PresignedGetURL(r.key, 300)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(r.ctx, http.MethodGet, presigned, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", r.offset, end))
	resp, err := r.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("s3 range get %s: status %d", r.key, resp.StatusCode)
	}
	n, readErr := io.ReadFull(resp.Body, p[:end-r.offset+1])
	r.offset += int64(n)
	if errors.Is(readErr, io.ErrUnexpectedEOF) && r.offset >= r.size {
		return n, io.EOF
	}
	return n, readErr
}

func (r *s3RangeReadSeekCloser) Seek(offset int64, whence int) (int64, error) {
	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = r.offset + offset
	case io.SeekEnd:
		next = r.size + offset
	default:
		return 0, errors.New("invalid whence")
	}
	if next < 0 {
		return 0, errors.New("negative seek position")
	}
	r.offset = next
	return r.offset, nil
}

func (r *s3RangeReadSeekCloser) Close() error { return nil }

func (s *S3Backend) Head(ctx context.Context, key string) (ObjectMeta, bool, error) {
	meta, ok, err := s.client.Head(ctx, key)
	if err != nil || !ok {
		return ObjectMeta{}, ok, err
	}
	return ObjectMeta{
		Key:            meta.Key,
		Size:           int64(meta.Size),
		ContentType:    meta.ContentType,
		LastModifiedMS: meta.LastModifiedMS,
	}, true, nil
}

func (s *S3Backend) Delete(ctx context.Context, key string) (bool, error) {
	return s.client.Delete(ctx, key)
}

func (s *S3Backend) List(ctx context.Context, prefix string) ([]ObjectMeta, error) {
	items, err := s.client.List(ctx, prefix)
	if err != nil {
		return nil, err
	}
	out := make([]ObjectMeta, len(items))
	for i, it := range items {
		out[i] = ObjectMeta{
			Key:            it.Key,
			Size:           int64(it.Size),
			ContentType:    it.ContentType,
			LastModifiedMS: it.LastModifiedMS,
		}
	}
	return out, nil
}

// SweepOlderThan deletes objects under prefix whose LastModifiedMS is older than maxAge.
func SweepOlderThan(ctx context.Context, backend Backend, prefix string, maxAge time.Duration, clock core.Clock) (int, error) {
	if clock == nil {
		clock = core.DefaultClock()
	}
	cutoff := clock.NowMS() - maxAge.Milliseconds()
	items, err := backend.List(ctx, prefix)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, it := range items {
		if it.LastModifiedMS > 0 && it.LastModifiedMS < cutoff {
			if ok, err := backend.Delete(ctx, it.Key); err == nil && ok {
				removed++
			}
		}
	}
	return removed, nil
}

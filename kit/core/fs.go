package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

var tmpSeq atomic.Uint64

func siblingTmpPath(target string) (string, error) {
	base := filepath.Base(target)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return "", fmt.Errorf("atomic write target %q must have a file name", target)
	}
	dir := filepath.Dir(target)
	seq := tmpSeq.Add(1)
	name := fmt.Sprintf(".%s.%d.%d.tmp", base, os.Getpid(), seq)
	return filepath.Join(dir, name), nil
}

// WriteAtomic writes data crash-safely via a unique sibling temp file, fsync, and atomic rename.
func WriteAtomic(path string, data []byte) error {
	return writeAtomic(path, data, false)
}

// WriteAtomicPrivate writes data crash-safely with owner-only 0600 permissions on Unix.
func WriteAtomicPrivate(path string, data []byte) error {
	return writeAtomic(path, data, true)
}

func writeAtomic(path string, data []byte, ownerOnly bool) error {
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmp, err := siblingTmpPath(path)
	if err != nil {
		return err
	}

	perm := os.FileMode(0o644)
	if ownerOnly {
		perm = 0o600
	}

	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}

	writeErr := func() error {
		if _, err := f.Write(data); err != nil {
			return err
		}
		if err := f.Sync(); err != nil {
			return err
		}
		if ownerOnly {
			if err := enforceOwnerOnly(tmp); err != nil {
				return err
			}
		}
		return f.Close()
	}()
	if writeErr != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return writeErr
	}

	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// WriteJSONAtomic marshals v as indented JSON (with trailing newline) and writes it atomically.
func WriteJSONAtomic(path string, v any, ownerOnly bool) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeAtomic(path, data, ownerOnly)
}

// ReadJSON reads and decodes JSON from path into a typed value T.
func ReadJSON[T any](path string) (T, error) {
	var out T
	data, err := os.ReadFile(path)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, err
	}
	return out, nil
}

// ErrPathEscape is returned when a relative path attempts to escape a RootedPath base directory.
var ErrPathEscape = errors.New("path escapes root directory")

// RootedPath resolves untrusted relative paths strictly beneath an immutable root directory.
type RootedPath struct {
	root string
}

// NewRootedPath normalizes root into a RootedPath guard.
func NewRootedPath(root string) (RootedPath, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return RootedPath{}, err
	}
	return RootedPath{root: filepath.Clean(abs)}, nil
}

// Root returns the cleaned absolute root path.
func (r RootedPath) Root() string {
	return r.root
}

// Join safely resolves rel inside r.root, rejecting absolute paths or ".." escapes.
func (r RootedPath) Join(rel string) (string, error) {
	if filepath.IsAbs(rel) {
		return "", ErrPathEscape
	}
	joined := filepath.Clean(filepath.Join(r.root, rel))
	if joined == r.root {
		return joined, nil
	}
	prefix := r.root + string(filepath.Separator)
	if !strings.HasPrefix(joined, prefix) {
		return "", ErrPathEscape
	}
	return joined, nil
}

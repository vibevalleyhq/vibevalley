//go:build !windows

package durable

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"
)

var (
	dirLeaseMu   sync.Mutex
	heldDirLocks = make(map[string]struct{})
)

type dirLease struct {
	canonical string
	file      *os.File
}

func acquireDirLease(dir, lockName string) (*dirLease, error) {
	lockPath := filepath.Join(dir, lockName)
	canonical, err := filepath.Abs(lockPath)
	if err != nil {
		canonical = lockPath
	}

	dirLeaseMu.Lock()
	if _, busy := heldDirLocks[canonical]; busy {
		dirLeaseMu.Unlock()
		return nil, NewError(ErrInvalid, fmt.Sprintf("jsonl storage lock %s: already held", dir))
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		dirLeaseMu.Unlock()
		return nil, WrapError(ErrInvalid, fmt.Sprintf("jsonl storage lock %s", dir), err)
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		dirLeaseMu.Unlock()
		return nil, WrapError(ErrInvalid, fmt.Sprintf("jsonl storage lock %s", dir), err)
	}
	heldDirLocks[canonical] = struct{}{}
	dirLeaseMu.Unlock()
	return &dirLease{canonical: canonical, file: f}, nil
}

func (l *dirLease) Release() {
	if l == nil {
		return
	}
	dirLeaseMu.Lock()
	if l.file != nil {
		_ = unix.Flock(int(l.file.Fd()), unix.LOCK_UN)
		_ = l.file.Close()
		l.file = nil
	}
	delete(heldDirLocks, l.canonical)
	dirLeaseMu.Unlock()
}

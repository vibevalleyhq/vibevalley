//go:build unix

package env

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// HomeLock is an exclusive advisory flock guard on $VIBEVALLEY_HOME/server.lock.
type HomeLock struct {
	file *os.File
	path string
}

func (l *HomeLock) Path() string { return l.path }

func (l *HomeLock) Close() error {
	if l == nil || l.file == nil {
		return nil
	}
	_ = unix.Flock(int(l.file.Fd()), unix.LOCK_UN)
	err := l.file.Close()
	l.file = nil
	return err
}

// AcquireLock acquires an exclusive non-blocking flock on <home>/server.lock.
func AcquireLock(home string) (*HomeLock, error) {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, &HomeLockError{Path: filepath.Join(home, LockFile), Cause: err}
	}
	path := filepath.Join(home, LockFile)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, &HomeLockError{Path: path, Cause: err}
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			var pidPtr *uint32
			if raw, rerr := io.ReadAll(f); rerr == nil {
				if v, perr := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 32); perr == nil {
					p := uint32(v)
					pidPtr = &p
				}
			}
			_ = f.Close()
			return nil, &HomeLockError{AlreadyLocked: true, Path: path, Pid: pidPtr}
		}
		_ = f.Close()
		return nil, &HomeLockError{Path: path, Cause: err}
	}
	_ = f.Truncate(0)
	_, _ = f.Seek(0, io.SeekStart)
	_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
	_ = f.Sync()
	return &HomeLock{file: f, path: path}, nil
}

// IsPIDAlive reports whether pid refers to a live process on Unix (kill(pid, 0)).
func IsPIDAlive(pid uint32) bool {
	if pid == 0 {
		return false
	}
	err := unix.Kill(int(pid), 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

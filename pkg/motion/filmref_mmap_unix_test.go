//go:build unix

package motion_test

import (
	"os"
	"syscall"
	"unsafe"
)

func mapOrReadFile(path string) ([]byte, func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	size := st.Size()
	if size <= 0 {
		return nil, nil, nil
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, int(size), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		raw, rerr := os.ReadFile(path)
		return raw, nil, rerr
	}
	if len(data) > 0 {
		// Hint XNU/Linux VM pager to asynchronously read-ahead sequential stream pages.
		const madvSequential = 2
		_, _, _ = syscall.Syscall(syscall.SYS_MADVISE, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), madvSequential)
	}
	return data, func() { _ = syscall.Munmap(data) }, nil
}

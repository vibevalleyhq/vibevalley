//go:build darwin || linux

package pty

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"syscall"

	creackpty "github.com/creack/pty"
	"golang.org/x/sys/unix"

	"vibevalley.dev/vibevalley/kit/core"
)

// macOS openpty uses ptsname's static buffer; serialize PTY opens across goroutines.
var openptyMu sync.Mutex

// MasterHandle is a duplicated master descriptor handle safe for concurrent
// foreground-process-group queries from session handles.
type MasterHandle struct {
	mu     sync.Mutex
	fd     int
	closed bool
}

// ForegroundPGID returns the foreground process group ID on this PTY master.
func (h *MasterHandle) ForegroundPGID() (int, bool) {
	if h == nil {
		return 0, false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.fd < 0 {
		return 0, false
	}
	return ForegroundPGID(h.fd)
}

// Close closes the duplicated master descriptor idempotently.
func (h *MasterHandle) Close() error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.fd < 0 {
		return nil
	}
	h.closed = true
	fd := h.fd
	h.fd = -1
	return unix.Close(fd)
}

// Pty owns a live OS pseudo-terminal, its helper goroutines, backpressure
// budget, and any isolated hook runtime directory.
type Pty struct {
	mu          sync.Mutex
	master      *os.File
	slave       *os.File
	pid         int
	hasPID      bool
	budget      *Budget
	writeCh     chan []byte
	doneCh      chan struct{}
	wakeW       int
	hookRuntime *HookRuntime
	history     *RingBuffer
	closed      closedFlag
}

// Spawn opens a PTY at opts.Size, launches the child process, and starts reader,
// writer, and child-waiter goroutines.
func Spawn(opts SpawnOptions, resolved ResolvedTerminalHooks, onEvent func(Event) bool) (*Pty, *MasterHandle, error) {
	if onEvent == nil {
		onEvent = func(Event) bool { return true }
	}
	master, slave, err := openUnixPty(opts.Size)
	if err != nil {
		return nil, nil, spawnErr(err)
	}

	cmdBuilder, hookRT, err := buildCommand(opts, resolved)
	if err != nil {
		_ = master.Close()
		_ = slave.Close()
		return nil, nil, err
	}

	cmd, err := cmdBuilder.buildExecCmd(slave)
	if err != nil {
		_ = master.Close()
		_ = slave.Close()
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}

	if err := cmd.Start(); err != nil {
		_ = master.Close()
		_ = slave.Close()
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}

	pid := cmd.Process.Pid
	masterFD := int(master.Fd())
	if err := unix.SetNonblock(masterFD, true); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = master.Close()
		_ = slave.Close()
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}

	readFD, err := dupCloexec(masterFD)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = master.Close()
		_ = slave.Close()
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}
	writeFD, err := dupCloexec(masterFD)
	if err != nil {
		_ = unix.Close(readFD)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = master.Close()
		_ = slave.Close()
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}
	handleFD, err := dupCloexec(masterFD)
	if err != nil {
		_ = unix.Close(readFD)
		_ = unix.Close(writeFD)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = master.Close()
		_ = slave.Close()
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}

	wakeR, wakeW, err := cloexecPipe()
	if err != nil {
		_ = unix.Close(readFD)
		_ = unix.Close(writeFD)
		_ = unix.Close(handleFD)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = master.Close()
		_ = slave.Close()
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}
	wakeR2, err := dupCloexec(wakeR)
	if err != nil {
		_ = unix.Close(wakeR)
		_ = unix.Close(wakeW)
		_ = unix.Close(readFD)
		_ = unix.Close(writeFD)
		_ = unix.Close(handleFD)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = master.Close()
		_ = slave.Close()
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}

	budget := NewBudget()
	var ring *RingBuffer
	if opts.HistoryCapacity > 0 {
		ring = NewRingBuffer(opts.HistoryCapacity)
	}
	p := &Pty{
		master:      master,
		slave:       slave,
		pid:         pid,
		hasPID:      pid > 0,
		budget:      budget,
		writeCh:     make(chan []byte, 256),
		doneCh:      make(chan struct{}),
		wakeW:       wakeW,
		hookRuntime: hookRT,
		history:     ring,
	}

	tasks := core.NewTaskGroup(context.Background())
	tasks.Go("pty-read", func(context.Context) {
		unixReadLoop(readFD, wakeR, budget, ring, onEvent)
	})
	tasks.Go("pty-write", func(context.Context) {
		unixWriteLoop(writeFD, wakeR2, p.writeCh, p.doneCh)
	})
	tasks.Go("pty-wait", func(context.Context) {
		unixWaitLoop(cmd, onEvent)
	})

	return p, &MasterHandle{fd: handleFD}, nil
}

// Budget returns the PTY reader backpressure budget.
func (p *Pty) Budget() *Budget {
	return p.budget
}

// PID returns the child process ID if known.
func (p *Pty) PID() (int, bool) {
	return p.pid, p.hasPID
}

// History returns a chronological copy of retained raw output bytes when HistoryCapacity > 0.
func (p *Pty) History() []byte {
	if p.history == nil {
		return nil
	}
	return p.history.Bytes()
}

// Write enqueues bytes to be written to the PTY master without blocking on Shutdown.
func (p *Pty) Write(data []byte) {
	if len(data) == 0 || p.closed.isClosed() {
		return
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	select {
	case p.writeCh <- cp:
	case <-p.doneCh:
	}
}

// Resize updates the PTY window size (sending SIGWINCH to the foreground process group).
func (p *Pty) Resize(size Size) {
	p.mu.Lock()
	master := p.master
	p.mu.Unlock()
	if master == nil {
		return
	}
	_ = creackpty.Setsize(master, toCreackWinsize(size))
}

// ForegroundPGID returns the foreground process group ID on the PTY master.
func (p *Pty) ForegroundPGID() (int, bool) {
	p.mu.Lock()
	master := p.master
	p.mu.Unlock()
	if master == nil {
		return 0, false
	}
	return ForegroundPGID(int(master.Fd()))
}

// ReleaseSlave closes the parent's copy of the slave descriptor once the child exits.
func (p *Pty) ReleaseSlave() {
	p.mu.Lock()
	slave := p.slave
	p.slave = nil
	p.mu.Unlock()
	if slave != nil {
		_ = slave.Close()
	}
}

// Shutdown stops helper goroutines, closes PTY descriptors, and cleans up hook shims.
func (p *Pty) Shutdown() {
	if !p.closed.mark() {
		return
	}
	p.budget.Close()
	close(p.doneCh)

	p.mu.Lock()
	wakeW := p.wakeW
	p.wakeW = -1
	slave := p.slave
	p.slave = nil
	master := p.master
	p.master = nil
	hookRT := p.hookRuntime
	p.hookRuntime = nil
	p.mu.Unlock()

	if wakeW >= 0 {
		_ = unix.Close(wakeW)
	}
	if slave != nil {
		_ = slave.Close()
	}
	if master != nil {
		_ = master.Close()
	}
	if hookRT != nil {
		_ = hookRT.Close()
	}
}

func toCreackWinsize(size Size) *creackpty.Winsize {
	rows := max(size.Rows, 1)
	cols := max(size.Cols, 1)
	return &creackpty.Winsize{
		Rows: rows,
		Cols: cols,
		X:    cols * size.CellWidthPx,
		Y:    rows * size.CellHeightPx,
	}
}

func openUnixPty(size Size) (*os.File, *os.File, error) {
	openptyMu.Lock()
	master, slave, err := creackpty.Open()
	openptyMu.Unlock()
	if err != nil {
		return nil, nil, err
	}
	unix.CloseOnExec(int(master.Fd()))
	unix.CloseOnExec(int(slave.Fd()))
	if err := creackpty.Setsize(master, toCreackWinsize(size)); err != nil {
		_ = master.Close()
		_ = slave.Close()
		return nil, nil, err
	}
	return master, slave, nil
}

func dupCloexec(fd int) (int, error) {
	return unix.FcntlInt(uintptr(fd), unix.F_DUPFD_CLOEXEC, 0)
}

func cloexecPipe() (int, int, error) {
	var fds [2]int
	if err := unix.Pipe(fds[:]); err != nil {
		return -1, -1, err
	}
	unix.CloseOnExec(fds[0])
	unix.CloseOnExec(fds[1])
	return fds[0], fds[1], nil
}

func waitReady(fd int, events int16, wakeFD int) bool {
	for {
		pfds := []unix.PollFd{
			{Fd: int32(fd), Events: events},
			{Fd: int32(wakeFD), Events: unix.POLLIN},
		}
		n, err := unix.Poll(pfds, -1)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return false
		}
		if n <= 0 {
			continue
		}
		if pfds[1].Revents != 0 {
			return false
		}
		if pfds[0].Revents != 0 {
			return true
		}
	}
}

func unixReadLoop(fd int, wakeFD int, budget *Budget, ring *RingBuffer, onEvent func(Event) bool) {
	defer func() {
		_ = unix.Close(fd)
		_ = unix.Close(wakeFD)
	}()
	buf := make([]byte, readChunkSize)
	for {
		if !waitReady(fd, unix.POLLIN, wakeFD) {
			return
		}
		n, err := unix.Read(fd, buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			if ring != nil {
				_, _ = ring.Write(chunk)
			}
			if !budget.Acquire(n) || !onEvent(Event{Kind: EventData, Data: chunk}) {
				return
			}
			continue
		}
		if err != nil {
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EINTR) {
				continue
			}
		}
		// 0 or EIO: every slave descriptor is closed.
		_ = onEvent(Event{Kind: EventEOF})
		return
	}
}

func unixWriteLoop(fd int, wakeFD int, ch <-chan []byte, done <-chan struct{}) {
	defer func() {
		_ = unix.Close(fd)
		_ = unix.Close(wakeFD)
	}()
	for {
		select {
		case <-done:
			return
		case data := <-ch:
			rest := data
			for len(rest) > 0 {
				n, err := unix.Write(fd, rest)
				if n > 0 {
					rest = rest[n:]
					continue
				}
				if err == nil {
					break
				}
				if errors.Is(err, unix.EINTR) {
					continue
				}
				if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) {
					if !waitReady(fd, unix.POLLOUT, wakeFD) {
						return
					}
					continue
				}
				return
			}
		}
	}
}

func unixWaitLoop(cmd *exec.Cmd, onEvent func(Event) bool) {
	err := cmd.Wait()
	var code *int
	if err == nil {
		zero := 0
		code = &zero
	} else {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
				if !ws.Signaled() {
					c := ws.ExitStatus()
					code = &c
				}
			}
		}
	}
	_ = onEvent(Event{Kind: EventChildExited, ExitCode: code})
}

// ForegroundPGID returns the foreground process group ID for a terminal file descriptor.
func ForegroundPGID(fd int) (int, bool) {
	pgid, err := unix.IoctlGetInt(fd, unix.TIOCGPGRP)
	if err != nil || pgid <= 0 {
		return 0, false
	}
	return pgid, true
}

// Signal sends sig to pid (or process group -pid when negative).
// 0 and -1 are refused to avoid signaling our own group or all processes.
func Signal(pid int, sig unix.Signal) {
	if pid != 0 && pid != -1 {
		_ = unix.Kill(pid, sig)
	}
}

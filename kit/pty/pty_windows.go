//go:build windows

package pty

import (
	"context"
	"os"
	"sync"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"vibevalley.dev/vibevalley/kit/core"
)

// MasterHandle is a lightweight handle for foreground queries (ConPTY does not
// expose POSIX foreground PGIDs, so ForegroundPGID reports false).
type MasterHandle struct {
	mu     sync.Mutex
	closed bool
}

// ForegroundPGID always returns (0, false) on Windows ConPTY.
func (h *MasterHandle) ForegroundPGID() (int, bool) {
	return 0, false
}

// Close marks the handle closed.
func (h *MasterHandle) Close() error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
	return nil
}

// Pty owns a Windows ConPTY pseudo console, its attached child process,
// reader/writer pipes, backpressure budget, and isolated hook runtime.
type Pty struct {
	mu          sync.Mutex
	hpc         windows.Handle
	procHandle  windows.Handle
	inWrite     *os.File
	outRead     *os.File
	pid         int
	hasPID      bool
	budget      *Budget
	writeCh     chan []byte
	doneCh      chan struct{}
	hookRuntime *HookRuntime
	history     *RingBuffer
	closed      closedFlag
}

// Spawn creates a Windows ConPTY pseudo console, spawns the child process
// attached to it via PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, and starts reader,
// writer, and waiter goroutines.
func Spawn(opts SpawnOptions, resolved ResolvedTerminalHooks, onEvent func(Event) bool) (*Pty, *MasterHandle, error) {
	if onEvent == nil {
		onEvent = func(Event) bool { return true }
	}

	var inRead, inWrite windows.Handle
	if err := windows.CreatePipe(&inRead, &inWrite, nil, 0); err != nil {
		return nil, nil, spawnErr(err)
	}
	var outRead, outWrite windows.Handle
	if err := windows.CreatePipe(&outRead, &outWrite, nil, 0); err != nil {
		_ = windows.CloseHandle(inRead)
		_ = windows.CloseHandle(inWrite)
		return nil, nil, spawnErr(err)
	}

	coord := toWinCoord(opts.Size)
	var hpc windows.Handle
	if err := windows.CreatePseudoConsole(coord, inRead, outWrite, 0, &hpc); err != nil {
		_ = windows.CloseHandle(inRead)
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		_ = windows.CloseHandle(outWrite)
		return nil, nil, spawnErr(err)
	}
	// Pseudo console now owns duplicates of the child-side pipe handles.
	_ = windows.CloseHandle(inRead)
	_ = windows.CloseHandle(outWrite)

	cmdBuilder, hookRT, err := buildCommand(opts, resolved)
	if err != nil {
		windows.ClosePseudoConsole(hpc)
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		return nil, nil, err
	}

	attrList, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		windows.ClosePseudoConsole(hpc)
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}
	defer attrList.Delete()

	var hpcVal unsafe.Pointer
	*(*windows.Handle)(unsafe.Pointer(&hpcVal)) = hpc
	if err := attrList.Update(
		windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE,
		hpcVal,
		unsafe.Sizeof(hpc),
	); err != nil {
		windows.ClosePseudoConsole(hpc)
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}

	cmdLine, shell := cmdBuilder.commandLine()
	cmdLinePtr, err := windows.UTF16PtrFromString(cmdLine)
	if err != nil {
		windows.ClosePseudoConsole(hpc)
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}
	cwdPtr, err := windows.UTF16PtrFromString(cmdBuilder.resolveCwd())
	if err != nil {
		windows.ClosePseudoConsole(hpc)
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}

	envBlock := createWindowsEnvBlock(cmdBuilder.EnvList(shell))
	var envPtr *uint16
	if len(envBlock) > 0 {
		envPtr = &envBlock[0]
	}

	var si windows.StartupInfoEx
	si.StartupInfo.Cb = uint32(unsafe.Sizeof(si))
	si.ProcThreadAttributeList = attrList.List()

	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT)
	if err := windows.CreateProcess(
		nil,
		cmdLinePtr,
		nil,
		nil,
		false,
		flags,
		envPtr,
		cwdPtr,
		&si.StartupInfo,
		&pi,
	); err != nil {
		windows.ClosePseudoConsole(hpc)
		_ = windows.CloseHandle(inWrite)
		_ = windows.CloseHandle(outRead)
		_ = hookRT.Close()
		return nil, nil, spawnErr(err)
	}
	_ = windows.CloseHandle(pi.Thread)

	budget := NewBudget()
	var ring *RingBuffer
	if opts.HistoryCapacity > 0 {
		ring = NewRingBuffer(opts.HistoryCapacity)
	}
	inFile := os.NewFile(uintptr(inWrite), "conpty-in")
	outFile := os.NewFile(uintptr(outRead), "conpty-out")

	p := &Pty{
		hpc:         hpc,
		procHandle:  pi.Process,
		inWrite:     inFile,
		outRead:     outFile,
		pid:         int(pi.ProcessId),
		hasPID:      pi.ProcessId > 0,
		budget:      budget,
		writeCh:     make(chan []byte, 256),
		doneCh:      make(chan struct{}),
		hookRuntime: hookRT,
		history:     ring,
	}

	tasks := core.NewTaskGroup(context.Background())
	tasks.Go("conpty-read", func(context.Context) {
		winReadLoop(outFile, budget, ring, onEvent)
	})
	tasks.Go("conpty-write", func(context.Context) {
		winWriteLoop(inFile, p.writeCh, p.doneCh)
	})
	tasks.Go("conpty-wait", func(context.Context) {
		winWaitLoop(pi.Process, onEvent)
	})

	return p, &MasterHandle{}, nil
}

// Budget returns the PTY reader backpressure budget.
func (p *Pty) Budget() *Budget {
	return p.budget
}

// PID returns the child process ID if known.
func (p *Pty) PID() (int, bool) {
	return p.pid, p.hasPID
}

// History returns retained raw output bytes when HistoryCapacity > 0.
func (p *Pty) History() []byte {
	if p.history == nil {
		return nil
	}
	return p.history.Bytes()
}

// Write enqueues bytes to be written to the ConPTY input pipe.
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

// Resize resizes the Windows ConPTY pseudo console.
func (p *Pty) Resize(size Size) {
	p.mu.Lock()
	hpc := p.hpc
	p.mu.Unlock()
	if hpc == 0 {
		return
	}
	_ = windows.ResizePseudoConsole(hpc, toWinCoord(size))
}

// ForegroundPGID returns (0, false) on Windows ConPTY.
func (p *Pty) ForegroundPGID() (int, bool) {
	return 0, false
}

// ReleaseSlave is a no-op on Windows ConPTY (child pipe handles are already closed).
func (p *Pty) ReleaseSlave() {}

// Shutdown closes the ConPTY pseudo console, pipes, process handle, and hook shims.
func (p *Pty) Shutdown() {
	if !p.closed.mark() {
		return
	}
	p.budget.Close()
	close(p.doneCh)

	p.mu.Lock()
	hpc := p.hpc
	p.hpc = 0
	inFile := p.inWrite
	p.inWrite = nil
	outFile := p.outRead
	p.outRead = nil
	proc := p.procHandle
	p.procHandle = 0
	hookRT := p.hookRuntime
	p.hookRuntime = nil
	p.mu.Unlock()

	if hpc != 0 {
		windows.ClosePseudoConsole(hpc)
	}
	if inFile != nil {
		_ = inFile.Close()
	}
	if outFile != nil {
		_ = outFile.Close()
	}
	if proc != 0 {
		_ = windows.CloseHandle(proc)
	}
	if hookRT != nil {
		_ = hookRT.Close()
	}
}

// ProcessCwd is not supported via procfs on Windows and returns ("", false).
func ProcessCwd(_ int) (string, bool) {
	return "", false
}

// ForegroundPGID returns (0, false) on Windows.
func ForegroundPGID(_ int) (int, bool) {
	return 0, false
}

func toWinCoord(size Size) windows.Coord {
	cols := max(int16(size.Cols), 1)
	rows := max(int16(size.Rows), 1)
	return windows.Coord{X: cols, Y: rows}
}

func createWindowsEnvBlock(env []string) []uint16 {
	if len(env) == 0 {
		return nil
	}
	var out []uint16
	for _, entry := range env {
		out = append(out, utf16.Encode([]rune(entry))...)
		out = append(out, 0)
	}
	out = append(out, 0)
	return out
}

func winReadLoop(outFile *os.File, budget *Budget, ring *RingBuffer, onEvent func(Event) bool) {
	buf := make([]byte, readChunkSize)
	for {
		n, err := outFile.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			if ring != nil {
				_, _ = ring.Write(chunk)
			}
			if !budget.Acquire(n) || !onEvent(Event{Kind: EventData, Data: chunk}) {
				return
			}
		}
		if err != nil {
			_ = onEvent(Event{Kind: EventEOF})
			return
		}
	}
}

func winWriteLoop(inFile *os.File, ch <-chan []byte, done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case data := <-ch:
			if len(data) == 0 {
				continue
			}
			if _, err := inFile.Write(data); err != nil {
				return
			}
		}
	}
}

func winWaitLoop(proc windows.Handle, onEvent func(Event) bool) {
	_, _ = windows.WaitForSingleObject(proc, windows.INFINITE)
	var exitCode uint32
	var code *int
	if err := windows.GetExitCodeProcess(proc, &exitCode); err == nil {
		c := int(exitCode)
		code = &c
	}
	_ = onEvent(Event{Kind: EventChildExited, ExitCode: code})
}

func (p *Pty) terminateProcess() {
	p.mu.Lock()
	proc := p.procHandle
	p.mu.Unlock()
	if proc != 0 {
		_ = windows.TerminateProcess(proc, 1)
	}
}

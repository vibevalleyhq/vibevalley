package core

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	captureKillGrace = 200 * time.Millisecond

	// MaxChildLineBytes caps a single stdout/stderr line read from a LineChild
	// subprocess so an unbounded line without '\n' cannot exhaust memory.
	MaxChildLineBytes = 16 * 1024 * 1024
)

// ErrChildLineTooLong is returned when a subprocess emits a single line
// exceeding MaxChildLineBytes without a newline terminator.
var ErrChildLineTooLong = errors.New("child output line exceeded 16 MiB limit")

func readLineBounded(br *bufio.Reader, maxBytes int) (string, error) {
	var buf bytes.Buffer
	for {
		frag, err := br.ReadSlice('\n')
		if buf.Len()+len(frag) > maxBytes {
			return "", ErrChildLineTooLong
		}
		if err == nil {
			if buf.Len() == 0 {
				return string(frag), nil
			}
			buf.Write(frag)
			return buf.String(), nil
		}
		if len(frag) > 0 {
			buf.Write(frag)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		return buf.String(), err
	}
}

func buildChildEnv(spec SpawnSpec) []string {
	envMap := map[string]string{}
	var envOrder []string
	setEnv := func(k, v string) {
		if _, exists := envMap[k]; !exists {
			envOrder = append(envOrder, k)
		}
		envMap[k] = v
	}
	if spec.Options != nil && spec.Options.HasBaseEnv {
		for _, kv := range spec.Options.BaseEnv {
			setEnv(kv.Key, kv.Value)
		}
	} else {
		for _, entry := range os.Environ() {
			if k, v, ok := strings.Cut(entry, "="); ok {
				setEnv(k, v)
			}
		}
	}
	if _, ok := envMap["PATH"]; !ok || (spec.Options == nil || !spec.Options.HasBaseEnv) {
		setEnv("PATH", childPathEnv())
	}
	if spec.Options != nil {
		for _, name := range spec.Options.UnsetEnv {
			delete(envMap, name)
		}
	}
	for _, name := range spec.EnvRemove {
		delete(envMap, name)
	}
	for _, kv := range spec.Env {
		setEnv(kv.Key, kv.Value)
	}
	envSlice := make([]string, 0, len(envMap))
	for _, k := range envOrder {
		if v, ok := envMap[k]; ok {
			envSlice = append(envSlice, k+"="+v)
		}
	}
	return envSlice
}

func extraBinaryDirs() []string {
	var dirs []string
	if home := os.Getenv("HOME"); home != "" {
		for _, sub := range []string{
			".local/bin",
			".claude/local",
			".opencode/bin",
			".bun/bin",
			".npm-global/bin",
			".volta/bin",
			".cargo/bin",
			".local/share/mise/shims",
		} {
			dirs = append(dirs, filepath.Join(home, sub))
		}
	}
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	return dirs
}

func searchDirs() []string {
	var dirs []string
	seen := make(map[string]struct{})
	if pathEnv := os.Getenv("PATH"); pathEnv != "" {
		for _, p := range filepath.SplitList(pathEnv) {
			if p == "" {
				continue
			}
			if _, ok := seen[p]; !ok {
				seen[p] = struct{}{}
				dirs = append(dirs, p)
			}
		}
	}
	for _, dir := range extraBinaryDirs() {
		if _, ok := seen[dir]; !ok {
			seen[dir] = struct{}{}
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

func childPathEnv() string {
	return strings.Join(searchDirs(), string(os.PathListSeparator))
}

var (
	binaryOverridesMu sync.Mutex
	binaryOverrides   = map[string]string{}
)

// SetBinary overrides the executable path for command (`claude`, `codex`, ...);
// empty path reverts to PATH lookup.
func SetBinary(command string, path string) {
	binaryOverridesMu.Lock()
	defer binaryOverridesMu.Unlock()
	if path == "" {
		delete(binaryOverrides, command)
	} else {
		binaryOverrides[command] = path
	}
}

func envBinaryOverride(name string) string {
	repl := strings.NewReplacer("-", "_", ":", "_", ".", "_")
	key := "OAR_" + strings.ToUpper(repl.Replace(name)) + "_BIN"
	return os.Getenv(key)
}

// FindBinary locates an executable honoring SetBinary, OAR_<CMD>_BIN, and extended PATH.
func FindBinary(name string) (string, bool) {
	binaryOverridesMu.Lock()
	chosen := binaryOverrides[name]
	binaryOverridesMu.Unlock()
	if chosen == "" {
		chosen = envBinaryOverride(name)
	}
	if chosen != "" {
		if isExecutableFile(chosen) {
			return chosen, true
		}
		return "", false
	}
	if filepath.IsAbs(name) || strings.ContainsRune(name, filepath.Separator) {
		if isExecutableFile(name) {
			return name, true
		}
		return "", false
	}
	for _, dir := range searchDirs() {
		candidate := filepath.Join(dir, name)
		if isExecutableFile(candidate) {
			return candidate, true
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	return "", false
}

// RequireBinary returns the binary path or NotAvailableError.
func RequireBinary(name string) (string, error) {
	if p, ok := FindBinary(name); ok {
		return p, nil
	}
	return "", NotAvailableError(fmt.Sprintf("`%s` was not found on PATH", name))
}

// ResolveBinary returns opts.BinPath if set, else RequireBinary(name).
func (o *SessionOptions) ResolveBinary(name string) (string, error) {
	if o != nil && o.BinPath != "" {
		return o.BinPath, nil
	}
	return RequireBinary(name)
}

// CommandOutput holds bounded captured output of RunOutputWithTimeout.
type CommandOutput struct {
	ProcessState    *os.ProcessState
	Stdout          []byte
	Stderr          []byte
	StdoutTruncated bool
	StderrTruncated bool
	TimedOut        bool
}

func (o *CommandOutput) Code() (int, bool) {
	if o == nil || o.ProcessState == nil {
		return 0, false
	}
	return o.ProcessState.ExitCode(), true
}

func (o *CommandOutput) Success() bool {
	return o != nil && !o.TimedOut && o.ProcessState != nil && o.ProcessState.Success()
}

func (o *CommandOutput) StdoutLossy() string {
	s := string(o.Stdout)
	if o.StdoutTruncated {
		s += "\n[truncated]"
	}
	return s
}

func (o *CommandOutput) StderrLossy() string {
	s := string(o.Stderr)
	if o.StderrTruncated {
		s += "\n[truncated]"
	}
	return s
}

type boundedPipeWriter struct {
	maxBytes  int
	buf       bytes.Buffer
	truncated bool
}

func (w *boundedPipeWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if w.maxBytes < 0 {
		_, _ = w.buf.Write(p)
		return len(p), nil
	}
	rem := w.maxBytes - w.buf.Len()
	if rem > 0 {
		take := min(len(p), rem)
		_, _ = w.buf.Write(p[:take])
	}
	if len(p) > rem {
		w.truncated = true
	}
	return len(p), nil
}

// RunOutputWithTimeout runs cmd in its own process group with a hard timeout and optional byte cap per stream (maxBytes < 0 means unlimited).
func RunOutputWithTimeout(ctx context.Context, cmd *exec.Cmd, timeout time.Duration, maxBytes int) (*CommandOutput, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if cmd.Err != nil {
		return nil, cmd.Err
	}

	runCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	runCmd := exec.CommandContext(runCtx, cmd.Path)
	if len(cmd.Args) > 0 {
		runCmd.Args = cmd.Args
	}
	runCmd.Dir = cmd.Dir
	runCmd.Env = cmd.Env
	runCmd.Stdin = cmd.Stdin
	runCmd.ExtraFiles = cmd.ExtraFiles
	if cmd.SysProcAttr != nil {
		attr := *cmd.SysProcAttr
		runCmd.SysProcAttr = &attr
	}
	configureProcessGroup(runCmd)

	outBuf := &boundedPipeWriter{maxBytes: maxBytes}
	errBuf := &boundedPipeWriter{maxBytes: maxBytes}
	runCmd.Stdout = outBuf
	runCmd.Stderr = errBuf
	runCmd.Cancel = func() error {
		if runCmd.Process == nil {
			return nil
		}
		return cancelProcessGroup(runCmd.Process.Pid)
	}
	runCmd.WaitDelay = captureKillGrace

	if err := runCmd.Start(); err != nil {
		return nil, err
	}
	pid := 0
	if runCmd.Process != nil {
		pid = runCmd.Process.Pid
	}

	waitErr := runCmd.Wait()
	if runCtx.Err() != nil {
		ensureProcessGroupDead(pid)
		return &CommandOutput{
			ProcessState:    nil,
			Stdout:          append([]byte(nil), outBuf.buf.Bytes()...),
			Stderr:          append([]byte(nil), errBuf.buf.Bytes()...),
			StdoutTruncated: outBuf.truncated,
			StderrTruncated: errBuf.truncated,
			TimedOut:        true,
		}, nil
	}
	if runCmd.ProcessState == nil && waitErr != nil {
		return nil, waitErr
	}
	return &CommandOutput{
		ProcessState:    runCmd.ProcessState,
		Stdout:          append([]byte(nil), outBuf.buf.Bytes()...),
		Stderr:          append([]byte(nil), errBuf.buf.Bytes()...),
		StdoutTruncated: outBuf.truncated,
		StderrTruncated: errBuf.truncated,
		TimedOut:        false,
	}, nil
}

// RunCapture runs binary with args and returns stdout if exit code is 0.
func RunCapture(ctx context.Context, binary string, args []string, timeout time.Duration) (string, bool) {
	ok, text, ran := RunCaptureStreams(ctx, binary, args, timeout, false)
	if !ran || !ok {
		return "", false
	}
	return text, true
}

// RunCaptureStreams runs binary with args and returns (success, text, ran).
func RunCaptureStreams(ctx context.Context, binary string, args []string, timeout time.Duration, withStderr bool) (bool, string, bool) {
	cmd := exec.Command(binary, args...)
	cmd.Env = append(os.Environ(), "PATH="+childPathEnv())
	out, err := RunOutputWithTimeout(ctx, cmd, timeout, -1)
	if err != nil || out.TimedOut {
		return false, "", false
	}
	text := out.StdoutLossy()
	if withStderr {
		text += out.StderrLossy()
	}
	return out.Success(), text, true
}

// LoginStatus is the outcome of probing a CLI's login state.
type LoginStatus uint8

const (
	LoginSignedIn LoginStatus = iota + 1
	LoginSignedOut
	LoginUnknown
)

// LoginCheck describes how to probe whether a CLI is authenticated.
type LoginCheck struct {
	Args   []string
	Status func(ok bool, output string) LoginStatus
}

// ProbeInstallationWith runs `<binary> --version` and optional LoginCheck.
func ProbeInstallationWith(ctx context.Context, name string, login *LoginCheck) Installation {
	path, ok := FindBinary(name)
	if !ok {
		return Installation{Kind: InstallNotInstalled}
	}
	out, ok := RunCapture(ctx, path, []string{"--version"}, 15*time.Second)
	if !ok {
		return Installation{
			Kind:   InstallUnusable,
			Reason: fmt.Sprintf("`%s --version` failed", path),
		}
	}
	var version *string
	for line := range strings.SplitSeq(out, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			v := trimmed
			version = &v
			break
		}
	}
	if login != nil {
		var st LoginStatus = LoginUnknown
		if ok, text, ran := RunCaptureStreams(ctx, path, login.Args, 15*time.Second, true); ran {
			st = login.Status(ok, text)
		}
		switch st {
		case LoginSignedIn:
		case LoginSignedOut:
			return Installation{Kind: InstallLoginRequired, Path: path}
		default:
			return Installation{
				Kind:   InstallUnusable,
				Reason: fmt.Sprintf("could not determine login status: run `%s %s` to inspect the result", name, strings.Join(login.Args, " ")),
			}
		}
	}
	return Installation{Kind: InstallAvailable, Version: version, Path: path}
}

// PrivateDir creates a mode 0700 temporary directory.
func PrivateDir(prefix string) (string, error) {
	dir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", IoError(err.Error())
	}
	_ = os.Chmod(dir, 0o700)
	return dir, nil
}

// WriteSecretFile creates a new mode 0600 file inside dir with data.
func WriteSecretFile(dir, name string, data []byte) (string, error) {
	p := filepath.Join(dir, name)
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", IoError(err.Error())
	}
	_, wErr := f.Write(data)
	cErr := f.Close()
	if wErr != nil {
		return "", IoError(wErr.Error())
	}
	if cErr != nil {
		return "", IoError(cErr.Error())
	}
	return p, nil
}

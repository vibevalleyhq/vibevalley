package browser

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

const cdpMaxFrameBytes = 32 << 20

type cdpRequest struct {
	ID        int64  `json:"id"`
	Method    string `json:"method"`
	Params    any    `json:"params,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
}

type cdpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *cdpError) Error() string {
	return fmt.Sprintf("cdp error %d: %s", e.Code, e.Message)
}

type cdpEnvelope struct {
	ID        int64           `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *cdpError       `json:"error,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
}

type cdpReply struct {
	result json.RawMessage
	err    error
}

// EventHandler receives asynchronous CDP domain events from a CDPConn.
type EventHandler func(sessionID, method string, params json.RawMessage)

// CDPConn multiplexes Chrome DevTools Protocol JSON-RPC calls and events over one WebSocket.
type CDPConn struct {
	ws      *kitnet.WSConn
	tasks   *kitcore.TaskGroup
	readCtx context.Context
	cancel  context.CancelFunc
	onEvent EventHandler

	nextID    atomic.Int64
	mu        sync.Mutex
	pending   map[int64]chan cdpReply
	closedErr error
	closeOnce sync.Once
}

// DialCDP connects to a CDP WebSocket endpoint (ws://... or http://127.0.0.1:<port>).
func DialCDP(ctx context.Context, endpoint string, onEvent EventHandler) (*CDPConn, error) {
	wsURL, err := resolveCDPWebSocketURL(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	ws, _, err := kitnet.DialWS(ctx, wsURL, &kitnet.WSDialOptions{
		ReadLimit: cdpMaxFrameBytes,
	})
	if err != nil {
		return nil, fmt.Errorf("browser: dial CDP %s: %w", wsURL, err)
	}

	readCtx, cancel := context.WithCancel(context.Background())
	tg := kitcore.NewTaskGroup(readCtx)
	c := &CDPConn{
		ws:      ws,
		tasks:   tg,
		readCtx: readCtx,
		cancel:  cancel,
		onEvent: onEvent,
		pending: make(map[int64]chan cdpReply),
	}
	tg.Go("browser-cdp-reader", func(_ context.Context) {
		c.readLoop()
	})
	return c, nil
}

func resolveCDPWebSocketURL(ctx context.Context, endpoint string) (string, error) {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		return "", errors.New("browser: empty CDP endpoint")
	}
	if strings.HasPrefix(ep, "ws://") || strings.HasPrefix(ep, "wss://") {
		return ep, nil
	}
	verURL := strings.TrimRight(ep, "/") + "/json/version"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, verURL, nil)
	if err != nil {
		return "", fmt.Errorf("browser: build /json/version request: %w", err)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("browser: query %s: %w", verURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var info struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info); err != nil {
		return "", fmt.Errorf("browser: decode %s: %w", verURL, err)
	}
	if strings.TrimSpace(info.WebSocketDebuggerURL) == "" {
		return "", fmt.Errorf("browser: %s returned empty webSocketDebuggerUrl", verURL)
	}
	return info.WebSocketDebuggerURL, nil
}

func (c *CDPConn) readLoop() {
	for {
		_, data, err := c.ws.Read(c.readCtx)
		if err != nil {
			c.failAll(err)
			return
		}
		var env cdpEnvelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		if env.ID != 0 {
			c.mu.Lock()
			ch, ok := c.pending[env.ID]
			if ok {
				delete(c.pending, env.ID)
			}
			c.mu.Unlock()
			if ok {
				if env.Error != nil {
					ch <- cdpReply{err: env.Error}
				} else {
					ch <- cdpReply{result: env.Result}
				}
			}
			continue
		}
		if env.Method != "" && c.onEvent != nil {
			c.onEvent(env.SessionID, env.Method, env.Params)
		}
	}
}

func (c *CDPConn) failAll(err error) {
	c.mu.Lock()
	if c.closedErr == nil {
		c.closedErr = err
	}
	pending := c.pending
	c.pending = make(map[int64]chan cdpReply)
	c.mu.Unlock()
	for _, ch := range pending {
		ch <- cdpReply{err: err}
	}
}

// Call executes one synchronous CDP JSON-RPC method (optionally scoped to sessionID).
func (c *CDPConn) Call(ctx context.Context, sessionID, method string, params, out any) error {
	id := c.nextID.Add(1)
	ch := make(chan cdpReply, 1)

	c.mu.Lock()
	if c.closedErr != nil {
		err := c.closedErr
		c.mu.Unlock()
		return fmt.Errorf("browser: CDP connection closed: %w", err)
	}
	c.pending[id] = ch
	c.mu.Unlock()

	req := cdpRequest{
		ID:        id,
		Method:    method,
		Params:    params,
		SessionID: sessionID,
	}
	if err := c.ws.WriteJSON(ctx, req); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("browser: send %s: %w", method, err)
	}

	select {
	case rep := <-ch:
		if rep.err != nil {
			return rep.err
		}
		if out != nil && len(rep.result) > 0 {
			if err := json.Unmarshal(rep.result, out); err != nil {
				return fmt.Errorf("browser: decode %s result: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	}
}

// Close terminates the CDP WebSocket and drains the reader task.
func (c *CDPConn) Close() error {
	if c == nil {
		return nil
	}
	var closeErr error
	c.closeOnce.Do(func() {
		c.cancel()
		closeErr = c.ws.CloseNow()
		c.failAll(errors.New("cdp closed"))
		_ = c.tasks.Shutdown(time.Second)
	})
	return closeErr
}

// LaunchOptions configures launching a local isolated Chromium-family browser process.
type LaunchOptions struct {
	BinaryPath string
	ProfileDir string
	Headless   bool
}

// LaunchedBrowser holds a running local Chromium subprocess and its discovered CDP WebSocket URL.
type LaunchedBrowser struct {
	WSURL string
	cmd   *exec.Cmd
	tasks *kitcore.TaskGroup
	once  sync.Once
}

// FindBrowserBinary locates an installed Chromium-family browser executable on the host.
func FindBrowserBinary() (string, error) {
	if envBin := strings.TrimSpace(os.Getenv("VIBEVALLEY_BROWSER_BIN")); envBin != "" {
		if st, err := os.Stat(envBin); err == nil && !st.IsDir() {
			return envBin, nil
		}
	}
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		candidates = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Arc.app/Contents/MacOS/Arc",
		}
	default:
		for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "brave-browser", "microsoft-edge"} {
			if p, err := exec.LookPath(name); err == nil {
				candidates = append(candidates, p)
			}
		}
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, nil
		}
	}
	return "", errors.New("browser: no local Chrome/Brave/Edge/Chromium binary found (set VIBEVALLEY_BROWSER_BIN or CDPURL)")
}

// LaunchChromium spawns an isolated Chromium subprocess and waits for its DevTools WebSocket URL.
func LaunchChromium(ctx context.Context, opts LaunchOptions) (*LaunchedBrowser, error) {
	bin := strings.TrimSpace(opts.BinaryPath)
	if bin == "" {
		found, err := FindBrowserBinary()
		if err != nil {
			return nil, err
		}
		bin = found
	}
	profileDir := strings.TrimSpace(opts.ProfileDir)
	if profileDir == "" {
		tmp, err := os.MkdirTemp("", "vv-browser-profile-*")
		if err != nil {
			return nil, err
		}
		profileDir = tmp
	} else if err := os.MkdirAll(profileDir, 0o700); err != nil {
		return nil, err
	}

	args := []string{
		"--remote-debugging-port=0",
		"--user-data-dir=" + profileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-networking",
		"--disable-sync",
		"about:blank",
	}
	if opts.Headless {
		args = append([]string{"--headless=new", "--window-size=1280,800"}, args...)
	}

	cmd := exec.Command(bin, args...)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("browser: start %s: %w", bin, err)
	}

	wsCh := make(chan string, 1)
	tg := kitcore.NewTaskGroup(context.Background())
	tg.Go("browser-stderr-drain", func(_ context.Context) {
		sc := bufio.NewScanner(stderr)
		sent := false
		for sc.Scan() {
			line := sc.Text()
			if !sent {
				if _, after, ok := strings.Cut(line, "DevTools listening on "); ok {
					wsCh <- strings.TrimSpace(after)
					sent = true
				}
			}
		}
		if !sent {
			close(wsCh)
		}
	})

	waitCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	select {
	case wsURL, ok := <-wsCh:
		if !ok || wsURL == "" {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			_ = tg.Shutdown(time.Second)
			return nil, errors.New("browser: Chromium exited before emitting DevTools WebSocket URL")
		}
		return &LaunchedBrowser{WSURL: wsURL, cmd: cmd, tasks: tg}, nil
	case <-waitCtx.Done():
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = tg.Shutdown(time.Second)
		return nil, fmt.Errorf("browser: timed out waiting for Chromium DevTools endpoint: %w", waitCtx.Err())
	}
}

// Close terminates the managed Chromium subprocess and reaps its process state.
func (b *LaunchedBrowser) Close() error {
	if b == nil {
		return nil
	}
	b.once.Do(func() {
		if b.cmd != nil && b.cmd.Process != nil {
			_ = b.cmd.Process.Kill()
			_ = b.cmd.Wait()
		}
		if b.tasks != nil {
			_ = b.tasks.Shutdown(time.Second)
		}
	})
	return nil
}

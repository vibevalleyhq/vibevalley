package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const maxConsoleEntries = 64

// Options configures a Browser Use Engine.
type Options struct {
	// CDPURL attaches to an existing CDP endpoint (ws://... or http://127.0.0.1:<port>)
	// instead of launching a managed local Chromium subprocess.
	CDPURL     string
	BinaryPath string
	ProfileDir string
	Headless   bool
	Policy     Policy
}

// TabInfo describes one open browser page target.
type TabInfo struct {
	TargetID string `json:"targetId"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	Attached bool   `json:"attached"`
}

// ConsoleEntry records one browser console or runtime exception entry.
type ConsoleEntry struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

// NetworkEntry records one failed HTTP response (>= 400) or network transport failure.
type NetworkEntry struct {
	URL       string `json:"url"`
	Status    int    `json:"status,omitempty"`
	ErrorText string `json:"errorText,omitempty"`
}

// NavigateResult summarizes the outcome of Engine.Navigate.
type NavigateResult struct {
	URL        string `json:"url"`
	FrameID    string `json:"frameId,omitempty"`
	SnapshotID string `json:"snapshotId"`
}

// ScreenshotResult summarizes a captured viewport screenshot.
type ScreenshotResult struct {
	Format     string `json:"format"`
	ByteLength int    `json:"byteLength"`
	SavedPath  string `json:"savedPath,omitempty"`
	Base64     string `json:"base64,omitempty"`
}

// Engine manages a pure-Go CDP browser session, AX-tree short-ref snapshots,
// snapshot epoch validation, console ring buffering, and navigation policy checks.
type Engine struct {
	opts Options

	mu        sync.Mutex
	conn      *CDPConn
	launched  *LaunchedBrowser
	targetID  string
	sessionID string
	frameID   string
	epoch     uint64
	refs      map[string]int64
	lastURL   string
	lastTitle string
	console   []ConsoleEntry
	network   []NetworkEntry
}

// NewEngine constructs a lazy Browser Use Engine with sensible headless defaults.
func NewEngine(opts Options) *Engine {
	return &Engine{
		opts:  opts,
		epoch: 1,
		refs:  make(map[string]int64),
	}
}

// Policy returns a copy of the engine's navigation Policy.
func (e *Engine) Policy() Policy {
	return e.opts.Policy
}

// IsOpen reports whether an active CDP browser session is already attached (without launching Chromium).
func (e *Engine) IsOpen() bool {
	if e == nil {
		return false
	}
	e.mu.Lock()
	open := e.conn != nil && e.sessionID != ""
	e.mu.Unlock()
	return open
}

func (e *Engine) currentSnapshotIDLocked() string {
	return fmt.Sprintf("s%d", e.epoch)
}

func (e *Engine) bumpEpochLocked() string {
	e.epoch++
	e.refs = make(map[string]int64)
	return e.currentSnapshotIDLocked()
}

func (e *Engine) handleCDPEvent(sessionID, method string, params json.RawMessage) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sessionID != "" && sessionID != "" && sessionID != e.sessionID {
		return
	}
	switch method {
	case "Page.frameNavigated":
		var payload struct {
			Frame struct {
				ID       string `json:"id"`
				ParentID string `json:"parentId"`
				URL      string `json:"url"`
			} `json:"frame"`
		}
		if json.Unmarshal(params, &payload) == nil && payload.Frame.ParentID == "" {
			e.frameID = payload.Frame.ID
			e.lastURL = payload.Frame.URL
			e.bumpEpochLocked()
		}
	case "Runtime.consoleAPICalled":
		var payload struct {
			Type string `json:"type"`
			Args []struct {
				Value       json.RawMessage `json:"value"`
				Description string          `json:"description"`
			} `json:"args"`
		}
		if json.Unmarshal(params, &payload) == nil {
			parts := make([]string, 0, len(payload.Args))
			for _, a := range payload.Args {
				if a.Description != "" {
					parts = append(parts, a.Description)
				} else if len(a.Value) > 0 {
					parts = append(parts, strings.Trim(string(a.Value), `"`))
				}
			}
			e.appendConsoleLocked(payload.Type, strings.Join(parts, " "))
		}
	case "Runtime.exceptionThrown":
		var payload struct {
			ExceptionDetails struct {
				Text string `json:"text"`
			} `json:"exceptionDetails"`
		}
		if json.Unmarshal(params, &payload) == nil && payload.ExceptionDetails.Text != "" {
			e.appendConsoleLocked("error", payload.ExceptionDetails.Text)
		}
	case "Network.responseReceived":
		var payload struct {
			Response struct {
				URL        string `json:"url"`
				Status     int    `json:"status"`
				StatusText string `json:"statusText"`
			} `json:"response"`
		}
		if json.Unmarshal(params, &payload) == nil && payload.Response.Status >= 400 {
			e.appendNetworkLocked(NetworkEntry{
				URL:       payload.Response.URL,
				Status:    payload.Response.Status,
				ErrorText: payload.Response.StatusText,
			})
		}
	case "Network.loadingFailed":
		var payload struct {
			ErrorText string `json:"errorText"`
		}
		if json.Unmarshal(params, &payload) == nil && payload.ErrorText != "" {
			e.appendNetworkLocked(NetworkEntry{
				URL:       e.lastURL,
				ErrorText: payload.ErrorText,
			})
		}
	}
}

func (e *Engine) appendConsoleLocked(level, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if len(e.console) >= maxConsoleEntries {
		copy(e.console, e.console[1:])
		e.console[len(e.console)-1] = ConsoleEntry{Level: level, Text: text}
		return
	}
	e.console = append(e.console, ConsoleEntry{Level: level, Text: text})
}

func (e *Engine) ensureSession(ctx context.Context) (*CDPConn, string, error) {
	e.mu.Lock()
	if e.conn != nil && e.sessionID != "" {
		conn, sid := e.conn, e.sessionID
		e.mu.Unlock()
		return conn, sid, nil
	}
	e.mu.Unlock()

	endpoint := strings.TrimSpace(e.opts.CDPURL)
	var launched *LaunchedBrowser
	if endpoint == "" {
		lb, err := LaunchChromium(ctx, LaunchOptions{
			BinaryPath: e.opts.BinaryPath,
			ProfileDir: e.opts.ProfileDir,
			Headless:   e.opts.Headless,
		})
		if err != nil {
			return nil, "", err
		}
		launched = lb
		endpoint = lb.WSURL
	}

	conn, err := DialCDP(ctx, endpoint, e.handleCDPEvent)
	if err != nil {
		if launched != nil {
			_ = launched.Close()
		}
		return nil, "", err
	}

	targetID, sessionID, err := attachOrCreatePageTarget(ctx, conn)
	if err != nil {
		_ = conn.Close()
		if launched != nil {
			_ = launched.Close()
		}
		return nil, "", err
	}

	for _, dom := range []string{"Page.enable", "DOM.enable", "Runtime.enable", "Accessibility.enable", "Network.enable"} {
		_ = conn.Call(ctx, sessionID, dom, nil, nil)
	}

	e.mu.Lock()
	if e.conn != nil && e.sessionID != "" {
		existingConn, existingSID := e.conn, e.sessionID
		e.mu.Unlock()
		_ = conn.Close()
		if launched != nil {
			_ = launched.Close()
		}
		return existingConn, existingSID, nil
	}
	e.conn = conn
	e.launched = launched
	e.targetID = targetID
	e.sessionID = sessionID
	e.mu.Unlock()
	return conn, sessionID, nil
}

type cdpURLParams struct {
	URL string `json:"url"`
}

type cdpAttachTargetParams struct {
	TargetID string `json:"targetId"`
	Flatten  bool   `json:"flatten"`
}

type cdpEvalParams struct {
	Expression    string `json:"expression"`
	ReturnByValue bool   `json:"returnByValue"`
}

type cdpBackendNodeParams struct {
	BackendNodeID int64 `json:"backendNodeId"`
}

type cdpMouseEventParams struct {
	Type       string  `json:"type"`
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Button     string  `json:"button"`
	ClickCount int     `json:"clickCount"`
}

type cdpCallFnParams struct {
	ObjectID            string `json:"objectId"`
	FunctionDeclaration string `json:"functionDeclaration"`
}

type cdpInsertTextParams struct {
	Text string `json:"text"`
}

type cdpKeyEventParams struct {
	Type string `json:"type"`
	Key  string `json:"key"`
	Text string `json:"text,omitempty"`
}

type cdpScreenshotParams struct {
	Format  string `json:"format"`
	Quality int    `json:"quality,omitempty"`
}

func attachOrCreatePageTarget(ctx context.Context, conn *CDPConn) (targetID, sessionID string, err error) {
	var targets struct {
		TargetInfos []struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
			URL      string `json:"url"`
		} `json:"targetInfos"`
	}
	if err := conn.Call(ctx, "", "Target.getTargets", nil, &targets); err == nil {
		for _, t := range targets.TargetInfos {
			if t.Type == "page" {
				targetID = t.TargetID
				break
			}
		}
	}
	if targetID == "" {
		var created struct {
			TargetID string `json:"targetId"`
		}
		if err := conn.Call(ctx, "", "Target.createTarget", cdpURLParams{URL: "about:blank"}, &created); err != nil {
			return "", "", fmt.Errorf("browser: create page target: %w", err)
		}
		targetID = created.TargetID
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := conn.Call(ctx, "", "Target.attachToTarget", cdpAttachTargetParams{
		TargetID: targetID,
		Flatten:  true,
	}, &attached); err != nil {
		return "", "", fmt.Errorf("browser: attach to page target %s: %w", targetID, err)
	}
	return targetID, attached.SessionID, nil
}

// Navigate validates rawURL against Policy, navigates the active tab, and advances snapshotId.
func (e *Engine) Navigate(ctx context.Context, rawURL string) (NavigateResult, error) {
	u, err := e.opts.Policy.CheckURL(rawURL)
	if err != nil {
		return NavigateResult{}, err
	}
	conn, sid, err := e.ensureSession(ctx)
	if err != nil {
		return NavigateResult{}, err
	}
	var nav struct {
		FrameID   string `json:"frameId"`
		ErrorText string `json:"errorText"`
	}
	if err := conn.Call(ctx, sid, "Page.navigate", cdpURLParams{URL: u.String()}, &nav); err != nil {
		return NavigateResult{}, err
	}
	if nav.ErrorText != "" {
		return NavigateResult{}, fmt.Errorf("browser: navigate %s: %s", u.String(), nav.ErrorText)
	}

	e.mu.Lock()
	e.lastURL = u.String()
	if nav.FrameID != "" {
		e.frameID = nav.FrameID
	}
	snapID := e.bumpEpochLocked()
	e.mu.Unlock()

	return NavigateResult{
		URL:        u.String(),
		FrameID:    nav.FrameID,
		SnapshotID: snapID,
	}, nil
}

// Snapshot captures and distills the active tab's Accessibility tree with short refs ([e1]..[eN]).
func (e *Engine) Snapshot(ctx context.Context, maxNodes int) (Snapshot, error) {
	conn, sid, err := e.ensureSession(ctx)
	if err != nil {
		return Snapshot{}, err
	}

	pageURL, title := e.readPageMeta(ctx, conn, sid)

	var axRes struct {
		Nodes []RawAXNode `json:"nodes"`
	}
	if err := conn.Call(ctx, sid, "Accessibility.getFullAXTree", nil, &axRes); err != nil {
		return Snapshot{}, fmt.Errorf("browser: Accessibility.getFullAXTree: %w", err)
	}

	e.mu.Lock()
	snapID := e.currentSnapshotIDLocked()
	snap := DistillAXTree(snapID, pageURL, title, axRes.Nodes, maxNodes)
	e.refs = snap.Refs
	e.lastURL = pageURL
	e.lastTitle = title
	e.mu.Unlock()
	return snap, nil
}

func (e *Engine) readPageMeta(ctx context.Context, conn *CDPConn, sid string) (pageURL, title string) {
	var evalRes struct {
		Result struct {
			Value struct {
				URL   string `json:"url"`
				Title string `json:"title"`
			} `json:"value"`
		} `json:"result"`
	}
	err := conn.Call(ctx, sid, "Runtime.evaluate", cdpEvalParams{
		Expression:    `({url: String(location.href || ""), title: String(document.title || "")})`,
		ReturnByValue: true,
	}, &evalRes)
	if err == nil && evalRes.Result.Value.URL != "" {
		return evalRes.Result.Value.URL, evalRes.Result.Value.Title
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.lastURL, e.lastTitle
}

func (e *Engine) resolveRef(snapshotID, ref string) (int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	cur := e.currentSnapshotIDLocked()
	if strings.TrimSpace(snapshotID) != cur {
		return 0, fmt.Errorf("%w: got %q, active is %q", ErrStaleSnapshot, snapshotID, cur)
	}
	cleanRef := strings.Trim(strings.TrimSpace(ref), "[]")
	backendID, ok := e.refs[cleanRef]
	if !ok || backendID <= 0 {
		return 0, fmt.Errorf("%w: %q in snapshot %s", ErrUnknownRef, cleanRef, cur)
	}
	return backendID, nil
}

// Click clicks the interactive element identified by (snapshotID, ref).
func (e *Engine) Click(ctx context.Context, snapshotID, ref string) error {
	backendID, err := e.resolveRef(snapshotID, ref)
	if err != nil {
		return err
	}
	conn, sid, err := e.ensureSession(ctx)
	if err != nil {
		return err
	}
	_ = conn.Call(ctx, sid, "DOM.scrollIntoViewIfNeeded", cdpBackendNodeParams{BackendNodeID: backendID}, nil)

	var box struct {
		Model struct {
			Content []float64 `json:"content"`
		} `json:"model"`
	}
	if err := conn.Call(ctx, sid, "DOM.getBoxModel", cdpBackendNodeParams{BackendNodeID: backendID}, &box); err == nil && len(box.Model.Content) >= 8 {
		c := box.Model.Content
		x := (c[0] + c[2] + c[4] + c[6]) / 4.0
		y := (c[1] + c[3] + c[5] + c[7]) / 4.0
		for _, typ := range []string{"mousePressed", "mouseReleased"} {
			if err := conn.Call(ctx, sid, "Input.dispatchMouseEvent", cdpMouseEventParams{
				Type:       typ,
				X:          x,
				Y:          y,
				Button:     "left",
				ClickCount: 1,
			}, nil); err != nil {
				return err
			}
		}
		return nil
	}

	// Fallback for zero-box/offscreen elements: invoke DOM .click() on resolved node.
	var resolved struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := conn.Call(ctx, sid, "DOM.resolveNode", cdpBackendNodeParams{BackendNodeID: backendID}, &resolved); err != nil || resolved.Object.ObjectID == "" {
		return fmt.Errorf("browser: resolve node for click: %w", err)
	}
	return conn.Call(ctx, sid, "Runtime.callFunctionOn", cdpCallFnParams{
		ObjectID:            resolved.Object.ObjectID,
		FunctionDeclaration: "function() { this.click(); }",
	}, nil)
}

// Type focuses the element identified by (snapshotID, ref), inserts text, and optionally presses Enter.
func (e *Engine) Type(ctx context.Context, snapshotID, ref, text string, submit bool) error {
	backendID, err := e.resolveRef(snapshotID, ref)
	if err != nil {
		return err
	}
	conn, sid, err := e.ensureSession(ctx)
	if err != nil {
		return err
	}
	_ = conn.Call(ctx, sid, "DOM.scrollIntoViewIfNeeded", cdpBackendNodeParams{BackendNodeID: backendID}, nil)
	if err := conn.Call(ctx, sid, "DOM.focus", cdpBackendNodeParams{BackendNodeID: backendID}, nil); err != nil {
		return fmt.Errorf("browser: focus %s: %w", ref, err)
	}
	if err := conn.Call(ctx, sid, "Input.insertText", cdpInsertTextParams{Text: text}, nil); err != nil {
		return fmt.Errorf("browser: insertText: %w", err)
	}
	if submit {
		return e.Press(ctx, "Enter")
	}
	return nil
}

// Press dispatches a keyboard key press (e.g. "Enter", "Escape", "Tab") to the active page.
func (e *Engine) Press(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("browser: key is required")
	}
	conn, sid, err := e.ensureSession(ctx)
	if err != nil {
		return err
	}
	text := ""
	if key == "Enter" {
		text = "\r"
	} else if key == "Tab" {
		text = "\t"
	}
	for _, typ := range []string{"keyDown", "keyUp"} {
		params := cdpKeyEventParams{
			Type: typ,
			Key:  key,
		}
		if typ == "keyDown" && text != "" {
			params.Text = text
		}
		if err := conn.Call(ctx, sid, "Input.dispatchKeyEvent", params, nil); err != nil {
			return err
		}
	}
	return nil
}

// Screenshot captures a viewport image (default jpeg) and optionally saves it to savePath.
func (e *Engine) Screenshot(ctx context.Context, format, savePath string) (ScreenshotResult, error) {
	conn, sid, err := e.ensureSession(ctx)
	if err != nil {
		return ScreenshotResult{}, err
	}
	fmtName := strings.ToLower(strings.TrimSpace(format))
	if fmtName != "png" {
		fmtName = "jpeg"
	}
	params := cdpScreenshotParams{Format: fmtName}
	if fmtName == "jpeg" {
		params.Quality = 75
	}
	var res struct {
		Data string `json:"data"`
	}
	if err := conn.Call(ctx, sid, "Page.captureScreenshot", params, &res); err != nil {
		return ScreenshotResult{}, err
	}
	raw, err := base64.StdEncoding.DecodeString(res.Data)
	if err != nil {
		return ScreenshotResult{}, fmt.Errorf("browser: decode screenshot base64: %w", err)
	}
	out := ScreenshotResult{
		Format:     fmtName,
		ByteLength: len(raw),
	}
	if sp := strings.TrimSpace(savePath); sp != "" {
		if err := os.MkdirAll(filepath.Dir(sp), 0o755); err != nil {
			return ScreenshotResult{}, err
		}
		if err := os.WriteFile(sp, raw, 0o644); err != nil {
			return ScreenshotResult{}, err
		}
		out.SavedPath = sp
	} else {
		out.Base64 = res.Data
	}
	return out, nil
}

// Tabs lists open page targets in the connected browser.
func (e *Engine) Tabs(ctx context.Context) ([]TabInfo, error) {
	conn, _, err := e.ensureSession(ctx)
	if err != nil {
		return nil, err
	}
	var raw struct {
		TargetInfos []struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
			Title    string `json:"title"`
			URL      string `json:"url"`
			Attached bool   `json:"attached"`
		} `json:"targetInfos"`
	}
	if err := conn.Call(ctx, "", "Target.getTargets", nil, &raw); err != nil {
		return nil, err
	}
	var tabs []TabInfo
	for _, t := range raw.TargetInfos {
		if t.Type == "page" {
			tabs = append(tabs, TabInfo{
				TargetID: t.TargetID,
				Title:    t.Title,
				URL:      t.URL,
				Attached: t.Attached,
			})
		}
	}
	return tabs, nil
}

// Console returns a snapshot of recent console and uncaught exception messages.
func (e *Engine) Console() []ConsoleEntry {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]ConsoleEntry, len(e.console))
	copy(out, e.console)
	return out
}

// Evaluate runs an expression in the page context ONLY when Policy.AllowEvaluate is enabled.
func (e *Engine) Evaluate(ctx context.Context, expression string) (string, error) {
	if !e.opts.Policy.AllowEvaluate {
		return "", ErrEvaluateDisabled
	}
	conn, sid, err := e.ensureSession(ctx)
	if err != nil {
		return "", err
	}
	var res struct {
		Result struct {
			Type        string          `json:"type"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
		} `json:"result"`
	}
	if err := conn.Call(ctx, sid, "Runtime.evaluate", cdpEvalParams{
		Expression:    expression,
		ReturnByValue: true,
	}, &res); err != nil {
		return "", err
	}
	if len(res.Result.Value) > 0 {
		return string(res.Result.Value), nil
	}
	return res.Result.Description, nil
}

// Close closes the CDP session and terminates any managed Chromium subprocess.
func (e *Engine) Close() error {
	e.mu.Lock()
	conn := e.conn
	launched := e.launched
	e.conn = nil
	e.launched = nil
	e.sessionID = ""
	e.targetID = ""
	e.mu.Unlock()

	var firstErr error
	if conn != nil {
		if err := conn.Close(); err != nil {
			firstErr = err
		}
	}
	if launched != nil {
		if err := launched.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

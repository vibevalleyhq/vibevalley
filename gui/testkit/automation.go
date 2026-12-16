package testkit

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync/atomic"
	"time"
)

// AutomationBounds mirrors the DIP rectangle reported by mygo/plugins/automation.
type AutomationBounds struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// AutomationWindow mirrors a single entry from the automation "windows" method.
type AutomationWindow struct {
	ID            int              `json:"id"`
	Title         string           `json:"title"`
	Kind          string           `json:"kind"`
	URL           string           `json:"url,omitempty"`
	Bounds        AutomationBounds `json:"bounds"`
	ContentBounds AutomationBounds `json:"contentBounds"`
	Focused       bool             `json:"focused"`
	Visible       bool             `json:"visible"`
}

// AutomationNode mirrors an accessibility node from the automation "tree" method.
type AutomationNode struct {
	ID          string           `json:"id"`
	Parent      string           `json:"parent,omitempty"`
	Role        string           `json:"role"`
	Key         string           `json:"key,omitempty"`
	Label       string           `json:"label,omitempty"`
	Value       string           `json:"value,omitempty"`
	Placeholder string           `json:"placeholder,omitempty"`
	Description string           `json:"description,omitempty"`
	Bounds      AutomationBounds `json:"bounds"`
	States      []string         `json:"states,omitempty"`
	Actions     []string         `json:"actions,omitempty"`
}

// AutomationTree is the response payload of the automation "tree" method.
type AutomationTree struct {
	Window        int              `json:"window"`
	Focus         string           `json:"focus,omitempty"`
	Nodes         []AutomationNode `json:"nodes"`
	Announcements []string         `json:"announcements,omitempty"`
}

// AutomationCapture is the response payload of the automation "capture" method.
type AutomationCapture struct {
	PNG    string `json:"png"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

type automationRequest struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

type automationError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *automationError) Error() string {
	return fmt.Sprintf("automation %s: %s", e.Code, e.Message)
}

type automationResponse struct {
	ID     json.RawMessage  `json:"id"`
	Result json.RawMessage  `json:"result"`
	Error  *automationError `json:"error"`
}

// AutomationClient is a typed pure-Go client for MyGo's plugins/automation
// newline-delimited JSON protocol over Unix domain sockets.
type AutomationClient struct {
	conn   net.Conn
	reader *bufio.Reader
	nextID atomic.Int64
}

// NewAutomationClientConn wraps an existing net.Conn (useful for unit tests with net.Pipe).
func NewAutomationClientConn(conn net.Conn) *AutomationClient {
	return &AutomationClient{
		conn:   conn,
		reader: bufio.NewReaderSize(conn, 256*1024),
	}
}

// DialAutomation connects to a running MyGo app's MYGO_AUTOMATION Unix socket.
func DialAutomation(socketPath string) (*AutomationClient, error) {
	conn, err := net.DialTimeout("unix", socketPath, 3*time.Second)
	if err != nil {
		return nil, fmt.Errorf("dial automation socket %s: %w", socketPath, err)
	}
	return NewAutomationClientConn(conn), nil
}

// WaitAutomationReady polls until the automation socket accepts connections and
// reports at least one open window, or until ctx expires.
func WaitAutomationReady(ctx context.Context, socketPath string) (*AutomationClient, []AutomationWindow, error) {
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()

	var lastErr error
	for {
		client, err := DialAutomation(socketPath)
		if err == nil {
			wins, werr := client.Windows()
			if werr == nil && len(wins) > 0 {
				return client, wins, nil
			}
			_ = client.Close()
			if werr != nil {
				lastErr = werr
			} else {
				lastErr = errors.New("automation connected but no windows open yet")
			}
		} else {
			lastErr = err
		}

		select {
		case <-ctx.Done():
			return nil, nil, fmt.Errorf("wait automation ready (%s): %w (last error: %v)", socketPath, ctx.Err(), lastErr)
		case <-ticker.C:
		}
	}
}

// Close closes the underlying socket connection.
func (c *AutomationClient) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *AutomationClient) call(method string, params any, out any) error {
	if c == nil || c.conn == nil {
		return errors.New("automation client is closed")
	}
	id := c.nextID.Add(1)
	raw, err := json.Marshal(automationRequest{
		ID:     id,
		Method: method,
		Params: params,
	})
	if err != nil {
		return fmt.Errorf("marshal %s request: %w", method, err)
	}
	if err := c.conn.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return fmt.Errorf("set deadline for %s: %w", method, err)
	}
	if _, err := c.conn.Write(append(raw, '\n')); err != nil {
		return fmt.Errorf("write %s request: %w", method, err)
	}
	line, err := c.reader.ReadBytes('\n')
	if err != nil {
		return fmt.Errorf("read %s response: %w", method, err)
	}
	var resp automationResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		return fmt.Errorf("decode %s response: %w", method, err)
	}
	if resp.Error != nil {
		return resp.Error
	}
	if out != nil && len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, out); err != nil {
			return fmt.Errorf("decode %s result: %w", method, err)
		}
	}
	return nil
}

// Windows returns all open windows in the target MyGo app.
func (c *AutomationClient) Windows() ([]AutomationWindow, error) {
	var res struct {
		Windows []AutomationWindow `json:"windows"`
	}
	if err := c.call("windows", nil, &res); err != nil {
		return nil, err
	}
	return res.Windows, nil
}

// Tree returns the accessibility tree for the given window (0 targets the focused/first window).
func (c *AutomationClient) Tree(windowID int) (*AutomationTree, error) {
	var params struct {
		Window int `json:"window,omitempty"`
	}
	params.Window = windowID
	var tree AutomationTree
	if err := c.call("tree", params, &tree); err != nil {
		return nil, err
	}
	return &tree, nil
}

// ActByKey performs a named accessibility action (e.g. "press", "focus") on an element identified by its Element.Key.
func (c *AutomationClient) ActByKey(windowID int, key, action string) error {
	var params struct {
		Window int    `json:"window,omitempty"`
		Key    string `json:"key"`
		Action string `json:"action"`
	}
	params.Window = windowID
	params.Key = key
	params.Action = action
	return c.call("act", params, nil)
}

// ActByKeyText performs a text accessibility action (e.g. "setValue", "insertText") on an element by key.
func (c *AutomationClient) ActByKeyText(windowID int, key, action, text string) error {
	var params struct {
		Window int    `json:"window,omitempty"`
		Key    string `json:"key"`
		Action string `json:"action"`
		Text   string `json:"text"`
	}
	params.Window = windowID
	params.Key = key
	params.Action = action
	params.Text = text
	return c.call("act", params, nil)
}

// InputKey sends a single key/shortcut event (e.g. "Escape", "CmdOrCtrl+K").
func (c *AutomationClient) InputKey(windowID int, key string) error {
	type keyEvent struct {
		Type string `json:"type"`
		Key  string `json:"key"`
	}
	var params struct {
		Window int        `json:"window,omitempty"`
		Events []keyEvent `json:"events"`
	}
	params.Window = windowID
	params.Events = []keyEvent{{Type: "key", Key: key}}
	return c.call("input", params, nil)
}

// Idle waits until the target window stops requesting new frames, up to timeoutMs.
func (c *AutomationClient) Idle(windowID, timeoutMs int) error {
	var params struct {
		Window  int `json:"window,omitempty"`
		Timeout int `json:"timeout,omitempty"`
	}
	params.Window = windowID
	params.Timeout = timeoutMs
	return c.call("idle", params, nil)
}

// CapturePNG captures the target window as decoded PNG bytes along with pixel dimensions.
func (c *AutomationClient) CapturePNG(windowID int) ([]byte, int, int, error) {
	var params struct {
		Window int `json:"window,omitempty"`
	}
	params.Window = windowID
	var capRes AutomationCapture
	if err := c.call("capture", params, &capRes); err != nil {
		return nil, 0, 0, err
	}
	pngBytes, err := base64.StdEncoding.DecodeString(capRes.PNG)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("decode capture png base64: %w", err)
	}
	return pngBytes, capRes.Width, capRes.Height, nil
}

// FindNodeByKey finds the first accessibility node matching key.
func FindNodeByKey(tree *AutomationTree, key string) (AutomationNode, bool) {
	if tree == nil {
		return AutomationNode{}, false
	}
	for _, n := range tree.Nodes {
		if n.Key == key {
			return n, true
		}
	}
	return AutomationNode{}, false
}

// FindNodeByRoleAndLabel finds the first accessibility node matching role (or any role if empty) and label.
func FindNodeByRoleAndLabel(tree *AutomationTree, role, label string) (AutomationNode, bool) {
	if tree == nil {
		return AutomationNode{}, false
	}
	for _, n := range tree.Nodes {
		if (role == "" || n.Role == role) && n.Label == label {
			return n, true
		}
	}
	return AutomationNode{}, false
}

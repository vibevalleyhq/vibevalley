package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

type cdpTargetIDParams struct {
	TargetID string `json:"targetId"`
}

type cdpCallFnArgsParams struct {
	ObjectID            string `json:"objectId"`
	FunctionDeclaration string `json:"functionDeclaration"`
	Arguments           []struct {
		Value string `json:"value"`
	} `json:"arguments,omitempty"`
	ReturnByValue bool `json:"returnByValue,omitempty"`
}

type cdpMouseWheelParams struct {
	Type   string  `json:"type"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	DeltaX float64 `json:"deltaX"`
	DeltaY float64 `json:"deltaY"`
}

func (e *Engine) appendNetworkLocked(entry NetworkEntry) {
	if len(e.network) >= maxConsoleEntries {
		copy(e.network, e.network[1:])
		e.network[len(e.network)-1] = entry
		return
	}
	e.network = append(e.network, entry)
}

// Network returns recent HTTP >= 400 responses and network transport errors.
func (e *Engine) Network() []NetworkEntry {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]NetworkEntry, len(e.network))
	copy(out, e.network)
	return out
}

// TabOpen opens a new browser tab at rawURL (validated by Policy when non-empty,
// defaulting to about:blank), switches active control to it, and advances snapshotId.
func (e *Engine) TabOpen(ctx context.Context, rawURL string) (TabInfo, string, error) {
	targetURL := "about:blank"
	if trimmed := strings.TrimSpace(rawURL); trimmed != "" && trimmed != "about:blank" {
		u, err := e.opts.Policy.CheckURL(trimmed)
		if err != nil {
			return TabInfo{}, "", err
		}
		targetURL = u.String()
	}
	conn, _, err := e.ensureSession(ctx)
	if err != nil {
		return TabInfo{}, "", err
	}
	var created struct {
		TargetID string `json:"targetId"`
	}
	if err := conn.Call(ctx, "", "Target.createTarget", cdpURLParams{URL: targetURL}, &created); err != nil {
		return TabInfo{}, "", fmt.Errorf("browser: create tab: %w", err)
	}
	snapID, err := e.TabSwitch(ctx, created.TargetID)
	if err != nil {
		return TabInfo{}, "", err
	}
	return TabInfo{
		TargetID: created.TargetID,
		URL:      targetURL,
		Attached: true,
	}, snapID, nil
}

// TabSwitch attaches the engine's active CDP session to targetID and advances snapshotId
// so any element refs from the previous tab fail closed.
func (e *Engine) TabSwitch(ctx context.Context, targetID string) (string, error) {
	tid := strings.TrimSpace(targetID)
	if tid == "" {
		return "", errors.New("browser: targetId is required")
	}
	conn, _, err := e.ensureSession(ctx)
	if err != nil {
		return "", err
	}
	_ = conn.Call(ctx, "", "Target.activateTarget", cdpTargetIDParams{TargetID: tid}, nil)
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := conn.Call(ctx, "", "Target.attachToTarget", cdpAttachTargetParams{
		TargetID: tid,
		Flatten:  true,
	}, &attached); err != nil {
		return "", fmt.Errorf("browser: attach tab %s: %w", tid, err)
	}
	for _, dom := range []string{"Page.enable", "DOM.enable", "Runtime.enable", "Accessibility.enable", "Network.enable"} {
		_ = conn.Call(ctx, attached.SessionID, dom, nil, nil)
	}

	e.mu.Lock()
	e.targetID = tid
	e.sessionID = attached.SessionID
	snapID := e.bumpEpochLocked()
	e.mu.Unlock()
	return snapID, nil
}

// TabClose closes targetID (defaulting to the active tab) and switches to another open tab if available.
func (e *Engine) TabClose(ctx context.Context, targetID string) error {
	conn, _, err := e.ensureSession(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	activeTarget := e.targetID
	e.mu.Unlock()

	tid := strings.TrimSpace(targetID)
	if tid == "" {
		tid = activeTarget
	}
	if tid == "" {
		return errors.New("browser: no targetId to close")
	}
	if err := conn.Call(ctx, "", "Target.closeTarget", cdpTargetIDParams{TargetID: tid}, nil); err != nil {
		return fmt.Errorf("browser: close tab %s: %w", tid, err)
	}
	if tid == activeTarget {
		tabs, tErr := e.Tabs(ctx)
		if tErr == nil {
			for _, t := range tabs {
				if t.TargetID != tid {
					_, _ = e.TabSwitch(ctx, t.TargetID)
					return nil
				}
			}
		}
		e.mu.Lock()
		e.targetID = ""
		e.sessionID = ""
		e.bumpEpochLocked()
		e.mu.Unlock()
	}
	return nil
}

// Select chooses an option on a <select> element identified by (snapshotID, ref)
// matching value or visible text, firing standard input + change events.
func (e *Engine) Select(ctx context.Context, snapshotID, ref, valueOrLabel string) (string, error) {
	backendID, err := e.resolveRef(snapshotID, ref)
	if err != nil {
		return "", err
	}
	conn, sid, err := e.ensureSession(ctx)
	if err != nil {
		return "", err
	}
	var resolved struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := conn.Call(ctx, sid, "DOM.resolveNode", cdpBackendNodeParams{BackendNodeID: backendID}, &resolved); err != nil || resolved.Object.ObjectID == "" {
		return "", fmt.Errorf("browser: resolve select node %s: %w", ref, err)
	}

	call := cdpCallFnArgsParams{
		ObjectID: resolved.Object.ObjectID,
		FunctionDeclaration: `function(want) {
			if (!this || !this.options) { return ""; }
			for (let i = 0; i < this.options.length; i++) {
				const opt = this.options[i];
				if (opt.value === want || (opt.text || "").trim() === want) {
					this.value = opt.value;
					this.dispatchEvent(new Event("input", { bubbles: true }));
					this.dispatchEvent(new Event("change", { bubbles: true }));
					return opt.value;
				}
			}
			return "";
		}`,
		ReturnByValue: true,
	}
	call.Arguments = append(call.Arguments, struct {
		Value string `json:"value"`
	}{Value: valueOrLabel})

	var out struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
	}
	if err := conn.Call(ctx, sid, "Runtime.callFunctionOn", call, &out); err != nil {
		return "", err
	}
	var chosen string
	_ = json.Unmarshal(out.Result.Value, &chosen)
	if chosen == "" {
		return "", fmt.Errorf("browser: option %q not found on %s", valueOrLabel, ref)
	}
	return chosen, nil
}

// Scroll dispatches a vertical/horizontal mouseWheel scroll on the viewport (or centered on ref when provided).
func (e *Engine) Scroll(ctx context.Context, snapshotID, ref string, deltaX, deltaY float64) error {
	conn, sid, err := e.ensureSession(ctx)
	if err != nil {
		return err
	}
	x, y := 400.0, 300.0
	if strings.TrimSpace(ref) != "" {
		backendID, rErr := e.resolveRef(snapshotID, ref)
		if rErr != nil {
			return rErr
		}
		var box struct {
			Model struct {
				Content []float64 `json:"content"`
			} `json:"model"`
		}
		if conn.Call(ctx, sid, "DOM.getBoxModel", cdpBackendNodeParams{BackendNodeID: backendID}, &box) == nil && len(box.Model.Content) >= 8 {
			c := box.Model.Content
			x = (c[0] + c[2] + c[4] + c[6]) / 4.0
			y = (c[1] + c[3] + c[5] + c[7]) / 4.0
		}
	}
	if deltaY == 0 && deltaX == 0 {
		deltaY = 480
	}
	return conn.Call(ctx, sid, "Input.dispatchMouseEvent", cdpMouseWheelParams{
		Type:   "mouseWheel",
		X:      x,
		Y:      y,
		DeltaX: deltaX,
		DeltaY: deltaY,
	}, nil)
}

// WaitForText polls the page AX snapshot until wantText appears (or disappears when gone=true),
// bounded by timeout (capped at 15s, defaulting to 5s).
func (e *Engine) WaitForText(ctx context.Context, wantText string, gone bool, timeout time.Duration) (Snapshot, error) {
	want := strings.TrimSpace(wantText)
	if want == "" {
		return Snapshot{}, errors.New("browser: text to wait for is required")
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	} else if timeout > 15*time.Second {
		timeout = 15 * time.Second
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()

	for {
		snap, err := e.Snapshot(waitCtx, 0)
		if err == nil {
			present := strings.Contains(snap.Text, want)
			if (!gone && present) || (gone && !present) {
				return snap, nil
			}
		}
		select {
		case <-waitCtx.Done():
			if gone {
				return Snapshot{}, fmt.Errorf("browser: timed out waiting for %q to disappear", want)
			}
			return Snapshot{}, fmt.Errorf("browser: timed out waiting for %q to appear", want)
		case <-ticker.C:
		}
	}
}

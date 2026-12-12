package vivianplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"vibevalley.dev/vibevalley/pkg/browser"
	"vibevalley.dev/vibevalley/pkg/computer"
	"vibevalley.dev/vibevalley/pkg/js"
)

type okReply struct {
	OK bool `json:"ok"`
}

type clickLogicalReply struct {
	OK       bool    `json:"ok"`
	LogicalX float64 `json:"logicalX"`
	LogicalY float64 `json:"logicalY"`
}

type trippedReply struct {
	Tripped bool `json:"tripped"`
}

var (
	errBrowserNotConfigured  = errors.New("browser engine is not configured on host")
	errComputerNotConfigured = errors.New("computer engine is not configured on host")
)

func buildBrowserObject(sb *js.Sandbox, eng *browser.Engine, canRead, canAct bool) *js.ObjectBuilder {
	obj := sb.NewObject()

	requireRead := func() error {
		if !canRead {
			return fmt.Errorf("capability %q not granted", CapBrowserRead)
		}
		if eng == nil {
			return errBrowserNotConfigured
		}
		return nil
	}
	requireAct := func() error {
		if !canAct {
			return fmt.Errorf("capability %q not granted", CapBrowserAct)
		}
		if eng == nil {
			return errBrowserNotConfigured
		}
		return nil
	}

	obj.SetTool("snapshot", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
		if err := requireRead(); err != nil {
			return nil, err
		}
		var req struct {
			MaxNodes int `json:"maxNodes"`
		}
		if len(raw) > 0 && string(raw) != "null" {
			_ = json.Unmarshal(raw, &req)
		}
		snap, err := eng.Snapshot(ctx, req.MaxNodes)
		if err != nil {
			return nil, err
		}
		return json.Marshal(snap)
	})
	obj.SetTool("tabs", func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
		if err := requireRead(); err != nil {
			return nil, err
		}
		tabs, err := eng.Tabs(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(tabs)
	})
	obj.SetTool("console", func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
		if err := requireRead(); err != nil {
			return nil, err
		}
		return json.Marshal(eng.Console())
	})
	obj.SetTool("network", func(_ context.Context, _ json.RawMessage) (json.RawMessage, error) {
		if err := requireRead(); err != nil {
			return nil, err
		}
		return json.Marshal(eng.Network())
	})
	obj.SetTool("navigate", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
		if err := requireAct(); err != nil {
			return nil, err
		}
		var urlStr string
		if err := json.Unmarshal(raw, &urlStr); err != nil {
			var objReq struct {
				URL string `json:"url"`
			}
			if err2 := json.Unmarshal(raw, &objReq); err2 != nil {
				return nil, fmt.Errorf("browser.navigate expects a URL string or {url}")
			}
			urlStr = objReq.URL
		}
		res, err := eng.Navigate(ctx, urlStr)
		if err != nil {
			return nil, err
		}
		return json.Marshal(res)
	})
	obj.SetTool("click", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
		if err := requireAct(); err != nil {
			return nil, err
		}
		var req struct {
			SnapshotID string `json:"snapshotId"`
			Ref        string `json:"ref"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		if err := eng.Click(ctx, req.SnapshotID, req.Ref); err != nil {
			return nil, err
		}
		return json.Marshal(okReply{OK: true})
	})
	obj.SetTool("type", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
		if err := requireAct(); err != nil {
			return nil, err
		}
		var req struct {
			SnapshotID string `json:"snapshotId"`
			Ref        string `json:"ref"`
			Text       string `json:"text"`
			Submit     bool   `json:"submit"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		if err := eng.Type(ctx, req.SnapshotID, req.Ref, req.Text, req.Submit); err != nil {
			return nil, err
		}
		return json.Marshal(okReply{OK: true})
	})
	obj.SetTool("press", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
		if err := requireAct(); err != nil {
			return nil, err
		}
		var key string
		if err := json.Unmarshal(raw, &key); err != nil {
			var objReq struct {
				Key string `json:"key"`
			}
			if err2 := json.Unmarshal(raw, &objReq); err2 != nil {
				return nil, fmt.Errorf("browser.press expects a key string or {key}")
			}
			key = objReq.Key
		}
		if err := eng.Press(ctx, key); err != nil {
			return nil, err
		}
		return json.Marshal(okReply{OK: true})
	})
	return obj.Freeze()
}

func buildComputerObject(sb *js.Sandbox, eng *computer.Engine, canObserve, canAct bool) *js.ObjectBuilder {
	obj := sb.NewObject()

	requireObserve := func() error {
		if !canObserve {
			return fmt.Errorf("capability %q not granted", CapComputerObserve)
		}
		if eng == nil {
			return errComputerNotConfigured
		}
		return nil
	}
	requireAct := func() error {
		if !canAct {
			return fmt.Errorf("capability %q not granted", CapComputerAct)
		}
		if eng == nil {
			return errComputerNotConfigured
		}
		return nil
	}

	obj.SetTool("permissions", func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
		if err := requireObserve(); err != nil {
			return nil, err
		}
		return json.Marshal(eng.Permissions(ctx))
	})
	obj.SetTool("displays", func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
		if err := requireObserve(); err != nil {
			return nil, err
		}
		disps, err := eng.Displays(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(disps)
	})
	obj.SetTool("windows", func(ctx context.Context, _ json.RawMessage) (json.RawMessage, error) {
		if err := requireObserve(); err != nil {
			return nil, err
		}
		wins, err := eng.Windows(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(wins)
	})
	obj.SetTool("axSnapshot", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
		if err := requireObserve(); err != nil {
			return nil, err
		}
		var req struct {
			MaxNodes int `json:"maxNodes"`
		}
		if len(raw) > 0 && string(raw) != "null" {
			_ = json.Unmarshal(raw, &req)
		}
		snap, err := eng.AXSnapshot(ctx, req.MaxNodes)
		if err != nil {
			return nil, err
		}
		return json.Marshal(snap)
	})
	obj.SetTool("click", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
		if err := requireAct(); err != nil {
			return nil, err
		}
		var req struct {
			DisplayID uint32  `json:"displayId"`
			X         float64 `json:"x"`
			Y         float64 `json:"y"`
			Button    string  `json:"button"`
			Clicks    int     `json:"clicks"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		lx, ly, err := eng.Click(ctx, computer.NormalizedCoord{DisplayID: req.DisplayID, X: req.X, Y: req.Y}, req.Button, req.Clicks)
		if err != nil {
			return nil, err
		}
		return json.Marshal(clickLogicalReply{OK: true, LogicalX: lx, LogicalY: ly})
	})
	obj.SetTool("type", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
		if err := requireAct(); err != nil {
			return nil, err
		}
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			var objReq struct {
				Text string `json:"text"`
			}
			if err2 := json.Unmarshal(raw, &objReq); err2 != nil {
				return nil, fmt.Errorf("computer.type expects a string or {text}")
			}
			text = objReq.Text
		}
		if err := eng.Type(ctx, text); err != nil {
			return nil, err
		}
		return json.Marshal(okReply{OK: true})
	})
	obj.SetTool("key", func(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
		if err := requireAct(); err != nil {
			return nil, err
		}
		var req struct {
			Key       string   `json:"key"`
			Modifiers []string `json:"modifiers"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		if err := eng.Key(ctx, req.Key, req.Modifiers); err != nil {
			return nil, err
		}
		return json.Marshal(okReply{OK: true})
	})
	obj.SetTool("tripKillSwitch", func(_ context.Context, raw json.RawMessage) (json.RawMessage, error) {
		if err := requireAct(); err != nil {
			return nil, err
		}
		var reason string
		_ = json.Unmarshal(raw, &reason)
		eng.TripKillSwitch(reason)
		return json.Marshal(trippedReply{Tripped: true})
	})
	return obj.Freeze()
}

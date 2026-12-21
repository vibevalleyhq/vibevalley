package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/pkg/agent/tools"
	"vibevalley.dev/vibevalley/pkg/browser"
	"vibevalley.dev/vibevalley/pkg/computer"
)

// NewBrowserGatewaySource exposes pkg/browser.Engine tools under the "browser"
// namespace inside the unified 2-tool progressive gateway.
func NewBrowserGatewaySource(eng *browser.Engine, artifactDir string) GatewaySource {
	return GatewaySourceFunc(func(_ context.Context) []GatewayToolEntry {
		if eng == nil {
			return nil
		}
		return []GatewayToolEntry{
			{
				Namespace:   "browser",
				Name:        "browser_navigate",
				Description: "Navigate the browser tab to an http/https URL (advances snapshotId; blocks file://, private IPs, and VibeValley's own loopback port).",
				InputSchema: json.RawMessage(`{"type":"object","required":["url"],"properties":{"url":{"type":"string","description":"Target http:// or https:// URL."}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						URL string `json:"url"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					res, err := eng.Navigate(ctx, in.URL)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return marshalToolOutput(res)
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_snapshot",
				Description: "Capture a compact Accessibility tree snapshot of the current page with short actionable refs ([e1], [e2], ...) and active snapshotId.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"maxNodes":{"type":"integer","description":"Optional node cap (default 300)."}}} `),
				ReplaySafe:  true,
				ReadOnly:    true,
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						MaxNodes int `json:"maxNodes"`
					}
					_ = json.Unmarshal(args, &in)
					snap, err := eng.Snapshot(ctx, in.MaxNodes)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK(snap.Text)
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_click",
				Description: "Click an element by (snapshotId, ref) from the active browser_snapshot. Fails closed if snapshotId is stale after navigation.",
				InputSchema: json.RawMessage(`{"type":"object","required":["snapshotId","ref"],"properties":{"snapshotId":{"type":"string"},"ref":{"type":"string","description":"Short element ref such as 'e1'."}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						SnapshotID string `json:"snapshotId"`
						Ref        string `json:"ref"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					if err := eng.Click(ctx, in.SnapshotID, in.Ref); err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK(fmt.Sprintf("clicked %s (snapshot %s)", in.Ref, in.SnapshotID))
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_type",
				Description: "Focus an input element by (snapshotId, ref), insert text, and optionally press Enter (submit=true).",
				InputSchema: json.RawMessage(`{"type":"object","required":["snapshotId","ref","text"],"properties":{"snapshotId":{"type":"string"},"ref":{"type":"string"},"text":{"type":"string"},"submit":{"type":"boolean"}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						SnapshotID string `json:"snapshotId"`
						Ref        string `json:"ref"`
						Text       string `json:"text"`
						Submit     bool   `json:"submit"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					if err := eng.Type(ctx, in.SnapshotID, in.Ref, in.Text, in.Submit); err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK(fmt.Sprintf("typed into %s (submit=%v)", in.Ref, in.Submit))
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_press",
				Description: "Press a keyboard key (e.g. 'Enter', 'Escape', 'Tab', 'ArrowDown') in the active tab.",
				InputSchema: json.RawMessage(`{"type":"object","required":["key"],"properties":{"key":{"type":"string"}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						Key string `json:"key"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					if err := eng.Press(ctx, in.Key); err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK("pressed " + in.Key)
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_screenshot",
				Description: "Capture a viewport screenshot (use only for visual/canvas checks; prefer browser_snapshot for normal DOM interaction).",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"format":{"type":"string","description":"'jpeg' (default) or 'png'."},"fileName":{"type":"string","description":"Optional file basename to save inside host screenshot dir."}}}`),
				ReplaySafe:  true,
				ReadOnly:    true,
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						Format   string `json:"format"`
						FileName string `json:"fileName"`
					}
					_ = json.Unmarshal(args, &in)
					savePath, err := safeArtifactPath(artifactDir, in.FileName)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					res, err := eng.Screenshot(ctx, in.Format, savePath)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return marshalToolOutput(res)
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_tabs",
				Description: "List open browser page targets.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
				ReplaySafe:  true,
				ReadOnly:    true,
				Execute: func(ctx context.Context, _ json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					tabs, err := eng.Tabs(ctx)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return marshalToolOutput(tabs)
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_console",
				Description: "Read recent browser console logs and uncaught page errors.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
				ReplaySafe:  true,
				ReadOnly:    true,
				Execute: func(_ context.Context, _ json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					return marshalToolOutput(eng.Console())
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_network",
				Description: "Read recent failed HTTP responses (status >= 400) and network transport errors.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
				ReplaySafe:  true,
				ReadOnly:    true,
				Execute: func(_ context.Context, _ json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					return marshalToolOutput(eng.Network())
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_select",
				Description: "Select an option on a <select> element by (snapshotId, ref) matching option value or label.",
				InputSchema: json.RawMessage(`{"type":"object","required":["snapshotId","ref","value"],"properties":{"snapshotId":{"type":"string"},"ref":{"type":"string"},"value":{"type":"string","description":"Option value or visible label text."}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						SnapshotID string `json:"snapshotId"`
						Ref        string `json:"ref"`
						Value      string `json:"value"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					chosen, err := eng.Select(ctx, in.SnapshotID, in.Ref, in.Value)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK(fmt.Sprintf("selected %q on %s", chosen, in.Ref))
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_scroll",
				Description: "Scroll the viewport (or a specific container identified by snapshotId + ref) by pixel deltas (deltaX, deltaY).",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"snapshotId":{"type":"string"},"ref":{"type":"string"},"deltaX":{"type":"number"},"deltaY":{"type":"number","description":"Vertical scroll pixels (positive = down, default 480)."}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						SnapshotID string  `json:"snapshotId"`
						Ref        string  `json:"ref"`
						DeltaX     float64 `json:"deltaX"`
						DeltaY     float64 `json:"deltaY"`
					}
					_ = json.Unmarshal(args, &in)
					if err := eng.Scroll(ctx, in.SnapshotID, in.Ref, in.DeltaX, in.DeltaY); err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK("scrolled")
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_wait",
				Description: "Poll the page Accessibility tree until expected text appears (or disappears when gone=true), returning the fresh snapshot.",
				InputSchema: json.RawMessage(`{"type":"object","required":["text"],"properties":{"text":{"type":"string"},"gone":{"type":"boolean","description":"Wait for text to disappear instead of appear."},"timeoutMs":{"type":"integer","description":"Timeout in milliseconds (default 5000, max 15000)."}}}`),
				ReplaySafe:  true,
				ReadOnly:    true,
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						Text      string `json:"text"`
						Gone      bool   `json:"gone"`
						TimeoutMS int    `json:"timeoutMs"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					snap, err := eng.WaitForText(ctx, in.Text, in.Gone, time.Duration(in.TimeoutMS)*time.Millisecond)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK(snap.Text)
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_tab_open",
				Description: "Open a new browser tab (optional http/https url), switch active focus to it, and advance snapshotId.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"url":{"type":"string"}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						URL string `json:"url"`
					}
					_ = json.Unmarshal(args, &in)
					tab, snapID, err := eng.TabOpen(ctx, in.URL)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return marshalToolOutput(struct {
						browser.TabInfo
						SnapshotID string `json:"snapshotId"`
					}{TabInfo: tab, SnapshotID: snapID})
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_tab_switch",
				Description: "Switch active control to another open tab by targetId (advances snapshotId).",
				InputSchema: json.RawMessage(`{"type":"object","required":["targetId"],"properties":{"targetId":{"type":"string"}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						TargetID string `json:"targetId"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					snapID, err := eng.TabSwitch(ctx, in.TargetID)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK(fmt.Sprintf("switched to tab %s (snapshotId=%s)", in.TargetID, snapID))
				},
			},
			{
				Namespace:   "browser",
				Name:        "browser_tab_close",
				Description: "Close a browser tab by targetId (defaults to active tab).",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"targetId":{"type":"string"}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						TargetID string `json:"targetId"`
					}
					_ = json.Unmarshal(args, &in)
					if err := eng.TabClose(ctx, in.TargetID); err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK("closed tab")
				},
			},
		}
	})
}

// NewComputerGatewaySource exposes pkg/computer.Engine tools under the "computer"
// namespace inside the unified 2-tool progressive gateway.
func NewComputerGatewaySource(eng *computer.Engine, artifactDir string) GatewaySource {
	return GatewaySourceFunc(func(_ context.Context) []GatewayToolEntry {
		if eng == nil {
			return nil
		}
		return []GatewayToolEntry{
			{
				Namespace:   "computer",
				Name:        "computer_permissions",
				Description: "Check OS Screen Recording, Accessibility, frontmost application, SecureInput, and KillSwitch status.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
				ReplaySafe:  true,
				ReadOnly:    true,
				Execute: func(ctx context.Context, _ json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					st := eng.Permissions(ctx)
					tripped, reason := eng.KillSwitchStatus()
					return marshalToolOutput(struct {
						computer.PermissionsStatus
						KillSwitchTripped bool   `json:"killSwitchTripped"`
						KillSwitchReason  string `json:"killSwitchReason,omitempty"`
					}{
						PermissionsStatus: st,
						KillSwitchTripped: tripped,
						KillSwitchReason:  reason,
					})
				},
			},
			{
				Namespace:   "computer",
				Name:        "computer_displays",
				Description: "List active monitors in logical coordinates with Retina scale factors.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
				ReplaySafe:  true,
				ReadOnly:    true,
				Execute: func(ctx context.Context, _ json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					disps, err := eng.Displays(ctx)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return marshalToolOutput(disps)
				},
			},
			{
				Namespace:   "computer",
				Name:        "computer_windows",
				Description: "List visible desktop windows and frontmost application metadata.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
				ReplaySafe:  true,
				ReadOnly:    true,
				Execute: func(ctx context.Context, _ json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					wins, err := eng.Windows(ctx)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return marshalToolOutput(wins)
				},
			},
			{
				Namespace:   "computer",
				Name:        "computer_ax_snapshot",
				Description: "Inspect the frontmost native application's Accessibility control tree with pre-computed [0..1000] normalized click coordinates (fast, zero-screenshot native control).",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"maxNodes":{"type":"integer","description":"Optional control cap (default 200)."}}}`),
				ReplaySafe:  true,
				ReadOnly:    true,
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						MaxNodes int `json:"maxNodes"`
					}
					_ = json.Unmarshal(args, &in)
					snap, err := eng.AXSnapshot(ctx, in.MaxNodes)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK(snap.Text)
				},
			},
			{
				Namespace:   "computer",
				Name:        "computer_screenshot",
				Description: "Capture and downscale a display screenshot. Pair with [0..1000] normalized coordinates in computer_click.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"displayId":{"type":"integer","description":"Optional monitor ID (0 = primary)."},"format":{"type":"string","description":"'jpeg' (default) or 'png'."},"fileName":{"type":"string","description":"Optional basename to save under host screenshot dir."}}}`),
				ReplaySafe:  true,
				ReadOnly:    true,
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						DisplayID uint32 `json:"displayId"`
						Format    string `json:"format"`
						FileName  string `json:"fileName"`
					}
					_ = json.Unmarshal(args, &in)
					savePath, err := safeArtifactPath(artifactDir, in.FileName)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					res, err := eng.Screenshot(ctx, in.DisplayID, in.Format, savePath)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return marshalToolOutput(res)
				},
			},
			{
				Namespace:   "computer",
				Name:        "computer_click",
				Description: "Click at normalized [0..1000, 0..1000] display coordinates (subject to KillSwitch, Accessibility, and AllowedApps scope).",
				InputSchema: json.RawMessage(`{"type":"object","required":["x","y"],"properties":{"displayId":{"type":"integer"},"x":{"type":"number","description":"Normalized horizontal position [0..1000]."},"y":{"type":"number","description":"Normalized vertical position [0..1000]."},"button":{"type":"string","description":"'left' (default), 'right', or 'middle'."},"clicks":{"type":"integer","description":"Click count (1=single, 2=double)."}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						DisplayID uint32  `json:"displayId"`
						X         float64 `json:"x"`
						Y         float64 `json:"y"`
						Button    string  `json:"button"`
						Clicks    int     `json:"clicks"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					lx, ly, err := eng.Click(ctx, computer.NormalizedCoord{DisplayID: in.DisplayID, X: in.X, Y: in.Y}, in.Button, in.Clicks)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK(fmt.Sprintf("clicked normalized (%.1f, %.1f) -> logical (%.1f, %.1f)", in.X, in.Y, lx, ly))
				},
			},
			{
				Namespace:   "computer",
				Name:        "computer_move",
				Description: "Move cursor to normalized [0..1000, 0..1000] display coordinates.",
				InputSchema: json.RawMessage(`{"type":"object","required":["x","y"],"properties":{"displayId":{"type":"integer"},"x":{"type":"number"},"y":{"type":"number"}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						DisplayID uint32  `json:"displayId"`
						X         float64 `json:"x"`
						Y         float64 `json:"y"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					lx, ly, err := eng.Move(ctx, computer.NormalizedCoord{DisplayID: in.DisplayID, X: in.X, Y: in.Y})
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK(fmt.Sprintf("moved to logical (%.1f, %.1f)", lx, ly))
				},
			},
			{
				Namespace:   "computer",
				Name:        "computer_scroll",
				Description: "Scroll at normalized [0..1000, 0..1000] display coordinates by pixel deltas (deltaX, deltaY).",
				InputSchema: json.RawMessage(`{"type":"object","required":["x","y","deltaY"],"properties":{"displayId":{"type":"integer"},"x":{"type":"number"},"y":{"type":"number"},"deltaX":{"type":"integer"},"deltaY":{"type":"integer"}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						DisplayID uint32  `json:"displayId"`
						X         float64 `json:"x"`
						Y         float64 `json:"y"`
						DeltaX    int32   `json:"deltaX"`
						DeltaY    int32   `json:"deltaY"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					if err := eng.Scroll(ctx, computer.NormalizedCoord{DisplayID: in.DisplayID, X: in.X, Y: in.Y}, in.DeltaX, in.DeltaY); err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK("scrolled")
				},
			},
			{
				Namespace:   "computer",
				Name:        "computer_type",
				Description: "Type Unicode text into the active window (blocked automatically if OS SecureInput password mode is active).",
				InputSchema: json.RawMessage(`{"type":"object","required":["text"],"properties":{"text":{"type":"string"}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						Text string `json:"text"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					if err := eng.Type(ctx, in.Text); err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK("typed text")
				},
			},
			{
				Namespace:   "computer",
				Name:        "computer_key",
				Description: "Tap a keyboard key (e.g. 'enter', 'escape', 'tab', 'c') with optional modifiers ('cmd', 'shift', 'ctrl', 'alt').",
				InputSchema: json.RawMessage(`{"type":"object","required":["key"],"properties":{"key":{"type":"string"},"modifiers":{"type":"array","items":{"type":"string"}}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						Key       string   `json:"key"`
						Modifiers []string `json:"modifiers"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					if err := eng.Key(ctx, in.Key, in.Modifiers); err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK("tapped key " + in.Key)
				},
			},
			{
				Namespace:   "computer",
				Name:        "computer_focus_app",
				Description: "Bring a running desktop application matching `app` (localized name or bundle ID, e.g. 'Safari', 'Terminal', 'Finder') to the foreground.",
				InputSchema: json.RawMessage(`{"type":"object","required":["app"],"properties":{"app":{"type":"string","description":"Application localized name or bundle identifier."}}}`),
				Execute: func(ctx context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						App string `json:"app"`
					}
					if err := json.Unmarshal(args, &in); err != nil {
						return tools.ToolOutputError("invalid args: " + err.Error())
					}
					activated, err := eng.FocusApplication(ctx, in.App)
					if err != nil {
						return tools.ToolOutputError(err.Error())
					}
					return tools.ToolOutputOK("focused application: " + activated)
				},
			},
			{
				Namespace:   "computer",
				Name:        "computer_kill_switch",
				Description: "Trip or check the emergency desktop KillSwitch (`action`: 'trip' or 'status'; 'reset' is reserved for explicit host recovery).",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","description":"'trip' (default) or 'status'."},"reason":{"type":"string"}}}`),
				Execute: func(_ context.Context, args json.RawMessage, _ *tools.ToolContext) tools.ToolOutput {
					var in struct {
						Action string `json:"action"`
						Reason string `json:"reason"`
					}
					_ = json.Unmarshal(args, &in)
					type killSwitchReply struct {
						Tripped bool   `json:"tripped"`
						Reason  string `json:"reason,omitempty"`
					}
					switch strings.ToLower(strings.TrimSpace(in.Action)) {
					case "status":
						tripped, reason := eng.KillSwitchStatus()
						return marshalToolOutput(killSwitchReply{Tripped: tripped, Reason: reason})
					default:
						eng.TripKillSwitch(in.Reason)
						tripped, reason := eng.KillSwitchStatus()
						return marshalToolOutput(killSwitchReply{Tripped: tripped, Reason: reason})
					}
				},
			},
		}
	})
}

func safeArtifactPath(baseDir, fileName string) (string, error) {
	fn := strings.TrimSpace(fileName)
	if fn == "" {
		return "", nil
	}
	if strings.TrimSpace(baseDir) == "" {
		return "", fmt.Errorf("fileName saving is unavailable when host artifactDir is unset")
	}
	cleanBase := filepath.Base(fn)
	if cleanBase == "." || cleanBase == ".." || cleanBase == "" || cleanBase != fn {
		return "", fmt.Errorf("fileName %q must be a plain basename without directory separators", fileName)
	}
	return filepath.Join(baseDir, cleanBase), nil
}

func marshalToolOutput(v any) tools.ToolOutput {
	raw, err := json.Marshal(v)
	if err != nil {
		return tools.ToolOutputError(err.Error())
	}
	return tools.ToolOutputOK(string(raw))
}

package vdp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// VdpProtocolVersion is the current VDP wire protocol version written to
// $VIBEVALLEY_HOME/debug.json and /json/version.
const VdpProtocolVersion = "1"

// VdpEndpointInfo is the loopback discovery record written to $VIBEVALLEY_HOME/debug.json.
type VdpEndpointInfo struct {
	ProtocolVersion string `json:"protocolVersion"`
	Pid             uint32 `json:"pid"`
	Channel         string `json:"channel"`
	AppVersion      string `json:"appVersion"`
	Home            string `json:"home"`
	Port            uint16 `json:"port"`
	HttpUrl         string `json:"httpUrl"`
	WsUrl           string `json:"wsUrl"`
	Token           string `json:"token"`
	StartedAt       int64  `json:"startedAt"`
}

// VersionInfo returns the safe HTTP /json/version projection that excludes Token.
func (info VdpEndpointInfo) VersionInfo() VdpVersionInfo {
	return VdpVersionInfo{
		ProtocolVersion: info.ProtocolVersion,
		Pid:             info.Pid,
		Channel:         info.Channel,
		AppVersion:      info.AppVersion,
		Home:            info.Home,
		Port:            info.Port,
		HttpUrl:         info.HttpUrl,
		WsUrl:           info.WsUrl,
		StartedAt:       info.StartedAt,
	}
}

// WsUrlWithToken returns the WebSocket URL with the bearer token encoded as the token query parameter.
func (info VdpEndpointInfo) WsUrlWithToken() string {
	if strings.ContainsRune(info.WsUrl, '?') {
		return info.WsUrl + "&token=" + info.Token
	}
	return info.WsUrl + "?token=" + info.Token
}

func (info VdpEndpointInfo) String() string {
	return fmt.Sprintf(
		"VdpEndpointInfo{protocolVersion:%q pid:%d channel:%q appVersion:%q home:%q port:%d httpUrl:%q wsUrl:%q token:<redacted> startedAt:%d}",
		info.ProtocolVersion, info.Pid, info.Channel, info.AppVersion, info.Home, info.Port, info.HttpUrl, info.WsUrl, info.StartedAt,
	)
}

func (info VdpEndpointInfo) GoString() string {
	return info.String()
}

func (info VdpEndpointInfo) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("protocolVersion", info.ProtocolVersion),
		slog.Uint64("pid", uint64(info.Pid)),
		slog.String("channel", info.Channel),
		slog.String("appVersion", info.AppVersion),
		slog.String("home", info.Home),
		slog.Uint64("port", uint64(info.Port)),
		slog.String("httpUrl", info.HttpUrl),
		slog.String("wsUrl", info.WsUrl),
		slog.String("token", "<redacted>"),
		slog.Int64("startedAt", info.StartedAt),
	)
}

// VdpVersionInfo is public metadata returned by GET /json/version; excludes token by type.
type VdpVersionInfo struct {
	ProtocolVersion string `json:"protocolVersion"`
	Pid             uint32 `json:"pid"`
	Channel         string `json:"channel"`
	AppVersion      string `json:"appVersion"`
	Home            string `json:"home"`
	Port            uint16 `json:"port"`
	HttpUrl         string `json:"httpUrl"`
	WsUrl           string `json:"wsUrl"`
	StartedAt       int64  `json:"startedAt"`
}

// VdpTargetKind is the kind of inspectable target exposed by GET /json/list and Target.list.
type VdpTargetKind string

const (
	VdpTargetKindShell   VdpTargetKind = "shell"
	VdpTargetKindView    VdpTargetKind = "view"
	VdpTargetKindDiorama VdpTargetKind = "diorama"
	VdpTargetKindWebview VdpTargetKind = "webview"
	VdpTargetKindServer  VdpTargetKind = "server"
)

var AllVdpTargetKinds = []VdpTargetKind{
	VdpTargetKindShell,
	VdpTargetKindView,
	VdpTargetKindDiorama,
	VdpTargetKindWebview,
	VdpTargetKindServer,
}

func ParseVdpTargetKind(s string) (VdpTargetKind, bool) {
	switch VdpTargetKind(s) {
	case VdpTargetKindShell, VdpTargetKindView, VdpTargetKindDiorama, VdpTargetKindWebview, VdpTargetKindServer:
		return VdpTargetKind(s), true
	default:
		return "", false
	}
}

func (k *VdpTargetKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "VdpTargetKind", ParseVdpTargetKind, k)
}

// VdpTarget is one inspectable target inside a running VibeValley instance.
type VdpTarget struct {
	ID       string        `json:"id"`
	Kind     VdpTargetKind `json:"kind"`
	Title    string        `json:"title"`
	Url      *string       `json:"url,omitempty"`
	Attached bool          `json:"attached"`
}

// VDP JSON-RPC 2.0 error codes.
const (
	VdpErrParseError     int32 = -32700
	VdpErrInvalidRequest int32 = -32600
	VdpErrMethodNotFound int32 = -32601
	VdpErrInvalidParams  int32 = -32602
	VdpErrInternalError  int32 = -32603
	VdpErrUnavailable    int32 = -32000
	VdpErrTimeout        int32 = -32001
	VdpErrUnauthorized   int32 = -32002
)

// VdpError is a structured JSON-RPC 2.0 error returned in a VdpResponse.
type VdpError struct {
	Code    int32            `json:"code"`
	Message string           `json:"message"`
	Data    *json.RawMessage `json:"data,omitempty"`
}

func NewVdpError(code int32, message string) *VdpError {
	return &VdpError{Code: code, Message: message}
}

func (e *VdpError) WithData(data json.RawMessage) *VdpError {
	cp := append(json.RawMessage(nil), data...)
	e.Data = &cp
	return e
}

func VdpParseError(message string) *VdpError     { return NewVdpError(VdpErrParseError, message) }
func VdpInvalidRequest(message string) *VdpError { return NewVdpError(VdpErrInvalidRequest, message) }
func VdpMethodNotFound(method string) *VdpError {
	return NewVdpError(VdpErrMethodNotFound, fmt.Sprintf("unknown VDP method: %s", method))
}
func VdpInvalidParams(message string) *VdpError { return NewVdpError(VdpErrInvalidParams, message) }
func VdpInternalError(message string) *VdpError { return NewVdpError(VdpErrInternalError, message) }
func VdpUnavailable(message string) *VdpError   { return NewVdpError(VdpErrUnavailable, message) }
func VdpTimeout(message string) *VdpError       { return NewVdpError(VdpErrTimeout, message) }
func VdpUnauthorized(message string) *VdpError  { return NewVdpError(VdpErrUnauthorized, message) }

func (e *VdpError) Error() string {
	return fmt.Sprintf("VDP error %d: %s", e.Code, e.Message)
}

// VdpRequest is a client-to-host JSON-RPC 2.0 request frame.
type VdpRequest struct {
	ID        uint64          `json:"id"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params,omitempty"`
	SessionId *string         `json:"sessionId,omitempty"`
}

func (r VdpRequest) MarshalJSON() ([]byte, error) {
	var params *json.RawMessage
	if !protocol.IsNullJSON(r.Params) {
		p := r.Params
		params = &p
	}
	return json.Marshal(struct {
		ID        uint64           `json:"id"`
		Method    string           `json:"method"`
		Params    *json.RawMessage `json:"params,omitempty"`
		SessionId *string          `json:"sessionId,omitempty"`
	}{
		ID:        r.ID,
		Method:    r.Method,
		Params:    params,
		SessionId: r.SessionId,
	})
}

func NewVdpRequest(id uint64, method string, params json.RawMessage, sessionID *string) VdpRequest {
	return VdpRequest{ID: id, Method: method, Params: params, SessionId: sessionID}
}

func VdpRequestFromCommand(id uint64, cmd VdpCommand, sessionID *string) (VdpRequest, error) {
	params, err := cmd.ToParams()
	if err != nil {
		return VdpRequest{}, err
	}
	return VdpRequest{
		ID:        id,
		Method:    cmd.Method(),
		Params:    params,
		SessionId: sessionID,
	}, nil
}

func (r VdpRequest) DecodeCommand() (VdpCommand, *VdpError) {
	return VdpCommandFromWire(r.Method, r.Params)
}

// VdpResponse is a host-to-client JSON-RPC 2.0 response frame.
type VdpResponse struct {
	ID        uint64           `json:"id"`
	Result    *json.RawMessage `json:"result,omitempty"`
	Error     *VdpError        `json:"error,omitempty"`
	SessionId *string          `json:"sessionId,omitempty"`
}

func VdpResponseOK(id uint64, result json.RawMessage, sessionID *string) VdpResponse {
	cp := append(json.RawMessage(nil), result...)
	return VdpResponse{ID: id, Result: &cp, SessionId: sessionID}
}

func VdpResponseErr(id uint64, err VdpError, sessionID *string) VdpResponse {
	return VdpResponse{ID: id, Error: &err, SessionId: sessionID}
}

func (r VdpResponse) IntoResult() (json.RawMessage, *VdpError) {
	if r.Error != nil {
		return nil, r.Error
	}
	if r.Result == nil {
		return json.RawMessage("null"), nil
	}
	return *r.Result, nil
}

// VdpEvent is a host-to-client unsolicited notification frame.
type VdpEvent struct {
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params,omitempty"`
	SessionId *string         `json:"sessionId,omitempty"`
}

func (e VdpEvent) MarshalJSON() ([]byte, error) {
	var params *json.RawMessage
	if !protocol.IsNullJSON(e.Params) {
		p := e.Params
		params = &p
	}
	return json.Marshal(struct {
		Method    string           `json:"method"`
		Params    *json.RawMessage `json:"params,omitempty"`
		SessionId *string          `json:"sessionId,omitempty"`
	}{
		Method:    e.Method,
		Params:    params,
		SessionId: e.SessionId,
	})
}

func VdpEventFromNotification(n VdpNotification, sessionID *string) (VdpEvent, error) {
	params, err := n.ToParams()
	if err != nil {
		return VdpEvent{}, err
	}
	return VdpEvent{
		Method:    n.Method(),
		Params:    params,
		SessionId: sessionID,
	}, nil
}

func (e VdpEvent) DecodeNotification() (VdpNotification, *VdpError) {
	return VdpNotificationFromWire(e.Method, e.Params)
}

// VdpWireMessage is an incoming host-to-client WebSocket text frame:
// either a Response (has id) or an Event (has method), untagged on the wire.
type VdpWireMessage struct {
	Response *VdpResponse
	Event    *VdpEvent
}

func (m VdpWireMessage) MarshalJSON() ([]byte, error) {
	switch {
	case m.Response != nil && m.Event != nil:
		return nil, fmt.Errorf("VdpWireMessage: both Response and Event are set")
	case m.Response != nil:
		return json.Marshal(m.Response)
	case m.Event != nil:
		return json.Marshal(m.Event)
	default:
		return nil, fmt.Errorf("VdpWireMessage: neither Response nor Event is set")
	}
}

func (m *VdpWireMessage) UnmarshalJSON(data []byte) error {
	var probe struct {
		ID     *json.RawMessage `json:"id"`
		Method *string          `json:"method"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return err
	}
	if probe.ID != nil {
		var resp VdpResponse
		if err := json.Unmarshal(data, &resp); err != nil {
			return err
		}
		*m = VdpWireMessage{Response: &resp}
		return nil
	}
	if probe.Method != nil {
		var ev VdpEvent
		if err := json.Unmarshal(data, &ev); err != nil {
			return err
		}
		*m = VdpWireMessage{Event: &ev}
		return nil
	}
	return fmt.Errorf("VdpWireMessage: expected response (with id) or event (with method)")
}

// ---------------------------------------------------------------------------
// Command parameters & structured results
// ---------------------------------------------------------------------------

type VdpAckResult struct {
	Ok bool `json:"ok"`
}

type VdpTargetListResult struct {
	Targets []VdpTarget `json:"targets"`
}

func (r VdpTargetListResult) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Targets []VdpTarget `json:"targets"`
	}{Targets: protocol.NonNilSlice(r.Targets)})
}

type VdpTargetAttachParams struct {
	TargetId string `json:"targetId"`
}

func (p *VdpTargetAttachParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		TargetId *string `json:"targetId"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.TargetId == nil {
		return fmt.Errorf("VdpTargetAttachParams: missing required field targetId")
	}
	p.TargetId = *raw.TargetId
	return nil
}

type VdpTargetAttachResult struct {
	SessionId string    `json:"sessionId"`
	Target    VdpTarget `json:"target"`
}

type VdpTargetDetachParams struct {
	SessionId string `json:"sessionId"`
}

func (p *VdpTargetDetachParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		SessionId *string `json:"sessionId"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.SessionId == nil {
		return fmt.Errorf("VdpTargetDetachParams: missing required field sessionId")
	}
	p.SessionId = *raw.SessionId
	return nil
}

type VdpShellNavigateParams struct {
	Route string `json:"route"`
}

func (p *VdpShellNavigateParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Route *string `json:"route"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Route == nil {
		return fmt.Errorf("VdpShellNavigateParams: missing required field route")
	}
	p.Route = *raw.Route
	return nil
}

type VdpShellOpenPaneParams struct {
	Kind   string           `json:"kind"`
	Params *json.RawMessage `json:"params,omitempty"`
}

func (p *VdpShellOpenPaneParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Kind   *string          `json:"kind"`
		Params *json.RawMessage `json:"params"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Kind == nil {
		return fmt.Errorf("VdpShellOpenPaneParams: missing required field kind")
	}
	p.Kind = *raw.Kind
	p.Params = raw.Params
	return nil
}

type VdpShellClosePaneParams struct {
	Kind          *string `json:"kind,omitempty"`
	TabId         *uint64 `json:"tabId,omitempty"`
	TitleContains *string `json:"titleContains,omitempty"`
}

func (p *VdpShellClosePaneParams) UnmarshalJSON(data []byte) error {
	type alias VdpShellClosePaneParams
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = VdpShellClosePaneParams(a)
	return nil
}

type VdpShellResizeParams struct {
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}

func (p *VdpShellResizeParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Width  *float32 `json:"width"`
		Height *float32 `json:"height"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Width == nil || raw.Height == nil {
		return fmt.Errorf("VdpShellResizeParams: missing required width or height")
	}
	p.Width = *raw.Width
	p.Height = *raw.Height
	return nil
}

type VdpShellSetThemeParams struct {
	Dark *bool `json:"dark,omitempty"`
}

func (p *VdpShellSetThemeParams) UnmarshalJSON(data []byte) error {
	type alias VdpShellSetThemeParams
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = VdpShellSetThemeParams(a)
	return nil
}

type VdpShellGetTerminalGridParams struct {
	TerminalId *string `json:"terminalId,omitempty"`
}

func (p *VdpShellGetTerminalGridParams) UnmarshalJSON(data []byte) error {
	type alias VdpShellGetTerminalGridParams
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = VdpShellGetTerminalGridParams(a)
	return nil
}

type VdpShellSendTerminalInputParams struct {
	Text  string `json:"text"`
	Enter *bool  `json:"enter,omitempty"`
}

func (p VdpShellSendTerminalInputParams) ShouldEnter() bool {
	if p.Enter == nil {
		return true
	}
	return *p.Enter
}

func (p *VdpShellSendTerminalInputParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Text  *string `json:"text"`
		Enter *bool   `json:"enter"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Text == nil {
		return fmt.Errorf("VdpShellSendTerminalInputParams: missing required field text")
	}
	p.Text = *raw.Text
	p.Enter = raw.Enter
	return nil
}

type VdpShellDispatchActionParams struct {
	Action json.RawMessage `json:"action"`
}

func (p *VdpShellDispatchActionParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Action json.RawMessage `json:"action"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if len(bytes.TrimSpace(raw.Action)) == 0 || bytes.Equal(bytes.TrimSpace(raw.Action), []byte("null")) {
		return fmt.Errorf("VdpShellDispatchActionParams: missing required field action")
	}
	p.Action = raw.Action
	return nil
}

type VdpShellSetDioramaClockParams struct {
	Seconds *float32 `json:"seconds,omitempty"`
}

func (p *VdpShellSetDioramaClockParams) UnmarshalJSON(data []byte) error {
	type alias VdpShellSetDioramaClockParams
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = VdpShellSetDioramaClockParams(a)
	return nil
}

type VdpShellRunCommandParams struct {
	Command string `json:"command"`
}

func (p *VdpShellRunCommandParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Command *string `json:"command"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Command == nil {
		return fmt.Errorf("VdpShellRunCommandParams: missing required field command")
	}
	p.Command = *raw.Command
	return nil
}

type VdpScreenshotTarget string

const (
	VdpScreenshotTargetShell   VdpScreenshotTarget = "shell"
	VdpScreenshotTargetWebview VdpScreenshotTarget = "webview"
)

var AllVdpScreenshotTargets = []VdpScreenshotTarget{
	VdpScreenshotTargetShell,
	VdpScreenshotTargetWebview,
}

func ParseVdpScreenshotTarget(s string) (VdpScreenshotTarget, bool) {
	switch VdpScreenshotTarget(s) {
	case VdpScreenshotTargetShell, VdpScreenshotTargetWebview:
		return VdpScreenshotTarget(s), true
	default:
		return "", false
	}
}

func (t *VdpScreenshotTarget) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "VdpScreenshotTarget", ParseVdpScreenshotTarget, t)
}

type VdpCaptureScreenshotParams struct {
	Target *VdpScreenshotTarget `json:"target,omitempty"`
	Width  *uint32              `json:"width,omitempty"`
	Height *uint32              `json:"height,omitempty"`
}

func (p *VdpCaptureScreenshotParams) UnmarshalJSON(data []byte) error {
	type alias VdpCaptureScreenshotParams
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = VdpCaptureScreenshotParams(a)
	return nil
}

type VdpScreenshotResult struct {
	Mime   string `json:"mime"`
	Data   string `json:"data"`
	Width  uint32 `json:"width"`
	Height uint32 `json:"height"`
}

type VdpPageMetrics struct {
	Width       float32  `json:"width"`
	Height      float32  `json:"height"`
	ScaleFactor float32  `json:"scaleFactor"`
	ThemeDark   bool     `json:"themeDark"`
	LastFrameMs *float64 `json:"lastFrameMs,omitempty"`
}

type VdpDispatchKeyParams struct {
	Keys string `json:"keys"`
}

func (p *VdpDispatchKeyParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Keys *string `json:"keys"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Keys == nil {
		return fmt.Errorf("VdpDispatchKeyParams: missing required field keys")
	}
	p.Keys = *raw.Keys
	return nil
}

type VdpTypeTextParams struct {
	Text string `json:"text"`
}

func (p *VdpTypeTextParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Text *string `json:"text"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Text == nil {
		return fmt.Errorf("VdpTypeTextParams: missing required field text")
	}
	p.Text = *raw.Text
	return nil
}

type VdpMouseEventKind string

const (
	VdpMouseEventKindDown  VdpMouseEventKind = "down"
	VdpMouseEventKindUp    VdpMouseEventKind = "up"
	VdpMouseEventKindMove  VdpMouseEventKind = "move"
	VdpMouseEventKindClick VdpMouseEventKind = "click"
	VdpMouseEventKindDrag  VdpMouseEventKind = "drag"
	VdpMouseEventKindWheel VdpMouseEventKind = "wheel"
)

var AllVdpMouseEventKinds = []VdpMouseEventKind{
	VdpMouseEventKindDown,
	VdpMouseEventKindUp,
	VdpMouseEventKindMove,
	VdpMouseEventKindClick,
	VdpMouseEventKindDrag,
	VdpMouseEventKindWheel,
}

func ParseVdpMouseEventKind(s string) (VdpMouseEventKind, bool) {
	switch VdpMouseEventKind(s) {
	case VdpMouseEventKindDown, VdpMouseEventKindUp, VdpMouseEventKindMove, VdpMouseEventKindClick, VdpMouseEventKindDrag, VdpMouseEventKindWheel:
		return VdpMouseEventKind(s), true
	default:
		return "", false
	}
}

func (k *VdpMouseEventKind) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "VdpMouseEventKind", ParseVdpMouseEventKind, k)
}

type VdpMouseButton string

const (
	VdpMouseButtonLeft   VdpMouseButton = "left"
	VdpMouseButtonRight  VdpMouseButton = "right"
	VdpMouseButtonMiddle VdpMouseButton = "middle"
)

var AllVdpMouseButtons = []VdpMouseButton{
	VdpMouseButtonLeft,
	VdpMouseButtonRight,
	VdpMouseButtonMiddle,
}

func ParseVdpMouseButton(s string) (VdpMouseButton, bool) {
	switch VdpMouseButton(s) {
	case VdpMouseButtonLeft, VdpMouseButtonRight, VdpMouseButtonMiddle:
		return VdpMouseButton(s), true
	default:
		return "", false
	}
}

func (b *VdpMouseButton) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "VdpMouseButton", ParseVdpMouseButton, b)
}

type VdpDispatchMouseParams struct {
	Kind       VdpMouseEventKind `json:"kind"`
	X          float32           `json:"x"`
	Y          float32           `json:"y"`
	Button     *VdpMouseButton   `json:"button,omitempty"`
	EndX       *float32          `json:"endX,omitempty"`
	EndY       *float32          `json:"endY,omitempty"`
	ClickCount *uint32           `json:"clickCount,omitempty"`
	Shift      *bool             `json:"shift,omitempty"`
	Alt        *bool             `json:"alt,omitempty"`
	Meta       *bool             `json:"meta,omitempty"`
	Ctrl       *bool             `json:"ctrl,omitempty"`
	DeltaX     *float32          `json:"deltaX,omitempty"`
	DeltaY     *float32          `json:"deltaY,omitempty"`
	Steps      *uint32           `json:"steps,omitempty"`
}

func (p *VdpDispatchMouseParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Kind       *VdpMouseEventKind `json:"kind"`
		X          *float32           `json:"x"`
		Y          *float32           `json:"y"`
		Button     *VdpMouseButton    `json:"button"`
		EndX       *float32           `json:"endX"`
		EndY       *float32           `json:"endY"`
		ClickCount *uint32            `json:"clickCount"`
		Shift      *bool              `json:"shift"`
		Alt        *bool              `json:"alt"`
		Meta       *bool              `json:"meta"`
		Ctrl       *bool              `json:"ctrl"`
		DeltaX     *float32           `json:"deltaX"`
		DeltaY     *float32           `json:"deltaY"`
		Steps      *uint32            `json:"steps"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Kind == nil || raw.X == nil || raw.Y == nil {
		return fmt.Errorf("VdpDispatchMouseParams: missing required kind, x, or y")
	}
	*p = VdpDispatchMouseParams{
		Kind:       *raw.Kind,
		X:          *raw.X,
		Y:          *raw.Y,
		Button:     raw.Button,
		EndX:       raw.EndX,
		EndY:       raw.EndY,
		ClickCount: raw.ClickCount,
		Shift:      raw.Shift,
		Alt:        raw.Alt,
		Meta:       raw.Meta,
		Ctrl:       raw.Ctrl,
		DeltaX:     raw.DeltaX,
		DeltaY:     raw.DeltaY,
		Steps:      raw.Steps,
	}
	return nil
}

type VdpInputResult struct {
	Handled bool `json:"handled"`
}

type VdpUiGetTreeParams struct {
	View     *string `json:"view,omitempty"`
	MaxDepth *uint32 `json:"maxDepth,omitempty"`
}

func (p *VdpUiGetTreeParams) UnmarshalJSON(data []byte) error {
	type alias VdpUiGetTreeParams
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = VdpUiGetTreeParams(a)
	return nil
}

type VdpUiDumpLayoutParams struct {
	View     *string `json:"view,omitempty"`
	MaxDepth *uint32 `json:"maxDepth,omitempty"`
}

func (p *VdpUiDumpLayoutParams) UnmarshalJSON(data []byte) error {
	type alias VdpUiDumpLayoutParams
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = VdpUiDumpLayoutParams(a)
	return nil
}

type VdpLayoutNode struct {
	ID            string           `json:"id"`
	Role          string           `json:"role"`
	Surface       *string          `json:"surface,omitempty"`
	Text          *string          `json:"text,omitempty"`
	Bounds        *VdpUiBounds     `json:"bounds,omitempty"`
	LocalBounds   *VdpUiBounds     `json:"localBounds,omitempty"`
	LineCount     *uint32          `json:"lineCount,omitempty"`
	Focused       *bool            `json:"focused,omitempty"`
	NaturalWidth  *float32         `json:"naturalWidth,omitempty"`
	NaturalHeight *float32         `json:"naturalHeight,omitempty"`
	ImageError    *bool            `json:"imageError,omitempty"`
	ClipsChildren *bool            `json:"clipsChildren,omitempty"`
	Pressable     bool             `json:"pressable"`
	Children      *[]VdpLayoutNode `json:"children,omitempty"`
}

type VdpUiDumpLayoutResult struct {
	Viewport    VdpUiBounds     `json:"viewport"`
	ScaleFactor float32         `json:"scaleFactor"`
	ThemeDark   bool            `json:"themeDark"`
	Route       *string         `json:"route,omitempty"`
	Surfaces    []VdpLayoutNode `json:"surfaces"`
}

func (r VdpUiDumpLayoutResult) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Viewport    VdpUiBounds     `json:"viewport"`
		ScaleFactor float32         `json:"scaleFactor"`
		ThemeDark   bool            `json:"themeDark"`
		Route       *string         `json:"route,omitempty"`
		Surfaces    []VdpLayoutNode `json:"surfaces"`
	}{
		Viewport:    r.Viewport,
		ScaleFactor: r.ScaleFactor,
		ThemeDark:   r.ThemeDark,
		Route:       r.Route,
		Surfaces:    protocol.NonNilSlice(r.Surfaces),
	})
}

type VdpUiQueryParams struct {
	TestId *string `json:"testId,omitempty"`
	Text   *string `json:"text,omitempty"`
	Role   *string `json:"role,omitempty"`
	View   *string `json:"view,omitempty"`
}

func (p *VdpUiQueryParams) UnmarshalJSON(data []byte) error {
	type alias VdpUiQueryParams
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = VdpUiQueryParams(a)
	return nil
}

type VdpUiPressParams struct {
	TestId string  `json:"testId"`
	View   *string `json:"view,omitempty"`
}

func (p *VdpUiPressParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		TestId *string `json:"testId"`
		View   *string `json:"view"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.TestId == nil {
		return fmt.Errorf("VdpUiPressParams: missing required field testId")
	}
	p.TestId = *raw.TestId
	p.View = raw.View
	return nil
}

type VdpUiWaitForParams struct {
	TestId    *string `json:"testId,omitempty"`
	Text      *string `json:"text,omitempty"`
	View      *string `json:"view,omitempty"`
	TimeoutMs *uint64 `json:"timeoutMs,omitempty"`
}

func (p *VdpUiWaitForParams) UnmarshalJSON(data []byte) error {
	type alias VdpUiWaitForParams
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = VdpUiWaitForParams(a)
	return nil
}

type VdpUiBounds struct {
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}

type VdpUiNode struct {
	TestId    *string      `json:"testId,omitempty"`
	Role      *string      `json:"role,omitempty"`
	Text      *string      `json:"text,omitempty"`
	Route     *string      `json:"route,omitempty"`
	Source    *string      `json:"source,omitempty"`
	Bounds    *VdpUiBounds `json:"bounds,omitempty"`
	Pressable *bool        `json:"pressable,omitempty"`
	Children  *[]VdpUiNode `json:"children,omitempty"`
}

type VdpUiInspectAtParams struct {
	X float32 `json:"x"`
	Y float32 `json:"y"`
}

func (p *VdpUiInspectAtParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		X *float32 `json:"x"`
		Y *float32 `json:"y"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.X == nil || raw.Y == nil {
		return fmt.Errorf("VdpUiInspectAtParams: missing required x or y")
	}
	p.X = *raw.X
	p.Y = *raw.Y
	return nil
}

type VdpUiInspectAtResult struct {
	Hit     bool         `json:"hit"`
	Surface *string      `json:"surface,omitempty"`
	TestId  *string      `json:"testId,omitempty"`
	Role    *string      `json:"role,omitempty"`
	Text    *string      `json:"text,omitempty"`
	Route   *string      `json:"route,omitempty"`
	Source  *string      `json:"source,omitempty"`
	Bounds  *VdpUiBounds `json:"bounds,omitempty"`
}

type VdpUiHighlightParams struct {
	TestId  *string      `json:"testId,omitempty"`
	Bounds  *VdpUiBounds `json:"bounds,omitempty"`
	Label   *string      `json:"label,omitempty"`
	Source  *string      `json:"source,omitempty"`
	Surface *string      `json:"surface,omitempty"`
}

func (p *VdpUiHighlightParams) UnmarshalJSON(data []byte) error {
	type alias VdpUiHighlightParams
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = VdpUiHighlightParams(a)
	return nil
}

type VdpUiInspectorModeParams struct {
	Enabled bool `json:"enabled"`
}

func (p *VdpUiInspectorModeParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Enabled *bool `json:"enabled"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Enabled == nil {
		return fmt.Errorf("VdpUiInspectorModeParams: missing required field enabled")
	}
	p.Enabled = *raw.Enabled
	return nil
}

type VdpUiTreeResult struct {
	View  string      `json:"view"`
	Route *string     `json:"route,omitempty"`
	Nodes []VdpUiNode `json:"nodes"`
}

func (r VdpUiTreeResult) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		View  string      `json:"view"`
		Route *string     `json:"route,omitempty"`
		Nodes []VdpUiNode `json:"nodes"`
	}{View: r.View, Route: r.Route, Nodes: protocol.NonNilSlice(r.Nodes)})
}

type VdpUiQueryResult struct {
	View  string      `json:"view"`
	Nodes []VdpUiNode `json:"nodes"`
}

func (r VdpUiQueryResult) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		View  string      `json:"view"`
		Nodes []VdpUiNode `json:"nodes"`
	}{View: r.View, Nodes: protocol.NonNilSlice(r.Nodes)})
}

type VdpUiPressResult struct {
	View    string `json:"view"`
	TestId  string `json:"testId"`
	Pressed bool   `json:"pressed"`
}

type VdpUiWaitForResult struct {
	View      string     `json:"view"`
	Matched   bool       `json:"matched"`
	Node      *VdpUiNode `json:"node,omitempty"`
	ElapsedMs uint64     `json:"elapsedMs"`
}

type VdpServerSliceParams struct {
	Name string `json:"name"`
}

func (p *VdpServerSliceParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Name *string `json:"name"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Name == nil {
		return fmt.Errorf("VdpServerSliceParams: missing required field name")
	}
	p.Name = *raw.Name
	return nil
}

type VdpServerInvokeParams struct {
	Method string           `json:"method"`
	Params *json.RawMessage `json:"params,omitempty"`
}

func (p *VdpServerInvokeParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Method *string          `json:"method"`
		Params *json.RawMessage `json:"params"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	if raw.Method == nil {
		return fmt.Errorf("VdpServerInvokeParams: missing required field method")
	}
	p.Method = *raw.Method
	p.Params = raw.Params
	return nil
}

type VdpLogGetEntriesParams struct {
	SinceId *uint64 `json:"sinceId,omitempty"`
	Limit   *uint32 `json:"limit,omitempty"`
}

func (p *VdpLogGetEntriesParams) UnmarshalJSON(data []byte) error {
	type alias VdpLogGetEntriesParams
	var a alias
	if err := unmarshalStrictObject(data, &a); err != nil {
		return err
	}
	*p = VdpLogGetEntriesParams(a)
	return nil
}

type VdpBufferedEvent struct {
	ID    uint64   `json:"id"`
	Event VdpEvent `json:"event"`
}

type VdpLogEntriesResult struct {
	Entries  []VdpBufferedEvent `json:"entries"`
	LatestId uint64             `json:"latestId"`
}

func (r VdpLogEntriesResult) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Entries  []VdpBufferedEvent `json:"entries"`
		LatestId uint64             `json:"latestId"`
	}{Entries: protocol.NonNilSlice(r.Entries), LatestId: r.LatestId})
}

// ---------------------------------------------------------------------------
// Typed VdpCommand enum (decoded once at the boundary)
// ---------------------------------------------------------------------------

// VdpCommandMethod discriminates VdpCommand.
type VdpCommandMethod string

const (
	VdpCommandTargetList             VdpCommandMethod = "Target.list"
	VdpCommandTargetAttach           VdpCommandMethod = "Target.attach"
	VdpCommandTargetDetach           VdpCommandMethod = "Target.detach"
	VdpCommandShellGetState          VdpCommandMethod = "Shell.getState"
	VdpCommandShellNavigate          VdpCommandMethod = "Shell.navigate"
	VdpCommandShellOpenPane          VdpCommandMethod = "Shell.openPane"
	VdpCommandShellClosePane         VdpCommandMethod = "Shell.closePane"
	VdpCommandShellResize            VdpCommandMethod = "Shell.resize"
	VdpCommandShellSetTheme          VdpCommandMethod = "Shell.setTheme"
	VdpCommandShellGetTerminalGrid   VdpCommandMethod = "Shell.getTerminalGrid"
	VdpCommandShellSendTerminalInput VdpCommandMethod = "Shell.sendTerminalInput"
	VdpCommandShellRunCommand        VdpCommandMethod = "Shell.runCommand"
	VdpCommandShellDispatchAction    VdpCommandMethod = "Shell.dispatchAction"
	VdpCommandShellSave              VdpCommandMethod = "Shell.save"
	VdpCommandShellQuit              VdpCommandMethod = "Shell.quit"
	VdpCommandShellGetUpdateState    VdpCommandMethod = "Shell.getUpdateState"
	VdpCommandShellSetDioramaClock   VdpCommandMethod = "Shell.setDioramaClock"
	VdpCommandPageCaptureScreenshot  VdpCommandMethod = "Page.captureScreenshot"
	VdpCommandPageDraw               VdpCommandMethod = "Page.draw"
	VdpCommandPageGetMetrics         VdpCommandMethod = "Page.getMetrics"
	VdpCommandInputDispatchKey       VdpCommandMethod = "Input.dispatchKey"
	VdpCommandInputTypeText          VdpCommandMethod = "Input.typeText"
	VdpCommandInputDispatchMouse     VdpCommandMethod = "Input.dispatchMouse"
	VdpCommandUiGetTree              VdpCommandMethod = "UI.getTree"
	VdpCommandUiDumpLayout           VdpCommandMethod = "UI.dumpLayout"
	VdpCommandUiQuery                VdpCommandMethod = "UI.query"
	VdpCommandUiPress                VdpCommandMethod = "UI.press"
	VdpCommandUiWaitFor              VdpCommandMethod = "UI.waitFor"
	VdpCommandUiInspectAt            VdpCommandMethod = "UI.inspectAt"
	VdpCommandUiHighlight            VdpCommandMethod = "UI.highlight"
	VdpCommandUiSetInspectorMode     VdpCommandMethod = "UI.setInspectorMode"
	VdpCommandServerSlice            VdpCommandMethod = "Server.slice"
	VdpCommandServerInvoke           VdpCommandMethod = "Server.invoke"
	VdpCommandLogEnable              VdpCommandMethod = "Log.enable"
	VdpCommandLogDisable             VdpCommandMethod = "Log.disable"
	VdpCommandLogGetEntries          VdpCommandMethod = "Log.getEntries"
)

// VdpCommandMethodNames lists all VDP command method names in canonical order.
var VdpCommandMethodNames = []string{
	string(VdpCommandTargetList),
	string(VdpCommandTargetAttach),
	string(VdpCommandTargetDetach),
	string(VdpCommandShellGetState),
	string(VdpCommandShellNavigate),
	string(VdpCommandShellOpenPane),
	string(VdpCommandShellClosePane),
	string(VdpCommandShellResize),
	string(VdpCommandShellSetTheme),
	string(VdpCommandShellGetTerminalGrid),
	string(VdpCommandShellSendTerminalInput),
	string(VdpCommandShellRunCommand),
	string(VdpCommandShellDispatchAction),
	string(VdpCommandShellSave),
	string(VdpCommandShellQuit),
	string(VdpCommandShellGetUpdateState),
	string(VdpCommandShellSetDioramaClock),
	string(VdpCommandPageCaptureScreenshot),
	string(VdpCommandPageDraw),
	string(VdpCommandPageGetMetrics),
	string(VdpCommandInputDispatchKey),
	string(VdpCommandInputTypeText),
	string(VdpCommandInputDispatchMouse),
	string(VdpCommandUiGetTree),
	string(VdpCommandUiDumpLayout),
	string(VdpCommandUiQuery),
	string(VdpCommandUiPress),
	string(VdpCommandUiWaitFor),
	string(VdpCommandUiInspectAt),
	string(VdpCommandUiHighlight),
	string(VdpCommandUiSetInspectorMode),
	string(VdpCommandServerSlice),
	string(VdpCommandServerInvoke),
	string(VdpCommandLogEnable),
	string(VdpCommandLogDisable),
	string(VdpCommandLogGetEntries),
}

// VdpCommand represents every VDP JSON-RPC command decoded once at the wire boundary.
type VdpCommand struct {
	Kind                   VdpCommandMethod
	TargetAttach           *VdpTargetAttachParams
	TargetDetach           *VdpTargetDetachParams
	ShellNavigate          *VdpShellNavigateParams
	ShellOpenPane          *VdpShellOpenPaneParams
	ShellClosePane         *VdpShellClosePaneParams
	ShellResize            *VdpShellResizeParams
	ShellSetTheme          *VdpShellSetThemeParams
	ShellGetTerminalGrid   *VdpShellGetTerminalGridParams
	ShellSendTerminalInput *VdpShellSendTerminalInputParams
	ShellRunCommand        *VdpShellRunCommandParams
	ShellDispatchAction    *VdpShellDispatchActionParams
	ShellSetDioramaClock   *VdpShellSetDioramaClockParams
	PageCaptureScreenshot  *VdpCaptureScreenshotParams
	InputDispatchKey       *VdpDispatchKeyParams
	InputTypeText          *VdpTypeTextParams
	InputDispatchMouse     *VdpDispatchMouseParams
	UiGetTree              *VdpUiGetTreeParams
	UiDumpLayout           *VdpUiDumpLayoutParams
	UiQuery                *VdpUiQueryParams
	UiPress                *VdpUiPressParams
	UiWaitFor              *VdpUiWaitForParams
	UiInspectAt            *VdpUiInspectAtParams
	UiHighlight            *VdpUiHighlightParams
	UiSetInspectorMode     *VdpUiInspectorModeParams
	ServerSlice            *VdpServerSliceParams
	ServerInvoke           *VdpServerInvokeParams
	LogGetEntries          *VdpLogGetEntriesParams
}

func (c VdpCommand) Method() string { return string(c.Kind) }

func (c VdpCommand) ToParams() (json.RawMessage, error) {
	switch c.Kind {
	case VdpCommandTargetList,
		VdpCommandShellGetState,
		VdpCommandShellSave,
		VdpCommandShellQuit,
		VdpCommandShellGetUpdateState,
		VdpCommandPageDraw,
		VdpCommandPageGetMetrics,
		VdpCommandLogEnable,
		VdpCommandLogDisable:
		return json.RawMessage("{}"), nil
	case VdpCommandTargetAttach:
		return marshalVdpParam(c.Kind, c.TargetAttach)
	case VdpCommandTargetDetach:
		return marshalVdpParam(c.Kind, c.TargetDetach)
	case VdpCommandShellNavigate:
		return marshalVdpParam(c.Kind, c.ShellNavigate)
	case VdpCommandShellOpenPane:
		return marshalVdpParam(c.Kind, c.ShellOpenPane)
	case VdpCommandShellClosePane:
		return marshalVdpParam(c.Kind, c.ShellClosePane)
	case VdpCommandShellResize:
		return marshalVdpParam(c.Kind, c.ShellResize)
	case VdpCommandShellSetTheme:
		return marshalVdpParam(c.Kind, c.ShellSetTheme)
	case VdpCommandShellGetTerminalGrid:
		return marshalVdpParam(c.Kind, c.ShellGetTerminalGrid)
	case VdpCommandShellSendTerminalInput:
		return marshalVdpParam(c.Kind, c.ShellSendTerminalInput)
	case VdpCommandShellRunCommand:
		return marshalVdpParam(c.Kind, c.ShellRunCommand)
	case VdpCommandShellDispatchAction:
		return marshalVdpParam(c.Kind, c.ShellDispatchAction)
	case VdpCommandShellSetDioramaClock:
		return marshalVdpParam(c.Kind, c.ShellSetDioramaClock)
	case VdpCommandPageCaptureScreenshot:
		return marshalVdpParam(c.Kind, c.PageCaptureScreenshot)
	case VdpCommandInputDispatchKey:
		return marshalVdpParam(c.Kind, c.InputDispatchKey)
	case VdpCommandInputTypeText:
		return marshalVdpParam(c.Kind, c.InputTypeText)
	case VdpCommandInputDispatchMouse:
		return marshalVdpParam(c.Kind, c.InputDispatchMouse)
	case VdpCommandUiGetTree:
		return marshalVdpParam(c.Kind, c.UiGetTree)
	case VdpCommandUiDumpLayout:
		return marshalVdpParam(c.Kind, c.UiDumpLayout)
	case VdpCommandUiQuery:
		return marshalVdpParam(c.Kind, c.UiQuery)
	case VdpCommandUiPress:
		return marshalVdpParam(c.Kind, c.UiPress)
	case VdpCommandUiWaitFor:
		return marshalVdpParam(c.Kind, c.UiWaitFor)
	case VdpCommandUiInspectAt:
		return marshalVdpParam(c.Kind, c.UiInspectAt)
	case VdpCommandUiHighlight:
		return marshalVdpParam(c.Kind, c.UiHighlight)
	case VdpCommandUiSetInspectorMode:
		return marshalVdpParam(c.Kind, c.UiSetInspectorMode)
	case VdpCommandServerSlice:
		return marshalVdpParam(c.Kind, c.ServerSlice)
	case VdpCommandServerInvoke:
		return marshalVdpParam(c.Kind, c.ServerInvoke)
	case VdpCommandLogGetEntries:
		return marshalVdpParam(c.Kind, c.LogGetEntries)
	default:
		return nil, fmt.Errorf("VdpCommand: invalid method %q", c.Kind)
	}
}

func marshalVdpParam[T any](kind VdpCommandMethod, p *T) (json.RawMessage, error) {
	if p == nil {
		return nil, fmt.Errorf("VdpCommand(%s): nil params", kind)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

func VdpCommandFromWire(method string, params json.RawMessage) (VdpCommand, *VdpError) {
	expectEmpty := func() *VdpError {
		if isEmptyOrNullJSONObject(params) {
			return nil
		}
		return VdpInvalidParams(fmt.Sprintf("%s takes no parameters", method))
	}
	optObj := func() []byte {
		if protocol.IsNullJSON(params) {
			return []byte("{}")
		}
		return params
	}
	decodeReq := func(raw []byte, dst any) *VdpError {
		if len(bytes.TrimSpace(raw)) == 0 {
			raw = []byte("null")
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return VdpInvalidParams(fmt.Sprintf("%s: %v", method, err))
		}
		return nil
	}

	switch VdpCommandMethod(method) {
	case VdpCommandTargetList,
		VdpCommandShellGetState,
		VdpCommandShellSave,
		VdpCommandShellQuit,
		VdpCommandShellGetUpdateState,
		VdpCommandPageDraw,
		VdpCommandPageGetMetrics,
		VdpCommandLogEnable,
		VdpCommandLogDisable:
		if err := expectEmpty(); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandMethod(method)}, nil
	case VdpCommandTargetAttach:
		var p VdpTargetAttachParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandTargetAttach, TargetAttach: &p}, nil
	case VdpCommandTargetDetach:
		var p VdpTargetDetachParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandTargetDetach, TargetDetach: &p}, nil
	case VdpCommandShellNavigate:
		var p VdpShellNavigateParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellNavigate, ShellNavigate: &p}, nil
	case VdpCommandShellOpenPane:
		var p VdpShellOpenPaneParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellOpenPane, ShellOpenPane: &p}, nil
	case VdpCommandShellClosePane:
		var p VdpShellClosePaneParams
		if err := decodeReq(optObj(), &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellClosePane, ShellClosePane: &p}, nil
	case VdpCommandShellResize:
		var p VdpShellResizeParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellResize, ShellResize: &p}, nil
	case VdpCommandShellSetTheme:
		var p VdpShellSetThemeParams
		if err := decodeReq(optObj(), &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellSetTheme, ShellSetTheme: &p}, nil
	case VdpCommandShellGetTerminalGrid:
		var p VdpShellGetTerminalGridParams
		if err := decodeReq(optObj(), &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellGetTerminalGrid, ShellGetTerminalGrid: &p}, nil
	case VdpCommandShellSendTerminalInput:
		var p VdpShellSendTerminalInputParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellSendTerminalInput, ShellSendTerminalInput: &p}, nil
	case VdpCommandShellRunCommand:
		var p VdpShellRunCommandParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellRunCommand, ShellRunCommand: &p}, nil
	case VdpCommandShellDispatchAction:
		var p VdpShellDispatchActionParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellDispatchAction, ShellDispatchAction: &p}, nil
	case VdpCommandShellSetDioramaClock:
		var p VdpShellSetDioramaClockParams
		if err := decodeReq(optObj(), &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellSetDioramaClock, ShellSetDioramaClock: &p}, nil
	case VdpCommandPageCaptureScreenshot:
		var p VdpCaptureScreenshotParams
		if err := decodeReq(optObj(), &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandPageCaptureScreenshot, PageCaptureScreenshot: &p}, nil
	case VdpCommandInputDispatchKey:
		var p VdpDispatchKeyParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandInputDispatchKey, InputDispatchKey: &p}, nil
	case VdpCommandInputTypeText:
		var p VdpTypeTextParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandInputTypeText, InputTypeText: &p}, nil
	case VdpCommandInputDispatchMouse:
		var p VdpDispatchMouseParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandInputDispatchMouse, InputDispatchMouse: &p}, nil
	case VdpCommandUiGetTree:
		var p VdpUiGetTreeParams
		if err := decodeReq(optObj(), &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandUiGetTree, UiGetTree: &p}, nil
	case VdpCommandUiDumpLayout:
		var p VdpUiDumpLayoutParams
		if err := decodeReq(optObj(), &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandUiDumpLayout, UiDumpLayout: &p}, nil
	case VdpCommandUiQuery:
		var p VdpUiQueryParams
		if err := decodeReq(optObj(), &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandUiQuery, UiQuery: &p}, nil
	case VdpCommandUiPress:
		var p VdpUiPressParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandUiPress, UiPress: &p}, nil
	case VdpCommandUiWaitFor:
		var p VdpUiWaitForParams
		if err := decodeReq(optObj(), &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandUiWaitFor, UiWaitFor: &p}, nil
	case VdpCommandUiInspectAt:
		var p VdpUiInspectAtParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandUiInspectAt, UiInspectAt: &p}, nil
	case VdpCommandUiHighlight:
		var p VdpUiHighlightParams
		if err := decodeReq(optObj(), &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandUiHighlight, UiHighlight: &p}, nil
	case VdpCommandUiSetInspectorMode:
		var p VdpUiInspectorModeParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandUiSetInspectorMode, UiSetInspectorMode: &p}, nil
	case VdpCommandServerSlice:
		var p VdpServerSliceParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandServerSlice, ServerSlice: &p}, nil
	case VdpCommandServerInvoke:
		var p VdpServerInvokeParams
		if err := decodeReq(params, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandServerInvoke, ServerInvoke: &p}, nil
	case VdpCommandLogGetEntries:
		var p VdpLogGetEntriesParams
		if err := decodeReq(optObj(), &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandLogGetEntries, LogGetEntries: &p}, nil
	default:
		return VdpCommand{}, VdpMethodNotFound(method)
	}
}

// ---------------------------------------------------------------------------
// Typed VdpNotification enum (host-pushed events)
// ---------------------------------------------------------------------------

type VdpLogLevel string

const (
	VdpLogLevelTrace VdpLogLevel = "trace"
	VdpLogLevelDebug VdpLogLevel = "debug"
	VdpLogLevelInfo  VdpLogLevel = "info"
	VdpLogLevelWarn  VdpLogLevel = "warn"
	VdpLogLevelError VdpLogLevel = "error"
)

var AllVdpLogLevels = []VdpLogLevel{
	VdpLogLevelTrace,
	VdpLogLevelDebug,
	VdpLogLevelInfo,
	VdpLogLevelWarn,
	VdpLogLevelError,
}

func ParseVdpLogLevel(s string) (VdpLogLevel, bool) {
	switch VdpLogLevel(s) {
	case VdpLogLevelTrace, VdpLogLevelDebug, VdpLogLevelInfo, VdpLogLevelWarn, VdpLogLevelError:
		return VdpLogLevel(s), true
	default:
		return "", false
	}
}

func (l *VdpLogLevel) UnmarshalJSON(data []byte) error {
	return protocol.UnmarshalWireEnum(data, "VdpLogLevel", ParseVdpLogLevel, l)
}

// VdpLogLevelFromConsoleLevel maps JS console levels onto VdpLogLevel.
func VdpLogLevelFromConsoleLevel(raw string) VdpLogLevel {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "trace":
		return VdpLogLevelTrace
	case "debug":
		return VdpLogLevelDebug
	case "warn", "warning":
		return VdpLogLevelWarn
	case "error", "err":
		return VdpLogLevelError
	default:
		return VdpLogLevelInfo
	}
}

type VdpTargetEvent struct {
	Target VdpTarget `json:"target"`
}

type VdpTargetDestroyedEvent struct {
	TargetId string `json:"targetId"`
}

type VdpLogEntry struct {
	Level     VdpLogLevel      `json:"level"`
	Source    string           `json:"source"`
	Message   string           `json:"message"`
	Timestamp int64            `json:"timestamp"`
	Fields    *json.RawMessage `json:"fields,omitempty"`
}

type VdpPageFrameEvent struct {
	FrameMs   float64  `json:"frameMs"`
	Timestamp int64    `json:"timestamp"`
	Width     *float32 `json:"width,omitempty"`
	Height    *float32 `json:"height,omitempty"`
}

type VdpUiConsoleEvent struct {
	View      string      `json:"view"`
	Level     VdpLogLevel `json:"level"`
	Message   string      `json:"message"`
	Timestamp int64       `json:"timestamp"`
}

type VdpServerEventPayload struct {
	Topic     string          `json:"topic"`
	Payload   json.RawMessage `json:"payload"`
	Timestamp int64           `json:"timestamp"`
}

func (p VdpServerEventPayload) MarshalJSON() ([]byte, error) {
	payload := p.Payload
	if len(bytes.TrimSpace(payload)) == 0 {
		payload = json.RawMessage("null")
	}
	return json.Marshal(struct {
		Topic     string          `json:"topic"`
		Payload   json.RawMessage `json:"payload"`
		Timestamp int64           `json:"timestamp"`
	}{Topic: p.Topic, Payload: payload, Timestamp: p.Timestamp})
}

// VdpNotificationMethod discriminates VdpNotification.
type VdpNotificationMethod string

const (
	VdpNotificationTargetCreated   VdpNotificationMethod = "Target.created"
	VdpNotificationTargetDestroyed VdpNotificationMethod = "Target.destroyed"
	VdpNotificationLogEntry        VdpNotificationMethod = "Log.entry"
	VdpNotificationPageFrame       VdpNotificationMethod = "Page.frame"
	VdpNotificationUiConsole       VdpNotificationMethod = "UI.console"
	VdpNotificationServerEvent     VdpNotificationMethod = "Server.event"
)

var VdpNotificationMethodNames = []string{
	string(VdpNotificationTargetCreated),
	string(VdpNotificationTargetDestroyed),
	string(VdpNotificationLogEntry),
	string(VdpNotificationPageFrame),
	string(VdpNotificationUiConsole),
	string(VdpNotificationServerEvent),
}

// VdpNotification represents every unsolicited notification pushed by a VDP host over WebSocket.
type VdpNotification struct {
	Kind            VdpNotificationMethod
	TargetCreated   *VdpTargetEvent
	TargetDestroyed *VdpTargetDestroyedEvent
	LogEntry        *VdpLogEntry
	PageFrame       *VdpPageFrameEvent
	UiConsole       *VdpUiConsoleEvent
	ServerEvent     *VdpServerEventPayload
}

func (n VdpNotification) Method() string { return string(n.Kind) }

func (n VdpNotification) ToParams() (json.RawMessage, error) {
	switch n.Kind {
	case VdpNotificationTargetCreated:
		return marshalVdpNotif(n.Kind, n.TargetCreated)
	case VdpNotificationTargetDestroyed:
		return marshalVdpNotif(n.Kind, n.TargetDestroyed)
	case VdpNotificationLogEntry:
		return marshalVdpNotif(n.Kind, n.LogEntry)
	case VdpNotificationPageFrame:
		return marshalVdpNotif(n.Kind, n.PageFrame)
	case VdpNotificationUiConsole:
		return marshalVdpNotif(n.Kind, n.UiConsole)
	case VdpNotificationServerEvent:
		return marshalVdpNotif(n.Kind, n.ServerEvent)
	default:
		return nil, fmt.Errorf("VdpNotification: invalid method %q", n.Kind)
	}
}

func marshalVdpNotif[T any](kind VdpNotificationMethod, p *T) (json.RawMessage, error) {
	if p == nil {
		return nil, fmt.Errorf("VdpNotification(%s): nil payload", kind)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

func VdpNotificationFromWire(method string, params json.RawMessage) (VdpNotification, *VdpError) {
	decodeReq := func(dst any) *VdpError {
		raw := params
		if len(bytes.TrimSpace(raw)) == 0 {
			raw = json.RawMessage("null")
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return VdpInvalidParams(fmt.Sprintf("%s: %v", method, err))
		}
		return nil
	}
	switch VdpNotificationMethod(method) {
	case VdpNotificationTargetCreated:
		var p VdpTargetEvent
		if err := decodeReq(&p); err != nil {
			return VdpNotification{}, err
		}
		return VdpNotification{Kind: VdpNotificationTargetCreated, TargetCreated: &p}, nil
	case VdpNotificationTargetDestroyed:
		var p VdpTargetDestroyedEvent
		if err := decodeReq(&p); err != nil {
			return VdpNotification{}, err
		}
		return VdpNotification{Kind: VdpNotificationTargetDestroyed, TargetDestroyed: &p}, nil
	case VdpNotificationLogEntry:
		var p VdpLogEntry
		if err := decodeReq(&p); err != nil {
			return VdpNotification{}, err
		}
		return VdpNotification{Kind: VdpNotificationLogEntry, LogEntry: &p}, nil
	case VdpNotificationPageFrame:
		var p VdpPageFrameEvent
		if err := decodeReq(&p); err != nil {
			return VdpNotification{}, err
		}
		return VdpNotification{Kind: VdpNotificationPageFrame, PageFrame: &p}, nil
	case VdpNotificationUiConsole:
		var p VdpUiConsoleEvent
		if err := decodeReq(&p); err != nil {
			return VdpNotification{}, err
		}
		return VdpNotification{Kind: VdpNotificationUiConsole, UiConsole: &p}, nil
	case VdpNotificationServerEvent:
		var p VdpServerEventPayload
		if err := decodeReq(&p); err != nil {
			return VdpNotification{}, err
		}
		return VdpNotification{Kind: VdpNotificationServerEvent, ServerEvent: &p}, nil
	default:
		return VdpNotification{}, VdpMethodNotFound(method)
	}
}

// VdpViewCommitSample is one route-switch view-commit sample emitted by vdpProbe.ts.
type VdpViewCommitSample struct {
	Seq          uint64   `json:"seq"`
	Route        string   `json:"route"`
	FromRoute    string   `json:"fromRoute"`
	At           int64    `json:"at"`
	ViewCommitMs float64  `json:"viewCommitMs"`
	FirstFrameMs *float64 `json:"firstFrameMs,omitempty"`
}

// VdpLongTaskSample is one main-thread long-task (>50ms) sample emitted by vdpProbe.ts.
type VdpLongTaskSample struct {
	Seq        uint64  `json:"seq"`
	Route      string  `json:"route"`
	At         int64   `json:"at"`
	DurationMs float64 `json:"durationMs"`
}

// VdpPerfReport is a typed perf snapshot carried on UI.getTree probe responses from vdpProbe.ts.
type VdpPerfReport struct {
	Seq                 uint64                `json:"seq"`
	HeartbeatMs         uint64                `json:"heartbeatMs"`
	LongTaskThresholdMs uint64                `json:"longTaskThresholdMs"`
	ViewCommits         []VdpViewCommitSample `json:"viewCommits"`
	LongTasks           []VdpLongTaskSample   `json:"longTasks"`
}

func (r VdpPerfReport) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Seq                 uint64                `json:"seq"`
		HeartbeatMs         uint64                `json:"heartbeatMs"`
		LongTaskThresholdMs uint64                `json:"longTaskThresholdMs"`
		ViewCommits         []VdpViewCommitSample `json:"viewCommits"`
		LongTasks           []VdpLongTaskSample   `json:"longTasks"`
	}{
		Seq:                 r.Seq,
		HeartbeatMs:         r.HeartbeatMs,
		LongTaskThresholdMs: r.LongTaskThresholdMs,
		ViewCommits:         protocol.NonNilSlice(r.ViewCommits),
		LongTasks:           protocol.NonNilSlice(r.LongTasks),
	})
}

// VdpCallResult is a transparent raw JSON value returned by host.vdpCall.
type VdpCallResult json.RawMessage

func (r VdpCallResult) MarshalJSON() ([]byte, error) {
	if len(bytes.TrimSpace(r)) == 0 {
		return []byte("null"), nil
	}
	return r, nil
}

func (r *VdpCallResult) UnmarshalJSON(data []byte) error {
	*r = append(VdpCallResult(nil), data...)
	return nil
}

// VdpUiCallMethod discriminates VdpUiCall.
type VdpUiCallMethod string

const (
	VdpUiCallMethodGetTree    VdpUiCallMethod = "UI.getTree"
	VdpUiCallMethodDumpLayout VdpUiCallMethod = "UI.dumpLayout"
	VdpUiCallMethodQuery      VdpUiCallMethod = "UI.query"
	VdpUiCallMethodPress      VdpUiCallMethod = "UI.press"
	VdpUiCallMethodWaitFor    VdpUiCallMethod = "UI.waitFor"
)

// VdpUiCall is a UI query the desktop VDP bus asks a page's probe to answer, tagged by method + params.
type VdpUiCall struct {
	Kind       VdpUiCallMethod
	GetTree    *VdpUiGetTreeParams
	DumpLayout *VdpUiDumpLayoutParams
	Query      *VdpUiQueryParams
	Press      *VdpUiPressParams
	WaitFor    *VdpUiWaitForParams
}

func (c VdpUiCall) Method() string { return string(c.Kind) }

func (c VdpUiCall) MarshalJSON() ([]byte, error) {
	switch c.Kind {
	case VdpUiCallMethodGetTree:
		if c.GetTree == nil {
			return nil, fmt.Errorf("VdpUiCall(UI.getTree): nil params")
		}
		return json.Marshal(struct {
			Method VdpUiCallMethod    `json:"method"`
			Params VdpUiGetTreeParams `json:"params"`
		}{Method: c.Kind, Params: *c.GetTree})
	case VdpUiCallMethodDumpLayout:
		if c.DumpLayout == nil {
			return nil, fmt.Errorf("VdpUiCall(UI.dumpLayout): nil params")
		}
		return json.Marshal(struct {
			Method VdpUiCallMethod       `json:"method"`
			Params VdpUiDumpLayoutParams `json:"params"`
		}{Method: c.Kind, Params: *c.DumpLayout})
	case VdpUiCallMethodQuery:
		if c.Query == nil {
			return nil, fmt.Errorf("VdpUiCall(UI.query): nil params")
		}
		return json.Marshal(struct {
			Method VdpUiCallMethod  `json:"method"`
			Params VdpUiQueryParams `json:"params"`
		}{Method: c.Kind, Params: *c.Query})
	case VdpUiCallMethodPress:
		if c.Press == nil {
			return nil, fmt.Errorf("VdpUiCall(UI.press): nil params")
		}
		return json.Marshal(struct {
			Method VdpUiCallMethod  `json:"method"`
			Params VdpUiPressParams `json:"params"`
		}{Method: c.Kind, Params: *c.Press})
	case VdpUiCallMethodWaitFor:
		if c.WaitFor == nil {
			return nil, fmt.Errorf("VdpUiCall(UI.waitFor): nil params")
		}
		return json.Marshal(struct {
			Method VdpUiCallMethod    `json:"method"`
			Params VdpUiWaitForParams `json:"params"`
		}{Method: c.Kind, Params: *c.WaitFor})
	default:
		return nil, fmt.Errorf("VdpUiCall: invalid method %q", c.Kind)
	}
}

func (c *VdpUiCall) UnmarshalJSON(data []byte) error {
	var env struct {
		Method VdpUiCallMethod `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return err
	}
	switch env.Method {
	case VdpUiCallMethodGetTree:
		var p VdpUiGetTreeParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return err
		}
		*c = VdpUiCall{Kind: env.Method, GetTree: &p}
		return nil
	case VdpUiCallMethodDumpLayout:
		var p VdpUiDumpLayoutParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return err
		}
		*c = VdpUiCall{Kind: env.Method, DumpLayout: &p}
		return nil
	case VdpUiCallMethodQuery:
		var p VdpUiQueryParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return err
		}
		*c = VdpUiCall{Kind: env.Method, Query: &p}
		return nil
	case VdpUiCallMethodPress:
		var p VdpUiPressParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return err
		}
		*c = VdpUiCall{Kind: env.Method, Press: &p}
		return nil
	case VdpUiCallMethodWaitFor:
		var p VdpUiWaitForParams
		if err := json.Unmarshal(env.Params, &p); err != nil {
			return err
		}
		*c = VdpUiCall{Kind: env.Method, WaitFor: &p}
		return nil
	default:
		return fmt.Errorf("VdpUiCall: invalid method %q", env.Method)
	}
}

// VdpUiRequest is the vdp_ui_req event: reqId flattened with VdpUiCall (method + params).
type VdpUiRequest struct {
	ReqId string    `json:"reqId"`
	Call  VdpUiCall `json:"-"`
}

func (r VdpUiRequest) MarshalJSON() ([]byte, error) {
	callBytes, err := json.Marshal(r.Call)
	if err != nil {
		return nil, err
	}
	prefixBytes, err := json.Marshal(struct {
		ReqId string `json:"reqId"`
	}{ReqId: r.ReqId})
	if err != nil {
		return nil, err
	}
	return mergeJSONObjects(prefixBytes, callBytes)
}

func (r *VdpUiRequest) UnmarshalJSON(data []byte) error {
	var head struct {
		ReqId string `json:"reqId"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return err
	}
	var call VdpUiCall
	if err := json.Unmarshal(data, &call); err != nil {
		return err
	}
	r.ReqId = head.ReqId
	r.Call = call
	return nil
}

// VdpUiConfig is the vdp_ui_config event: whether the page forwards its console to the VDP log.
type VdpUiConfig struct {
	LogEnabled bool `json:"logEnabled"`
}

// VdpUiProbeResponse is the UI probe response envelope posted from vdpProbe.ts to the desktop VDP bus.
type VdpUiProbeResponse struct {
	ReqId  string           `json:"reqId"`
	Result *json.RawMessage `json:"result"`
	Error  *VdpUiProbeError `json:"error"`
}

// VdpUiProbeStructuredError is the structured error variant of VdpUiProbeError.
type VdpUiProbeStructuredError struct {
	Code    *int64  `json:"code"`
	Message *string `json:"message"`
}

// VdpUiProbeError is an untagged error payload carried on VdpUiProbeResponse: either a string message or a structured object.
type VdpUiProbeError struct {
	Message    *string
	Structured *VdpUiProbeStructuredError
}

func (e VdpUiProbeError) MarshalJSON() ([]byte, error) {
	switch {
	case e.Message != nil && e.Structured != nil:
		return nil, fmt.Errorf("VdpUiProbeError: both Message and Structured are set")
	case e.Message != nil:
		return json.Marshal(*e.Message)
	case e.Structured != nil:
		return json.Marshal(e.Structured)
	default:
		return nil, fmt.Errorf("VdpUiProbeError: neither Message nor Structured is set")
	}
}

func (e *VdpUiProbeError) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && trimmed[0] == '"' {
		var msg string
		if err := json.Unmarshal(trimmed, &msg); err != nil {
			return err
		}
		*e = VdpUiProbeError{Message: &msg}
		return nil
	}
	var s VdpUiProbeStructuredError
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return err
	}
	*e = VdpUiProbeError{Structured: &s}
	return nil
}

// VdpShellStateSummary carries summary fields extracted from a Shell.getState VDP response by DevTools.
// Note: intentionally snake_case (`theme_dark`) matching Rust VdpShellStateSummary without rename_all.
type VdpShellStateSummary struct {
	Route     *string `json:"route,omitempty"`
	ThemeDark *bool   `json:"theme_dark,omitempty"`
}

// VdpLogEventParams carries event parameter fields shared across Log.entry, UI.console, and Page.frame buffered VDP events.
type VdpLogEventParams struct {
	Level     *string  `json:"level,omitempty"`
	Source    *string  `json:"source,omitempty"`
	View      *string  `json:"view,omitempty"`
	Message   *string  `json:"message,omitempty"`
	FrameMs   *float64 `json:"frameMs,omitempty"`
	Timestamp *int64   `json:"timestamp,omitempty"`
}

// ---------------------------------------------------------------------------
// Internal JSON helpers (shared across package protocol)
// ---------------------------------------------------------------------------

func unmarshalStrictObject(data []byte, dst any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("unexpected trailing JSON data")
	}
	return nil
}

func isEmptyOrNullJSONObject(raw []byte) bool {
	if protocol.IsNullJSON(raw) {
		return true
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return false
	}
	tok, err = dec.Token()
	if err != nil || tok != json.Delim('}') {
		return false
	}
	_, err = dec.Token()
	return err == io.EOF
}

func mergeJSONObjects(a, b []byte) ([]byte, error) {
	at := bytes.TrimSpace(a)
	bt := bytes.TrimSpace(b)
	if len(at) < 2 || at[0] != '{' || at[len(at)-1] != '}' {
		return nil, fmt.Errorf("mergeJSONObjects: left value is not a JSON object")
	}
	if len(bt) < 2 || bt[0] != '{' || bt[len(bt)-1] != '}' {
		return nil, fmt.Errorf("mergeJSONObjects: right value is not a JSON object")
	}
	aInner := bytes.TrimSpace(at[1 : len(at)-1])
	bInner := bytes.TrimSpace(bt[1 : len(bt)-1])
	if len(aInner) == 0 {
		return bt, nil
	}
	if len(bInner) == 0 {
		return at, nil
	}
	out := make([]byte, 0, len(aInner)+len(bInner)+3)
	out = append(out, '{')
	out = append(out, aInner...)
	out = append(out, ',')
	out = append(out, bInner...)
	out = append(out, '}')
	return out, nil
}

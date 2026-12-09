package vdp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// VdpProtocolVersion is the current VDP wire protocol version written to
// $VIBEVALLEY_HOME/debug.json and GET /json/version.
const VdpProtocolVersion = "1"

// VdpEndpointInfo is the loopback discovery record written to $VIBEVALLEY_HOME/debug.json.
// UI automation (windows, tree, act, input, menu, capture, idle) is delegated to
// github.com/egoist/mygo/plugins/automation via AutomationSocket (MYGO_AUTOMATION);
// VDP serves only VibeValley's domain state, PTY, metrics, and bridge-slice gate over HTTP.
type VdpEndpointInfo struct {
	ProtocolVersion  string `json:"protocolVersion"`
	Pid              uint32 `json:"pid"`
	Channel          string `json:"channel"`
	AppVersion       string `json:"appVersion"`
	Home             string `json:"home"`
	Port             uint16 `json:"port"`
	HttpUrl          string `json:"httpUrl"`
	AutomationSocket string `json:"automationSocket,omitempty"`
	Token            string `json:"token"`
	StartedAt        int64  `json:"startedAt"`
}

// VersionInfo returns the safe HTTP /json/version projection that excludes Token.
func (info VdpEndpointInfo) VersionInfo() VdpVersionInfo {
	return VdpVersionInfo{
		ProtocolVersion:  info.ProtocolVersion,
		Pid:              info.Pid,
		Channel:          info.Channel,
		AppVersion:       info.AppVersion,
		Home:             info.Home,
		Port:             info.Port,
		HttpUrl:          info.HttpUrl,
		AutomationSocket: info.AutomationSocket,
		StartedAt:        info.StartedAt,
	}
}

func (info VdpEndpointInfo) String() string {
	return fmt.Sprintf(
		"VdpEndpointInfo{protocolVersion:%q pid:%d channel:%q appVersion:%q home:%q port:%d httpUrl:%q automationSocket:%q token:<redacted> startedAt:%d}",
		info.ProtocolVersion, info.Pid, info.Channel, info.AppVersion, info.Home, info.Port, info.HttpUrl, info.AutomationSocket, info.StartedAt,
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
		slog.String("automationSocket", info.AutomationSocket),
		slog.String("token", "<redacted>"),
		slog.Int64("startedAt", info.StartedAt),
	)
}

// VdpVersionInfo is public metadata returned by GET /json/version; excludes token by type.
type VdpVersionInfo struct {
	ProtocolVersion  string `json:"protocolVersion"`
	Pid              uint32 `json:"pid"`
	Channel          string `json:"channel"`
	AppVersion       string `json:"appVersion"`
	Home             string `json:"home"`
	Port             uint16 `json:"port"`
	HttpUrl          string `json:"httpUrl"`
	AutomationSocket string `json:"automationSocket,omitempty"`
	StartedAt        int64  `json:"startedAt"`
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
	ID     uint64          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

func (r VdpRequest) MarshalJSON() ([]byte, error) {
	var params *json.RawMessage
	if !protocol.IsNullJSON(r.Params) {
		p := r.Params
		params = &p
	}
	return json.Marshal(struct {
		ID     uint64           `json:"id"`
		Method string           `json:"method"`
		Params *json.RawMessage `json:"params,omitempty"`
	}{
		ID:     r.ID,
		Method: r.Method,
		Params: params,
	})
}

func NewVdpRequest(id uint64, method string, params json.RawMessage) VdpRequest {
	return VdpRequest{ID: id, Method: method, Params: params}
}

func VdpRequestFromCommand(id uint64, cmd VdpCommand) (VdpRequest, error) {
	params, err := cmd.ToParams()
	if err != nil {
		return VdpRequest{}, err
	}
	return VdpRequest{
		ID:     id,
		Method: cmd.Method(),
		Params: params,
	}, nil
}

func (r VdpRequest) DecodeCommand() (VdpCommand, *VdpError) {
	return VdpCommandFromWire(r.Method, r.Params)
}

// VdpResponse is a host-to-client JSON-RPC 2.0 response frame.
type VdpResponse struct {
	ID     uint64           `json:"id"`
	Result *json.RawMessage `json:"result,omitempty"`
	Error  *VdpError        `json:"error,omitempty"`
}

func VdpResponseOK(id uint64, result json.RawMessage) VdpResponse {
	cp := append(json.RawMessage(nil), result...)
	return VdpResponse{ID: id, Result: &cp}
}

func VdpResponseErr(id uint64, err VdpError) VdpResponse {
	return VdpResponse{ID: id, Error: &err}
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

// ---------------------------------------------------------------------------
// Converged domain command parameters
// ---------------------------------------------------------------------------

type VdpAckResult struct {
	Ok bool `json:"ok"`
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

type VdpShellSetThemeParams struct {
	Dark *bool `json:"dark,omitempty"`
}

func (p *VdpShellSetThemeParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Dark *bool `json:"dark"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	p.Dark = raw.Dark
	return nil
}

type VdpShellGetTerminalGridParams struct {
	TerminalId *string `json:"terminalId,omitempty"`
}

func (p *VdpShellGetTerminalGridParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		TerminalId *string `json:"terminalId"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	p.TerminalId = raw.TerminalId
	return nil
}

type VdpShellSendTerminalInputParams struct {
	Text  string `json:"text"`
	Enter *bool  `json:"enter,omitempty"`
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

type VdpShellSetDioramaClockParams struct {
	Seconds *float64 `json:"seconds,omitempty"`
}

func (p *VdpShellSetDioramaClockParams) UnmarshalJSON(data []byte) error {
	var raw struct {
		Seconds *float64 `json:"seconds"`
	}
	if err := unmarshalStrictObject(data, &raw); err != nil {
		return err
	}
	p.Seconds = raw.Seconds
	return nil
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

// ---------------------------------------------------------------------------
// Typed VdpCommand enum (decoded once at the boundary)
// ---------------------------------------------------------------------------

// VdpCommandMethod discriminates VdpCommand.
type VdpCommandMethod string

const (
	VdpCommandShellGetState          VdpCommandMethod = "Shell.getState"
	VdpCommandShellNavigate          VdpCommandMethod = "Shell.navigate"
	VdpCommandShellSetTheme          VdpCommandMethod = "Shell.setTheme"
	VdpCommandShellGetTerminalGrid   VdpCommandMethod = "Shell.getTerminalGrid"
	VdpCommandShellSendTerminalInput VdpCommandMethod = "Shell.sendTerminalInput"
	VdpCommandShellGetUpdateState    VdpCommandMethod = "Shell.getUpdateState"
	VdpCommandShellSetDioramaClock   VdpCommandMethod = "Shell.setDioramaClock"
	VdpCommandShellQuit              VdpCommandMethod = "Shell.quit"
	VdpCommandPageGetMetrics         VdpCommandMethod = "Page.getMetrics"
	VdpCommandServerSlice            VdpCommandMethod = "Server.slice"
	VdpCommandServerInvoke           VdpCommandMethod = "Server.invoke"
)

// VdpCommandMethodNames lists all 11 converged VDP domain command method names.
var VdpCommandMethodNames = []string{
	string(VdpCommandShellGetState),
	string(VdpCommandShellNavigate),
	string(VdpCommandShellSetTheme),
	string(VdpCommandShellGetTerminalGrid),
	string(VdpCommandShellSendTerminalInput),
	string(VdpCommandShellGetUpdateState),
	string(VdpCommandShellSetDioramaClock),
	string(VdpCommandShellQuit),
	string(VdpCommandPageGetMetrics),
	string(VdpCommandServerSlice),
	string(VdpCommandServerInvoke),
}

// VdpCommand is the strongly-typed sum of all converged VDP domain commands.
type VdpCommand struct {
	Kind                   VdpCommandMethod
	ShellNavigate          *VdpShellNavigateParams
	ShellSetTheme          *VdpShellSetThemeParams
	ShellGetTerminalGrid   *VdpShellGetTerminalGridParams
	ShellSendTerminalInput *VdpShellSendTerminalInputParams
	ShellSetDioramaClock   *VdpShellSetDioramaClockParams
	ServerSlice            *VdpServerSliceParams
	ServerInvoke           *VdpServerInvokeParams
}

func (c VdpCommand) Method() string { return string(c.Kind) }

func (c VdpCommand) ToParams() (json.RawMessage, error) {
	switch c.Kind {
	case VdpCommandShellGetState,
		VdpCommandShellGetUpdateState,
		VdpCommandShellQuit,
		VdpCommandPageGetMetrics:
		return json.RawMessage(`{}`), nil
	case VdpCommandShellNavigate:
		return marshalVdpPayload(c.Kind, c.ShellNavigate)
	case VdpCommandShellSetTheme:
		return marshalVdpOptionalPayload(c.ShellSetTheme)
	case VdpCommandShellGetTerminalGrid:
		return marshalVdpOptionalPayload(c.ShellGetTerminalGrid)
	case VdpCommandShellSendTerminalInput:
		return marshalVdpPayload(c.Kind, c.ShellSendTerminalInput)
	case VdpCommandShellSetDioramaClock:
		return marshalVdpOptionalPayload(c.ShellSetDioramaClock)
	case VdpCommandServerSlice:
		return marshalVdpPayload(c.Kind, c.ServerSlice)
	case VdpCommandServerInvoke:
		return marshalVdpPayload(c.Kind, c.ServerInvoke)
	default:
		return nil, fmt.Errorf("VdpCommand: invalid method %q", c.Kind)
	}
}

func marshalVdpPayload[T any](kind VdpCommandMethod, p *T) (json.RawMessage, error) {
	if p == nil {
		return nil, fmt.Errorf("VdpCommand(%s): nil payload", kind)
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

func marshalVdpOptionalPayload[T any](p *T) (json.RawMessage, error) {
	if p == nil {
		return json.RawMessage(`{}`), nil
	}
	b, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

// VdpCommandFromWire decodes a raw method + params JSON into a typed VdpCommand.
func VdpCommandFromWire(method string, params json.RawMessage) (VdpCommand, *VdpError) {
	raw := params
	if protocol.IsNullJSON(raw) {
		raw = json.RawMessage(`{}`)
	}
	switch VdpCommandMethod(method) {
	case VdpCommandShellGetState:
		return VdpCommand{Kind: VdpCommandShellGetState}, nil
	case VdpCommandShellNavigate:
		var p VdpShellNavigateParams
		if err := decodeVdpParams(method, raw, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellNavigate, ShellNavigate: &p}, nil
	case VdpCommandShellSetTheme:
		var p VdpShellSetThemeParams
		if err := decodeVdpParams(method, raw, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellSetTheme, ShellSetTheme: &p}, nil
	case VdpCommandShellGetTerminalGrid:
		var p VdpShellGetTerminalGridParams
		if err := decodeVdpParams(method, raw, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellGetTerminalGrid, ShellGetTerminalGrid: &p}, nil
	case VdpCommandShellSendTerminalInput:
		var p VdpShellSendTerminalInputParams
		if err := decodeVdpParams(method, raw, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellSendTerminalInput, ShellSendTerminalInput: &p}, nil
	case VdpCommandShellGetUpdateState:
		return VdpCommand{Kind: VdpCommandShellGetUpdateState}, nil
	case VdpCommandShellSetDioramaClock:
		var p VdpShellSetDioramaClockParams
		if err := decodeVdpParams(method, raw, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandShellSetDioramaClock, ShellSetDioramaClock: &p}, nil
	case VdpCommandShellQuit:
		return VdpCommand{Kind: VdpCommandShellQuit}, nil
	case VdpCommandPageGetMetrics:
		return VdpCommand{Kind: VdpCommandPageGetMetrics}, nil
	case VdpCommandServerSlice:
		var p VdpServerSliceParams
		if err := decodeVdpParams(method, raw, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandServerSlice, ServerSlice: &p}, nil
	case VdpCommandServerInvoke:
		var p VdpServerInvokeParams
		if err := decodeVdpParams(method, raw, &p); err != nil {
			return VdpCommand{}, err
		}
		return VdpCommand{Kind: VdpCommandServerInvoke, ServerInvoke: &p}, nil
	default:
		return VdpCommand{}, VdpMethodNotFound(method)
	}
}

func decodeVdpParams(method string, raw json.RawMessage, dst any) *VdpError {
	if err := json.Unmarshal(raw, dst); err != nil {
		return VdpInvalidParams(fmt.Sprintf("%s: %v", method, err))
	}
	return nil
}

func unmarshalStrictObject(data []byte, dst any) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return fmt.Errorf("expected JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("unexpected trailing JSON data")
	}
	return nil
}

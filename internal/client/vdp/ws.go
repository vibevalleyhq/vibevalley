package vdp

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"sync"

	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
	kitnet "vibevalley.dev/vibevalley/kit/net"
)

// isAuthorized performs constant-time validation of either Authorization: Bearer <token> or ?token=<token>.
func (g *Gate) isAuthorized(r *http.Request) bool {
	expected := []byte(g.token.Expose())
	if len(expected) == 0 {
		return false
	}
	if auth := r.Header.Get("Authorization"); auth != "" {
		if tok, ok := strings.CutPrefix(auth, "Bearer "); ok {
			if subtle.ConstantTimeCompare([]byte(strings.TrimSpace(tok)), expected) == 1 {
				return true
			}
		}
	}
	if qTok := strings.TrimSpace(r.URL.Query().Get("token")); qTok != "" {
		if subtle.ConstantTimeCompare([]byte(qTok), expected) == 1 {
			return true
		}
	}
	return false
}

func writeUnauthorizedJSON(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_ = json.NewEncoder(w).Encode(struct {
		Error *vdpproto.VdpError `json:"error"`
	}{
		Error: vdpproto.VdpUnauthorized("unauthorized: valid VDP bearer or query token required"),
	})
}

// handleVersion serves GET /json/version returning VdpVersionInfo matching apps/mac/src/debug/vdp.rs.
func (g *Gate) handleVersion(w http.ResponseWriter, r *http.Request) {
	if !g.isAuthorized(r) {
		writeUnauthorizedJSON(w)
		return
	}
	g.mu.RLock()
	info := g.endpointInfo
	g.mu.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(vdpproto.VdpVersionInfo{
		ProtocolVersion: info.ProtocolVersion,
		Pid:             info.Pid,
		Channel:         info.Channel,
		AppVersion:      info.AppVersion,
		Home:            info.Home,
		Port:            info.Port,
		HttpUrl:         info.HttpUrl,
		WsUrl:           info.WsUrl,
		StartedAt:       info.StartedAt,
	})
}

// handleTargetListHTTP serves GET /json/list returning []VdpTarget matching apps/mac/src/debug/vdp.rs.
func (g *Gate) handleTargetListHTTP(w http.ResponseWriter, r *http.Request) {
	if !g.isAuthorized(r) {
		writeUnauthorizedJSON(w)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(g.listTargets())
}

func (g *Gate) listTargets() []vdpproto.VdpTarget {
	g.mu.RLock()
	attached := g.attached["main"]
	httpURL := g.endpointInfo.HttpUrl
	g.mu.RUnlock()

	var urlPtr *string
	if httpURL != "" {
		u := httpURL + "/devtools"
		urlPtr = &u
	}
	return []vdpproto.VdpTarget{
		{
			ID:       "main",
			Kind:     vdpproto.VdpTargetKindShell,
			Title:    "VibeValley",
			Url:      urlPtr,
			Attached: attached,
		},
	}
}

type wsRPCRequest struct {
	JSONRPC   string          `json:"jsonrpc,omitempty"`
	ID        json.RawMessage `json:"id"`
	Method    string          `json:"method"`
	Params    json.RawMessage `json:"params,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
}

type wsRPCResponse struct {
	JSONRPC   string             `json:"jsonrpc"`
	ID        json.RawMessage    `json:"id"`
	Result    json.RawMessage    `json:"result,omitempty"`
	Error     *vdpproto.VdpError `json:"error,omitempty"`
	SessionID string             `json:"sessionId,omitempty"`
}

func classifyVDPErrorCode(msg string) int32 {
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "unknown vdp method") || strings.Contains(low, "not supported"):
		return vdpproto.VdpErrMethodNotFound
	case strings.Contains(low, "timed out"):
		return vdpproto.VdpErrTimeout
	case strings.Contains(low, "invalid ") || strings.Contains(low, "unknown key") || strings.Contains(low, "unknown server.slice"):
		return vdpproto.VdpErrInvalidParams
	default:
		return vdpproto.VdpErrUnavailable
	}
}

// handleWS upgrades GET /devtools and GET /vdp to an RFC 6455 WebSocket serving JSON-RPC 2.0 frames.
func (g *Gate) handleWS(w http.ResponseWriter, r *http.Request) {
	if !g.isAuthorized(r) {
		writeUnauthorizedJSON(w)
		return
	}
	conn, err := kitnet.AcceptWS(w, r, &kitnet.WSAcceptOptions{
		InsecureSkipVerify: true,
		ReadLimit:          16 << 20,
	})
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNormal("closed") }()

	g.serveWSConn(r.Context(), conn)
}

func (g *Gate) serveWSConn(ctx context.Context, conn *kitnet.WSConn) {
	var writeMu sync.Mutex
	writeResp := func(resp wsRPCResponse) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.WriteJSON(ctx, resp)
	}

	for {
		msgType, payload, err := conn.Read(ctx)
		if err != nil {
			return
		}
		if msgType != kitnet.WSMessageText && msgType != kitnet.WSMessageBinary {
			continue
		}
		trimmed := bytes.TrimSpace(payload)
		if len(trimmed) == 0 {
			continue
		}

		var req wsRPCRequest
		if err := json.Unmarshal(trimmed, &req); err != nil {
			_ = writeResp(wsRPCResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("0"),
				Error:   vdpproto.NewVdpError(vdpproto.VdpErrParseError, "invalid VDP JSON-RPC request: "+err.Error()),
			})
			continue
		}
		idRaw := bytes.TrimSpace(req.ID)
		if len(idRaw) == 0 {
			idRaw = json.RawMessage("0")
		}
		if strings.TrimSpace(req.Method) == "" {
			_ = writeResp(wsRPCResponse{
				JSONRPC:   "2.0",
				ID:        idRaw,
				Error:     vdpproto.NewVdpError(vdpproto.VdpErrInvalidRequest, "missing required JSON-RPC method"),
				SessionID: req.SessionID,
			})
			continue
		}

		cmdResp := g.Dispatch(ctx, CommandRequest{
			ID:     strings.Trim(string(idRaw), `"`),
			Method: req.Method,
			Params: req.Params,
		})
		wire := wsRPCResponse{
			JSONRPC:   "2.0",
			ID:        idRaw,
			SessionID: req.SessionID,
		}
		if cmdResp.OK {
			if len(cmdResp.Result) > 0 {
				wire.Result = cmdResp.Result
			} else {
				wire.Result = json.RawMessage(`{}`)
			}
		} else {
			if cmdResp.ErrObj != nil {
				wire.Error = cmdResp.ErrObj
			} else {
				code := cmdResp.ErrorCode
				if code == 0 {
					code = classifyVDPErrorCode(cmdResp.Error)
				}
				wire.Error = vdpproto.NewVdpError(code, cmdResp.Error)
			}
		}
		if err := writeResp(wire); err != nil {
			return
		}
	}
}

package server

import (
	"context"
	"net/http"
	"strings"

	"vibevalley.dev/vibevalley/internal/agent/machine"
	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

const (
	machineWSMaxFrameBytes = 16 << 20
	machineWSChannelBuffer = 64
)

func extractBearerToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// machineWSHandler returns an http.Handler for `/api/v1/machine/ws` that
// authenticates paired remote device tokens, strictly enforces
// gateway.RemoteScopeMachine, upgrades to WebSocket via kit/net.AcceptWS, and
// bridges bidirectional MachineWireFrame messages into machines.
func machineWSHandler(machines *machine.Service, tasks *kitcore.TaskGroup, auth gateway.RemoteAuth) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth == nil {
			http.Error(w, "remote machine authentication unavailable", http.StatusServiceUnavailable)
			return
		}
		if strings.TrimSpace(r.URL.Query().Get("token")) != "" {
			http.Error(w, "query string tokens are not permitted; use Authorization: Bearer", http.StatusUnauthorized)
			return
		}
		token := extractBearerToken(r)
		if token == "" {
			http.Error(w, "missing bearer token", http.StatusUnauthorized)
			return
		}
		ident, ok := auth.AuthenticateDevice(r.Context(), token)
		if !ok {
			http.Error(w, "invalid device token", http.StatusUnauthorized)
			return
		}
		scope, valid := gateway.ParseRemoteScope(ident.Scope)
		if !valid || scope != gateway.RemoteScopeMachine {
			http.Error(w, "machine scope required", http.StatusForbidden)
			return
		}

		ws, err := kitnet.AcceptWS(w, r, &kitnet.WSAcceptOptions{
			ReadLimit: machineWSMaxFrameBytes,
		})
		if err != nil {
			return
		}
		defer func() {
			_ = ws.CloseNormal("machine link closed")
		}()

		connCtx, cancel := context.WithCancel(r.Context())
		defer cancel()

		incoming := make(chan machineproto.MachineWireFrame, machineWSChannelBuffer)
		outgoing := make(chan machineproto.MachineWireFrame, machineWSChannelBuffer)
		machines.AcceptConnection(incoming, outgoing)

		writeDone := make(chan struct{})
		tasks.Go("server.machine_ws.writer", func(taskCtx context.Context) {
			defer close(writeDone)
			for {
				select {
				case <-connCtx.Done():
					return
				case <-taskCtx.Done():
					cancel()
					return
				case frame, ok := <-outgoing:
					if !ok {
						return
					}
					if err := ws.WriteJSON(connCtx, frame); err != nil {
						cancel()
						return
					}
				}
			}
		})

	readLoop:
		for {
			var frame machineproto.MachineWireFrame
			if err := ws.ReadJSON(connCtx, &frame); err != nil {
				break
			}
			select {
			case incoming <- frame:
			case <-connCtx.Done():
				break readLoop
			}
		}

		close(incoming)
		cancel()
		<-writeDone
	})
}

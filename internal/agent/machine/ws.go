package machine

import (
	"context"
	"net/http"
	"strings"

	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

const (
	wsMaxFrameBytes = 16 << 20
	wsChannelBuffer = 64
)

func extractBearerToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

func (s *Service) wsHandler(auth TokenAuth) http.Handler {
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
		authed, machineScope := auth(r.Context(), token)
		if !authed {
			http.Error(w, "invalid device token", http.StatusUnauthorized)
			return
		}
		if !machineScope {
			http.Error(w, "machine scope required", http.StatusForbidden)
			return
		}

		ws, err := kitnet.AcceptWS(w, r, &kitnet.WSAcceptOptions{
			ReadLimit: wsMaxFrameBytes,
		})
		if err != nil {
			return
		}
		defer func() {
			_ = ws.CloseNormal("machine link closed")
		}()

		connCtx, cancel := context.WithCancel(r.Context())
		defer cancel()

		incoming := make(chan machineproto.MachineWireFrame, wsChannelBuffer)
		outgoing := make(chan machineproto.MachineWireFrame, wsChannelBuffer)
		s.AcceptConnection(incoming, outgoing)

		writeDone := make(chan struct{})
		s.host.Tasks().Go("machine.ws.writer", func(taskCtx context.Context) {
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

		for {
			var frame machineproto.MachineWireFrame
			if err := ws.ReadJSON(connCtx, &frame); err != nil {
				break
			}
			select {
			case incoming <- frame:
			case <-connCtx.Done():
				break
			}
		}

		close(incoming)
		cancel()
		<-writeDone
	})
}

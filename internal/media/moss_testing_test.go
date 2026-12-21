package media

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	"github.com/coder/websocket"
)

// FakeMossServer is an offline loopback WebSocket test harness built on httptest + coder/websocket.
type FakeMossServer struct {
	server *httptest.Server
	wg     sync.WaitGroup
}

// NewFakeMossServer starts a loopback HTTP/WS server that invokes handler for each accepted connection.
func NewFakeMossServer(handler func(r *http.Request, conn *websocket.Conn)) *FakeMossServer {
	f := &FakeMossServer{}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
			InsecureSkipVerify: true,
		})
		if err != nil {
			return
		}
		f.wg.Add(1)
		defer f.wg.Done()
		defer func() { _ = conn.CloseNow() }()
		handler(r, conn)
	}))
	return f
}

// WSURL returns the ws://127.0.0.1:<port> URL for this fake server.
func (f *FakeMossServer) WSURL() string {
	return "ws" + strings.TrimPrefix(f.server.URL, "http")
}

// Close shuts down the fake server and waits for active handlers to finish.
func (f *FakeMossServer) Close() {
	f.server.Close()
	f.wg.Wait()
}

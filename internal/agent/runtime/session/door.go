package session

import (
	"strings"
	"sync"

	"github.com/google/uuid"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

// DoorRegistry manages the MCP HTTP door URL, per-session bearer tokens, and
// pre-commit opening session snapshots.
type DoorRegistry struct {
	mu      sync.Mutex
	url     string
	tokens  map[string]string
	opening map[string]protocol.Session
}

// NewDoorRegistry creates an empty DoorRegistry.
func NewDoorRegistry() *DoorRegistry {
	return &DoorRegistry{
		tokens:  make(map[string]string),
		opening: make(map[string]protocol.Session),
	}
}

func (d *DoorRegistry) SetURL(u string) {
	d.mu.Lock()
	d.url = u
	d.mu.Unlock()
}

func (d *DoorRegistry) URL() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.url
}

func (d *DoorRegistry) Who(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	s, ok := d.tokens[token]
	return s, ok
}

func (d *DoorRegistry) OpeningSession(sessionID string) *protocol.Session {
	d.mu.Lock()
	defer d.mu.Unlock()
	s, ok := d.opening[sessionID]
	if !ok {
		return nil
	}
	cp := s
	return &cp
}

func (d *DoorRegistry) BeginOpening(sess protocol.Session) {
	d.mu.Lock()
	d.opening[string(sess.Id)] = sess
	d.mu.Unlock()
}

func (d *DoorRegistry) FinishOpening(sessionID string) {
	d.mu.Lock()
	delete(d.opening, sessionID)
	d.mu.Unlock()
}

// TokenFor mints or reuses the per-session MCP bearer token.
func (d *DoorRegistry) TokenFor(sessionID string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	for tok, sid := range d.tokens {
		if sid == sessionID {
			return tok
		}
	}
	tok := strings.ReplaceAll(uuid.NewString(), "-", "")
	d.tokens[tok] = sessionID
	return tok
}

// ServerFor returns the HTTP McpServer entry for sessionID once the door URL is set.
func (d *DoorRegistry) ServerFor(sessionID string) *oarcore.McpServer {
	url := d.URL()
	if url == "" {
		return nil
	}
	tok := d.TokenFor(sessionID)
	srv := oarcore.NewHttpMcpServer(
		"vibevalley",
		url,
		[]oarcore.EnvVar{{Key: "authorization", Value: "Bearer " + tok}},
	)
	return &srv
}

// RevokeSession removes all bearer tokens and opening snapshots for sessionID.
func (d *DoorRegistry) RevokeSession(sessionID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for tok, sid := range d.tokens {
		if sid == sessionID {
			delete(d.tokens, tok)
		}
	}
	delete(d.opening, sessionID)
}

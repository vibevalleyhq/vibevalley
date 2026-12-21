package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
)

// JSONRPCError represents a JSON-RPC 2.0 error object.
type JSONRPCError struct {
	Code    int64           `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *JSONRPCError) Error() string {
	return e.Format("rpc")
}

// Format renders a JSON-RPC error with a caller-supplied context prefix.
func (e *JSONRPCError) Format(contextStr string) string {
	if e == nil {
		return contextStr
	}
	if !isJSONNullOrEmpty(e.Data) {
		return fmt.Sprintf("%s: %s (%d): %s", contextStr, e.Message, e.Code, string(bytes.TrimSpace(e.Data)))
	}
	return fmt.Sprintf("%s: %s (%d)", contextStr, e.Message, e.Code)
}

// JSONRPCEnvelope is a decoded inbound JSON-RPC 2.0 message frame (request,
// notification, or response).
type JSONRPCEnvelope struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   json.RawMessage `json:"error,omitempty"`
}

// DecodeJSONRPCEnvelope decodes a raw JSON object into a JSONRPCEnvelope.
func DecodeJSONRPCEnvelope(raw []byte) (JSONRPCEnvelope, error) {
	var env JSONRPCEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return JSONRPCEnvelope{}, err
	}
	return env, nil
}

// HasID reports whether the envelope carries a non-null JSON-RPC id.
func (e JSONRPCEnvelope) HasID() bool {
	return !isJSONNullOrEmpty(e.ID)
}

// HasError reports whether the envelope carries a non-null JSON-RPC error field.
func (e JSONRPCEnvelope) HasError() bool {
	return !isJSONNullOrEmpty(e.Error)
}

// IsRequest reports whether the envelope is a server-to-client request (has method and id).
func (e JSONRPCEnvelope) IsRequest() bool {
	return e.Method != "" && e.HasID()
}

// IsNotification reports whether the envelope is a notification (has method, no id).
func (e JSONRPCEnvelope) IsNotification() bool {
	return e.Method != "" && !e.HasID()
}

// IsResponse reports whether the envelope is a response (no method, has id).
func (e JSONRPCEnvelope) IsResponse() bool {
	return e.Method == "" && e.HasID()
}

// ParamsOrNull returns Params if present or JSON "null" otherwise.
func (e JSONRPCEnvelope) ParamsOrNull() json.RawMessage {
	if len(e.Params) == 0 {
		return json.RawMessage("null")
	}
	return e.Params
}

// ResultOrNull returns Result if present or JSON "null" otherwise.
func (e JSONRPCEnvelope) ResultOrNull() json.RawMessage {
	if len(e.Result) == 0 {
		return json.RawMessage("null")
	}
	return e.Result
}

// DecodeError decodes e.Error into a *JSONRPCError, returning nil when no error
// is present. If e.Error is not a standard error object, its raw JSON is
// preserved in Message.
func (e JSONRPCEnvelope) DecodeError() *JSONRPCError {
	if !e.HasError() {
		return nil
	}
	var rpcErr JSONRPCError
	if json.Unmarshal(e.Error, &rpcErr) == nil && (rpcErr.Message != "" || rpcErr.Code != 0 || !isJSONNullOrEmpty(rpcErr.Data)) {
		return &rpcErr
	}
	if msg, ok := StrOf(e.Error, "message"); ok {
		return &JSONRPCError{Message: msg}
	}
	return &JSONRPCError{Message: string(bytes.TrimSpace(e.Error))}
}

// JSONRPCRequest is an outbound JSON-RPC 2.0 request frame.
type JSONRPCRequest struct {
	JSONRPC string `json:"jsonrpc,omitempty"`
	ID      uint64 `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// JSONRPCNotification is an outbound JSON-RPC 2.0 notification frame.
type JSONRPCNotification struct {
	JSONRPC string `json:"jsonrpc,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// JSONRPCResponse is an outbound JSON-RPC 2.0 response frame.
type JSONRPCResponse struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *JSONRPCError   `json:"error,omitempty"`
}

// CanonicalJSONRPCIDKey normalizes a raw JSON-RPC id (string or numeric) into a
// collision-free map key ("s:<string>" or "n:<number>"). Returns "" for null/empty.
func CanonicalJSONRPCIDKey(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return "s:" + s
	}
	return "n:" + string(trimmed)
}

// NumericJSONRPCIDKey formats a uint64 request id using the same canonical key
// scheme as CanonicalJSONRPCIDKey.
func NumericJSONRPCIDKey(id uint64) string {
	return "n:" + strconv.FormatUint(id, 10)
}

func isJSONNullOrEmpty(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

// PendingRPCCalls correlates outbound numbered RPC requests with their response
// channels or asynchronous callbacks.
type PendingRPCCalls[K comparable, V any] struct {
	nextID    atomic.Uint64
	mu        sync.Mutex
	waiters   map[K]chan V
	callbacks map[K]func(V)
}

func NewPendingRPCCalls[K comparable, V any]() *PendingRPCCalls[K, V] {
	return &PendingRPCCalls[K, V]{
		waiters:   make(map[K]chan V),
		callbacks: make(map[K]func(V)),
	}
}

func (p *PendingRPCCalls[K, V]) NextSeq() uint64 {
	return p.nextID.Add(1)
}

// Register creates a buffered response channel and returns it plus a cleanup function.
func (p *PendingRPCCalls[K, V]) Register(key K) (<-chan V, func()) {
	ch := make(chan V, 1)
	p.mu.Lock()
	p.waiters[key] = ch
	p.mu.Unlock()
	cleanup := func() {
		p.mu.Lock()
		if cur, ok := p.waiters[key]; ok && cur == ch {
			delete(p.waiters, key)
		}
		p.mu.Unlock()
	}
	return ch, cleanup
}

// RegisterCallback registers an asynchronous completion callback for key and
// returns a cleanup function that removes it if not yet resolved.
func (p *PendingRPCCalls[K, V]) RegisterCallback(key K, fn func(V)) func() {
	p.mu.Lock()
	p.callbacks[key] = fn
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		delete(p.callbacks, key)
		p.mu.Unlock()
	}
}

// Resolve delivers value to the registered callback or waiter channel for key.
func (p *PendingRPCCalls[K, V]) Resolve(key K, value V) bool {
	p.mu.Lock()
	if cb, ok := p.callbacks[key]; ok {
		delete(p.callbacks, key)
		p.mu.Unlock()
		if cb != nil {
			cb(value)
		}
		return true
	}
	ch, ok := p.waiters[key]
	if ok {
		delete(p.waiters, key)
	}
	p.mu.Unlock()
	if !ok {
		return false
	}
	select {
	case ch <- value:
	default:
	}
	return true
}

// ResolveAllWith resolves all pending waiter channels with values built by
// makeValue and clears any registered async callbacks.
func (p *PendingRPCCalls[K, V]) ResolveAllWith(makeValue func(K) V) int {
	p.mu.Lock()
	all := p.waiters
	p.waiters = make(map[K]chan V)
	clear(p.callbacks)
	p.mu.Unlock()
	for k, ch := range all {
		select {
		case ch <- makeValue(k):
		default:
		}
	}
	return len(all)
}

// Package mcp implements pure, transport-agnostic Model Context Protocol (MCP)
// models, SEP-2575 stateless core dispatch, SEP-2243 routable Streamable HTTP
// header validation, SEP-2640 skills over MCP (`skill://`), server config specs,
// and secret redaction helpers.
package mcp

import (
	"encoding/json"
	"fmt"
)

// TransportStreamableHTTP is the wire discriminator for Streamable HTTP MCP servers.
const TransportStreamableHTTP = "streamableHttp"

// McpTransportSpec describes how an MCP client reaches a server.
type McpTransportSpec struct {
	Type      string            `json:"type"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers,omitempty"`
	Stateless bool              `json:"stateless"`
}

type mcpTransportSpecWire struct {
	Type      string            `json:"type"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers,omitempty"`
	Stateless bool              `json:"stateless"`
}

// MarshalJSON ensures Type defaults to TransportStreamableHTTP and omits empty headers.
// Go's encoding/json serializes map[string]string keys in lexicographical order.
func (s McpTransportSpec) MarshalJSON() ([]byte, error) {
	typ := s.Type
	if typ == "" {
		typ = TransportStreamableHTTP
	}
	var headers map[string]string
	if len(s.Headers) > 0 {
		headers = s.Headers
	}
	return json.Marshal(mcpTransportSpecWire{
		Type:      typ,
		URL:       s.URL,
		Headers:   headers,
		Stateless: s.Stateless,
	})
}

// UnmarshalJSON decodes a Streamable HTTP transport spec and validates its type tag.
func (s *McpTransportSpec) UnmarshalJSON(data []byte) error {
	var w mcpTransportSpecWire
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	if w.Type != "" && w.Type != TransportStreamableHTTP {
		return fmt.Errorf("unsupported mcp transport type %q", w.Type)
	}
	if w.Type == "" {
		w.Type = TransportStreamableHTTP
	}
	s.Type = w.Type
	s.URL = w.URL
	if len(w.Headers) > 0 {
		s.Headers = w.Headers
	} else {
		s.Headers = nil
	}
	s.Stateless = w.Stateless
	return nil
}

// McpServerConfig is a named MCP server configuration entry.
type McpServerConfig struct {
	Name      string           `json:"name"`
	Transport McpTransportSpec `json:"transport"`
}

// NewStreamableHTTPConfig constructs an McpServerConfig using Streamable HTTP transport.
func NewStreamableHTTPConfig(name, url string, stateless bool) McpServerConfig {
	return McpServerConfig{
		Name: name,
		Transport: McpTransportSpec{
			Type:      TransportStreamableHTTP,
			URL:       url,
			Stateless: stateless,
		},
	}
}

// WithHeader returns a copy of c with the given HTTP header set on its transport.
func (c McpServerConfig) WithHeader(key, value string) McpServerConfig {
	headers := make(map[string]string, len(c.Transport.Headers)+1)
	for k, v := range c.Transport.Headers {
		headers[k] = v
	}
	headers[key] = value
	c.Transport.Headers = headers
	return c
}

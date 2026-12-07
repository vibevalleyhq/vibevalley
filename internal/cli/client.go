package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	stdnet "net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/kit/core"
	kitnet "vibevalley.dev/vibevalley/kit/net"
)

const (
	maxJSONResponseBytes int64 = 64 * 1024 * 1024
	maxDownloadBytes     int64 = 512 * 1024 * 1024
)

// ServerSource records where the resolved server base URL originated.
type ServerSource string

const (
	ServerSourceFlag        ServerSource = "flag"
	ServerSourceEnv         ServerSource = "env"
	ServerSourceAuthFile    ServerSource = "auth.json"
	ServerSourceServerJson  ServerSource = "server.json"
	ServerSourceDefaultPort ServerSource = "default"
)

// TokenSource records where the active Bearer token originated.
type TokenSource string

const (
	TokenSourceFlag       TokenSource = "flag"
	TokenSourceEnv        TokenSource = "env"
	TokenSourceAuthFile   TokenSource = "auth.json"
	TokenSourceServerJson TokenSource = "server.json"
	TokenSourceNone       TokenSource = "none"
)

// TargetInputs are the explicit inputs for ResolveTarget.
type TargetInputs struct {
	FlagServer      string
	EnvServer       string
	FlagToken       core.Secret[string]
	EnvToken        core.Secret[string]
	StoredAuth      *AuthConfig
	AnnouncedServer *AnnouncedServer
	Fallback        string
}

// ResolvedTarget is the resolved base URL, Bearer token, and provenance.
type ResolvedTarget struct {
	Server       string
	ServerSource ServerSource
	Token        core.Secret[string]
	HasToken     bool
	TokenSource  TokenSource
}

// ResolveTarget enforces exact VibeValley CLI precedence and cross-server token isolation:
//   - Server: --server > VIBEVALLEY_SERVER > auth.json > server.json > fallback port
//   - Token: --token > VIBEVALLEY_REMOTE_TOKEN/VIBEVALLEY_TOKEN > auth.json (same server only!) > server.json (same server only!)
func ResolveTarget(in TargetInputs) ResolvedTarget {
	flagServer := strings.TrimSpace(in.FlagServer)
	envServer := strings.TrimSpace(in.EnvServer)
	announcedURL := ""
	if in.AnnouncedServer != nil {
		announcedURL = strings.TrimSpace(in.AnnouncedServer.URL)
	}

	var server string
	var serverSrc ServerSource
	switch {
	case flagServer != "":
		server = NormalizeServerURLLossy(flagServer)
		serverSrc = ServerSourceFlag
	case envServer != "":
		server = NormalizeServerURLLossy(envServer)
		serverSrc = ServerSourceEnv
	case in.StoredAuth != nil && strings.TrimSpace(in.StoredAuth.Server) != "":
		server = NormalizeServerURLLossy(in.StoredAuth.Server)
		serverSrc = ServerSourceAuthFile
	case announcedURL != "":
		server = NormalizeServerURLLossy(announcedURL)
		serverSrc = ServerSourceServerJson
	default:
		server = NormalizeServerURLLossy(in.Fallback)
		serverSrc = ServerSourceDefaultPort
	}

	var token core.Secret[string]
	hasToken := false
	tokenSrc := TokenSourceNone

	if tok, ok := in.FlagToken.Trimmed(); ok {
		token, hasToken, tokenSrc = tok, true, TokenSourceFlag
	} else if tok, ok := in.EnvToken.Trimmed(); ok {
		token, hasToken, tokenSrc = tok, true, TokenSourceEnv
	} else if in.StoredAuth != nil {
		if tok, ok := in.StoredAuth.Token.Trimmed(); ok && (serverSrc == ServerSourceAuthFile || SameServer(server, in.StoredAuth.Server)) {
			token, hasToken, tokenSrc = tok, true, TokenSourceAuthFile
		}
	}
	if !hasToken && in.AnnouncedServer != nil {
		if tok, ok := in.AnnouncedServer.Token.Trimmed(); ok && (serverSrc == ServerSourceServerJson || (announcedURL != "" && SameServer(server, announcedURL))) {
			token, hasToken, tokenSrc = tok, true, TokenSourceServerJson
		}
	}

	return ResolvedTarget{
		Server:       server,
		ServerSource: serverSrc,
		Token:        token,
		HasToken:     hasToken,
		TokenSource:  tokenSrc,
	}
}

// IsLoopbackURL reports whether rawURL targets localhost, 127.0.0.0/8, or ::1.
func IsLoopbackURL(rawURL string) bool {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" {
		return true
	}
	if ip := stdnet.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func buildHTTPClient(server string) *http.Client {
	tr := &http.Transport{
		DialContext: (&stdnet.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		MaxIdleConns:        16,
		IdleConnTimeout:     60 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second,
	}
	if IsLoopbackURL(server) {
		tr.Proxy = nil
	} else {
		tr.Proxy = http.ProxyFromEnvironment
	}
	return &http.Client{Transport: tr}
}

// ClientParts holds explicit inputs for constructing a Client.
type ClientParts struct {
	Home            string
	FlagServer      string
	EnvServer       string
	FlagToken       core.Secret[string]
	EnvToken        core.Secret[string]
	StoredAuth      *AuthConfig
	AnnouncedServer *AnnouncedServer
	DryRun          bool
	Output          Output
	Stdin           io.Reader
}

// Client is the pooled HTTP + SSE CLI transport shared across one CLI invocation.
type Client struct {
	Home           string
	Server         string
	ServerSource   ServerSource
	TokenSource    TokenSource
	DryRun         bool
	Output         Output
	Stdin          io.Reader
	token          core.Secret[string]
	hasToken       bool
	explicitServer string
	flagToken      core.Secret[string]
	hasFlagToken   bool
	envToken       core.Secret[string]
	hasEnvToken    bool
	storedAuth     *AuthConfig
	http           *http.Client
}

// NewClient constructs a Client reading environment variables, auth.json, and server.json.
func NewClient(flagServer, flagToken string, dryRun bool, out Output, stdin io.Reader) *Client {
	home := HomeDir()
	envServer := os.Getenv("VIBEVALLEY_SERVER")
	envTok := strings.TrimSpace(os.Getenv("VIBEVALLEY_REMOTE_TOKEN"))
	if envTok == "" {
		envTok = strings.TrimSpace(os.Getenv("VIBEVALLEY_TOKEN"))
	}
	stored, _ := LoadAuth(home)
	announced := LoadAnnouncedServer(home)
	return NewClientFromParts(ClientParts{
		Home:            home,
		FlagServer:      flagServer,
		EnvServer:       envServer,
		FlagToken:       core.NewSecret(flagToken),
		EnvToken:        core.NewSecret(envTok),
		StoredAuth:      stored,
		AnnouncedServer: announced,
		DryRun:          dryRun,
		Output:          out,
		Stdin:           stdin,
	})
}

// NewClientFromParts constructs a Client from explicit test or runtime inputs.
func NewClientFromParts(parts ClientParts) *Client {
	explicitServer := strings.TrimSpace(parts.FlagServer)
	if explicitServer == "" {
		explicitServer = strings.TrimSpace(parts.EnvServer)
	}
	flagTok, hasFlagTok := parts.FlagToken.Trimmed()
	envTok, hasEnvTok := parts.EnvToken.Trimmed()
	resolved := ResolveTarget(TargetInputs{
		FlagServer:      parts.FlagServer,
		EnvServer:       parts.EnvServer,
		FlagToken:       flagTok,
		EnvToken:        envTok,
		StoredAuth:      parts.StoredAuth,
		AnnouncedServer: parts.AnnouncedServer,
		Fallback:        FallbackServerURL(),
	})
	return &Client{
		Home:           parts.Home,
		Server:         resolved.Server,
		ServerSource:   resolved.ServerSource,
		TokenSource:    resolved.TokenSource,
		DryRun:         parts.DryRun,
		Output:         parts.Output,
		Stdin:          parts.Stdin,
		token:          resolved.Token,
		hasToken:       resolved.HasToken,
		explicitServer: explicitServer,
		flagToken:      flagTok,
		hasFlagToken:   hasFlagTok,
		envToken:       envTok,
		hasEnvToken:    hasEnvTok,
		storedAuth:     parts.StoredAuth,
		http:           buildHTTPClient(resolved.Server),
	}
}

// ForTarget derives a client pointed at an explicit server and optional token (isolating unrelated credentials).
func (c *Client) ForTarget(server string, token *core.Secret[string]) *Client {
	norm := NormalizeServerURLLossy(server)
	var tok core.Secret[string]
	hasTok := false
	tokSrc := TokenSourceNone
	if token != nil {
		if trimmed, ok := token.Trimmed(); ok {
			tok, hasTok, tokSrc = trimmed, true, TokenSourceFlag
		}
	}
	return &Client{
		Home:         c.Home,
		Server:       norm,
		ServerSource: ServerSourceFlag,
		TokenSource:  tokSrc,
		DryRun:       c.DryRun,
		Output:       c.Output,
		Stdin:        c.Stdin,
		token:        tok,
		hasToken:     hasTok,
		http:         buildHTTPClient(norm),
	}
}

func (c *Client) HasToken() bool               { return c.hasToken }
func (c *Client) Token() core.Secret[string]   { return c.token }
func (c *Client) ExplicitServer() string       { return c.explicitServer }
func (c *Client) StoredAuth() *AuthConfig      { return c.storedAuth }

func (c *Client) url(path string) string {
	return strings.TrimRight(c.Server, "/") + path
}

func detectTerminalRuntime() string {
	if strings.TrimSpace(os.Getenv("ANTIGRAVITY_CLI")) != "" || strings.TrimSpace(os.Getenv("AGY_SESSION_ID")) != "" {
		return "antigravity"
	}
	if strings.TrimSpace(os.Getenv("CLAUDECODE")) != "" {
		return "claude"
	}
	if strings.TrimSpace(os.Getenv("CODEX_THREAD_ID")) != "" {
		return "codex"
	}
	return ""
}

func (c *Client) attachHeaders(req *http.Request) {
	req.Header.Set("X-Vibevalley-Client", "cli")
	if c.hasToken {
		req.Header.Set("Authorization", "Bearer "+c.token.Expose())
	}
	if agent := strings.TrimSpace(os.Getenv("VIBEVALLEY_AGENT")); agent != "" {
		req.Header.Set("X-Vibevalley-Agent", agent)
	} else if rt := strings.TrimSpace(os.Getenv("VIBEVALLEY_RUNTIME")); rt != "" {
		req.Header.Set("X-Vibevalley-Runtime", rt)
	} else if rt := detectTerminalRuntime(); rt != "" {
		req.Header.Set("X-Vibevalley-Runtime", rt)
	}
}

// Envelope matches the VibeValley /api/v1 HTTP JSON response envelope.
type Envelope struct {
	BizCode uint32          `json:"bizCode"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
	Error   *EnvelopeError  `json:"error,omitempty"`
}

// EnvelopeError carries optional structured next hints on error responses.
type EnvelopeError struct {
	Next []NextHint `json:"next,omitempty"`
}

// Health represents /api/v1/health response payload.
type Health struct {
	OK      bool   `json:"ok"`
	Version string `json:"version,omitempty"`
}

// Preview represents dry-run preview response payload.
type Preview struct {
	Does []string `json:"does"`
}

func unreachableFailure(base string, why error) *Failure {
	return &Failure{
		Code:    ExitUnreachable,
		Tag:     "Unreachable",
		Message: fmt.Sprintf("cannot reach server at %s: %v", base, why),
		Next: []NextHint{{
			Say: "Start VibeValley (desktop app or `vibevalley-server`)",
		}},
	}
}

func failureFromHTTP(status int, body string) *Failure {
	st := status
	var env Envelope
	if err := json.Unmarshal([]byte(body), &env); err == nil && (env.BizCode != 0 || env.Message != "") {
		bc := env.BizCode
		code, tag := mapStatusToCLI(status, env.BizCode)
		var next []NextHint
		if env.Error != nil {
			next = env.Error.Next
		}
		msg := env.Message
		if msg == "" {
			msg = strings.TrimSpace(body)
		}
		return &Failure{
			Code:    code,
			Tag:     tag,
			Message: msg,
			BizCode: &bc,
			Status:  &st,
			Next:    next,
		}
	}
	code, tag := mapStatusToCLI(status, 0)
	return &Failure{
		Code:    code,
		Tag:     tag,
		Message: strings.TrimSpace(body),
		Status:  &st,
	}
}

func mapStatusToCLI(status int, _ uint32) (int, string) {
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return ExitUsage, "InvalidInput"
	case http.StatusUnauthorized:
		return ExitRefused, "Unauthorized"
	case http.StatusForbidden:
		return ExitRefused, "Forbidden"
	case http.StatusNotFound:
		return ExitMissing, "Missing"
	case http.StatusConflict, http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return ExitRefused, "Refused"
	default:
		return ExitOther, "Server"
	}
}

func decodeEnvelope(status int, raw []byte) (json.RawMessage, *Failure) {
	var env Envelope
	if err := json.Unmarshal(raw, &env); err == nil && env.BizCode == 0 && status >= 200 && status < 300 {
		if len(env.Data) == 0 {
			return json.RawMessage("null"), nil
		}
		return env.Data, nil
	}
	return nil, failureFromHTTP(status, string(raw))
}

// AskRaw invokes POST /api/v1/<op> with JSON payload and returns the unwrapped envelope data.
func (c *Client) AskRaw(ctx context.Context, op string, payload any) (json.RawMessage, *Failure) {
	var encoded []byte
	if payload == nil {
		encoded = []byte("{}")
	} else if raw, ok := payload.(json.RawMessage); ok {
		if len(bytes.TrimSpace(raw)) == 0 {
			encoded = []byte("{}")
		} else {
			encoded = raw
		}
	} else {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, NewFailure(ExitOther, "Encode", err.Error())
		}
		if string(b) == "null" {
			b = []byte("{}")
		}
		encoded = b
	}

	endpoint := c.url("/api/v1/" + strings.ReplaceAll(op, ".", "/"))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, unreachableFailure(c.Server, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	c.attachHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, unreachableFailure(c.Server, err)
	}
	defer resp.Body.Close()

	data, readErr := kitnet.ReadBounded(resp.Body, maxJSONResponseBytes)
	if readErr != nil {
		return nil, unreachableFailure(c.Server, readErr)
	}
	return decodeEnvelope(resp.StatusCode, data)
}

// Ask invokes POST /api/v1/<op> and decodes the envelope data into out (if non-nil).
func (c *Client) Ask(ctx context.Context, op string, input any, out any) *Failure {
	raw, fail := c.AskRaw(ctx, op, input)
	if fail != nil {
		return fail
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return NewFailure(ExitOther, "Server", fmt.Sprintf("decode %s response: %v", op, err))
	}
	return nil
}

// Mutate runs op, or runs dryRunOp when c.DryRun is enabled.
func (c *Client) Mutate(ctx context.Context, command, op, dryRunOp string, input any, out any, format func() string) *Failure {
	if c.DryRun {
		if dryRunOp == "" {
			return NoDryRun(command)
		}
		var preview Preview
		if fail := c.Ask(ctx, dryRunOp, input, &preview); fail != nil {
			return fail
		}
		c.Output.Show(preview, func() string { return strings.Join(preview.Does, "\n") })
		return nil
	}
	if out != nil {
		if fail := c.Ask(ctx, op, input, out); fail != nil {
			return fail
		}
		c.Output.Show(out, format)
		return nil
	}
	raw, fail := c.AskRaw(ctx, op, input)
	if fail != nil {
		return fail
	}
	c.Output.Show(raw, format)
	return nil
}

// ProbeHealth probes GET /api/v1/health (supporting raw Health or Envelope), falling back to POST /api/v1/server/health/get.
func (c *Client) ProbeHealth(ctx context.Context) (Health, *Failure) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url("/api/v1/health"), nil)
	if err != nil {
		return Health{}, unreachableFailure(c.Server, err)
	}
	req.Header.Set("Accept", "application/json")
	c.attachHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return Health{}, unreachableFailure(c.Server, err)
	}
	defer resp.Body.Close()

	raw, readErr := kitnet.ReadBounded(resp.Body, maxJSONResponseBytes)
	if readErr != nil {
		return Health{}, unreachableFailure(c.Server, readErr)
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		var h Health
		if fail := c.Ask(ctx, "server.health.get", nil, &h); fail != nil {
			return Health{}, fail
		}
		return h, nil
	}
	if resp.StatusCode >= 300 {
		return Health{}, failureFromHTTP(resp.StatusCode, string(raw))
	}

	// Check Envelope first.
	var env Envelope
	if err := json.Unmarshal(raw, &env); err == nil && (len(env.Data) > 0 || env.BizCode != 0) {
		if env.BizCode != 0 {
			return Health{}, failureFromHTTP(resp.StatusCode, string(raw))
		}
		var h Health
		if err := json.Unmarshal(env.Data, &h); err == nil {
			return h, nil
		}
		return Health{OK: true}, nil
	}

	var h Health
	if err := json.Unmarshal(raw, &h); err != nil {
		return Health{}, NewFailure(ExitOther, "Server", "invalid health response")
	}
	return h, nil
}

// GetText fetches raw response text from a GET endpoint.
func (c *Client) GetText(ctx context.Context, path string) (string, *Failure) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url(path), nil)
	if err != nil {
		return "", unreachableFailure(c.Server, err)
	}
	req.Header.Set("Accept", "application/json")
	c.attachHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", unreachableFailure(c.Server, err)
	}
	defer resp.Body.Close()

	data, readErr := kitnet.ReadBounded(resp.Body, maxJSONResponseBytes)
	if readErr != nil {
		return "", unreachableFailure(c.Server, readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", failureFromHTTP(resp.StatusCode, string(data))
	}
	return string(data), nil
}

// GetBytes downloads raw bytes and content-type from a GET endpoint (capped at 512 MiB).
func (c *Client) GetBytes(ctx context.Context, path string) ([]byte, string, *Failure) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url(path), nil)
	if err != nil {
		return nil, "", unreachableFailure(c.Server, err)
	}
	c.attachHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", unreachableFailure(c.Server, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := kitnet.ReadBounded(resp.Body, 4096)
		return nil, "", failureFromHTTP(resp.StatusCode, string(errBody))
	}
	data, readErr := kitnet.ReadBounded(resp.Body, maxDownloadBytes)
	if readErr != nil {
		return nil, "", unreachableFailure(c.Server, readErr)
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// PutBytes uploads raw bytes to a PUT endpoint and unwraps the JSON Envelope into out.
func (c *Client) PutBytes(ctx context.Context, path, contentType string, body []byte, out any) *Failure {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, c.url(path), bytes.NewReader(body))
	if err != nil {
		return unreachableFailure(c.Server, err)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	req.Header.Set("Content-Type", contentType)
	c.attachHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return unreachableFailure(c.Server, err)
	}
	defer resp.Body.Close()

	data, readErr := kitnet.ReadBounded(resp.Body, maxJSONResponseBytes)
	if readErr != nil {
		return unreachableFailure(c.Server, readErr)
	}
	unwrapped, fail := decodeEnvelope(resp.StatusCode, data)
	if fail != nil {
		return fail
	}
	if out != nil {
		if err := json.Unmarshal(unwrapped, out); err != nil {
			return NewFailure(ExitOther, "Server", fmt.Sprintf("decode upload response: %v", err))
		}
	}
	return nil
}

// SSE streams server-sent events from path, invoking onData for each non-empty event payload
// until onData returns (false, nil), returns an error, or timeout elapses.
func (c *Client) SSE(ctx context.Context, path string, timeout time.Duration, onData func(data string) (keepGoing bool, fail *Failure)) *Failure {
	streamCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		streamCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, c.url(path), nil)
	if err != nil {
		return unreachableFailure(c.Server, err)
	}
	req.Header.Set("Accept", "text/event-stream")
	c.attachHeaders(req)

	resp, err := c.http.Do(req)
	if err != nil {
		if timeout > 0 && errors.Is(streamCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return NewFailure(ExitOther, "Timeout", "timed out waiting for server event")
		}
		return unreachableFailure(c.Server, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := kitnet.ReadBounded(resp.Body, 4096)
		return failureFromHTTP(resp.StatusCode, string(errBody))
	}

	var cbFail *Failure
	stoppedCleanly := false
	err = kitnet.ReadSSEStream(streamCtx, resp.Body, func(ev kitnet.SSEEvent) (bool, error) {
		if ev.Data == "" {
			return false, nil
		}
		keepGoing, f := onData(ev.Data)
		if f != nil {
			cbFail = f
			return true, f
		}
		if !keepGoing {
			stoppedCleanly = true
			return true, nil
		}
		return false, nil
	})
	if cbFail != nil {
		return cbFail
	}
	if stoppedCleanly {
		return nil
	}
	if err != nil {
		if timeout > 0 && errors.Is(streamCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			return NewFailure(ExitOther, "Timeout", "timed out waiting for server event")
		}
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return unreachableFailure(c.Server, err)
	}
	return unreachableFailure(c.Server, errors.New("stream ended"))
}

package bridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// ParsePairURL parses a `vibevalley://pair?url=<server>&code=<6char>` deep link
// (or a raw `http(s)://...` URL with optional `?code=...` query) into normalized serverURL and code.
func ParsePairURL(raw string) (serverURL, code string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", errors.New("bridge: empty pair URL")
	}
	if parsed, pairErr := env.ParsePairURL(trimmed); pairErr == nil {
		return parsed.Server, strings.ToUpper(parsed.Code), nil
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", "", fmt.Errorf("bridge: invalid pair URL: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		q := u.Query()
		c := strings.ToUpper(strings.TrimSpace(q.Get("code")))
		u.RawQuery = ""
		u.Fragment = ""
		norm, normErr := env.NormalizeServerURL(u.String())
		if normErr != nil {
			return "", "", fmt.Errorf("bridge: %w", normErr)
		}
		return norm, c, nil
	default:
		_, pairErr := env.ParsePairURL(trimmed)
		return "", "", fmt.Errorf("bridge: %w", pairErr)
	}
}

// ExchangePairCode redeems a 6-character pairing code against POST /api/v1/remote.pair.exchange
// and returns the minted device Bearer token (`vv_dev_*`) and server metadata.
func ExchangePairCode(
	ctx context.Context,
	serverURL string,
	code string,
	deviceName string,
	platform protocol.RemotePlatform,
) (protocol.RemotePairExchangeResult, error) {
	rt, err := NewRemoteTransport(serverURL, "")
	if err != nil {
		return protocol.RemotePairExchangeResult{}, err
	}
	cleanCode := strings.ToUpper(strings.TrimSpace(code))
	if cleanCode == "" {
		return protocol.RemotePairExchangeResult{}, errors.New("bridge: pairing code is required")
	}
	if platform == "" {
		platform = protocol.RemotePlatformOther
	}
	body, err := json.Marshal(protocol.RemotePairExchangeRequest{
		Code:       cleanCode,
		DeviceName: strings.TrimSpace(deviceName),
		Platform:   platform,
	})
	if err != nil {
		return protocol.RemotePairExchangeResult{}, err
	}
	rep, err := rt.Call(ctx, protocol.EndpointRemotePairExchange.Op(), body)
	if err != nil {
		return protocol.RemotePairExchangeResult{}, err
	}
	var out protocol.RemotePairExchangeResult
	if err := json.Unmarshal(rep.Payload, &out); err != nil {
		return protocol.RemotePairExchangeResult{}, fmt.Errorf("bridge: decode pair exchange result: %w", err)
	}
	if strings.TrimSpace(out.Token) == "" {
		return protocol.RemotePairExchangeResult{}, errors.New("bridge: pair exchange returned empty token")
	}
	return out, nil
}

// FetchWhoami verifies an existing remote server URL + Bearer token against POST /api/v1/remote.whoami.
func FetchWhoami(ctx context.Context, serverURL, bearerToken string) (protocol.RemoteWhoami, error) {
	rt, err := NewRemoteTransport(serverURL, bearerToken)
	if err != nil {
		return protocol.RemoteWhoami{}, err
	}
	rep, err := rt.Call(ctx, protocol.EndpointRemoteWhoami.Op(), nil)
	if err != nil {
		return protocol.RemoteWhoami{}, err
	}
	var out protocol.RemoteWhoami
	if err := json.Unmarshal(rep.Payload, &out); err != nil {
		return protocol.RemoteWhoami{}, fmt.Errorf("bridge: decode whoami: %w", err)
	}
	return out, nil
}

package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
)

var discoverLocalVDPEndpoints = env.DiscoverLocalDebugEndpoints

func discoverVDPList(client *Client) []vdpproto.VdpEndpointInfo {
	var extra []string
	if client != nil && strings.TrimSpace(client.Home) != "" {
		extra = []string{client.Home}
	}
	return discoverLocalVDPEndpoints(extra)
}

func resolveLiveVDPEndpoint(client *Client) (vdpproto.VdpEndpointInfo, *Failure) {
	eps := discoverVDPList(client)
	if len(eps) == 0 {
		return vdpproto.VdpEndpointInfo{}, NewFailure(ExitUnreachable, "VDP", "no live VibeValley VDP debug endpoint discovered")
	}
	return eps[0], nil
}

type vdpCommandRequest struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

type vdpCommandResponse struct {
	ID     string          `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func vdpHTTPDo(ctx context.Context, method, endpointURL, token string, body []byte) ([]byte, *Failure) {
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpointURL, bodyReader)
	if err != nil {
		return nil, NewFailure(ExitOther, "VDP", fmt.Sprintf("build VDP request: %v", err))
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	httpClient := &http.Client{Timeout: 10 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, NewFailure(ExitUnreachable, "VDP", fmt.Sprintf("VDP endpoint unreachable at %s: %v", endpointURL, err))
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxJSONResponseBytes))
	if err != nil {
		return nil, NewFailure(ExitOther, "VDP", fmt.Sprintf("read VDP response: %v", err))
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, NewFailure(ExitRefused, "VDP", fmt.Sprintf("VDP unauthorized (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(raw))))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, NewFailure(ExitOther, "VDP", fmt.Sprintf("VDP HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw))))
	}
	return raw, nil
}

func showPrettyJSON(client *Client, raw json.RawMessage) {
	trimmed := json.RawMessage(bytes.TrimSpace(raw))
	if len(trimmed) == 0 {
		trimmed = json.RawMessage("null")
	}
	client.Output.Show(trimmed, func() string {
		var buf bytes.Buffer
		if json.Indent(&buf, trimmed, "", "  ") == nil {
			return buf.String()
		}
		return string(trimmed)
	})
}

func runDebugDiscover(client *Client) *Failure {
	eps := discoverVDPList(client)
	if len(eps) == 0 {
		return NewFailure(ExitUnreachable, "VDP", "no live VibeValley VDP debug endpoint discovered")
	}
	versions := make([]vdpproto.VdpVersionInfo, 0, len(eps))
	for _, ep := range eps {
		versions = append(versions, ep.VersionInfo())
	}
	client.Output.Show(versions, func() string {
		return FormatList(versions, "", func(v vdpproto.VdpVersionInfo) string {
			return Line(v.Channel, fmt.Sprintf("pid %d", v.Pid), v.HttpUrl, v.AutomationSocket, v.AppVersion)
		})
	})
	return nil
}

func runDebugHTTPGet(ctx context.Context, client *Client, path string) *Failure {
	ep, fail := resolveLiveVDPEndpoint(client)
	if fail != nil {
		return fail
	}
	raw, fail := vdpHTTPDo(ctx, http.MethodGet, strings.TrimRight(ep.HttpUrl, "/")+path, ep.Token, nil)
	if fail != nil {
		return fail
	}
	showPrettyJSON(client, json.RawMessage(raw))
	return nil
}

func runDebugVDPCall(ctx context.Context, client *Client, method, params string) *Failure {
	method = strings.TrimSpace(method)
	if method == "" {
		return UsageFailure("MissingArgument", "VDP method name is required")
	}
	var rawParams json.RawMessage
	if trimmed := strings.TrimSpace(params); trimmed != "" {
		if !json.Valid([]byte(trimmed)) {
			return UsageFailure("InvalidJSON", "VDP params must be valid JSON")
		}
		rawParams = json.RawMessage(trimmed)
	}
	ep, fail := resolveLiveVDPEndpoint(client)
	if fail != nil {
		return fail
	}
	payload, err := json.Marshal(vdpCommandRequest{
		ID:     "cli-1",
		Method: method,
		Params: rawParams,
	})
	if err != nil {
		return NewFailure(ExitOther, "VDP", fmt.Sprintf("encode VDP request: %v", err))
	}
	raw, fail := vdpHTTPDo(ctx, http.MethodPost, strings.TrimRight(ep.HttpUrl, "/")+"/vdp", ep.Token, payload)
	if fail != nil {
		return fail
	}
	var resp vdpCommandResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return NewFailure(ExitOther, "VDP", fmt.Sprintf("decode VDP response: %v", err))
	}
	if !resp.OK {
		msg := strings.TrimSpace(resp.Error)
		if msg == "" {
			msg = fmt.Sprintf("VDP method %s failed", method)
		}
		return NewFailure(ExitOther, "VDP", msg)
	}
	showPrettyJSON(client, resp.Result)
	return nil
}

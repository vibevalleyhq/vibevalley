package setting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	modelDiscoverTimeout  = 12 * time.Second
	modelDiscoverMaxBytes = 4 * 1024 * 1024
)

// ModelDiscoverer probes a provider's upstream endpoint to verify credentials and list models.
type ModelDiscoverer func(ctx context.Context, kind protocol.ProviderKind, baseURL, apiKey string) ([]protocol.ProviderModel, error)

type discoverHTTPError struct {
	Status int
	Body   string
}

func (e *discoverHTTPError) Error() string {
	msg := strings.TrimSpace(e.Body)
	if len(msg) > 180 {
		msg = msg[:180] + "…"
	}
	if msg != "" {
		return fmt.Sprintf("HTTP %d: %s", e.Status, msg)
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

func httpErrorStatusIn(err error, statuses ...int) bool {
	var he *discoverHTTPError
	return errors.As(err, &he) && slices.Contains(statuses, he.Status)
}

func discoverModelsWithClient(ctx context.Context, client *http.Client, kind protocol.ProviderKind, baseURL, apiKey string) ([]protocol.ProviderModel, error) {
	if client == nil {
		client = &http.Client{Timeout: modelDiscoverTimeout}
	}
	probeCtx, cancel := context.WithTimeout(ctx, modelDiscoverTimeout)
	defer cancel()

	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		base = strings.TrimRight(kind.DefaultBaseURL(), "/")
	}
	if base == "" {
		return nil, fmt.Errorf("missing endpoint URL")
	}
	key := strings.TrimSpace(apiKey)

	reqURL := base + "/models"
	switch kind {
	case protocol.ProviderKindAnthropic:
		if !strings.HasSuffix(base, "/v1") {
			reqURL = base + "/v1/models"
		}
	case protocol.ProviderKindGemini:
		reqURL = base + "/models?key=" + url.QueryEscape(key)
	}

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("invalid endpoint URL: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	switch kind {
	case protocol.ProviderKindAnthropic:
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
	case protocol.ProviderKindGemini:
	default:
		req.Header.Set("Authorization", "Bearer "+key)
		if kind == protocol.ProviderKindOpenRouter {
			req.Header.Set("HTTP-Referer", "https://vibevalley.dev")
			req.Header.Set("X-Title", "VibeValley")
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, modelDiscoverMaxBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &discoverHTTPError{Status: resp.StatusCode, Body: extractErrorMessage(body)}
	}
	return parseDiscoveredModels(kind, body)
}

func extractErrorMessage(body []byte) string {
	var env struct {
		Error json.RawMessage `json:"error"`
		Msg   string          `json:"message"`
	}
	if json.Unmarshal(body, &env) == nil {
		var s string
		if json.Unmarshal(env.Error, &s) == nil && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		var obj struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(env.Error, &obj) == nil && strings.TrimSpace(obj.Message) != "" {
			return strings.TrimSpace(obj.Message)
		}
		if strings.TrimSpace(env.Msg) != "" {
			return strings.TrimSpace(env.Msg)
		}
	}
	return strings.TrimSpace(string(body))
}

func parseDiscoveredModels(kind protocol.ProviderKind, body []byte) ([]protocol.ProviderModel, error) {
	var out []protocol.ProviderModel
	seen := make(map[string]struct{})
	add := func(rawID, owner string, cw *int64) {
		id := strings.TrimSpace(rawID)
		if id == "" {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		caps := inferModelCapabilities(kind, id)
		if len(caps) == 0 {
			return
		}
		if owner = strings.TrimSpace(owner); owner == "" {
			owner = string(kind)
		}
		out = append(out, protocol.ProviderModel{Id: id, Owner: owner, Capabilities: caps, ContextWindow: cw})
	}

	if kind == protocol.ProviderKindGemini {
		var p struct {
			Models []struct {
				Name                       string   `json:"name"`
				InputTokenLimit            *int64   `json:"inputTokenLimit"`
				SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
			} `json:"models"`
		}
		if err := json.Unmarshal(body, &p); err != nil {
			return nil, fmt.Errorf("decode gemini models: %w", err)
		}
		for _, m := range p.Models {
			if len(m.SupportedGenerationMethods) == 0 || slices.Contains(m.SupportedGenerationMethods, "generateContent") {
				add(strings.TrimPrefix(m.Name, "models/"), "google", m.InputTokenLimit)
			}
		}
		return out, nil
	}

	var p struct {
		Data []struct {
			ID            string `json:"id"`
			OwnedBy       string `json:"owned_by"`
			ContextLength *int64 `json:"context_length"`
			ContextWindow *int64 `json:"context_window"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, fmt.Errorf("decode models list: %w", err)
	}
	for _, m := range p.Data {
		cw := m.ContextWindow
		if cw == nil {
			cw = m.ContextLength
		}
		add(m.ID, m.OwnedBy, cw)
	}
	return out, nil
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

func inferModelCapabilities(kind protocol.ProviderKind, modelID string) []protocol.ModelCapability {
	low := strings.ToLower(strings.TrimSpace(modelID))
	if low == "" || containsAny(low, "embedding", "embed-", "rerank", "moderation") || strings.HasPrefix(low, "bge-") {
		return nil
	}
	if kind == protocol.ProviderKindMoss {
		switch {
		case strings.Contains(low, "image"):
			return []protocol.ModelCapability{protocol.ModelCapabilityImage}
		case containsAny(low, "live", "realtime"):
			if strings.Contains(low, "vl") {
				return []protocol.ModelCapability{protocol.ModelCapabilityVision, protocol.ModelCapabilityRealtime}
			}
			return []protocol.ModelCapability{protocol.ModelCapabilityRealtime, protocol.ModelCapabilityAsr, protocol.ModelCapabilityTts}
		case containsAny(low, "vl", "vision"):
			return []protocol.ModelCapability{protocol.ModelCapabilityVision}
		case containsAny(low, "transcribe", "asr"):
			return []protocol.ModelCapability{protocol.ModelCapabilityAsr}
		case containsAny(low, "tts", "speech", "voice"):
			return []protocol.ModelCapability{protocol.ModelCapabilityTts}
		default:
			return nil
		}
	}
	switch {
	case containsAny(low, "dall-e", "gpt-image", "imagen", "flux", "stable-diffusion", "midjourney"):
		return []protocol.ModelCapability{protocol.ModelCapabilityImage}
	case containsAny(low, "whisper", "transcribe", "asr"):
		return []protocol.ModelCapability{protocol.ModelCapabilityAsr}
	case strings.HasPrefix(low, "tts-") || containsAny(low, "-tts", "speech-"):
		return []protocol.ModelCapability{protocol.ModelCapabilityTts}
	}
	caps := []protocol.ModelCapability{protocol.ModelCapabilityChat}
	if containsAny(low, "vision", "-vl", "gpt-4o", "gpt-4.1", "gpt-5", "claude-", "gemini-", "grok-") {
		caps = append(caps, protocol.ModelCapabilityVision)
	}
	if strings.Contains(low, "realtime") {
		caps = append(caps, protocol.ModelCapabilityRealtime)
	}
	return caps
}

func mergeCustomAndDiscoveredModels(existing, discovered []protocol.ProviderModel) []protocol.ProviderModel {
	out := make([]protocol.ProviderModel, 0, len(discovered)+len(existing))
	seen := make(map[string]struct{}, len(discovered)+len(existing))
	appendUnique := func(list []protocol.ProviderModel, customOnly bool) {
		for _, m := range list {
			if customOnly && m.Owner != "custom" {
				continue
			}
			id := strings.TrimSpace(m.Id)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			m.Id = id
			out = append(out, m)
		}
	}
	appendUnique(existing, true)
	appendUnique(discovered, false)
	return out
}

func normalizeSubmittedModels(kind protocol.ProviderKind, in []protocol.ProviderModel) []protocol.ProviderModel {
	out := make([]protocol.ProviderModel, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, m := range in {
		id := strings.TrimSpace(m.Id)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if len(m.Capabilities) == 0 {
			m.Capabilities = inferModelCapabilities(kind, id)
			if len(m.Capabilities) == 0 && kind != protocol.ProviderKindMoss {
				m.Capabilities = []protocol.ModelCapability{protocol.ModelCapabilityChat}
			}
		}
		if m.Owner = strings.TrimSpace(m.Owner); m.Owner == "" {
			m.Owner = "custom"
		}
		m.Id = id
		out = append(out, m)
	}
	return out
}

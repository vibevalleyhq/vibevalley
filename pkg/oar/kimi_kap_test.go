package oar

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestParseKimiKapModels(t *testing.T) {
	t.Run("items schema from kimi 2.10+", func(t *testing.T) {
		raw := json.RawMessage(`{
			"items": [
				{
					"provider": "kimi-cn",
					"model": "kimi-cn/kimi-1218-preview",
					"display_name": "kimi-1218-preview",
					"max_context_size": 1048576,
					"capabilities": ["thinking", "tool_use"],
					"support_efforts": ["low", "high", "max"],
					"default_effort": "max"
				}
			]
		}`)
		models, err := parseKimiKapModels(raw)
		if err != nil {
			t.Fatalf("parseKimiKapModels: %v", err)
		}
		if len(models) != 1 {
			t.Fatalf("len(models) = %d, want 1", len(models))
		}
		m := models[0]
		if m.ID != "kimi-cn/kimi-1218-preview" {
			t.Errorf("ID = %q, want kimi-cn/kimi-1218-preview", m.ID)
		}
		if m.DisplayName != "kimi-1218-preview" {
			t.Errorf("DisplayName = %q, want kimi-1218-preview", m.DisplayName)
		}
		if !slices.Equal(m.EffortLevels, []string{"low", "high", "max"}) {
			t.Errorf("EffortLevels = %v, want [low high max]", m.EffortLevels)
		}
		if m.DefaultEffort == nil || *m.DefaultEffort != "max" {
			t.Errorf("DefaultEffort = %v, want max", m.DefaultEffort)
		}
	})

	t.Run("models schema", func(t *testing.T) {
		raw := json.RawMessage(`{
			"models": [
				{
					"id": "kimi-k2.5",
					"name": "Kimi K2.5",
					"is_default": true,
					"thinking_efforts": ["low", "high"],
					"default_thinking_effort": "high"
				}
			]
		}`)
		models, err := parseKimiKapModels(raw)
		if err != nil {
			t.Fatalf("parseKimiKapModels: %v", err)
		}
		if len(models) != 1 {
			t.Fatalf("len(models) = %d, want 1", len(models))
		}
		m := models[0]
		if m.ID != "kimi-k2.5" || m.DisplayName != "Kimi K2.5" || !m.IsDefault {
			t.Errorf("unexpected model: %+v", m)
		}
		if !slices.Equal(m.EffortLevels, []string{"low", "high"}) {
			t.Errorf("EffortLevels = %v, want [low high]", m.EffortLevels)
		}
		if m.DefaultEffort == nil || *m.DefaultEffort != "high" {
			t.Errorf("DefaultEffort = %v, want high", m.DefaultEffort)
		}
	})
}

func TestHasRequiredKapCapabilities(t *testing.T) {
	realKimi210Meta := json.RawMessage(`{
		"kimi_agent_protocol_version": "1.0.0",
		"server_version": "2.10.1",
		"capabilities": {
			"websocket": true,
			"file_upload": true,
			"feedback": true,
			"fs_query": true,
			"mcp": true,
			"tasks": true,
			"interactions_list": true,
			"session_wait": true,
			"agent_close": true,
			"session_continue": true
		}
	}`)
	if !HasRequiredKapCapabilities(realKimi210Meta) {
		t.Fatalf("expected real kimi 2.10.1 /api/v1/meta capabilities to be accepted")
	}
	missingTasks := json.RawMessage(`{"capabilities":{"websocket":true,"tasks":false}}`)
	if HasRequiredKapCapabilities(missingTasks) {
		t.Fatalf("expected missing tasks capability to be rejected")
	}
	missingWS := json.RawMessage(`{"capabilities":{"websocket":false,"tasks":true}}`)
	if HasRequiredKapCapabilities(missingWS) {
		t.Fatalf("expected missing websocket capability to be rejected")
	}
}

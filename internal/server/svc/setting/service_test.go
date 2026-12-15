package setting

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestSettingAndProviderIsolated(t *testing.T) {
	home := t.TempDir()
	svc := Open(context.Background(), Deps{
		Home:             home,
		WorkRoot:         filepath.Join(home, "work"),
		Version:          "0.9.0-test",
		Clock:            kitcore.NewManualClock(1_735_000_000_000),
		EnvDeepSeekKey:   "sk-env-secret-999999",
		EnvGitHubToken:   "ghp_envtoken999999",
		StorageBackendID: "memory",
	})
	prov := NewProvider(svc)

	en := protocol.LocaleEn
	key := "sk-test-secret-key-1234567890"
	st, apiErr := svc.Update(protocol.SettingsUpdate{
		Locale:         &en,
		DeepseekApiKey: &key,
	})
	if apiErr != nil {
		t.Fatalf("setting update: %v", apiErr)
	}
	if st.Locale != protocol.LocaleEn {
		t.Fatalf("locale = %q, want en", st.Locale)
	}
	if st.DeepseekApiKey.Hint == nil || strings.Contains(*st.DeepseekApiKey.Hint, "secret-key") {
		t.Fatalf("deepseek hint leaked or missing: %v", st.DeepseekApiKey.Hint)
	}

	ps := prov.Get()
	if len(ps.Connections) == 0 {
		t.Fatalf("expected default provider connections")
	}
	if _, apiErr := prov.Verify(context.Background(), protocol.ProviderVerifyRequest{Connection: ps.Connections[0].Id}); apiErr != nil {
		t.Fatalf("provider verify: %v", apiErr)
	}

	// Reload from settings.json on disk.
	reloaded := Open(context.Background(), Deps{Home: home, WorkRoot: filepath.Join(home, "work"), Version: "0.9.0-test"})
	if reloaded.Get().Locale != protocol.LocaleEn {
		t.Fatalf("expected persisted locale en, got %q", reloaded.Get().Locale)
	}
}

func TestDeepSeekKeyResolvedFromProviderConnectionsAndExcludesMoss(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("MOSS_API_KEY", "")
	home := t.TempDir()
	svc := Open(context.Background(), Deps{
		Home:     home,
		WorkRoot: filepath.Join(home, "work"),
		Version:  "0.9.0-test",
		Clock:    kitcore.NewManualClock(1_735_000_000_000),
	})
	prov := NewProvider(svc)

	// 1. Configuring ONLY MOSS must NOT mark chat/orchestrator ready or populate DeepSeek key.
	mossKey := "sk-moss-only-123456"
	ps, apiErr := prov.Update(protocol.ProviderUpdate{
		Connections: []protocol.ProviderConnectionUpdate{
			{Id: "deepseek", Name: "DeepSeek", Adapter: protocol.ProviderConnectionAdapterDeepSeek, Enabled: true},
			{Id: "moss", Name: "MOSS", Adapter: protocol.ProviderConnectionAdapterMoss, Enabled: true, Key: protocol.OptionalNullableString{Set: true, Value: &mossKey}},
		},
	})
	if apiErr != nil {
		t.Fatalf("provider update moss only: %v", apiErr)
	}
	if ps.Chat.Ready {
		t.Fatalf("expected chat NOT ready when only MOSS key is configured")
	}
	if svc.Get().Readiness[protocol.FeatureOrchestrator].Ready {
		t.Fatalf("expected orchestrator readiness false when only MOSS key is configured")
	}
	if got := svc.EffectiveDeepSeekKey(); got != "" {
		t.Fatalf("EffectiveDeepSeekKey = %q, want empty", got)
	}

	// 2. Saving a DeepSeek key via ProviderService.Update must be visible to EffectiveDeepSeekKey and SettingsStatus.
	dsKey := "sk-deepseek-live-abcdef"
	ps, apiErr = prov.Update(protocol.ProviderUpdate{
		Revision: ps.Revision,
		Connections: []protocol.ProviderConnectionUpdate{
			{Id: "deepseek", Name: "DeepSeek", Adapter: protocol.ProviderConnectionAdapterDeepSeek, Enabled: true, Key: protocol.OptionalNullableString{Set: true, Value: &dsKey}},
			{Id: "moss", Name: "MOSS", Adapter: protocol.ProviderConnectionAdapterMoss, Enabled: true},
		},
	})
	if apiErr != nil {
		t.Fatalf("provider update deepseek: %v", apiErr)
	}
	if !ps.Chat.Ready {
		t.Fatalf("expected chat ready after setting DeepSeek connection key")
	}
	if got := svc.EffectiveDeepSeekKey(); got != dsKey {
		t.Fatalf("EffectiveDeepSeekKey = %q, want %q", got, dsKey)
	}
	if st := svc.Get(); st.DeepseekApiKey.Hint == nil || *st.DeepseekApiKey.Hint != "sk-...def" {
		t.Fatalf("unexpected SettingsStatus.DeepseekApiKey: %+v", st.DeepseekApiKey)
	}

	// Verify connection, then rotate key -> stale Verification must reset.
	ps, apiErr = prov.Verify(context.Background(), protocol.ProviderVerifyRequest{Connection: "deepseek", Revision: ps.Revision})
	if apiErr != nil {
		t.Fatalf("verify deepseek: %v", apiErr)
	}
	if ps.Connections[0].Verification == nil || ps.Connections[0].Verification.Status != protocol.ProviderVerificationStatusVerified {
		t.Fatalf("expected verified status, got %+v", ps.Connections[0].Verification)
	}
	dsKey2 := "sk-deepseek-rotated-xyz999"
	ps, apiErr = prov.Update(protocol.ProviderUpdate{
		Revision: ps.Revision,
		Connections: []protocol.ProviderConnectionUpdate{
			{Id: "deepseek", Name: "DeepSeek", Adapter: protocol.ProviderConnectionAdapterDeepSeek, Enabled: true, Key: protocol.OptionalNullableString{Set: true, Value: &dsKey2}},
			{Id: "moss", Name: "MOSS", Adapter: protocol.ProviderConnectionAdapterMoss, Enabled: true},
		},
	})
	if apiErr != nil {
		t.Fatalf("provider rotate deepseek: %v", apiErr)
	}
	if ps.Connections[0].Verification != nil {
		t.Fatalf("expected stale verification cleared after key change, got %+v", ps.Connections[0].Verification)
	}
	if got := svc.EffectiveDeepSeekKey(); got != dsKey2 {
		t.Fatalf("EffectiveDeepSeekKey after rotate = %q, want %q", got, dsKey2)
	}

	// 3. Clearing the DeepSeek key via ProviderService.Update must clear EffectiveDeepSeekKey and chat readiness.
	ps, apiErr = prov.Update(protocol.ProviderUpdate{
		Revision: ps.Revision,
		Connections: []protocol.ProviderConnectionUpdate{
			{Id: "deepseek", Name: "DeepSeek", Adapter: protocol.ProviderConnectionAdapterDeepSeek, Enabled: true, Key: protocol.OptionalNullableString{Set: true, Value: nil}},
			{Id: "moss", Name: "MOSS", Adapter: protocol.ProviderConnectionAdapterMoss, Enabled: true},
		},
	})
	if apiErr != nil {
		t.Fatalf("provider clear deepseek: %v", apiErr)
	}
	if ps.Chat.Ready || svc.EffectiveDeepSeekKey() != "" {
		t.Fatalf("expected chat unready and empty key after clear, got ready=%v key=%q", ps.Chat.Ready, svc.EffectiveDeepSeekKey())
	}
}

func TestProviderRoutingMultiVendorBaseURLWebSearchAndSceneFallback(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("MOSS_API_KEY", "")
	t.Setenv("TAVILY_API_KEY", "")
	t.Setenv("VIBEVALLEY_SEARCH_API_KEY", "")

	home := t.TempDir()
	svc := Open(context.Background(), Deps{
		Home:       home,
		WorkRoot:   filepath.Join(home, "work"),
		Version:    "0.9.0-test",
		Clock:      kitcore.NewManualClock(1_735_000_000_000),
		EnvMossKey: "sk-moss-env-9999",
	})
	prov := NewProvider(svc)

	// 1. Verify MOSS with env key succeeds and MOSS SceneAccount falls back to canonical valid models.
	ps, apiErr := prov.Verify(context.Background(), protocol.ProviderVerifyRequest{Connection: "moss"})
	if apiErr != nil {
		t.Fatalf("verify moss env: %v", apiErr)
	}
	if acc, ok := prov.SceneAccount(protocol.ProviderSceneImage); !ok || acc.Model != protocol.ImageModels[0] {
		t.Fatalf("expected MOSS image fallback account with %q, got ok=%v acc=%+v", protocol.ImageModels[0], ok, acc)
	}
	if acc, ok := prov.SceneAccount(protocol.ProviderSceneSpeech); !ok || acc.Model != protocol.SpeechModels[0] {
		t.Fatalf("expected MOSS speech fallback account with %q, got ok=%v acc=%+v", protocol.SpeechModels[0], ok, acc)
	}

	// 2. Configure custom-BaseURL OpenAI + Anthropic + disabled DeepSeek + custom MOSS BaseURL + WebSearch.
	dsKey := "sk-ds-old-1111"
	_, apiErr = svc.Update(protocol.SettingsUpdate{DeepseekApiKey: &dsKey})
	if apiErr != nil {
		t.Fatalf("legacy deepseek update: %v", apiErr)
	}
	openaiKey := "sk-openai-live-2222"
	openaiBase := "https://proxy.example.com/v1"
	anthKey := "sk-anth-live-3333"
	mossBase := "https://moss-proxy.example.com/v1"
	wsKey := "tvly-secret-4444"
	ps, apiErr = prov.Update(protocol.ProviderUpdate{
		Revision: ps.Revision,
		Connections: []protocol.ProviderConnectionUpdate{
			{Id: "deepseek", Name: "DeepSeek", Adapter: protocol.ProviderConnectionAdapterDeepSeek, Enabled: false},
			{Id: "openai", Name: "OpenAI", Adapter: protocol.ProviderConnectionAdapterOpenAi, Enabled: true, Key: protocol.SetString(openaiKey), BaseUrl: protocol.SetString(openaiBase)},
			{Id: "anthropic", Name: "Anthropic", Adapter: protocol.ProviderConnectionAdapterAnthropic, Enabled: true, Key: protocol.SetString(anthKey)},
			{Id: "moss", Name: "MOSS", Adapter: protocol.ProviderConnectionAdapterMoss, Enabled: true, BaseUrl: protocol.SetString(mossBase)},
		},
		Orchestrator: &protocol.ProviderBinding{Connection: "openai", Model: "gpt-4.1"},
		ScenePolicies: []protocol.ProviderScenePolicy{
			{
				Scene:     protocol.ProviderSceneOrchestrator,
				WebSearch: new(true),
				Fallbacks: []protocol.ProviderBinding{{Connection: "anthropic", Model: "claude-sonnet-4-20250514"}},
			},
		},
		WebSearch: &protocol.WebSearchUpdate{
			Engine: protocol.WebSearchEngineTavily,
			Key:    protocol.SetString(wsKey),
		},
	})
	if apiErr != nil {
		t.Fatalf("provider update multi-vendor: %v", apiErr)
	}

	// Disabling DeepSeek must clear legacy DeepSeekAPIKey.
	if got := svc.EffectiveDeepSeekKey(); got != "" {
		t.Fatalf("expected disabled deepseek to clear EffectiveDeepSeekKey, got %q", got)
	}
	if !svc.HasChatKey() {
		t.Fatalf("expected HasChatKey true with OpenAI/Anthropic enabled")
	}

	// Multi-vendor chat routing honors Orchestrator binding, custom BaseURL, failover, and WebSearch policy.
	plan := prov.ResolveChatPlan("")
	if !plan.WebSearch {
		t.Fatalf("expected plan.WebSearch=true from ScenePolicies")
	}
	if len(plan.Targets) < 2 {
		t.Fatalf("expected primary + fallback targets, got %+v", plan.Targets)
	}
	if plan.Targets[0].Endpoint.BaseURL != openaiBase || plan.Targets[0].Model != "gpt-4.1" {
		t.Fatalf("unexpected primary target: %+v", plan.Targets[0])
	}
	if plan.Targets[1].Model != "claude-sonnet-4-20250514" {
		t.Fatalf("unexpected fallback target: %+v", plan.Targets[1])
	}
	if def := prov.DefaultChatModel(); def != "gpt-4.1" {
		t.Fatalf("DefaultChatModel = %q, want gpt-4.1", def)
	}

	// MOSS SceneAccount propagates custom BaseURL.
	if acc, ok := prov.SceneAccount(protocol.ProviderSceneImage); !ok || acc.BaseURL != mossBase {
		t.Fatalf("expected MOSS SceneAccount BaseURL=%q, got ok=%v acc=%+v", mossBase, ok, acc)
	}

	// WebSearch settings read from ProviderService.
	ws := prov.EffectiveWebSearch()
	if ws.Engine != "tavily" || ws.APIKey != wsKey {
		t.Fatalf("unexpected EffectiveWebSearch: %+v", ws)
	}

	// ActiveSecrets includes all provider + websearch + env MOSS keys for MCP scrubbing.
	secrets := svc.ActiveSecrets()
	for _, want := range []string{openaiKey, anthKey, wsKey, "sk-moss-env-9999"} {
		found := false
		for _, got := range secrets {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected ActiveSecrets to contain %q, got %v", want, secrets)
		}
	}
}

func TestProviderVerificationFollowsCredentials(t *testing.T) {
	home := t.TempDir()
	svc := Open(context.Background(), Deps{Home: home, WorkRoot: filepath.Join(home, "work"), Version: "test"})
	p := NewProvider(svc)
	conn := protocol.ProviderConnectionUpdate{Id: "deepseek", Name: "DeepSeek", Adapter: protocol.ProviderConnectionAdapterDeepSeek, Enabled: true, Key: protocol.SetString("fixture-value")}
	update := func(verified bool) {
		t.Helper()
		result, err := p.Update(protocol.ProviderUpdate{Connections: []protocol.ProviderConnectionUpdate{conn}})
		if err != nil || len(result.Connections) != 1 {
			t.Fatal("provider update did not return one connection")
		}
		if (result.Connections[0].Verification != nil) != verified {
			t.Fatalf("verification retained, want %t", verified)
		}
	}
	verify := func() {
		t.Helper()
		if _, err := p.Verify(context.Background(), protocol.ProviderVerifyRequest{Connection: conn.Id}); err != nil {
			t.Fatal(err)
		}
	}
	update(false)
	verify()
	conn.Name = "Display name"
	update(true)
	conn.Key = protocol.SetString("replacement")
	update(false)
	verify()
	conn.Key = protocol.KeepString()
	conn.BaseUrl = protocol.SetString("https://example.invalid")
	update(false)
	verify()
	conn.BaseUrl = protocol.KeepString()
	conn.Adapter = protocol.ProviderConnectionAdapterOpenAi
	update(false)
	verify()
	conn.Key = protocol.ClearString()
	update(false)
}

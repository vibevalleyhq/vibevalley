package setting

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
	if len(ps.Providers) == 0 {
		t.Fatalf("expected default providers")
	}
	if _, apiErr := prov.Verify(context.Background(), protocol.ProviderVerifyRequest{Provider: ps.Providers[0].Id}); apiErr != nil {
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
		Providers: []protocol.ProviderItemUpdate{
			{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek, Enabled: true},
			{Id: "moss", Name: "MOSS", Kind: protocol.ProviderKindMoss, Enabled: true, Key: protocol.OptionalNullableString{Set: true, Value: &mossKey}},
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
		Providers: []protocol.ProviderItemUpdate{
			{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek, Enabled: true, Key: protocol.OptionalNullableString{Set: true, Value: &dsKey}},
			{Id: "moss", Name: "MOSS", Kind: protocol.ProviderKindMoss, Enabled: true},
		},
	})
	if apiErr != nil {
		t.Fatalf("provider update deepseek: %v", apiErr)
	}
	if !ps.Chat.Ready {
		t.Fatalf("expected chat ready after setting DeepSeek provider key")
	}
	if got := svc.EffectiveDeepSeekKey(); got != dsKey {
		t.Fatalf("EffectiveDeepSeekKey = %q, want %q", got, dsKey)
	}
	if st := svc.Get(); st.DeepseekApiKey.Hint == nil || *st.DeepseekApiKey.Hint != "sk-...def" {
		t.Fatalf("unexpected SettingsStatus.DeepseekApiKey: %+v", st.DeepseekApiKey)
	}

	// Verify provider, then rotate key -> stale Verification must reset.
	ps, apiErr = prov.Verify(context.Background(), protocol.ProviderVerifyRequest{Provider: "deepseek", Revision: ps.Revision})
	if apiErr != nil {
		t.Fatalf("verify deepseek: %v", apiErr)
	}
	if ps.Providers[0].Verification == nil || ps.Providers[0].Verification.Status != protocol.ProviderVerificationStatusVerified {
		t.Fatalf("expected verified status, got %+v", ps.Providers[0].Verification)
	}
	dsKey2 := "sk-deepseek-rotated-xyz999"
	ps, apiErr = prov.Update(protocol.ProviderUpdate{
		Revision: ps.Revision,
		Providers: []protocol.ProviderItemUpdate{
			{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek, Enabled: true, Key: protocol.OptionalNullableString{Set: true, Value: &dsKey2}},
			{Id: "moss", Name: "MOSS", Kind: protocol.ProviderKindMoss, Enabled: true},
		},
	})
	if apiErr != nil {
		t.Fatalf("provider rotate deepseek: %v", apiErr)
	}
	if ps.Providers[0].Verification != nil {
		t.Fatalf("expected stale verification cleared after key change, got %+v", ps.Providers[0].Verification)
	}
	if got := svc.EffectiveDeepSeekKey(); got != dsKey2 {
		t.Fatalf("EffectiveDeepSeekKey after rotate = %q, want %q", got, dsKey2)
	}

	// 3. Clearing the DeepSeek key via ProviderService.Update must clear EffectiveDeepSeekKey and chat readiness.
	ps, apiErr = prov.Update(protocol.ProviderUpdate{
		Revision: ps.Revision,
		Providers: []protocol.ProviderItemUpdate{
			{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek, Enabled: true, Key: protocol.OptionalNullableString{Set: true, Value: nil}},
			{Id: "moss", Name: "MOSS", Kind: protocol.ProviderKindMoss, Enabled: true},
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
	ps, apiErr := prov.Verify(context.Background(), protocol.ProviderVerifyRequest{Provider: "moss"})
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
		Providers: []protocol.ProviderItemUpdate{
			{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek, Enabled: false},
			{Id: "openai", Name: "OpenAI", Kind: protocol.ProviderKindOpenAi, Enabled: true, Key: protocol.SetString(openaiKey), BaseUrl: protocol.SetString(openaiBase)},
			{Id: "anthropic", Name: "Anthropic", Kind: protocol.ProviderKindAnthropic, Enabled: true, Key: protocol.SetString(anthKey)},
			{Id: "moss", Name: "MOSS", Kind: protocol.ProviderKindMoss, Enabled: true, BaseUrl: protocol.SetString(mossBase)},
		},
		Orchestrator: &protocol.ProviderBinding{Provider: "openai", Model: "gpt-4.1"},
		ScenePolicies: []protocol.ProviderScenePolicy{
			{
				Scene:     protocol.ProviderSceneOrchestrator,
				WebSearch: new(true),
				Fallbacks: []protocol.ProviderBinding{{Provider: "anthropic", Model: "claude-sonnet-4-20250514"}},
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
	if def := prov.DefaultChatModel(); def != "openai/gpt-4.1" {
		t.Fatalf("DefaultChatModel = %q, want openai/gpt-4.1", def)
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
	item := protocol.ProviderItemUpdate{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek, Enabled: true, Key: protocol.SetString("fixture-value")}
	update := func(verified bool) {
		t.Helper()
		result, err := p.Update(protocol.ProviderUpdate{Providers: []protocol.ProviderItemUpdate{item}})
		if err != nil || len(result.Providers) != 1 {
			t.Fatal("provider update did not return one provider")
		}
		if (result.Providers[0].Verification != nil) != verified {
			t.Fatalf("verification retained, want %t", verified)
		}
	}
	verify := func() {
		t.Helper()
		if _, err := p.Verify(context.Background(), protocol.ProviderVerifyRequest{Provider: item.Id}); err != nil {
			t.Fatal(err)
		}
	}
	update(false)
	verify()
	item.Name = "Display name"
	update(true)
	item.Key = protocol.SetString("replacement")
	update(false)
	verify()
	item.Key = protocol.KeepString()
	item.BaseUrl = protocol.SetString("https://example.invalid")
	update(false)
	verify()
	item.BaseUrl = protocol.KeepString()
	item.Kind = protocol.ProviderKindOpenAi
	update(false)
	verify()
	item.Key = protocol.ClearString()
	update(false)
}

func TestProviderLiveDiscoveryCustomModelsAndVivianUnifiedList(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("MOSS_API_KEY", "")

	// Mock OpenAI-compatible custom endpoint returning chat + embedding models.
	authOK := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if !authOK || r.Header.Get("Authorization") != "Bearer sk-custom-live" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid token"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[
			{"id":"claude-opus-4-6","owned_by":"relay","context_length":200000},
			{"id":"gpt-5.4","owned_by":"relay","context_length":400000},
			{"id":"text-embedding-3-large","owned_by":"relay"}
		]}`))
	}))
	defer srv.Close()

	home := t.TempDir()
	svc := Open(context.Background(), Deps{
		Home:     home,
		WorkRoot: filepath.Join(home, "work"),
		Version:  "test",
		Clock:    kitcore.NewManualClock(1_735_000_000_000),
	})
	prov := NewProvider(svc).WithLiveDiscovery(srv.Client())

	customBase := srv.URL + "/v1"
	ps, apiErr := prov.Update(protocol.ProviderUpdate{
		Providers: []protocol.ProviderItemUpdate{
			{Id: "custom", Name: "Relay Hub", Kind: protocol.ProviderKindCustomOpenAi, Enabled: true, Key: protocol.SetString("sk-custom-live"), BaseUrl: protocol.SetString(customBase)},
			{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek, Enabled: true, Key: protocol.SetString("sk-ds-1234")},
		},
		Orchestrator: &protocol.ProviderBinding{Provider: "custom", Model: "claude-opus-4-6"},
	})
	if apiErr != nil {
		t.Fatalf("update custom+deepseek: %v", apiErr)
	}

	// Verify custom endpoint -> discovers chat models and skips pure embeddings.
	ps, apiErr = prov.Verify(context.Background(), protocol.ProviderVerifyRequest{Provider: "custom", Revision: ps.Revision})
	if apiErr != nil {
		t.Fatalf("verify custom: %v", apiErr)
	}
	var customProv protocol.Provider
	for _, item := range ps.Providers {
		if item.Id == "custom" {
			customProv = item
		}
	}
	if customProv.Verification == nil || customProv.Verification.Status != protocol.ProviderVerificationStatusVerified {
		t.Fatalf("expected custom verified, got %+v", customProv.Verification)
	}
	if len(customProv.Models) != 2 || customProv.Models[0].Id != "claude-opus-4-6" || customProv.Models[1].Id != "gpt-5.4" {
		t.Fatalf("unexpected discovered models: %+v", customProv.Models)
	}

	// Manually add a custom model and ensure re-verify preserves it alongside discovered models.
	customWithManual := append([]protocol.ProviderModel(nil), customProv.Models...)
	customWithManual = append(customWithManual, protocol.ProviderModel{Id: "my-private-model", Owner: "custom"})
	ps, apiErr = prov.Update(protocol.ProviderUpdate{
		Revision: ps.Revision,
		Providers: []protocol.ProviderItemUpdate{
			{Id: "custom", Name: "Relay Hub", Kind: protocol.ProviderKindCustomOpenAi, Enabled: true, Models: &customWithManual},
			{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek, Enabled: true},
		},
		Orchestrator: &protocol.ProviderBinding{Provider: "custom", Model: "claude-opus-4-6"},
	})
	if apiErr != nil {
		t.Fatalf("update manual model: %v", apiErr)
	}
	ps, apiErr = prov.Verify(context.Background(), protocol.ProviderVerifyRequest{Provider: "custom", Revision: ps.Revision})
	if apiErr != nil {
		t.Fatalf("re-verify custom: %v", apiErr)
	}

	// Vivian ListChatModels returns "<providerID>/<model>" with "<ProviderName> · <ModelName>" and Primary Chat marked IsDefault.
	chatModels := prov.ListChatModels()
	if len(chatModels) < 5 {
		t.Fatalf("expected custom(3) + deepseek(2) models, got %+v", chatModels)
	}
	if chatModels[0].ID != "custom/claude-opus-4-6" || chatModels[0].DisplayName != "Relay Hub · claude-opus-4-6" || !chatModels[0].IsDefault {
		t.Fatalf("expected primary chat model first & default, got %+v", chatModels[0])
	}
	foundPrivate := false
	foundDS := false
	for _, m := range chatModels {
		if m.ID == "custom/my-private-model" && m.DisplayName == "Relay Hub · my-private-model" {
			foundPrivate = true
		}
		if m.ID == "deepseek/deepseek-chat" && m.DisplayName == "DeepSeek · DeepSeek Chat" {
			foundDS = true
		}
	}
	if !foundPrivate || !foundDS {
		t.Fatalf("missing expected provider-qualified models in %+v", chatModels)
	}
	if def := prov.DefaultChatModel(); def != "custom/claude-opus-4-6" {
		t.Fatalf("DefaultChatModel = %q, want custom/claude-opus-4-6", def)
	}

	// Rejecting key with 401 marks VerificationFailed with upstream error.
	authOK = false
	ps, apiErr = prov.Verify(context.Background(), protocol.ProviderVerifyRequest{Provider: "custom", Revision: ps.Revision})
	if apiErr != nil {
		t.Fatalf("verify 401 rpc err: %v", apiErr)
	}
	if ps.Providers[0].Verification == nil || ps.Providers[0].Verification.Status != protocol.ProviderVerificationStatusFailed {
		t.Fatalf("expected failed verification on 401, got %+v", ps.Providers[0].Verification)
	}

	// Tail lookup populates EffortLevels for 3-level relay model IDs (e.g. custom/openai/gpt-4.1).
	relayWith3Level := []protocol.ProviderModel{{Id: "openai/gpt-4.1", Owner: "custom", Capabilities: []protocol.ModelCapability{protocol.ModelCapabilityChat}}}
	ps, apiErr = prov.Update(protocol.ProviderUpdate{
		Revision: ps.Revision,
		Providers: []protocol.ProviderItemUpdate{
			{Id: "custom", Name: "Relay Hub", Kind: protocol.ProviderKindCustomOpenAi, Enabled: true, Models: &relayWith3Level},
			{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek, Enabled: true},
		},
		Orchestrator: &protocol.ProviderBinding{Provider: "custom", Model: "openai/gpt-4.1"},
	})
	if apiErr != nil {
		t.Fatalf("update 3-level model: %v", apiErr)
	}
	threeLevelModels := prov.ListChatModels()
	if len(threeLevelModels) == 0 || threeLevelModels[0].ID != "custom/openai/gpt-4.1" || threeLevelModels[0].DisplayName != "Relay Hub · openai/gpt-4.1" || len(threeLevelModels[0].EffortLevels) == 0 {
		t.Fatalf("expected 3-level model with tail effort levels, got %+v", threeLevelModels)
	}

	// Reject provider IDs containing '/' or duplicates.
	if _, err := prov.Update(protocol.ProviderUpdate{
		Revision: ps.Revision,
		Providers: []protocol.ProviderItemUpdate{
			{Id: "bad/relay", Name: "Bad", Kind: protocol.ProviderKindCustomOpenAi, Enabled: true},
		},
	}); err == nil || err.BizCode != protocol.BizCodeInvalidInput {
		t.Fatalf("expected invalid input for provider id with '/', got %+v", err)
	}

	// Custom OpenAI without endpoint URL must fail Verify with missing endpoint URL and not route to api.openai.com.
	ps, apiErr = prov.Update(protocol.ProviderUpdate{
		Revision: ps.Revision,
		Providers: []protocol.ProviderItemUpdate{
			{Id: "custom-no-url", Name: "No URL Relay", Kind: protocol.ProviderKindCustomOpenAi, Enabled: true, Key: protocol.SetString("sk-no-url")},
			{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek, Enabled: true},
		},
		Orchestrator: &protocol.ProviderBinding{Provider: "custom", Model: "openai/gpt-4.1"},
	})
	if apiErr != nil {
		t.Fatalf("update custom-no-url: %v", apiErr)
	}
	// Removing "custom" must automatically prune stale Orchestrator binding pointing to it.
	if ps.Orchestrator != nil {
		t.Fatalf("expected stale orchestrator binding pruned after removing custom, got %+v", ps.Orchestrator)
	}
	ps, apiErr = prov.Verify(context.Background(), protocol.ProviderVerifyRequest{Provider: "custom-no-url", Revision: ps.Revision})
	if apiErr != nil {
		t.Fatalf("verify custom-no-url rpc err: %v", apiErr)
	}
	if ps.Providers[0].Verification == nil || ps.Providers[0].Verification.Status != protocol.ProviderVerificationStatusFailed || ps.Providers[0].Verification.Error == nil || *ps.Providers[0].Verification.Error != "missing endpoint URL" {
		t.Fatalf("expected missing endpoint URL verification error, got %+v", ps.Providers[0].Verification)
	}
}

func TestSingleCanonicalDeepSeekKeyStampSymmetryAndReadOnlyGet(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("MOSS_API_KEY", "")
	home := t.TempDir()
	var (
		mu     sync.Mutex
		bumped []protocol.DomainStampKind
	)
	svc := Open(context.Background(), Deps{
		Home:     home,
		WorkRoot: filepath.Join(home, "work"),
		Version:  "test",
		Clock:    kitcore.NewManualClock(1_735_000_000_000),
		BumpDomain: func(kinds ...protocol.DomainStampKind) {
			mu.Lock()
			bumped = append(bumped, kinds...)
			mu.Unlock()
		},
	})
	prov := NewProvider(svc)

	// Concurrent ProviderService.Get() calls use RLock without lazy mutation.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			st := prov.Get()
			if len(st.Providers) != 2 {
				t.Errorf("expected 2 eagerly initialized providers, got %d", len(st.Providers))
			}
		})
	}
	wg.Wait()

	// Updating DeepseekApiKey writes straight to Providers.Items with no shadow deepseekApiKey on disk.
	dsKey := "sk-single-source-123456"
	if _, apiErr := svc.Update(protocol.SettingsUpdate{DeepseekApiKey: &dsKey}); apiErr != nil {
		t.Fatalf("setting update: %v", apiErr)
	}
	raw, err := os.ReadFile(filepath.Join(home, "settings.json"))
	if err != nil {
		t.Fatalf("read settings.json: %v", err)
	}
	if strings.Contains(string(raw), `"deepseekApiKey"`) {
		t.Fatalf("shadow deepseekApiKey field must not be persisted: %s", string(raw))
	}

	// ProviderService.Update must bump both StampProviders and StampSettings.
	mu.Lock()
	bumped = nil
	mu.Unlock()
	dsKey2 := "sk-single-source-789012"
	if _, apiErr := prov.Update(protocol.ProviderUpdate{
		Providers: []protocol.ProviderItemUpdate{
			{Id: "deepseek", Name: "DeepSeek", Kind: protocol.ProviderKindDeepSeek, Enabled: true, Key: protocol.SetString(dsKey2)},
			{Id: "moss", Name: "MOSS", Kind: protocol.ProviderKindMoss, Enabled: true},
		},
	}); apiErr != nil {
		t.Fatalf("provider update: %v", apiErr)
	}
	mu.Lock()
	gotStamps := append([]protocol.DomainStampKind(nil), bumped...)
	mu.Unlock()
	if !slices.Contains(gotStamps, protocol.StampProviders) || !slices.Contains(gotStamps, protocol.StampSettings) {
		t.Fatalf("expected ProviderService.Update to bump both StampProviders and StampSettings, got %v", gotStamps)
	}

	// NormalizeConnectorOutboxSettings clamps bounds canonically.
	norm := NormalizeConnectorOutboxSettings(protocol.ConnectorOutboxSettings{AutoDropExcess: true, MaxPending: 99999, MaxAgeHours: -5})
	if norm.MaxPending != 5000 || norm.MaxAgeHours != 0 || !norm.AutoDropExcess {
		t.Fatalf("unexpected normalized outbox settings: %+v", norm)
	}
}

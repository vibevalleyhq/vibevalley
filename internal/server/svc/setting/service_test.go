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

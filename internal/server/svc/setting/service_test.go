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

package agent

import (
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestRuntimeSettingsFailedWriteKeepsConfirmedState(t *testing.T) {
	svc, db, _, _, _ := openTestAgentService(t)
	if _, err := svc.RuntimeSettingUpdate(t.Context(), protocol.RuntimeSettingUpdateInput{Id: "codex", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RuntimeSettingUpdate(t.Context(), protocol.RuntimeSettingUpdateInput{Id: "codex", Enabled: false}); err == nil {
		t.Fatal("expected write to a closed test store to fail")
	}
	if !svc.runtimeSettings["codex"].Enabled {
		t.Fatal("an uncommitted disable leaked into runtime.list")
	}
}

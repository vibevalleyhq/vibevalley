package voice

import (
	"context"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/servertest"
)

func TestVoiceWorkflowIsolated(t *testing.T) {
	ctx := context.Background()
	var synced protocol.SliceMask
	svc := New(Deps{
		Readiness: func() map[protocol.Feature]protocol.Readiness {
			return map[protocol.Feature]protocol.Readiness{
				protocol.FeatureLive: {Ready: true},
			}
		},
		Port: servertest.NewFakeVoicePort(),
		SyncSlices: func(_ context.Context, mask protocol.SliceMask) {
			synced |= mask
		},
	})

	if apiErr := svc.Start(ctx, "orchestrator"); apiErr != nil {
		t.Fatalf("voice start: %v", apiErr)
	}
	if synced&protocol.SliceMaskInbox == 0 {
		t.Fatalf("expected Start to sync SliceMaskInbox")
	}
	if st, _ := svc.State(); st != protocol.CallStateLive {
		t.Fatalf("voice state = %q, want live", st)
	}
	if apiErr := svc.Start(ctx, "orchestrator"); apiErr == nil {
		t.Fatalf("expected double Start to be rejected")
	}
	if err := svc.Stop(ctx, "done"); err != nil {
		t.Fatalf("voice stop: %v", err)
	}
	if st, _ := svc.State(); st != protocol.CallStateIdle {
		t.Fatalf("voice state after stop = %q, want idle", st)
	}
	if v, apiErr := svc.VerifyMoss(ctx); apiErr != nil || v.Problem != "" {
		t.Fatalf("VerifyMoss unexpected: %+v err=%v", v, apiErr)
	}
}

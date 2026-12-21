package media

import (
	"context"
	"sync"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type stubVoiceCallPort struct {
	mu    sync.Mutex
	state protocol.CallState
}

func (p *stubVoiceCallPort) StartCall(_ context.Context, _ string) error {
	p.mu.Lock()
	p.state = protocol.CallStateLive
	p.mu.Unlock()
	return nil
}

func (p *stubVoiceCallPort) StopCall(_ context.Context, _ string) error {
	p.mu.Lock()
	p.state = protocol.CallStateIdle
	p.mu.Unlock()
	return nil
}

func (p *stubVoiceCallPort) State() protocol.CallState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state
}

func TestVoiceWorkflowIsolated(t *testing.T) {
	ctx := context.Background()
	var synced protocol.SliceMask
	svc := NewVoiceService(VoiceDeps{
		Readiness: func() map[protocol.Feature]protocol.Readiness {
			return map[protocol.Feature]protocol.Readiness{
				protocol.FeatureLive: {Ready: true},
			}
		},
		Port: &stubVoiceCallPort{state: protocol.CallStateIdle},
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

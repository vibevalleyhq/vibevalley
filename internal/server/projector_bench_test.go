package server

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
)

func BenchmarkProjectorFlushSessionsAndInbox(b *testing.B) {
	ctx := context.Background()
	home := b.TempDir()
	app, err := CreateAppWithOverrides(ctx, Config{
		Home:     home,
		WorkRoot: filepath.Join(home, "work"),
		Version:  "0.9.0-bench",
		FakeMode: true,
	}, TestOverrides{SkipHomeLock: true})
	if err != nil {
		b.Fatalf("CreateAppWithOverrides: %v", err)
	}
	b.Cleanup(func() { _ = app.Close(ctx) })

	for i := range 40 {
		profile := fmt.Sprintf("agent-%d", i%5)
		sess := &protocol.Session{
			Id:         protocol.SessionId(fmt.Sprintf("sess_bench_%d", i+1)),
			Controller: protocol.SessionControllerUser,
			Name:       fmt.Sprintf("Worker %d", i+1),
			Profile:    &profile,
			Runtime:    "claude",
			Policy:     protocol.ExecutionPolicyDirectCwd(nil, protocol.SessionPermissionModeReadOnly),
			Bindings: []protocol.ContextRef{
				protocol.ContextRefRepository(fmt.Sprintf("repo-%d", i%4)),
			},
			HiredAt: int64(1_700_000_000_000 + i*500),
			Runs:    int64(i%5 + 1),
			Phase:   protocol.NewPhaseResting(),
		}
		if err := app.SQL().Session.Put(ctx, sess, false); err != nil {
			b.Fatalf("Session.Put: %v", err)
		}
	}

	b.Run("ProjectSessionsFlush", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			app.router.d.projector.Flush(ctx, protocol.SliceMaskSessions)
		}
	})

	b.Run("ProjectInboxBuild", func(b *testing.B) {
		owner := actor.SoloOwner()
		var seq int64 = 100
		b.ReportAllocs()
		for b.Loop() {
			seq++
			_ = app.router.d.projector.BuildInboxSliceForActor(ctx, owner, seq)
		}
	})
}

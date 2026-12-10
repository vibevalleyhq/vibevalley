package user

import (
	"context"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

func TestUserServiceIsolatedTeamBootstrapAndAuth(t *testing.T) {
	ctx := context.Background()
	sqlSvc, err := store.OpenService(ctx, t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	var synced protocol.SliceMask
	svc, err := Open(ctx, Deps{
		Repo:     sqlSvc.User,
		Clock:    kitcore.NewManualClock(1_735_000_000_000),
		Version:  "0.9.0-test",
		Channel:  "dev",
		TeamMode: true,
		SyncSlices: func(_ context.Context, mask protocol.SliceMask) {
			synced |= mask
		},
	})
	if err != nil {
		t.Fatalf("Open user service: %v", err)
	}

	st, apiErr := svc.AuthStatus(ctx)
	if apiErr != nil || !st.NeedsBootstrap {
		t.Fatalf("expected NeedsBootstrap=true, got %+v err=%v", st, apiErr)
	}

	boot, apiErr := svc.Bootstrap(ctx, protocol.AuthBootstrapRequest{
		Handle:      "alice",
		DisplayName: "Alice",
		Password:    "strong-pass-1234",
	})
	if apiErr != nil || boot.Token == "" {
		t.Fatalf("Bootstrap failed: %+v err=%v", boot, apiErr)
	}
	if synced&protocol.SliceMaskCollab == 0 {
		t.Fatalf("expected Bootstrap to sync SliceMaskCollab")
	}

	verified, ok := svc.AuthenticateBearerToken(ctx, boot.Token)
	if !ok || verified.Handle != "alice" || verified.Role != protocol.UserRoleOwner {
		t.Fatalf("AuthenticateBearerToken failed: ok=%v tok=%+v", ok, verified)
	}

	ownerCtx := actor.With(ctx, actor.Context{
		UserID:      verified.UserID,
		Handle:      verified.Handle,
		DisplayName: verified.DisplayName,
		Role:        verified.Role,
		TokenID:     verified.TokenID,
		IsTeam:      true,
	})
	me, apiErr := svc.Me(ownerCtx)
	if apiErr != nil || me.Handle != "alice" {
		t.Fatalf("Me failed: %+v err=%v", me, apiErr)
	}
}

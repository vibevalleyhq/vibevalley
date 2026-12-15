package runtimebridge

import (
	"context"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestRuntimeLifecycleEndpointsUnsupportedAndUnknownGracefully(t *testing.T) {
	ctx := context.Background()
	b, err := OpenBridge(ctx, Options{Home: t.TempDir(), FakeMode: true})
	if err != nil {
		t.Fatalf("OpenBridge: %v", err)
	}
	defer b.Close(ctx)

	inst := b.InstallRuntime(ctx, "unknown-rt-xyz", protocol.RuntimeSettings{})
	if inst.Kind != "unsupported" {
		t.Fatalf("InstallRuntime(unknown) = %+v, want unsupported", inst)
	}
	upg := b.UpgradeRuntime(ctx, "unknown-rt-xyz", protocol.RuntimeSettings{})
	if upg.Kind != "unsupported" {
		t.Fatalf("UpgradeRuntime(unknown) = %+v, want unsupported", upg)
	}
	// Built-in vivian runtime cannot be installed/upgraded/logged out as an external CLI.
	vivInst := b.InstallRuntime(ctx, "vivian", protocol.RuntimeSettings{})
	if vivInst.Kind != "already_installed" && vivInst.Kind != "unsupported" {
		t.Fatalf("InstallRuntime(vivian) = %+v, want already_installed or unsupported", vivInst)
	}
	vivUpg := b.UpgradeRuntime(ctx, "vivian", protocol.RuntimeSettings{})
	if vivUpg.Kind != "unsupported" {
		t.Fatalf("UpgradeRuntime(vivian) = %+v, want unsupported", vivUpg)
	}
	loginStatus := b.AuthLoginRuntime(ctx, protocol.RuntimeAuthLoginInput{Id: "claude", Action: "status"}, protocol.RuntimeSettings{}, nil)
	if loginStatus.Kind != "idle" {
		t.Fatalf("AuthLoginRuntime(status) = %+v, want idle", loginStatus)
	}
	loginCancel := b.AuthLoginRuntime(ctx, protocol.RuntimeAuthLoginInput{Id: "claude", Action: "cancel"}, protocol.RuntimeSettings{}, nil)
	if loginCancel.Kind != "cancelled" {
		t.Fatalf("AuthLoginRuntime(cancel) = %+v, want cancelled", loginCancel)
	}
	logoutUnknown := b.AuthLogoutRuntime(ctx, "unknown-rt-xyz", protocol.RuntimeSettings{})
	if logoutUnknown.Kind != "unsupported" {
		t.Fatalf("AuthLogoutRuntime(unknown) = %+v, want unsupported", logoutUnknown)
	}
}

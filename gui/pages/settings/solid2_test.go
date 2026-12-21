package settings

import (
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestSettingsStampsDriveSelectiveReloadWithoutMutexes(t *testing.T) {
	pg, sh, tr := newMigrationHarness(t)
	sh.Navigate("/settings/general")
	tt := myui.NewTester(sh.View, 1280, 900)
	defer tt.Close()
	waitForSettingsAsync(t, tt, func() bool {
		return countOp(tr.ops(), protocol.EndpointSettingGet.Op()) > 0 && pg.extra.profileDisplayName.Peek() == "Alice"
	})

	initialSettingGets := countOp(tr.ops(), protocol.EndpointSettingGet.Op())
	initialProviderGets := countOp(tr.ops(), protocol.EndpointProviderGet.Op())
	if initialSettingGets == 0 {
		t.Fatalf("expected initial setting.get on general tab, got %v", tr.ops())
	}

	// Simulate an external actor (MCP/CLI/Cron) mutating settings and bumping OpsSlice.Stamps.Settings.
	updatedName := "ExternalAlice"
	tr.mu.Lock()
	tr.settings.Profile.DisplayName = &updatedName
	tr.mu.Unlock()

	var bundle protocol.SliceBundle
	bundle.Ops.Seq = 2
	bundle.Ops.Stamps = protocol.DomainStamps{Settings: 1}
	sh.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	sh.BumpSlice(protocol.SliceMaskOps)
	waitForSettingsAsync(t, tt, func() bool {
		return countOp(tr.ops(), protocol.EndpointSettingGet.Op()) == initialSettingGets+1 &&
			pg.extra.profileDisplayName.Peek() == "ExternalAlice"
	})

	if got := countOp(tr.ops(), protocol.EndpointSettingGet.Op()); got != initialSettingGets+1 {
		t.Fatalf("expected Settings stamp bump to trigger setting.get (%d -> %d)", initialSettingGets, got)
	}
	if got := countOp(tr.ops(), protocol.EndpointProviderGet.Op()); got != initialProviderGets {
		t.Fatalf("unrelated Settings stamp should not trigger provider.get (%d -> %d)", initialProviderGets, got)
	}
	if got := pg.extra.profileDisplayName.Peek(); got != "ExternalAlice" {
		t.Fatalf("expected clean profileDraft to sync from refreshed settings, got %q", got)
	}

	// Dirty local profile edits must NOT be clobbered by another external Settings stamp bump.
	pg.extra.profileDisplayName.Set("LocalUnsaved")
	tt.Frame()
	if !pg.isTabDirty("general") {
		t.Fatal("expected profile draft dirty after local edit")
	}

	otherName := "ExternalBob"
	tr.mu.Lock()
	tr.settings.Profile.DisplayName = &otherName
	tr.mu.Unlock()
	bundle.Ops.Seq = 3
	bundle.Ops.Stamps = protocol.DomainStamps{Settings: 2}
	sh.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	sh.BumpSlice(protocol.SliceMaskOps)
	waitForSettingsAsync(t, tt, func() bool {
		return countOp(tr.ops(), protocol.EndpointSettingGet.Op()) == initialSettingGets+2 &&
			pg.extra.settingsStatus != nil &&
			pg.extra.settingsStatus.Profile != nil &&
			pg.extra.settingsStatus.Profile.DisplayName != nil &&
			*pg.extra.settingsStatus.Profile.DisplayName == "ExternalBob"
	})

	if got := pg.extra.profileDisplayName.Peek(); got != "LocalUnsaved" {
		t.Fatalf("external stamp refresh clobbered dirty profile draft: got %q", got)
	}

	// Resetting profile draft restores the latest synced server baseline ("ExternalBob").
	pg.undoProfile(sh)
	tt.Frame()
	if pg.isTabDirty("general") || pg.extra.profileDisplayName.Peek() != "ExternalBob" {
		t.Fatalf("expected Reset to restore ExternalBob and clear dirty, got dirty=%v name=%q",
			pg.isTabDirty("general"), pg.extra.profileDisplayName.Peek())
	}

	// Providers stamp bump reloads providers cleanly.
	bundle.Ops.Seq = 4
	bundle.Ops.Stamps = protocol.DomainStamps{Settings: 2, Providers: 1}
	sh.Bridge.ApplyBundle(protocol.SliceMaskOps, bundle)
	sh.BumpSlice(protocol.SliceMaskOps)
	tt.Frame()
	if !slices.Contains(tr.ops(), protocol.EndpointProviderGet.Op()) {
		t.Fatalf("expected Providers stamp bump to trigger provider.get, got %v", tr.ops())
	}

	assertNoReactiveIssues(t, tt)
}

func countOp(ops []string, target string) int {
	n := 0
	for _, op := range ops {
		if op == target {
			n++
		}
	}
	return n
}

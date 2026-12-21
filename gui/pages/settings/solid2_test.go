package settings

import (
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
		return countOp(tr.ops(), protocol.OpSettingGet.Op()) > 0 &&
			pg.extra.profileDisplayName.Peek() == "Alice" &&
			countOp(tr.ops(), protocol.OpProviderGet.Op()) > 0 &&
			len(pg.extra.providerStore.Peek().Providers) > 0
	})

	initialSettingGets := countOp(tr.ops(), protocol.OpSettingGet.Op())
	initialProviderGets := countOp(tr.ops(), protocol.OpProviderGet.Op())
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
		return countOp(tr.ops(), protocol.OpSettingGet.Op()) == initialSettingGets+1 &&
			pg.extra.profileDisplayName.Peek() == "ExternalAlice"
	})

	if got := countOp(tr.ops(), protocol.OpSettingGet.Op()); got != initialSettingGets+1 {
		t.Fatalf("expected Settings stamp bump to trigger setting.get (%d -> %d)", initialSettingGets, got)
	}
	if got := countOp(tr.ops(), protocol.OpProviderGet.Op()); got != initialProviderGets {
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
		st := pg.extra.settingsStore.Peek()
		return countOp(tr.ops(), protocol.OpSettingGet.Op()) == initialSettingGets+2 &&
			pg.extra.settingsHasData &&
			st.Profile != nil &&
			st.Profile.DisplayName != nil &&
			*st.Profile.DisplayName == "ExternalBob"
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
	waitForSettingsAsync(t, tt, func() bool {
		return countOp(tr.ops(), protocol.OpProviderGet.Op()) == initialProviderGets+1
	})
	if got := countOp(tr.ops(), protocol.OpProviderGet.Op()); got != initialProviderGets+1 {
		t.Fatalf("expected Providers stamp bump to trigger provider.get (%d -> %d), ops=%v", initialProviderGets, got, tr.ops())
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

func TestSettingsLocalRevIsolationAndDrafts(t *testing.T) {
	pg, sh, _ := newMigrationHarness(t)
	sh.Navigate("/settings/memory")
	tt := myui.NewTester(sh.View, 1280, 900)
	defer tt.Close()
	waitForSettingsAsync(t, tt, func() bool {
		return pg.extra.settingsHasData && len(pg.extra.providerStore.Peek().Providers) > 0
	})

	revBefore := sh.Store.Rev.Peek()
	chromeBefore := sh.ChromeRev.Peek()

	// Memory state.Draft edit, dirty check, save, and undo stay local to pg.rev.
	pg.flagSig(MemorySourceKey(protocol.MemorySourceKindNowledge, "enabled")).Set(true)
	pg.fieldSig(MemorySourceKey(protocol.MemorySourceKindNowledge, "url")).Set("http://127.0.0.1:14242/mcp/")
	tt.Frame()
	if !pg.isTabDirty("memory") {
		t.Fatal("expected memory draft dirty after edit")
	}
	pg.undoMemory(sh)
	tt.Frame()
	if pg.isTabDirty("memory") {
		t.Fatal("expected memory draft clean after undo")
	}

	// Provider add + undo and Models draft edit + undo stay local to pg.rev.
	pg.addProvider(sh, protocol.ProviderKindOpenAi)
	tt.Frame()
	if !pg.isTabDirty("providers") {
		t.Fatal("expected providers dirty after adding unsaved provider")
	}
	pg.undoProviders(sh)
	tt.Frame()
	if pg.isTabDirty("providers") {
		t.Fatal("expected providers clean after undo")
	}

	pg.extra.providerSearchKeyDraft.Set("sk-search")
	tt.Frame()
	if !pg.isTabDirty("models") {
		t.Fatal("expected models draft dirty after search key edit")
	}
	pg.undoModels(sh)
	tt.Frame()
	if pg.isTabDirty("models") {
		t.Fatal("expected models draft clean after undo")
	}

	if got := sh.Store.Rev.Peek(); got != revBefore {
		t.Fatalf("settings local mutations polluted Store.Rev (%d -> %d)", revBefore, got)
	}
	if got := sh.ChromeRev.Peek(); got != chromeBefore {
		t.Fatalf("settings local mutations polluted ChromeRev (%d -> %d)", chromeBefore, got)
	}
	assertNoReactiveIssues(t, tt)
}

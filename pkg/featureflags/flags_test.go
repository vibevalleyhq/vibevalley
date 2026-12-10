package featureflags

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

type testUser struct {
	ID      string
	IsStaff bool
}

func (u testUser) FeatureScope() string {
	return KeyOf("user", u.ID)
}

type buttonColor string

const (
	colorBlue  buttonColor = "blue"
	colorGreen buttonColor = "green"
)

func TestDefineStickyResolutionAndJSONFilePersistence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "feature-flags.json")

	var resolveCalls atomic.Int32
	newEditor := Define("new_editor", func(_ context.Context, u testUser) (bool, error) {
		resolveCalls.Add(1)
		return u.IsStaff, nil
	})
	btnColor := Define("button_color", func(_ context.Context, u testUser) (buttonColor, error) {
		if u.IsStaff {
			return colorGreen, nil
		}
		return colorBlue, nil
	})
	maintenance := DefineGlobal("maintenance", func(_ context.Context) (bool, error) {
		return false, nil
	})

	reg, err := NewJSONFile(path, newEditor, btnColor, maintenance)
	if err != nil {
		t.Fatalf("NewJSONFile: %v", err)
	}

	alice := testUser{ID: "u1", IsStaff: true}
	bob := testUser{ID: "u2", IsStaff: false}

	// First check resolves once and persists to disk.
	on, err := Active(ctx, reg, alice, newEditor)
	if err != nil || !on {
		t.Fatalf("expected alice active, got on=%v err=%v", on, err)
	}
	// Second check uses stored value without re-invoking resolver (even if alice changes).
	aliceDemoted := testUser{ID: "u1", IsStaff: false}
	on, err = Active(ctx, reg, aliceDemoted, newEditor)
	if err != nil || !on {
		t.Fatalf("expected sticky value true for u1, got on=%v err=%v", on, err)
	}
	if resolveCalls.Load() != 1 {
		t.Fatalf("expected resolver called once, got %d", resolveCalls.Load())
	}

	// Rich typed value + Active non-zero semantics.
	c, err := Value(ctx, reg, alice, btnColor)
	if err != nil || c != colorGreen {
		t.Fatalf("expected colorGreen, got %q err=%v", c, err)
	}
	if err := Deactivate(ctx, reg, alice, btnColor); err != nil {
		t.Fatalf("Deactivate: %v", err)
	}
	if active, err := Active(ctx, reg, alice, btnColor); err != nil || active {
		t.Fatalf("expected zero-value string to be inactive, got active=%v err=%v", active, err)
	}

	// Global flag + manual Activate + reload from JSON file on disk.
	if err := Activate(ctx, reg, GlobalScope{}, maintenance); err != nil {
		t.Fatalf("Activate global: %v", err)
	}
	if err := ActivateWith(ctx, reg, bob, btnColor, colorGreen); err != nil {
		t.Fatalf("ActivateWith bob: %v", err)
	}

	rawFile, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read persisted json: %v", err)
	}
	if !json.Valid(rawFile) {
		t.Fatalf("persisted file is not valid JSON: %s", string(rawFile))
	}

	reloaded, err := NewJSONFile(path, newEditor, btnColor, maintenance)
	if err != nil {
		t.Fatalf("reload NewJSONFile: %v", err)
	}
	if on, err := GlobalActive(ctx, reloaded, maintenance); err != nil || !on {
		t.Fatalf("expected reloaded maintenance=true, got on=%v err=%v", on, err)
	}
	if got, err := Value(ctx, reloaded, bob, btnColor); err != nil || got != colorGreen {
		t.Fatalf("expected reloaded bob colorGreen, got %q err=%v", got, err)
	}

	// Forget deletes stored entry so resolver runs again.
	if err := Forget(ctx, reloaded, aliceDemoted, newEditor); err != nil {
		t.Fatalf("Forget: %v", err)
	}
	if on, err := Active(ctx, reloaded, aliceDemoted, newEditor); err != nil || on {
		t.Fatalf("expected re-resolved false after Forget, got on=%v err=%v", on, err)
	}
}

func TestBeforeHookOverridesWithoutMutatingStoredValue(t *testing.T) {
	ctx := context.Background()
	paused := false
	flag := Define("checkout_v2", func(_ context.Context, _ testUser) (bool, error) {
		return true, nil
	}).Before(func(_ context.Context, u testUser) (bool, bool) {
		if !paused {
			return false, false
		}
		return u.IsStaff, true
	})

	reg, err := NewMemory(flag)
	if err != nil {
		t.Fatalf("NewMemory: %v", err)
	}
	bob := testUser{ID: "bob", IsStaff: false}

	// Initially stored as true.
	if on, err := Active(ctx, reg, bob, flag); err != nil || !on {
		t.Fatalf("expected initial true, got %v err=%v", on, err)
	}

	// Pause overrides bob to false without touching stored value.
	paused = true
	if on, err := Active(ctx, reg, bob, flag); err != nil || on {
		t.Fatalf("expected paused override false, got %v err=%v", on, err)
	}

	// Unpause restores bob's original stored true.
	paused = false
	if on, err := Active(ctx, reg, bob, flag); err != nil || !on {
		t.Fatalf("expected stored true restored after unpause, got %v err=%v", on, err)
	}
}

func TestResolverErrorNotStoredAndConcurrentFirstCheckAgrees(t *testing.T) {
	ctx := context.Background()
	failOnce := true
	flaky := Define("flaky", func(_ context.Context, _ testUser) (bool, error) {
		if failOnce {
			failOnce = false
			return false, errors.New("transient error")
		}
		return true, nil
	})

	var seq atomic.Int32
	racy := Define("racy_variant", func(_ context.Context, _ testUser) (int, error) {
		return int(seq.Add(1)), nil
	})

	reg, err := NewMemory(flaky, racy)
	if err != nil {
		t.Fatalf("NewMemory: %v", err)
	}
	u := testUser{ID: "u1"}

	if _, err := Active(ctx, reg, u, flaky); err == nil {
		t.Fatal("expected error on first flaky check")
	}
	if on, err := Active(ctx, reg, u, flaky); err != nil || !on {
		t.Fatalf("expected retry to succeed with true, got on=%v err=%v", on, err)
	}

	// Concurrent first checks on racy must all observe the exact same winning value.
	const workers = 16
	results := make([]int, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			v, err := Value(ctx, reg, u, racy)
			if err != nil {
				t.Errorf("worker %d: %v", idx, err)
				return
			}
			results[idx] = v
		}(i)
	}
	wg.Wait()
	for i := 1; i < workers; i++ {
		if results[i] != results[0] {
			t.Fatalf("concurrent first checks disagreed: results=%v", results)
		}
	}
}

func TestValidationSetRawSnapshotAndPurgeUndefined(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "flags.json")

	f1 := DefineGlobal("flag_a", func(_ context.Context) (bool, error) { return true, nil })
	f2 := DefineGlobal("flag_b", func(_ context.Context) (string, error) { return "v1", nil })
	dup := DefineGlobal("flag_a", func(_ context.Context) (bool, error) { return false, nil })
	unreg := DefineGlobal("not_in_registry", func(_ context.Context) (bool, error) { return true, nil })

	if _, err := NewMemory(f1, dup); !errors.Is(err, ErrDuplicateFlag) {
		t.Fatalf("expected ErrDuplicateFlag, got %v", err)
	}

	reg, err := NewJSONFile(path, f1, f2)
	if err != nil {
		t.Fatalf("NewJSONFile: %v", err)
	}
	if _, err := GlobalActive(ctx, reg, unreg); !errors.Is(err, ErrUnknownFlag) {
		t.Fatalf("expected ErrUnknownFlag, got %v", err)
	}

	if err := reg.SetRaw(ctx, "flag_a", GlobalScopeKey, json.RawMessage(`false`)); err != nil {
		t.Fatalf("SetRaw valid: %v", err)
	}
	if err := reg.SetRaw(ctx, "flag_a", GlobalScopeKey, json.RawMessage(`"not-a-bool"`)); err == nil {
		t.Fatal("expected SetRaw type mismatch error")
	}

	snap, err := reg.Snapshot(ctx, GlobalScope{})
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if string(snap["flag_a"]) != "false" || string(snap["flag_b"]) != `"v1"` {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	// Simulate retiring flag_b and purging undefined entries.
	reg2, err := NewJSONFile(path, f1)
	if err != nil {
		t.Fatalf("NewJSONFile reg2: %v", err)
	}
	if err := reg2.PurgeUndefined(ctx); err != nil {
		t.Fatalf("PurgeUndefined: %v", err)
	}
	raw, _ := os.ReadFile(path)
	var onDisk map[string]map[string]json.RawMessage
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatalf("unmarshal file: %v", err)
	}
	if _, exists := onDisk["flag_b"]; exists {
		t.Fatalf("expected flag_b purged from disk, got %s", string(raw))
	}
	if _, exists := onDisk["flag_a"]; !exists {
		t.Fatalf("expected flag_a preserved on disk, got %s", string(raw))
	}
}

func TestRolloutPercentMonotonic(t *testing.T) {
	for i := range 200 {
		key := KeyOf("user", string(rune('a'+i%26))+string(rune('0'+i%10)))
		if RolloutPercent(key, "salt", 0) {
			t.Fatalf("0%% must never enable")
		}
		if !RolloutPercent(key, "salt", 100) {
			t.Fatalf("100%% must always enable")
		}
		if RolloutPercent(key, "salt", 20) && !RolloutPercent(key, "salt", 50) {
			t.Fatalf("non-monotonic rollout for %s", key)
		}
	}
}

package workspace

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestLayoutSessionDimensionDeduplicatesBindsDraftsAndNormalizes(t *testing.T) {
	l := NewLayout()
	t1 := "Claude Session"
	k1 := l.OpenChatSession("sess_1", "claude", "/repo", &t1)
	if k1 != "sess_1" || l.ActiveSession != 0 {
		t.Fatalf("expected sess_1 at idx 0, got key=%q idx=%d", k1, l.ActiveSession)
	}
	k2 := l.OpenChatSession("sess_2", "codex", "/repo", nil)
	if k2 != "sess_2" || l.ActiveSession != 1 {
		t.Fatalf("expected sess_2 at idx 1, got key=%q idx=%d", k2, l.ActiveSession)
	}

	// Deduplication by SessionID re-activates existing session without duplicating.
	again := l.OpenChatSession("sess_1", "claude", "/repo", nil)
	if again != "sess_1" || len(l.Sessions) != 2 || l.ActiveSession != 0 {
		t.Fatalf("expected deduplicated sess_1 at idx 0, got len=%d active=%d", len(l.Sessions), l.ActiveSession)
	}

	// Multiple optimistic unmaterialized draft sessions get distinct draft_... keys.
	d1 := l.OpenChatSession("", "antigravity", "/repo", new("New Chat 1"))
	d2 := l.OpenChatSession("", "dsh", "/repo", new("New Chat 2"))
	if !strings.HasPrefix(d1, "draft_") || !strings.HasPrefix(d2, "draft_") || d1 == d2 {
		t.Fatalf("expected unique draft keys, got %q and %q", d1, d2)
	}
	if !l.Activate(d1) || l.ActiveSessionKey() != d1 {
		t.Fatalf("expected Activate(%q) to select first draft, active=%q", d1, l.ActiveSessionKey())
	}

	// Binding d1 in-place preserves its position and promotes Key() to sess_3.
	bound := l.BindDraftSession(d1, "sess_3", "antigravity", "/repo", new("Materialized"))
	if bound != "sess_3" || l.Sessions[2].SessionID() != "sess_3" || l.Sessions[2].Key() != "sess_3" {
		t.Fatalf("expected d1 bound in-place at idx 2, got bound=%q sw=%+v", bound, l.Sessions[2])
	}

	// JSON round-trip preserves sessions, clamps split ratios, and Clone isolates backing slices.
	if !l.SetSplitRatio(0.95) || l.ActiveSessionPtr().SplitRatio != MaxSplitRatio {
		t.Fatalf("expected clamped split ratio %v, got %v", MaxSplitRatio, l.ActiveSessionPtr().SplitRatio)
	}
	restored, ok := LayoutFromJSON(l.ToJSON())
	if !ok || len(restored.Sessions) != 4 || restored.ActiveSessionKey() != "sess_3" {
		t.Fatalf("unexpected restored layout: ok=%v len=%d active=%q", ok, len(restored.Sessions), restored.ActiveSessionKey())
	}
	cloned := restored.Clone()
	newTitle := "Mutated"
	cloned.Sessions[0].Title = &newTitle
	if *restored.Sessions[0].Title == "Mutated" {
		t.Fatalf("Clone must deep-copy Title pointers and session slices")
	}

	// CloseSession removes target session and adjusts ActiveSession cleanly.
	if _, ok := restored.CloseSession("sess_3"); !ok || len(restored.Sessions) != 3 {
		t.Fatalf("CloseSession(sess_3) failed")
	}
}

func TestLayoutFromJSONDropsDuplicateIDsAndCorruptLegacyEntries(t *testing.T) {
	raw := json.RawMessage(`{
		"sessions": [
			{"chat": {"id": 53, "session_id": "legacy_nested"}},
			{"session_id": "sess_a", "runtime": "claude", "cwd": "/r", "split_ratio": -2},
			{"session_id": "sess_a", "runtime": "claude", "cwd": "/r"},
			{"session_id": "sess_b", "runtime": "codex", "cwd": "/r", "split_ratio": 0.6}
		],
		"active_session": 99
	}`)
	l, ok := LayoutFromJSON(raw)
	if !ok {
		t.Fatalf("LayoutFromJSON failed")
	}
	if len(l.Sessions) != 2 || l.Sessions[0].SessionID() != "sess_a" || l.Sessions[1].SessionID() != "sess_b" {
		t.Fatalf("expected 2 deduplicated valid sessions, got %+v", l.Sessions)
	}
	if l.ActiveSession != 1 || l.Sessions[0].SplitRatio != DefaultSplitRatio {
		t.Fatalf("expected clamped active_session=1 and default split_ratio, got active=%d ratio=%v", l.ActiveSession, l.Sessions[0].SplitRatio)
	}
	if _, ok := LayoutFromJSON(json.RawMessage(`{invalid`)); ok {
		t.Fatalf("expected invalid JSON to return ok=false")
	}
}

func TestSQLiteAndMemStorePersistenceRoundTrip(t *testing.T) {
	ctx := context.Background()
	sqlStore, err := OpenInMemoryStore(ctx)
	if err != nil {
		t.Fatalf("OpenInMemoryStore: %v", err)
	}
	defer sqlStore.Close()

	for _, store := range []Persistence{sqlStore, NewMemStore()} {
		p1, err := store.AddProject(ctx, "/tmp/alpha")
		if err != nil {
			t.Fatalf("AddProject alpha: %v", err)
		}
		p2, err := store.AddProject(ctx, "/tmp/beta")
		if err != nil {
			t.Fatalf("AddProject beta: %v", err)
		}
		l := NewLayout()
		l.OpenChatSession("sess_alpha", "antigravity", "/tmp/alpha", new("Alpha"))
		if err := store.SetLayout(ctx, p1.ID, l.ToJSON()); err != nil {
			t.Fatalf("SetLayout: %v", err)
		}
		raw, ok, err := store.Layout(ctx, p1.ID)
		if err != nil || !ok {
			t.Fatalf("Layout read failed: ok=%v err=%v", ok, err)
		}
		loaded, ok := LayoutFromJSON(raw)
		if !ok || loaded.ActiveSessionKey() != "sess_alpha" {
			t.Fatalf("unexpected loaded layout: %+v", loaded)
		}
		if err := SaveSetting(ctx, store, "ui.test", map[string]string{"k": "v"}); err != nil {
			t.Fatalf("SaveSetting: %v", err)
		}
		got := LoadSetting[map[string]string](ctx, store, "ui.test")
		if got["k"] != "v" {
			t.Fatalf("LoadSetting mismatch: %+v", got)
		}
		if err := store.ReorderProjects(ctx, []ProjectID{p2.ID, p1.ID}); err != nil {
			t.Fatalf("ReorderProjects: %v", err)
		}
		list, err := store.Projects(ctx)
		if err != nil || len(list) != 2 || list[0].ID != p2.ID {
			t.Fatalf("unexpected ordered projects: %+v (err=%v)", list, err)
		}
	}
}

package notes

import "testing"

func TestDocSaveMachineConcurrentEditNeverSticksSavingOrLosesDirty(t *testing.T) {
	var m DocSaveMachine
	if m.Phase() != DocSaveClean || m.Dirty() || m.Saving() {
		t.Fatalf("expected initial Clean state, got phase=%v", m.Phase())
	}

	// 1. Save #1 starts at rev 1.
	rev1 := m.BeginImmediateSave()
	if !m.Saving() || m.Phase() != DocSaveSaving {
		t.Fatalf("expected DocSaveSaving while rev1 is in flight")
	}

	// 2. User types rev 2 while rev 1's RPC is still in flight!
	rev2 := m.MarkDraftEdited()
	if rev2 <= rev1 {
		t.Fatalf("expected monotonic LocalRev increase")
	}

	// 3. Rev 1 finishes: Saving MUST clear (never stuck!), AND Dirty MUST remain true for rev 2!
	m.FinishSave(rev1, true, "")
	if m.Saving() {
		t.Fatalf("expected Saving()==false once rev1 RPC returns, even after concurrent rev2 edit")
	}
	if !m.Dirty() || m.Phase() != DocSaveDirty {
		t.Fatalf("expected rev2 to remain Dirty after rev1 finishes, got dirty=%v phase=%v", m.Dirty(), m.Phase())
	}

	// 4. Debounced save for stale rev1 must NOT fire; debounced save for rev2 fires and settles clean.
	if m.BeginDebouncedSave(rev1) {
		t.Fatalf("stale rev1 debounce must be rejected")
	}
	if !m.BeginDebouncedSave(rev2) {
		t.Fatalf("current rev2 debounce must start")
	}
	m.FinishSave(rev2, true, "")
	if m.Dirty() || m.Saving() || m.Phase() != DocSaveClean || m.SavedSeq != rev2 {
		t.Fatalf("expected Clean state at SavedSeq=%d, got %+v", rev2, m)
	}
}

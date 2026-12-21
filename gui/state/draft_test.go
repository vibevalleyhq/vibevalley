package state_test

import (
	"slices"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
)

type profileForm struct {
	Name    string
	Tagline string
	Public  bool
}

func TestDraftFieldDirtyResetCommitAndUpstreamSync(t *testing.T) {
	upstream := myui.NewSignal(profileForm{Name: "Alice", Tagline: "Ship small", Public: true})

	var (
		draft      *state.Draft[profileForm]
		nameSig    *myui.Signal[string]
		taglineSig *myui.Signal[string]
		publicSig  *myui.Signal[bool]
		dirtyReads int
	)

	tt := myui.NewTester(func() {
		draft = state.NewDraft(upstream.Get)
		nameSig = draft.Field(func(p *profileForm) *string { return &p.Name })
		taglineSig = draft.Field(func(p *profileForm) *string { return &p.Tagline })
		publicSig = draft.Field(func(p *profileForm) *bool { return &p.Public })

		myui.Column().Children(func() {
			myui.TextInput(nameSig).Label("draft-name")
			myui.TextInput(taglineSig).Label("draft-tagline")
			myui.Checkbox(publicSig, "Public").Label("draft-public")
			myui.Text(func() string {
				dirtyReads++
				if draft.Dirty().Get() {
					return "DIRTY"
				}
				return "CLEAN"
			}).Label("draft-status")
		})
	}, 600, 400)
	defer tt.Close()
	tt.Frame()

	if draft.Dirty().Peek() || !tt.HasText("CLEAN") {
		t.Fatalf("expected initial draft CLEAN, dirty=%v", draft.Dirty().Peek())
	}
	if got := draft.Value(); got != (profileForm{Name: "Alice", Tagline: "Ship small", Public: true}) {
		t.Fatalf("initial Value() = %+v", got)
	}

	// Clean upstream update advances base, draft Value, and bound Field signals.
	upstream.Set(profileForm{Name: "Alicia", Tagline: "Build fast", Public: false})
	tt.Frame()
	if draft.Dirty().Peek() || nameSig.Peek() != "Alicia" || taglineSig.Peek() != "Build fast" || publicSig.Peek() {
		t.Fatalf("clean upstream update did not sync fields: dirty=%v name=%q tag=%q pub=%v",
			draft.Dirty().Peek(), nameSig.Peek(), taglineSig.Peek(), publicSig.Peek())
	}

	// Editing a bound Field signal marks draft dirty and updates Value().
	nameSig.Set("Bob")
	tt.Frame()
	if !draft.Dirty().Peek() || !tt.HasText("DIRTY") || draft.Value().Name != "Bob" {
		t.Fatalf("expected dirty after field edit: dirty=%v val=%+v", draft.Dirty().Peek(), draft.Value())
	}

	// Upstream update while dirty updates Base without clobbering unsaved user edits.
	upstream.Set(profileForm{Name: "Carol", Tagline: "From server", Public: true})
	tt.Frame()
	if !draft.Dirty().Peek() || nameSig.Peek() != "Bob" || draft.Base().Name != "Carol" {
		t.Fatalf("upstream update clobbered dirty edit: name=%q base=%+v", nameSig.Peek(), draft.Base())
	}

	// Reset restores latest Base (Carol) and clears dirty/err/notice.
	draft.Err.Set("save failed")
	draft.Notice.Set("retrying")
	draft.Reset()
	tt.Frame()
	if draft.Dirty().Peek() || !tt.HasText("CLEAN") || nameSig.Peek() != "Carol" || taglineSig.Peek() != "From server" || !publicSig.Peek() {
		t.Fatalf("Reset did not restore Base: dirty=%v val=%+v", draft.Dirty().Peek(), draft.Value())
	}
	if draft.Err.Peek() != "" || draft.Notice.Peek() != "" {
		t.Fatalf("Reset did not clear Err/Notice: err=%q notice=%q", draft.Err.Peek(), draft.Notice.Peek())
	}

	// Edit + Commit clears Saving/Err and locks in new clean baseline.
	taglineSig.Set("Ship solid")
	draft.Saving.Set(true)
	draft.Err.Set("transient")
	tt.Frame()
	saved := draft.Value()
	draft.Commit(saved)
	tt.Frame()
	if draft.Dirty().Peek() || draft.Saving.Peek() || draft.Err.Peek() != "" || draft.Base().Tagline != "Ship solid" {
		t.Fatalf("Commit failed: dirty=%v saving=%v err=%q base=%+v",
			draft.Dirty().Peek(), draft.Saving.Peek(), draft.Err.Peek(), draft.Base())
	}

	// Acknowledge preserves a newer edit made while an async save was in flight.
	nameSig.Set("InFlight1")
	submitted := draft.Value()
	nameSig.Set("InFlight2")
	draft.Acknowledge(submitted, submitted)
	tt.Frame()
	if !draft.Dirty().Peek() || draft.Value().Name != "InFlight2" || draft.Base().Name != "InFlight1" {
		t.Fatalf("Acknowledge did not preserve newer edit: dirty=%v val=%+v base=%+v",
			draft.Dirty().Peek(), draft.Value(), draft.Base())
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("expected empty Untracked(), got %v", u)
	}
	if s := tt.StaticEffects(); len(s) != 0 {
		t.Fatalf("expected empty StaticEffects(), got %v", s)
	}
	if dirtyReads == 0 {
		t.Fatal("expected reactive dirty binding to execute")
	}
}

type sliceBackedDraft struct {
	Title string
	Tags  []string
}

func TestDraftFuncWithSlicesAndStaticUpstreamHasNoStaticEffects(t *testing.T) {
	eq := func(a, b sliceBackedDraft) bool {
		return strings.TrimSpace(a.Title) == strings.TrimSpace(b.Title) && slices.Equal(a.Tags, b.Tags)
	}
	var (
		draft    *state.Draft[sliceBackedDraft]
		titleSig *myui.Signal[string]
	)
	tt := myui.NewTester(func() {
		draft = state.NewDraftFunc(func() sliceBackedDraft {
			return sliceBackedDraft{Title: "Notes", Tags: []string{"go", "solid"}}
		}, eq)
		titleSig = draft.Field(func(d *sliceBackedDraft) *string { return &d.Title })
		myui.Text(func() string {
			if draft.Dirty().Get() {
				return "MODIFIED"
			}
			return "PRISTINE"
		})
	}, 400, 300)
	defer tt.Close()
	tt.Frame()

	// Whitespace-only edit stays clean under custom comparator.
	titleSig.Set("  Notes  ")
	tt.Frame()
	if draft.Dirty().Peek() {
		t.Fatal("expected whitespace-only edit to stay clean under custom comparator")
	}

	draft.Update(func(v *sliceBackedDraft) {
		v.Tags = append(slices.Clone(v.Tags), "v3")
	})
	tt.Frame()
	if !draft.Dirty().Peek() || len(draft.Value().Tags) != 3 {
		t.Fatalf("expected dirty after slice Update, got dirty=%v tags=%v", draft.Dirty().Peek(), draft.Value().Tags)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("expected empty Untracked(), got %v", u)
	}
	if s := tt.StaticEffects(); len(s) != 0 {
		t.Fatalf("expected empty StaticEffects(), got %v", s)
	}
}

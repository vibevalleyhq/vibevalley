package projects

import (
	"fmt"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestModelPickerUsesActiveRuntimeAndEfforts(t *testing.T) {
	models := []protocol.ModelEntry{{Id: "one", Name: "One", EffortLevels: []string{"default"}}, {Id: "shared", Name: " Beta ", DefaultEffort: new("ultra"), EffortLevels: []string{"low", "ultra", "ultra", ""}}, {Id: "shared", Name: "copy"}, {}}
	for i := range 120 {
		models = append(models, protocol.ModelEntry{Id: fmt.Sprintf("provider-model-%d", i)})
	}
	catalog := []protocol.RuntimeInfo{{Id: "claude", Models: &[]protocol.ModelEntry{{Id: "shared", Name: "Alpha"}}}, {Id: "codex", Models: &models}}
	opts, levels := runtimeModelsFor(catalog, "codex", "shared")
	if len(opts) != 122 || opts[1].Label != "Beta" || len(levels) != 2 || levels[1] != "ultra" || chatModelDisplayLabel(catalog, "shared", "codex") != "Beta" {
		t.Fatalf("options=%d levels=%v", len(opts), levels)
	}
	if got := modelEffort(catalog, "codex", "shared", "medium", levels); got != "ultra" {
		t.Fatalf("wrong effort %s", got)
	}
	if opts, levels := runtimeModelsFor(catalog, "pi", ""); len(opts)+len(levels) > 0 {
		t.Fatal("advertised unreported models")
	}
}
func TestPickerProbeIsScopedAndKeepsSelection(t *testing.T) {
	pg := New()
	pg.activeUI().ActiveRuntime = "codex"
	pg.activeUI().ActiveModel = "chosen"
	small := protocol.RuntimeInfo{Id: "codex", CheckedAt: 1, Models: &[]protocol.ModelEntry{{Id: "chosen"}}}
	full := small
	full.CheckedAt = 2
	full.Models = &[]protocol.ModelEntry{{Id: "new", IsDefault: true}, {Id: "chosen"}}
	pg.Runtimes = []protocol.RuntimeInfo{small}
	if !pg.startModelProbeLocked("codex", false) || pg.startModelProbeLocked("codex", true) || !pg.startModelProbeLocked("pi", false) {
		t.Fatal("probe coalescing")
	}
	pg.finishModelProbeLocked("codex", nil, full, true)
	pg.finishModelProbeLocked("pi", []protocol.RuntimeInfo{small}, protocol.RuntimeInfo{}, false)
	if pg.startModelProbeLocked("codex", false) || !pg.startModelProbeLocked("codex", true) || !pg.startModelProbeLocked("pi", false) {
		t.Fatal("freshness and retry")
	}
	pg.finishModelProbeLocked("codex", nil, protocol.RuntimeInfo{}, false)
	if !runtimeHasModel(pg.Runtimes, "codex", "new") || pg.activeUI().ActiveModel != "chosen" || !pg.modelProbes["codex"].failed {
		t.Fatal("late or failed probe discarded selection or models")
	}
}

func TestModelPickerPartialObservations(t *testing.T) {
	old := protocol.RuntimeInfo{Id: "codex", CheckedAt: 20, Models: &[]protocol.ModelEntry{{Id: "new"}}}
	next := protocol.RuntimeInfo{Id: "codex", CheckedAt: 21}
	next.Installation.Status = protocol.InstallationStatusAvailable
	if got := mergeRuntimeObservation(old, next); got.Models == nil || got.CheckedAt != 21 {
		t.Fatal("partial update lost models")
	}
	next.Settings.Env = map[string]string{"profile": "second"}
	if mergeRuntimeObservation(old, next).Models != nil {
		t.Fatal("inherited a different profile's models")
	}
	next.Settings.Env = nil
	next.Models = &[]protocol.ModelEntry{}
	if len(*mergeRuntimeObservation(old, next).Models) != 0 {
		t.Fatal("ignored explicit empty catalog")
	}
	next.CheckedAt = 19
	if len(*mergeRuntimeObservation(old, next).Models) != 1 {
		t.Fatal("late quota replaced new metadata")
	}
	pg := New()
	pg.startModelProbeLocked("codex", false)
	pg.finishModelProbeLocked("codex", nil, old, true)
	pg.Runtimes = nil
	if !pg.startModelProbeLocked("codex", false) {
		t.Fatal("cooldown blocked missing data")
	}
}

func TestBrowsingRuntimeDoesNotSwitchUntilModelChosen(t *testing.T) {
	pg := New()
	pg.Runtimes = []protocol.RuntimeInfo{
		{Id: "claude", Models: &[]protocol.ModelEntry{{Id: "claude-opus-4-6", Name: "Opus", IsDefault: true}}},
		{Id: "codex", Models: &[]protocol.ModelEntry{{Id: "gpt-5", Name: "GPT-5", EffortLevels: []string{"low", "high"}, DefaultEffort: new("high"), IsDefault: true}}},
	}
	ui := pg.activeUI()
	ui.ActiveRuntime = "claude"
	ui.ActiveModel = "claude-opus-4-6"
	pg.ModelMenuSig = myui.NewSignal(true)

	pg.browseModelPickerRuntime(nil, "codex")
	if ui.ActiveRuntime != "claude" || ui.ActiveModel != "claude-opus-4-6" || ui.UserPickedRuntime {
		t.Fatalf("browsing mutated active selection: runtime=%q model=%q picked=%v", ui.ActiveRuntime, ui.ActiveModel, ui.UserPickedRuntime)
	}
	if pg.ModelPickerRuntime != "codex" {
		t.Fatalf("picker runtime = %q, want codex", pg.ModelPickerRuntime)
	}
	models, _ := runtimeModelsFor(pg.Runtimes, pg.ModelPickerRuntime, "")
	if len(models) != 1 || models[0].ID != "gpt-5" {
		t.Fatalf("browsed catalog = %+v", models)
	}

	pg.selectChatModelRPC(nil, "", "codex", "gpt-5")
	if ui.ActiveRuntime != "codex" || ui.ActiveModel != "gpt-5" || !ui.UserPickedRuntime || ui.ActiveEffort != "high" {
		t.Fatalf("model click did not commit runtime+model: runtime=%q model=%q effort=%q", ui.ActiveRuntime, ui.ActiveModel, ui.ActiveEffort)
	}
	if pg.ModelPickerRuntime != "" || pg.ModelMenuSig.Peek() {
		t.Fatalf("picker did not close after commit")
	}
}

func TestModelPickerHighlightsOnlyExactAgentSharingRuntime(t *testing.T) {
	pg := New()
	pg.Runtimes = []protocol.RuntimeInfo{
		{
			Id:           "antigravity",
			Preset:       protocol.RuntimePreset{Label: "Antigravity"},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{}),
			Settings:     protocol.RuntimeSettings{Enabled: true},
			Models:       &[]protocol.ModelEntry{{Id: "gemini-3-pro", Name: "Gemini 3 Pro", IsDefault: true}},
		},
	}
	pg.Agents = []protocol.Agent{
		{Id: "agy-fixer", Name: "AGY Fixer", Runtime: "antigravity", Enabled: true},
		{Id: "agy-qa", Name: "AGY QA", Runtime: "antigravity", Enabled: true},
	}
	ui := pg.activeUI()
	ui.ActiveRuntime = "antigravity"
	ui.ActiveAgentID = ""
	ui.ActiveModel = "gemini-3-pro"
	pg.ModelMenuSig = myui.NewSignal(true)
	pg.ModelPickerRuntime = "antigravity"
	pg.ModelPickerAgentID = "antigravity"

	snap := buildComposerSnapshot(nil, pg, pg.snapshotComposerOptions(nil))
	if snap.PickerAgentID != "antigravity" || !snap.PickerIsActive {
		t.Fatalf("expected PickerAgentID=antigravity and PickerIsActive=true, got id=%q active=%v", snap.PickerAgentID, snap.PickerIsActive)
	}

	p := design.LightPalette
	tester := myui.NewTester(func() {
		chat.ModelPopover(p, chat.ModelPopoverProps{
			Agents:         snap.Agents,
			Models:         snap.Models,
			ActiveAgentID:  snap.ActiveAgentID,
			ActiveRuntime:  snap.ActiveRuntime,
			ActiveModel:    snap.ActiveModel,
			PickerAgentID:  snap.PickerAgentID,
			PickerRuntime:  snap.PickerRuntime,
			PickerIsActive: snap.PickerIsActive,
		})
	}, 640, 480)
	defer tester.Close()
	tester.Frame()

	// Browsing agy-fixer switches PickerAgentID without marking agy-qa or raw antigravity active.
	pg.browseModelPickerAgent(nil, "agy-fixer", "antigravity")
	if pg.ModelPickerAgentID != "agy-fixer" || pg.ModelPickerRuntime != "antigravity" {
		t.Fatalf("unexpected browsed agent/runtime: %q / %q", pg.ModelPickerAgentID, pg.ModelPickerRuntime)
	}
	snap2 := buildComposerSnapshot(nil, pg, pg.snapshotComposerOptions(nil))
	if snap2.PickerAgentID != "agy-fixer" || snap2.PickerIsActive {
		t.Fatalf("expected PickerAgentID=agy-fixer and PickerIsActive=false while active is raw antigravity, got id=%q active=%v", snap2.PickerAgentID, snap2.PickerIsActive)
	}

	// Clicking a model commits exact ActiveAgentID="agy-fixer" even though runtime did not change.
	pg.selectPickedModelRPC(nil, "gemini-3-pro")
	if ui.ActiveAgentID != "agy-fixer" || ui.ActiveRuntime != "antigravity" || pg.ModelPickerAgentID != "" {
		t.Fatalf("expected committed ActiveAgentID=agy-fixer, got agent=%q runtime=%q picker=%q", ui.ActiveAgentID, ui.ActiveRuntime, pg.ModelPickerAgentID)
	}
}

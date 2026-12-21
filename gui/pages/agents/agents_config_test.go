package agents

import (
	"encoding/json"
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestAgentConfigFormUpdatesFullProfile(t *testing.T) {
	var saved protocol.Agent
	var saveCount int

	models := []protocol.ModelEntry{{Id: "gpt-5.4", Name: "GPT-5.4"}}
	pg, sh, _ := newAgentMemoryHarness(t, func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointAgentList.Op():
			return bridge.CallReply{Payload: mustJSON(t, []protocol.Agent{{
				Id:          "worker-claude",
				Code:        "W-01",
				Name:        "Claude Code",
				Role:        protocol.AgentRoleWorker,
				Mode:        protocol.AgentExecutionModeManaged,
				Duty:        "Coding agent",
				Enabled:     true,
				Runtime:     "claude",
				PersonaMode: protocol.PersonaModeAppend,
				Toolsets:    []protocol.Toolset{protocol.ToolsetChannel, protocol.ToolsetIssue},
				Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
			}})}, nil
		case protocol.EndpointRuntimeList.Op():
			return bridge.CallReply{Payload: mustJSON(t, []protocol.RuntimeInfo{
				{Id: "claude", Preset: protocol.RuntimePreset{Label: "Claude Code"}, Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{})},
				{Id: "codex", Preset: protocol.RuntimePreset{Label: "Codex"}, Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{}), Models: &models},
			})}, nil
		case protocol.EndpointAgentUpdate.Op():
			if err := json.Unmarshal(payload, &saved); err != nil {
				t.Fatalf("unmarshal AgentUpdate: %v", err)
			}
			saveCount++
			return bridge.CallReply{Payload: mustJSON(t, saved)}, nil
		default:
			return bridge.CallReply{}, nil
		}
	})

	tester := myui.NewTester(sh.View, 1440, 1200)
	defer tester.Close()
	tester.Frame()

	// LocateAgent should select worker-claude and sync editor fields.
	pg.mu.Lock()
	pg.runtimes = []protocol.RuntimeInfo{
		{Id: "claude", Preset: protocol.RuntimePreset{Label: "Claude Code"}, Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{})},
		{Id: "codex", Preset: protocol.RuntimePreset{Label: "Codex"}, Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{}), Models: &models},
	}
	pg.mu.Unlock()
	if !pg.LocateAgent(sh, "worker-claude") {
		t.Fatalf("LocateAgent returned false")
	}
	tester.Frame()

	// Even when the live RuntimeInfo for claude has Models == nil, fallback models must be selectable.
	if _, ok := tester.Find("agent-edit-model"); !ok {
		t.Fatalf("expected agent-edit-model dropdown trigger")
	}
	if _, ok := tester.Find("agent-edit-model-chip-claude-sonnet-4-6"); !ok {
		t.Fatalf("expected fallback claude model chip when runtime.Models is nil")
	}
	if _, ok := tester.Find("agent-edit-workdir"); !ok {
		t.Fatalf("expected agent-edit-workdir dropdown trigger")
	}
	if _, ok := tester.Find("agent-edit-workdir-pick"); !ok {
		t.Fatalf("expected agent-edit-workdir-pick folder picker button")
	}

	pg.editCode.Set("@backend")
	pg.editWorkdir.Set("/tmp/core-repo")
	pg.editPersona.Set("Always verify with go test before replying.")
	tester.Frame()

	if err := tester.Click("agent-edit-runtime-codex"); err != nil {
		t.Fatalf("click agent-edit-runtime-codex: %v", err)
	}
	tester.Frame()
	if err := tester.Click("agent-edit-model-chip-gpt-5.4"); err != nil {
		t.Fatalf("click agent-edit-model-chip-gpt-5.4: %v", err)
	}
	tester.Frame()
	if err := tester.Click("agent-edit-effort-high"); err != nil {
		t.Fatalf("click agent-edit-effort-high: %v", err)
	}
	tester.Frame()
	if err := tester.Click("agent-edit-toolset-repo"); err != nil {
		t.Fatalf("click agent-edit-toolset-repo: %v", err)
	}
	tester.Frame()
	if saveCount == 0 {
		t.Fatalf("expected click-and-toggle controls to auto-save immediately")
	}
	if err := tester.Click("agent-edit-save"); err != nil {
		t.Fatalf("click agent-edit-save: %v", err)
	}
	tester.Frame()

	if saved.Code != "backend" {
		t.Fatalf("expected trimmed @code 'backend', got %q", saved.Code)
	}
	if saved.Runtime != "codex" || saved.Model != "gpt-5.4" || saved.Effort != "high" {
		t.Fatalf("unexpected OAR runtime/model/effort: rt=%q model=%q effort=%q", saved.Runtime, saved.Model, saved.Effort)
	}
	if saved.Workdir != "/tmp/core-repo" {
		t.Fatalf("unexpected workdir: %q", saved.Workdir)
	}
	if saved.Persona != "Always verify with go test before replying." {
		t.Fatalf("unexpected persona: %q", saved.Persona)
	}
	if !slices.Contains(saved.Toolsets, protocol.ToolsetRepo) || !slices.Contains(saved.Toolsets, protocol.ToolsetChannel) {
		t.Fatalf("expected repo + channel toolsets enabled, got %+v", saved.Toolsets)
	}

	// Verify one-click capability preset and style chip auto-save cleanly.
	if err := tester.Click("agent-preset-readonly"); err != nil {
		t.Fatalf("click agent-preset-readonly: %v", err)
	}
	tester.Frame()
	if slices.Contains(saved.Toolsets, protocol.ToolsetRepo) || !slices.Contains(saved.Toolsets, protocol.ToolsetNote) {
		t.Fatalf("expected lightweight preset to disable repo and keep note, got %+v", saved.Toolsets)
	}
	if err := tester.Click("agent-style-chip-concise"); err != nil {
		t.Fatalf("click agent-style-chip-concise: %v", err)
	}
	tester.Frame()
	if saved.Persona == "Always verify with go test before replying." {
		t.Fatalf("expected quick style chip to append style rule to persona")
	}
}

func TestTemplateCardPreventsDuplicateInstallAndLocatesExisting(t *testing.T) {
	installCalls := 0
	pg, sh, _ := newAgentMemoryHarness(t, func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointAgentList.Op():
			return bridge.CallReply{Payload: mustJSON(t, []protocol.Agent{{
				Id:      "architect",
				Code:    "architect",
				Name:    "系统架构师",
				Role:    protocol.AgentRoleWorker,
				Mode:    protocol.AgentExecutionModeManaged,
				Enabled: true,
				Runtime: "antigravity",
				From:    &protocol.AgentFrom{Template: "architect", Version: 1},
			}})}, nil
		case protocol.EndpointAgentTemplateList.Op():
			return bridge.CallReply{Payload: mustJSON(t, []protocol.AgentTemplate{{
				Id:      "architect",
				Name:    "系统架构师",
				Role:    protocol.AgentRoleWorker,
				Runtime: "antigravity",
				Duty:    "Architecture review",
			}})}, nil
		case protocol.EndpointAgentTemplateInstall.Op():
			installCalls++
			return bridge.CallReply{Payload: mustJSON(t, protocol.Agent{Id: "architect_dup"})}, nil
		default:
			return bridge.CallReply{}, nil
		}
	})

	pg.mu.Lock()
	pg.templatesOpen = true
	pg.mu.Unlock()

	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	if _, ok := tester.Find("Adopt Template architect"); ok {
		t.Fatalf("already-installed template should not show Adopt Template button")
	}
	if err := tester.Click("Inspect Template architect"); err != nil {
		t.Fatalf("expected Inspect Template architect button: %v", err)
	}
	tester.Frame()
	if installCalls != 0 {
		t.Fatalf("expected 0 duplicate template install calls, got %d", installCalls)
	}
	if pg.TemplatesOpen() || pg.SelectedAgentID() != "architect" {
		t.Fatalf("expected clicking Added·View to close gallery and focus architect, open=%v selected=%q", pg.TemplatesOpen(), pg.SelectedAgentID())
	}

	// Direct AdoptTemplate call on an already-installed template also locates instead of cloning.
	pg.AdoptTemplate(sh, protocol.AgentTemplate{Id: "architect", Name: "系统架构师"}, "antigravity")
	if installCalls != 0 {
		t.Fatalf("expected AdoptTemplate guard to avoid duplicate install, got %d", installCalls)
	}
}

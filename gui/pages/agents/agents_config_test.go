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
		case protocol.OpAgentList.Op():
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
			}})}, nil
		case protocol.OpRuntimeList.Op():
			return bridge.CallReply{Payload: mustJSON(t, []protocol.RuntimeInfo{
				{Id: "claude", Preset: protocol.RuntimePreset{Label: "Claude Code"}, Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{})},
				{Id: "codex", Preset: protocol.RuntimePreset{Label: "Codex"}, Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{}), Models: &models},
			})}, nil
		case protocol.OpAgentUpdate.Op():
			if err := json.Unmarshal(payload, &saved); err != nil {
				t.Fatalf("unmarshal AgentUpdate: %v", err)
			}
			saveCount++
			return bridge.CallReply{Payload: mustJSON(t, saved)}, nil
		default:
			return bridge.CallReply{}, nil
		}
	})

	tester := myui.NewTester(sh.View, 1440, 960)
	defer tester.Close()
	tester.Frame()

	// LocateAgent should select worker-claude and sync editor fields.
	pg.runtimes = []protocol.RuntimeInfo{
		{Id: "claude", Preset: protocol.RuntimePreset{Label: "Claude Code"}, Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{})},
		{Id: "codex", Preset: protocol.RuntimePreset{Label: "Codex"}, Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{}), Models: &models},
	}
	if !pg.LocateAgent(sh, "worker-claude") {
		t.Fatalf("LocateAgent returned false")
	}
	tester.Frame()

	pg.editCode.Set("@backend")
	pg.editWorkdir.Set("/tmp/core-repo")
	pg.editPersona.Set("Always verify with go test before replying.")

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
	if err := tester.Click("agent-edit-save"); err != nil {
		t.Fatalf("click agent-edit-save: %v", err)
	}
	tester.Frame()

	if saveCount != 1 {
		t.Fatalf("expected 1 agent.update call, got %d", saveCount)
	}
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
}

func TestAgentConfigFormTogglesAndSavesSkills(t *testing.T) {
	var saved protocol.Agent
	var saveCount int

	pg, sh, _ := newAgentMemoryHarness(t, func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.OpAgentList.Op():
			return bridge.CallReply{Payload: mustJSON(t, []protocol.Agent{{
				Id:          "qa-bot",
				Code:        "qa-bot",
				Name:        "QA Verifier",
				Role:        protocol.AgentRoleWorker,
				Mode:        protocol.AgentExecutionModeManaged,
				Enabled:     true,
				Runtime:     "claude",
				PersonaMode: protocol.PersonaModeAppend,
				Toolsets:    []protocol.Toolset{protocol.ToolsetChannel},
				Skills:      []string{"reviewer"},
			}})}, nil
		case protocol.OpRuntimeList.Op():
			return bridge.CallReply{Payload: mustJSON(t, []protocol.RuntimeInfo{
				{Id: "claude", Preset: protocol.RuntimePreset{Label: "Claude Code"}, Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{})},
			})}, nil
		case protocol.OpSkillList.Op():
			return bridge.CallReply{Payload: mustJSON(t, []protocol.Skill{
				{Id: "reviewer", Name: "Code Review"},
				{Id: "e2e-verifier", Name: "E2E Verification"},
			})}, nil
		case protocol.OpAgentUpdate.Op():
			if err := json.Unmarshal(payload, &saved); err != nil {
				t.Fatalf("unmarshal AgentUpdate: %v", err)
			}
			saveCount++
			return bridge.CallReply{Payload: mustJSON(t, saved)}, nil
		default:
			return bridge.CallReply{}, nil
		}
	})

	tester := myui.NewTester(sh.View, 1440, 960)
	defer tester.Close()
	tester.Frame()

	if len(pg.skills) != 2 {
		t.Fatalf("expected 2 skills loaded from OpSkillList, got %+v", pg.skills)
	}
	if !pg.LocateAgent(sh, "qa-bot") {
		t.Fatalf("LocateAgent returned false")
	}
	tester.Frame()

	if err := tester.Click("agent-edit-skill-e2e-verifier"); err != nil {
		t.Fatalf("click agent-edit-skill-e2e-verifier: %v", err)
	}
	tester.Frame()
	if err := tester.Click("agent-edit-skill-reviewer"); err != nil {
		t.Fatalf("click agent-edit-skill-reviewer: %v", err)
	}
	tester.Frame()
	if err := tester.Click("agent-edit-save"); err != nil {
		t.Fatalf("click agent-edit-save: %v", err)
	}
	tester.Frame()

	if saveCount != 1 {
		t.Fatalf("expected 1 agent.update call, got %d", saveCount)
	}
	if !slices.Equal(saved.Skills, []string{"e2e-verifier"}) {
		t.Fatalf("expected saved skills [e2e-verifier], got %+v", saved.Skills)
	}
}

package desktop

import (
	"encoding/json"
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	pagesagents "vibevalley.dev/vibevalley/gui/pages/agents"
	pagesruntimes "vibevalley.dev/vibevalley/gui/pages/runtimes"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestSetupUXRuntimesDiagnosticMaskingAndEnvUndo(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	sh.Locale = protocol.LocaleZh
	st := wb.Runtimes
	st.SeedRuntimes([]protocol.RuntimeInfo{
		{
			Id:           "aider",
			Preset:       protocol.RuntimePreset{Id: "aider", Label: "Aider", Blurb: "Git pair programmer"},
			Installation: protocol.NewInstallationNotFound(),
			Settings: protocol.RuntimeSettings{
				Enabled: false,
				Env:     map[string]string{"OPENAI_API_KEY": "sk-123456789f2a"},
			},
		},
	}, "aider")
	seedSetupRuntimes(t, wb, stub)

	// #021 mask helper check
	if got := pagesruntimes.MaskEnvValue("sk-123456789f2a"); got != "sk-••••9f2a" {
		t.Fatalf("expected sk-••••9f2a, got %q", got)
	}

	sh.Navigate("/runtimes")
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// #008: Unavailable runtime diagnostic card + copy install command button
	if _, ok := tester.Find("runtime-missing-diagnostic-aider"); !ok {
		t.Fatalf("expected runtime-missing-diagnostic-aider card")
	}
	if err := tester.Click("runtime-copy-install-aider"); err != nil {
		t.Fatalf("click runtime-copy-install-aider: %v", err)
	}
	tester.Frame()

	// #021: Env vars default collapsed when non-empty; expand button reveals edit controls
	if _, ok := tester.Find("Add Env Var"); ok {
		t.Fatalf("expected env var editor to be collapsed by default when env vars exist")
	}
	if err := tester.Click("runtime-env-expand-aider"); err != nil {
		t.Fatalf("click runtime-env-expand-aider: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("Add Env Var"); !ok {
		t.Fatalf("expected Add Env Var after expanding env section")
	}

	// #068: Removing env var triggers 6s Undo toast and restores exact value
	if err := tester.Click("Remove Env OPENAI_API_KEY"); err != nil {
		t.Fatalf("click Remove Env OPENAI_API_KEY: %v", err)
	}
	tester.Frame()
	if _, exists := st.Runtimes()[0].Settings.Env["OPENAI_API_KEY"]; exists {
		t.Fatalf("expected OPENAI_API_KEY removed")
	}
	toasts := sh.Toasts.Items()
	var undoID string
	for i := len(toasts) - 1; i >= 0; i-- {
		if toasts[i].ActionLabel != "" {
			undoID = toasts[i].ID
			break
		}
	}
	if undoID == "" {
		t.Fatalf("expected Undo toast after removing env var")
	}
	if !sh.Toasts.TriggerAction(undoID) {
		t.Fatalf("expected Undo action to succeed")
	}
	if got := st.Runtimes()[0].Settings.Env["OPENAI_API_KEY"]; got != "sk-123456789f2a" {
		t.Fatalf("expected restored OPENAI_API_KEY=sk-123456789f2a, got %q", got)
	}
	if !slices.Contains(stub.CallOps(), protocol.OpRuntimeSettingUpdate.Op()) {
		t.Fatalf("expected runtime.setting.update RPC on undo")
	}
}

func TestSetupUXAgentsCapabilitiesOptimisticAdoptAndDeleteUndo(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	sh.Locale = protocol.LocaleZh
	st := wb.Agents
	stub.callFn = func(op string, raw json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.OpAgentList.Op():
			return setupReply(t, []protocol.Agent{
				{Id: "worker-claude", Code: "W-01", PersonaMode: protocol.PersonaModeAppend, Name: "Claude Worker", Role: protocol.AgentRoleWorker, Mode: protocol.AgentExecutionModeManaged, Runtime: "claude", Enabled: true},
			})
		case protocol.OpRuntimeList.Op():
			return setupReply(t, testSetupRuntimes())
		case protocol.OpAgentCreate.Op():
			var ag protocol.Agent
			_ = json.Unmarshal(raw, &ag)
			if ag.Id == "" {
				ag.Id = "qa-pro"
			}
			return setupReply(t, ag)
		}
		return bridge.CallReply{}, nil
	}

	// #011: Natural-language capability tags
	reviewCaps := pagesagents.CapabilityLabels(protocol.Agent{
		Name:            "代码审查官",
		Role:            protocol.AgentRoleWorker,
		DisallowedTools: []string{"write_file"},
		Toolsets:        []protocol.Toolset{protocol.ToolsetIssue},
	})
	if len(reviewCaps) == 0 || reviewCaps[0].Label != "仅只读审查" {
		t.Fatalf("expected 仅只读审查 for read-only agent, got %+v", reviewCaps)
	}
	researchCaps := pagesagents.CapabilityLabels(protocol.Agent{
		Name: "Scout",
		Role: protocol.AgentRoleWorker,
		Duty: "联网调研竞品",
	})
	hasWeb := false
	for _, c := range researchCaps {
		if c.Label == "可联网检索" {
			hasWeb = true
		}
	}
	if !hasWeb {
		t.Fatalf("expected 可联网检索 tag, got %+v", researchCaps)
	}

	sh.Navigate("/agents")
	tester := myui.NewTester(sh.View, 1440, 900)
	defer tester.Close()
	tester.Frame()

	// Creating a bot highlights the newly added bot row.
	if err := tester.Click(locales.RosterAdd()); err != nil {
		t.Fatalf("click RosterAdd: %v", err)
	}
	tester.Frame()
	if err := tester.Click("agent-create-name"); err != nil {
		t.Fatalf("focus agent-create-name: %v", err)
	}
	tester.Type("测试专家")
	tester.Frame()
	if err := tester.Click(locales.AgentsCreateTeammate()); err != nil {
		t.Fatalf("click create teammate: %v", err)
	}
	sh.Bump()
	tester.Frame()
	highlightedID := st.HighlightedAgentID()
	if highlightedID == "" {
		t.Fatalf("expected highlightedAgentID to be set after bot creation")
	}
	if _, ok := tester.Find("agent-highlighted-" + highlightedID); !ok {
		t.Fatalf("expected highlighted badge for newly created agent %s", highlightedID)
	}

	// #067: Deleting teammate caches JSON and 8s Undo rebuilds it via agent.create
	targetID := highlightedID
	st.DeleteByID(sh.App, targetID)
	sh.Bump()
	tester.Frame()
	toasts := sh.Toasts.Items()
	if len(toasts) == 0 || toasts[len(toasts)-1].ActionLabel == "" {
		t.Fatalf("expected Undo toast after deleting agent, got %+v", toasts)
	}
	if !sh.Toasts.TriggerAction(toasts[len(toasts)-1].ID) {
		t.Fatalf("expected agent delete Undo action to run")
	}
	found := false
	for _, ag := range st.Agents() {
		if ag.Id == targetID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected deleted agent %s to be rebuilt into st.agents on undo", targetID)
	}
	if !slices.Contains(stub.CallOps(), protocol.OpAgentCreate.Op()) {
		t.Fatalf("expected agent.create RPC on undo, got %v", stub.CallOps())
	}
	_ = json.Valid
}

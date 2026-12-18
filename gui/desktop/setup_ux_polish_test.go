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
	if !slices.Contains(stub.CallOps(), protocol.EndpointRuntimeSettingUpdate.Op()) {
		t.Fatalf("expected runtime.setting.update RPC on undo")
	}
}

func TestSetupUXAgentsCapabilitiesOptimisticAdoptAndDeleteUndo(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	sh.Locale = protocol.LocaleZh
	st := wb.Agents
	stub.callFn = func(op string, raw json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.EndpointAgentTemplateInstall.Op() {
			return setupReply(t, protocol.Agent{Id: "qa-pro", PersonaMode: protocol.PersonaModeAppend, Look: protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded}, Name: "测试专家", Role: protocol.AgentRoleWorker, Runtime: "claude", Enabled: true})
		}
		if op == protocol.EndpointAgentCreate.Op() {
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}

	// #011: Natural-language capability tags
	reviewCaps := pagesagents.CapabilityLabels(true, protocol.Agent{
		Name:            "代码审查官",
		Role:            protocol.AgentRoleWorker,
		DisallowedTools: []string{"write_file"},
		Toolsets:        []protocol.Toolset{protocol.ToolsetIssue},
	})
	if len(reviewCaps) == 0 || reviewCaps[0].Label != "仅只读审查" {
		t.Fatalf("expected 仅只读审查 for read-only agent, got %+v", reviewCaps)
	}
	researchCaps := pagesagents.CapabilityLabels(true, protocol.Agent{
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

	// #058: Adopting template highlights newly added agent
	st.AdoptTemplate(sh, protocol.AgentTemplate{
		Id:      "qa-pro",
		Name:    "测试专家",
		Role:    protocol.AgentRoleWorker,
		Duty:    "编写回归测试",
		Runtime: "claude",
	}, "claude")
	sh.MarkDirty()
	tester.Frame()
	highlightedID := st.HighlightedAgentID()
	if highlightedID == "" {
		t.Fatalf("expected highlightedAgentID to be set after optimistic template adoption")
	}
	if _, ok := tester.Find("agent-highlighted-" + highlightedID); !ok {
		t.Fatalf("expected highlighted badge for newly adopted agent %s", highlightedID)
	}

	// #067: Deleting teammate caches JSON and 8s Undo rebuilds it via agent.create
	targetID := highlightedID
	st.DeleteByID(sh, targetID)
	sh.MarkDirty()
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
	if !slices.Contains(stub.CallOps(), protocol.EndpointAgentCreate.Op()) {
		t.Fatalf("expected agent.create RPC on undo, got %v", stub.CallOps())
	}
	_ = json.Valid
}

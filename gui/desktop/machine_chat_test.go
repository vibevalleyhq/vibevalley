package desktop

import (
	"encoding/json"
	"testing"

	pagesprojects "vibevalley.dev/vibevalley/gui/pages/projects"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/testkit"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestMachineChatSelectorBashAndPromptRPC(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)

	// Seed a local repo with a real local path so we verify remote routing omits local cwd.
	repo := pagesprojects.BuildRepoEntry("demo-repo", t.TempDir(), nil, nil)
	wb.Projects.Repos = []*pagesprojects.RepoEntry{repo}
	wb.Projects.LocateRepo(sh, "demo-repo")

	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointSessionOpenWorkspace.Op():
			b, _ := json.Marshal(protocol.SessionWorkspace{
				Id: "sess-remote-1",
			})
			return bridge.CallReply{Payload: b}, nil
		case protocol.EndpointMachineExec.Op():
			b, _ := json.Marshal(protocol.MachineExecResult{
				MachineId: "gpu-box",
				Command:   "echo hello-remote",
				Stdout:    "hello-remote\n",
				ExitCode:  0,
			})
			return bridge.CallReply{Payload: b}, nil
		case protocol.EndpointSessionEventList.Op():
			b, _ := json.Marshal(protocol.SessionEventPage{Events: []protocol.SessionEvent{}})
			return bridge.CallReply{Payload: b}, nil
		}
		return bridge.CallReply{Payload: json.RawMessage(`{}`)}, nil
	}

	// Seed a remote online machine alongside local in the bridge's SessionsSlice.
	plat := protocol.MachinePlatformLinux
	status := protocol.MachineStatusOnline
	ss := sh.Bridge.Sessions()
	ss.Machines = []protocol.Machine{
		{Id: protocol.LocalMachineId, Name: "Local", Online: true},
		{
			Id:       "gpu-box",
			Name:     "GPU Box",
			Platform: &plat,
			Status:   &status,
			Online:   true,
			Runtimes: []string{"codex"},
		},
	}

	sh.Navigate(string(shell.RouteProjects))
	tt := testkit.NewTester(t, sh.View, 1440, 900)
	tt.Frame()

	// 1. Machine selector chip is visible and lists GPU Box.
	if err := tt.Click("chat-machine-select"); err != nil {
		t.Fatalf("click chat-machine-select: %v", err)
	}
	tt.Frame()
	if err := tt.Click("chat-machine-option-gpu-box"); err != nil {
		t.Fatalf("click chat-machine-option-gpu-box: %v", err)
	}
	tt.Frame()

	// 2. Submit `!echo hello-remote` -> opens remote workspace session and dispatches machine.exec
	//    both with machineId=gpu-box and cwd==nil.
	wb.Projects.ChatDraft.Set("!echo hello-remote")
	tt.Frame()
	if err := tt.Click("chat-send"); err != nil {
		t.Fatalf("click chat-send for !bash: %v", err)
	}

	var execPayload, openPayload json.RawMessage
	stub.mu.Lock()
	for _, call := range stub.log {
		if call.Op == protocol.EndpointMachineExec.Op() && len(execPayload) == 0 {
			execPayload = call.Payload
		}
		if call.Op == protocol.EndpointSessionOpenWorkspace.Op() && len(openPayload) == 0 {
			openPayload = call.Payload
		}
	}
	stub.mu.Unlock()
	if len(execPayload) == 0 {
		t.Fatalf("expected machine.exec RPC call, got ops=%v", stub.CallOps())
	}
	var execIn protocol.MachineExecInput
	if err := json.Unmarshal(execPayload, &execIn); err != nil {
		t.Fatalf("unmarshal machine.exec input: %v", err)
	}
	if execIn.MachineId != "gpu-box" || execIn.Command != "echo hello-remote" {
		t.Fatalf("unexpected machine.exec input: %+v", execIn)
	}
	if execIn.Cwd != nil {
		t.Fatalf("expected nil cwd for remote machine.exec, got %q", *execIn.Cwd)
	}

	if len(openPayload) == 0 {
		t.Fatalf("expected session.openWorkspace RPC call, got ops=%v", stub.CallOps())
	}
	var openIn protocol.SessionOpenWorkspaceInput
	if err := json.Unmarshal(openPayload, &openIn); err != nil {
		t.Fatalf("unmarshal session.openWorkspace input: %v", err)
	}
	if openIn.MachineId == nil || *openIn.MachineId != "gpu-box" {
		t.Fatalf("expected machineId=gpu-box in session.openWorkspace, got %+v", openIn)
	}
	if openIn.Cwd != nil {
		t.Fatalf("expected nil cwd for remote session.openWorkspace, got %q", *openIn.Cwd)
	}

	tt.Frame()
	testkit.AssertHygiene(t, tt, testkit.HygieneOptions{})
}

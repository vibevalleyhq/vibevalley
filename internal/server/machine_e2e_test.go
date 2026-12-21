package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/cli"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/servertest"
	"vibevalley.dev/vibevalley/pkg/oar"
)

func TestMachineE2ERemotePromptBashAndChannel(t *testing.T) {
	dir := t.TempDir()
	remoteWorkdir := filepath.Join(dir, "remote-home")
	if err := os.MkdirAll(remoteWorkdir, 0o755); err != nil {
		t.Fatalf("mkdir remoteWorkdir: %v", err)
	}

	cfg := ConfigForTest(dir)
	cfg.FakeMode = false
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{
		VoicePort: servertest.NewFakeVoicePort(),
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = app.Close(ctx)
	})

	// Enable remote listener so pairing + remote machine token auth work end-to-end.
	rStatus := callServerTyped[protocol.RemoteStatus](t, app, protocol.OpRemoteEnable.ID(), protocol.RemoteEnableRequest{
		BindAddr: new("127.0.0.1"),
		Port:     new(uint16(0)),
	})
	if !rStatus.Enabled || rStatus.Url == nil || *rStatus.Url == "" {
		t.Fatalf("remote.enable failed: %+v", rStatus)
	}
	t.Cleanup(func() {
		_, _ = app.Server().Call(context.Background(), gateway.LocalOwnerContext(), protocol.OpRemoteDisable.Op(), json.RawMessage(`{}`)), error(nil)
	})

	pairCode := callServerTyped[protocol.RemotePairCode](t, app, protocol.OpRemotePairCreate.ID(), nil)
	exchBody, _ := json.Marshal(protocol.RemotePairExchangeRequest{
		Code:       pairCode.Code,
		DeviceName: "GPU Box",
		Platform:   protocol.RemotePlatformMachine,
		Scope:      new(protocol.ScopeRemoteMachine),
	})
	httpResp, err := http.Post(*rStatus.Url+"/api/v1/remote/pair/exchange", "application/json", strings.NewReader(string(exchBody)))
	if err != nil {
		t.Fatalf("pair exchange HTTP: %v", err)
	}
	defer httpResp.Body.Close()
	var env struct {
		BizCode uint32          `json:"bizCode"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(httpResp.Body).Decode(&env); err != nil || env.BizCode != 0 {
		t.Fatalf("pair exchange decode: err=%v env=%+v", err, env)
	}
	var exchRes protocol.RemotePairExchangeResult
	if err := json.Unmarshal(env.Data, &exchRes); err != nil || exchRes.Token == "" {
		t.Fatalf("pair exchange result: err=%v res=%+v", err, exchRes)
	}

	// Start remote machine daemon with a scripted OAR runtime.
	var mu sync.Mutex
	var remotePrompts []string
	var remoteCwds []string
	script := oar.ComputedScript(func(ask *oar.TurnAsk) ([]oar.Step, error) {
		mu.Lock()
		remotePrompts = append(remotePrompts, ask.Prompt)
		remoteCwds = append(remoteCwds, ask.Cwd)
		mu.Unlock()
		return []oar.Step{
			oar.StepText("remote-reply:" + strings.TrimSpace(ask.Prompt)),
		}, nil
	})
	reg := oar.NewRegistry()
	reg.Register(oar.NewScriptedRuntime("codex", script))
	reg.Register(oar.NewScriptedRuntime("antigravity", script))

	daemonCtx, daemonCancel := context.WithCancel(context.Background())
	daemonDone := make(chan error, 1)
	go func() {
		daemonDone <- cli.RunMachineDaemon(daemonCtx, cli.MachineDaemonOptions{
			ServerURL: *rStatus.Url,
			Token:     exchRes.Token,
			MachineID: "gpu-box",
			Name:      "GPU Box",
			Workdir:   remoteWorkdir,
			Registry:  reg,
		})
	}()
	t.Cleanup(func() {
		daemonCancel()
		select {
		case <-daemonDone:
		case <-time.After(3 * time.Second):
			t.Errorf("machine daemon did not exit cleanly")
		}
	})

	// 1. Wait until remote machine "gpu-box" appears online in machine.list.
	deadline := time.Now().Add(5 * time.Second)
	var found bool
	for time.Now().Before(deadline) {
		list := callServerTyped[[]protocol.Machine](t, app, protocol.OpMachineList.ID(), nil)
		for _, m := range list {
			if m.Id == "gpu-box" && m.Online {
				found = true
				break
			}
		}
		if found {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !found {
		t.Fatalf("timed out waiting for remote machine gpu-box to register online")
	}

	// 2. Direct bash execution on remote machine: success + timeout enforcement.
	execRes := callServerTyped[protocol.MachineExecResult](t, app, protocol.OpMachineExec.ID(), protocol.MachineExecInput{
		MachineId: "gpu-box",
		Command:   "echo hi-from-remote && pwd",
	})
	if execRes.ExitCode != 0 || execRes.TimedOut {
		t.Fatalf("expected exit 0, got %+v", execRes)
	}
	if !strings.Contains(execRes.Stdout, "hi-from-remote") || !strings.Contains(execRes.Stdout, remoteWorkdir) {
		t.Fatalf("unexpected remote exec stdout: %q", execRes.Stdout)
	}

	timeoutMs := int64(200)
	toRes := callServerTyped[protocol.MachineExecResult](t, app, protocol.OpMachineExec.ID(), protocol.MachineExecInput{
		MachineId: "gpu-box",
		Command:   "sleep 3",
		TimeoutMs: &timeoutMs,
	})
	if !toRes.TimedOut || toRes.ExitCode != 124 {
		t.Fatalf("expected timeout exit 124, got %+v", toRes)
	}

	// 3. OAR prompt session routed to remote machine.
	ws := callServerTyped[protocol.SessionWorkspace](t, app, protocol.OpSessionOpenWorkspace.ID(), protocol.SessionOpenWorkspaceInput{
		Runtime:   "codex",
		MachineId: new("gpu-box"),
	})
	if string(ws.Id) == "" {
		t.Fatalf("expected non-empty session workspace id")
	}
	_ = callServerTyped[protocol.Session](t, app, protocol.OpSessionSend.ID(), protocol.SessionSendInput{
		Id:   ws.Id,
		Text: "check gpu status",
	})

	deadline = time.Now().Add(5 * time.Second)
	var gotRemoteReply bool
	for time.Now().Before(deadline) {
		page := callServerTyped[protocol.SessionEventPage](t, app, protocol.OpSessionEventList.ID(), protocol.SessionEventListInput{
			Id: ws.Id,
		})
		for _, ev := range page.Events {
			if strings.Contains(ev.Text, "remote-reply:check gpu status") {
				gotRemoteReply = true
				break
			}
		}
		if gotRemoteReply {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !gotRemoteReply {
		t.Fatalf("timed out waiting for remote OAR reply in session events")
	}

	mu.Lock()
	if len(remoteCwds) == 0 || remoteCwds[0] != remoteWorkdir {
		mu.Unlock()
		t.Fatalf("expected remote OAR session cwd=%q, got %v", remoteWorkdir, remoteCwds)
	}
	mu.Unlock()

	// 4. Channel multi-machine: /machine gpu-box, !echo chan-bash, and prompt turn.
	gpuBot := callServerTyped[protocol.Agent](t, app, protocol.OpAgentCreate.ID(), protocol.Agent{
		Id:          "gpu-bot",
		Code:        "gpubot",
		Name:        "GPU Bot",
		Role:        protocol.AgentRoleWorker,
		Mode:        protocol.AgentExecutionModeManaged,
		PersonaMode: protocol.PersonaModeAppend,
		Look:        protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded},
		Enabled:     true,
		Runtime:     "codex",
	})
	chID := callServerTyped[string](t, app, protocol.OpChannelCreate.ID(), protocol.ChannelRequest{
		Name:    "ops-gpu",
		Members: []string{gpuBot.Id},
	})
	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.OpChannelMessageSend.ID(), protocol.SayRequest{
		Id:   chID,
		Text: "/machine gpu-box",
	})
	msgs := waitForChannelMessages(t, app, chID, 2)
	if !strings.Contains(msgs[len(msgs)-1].Text, "gpu-box") {
		t.Fatalf("expected /machine confirmation mentioning gpu-box, got %q", msgs[len(msgs)-1].Text)
	}

	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.OpChannelMessageSend.ID(), protocol.SayRequest{
		Id:   chID,
		Text: "!echo chan-bash-ok",
	})
	msgs = waitForChannelMessages(t, app, chID, 4)
	if !strings.Contains(msgs[len(msgs)-1].Text, "chan-bash-ok") {
		t.Fatalf("expected !echo output in channel, got %q", msgs[len(msgs)-1].Text)
	}

	_ = callServerTyped[protocol.ChatMessage](t, app, protocol.OpChannelMessageSend.ID(), protocol.SayRequest{
		Id:   chID,
		Text: "run remote diagnosis",
	})
	msgs = waitForChannelMessages(t, app, chID, 6)
	if !strings.Contains(msgs[len(msgs)-1].Text, "remote-reply:") {
		t.Fatalf("expected remote OAR reply in channel, got %q", msgs[len(msgs)-1].Text)
	}
}

package pool

import (
	"context"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
)

func TestRunLocalBashSuccessExitCodeAndTimeout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	res, err := RunLocalBash(context.Background(), ExecRequest{
		Command: "echo hello-stdout && echo hello-stderr >&2",
		Cwd:     dir,
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("RunLocalBash: %v", err)
	}
	if res.ExitCode != 0 || res.TimedOut || res.Truncated {
		t.Fatalf("unexpected res: %+v", res)
	}
	if strings.TrimSpace(res.Stdout) != "hello-stdout" || strings.TrimSpace(res.Stderr) != "hello-stderr" {
		t.Fatalf("unexpected stdout=%q stderr=%q", res.Stdout, res.Stderr)
	}

	failRes, err := RunLocalBash(context.Background(), ExecRequest{
		Command: "exit 7",
		Cwd:     dir,
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("RunLocalBash exit 7: %v", err)
	}
	if failRes.ExitCode != 7 || failRes.TimedOut {
		t.Fatalf("expected exit 7, got %+v", failRes)
	}

	toRes, err := RunLocalBash(context.Background(), ExecRequest{
		Command: "sleep 5",
		Cwd:     dir,
		Timeout: time.Second,
	})
	if err != nil {
		t.Fatalf("RunLocalBash timeout: %v", err)
	}
	if !toRes.TimedOut || toRes.ExitCode != 124 {
		t.Fatalf("expected timedOut=true exit=124, got %+v", toRes)
	}
}

func TestRemoteMachineExecRoundTrip(t *testing.T) {
	t.Parallel()
	outgoing := make(chan machineproto.MachineWireFrame, 4)
	hello := &machineproto.MachineHello{
		MachineId: "gpu-box",
		Name:      "GPU Box",
		Platform:  protocol.MachinePlatformLinux,
	}
	rm := NewRemoteMachine(hello, 1, outgoing, 1000)
	defer rm.Close()

	done := make(chan struct{})
	go func() { //ward:allow bare-go
		defer close(done)
		frame := <-outgoing
		if frame.Type != machineproto.MachineWireFrameTypeMachineExec || frame.MachineExec == nil {
			t.Errorf("expected machine.exec frame, got %+v", frame)
			return
		}
		rm.HandleExecResult(machineproto.MachineExecResult{
			RequestId:  frame.MachineExec.RequestId,
			Ok:         true,
			Cwd:        "/srv/work",
			Stdout:     "NVIDIA RTX 4090\n",
			ExitCode:   0,
			DurationMs: 12,
		})
	}()

	res, err := rm.Exec(context.Background(), ExecRequest{
		Command: "nvidia-smi",
		Timeout: 5 * time.Second,
	})
	<-done
	if err != nil {
		t.Fatalf("RemoteMachine.Exec: %v", err)
	}
	if res.Cwd != "/srv/work" || strings.TrimSpace(res.Stdout) != "NVIDIA RTX 4090" || res.ExitCode != 0 {
		t.Fatalf("unexpected remote exec result: %+v", res)
	}
}

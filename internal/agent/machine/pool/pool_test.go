package pool

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

type fakeRuntime struct {
	id   string
	name string
}

func (f *fakeRuntime) ID() string          { return f.id }
func (f *fakeRuntime) DisplayName() string { return f.name }
func (f *fakeRuntime) Capabilities() oarcore.Capabilities {
	return oarcore.Capabilities{Resume: true, Steer: true}
}
func (f *fakeRuntime) RefusedOptions() []oarcore.RefusableOption { return nil }
func (f *fakeRuntime) Installation(_ context.Context) oarcore.Installation {
	return oarcore.Installation{Kind: oarcore.InstallAvailable}
}
func (f *fakeRuntime) ProbesStartAgent() bool { return false }
func (f *fakeRuntime) ListModels(_ context.Context) ([]oarcore.ModelInfo, error) {
	return nil, nil
}
func (f *fakeRuntime) Open(_ context.Context, _ oarcore.SessionOptions) (oarcore.Session, error) {
	return nil, oarcore.UnsupportedError("open", "fake")
}
func (f *fakeRuntime) AccountUsage(_ context.Context) (oarcore.AccountUsage, error) {
	return oarcore.AccountUsage{Kind: oarcore.AccountUsageUnsupported}, nil
}

func TestMachineRegistryRoutingAndEvents(t *testing.T) {
	reg := NewMachineRegistry()
	evCh, unsub := reg.Subscribe()
	defer unsub()

	local := NewLocalMachineFromRuntimes([]oarcore.Runtime{&fakeRuntime{id: "claude", name: "Claude"}})
	reg.Register(local)

	out := make(chan machineproto.MachineWireFrame, 16)
	remote := NewRemoteMachine(&machineproto.MachineHello{
		MachineId: "gpu-box",
		Name:      "GPU Box",
		Platform:  protocol.MachinePlatformLinux,
		Ephemeral: false,
		Runtimes: []protocol.MachineRuntimeSummary{
			{Id: "codex", Label: "Codex", Available: true},
		},
	}, 1, out, 1000)
	reg.Register(remote)

	if reg.Len() != 2 {
		t.Fatalf("expected 2 machines, got %d", reg.Len())
	}
	list := reg.List()
	if !list[0].Local || list[0].MachineID != LocalMachineID || list[1].MachineID != "gpu-box" {
		t.Fatalf("unexpected list order: %+v", list)
	}

	// ResolveLocalOrAny prefers local for claude, falls back to remote for codex.
	m, rt := reg.ResolveLocalOrAny("claude")
	if m == nil || m.MachineID() != LocalMachineID || rt.ID() != "claude" {
		t.Fatalf("expected local/claude, got %v / %v", m, rt)
	}
	m2, rt2 := reg.ResolveLocalOrAny("codex")
	if m2 == nil || m2.MachineID() != "gpu-box" || rt2.ID() != "codex" {
		t.Fatalf("expected gpu-box/codex, got %v / %v", m2, rt2)
	}

	// Explicit Resolve finds remote target even when offline.
	remote.OnDisconnect(1)
	if m3, _ := reg.ResolveLocalOrAny("codex"); m3 != nil {
		t.Fatal("offline remote must not be returned by ResolveLocalOrAny")
	}
	m4, rt4 := reg.Resolve(protocol.NewRuntimeRef("gpu-box", "codex"))
	if m4 == nil || rt4 == nil || m4.Descriptor().Status != protocol.MachineStatusOffline {
		t.Fatalf("explicit Resolve should return offline machine, got %v", m4)
	}

	// Verify registry events were emitted.
	e1 := <-evCh
	e2 := <-evCh
	if e1.Kind != EventRegistered || e2.Kind != EventRegistered {
		t.Fatalf("expected 2 Registered events, got %v, %v", e1.Kind, e2.Kind)
	}
}

func TestRemoteMachineSessionOpenReconnectAttachAndEphemeralDisconnect(t *testing.T) {
	out := make(chan machineproto.MachineWireFrame, 16)
	hello := &machineproto.MachineHello{
		MachineId: "box-1",
		Name:      "Box 1",
		Platform:  protocol.MachinePlatformLinux,
		Ephemeral: false,
		Runtimes:  []protocol.MachineRuntimeSummary{{Id: "claude", Label: "Claude", Available: true}},
	}
	remote := NewRemoteMachine(hello, 1, out, 100)
	rt := remote.Runtime("claude")
	if rt == nil {
		t.Fatal("expected claude runtime")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Respond to session.open asynchronously.
	openErrCh := make(chan error, 1)
	sessCh := make(chan oarcore.Session, 1)
	go func() {
		sid := "s-remote-1"
		s, err := rt.Open(ctx, oarcore.SessionOptions{
			Cwd:            "/workspace",
			RemoteDispatch: &RemoteDispatchMeta{SessionID: &sid},
		})
		if err != nil {
			openErrCh <- err
			return
		}
		sessCh <- s
	}()

	openFrame := <-out
	if openFrame.Type != machineproto.MachineWireFrameTypeMachineSessionOpen || openFrame.MachineSessionOpen == nil {
		t.Fatalf("expected session.open frame, got %+v", openFrame)
	}
	remote.HandleSessionOpened(machineproto.MachineSessionOpened{
		RequestId: openFrame.MachineSessionOpen.RequestId,
		SessionId: openFrame.MachineSessionOpen.SessionId,
		Ok:        true,
	})

	var sess oarcore.Session
	select {
	case err := <-openErrCh:
		t.Fatalf("Open failed: %v", err)
	case sess = <-sessCh:
	}

	// Deliver an event and verify sequence tracking + reconnect attach replay.
	evBytes, _ := json.Marshal(oarcore.EventKind{Type: oarcore.EventTextDelta, Text: "hello"})
	remote.HandleSessionEvent(machineproto.MachineSessionEvent{
		SessionId: sess.ID(),
		Seq:       7,
		At:        200,
		EventJson: string(evBytes),
	})

	ev := <-sess.EventsWithHistory()
	if ev.Seq != 7 || ev.Kind.Text != "hello" {
		t.Fatalf("unexpected replayed event: %+v", ev)
	}

	out2 := make(chan machineproto.MachineWireFrame, 16)
	attaches := remote.Reconnect(hello, 2, out2, 300)
	if len(attaches) != 1 || attaches[0].SessionId != sess.ID() || attaches[0].AfterSeq != 7 {
		t.Fatalf("expected attach afterSeq=7, got %+v", attaches)
	}

	// Ephemeral sandbox disconnects should abruptly end active sessions.
	ephOut := make(chan machineproto.MachineWireFrame, 16)
	eph := NewRemoteMachine(&machineproto.MachineHello{
		MachineId: "sandbox-1",
		Name:      "Sandbox",
		Platform:  protocol.MachinePlatformContainer,
		Ephemeral: true,
		Runtimes:  []protocol.MachineRuntimeSummary{{Id: "claude", Label: "Claude", Available: true}},
	}, 1, ephOut, 400)
	ephRt := eph.Runtime("claude")
	go func() {
		f := <-ephOut
		eph.HandleSessionOpened(machineproto.MachineSessionOpened{
			RequestId: f.MachineSessionOpen.RequestId,
			SessionId: f.MachineSessionOpen.SessionId,
			Ok:        true,
		})
	}()
	ephSess, err := ephRt.Open(ctx, oarcore.SessionOptions{})
	if err != nil {
		t.Fatalf("ephemeral open failed: %v", err)
	}
	isEph, transitioned := eph.OnDisconnect(1)
	if !isEph || !transitioned {
		t.Fatalf("expected ephemeral disconnect transition")
	}
	if err := ephSess.Wait(ctx); err != nil {
		t.Fatalf("expected ephemeral session to terminate on disconnect: %v", err)
	}
}

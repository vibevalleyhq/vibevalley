package agent

import (
	"context"
	"encoding/base64"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	machineproto "vibevalley.dev/vibevalley/internal/protocol/machine"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	oarcore "vibevalley.dev/vibevalley/pkg/oar/core"
)

type stubMachineHost struct {
	tasks       *kitcore.TaskGroup
	mu          sync.Mutex
	now         int64
	live        map[string]protocol.Machine
	dirty       protocol.SliceMask
	attachments map[string]struct {
		mime string
		data []byte
	}
}

func newStubMachineHost(tasks *kitcore.TaskGroup) *stubMachineHost {
	return &stubMachineHost{
		tasks: tasks,
		now:   1_000,
		live:  make(map[string]protocol.Machine),
		attachments: map[string]struct {
			mime string
			data []byte
		}{
			"att-1": {mime: "image/png", data: []byte("png-bytes")},
		},
	}
}

func (h *stubMachineHost) Now() int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.now += 10
	return h.now
}
func (h *stubMachineHost) Tasks() *kitcore.TaskGroup { return h.tasks }
func (h *stubMachineHost) MarkDirty(mask protocol.SliceMask) {
	h.mu.Lock()
	h.dirty |= mask
	h.mu.Unlock()
}
func (h *stubMachineHost) UpsertLiveMachine(m protocol.Machine) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.live[m.Id] = m
	return true
}
func (h *stubMachineHost) RemoveLiveMachine(id string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.live[id]
	delete(h.live, id)
	return ok
}
func (h *stubMachineHost) ReadAttachmentBytes(_ context.Context, id string) (string, []byte, *protocol.ApiError) {
	h.mu.Lock()
	defer h.mu.Unlock()
	item, ok := h.attachments[id]
	if !ok {
		return "", nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
	}
	return item.mime, append([]byte(nil), item.data...), nil
}

type emptyLocalProvider struct{}

func (emptyLocalProvider) Get(string) oarcore.Runtime { return nil }
func (emptyLocalProvider) List() []oarcore.Runtime    { return nil }

func TestValidRemoteMachineID(t *testing.T) {
	for _, good := range []string{"mac-mini", "sandbox_01", "host.east:1"} {
		if !ValidRemoteMachineID(good) {
			t.Fatalf("expected %q to be valid", good)
		}
	}
	for _, bad := range []string{"", "   ", LocalMachineID, "a/b", "bad id"} {
		if ValidRemoteMachineID(bad) {
			t.Fatalf("expected %q to be invalid", bad)
		}
	}
}

func TestMachineServiceHelloInventoryAttachmentAndDisconnect(t *testing.T) {
	tg := kitcore.NewTaskGroup(context.Background())
	defer tg.Shutdown(time.Second)

	host := newStubMachineHost(tg)
	svc := OpenMachineService(host, emptyLocalProvider{}, "0.1.0-test")
	defer svc.Close()

	if list := svc.List(); len(list) != 1 || list[0].Id != LocalMachineID {
		t.Fatalf("expected only local machine initially, got %+v", list)
	}

	incoming := make(chan machineproto.MachineWireFrame, 8)
	outgoing := make(chan machineproto.MachineWireFrame, 8)
	svc.AcceptConnection(incoming, outgoing)

	// Send Hello for an ephemeral remote machine.
	incoming <- machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineHello,
		MachineHello: &machineproto.MachineHello{
			MachineId: "remote-1",
			Name:      "Linux Box",
			Platform:  protocol.MachinePlatformLinux,
			Ephemeral: true,
			Runtimes: []protocol.MachineRuntimeSummary{
				{Id: "claude", Label: "Claude", Available: true},
			},
		},
	}

	select {
	case ack := <-outgoing:
		if ack.Type != machineproto.MachineWireFrameTypeMachineHelloAck || ack.MachineHelloAck == nil || ack.MachineHelloAck.MachineId != "remote-1" {
			t.Fatalf("unexpected hello ack frame: %+v", ack)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for hello ack frame")
	}

	if got := svc.ResolveMachine("remote-1"); got == nil {
		t.Fatal("expected remote-1 to be registered after hello")
	}

	// Send AttachmentFetch request and verify base64 payload reply.
	incoming <- machineproto.MachineWireFrame{
		Type: machineproto.MachineWireFrameTypeMachineAttachmentFetch,
		MachineAttachmentFetch: &machineproto.MachineAttachmentFetch{
			RequestId:    "req-att-1",
			AttachmentId: "att-1",
		},
	}
	select {
	case resp := <-outgoing:
		if resp.Type != machineproto.MachineWireFrameTypeMachineAttachmentData || resp.MachineAttachmentData == nil || resp.MachineAttachmentData.RequestId != "req-att-1" {
			t.Fatalf("unexpected attachment result frame: %+v", resp)
		}
		data := resp.MachineAttachmentData
		if !data.Ok || data.Mime == nil || *data.Mime != "image/png" || data.BytesB64 == nil {
			t.Fatalf("expected ok mime/data in attachment result: %+v", data)
		}
		decoded, err := base64.StdEncoding.DecodeString(*data.BytesB64)
		if err != nil || string(decoded) != "png-bytes" {
			t.Fatalf("decoded attachment mismatch: %q err=%v", string(decoded), err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for attachment result")
	}

	// Closing incoming disconnects the ephemeral machine and removes it from registry.
	close(incoming)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if svc.ResolveMachine("remote-1") == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if svc.ResolveMachine("remote-1") != nil {
		t.Fatal("expected ephemeral remote-1 to be removed after disconnect")
	}
}

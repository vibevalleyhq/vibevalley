package vdp

import (
	"encoding/json"
	"os"
	"testing"

	"vibevalley.dev/vibevalley/internal/env"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
)

func TestDebugEndpointWriteReadCloseAndStalePID(t *testing.T) {
	dir := t.TempDir()
	info := vdpproto.VdpEndpointInfo{
		ProtocolVersion:  vdpproto.VdpProtocolVersion,
		Pid:              uint32(os.Getpid()),
		Channel:          "dev",
		AppVersion:       "0.1.0",
		Home:             dir,
		Port:             9222,
		HttpUrl:          "http://127.0.0.1:9222",
		AutomationSocket: "/tmp/vv-auto.sock",
		Token:            "tok",
		StartedAt:        100,
	}
	g, err := WriteDebugEndpoint(dir, info)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := ReadDebugEndpoint(dir)
	if !ok || got.Port != 9222 || got.AutomationSocket != "/tmp/vv-auto.sock" {
		t.Fatalf("unexpected vdp: %+v %v", got, ok)
	}
	_ = g.Close()
	if _, ok := ReadDebugEndpoint(dir); ok {
		t.Fatal("expected debug.json removed")
	}

	stale := info
	stale.Pid = 1 << 22
	raw, _ := json.Marshal(stale)
	_ = os.WriteFile(env.DebugJSONPath(dir), raw, 0o600)
	if _, ok := ReadDebugEndpoint(dir); ok {
		t.Fatal("stale PID should not be read")
	}
}

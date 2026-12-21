package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	vdpproto "vibevalley.dev/vibevalley/internal/protocol/vdp"
	"vibevalley.dev/vibevalley/pkg/nativeabi"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

func TestIsRuntimeInstallationAvailable(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "protocol available", raw: `{"status":"available","path":"/usr/bin/claude"}`, want: true},
		{name: "protocol not_found", raw: `{"status":"not_found"}`, want: false},
		{name: "protocol checking", raw: `{"status":"checking"}`, want: false},
		{name: "protocol unsupported", raw: `{"status":"unsupported","reason":"os"}`, want: false},
		{name: "status unavailable", raw: `{"status":"unavailable"}`, want: false},
		{name: "string available", raw: `"available"`, want: true},
		{name: "string unavailable", raw: `"unavailable"`, want: false},
		{name: "object with unavailable key", raw: `{"unavailable":true}`, want: false},
		{name: "empty", raw: ``, want: false},
		{name: "null", raw: `null`, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isRuntimeInstallationAvailable(json.RawMessage(tc.raw)); got != tc.want {
				t.Fatalf("isRuntimeInstallationAvailable(%s) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestDoctorUnavailableRuntimeAndMetricsFlag(t *testing.T) {
	runtimesPayload := `[{"id":"claude","installation":"unavailable"},{"id":"codex","installation":{"status":"not_found"}}]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"ok":true,"version":"1.0.0-test"}}`))
		case "/api/v1/slice/board":
			sw, err := kitnet.NewSSEWriter(w)
			if err != nil {
				return
			}
			_ = sw.Send(kitnet.SSEEvent{ID: "7", Data: `{"seq":7,"issues":[]}`})
		case "/api/v1/runtime/list":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":` + runtimesPayload + `}`))
		case "/api/v1/debug/snapshot":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"bizCode":0,"message":"ok","data":{"uptimeMs":1234,"sessions":2}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	home := t.TempDir()
	runCmd := func(args ...string) (int, string, string) {
		var outBuf, errBuf bytes.Buffer
		full := append([]string{"--server", srv.URL}, args...)
		code := Run(context.Background(), full, RunOptions{
			Home:  home,
			Out:   &outBuf,
			Err:   &errBuf,
			Stdin: strings.NewReader(""),
		})
		return code, outBuf.String(), errBuf.String()
	}

	// Unavailable runtimes must fail the runtimes check instead of matching substring "available".
	code, out, errOut := runCmd("doctor", "--timeout", "2", "--json")
	if code == ExitOK {
		t.Fatalf("expected non-zero exit when runtimes are unavailable, got 0; out=%s err=%s", out, errOut)
	}
	var checks []doctorCheck
	if err := json.Unmarshal([]byte(out), &checks); err != nil {
		t.Fatalf("parse doctor JSON: %v (out=%s)", err, out)
	}
	var rtCheck *doctorCheck
	for i := range checks {
		if checks[i].Check == "runtimes" {
			rtCheck = &checks[i]
			break
		}
	}
	if rtCheck == nil || rtCheck.OK || len(rtCheck.Installed) != 0 {
		t.Fatalf("expected failed runtimes check with 0 installed, got %+v", rtCheck)
	}

	// With an available runtime and --metrics, doctor succeeds and includes the metrics check.
	runtimesPayload = `[{"id":"claude","installation":{"status":"available","path":"/usr/bin/claude"}},{"id":"codex","installation":"unavailable"}]`
	code, out, errOut = runCmd("doctor", "--timeout", "2", "--metrics", "--json")
	if code != ExitOK {
		t.Fatalf("expected ExitOK for doctor --metrics, got %d; out=%s err=%s", code, out, errOut)
	}
	checks = nil
	if err := json.Unmarshal([]byte(out), &checks); err != nil {
		t.Fatalf("parse doctor --metrics JSON: %v (out=%s)", err, out)
	}
	var metricsCheck, abiCheck *doctorCheck
	rtCheck = nil
	for i := range checks {
		switch checks[i].Check {
		case "runtimes":
			rtCheck = &checks[i]
		case "metrics":
			metricsCheck = &checks[i]
		case "native_abi":
			abiCheck = &checks[i]
		}
	}
	if rtCheck == nil || !rtCheck.OK || len(rtCheck.Installed) != 1 || rtCheck.Installed[0] != "claude" {
		t.Fatalf("unexpected runtimes check: %+v", rtCheck)
	}
	if metricsCheck == nil || !metricsCheck.OK || !strings.Contains(string(metricsCheck.Metrics), `"uptimeMs":1234`) {
		t.Fatalf("unexpected metrics check: %+v", metricsCheck)
	}
	if abiCheck == nil || !abiCheck.OK {
		t.Fatalf("expected native_abi check present and OK=true, got %+v", abiCheck)
	}
}

func TestEvaluateNativeABIReports(t *testing.T) {
	// Optional subsystem degradation stays OK=true with Why listing degraded symbol.
	degraded := evaluateNativeABIReports([]nativeabi.ProbeReport{
		{Subsystem: "os.core", Available: true, Bound: 5, Total: 5},
		{Subsystem: "voiceio", Available: true, Degraded: true, Bound: 4, Total: 5, Detail: "optional symbols unavailable: pa_strerror"},
	})
	if !degraded.OK || !strings.Contains(degraded.Why, "pa_strerror") {
		t.Fatalf("expected OK=true with degraded optional symbol in Why, got %+v", degraded)
	}

	// Missing required core OS library fails native_abi check with OK=false.
	failedCore := evaluateNativeABIReports([]nativeabi.ProbeReport{
		{Subsystem: "os.core", Available: false, Bound: 0, Total: 1, Missing: []string{"getpid"}},
	})
	if failedCore.OK || !strings.Contains(failedCore.Why, "getpid") {
		t.Fatalf("expected OK=false when os.core fails, got %+v", failedCore)
	}
}

func TestDebugCommandsNoLiveVDPGate(t *testing.T) {
	orig := discoverLocalVDPEndpoints
	discoverLocalVDPEndpoints = func(_ []string) []vdpproto.VdpEndpointInfo { return nil }
	t.Cleanup(func() { discoverLocalVDPEndpoints = orig })

	home := t.TempDir()
	cmds := [][]string{
		{"debug", "discover"},
		{"debug", "version"},
		{"debug", "state"},
		{"debug", "call", "Page.getMetrics", `{}`},
	}
	for _, args := range cmds {
		var outBuf, errBuf bytes.Buffer
		code := Run(context.Background(), args, RunOptions{
			Home:  home,
			Out:   &outBuf,
			Err:   &errBuf,
			Stdin: strings.NewReader(""),
		})
		if code != ExitUnreachable {
			t.Fatalf("cmd %v: got exit %d, want %d (out=%s err=%s)", args, code, ExitUnreachable, outBuf.String(), errBuf.String())
		}
		if !strings.Contains(errBuf.String(), `"tag":"VDP"`) {
			t.Fatalf("cmd %v: expected VDP error envelope, got %s", args, errBuf.String())
		}
	}
}

func TestDebugCommandsLiveVDPGate(t *testing.T) {
	const vdpToken = "vv_test_vdp_secret_token_99"
	var lastReq vdpCommandRequest

	vdpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+vdpToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/json/version":
			_, _ = w.Write([]byte(`{"protocolVersion":"1","pid":4242,"channel":"dev","appVersion":"0.9.0","automationSocket":"/tmp/vv-auto.sock"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/vdp":
			if err := json.NewDecoder(r.Body).Decode(&lastReq); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			switch lastReq.Method {
			case string(vdpproto.VdpCommandShellGetState):
				_, _ = w.Write([]byte(`{"id":"cli-1","ok":true,"result":{"route":"/projects","loaded":true}}`))
			case string(vdpproto.VdpCommandShellNavigate):
				_, _ = w.Write([]byte(`{"id":"cli-1","ok":true,"result":{"route":"/notes","params":` + string(lastReq.Params) + `}}`))
			case "Shell.fail":
				_, _ = w.Write([]byte(`{"id":"cli-1","ok":false,"error":"route failed"}`))
			default:
				_, _ = w.Write([]byte(`{"id":"cli-1","ok":false,"error":"unknown method"}`))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer vdpSrv.Close()

	home := t.TempDir()
	info := vdpproto.VdpEndpointInfo{
		ProtocolVersion:  vdpproto.VdpProtocolVersion,
		Pid:              uint32(os.Getpid()),
		Channel:          "dev",
		AppVersion:       "0.9.0",
		Home:             home,
		Port:             1,
		HttpUrl:          vdpSrv.URL,
		AutomationSocket: "/tmp/vv-auto.sock",
		Token:            vdpToken,
		StartedAt:        time.Now().UnixMilli(),
	}
	guard, err := env.WriteDebugEndpoint(home, info)
	if err != nil {
		t.Fatalf("WriteDebugEndpoint: %v", err)
	}
	defer guard.Close()

	runCmd := func(args ...string) (int, string, string) {
		var outBuf, errBuf bytes.Buffer
		code := Run(context.Background(), args, RunOptions{
			Home:  home,
			Out:   &outBuf,
			Err:   &errBuf,
			Stdin: strings.NewReader(""),
		})
		return code, outBuf.String(), errBuf.String()
	}

	// 1. debug discover finds the live endpoint, exposes automationSocket, and does not leak its bearer token.
	code, out, errOut := runCmd("debug", "discover", "--json")
	if code != ExitOK || !strings.Contains(out, vdpSrv.URL) || !strings.Contains(out, "/tmp/vv-auto.sock") {
		t.Fatalf("debug discover failed (%d): out=%s err=%s", code, out, errOut)
	}
	if strings.Contains(out, vdpToken) {
		t.Fatalf("debug discover leaked bearer token in stdout: %s", out)
	}

	// 2. debug version calls GET /json/version.
	code, out, errOut = runCmd("debug", "version", "--json")
	if code != ExitOK || !strings.Contains(out, `"appVersion":"0.9.0"`) || !strings.Contains(out, "/tmp/vv-auto.sock") {
		t.Fatalf("debug version failed (%d): out=%s err=%s", code, out, errOut)
	}

	// 3. debug state calls POST /vdp with Shell.getState.
	code, out, errOut = runCmd("debug", "state", "--json")
	if code != ExitOK || !strings.Contains(out, `"/projects"`) {
		t.Fatalf("debug state failed (%d): out=%s err=%s", code, out, errOut)
	}
	if lastReq.Method != string(vdpproto.VdpCommandShellGetState) {
		t.Fatalf("debug state sent method %q, want %q", lastReq.Method, vdpproto.VdpCommandShellGetState)
	}

	// 4. debug call forwards method and params verbatim.
	code, out, errOut = runCmd("debug", "call", "Shell.navigate", `{"route":"/notes"}`, "--json")
	if code != ExitOK || !strings.Contains(out, `"/notes"`) {
		t.Fatalf("debug call failed (%d): out=%s err=%s", code, out, errOut)
	}
	if lastReq.Method != "Shell.navigate" {
		t.Fatalf("debug call sent method %q, want Shell.navigate", lastReq.Method)
	}

	// 5. debug call rejects invalid JSON params with ExitUsage (2).
	code, _, errOut = runCmd("debug", "call", "Shell.navigate", `{bad-json`)
	if code != ExitUsage || !strings.Contains(errOut, `"InvalidJSON"`) {
		t.Fatalf("expected ExitUsage/InvalidJSON, got %d err=%s", code, errOut)
	}

	// 6. debug call propagates VDP ok:false as non-zero exit.
	code, _, errOut = runCmd("debug", "call", "Shell.fail", `{}`)
	if code != ExitOther || !strings.Contains(errOut, "route failed") {
		t.Fatalf("expected ExitOther with error message, got %d err=%s", code, errOut)
	}
}

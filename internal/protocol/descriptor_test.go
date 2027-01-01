package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDescriptorMethodsAndNoInputNoOutput(t *testing.T) {
	id, ok := EndpointIdFromOp("setting.get")
	if !ok || OpSettingGet.ID() != id {
		t.Fatalf("OpSettingGet.ID() = %v, want %v (ok=%v)", OpSettingGet.ID(), id, ok)
	}
	if OpSettingGet.Op() != "setting.get" {
		t.Fatalf("OpSettingGet.Op() = %q, want setting.get", OpSettingGet.Op())
	}
	if OpSettingGet.Spec().Module != "setting" {
		t.Fatalf("OpSettingGet.Spec().Module = %q, want setting", OpSettingGet.Spec().Module)
	}

	// Verify sequential ID assignment and single-point registry consistency (233 HTTP + 3 LocalOnly = 236).
	if len(AllEndpointIds) != len(Endpoints) || len(Endpoints) != 236 {
		t.Fatalf("expected 236 endpoints, got AllEndpointIds=%d Endpoints=%d", len(AllEndpointIds), len(Endpoints))
	}
	for i, epID := range AllEndpointIds {
		if epID != EndpointId(i) {
			t.Fatalf("AllEndpointIds[%d] = %d, want %d", i, epID, i)
		}
		spec := epID.Spec()
		if spec.NoInput != (spec.Input == "") {
			t.Fatalf("endpoint %s NoInput=%v mismatches Input=%q", spec.Op, spec.NoInput, spec.Input)
		}
		if spec.NoOutput != (spec.Result == "") {
			t.Fatalf("endpoint %s NoOutput=%v mismatches Result=%q", spec.Op, spec.NoOutput, spec.Result)
		}
		if spec.DryRun != "" {
			if _, dryOK := EndpointByOp(spec.DryRun); !dryOK {
				t.Fatalf("endpoint %s references nonexistent DryRun op %q", spec.Op, spec.DryRun)
			}
		}
	}

	// Verify LocalOnly native endpoints receive unique non-colliding EndpointIds (not 0..2).
	for _, native := range []struct {
		id   EndpointId
		op   string
		coll EndpointId
	}{
		{OpNativeMediaInputFile.ID(), "media.input.file", OpAgentList.ID()},
		{OpNativeMediaInputUploadFile.ID(), "media.input.uploadFile", OpAgentValidate.ID()},
		{OpNativeAttachmentFile.ID(), "attachment.file", OpAgentCreate.ID()},
	} {
		if native.id == native.coll {
			t.Fatalf("native endpoint %s collided with %s (id=%d)", native.op, native.coll.Op(), native.id)
		}
		spec := native.id.Spec()
		if !spec.LocalOnly || spec.Op != native.op {
			t.Fatalf("native endpoint %s spec mismatch: %+v", native.op, spec)
		}
	}

	// Verify previously drifted schema strings match their typed Go response types.
	if got := OpRuntimeMcpInstall.Spec().Result; got != "McpListResult" {
		t.Fatalf("OpRuntimeMcpInstall.Result = %q, want McpListResult", got)
	}
	if got := OpRuntimeMcpUninstall.Spec().Result; got != "McpListResult" {
		t.Fatalf("OpRuntimeMcpUninstall.Result = %q, want McpListResult", got)
	}
	if got := OpMachineList.Spec().Result; got != "Vec<Machine>" {
		t.Fatalf("OpMachineList.Result = %q, want Vec<Machine>", got)
	}

	// Verify void result checker auto-derived from NoOutput accepts null/empty and rejects non-null.
	if err := OpAuthLogout.ID().CheckResult(nil); err != nil {
		t.Fatalf("expected void CheckResult(nil) to succeed, got %v", err)
	}
	if err := OpAuthLogout.ID().CheckResult(json.RawMessage("null")); err != nil {
		t.Fatalf("expected void CheckResult(null) to succeed, got %v", err)
	}
	if err := OpAuthLogout.ID().CheckResult(json.RawMessage(`{"unexpected":true}`)); err == nil {
		t.Fatal("expected void CheckResult on object payload to fail")
	}

	// Verify typed non-void result checker auto-derived from Resp.
	if err := OpServerHealthGet.ID().CheckResult(json.RawMessage(`{"ok":true,"version":"test"}`)); err != nil {
		t.Fatalf("expected valid Health payload to succeed, got %v", err)
	}
	if err := OpServerHealthGet.ID().CheckResult(json.RawMessage(`{"ok":"nope"}`)); err == nil {
		t.Fatal("expected invalid Health payload to fail")
	}

	// Verify standalone NewDescriptor does not mutate global Endpoints.
	before := len(Endpoints)
	custom := NewDescriptor[NoInput, NoOutput](OpAuthLogout.ID(), Endpoint{Op: "auth.logout", Module: "auth"})
	if custom.ID() != OpAuthLogout.ID() || custom.Op() != "auth.logout" || custom.Spec().Module != "auth" {
		t.Fatalf("unexpected custom descriptor: %+v", custom)
	}
	fallback := NewDescriptor[NoInput, Health](OpServerHealthGet.ID(), Endpoint{})
	if fallback.Op() != "server.health.get" || fallback.Spec().Op != "server.health.get" {
		t.Fatalf("expected fallback Op/Spec from EndpointId, got op=%q spec=%+v", fallback.Op(), fallback.Spec())
	}
	if len(Endpoints) != before {
		t.Fatalf("NewDescriptor mutated Endpoints len: %d -> %d", before, len(Endpoints))
	}
}

func TestDomainStampsComparableAndOpsSliceJSON(t *testing.T) {
	a := DomainStamps{Settings: 1, Agents: 2, Notes: 3}
	b := DomainStamps{Settings: 1, Agents: 2, Notes: 3}
	c := DomainStamps{Settings: 2, Agents: 2, Notes: 3}
	if a != b {
		t.Fatalf("expected equal DomainStamps")
	}
	if a == c {
		t.Fatalf("expected unequal DomainStamps")
	}

	// Zero stamps must omit the "stamps" key cleanly on the wire.
	zeroRaw, err := json.Marshal(OpsSlice{Seq: 1, Crons: []CronView{}})
	if err != nil {
		t.Fatalf("marshal zero OpsSlice: %v", err)
	}
	if strings.Contains(string(zeroRaw), `"stamps"`) {
		t.Fatalf("expected zero DomainStamps to be omitted, got %s", string(zeroRaw))
	}

	// Non-zero stamps and ChatProviderReady must round-trip cleanly.
	withStamps := OpsSlice{
		Seq:               2,
		Crons:             []CronView{},
		ChatProviderReady: true,
		Stamps:            DomainStamps{Settings: 4, Providers: 5, Agents: 6, Runtimes: 7, Notes: 8, Projects: 9, Repos: 10, Skills: 11, Memory: 12, Connectors: 13, Channels: 14, Issues: 15, Media: 16},
	}
	raw, err := json.Marshal(withStamps)
	if err != nil {
		t.Fatalf("marshal OpsSlice with stamps: %v", err)
	}
	if !strings.Contains(string(raw), `"chatProviderReady":true`) {
		t.Fatalf("expected chatProviderReady:true in wire JSON, got %s", string(raw))
	}
	var decoded OpsSlice
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal OpsSlice with stamps: %v", err)
	}
	if !decoded.ChatProviderReady {
		t.Fatalf("expected ChatProviderReady=true after round-trip")
	}
	if decoded.Stamps != withStamps.Stamps {
		t.Fatalf("DomainStamps round-trip mismatch: got %+v want %+v", decoded.Stamps, withStamps.Stamps)
	}
}

package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDescriptorMethodsAndNoInputNoOutput(t *testing.T) {
	if OpSettingGet.ID() != EndpointSettingGet {
		t.Fatalf("OpSettingGet.ID() = %v, want %v", OpSettingGet.ID(), EndpointSettingGet)
	}
	if OpSettingGet.Op() != "setting.get" {
		t.Fatalf("OpSettingGet.Op() = %q, want setting.get", OpSettingGet.Op())
	}
	if OpSettingGet.Spec().Module != "setting" {
		t.Fatalf("OpSettingGet.Spec().Module = %q, want setting", OpSettingGet.Spec().Module)
	}

	custom := Define[NoInput, NoOutput](EndpointAuthLogout, Endpoint{Op: "auth.logout", Module: "auth"})
	if custom.ID() != EndpointAuthLogout || custom.Op() != "auth.logout" || custom.Spec().Module != "auth" {
		t.Fatalf("unexpected custom descriptor: %+v", custom)
	}

	fallback := Define[NoInput, Health](EndpointServerHealthGet, Endpoint{})
	if fallback.Op() != "server.health.get" || fallback.Spec().Op != "server.health.get" {
		t.Fatalf("expected fallback Op/Spec from EndpointId, got op=%q spec=%+v", fallback.Op(), fallback.Spec())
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

	// Non-zero stamps must round-trip cleanly.
	withStamps := OpsSlice{
		Seq:    2,
		Crons:  []CronView{},
		Stamps: DomainStamps{Settings: 4, Providers: 5, Agents: 6, Runtimes: 7, Notes: 8, Projects: 9, Repos: 10, Skills: 11, Memory: 12, Connectors: 13, Channels: 14, Issues: 15, Media: 16},
	}
	raw, err := json.Marshal(withStamps)
	if err != nil {
		t.Fatalf("marshal OpsSlice with stamps: %v", err)
	}
	var decoded OpsSlice
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal OpsSlice with stamps: %v", err)
	}
	if decoded.Stamps != withStamps.Stamps {
		t.Fatalf("DomainStamps round-trip mismatch: got %+v want %+v", decoded.Stamps, withStamps.Stamps)
	}
}

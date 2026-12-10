package host

import (
	"bytes"
	"encoding/json"
	"testing"
)

func assertRoundTripRaw[T any](t *testing.T, label string, raw []byte) {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("%s unmarshal failed: %v\nraw: %s", label, err, string(raw))
	}
	re, err := json.Marshal(&v)
	if err != nil {
		t.Fatalf("%s marshal failed: %v", label, err)
	}
	var wantAny, gotAny any
	dw := json.NewDecoder(bytes.NewReader(raw))
	dw.UseNumber()
	_ = dw.Decode(&wantAny)
	dg := json.NewDecoder(bytes.NewReader(re))
	dg.UseNumber()
	_ = dg.Decode(&gotAny)
	wb, _ := json.Marshal(wantAny)
	gb, _ := json.Marshal(gotAny)
	if !bytes.Equal(wb, gb) {
		t.Fatalf("%s round-trip drift:\nwant: %s\n got: %s", label, string(wb), string(gb))
	}
}

func TestHostIslandAndUpdaterRoundTrip(t *testing.T) {
	assertRoundTripRaw[HostIslandSettings](t, "HostIslandSettings", []byte(
		`{"islandEnabled":true,"islandTriggerMode":"activeOrWaiting","islandCompactStyle":"avatarsAndAction","islandRedactDetails":false,"islandAgentPolicies":{"a1":{"visibility":"pinned","ringTone":"amber","showRuntimeBadge":true}}}`,
	))
	assertRoundTripRaw[HostIslandGlance](t, "HostIslandGlance", []byte(
		`{"working":1,"waiting":0,"strip":{"working":"1 working","waiting":"","idle":""},"rows":[],"compactStyle":"countDots","triggerMode":"always"}`,
	))

	states := []string{
		`{"_tag":"disabled","version":"0.1.0"}`,
		`{"_tag":"idle","version":"0.1.0","checkedAt":1700000000}`,
		`{"_tag":"ready","version":"0.1.0","next":"0.2.0","notes":["fix"],"newFarm":false,"page":"https://vibevalley.dev"}`,
		`{"_tag":"manual","version":"0.1.0","next":"0.2.0","why":"diskImage","page":"https://vibevalley.dev"}`,
		`{"_tag":"failed","version":"0.1.0","why":"timeout","kind":"network"}`,
	}
	for _, s := range states {
		assertRoundTripRaw[UpdateState](t, "UpdateState", []byte(s))
	}

	var bad UpdateState
	if err := json.Unmarshal([]byte(`{"_tag":"bogus"}`), &bad); err == nil {
		t.Fatal("expected unknown UpdateState _tag to fail")
	}
}

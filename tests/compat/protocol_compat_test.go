package compat_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func normalizeCallers(callers []protocol.Caller) []string {
	out := make([]string, len(callers))
	for i, c := range callers {
		out[i] = strings.ToLower(string(c))
	}
	return out
}

func normalizeManifestCallers(callers []string) []string {
	out := make([]string, len(callers))
	for i, c := range callers {
		out[i] = strings.ToLower(c)
	}
	return out
}

func TestCompatProtocolEndpointsSubscriptionsAndBizCodes(t *testing.T) {
	want := loadJSONFixture[EndpointsManifest](t, "endpoints_manifest.json")

	// 1. All frozen baseline RPC Endpoints (exact order, op, module, can, about, dry_run)
	if len(protocol.Endpoints) < want.EndpointCount {
		t.Fatalf("protocol.Endpoints len=%d, want >= %d", len(protocol.Endpoints), want.EndpointCount)
	}
	for i, we := range want.Endpoints {
		ge := protocol.Endpoints[i]
		if ge.Op != we.Op {
			t.Errorf("endpoint[%d] op=%q, want %q", i, ge.Op, we.Op)
			continue
		}
		if ge.Module != we.Module {
			t.Errorf("endpoint %s module=%q, want %q", we.Op, ge.Module, we.Module)
		}
		gotCan := normalizeCallers(ge.Can)
		wantCan := normalizeManifestCallers(we.Can)
		if !reflect.DeepEqual(gotCan, wantCan) {
			t.Errorf("endpoint %s can=%v, want %v", we.Op, gotCan, wantCan)
		}
		gotAbout := ge.About
		if gotAbout == nil {
			gotAbout = []string{}
		}
		wantAbout := we.About
		if wantAbout == nil {
			wantAbout = []string{}
		}
		if !reflect.DeepEqual(gotAbout, wantAbout) {
			t.Errorf("endpoint %s about=%v, want %v", we.Op, gotAbout, wantAbout)
		}
		wantDry := ""
		if we.DryRun != nil {
			wantDry = *we.DryRun
		}
		if ge.DryRun != wantDry {
			t.Errorf("endpoint %s dryRun=%q, want %q", we.Op, ge.DryRun, wantDry)
		}
	}

	// 2. All 3 LocalOnly Native Endpoints in the unified Endpoints registry
	var localOnly []protocol.Endpoint
	for _, ep := range protocol.Endpoints {
		if ep.LocalOnly {
			localOnly = append(localOnly, ep)
		}
	}
	if len(localOnly) != want.NativeEndpointCount {
		t.Fatalf("protocol.Endpoints LocalOnly len=%d, want %d", len(localOnly), want.NativeEndpointCount)
	}
	for i, we := range want.NativeEndpoints {
		ge, ok := protocol.EndpointByOp(we.Op)
		if !ok || !ge.LocalOnly || ge.Module != we.Module || !reflect.DeepEqual(normalizeCallers(ge.Can), normalizeManifestCallers(we.Can)) {
			t.Errorf("native endpoint[%d] mismatch: ok=%v got=%+v want=%+v", i, ok, ge, we)
		}
	}

	// 3. All 7 Subscriptions
	if len(protocol.Subscriptions) != want.SubscriptionCount {
		t.Fatalf("protocol.Subscriptions len=%d, want %d", len(protocol.Subscriptions), want.SubscriptionCount)
	}
	for i, ws := range want.Subscriptions {
		gs := protocol.Subscriptions[i]
		if gs.Name != ws.Name || gs.Module != ws.Module || !reflect.DeepEqual(normalizeCallers(gs.Can), normalizeManifestCallers(ws.Can)) {
			t.Errorf("subscription[%d] mismatch: got=%+v want=%+v", i, gs, ws)
		}
	}

	// 4. All 48 BizCodes
	if len(protocol.AllBizCodes) != want.BizCodeCount {
		t.Fatalf("protocol.AllBizCodes len=%d, want %d", len(protocol.AllBizCodes), want.BizCodeCount)
	}
	for i, wb := range want.BizCodes {
		gb := protocol.AllBizCodes[i]
		if uint32(gb) != wb.Code || gb.Name() != wb.Name {
			t.Errorf("bizCode[%d] got=(%s=%d), want=(%s=%d)", i, gb.Name(), gb, wb.Name, wb.Code)
			continue
		}
		meta := gb.Meta()
		if uint16(meta.Status) != wb.Status || string(meta.Kind) != wb.Kind || meta.Retryable != wb.Retryable {
			t.Errorf("bizCode %s meta got=%+v want=(status=%d kind=%s retry=%v)", wb.Name, meta, wb.Status, wb.Kind, wb.Retryable)
		}
	}
}

func roundTripGoldenArray[T any](t *testing.T, fixtureName string) {
	t.Helper()
	raw := loadFixtureBytes(t, "protocol", fixtureName)
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatalf("unmarshal array %s: %v", fixtureName, err)
	}
	for i, itemRaw := range items {
		var typed T
		if err := json.Unmarshal(itemRaw, &typed); err != nil {
			t.Fatalf("%s[%d] unmarshal into %T failed: %v\nraw: %s", fixtureName, i, typed, err, string(itemRaw))
		}
		reEncoded, err := json.Marshal(&typed)
		if err != nil {
			t.Fatalf("%s[%d] marshal %T failed: %v", fixtureName, i, typed, err)
		}
		wantCanon, err := canonicalJSON(itemRaw)
		if err != nil {
			t.Fatalf("%s[%d] canonical want: %v", fixtureName, i, err)
		}
		gotCanon, err := canonicalJSON(reEncoded)
		if err != nil {
			t.Fatalf("%s[%d] canonical got: %v", fixtureName, i, err)
		}
		if !bytes.Equal(wantCanon, gotCanon) {
			var wantAny, gotAny any
			dw := json.NewDecoder(bytes.NewReader(wantCanon))
			dw.UseNumber()
			_ = dw.Decode(&wantAny)
			dg := json.NewDecoder(bytes.NewReader(gotCanon))
			dg.UseNumber()
			_ = dg.Decode(&gotAny)
			var diffs []string
			diffJSON(fixtureName, wantAny, gotAny, &diffs)
			t.Errorf("%s[%d] canonical JSON drift:\n%s", fixtureName, i, strings.Join(diffs, "\n"))
		}
	}
}

func TestCompatProtocolFrozenGoldenRoundTrips(t *testing.T) {
	roundTripGoldenArray[protocol.Issue](t, "issues.json")
	roundTripGoldenArray[protocol.Session](t, "sessions.json")
	roundTripGoldenArray[protocol.SessionView](t, "session_views.json")
	roundTripGoldenArray[protocol.Fact](t, "facts.json")
	roundTripGoldenArray[protocol.InboxItem](t, "inbox.json")
	roundTripGoldenArray[protocol.SessionEvent](t, "session_events.json")
	roundTripGoldenArray[protocol.Phase](t, "phases.json")
	roundTripGoldenArray[protocol.Cron](t, "crons.json")
	roundTripGoldenArray[protocol.IssueRequest](t, "issue_requests.json")
	roundTripGoldenArray[protocol.IssueStatusRequest](t, "status_requests.json")
	roundTripGoldenArray[protocol.Envelope](t, "error_envelopes.json")
}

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

func TestHostActionsAndOpsRoundTrip(t *testing.T) {
	actions := []string{
		`{"type":"activate_project","id":3}`,
		`{"type":"activate_path","path":"/tmp/repo"}`,
		`{"type":"stage","paths":["a.rs","b/c.rs"]}`,
		`{"type":"search","query":"fn"}`,
		`{"type":"search","query":"fn","regex":true,"case_sensitive":true}`,
		`{"type":"applied","topic":"rail","rev":4}`,
		`{"type":"show_panel","panel":"git"}`,
		`{"type":"openFarm","repo":"demo"}`,
		`{"type":"openRepoMap"}`,
		`{"type":"openTree"}`,
		`{"type":"new_chat_at","path":"/tmp/repo","runtime":"antigravity"}`,
		`{"type":"open_file_adjacent","path":"src/lib.rs","line":42}`,
		`{"type":"open_diff_adjacent","path":"src/lib.rs","staged":true}`,
		`{"type":"bind_chat_session","tab_id":7,"session_id":"s1","runtime":"claude"}`,
		`{"type":"toggle_devtools"}`,
		`{"type":"detach_devtools"}`,
		`{"type":"close_devtools"}`,
	}
	for _, s := range actions {
		assertRoundTripRaw[HostAction](t, "HostAction", []byte(s))
	}

	var bad HostAction
	if err := json.Unmarshal([]byte(`{"type":"show_panel","panel":"unknown"}`), &bad); err == nil {
		t.Fatal("expected unknown panel to fail")
	}

	ops := []string{
		`{"op":"host.info"}`,
		`{"op":"host.locale","payload":"en"}`,
		`{"op":"host.theme","payload":"dark"}`,
		`{"op":"host.openFile","payload":{"path":"src/lib.rs","worktree":"/tmp/wt"}}`,
		`{"op":"host.qr","payload":{"text":"https://vibevalley.dev","border":2}}`,
	}
	for _, s := range ops {
		assertRoundTripRaw[HostOp](t, "HostOp", []byte(s))
	}
}

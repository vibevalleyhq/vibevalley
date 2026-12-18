package protocol

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadGolden(t *testing.T, name string) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "tests", "compat", "fixtures", "protocol", name+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v", path, err)
	}
	return data
}

func canonicalJSON(t *testing.T, raw []byte) string {
	t.Helper()
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode canonical json: %v\nraw=%s", err, string(raw))
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal canonical json: %v", err)
	}
	return string(out)
}

func assertRoundTripRaw[T any](t *testing.T, label string, wantRaw []byte) T {
	t.Helper()
	var val T
	if err := json.Unmarshal(wantRaw, &val); err != nil {
		t.Fatalf("%s: unmarshal failed: %v\nraw=%s", label, err, string(wantRaw))
	}
	gotRaw, err := json.Marshal(val)
	if err != nil {
		t.Fatalf("%s: marshal failed: %v", label, err)
	}
	wantCanon := canonicalJSON(t, wantRaw)
	gotCanon := canonicalJSON(t, gotRaw)
	if wantCanon != gotCanon {
		t.Fatalf("%s: round-trip mismatch:\nwant: %s\ngot:  %s", label, wantCanon, gotCanon)
	}
	return val
}

func roundTripGoldenArray[T any](t *testing.T, name string) []T {
	t.Helper()
	raw := loadGolden(t, name)
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatalf("%s: not a JSON array: %v", name, err)
	}
	out := make([]T, len(items))
	for i, item := range items {
		out[i] = assertRoundTripRaw[T](t, name+"["+string(rune('0'+i%10))+"]", item)
	}
	return out
}

func TestGoldenIssues(t *testing.T) {
	issues := roundTripGoldenArray[Issue](t, "issues")
	if len(issues) != 11 {
		t.Fatalf("expected 11 issues, got %d", len(issues))
	}
	found := false
	for _, iss := range issues {
		if iss.Id == "i2" {
			found = true
			if iss.Stage.State != IssueStageKindAsking {
				t.Fatalf("expected i2 stage asking, got %q", iss.Stage.State)
			}
		}
	}
	if !found {
		t.Fatal("i2 not found")
	}
}

func TestGoldenSessionsAndViews(t *testing.T) {
	roundTripGoldenArray[Session](t, "sessions")
	roundTripGoldenArray[SessionView](t, "session_views")
}

func TestGoldenFacts(t *testing.T) {
	roundTripGoldenArray[Fact](t, "facts")
}

func TestGoldenInbox(t *testing.T) {
	roundTripGoldenArray[InboxItem](t, "inbox")
}

func TestGoldenSessionEventsPhasesCronsAndRequests(t *testing.T) {
	roundTripGoldenArray[SessionEvent](t, "session_events")
	roundTripGoldenArray[Phase](t, "phases")
	roundTripGoldenArray[Cron](t, "crons")
	roundTripGoldenArray[IssueRequest](t, "issue_requests")
	roundTripGoldenArray[IssueStatusRequest](t, "status_requests")
}

func TestGoldenChannelMessagesAndChatWatch(t *testing.T) {
	var cm struct {
		Batches [][]json.RawMessage `json:"batches"`
	}
	if err := json.Unmarshal(loadGolden(t, "channel_messages"), &cm); err != nil {
		t.Fatal(err)
	}
	for i, batch := range cm.Batches {
		for j, item := range batch {
			assertRoundTripRaw[ChatMessage](t, "channel_messages["+string(rune('0'+i%10))+"]["+string(rune('0'+j%10))+"]", item)
		}
	}

	var cw struct {
		Deltas []json.RawMessage `json:"deltas"`
		Events []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(loadGolden(t, "chat_watch"), &cw); err != nil {
		t.Fatal(err)
	}
	for i, ev := range cw.Events {
		assertRoundTripRaw[SessionEvent](t, "chat_watch.events["+string(rune('0'+i%10))+"]", ev)
	}
}

func TestGoldenErrorEnvelopes(t *testing.T) {
	envelopes := roundTripGoldenArray[Envelope](t, "error_envelopes")
	if len(envelopes) < 3 {
		t.Fatalf("expected >= 3 envelopes, got %d", len(envelopes))
	}
	errVal := envelopes[2].ApiErr()
	if errVal == nil || errVal.BizCode != BizCodeIssueRefused {
		t.Fatalf("expected IssueRefused, got %+v", errVal)
	}
	if errVal.Detail.Next == nil || len(*errVal.Detail.Next) == 0 || (*errVal.Detail.Next)[0].Run == nil {
		t.Fatalf("expected remediation next.run, got %+v", errVal.Detail)
	}
	gotRun := *(*errVal.Detail.Next)[0].Run
	if len(gotRun) != 1 || gotRun[0] != "vibevalley issue start 1" {
		t.Fatalf("unexpected run: %v", gotRun)
	}
	voidRaw, err := json.Marshal(EnvelopeVoid())
	if err != nil {
		t.Fatal(err)
	}
	if string(voidRaw) != `{"bizCode":0,"message":"ok"}` {
		t.Fatalf("unexpected void envelope: %s", voidRaw)
	}
}

func TestGoldenBizCodesAndMeta(t *testing.T) {
	var codeArr []map[string]uint32
	if err := json.Unmarshal(loadGolden(t, "biz_codes"), &codeArr); err != nil {
		t.Fatal(err)
	}
	codes := codeArr[0]
	if len(codes) != len(AllBizCodes)+1 {
		t.Fatalf("expected %d biz codes (incl Ok), got %d", len(AllBizCodes)+1, len(codes))
	}
	for _, c := range AllBizCodes {
		want, ok := codes[c.Name()]
		if !ok {
			t.Fatalf("missing bizCode %s in golden", c.Name())
		}
		if want != c.Code() {
			t.Fatalf("%s: want %d, got %d", c.Name(), want, c.Code())
		}
	}

	var metaArr []map[string]BizCodeMeta
	if err := json.Unmarshal(loadGolden(t, "biz_code_meta"), &metaArr); err != nil {
		t.Fatal(err)
	}
	meta := metaArr[0]
	for _, c := range AllBizCodes {
		key := string(mustMarshal(t, c.Code()))
		want, ok := meta[key]
		if !ok {
			t.Fatalf("missing bizCodeMeta for %s (%s)", c.Name(), key)
		}
		if got := c.Meta(); got != want {
			t.Fatalf("%s meta mismatch: want %+v, got %+v", c.Name(), want, got)
		}
	}
}

func TestGoldenStateFrameAndSlices(t *testing.T) {
	var frame struct {
		Seq   int64 `json:"seq"`
		State struct {
			Issues     json.RawMessage `json:"issues"`
			Sessions   json.RawMessage `json:"sessions"`
			Machines   json.RawMessage `json:"machines"`
			Connectors json.RawMessage `json:"connectors"`
			Crons      json.RawMessage `json:"crons"`
			Call       json.RawMessage `json:"call"`
			CallReason json.RawMessage `json:"callReason"`
		} `json:"state"`
		Inbox   json.RawMessage            `json:"inbox"`
		Effects json.RawMessage            `json:"effects"`
		View    map[string]json.RawMessage `json:"view"`
	}
	if err := json.Unmarshal(loadGolden(t, "state_frame"), &frame); err != nil {
		t.Fatal(err)
	}
	if frame.Seq != 7 {
		t.Fatalf("expected seq 7, got %d", frame.Seq)
	}
	assertRoundTripRaw[[]Issue](t, "state_frame.issues", frame.State.Issues)
	assertRoundTripRaw[[]SessionView](t, "state_frame.sessions", frame.State.Sessions)
	assertRoundTripRaw[[]CronView](t, "state_frame.crons", frame.State.Crons)
	assertRoundTripRaw[[]InboxItem](t, "state_frame.inbox", frame.Inbox)

	delete(frame.View, "achievements")
	viewRaw := mustMarshal(t, frame.View)

	board := mustMarshal(t, map[string]any{
		"seq":          frame.Seq,
		"issues":       frame.State.Issues,
		"boardSummary": BoardSummary{},
	})
	sessions := mustMarshal(t, map[string]any{
		"seq":      frame.Seq,
		"sessions": frame.State.Sessions,
		"machines": frame.State.Machines,
	})
	collab := mustMarshal(t, map[string]any{
		"seq":            frame.Seq,
		"channelSummary": map[string]any{"unreadTotal": 0, "unreadUnder": map[string]int64{}},
		"connectors":     frame.State.Connectors,
	})
	inbox := mustMarshal(t, map[string]any{
		"seq":        frame.Seq,
		"items":      frame.Inbox,
		"call":       frame.State.Call,
		"callReason": frame.State.CallReason,
	})
	ops := mustMarshal(t, map[string]any{
		"seq":          frame.Seq,
		"crons":        frame.State.Crons,
		"mediaSummary": map[string]any{"activeCount": 0, "activeIds": []string{}},
	})
	farm := mustMarshal(t, map[string]any{
		"seq":     frame.Seq,
		"view":    json.RawMessage(viewRaw),
		"effects": frame.Effects,
	})
	bundle := mustMarshal(t, map[string]any{
		"seq":      frame.Seq,
		"board":    json.RawMessage(board),
		"sessions": json.RawMessage(sessions),
		"collab":   json.RawMessage(collab),
		"inbox":    json.RawMessage(inbox),
		"ops":      json.RawMessage(ops),
		"farm":     json.RawMessage(farm),
	})

	assertRoundTripRaw[BoardSlice](t, "BoardSlice", board)
	assertRoundTripRaw[SessionsSlice](t, "SessionsSlice", sessions)
	assertRoundTripRaw[CollabSlice](t, "CollabSlice", collab)
	assertRoundTripRaw[InboxSlice](t, "InboxSlice", inbox)
	assertRoundTripRaw[OpsSlice](t, "OpsSlice", ops)
	assertRoundTripRaw[FarmFrame](t, "FarmFrame", farm)
	assertRoundTripRaw[SliceBundle](t, "SliceBundle", bundle)
}

func TestEndpointsNativeAndSubscriptionsExhaustive(t *testing.T) {
	if len(AllEndpointIds) != len(Endpoints) {
		t.Fatalf("AllEndpointIds=%d Endpoints=%d", len(AllEndpointIds), len(Endpoints))
	}
	seen := make(map[string]bool)
	for i, ep := range Endpoints {
		id, ok := EndpointIdFromOp(ep.Op)
		if !ok {
			t.Fatalf("missing EndpointId for %s", ep.Op)
		}
		if id != AllEndpointIds[i] {
			t.Fatalf("order mismatch at %d (%s)", i, ep.Op)
		}
		if seen[ep.Op] {
			t.Fatalf("duplicate endpoint %s", ep.Op)
		}
		seen[ep.Op] = true
	}

	if len(AllNativeEndpointIds) != len(NativeEndpoints) {
		t.Fatalf("native mismatch")
	}
	for i, ep := range NativeEndpoints {
		id, ok := NativeEndpointIdFromOp(ep.Op)
		if !ok || id != AllNativeEndpointIds[i] {
			t.Fatalf("native mismatch at %d (%s)", i, ep.Op)
		}
	}

	if len(AllSubscriptionIds) != len(Subscriptions) || len(Subscriptions) != 7 {
		t.Fatalf("expected 7 subscriptions, got %d", len(Subscriptions))
	}
	for _, spec := range Subscriptions {
		err := CheckEvent(spec.Name, json.RawMessage("null"))
		if rErr, ok := err.(*RelayDecodeError); ok && rErr.Kind == RelayDecodeErrorUnknownSubscription {
			t.Fatalf("subscription %s missing relay check", spec.Name)
		}
	}

	if err := CheckResult("server.health.get", json.RawMessage(`{"ok":"yes"}`)); err == nil {
		t.Fatal("expected invalid server.health.get result to fail")
	}
	if err := CheckResult("no.such.op", nil); err == nil {
		t.Fatal("expected unknown op to fail")
	}
	if err := CheckSlice(SliceKindOps, json.RawMessage(`{"seq":"one"}`)); err == nil {
		t.Fatal("expected invalid OpsSlice to fail")
	}
	if fp := ContractFingerprint(); len(fp) != 16 {
		t.Fatalf("expected 16-hex fingerprint, got %q", fp)
	}
}

func TestSecretAndTraceID(t *testing.T) {
	blank := NewSecret("   ")
	if !blank.IsEmpty() || blank.Hint() != "none" || blank.String() != "none" || blank.GoString() != "Secret(none)" {
		t.Fatalf("blank secret mismatch: %#v", blank)
	}
	short := NewSecret("short123")
	if short.Hint() != "[redacted]" || strings.Contains(short.GoString(), "short123") {
		t.Fatalf("short secret mismatch: %#v", short)
	}
	long := NewSecret("vv_dev_0123456789abcdef")
	if long.Expose() != "vv_dev_0123456789abcdef" || long.Hint() != "…cdef" || strings.Contains(long.GoString(), "0123456789") {
		t.Fatalf("long secret mismatch: %#v", long)
	}
	raw, err := json.Marshal(long)
	if err != nil || string(raw) != `"vv_dev_0123456789abcdef"` {
		t.Fatalf("secret transparent json failed: %s %v", raw, err)
	}

	a, b := NewTraceID(), NewTraceID()
	if !IsValidTraceID(a) || !IsValidTraceID(b) || a == b {
		t.Fatalf("invalid trace IDs: %q %q", a, b)
	}
	zero := "0"
	if NormalizeTraceID(&zero) != nil {
		t.Fatal("expected 0 to normalize to nil")
	}
}

func TestIssueRefAndStatusSpecs(t *testing.T) {
	ref, ok := ParseIssueRef(" #12 ")
	if !ok || ref.Id != "12" || ref.Number == nil || *ref.Number != 12 {
		t.Fatalf("unexpected ref: %+v %v", ref, ok)
	}
	if _, ok := ParseIssueRef(" # "); ok {
		t.Fatal("expected blank # to fail")
	}
}

func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func TestNonNilJSONV2WireParity(t *testing.T) {
	t.Run("OmitEmptyZeroValues", func(t *testing.T) {
		type probe struct {
			Slice     []string          `json:"slice"`
			OmitSlice []string          `json:"omitSlice,omitempty"`
			PtrSlice  *[]string         `json:"ptrSlice,omitempty"`
			Map       map[string]int    `json:"map"`
			OmitMap   map[string]int    `json:"omitMap,omitempty"`
			PtrMap    *map[string]int   `json:"ptrMap,omitempty"`
			Flag      bool              `json:"flag,omitempty"`
			Count     int               `json:"count,omitempty"`
			Text      string            `json:"text,omitempty"`
			Ptr       *int              `json:"ptr,omitempty"`
			Raw       json.RawMessage   `json:"raw"`
			OmitRaw   json.RawMessage   `json:"omitRaw,omitempty"`
			RawSlice  []json.RawMessage `json:"rawSlice"`
		}

		// Zero value + explicitly empty omitempty containers must omit all omitempty fields.
		emptyIn := probe{
			OmitSlice: []string{},
			OmitMap:   map[string]int{},
		}
		sliceRaw, err := MarshalNonNilSlices(emptyIn)
		if err != nil {
			t.Fatalf("MarshalNonNilSlices: %v", err)
		}
		if got, want := string(sliceRaw), `{"slice":[],"map":null,"raw":null,"rawSlice":[]}`; got != want {
			t.Fatalf("MarshalNonNilSlices zero mismatch:\nwant: %s\ngot:  %s", want, got)
		}

		contRaw, err := MarshalNonNilContainers(emptyIn)
		if err != nil {
			t.Fatalf("MarshalNonNilContainers: %v", err)
		}
		if got, want := string(contRaw), `{"slice":[],"map":{},"raw":null,"rawSlice":[]}`; got != want {
			t.Fatalf("MarshalNonNilContainers zero mismatch:\nwant: %s\ngot:  %s", want, got)
		}

		// Non-nil pointer to empty/nil containers must emit [] / {} and preserve json.RawMessage null elements.
		emptySlice := []string{}
		var nilMap map[string]int
		ptrIn := probe{
			PtrSlice: &emptySlice,
			PtrMap:   &nilMap,
			RawSlice: []json.RawMessage{nil, json.RawMessage(`{"ok":true}`)},
		}
		ptrRaw, err := MarshalNonNilContainers(ptrIn)
		if err != nil {
			t.Fatalf("MarshalNonNilContainers ptr: %v", err)
		}
		if got, want := string(ptrRaw), `{"slice":[],"ptrSlice":[],"map":{},"ptrMap":{},"raw":null,"rawSlice":[null,{"ok":true}]}`; got != want {
			t.Fatalf("MarshalNonNilContainers ptr mismatch:\nwant: %s\ngot:  %s", want, got)
		}
	})

	t.Run("SpaceState", func(t *testing.T) {
		var nilPlays map[string]SessionPlay
		emptyMedia := []MediaJob{}
		in := SpaceState{
			Call:              CallStateIdle,
			CallReason:        "ready",
			Media:             &emptyMedia,
			Plays:             &nilPlays,
			RuntimeInboxItems: []InboxItem{},
		}
		raw := mustMarshal(t, in)
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("unmarshal map: %v", err)
		}
		for _, k := range []string{"issues", "connectors", "machines", "sessions", "crons", "media"} {
			if got := string(m[k]); got != "[]" {
				t.Fatalf("SpaceState.%s = %q, want []", k, got)
			}
		}
		if got := string(m["plays"]); got != "{}" {
			t.Fatalf("SpaceState.plays = %q, want {}", got)
		}
		for _, omitted := range []string{"chat", "commits", "progress", "runtimeInboxItems"} {
			if _, ok := m[omitted]; ok {
				t.Fatalf("SpaceState.%s should be omitted, got %s", omitted, m[omitted])
			}
		}
		assertRoundTripRaw[SpaceState](t, "SpaceState", raw)
	})

	t.Run("FarmFrame", func(t *testing.T) {
		in := FarmFrame{Seq: 42}
		raw := mustMarshal(t, in)
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("unmarshal FarmFrame map: %v", err)
		}
		if got := string(m["effects"]); got != "[]" {
			t.Fatalf("FarmFrame.effects = %q, want []", got)
		}
		if _, ok := m["progress"]; ok {
			t.Fatalf("FarmFrame.progress should be omitted")
		}
		var view map[string]json.RawMessage
		if err := json.Unmarshal(m["view"], &view); err != nil {
			t.Fatalf("unmarshal FarmFrame.view: %v", err)
		}
		if got := string(view["plots"]); got != "{}" {
			t.Fatalf("FarmView.plots = %q, want {}", got)
		}
		if got := string(view["plays"]); got != "{}" {
			t.Fatalf("FarmView.plays = %q, want {}", got)
		}
		assertRoundTripRaw[FarmFrame](t, "FarmFrame", raw)
	})

	t.Run("Issue", func(t *testing.T) {
		in := Issue{
			Id:       "i-1",
			Number:   1,
			Title:    "test",
			Mandate:  IssueMandateExplicit("", false),
			Priority: PriorityMedium,
			Status:   IssueStatusBacklog,
			Deliver:  DeliverableChange,
			Stage:    IssueStage{State: IssueStageKindDraft},
			Sessions: []SessionId{},
			Tags:     []string{},
		}
		raw := mustMarshal(t, in)
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("unmarshal Issue map: %v", err)
		}
		for _, k := range []string{"assignments", "blockedBy", "moves", "findings", "questions"} {
			if got := string(m[k]); got != "[]" {
				t.Fatalf("Issue.%s = %q, want []", k, got)
			}
		}
		for _, omitted := range []string{"constraints", "repo", "sessions", "attachments", "tags", "relations", "projects", "rank"} {
			if _, ok := m[omitted]; ok {
				t.Fatalf("Issue.%s should be omitted, got %s", omitted, m[omitted])
			}
		}
		assertRoundTripRaw[Issue](t, "Issue", raw)
	})

	t.Run("Session", func(t *testing.T) {
		emptyConns := []ToolConnection{}
		in := Session{
			Id:              "s-1",
			Controller:      SessionControllerUser,
			Name:            "worker",
			Runtime:         "codex",
			Policy:          ExecutionPolicySandboxDir(),
			ToolConnections: &emptyConns,
			Phase:           Phase{Tag: PhaseKindResting, Resting: &PhaseResting{}},
		}
		raw := mustMarshal(t, in)
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("unmarshal Session map: %v", err)
		}
		if got := string(m["bindings"]); got != "[]" {
			t.Fatalf("Session.bindings = %q, want []", got)
		}
		if got := string(m["toolConnections"]); got != "[]" {
			t.Fatalf("Session.toolConnections = %q, want []", got)
		}
		for _, omitted := range []string{"role", "subject", "mode", "profile", "cwd", "lastRun", "spent", "subagents", "telemetry", "machine"} {
			if _, ok := m[omitted]; ok {
				t.Fatalf("Session.%s should be omitted, got %s", omitted, m[omitted])
			}
		}
		assertRoundTripRaw[Session](t, "Session", raw)
	})

	t.Run("BlockTable", func(t *testing.T) {
		in := BlockTable{Rows: [][]string{nil, {"a"}}}
		raw := mustMarshal(t, in)
		if got, want := string(raw), `{"headers":[],"rows":[[],["a"]]}`; got != want {
			t.Fatalf("BlockTable mismatch:\nwant: %s\ngot:  %s", want, got)
		}
		assertRoundTripRaw[BlockTable](t, "BlockTable", raw)
	})

	t.Run("SessionWatchEventStateAndMCP", func(t *testing.T) {
		st := SessionWatchEventState{
			Session: Session{
				Id:         "s-2",
				Controller: SessionControllerUser,
				Policy:     ExecutionPolicySandboxDir(),
				Phase:      Phase{Tag: PhaseKindResting, Resting: &PhaseResting{}},
			},
			PermissionMode: SessionPermissionModeAsk,
			Commands:       []json.RawMessage{nil, json.RawMessage(`{"cmd":"ls"}`)},
		}
		raw := mustMarshal(t, st)
		var m map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("unmarshal SessionWatchEventState: %v", err)
		}
		if _, ok := m["swarm"]; ok {
			t.Fatalf("SessionWatchEventState.swarm should be omitted")
		}
		if got := string(m["pendingPermissions"]); got != "[]" {
			t.Fatalf("pendingPermissions = %q, want []", got)
		}
		if got := string(m["commands"]); got != `[null,{"cmd":"ls"}]` {
			t.Fatalf("commands = %q", got)
		}

		stdio := mustMarshal(t, MCPServerStdio{Name: "fs", Command: "npx"})
		if got, want := string(stdio), `{"name":"fs","command":"npx","args":[],"env":{}}`; got != want {
			t.Fatalf("MCPServerStdio mismatch:\nwant: %s\ngot:  %s", want, got)
		}
		httpSrv := mustMarshal(t, MCPServerHTTP{Name: "api", Url: "https://example.com"})
		if got, want := string(httpSrv), `{"name":"api","url":"https://example.com","headers":{}}`; got != want {
			t.Fatalf("MCPServerHTTP mismatch:\nwant: %s\ngot:  %s", want, got)
		}
	})

	t.Run("AgentDefaultsZeroLookAndEnums", func(t *testing.T) {
		raw := mustMarshal(t, Agent{
			Id:      "vivian",
			Name:    "Vivian",
			Runtime: "kimi",
			Look:    Look{Avatar: new("avatar-orchestrator")},
		})
		var decoded Agent
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("unmarshal Agent with defaulted Look: %v (raw=%s)", err, raw)
		}
		if decoded.Look.Build != BuildBiped || decoded.Look.Head != HeadRounded {
			t.Fatalf("expected default Look build/head, got %+v", decoded.Look)
		}
		if decoded.Role != AgentRoleWorker || decoded.Mode != AgentExecutionModeManaged || decoded.PersonaMode != PersonaModeAppend {
			t.Fatalf("expected default enums, got role=%q mode=%q personaMode=%q", decoded.Role, decoded.Mode, decoded.PersonaMode)
		}
	})
}

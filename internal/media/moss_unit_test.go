package media

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func mustMarshalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	return string(b)
}

func assertJSONEqual(t *testing.T, gotRaw, wantRaw string) {
	t.Helper()
	var gotBuf, wantBuf bytes.Buffer
	if err := json.Compact(&gotBuf, []byte(gotRaw)); err != nil {
		t.Fatalf("invalid got JSON %q: %v", gotRaw, err)
	}
	if err := json.Compact(&wantBuf, []byte(wantRaw)); err != nil {
		t.Fatalf("invalid want JSON %q: %v", wantRaw, err)
	}
	// Canonicalize by unmarshaling via json.Decoder isn't needed when key order matches,
	// but let's compare parsed JSON AST using a typed recursive value if key order differs.
	if gotBuf.String() == wantBuf.String() {
		return
	}
	if !jsonStructurallyEqual(t, gotBuf.Bytes(), wantBuf.Bytes()) {
		t.Fatalf("JSON mismatch:\n got: %s\nwant: %s", gotBuf.String(), wantBuf.String())
	}
}

type jsonNode struct {
	kind  byte // 'n', 'b', 's', 'd', 'a', 'o'
	boolV bool
	strV  string
	numV  string
	arrV  []jsonNode
	objV  map[string]jsonNode
}

func parseJSONNode(data []byte) (jsonNode, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return jsonNode{}, errors.New("empty json")
	}
	switch trimmed[0] {
	case 'n':
		return jsonNode{kind: 'n'}, nil
	case 't', 'f':
		var b bool
		if err := json.Unmarshal(trimmed, &b); err != nil {
			return jsonNode{}, err
		}
		return jsonNode{kind: 'b', boolV: b}, nil
	case '"':
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return jsonNode{}, err
		}
		return jsonNode{kind: 's', strV: s}, nil
	case '[':
		var elems []json.RawMessage
		if err := json.Unmarshal(trimmed, &elems); err != nil {
			return jsonNode{}, err
		}
		out := make([]jsonNode, len(elems))
		for i, el := range elems {
			n, err := parseJSONNode(el)
			if err != nil {
				return jsonNode{}, err
			}
			out[i] = n
		}
		return jsonNode{kind: 'a', arrV: out}, nil
	case '{':
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &fields); err != nil {
			return jsonNode{}, err
		}
		out := make(map[string]jsonNode, len(fields))
		for k, v := range fields {
			n, err := parseJSONNode(v)
			if err != nil {
				return jsonNode{}, err
			}
			out[k] = n
		}
		return jsonNode{kind: 'o', objV: out}, nil
	default:
		return jsonNode{kind: 'd', numV: string(trimmed)}, nil
	}
}

func nodesEqual(a, b jsonNode) bool {
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case 'n':
		return true
	case 'b':
		return a.boolV == b.boolV
	case 's':
		return a.strV == b.strV
	case 'd':
		return a.numV == b.numV
	case 'a':
		if len(a.arrV) != len(b.arrV) {
			return false
		}
		for i := range a.arrV {
			if !nodesEqual(a.arrV[i], b.arrV[i]) {
				return false
			}
		}
		return true
	case 'o':
		if len(a.objV) != len(b.objV) {
			return false
		}
		for k, va := range a.objV {
			vb, ok := b.objV[k]
			if !ok || !nodesEqual(va, vb) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func jsonStructurallyEqual(t *testing.T, a, b []byte) bool {
	t.Helper()
	na, err := parseJSONNode(a)
	if err != nil {
		t.Fatalf("parse a: %v", err)
	}
	nb, err := parseJSONNode(b)
	if err != nil {
		t.Fatalf("parse b: %v", err)
	}
	return nodesEqual(na, nb)
}

// --- model.rs tests ---

func TestLiveModelRoundTripAndRefusesUnknown(t *testing.T) {
	for _, m := range AllLiveModels {
		got, err := ParseLiveModel(m.String())
		if err != nil || got != m {
			t.Fatalf("ParseLiveModel(%q) = (%q, %v), want %q", m, got, err, m)
		}
	}
	b, err := json.Marshal(LiveModelLive)
	if err != nil || string(b) != `"moss-live-1.0"` {
		t.Fatalf("marshal LiveModelLive = (%s, %v)", b, err)
	}
	if _, err := ParseLiveModel("moss-live-9.9"); err == nil {
		t.Fatal("expected error for unknown model")
	}
	var bad LiveModel
	if err := json.Unmarshal([]byte(`"moss-live-9.9"`), &bad); err == nil {
		t.Fatal("expected JSON unmarshal error for unknown model")
	}
}

// --- error.rs tests ---

func TestMossApiErrorEnvelopePrecedenceAndRetryability(t *testing.T) {
	e := MossApiErrorFromResponse(404, []byte(`{"error":{"code":"voice_not_found","type":"not_found_error","message":"no"}}`))
	if e.Code != ErrCodeVoiceNotFound || e.Message != "no" {
		t.Fatalf("got (%s, %q)", e.Code, e.Message)
	}
	e = MossApiErrorFromResponse(402, []byte(`{"error":{"type":"billing_error"}}`))
	if e.Code != ErrCodeInsufficientCredits {
		t.Fatalf("got %s, want %s", e.Code, ErrCodeInsufficientCredits)
	}
	e = MossApiErrorFromResponse(503, []byte(`<html>gateway</html>`))
	if e.Code != ErrCodeService || !e.Retryable() {
		t.Fatalf("got (%s, retryable=%v)", e.Code, e.Retryable())
	}
	e = MossApiErrorFromResponse(400, []byte(`{"error":{"code":"brand_new_code"}}`))
	if e.Code != ErrorCode("brand_new_code") || e.Retryable() {
		t.Fatalf("got (%s, retryable=%v)", e.Code, e.Retryable())
	}
}

func TestRefusedKeyIsNotRetryable(t *testing.T) {
	e := MossApiErrorFromResponse(401, []byte(`{}`))
	if !e.RejectsKey() || e.Retryable() {
		t.Fatalf("expected rejects_key=true, retryable=false, got (%v, %v)", e.RejectsKey(), e.Retryable())
	}
}

// --- frame.rs tests ---

func TestAudioFramesTagSilenceAndPCMDuration(t *testing.T) {
	if !bytes.Equal(encodeAudioFrame([]byte{1, 2}), []byte{0, 1, 2}) {
		t.Fatal("audio frame tag mismatch")
	}
	if got := len(encodeSilentAudioFrame(uplinkFrameBytes)); got != uplinkFrameBytes+1 {
		t.Fatalf("silent audio len = %d, want %d", got, uplinkFrameBytes+1)
	}
	if d := PCM16Duration(uplinkFrameBytes, 16_000); d != 20*time.Millisecond {
		t.Fatalf("PCM16Duration = %v, want 20ms", d)
	}
}

func TestFramesDurationAndWAVWrapping(t *testing.T) {
	if d := PCM16FramesDuration(4_800, 48_000); d != 100*time.Millisecond {
		t.Fatalf("PCM16FramesDuration = %v, want 100ms", d)
	}
	if d := PCM16FramesDuration(100, 0); d != 0 {
		t.Fatalf("zero sample rate duration = %v, want 0", d)
	}
	wav := PCM16ToWAV([]byte{1, 0, 2, 0}, 16_000, 1)
	if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || len(wav) != 48 {
		t.Fatalf("unexpected wav header/len=%d", len(wav))
	}
}

// --- live.rs tests ---

func TestClientFramesMatchDocumentedWireShape(t *testing.T) {
	defAttach := defaultAttachPayload()
	assertJSONEqual(t,
		clientEvent{action: "attach_session", attach: &defAttach}.encode(),
		`{"action":"attach_session","memory_scope":"session","delegation":{"type":"none"}}`,
	)
	resume := attachPayload{SessionID: "s1", MemoryScope: MemoryScopeUser, Delegation: delegationClient}
	assertJSONEqual(t,
		clientEvent{action: "attach_session", attach: &resume}.encode(),
		`{"action":"attach_session","session_id":"s1","memory_scope":"user","delegation":{"type":"client"}}`,
	)
	assertJSONEqual(t,
		clientEvent{action: "media.mode", binaryProtocol: binaryProtocolTaggedV1}.encode(),
		`{"action":"media.mode","binary_protocol":"tagged-v1"}`,
	)
	assertJSONEqual(t,
		clientEvent{
			action: "playback.stopped",
			playbackStopped: &struct {
				runID         string
				turnID        string
				playedAudioMs uint64
			}{runID: "r", turnID: "t", playedAudioMs: 120},
		}.encode(),
		`{"action":"playback.stopped","run_id":"r","turn_id":"t","played_audio_ms":120}`,
	)
}

func TestSessionUpdateKeepsResetsOrSetsEachField(t *testing.T) {
	tool, err := newFunctionTool("lookup_status", "lookup", json.RawMessage(`{"type":"object"}`), executionModeAsyncQuery)
	if err != nil {
		t.Fatalf("newFunctionTool: %v", err)
	}
	tool = tool.withReadOnly()
	instr := "i"
	tools := []toolSpec{tool}
	set := sessionPatch{
		persona: personaPatch{
			state: patchSet,
			value: persona{Name: "小谷", Prompt: "p"},
		},
		instructions: &instr,
		tools:        &tools,
	}
	assertJSONEqual(t,
		clientEvent{action: "session.update", session: &set}.encode(),
		`{"action":"session.update","session":{"persona":{"name":"小谷","prompt":"p"},"instructions":"i","tools":[{"type":"function","name":"lookup_status","description":"lookup","parameters":{"type":"object"},"execution_mode":"async_query","read_only":true}]}}`,
	)

	emptyTools := []toolSpec{}
	reset := sessionPatch{
		persona: personaPatch{state: patchReset},
		tools:   &emptyTools,
	}
	assertJSONEqual(t,
		clientEvent{action: "session.update", session: &reset}.encode(),
		`{"action":"session.update","session":{"persona":null,"tools":[]}}`,
	)
}

func TestFramesBreakingDocumentedLimitsAreRefused(t *testing.T) {
	tooLong := appendPayload{Content: strings.Repeat("字", AppendChars+1)}
	if err := (clientEvent{action: "session.commentary.append", append: &tooLong}).check(); err == nil {
		t.Fatal("expected error for 2001 runes")
	}
	exact := appendPayload{Content: strings.Repeat("字", AppendChars)}
	if err := (clientEvent{action: "session.commentary.append", append: &exact}).check(); err != nil {
		t.Fatalf("expected 2000 runes valid, got %v", err)
	}

	badName, _ := newFunctionTool("ask-orchestrator", "", json.RawMessage(`{}`), executionModeSync)
	twice, _ := newFunctionTool("a", "", json.RawMessage(`{}`), executionModeSync)
	for _, list := range [][]toolSpec{{badName}, {twice, twice}} {
		l := list
		sp := sessionPatch{tools: &l}
		if err := (clientEvent{action: "session.update", session: &sp}).check(); err == nil {
			t.Fatalf("expected tool check error for %+v", list)
		}
	}

	sr := uint32(48_000)
	br := uint32(16_000)
	mp3 := mediaConfig{
		OutputAudio: &outputAudio{Format: outputFormatMP3, SampleRate: &sr, Bitrate: &br},
	}
	if err := (clientEvent{action: "media.configure", media: &mp3}).check(); err == nil {
		t.Fatal("expected mp3 48kHz @ 16kbps error")
	}

	chunks := SplitInstructionChunks(" " + strings.Repeat("字", 4500) + " ")
	if len(chunks) != 3 || runeCount(chunks[0]) != 2000 || runeCount(chunks[1]) != 2000 || runeCount(chunks[2]) != 500 {
		t.Fatalf("unexpected chunk lengths: %d", len(chunks))
	}
}

func TestServerFramesDecodeIntoTypedEvents(t *testing.T) {
	attached, err := decodeServerEvent(`{"action":"session_attached","data":{"session_id":"s","memory_scope":"session","delegation":"none"}}`)
	if err != nil || attached.kind != serverEventAttached || attached.attached.sessionID != "s" || attached.attached.delegation != delegationNone {
		t.Fatalf("attached mismatch: %+v, err=%v", attached, err)
	}
	tagged, err := decodeServerEvent(`{"action":"session_attached","data":{"session_id":"s","delegation":{"type":"client"}}}`)
	if err != nil || tagged.kind != serverEventAttached || tagged.attached.delegation != delegationClient {
		t.Fatalf("tagged mismatch: %+v, err=%v", tagged, err)
	}
	closing, err := decodeServerEvent(`{"action":"session.closing"}`)
	if err != nil || closing.kind != serverEventClosing {
		t.Fatalf("closing mismatch: %+v, err=%v", closing, err)
	}
	speech, err := decodeServerEvent(`{"action":"input.speech.started","data":{"at":1}}`)
	if err != nil || speech.kind != serverEventSpeechStarted {
		t.Fatalf("speech mismatch: %+v, err=%v", speech, err)
	}
	refused, err := decodeServerEvent(`{"action":"session.updated","data":{"error":{"code":"bad","message":"tools"}}}`)
	if err != nil || refused.acknowledged.errMsg == nil || *refused.acknowledged.errMsg != "bad: tools" {
		t.Fatalf("refused mismatch: %+v, err=%v", refused, err)
	}
	okUpd, err := decodeServerEvent(`{"action":"session.updated","data":{"error":""}}`)
	if err != nil || okUpd.acknowledged.errMsg != nil {
		t.Fatalf("okUpd mismatch: %+v, err=%v", okUpd, err)
	}
	done, err := decodeServerEvent(`{"action":"input.transcript.done","data":{"text":"你好","turn":3}}`)
	if err != nil || done.inputTranscript.turn == nil || *done.inputTranscript.turn != "3" {
		t.Fatalf("done mismatch: %+v, err=%v", done, err)
	}
	errEv, err := decodeServerEvent(`{"action":"error","data":{"type":"error","error":{"code":"instructions_full","message":"m"}}}`)
	if err != nil || errEv.errFrame.code != liveWireInstructionsFull {
		t.Fatalf("errEv mismatch: %+v, err=%v", errEv, err)
	}
	ended, err := decodeServerEvent(`{"action":"response.ended","data":{"run_id":"r","turn_id":"t","status":"something_new"}}`)
	if err != nil || ended.responseEnded.status != endStatusOther {
		t.Fatalf("ended mismatch: %+v, err=%v", ended, err)
	}
}

func TestUnknownActionsAndMalformedFrames(t *testing.T) {
	raw := `{"action":"session.brand_new","data":{}}`
	ev, err := decodeServerEvent(raw)
	if err != nil || ev.kind != serverEventUnknown {
		t.Fatalf("expected unknown, got %+v, err=%v", ev, err)
	}
	if actionOf(raw) != "session.brand_new" {
		t.Fatalf("actionOf = %q", actionOf(raw))
	}
	_, err = decodeServerEvent(`{"action":"response.audio.context","data":{"run_id":"r"}}`)
	var decErr *DecodeError
	if !errors.As(err, &decErr) || decErr.Action != "response.audio.context" {
		t.Fatalf("expected malformed response.audio.context, got %v", err)
	}
	_, err = decodeServerEvent(strings.Repeat(" ", TextFrameMax+1))
	if !errors.As(err, &decErr) || !decErr.TooLarge {
		t.Fatalf("expected TooLarge, got %v", err)
	}
}

func TestCompletedResponseYieldsOnlyCompletedCalls(t *testing.T) {
	raw := `{"action":"response.done","data":{"response":{"status":"completed","output":[` +
		`{"type":"function_call","status":"completed","call_id":"c1","name":"t","arguments":"{}"},` +
		`{"type":"function_call","status":"in_progress","call_id":"c2","name":"t","arguments":"{}"},` +
		`{"type":"message","status":"completed"}]}}}`
	ev, err := decodeServerEvent(raw)
	if err != nil || ev.kind != serverEventResponseDone {
		t.Fatalf("decode failed: %+v, %v", ev, err)
	}
	if len(ev.responseDone.calls) != 1 || ev.responseDone.calls[0].CallID != "c1" {
		t.Fatalf("unexpected calls: %+v", ev.responseDone.calls)
	}

	failed := `{"action":"response.done","data":{"response":{"status":"failed","output":[` +
		`{"type":"function_call","status":"completed","call_id":"c1","name":"t","arguments":"{}"}]}}}`
	ev2, err := decodeServerEvent(failed)
	if err != nil || len(ev2.responseDone.calls) != 0 {
		t.Fatalf("expected 0 calls for failed response, got %+v, %v", ev2.responseDone.calls, err)
	}
}

func TestEndpointAddressesCarryModelAndNeverKey(t *testing.T) {
	ep := newEndpoint(LiveModelLive)
	if ep.url() != "wss://api.mosi.cn/v1/realtime?model=moss-live-1.0" {
		t.Fatalf("got %q", ep.url())
	}
	ep.user = "u 1"
	if ep.url() != "wss://api.mosi.cn/v1/realtime?model=moss-live-1.0&user=u+1" {
		t.Fatalf("got %q", ep.url())
	}
}

// --- delegation_protocol.rs tests ---

func TestDelegationOutboundFramesMatchWireShapes(t *testing.T) {
	scope := MemoryScopeUser
	attach := NewAttachSessionFrame(nil, &scope)
	assertJSONEqual(t, attach.ToJSON(), `{"action":"attach_session","session_id":null,"memory_scope":"user","delegation":{"type":"client"}}`)

	thinking := NewThinkingAppendFrame("ev-1", "del-1", "checking files", AppendStatusInProgress)
	assertJSONEqual(t, thinking.ToJSON(), `{"action":"session.thinking.append","event_id":"ev-1","delegation_id":"del-1","content":"checking files","status":"in_progress"}`)
}

func TestInboundDecoderValidatesDelegationAndPassesOtherThrough(t *testing.T) {
	attached, err := DecodeInbound(`{"action":"session_attached","data":{"session_id":"s1","delegation":"client"}}`)
	if err != nil || attached.Kind != InboundSessionAttached || attached.SessionID != "s1" || attached.Delegation != "client" {
		t.Fatalf("attached mismatch: %+v, %v", attached, err)
	}
	tagged, err := DecodeInbound(`{"action":"session_attached","data":{"session_id":"s2","delegation":{"type":"client"}}}`)
	if err != nil || tagged.Kind != InboundSessionAttached || tagged.SessionID != "s2" || tagged.Delegation != "client" {
		t.Fatalf("tagged mismatch: %+v, %v", tagged, err)
	}
	created, err := DecodeInbound(`{"action":"session.delegation.created","data":{"delegation":{"id":"d1","type":"delegation","target":"client"},"objective":"summarize repo","purpose":"task","context":[{"role":"user","content":"hi"}]}}`)
	if err != nil || created.Kind != InboundDelegationCreated || created.Created == nil ||
		created.Created.DelegationID != "d1" || created.Created.Purpose != TaskPurposeTask || len(created.Created.Context) != 1 {
		t.Fatalf("created mismatch: %+v, %v", created, err)
	}
	other, err := DecodeInbound(`{"action":"output.transcript.done","data":{"text":"hello"}}`)
	if err != nil || other.Kind != InboundOther {
		t.Fatalf("other mismatch: %+v, %v", other, err)
	}
}

// --- connect.rs unit tests ---

func TestBuildConnectURLEnforcesWssOrLoopbackAndCleanBase(t *testing.T) {
	got, err := BuildConnectURL("wss://api.mosi.cn/v1/realtime", "moss-live-1.0", "u 1")
	if err != nil || got != "wss://api.mosi.cn/v1/realtime?model=moss-live-1.0&user=u+1" {
		t.Fatalf("got (%q, %v)", got, err)
	}
	got, err = BuildConnectURL("ws://127.0.0.1:9000/v1/realtime", "", "")
	if err != nil || got != "ws://127.0.0.1:9000/v1/realtime" {
		t.Fatalf("got (%q, %v)", got, err)
	}
	for _, bad := range []string{
		"ws://api.mosi.cn/v1/realtime",
		"https://api.mosi.cn/v1/realtime",
		"wss://user:pass@api.mosi.cn/v1/realtime",
		"wss://api.mosi.cn/v1/realtime?model=moss-live-1.0",
		"wss://api.mosi.cn/v1/realtime#frag",
	} {
		_, err := BuildConnectURL(bad, "", "")
		code, ok := LiveErrorCodeOf(err)
		if !ok || code != LiveErrPublicWssURLRequired {
			t.Fatalf("BuildConnectURL(%q) = %v, want %s", bad, err, LiveErrPublicWssURLRequired)
		}
	}
}

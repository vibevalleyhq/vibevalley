package moss

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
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
	kind   byte // 'n', 'b', 's', 'd', 'a', 'o'
	boolV  bool
	strV   string
	numV   string
	arrV   []jsonNode
	objV   map[string]jsonNode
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

func TestVideoFramesPackTag16kHzTimestampAndFlags(t *testing.T) {
	encoded, err := EncodeVideoFrame(
		VideoSourceCamera,
		48_000,
		VIDEO_FLAG_KEYFRAME|VIDEO_FLAG_FRAGMENT_START|VIDEO_FLAG_FRAGMENT_END,
		[]byte{0x00, 0x00, 0x01, 0x65, 'n', 'a', 'l'},
	)
	if err != nil {
		t.Fatalf("EncodeVideoFrame: %v", err)
	}
	if encoded[0] != CAMERA_VIDEO_TAG || len(encoded) != VIDEO_HEADER_BYTES+7 {
		t.Fatalf("unexpected encoded header/len=%d", len(encoded))
	}
	decoded, err := DecodeVideoFrame(encoded)
	if err != nil {
		t.Fatalf("DecodeVideoFrame: %v", err)
	}
	if decoded.Source != VideoSourceCamera || decoded.Timestamp16kHz != 48_000 {
		t.Fatalf("unexpected decoded metadata: %+v", decoded)
	}
	if !decoded.IsKeyframe() || !decoded.IsFragmentStart() || !decoded.IsFragmentEnd() {
		t.Fatalf("expected all flags set, got 0x%x", decoded.Flags)
	}
	if !bytes.Equal(decoded.Payload, []byte{0x00, 0x00, 0x01, 0x65, 'n', 'a', 'l'}) {
		t.Fatalf("payload mismatch: %x", decoded.Payload)
	}

	screen, err := EncodeVideoFrame(VideoSourceScreen, 96_000, VIDEO_FLAG_FRAGMENT_START, []byte("chunk"))
	if err != nil {
		t.Fatalf("screen encode: %v", err)
	}
	decScreen, err := DecodeVideoFrame(screen)
	if err != nil || decScreen.Source != VideoSourceScreen {
		t.Fatalf("screen decode: %+v, %v", decScreen, err)
	}
	if _, err := EncodeVideoFrame(VideoSourceCamera, 0, 0, nil); err == nil {
		t.Fatal("expected error for empty video payload")
	}
	if _, err := DecodeVideoFrame(make([]byte, 12)); err == nil {
		t.Fatal("expected error for invalid tag 0x00")
	}
}

func TestMLD1PacketTableRoundTripAndTruncation(t *testing.T) {
	pkt, err := EncodeMLD1Packet([][]byte{[]byte("opus-1"), []byte("opus-22"), []byte("x")})
	if err != nil {
		t.Fatalf("EncodeMLD1Packet: %v", err)
	}
	if string(pkt[0:4]) != "MLD1" {
		t.Fatalf("bad magic %q", pkt[0:4])
	}
	decoded, err := DecodeMLD1Packet(pkt)
	if err != nil {
		t.Fatalf("DecodeMLD1Packet: %v", err)
	}
	if len(decoded) != 3 || !bytes.Equal(decoded[0], []byte("opus-1")) || !bytes.Equal(decoded[1], []byte("opus-22")) || !bytes.Equal(decoded[2], []byte("x")) {
		t.Fatalf("decoded mismatch: %q", decoded)
	}
	if _, err := EncodeMLD1Packet(nil); err == nil {
		t.Fatal("expected error for empty frames")
	}
	if _, err := EncodeMLD1Packet([][]byte{{}}); err == nil {
		t.Fatal("expected error for empty frame element")
	}
	if _, err := DecodeMLD1Packet(pkt[:len(pkt)-1]); err == nil {
		t.Fatal("expected error for truncated MLD1")
	}
	if _, err := DecodeMLD1Packet([]byte("BAD!00")); err == nil {
		t.Fatal("expected error for bad magic")
	}
}

// --- opus.go tests (PCM16 fallback + real wazero WASM module + purego hook error path) ---

// buildTestOpusWasm constructs a minimal valid WebAssembly 1.0 binary exporting:
//   - memory (1 page)
//   - alloc(size i32) -> i32  (bump allocator starting at offset 64)
//   - free(ptr i32)           (no-op)
//   - opus_encode(inPtr, inLen, outPtr, outCap i32) -> i32  (copies bytes XOR 0x5A)
//   - opus_decode(inPtr, inLen, outPtr, outCap i32) -> i32  (copies bytes XOR 0x5A)
func buildTestOpusWasm() []byte {
	var mod []byte
	mod = append(mod, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00) // \0asm v1

	section := func(id byte, payload []byte) {
		mod = append(mod, id)
		mod = appendULEB(mod, uint32(len(payload)))
		mod = append(mod, payload...)
	}

	// Type section:
	// 0: (i32) -> (i32)                  alloc
	// 1: (i32) -> ()                     free
	// 2: (i32, i32, i32, i32) -> (i32)   opus_encode / opus_decode
	typeSec := []byte{
		3,
		0x60, 1, 0x7f, 1, 0x7f,
		0x60, 1, 0x7f, 0,
		0x60, 4, 0x7f, 0x7f, 0x7f, 0x7f, 1, 0x7f,
	}
	section(1, typeSec)

	// Function section: 4 funcs -> types [0, 1, 2, 2]
	section(3, []byte{4, 0, 1, 2, 2})

	// Memory section: 1 memory, min 1 page
	section(5, []byte{1, 0x00, 1})

	// Global section: 1 mutable i32 bump pointer initialized to 32 (0x20 in signed LEB128)
	section(6, []byte{1, 0x7f, 0x01, 0x41, 0x20, 0x0b})

	// Export section: memory, alloc, free, opus_encode, opus_decode
	var exp []byte
	exp = append(exp, 5)
	addExport := func(name string, kind byte, idx byte) {
		exp = append(exp, byte(len(name)))
		exp = append(exp, name...)
		exp = append(exp, kind, idx)
	}
	addExport("memory", 0x02, 0)
	addExport("alloc", 0x00, 0)
	addExport("free", 0x00, 1)
	addExport("opus_encode", 0x00, 2)
	addExport("opus_decode", 0x00, 3)
	section(7, exp)

	// Code section:
	// Func 0 (alloc): local $ptr i32; ptr = global0; global0 = ptr + param0; return ptr
	func0 := []byte{
		1, 1, 0x7f, // 1 local of i32 (index 1)
		0x23, 0x00, // global.get 0
		0x21, 0x01, // local.set 1
		0x20, 0x01, // local.get 1
		0x20, 0x00, // local.get 0 (size)
		0x6a,       // i32.add
		0x24, 0x00, // global.set 0
		0x20, 0x01, // local.get 1
		0x0b,       // end
	}
	// Func 1 (free): no-op
	func1 := []byte{0, 0x0b}
	// Func 2 & 3 (xor-copy): params (0:inPtr, 1:inLen, 2:outPtr, 3:outCap), local 4: $i
	// loop: if i >= inLen break; mem[outPtr+i] = mem[inPtr+i] ^ 0x5A; i++; br loop; return inLen
	xorBody := []byte{
		1, 1, 0x7f, // 1 local i32 ($i = local 4)
		0x02, 0x40, // block
		0x03, 0x40, // loop
		0x20, 0x04, // local.get $i
		0x20, 0x01, // local.get $inLen
		0x4f,       // i32.ge_u
		0x0d, 0x01, // br_if 1 (break block)
		0x20, 0x02, // local.get $outPtr
		0x20, 0x04, // local.get $i
		0x6a,       // i32.add
		0x20, 0x00, // local.get $inPtr
		0x20, 0x04, // local.get $i
		0x6a,       // i32.add
		0x2d, 0x00, 0x00, // i32.load8_u
		0x41, 0xda, 0x00, // i32.const 0x5A (signed LEB128: 90 = 0x5a -> 0xda 0x00)
		0x73,             // i32.xor
		0x3a, 0x00, 0x00, // i32.store8
		0x20, 0x04, // local.get $i
		0x41, 0x01, // i32.const 1
		0x6a,       // i32.add
		0x21, 0x04, // local.set $i
		0x0c, 0x00, // br 0 (continue loop)
		0x0b,       // end loop
		0x0b,       // end block
		0x20, 0x01, // local.get $inLen
		0x0b,       // end func
	}

	var code []byte
	code = append(code, 4)
	for _, body := range [][]byte{func0, func1, xorBody, xorBody} {
		code = appendULEB(code, uint32(len(body)))
		code = append(code, body...)
	}
	section(10, code)
	return mod
}

func appendULEB(dst []byte, v uint32) []byte {
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		dst = append(dst, b)
		if v == 0 {
			break
		}
	}
	return dst
}

func TestAudioCodecFallbackAndWazeroOpusWasm(t *testing.T) {
	ctx := context.Background()

	// 1. Pure-Go PCM16 passthrough fallback when no WASM bytes supplied.
	fallback, err := NewAudioCodec(ctx, WasmOpusConfig{Profile: AudioProfileLow})
	if err != nil {
		t.Fatalf("NewAudioCodec fallback: %v", err)
	}
	defer func() { _ = fallback.Close(ctx) }()

	pcm1 := []byte{1, 2, 3, 4}
	pcm2 := []byte{5, 6, 7, 8}
	mld1, err := EncodeMLD1FromPCM16(ctx, fallback, [][]byte{pcm1, pcm2})
	if err != nil {
		t.Fatalf("EncodeMLD1FromPCM16: %v", err)
	}
	decoded, err := DecodeMLD1ToPCM16(ctx, fallback, mld1)
	if err != nil || len(decoded) != 2 || !bytes.Equal(decoded[0], pcm1) || !bytes.Equal(decoded[1], pcm2) {
		t.Fatalf("DecodeMLD1ToPCM16 mismatch: %v, %v", decoded, err)
	}

	// 2. Real wazero WASM Opus module execution (CGO_ENABLED=0).
	wasmCodec, err := NewAudioCodec(ctx, WasmOpusConfig{
		WasmBytes:  buildTestOpusWasm(),
		SampleRate: 48_000,
		Channels:   1,
		Profile:    AudioProfileLow,
	})
	if err != nil {
		t.Fatalf("NewAudioCodec wasm: %v", err)
	}
	defer func() { _ = wasmCodec.Close(ctx) }()

	enc, err := wasmCodec.EncodePCM16(ctx, pcm1)
	if err != nil {
		t.Fatalf("wasm EncodePCM16: %v", err)
	}
	wantEnc := []byte{1 ^ 0x5a, 2 ^ 0x5a, 3 ^ 0x5a, 4 ^ 0x5a}
	if !bytes.Equal(enc, wantEnc) {
		t.Fatalf("wasm EncodePCM16 = %x, want %x", enc, wantEnc)
	}
	dec, err := wasmCodec.DecodeToPCM16(ctx, enc)
	if err != nil || !bytes.Equal(dec, pcm1) {
		t.Fatalf("wasm DecodeToPCM16 = (%x, %v), want %x", dec, err, pcm1)
	}

	// 3. Optional purego native MLD1 hook refuses missing path cleanly.
	if _, err := LoadNativeMLD1("/nonexistent/libmoss_mld1_missing.so"); err == nil {
		t.Fatal("expected error loading nonexistent native MLD1 library")
	}
}

// --- modalities.rs tests ---

func TestVideoControlAndServerSandboxFramesRoundTrip(t *testing.T) {
	focus := NewVideoStreamFocusFrame(VideoSourceScreen)
	assertJSONEqual(t, focus.ToJSON(), `{"action":"video.stream_focus","source":"screen"}`)

	name := "spec.md"
	mime := "text/markdown"
	attach := NewFilesAttachFrame([]SandboxFileRef{{FileID: "f_1", Name: &name, MIME: &mime}})
	if !strings.Contains(attach.ToJSON(), `"action":"session.files.attach"`) {
		t.Fatalf("unexpected attach JSON: %s", attach.ToJSON())
	}

	evID := "ev_1"
	submit := NewDelegationSubmitFrame("Run audit", &evID)
	if !strings.Contains(submit.ToJSON(), `"action":"session.delegation.submit"`) {
		t.Fatalf("unexpected submit JSON: %s", submit.ToJSON())
	}

	updated, err := DecodeServerSandboxEvent(
		`{"action":"session.delegation.updated","data":{"delegation_id":"d1","status":"running","progress":"step 2","heartbeat_at_ms":1700000001000}}`,
	)
	if err != nil {
		t.Fatalf("DecodeServerSandboxEvent updated: %v", err)
	}
	if updated.Kind != ServerSandboxEventDelegationUpdated || updated.Updated == nil ||
		updated.Updated.DelegationID != "d1" || updated.Updated.HeartbeatAtMs == nil || *updated.Updated.HeartbeatAtMs != 1700000001000 {
		t.Fatalf("unexpected updated event: %+v", updated)
	}

	listed, err := DecodeServerSandboxEvent(
		`{"action":"session.delegation.listed","data":{"delegations":[{"delegation_id":"d1","status":"completed","summary":"ok"}]}}`,
	)
	if err != nil || listed.Kind != ServerSandboxEventDelegationListed || len(listed.Delegations) != 1 {
		t.Fatalf("unexpected listed event: %+v, err=%v", listed, err)
	}
}

func TestInterpretEndpointBuildsQueryAndDecodesEvents(t *testing.T) {
	u, err := NewInterpretEndpoint(LiveModelLive, "zh", "en").
		WithBidirectional(true).
		WithVoice("xiaogu").
		URL()
	if err != nil {
		t.Fatalf("URL: %v", err)
	}
	want := "wss://api.mosi.cn/v1/realtime/interpret?model=moss-live-1.0&source=zh&target=en&bidirectional=true&voice=xiaogu"
	if u != want {
		t.Fatalf("got %q, want %q", u, want)
	}
	if _, err := NewInterpretEndpoint(LiveModelLive, "", "en").URL(); err == nil {
		t.Fatal("expected error for empty source language")
	}

	stable, err := DecodeInterpretEvent(`{"action":"stable_text","data":{"text":"Hello world","turn_id":"t1","lang":"en"}}`)
	if err != nil || stable.Kind != InterpretEventStableText || stable.Text != "Hello world" ||
		stable.TurnID == nil || *stable.TurnID != "t1" || stable.Lang == nil || *stable.Lang != "en" {
		t.Fatalf("unexpected stable event: %+v, err=%v", stable, err)
	}

	src, err := DecodeInterpretEvent(`{"action":"source_turn","data":{"text":"你好世界","turn_id":"t1","is_final":true}}`)
	if err != nil || src.Kind != InterpretEventSourceTurn || src.Text != "你好世界" ||
		src.TurnID == nil || *src.TurnID != "t1" || !src.IsFinal {
		t.Fatalf("unexpected source_turn event: %+v, err=%v", src, err)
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

// --- progress.rs tests ---

func TestNormalizeProgressTextRules(t *testing.T) {
	got, ok, err := NormalizeProgressText("  found\t3\nflights  ", MAX_PROGRESS_BYTES)
	if err != nil || !ok || got != "found 3 flights" {
		t.Fatalf("got (%q, %v, %v)", got, ok, err)
	}
	for _, bad := range []string{
		"   \n\t ",
		"bad\u0007bell",
		"bad\u202Ertl",
		"bad\u2066iso",
		strings.Repeat("a", 601),
		strings.Repeat("中", 201),
	} {
		if _, ok, err := NormalizeProgressText(bad, 600); err != nil || ok {
			t.Fatalf("expected rejection for %q, got ok=%v err=%v", bad, ok, err)
		}
	}
	exact, ok, err := NormalizeProgressText(strings.Repeat("a", 600), 600)
	if err != nil || !ok || len(exact) != 600 {
		t.Fatalf("expected 600-byte string accepted, got len=%d ok=%v err=%v", len(exact), ok, err)
	}
	if _, ok, err := NormalizeProgressText(strings.Repeat("a", 2001), 4000); err != nil || ok {
		t.Fatal("expected >2000 runes rejected even with large byte cap")
	}
}

func TestProgressSinkDeduplicatesAndDropsWhenInactive(t *testing.T) {
	type item struct {
		text   string
		spoken bool
	}
	var mu sync.Mutex
	var delivered []item
	var active atomic.Bool
	active.Store(true)

	sink, err := NewProgressSink(
		func(text string, opts ProgressOptions) bool {
			mu.Lock()
			delivered = append(delivered, item{text: text, spoken: opts.Spoken})
			mu.Unlock()
			return true
		},
		func() bool { return active.Load() },
		MAX_PROGRESS_BYTES,
	)
	if err != nil {
		t.Fatalf("NewProgressSink: %v", err)
	}

	if ok, err := sink.Report("  step   1 "); err != nil || !ok {
		t.Fatalf("first report failed: %v, %v", ok, err)
	}
	if ok, err := sink.Report("step 1"); err != nil || ok {
		t.Fatalf("duplicate report should return false: %v, %v", ok, err)
	}
	if ok, err := sink.ReportWith("step 2", SpokenProgressOptions()); err != nil || !ok {
		t.Fatalf("spoken report failed: %v, %v", ok, err)
	}
	if _, err := sink.Report("   "); err == nil {
		t.Fatal("expected InvalidPublicProgress")
	} else if code, _ := LiveErrorCodeOf(err); code != LiveErrInvalidPublicProgress {
		t.Fatalf("got code %s, want %s", code, LiveErrInvalidPublicProgress)
	}

	active.Store(false)
	if ok, err := sink.Report("step 3"); err != nil || ok {
		t.Fatalf("inactive report should return false: %v, %v", ok, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(delivered) != 2 || delivered[0] != (item{"step 1", false}) || delivered[1] != (item{"step 2", true}) {
		t.Fatalf("unexpected delivered: %+v", delivered)
	}
}

func TestMarkedProgressParserScrubsAndStrips(t *testing.T) {
	var mu sync.Mutex
	var delivered []string
	sink, err := NewProgressSink(
		func(text string, _ ProgressOptions) bool {
			mu.Lock()
			delivered = append(delivered, text)
			mu.Unlock()
			return true
		},
		func() bool { return true },
		MAX_PROGRESS_BYTES,
	)
	if err != nil {
		t.Fatalf("NewProgressSink: %v", err)
	}
	parser, err := NewMarkedProgressParser(sink, "sk-secret", MAX_PROGRESS_BYTES)
	if err != nil {
		t.Fatalf("NewMarkedProgressParser: %v", err)
	}
	parser.PushDelta(`{"moss_progress":"checking `)
	parser.PushDelta("status\"}\n{\"moss_progress\":\"leaked sk-secret\"}\nnormal line\n")
	finalText := parser.Finalize(
		"{\"moss_progress\":\"checking status\"}\nAll checks passed.\n{\"moss_progress\":\"done\"}",
		false,
	)
	if finalText != "All checks passed." {
		t.Fatalf("finalText = %q", finalText)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(delivered) != 1 || delivered[0] != "checking status" {
		t.Fatalf("unexpected delivered: %+v", delivered)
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

func TestValidateAPIKeyRejectsEmptyAndCRLF(t *testing.T) {
	if err := validateAPIKey("sk-valid"); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	for _, bad := range []string{"", "sk-bad\r\nX-Inject: 1"} {
		err := validateAPIKey(bad)
		code, ok := LiveErrorCodeOf(err)
		if !ok || code != LiveErrAPIKeyRequired {
			t.Fatalf("validateAPIKey(%q) = %v, want %s", bad, err, LiveErrAPIKeyRequired)
		}
	}
}

package moss

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func sentFrames(effects []Effect) []string {
	var out []string
	for _, e := range effects {
		if e.Kind == EffectSend {
			out = append(out, e.Frame.ToJSON())
		}
	}
	return out
}

func sentActions(t *testing.T, effects []Effect) []string {
	t.Helper()
	var out []string
	for _, e := range effects {
		if e.Kind == EffectSend {
			out = append(out, e.Frame.Action())
		}
	}
	return out
}

func feedJSON(t *testing.T, s *Session, raw string) []Effect {
	t.Helper()
	effects, err := s.OnText(raw)
	if err != nil {
		t.Fatalf("OnText(%s) failed: %v", raw, err)
	}
	return effects
}

func sampleSetup(t *testing.T) Setup {
	t.Helper()
	setup, err := CallSetup(LiveModelLive).
		WithPersona("小谷", "p").
		WithInstructions(strings.Repeat("i", 100)).
		WithSyncTool("get_workspace_status", "status", json.RawMessage(`{"type":"object"}`))
	if err != nil {
		t.Fatalf("sampleSetup: %v", err)
	}
	return setup
}

func liveSession(t *testing.T, setup Setup, mediaJSON string) *Session {
	t.Helper()
	s, _, err := NewSession(setup)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	feedJSON(t, s, `{"action":"session_attached","data":{"session_id":"s1","memory_scope":"session","delegation":"none"}}`)
	feedJSON(t, s, `{"action":"session.updated","data":{"error":""}}`)
	feedJSON(t, s, `{"action":"media.configured","data":`+mediaJSON+`}`)
	if !s.IsLive() {
		t.Fatal("expected session to be live")
	}
	return s
}

func audioCtxJSON(run, chunk string) string {
	return `{"action":"response.audio.context","data":{"run_id":"` + run + `","turn_id":"t","chunk_id":"` + chunk + `"}}`
}

// pcm100ms is 100 ms of 48 kHz mono PCM16 (9600 bytes).
var pcm100ms = make([]byte, 9600)

func TestSetupOrderAndNegotiatedOutput(t *testing.T) {
	setup := sampleSetup(t).WithVoice("voice-1").WithTimeZone("Asia/Shanghai")
	s, first, err := NewSession(setup)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if first.Action() != "attach_session" {
		t.Fatalf("first action = %q", first.Action())
	}
	out := feedJSON(t, s, `{"action":"session_attached","data":{"session_id":"s1","memory_scope":"session","delegation":"none"}}`)
	sf := sentFrames(out)
	if len(sf) != 1 {
		t.Fatalf("expected 1 frame, got %d", len(sf))
	}
	assertJSONEqual(t, sf[0], `{"action":"change_voice","voice_name":"voice-1"}`)

	out = feedJSON(t, s, `{"action":"voice_changed","data":{"name":"暖暖"}}`)
	if acts := sentActions(t, out); len(acts) != 1 || acts[0] != "session.update" {
		t.Fatalf("expected session.update, got %v", acts)
	}
	out = feedJSON(t, s, `{"action":"session.updated","data":{"error":""}}`)
	if acts := sentActions(t, out); len(acts) != 1 || acts[0] != "media.configure" {
		t.Fatalf("expected media.configure, got %v", acts)
	}
	out = feedJSON(t, s, `{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":24000},"playback":"client"}}`)
	acts := sentActions(t, out)
	if len(acts) != 3 || acts[0] != "media.mode" || acts[1] != "client_context.update" || acts[2] != "mic_state" {
		t.Fatalf("unexpected post-negotiation actions: %v", acts)
	}
	last := out[len(out)-1]
	if last.Kind != EffectReady || last.SessionID != "s1" || last.OutputPCMRate == nil || *last.OutputPCMRate != 24_000 {
		t.Fatalf("unexpected Ready effect: %+v", last)
	}
	if s.Resume().AttachSessionID() != "s1" {
		t.Fatalf("resume session_id = %q", s.Resume().AttachSessionID())
	}
}

func TestSetupFailsWhenMossRefusesOrChangesOptions(t *testing.T) {
	s, _, _ := NewSession(sampleSetup(t))
	_, err := s.OnText(`{"action":"session_attached","data":{"session_id":"s","memory_scope":"user","delegation":"none"}}`)
	if kind, _ := SessionErrorKindOf(err); kind != SessionErrRefused {
		t.Fatalf("expected Refused, got %v", err)
	}

	s, _, _ = NewSession(sampleSetup(t))
	feedJSON(t, s, `{"action":"session_attached","data":{"session_id":"s","memory_scope":"session","delegation":"none"}}`)
	_, err = s.OnText(`{"action":"session.updated","data":{"error":"bad tools"}}`)
	if kind, _ := SessionErrorKindOf(err); kind != SessionErrRefused || !strings.Contains(err.Error(), "bad tools") {
		t.Fatalf("expected Refused(bad tools), got %v", err)
	}

	s, _, _ = NewSession(sampleSetup(t))
	_, err = s.OnText(`{"action":"error","data":{"error":{"code":"invalid_session_option","message":"m"}}}`)
	if kind, _ := SessionErrorKindOf(err); kind != SessionErrRefused || !strings.Contains(err.Error(), "invalid_session_option") {
		t.Fatalf("expected Refused(invalid_session_option), got %v", err)
	}

	s, _, _ = NewSession(sampleSetup(t))
	if _, err := s.OnBinary([]byte{0, 0}); err == nil {
		t.Fatal("expected error for binary before live")
	}

	user := sampleSetup(t).WithMemoryScope(MemoryScopeUser)
	if _, _, err := NewSession(user); err == nil {
		t.Fatal("expected error for user memory_scope without user")
	}
}

func TestReceiptsFollowWhatPlayerReallyRendered(t *testing.T) {
	s := liveSession(t, sampleSetup(t), `{}`)
	feedJSON(t, s, audioCtxJSON("r1", "c1"))
	out, err := s.OnBinary(pcm100ms)
	if err != nil || len(out) != 1 || out[0].Kind != EffectPlay || out[0].Length != 100*time.Millisecond {
		t.Fatalf("unexpected play effect: %+v, err=%v", out, err)
	}
	feedJSON(t, s, audioCtxJSON("r1", "c2"))
	if _, err := s.OnBinary(pcm100ms); err != nil {
		t.Fatalf("second OnBinary: %v", err)
	}
	if sf := sentFrames(feedJSON(t, s, `{"action":"response.audio.done","data":{"run_id":"r1","turn_id":"t"}}`)); len(sf) != 0 {
		t.Fatalf("expected no premature receipts, got %v", sf)
	}
	if receipts := s.OnPlayed(99 * time.Millisecond); len(receipts) != 0 {
		t.Fatalf("expected no receipts at 99ms, got %d", len(receipts))
	}
	first := s.OnPlayed(100 * time.Millisecond)
	if len(first) != 1 {
		t.Fatalf("expected 1 receipt at 100ms, got %d", len(first))
	}
	assertJSONEqual(t, first[0].ToJSON(), `{"action":"playback.chunk.completed","run_id":"r1","turn_id":"t","chunk_id":"c1"}`)

	rest := s.OnPlayed(200 * time.Millisecond)
	if len(rest) != 2 {
		t.Fatalf("expected 2 receipts at 200ms, got %d", len(rest))
	}
	assertJSONEqual(t, rest[0].ToJSON(), `{"action":"playback.chunk.completed","run_id":"r1","turn_id":"t","chunk_id":"c2"}`)
	assertJSONEqual(t, rest[1].ToJSON(), `{"action":"playback.completed","run_id":"r1","turn_id":"t"}`)
}

func TestRegressionStoppedReplyReportsHeardAudioAndDropsLateFrames(t *testing.T) {
	s := liveSession(t, sampleSetup(t), `{}`)
	for _, chunk := range []string{"c1", "c2"} {
		feedJSON(t, s, audioCtxJSON("r1", chunk))
		if _, err := s.OnBinary(pcm100ms); err != nil {
			t.Fatalf("OnBinary: %v", err)
		}
	}
	due := s.OnPlayed(130 * time.Millisecond)
	if len(due) != 1 {
		t.Fatalf("expected 1 due receipt, got %d", len(due))
	}
	assertJSONEqual(t, due[0].ToJSON(), `{"action":"playback.chunk.completed","run_id":"r1","turn_id":"t","chunk_id":"c1"}`)

	out := feedJSON(t, s, `{"action":"response.audio.stop","data":{"run_id":"r1","turn_id":"t"}}`)
	if len(out) < 2 || out[0].Kind != EffectFlush {
		t.Fatalf("expected Flush first, got %+v", out)
	}
	sf := sentFrames(out)
	if len(sf) != 1 {
		t.Fatalf("expected 1 stopped receipt, got %v", sf)
	}
	assertJSONEqual(t, sf[0], `{"action":"playback.stopped","run_id":"r1","turn_id":"t","played_audio_ms":30}`)

	feedJSON(t, s, audioCtxJSON("r1", "c3"))
	if late, err := s.OnBinary(pcm100ms); err != nil || len(late) != 0 {
		t.Fatalf("expected late r1 binary dropped, got %+v, %v", late, err)
	}
	if eff := feedJSON(t, s, `{"action":"response.audio.done","data":{"run_id":"r1","turn_id":"t"}}`); len(eff) != 0 {
		t.Fatalf("expected late audio.done ignored, got %+v", eff)
	}
	if eff := feedJSON(t, s, `{"action":"response.interrupted","data":{"run_id":"r1","turn_id":"t","text":"我"}}`); len(eff) != 0 {
		t.Fatalf("expected late interrupted ignored, got %+v", eff)
	}

	feedJSON(t, s, audioCtxJSON("r2", "c1"))
	out2, err := s.OnBinary(pcm100ms)
	if err != nil || len(out2) != 1 || out2[0].Kind != EffectPlay || out2[0].Length != 100*time.Millisecond {
		t.Fatalf("r2 play mismatch: %+v, %v", out2, err)
	}
	due2 := s.OnPlayed(230 * time.Millisecond)
	if len(due2) != 1 {
		t.Fatalf("expected 1 receipt for r2, got %d", len(due2))
	}
	assertJSONEqual(t, due2[0].ToJSON(), `{"action":"playback.chunk.completed","run_id":"r2","turn_id":"t","chunk_id":"c1"}`)
}

func TestServerPlaybackSendsNoReceiptsAndMP3TailsJoinLastChunk(t *testing.T) {
	s := liveSession(t, sampleSetup(t), `{"output_audio":{"format":"mp3","sample_rate":16000},"playback":"server"}`)
	feedJSON(t, s, `{"action":"response.audio.context","data":{"run_id":"r","turn_id":"t","chunk_id":"c","duration_ms":40}}`)
	if _, err := s.OnBinary([]byte{1, 2, 3}); err != nil {
		t.Fatalf("first mp3 OnBinary: %v", err)
	}
	tail, err := s.OnBinary([]byte{4})
	if err != nil || len(tail) != 1 || tail[0].Kind != EffectPlay || tail[0].Length != 0 {
		t.Fatalf("mp3 tail mismatch: %+v, %v", tail, err)
	}
	feedJSON(t, s, `{"action":"response.audio.done","data":{"run_id":"r","turn_id":"t"}}`)
	if receipts := s.OnPlayed(time.Second); len(receipts) != 0 {
		t.Fatalf("server playback should send no receipts, got %d", len(receipts))
	}
	pcm := liveSession(t, sampleSetup(t), `{}`)
	if _, err := pcm.OnBinary(pcm100ms); err == nil {
		t.Fatal("expected error for PCM binary without audio context")
	}
}

func TestToolCallRunsOnceAndConfirmsBeforeReply(t *testing.T) {
	s := liveSession(t, sampleSetup(t), `{}`)
	out := feedJSON(t, s, `{"action":"response.function_call_arguments.done","data":{"call_id":"c1","name":"get_workspace_status","arguments":"{\"question\":\"几张工单\"}"}}`)
	if len(out) != 1 || out[0].Kind != EffectToolCall || out[0].ToolCall == nil {
		t.Fatalf("expected ToolCall, got %+v", out)
	}
	var args struct {
		Question string `json:"question"`
	}
	if err := out[0].ToolCall.DecodeArguments(&args); err != nil || args.Question != "几张工单" {
		t.Fatalf("DecodeArguments = (%+v, %v)", args, err)
	}

	// Duplicate in response.done is ignored.
	dup := feedJSON(t, s, `{"action":"response.done","data":{"response":{"status":"completed","output":[{"type":"function_call","status":"completed","call_id":"c1","name":"get_workspace_status","arguments":"{}"}]}}}`)
	if len(dup) != 0 {
		t.Fatalf("expected duplicate tool call ignored, got %+v", dup)
	}

	answer, ok, err := s.ToolOutput("c1", "3 张")
	if err != nil || !ok {
		t.Fatalf("ToolOutput: %v, ok=%v", err, ok)
	}
	assertJSONEqual(t, answer.ToJSON(), `{"action":"conversation.item.create","item":{"type":"function_call_output","call_id":"c1","output":"3 张"}}`)

	if _, _, err := s.ToolOutput("c1", "again"); err == nil {
		t.Fatal("expected UnknownCall on second ToolOutput")
	} else if kind, _ := SessionErrorKindOf(err); kind != SessionErrUnknownCall {
		t.Fatalf("expected UnknownCall, got %v", err)
	}

	created := feedJSON(t, s, `{"action":"conversation.item.created","data":{"item":{"type":"function_call_output","call_id":"c1"}}}`)
	sf := sentFrames(created)
	if len(sf) != 1 {
		t.Fatalf("expected response.create, got %v", sf)
	}
	assertJSONEqual(t, sf[0], `{"action":"response.create","response":{"call_ids":["c1"]}}`)

	if dupCreated := feedJSON(t, s, `{"action":"conversation.item.created","data":{"item":{"type":"function_call_output","call_id":"c1"}}}`); len(dupCreated) != 0 {
		t.Fatalf("expected duplicate item.created ignored, got %+v", dupCreated)
	}
}

func TestCancelledCallDropsLateResultAndCancelAfterDispatchAck(t *testing.T) {
	s := liveSession(t, sampleSetup(t), `{}`)
	feedJSON(t, s, `{"action":"response.function_call_arguments.done","data":{"call_id":"c9","name":"t","arguments":"{}"}}`)
	out := feedJSON(t, s, `{"action":"response.function_call.cancel_requested","data":{"call_id":"c9","reason":"user"}}`)
	if len(out) != 1 || out[0].Kind != EffectToolCancelled || out[0].CallID != "c9" {
		t.Fatalf("expected ToolCancelled c9, got %+v", out)
	}
	if _, ok, err := s.ToolOutput("c9", "late"); err != nil || ok {
		t.Fatalf("expected late output dropped, got ok=%v err=%v", ok, err)
	}
	if dup := feedJSON(t, s, `{"action":"response.function_call.cancel_requested","data":{"call_id":"c9","reason":"user"}}`); len(dup) != 0 {
		t.Fatalf("duplicate cancel should be ignored, got %+v", dup)
	}

	// Cancel after async dispatch ack still emits ToolCancelled once.
	feedJSON(t, s, `{"action":"response.function_call_arguments.done","data":{"call_id":"c-async","name":"t","arguments":"{}"}}`)
	if _, ok, err := s.ToolOutput("c-async", `{"status":"dispatched"}`); err != nil || !ok {
		t.Fatalf("dispatch ack failed: %v, ok=%v", err, ok)
	}
	out2 := feedJSON(t, s, `{"action":"response.function_call.cancel_requested","data":{"call_id":"c-async","reason":"barge_in"}}`)
	if len(out2) != 1 || out2[0].Kind != EffectToolCancelled || out2[0].CallID != "c-async" {
		t.Fatalf("expected ToolCancelled c-async, got %+v", out2)
	}
	if dup2 := feedJSON(t, s, `{"action":"response.function_call.cancel_requested","data":{"call_id":"c-async","reason":"barge_in"}}`); len(dup2) != 0 {
		t.Fatalf("second cancel should be ignored, got %+v", dup2)
	}
}

func TestCutWhilePendingDoesNotDiscardNextRunsAudio(t *testing.T) {
	s := liveSession(t, sampleSetup(t), `{}`)
	feedJSON(t, s, audioCtxJSON("r1", "c1"))
	cut := feedJSON(t, s, `{"action":"response.audio.stop","data":{"run_id":"r1","turn_id":"t"}}`)
	sf := sentFrames(cut)
	if len(sf) != 1 {
		t.Fatalf("expected 1 stopped frame, got %v", sf)
	}
	assertJSONEqual(t, sf[0], `{"action":"playback.stopped","run_id":"r1","turn_id":"t","played_audio_ms":0}`)

	feedJSON(t, s, audioCtxJSON("r2", "c1"))
	played, err := s.OnBinary(pcm100ms)
	if err != nil || len(played) != 1 || played[0].Kind != EffectPlay || played[0].Length != 100*time.Millisecond {
		t.Fatalf("r2 c1 mismatch: %+v, %v", played, err)
	}
	feedJSON(t, s, audioCtxJSON("r2", "c2"))
	played2, err := s.OnBinary(pcm100ms)
	if err != nil || len(played2) != 1 || played2[0].Kind != EffectPlay || played2[0].Length != 100*time.Millisecond {
		t.Fatalf("r2 c2 mismatch: %+v, %v", played2, err)
	}
}

func TestCallerFramesCheckedAgainstLimitsAndMutedMicStreamsSilence(t *testing.T) {
	s := liveSession(t, sampleSetup(t), `{}`)
	if _, err := s.AppendCommentary("ev-1", "进度更新"); err != nil {
		t.Fatalf("AppendCommentary valid failed: %v", err)
	}
	if _, err := s.AppendCommentary("", "进度更新"); err == nil {
		t.Fatal("expected error for empty event_id")
	}
	if _, err := s.AppendCommentary("ev-2", strings.Repeat("x", 2001)); err == nil {
		t.Fatal("expected Limit error for 2001 chars")
	} else if kind, _ := SessionErrorKindOf(err); kind != SessionErrLimit {
		t.Fatalf("expected SessionErrLimit, got %v", err)
	}

	bad := sampleSetup(t)
	rate := uint32(24_000)
	bad.media = mediaConfig{OutputAudio: &outputAudio{Format: outputFormatOpus, SampleRate: &rate}}
	if _, _, err := NewSession(bad); err == nil {
		t.Fatal("expected Limit error for opus 24kHz")
	} else if kind, _ := SessionErrorKindOf(err); kind != SessionErrLimit {
		t.Fatalf("expected SessionErrLimit, got %v", err)
	}

	// Muted mic streams tagged silence.
	up, ok := s.uplink([]byte{5, 5})
	if !ok || !bytes.Equal(up, []byte{0, 5, 5}) {
		t.Fatalf("unmuted uplink = (%v, %v)", up, ok)
	}
	micFrame, changed := s.SetMic(false)
	if !changed {
		t.Fatal("expected SetMic(false) changed")
	}
	assertJSONEqual(t, micFrame.ToJSON(), `{"action":"mic_state","enabled":false}`)
	if _, changed2 := s.SetMic(false); changed2 {
		t.Fatal("expected second SetMic(false) no-op")
	}
	upMuted, ok := s.uplink([]byte{5, 5})
	if !ok || !bytes.Equal(upMuted, []byte{0, 0, 0}) {
		t.Fatalf("muted uplink = (%v, %v)", upMuted, ok)
	}
	half := bytes.Repeat([]byte{5}, 320)
	if frames := s.PushMic(half); len(frames) != 0 {
		t.Fatalf("expected 0 frames after 320B, got %d", len(frames))
	}
	frames := s.PushMic(half)
	if len(frames) != 1 || len(frames[0]) != 641 || !bytes.Equal(frames[0], make([]byte, 641)) {
		t.Fatalf("expected 1 silent 641B frame, got %d", len(frames))
	}
}

func TestClosingEndsSessionAndInvitesResume(t *testing.T) {
	s := liveSession(t, sampleSetup(t), `{}`)
	out := feedJSON(t, s, `{"action":"session.closing","data":{"code":4000,"reason":"drain","reconnect":true}}`)
	if len(out) != 1 || out[0].Kind != EffectClosing || out[0].Reconnect == nil || !*out[0].Reconnect || out[0].CodeOpt == nil || *out[0].CodeOpt != "4000" {
		t.Fatalf("unexpected Closing effect: %+v", out)
	}
	if s.IsLive() {
		t.Fatal("expected session no longer live after closing")
	}
	again, first, err := NewSession(s.Resume())
	if err != nil {
		t.Fatalf("resume NewSession: %v", err)
	}
	if !strings.Contains(first.ToJSON(), `"session_id":"s1"`) {
		t.Fatalf("expected session_id s1 in attach frame: %s", first.ToJSON())
	}
	feedJSON(t, again, `{"action":"session_attached","data":{"session_id":"s1"}}`)
	if !again.Resumed() {
		t.Fatal("expected again.Resumed() == true")
	}
}

func TestClientDelegationRoutesOnSingleSessionAndVideoStateGuard(t *testing.T) {
	setup := CallSetup(LiveModelLive).WithClientDelegation()
	s, first, err := NewSession(setup)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	if !strings.Contains(first.ToJSON(), `"delegation":{"type":"client"}`) {
		t.Fatalf("expected client delegation in attach: %s", first.ToJSON())
	}
	attachedEffects := feedJSON(t, s, `{"action":"session_attached","data":{"session_id":"s-del","memory_scope":"session","delegation":"client"}}`)
	foundAttached := false
	for _, eff := range attachedEffects {
		if eff.Kind == EffectDelegationEvent && eff.DelegationEvent != nil &&
			eff.DelegationEvent.Kind == InboundSessionAttached && eff.DelegationEvent.SessionID == "s-del" {
			foundAttached = true
		}
	}
	if !foundAttached {
		t.Fatal("expected EffectDelegationEvent(SessionAttached)")
	}
	feedJSON(t, s, `{"action":"session.updated","data":{"error":""}}`)
	feedJSON(t, s, `{"action":"media.configured","data":{}}`)
	if !s.IsLive() {
		t.Fatal("expected live")
	}

	created := feedJSON(t, s, `{"action":"session.delegation.created","data":{"delegation":{"id":"d-1","target":"client"},"objective":"inspect repo status","purpose":"task","context":[{"role":"user","content":"check repo"}]}}`)
	if len(created) != 1 || created[0].Kind != EffectDelegationEvent || created[0].DelegationEvent.Created.DelegationID != "d-1" {
		t.Fatalf("unexpected created effect: %+v", created)
	}

	thinking, err := s.SendDelegationFrame(NewThinkingAppendFrame("ev-t1", "d-1", "running git status", AppendStatusInProgress))
	if err != nil {
		t.Fatalf("SendDelegationFrame: %v", err)
	}
	if thinking.Action() != "session.thinking.append" || !strings.Contains(thinking.ToJSON(), `"delegation_id":"d-1"`) {
		t.Fatalf("unexpected thinking frame: %s", thinking.ToJSON())
	}

	acked := feedJSON(t, s, `{"action":"session.thinking.appended","data":{"client_event_id":"ev-t1","delegation_id":"d-1"}}`)
	if len(acked) != 1 || acked[0].Kind != EffectDelegationEvent || acked[0].DelegationEvent.ClientEventID == nil || *acked[0].DelegationEvent.ClientEventID != "ev-t1" {
		t.Fatalf("unexpected acked effect: %+v", acked)
	}

	cancelled := feedJSON(t, s, `{"action":"session.delegation.cancelled","data":{"delegation_id":"d-1","reason":"user_cancelled"}}`)
	if len(cancelled) != 1 || cancelled[0].Kind != EffectDelegationEvent || cancelled[0].DelegationEvent.DelegationID != "d-1" {
		t.Fatalf("unexpected cancelled effect: %+v", cancelled)
	}

	// Video state guardrails.
	sNoVid := liveSession(t, sampleSetup(t), `{}`)
	if sNoVid.VideoStreamNegotiated() {
		t.Fatal("expected video not negotiated")
	}
	if _, err := sNoVid.SetVideoState(VideoSourceCamera, true); err == nil {
		t.Fatal("expected Refused when enabling video without negotiation")
	}
	if _, err := sNoVid.SetVideoStreamFocus(VideoSourceScreen); err == nil {
		t.Fatal("expected Refused when focusing video without negotiation")
	}
	offFrame, err := sNoVid.SetVideoState(VideoSourceCamera, false)
	if err != nil {
		t.Fatalf("disabling video should always succeed: %v", err)
	}
	assertJSONEqual(t, offFrame.ToJSON(), `{"action":"video.state","source":"camera","enabled":false}`)

	w, h, fps := uint32(1280), uint32(720), uint32(1)
	sVid := liveSession(t, sampleSetup(t).WithVideoStream(VideoStreamConfig{
		Codec: VideoCodecH264, Width: &w, Height: &h, FPS: &fps,
	}), `{"video_stream":{"codec":"h264","fps":1,"width":1280,"height":720}}`)
	if !sVid.VideoStreamNegotiated() {
		t.Fatal("expected video negotiated")
	}
	onFrame, err := sVid.SetVideoState(VideoSourceScreen, true)
	if err != nil {
		t.Fatalf("SetVideoState(screen, true): %v", err)
	}
	assertJSONEqual(t, onFrame.ToJSON(), `{"action":"video.state","source":"screen","enabled":true}`)
	focusFrame, err := sVid.SetVideoStreamFocus(VideoSourceScreen)
	if err != nil {
		t.Fatalf("SetVideoStreamFocus(screen): %v", err)
	}
	assertJSONEqual(t, focusFrame.ToJSON(), `{"action":"video.stream_focus","source":"screen"}`)
}

func TestResumePolicyAndSilenceGuard(t *testing.T) {
	policy := NewResumePolicy()

	// 1008 refused is never auto-resumed, even if previously live or reconnect requested.
	if ok, _ := policy.ShouldAutoResume(true, WSCloseCodeRefused, true); ok {
		t.Fatal("must never auto-resume on WS close code 1008")
	}
	// Pre-live drop without server reconnect is not auto-resumed.
	if ok, _ := policy.ShouldAutoResume(false, 1006, false); ok {
		t.Fatal("must not auto-resume pre-live drop")
	}
	// Up to 3 bounded auto-resume attempts with growing backoff.
	for i, wantBackoff := range AutoResumeBackoffs {
		ok, backoff := policy.ShouldAutoResume(true, 1013, false)
		if !ok || backoff != wantBackoff {
			t.Fatalf("attempt %d: got (%v, %v), want (true, %v)", i+1, ok, backoff, wantBackoff)
		}
	}
	// 4th attempt refused.
	if ok, _ := policy.ShouldAutoResume(true, 1013, true); ok {
		t.Fatal("expected 4th auto-resume attempt refused")
	}
	policy.Reset()
	if policy.Attempts() != 0 {
		t.Fatalf("expected Attempts()==0 after Reset")
	}

	// 5-minute silence guard.
	guard := NewSilenceGuard(0) // defaults to SilenceGuardTimeout (5 min)
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	if guard.Check(t0, false, false, false) {
		t.Fatal("should not hang up at t0")
	}
	if guard.Check(t0.Add(4*time.Minute+59*time.Second), false, false, false) {
		t.Fatal("should not hang up before 5 minutes")
	}
	if !guard.Check(t0.Add(5*time.Minute), false, false, false) {
		t.Fatal("expected hangup at 5 minutes of silence")
	}
	// Active delegation resets silence guard.
	if guard.Check(t0.Add(6*time.Minute), false, false, true) {
		t.Fatal("active delegation must reset silence guard")
	}
	if guard.Check(t0.Add(10*time.Minute), false, false, false) {
		t.Fatal("should not hang up 4 minutes after delegation activity")
	}
	if !guard.Check(t0.Add(11*time.Minute), false, false, false) {
		t.Fatal("expected hangup 5 minutes after delegation cleared")
	}

	// Tick-based silence guard (15,000 ticks of 20ms = 5 min).
	tickGuard := NewSilenceGuard(SilenceGuardTimeout)
	for i := uint64(0); i < SilenceGuardTicks-1; i++ {
		if tickGuard.Tick(false, false, false) {
			t.Fatalf("hung up early at tick %d", i+1)
		}
	}
	if !tickGuard.Tick(false, false, false) {
		t.Fatal("expected hangup on 15000th silent tick")
	}
}

// Port of crates/media/tests/moss.rs: real loopback WebSocket call setup, playback, and receipts.
func TestCallOverLoopbackSocketSetsUpPlaysAndReportsReceipts(t *testing.T) {
	actionsCh := make(chan []string, 1)
	srv := NewFakeMossServer(func(r *http.Request, conn *websocket.Conn) {
		ctx := r.Context()
		if got := r.Header.Get("Authorization"); got != "Bearer sk-test" {
			t.Errorf("unexpected auth header: %q", got)
			return
		}
		nextAction := func() string {
			for {
				typ, data, err := conn.Read(ctx)
				if err != nil {
					t.Errorf("server read: %v", err)
					return ""
				}
				if typ == websocket.MessageText {
					return actionOf(string(data))
				}
			}
		}

		var actions []string
		actions = append(actions, nextAction())
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"action":"session_attached","data":{"session_id":"s1","memory_scope":"session","delegation":"none"}}`))
		actions = append(actions, nextAction())
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"action":"session.updated","data":{"error":""}}`))
		actions = append(actions, nextAction())
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":16000}}}`))
		actions = append(actions, nextAction())
		actions = append(actions, nextAction())
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"action":"response.audio.context","data":{"run_id":"r","turn_id":"t","chunk_id":"c"}}`))
		_ = conn.Write(ctx, websocket.MessageBinary, make([]byte, 640))
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"action":"response.audio.done","data":{"run_id":"r","turn_id":"t"}}`))
		actions = append(actions, nextAction())
		actions = append(actions, nextAction())
		_ = conn.Close(websocket.StatusCode(1013), "Session limit")
		actionsCh <- actions
	})
	defer srv.Close()

	session, first, err := NewSession(CallSetup(LiveModelLive))
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	writer, reader, err := Connect(ctx, srv.WSURL(), "sk-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer writer.Close()

	if err := writer.Send(ctx, first); err != nil {
		t.Fatalf("Send first: %v", err)
	}

	var played time.Duration
	var closed Closed
	for {
		inc, err := reader.Recv(ctx)
		if err != nil {
			t.Fatalf("Recv: %v", err)
		}
		var effects []Effect
		switch inc.Kind {
		case IncomingText:
			effects, err = session.OnText(inc.Text)
		case IncomingAudio:
			effects, err = session.OnBinary(inc.Audio)
		case IncomingClosed:
			closed = inc.Closed
			goto done
		}
		if err != nil {
			t.Fatalf("session step: %v", err)
		}
		for _, eff := range effects {
			switch eff.Kind {
			case EffectSend:
				if err := writer.Send(ctx, eff.Frame); err != nil {
					t.Fatalf("Send effect: %v", err)
				}
			case EffectPlay:
				played += eff.Length
				for _, receipt := range session.OnPlayed(played) {
					if err := writer.Send(ctx, receipt); err != nil {
						t.Fatalf("Send receipt: %v", err)
					}
				}
			}
		}
	}
done:
	if played != 20*time.Millisecond {
		t.Fatalf("played = %v, want 20ms", played)
	}
	if closed.Kind != ClosedRetryLater || closed.Reason != "Session limit" {
		t.Fatalf("unexpected closed: %+v", closed)
	}
	actions := <-actionsCh
	want := []string{
		"attach_session",
		"session.update",
		"media.configure",
		"media.mode",
		"mic_state",
		"playback.chunk.completed",
		"playback.completed",
	}
	if len(actions) != len(want) {
		t.Fatalf("actions = %v, want %v", actions, want)
	}
	for i := range want {
		if actions[i] != want[i] {
			t.Fatalf("action[%d] = %q, want %q", i, actions[i], want[i])
		}
	}
}

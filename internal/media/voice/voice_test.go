package voice

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/media/moss"
	"vibevalley.dev/vibevalley/kit/voiceio"
)

// ── Speech streaming tests ───────────────────────────────────────────────────

type speechOutputProbe struct {
	mu    sync.Mutex
	q     float64
	bytes int
	drain atomic.Bool
	full  chan struct{}
}

func (p *speechOutputProbe) format(_, _ uint32) error { return nil }

func (p *speechOutputProbe) queuedSeconds() (float64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	cur := p.q
	if cur >= 4.99 && p.full != nil {
		select {
		case p.full <- struct{}{}:
		default:
		}
	}
	if p.drain.Load() || (p.full == nil && cur >= 4.99) {
		p.q -= 1.0
		if p.q < 0 {
			p.q = 0
		}
	}
	return cur, nil
}

func (p *speechOutputProbe) appendBytes(pcm []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	add := float64(len(pcm)) / 16000.0
	if p.q+add > 5.000001 {
		return errors.New("exceeded 5s playback window")
	}
	p.q += add
	p.bytes += len(pcm)
	return nil
}

func TestSpeechTenSecondBurstWaitsForCapacityAndDrains(t *testing.T) {
	events := make(chan media.SpeechStreamEventPayload, 16)
	var gone atomic.Bool
	claim := &media.SpeechClaim{
		Events: events,
		Gone:   func() { gone.Store(true) },
	}
	events <- media.SpeechStreamEventPayload{Type: "format", SampleRate: 8000, Channels: 1, BitDepth: 16}
	events <- media.SpeechStreamEventPayload{Type: "audio", Sequence: 0, Audio: base64.StdEncoding.EncodeToString(make([]byte, 160000))}
	events <- media.SpeechStreamEventPayload{Type: "done"}

	probe := &speechOutputProbe{}
	var drained atomic.Int32
	if err := playSpeechStream(context.Background(), claim, probe, func() {
		probe.drain.Store(true)
		drained.Add(1)
	}); err != nil {
		t.Fatalf("playSpeechStream: %v", err)
	}
	if probe.bytes != 160000 {
		t.Fatalf("bytes = %d, want 160000", probe.bytes)
	}
	if drained.Load() != 1 {
		t.Fatalf("drained = %d, want 1", drained.Load())
	}
	if !gone.Load() {
		t.Fatalf("expected claim.Gone to be called")
	}
}

func TestSpeechStopInterruptsFullPlaybackWindow(t *testing.T) {
	events := make(chan media.SpeechStreamEventPayload, 16)
	var gone atomic.Bool
	claim := &media.SpeechClaim{
		Events: events,
		Gone:   func() { gone.Store(true) },
	}
	events <- media.SpeechStreamEventPayload{Type: "format", SampleRate: 8000, Channels: 1, BitDepth: 16}
	events <- media.SpeechStreamEventPayload{Type: "audio", Sequence: 0, Audio: "AAAAAA=="}

	ctx, cancel := context.WithCancel(context.Background())
	full := make(chan struct{}, 1)
	probe := &speechOutputProbe{q: 5.0, full: full}

	done := make(chan error, 1)
	go func() {
		done <- playSpeechStream(ctx, claim, probe, func() {})
	}()

	select {
	case <-full:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for full queue probe")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("playSpeechStream returned %v, want nil on cancel", err)
	}
	if probe.bytes != 0 || !gone.Load() {
		t.Fatalf("bytes=%d gone=%v, want 0 and true", probe.bytes, gone.Load())
	}
}

// ── ASR tests ────────────────────────────────────────────────────────────────

func makeSpeechPCM(sample int16, ms int) []byte {
	samples := 16 * ms
	out := make([]byte, samples*2)
	for i := range samples {
		binary.LittleEndian.PutUint16(out[i*2:i*2+2], uint16(sample))
	}
	return out
}

func TestASRSegmenterAggregatorAndSpacing(t *testing.T) {
	if got := AppendSegment("hello", "world"); got != "hello world" {
		t.Fatalf("ASCII spacing = %q, want 'hello world'", got)
	}
	if got := AppendSegment("你好", "世界"); got != "你好世界" {
		t.Fatalf("CJK spacing = %q, want '你好世界'", got)
	}

	var seg ChunkSegmenter
	loud := makeSpeechPCM(1500, 100) // speech RMS well above 0.15
	silent := makeSpeechPCM(0, 100)
	var chunk []byte
	for i := range 12 {
		if c := seg.Push(loud, PCM16RMSLevel(loud), 100); c != nil {
			t.Fatalf("cut too early at %d", i)
		}
	}
	for range 5 {
		if c := seg.Push(silent, 0, 100); c != nil {
			chunk = c
			break
		}
	}
	if len(chunk) < asrMinPauseCutBytes {
		t.Fatalf("expected VAD pause cut chunk >= %d bytes, got %d", asrMinPauseCutBytes, len(chunk))
	}

	// Out-of-order ChunkAggregator assembly.
	agg := NewChunkAggregator()
	committed, partial := agg.Record(1, "world", nil)
	if committed != "" || partial != "world" {
		t.Fatalf("seq 1 early = (%q, %q)", committed, partial)
	}
	committed, partial = agg.Record(0, "hello", nil)
	if committed != "hello world" || partial != "" {
		t.Fatalf("seq 0 arrived = (%q, %q)", committed, partial)
	}
	finalText, err := agg.Finish()
	if err != nil || finalText != "hello world" {
		t.Fatalf("Finish = (%q, %v)", finalText, err)
	}
}

type fakeCapture struct {
	mu      sync.Mutex
	frames  [][]byte
	stopped atomic.Bool
}

func (f *fakeCapture) Start() error { return nil }
func (f *fakeCapture) Microphone() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.frames) == 0 {
		return nil, nil
	}
	front := f.frames[0]
	f.frames = f.frames[1:]
	return front, nil
}
func (f *fakeCapture) Stop() { f.stopped.Store(true) }

type fakeASRBackend struct {
	calls atomic.Int32
}

func (b *fakeASRBackend) TranscribeWAV(_ context.Context, _ []byte) (string, error) {
	n := b.calls.Add(1)
	if n == 1 {
		return "", errors.New("transient error")
	}
	return "hello vibe", nil
}

func (b *fakeASRBackend) PolishTranscript(_ context.Context, raw string) (string, error) {
	return raw + "!", nil
}

type recordASRHooks struct {
	mu        sync.Mutex
	phases    []ASRPhase
	committed string
	raw       string
	polished  string
}

func (h *recordASRHooks) OnPhase(p ASRPhase) {
	h.mu.Lock()
	h.phases = append(h.phases, p)
	h.mu.Unlock()
}
func (h *recordASRHooks) OnMicLevel(float64) {}
func (h *recordASRHooks) OnTranscript(c, _ string) {
	h.mu.Lock()
	h.committed = c
	h.mu.Unlock()
}
func (h *recordASRHooks) OnPolished(raw, pol string) {
	h.mu.Lock()
	h.raw = raw
	h.polished = pol
	h.mu.Unlock()
}

func TestChunkedASRRetriesAndPolishes(t *testing.T) {
	stopCtx, cancelStop := context.WithCancel(context.Background())
	abortCtx := t.Context()

	capAudio := &fakeCapture{
		frames: [][]byte{makeSpeechPCM(2000, 300)},
	}
	backend := &fakeASRBackend{}
	hooks := &recordASRHooks{}

	stopTimer := time.AfterFunc(40*time.Millisecond, cancelStop)
	defer stopTimer.Stop()

	err := runChunkedASR(stopCtx, abortCtx, capAudio, backend, chunkRunOptions{
		tickInterval: 5 * time.Millisecond,
		retryBaseMs:  5,
	}, hooks)
	if err != nil {
		t.Fatalf("runChunkedASR: %v", err)
	}
	if !capAudio.stopped.Load() {
		t.Fatalf("expected capture audio stopped")
	}
	if hooks.raw != "hello vibe" || hooks.polished != "hello vibe!" {
		t.Fatalf("got raw=%q polished=%q", hooks.raw, hooks.polished)
	}
}

// ── Live voice call & MOSS session integration tests ─────────────────────────

type fakeLiveSink struct {
	mu     sync.Mutex
	events []string
	binary [][]byte
	closed atomic.Bool
	notify chan struct{}
}

func (s *fakeLiveSink) SendEvent(_ context.Context, frame moss.LiveFrame) error {
	s.mu.Lock()
	s.events = append(s.events, frame.ToJSON())
	ch := s.notify
	s.mu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	return nil
}

func (s *fakeLiveSink) SendBinary(_ context.Context, payload []byte) error {
	s.mu.Lock()
	s.binary = append(s.binary, append([]byte(nil), payload...))
	s.mu.Unlock()
	return nil
}

func (s *fakeLiveSink) Close() { s.closed.Store(true) }

func (s *fakeLiveSink) waitForAction(t *testing.T, action string) map[string]any {
	t.Helper()
	s.mu.Lock()
	if s.notify == nil {
		s.notify = make(chan struct{}, 16)
	}
	ch := s.notify
	s.mu.Unlock()

	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		s.mu.Lock()
		for _, raw := range s.events {
			var m map[string]any
			if json.Unmarshal([]byte(raw), &m) == nil && m["action"] == action {
				s.mu.Unlock()
				return m
			}
		}
		s.mu.Unlock()
		select {
		case <-ch:
		case <-ticker.C:
		case <-timer.C:
			t.Fatalf("timed out waiting for outbound action %q", action)
			return nil
		}
	}
}

type fakeLiveSource struct {
	ch chan moss.Incoming
}

func (s *fakeLiveSource) Recv(ctx context.Context) (moss.Incoming, error) {
	select {
	case <-ctx.Done():
		return moss.Incoming{}, ctx.Err()
	case msg, ok := <-s.ch:
		if !ok {
			return moss.Incoming{Kind: moss.IncomingClosed, Closed: moss.Closed{Kind: moss.ClosedDropped}}, nil
		}
		return msg, nil
	}
}

type fakeCallAudio struct {
	mu         sync.Mutex
	started    bool
	rate       uint32
	completed  atomic.Uint64
	appended   [][]byte
	appendedCh chan struct{}
	cutCount   atomic.Int32
	stopped    atomic.Bool
}

func (a *fakeCallAudio) Start(rate uint32) error {
	a.mu.Lock()
	a.started = true
	a.rate = rate
	a.mu.Unlock()
	return nil
}
func (a *fakeCallAudio) Microphone() ([]byte, error) { return nil, nil }
func (a *fakeCallAudio) Append(pcm []byte) error {
	a.mu.Lock()
	a.appended = append(a.appended, append([]byte(nil), pcm...))
	a.mu.Unlock()
	if a.appendedCh != nil {
		select {
		case a.appendedCh <- struct{}{}:
		default:
		}
	}
	return nil
}
func (a *fakeCallAudio) Completed() uint64 { return a.completed.Load() }
func (a *fakeCallAudio) Cut(rate uint32) error {
	a.cutCount.Add(1)
	a.completed.Store(0)
	return nil
}
func (a *fakeCallAudio) Stop() { a.stopped.Store(true) }

type noopCallHooks struct {
	readyCh chan struct{}
	tools   []moss.ToolCall
	mu      sync.Mutex
}

func (h *noopCallHooks) OnInputTranscript(string, *string, bool) error { return nil }
func (h *noopCallHooks) OnOutputTranscript(string, bool) error         { return nil }
func (h *noopCallHooks) OnUserTyped(string)                            {}
func (h *noopCallHooks) OnToolCall(c moss.ToolCall) {
	h.mu.Lock()
	h.tools = append(h.tools, c)
	h.mu.Unlock()
}
func (h *noopCallHooks) OnToolCancelled(string)                  {}
func (h *noopCallHooks) OnToolResult(string, string, bool)       {}
func (h *noopCallHooks) OnDelegationEvent(moss.InboundEvent)     {}
func (h *noopCallHooks) OnDelegationOutbound(moss.OutboundFrame) {}
func (h *noopCallHooks) OnTurnPhase(LiveVoiceTurnPhase)          {}
func (h *noopCallHooks) OnMicSilentWarning(bool)                 {}
func (h *noopCallHooks) Muted() bool                             { return false }
func (h *noopCallHooks) OnReady() {
	select {
	case h.readyCh <- struct{}{}:
	default:
	}
}
func (h *noopCallHooks) OnMicLevel(float64) {}

func TestLiveCallInterruptReportsPlayedAudioMsAndIgnores1008Reconnect(t *testing.T) {
	setup := moss.CallSetup(moss.LiveModelLive).WithVoice("test-voice")
	sink := &fakeLiveSink{}
	src := &fakeLiveSource{ch: make(chan moss.Incoming, 32)}
	audio := &fakeCallAudio{appendedCh: make(chan struct{}, 8)}
	hooks := &noopCallHooks{readyCh: make(chan struct{}, 1)}
	handler := NewCallMossHandler(audio, hooks, nil, false)

	ctx := t.Context()

	type res struct {
		end SessionEnd
		err error
	}
	done := make(chan res, 1)
	go func() {
		end, err := RunMossSession(ctx, sink, src, setup, nil, handler)
		done <- res{end: end, err: err}
	}()

	// Complete MOSS handshake: session_attached -> voice_changed -> session.updated -> media.configured.
	src.ch <- moss.Incoming{Kind: moss.IncomingText, Text: `{"action":"session_attached","data":{"session_id":"sess-1","memory_scope":"session","delegation":"none"}}`}
	src.ch <- moss.Incoming{Kind: moss.IncomingText, Text: `{"action":"voice_changed","data":{"name":"test-voice"}}`}
	src.ch <- moss.Incoming{Kind: moss.IncomingText, Text: `{"action":"session.updated","data":{"error":""}}`}
	src.ch <- moss.Incoming{Kind: moss.IncomingText, Text: `{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":48000},"playback":"client"}}`}

	select {
	case <-hooks.readyCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for call ready")
	}

	// Send 200ms of 48kHz mono PCM (19200 bytes) for run r1; wait until audio is queued, then simulate 100ms (4800 frames) rendered.
	src.ch <- moss.Incoming{Kind: moss.IncomingText, Text: `{"action":"response.audio.context","data":{"chunk_id":"c1","run_id":"r1","turn_id":"t"}}`}
	src.ch <- moss.Incoming{Kind: moss.IncomingAudio, Audio: make([]byte, 19_200)}
	for range 2 {
		select {
		case <-audio.appendedCh:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for sliced audio appends")
		}
	}
	audio.completed.Store(4800)
	src.ch <- moss.Incoming{Kind: moss.IncomingText, Text: `{"action":"response.interrupted","data":{"run_id":"r1","turn_id":"t"}}`}

	stopped := sink.waitForAction(t, "playback.stopped")
	if got := int(stopped["played_audio_ms"].(float64)); got != 100 {
		t.Fatalf("played_audio_ms = %d, want 100", got)
	}
	if stopped["run_id"] != "r1" {
		t.Fatalf("run_id = %v, want r1", stopped["run_id"])
	}

	// Verify 100ms interrupt slicing split 19200 bytes into two 9600-byte appends.
	audio.mu.Lock()
	if len(audio.appended) != 2 || len(audio.appended[0]) != 9600 || len(audio.appended[1]) != 9600 {
		t.Fatalf("expected two 9600-byte (100ms) slices, got %d chunks", len(audio.appended))
	}
	audio.mu.Unlock()

	// Closing with 1008 policy rejection MUST NOT trigger SessionEndReconnect.
	src.ch <- moss.Incoming{
		Kind:   moss.IncomingClosed,
		Closed: moss.Closed{Kind: moss.ClosedRefused, Code: 1008, Reason: "policy"},
	}

	r := <-done
	if r.end.Kind == SessionEndReconnect {
		t.Fatalf("WS close 1008 must NOT trigger auto-reconnect")
	}
	if r.err == nil || !strings.Contains(r.err.Error(), "policy") {
		t.Fatalf("expected policy refusal error, got %v", r.err)
	}
}

func TestLiveCallAutoResumeOnDropAndTrajectoryMerge(t *testing.T) {
	setup := moss.CallSetup(moss.LiveModelLive).WithVoice("test-voice")
	sink := &fakeLiveSink{}
	src := &fakeLiveSource{ch: make(chan moss.Incoming, 16)}
	audio := &fakeCallAudio{appendedCh: make(chan struct{}, 8)}
	hooks := &noopCallHooks{readyCh: make(chan struct{}, 1)}
	handler := NewCallMossHandler(audio, hooks, nil, false)

	done := make(chan SessionEnd, 1)
	go func() {
		end, _ := RunMossSession(context.Background(), sink, src, setup, nil, handler)
		done <- end
	}()

	src.ch <- moss.Incoming{Kind: moss.IncomingText, Text: `{"action":"session_attached","data":{"session_id":"sess-2","memory_scope":"session","delegation":"none"}}`}
	src.ch <- moss.Incoming{Kind: moss.IncomingText, Text: `{"action":"voice_changed","data":{"name":"test-voice"}}`}
	src.ch <- moss.Incoming{Kind: moss.IncomingText, Text: `{"action":"session.updated","data":{"error":""}}`}
	src.ch <- moss.Incoming{Kind: moss.IncomingText, Text: `{"action":"media.configured","data":{"output_audio":{"format":"pcm16","sample_rate":24000},"playback":"client"}}`}
	select {
	case <-hooks.readyCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for call ready")
	}

	// Simulate unexpected network drop -> must return SessionEndReconnect with ResumeSetup.
	src.ch <- moss.Incoming{Kind: moss.IncomingClosed, Closed: moss.Closed{Kind: moss.ClosedDropped}}

	end := <-done
	if end.Kind != SessionEndReconnect || end.ResumeSetup == nil {
		t.Fatalf("expected SessionEndReconnect with ResumeSetup, got %+v", end)
	}

	// Verify VoiceTrajectoryLog merges consecutive VAD-split user segments and bridges EngineAudioHost.
	var log VoiceTrajectoryLog
	ev1, _ := log.UpsertUser("open", true)
	ev2, _ := log.UpsertUser("the board", true)
	if len(ev1) != 1 || len(ev2) != 1 || ev2[0].Text != "open the board" {
		t.Fatalf("expected merged user turn, got %+v", ev2)
	}

	// Verify EngineAudioHost wiring over kit/voiceio.Engine.
	engHost := NewEngineAudioHost(voiceio.NewEngine(voiceio.NewLoopbackBackend()))
	InstallAudioHost(engHost)
	got, err := InstalledAudioHost()
	if err != nil || got == nil {
		t.Fatalf("InstalledAudioHost failed: %v", err)
	}
}

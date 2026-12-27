package dictation

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"vibevalley.dev/vibevalley/pkg/voiceio"
)

func makeLoudPCM(ms int, amplitude int16) []byte {
	samples := (int(defaultSampleRate) * ms) / 1000
	buf := make([]byte, samples*2)
	for i := range samples {
		v := amplitude
		if i%2 == 1 {
			v = -amplitude
		}
		binary.LittleEndian.PutUint16(buf[i*2:i*2+2], uint16(v))
	}
	return buf
}

func makeSilentPCM(ms int) []byte {
	return make([]byte, (int(defaultSampleRate)*ms/1000)*2)
}

func TestAppendSegmentCJKAndASCIISpacing(t *testing.T) {
	if got := AppendSegment("hello", "world"); got != "hello world" {
		t.Fatalf("expected ASCII space, got %q", got)
	}
	if got := AppendSegment("你好", "世界"); got != "你好世界" {
		t.Fatalf("expected no CJK space, got %q", got)
	}
	if got := AppendSegment("修复", "bug"); got != "修复bug" {
		t.Fatalf("expected CJK+ASCII no forced space, got %q", got)
	}
	if got := AppendSegment("v2", "release"); got != "v2 release" {
		t.Fatalf("expected alnum space, got %q", got)
	}
}

type fakeBatchTranscriber struct {
	mu      sync.Mutex
	calls   int
	handler func(call int, wav []byte, lang string) (string, error)
}

func (f *fakeBatchTranscriber) Name() string { return "fake-batch" }
func (f *fakeBatchTranscriber) TranscribeWAV(_ context.Context, wav []byte, lang string) (string, error) {
	f.mu.Lock()
	f.calls++
	idx := f.calls
	fn := f.handler
	f.mu.Unlock()
	return fn(idx, wav, lang)
}

func TestChunkedEngineOutOfOrderAssemblyAndRetry(t *testing.T) {
	lb := voiceio.NewLoopbackBackend()
	eng := voiceio.NewEngine(lb)
	ctrl := NewController(VoiceIOHost(eng))

	var firstAttempts atomic.Int32
	trans := &fakeBatchTranscriber{
		handler: func(call int, wav []byte, lang string) (string, error) {
			if len(wav) <= 44 || string(wav[:4]) != "RIFF" {
				return "", NonRetryableError{Err: errors.New("expected valid RIFF WAV")}
			}
			if lang != "zh" {
				return "", NonRetryableError{Err: errors.New("unexpected lang")}
			}
			if call == 1 && firstAttempts.Add(1) == 1 {
				return "", errors.New("transient 503")
			}
			if call <= 2 {
				time.Sleep(40 * time.Millisecond)
				return "hello", nil
			}
			return "world", nil
		},
	}

	chunkEng := NewChunkedEngine(trans, ChunkedOptions{
		Lang:             "zh",
		TickInterval:     5 * time.Millisecond,
		MinPauseCutBytes: pcmBytesPerMs * 200,
		MaxChunkBytes:    pcmBytesPerMs * 600,
		VADPauseMs:       80,
		RetryBase:        10 * time.Millisecond,
		MaxRetries:       2,
	})

	if _, err := ctrl.Start("composer-1", chunkEng); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if !eng.CaptureReserved() {
		t.Fatal("expected capture lease to be reserved while dictating")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && ctrl.Snapshot().Phase != PhaseListening {
		time.Sleep(5 * time.Millisecond)
	}
	if ctrl.Snapshot().Phase != PhaseListening {
		t.Fatalf("expected PhaseListening, got %+v", ctrl.Snapshot())
	}

	// Inject two utterances separated by a VAD pause.
	lb.InjectCapture(makeLoudPCM(240, 12000))
	time.Sleep(25 * time.Millisecond)
	lb.InjectCapture(makeSilentPCM(120))
	time.Sleep(45 * time.Millisecond)
	lb.InjectCapture(makeLoudPCM(240, 12000))
	time.Sleep(35 * time.Millisecond)

	// Graceful stop should flush remaining utterance and finish in order.
	snap := ctrl.Stop("composer-1")
	if snap.Phase != PhaseFinishing && snap.Phase != PhaseIdle {
		t.Fatalf("expected Finishing or Idle after Stop, got %+v", snap)
	}
	waitCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if !ctrl.WaitIdle(waitCtx) {
		t.Fatal("timed out waiting for dictation idle")
	}

	final := ctrl.Snapshot()
	if final.Phase != PhaseIdle || final.Problem != "" {
		t.Fatalf("unexpected final state: %+v", final)
	}
	if final.Text != "hello world" {
		t.Fatalf("expected ordered transcript 'hello world', got %q", final.Text)
	}
	if eng.CaptureReserved() {
		t.Fatal("capture lease leaked after dictation completed")
	}
}

func TestWSStreamEngineEndToEndAndGracefulStop(t *testing.T) {
	var receivedAudio atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-123" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.StatusNormalClosure, "") }()

		writeEvent := func(ev WSServerEvent) {
			b, _ := json.Marshal(ev)
			_ = conn.Write(r.Context(), websocket.MessageText, b)
		}
		writeEvent(WSServerEvent{Kind: "listening"})
		sentPartial := false
		for {
			typ, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			if typ == websocket.MessageBinary {
				receivedAudio.Add(int64(len(data)))
				if !sentPartial {
					sentPartial = true
					writeEvent(WSServerEvent{Kind: "partial", Text: "正在听"})
				}
				continue
			}
			var ctrl WSClientControl
			if json.Unmarshal(data, &ctrl) == nil && ctrl.Type == "stop" {
				writeEvent(WSServerEvent{Kind: "segment", Text: "正在听写完成"})
				return
			}
		}
	}))
	defer srv.Close()

	lb := voiceio.NewLoopbackBackend()
	eng := voiceio.NewEngine(lb)
	ctrl := NewController(VoiceIOHost(eng))

	var mu sync.Mutex
	var seenPartial string
	unsub := ctrl.Subscribe(func(s Snapshot) {
		mu.Lock()
		if s.Partial != "" {
			seenPartial = s.Partial
		}
		mu.Unlock()
	})
	defer unsub()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	headers := http.Header{"Authorization": []string{"Bearer tok-123"}}
	streamEng := NewWSStreamEngine(WSStreamConfig{
		Name:         "test-ws",
		URL:          wsURL,
		Headers:      headers,
		TickInterval: 5 * time.Millisecond,
	})

	if _, err := ctrl.Start("composer-ws", streamEng); err != nil {
		t.Fatalf("Start WS dictation failed: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ctrl.Snapshot().Phase == PhaseListening {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if ctrl.Snapshot().Phase != PhaseListening {
		t.Fatalf("expected PhaseListening, got %+v", ctrl.Snapshot())
	}

	lb.InjectCapture(makeLoudPCM(120, 10000))
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		p := seenPartial
		mu.Unlock()
		if p == "正在听" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	ctrl.Stop("composer-ws")
	waitCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if !ctrl.WaitIdle(waitCtx) {
		t.Fatal("timed out waiting for WS dictation idle")
	}

	final := ctrl.Snapshot()
	if final.Text != "正在听写完成" || final.Problem != "" || receivedAudio.Load() == 0 {
		t.Fatalf("unexpected WS final snapshot=%+v bytes=%d", final, receivedAudio.Load())
	}
}

func TestControllerSelfCapturedEngineAndTwoStageStop(t *testing.T) {
	lb := voiceio.NewLoopbackBackend()
	eng := voiceio.NewEngine(lb)
	ctrl := NewController(VoiceIOHost(eng))

	blockFinish := make(chan struct{})
	selfEng := fakeSelfCapturedEngine{blockFinish: blockFinish}

	if _, err := ctrl.Start("owner-a", selfEng); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	// Duplicate start must be rejected.
	if _, err := ctrl.Start("owner-b", selfEng); !errors.Is(err, ErrAlreadyActive) {
		t.Fatalf("expected ErrAlreadyActive, got %v", err)
	}
	// Wrong owner stop is ignored.
	ctrl.Stop("owner-b")
	if ctrl.Snapshot().Phase == PhaseFinishing {
		t.Fatal("wrong owner should not stop session")
	}
	// First stop enters Finishing; second stop aborts immediately even though blockFinish never closes.
	ctrl.Stop("owner-a")
	if ctrl.Snapshot().Phase != PhaseFinishing {
		t.Fatalf("expected Finishing on first Stop, got %+v", ctrl.Snapshot())
	}
	ctrl.Stop("owner-a")

	waitCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if !ctrl.WaitIdle(waitCtx) {
		t.Fatal("second Stop should abort immediately")
	}
	if eng.CaptureReserved() {
		t.Fatal("capture lease should be released after abort")
	}
}

type fakeSelfCapturedEngine struct {
	blockFinish chan struct{}
}

func (f fakeSelfCapturedEngine) Name() string       { return "native-os" }
func (f fakeSelfCapturedEngine) NeedsCapture() bool { return false }
func (f fakeSelfCapturedEngine) Run(stopCtx, abortCtx context.Context, _ AudioSource, emit func(Event)) error {
	emit(Event{Kind: EventListening})
	<-stopCtx.Done()
	emit(Event{Kind: EventFinishing})
	select {
	case <-f.blockFinish:
		return nil
	case <-abortCtx.Done():
		return context.Canceled
	}
}

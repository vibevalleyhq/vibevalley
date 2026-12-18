package media

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestStreamingSpeechAdmissionFailureAndConcurrentSameIDSlotOwnership(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clock := NewManualClock(1_765_521_000_000)

	streamHold := make(chan struct{})
	httpFetcher := FetchFunc(func(_ context.Context, req HTTPRequest) (*HTTPResponse, error) {
		if strings.HasSuffix(req.URL, "/audio/speech") {
			<-streamHold
			sse := strings.Join([]string{
				`data: {"type":"task.created","task_id":"tsk_stream_1"}`,
				``,
				`data: {"type":"speech.created","format":"pcm","sample_rate":16000,"channels":1,"bit_depth":16}`,
				``,
				`data: {"type":"speech.audio.delta","audio":"AAAAAA=="}`,
				``,
				`data: {"type":"speech.audio.done"}`,
				``,
				``,
			}, "\n")
			return &HTTPResponse{
				Status:  200,
				Headers: [][2]string{{"content-type", "text/event-stream"}},
				Body:    io.NopCloser(strings.NewReader(sse)),
			}, nil
		}
		return nil, fmt.Errorf("unexpected url %s", req.URL)
	})

	host := NewFakeMediaHost(dir, clock, httpFetcher, nil)
	host.BindScene(protocol.ProviderSceneSpeech, "moss", 1, "moss-tts-2.0-flash-preview", "sk-stream")

	engine, err := OpenWithHost(ctx, host, host)
	if err != nil {
		t.Fatalf("OpenWithHost: %v", err)
	}
	defer func() {
		closeOnce := func() {
			select {
			case <-streamHold:
			default:
				close(streamHold)
			}
		}
		closeOnce()
		engine.Close()
	}()

	// Fill all 8 active admission slots with paused authorized understanding rows so Speech admission fails with busy.
	for i := range maxAdmittedJobs {
		id := fmt.Sprintf("cap-fill-%d", i)
		rec := newRecord(
			Ask{Kind: "understanding", Understanding: &protocol.MediaUnderstandingRequest{Id: id, Prompt: "hold"}},
			protocol.MediaSourceUser(),
			"moss",
			1,
			"moss-vl-1.0",
			"fp",
			clock.Now()+int64(i),
		)
		rec.Phase = PhaseAuthorized
		row, err := rec.toRow()
		if err != nil {
			t.Fatalf("toRow: %v", err)
		}
		host.PutRawJobRow(row)
	}

	tr := true
	// 1. Attempt 10 failed streaming speech admissions while capacity is full: 0 stream slots may leak!
	for i := range 10 {
		_, apiErr := engine.Speech(ctx, protocol.MediaSpeechRequest{
			Id:         fmt.Sprintf("stream-fail-%d", i),
			Text:       "should fail admission",
			Voice:      "narrator",
			Format:     protocol.MediaAudioFormatPcm,
			Connection: "moss",
			Revision:   1,
			Streaming:  &tr,
		}, protocol.MediaSourceUser())
		if apiErr == nil || apiErr.BizCode != protocol.BizCodeMediaRefused {
			t.Fatalf("expected busy MediaRefused on attempt %d, got %v", i, apiErr)
		}
	}
	engine.streamsMu.Lock()
	leakedSlots := len(engine.streams)
	engine.streamsMu.Unlock()
	if leakedSlots != 0 {
		t.Fatalf("leaked %d stream slots after failed admissions", leakedSlots)
	}

	// Free capacity slots.
	host.mu.Lock()
	clear(host.jobs)
	host.mu.Unlock()

	// 2. Concurrent same-ID streaming speech race (same params + different params):
	// Only the single admitted winner creates the stream slot; losing callers never clobber it.
	const callers = 8
	var wg sync.WaitGroup
	wg.Add(callers)
	startBarrier := make(chan struct{})
	sameErrs := make([]*protocol.ApiError, callers)
	for i := range callers {
		idx := i
		go func() {
			defer wg.Done()
			<-startBarrier
			text := "concurrent hello"
			if idx%2 == 1 {
				text = fmt.Sprintf("conflicting text %d", idx)
			}
			_, sameErrs[idx] = engine.Speech(ctx, protocol.MediaSpeechRequest{
				Id:         "stream-race-1",
				Text:       text,
				Voice:      "narrator",
				Format:     protocol.MediaAudioFormatPcm,
				Connection: "moss",
				Revision:   1,
				Streaming:  &tr,
			}, protocol.MediaSourceUser())
		}()
	}
	close(startBarrier)
	wg.Wait()

	// Claim the winning stream slot and release streamHold: we must receive the real format -> audio -> done events!
	claim, cerr := engine.Claim("stream-race-1")
	if cerr != nil {
		t.Fatalf("Claim(stream-race-1) failed after concurrent race: %v (errs=%v)", cerr, sameErrs)
	}
	defer claim.Gone()
	close(streamHold)

	var types []protocol.MediaSpeechEventType
	timeout := time.After(3 * time.Second)
collect:
	for {
		select {
		case ev, ok := <-claim.Events:
			if !ok {
				break collect
			}
			types = append(types, ev.Type)
			if ev.Type == protocol.MediaSpeechEventTypeDone || ev.Type == protocol.MediaSpeechEventTypeFailed {
				break collect
			}
		case <-timeout:
			t.Fatalf("timed out waiting for streamed speech events on claimed slot; got %v", types)
		}
	}
	want := []protocol.MediaSpeechEventType{
		protocol.MediaSpeechEventTypeFormat,
		protocol.MediaSpeechEventTypeAudio,
		protocol.MediaSpeechEventTypeDone,
	}
	if len(types) != len(want) || types[0] != want[0] || types[1] != want[1] || types[2] != want[2] {
		t.Fatalf("stream events = %v, want %v", types, want)
	}
}

func TestTransientDownloadSingleRetryAndLateCancelResultDiscarded(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clock := NewManualClock(1_765_522_000_000)
	pngBytes := makeTestPNG(t, 256, 256)

	var postCalls, dlCalls atomic.Int32
	dlHold := make(chan struct{})
	dlEntered := make(chan struct{})
	var enterOnce sync.Once

	httpFetcher := FetchFunc(func(_ context.Context, req HTTPRequest) (*HTTPResponse, error) {
		postCalls.Add(1)
		body := `{"created":1765522000,"data":[{"url":"https://cdn.mosi.cn/transient.png"}],"usage":{"generated_images":1,"output_width":256,"output_height":256}}`
		return &HTTPResponse{
			Status:  200,
			Headers: [][2]string{{"content-type", "application/json"}},
			Body:    io.NopCloser(strings.NewReader(body)),
		}, nil
	})
	dlFetcher := FetchFunc(func(_ context.Context, req HTTPRequest) (*HTTPResponse, error) {
		n := dlCalls.Add(1)
		if strings.Contains(req.URL, "cancel") {
			enterOnce.Do(func() { close(dlEntered) })
			<-dlHold
			return &HTTPResponse{
				Status:  200,
				Headers: [][2]string{{"content-type", "image/png"}},
				Body:    io.NopCloser(bytes.NewReader(pngBytes)),
			}, nil
		}
		// First attempt fails transiently with 503; 1 automatic retry succeeds without re-POSTing!
		if n == 1 {
			return &HTTPResponse{
				Status:  503,
				Headers: [][2]string{{"content-type", "text/plain"}},
				Body:    io.NopCloser(strings.NewReader("transient gateway timeout")),
			}, nil
		}
		return &HTTPResponse{
			Status:  200,
			Headers: [][2]string{{"content-type", "image/png"}},
			Body:    io.NopCloser(bytes.NewReader(pngBytes)),
		}, nil
	})

	host := NewFakeMediaHost(dir, clock, httpFetcher, dlFetcher)
	host.BindScene(protocol.ProviderSceneImage, "moss", 1, "moss-image-base-1.0", "sk-retry")

	engine, err := OpenWithHost(ctx, host, host)
	if err != nil {
		t.Fatalf("OpenWithHost: %v", err)
	}
	defer engine.Close()

	if _, apiErr := engine.Image(ctx, protocol.MediaImageRequest{
		Id:     "img-transient-1",
		Prompt: "recover on single download retry",
		Format: protocol.MediaImageFormatText,
		Width:  256,
		Height: 256,
	}, protocol.MediaSourceUser()); apiErr != nil {
		t.Fatalf("Image: %v", apiErr)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur, _ := engine.Get(ctx, "img-transient-1")
		if cur.Image != nil && cur.Image.Phase == protocol.MediaPhaseReady {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cur, _ := engine.Get(ctx, "img-transient-1")
	if cur.Image == nil || cur.Image.Phase != protocol.MediaPhaseReady {
		t.Fatalf("expected img-transient-1 ready after 1 download retry, got %+v", cur.Image)
	}
	if postCalls.Load() != 1 || dlCalls.Load() != 2 {
		t.Fatalf("expected 1 billing POST and 2 download GETs, got post=%d dl=%d", postCalls.Load(), dlCalls.Load())
	}

	// Late result after Cancel must be discarded and never transition job to Ready or record library item.
	host.httpFetcher = FetchFunc(func(_ context.Context, _ HTTPRequest) (*HTTPResponse, error) {
		body := `{"created":1765522000,"data":[{"url":"https://cdn.mosi.cn/cancel.png"}],"usage":{"generated_images":1,"output_width":256,"output_height":256}}`
		return &HTTPResponse{
			Status:  200,
			Headers: [][2]string{{"content-type", "application/json"}},
			Body:    io.NopCloser(strings.NewReader(body)),
		}, nil
	})
	engine2, err := OpenWithHost(ctx, host, host)
	if err != nil {
		t.Fatalf("OpenWithHost 2: %v", err)
	}
	defer engine2.Close()

	if _, apiErr := engine2.Image(ctx, protocol.MediaImageRequest{
		Id:     "img-late-cancel",
		Prompt: "cancel before download finishes",
		Format: protocol.MediaImageFormatText,
		Width:  256,
		Height: 256,
	}, protocol.MediaSourceUser()); apiErr != nil {
		t.Fatalf("Image(img-late-cancel): %v", apiErr)
	}
	<-dlEntered
	canceled, apiErr := engine2.Cancel(ctx, "img-late-cancel")
	if apiErr != nil || canceled.Image == nil || canceled.Image.Phase != protocol.MediaPhaseCanceled {
		t.Fatalf("Cancel(img-late-cancel) = %+v, err=%v", canceled, apiErr)
	}
	close(dlHold)
	time.Sleep(30 * time.Millisecond)

	afterLate, _ := engine2.Get(ctx, "img-late-cancel")
	if afterLate.Image == nil || afterLate.Image.Phase != protocol.MediaPhaseCanceled || afterLate.Image.Attachment != nil {
		t.Fatalf("late download result leaked onto canceled job: %+v", afterLate.Image)
	}
}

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

func TestMediaEngineKindIsolationDisjointExecutorsNeverTouchSameJob(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clock := NewManualClock(1_765_520_000_000)
	pngBytes := makeTestPNG(t, 256, 256)
	wavBytes := makeTestWAV(16000, 1, 250)

	var imgCalls, speechCalls atomic.Int32
	httpFetcher := FetchFunc(func(_ context.Context, req HTTPRequest) (*HTTPResponse, error) {
		switch {
		case strings.HasSuffix(req.URL, "/images/generations"):
			imgCalls.Add(1)
			body := `{"created":1765520000,"data":[{"url":"https://cdn.mosi.cn/iso.png"}],"usage":{"generated_images":1,"output_width":256,"output_height":256}}`
			return &HTTPResponse{
				Status:  200,
				Headers: [][2]string{{"content-type", "application/json"}},
				Body:    io.NopCloser(strings.NewReader(body)),
			}, nil
		case strings.HasSuffix(req.URL, "/audio/speech"):
			speechCalls.Add(1)
			body := `{"object":"audio.speech","status":"SUCCESS","id":"sp_task_1","url":"https://cdn.mosi.cn/iso.wav","response_format":"wav","content_type":"audio/wav"}`
			return &HTTPResponse{
				Status:  200,
				Headers: [][2]string{{"content-type", "application/json"}},
				Body:    io.NopCloser(strings.NewReader(body)),
			}, nil
		default:
			return nil, fmt.Errorf("unexpected vendor URL %s", req.URL)
		}
	})
	dlFetcher := FetchFunc(func(_ context.Context, req HTTPRequest) (*HTTPResponse, error) {
		if strings.HasSuffix(req.URL, ".png") {
			return &HTTPResponse{
				Status:  200,
				Headers: [][2]string{{"content-type", "image/png"}},
				Body:    io.NopCloser(bytes.NewReader(pngBytes)),
			}, nil
		}
		return &HTTPResponse{
			Status:  200,
			Headers: [][2]string{
				{"content-type", "audio/wav"},
				{"content-length", fmt.Sprintf("%d", len(wavBytes))},
			},
			Body: io.NopCloser(bytes.NewReader(wavBytes)),
		}, nil
	})

	host := NewFakeMediaHost(dir, clock, httpFetcher, dlFetcher)
	host.BindScene(protocol.ProviderSceneImage, "moss", 1, "moss-image-base-1.0", "sk-iso")
	host.BindScene(protocol.ProviderSceneSpeech, "moss", 1, "moss-tts-1.5-flash", "sk-iso")

	// Seed an unmigrated opaque row for "understanding" (not even Record JSON!) to prove image/speech engines never decode or touch it.
	host.PutRawJobRow(protocol.MediaJobRow{
		Id:        "legacy-und-1",
		Kind:      "understanding",
		Phase:     "queued",
		Data:      `{"kind":"understanding","id":"legacy-und-1","legacyPayload":true}`,
		CreatedAt: clock.Now(),
		UpdatedAt: clock.Now(),
	})

	imgEngine, err := OpenWithHostAndKinds(ctx, host, []string{"image"})
	if err != nil {
		t.Fatalf("OpenWithHostAndKinds([image]): %v", err)
	}
	defer imgEngine.Close()

	speechEngine, err := OpenWithHostAndKinds(ctx, host, []string{"speech"})
	if err != nil {
		t.Fatalf("OpenWithHostAndKinds([speech]): %v", err)
	}
	defer speechEngine.Close()

	// Unmigrated row remains completely untouched in queued phase.
	legacyRow, _ := host.FindMediaJob(ctx, "legacy-und-1")
	if legacyRow == nil || legacyRow.Phase != "queued" {
		t.Fatalf("expected legacy-und-1 untouched, got %+v", legacyRow)
	}

	if _, apiErr := imgEngine.Image(ctx, protocol.MediaImageRequest{
		Id:     "iso-img-1",
		Prompt: "isolated image slice",
		Format: protocol.MediaImageFormatText,
		Width:  256,
		Height: 256,
	}, protocol.MediaSourceUser()); apiErr != nil {
		t.Fatalf("imgEngine.Image: %v", apiErr)
	}
	if _, apiErr := speechEngine.Speech(ctx, protocol.MediaSpeechRequest{
		Id:         "iso-sp-1",
		Text:       "isolated speech slice",
		Voice:      "narrator",
		Format:     protocol.MediaAudioFormatWav,
		Connection: "moss",
		Revision:   1,
	}, protocol.MediaSourceUser()); apiErr != nil {
		t.Fatalf("speechEngine.Speech: %v", apiErr)
	}

	// Cross-kind ID reuse across disjoint engines is rejected with reusedId.
	if _, apiErr := speechEngine.Speech(ctx, protocol.MediaSpeechRequest{
		Id:         "iso-img-1",
		Text:       "collide with image ID",
		Voice:      "narrator",
		Format:     protocol.MediaAudioFormatWav,
		Connection: "moss",
		Revision:   1,
	}, protocol.MediaSourceUser()); apiErr == nil || apiErr.BizCode != protocol.BizCodeMediaRefused {
		t.Fatalf("expected cross-kind ID collision to return BizCodeMediaRefused, got %v", apiErr)
	}

	// Cross-engine Get returns missing so neither engine reads or mutates the other's jobs.
	if _, apiErr := imgEngine.Get(ctx, "iso-sp-1"); apiErr == nil || apiErr.BizCode != protocol.BizCodeMediaNotFound {
		t.Fatalf("expected imgEngine.Get(iso-sp-1) to return MediaNotFound, got %v", apiErr)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		ij, _ := imgEngine.Get(ctx, "iso-img-1")
		sj, _ := speechEngine.Get(ctx, "iso-sp-1")
		if ij.Image != nil && ij.Image.Phase == protocol.MediaPhaseReady &&
			sj.Speech != nil && sj.Speech.Phase == protocol.MediaPhaseReady {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if imgCalls.Load() != 1 || speechCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 image call and 1 speech call, got img=%d speech=%d", imgCalls.Load(), speechCalls.Load())
	}
}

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

	// Fill all 8 active admission slots with paused authorized understanding rows so Speech admission fails with busy.
	for i := range maxAdmittedJobs {
		host.PutRawJobRow(protocol.MediaJobRow{
			Id:        fmt.Sprintf("cap-fill-%d", i),
			Kind:      "other",
			Phase:     "authorized",
			Data:      `{}`,
			CreatedAt: clock.Now() + int64(i),
			UpdatedAt: clock.Now() + int64(i),
		})
	}

	engine, err := OpenWithHostAndKinds(ctx, host, []string{"speech"})
	if err != nil {
		t.Fatalf("OpenWithHostAndKinds: %v", err)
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

	engine, err := OpenWithHost(ctx, host)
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
	engine2, err := OpenWithHost(ctx, host)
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

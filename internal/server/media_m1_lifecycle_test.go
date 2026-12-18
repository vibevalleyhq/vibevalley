package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	domainmedia "vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

func makeServerTestWAV(rate uint32, channels uint16, durationMS int) []byte {
	frames := int(rate) * durationMS / 1000
	dataLen := frames * int(channels) * 2
	hdr := domainmedia.WAVHeaderPCM16(rate, channels, uint32(dataLen))
	out := make([]byte, len(hdr)+dataLen)
	copy(out, hdr)
	return out
}

func multipartUploadPurposeAndSize(t *testing.T, req domainmedia.HTTPRequest) (purpose string, fileBytes int64) {
	t.Helper()
	var ct string
	for _, h := range req.Headers {
		if strings.EqualFold(h[0], "content-type") {
			ct = h[1]
			break
		}
	}
	_, params, err := mime.ParseMediaType(ct)
	if err != nil {
		t.Fatalf("ParseMediaType(%q): %v", ct, err)
	}
	mr := multipart.NewReader(req.Body, params["boundary"])
	for {
		part, perr := mr.NextPart()
		if perr == io.EOF {
			break
		}
		if perr != nil {
			t.Fatalf("multipart NextPart: %v", perr)
		}
		data, _ := io.ReadAll(part)
		switch part.FormName() {
		case "purpose":
			purpose = string(data)
		case "file":
			fileBytes = int64(len(data))
		}
	}
	return purpose, fileBytes
}

func waitJobSettled(t *testing.T, app *App, jobID string, check func(protocol.MediaJob) bool) protocol.MediaJob {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		got := callServerTyped[protocol.MediaJob](t, app, protocol.EndpointMediaJobGet, protocol.MediaJobRequest{Id: jobID})
		if check(got) {
			return got
		}
		time.Sleep(15 * time.Millisecond)
	}
	got := callServerTyped[protocol.MediaJob](t, app, protocol.EndpointMediaJobGet, protocol.MediaJobRequest{Id: jobID})
	t.Fatalf("timed out waiting for media job %s condition, last=%+v", jobID, got)
	return protocol.MediaJob{}
}

// TestM1AllKindsClosedLoopOfflineAndRestartRecovery exercises speech (sync, async resume, PCM stream),
// audio (speakers, voiceDesign, clone, transcription), understanding (direct & orchestrator approval),
// the 8-job atomic admission cap, live /api/v1/slice/ops SSE streaming, and a temporary SQLite DB restart drill.
func TestM1AllKindsClosedLoopOfflineAndRestartRecovery(t *testing.T) {
	t.Parallel()
	wavBytes := makeServerTestWAV(16000, 1, 250)
	pngBytes := makeServerTestPNG(t, 64, 64)

	t.Run("speech_sync_async_resume_and_streaming_pcm_claim", func(t *testing.T) {
		clk := newFixedStepClock(1765600000000, 500)
		var speechPosts atomic.Int32
		var failTaskPoll atomic.Bool
		var deleteCalls atomic.Int32

		httpStub := domainmedia.FetchFunc(func(_ context.Context, req domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			switch {
			case req.Method == http.MethodPost && strings.HasSuffix(req.URL, "/audio/speech"):
				raw, _ := io.ReadAll(req.Body)
				var payload struct {
					Stream bool  `json:"stream"`
					Async  *bool `json:"async"`
				}
				_ = json.Unmarshal(raw, &payload)
				if payload.Stream {
					sse := strings.Join([]string{
						`data: {"type":"speech.created","format":"pcm","sample_rate":16000,"channels":1,"bit_depth":16}`,
						``,
						`data: {"type":"speech.audio.delta","sequence":0,"audio":"AAAAAA=="}`,
						``,
						`data: {"type":"speech.audio.done"}`,
						``,
						``,
					}, "\n")
					return stubHTTPResp(http.StatusOK, "text/event-stream", []byte(sse)), nil
				}
				speechPosts.Add(1)
				if payload.Async != nil && *payload.Async {
					return stubHTTPResp(http.StatusOK, "application/json", []byte(`{"task_id":"task_sp_async_1"}`)), nil
				}
				return stubHTTPResp(http.StatusOK, "application/json", []byte(`{
					"object":"audio.speech",
					"status":"SUCCESS",
					"id":"sp_sync_1",
					"url":"https://cdn.mosi.cn/speech-sync.wav",
					"response_format":"wav",
					"content_type":"audio/wav"
				}`)), nil
			case req.Method == http.MethodGet && strings.HasSuffix(req.URL, "/audio/tasks/task_sp_async_1"):
				if failTaskPoll.Load() {
					return stubHTTPResp(http.StatusBadRequest, "application/json", []byte(`{"error":{"message":"temporary malformed"}}`)), nil
				}
				return stubHTTPResp(http.StatusOK, "application/json", []byte(`{
					"object":"audio.speech",
					"id":"task_sp_async_1",
					"status":"SUCCESS",
					"created_at":100,
					"updated_at":120,
					"url":"https://cdn.mosi.cn/speech-async.wav",
					"response_format":"wav",
					"content_type":"audio/wav"
				}`)), nil
			case req.Method == http.MethodDelete && strings.Contains(req.URL, "/files/"):
				deleteCalls.Add(1)
				return stubHTTPResp(http.StatusNotFound, "application/json", []byte(`{}`)), nil
			default:
				return nil, fmt.Errorf("unexpected MOSS request: %s %s", req.Method, req.URL)
			}
		})
		dlStub := domainmedia.FetchFunc(func(_ context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			return stubHTTPResp(http.StatusOK, "audio/wav", wavBytes), nil
		})

		app := bootMediaEngineTestApp(t, t.TempDir(), clk, httpStub, dlStub)
		t.Cleanup(func() { _ = app.Close(context.Background()) })
		prov := bindOfflineMossProviderScenes(t, app)

		// 1. Synchronous speech -> ready + generated library item + release.
		_ = callServerTyped[protocol.MediaSpeechJob](t, app, protocol.EndpointMediaSpeechCreate, protocol.MediaSpeechRequest{
			Id:         "mjob-sp-sync",
			Text:       "Synchronous speech test",
			Voice:      "narrator",
			Format:     protocol.MediaAudioFormatWav,
			Connection: "moss",
			Revision:   prov.Revision,
		})
		syncDone := waitJobSettled(t, app, "mjob-sp-sync", func(j protocol.MediaJob) bool {
			return j.Speech != nil && j.Speech.Phase == protocol.MediaPhaseReady
		})
		if syncDone.Speech.Attachment == nil || !syncDone.Speech.CanRelease {
			t.Fatalf("expected sync speech attachment and CanRelease=true, got %+v", syncDone.Speech)
		}
		released := callServerTyped[protocol.MediaJob](t, app, protocol.EndpointMediaJobRelease, protocol.MediaJobRequest{Id: "mjob-sp-sync"})
		if released.Speech == nil || released.Speech.CanRelease {
			t.Fatalf("expected CanRelease=false after JobRelease, got %+v", released.Speech)
		}

		// 2. Async speech task -> cancel while polling or resume from canceled/unknown without re-POSTing.
		isAsync := true
		failTaskPoll.Store(true)
		_ = callServerTyped[protocol.MediaSpeechJob](t, app, protocol.EndpointMediaSpeechCreate, protocol.MediaSpeechRequest{
			Id:           "mjob-sp-async",
			Text:         "Async speech test",
			Voice:        "narrator",
			Format:       protocol.MediaAudioFormatWav,
			Connection:   "moss",
			Revision:     prov.Revision,
			Asynchronous: &isAsync,
		})
		_ = waitJobSettled(t, app, "mjob-sp-async", func(j protocol.MediaJob) bool {
			return j.Speech != nil && (j.Speech.Phase == protocol.MediaPhaseFailed || j.Speech.Phase == protocol.MediaPhaseUnknown)
		})
		// Cancel/unknown with saved remoteTask can be resumed once poll succeeds (let's seed unknown to verify SpeechResume).
		postsBeforeResume := speechPosts.Load()
		failTaskPoll.Store(false)
		// Force phase to unknown while preserving remoteTask to test SpeechResume without re-POSTing.
		_, _ = app.router.d.media.MutateMediaJob(context.Background(), "mjob-sp-async", domainmedia.ActivePhaseStrings, 8, func(row protocol.MediaJobRow) (protocol.MediaJobMutateDecision, error) {
			var rec domainmedia.Record
			if err := json.Unmarshal([]byte(row.Data), &rec); err != nil {
				return protocol.MediaJobMutateDecision{}, err
			}
			rec.Phase = domainmedia.PhaseUnknown
			raw, _ := json.Marshal(rec)
			row.Phase = string(rec.Phase)
			row.Data = string(raw)
			return protocol.MediaJobMutateDecision{Updated: &row}, nil
		})
		_ = callServerTyped[protocol.MediaSpeechJob](t, app, protocol.EndpointMediaSpeechResume, protocol.MediaJobRequest{Id: "mjob-sp-async"})
		asyncReady := waitJobSettled(t, app, "mjob-sp-async", func(j protocol.MediaJob) bool {
			return j.Speech != nil && j.Speech.Phase == protocol.MediaPhaseReady
		})
		if asyncReady.Speech.Attachment == nil || speechPosts.Load() != postsBeforeResume {
			t.Fatalf("SpeechResume must complete without re-POSTing: posts=%d->%d job=%+v", postsBeforeResume, speechPosts.Load(), asyncReady.Speech)
		}

		// 3. Streaming PCM speech claimed via SpeechStreams().
		isStream := true
		_ = callServerTyped[protocol.MediaSpeechJob](t, app, protocol.EndpointMediaSpeechCreate, protocol.MediaSpeechRequest{
			Id:         "mjob-sp-stream",
			Text:       "Streaming PCM",
			Voice:      "narrator",
			Format:     protocol.MediaAudioFormatPcm,
			Connection: "moss",
			Revision:   prov.Revision,
			Streaming:  &isStream,
		})
		claim, cerr := app.router.d.media.SpeechStreams().Claim("mjob-sp-stream")
		if cerr != nil {
			t.Fatalf("SpeechStreams().Claim: %v", cerr)
		}
		defer claim.Gone()
		var gotTypes []string
		for ev := range claim.Events {
			gotTypes = append(gotTypes, string(ev.Type))
			if ev.Type == "done" {
				break
			}
		}
		if strings.Join(gotTypes, ",") != "format,audio,done" {
			t.Fatalf("unexpected streamed speech events: %v", gotTypes)
		}
		_ = waitJobSettled(t, app, "mjob-sp-stream", func(j protocol.MediaJob) bool {
			return j.Speech != nil && j.Speech.Phase == protocol.MediaPhaseReady
		})
	})

	t.Run("audio_speakers_voicedesign_clone_transcription_and_understanding_approval", func(t *testing.T) {
		clk := newFixedStepClock(1765600100000, 500)
		var deletedFiles atomic.Int32

		httpStub := domainmedia.FetchFunc(func(_ context.Context, req domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			switch {
			case req.Method == http.MethodPost && strings.HasSuffix(req.URL, "/audio/speech/speakers"):
				return stubHTTPResp(http.StatusOK, "application/json", []byte(`{"task_id":"task_speakers_1"}`)), nil
			case req.Method == http.MethodGet && strings.HasSuffix(req.URL, "/audio/tasks/task_speakers_1"):
				return stubHTTPResp(http.StatusOK, "application/json", []byte(`{
					"object":"audio.speech",
					"id":"task_speakers_1",
					"status":"SUCCESS",
					"created_at":100,
					"updated_at":110,
					"url":"https://cdn.mosi.cn/speakers.wav",
					"response_format":"wav",
					"content_type":"audio/wav"
				}`)), nil
			case req.Method == http.MethodPost && strings.HasSuffix(req.URL, "/audio/voice/generations"):
				return stubHTTPResp(http.StatusOK, "application/json", []byte(`{"task_id":"task_vd_1"}`)), nil
			case req.Method == http.MethodGet && strings.HasSuffix(req.URL, "/audio/tasks/task_vd_1"):
				return stubHTTPResp(http.StatusOK, "application/json", []byte(`{
					"object":"audio.voice_generation",
					"id":"task_vd_1",
					"status":"SUCCESS",
					"created_at":100,
					"updated_at":110,
					"url":"https://cdn.mosi.cn/vd.wav",
					"response_format":"wav",
					"content_type":"audio/wav"
				}`)), nil
			case req.Method == http.MethodPost && strings.HasSuffix(req.URL, "/audio/voices"):
				return stubHTTPResp(http.StatusOK, "application/json", []byte(`{"id":"voice_cloned_1","name":"Narrator Clone","created_at":1700000000}`)), nil
			case req.Method == http.MethodPost && strings.HasSuffix(req.URL, "/files"):
				purpose, sz := multipartUploadPurposeAndSize(t, req)
				return stubHTTPResp(http.StatusOK, "application/json", []byte(fmt.Sprintf(
					`{"id":"file_up_1","object":"file","bytes":%d,"purpose":%q,"status":"processed"}`,
					sz, purpose,
				))), nil
			case req.Method == http.MethodPost && strings.HasSuffix(req.URL, "/audio/transcriptions"):
				return stubHTTPResp(http.StatusOK, "application/json", []byte(`{"task_id":"task_tr_1"}`)), nil
			case req.Method == http.MethodGet && strings.HasSuffix(req.URL, "/audio/tasks/task_tr_1"):
				return stubHTTPResp(http.StatusOK, "application/json", []byte(`{
					"object":"audio.transcription",
					"id":"task_tr_1",
					"status":"SUCCESS",
					"created_at":100,
					"updated_at":120,
					"text":"Cyber Jiangnan server farm",
					"segments":[{"speaker":"S1","text":"Cyber Jiangnan server farm","start":0.0,"end":1.2}]
				}`)), nil
			case req.Method == http.MethodPost && strings.HasSuffix(req.URL, "/responses"):
				return stubHTTPResp(http.StatusOK, "application/json", []byte(fmt.Sprintf(`{
					"model":%q,
					"status":"completed",
					"output":[{"content":[{"type":"output_text","text":"A low-poly water-town rack room."}]}],
					"usage":{"input_tokens":42,"output_tokens":12,"total_tokens":54}
				}`, protocol.UnderstandingModels[0]))), nil
			case req.Method == http.MethodDelete && strings.Contains(req.URL, "/files/"):
				deletedFiles.Add(1)
				return stubHTTPResp(http.StatusOK, "application/json", []byte(`{"id":"file_up_1","deleted":true}`)), nil
			default:
				return nil, fmt.Errorf("unexpected MOSS request: %s %s", req.Method, req.URL)
			}
		})
		dlStub := domainmedia.FetchFunc(func(_ context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			return stubHTTPResp(http.StatusOK, "audio/wav", wavBytes), nil
		})

		app := bootMediaEngineTestApp(t, t.TempDir(), clk, httpStub, dlStub)
		t.Cleanup(func() { _ = app.Close(context.Background()) })
		prov := bindOfflineMossProviderScenes(t, app)

		// Stage one WAV audio input and two PNG image inputs.
		uploadInput := func(kind protocol.MediaInputKind, name, mimeType string, body []byte) protocol.MediaInput {
			inp := callServerTyped[protocol.MediaInput](t, app, protocol.EndpointMediaInputCreate, protocol.MediaInputRequest{
				Kind: kind,
				Name: name,
				Mime: mimeType,
				Size: int64(len(body)),
			})
			if _, apiErr := app.router.d.media.UploadMediaInput(context.Background(), inp.Id, mimeType, bytes.NewReader(body)); apiErr != nil {
				t.Fatalf("UploadMediaInput(%s): %v", name, apiErr)
			}
			return inp
		}
		audioIn := uploadInput(protocol.MediaInputKindAudio, "sample.wav", "audio/wav", wavBytes)
		imgIn1 := uploadInput(protocol.MediaInputKindImage, "scene1.png", "image/png", pngBytes)
		imgIn2 := uploadInput(protocol.MediaInputKindImage, "scene2.png", "image/png", pngBytes)

		// 1. Speakers (dialogue)
		_ = callServerTyped[protocol.MediaAudioJob](t, app, protocol.EndpointMediaDialogueCreate, protocol.MediaSpeakersRequest{
			Id:         "mjob-au-speakers",
			Connection: "moss",
			Revision:   prov.Revision,
			Format:     protocol.MediaAudioFormatWav,
			Speakers:   []protocol.MediaSpeakersRequestSpeakers{{Id: "host", Voice: "narrator"}},
			Segments:   []protocol.MediaSpeakersRequestSegments{{Speaker: "host", Text: "Hello"}},
		})
		spDone := waitJobSettled(t, app, "mjob-au-speakers", func(j protocol.MediaJob) bool {
			return j.Audio != nil && j.Audio.Phase == protocol.MediaPhaseReady
		})
		if spDone.Audio.Attachment == nil {
			t.Fatalf("expected speakers audio attachment")
		}

		// 2. VoiceDesign (creates adopted preview input + generated library item)
		_ = callServerTyped[protocol.MediaAudioJob](t, app, protocol.EndpointMediaVoiceDesignCreate, protocol.MediaVoiceDesignRequest{
			Id:          "mjob-au-vd",
			Connection:  "moss",
			Revision:    prov.Revision,
			Text:        "Gentle rain on tiled roof",
			Instruction: "Calm warm studio voice",
			Format:      protocol.MediaAudioFormatWav,
		})
		vdDone := waitJobSettled(t, app, "mjob-au-vd", func(j protocol.MediaJob) bool {
			return j.Audio != nil && j.Audio.Phase == protocol.MediaPhaseReady
		})
		if vdDone.Audio.PreviewInput == nil || *vdDone.Audio.PreviewInput == "" {
			t.Fatalf("expected adopted PreviewInput on voiceDesign ready job, got %+v", vdDone.Audio)
		}

		// 3. Clone
		cloneName := "Narrator Clone"
		_ = callServerTyped[protocol.MediaAudioJob](t, app, protocol.EndpointMediaCloneCreate, protocol.MediaCloneRequest{
			Id:         "mjob-au-clone",
			Connection: "moss",
			Revision:   prov.Revision,
			Input:      audioIn.Id,
			Name:       &cloneName,
			Consent:    protocol.LitTrue{},
		})
		clDone := waitJobSettled(t, app, "mjob-au-clone", func(j protocol.MediaJob) bool {
			return j.Audio != nil && j.Audio.Phase == protocol.MediaPhaseReady
		})
		if clDone.Audio.Result == nil || clDone.Audio.Result.Voice == nil || clDone.Audio.Result.Voice.Id != "voice_cloned_1" {
			t.Fatalf("unexpected clone result: %+v", clDone.Audio.Result)
		}

		// 4. Transcription
		_ = callServerTyped[protocol.MediaAudioJob](t, app, protocol.EndpointMediaTranscriptionCreate, protocol.MediaTranscriptionRequest{
			Id:          "mjob-au-tr",
			Connection:  "moss",
			Revision:    prov.Revision,
			Input:       audioIn.Id,
			AllowUpload: protocol.LitTrue{},
		})
		trDone := waitJobSettled(t, app, "mjob-au-tr", func(j protocol.MediaJob) bool {
			return j.Audio != nil && j.Audio.Phase == protocol.MediaPhaseReady
		})
		if trDone.Audio.Result == nil || trDone.Audio.Result.Text != "Cyber Jiangnan server farm" {
			t.Fatalf("unexpected transcription result: %+v", trDone.Audio.Result)
		}
		_ = callServerTyped[protocol.Preview](t, app, protocol.EndpointMediaAudioPreviewCleanup, protocol.MediaJobRequest{Id: "mjob-au-tr"})
		_ = callServerTyped[protocol.MediaAudioJob](t, app, protocol.EndpointMediaAudioCleanup, protocol.MediaJobRequest{Id: "mjob-au-tr"})

		// 5. Direct Understanding
		_ = callServerTyped[protocol.MediaUnderstandingJob](t, app, protocol.EndpointMediaUnderstandingCreate, protocol.MediaUnderstandingRequest{
			Id:              "mjob-und-direct",
			Prompt:          "Describe scene",
			Inputs:          []string{imgIn1.Id},
			Connection:      "moss",
			Revision:        prov.Revision,
			AllowUpload:     protocol.LitTrue{},
			MaxOutputTokens: 128,
		})
		uDirect := waitJobSettled(t, app, "mjob-und-direct", func(j protocol.MediaJob) bool {
			return j.Understanding != nil && j.Understanding.Phase == protocol.MediaUnderstandingPhaseReady && j.Understanding.Cleanup == protocol.MediaCleanupDone
		})
		if uDirect.Understanding.Result == nil || !strings.Contains(uDirect.Understanding.Result.Text, "low-poly") {
			t.Fatalf("unexpected direct understanding result: %+v", uDirect.Understanding.Result)
		}
		// Input pin released after completion, so InputDelete succeeds.
		delRaw, _ := json.Marshal(protocol.MediaJobRequest{Id: imgIn1.Id})
		if delEnv := app.Server().Call(context.Background(), gateway.LocalOwnerContext(), protocol.EndpointMediaInputDelete.Op(), delRaw); delEnv.BizCode != uint32(protocol.BizCodeOk) {
			t.Fatalf("expected imgIn1 deletable after understanding cleanup, got %+v", delEnv)
		}

		// 6. Orchestrator Authorized Understanding (pin held while authorized -> Start as CallerOrchestrator -> ready & unpinned)
		authJob := callServerTyped[protocol.MediaUnderstandingJob](t, app, protocol.EndpointMediaUnderstandingAuthorize, protocol.MediaUnderstandingAuthorizationRequest{
			Id:              "mjob-und-auth",
			Prompt:          "Inspect authorized frame",
			Inputs:          []string{imgIn2.Id},
			Connection:      "moss",
			Revision:        prov.Revision,
			AllowUpload:     protocol.LitTrue{},
			MaxOutputTokens: 128,
			Channel:         "general",
		})
		if authJob.Phase != protocol.MediaUnderstandingPhaseAuthorized {
			t.Fatalf("expected authorized phase, got %s", authJob.Phase)
		}
		// Deleting pinned imgIn2 while authorized MUST be refused!
		delPinnedRaw, _ := json.Marshal(protocol.MediaJobRequest{Id: imgIn2.Id})
		if pinnedEnv := app.Server().Call(context.Background(), gateway.LocalOwnerContext(), protocol.EndpointMediaInputDelete.Op(), delPinnedRaw); pinnedEnv.BizCode != uint32(protocol.BizCodeMediaRefused) {
			t.Fatalf("expected BizCodeMediaRefused deleting pinned input while authorized, got %+v", pinnedEnv)
		}

		orchCaller := gateway.LocalOwnerContext()
		orchCaller.Caller = protocol.CallerOrchestrator
		startRaw, _ := json.Marshal(protocol.MediaJobRequest{Id: "mjob-und-auth"})
		startEnv := app.Server().Call(context.Background(), orchCaller, protocol.EndpointMediaUnderstandingStart.Op(), startRaw)
		if startEnv.BizCode != uint32(protocol.BizCodeOk) {
			t.Fatalf("EndpointMediaUnderstandingStart failed: %+v", startEnv)
		}
		uAuthDone := waitJobSettled(t, app, "mjob-und-auth", func(j protocol.MediaJob) bool {
			return j.Understanding != nil && j.Understanding.Phase == protocol.MediaUnderstandingPhaseReady && j.Understanding.Cleanup == protocol.MediaCleanupDone
		})
		if uAuthDone.Understanding.Source.Kind != protocol.MediaSourceKindOrchestrator {
			t.Fatalf("expected orchestrator source on started job, got %+v", uAuthDone.Understanding.Source)
		}
		if deletedFiles.Load() < 3 {
			t.Fatalf("expected remote uploaded files deleted across transcription & understanding jobs, got %d", deletedFiles.Load())
		}
	})

	t.Run("ops_sse_live_stream_admission_cap_and_mixed_kind_sqlite_restart_drill", func(t *testing.T) {
		home := t.TempDir()
		clk1 := newFixedStepClock(1765600200000, 500)

		holdPosts := make(chan struct{})
		httpStub1 := domainmedia.FetchFunc(func(ctx context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			select {
			case <-holdPosts:
			case <-ctx.Done():
			}
			return nil, ctx.Err()
		})
		app1 := bootMediaEngineTestApp(t, home, clk1, httpStub1, nil)
		prov := bindOfflineMossProviderScenes(t, app1)

		// Open real loopback HTTP listener and subscribe to live /api/v1/slice/ops SSE stream.
		ln, err := app1.ServeLoopback("127.0.0.1:0")
		if err != nil {
			t.Fatalf("ServeLoopback: %v", err)
		}
		sseCtx, cancelSSE := context.WithCancel(context.Background())
		defer cancelSSE()
		sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, ln.URL()+"/api/v1/slice/ops", nil)
		sseReq.Header.Set("Authorization", "Bearer "+ln.LocalToken())
		sseResp, err := http.DefaultClient.Do(sseReq)
		if err != nil {
			t.Fatalf("GET /api/v1/slice/ops SSE: %v", err)
		}
		defer func() { _ = sseResp.Body.Close() }()

		sseFrames := make(chan protocol.OpsSlice, 16)
		go func() {
			scanner := bufio.NewScanner(sseResp.Body)
			for scanner.Scan() {
				line := scanner.Text()
				if after, ok := strings.CutPrefix(line, "data: "); ok {
					var sl protocol.OpsSlice
					if json.Unmarshal([]byte(after), &sl) == nil {
						select {
						case sseFrames <- sl:
						default:
						}
					}
				}
			}
		}()

		// Drain initial snapshot frame.
		select {
		case <-sseFrames:
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for initial /api/v1/slice/ops SSE snapshot")
		}

		// Stage an image input for authorized understanding jobs.
		imgIn := callServerTyped[protocol.MediaInput](t, app1, protocol.EndpointMediaInputCreate, protocol.MediaInputRequest{
			Kind: protocol.MediaInputKindImage,
			Name: "cap.png",
			Mime: "image/png",
			Size: int64(len(pngBytes)),
		})
		if _, apiErr := app1.router.d.media.UploadMediaInput(context.Background(), imgIn.Id, "image/png", bytes.NewReader(pngBytes)); apiErr != nil {
			t.Fatalf("UploadMediaInput: %v", apiErr)
		}

		// Admit 8 active jobs across mixed kinds (6 authorized understanding + 1 image + 1 speech).
		for i := range 6 {
			_ = callServerTyped[protocol.MediaUnderstandingJob](t, app1, protocol.EndpointMediaUnderstandingAuthorize, protocol.MediaUnderstandingAuthorizationRequest{
				Id:              fmt.Sprintf("mjob-cap-und-%d", i),
				Prompt:          fmt.Sprintf("Authorized %d", i),
				Inputs:          []string{imgIn.Id},
				Connection:      "moss",
				Revision:        prov.Revision,
				AllowUpload:     protocol.LitTrue{},
				MaxOutputTokens: 64,
				Channel:         "general",
			})
		}
		_ = callServerTyped[protocol.MediaImageJob](t, app1, protocol.EndpointMediaImageCreate, protocol.MediaImageRequest{
			Id:     "mjob-cap-img",
			Prompt: "Cap image",
			Format: protocol.MediaImageFormatText,
			Width:  256,
			Height: 256,
		})
		_ = callServerTyped[protocol.MediaSpeechJob](t, app1, protocol.EndpointMediaSpeechCreate, protocol.MediaSpeechRequest{
			Id:         "mjob-cap-sp",
			Text:       "Cap speech",
			Voice:      "narrator",
			Format:     protocol.MediaAudioFormatWav,
			Connection: "moss",
			Revision:   prov.Revision,
		})

		// Verify live SSE stream broadcasts ActiveCount reaching 8!
		sawCap8 := false
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case sl := <-sseFrames:
				if sl.MediaSummary.ActiveCount == 8 {
					sawCap8 = true
				}
			case <-time.After(25 * time.Millisecond):
			}
			if sawCap8 {
				break
			}
		}
		if !sawCap8 {
			t.Fatalf("expected live /api/v1/slice/ops SSE stream to report ActiveCount=8")
		}

		// 9th concurrent job MUST be atomically refused with BizCodeMediaRefused!
		ninthRaw, _ := json.Marshal(protocol.MediaImageRequest{
			Id:     "mjob-cap-9th",
			Prompt: "Overflow",
			Format: protocol.MediaImageFormatText,
			Width:  256,
			Height: 256,
		})
		ninthEnv := app1.Server().Call(context.Background(), gateway.LocalOwnerContext(), protocol.EndpointMediaImageCreate.Op(), ninthRaw)
		if ninthEnv.BizCode != uint32(protocol.BizCodeMediaRefused) {
			t.Fatalf("expected 9th job rejected with BizCodeMediaRefused, got %+v", ninthEnv)
		}

		// Also seed an interrupted async speakers job in generating WITH remoteTask before closing app1,
		// so restart drill verifies non-streamed remoteTask polling resumes across restart with 0 new POSTs!
		fp := domainmedia.Fingerprint("offline-test-moss-token")
		remoteTaskID := "task_resume_across_boot"
		asyncRec := domainmedia.Record{
			Ask: domainmedia.Ask{
				Kind: "speakers",
				Speakers: &protocol.MediaSpeakersRequest{
					Id:         "mjob-rst-async-task",
					Connection: "moss",
					Revision:   prov.Revision,
					Format:     protocol.MediaAudioFormatWav,
					Speakers:   []protocol.MediaSpeakersRequestSpeakers{{Id: "s1", Voice: "narrator"}},
					Segments:   []protocol.MediaSpeakersRequestSegments{{Speaker: "s1", Text: "Resume across restart"}},
				},
			},
			Source:      protocol.MediaSourceUser(),
			Model:       protocol.SpeakersModels[0],
			Connection:  "moss",
			Revision:    prov.Revision,
			Fingerprint: fp,
			Phase:       domainmedia.PhaseGenerating,
			RemoteTask:  &remoteTaskID,
			CreatedAt:   clk1.NowMS(),
			UpdatedAt:   clk1.NowMS(),
		}
		rawAsync, _ := json.Marshal(asyncRec)
		if err := app1.SQL().Media.SaveJob(context.Background(), storeMediaJobRow("mjob-rst-async-task", "speakers", string(domainmedia.PhaseGenerating), string(rawAsync), clk1.NowMS())); err != nil {
			t.Fatalf("seed mjob-rst-async-task: %v", err)
		}

		cancelSSE()
		_ = ln.Shutdown(context.Background())
		close(holdPosts)
		if err := app1.Close(context.Background()); err != nil {
			t.Fatalf("app1.Close: %v", err)
		}

		// Boot app2 on the exact same temporary SQLite directory:
		// - 0 POSTs may be sent!
		// - 6 authorized understanding jobs -> canceled & imgIn pin released!
		// - in-flight generating/queued jobs without remoteTask -> unknown/canceled!
		// - mjob-rst-async-task (generating WITH remoteTask) -> polls GET /audio/tasks/task_resume_across_boot -> downloads -> ready!
		var postCallsOnBoot2 atomic.Int32
		httpStub2 := domainmedia.FetchFunc(func(_ context.Context, req domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			if req.Method == http.MethodPost {
				postCallsOnBoot2.Add(1)
				return nil, fmt.Errorf("unexpected billing POST on restart: %s", req.URL)
			}
			if req.Method == http.MethodGet && strings.HasSuffix(req.URL, "/audio/tasks/task_resume_across_boot") {
				return stubHTTPResp(http.StatusOK, "application/json", []byte(`{
					"object":"audio.speech",
					"id":"task_resume_across_boot",
					"status":"SUCCESS",
					"created_at":100,
					"updated_at":130,
					"url":"https://cdn.mosi.cn/resumed-speakers.wav",
					"response_format":"wav",
					"content_type":"audio/wav"
				}`)), nil
			}
			return nil, fmt.Errorf("unexpected request on restart: %s %s", req.Method, req.URL)
		})
		dlStub2 := domainmedia.FetchFunc(func(_ context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			return stubHTTPResp(http.StatusOK, "audio/wav", wavBytes), nil
		})
		app2 := bootMediaEngineTestApp(t, home, newFixedStepClock(1765600900000, 500), httpStub2, dlStub2)
		t.Cleanup(func() { _ = app2.Close(context.Background()) })

		resumedAsync := waitJobSettled(t, app2, "mjob-rst-async-task", func(j protocol.MediaJob) bool {
			return j.Audio != nil && j.Audio.Phase == protocol.MediaPhaseReady
		})
		if resumedAsync.Audio.Attachment == nil {
			t.Fatalf("expected mjob-rst-async-task resumed to ready with attachment")
		}
		if postCallsOnBoot2.Load() != 0 {
			t.Fatalf("expected strictly 0 billing POSTs during restart recovery, got %d", postCallsOnBoot2.Load())
		}

		// Authorized understanding jobs were canceled on restart and released imgIn pins, so imgIn can now be deleted!
		gotUnd0 := callServerTyped[protocol.MediaJob](t, app2, protocol.EndpointMediaJobGet, protocol.MediaJobRequest{Id: "mjob-cap-und-0"})
		if gotUnd0.Understanding == nil || gotUnd0.Understanding.Phase != protocol.MediaUnderstandingPhaseCanceled {
			t.Fatalf("expected authorized understanding canceled on restart, got %+v", gotUnd0.Understanding)
		}
		delImgRaw, _ := json.Marshal(protocol.MediaJobRequest{Id: imgIn.Id})
		if delEnv := app2.Server().Call(context.Background(), gateway.LocalOwnerContext(), protocol.EndpointMediaInputDelete.Op(), delImgRaw); delEnv.BizCode != uint32(protocol.BizCodeOk) {
			t.Fatalf("expected imgIn unpinned and deletable after restart recovery, got %+v", delEnv)
		}
	})
}

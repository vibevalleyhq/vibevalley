package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	domainmedia "vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/pkg/core"
)

func stubHTTPResp(status int, contentType string, body []byte) *domainmedia.HTTPResponse {
	return &domainmedia.HTTPResponse{
		Status:  status,
		Headers: [][2]string{{"content-type", contentType}},
		Body:    io.NopCloser(bytes.NewReader(body)),
	}
}

// fixedStepClock advances monotonically on each Now() call using atomic operations.
type fixedStepClock struct {
	ms   atomic.Int64
	step int64
}

func newFixedStepClock(startMS, stepMS int64) *fixedStepClock {
	c := &fixedStepClock{step: stepMS}
	c.ms.Store(startMS)
	return c
}

func (c *fixedStepClock) Now() time.Time {
	next := c.ms.Add(c.step)
	return time.UnixMilli(next - c.step).UTC()
}

func (c *fixedStepClock) NowMS() int64 {
	return c.Now().UnixMilli()
}

var _ core.Clock = (*fixedStepClock)(nil)

func makeServerTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(0, 0, color.RGBA{R: 48, G: 120, B: 180, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func bootMediaEngineTestApp(t *testing.T, homeDir string, clk core.Clock, httpFetch, dlFetch domainmedia.Fetcher) *App {
	t.Helper()
	cfg := ConfigForTest(homeDir)
	cfg.FakeMode = true
	app, err := CreateAppWithOverrides(context.Background(), cfg, TestOverrides{
		Clock:         clk,
		MediaHTTP:     httpFetch,
		MediaDownload: dlFetch,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	return app
}

func bindOfflineMossProviderScenes(t *testing.T, app *App) protocol.ProviderStatus {
	t.Helper()
	fakeKey := "offline-test-moss-token"
	return callServerTyped[protocol.ProviderStatus](t, app, protocol.OpProviderUpdate.ID(), protocol.ProviderUpdate{
		Providers: []protocol.ProviderItemUpdate{{
			Id:      "moss",
			Name:    "Offline MOSS Stub",
			Kind:    protocol.ProviderKindMoss,
			Enabled: true,
			Key:     protocol.OptionalNullableString{Set: true, Value: &fakeKey},
		}},
		Image:         &protocol.ProviderBinding{Provider: "moss", Model: protocol.ImageModels[0]},
		Speech:        &protocol.ProviderBinding{Provider: "moss", Model: protocol.SpeechModels[0]},
		Speakers:      &protocol.ProviderBinding{Provider: "moss", Model: protocol.SpeakersModels[0]},
		VoiceDesign:   &protocol.ProviderBinding{Provider: "moss", Model: protocol.VoiceDesignModels[0]},
		Transcription: &protocol.ProviderBinding{Provider: "moss", Model: protocol.TranscriptionModels[0]},
		Understanding: &protocol.ProviderBinding{Provider: "moss", Model: protocol.UnderstandingModels[0]},
	})
}

func waitImagePhase(t *testing.T, app *App, jobID string, want protocol.MediaPhase) protocol.MediaImageJob {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		got := callServerTyped[protocol.MediaJob](t, app, protocol.OpMediaJobGet.ID(), protocol.MediaJobRequest{Id: jobID})
		if got.Image != nil && got.Image.Phase == want {
			return *got.Image
		}
		time.Sleep(15 * time.Millisecond)
	}
	got := callServerTyped[protocol.MediaJob](t, app, protocol.OpMediaJobGet.ID(), protocol.MediaJobRequest{Id: jobID})
	t.Fatalf("timed out waiting for image job %s phase=%s, last=%+v", jobID, want, got.Image)
	return protocol.MediaImageJob{}
}

// TestM0MediaImageLifecycleFromRouterEntrypoint verifies the unified M1 image vertical slice
// from Router.Call through svc/media, internal/media, atomic store transactions, CAS library,
// transactional outbox channel announcements, and restart recovery.
func TestM0MediaImageLifecycleFromRouterEntrypoint(t *testing.T) {
	t.Parallel()
	png256 := makeServerTestPNG(t, 256, 256)
	baseReq := func(id, prompt string) protocol.MediaImageRequest {
		return protocol.MediaImageRequest{
			Id:        id,
			Prompt:    prompt,
			Format:    protocol.MediaImageFormatText,
			Width:     256,
			Height:    256,
			Enhance:   false,
			Watermark: false,
		}
	}

	t.Run("unbound_scene_refuses_before_persisting", func(t *testing.T) {
		clk := newFixedStepClock(1765500000000, 1000)
		app := bootMediaEngineTestApp(t, t.TempDir(), clk, nil, nil)
		t.Cleanup(func() { _ = app.Close(context.Background()) })

		raw, _ := json.Marshal(baseReq("mjob-unbound", "unconfigured"))
		env := app.Server().Call(context.Background(), gateway.LocalOwnerContext(), protocol.OpMediaImageCreate.Op(), raw)
		if env.BizCode != uint32(protocol.BizCodeProviderRefused) {
			t.Fatalf("expected BizCodeProviderRefused when image scene unbound, got %+v", env)
		}
		row, err := app.SQL().Media.FindJob(context.Background(), "mjob-unbound")
		if err != nil || row != nil {
			t.Fatalf("expected 0 persisted rows on unbound refusal, got row=%+v err=%v", row, err)
		}
	})

	t.Run("create_executes_to_ready_records_library_and_announces_orchestrator_outbox", func(t *testing.T) {
		clk := newFixedStepClock(1765500010000, 1000)
		var postCalls atomic.Int32
		httpStub := domainmedia.FetchFunc(func(_ context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			postCalls.Add(1)
			return stubHTTPResp(http.StatusOK, "application/json", []byte(`{"created":1700000000,"data":[{"url":"https://cdn.mosi.cn/out.png"}],"usage":{"generated_images":1,"output_width":256,"output_height":256}}`)), nil
		})
		dlStub := domainmedia.FetchFunc(func(_ context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			return stubHTTPResp(http.StatusOK, "image/png", png256), nil
		})
		app := bootMediaEngineTestApp(t, t.TempDir(), clk, httpStub, dlStub)
		t.Cleanup(func() { _ = app.Close(context.Background()) })
		prov := bindOfflineMossProviderScenes(t, app)

		orchCaller := gateway.LocalOwnerContext()
		orchCaller.Caller = protocol.CallerBot
		botCtx := WithActor(context.Background(), ActorContext{UserID: "self", DisplayName: "Bot", AgentID: "artist-bot"})
		rawReq, _ := json.Marshal(baseReq("mjob-m1-ready", "ink wash mountain server rack"))
		_, apiErr := app.Router().ExecuteForCaller(botCtx, orchCaller, protocol.OpMediaImageCreate.ID(), rawReq)
		if apiErr != nil {
			t.Fatalf("EndpointMediaImageCreate failed: %+v", apiErr)
		}

		ready := waitImagePhase(t, app, "mjob-m1-ready", protocol.MediaPhaseReady)
		if ready.Model != protocol.ImageModels[0] || ready.Connection != "moss" || ready.Revision != prov.Revision {
			t.Fatalf("unexpected provider metadata on ready job: %+v", ready)
		}
		if ready.Attachment == nil || ready.Attachment.Type != "image/png" || ready.CanCancel || ready.CanRetryDownload {
			t.Fatalf("unexpected ready attachment/flags: %+v", ready)
		}
		if postCalls.Load() != 1 {
			t.Fatalf("expected exactly 1 billing POST call, got %d", postCalls.Load())
		}

		// Atomic generated library entry committed in same transaction as ready transition.
		libItems := callServerTyped[protocol.LibraryItems](t, app, protocol.OpLibraryItemList.ID(), protocol.LibraryListRequest{})
		if len(libItems) != 1 || libItems[0].Attachment.Id != ready.Attachment.Id || libItems[0].Origin.Job != "mjob-m1-ready" {
			t.Fatalf("expected generated library item for mjob-m1-ready, got %+v", libItems)
		}

		// Transactional outbox announcement delivered idempotently to general channel.
		deadline := time.Now().Add(3 * time.Second)
		var announced bool
		for time.Now().Before(deadline) {
			msgs := callServerTyped[[]protocol.ChatMessage](t, app, protocol.OpChannelMessageList.ID(), protocol.ChannelMessageListInput{Id: "general"})
			for _, msg := range msgs {
				if len(msg.Attachments) == 1 && msg.Attachments[0].Id == ready.Attachment.Id {
					announced = true
					break
				}
			}
			if announced {
				break
			}
			time.Sleep(15 * time.Millisecond)
		}
		if !announced {
			t.Fatalf("expected media.announcement outbox item delivered to general channel")
		}

		// OpsSlice active count returns to 0 once settled.
		app.Feed().FlushSync(context.Background(), protocol.SliceMaskOps)
		ops := app.Feed().Ops().Load().Data
		if ops.MediaSummary.ActiveCount != 0 || len(ops.MediaSummary.ActiveIds) != 0 {
			t.Fatalf("expected 0 active jobs in OpsSlice after ready, got %+v", ops.MediaSummary)
		}
	})

	t.Run("duplicate_id_same_prompt_is_idempotent_while_different_prompt_is_refused", func(t *testing.T) {
		clk := newFixedStepClock(1765500020000, 1000)
		var postCalls atomic.Int32
		gate := make(chan struct{})
		httpStub := domainmedia.FetchFunc(func(ctx context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			postCalls.Add(1)
			select {
			case <-gate:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return stubHTTPResp(http.StatusOK, "application/json", []byte(`{"created":1700000000,"data":[{"url":"https://cdn.mosi.cn/dup.png"}],"usage":{"generated_images":1,"output_width":256,"output_height":256}}`)), nil
		})
		dlStub := domainmedia.FetchFunc(func(_ context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			return stubHTTPResp(http.StatusOK, "image/png", png256), nil
		})
		app := bootMediaEngineTestApp(t, t.TempDir(), clk, httpStub, dlStub)
		t.Cleanup(func() {
			select {
			case <-gate:
			default:
				close(gate)
			}
			_ = app.Close(context.Background())
		})
		bindOfflineMossProviderScenes(t, app)

		first := callServerTyped[protocol.MediaImageJob](t, app, protocol.OpMediaImageCreate.ID(), baseReq("mjob-m1-dup", "cyber jiangnan"))
		second := callServerTyped[protocol.MediaImageJob](t, app, protocol.OpMediaImageCreate.ID(), baseReq("mjob-m1-dup", "cyber jiangnan"))
		if second.CreatedAt != first.CreatedAt || second.Prompt != "cyber jiangnan" {
			t.Fatalf("expected idempotent return of existing job, got first=%+v second=%+v", first, second)
		}

		// Same ID with different prompt must be refused with BizCodeMediaRefused.
		diffRaw, _ := json.Marshal(baseReq("mjob-m1-dup", "tampered prompt v2"))
		diffEnv := app.Server().Call(context.Background(), gateway.LocalOwnerContext(), protocol.OpMediaImageCreate.Op(), diffRaw)
		if diffEnv.BizCode != uint32(protocol.BizCodeMediaRefused) {
			t.Fatalf("expected BizCodeMediaRefused on reused ID with different prompt, got %+v", diffEnv)
		}

		close(gate)
		_ = waitImagePhase(t, app, "mjob-m1-dup", protocol.MediaPhaseReady)
		if postCalls.Load() != 1 {
			t.Fatalf("expected strictly 1 billing POST across duplicate calls, got %d", postCalls.Load())
		}
	})

	t.Run("cancel_discards_late_vendor_response_and_retry_download_recovers", func(t *testing.T) {
		clk := newFixedStepClock(1765500030000, 1000)
		startedPost := make(chan struct{}, 2)
		releasePost := make(chan struct{})
		var failDownload atomic.Bool
		failDownload.Store(true)

		httpStub := domainmedia.FetchFunc(func(_ context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			select {
			case startedPost <- struct{}{}:
			default:
			}
			<-releasePost
			return stubHTTPResp(http.StatusOK, "application/json", []byte(`{"created":1700000000,"data":[{"url":"https://cdn.mosi.cn/retry.png"}],"usage":{"generated_images":1,"output_width":256,"output_height":256}}`)), nil
		})
		dlStub := domainmedia.FetchFunc(func(_ context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			if failDownload.Load() {
				return stubHTTPResp(http.StatusServiceUnavailable, "text/plain", []byte("cdn down")), nil
			}
			return stubHTTPResp(http.StatusOK, "image/png", png256), nil
		})
		app := bootMediaEngineTestApp(t, t.TempDir(), clk, httpStub, dlStub)
		t.Cleanup(func() { _ = app.Close(context.Background()) })
		bindOfflineMossProviderScenes(t, app)

		// 1. Cancel while vendor POST is in flight; late response must be discarded.
		_ = callServerTyped[protocol.MediaImageJob](t, app, protocol.OpMediaImageCreate.ID(), baseReq("mjob-m1-cancel", "bamboo bridge"))
		<-startedPost
		canceled := callServerTyped[protocol.MediaJob](t, app, protocol.OpMediaJobCancel.ID(), protocol.MediaJobRequest{Id: "mjob-m1-cancel"})
		if canceled.Image == nil || canceled.Image.Phase != protocol.MediaPhaseCanceled || canceled.Image.CanCancel {
			t.Fatalf("expected canceled phase, got %+v", canceled.Image)
		}
		close(releasePost)
		time.Sleep(50 * time.Millisecond)
		afterLate := callServerTyped[protocol.MediaJob](t, app, protocol.OpMediaJobGet.ID(), protocol.MediaJobRequest{Id: "mjob-m1-cancel"})
		if afterLate.Image == nil || afterLate.Image.Phase != protocol.MediaPhaseCanceled || afterLate.Image.Attachment != nil {
			t.Fatalf("late vendor response must not overwrite canceled job: %+v", afterLate.Image)
		}

		// 2. Download failure transitions to download_failed, then EndpointMediaJobDownload recovers without re-POSTing.
		_ = callServerTyped[protocol.MediaImageJob](t, app, protocol.OpMediaImageCreate.ID(), baseReq("mjob-m1-dl", "lotus pond"))
		dlFailed := waitImagePhase(t, app, "mjob-m1-dl", protocol.MediaPhaseDownloadFailed)
		if !dlFailed.CanRetryDownload {
			t.Fatalf("expected CanRetryDownload=true on download_failed, got %+v", dlFailed)
		}
		failDownload.Store(false)
		_ = callServerTyped[protocol.MediaJob](t, app, protocol.OpMediaJobDownload.ID(), protocol.MediaJobRequest{Id: "mjob-m1-dl"})
		recovered := waitImagePhase(t, app, "mjob-m1-dl", protocol.MediaPhaseReady)
		if recovered.Attachment == nil {
			t.Fatalf("expected attachment after RetryDownload, got %+v", recovered)
		}
	})

	t.Run("restart_recovery_cancels_queued_marks_generating_unknown_and_resumes_downloading_without_repost", func(t *testing.T) {
		home := t.TempDir()
		clk1 := newFixedStepClock(1765500040000, 1000)

		// Boot app1 just to bind provider settings and seed 3 interrupted SQLite records (queued, generating, downloading).
		app1 := bootMediaEngineTestApp(t, home, clk1, nil, nil)
		prov := bindOfflineMossProviderScenes(t, app1)
		ctx := context.Background()
		fp := domainmedia.Fingerprint("offline-test-moss-token")
		cdnURL := "https://cdn.example.test/resume-after-restart.png"

		seedRec := func(id string, phase domainmedia.Phase, url *string, createdAt int64) {
			rec := domainmedia.Record{
				Ask: domainmedia.Ask{
					Kind:  "image",
					Image: &protocol.MediaImageRequest{Id: id, Prompt: id, Format: protocol.MediaImageFormatText, Width: 256, Height: 256},
				},
				Source:      protocol.MediaSourceUser(),
				Model:       protocol.ImageModels[0],
				Connection:  "moss",
				Revision:    prov.Revision,
				Fingerprint: fp,
				Phase:       phase,
				URL:         url,
				CreatedAt:   createdAt,
				UpdatedAt:   createdAt,
			}
			raw, err := json.Marshal(rec)
			if err != nil {
				t.Fatalf("marshal %s: %v", id, err)
			}
			if err := app1.SQL().Media.SaveJob(ctx, storeMediaJobRow(id, "image", string(phase), string(raw), createdAt)); err != nil {
				t.Fatalf("save %s: %v", id, err)
			}
		}
		seedRec("mjob-rst-queued", domainmedia.PhaseQueued, nil, 100)
		seedRec("mjob-rst-gen", domainmedia.PhaseGenerating, nil, 200)
		seedRec("mjob-rst-dl", domainmedia.PhaseDownloading, &cdnURL, 300)

		if err := app1.Close(ctx); err != nil {
			t.Fatalf("app1.Close: %v", err)
		}

		// Boot app2 on the same SQLite directory:
		// - 0 billing POSTs may be sent on restart!
		// - queued -> canceled
		// - generating (without remoteTask) -> unknown
		// - downloading (with saved URL) -> resumed to ready!
		var postAfterRestart atomic.Int32
		httpStub2 := domainmedia.FetchFunc(func(_ context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			postAfterRestart.Add(1)
			return nil, nil
		})
		dlStub2 := domainmedia.FetchFunc(func(_ context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			return stubHTTPResp(http.StatusOK, "image/png", png256), nil
		})
		clk2 := newFixedStepClock(1765500090000, 1000)
		app2 := bootMediaEngineTestApp(t, home, clk2, httpStub2, dlStub2)
		t.Cleanup(func() { _ = app2.Close(context.Background()) })

		gotQ := callServerTyped[protocol.MediaJob](t, app2, protocol.OpMediaJobGet.ID(), protocol.MediaJobRequest{Id: "mjob-rst-queued"})
		if gotQ.Image == nil || gotQ.Image.Phase != protocol.MediaPhaseCanceled {
			t.Fatalf("expected queued job canceled on restart, got %+v", gotQ.Image)
		}
		gotG := callServerTyped[protocol.MediaJob](t, app2, protocol.OpMediaJobGet.ID(), protocol.MediaJobRequest{Id: "mjob-rst-gen"})
		if gotG.Image == nil || gotG.Image.Phase != protocol.MediaPhaseUnknown {
			t.Fatalf("expected in-flight generating job marked unknown without re-POST, got %+v", gotG.Image)
		}
		resumedDL := waitImagePhase(t, app2, "mjob-rst-dl", protocol.MediaPhaseReady)
		if resumedDL.Attachment == nil {
			t.Fatalf("expected downloading job resumed to ready on restart, got %+v", resumedDL)
		}
		if postAfterRestart.Load() != 0 {
			t.Fatalf("restart recovery must send 0 billing POSTs, got %d", postAfterRestart.Load())
		}
	})
}

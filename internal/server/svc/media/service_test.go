package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"sync/atomic"
	"testing"

	"vibevalley.dev/vibevalley/internal/core"
	domainmedia "vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestMediaServiceIsolatedCASInputsJobsAndLibrary(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	sqlSvc, err := store.OpenService(ctx, home)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = sqlSvc.Close() })

	clk := kitcore.NewManualClock(1_735_000_000_000)
	var opsSynced atomic.Bool
	holdWorker := make(chan struct{})
	svc := New(Deps{
		MediaRepo:   sqlSvc.Media,
		StorageRepo: sqlSvc.Storage,
		Storage:     storage.NewMemoryBackend(clk),
		Clock:       clk,
		Home:        home,
		SyncSlices: func(_ context.Context, mask protocol.SliceMask) {
			if mask&protocol.SliceMaskOps != 0 {
				opsSynced.Store(true)
			}
		},
		SceneAccount: func(scene protocol.ProviderScene) (*protocol.SceneAccount, bool) {
			if scene == protocol.ProviderSceneSpeech {
				return &protocol.SceneAccount{
					Connection: "moss",
					Revision:   1,
					Model:      protocol.SpeechModels[0],
					Key:        protocol.NewSecret("offline-unit-key"),
				}, true
			}
			return nil, false
		},
		HTTPFetcher: domainmedia.FetchFunc(func(fctx context.Context, _ domainmedia.HTTPRequest) (*domainmedia.HTTPResponse, error) {
			select {
			case <-holdWorker:
			case <-fctx.Done():
			}
			return nil, fctx.Err()
		}),
	})
	t.Cleanup(func() {
		close(holdWorker)
		svc.Close()
	})

	// 1. CAS attachment deduplication + readback.
	raw := []byte("hello isolated media service")
	b64 := base64.StdEncoding.EncodeToString(raw)
	att1, apiErr := svc.AttachmentCreate(ctx, protocol.AttachmentUpload{
		Name: "hello.txt",
		Type: "text/plain",
		Data: b64,
	})
	if apiErr != nil {
		t.Fatalf("attachment create 1: %v", apiErr)
	}
	att2, apiErr := svc.AttachmentCreate(ctx, protocol.AttachmentUpload{
		Name: "hello-dup.txt",
		Type: "text/plain",
		Data: b64,
	})
	if apiErr != nil || att2.Id != att1.Id {
		t.Fatalf("expected CAS dedup id=%s, got %s err=%v", att1.Id, att2.Id, apiErr)
	}
	mf, apiErr := svc.OpenAttachment(ctx, att1.Id)
	if apiErr != nil {
		t.Fatalf("open attachment: %v", apiErr)
	}
	rc, err := mf.Open()
	if err != nil {
		t.Fatalf("open reader: %v", err)
	}
	gotBytes, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(gotBytes, raw) {
		t.Fatalf("attachment payload mismatch: got %q", string(gotBytes))
	}

	// 2. Media input upload + jobs + SliceMaskOps sync + cancel + release + library.
	wavPCM := make([]byte, 3200)
	wavBytes := append(domainmedia.WAVHeaderPCM16(16000, 1, uint32(len(wavPCM))), wavPCM...)
	inp, apiErr := svc.InputCreate(ctx, protocol.MediaInputRequest{
		Kind: protocol.MediaInputKindAudio,
		Name: "clip.wav",
		Mime: "audio/wav",
		Size: int64(len(wavBytes)),
	})
	if apiErr != nil {
		t.Fatalf("input create: %v", apiErr)
	}
	if _, apiErr := svc.UploadMediaInput(ctx, inp.Id, "audio/wav", bytes.NewReader(wavBytes)); apiErr != nil {
		t.Fatalf("upload input: %v", apiErr)
	}
	opsSynced.Store(false)
	job, apiErr := svc.SpeechCreate(ctx, protocol.MediaSpeechRequest{
		Text:       "Good morning!",
		Voice:      "narrator",
		Format:     protocol.MediaAudioFormatMp3,
		Connection: "moss",
		Revision:   1,
	})
	if apiErr != nil {
		t.Fatalf("speech create: %v", apiErr)
	}
	if !opsSynced.Load() {
		t.Fatalf("expected SpeechCreate to sync SliceMaskOps")
	}
	if summary := core.ProjectOpsMediaSummary(svc.JobList(ctx)); summary.ActiveCount < 1 {
		t.Fatalf("expected ActiveCount >= 1, got %+v", summary)
	}
	if _, apiErr := svc.JobCancel(ctx, job.Id); apiErr != nil {
		t.Fatalf("job cancel: %v", apiErr)
	}
	if _, apiErr := svc.JobRelease(ctx, job.Id); apiErr != nil {
		t.Fatalf("job release: %v", apiErr)
	}
	if _, apiErr := svc.LibraryAdd(ctx, protocol.LibraryAddRequest{Attachment: &att1.Id}); apiErr != nil {
		t.Fatalf("library add: %v", apiErr)
	}
	if items, e := svc.LibraryList(ctx, protocol.LibraryListRequest{}); e != nil || len(items) != 1 {
		t.Fatalf("expected 1 library item, got %d (%v)", len(items), e)
	}
	closed, cancel := context.WithCancel(ctx)
	cancel()
	if _, e := svc.LibraryList(closed, protocol.LibraryListRequest{}); e == nil {
		t.Fatal("a failed library read must not be reported as an empty library")
	}
}

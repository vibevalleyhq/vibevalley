package media

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestMediaLibraryViewsFiltersAnd11StatusBadges(t *testing.T) {
	b := bridge.NewBridge(nil)
	sh := shell.NewShell(b, platform.NewHost(), false)
	t.Cleanup(func() {
		sh.Close()
		b.Close()
	})
	pg := New()

	wavFmt := protocol.MediaAudioFormatWav
	jobs := []protocol.MediaJob{
		protocol.NewMediaJobImage(protocol.MediaImageJob{
			Kind:       protocol.MediaImageJobKindImage,
			Id:         "job-img-1",
			Prompt:     "Pixel art Jiangnan village at dusk",
			Model:      "gpt-image-1",
			Connection: "openai",
			Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindUser},
			Phase:      protocol.MediaPhaseReady,
			PhaseText:  "Completed",
		}),
		protocol.NewMediaJobAudio(protocol.MediaAudioJob{
			Kind:       protocol.MediaAudioJobKindTranscription,
			Id:         "job-aud-1",
			Prompt:     "Meeting transcript",
			Model:      "whisper-v3",
			Connection: "openai",
			Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindOrchestrator},
			Phase:      protocol.MediaPhaseGenerating,
			PhaseText:  "Transcribing audio",
			Format:     &wavFmt,
		}),
		protocol.NewMediaJobSpeech(protocol.MediaSpeechJob{
			Kind:       protocol.MediaSpeechJobKindSpeech,
			Id:         "job-spc-1",
			Prompt:     "Daily standup narration",
			Model:      "tts-1-hd",
			Connection: "openai",
			Voice:      "alloy",
			Format:     protocol.MediaAudioFormatMp3,
			Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindUser},
			Phase:      protocol.MediaPhaseDownloadFailed,
			Problem:    "HTTP 503 upstream timeout",
		}),
		protocol.NewMediaJobUnderstanding(protocol.MediaUnderstandingJob{
			Kind:       protocol.MediaUnderstandingJobKindUnderstanding,
			Id:         "job-und-1",
			Prompt:     "Summarize architecture diagram",
			Model:      "gemini-2.5-pro",
			Connection: "gemini",
			Source:     protocol.MediaSource{Kind: protocol.MediaSourceKindOrchestrator},
			Phase:      protocol.MediaUnderstandingPhaseUploading,
			Cleanup:    protocol.MediaCleanupPending,
		}),
	}

	b.ApplyBundle(protocol.SliceMaskOps, protocol.SliceBundle{
		Ops: protocol.OpsSlice{
			Media: &jobs,
			MediaSummary: protocol.MediaSummary{
				ActiveCount: 2,
				ActiveIds:   []string{"job-aud-1", "job-und-1"},
			},
		},
	})

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			pg.Render(sh)
		})
	}, 1280, 800)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("media-card-job-spc-1"); err != nil {
		t.Fatalf("click media card job-spc-1: %v", err)
	}
	tester.Frame()
	pg.mu.Lock()
	if pg.SelectedJobID != "job-spc-1" {
		pg.mu.Unlock()
		t.Fatalf("expected SelectedJobID=job-spc-1, got %q", pg.SelectedJobID)
	}
	pg.mu.Unlock()

	if err := tester.Click("media-mode-list"); err != nil {
		t.Fatalf("click media-mode-list: %v", err)
	}
	tester.Frame()
	pg.mu.Lock()
	if pg.Mode != ViewList {
		pg.mu.Unlock()
		t.Fatalf("expected ViewList, got %q", pg.Mode)
	}
	pg.mu.Unlock()

	if err := tester.Click("media-mode-grid"); err != nil {
		t.Fatalf("click media-mode-grid: %v", err)
	}
	tester.Frame()

	for _, f := range []struct {
		btn  string
		want FilterKind
	}{
		{"media-filter-image", FilterImage},
		{"media-filter-audio", FilterAudio},
		{"media-filter-speech", FilterSpeech},
		{"media-filter-understanding", FilterUnderstanding},
		{"media-filter-all", FilterAll},
	} {
		if err := tester.Click(f.btn); err != nil {
			t.Fatalf("click %s: %v", f.btn, err)
		}
		tester.Frame()
		pg.mu.Lock()
		got := pg.Filter
		pg.mu.Unlock()
		if got != f.want {
			t.Fatalf("expected filter %q, got %q", f.want, got)
		}
	}

	all11States := []struct {
		phase string
		label string
		tone  design.TagTone
	}{
		{string(protocol.MediaUnderstandingPhaseAuthorized), "Authorized", design.TagToneInfo},
		{string(protocol.MediaPhaseQueued), "Queued", design.TagToneNeutral},
		{string(protocol.MediaUnderstandingPhaseUploading), "Uploading", design.TagToneInfo},
		{string(protocol.MediaPhaseGenerating), "Generating", design.TagToneWait},
		{string(protocol.MediaPhaseDownloading), "Downloading", design.TagToneInfo},
		{string(protocol.MediaPhaseReady), "Ready", design.TagToneOk},
		{string(protocol.MediaUnderstandingPhaseIncomplete), "Incomplete", design.TagToneWait},
		{string(protocol.MediaPhaseFailed), "Failed", design.TagToneBad},
		{string(protocol.MediaPhaseDownloadFailed), "Download Failed", design.TagToneBad},
		{string(protocol.MediaPhaseCanceled), "Canceled", design.TagToneNeutral},
		{string(protocol.MediaPhaseUnknown), "Unknown", design.TagToneWait},
	}
	for _, tc := range all11States {
		gotLabel, gotTone := statusBadge(tc.phase)
		if gotLabel != tc.label || gotTone != tc.tone {
			t.Fatalf("statusBadge(%q) = (%q, %q), want (%q, %q)", tc.phase, gotLabel, gotTone, tc.label, tc.tone)
		}
	}
}

func TestMediaAttachmentClassificationAndImageLightboxPreview(t *testing.T) {
	if !isImageAttachment(&protocol.Attachment{Name: "hero.webp", Type: "application/octet-stream"}) {
		t.Fatal("expected .webp extension fallback to classify as image")
	}
	if !isAudioAttachment(&protocol.Attachment{Name: "voice.m4a", Type: ""}) {
		t.Fatal("expected .m4a extension fallback to classify as audio")
	}
	if !isVideoAttachment(&protocol.Attachment{Name: "demo.mov", Type: ""}) {
		t.Fatal("expected .mov extension fallback to classify as video")
	}

	pg := New()
	defer pg.Close()
	pg.previewPaths = map[string]*myui.Signal[string]{
		"att-img-1": myui.NewSignal("/tmp/preview-hero.png"),
	}
	var gotPath, gotTitle string
	pg.OnOpenImageLightbox = func(_ *shell.Shell, filePath, title string) {
		gotPath, gotTitle = filePath, title
	}

	b := bridge.NewBridge(nil)
	b.SetStatus(bridge.ConnReady, "")
	s := shell.NewShell(b, platform.NewHost(), true)
	defer s.Close()
	defer b.Close()

	pg.openImageAttachmentPreview(s, &protocol.Attachment{Id: "att-img-1", Name: "hero.png", Type: "image/png"}, "hero.png")
	if gotPath != "/tmp/preview-hero.png" || gotTitle != "hero.png" {
		t.Fatalf("expected lightbox callback (/tmp/preview-hero.png, hero.png), got (%q, %q)", gotPath, gotTitle)
	}
}

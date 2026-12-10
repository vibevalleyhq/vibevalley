package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func makeTestWAV(rate uint32, channels uint16, durationMs int) []byte {
	frames := int(rate) * durationMs / 1000
	dataLen := frames * int(channels) * 2
	hdr := WAVHeaderPCM16(rate, channels, uint32(dataLen))
	out := make([]byte, len(hdr)+dataLen)
	copy(out, hdr)
	return out
}

func TestValidPNGDimensionsCRCAndFraming(t *testing.T) {
	data := makeTestPNG(t, 256, 256)
	if !ValidPNG(data, 256, 256) {
		t.Fatalf("valid 256x256 PNG rejected")
	}
	if ValidPNG(data, 512, 256) {
		t.Fatalf("wrong dimensions accepted")
	}
	if ValidPNG(data[:len(data)-1], 256, 256) {
		t.Fatalf("truncated PNG accepted")
	}
	trailing := append(append([]byte{}, data...), []byte("trailing")...)
	if ValidPNG(trailing, 256, 256) {
		t.Fatalf("PNG with trailing bytes accepted")
	}
	corrupt := append([]byte{}, data...)
	corrupt[len(corrupt)-10] ^= 0xff
	if ValidPNG(corrupt, 256, 256) {
		t.Fatalf("corrupted CRC PNG accepted")
	}
}

func TestContainerValidationAndAudioProbing(t *testing.T) {
	// Declared input checks.
	if err := ValidateDeclared(MediaInputRequest{Kind: MediaInputKindImage, Name: "cat.png", Mime: "image/png", Size: 1024}); err != nil {
		t.Fatalf("valid image input rejected: %v", err)
	}
	if err := ValidateDeclared(MediaInputRequest{Kind: MediaInputKindImage, Name: "../evil.png", Mime: "image/png", Size: 1024}); err == nil {
		t.Fatalf("path traversal filename accepted")
	}
	if err := ValidateDeclared(MediaInputRequest{Kind: MediaInputKindImage, Name: "tiny.png", Mime: "image/png", Size: 4}); err == nil {
		t.Fatalf("under-16-byte input accepted")
	}

	// JPEG decode check.
	var jpg bytes.Buffer
	_ = jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 32, 24)), nil)
	w, h, ok := ValidImageBytes("image/jpeg", jpg.Bytes())
	if !ok || w != 32 || h != 24 {
		t.Fatalf("ValidImageBytes JPEG = (%d, %d, %v)", w, h, ok)
	}

	// WAV strict validation + facts probing.
	wav := makeTestWAV(16000, 1, 500)
	facts, err := ProbeAudioFacts(wav, "audio/wav")
	if err != nil {
		t.Fatalf("ProbeAudioFacts WAV: %v", err)
	}
	if facts.SampleRate != 16000 || facts.Channels != 1 || facts.Bits == nil || *facts.Bits != 16 {
		t.Fatalf("unexpected WAV facts: %+v", facts)
	}
	if facts.Seconds < 0.49 || facts.Seconds > 0.51 {
		t.Fatalf("WAV duration = %v, want ~0.5", facts.Seconds)
	}

	// Corrupt RIFF length must fail.
	badWav := append([]byte{}, wav...)
	badWav[4] ^= 0x01
	if _, err := ProbeAudioFacts(badWav, "audio/wav"); err == nil {
		t.Fatalf("corrupt RIFF size WAV accepted")
	}

	// Signature checks for WebP/MP4/FLAC/Ogg/MP3.
	if !ValidContainerSignature("image/webp", []byte("RIFF\x00\x00\x00\x00WEBP")) {
		t.Fatalf("WebP signature rejected")
	}
	if !ValidContainerSignature("audio/flac", []byte("fLaC\x00\x00\x00\x22")) {
		t.Fatalf("FLAC signature rejected")
	}
	if !ValidContainerSignature("audio/ogg", []byte("OggS\x00\x02")) {
		t.Fatalf("Ogg signature rejected")
	}
	if !ValidContainerSignature("audio/mp4", []byte("\x00\x00\x00\x18ftypM4A ")) {
		t.Fatalf("MP4 signature rejected")
	}
	if !ValidContainerSignature("audio/mpeg", []byte("ID3\x03\x00\x00")) {
		t.Fatalf("MP3 ID3 signature rejected")
	}
}

func TestSSRFGuardRejectsPrivateAndRFC2544(t *testing.T) {
	disallowed := []string{
		"127.0.0.1",
		"10.0.0.1",
		"172.16.5.4",
		"192.168.1.1",
		"169.254.169.254", // cloud metadata
		"198.18.0.1",      // RFC 2544 benchmark
		"198.19.255.254",  // RFC 2544 benchmark
		"100.64.0.1",      // CGNAT
		"0.0.0.0",
		"255.255.255.255",
		"::1",
		"fc00::1",
		"fe80::1",
		"::ffff:198.18.1.2",
	}
	for _, s := range disallowed {
		ip := netip.MustParseAddr(s)
		if !IsDisallowedIP(ip) {
			t.Fatalf("expected IP %s to be disallowed", s)
		}
	}
	allowed := []string{"1.1.1.1", "8.8.8.8", "93.184.216.34", "2606:4700:4700::1111"}
	for _, s := range allowed {
		ip := netip.MustParseAddr(s)
		if IsDisallowedIP(ip) {
			t.Fatalf("expected public IP %s to be allowed", s)
		}
	}
	if _, err := ValidatePublicHTTPSURL("http://example.com/a.png"); err == nil {
		t.Fatalf("non-HTTPS URL accepted")
	}
	if _, err := ValidatePublicHTTPSURL("https://example.com:8443/a.png"); err == nil {
		t.Fatalf("non-443 port accepted")
	}
	if _, err := ValidatePublicHTTPSURL("https://user:pass@example.com/a.png"); err == nil {
		t.Fatalf("embedded credentials accepted")
	}
	if _, err := ValidatePublicHTTPSURL("https://cdn.mosi.cn/out.png"); err != nil {
		t.Fatalf("valid public HTTPS URL rejected: %v", err)
	}
}

type chunkedReader struct {
	chunks [][]byte
}

func (r *chunkedReader) Read(p []byte) (int, error) {
	for len(r.chunks) > 0 && len(r.chunks[0]) == 0 {
		r.chunks = r.chunks[1:]
	}
	if len(r.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.chunks[0])
	r.chunks[0] = r.chunks[0][n:]
	return n, nil
}

func (r *chunkedReader) Close() error { return nil }

func TestVendorSSEMultibyteUTF8AndMultipartSanitization(t *testing.T) {
	// Split 3-byte CJK char ("你" = E4 BD A0) across two chunks.
	full := []byte("event: transcript.text.delta\r\ndata: {\"type\":\"transcript.text.delta\",\"delta\":\"你好\"}\r\n\r\ndata: {\"type\":\"transcript.text.done\",\"text\":\"你好\"}\n\n")
	idx := bytes.Index(full, []byte("你"))
	if idx < 0 {
		t.Fatal("missing CJK bytes")
	}
	chunks := [][]byte{full[:idx+1], full[idx+1:]}
	moss := Moss{
		Fetch: FetchFunc(func(_ context.Context, _ HTTPRequest) (*HTTPResponse, error) {
			return &HTTPResponse{
				Status:  200,
				Headers: [][2]string{{"content-type", "text/event-stream; charset=utf-8"}},
				Body:    &chunkedReader{chunks: chunks},
			}, nil
		}),
	}
	body, verr := PrepareTranscription("moss-transcribe-diarize-pro", "file_1", nil, nil)
	if verr != nil {
		t.Fatalf("PrepareTranscription: %v", verr)
	}
	var got []TranscriptionVendorEvent
	serr := moss.TranscriptionStream(context.Background(), "sk-test", body, NewStop(context.Background()), func(ev TranscriptionVendorEvent) error {
		got = append(got, ev)
		return nil
	})
	if serr != nil {
		t.Fatalf("TranscriptionStream: %v", serr)
	}
	if len(got) != 2 || got[0].Delta != "你好" || got[1].Text != "你好" {
		t.Fatalf("unexpected events: %+v", got)
	}

	// Multipart header injection sanitization.
	ct, reader := BuildMultipart([]MultipartPart{
		{Name: "pur\"pose\r\nx: 1", Body: strings.NewReader("audio")},
		{Name: "file", Filename: "bad\"name\r\nEvil: 1.wav", Kind: "audio/wav\r\nX-Injected: yes", Body: strings.NewReader("RIFF")},
	})
	if !strings.HasPrefix(ct, "multipart/form-data; boundary=vibevalley-") {
		t.Fatalf("unexpected content-type: %s", ct)
	}
	raw, _ := io.ReadAll(reader)
	text := string(raw)
	if !strings.Contains(text, `name="purposex: 1"`) ||
		!strings.Contains(text, "filename=\"badnameEvil: 1.wav\"\r\ncontent-type: audio/wavX-Injected: yes\r\n\r\n") ||
		strings.Contains(text, "\r\nEvil:") ||
		strings.Contains(text, "\r\nX-Injected:") {
		t.Fatalf("multipart sanitization failed:\n%s", text)
	}
}

func TestUnderstandingApprovalExpiryWithManualClock(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clock := NewManualClock(1_700_000_000_000)
	host := NewFakeMediaHost(dir, clock, nil, nil)
	host.BindScene(ProviderSceneUnderstanding, "moss", 1, "moss-vl-1.0", "test-key")

	jobs, err := OpenWithHost(ctx, host)
	if err != nil {
		t.Fatalf("OpenWithHost: %v", err)
	}
	defer jobs.Close()

	pngBytes := makeTestPNG(t, 32, 32)
	reserved, err := host.CreateInput(ctx, MediaInputRequest{
		Kind: MediaInputKindImage,
		Mime: "image/png",
		Name: "cat.png",
		Size: int64(len(pngBytes)),
	})
	if err != nil {
		t.Fatalf("CreateInput: %v", err)
	}
	if _, err := host.UploadInput(ctx, reserved.ID, pngBytes); err != nil {
		t.Fatalf("UploadInput: %v", err)
	}

	job, err := jobs.AuthorizeUnderstanding(ctx, MediaUnderstandingAuthorizationRequest{
		ID:              "approval-clock-test",
		Prompt:          "Describe this image.",
		Inputs:          []string{reserved.ID},
		Connection:      "moss",
		Revision:        1,
		AllowUpload:     true,
		MaxOutputTokens: 256,
		Channel:         "general",
	})
	if err != nil {
		t.Fatalf("AuthorizeUnderstanding: %v", err)
	}
	if job.Phase != MediaUnderstandingPhaseAuthorized {
		t.Fatalf("phase = %s, want authorized", job.Phase)
	}
	if job.Authorization == nil || job.Authorization.ExpiresAt != 1_700_000_000_000+UnderstandingApprovalMillis {
		t.Fatalf("unexpected authorization: %+v", job.Authorization)
	}
	inState, _ := host.GetInput(ctx, reserved.ID)
	if inState.CanDelete {
		t.Fatalf("input should be pinned while authorized")
	}

	// 1 ms before expiry -> still authorized.
	clock.Advance(UnderstandingApprovalMillis - 1)
	jobs.ExpireApprovals(ctx)
	rec, _ := jobs.found(ctx, "approval-clock-test")
	if rec.Phase != PhaseAuthorized {
		t.Fatalf("expired too early: phase = %s", rec.Phase)
	}

	// At exact expiry -> StartUnderstanding refused, ExpireApprovals cancels and unpins.
	clock.Advance(1)
	if _, err := jobs.StartUnderstanding(ctx, "approval-clock-test", "orchestrator", "general"); err == nil {
		t.Fatalf("StartUnderstanding should fail after expiry")
	}
	jobs.ExpireApprovals(ctx)
	rec, _ = jobs.found(ctx, "approval-clock-test")
	if rec.Phase != PhaseCanceled || rec.Cleanup == nil || *rec.Cleanup != MediaCleanupDone {
		t.Fatalf("expected canceled+done after expiry, got phase=%s cleanup=%v", rec.Phase, rec.Cleanup)
	}
	inState, _ = host.GetInput(ctx, reserved.ID)
	if !inState.CanDelete {
		t.Fatalf("input pin should be released after expiry")
	}
}

func TestImageJobEndToEndRetryDownloadAndRestartRecovery(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	clock := NewManualClock(1_700_000_000_000)
	pngBytes := makeTestPNG(t, 256, 256)

	var dlFailMu sync.Mutex
	failDownload := true

	httpFetcher := FetchFunc(func(_ context.Context, req HTTPRequest) (*HTTPResponse, error) {
		if strings.HasSuffix(req.URL, "/images/generations") {
			body := `{"created":1700000000,"data":[{"url":"https://cdn.mosi.cn/img.png"}],"usage":{"generated_images":1,"output_width":256,"output_height":256}}`
			return &HTTPResponse{
				Status:  200,
				Headers: [][2]string{{"content-type", "application/json"}},
				Body:    io.NopCloser(strings.NewReader(body)),
			}, nil
		}
		return nil, errors.New("unexpected url: " + req.URL)
	})
	dlFetcher := FetchFunc(func(_ context.Context, _ HTTPRequest) (*HTTPResponse, error) {
		dlFailMu.Lock()
		shouldFail := failDownload
		dlFailMu.Unlock()
		if shouldFail {
			return &HTTPResponse{
				Status:  503,
				Headers: [][2]string{{"content-type", "text/plain"}},
				Body:    io.NopCloser(strings.NewReader("busy")),
			}, nil
		}
		return &HTTPResponse{
			Status:  200,
			Headers: [][2]string{{"content-type", "image/png"}},
			Body:    io.NopCloser(bytes.NewReader(pngBytes)),
		}, nil
	})

	host := NewFakeMediaHost(dir, clock, httpFetcher, dlFetcher)
	host.BindScene(ProviderSceneImage, "moss", 1, "moss-image-base-1.0", "sk-key")

	jobs, err := OpenWithHost(ctx, host)
	if err != nil {
		t.Fatalf("OpenWithHost: %v", err)
	}
	defer jobs.Close()

	annCh, unsub := jobs.SubscribeAnnouncements()
	defer unsub()

	req := MediaImageRequest{
		ID:     "img-job-1",
		Prompt: "A peaceful Jiangnan pixel farm",
		Width:  256,
		Height: 256,
		Format: MediaImageFormatText,
	}
	j, err := jobs.Image(ctx, req, OrchestratorSource("assistant", "general"))
	if err != nil {
		t.Fatalf("Image: %v", err)
	}

	// Idempotent call returns same job; mismatched params return reusedId error.
	j2, err := jobs.Image(ctx, req, OrchestratorSource("assistant", "general"))
	if err != nil || j2.ID != j.ID {
		t.Fatalf("idempotent Image failed: %+v, %v", j2, err)
	}
	badReq := req
	badReq.Prompt = "different prompt"
	if _, err := jobs.Image(ctx, badReq, OrchestratorSource("assistant", "general")); err == nil {
		t.Fatalf("expected reusedId error for different params")
	}

	// Wait until job reaches DownloadFailed.
	dlTimer := time.NewTimer(3 * time.Second)
	defer dlTimer.Stop()
	dlTicker := time.NewTicker(5 * time.Millisecond)
	defer dlTicker.Stop()
dlWait:
	for {
		cur, _ := jobs.Get(ctx, "img-job-1")
		if cur.Image != nil && cur.Image.Phase == MediaPhaseDownloadFailed {
			break dlWait
		}
		select {
		case <-dlTimer.C:
			break dlWait
		case <-dlTicker.C:
		}
	}
	cur, _ := jobs.Get(ctx, "img-job-1")
	if cur.Image == nil || cur.Image.Phase != MediaPhaseDownloadFailed || !cur.Image.CanRetryDownload {
		t.Fatalf("expected download_failed with canRetryDownload=true, got %+v", cur.Image)
	}

	// Allow download to succeed and invoke RetryDownload (no re-POST to /images/generations).
	dlFailMu.Lock()
	failDownload = false
	dlFailMu.Unlock()
	if _, err := jobs.RetryDownload(ctx, "img-job-1"); err != nil {
		t.Fatalf("RetryDownload: %v", err)
	}

	select {
	case ann := <-annCh:
		if ann.SendKey != "media:img-job-1" || ann.Channel != "general" || len(ann.Attachments) != 1 {
			t.Fatalf("unexpected announcement: %+v", ann)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for image ready announcement")
	}

	// Verify URL is cleared after Ready.
	rec, _ := jobs.found(ctx, "img-job-1")
	if rec.Phase != PhaseReady || rec.URL != nil || rec.Attachment == nil {
		t.Fatalf("expected ready with cleared URL and kept attachment, got phase=%s url=%v att=%v", rec.Phase, rec.URL, rec.Attachment)
	}
}

func TestSpeechClaimGoneCancelsAsynchronously(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	host := NewFakeMediaHost(dir, NewManualClock(1_700_000_000_000), nil, nil)
	jobs, err := OpenWithHost(ctx, host)
	if err != nil {
		t.Fatalf("OpenWithHost: %v", err)
	}
	defer jobs.Close()

	tr := true
	jobID := "speech-drop-1"
	req := MediaSpeechRequest{
		ID:         jobID,
		Text:       "hello",
		Voice:      "alloy",
		Format:     MediaAudioFormatPCM,
		Connection: "moss",
		Revision:   1,
		Streaming:  &tr,
	}
	rec := newRecord(Ask{Kind: "speech", Speech: &req}, UserSource(), "moss", 1, "moss-tts-1.5-flash", "fp", 1_700_000_000_000)
	rec.Phase = PhaseGenerating
	row, _ := rec.toRow()
	_, _, err = host.AdmitMediaJob(ctx, jobID, ActivePhaseStrings, maxAdmittedJobs, func(_ *MediaJobRow) (AdmitOutcome, error) {
		return AdmitOutcome{AdmitRow: &row}, nil
	})
	if err != nil {
		t.Fatalf("AdmitMediaJob: %v", err)
	}
	ch := make(chan SpeechStreamEventPayload, 16)
	jobs.streamsMu.Lock()
	jobs.streams[jobID] = &speechStreamSlot{tx: ch, rx: ch}
	jobs.streamsMu.Unlock()

	claim, err := jobs.Claim(jobID)
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}

	// Hold host.WriteGate to prove claim.Gone() returns immediately without blocking!
	host.WriteGate.Lock()
	claim.Gone()
	jobs.streamsMu.Lock()
	_, stillPresent := jobs.streams[jobID]
	jobs.streamsMu.Unlock()
	if stillPresent {
		host.WriteGate.Unlock()
		t.Fatalf("stream slot should be removed synchronously")
	}
	host.WriteGate.Unlock()

	cancelTimer := time.NewTimer(3 * time.Second)
	defer cancelTimer.Stop()
	cancelTicker := time.NewTicker(5 * time.Millisecond)
	defer cancelTicker.Stop()
	for {
		r, _ := jobs.found(ctx, jobID)
		if r.Phase == PhaseCanceled {
			return
		}
		select {
		case <-cancelTimer.C:
			t.Fatalf("SpeechClaim.Gone did not cancel job asynchronously")
		case <-cancelTicker.C:
		}
	}
}

func TestLibraryIdempotentRecordRemoveAndWorkspaceConfinement(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	host := NewFakeMediaHost(dir, NewManualClock(1_700_000_000_000), nil, nil)
	att, err := host.KeepAttachment(ctx, []byte("image-bytes"), "image.png", "image/png")
	if err != nil {
		t.Fatalf("KeepAttachment: %v", err)
	}
	job := MediaJob{
		Kind: "image",
		Image: &MediaImageJob{
			Kind:       "image",
			ID:         "job-1",
			Prompt:     "p",
			Model:      "m",
			Connection: "c",
			Revision:   1,
			Source:     UserSource(),
			Phase:      MediaPhaseReady,
			Attachment: &att,
			CreatedAt:  1,
			UpdatedAt:  2,
		},
	}

	lib := OpenLibrary(host, nil)
	if err := lib.RecordMade(ctx, []MediaJob{job}); err != nil {
		t.Fatalf("RecordMade 1: %v", err)
	}
	if err := lib.RecordMade(ctx, []MediaJob{job}); err != nil {
		t.Fatalf("RecordMade 2: %v", err)
	}
	item, err := lib.found(ctx, att.ID)
	if err != nil || item.Origin.Kind != LibraryOriginGenerated || item.Origin.Job != "job-1" {
		t.Fatalf("unexpected library item: %+v, %v", item, err)
	}

	if err := lib.Remove(ctx, att.ID); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	lib.Close()

	// Reopen and replay RecordMade: removed item stays removed, attachment bytes remain intact.
	lib2 := OpenLibrary(host, nil)
	defer lib2.Close()
	if err := lib2.RecordMade(ctx, []MediaJob{job}); err != nil {
		t.Fatalf("RecordMade after reopen: %v", err)
	}
	if _, err := lib2.found(ctx, att.ID); err == nil {
		t.Fatalf("removed item reappeared after reopen")
	}
	raw, err := os.ReadFile(host.AttachmentPath(att.ID))
	if err != nil || string(raw) != "image-bytes" {
		t.Fatalf("attachment bytes should survive library removal: %q, %v", raw, err)
	}

	// Workspace path confinement blocks ../ escape and allows in-workspace file.
	workDir := filepath.Join(dir, "work")
	outsideFile := filepath.Join(dir, "secret.txt")
	insideFile := filepath.Join(workDir, "notes.txt")
	_ = os.MkdirAll(workDir, 0o755)
	_ = os.WriteFile(outsideFile, []byte("secret"), 0o600)
	_ = os.WriteFile(insideFile, []byte("hello workspace"), 0o600)

	escPath := "../secret.txt"
	if _, err := lib2.Add(ctx, LibraryAddRequest{Path: &escPath}, AddedByAgent("coder", nil, workDir)); err == nil {
		t.Fatalf("path traversal escape was allowed")
	}
	if err := os.Symlink(outsideFile, filepath.Join(workDir, "escape_link.txt")); err == nil {
		linkPath := "escape_link.txt"
		if _, err := lib2.Add(ctx, LibraryAddRequest{Path: &linkPath}, AddedByAgent("coder", nil, workDir)); err == nil {
			t.Fatalf("symlink escape was allowed")
		}
	}
	okPath := "notes.txt"
	added, err := lib2.Add(ctx, LibraryAddRequest{Path: &okPath}, AddedByAgent("coder", nil, workDir))
	if err != nil || added.Origin.Kind != LibraryOriginFetched || added.Attachment.Name != "notes.txt" {
		t.Fatalf("workspace Add failed: %+v, %v", added, err)
	}

	// Round-trip MediaJob JSON marshaling.
	rawJob, err := json.Marshal(job)
	if err != nil {
		t.Fatalf("Marshal MediaJob: %v", err)
	}
	var decoded MediaJob
	if err := json.Unmarshal(rawJob, &decoded); err != nil || decoded.Image == nil || decoded.Image.ID != "job-1" {
		t.Fatalf("Unmarshal MediaJob failed: %+v, %v", decoded, err)
	}
}

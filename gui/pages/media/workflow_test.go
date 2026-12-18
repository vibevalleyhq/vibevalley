package media

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	myi18n "github.com/egoist/mygo/i18n"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type mediaFixture struct {
	bundle       protocol.SliceBundle
	items        []protocol.LibraryItem
	calls        map[string][]json.RawMessage
	failDownload bool
	inputKind    protocol.MediaInputKind
	inputMime    string
}

func (m *mediaFixture) SnapshotBundle() protocol.SliceBundle { return m.bundle }
func (m *mediaFixture) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}
func (m *mediaFixture) Call(_ context.Context, op string, data json.RawMessage) (bridge.CallReply, error) {
	m.calls[op] = append(m.calls[op], slices.Clone(data))
	var out any
	switch op {
	case protocol.EndpointLibraryItemList.Op():
		out = m.items
	case protocol.EndpointLibraryItemDelete.Op():
		m.items = nil
	case protocol.EndpointLibraryItemAdd.Op():
		item := protocol.LibraryItem{Origin: protocol.LibraryOriginUploaded(nil, nil), Attachment: protocol.Attachment{Id: "att-image", Name: "河岸.png", Type: "image/png"}}
		m.items = []protocol.LibraryItem{item}
		out = item
	case protocol.EndpointAttachmentImportPath.Op():
		out = protocol.Attachment{Id: "att-recording", Type: "audio/wav", Name: "访谈.wav"}
	case protocol.EndpointMediaInputAdopt.Op():
		out = protocol.MediaInput{Id: "verified-input", Kind: m.inputKind, Mime: m.inputMime, Phase: protocol.MediaInputPhaseReady}
	case protocol.EndpointProviderGet.Op():
		out = protocol.ProviderStatus{Chat: protocol.ReadinessReady(), Revision: 9, Transcription: &protocol.ProviderBinding{Connection: "selected", Model: "test"}}
	case protocol.EndpointMediaJobDownload.Op():
		if m.failDownload {
			return bridge.CallReply{}, errors.New("HTTP 503")
		}
	}
	payload, err := json.Marshal(out)
	return bridge.CallReply{Payload: payload}, err
}
func (m *mediaFixture) requests(ep protocol.EndpointId) []json.RawMessage { return m.calls[ep.Op()] }

func workflowPage(t *testing.T, withJobs bool) (*Page, *shell.Shell, *mediaFixture, *myui.Tester) {
	t.Helper()
	prev := myi18n.Locale()
	myi18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { myi18n.SetLocaleFunc(func() string { return prev }) })
	tr := &mediaFixture{calls: make(map[string][]json.RawMessage), inputKind: protocol.MediaInputKindAudio, inputMime: "audio/wav"}
	team, other := "发布协作", "设计讨论"
	tr.bundle.Collab = protocol.CollabSlice{Seq: 1, Chat: &protocol.Chat{Channels: []protocol.Channel{{Id: "design", Name: &other, Type: protocol.ChannelTypeChannel}, {Id: "release", Name: &team, Type: protocol.ChannelTypeChannel}}}}
	if withJobs {
		att := protocol.Attachment{Id: "att-image", Name: "河岸.png", Type: "image/png"}
		tr.items = []protocol.LibraryItem{{Attachment: att, Origin: protocol.LibraryOriginUploaded(nil, nil)}}
		jobs := []protocol.MediaJob{
			protocol.NewMediaJobImage(protocol.MediaImageJob{Kind: protocol.MediaImageJobKindImage, Id: "image-job", Model: "gpt-image-1", Connection: "openai", Prompt: "水乡黄昏 · 产品发布页插图", Phase: protocol.MediaPhaseReady, Attachment: &att, Source: protocol.MediaSourceUser()}),
			protocol.NewMediaJobSpeech(protocol.MediaSpeechJob{Kind: protocol.MediaSpeechJobKindSpeech, Id: "speech-job", Model: "tts-1", Connection: "openai", Prompt: "每日站会旁白", Phase: protocol.MediaPhaseDownloadFailed, Problem: "HTTP 503 upstream timeout", CanRetryDownload: true, Source: protocol.MediaSourceUser()}),
		}
		tr.bundle.Ops = protocol.OpsSlice{Seq: 1, Media: &jobs}
	}
	tr.bundle.Seq = 1
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatal(err)
	}
	b.SetStatus(bridge.ConnReady, "")
	s := shell.NewShell(b, platform.NewHost(), false)
	s.Locale = protocol.LocaleZh
	pg := New()
	s.ReactiveMainView = true
	s.RenderMainView = pg.Render
	s.Navigate("/media")
	tt := myui.NewTester(s.View, 1440, 900)
	t.Cleanup(func() { tt.Close(); s.Close(); b.Close() })
	tt.Frame()
	tt.Frame()
	return pg, s, tr, tt
}
func jobClick(t *testing.T, tt *myui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	tt.Frame()
}
func checkMediaReads(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatalf("untracked %v or static %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestMediaEmptyStudioAndImageConfirmation(t *testing.T) {
	pg, _, tr, tt := workflowPage(t, false)
	jobClick(t, tt, "media-empty-import")
	if _, ok := tt.Find("media-input-path"); !ok {
		t.Fatal("missing import field")
	}
	jobClick(t, tt, locales.CommonClose())
	jobClick(t, tt, "media-empty-image")
	tt.Resize(660, 680)
	tt.Frame()
	for _, label := range []string{"media-voice", "media-input-path", "media-consent"} {
		if _, ok := tt.Find(label); ok {
			t.Fatal("unrelated field", label)
		}
	}
	pg.PromptInput.Set("   ")
	tt.Frame()
	_ = tt.Click("media-submit")
	jobClick(t, tt, locales.MediaExample())
	if len(tr.requests(protocol.EndpointMediaImageCreate)) != 0 || pg.PromptInput.Peek() == "" {
		t.Fatal("example must require explicit submission")
	}
	jobClick(t, tt, "media-submit")
	calls := tr.requests(protocol.EndpointMediaImageCreate)
	var req protocol.MediaImageRequest
	if len(calls) != 1 || json.Unmarshal(calls[0], &req) != nil || req.Prompt != pg.PromptInput.Peek() {
		t.Fatal("submitted prompt mismatch")
	}
	checkMediaReads(t, tt)
}

func TestMediaTranscriptionRequiresSelectedAudioAndConsent(t *testing.T) {
	pg, _, tr, tt := workflowPage(t, false)
	jobClick(t, tt, "media-empty-image")
	jobClick(t, tt, locales.MediaTaskType())
	jobClick(t, tt, locales.MediaTranscribe())
	_ = tt.Click("media-submit")
	pg.PathInput.Set("/example/other.wav")
	tt.Frame()
	jobClick(t, tt, "media-consent")
	pg.PathInput.Set("/example/访谈.wav")
	tt.Frame()
	_ = tt.Click("media-submit")
	if len(tr.requests(protocol.EndpointMediaTranscriptionCreate)) != 0 || len(tr.requests(protocol.EndpointAttachmentImportPath)) != 0 || !tt.HasText("访谈.wav") {
		t.Fatal("missing file preview or stale consent allowed an upload")
	}
	jobClick(t, tt, "media-consent")
	jobClick(t, tt, "media-submit")
	calls := tr.requests(protocol.EndpointMediaTranscriptionCreate)
	var req protocol.MediaTranscriptionRequest
	if len(calls) != 1 || json.Unmarshal(calls[0], &req) != nil || req.Input != "verified-input" || req.Connection != "selected" || req.Revision != 9 {
		t.Fatal("not submitted with adopted media and active binding", pg.LastStatus)
	}
	if len(tr.items) != 0 {
		t.Fatal("recording was silently added to library")
	}
	tr.inputMime = "text/plain"
	pg.PathInput.Set("/example/other.txt")
	tt.Frame()
	jobClick(t, tt, "media-consent")
	jobClick(t, tt, "media-submit")
	if len(tr.requests(protocol.EndpointMediaTranscriptionCreate)) != 1 {
		t.Fatal("non-audio MIME submitted as a recording")
	}
	tr.inputMime = "audio/wav"
	tr.inputKind = protocol.MediaInputKindImage
	pg.PathInput.Set("/example/other.png")
	tt.Frame()
	jobClick(t, tt, "media-consent")
	jobClick(t, tt, "media-submit")
	if len(tr.requests(protocol.EndpointMediaTranscriptionCreate)) != 1 {
		t.Fatal("non-audio input submitted")
	}
	checkMediaReads(t, tt)
}

func TestMediaActionsRecipientsAndRemoval(t *testing.T) {
	_, _, tr, tt := workflowPage(t, true)
	for _, action := range []string{locales.MediaCancelJob(), locales.MediaCleanupAudio(), locales.MediaResumeSpeech(), locales.MediaResumeAudio()} {
		if tt.HasText(action) {
			t.Fatal("unrelated action", action)
		}
	}
	pick := func() {
		jobClick(t, tt, locales.MediaShareToChannel())
		jobClick(t, tt, locales.ShareChooseChannel())
		jobClick(t, tt, "#发布协作")
	}
	pick()
	jobClick(t, tt, locales.CommonCancel())
	if len(tr.requests(protocol.EndpointChannelMessageSend)) > 0 {
		t.Fatal("sent before confirmation")
	}
	pick()
	jobClick(t, tt, locales.ShareSendTo("发布协作"))
	sends := tr.requests(protocol.EndpointChannelMessageSend)
	var req protocol.SayRequest
	if len(sends) != 1 || json.Unmarshal(sends[0], &req) != nil || req.Id != "release" || req.Attachments == nil || !slices.Equal(*req.Attachments, []string{"att-image"}) {
		t.Fatal("wrong share recipient or attachment")
	}
	if req.SendKey == nil || *req.SendKey == "" {
		t.Fatal("missing media share send key")
	}
	jobClick(t, tt, locales.MediaRemoveTitle())
	if !tt.HasText(locales.MediaRemoveScope()) || len(tr.requests(protocol.EndpointLibraryItemDelete)) != 0 {
		t.Fatal("missing removal scope")
	}
	jobClick(t, tt, locales.MediaConfirmRemove())
	deletes := tr.requests(protocol.EndpointLibraryItemDelete)
	var remove protocol.LibraryItemDeleteInput
	if len(deletes) != 1 || json.Unmarshal(deletes[0], &remove) != nil || remove.Id != "att-image" {
		t.Fatal("incorrect removal target")
	}
	jobClick(t, tt, locales.NotesUndo())
	if len(tr.items) != 1 || !tt.HasText(locales.MediaRemoveTitle()) {
		t.Fatal("undo did not restore membership")
	}
	checkMediaReads(t, tt)
}

func TestMediaRetryDoesNotRegenerate(t *testing.T) {
	_, s, tr, tt := workflowPage(t, true)
	jobClick(t, tt, "media-card-speech-job")
	tr.failDownload = true
	jobClick(t, tt, locales.MediaTryDownload())
	if !tt.HasText(locales.MediaDownloadUnavailable()) {
		t.Fatal("missing retry status")
	}
	tr.failDownload = false
	jobClick(t, tt, locales.MediaTryDownload())
	jobs := slices.Clone(*tr.bundle.Ops.Media)
	job := *jobs[1].Speech
	job.Phase = protocol.MediaPhaseReady
	job.Problem = ""
	job.CanRetryDownload = false
	jobs[1] = protocol.NewMediaJobSpeech(job)
	s.Bridge.ApplyBundle(protocol.SliceMaskOps, protocol.SliceBundle{Seq: 2, Ops: protocol.OpsSlice{Seq: 2, Media: &jobs}})
	s.MarkDirty()
	tt.Frame()
	tt.Frame()
	calls := tr.requests(protocol.EndpointMediaJobDownload)
	if len(calls) != 2 || len(tr.requests(protocol.EndpointMediaSpeechCreate)) != 0 || tt.HasText(locales.MediaTryDownload()) || tt.HasText(locales.MediaActionFailed()) {
		t.Fatal("retry created a job or retained failure")
	}
	for _, data := range calls {
		var req protocol.MediaJobRequest
		if json.Unmarshal(data, &req) != nil || req.Id != "speech-job" {
			t.Fatal("wrong retry target")
		}
	}
	checkMediaReads(t, tt)
}

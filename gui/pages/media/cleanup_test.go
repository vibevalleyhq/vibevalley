package media

import (
	"context"
	"encoding/json"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type cleanupFixture struct {
	*mediaFixture
	preview       protocol.Preview
	audio         protocol.MediaAudioJob
	understanding protocol.MediaUnderstandingJob
}

func (f *cleanupFixture) Call(ctx context.Context, op string, data json.RawMessage) (bridge.CallReply, error) {
	var payload []byte
	var err error
	switch op {
	case protocol.OpMediaAudioPreviewCleanup.Op(), protocol.OpMediaJobPreviewRelease.Op():
		payload, err = json.Marshal(f.preview)
	case protocol.OpMediaAudioCleanup.Op():
		payload, err = json.Marshal(f.audio)
	case protocol.OpMediaUnderstandingCleanup.Op():
		payload, err = json.Marshal(f.understanding)
	default:
		return f.mediaFixture.Call(ctx, op, data)
	}
	f.calls[op] = append(f.calls[op], data)
	return bridge.CallReply{Payload: payload}, err
}

func TestMediaPreviewAndCleanupOutcomes(t *testing.T) {
	pg, s, tr, tt := workflowPage(t, false)
	f := &cleanupFixture{mediaFixture: tr,
		audio: protocol.MediaAudioJob{
			Kind:                 protocol.MediaAudioJobKindTranscription,
			TranscriptionRequest: &protocol.MediaTranscriptionRequest{Id: "recording", Input: "source"},
			MediaAudioJobBase:    protocol.MediaAudioJobBase{Id: "recording", Prompt: "audio", Source: protocol.MediaSourceUser(), Phase: protocol.MediaPhaseReady, CanCleanup: true, CanRelease: true},
		},
		understanding: protocol.MediaUnderstandingJob{Kind: protocol.MediaUnderstandingJobKindUnderstanding, Id: "analysis", Source: protocol.MediaSourceUser(), Prompt: "analysis", Phase: protocol.MediaUnderstandingPhaseReady, CanCleanup: true, Cleanup: protocol.MediaCleanupBlocked},
	}
	jobs := []protocol.MediaJob{protocol.NewMediaJobAudio(f.audio), protocol.NewMediaJobUnderstanding(f.understanding)}
	tr.bundle.Seq = 2
	tr.bundle.Ops = protocol.OpsSlice{Seq: 2, Media: &jobs}
	if err := s.Bridge.AttachEmbedded(f); err != nil {
		t.Fatal(err)
	}
	s.BumpSlice(protocol.SliceMaskAll)
	s.Bump()
	tt.Frame()
	tt.Frame()
	f.preview.Does = []string{"Delete remote recording", "Keep local copy"}
	jobClick(t, tt, locales.MediaPreviewAudioCleanup())
	for _, line := range f.preview.Does {
		if !tt.HasText(line) {
			t.Fatalf("missing preview effect %q in %v", line, tt.Texts())
		}
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	f.preview.Does = []string{}
	jobClick(t, tt, locales.MediaPreviewRelease())
	if !tt.HasText(locales.MediaPreviewNoChange()) || len(f.requests(protocol.OpMediaAudioCleanup.ID())) != 0 || len(f.requests(protocol.OpMediaJobRelease.ID())) != 0 {
		t.Fatal("preview did not describe the empty result or ran an action")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	expect := func(label string, failed bool) {
		t.Helper()
		if pg.failed != failed || pg.busy.Peek() || !tt.HasText(label) {
			t.Fatalf("expected %q failed=%v, got %q failed=%v", label, failed, pg.LastStatus, pg.failed)
		}
	}
	jobClick(t, tt, locales.MediaCleanupAudio())
	expect(locales.MediaCleanupNotConfirmed(), true)
	f.audio.CanCleanup = false
	f.audio.Problem = "remote audio cleanup is pending"
	jobClick(t, tt, locales.MediaCleanupAudio())
	expect(locales.MediaCleanupNotConfirmed(), true)
	f.audio.Problem = ""
	jobClick(t, tt, locales.MediaCleanupAudio())
	expect(locales.MediaAudioCleanedUp(), false)

	jobClick(t, tt, "media-card-analysis")
	for _, state := range []protocol.MediaCleanup{protocol.MediaCleanupBlocked, protocol.MediaCleanupUnknown, protocol.MediaCleanupPending, protocol.MediaCleanupRunning} {
		f.understanding.Cleanup = state
		f.understanding.CanCleanup = state == protocol.MediaCleanupBlocked
		jobClick(t, tt, locales.MediaCleanupUnderstanding())
		expect(locales.MediaCleanupNotConfirmed(), true)
	}
	f.understanding.Cleanup = protocol.MediaCleanupDone
	jobClick(t, tt, locales.MediaCleanupUnderstanding())
	expect(locales.MediaUnderstandingCleanedUp(), false)
	checkMediaReads(t, tt)
}

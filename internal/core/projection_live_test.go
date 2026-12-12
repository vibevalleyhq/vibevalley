package core

import (
	"slices"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestProjectLiveSessionViewVsSessionViewOfContracts(t *testing.T) {
	ctxUsed := int64(42000)
	subj := protocol.SessionSubjectWorkspace("repo-sub")
	sess := protocol.Session{
		Id:         "sess-live-1",
		Controller: protocol.SessionControllerUser,
		Subject:    &subj,
		Name:       "Live Worker",
		Runtime:    "codex",
		Policy:     protocol.ExecutionPolicyDirectCwd(nil, protocol.SessionPermissionModeReadOnly),
		Bindings: []protocol.ContextRef{
			protocol.ContextRefProject("proj-1"),
			protocol.ContextRefRepository("repo-a"),
			protocol.ContextRefRepository("repo-b"),
		},
		Telemetry: &protocol.SessionTelemetry{
			InputTokens:  500,
			OutputTokens: 200,
			ContextUsed:  &ctxUsed,
		},
		Phase: protocol.NewPhaseDone(),
	}

	liveView := ProjectLiveSessionView(sess)
	if liveView.ProjectId == nil || *liveView.ProjectId != "proj-1" {
		t.Fatalf("ProjectId = %v, want proj-1", liveView.ProjectId)
	}
	if !slices.Equal(liveView.Repositories, []string{"repo-a", "repo-b", "repo-sub"}) {
		t.Fatalf("Repositories = %v, want [repo-a repo-b repo-sub]", liveView.Repositories)
	}
	if liveView.Repo == nil || *liveView.Repo != "repo-a" {
		t.Fatalf("Repo = %v, want repo-a", liveView.Repo)
	}
	if liveView.PhaseText != "done" {
		t.Fatalf("PhaseText = %q, want literal \"done\"", liveView.PhaseText)
	}
	// ProjectLiveSessionView populates ProjectId, Repositories, and raw tag PhaseText ("done"),
	// whereas SessionViewOf omits ProjectId/Repositories and formats PhaseText via localized phaseWords.
	if liveView.Telemetry == nil || liveView.Telemetry.ContextUsed == nil || *liveView.Telemetry.ContextUsed != 42000 {
		t.Fatalf("expected verbatim Telemetry.ContextUsed=42000, got %+v", liveView.Telemetry)
	}
	goldenView := SessionViewOf(sess, nil)
	if goldenView.ProjectId != nil || len(goldenView.Repositories) != 0 || goldenView.PhaseText == "done" {
		t.Fatalf("expected SessionViewOf to omit ProjectId/Repositories and localize PhaseText, got ProjectId=%v Repos=%v PhaseText=%q", goldenView.ProjectId, goldenView.Repositories, goldenView.PhaseText)
	}
}

func TestProjectOpsMediaSummaryOrderEmptyAndUnderstandingPhases(t *testing.T) {
	empty := ProjectOpsMediaSummary(nil)
	if empty.ActiveCount != 0 || empty.ActiveIds == nil || len(empty.ActiveIds) != 0 {
		t.Fatalf("expected non-nil empty ActiveIds on nil input, got %#v", empty)
	}

	jobs := []protocol.MediaJob{
		protocol.NewMediaJobUnderstanding(protocol.MediaUnderstandingJob{
			Kind:  protocol.MediaUnderstandingJobKindUnderstanding,
			Id:    "u-uploading",
			Phase: protocol.MediaUnderstandingPhaseUploading,
		}),
		protocol.NewMediaJobUnderstanding(protocol.MediaUnderstandingJob{
			Kind:  protocol.MediaUnderstandingJobKindUnderstanding,
			Id:    "u-authorized",
			Phase: protocol.MediaUnderstandingPhaseAuthorized,
		}),
		protocol.NewMediaJobImage(protocol.MediaImageJob{
			Kind:  protocol.MediaImageJobKindImage,
			Id:    "img-generating",
			Phase: protocol.MediaPhaseGenerating,
		}),
		protocol.NewMediaJobSpeech(protocol.MediaSpeechJob{
			Kind:  protocol.MediaSpeechJobKindSpeech,
			Id:    "sp-done",
			Phase: protocol.MediaPhaseReady,
		}),
	}

	liveOps := ProjectOpsMediaSummary(jobs)
	wantLive := []string{"u-uploading", "u-authorized", "img-generating"}
	if liveOps.ActiveCount != 3 || !slices.Equal(liveOps.ActiveIds, wantLive) {
		t.Fatalf("ProjectOpsMediaSummary = %+v, want %v", liveOps, wantLive)
	}

	// MediaSummaryOf remains unchanged for SpaceState goldens (excludes understanding).
	goldenOps := MediaSummaryOf(jobs)
	if goldenOps.ActiveCount != 1 || !slices.Equal(goldenOps.ActiveIds, []string{"img-generating"}) {
		t.Fatalf("MediaSummaryOf = %+v, want [img-generating]", goldenOps)
	}
}

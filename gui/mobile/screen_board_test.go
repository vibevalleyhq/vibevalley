package mobile

import (
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestMobileBoardInspectorSheetMetadataAndAcceptance(t *testing.T) {
	a := NewApp(Options{
		ConfigDir: t.TempDir(),
		PostUI:    func(fn func()) { fn() },
	})
	defer a.Close()

	repo := "vibevalley"
	agent := "codex"
	start := protocol.JsNumber(time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC).UnixMilli())
	due := protocol.JsNumber(time.Date(2026, time.May, 18, 0, 0, 0, 0, time.UTC).UnixMilli())
	iss := protocol.NewIssue("iss-m1", 201, "Polish mobile board inspector", 1_700_000_000_000)
	iss.Status = protocol.IssueStatusInProgress
	iss.Repo = &repo
	iss.Owner = &protocol.ActorRef{Kind: protocol.ActorRefKindAgent, Id: agent}
	iss.Tags = []string{"mobile", "board"}
	iss.StartAt = &start
	iss.DueAt = &due
	iss.Description = "## Summary\n- [x] Render acceptance mark"
	iss.Acceptance = &protocol.AcceptanceProgress{Passed: 2, Failed: 1, NotApplicable: 1, Pending: 0, Total: 4}
	since := time.Now().Add(-2 * time.Minute).UnixMilli()
	iss.Stage = protocol.IssueStage{State: protocol.IssueStageKindWorking, Since: &since}
	sum := "Mobile delivery verified"
	iss.DeliveryReceipt = &protocol.DeliveryReceipt{
		Kind:   protocol.DeliveryReceiptKindCommit,
		Commit: &protocol.DeliveryReceiptCommit{Sha: "deadbeef1234", Summary: &sum},
	}
	iss.Answer = &protocol.IssueAnswer{Conclusion: "Ready to ship on iOS."}

	a.Store.Bridge.SetStatus(bridge.ConnReady, "")
	a.Store.Bridge.ApplyBundle(protocol.SliceMaskAll, protocol.SliceBundle{
		Seq: 1,
		Board: protocol.BoardSlice{
			Seq:    1,
			Issues: []protocol.Issue{iss},
		},
	})
	a.Store.SyncSignalsFromBridge(protocol.SliceMaskBoard)

	tt := myui.NewTester(a.View, 390, 844)
	defer tt.Close()
	tt.Frame()

	a.OpenIssue(iss.Id)
	tt.Advance(300 * time.Millisecond)

	for _, lbl := range []string{
		"mobile-issue-detail",
		"mobile-issue-meta",
		"mobile-issue-assignee",
		"mobile-issue-dates",
		"mobile-issue-tags",
		"issue-live-hero",
		"mobile-issue-acceptance",
		"delivery-receipt",
		"mobile-issue-answer",
		"mobile-issue-body-preview",
	} {
		if _, ok := tt.Find(lbl); !ok {
			t.Fatalf("expected mobile inspector element %q to render", lbl)
		}
	}
	if len(tt.Untracked()) != 0 {
		t.Fatalf("expected zero untracked reads, got %v", tt.Untracked())
	}
	if len(tt.StaticEffects()) != 0 {
		t.Fatalf("expected zero static effects, got %v", tt.StaticEffects())
	}
}

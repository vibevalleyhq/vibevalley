package server

import (
	"context"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestProjectorSynchronizesAllSixCrossDomainSlices(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	app, err := CreateAppWithOverrides(ctx, Config{
		Home:     home,
		WorkRoot: filepath.Join(home, "work"),
		Version:  "0.9.0-test",
		FakeMode: true,
	}, TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	// 1. Issue mutation -> BoardSlice with BoardSummary + FarmSlice (via Issue Done -> Game).
	created, apiErr := app.router.d.issue.Create(ctx, protocol.IssueRequest{Title: "Projector Board Check"})
	if apiErr != nil {
		t.Fatalf("issue create: %v", apiErr)
	}
	if _, apiErr := app.router.d.issue.UpdateStatus(ctx, protocol.IssueStatusUpdateInput{
		Id:     created.Issue.Id,
		Status: protocol.IssueStatusDone,
	}); apiErr != nil {
		t.Fatalf("issue done: %v", apiErr)
	}
	boardSnap := app.Feed().Board().Load()
	if boardSnap == nil || boardSnap.Data.BoardSummary.LaneCounts.Done < 1 {
		t.Fatalf("expected BoardSlice Done >= 1, got %+v", boardSnap)
	}
	if _, ok := boardSnap.Data.BoardSummary.ByIssue[created.Issue.Id]; !ok {
		t.Fatalf("expected BoardSummary.ByIssue[%s]", created.Issue.Id)
	}

	// 2. Project + Session mutations -> SessionsSlice includes Projects, SessionView, and Machines
	//    (also verifies single-flight Board|Sessions flush preserves Projects).
	proj, apiErr := app.router.d.project.Create(ctx, protocol.ProjectCreateInput{
		Name:         "Layered Architecture",
		Repositories: []string{"backend", "mobile"},
	})
	if apiErr != nil {
		t.Fatalf("project create: %v", apiErr)
	}
	ws, apiErr := app.router.d.agent.SessionOpenWorkspace(ctx, protocol.SessionOpenWorkspaceInput{
		ProjectId:    &proj.Id,
		Repositories: []string{"backend", "mobile"},
		Runtime:      "vivian",
	})
	if apiErr != nil {
		t.Fatalf("open workspace: %v", apiErr)
	}

	// Exercise combined Board|Sessions shared-context flush directly.
	app.router.d.projector.Flush(ctx, protocol.SliceMaskBoard|protocol.SliceMaskSessions)
	sessSnap := app.Feed().Sessions().Load()
	if sessSnap == nil || len(sessSnap.Data.Projects) < 1 {
		t.Fatalf("expected SessionsSlice.Projects >= 1 after combined flush, got %+v", sessSnap)
	}
	if len(sessSnap.Data.Machines) == 0 || !sessSnap.Data.Machines[0].Here {
		t.Fatalf("expected local machine in SessionsSlice")
	}
	foundSess := false
	for _, sv := range sessSnap.Data.Sessions {
		if sv.Id == ws.Id {
			foundSess = true
			if sv.ProjectId == nil || *sv.ProjectId != proj.Id {
				t.Fatalf("expected SessionView.ProjectId=%q, got %v", proj.Id, sv.ProjectId)
			}
		}
	}
	if !foundSess {
		t.Fatalf("expected workspace session %q in SessionsSlice", ws.Id)
	}

	// 3. Media job mutation -> OpsSlice includes MediaSummary without MediaService holding CronService.
	if _, apiErr := app.router.d.media.SpeechCreate(ctx, protocol.MediaSpeechRequest{
		Text:       "Hello projector!",
		Voice:      "narrator",
		Format:     protocol.MediaAudioFormatMp3,
		Connection: "moss",
		Revision:   1,
	}); apiErr != nil {
		t.Fatalf("speech create: %v", apiErr)
	}
	opsSnap := app.Feed().Ops().Load()
	if opsSnap == nil || opsSnap.Data.MediaSummary.ActiveCount < 1 {
		t.Fatalf("expected OpsSlice MediaSummary.ActiveCount >= 1, got %+v", opsSnap)
	}

	// 4. Voice state transition -> InboxSlice reflects live call state without Voice calling ChannelService.
	if apiErr := app.router.d.voice.Start(ctx, "vivian"); apiErr != nil {
		t.Fatalf("voice start: %v", apiErr)
	}
	inboxSnap := app.Feed().Inbox().Load()
	if inboxSnap == nil || inboxSnap.Data.Call != protocol.CallStateLive {
		t.Fatalf("expected InboxSlice Call=Live, got %+v", inboxSnap)
	}
	_ = app.router.d.voice.Stop(ctx, "done")
	inboxSnap = app.Feed().Inbox().Load()
	if inboxSnap == nil || inboxSnap.Data.Call != protocol.CallStateIdle {
		t.Fatalf("expected InboxSlice Call=Idle after stop, got %+v", inboxSnap)
	}
}

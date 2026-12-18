package game

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestLiveFarmUsesBoardStagesWithoutInventingSessions(t *testing.T) {
	board := &protocol.BoardSlice{}
	view := protocol.FarmView{
		Level:       protocol.FarmLevel{Level: 3},
		Plays:       map[string]protocol.SessionPlayView{"played": {Station: 2}},
		Decorations: []protocol.YardDecoration{{Id: "lamp"}},
	}
	for stage, crop := range map[protocol.IssueStageKind]protocol.Crop{
		protocol.IssueStageKindDraft:     protocol.CropSeeded,
		protocol.IssueStageKindQueued:    protocol.CropSprout,
		protocol.IssueStageKindWorking:   protocol.CropLeafy,
		protocol.IssueStageKindReviewing: protocol.CropFlowering,
		protocol.IssueStageKindAsking:    protocol.CropDry,
		protocol.IssueStageKindStuck:     protocol.CropWithered,
	} {
		issue := protocol.NewIssue("i", 8, "Update navigation", 100)
		issue.Stage.State = stage
		board.Issues = []protocol.Issue{issue}
		ProjectLiveFarm(&view, board, nil)
		got := view.Plots["i"]
		if view.OpenIssues != 1 || len(view.Plots) != 1 || len(view.Workers) != 0 || got.Number != 8 || got.Title != issue.Title || got.Stage != stage || got.Crop != crop {
			t.Fatalf("stage %s: %+v", stage, view)
		}
	}
	issue := &board.Issues[0]
	issue.Stage.State = protocol.IssueStageKindWorking
	issue.Findings = []protocol.Finding{{Resolved: false}}
	ProjectLiveFarm(&view, board, nil)
	if plot := view.Plots["i"]; plot.Crop != protocol.CropWeeds || plot.Badge == nil || plot.Badge.Tone != protocol.BadgeToneBug {
		t.Fatalf("missing findings alert: %+v", plot)
	}
	issue.Status = protocol.IssueStatusDone
	ProjectLiveFarm(&view, board, nil)
	if view.OpenIssues != 0 || len(view.Plots) != 0 || view.Level.Level != 3 || view.Plays["played"].Station != 2 || view.Decorations[0].Id != "lamp" {
		t.Fatalf("closing the issue should only clear the scene: %+v", view)
	}
}

func TestLiveFarmPrioritizesVisibleWork(t *testing.T) {
	board := &protocol.BoardSlice{}
	for i := range 50 {
		board.Issues = append(board.Issues, protocol.NewIssue(strconv.Itoa(i), int64(i), "", 0))
	}
	board.Issues[0].Stage.State = protocol.IssueStageKindAsking
	board.Issues[1].Stage.State = protocol.IssueStageKindStuck
	board.Issues[2].Stage.State = protocol.IssueStageKindWorking
	board.Issues[3].Stage.State = protocol.IssueStageKindReviewing
	board.Issues[4].Stage.State = protocol.IssueStageKindQueued
	board.Issues[5].Priority = protocol.PriorityUrgent
	board.Issues[49].Status = protocol.IssueStatusCanceled
	board.Issues = append(board.Issues, board.Issues[4])
	var view protocol.FarmView
	ProjectLiveFarm(&view, board, nil)
	if view.OpenIssues != 49 || len(view.Plots) != MaxFarmStations {
		t.Fatalf("expected a full window onto 49 open issues, got %d / %d", len(view.Plots), view.OpenIssues)
	}
	for i := range 50 {
		_, present := view.Plots[strconv.Itoa(i)]
		if present != (i < 6 || i >= 31 && i < 49) {
			t.Fatalf("bad selection for %d: %v", i, present)
		}
	}
	slices.Reverse(board.Issues)
	var other protocol.FarmView
	ProjectLiveFarm(&other, board, nil)
	if !reflect.DeepEqual(view, other) {
		t.Fatal("row order changed the visible plots")
	}
}

func TestLiveFarmWorkerIdentityAndPrivacy(t *testing.T) {
	open := protocol.NewIssue("open", 3, "Visible", 0)
	open.Sessions = []string{"user", "closed-subject"}
	second := protocol.NewIssue("second", 4, "More", 0)
	second.Assignments = []protocol.Assignment{{Executions: []protocol.Execution{{Session: "assigned", Kind: protocol.ExecutionKindWorker}}}}
	closed := protocol.NewIssue("closed", 5, "Hidden", 0)
	closed.Status = protocol.IssueStatusDone
	board := &protocol.BoardSlice{Issues: []protocol.Issue{open, second, closed}}
	working := &protocol.PhaseWorkingView{Doing: protocol.DoingView{Action: protocol.SessionActionReadFile, Label: "secret filename"}}
	live := func(id string, c protocol.SessionController) protocol.SessionView {
		return protocol.SessionView{Id: id, Controller: c, Runtime: "runtime", Name: "secret title", Brief: "secret prompt", Phase: protocol.PhaseView{Tag: protocol.PhaseKindWorking, Working: working}}
	}
	boardWorker := live("worker", protocol.SessionControllerIssueBoard)
	boardWorker.Name = "Ada"
	subject := protocol.SessionSubjectIssue("open")
	boardWorker.Subject = &subject
	closedSubject := live("closed-subject", protocol.SessionControllerUser)
	stale := protocol.SessionSubjectIssue("closed")
	closedSubject.Subject = &stale
	reviewer := live("reviewer", protocol.SessionControllerUser)
	reviewer.Subject = &subject
	reviewer.Policy = protocol.ExecutionPolicyDirectCwd(nil, protocol.SessionPermissionModePlan)
	wait := live("wait", protocol.SessionControllerChannel)
	wait.Phase.Working = &protocol.PhaseWorkingView{Retry: &protocol.Retry{}, Doing: working.Doing}
	sessions := &protocol.SessionsSlice{Sessions: []protocol.SessionView{
		live("channel", protocol.SessionControllerChannel), live("free", protocol.SessionControllerUser),
		live("user", protocol.SessionControllerUser), live("assigned", protocol.SessionControllerUser),
		live("daemon", protocol.SessionControllerDaemon), boardWorker, closedSubject, reviewer, wait,
		{Id: "rest", Controller: protocol.SessionControllerIssueBoard, Phase: protocol.PhaseView{Tag: protocol.PhaseKindResting}},
	}}
	var view protocol.FarmView
	ProjectLiveFarm(&view, board, sessions)
	want := []protocol.FarmWorker{
		{SessionId: "assigned", IssueId: "second", Name: "runtime", Action: protocol.SessionActionReadFile},
		{SessionId: "user", IssueId: "open", Name: "runtime", Action: protocol.SessionActionReadFile},
		{SessionId: "worker", IssueId: "open", Name: "Ada", Action: protocol.SessionActionReadFile},
		{SessionId: "channel", Name: "runtime", Action: protocol.SessionActionReadFile},
		{SessionId: "wait", Name: "runtime", Action: protocol.SessionActionWait},
	}
	if !slices.Equal(view.Workers, want) {
		t.Fatalf("got %+v want %+v", view.Workers, want)
	}
	data, err := json.Marshal(view)
	if err != nil || bytes.Contains(data, []byte("secret")) || bytes.Contains(data, []byte("Hidden")) {
		t.Fatalf("scene exposed private session or closed issue details: %s %v", data, err)
	}
	slices.Reverse(sessions.Sessions)
	ProjectLiveFarm(&view, board, sessions)
	if !slices.Equal(view.Workers, want) {
		t.Fatal("row order changed visible workers")
	}
	ProjectLiveFarm(&view, nil, nil)
	if view.OpenIssues != 0 || len(view.Plots) != 0 || len(view.Workers) != 0 {
		t.Fatal("empty feed left stale workers or plots")
	}
}

func TestLiveFarmKeepsOffscreenWorkersUnambiguous(t *testing.T) {
	board := &protocol.BoardSlice{}
	sessions := &protocol.SessionsSlice{}
	for i := range MaxFarmStations + 1 {
		id := strconv.Itoa(i)
		issue := protocol.NewIssue("issue-"+id, int64(i), "Work", 0)
		issue.Sessions = []string{id, "ambiguous"}
		if i > 1 {
			issue.Stage.State = protocol.IssueStageKindAsking
		}
		board.Issues = append(board.Issues, issue)
	}
	for _, id := range []string{"0", "1", "ambiguous"} {
		sessions.Sessions = append(sessions.Sessions, protocol.SessionView{
			Id: id, Controller: protocol.SessionControllerUser, Runtime: "runtime",
			Phase: protocol.PhaseView{Tag: protocol.PhaseKindWorking, Working: &protocol.PhaseWorkingView{
				Doing: protocol.DoingView{Action: protocol.SessionActionEditFile},
			}},
		})
	}
	var view protocol.FarmView
	ProjectLiveFarm(&view, board, sessions)
	if len(view.Workers) != 2 || view.Workers[0].IssueId != "issue-1" || view.Workers[1].IssueId != "issue-0" {
		t.Fatalf("expected visible worker followed by offscreen worker, got %+v", view.Workers)
	}
	if got := view.Plots["issue-1"]; got.Stage != protocol.IssueStageKindDraft {
		t.Fatalf("a session update must not change the board stage: %+v", got)
	}
	if _, shown := view.Plots["issue-0"]; shown {
		t.Fatal("unexpected extra bed")
	}
}

func TestLiveFarmPromotesOlderActiveDraft(t *testing.T) {
	board := &protocol.BoardSlice{}
	for i := range 30 {
		board.Issues = append(board.Issues, protocol.NewIssue(strconv.Itoa(i), int64(i), "", 0))
	}
	subject := protocol.SessionSubjectIssue("0")
	sessions := &protocol.SessionsSlice{Sessions: []protocol.SessionView{{
		Id: "s", Controller: protocol.SessionControllerUser, Subject: &subject,
		Phase: protocol.PhaseView{Tag: protocol.PhaseKindWorking, Working: &protocol.PhaseWorkingView{}},
	}}}
	var view protocol.FarmView
	ProjectLiveFarm(&view, board, nil)
	if _, ok := view.Plots["0"]; ok {
		t.Fatal("old draft unexpectedly visible")
	}
	ProjectLiveFarm(&view, board, sessions)
	if view.Plots["0"].Stage != protocol.IssueStageKindDraft || len(view.Workers) != 1 {
		t.Fatal("active draft was hidden or promoted to a different stage")
	}
}

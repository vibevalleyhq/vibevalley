package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

func TestProjectorFarmFollowsIssuesSessionsAndShop(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx := t.Context()
	d, bridge := app.router.d, app.InProc()
	updates, stop, ok := bridge.SubscribeSlice(protocol.SliceKindFarm)
	if !ok {
		t.Fatal("farm subscription unavailable")
	}
	defer stop()
	initial := bridge.Farm()
	if len(initial.Data.View.Plots) != 0 || len(initial.Data.View.Workers) != 0 {
		t.Fatal("unexpected scene in a new workspace")
	}
	created, err := d.issue.Create(ctx, protocol.IssueRequest{Title: "Validate batch edits"})
	if err != nil {
		t.Fatal(err)
	}
	app.Feed().FlushPendingSync(ctx)
	select {
	case <-updates:
	default:
		t.Fatal("issue create did not notify farm subscribers")
	}
	issue := created.Issue
	draft := bridge.Farm()
	plot := draft.Data.View.Plots[issue.Id]
	if draft.Seq <= initial.Seq || draft.Data.View.OpenIssues != 1 || plot.Title != issue.Title || plot.Number != issue.Number || plot.Crop != protocol.CropSeeded {
		t.Fatalf("missing draft: %+v", draft.Data.View)
	}

	worker := protocol.NewSession("board-worker", protocol.SessionControllerIssueBoard, "Lin", "codex", protocol.ExecutionPolicySandboxDir(), 1)
	worker.Subject = new(protocol.SessionSubjectIssue(issue.Id))
	worker.Phase = protocol.NewPhaseWorking(2, protocol.SessionActionEditFile, "input omitted from scene")
	put := func() {
		t.Helper()
		if err := app.SQL().Session.Put(ctx, &worker, false); err != nil {
			t.Fatal(err)
		}
		d.projector.Flush(ctx, protocol.SliceMaskSessions)
	}
	put()
	working := bridge.Farm()
	want := protocol.FarmWorker{SessionId: worker.Id, IssueId: issue.Id, Name: worker.Name, Action: protocol.SessionActionEditFile}
	if working.Seq <= draft.Seq || len(working.Data.View.Workers) != 1 || working.Data.View.Workers[0] != want {
		t.Fatalf("missing live worker: %+v", working.Data.View)
	}
	worker.Phase.Working.Doing.Label = "another tool label"
	put()
	if bridge.Farm() != working {
		t.Fatal("private tool labels must not republish the scene")
	}
	worker.Phase.Working.Doing.Action = protocol.SessionActionRunCommand
	put()
	commands := bridge.Farm()
	if commands.Seq <= working.Seq || len(commands.Data.View.Workers) != 1 || commands.Data.View.Workers[0].Action != protocol.SessionActionRunCommand {
		t.Fatal("tool change did not reach farm")
	}
	if _, err := d.game.ShopBuy(ctx, protocol.ShopPurchaseRequest{Id: "lantern-jiangnan"}); err != nil {
		t.Fatal(err)
	}
	app.Feed().FlushPendingSync(ctx)
	shop := bridge.Farm()
	if shop.Seq <= commands.Seq || shop.Data.Progress.Coins != 60 || len(shop.Data.View.Decorations) != 1 ||
		len(shop.Data.View.Workers) != 1 || shop.Data.View.Plots[issue.Id].Title != issue.Title {
		t.Fatalf("shop lost the live scene: %+v", shop.Data)
	}
	if err := d.agent.SessionCloseWorkspace(ctx, worker.Id); err != nil {
		t.Fatal(err)
	}
	app.Feed().FlushPendingSync(ctx)
	if closed := bridge.Farm(); closed.Seq <= shop.Seq || len(closed.Data.View.Workers) != 0 || len(closed.Data.View.Plots) != 1 {
		t.Fatalf("session departure: %+v", closed.Data.View)
	}
	if _, err := d.issue.UpdateStatus(ctx, protocol.IssueStatusUpdateInput{Id: issue.Id, Status: protocol.IssueStatusDone}); err != nil {
		t.Fatal(err)
	}
	app.Feed().FlushPendingSync(ctx)
	done := bridge.Farm()
	if done.Data.View.OpenIssues != 0 || len(done.Data.View.Plots) != 0 || done.Data.Progress.Coins != 85 || len(done.Data.View.Decorations) != 1 {
		t.Fatalf("issue completion lost ledger or left stale plot: %+v", done.Data)
	}
	if working.Data.View.Workers[0] != want || draft.Data.View.Plots[issue.Id] != plot || len(initial.Data.View.Plots) != 0 {
		t.Fatal("immutable snapshots changed after publication")
	}
}

func TestProjectorFarmStreamAndReconnect(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Shutdown(t.Context()) }()

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	// Connect before the first mutation, then reconnect after the second.
	read := func(after int64, mutate func()) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ln.URL()+"/api/v1/slice/farm", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+ln.LocalToken())
		req.Header.Set("Last-Event-ID", strconv.FormatInt(after, 10))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if mutate != nil {
			mutate()
		}
		current := app.InProc().Farm()
		var got kitnet.SSEEvent
		err = kitnet.ReadSSEStream(ctx, resp.Body, func(event kitnet.SSEEvent) (bool, error) {
			got = event
			return true, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		var frame protocol.FarmFrame
		if err := json.Unmarshal([]byte(got.Data), &frame); err != nil {
			t.Fatal(err)
		}
		if frame.Seq <= after || got.ID != strconv.FormatInt(frame.Seq, 10) || got.Data != current.RawJSON() {
			t.Fatalf("farm stream differs from in-process snapshot at %d: %s", current.Seq, got.Data)
		}
	}
	var id protocol.IssueId
	read(app.InProc().Farm().Seq, func() {
		issue, err := app.router.d.issue.Create(ctx, protocol.IssueRequest{Title: "Stream work"})
		if err != nil {
			t.Fatal(err)
		}
		app.Feed().FlushPendingSync(ctx)
		id = issue.Issue.Id
	})
	seq := app.InProc().Farm().Seq
	if err := app.router.d.issue.Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	app.Feed().FlushPendingSync(ctx)
	read(seq, nil)
}

func TestProjectorFarmConcurrentPublication(t *testing.T) {
	app, _ := bootTestApp(t, false)
	ctx, d := t.Context(), app.router.d
	created, err := d.issue.Create(ctx, protocol.IssueRequest{Title: "Initial"})
	if err != nil {
		t.Fatal(err)
	}
	id := created.Issue.Id
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := range 8 {
			_, err := d.issue.Update(ctx, protocol.IssueUpdateInput{Id: id, Title: new("Pass " + strconv.Itoa(i))})
			if err != nil {
				t.Error(err)
				return
			}
		}
	})
	wg.Go(func() {
		for range 8 {
			d.game.AwardCoins(ctx, 1, 0, "")
		}
	})
	wg.Go(func() {
		for range 8 {
			d.projector.Flush(ctx, protocol.SliceMaskBoard|protocol.SliceMaskSessions)
			_ = app.InProc().Farm().RawJSON()
		}
	})
	wg.Wait()
	app.Feed().FlushPendingSync(ctx)
	got := app.InProc().Farm()
	if got.Data.View.Plots[id].Title != "Pass 7" || got.Data.Progress.Coins != 108 {
		t.Fatalf("stale scene or ledger: %+v", got.Data)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	d.projector.Flush(canceled, protocol.SliceMaskBoard|protocol.SliceMaskSessions)
	if app.InProc().Farm() != got {
		t.Fatal("canceled read invalidated a published scene")
	}
}

func TestProjectorFarmQueueTransitionsAfterRestart(t *testing.T) {
	ctx := t.Context()
	cfg := ConfigForTest(t.TempDir())
	cfg.FakeMode = true
	start := func() *App {
		t.Helper()
		app, err := CreateApp(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		return app
	}
	app := start()
	defer func() { _ = app.Close(ctx) }()
	created, err := app.router.d.issue.Create(ctx, protocol.IssueRequest{Title: "Lifecycle"})
	if err != nil {
		t.Fatal(err)
	}
	app.Feed().FlushPendingSync(ctx)
	id := created.Issue.Id
	move := func(status protocol.IssueStatus, stage protocol.IssueStageKind) {
		t.Helper()
		prev := app.InProc().Farm().Seq
		if _, err := app.router.d.issue.UpdateStatus(ctx, protocol.IssueStatusUpdateInput{Id: id, Status: status}); err != nil {
			t.Fatal(err)
		}
		app.Feed().FlushPendingSync(ctx)
		issue := app.InProc().Board().Data.Issues[0]
		farm := app.InProc().Farm()
		if issue.Status != status || issue.Stage.State != stage || farm.Data.View.Plots[id].Stage != stage || farm.Seq <= prev {
			t.Fatalf("move to %s projected board %s/%s and farm %s, seq %d -> %d", status, issue.Status, issue.Stage.State, farm.Data.View.Plots[id].Stage, prev, farm.Seq)
		}
	}
	move(protocol.IssueStatusTodo, protocol.IssueStageKindQueued)
	if err := app.Close(ctx); err != nil {
		t.Fatal(err)
	}
	app = start()
	if app.InProc().Farm().Data.View.Plots[id].Stage != protocol.IssueStageKindQueued {
		t.Fatal("lost queued issue at startup")
	}
	move(protocol.IssueStatusInProgress, protocol.IssueStageKindWorking)
	move(protocol.IssueStatusInReview, protocol.IssueStageKindReviewing)
	if _, err := app.router.d.issue.Review(ctx, protocol.IssueReviewInput{Id: id, Pass: false, Findings: new([]string{"Fix navigation"})}); err != nil {
		t.Fatal(err)
	}
	app.Feed().FlushPendingSync(ctx)
	rejected := app.InProc().Farm().Data.View.Plots[id]
	if rejected.Stage != protocol.IssueStageKindWorking || rejected.Crop != protocol.CropWeeds || app.InProc().Board().Data.Issues[0].QueuedAt == nil {
		t.Fatalf("rejected review lost queue history or findings: %+v", rejected)
	}
	move(protocol.IssueStatusTodo, protocol.IssueStageKindQueued)
	move(protocol.IssueStatusBacklog, protocol.IssueStageKindDraft)
	if app.InProc().Board().Data.Issues[0].QueuedAt != nil || len(app.InProc().Farm().Data.View.Workers) != 0 {
		t.Fatal("unqueue left a queue marker or dispatched a worker")
	}
}

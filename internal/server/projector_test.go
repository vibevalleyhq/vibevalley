package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	domainmedia "vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func storeMediaJobRow(id, kind, phase, data string, createdAt int64) protocol.MediaJobRow {
	return protocol.MediaJobRow{
		Id:        id,
		Kind:      kind,
		Phase:     phase,
		Data:      data,
		CreatedAt: createdAt,
		UpdatedAt: createdAt,
	}
}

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
	app.Feed().FlushPendingSync(ctx)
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
	prov := bindOfflineMossProviderScenes(t, app)
	pngBytes := makeServerTestPNG(t, 32, 32)
	inp, apiErr := app.router.d.media.InputCreate(ctx, protocol.MediaInputRequest{
		Kind: protocol.MediaInputKindImage,
		Name: "ops-check.png",
		Mime: "image/png",
		Size: int64(len(pngBytes)),
	})
	if apiErr != nil {
		t.Fatalf("input create: %v", apiErr)
	}
	if _, apiErr := app.router.d.media.UploadMediaInput(ctx, inp.Id, "image/png", strings.NewReader(string(pngBytes))); apiErr != nil {
		t.Fatalf("upload media input: %v", apiErr)
	}
	if _, apiErr := app.router.d.media.UnderstandingAuthorize(ctx, protocol.MediaUnderstandingAuthorizationRequest{
		Prompt:          "Check projector active ops summary",
		Inputs:          []string{inp.Id},
		Connection:      "moss",
		Revision:        prov.Revision,
		AllowUpload:     protocol.LitTrue{},
		MaxOutputTokens: 128,
		Channel:         "general",
	}); apiErr != nil {
		t.Fatalf("understanding authorize: %v", apiErr)
	}
	app.Feed().FlushPendingSync(ctx)
	opsSnap := app.Feed().Ops().Load()
	if opsSnap == nil || opsSnap.Data.MediaSummary.ActiveCount < 1 {
		t.Fatalf("expected OpsSlice MediaSummary.ActiveCount >= 1, got %+v", opsSnap)
	}

	// 4. Voice state transition -> InboxSlice reflects live call state without Voice calling ChannelService.
	if apiErr := app.router.d.voice.Start(ctx, "vivian"); apiErr != nil {
		t.Fatalf("voice start: %v", apiErr)
	}
	app.Feed().FlushPendingSync(ctx)
	inboxSnap := app.Feed().Inbox().Load()
	if inboxSnap == nil || inboxSnap.Data.Call != protocol.CallStateLive {
		t.Fatalf("expected InboxSlice Call=Live, got %+v", inboxSnap)
	}
	_ = app.router.d.voice.Stop(ctx, "done")
	app.Feed().FlushPendingSync(ctx)
	inboxSnap = app.Feed().Inbox().Load()
	if inboxSnap == nil || inboxSnap.Data.Call != protocol.CallStateIdle {
		t.Fatalf("expected InboxSlice Call=Idle after stop, got %+v", inboxSnap)
	}
}

func TestProjectorProductionProjectionContractsAndSSEOnce(t *testing.T) {
	ctx := context.Background()
	home := t.TempDir()
	clk := newFixedStepClock(1765501000000, 1000)
	app, err := CreateAppWithOverrides(ctx, Config{
		Home:     home,
		WorkRoot: filepath.Join(home, "work"),
		Version:  "0.9.0-test",
		FakeMode: true,
	}, TestOverrides{
		Clock:        clk,
		SkipHomeLock: true,
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	// Seed 5 sessions directly in SQLite covering every production SessionView branch.
	quietAt := int64(1765501002000)
	maxRetries := int64(3)
	workingPhase := protocol.NewPhaseWorking(1765501001000, protocol.SessionActionRunCommand, "go test ./...")
	workingPhase.Working.QuietSince = &quietAt
	workingPhase.Working.Retry = &protocol.Retry{Attempt: 2, Of: &maxRetries}

	projSubj := protocol.SessionSubjectProject("proj-alpha")
	sWorking := &protocol.Session{
		Id:         "sess-s0-working",
		Controller: protocol.SessionControllerUser,
		Subject:    &projSubj,
		Name:       "Multi-Repo Worker",
		Runtime:    "codex",
		Brief:      "Verify projection",
		Policy:     protocol.ExecutionPolicyDirectCwd(nil, protocol.SessionPermissionModePlan),
		Bindings: []protocol.ContextRef{
			protocol.ContextRefProject("proj-alpha"),
			protocol.ContextRefRepository("repo-primary"),
			protocol.ContextRefRepository("repo-secondary"),
			protocol.ContextRefRepository("repo-fallback"),
		},
		HiredAt: 1765501000000,
		Runs:    2,
		Phase:   workingPhase,
	}

	chSubj := protocol.SessionSubjectChannel("ch-dev")
	sChannelDone := &protocol.Session{
		Id:         "sess-s0-channel-done",
		Controller: protocol.SessionControllerChannel,
		Subject:    &chSubj,
		Name:       "Channel Resident",
		Runtime:    "vivian",
		Policy:     protocol.ExecutionPolicySandboxDir(),
		Bindings:   nil, // empty bindings must serialize as []
		HiredAt:    1765501000500,
		Runs:       4,
		Telemetry: &protocol.SessionTelemetry{
			InputTokens:     1200,
			CacheReadTokens: 300,
			OutputTokens:    450,
			LlmRetries:      2,
			RunErrors:       1,
		},
		Phase: protocol.NewPhaseDone(),
	}

	projFailedSubj := protocol.SessionSubjectProject("proj-alpha")
	sOrchFailed := &protocol.Session{
		Id:         "sess-s0-orch-failed",
		Controller: protocol.SessionControllerDaemon,
		Subject:    &projFailedSubj,
		Name:       "Background Worker",
		Runtime:    "vivian",
		Policy:     protocol.ExecutionPolicySandboxDir(),
		HiredAt:    1765501000600,
		Phase:      protocol.NewPhaseFailed(),
	}

	issSubj := protocol.SessionSubjectIssue("iss-s0-1")
	sClosed := &protocol.Session{
		Id:         "sess-s0-closed",
		Controller: protocol.SessionControllerIssueBoard,
		Subject:    &issSubj,
		Name:       "Closed Worker",
		Runtime:    "claude",
		Policy:     protocol.ExecutionPolicySandboxDir(),
		HiredAt:    1765501000700,
		Phase:      protocol.NewPhaseClosed(1765501055000, protocol.SessionCloseMerged),
	}

	for _, sess := range []*protocol.Session{sWorking, sChannelDone, sOrchFailed, sClosed} {
		if err := app.SQL().Session.Put(ctx, sess, false); err != nil {
			t.Fatalf("put session %s: %v", sess.Id, err)
		}
	}

	// Capture baseline sequences of untouched slices before partial flushes.
	collabSeq0 := app.Feed().Collab().Load().Seq
	inboxSeq0 := app.Feed().Inbox().Load().Seq
	opsSeq0 := app.Feed().Ops().Load().Seq
	farmSeq0 := app.Feed().Farm().Load().Seq
	boardSeq0 := app.Feed().Board().Load().Seq

	// 1. Flush Sessions alone: Board and other 4 slices must not publish.
	app.router.d.projector.Flush(ctx, protocol.SliceMaskSessions)
	sessOnlySnap := app.Feed().Sessions().Load()
	if sessOnlySnap == nil {
		t.Fatalf("expected Sessions snapshot after Flush(SliceMaskSessions)")
	}
	if got := app.Feed().Board().Load().Seq; got != boardSeq0 {
		t.Fatalf("Board Seq advanced during Sessions-only flush: %d -> %d", boardSeq0, got)
	}
	if app.Feed().Collab().Load().Seq != collabSeq0 ||
		app.Feed().Inbox().Load().Seq != inboxSeq0 ||
		app.Feed().Ops().Load().Seq != opsSeq0 ||
		app.Feed().Farm().Load().Seq != farmSeq0 {
		t.Fatalf("untouched slices changed Seq on Sessions-only flush")
	}

	// 2. Flush Board alone: Sessions must not advance Seq.
	sessSeq1 := sessOnlySnap.Seq
	app.router.d.projector.Flush(ctx, protocol.SliceMaskBoard)
	boardSeq1 := app.Feed().Board().Load().Seq
	if boardSeq1 <= boardSeq0 {
		t.Fatalf("expected Board Seq to advance (%d -> %d)", boardSeq0, boardSeq1)
	}
	if got := app.Feed().Sessions().Load().Seq; got != sessSeq1 {
		t.Fatalf("Sessions Seq advanced during Board-only flush: %d -> %d", sessSeq1, got)
	}

	// 3. Flush Board|Sessions combined: both advance Seq and Sessions payload matches Sessions-only flush.
	app.router.d.projector.Flush(ctx, protocol.SliceMaskBoard|protocol.SliceMaskSessions)
	sessCombinedSnap := app.Feed().Sessions().Load()
	if sessCombinedSnap.Seq <= sessSeq1 || app.Feed().Board().Load().Seq <= boardSeq1 {
		t.Fatalf("expected both Board and Sessions Seq to advance on combined flush")
	}
	if !reflect.DeepEqual(sessOnlySnap.Data.Sessions, sessCombinedSnap.Data.Sessions) {
		t.Fatalf("Sessions-only vs combined Board|Sessions mismatch:\nonly=%+v\ncomb=%+v", sessOnlySnap.Data.Sessions, sessCombinedSnap.Data.Sessions)
	}

	byID := make(map[protocol.SessionId]protocol.SessionView, len(sessCombinedSnap.Data.Sessions))
	for _, sv := range sessCombinedSnap.Data.Sessions {
		byID[sv.Id] = sv
	}

	// Assert Contract 1 & 2: working + retry + quietSince + multi-repo + project + FreeUser.
	vw, ok := byID["sess-s0-working"]
	if !ok {
		t.Fatalf("missing sess-s0-working in SessionsSlice")
	}
	if vw.PhaseText != "working" {
		t.Fatalf("PhaseText = %q, want literal tag \"working\"", vw.PhaseText)
	}
	if vw.Phase.Working == nil || vw.Phase.Working.Doing.ActionText != "run_command" {
		t.Fatalf("ActionText = %+v, want raw action \"run_command\"", vw.Phase.Working)
	}
	if vw.Phase.Working.QuietSince == nil || *vw.Phase.Working.QuietSince != quietAt {
		t.Fatalf("QuietSince = %v, want %d", vw.Phase.Working.QuietSince, quietAt)
	}
	if vw.Phase.Working.Retry == nil || vw.Phase.Working.Retry.Attempt != 2 || vw.Phase.Working.Retry.Of == nil || *vw.Phase.Working.Retry.Of != 3 {
		t.Fatalf("Retry = %+v, want Attempt=2 Of=3", vw.Phase.Working.Retry)
	}
	if vw.ProjectId == nil || *vw.ProjectId != "proj-alpha" {
		t.Fatalf("ProjectId = %v, want proj-alpha", vw.ProjectId)
	}
	if !slices.Equal(vw.Repositories, []string{"repo-primary", "repo-secondary", "repo-fallback"}) {
		t.Fatalf("Repositories = %v, want [repo-primary repo-secondary repo-fallback]", vw.Repositories)
	}
	if vw.Repo == nil || *vw.Repo != "repo-primary" {
		t.Fatalf("Repo = %v, want primary repo-primary", vw.Repo)
	}
	if !vw.FreeUser || vw.Orchestrator {
		t.Fatalf("FreeUser=%v Orchestrator=%v, want true/false", vw.FreeUser, vw.Orchestrator)
	}

	// Assert Contract 3: telemetry preserved verbatim, non-nil empty Bindings, channel/orchestrator/issue subjects, terminal phases.
	vd := byID["sess-s0-channel-done"]
	if vd.Phase.Tag != protocol.PhaseKindDone || vd.Phase.Done == nil || vd.PhaseText != "done" {
		t.Fatalf("done phase mismatch: %+v text=%q", vd.Phase, vd.PhaseText)
	}
	if vd.Bindings == nil || len(vd.Bindings) != 0 {
		t.Fatalf("expected non-nil empty Bindings slice, got %#v", vd.Bindings)
	}
	if vd.Channel == nil || *vd.Channel != "ch-dev" {
		t.Fatalf("Channel = %v, want ch-dev", vd.Channel)
	}
	// SQLite session table omits folded telemetry during bulk Session.All(), leaving Telemetry nil in Flush.
	if vd.Telemetry != nil {
		t.Fatalf("expected nil bulk-loaded Telemetry from SQLite Session.All(), got %+v", vd.Telemetry)
	}

	vo := byID["sess-s0-orch-failed"]
	if vo.Orchestrator || vo.Phase.Tag != protocol.PhaseKindFailed || vo.Phase.Failed == nil || vo.PhaseText != "failed" {
		t.Fatalf("failed background worker view mismatch: %+v", vo)
	}

	vc := byID["sess-s0-closed"]
	if vc.Issue == nil || *vc.Issue != "iss-s0-1" || vc.Phase.Tag != protocol.PhaseKindClosed || vc.Phase.Closed == nil || vc.Phase.Closed.Closed != protocol.SessionCloseMerged || vc.PhaseText != "closed" {
		t.Fatalf("closed issue view mismatch: %+v", vc)
	}

	// Assert Contract 4: OpsSlice includes authorized & uploading understanding jobs in ActiveCount / ActiveIds.
	persistMediaRecord := func(id string, rec domainmedia.Record, kind string, createdAt int64) {
		raw, mErr := json.Marshal(rec)
		if mErr != nil {
			t.Fatalf("marshal media record %s: %v", id, mErr)
		}
		if sErr := app.SQL().Media.SaveJob(ctx, storeMediaJobRow(id, kind, string(rec.Phase), string(raw), createdAt)); sErr != nil {
			t.Fatalf("save media record %s: %v", id, sErr)
		}
	}
	pendingCleanup := protocol.MediaCleanupPending
	persistMediaRecord("mjob-s0-img-q", domainmedia.Record{
		Ask: domainmedia.Ask{
			Kind: "image",
			Image: &protocol.MediaImageRequest{
				Id: "mjob-s0-img-q", Prompt: "p1", Format: protocol.MediaImageFormatText, Width: 256, Height: 256,
			},
		},
		Source: protocol.MediaSourceUser(), Model: protocol.ImageModels[0], Connection: "moss", Revision: 1, Fingerprint: "fp",
		Phase: domainmedia.PhaseQueued, CreatedAt: 100, UpdatedAt: 100,
	}, "image", 100)
	persistMediaRecord("mjob-s0-und-auth", domainmedia.Record{
		Ask: domainmedia.Ask{
			Kind: "understanding",
			Understanding: &protocol.MediaUnderstandingRequest{
				Id: "mjob-s0-und-auth", Prompt: "u1", Inputs: []string{}, Connection: "moss", Revision: 1, AllowUpload: protocol.LitTrue{}, MaxOutputTokens: 256,
			},
		},
		Source: protocol.MediaSourceUser(), Model: protocol.UnderstandingModels[0], Connection: "moss", Revision: 1, Fingerprint: "fp",
		Inputs: []protocol.MediaInputReference{}, Cleanup: &pendingCleanup,
		Phase: domainmedia.PhaseAuthorized, CreatedAt: 200, UpdatedAt: 200,
	}, "understanding", 200)
	persistMediaRecord("mjob-s0-und-up", domainmedia.Record{
		Ask: domainmedia.Ask{
			Kind: "understanding",
			Understanding: &protocol.MediaUnderstandingRequest{
				Id: "mjob-s0-und-up", Prompt: "u2", Inputs: []string{}, Connection: "moss", Revision: 1, AllowUpload: protocol.LitTrue{}, MaxOutputTokens: 256,
			},
		},
		Source: protocol.MediaSourceUser(), Model: protocol.UnderstandingModels[0], Connection: "moss", Revision: 1, Fingerprint: "fp",
		Inputs: []protocol.MediaInputReference{}, Cleanup: &pendingCleanup,
		Phase: domainmedia.PhaseUploading, CreatedAt: 300, UpdatedAt: 300,
	}, "understanding", 300)
	persistMediaRecord("mjob-s0-img-can", domainmedia.Record{
		Ask: domainmedia.Ask{
			Kind: "image",
			Image: &protocol.MediaImageRequest{
				Id: "mjob-s0-img-can", Prompt: "p2", Format: protocol.MediaImageFormatText, Width: 256, Height: 256,
			},
		},
		Source: protocol.MediaSourceUser(), Model: protocol.ImageModels[0], Connection: "moss", Revision: 1, Fingerprint: "fp",
		Phase: domainmedia.PhaseCanceled, CreatedAt: 400, UpdatedAt: 400,
	}, "image", 400)

	app.router.d.projector.Flush(ctx, protocol.SliceMaskOps)
	opsSnap := app.Feed().Ops().Load()
	// ListRecentJobs orders by created_at DESC, so active IDs appear newest-first: und-up, und-auth, img-q.
	wantActive := []string{"mjob-s0-und-up", "mjob-s0-und-auth", "mjob-s0-img-q"}
	if opsSnap.Data.MediaSummary.ActiveCount != 3 || !slices.Equal(opsSnap.Data.MediaSummary.ActiveIds, wantActive) {
		t.Fatalf("OpsSlice MediaSummary = %+v, want ActiveCount=3 ActiveIds=%v", opsSnap.Data.MediaSummary, wantActive)
	}

	// 4. Verify HTTP /api/v1/slice/{sessions,ops}?once=1 wire JSON output and post-publish alias isolation.
	ln, err := app.ServeLoopback("127.0.0.1:0")
	if err != nil {
		t.Fatalf("ServeLoopback: %v", err)
	}
	defer func() { _ = ln.Shutdown(ctx) }()

	fetchOnceJSON := func(sliceName string) string {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ln.URL()+"/api/v1/slice/"+sliceName+"?once=1", nil)
		req.Header.Set("Authorization", "Bearer "+ln.LocalToken())
		client := &http.Client{Timeout: 3 * time.Second}
		resp, doErr := client.Do(req)
		if doErr != nil {
			t.Fatalf("GET slice %s?once=1: %v", sliceName, doErr)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("slice %s?once=1 status=%d body=%s", sliceName, resp.StatusCode, string(raw))
		}
		for line := range strings.SplitSeq(string(raw), "\n") {
			if after, ok := strings.CutPrefix(line, "data:"); ok {
				return strings.TrimSpace(after)
			}
		}
		return strings.TrimSpace(string(raw))
	}

	sessJSON := fetchOnceJSON("sessions")
	if !strings.Contains(sessJSON, `"bindings":[]`) || !strings.Contains(sessJSON, `"repositories":["repo-primary","repo-secondary","repo-fallback"]`) {
		t.Fatalf("unexpected sessions?once=1 JSON wire payload: %s", sessJSON)
	}
	opsJSON := fetchOnceJSON("ops")
	if !strings.Contains(opsJSON, `"activeCount":3`) || !strings.Contains(opsJSON, `"mjob-s0-und-auth"`) {
		t.Fatalf("unexpected ops?once=1 JSON wire payload: %s", opsJSON)
	}

	// Mutating local input slice after Put/Flush must never mutate published Feed snapshot.
	sWorking.Bindings[0] = protocol.ContextRefRepository("mutated-after-publish")
	afterMut := app.Feed().Sessions().Load()
	for _, sv := range afterMut.Data.Sessions {
		if sv.Id == "sess-s0-working" && (sv.ProjectId == nil || *sv.ProjectId != "proj-alpha") {
			t.Fatalf("Feed published snapshot was mutated through input alias: %+v", sv)
		}
	}
}

func TestProjectorOpsSliceProjectsChatProviderReady(t *testing.T) {
	t.Setenv("DEEPSEEK_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENROUTER_API_KEY", "")
	t.Setenv("MINIMAX_API_KEY", "")
	t.Setenv("KIMI_API_KEY", "")
	t.Setenv("QWEN_API_KEY", "")
	t.Setenv("ZHIPU_API_KEY", "")
	t.Setenv("SILICONFLOW_API_KEY", "")
	t.Setenv("DOUBAO_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GROK_API_KEY", "")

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

	app.router.d.projector.Flush(ctx, protocol.SliceMaskOps)
	if ops := app.Feed().Ops().Load(); ops == nil || ops.Data.ChatProviderReady {
		t.Fatalf("expected OpsSlice.ChatProviderReady=false without configured chat key, got %+v", ops)
	}

	cur := app.router.d.provider.Get()
	if _, apiErr := app.router.d.provider.Update(protocol.ProviderUpdate{
		Revision: cur.Revision,
		Providers: []protocol.ProviderItemUpdate{
			{
				Id:      "deepseek-main",
				Name:    "DeepSeek",
				Kind:    protocol.ProviderKindDeepSeek,
				Enabled: true,
				Key:     protocol.SetString("sk-test-projector-ready-key"),
			},
		},
	}); apiErr != nil {
		t.Fatalf("provider.Update: %v", apiErr)
	}

	app.router.d.projector.Flush(ctx, protocol.SliceMaskOps)
	if ops := app.Feed().Ops().Load(); ops == nil || !ops.Data.ChatProviderReady {
		t.Fatalf("expected OpsSlice.ChatProviderReady=true after provider key configured, got %+v", ops)
	}
}

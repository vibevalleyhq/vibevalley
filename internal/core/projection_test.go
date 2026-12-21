package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"vibevalley.dev/vibevalley/internal/game"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func projCanonicalJSON(t *testing.T, raw []byte) string {
	t.Helper()
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode canonical json: %v\nraw=%s", err, string(raw))
	}
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal canonical json: %v", err)
	}
	return string(out)
}

func mustMarshalJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %T: %v", v, err)
	}
	return b
}

func TestEmptyProjectionsAndSliceMask(t *testing.T) {
	SetLocale("zh")

	shared := PrepareSharedContext(nil, nil)
	board := ProjectBoard(&shared, nil, nil, nil, nil, 0)
	if board.BoardSummary.LaneCounts != (protocol.BoardLaneCounts{}) {
		t.Fatalf("expected zeroed lane counts, got %+v", board.BoardSummary.LaneCounts)
	}
	if board.BoardSummary.RunningSlots != 0 || board.BoardSummary.MaxRunning != int64(protocol.MaxRunning) {
		t.Fatalf("unexpected running slots: %+v", board.BoardSummary)
	}
	if len(board.BoardSummary.ByIssue) != 0 {
		t.Fatalf("expected empty byIssue")
	}
	if summary := ProjectOpsMediaSummary(nil); summary.ActiveCount != 0 || summary.ActiveIds == nil || len(summary.ActiveIds) != 0 {
		t.Fatalf("expected empty non-nil mediaSummary, got %#v", summary)
	}
	if chSum := ChannelSummaryOf(nil); chSum.UnreadTotal != 0 || len(chSum.UnreadUnder) != 0 {
		t.Fatalf("expected empty channelSummary, got %+v", chSum)
	}
	if views := ProjectSessionViews(nil); views == nil || len(views) != 0 {
		t.Fatalf("expected empty non-nil session views, got %#v", views)
	}

	// SliceMask round-trip.
	if !protocol.SliceMaskEmpty.IsEmpty() || protocol.SliceMaskAll.IsEmpty() {
		t.Fatalf("invalid empty/all SliceMask")
	}
	var mask protocol.SliceMask
	for _, kind := range protocol.AllSliceKinds {
		bit := protocol.SliceMaskFor(kind)
		if bit.IsEmpty() || !protocol.SliceMaskAll.Contains(kind) {
			t.Fatalf("bad SliceMask for %s", kind)
		}
		mask |= bit
	}
	if mask != protocol.SliceMaskAll {
		t.Fatalf("mask union %d != all %d", mask, protocol.SliceMaskAll)
	}
}

func TestProjectSessionViewContracts(t *testing.T) {
	ctxUsed := int64(42000)
	quietAt := int64(1765501002000)
	maxRetries := int64(3)
	workingPhase := protocol.NewPhaseWorking(1765501001000, protocol.SessionActionRunCommand, "go test ./...")
	workingPhase.Working.QuietSince = &quietAt
	workingPhase.Working.Retry = &protocol.Retry{Attempt: 2, Of: &maxRetries}

	subj := protocol.SessionSubjectWorkspace("repo-sub")
	sess := protocol.Session{
		Id:         "sess-live-1",
		Controller: protocol.SessionControllerUser,
		Subject:    &subj,
		Name:       "Live Worker",
		Runtime:    "codex",
		Policy:     protocol.ExecutionPolicyDirectCwd(nil, protocol.SessionPermissionModePlan),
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
		Phase: workingPhase,
	}

	view := ProjectSessionView(sess)
	if view.ProjectId == nil || *view.ProjectId != "proj-1" {
		t.Fatalf("ProjectId = %v, want proj-1", view.ProjectId)
	}
	if !slices.Equal(view.Repositories, []string{"repo-a", "repo-b", "repo-sub"}) {
		t.Fatalf("Repositories = %v, want [repo-a repo-b repo-sub]", view.Repositories)
	}
	if view.Repo == nil || *view.Repo != "repo-a" {
		t.Fatalf("Repo = %v, want repo-a", view.Repo)
	}
	if view.PhaseText != "working" || view.Phase.Working == nil || view.Phase.Working.Doing.ActionText != "run_command" {
		t.Fatalf("Phase mismatch: %+v text=%q", view.Phase, view.PhaseText)
	}
	if view.Telemetry == nil || view.Telemetry.ContextUsed == nil || *view.Telemetry.ContextUsed != 42000 {
		t.Fatalf("expected verbatim Telemetry.ContextUsed=42000, got %+v", view.Telemetry)
	}
	if !view.FreeUser || view.Orchestrator {
		t.Fatalf("FreeUser=%v Orchestrator=%v, want true/false", view.FreeUser, view.Orchestrator)
	}

	// Default resting fallback & non-nil bindings + subject routing.
	orchSubj := protocol.SessionSubjectOrchestrator("vivian")
	orch := protocol.Session{
		Id:         "sess-orch",
		Controller: protocol.SessionControllerDaemon,
		Subject:    &orchSubj,
		Runtime:    "vivian",
	}
	views := ProjectSessionViews([]protocol.Session{sess, orch})
	if len(views) != 2 {
		t.Fatalf("expected 2 views, got %d", len(views))
	}
	ov := views[1]
	if !ov.Orchestrator || ov.FreeUser || ov.Phase.Tag != protocol.PhaseKindResting || ov.Phase.Resting == nil || ov.PhaseText != "resting" {
		t.Fatalf("unexpected orchestrator default view: %+v", ov)
	}
	if ov.Bindings == nil || len(ov.Bindings) != 0 {
		t.Fatalf("expected non-nil empty Bindings, got %#v", ov.Bindings)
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

	ops := ProjectOpsMediaSummary(jobs)
	want := []string{"u-uploading", "u-authorized", "img-generating"}
	if ops.ActiveCount != 3 || !slices.Equal(ops.ActiveIds, want) {
		t.Fatalf("ProjectOpsMediaSummary = %+v, want %v", ops, want)
	}
}

func TestCronViewOfSemanticsAndNowFallback(t *testing.T) {
	SetLocale("zh")
	nowMS := int64(1_735_000_000_000)
	c := protocol.Cron{
		Id:      "cron-1",
		Name:    "Hourly Check",
		Text:    "Summarize status",
		Channel: "general",
		When:    protocol.CronWhen{Kind: protocol.CronWhenKindEvery, Every: &protocol.CronWhenEvery{Minutes: 60}},
		Tz:      "UTC",
		Enabled: true,
		Created: 0, // forces nowMS fallback in CronNextText
	}
	v := CronViewOf(c, nowMS)
	if v.Id != c.Id || v.WhenText != WhenText(c.When, c.Tz) || v.NextText != CronNextText(c, nowMS) {
		t.Fatalf("CronViewOf mismatch: %+v", v)
	}
	if v.NextText == CronNextText(c, 0) {
		t.Fatalf("expected CronViewOf to honor nowMS fallback when Created==0 and LastRun==nil")
	}
}

func TestProjectBoardAndIssueDerivation(t *testing.T) {
	SetLocale("zh")
	parent := protocol.NewIssue("iss-parent", 1, "Parent", 100)
	child := protocol.NewIssue("iss-child", 2, "Child", 101)
	pid := "iss-parent"
	child.Parent = &pid
	q := int64(150)
	child.QueuedAt = &q
	archived := protocol.NewIssue("iss-old", 3, "Old", 50)
	merged := protocol.LandingMerged
	archived.Delivered = &merged
	cl := int64(60)
	archived.ClosedAt = &cl

	allIssues := []protocol.Issue{parent, child, archived}
	full := DeriveIssues(allIssues, nil)
	var fullParent, fullChild protocol.Issue
	for _, iss := range full {
		if iss.Id == "iss-parent" {
			fullParent = iss
		}
		if iss.Id == "iss-child" {
			fullChild = iss
		}
	}
	singleParent := DeriveSingleIssue(parent, []protocol.Issue{child}, nil)
	if projCanonicalJSON(t, mustMarshalJSON(t, singleParent)) != projCanonicalJSON(t, mustMarshalJSON(t, fullParent)) {
		t.Fatalf("DeriveSingleIssue parent mismatch")
	}
	singleChild := DeriveSingleIssue(child, nil, nil)
	if projCanonicalJSON(t, mustMarshalJSON(t, singleChild)) != projCanonicalJSON(t, mustMarshalJSON(t, fullChild)) {
		t.Fatalf("DeriveSingleIssue child mismatch")
	}

	// Working quiet session drives InProgress + Stuck(Quiet) on BoardSlice.
	dbIssue := protocol.NewIssue("i1", 1, "Fix login", 100)
	q100 := int64(100)
	dbIssue.QueuedAt = &q100
	dbIssue.Assignments = []protocol.Assignment{{
		Id: "a1", Issue: "i1", Agent: "laozhou", AssignedAt: 110,
		Executions: []protocol.Execution{{Kind: protocol.ExecutionKindWorker, Session: "w1", StartedAt: 110}},
	}}
	repo := "demo"
	dbSess := protocol.NewSession("w1", protocol.SessionControllerIssueBoard, "Laozhou", "claude",
		protocol.ExecutionPolicyDirectCwd(&repo, protocol.SessionPermissionModeBypass), 110)
	prof := "laozhou"
	dbSess.Profile = &prof
	quiet := int64(300)
	dbSess.Phase = protocol.Phase{
		Tag: protocol.PhaseKindWorking,
		Working: &protocol.PhaseWorking{
			Since: 200, QuietSince: &quiet,
			Doing: protocol.Doing{Action: protocol.SessionActionEditFile, Label: "auth.rs"},
		},
	}

	shared := PrepareSharedContext([]protocol.Issue{cloneIssue(dbIssue)}, []protocol.Session{dbSess})
	board := ProjectBoard(&shared, nil, nil, nil, nil, 42)
	if board.Seq != 42 || len(board.Issues) != 1 || board.Issues[0].Status != protocol.IssueStatusInProgress {
		t.Fatalf("expected InProgress at seq 42, got %+v", board)
	}
	if board.Issues[0].Stage.State != protocol.IssueStageKindStuck || board.Issues[0].Stage.Stuck == nil || *board.Issues[0].Stage.Stuck != protocol.StuckReasonQuiet {
		t.Fatalf("expected Stuck/Quiet, got %+v", board.Issues[0].Stage)
	}
	if board.BoardSummary.RunningSlots != 1 {
		t.Fatalf("expected 1 running slot for working hired worker, got %d", board.BoardSummary.RunningSlots)
	}
}

func TestFreeUserSessionExcludedFromSlotsInboxAndFarm(t *testing.T) {
	SetLocale("zh")
	repo := "demo"
	cwd := "/tmp/demo"
	freeUser := protocol.NewSession("u-free", protocol.SessionControllerUser, "Workspace", "antigravity",
		protocol.ExecutionPolicyDirectCwd(&repo, protocol.SessionPermissionModeAcceptEdits), 1)
	freeUser.Cwd = &cwd
	freeUser.Phase = protocol.NewPhaseWorking(1, protocol.SessionActionThinking, "")

	shared := PrepareSharedContext(nil, []protocol.Session{freeUser})
	board := ProjectBoard(&shared, nil, nil, nil, nil, 1)
	if board.BoardSummary.RunningSlots != 0 {
		t.Fatalf("free user session must not count as running slot")
	}
	if items := InboxItems(board.Issues, shared.Sessions, nil, nil, nil); len(items) != 0 {
		t.Fatalf("free user session must not enter inbox: %+v", items)
	}
	sessionsSlice := protocol.SessionsSlice{Seq: 1, Sessions: ProjectSessionViews(shared.Sessions)}
	var farmView protocol.FarmView
	game.ProjectFarm(&farmView, &board, &sessionsSlice)
	if len(farmView.Plots) != 0 || len(farmView.Workers) != 0 {
		t.Fatalf("free user session must not enter farm: %+v", farmView)
	}

	// Failed free user session must also stay excluded from inbox.
	freeUser.Phase = protocol.NewPhaseFailed()
	freeUser.LastRun = &protocol.LastRun{Outcome: protocol.OutcomeFailed, Summary: "failed free chat", At: 2}
	if items := InboxItems(nil, []protocol.Session{freeUser}, nil, nil, nil); len(items) != 0 {
		t.Fatalf("failed free user session must not enter inbox: %+v", items)
	}
}

func TestI18nLocalesAndRulesOrderKeys(t *testing.T) {
	SetLocale("zh")
	if got := sharedActionText("thinking"); got == "" || got == "thinking" {
		t.Fatalf("expected zh sharedActionText(thinking), got %q", got)
	}
	SetLocale("en")
	if got := sharedActionText("thinking"); got != "thinking" {
		t.Fatalf("expected en sharedActionText(thinking) == \"thinking\", got %q", got)
	}
	SetLocale("zh")

	// Order keys monotonicity.
	k1, err := KeyBetween("", "")
	if err != nil || k1 != "V" {
		t.Fatalf("KeyBetween empty: got %q, %v", k1, err)
	}
	k2, err := KeyBetween(k1, "")
	if err != nil || !(k1 < k2) {
		t.Fatalf("KeyBetween after: %q vs %q, err=%v", k1, k2, err)
	}
	mid, err := KeyBetween(k1, k2)
	if err != nil || !(k1 < mid && mid < k2) {
		t.Fatalf("KeyBetween mid: %q < %q < %q, err=%v", k1, mid, k2, err)
	}

	// Canonical link invariant checks.
	if err := RejectHardBlockerRelationName("blocked_by"); err == nil {
		t.Fatalf("expected blocked_by rejection")
	}
	link, err := NewCanonicalLink(
		protocol.EntityRef{Kind: protocol.EntityKindIssue, ID: "iss-1"},
		protocol.RelationKindPrimaryThread,
		protocol.EntityRef{Kind: protocol.EntityKindChannel, ID: "ch-1"},
		protocol.LinkOriginExplicit,
		nil,
		"user",
		100,
	)
	if err != nil || link.Source.ID != "iss-1" || link.Target.ID != "ch-1" {
		t.Fatalf("NewCanonicalLink failed: %+v, %v", link, err)
	}
}

func TestIssueMovesGolden(t *testing.T) {
	path := filepath.Join("testdata", "issueMoves.golden.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("issueMoves.golden.json not present at %s", path)
	}
	table := make(map[string]map[string]map[string]*Move)
	for _, entry := range []struct {
		sent bool
		key  string
	}{{false, "unsent"}, {true, "sent"}} {
		byFrom := make(map[string]map[string]*Move)
		for _, from := range protocol.AllIssueStatuses {
			iss := protocol.NewIssue("i1", 1, "golden", 100)
			iss.Status = from
			if entry.sent {
				ended := int64(200)
				iss.LastRun = &protocol.IssueLastRun{StartedAt: 100, EndedAt: &ended}
			}
			row := make(map[string]*Move)
			for _, to := range protocol.AllIssueStatuses {
				if to == from {
					continue
				}
				if mv, refusal := StatusMove(&iss, to); refusal == nil {
					m := mv
					row[string(to)] = &m
				} else {
					row[string(to)] = nil
				}
			}
			byFrom[string(from)] = row
		}
		table[entry.key] = byFrom
	}
	wantCanon := projCanonicalJSON(t, raw)
	gotCanon := projCanonicalJSON(t, mustMarshalJSON(t, table))
	if wantCanon != gotCanon {
		t.Fatalf("issueMoves.golden.json mismatch:\nwant: %s\ngot:  %s", wantCanon, gotCanon)
	}
}

func TestTelemetryBriefHealthRetroPromptsRefine(t *testing.T) {
	SetLocale("zh")
	// Telemetry
	ctxWin := int64(200_000)
	ctxUsed := int64(42_000)
	tel := FoldSessionTelemetry([]protocol.SessionEvent{
		{Seq: 1, Time: 100, Type: protocol.SessionEventTypeLlmRetry},
		{Seq: 2, Time: 200, Type: protocol.SessionEventTypeLlmUsage, Tokens: &protocol.EventTokens{
			Input: 1000, CacheRead: 500, Output: 300, ContextUsed: &ctxUsed, ContextWindow: &ctxWin,
		}},
	})
	if tel == nil || tel.LlmRetries != 1 || tel.InputTokens != 1000 || tel.OutputTokens != 300 {
		t.Fatalf("unexpected telemetry: %+v", tel)
	}

	// Brief / Findings
	title, desc, ok := IssueWords("Fix login", "Handle expired tokens")
	if !ok || title == "" || desc == "" {
		t.Fatalf("IssueWords unexpected: %q %q %v", title, desc, ok)
	}
	findings := FindingsOf("- Missing null check\n- Timeout too short")
	if len(findings) != 2 {
		t.Fatalf("expected 2 findings, got %v", findings)
	}

	// Health & Retro
	repo := "demo"
	iss := protocol.NewIssue("i1", 1, "Task", 1_000_000)
	iss.Repo = &repo
	health := AssessReposHealth([]RepoHealthInput{{Name: "demo"}}, []protocol.Issue{iss}, nil, 2_000_000)
	if len(health) != 1 || health[0].Repo != "demo" {
		t.Fatalf("unexpected repo health: %+v", health)
	}
	retro := IssueRetro([]protocol.Issue{iss}, protocol.RetroWindowDays7, 2_000_000)
	if retro.Window != protocol.RetroWindowDays7 {
		t.Fatalf("unexpected retro window: %+v", retro)
	}
}

func TestDeriveIssuesDropsMultiLevelClosedDescendantsAndOrdersNewestClosedFirst(t *testing.T) {
	issues := make([]protocol.Issue, 0, KeepClosedIssues+5)
	dlv := protocol.LandingMerged

	// Create KeepClosedIssues+2 closed top-level issues; older ones intentionally have smaller Rank.
	for i := range KeepClosedIssues + 2 {
		num := int64(i + 1)
		closedAt := int64(1_700_000_000_000 + i*1000)
		rank := int64(num * 1024)
		iss := protocol.NewIssue(protocol.IssueId(fmt.Sprintf("top-%03d", num)), num, fmt.Sprintf("Top %d", num), closedAt-500)
		iss.Status = protocol.IssueStatusDone
		iss.ClosedAt = &closedAt
		iss.Delivered = &dlv
		iss.Rank = &rank
		issues = append(issues, iss)
	}

	// Attach a 3-level hierarchy (top-001 -> child-001 -> grandchild-001) to the oldest dropped root.
	rootID := "top-001"
	childClosed := int64(1_700_000_000_500)
	child := protocol.NewIssue("child-001", 9001, "Child of oldest dropped root", childClosed-100)
	child.Parent = &rootID
	child.Status = protocol.IssueStatusDone
	child.ClosedAt = &childClosed
	child.Delivered = &dlv
	issues = append(issues, child)

	childID := "child-001"
	grandchild := protocol.NewIssue("grandchild-001", 9002, "Grandchild of oldest dropped root", childClosed-50)
	grandchild.Parent = &childID
	grandchild.Status = protocol.IssueStatusDone
	grandchild.ClosedAt = &childClosed
	grandchild.Delivered = &dlv
	issues = append(issues, grandchild)

	derived := DeriveIssues(issues, nil)
	if len(derived) != KeepClosedIssues {
		t.Fatalf("expected %d retained closed top-level issues (with child & grandchild dropped), got %d", KeepClosedIssues, len(derived))
	}
	for _, iss := range derived {
		if iss.Id == "top-001" || iss.Id == "child-001" || iss.Id == "grandchild-001" {
			t.Fatalf("expected dropped ancestor subtree member %q to be excluded", iss.Id)
		}
	}
	// Newest closed top-level issue (highest ClosedAt) must appear first despite higher Rank.
	wantFirst := int64(KeepClosedIssues + 2)
	if derived[0].Number != wantFirst {
		t.Fatalf("expected newest-closed issue #%d first, got #%d", wantFirst, derived[0].Number)
	}
	if derived[len(derived)-1].Number != 3 {
		t.Fatalf("expected oldest retained closed issue #3 last, got #%d", derived[len(derived)-1].Number)
	}
}

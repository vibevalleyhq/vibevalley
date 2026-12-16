package board

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func boardWorkflowScreen(t *testing.T, sh *shell.Shell) (*myui.Tester, func(string)) {
	t.Helper()
	original := sh.Locale
	sh.SetLocale(protocol.LocaleZh)
	t.Cleanup(func() { sh.SetLocale(original) })
	tt := myui.NewTester(sh.View, 1440, 900)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	return tt, func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
	}
}

func TestBoardEmptyStartActions(t *testing.T) {
	pg, sh, stub := newTestBoardHarness(t)
	opened := 0
	pg.OnOpenProject = func(*shell.Shell) { opened++ }
	sh.Bridge.ApplyBundle(protocol.SliceMaskBoard, protocol.SliceBundle{Seq: 2, Board: protocol.BoardSlice{Seq: 2}})
	var draft protocol.IssueRequest
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.EndpointIssueCreate.Op() {
			if err := json.Unmarshal(payload, &draft); err != nil {
				t.Error(err)
			}
			return bridge.CallReply{Payload: json.RawMessage(`{"id":"new","status":"todo"}`)}, nil
		}
		return bridge.CallReply{}, nil
	}
	tt, click := boardWorkflowScreen(t, sh)
	click(locales.BoardOpenProject())
	if opened != 1 || sh.Route != shell.RouteBoard {
		t.Fatalf("expected open project request without leaving the board, got %d, %s", opened, sh.Route)
	}
	click(locales.BoardWriteFirstIssue())
	if _, ok := tt.Find("board-start"); ok {
		t.Fatal("duplicate actions while writing the first issue")
	}
	if !tt.Focused(locales.BoardNewIssueTitle()) {
		t.Fatal("new issue title should be focused")
	}
	tt.Type("Draft")
	tt.Frame()
	click(locales.BoardCreate())
	if draft.Title != "Draft" || draft.Repo != nil {
		t.Fatalf("invalid no-repository draft %+v", draft)
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatalf("reactivity: %v %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestBoardPagingFilterSummaryAndHiddenCards(t *testing.T) {
	pg, sh, _ := newTestBoardHarness(t)
	issues := []protocol.Issue{}
	for i, st := range []protocol.IssueStatus{protocol.IssueStatusBacklog, protocol.IssueStatusTodo, protocol.IssueStatusInProgress, protocol.IssueStatusInReview, protocol.IssueStatusDone, protocol.IssueStatusTodo, protocol.IssueStatusInProgress} {
		title := []string{"Plan", "Preview", "导出进度", "Review", "Delivered", "Guide", "导出格式"}[i]
		iss := protocol.NewIssue(title, int64(101+i), title, 100)
		iss.Status = st
		issues = append(issues, iss)
	}
	sh.Bridge.ApplyBundle(protocol.SliceMaskBoard, protocol.SliceBundle{Seq: 2, Board: protocol.BoardSlice{Seq: 2, Issues: issues}})
	tt, click := boardWorkflowScreen(t, sh)
	click("board-more-columns")
	if r, ok := tt.Find("#105 Delivered"); !ok || r.X < 0 || r.X+r.W > 1440 {
		t.Fatalf("missing #105 after paging %v", r)
	}
	click("board-first-column")
	click(locales.BoardFilter())
	click("Scope Active")
	if _, ok := tt.Find("pulse-pill-active"); ok {
		t.Fatal("duplicate active condition")
	}
	if !slices.Contains(tt.Texts(), "匹配 5 张") {
		t.Fatalf("matched count %v", tt.Texts())
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	click("board-clear-applied")
	click(locales.BoardFilterIssues())
	tt.Type("导出")
	tt.Frame()
	if _, ok := tt.Find("board-filtered-todo"); !ok || !slices.Contains(tt.Texts(), "本列无匹配，已隐藏 2 张") {
		t.Fatalf("filtered lane: %v", tt.Texts())
	}
	click("board-clear-applied")
	for _, label := range []string{"#102 Preview", "#106 Guide"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing %s", label)
		}
	}
	pg.SetPulseFilter(sh, bizboard.PulseInReview)
	tt.Frame()
	if !slices.Contains(tt.Texts(), "待验收") || !slices.Contains(tt.Texts(), "匹配 1 张") {
		t.Fatalf("missing review condition %v", tt.Texts())
	}
	click("board-clear-applied")
	if _, ok := tt.Find("board-applied-filters"); ok {
		t.Fatal("stale filters")
	}
}

func TestCreateIssueRetryPreservesDraft(t *testing.T) {
	_, sh, stub := newTestBoardHarness(t)
	var requests []protocol.IssueRequest
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		if op != protocol.EndpointIssueCreate.Op() {
			return bridge.CallReply{}, nil
		}
		var req protocol.IssueRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			t.Error(err)
		}
		requests = append(requests, req)
		if len(requests) < 3 {
			return bridge.CallReply{}, errors.New("timeout")
		}
		return bridge.CallReply{Payload: json.RawMessage(`{"id":"created","status":"todo"}`)}, nil
	}
	tt, click := boardWorkflowScreen(t, sh)
	click(locales.BoardNewIssue())
	tt.Type("Draft")
	click(locales.BoardOptionalDescription())
	tt.Type("Details")
	click(locales.BoardMoreProperties())
	for _, label := range []string{locales.BoardPriority(), locales.BoardLookStatus(), locales.BoardLookRepo(), locales.BoardAcceptanceTemplate()} {
		if !slices.Contains(tt.Texts(), label) {
			t.Fatalf("missing property %s", label)
		}
	}
	click(locales.SharedPriorityUrgent())
	click(locales.BoardTemplateUI())
	click(locales.BoardCreate())
	if _, ok := tt.Find("board-create-error"); !ok || !strings.Contains(strings.Join(tt.Texts(), " "), "timeout") {
		t.Fatalf("missing inline error %v", tt.Texts())
	}
	click("board-create-retry")
	if len(requests) != 2 || requests[0].RequestKey == nil || requests[1].RequestKey == nil || *requests[0].RequestKey != *requests[1].RequestKey {
		t.Fatalf("retry must reuse request key %v", requests)
	}
	if r := requests[1]; r.Title != "Draft" || r.Description == nil || *r.Description != "Details" || r.Priority == nil || *r.Priority != protocol.PriorityUrgent || r.AcceptancePreset == nil || *r.AcceptancePreset != protocol.AcceptancePresetUiReview {
		t.Fatalf("lost draft %+v", r)
	}
	click(locales.SharedPriorityLow())
	click("board-create-retry")
	if len(requests) != 3 || requests[2].RequestKey == nil || *requests[1].RequestKey == *requests[2].RequestKey {
		t.Fatal("changed draft must get a fresh key")
	}
	if _, ok := tt.Find("board-create-bar"); ok {
		t.Fatal("successful retry should close the composer")
	}
}

func TestDetailStatusMenuNumberAndAttachmentDestination(t *testing.T) {
	for _, input := range []string{"keyboard", "mouse"} {
		t.Run(input, func(t *testing.T) {
			pg, sh, stub := newTestBoardHarness(t)
			issue := protocol.NewIssue("iss-2", 102, "Preview", 100)
			issue.Status = protocol.IssueStatusTodo
			issue.Attachments = []protocol.Attachment{{Id: "test", Name: "evidence.txt", Type: "text/plain", Size: 12}}
			sh.Bridge.ApplyBundle(protocol.SliceMaskBoard, protocol.SliceBundle{Seq: 2, Board: protocol.BoardSlice{Seq: 2, Issues: []protocol.Issue{issue}}})
			tt, click := boardWorkflowScreen(t, sh)
			click("#102 Preview")
			if strings.Count(strings.Join(tt.Texts(), "\n"), locales.BoardAddIssueFiles()) != 1 {
				t.Fatalf("expected one issue attachment upload action %v", tt.Texts())
			}
			for _, label := range []string{"attachment-open-test", "body-attachment-open-test"} {
				if _, ok := tt.Find(label); !ok {
					t.Fatalf("missing attachment entry %s", label)
				}
			}
			click("todo-status")
			if input == "keyboard" {
				tt.Key(0, myui.Key3)
			} else {
				click("status-opt-3")
			}
			tt.Frame()
			tt.Frame()
			if _, ok := tt.Find("todo-status-search"); ok || pg.KeyboardState().StatusMenuOpen {
				t.Fatal("status menu did not close")
			}
			if _, ok := tt.Find("撤销"); !ok {
				t.Fatal("status change must offer undo")
			}
			stub.mu.Lock()
			defer stub.mu.Unlock()
			moves := 0
			for _, call := range stub.log {
				if call.Op != protocol.EndpointIssueStatusUpdate.Op() {
					continue
				}
				moves++
				var req protocol.IssueStatusUpdateInput
				if err := json.Unmarshal(call.Payload, &req); err != nil || req.Id != "iss-2" || req.Status != protocol.IssueStatusInProgress {
					t.Fatalf("wrong status %s", call.Payload)
				}
			}
			if moves != 1 {
				t.Fatalf("status updates %d", moves)
			}
		})
	}
}

func TestReviewSummaryDistinguishesProgressAndEvidence(t *testing.T) {
	pg, sh, _ := newTestBoardHarness(t)
	defer sh.SetLocale(sh.Locale)
	sh.SetLocale(protocol.LocaleZh)
	iss := protocol.NewIssue("iss-4", 104, "Review", 100)
	iss.Stage.State = protocol.IssueStageKindReviewing
	iss.Acceptance = &protocol.AcceptanceProgress{Passed: 3, Total: 3}
	_, _, line := stageToneAndCopy(sh, iss)
	if !strings.Contains(line, "已通过 3/3") || !strings.Contains(line, "未附交付记录") {
		t.Fatalf("review summary %q", line)
	}
	iss.Acceptance = &protocol.AcceptanceProgress{Passed: 2, Total: 3, NotApplicable: 1}
	iss.PullRequest = &protocol.PullRequest{Number: 12}
	_, _, line = stageToneAndCopy(sh, iss)
	if !strings.Contains(line, "已通过 2/3") || !strings.Contains(line, "PR #12") || strings.Contains(line, "未附") {
		t.Fatalf("review summary %q", line)
	}

	iss.Status = protocol.IssueStatusInReview
	iss.Stage.Acts = []protocol.IssueAction{protocol.IssueActionMove(protocol.IssueActComplete, protocol.IssueStatusDone, protocol.ActWordsNone)}
	iss.Stage.Lead = protocol.Ptr(protocol.IssueActComplete)
	iss.PullRequest.Url = "https://example.test/pr/12"
	var opened string
	pg.OnOpenMarkdownLink = func(_ *shell.Shell, url string) { opened = url }
	sh.Bridge.ApplyBundle(protocol.SliceMaskBoard, protocol.SliceBundle{Seq: 2, Board: protocol.BoardSlice{Seq: 2, Issues: []protocol.Issue{iss}}})
	tt, click := boardWorkflowScreen(t, sh)
	click("#104 Review")
	evidence, ok := tt.Find("issue-section-evidence")
	buttons, found := tt.Find("issue-ask-acts")
	if !found || !ok || evidence.Y+evidence.H > buttons.Y {
		t.Fatalf("evidence %v should appear above decisions %v", evidence, buttons)
	}
	click("issue-section-evidence")
	click("issue-open-evidence-pr")
	if opened != iss.PullRequest.Url {
		t.Fatalf("wrong PR target %q", opened)
	}
}

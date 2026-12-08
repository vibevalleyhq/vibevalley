package views

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestVV073AgentsDeleteTwoStepAndRPCErrorHandling(t *testing.T) {
	wb, sh, stub := newDashboardFixtureWorkbench(t, false)
	st := getAgentsState(wb)
	failErr := errors.New("backend rejected request")

	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointAgentDelete.Op(),
			protocol.EndpointSessionStop.Op(),
			protocol.EndpointSessionCloseWorkspace.Op(),
			protocol.EndpointSessionEvalCreate.Op(),
			protocol.EndpointIssueCommentCreate.Op(),
			protocol.EndpointIssueStatusUpdate.Op():
			return bridge.CallReply{}, failErr
		case protocol.EndpointSessionOpenWorkspace.Op():
			raw, _ := json.Marshal(protocol.SessionWorkspace{
				Id: "sess-err-1",
				Session: protocol.Session{
					Id:         "sess-err-1",
					Controller: protocol.SessionControllerUser,
					Policy:     protocol.ExecutionPolicySandboxDir(),
					Phase:      protocol.NewPhaseResting(),
				},
				PermissionMode: protocol.SessionPermissionModeAsk,
			})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointSessionApprovalList.Op():
			raw, _ := json.Marshal([]protocol.SessionApproval{})
			return bridge.CallReply{Payload: raw}, nil
		}
		return bridge.CallReply{}, nil
	}

	tester := myui.NewTester(sh.View, 1440, 900)
	sh.Route = shell.RouteID("/agents")
	sh.Bump()
	tester.Frame()

	if err := tester.Click("Select Agent worker-claude"); err != nil {
		t.Fatalf("select worker-claude: %v", err)
	}
	tester.Frame()

	agentsStateMu.Lock()
	initialCount := len(st.agents)
	agentsStateMu.Unlock()

	// 1. First click on delete only arms confirmation, no RPC yet.
	if err := tester.Click("agent-delete"); err != nil {
		t.Fatalf("click agent-delete: %v", err)
	}
	tester.Frame()
	if slices.Contains(stub.CallOps(), protocol.EndpointAgentDelete.Op()) {
		t.Fatalf("expected first delete click not to call agent.delete, got %v", stub.CallOps())
	}

	// Cancel disarms confirmation.
	if err := tester.Click("agent-delete-cancel"); err != nil {
		t.Fatalf("click agent-delete-cancel: %v", err)
	}
	tester.Frame()

	// 2. Confirm delete when RPC fails: agent stays in list, error banner is shown.
	if err := tester.Click("agent-delete"); err != nil {
		t.Fatalf("click agent-delete again: %v", err)
	}
	tester.Frame()
	if err := tester.Click("agent-delete-confirm"); err != nil {
		t.Fatalf("click agent-delete-confirm: %v", err)
	}
	tester.Frame()

	agentsStateMu.Lock()
	afterFailCount := len(st.agents)
	isErr := st.lastActionIsErr
	selectedAfterFail := st.selectedAgentID
	agentsStateMu.Unlock()
	if afterFailCount != initialCount {
		t.Fatalf("expected agent list preserved on delete failure (%d -> %d)", initialCount, afterFailCount)
	}
	if !isErr {
		t.Fatalf("expected lastActionIsErr=true on delete failure")
	}
	if selectedAfterFail == "" {
		t.Fatalf("expected selectedAgentID preserved on delete failure")
	}
	if _, ok := tester.Find("agents-action-error"); !ok {
		t.Fatalf("expected agents-action-error banner to be rendered")
	}

	// 3. Open workspace succeeds, then failing eval/comment/close preserve input and session.
	if err := tester.Click("开启工作区会话"); err != nil {
		t.Fatalf("click open workspace: %v", err)
	}
	tester.Frame()

	st.evalWantInput.Set("keep my eval draft")
	if err := tester.Click("新建评测"); err != nil {
		t.Fatalf("click create eval: %v", err)
	}
	tester.Frame()
	if got := st.evalWantInput.Get(); got != "keep my eval draft" {
		t.Fatalf("expected evalWantInput preserved on RPC error, got %q", got)
	}

	st.issueCommentInp.Set("keep my issue comment")
	if err := tester.Click("留言"); err != nil {
		t.Fatalf("click comment: %v", err)
	}
	tester.Frame()
	if got := st.issueCommentInp.Get(); got != "keep my issue comment" {
		t.Fatalf("expected issueCommentInp preserved on RPC error, got %q", got)
	}

	if err := tester.Click("关闭工作区"); err != nil {
		t.Fatalf("click close workspace: %v", err)
	}
	tester.Frame()
	agentsStateMu.Lock()
	keptSess := st.activeSessionByAgent["worker-claude"]
	agentsStateMu.Unlock()
	if keptSess != "sess-err-1" {
		t.Fatalf("expected activeSessionByAgent preserved on closeWorkspace failure, got %q", keptSess)
	}

	// 4. ApproveTool with empty approval list must NOT call session.approval.resolve with fake IDs.
	if err := tester.Click("批准待审操作"); err != nil {
		t.Fatalf("click approve tool: %v", err)
	}
	tester.Frame()
	if slices.Contains(stub.CallOps(), protocol.EndpointSessionApprovalResolve.Op()) {
		t.Fatalf("expected no session.approval.resolve when approval list is empty, got %v", stub.CallOps())
	}
}

func TestVV073AgentsApproveToolResolvesRealPendingApproval(t *testing.T) {
	_, sh, stub := newDashboardFixtureWorkbench(t, false)
	var resolvedReq protocol.SessionApprovalResolveInput
	resolvedCalled := false

	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		switch op {
		case protocol.EndpointSessionOpenWorkspace.Op():
			raw, _ := json.Marshal(protocol.SessionWorkspace{
				Id: "sess-real-1",
				Session: protocol.Session{
					Id:         "sess-real-1",
					Controller: protocol.SessionControllerUser,
					Policy:     protocol.ExecutionPolicySandboxDir(),
					Phase:      protocol.NewPhaseResting(),
				},
				PermissionMode: protocol.SessionPermissionModeAsk,
			})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointSessionApprovalList.Op():
			raw, _ := json.Marshal([]protocol.SessionApproval{{
				Id:         "sess-real-1",
				TaskId:     "task-real-77",
				ToolCallId: "tool-call-88",
				ToolName:   "bash",
			}})
			return bridge.CallReply{Payload: raw}, nil
		case protocol.EndpointSessionApprovalResolve.Op():
			resolvedCalled = true
			if err := json.Unmarshal(payload, &resolvedReq); err != nil {
				t.Errorf("unmarshal resolve input: %v", err)
			}
			return bridge.CallReply{}, nil
		}
		return bridge.CallReply{}, nil
	}

	tester := myui.NewTester(sh.View, 1440, 900)
	sh.Route = shell.RouteID("/agents")
	sh.Bump()
	tester.Frame()
	if err := tester.Click("Select Agent worker-claude"); err != nil {
		t.Fatalf("select worker-claude: %v", err)
	}
	tester.Frame()
	if err := tester.Click("开启工作区会话"); err != nil {
		t.Fatalf("open workspace: %v", err)
	}
	tester.Frame()
	if err := tester.Click("批准待审操作"); err != nil {
		t.Fatalf("approve tool: %v", err)
	}
	tester.Frame()

	if !resolvedCalled {
		t.Fatalf("expected session.approval.resolve to be called")
	}
	if resolvedReq.Id != "sess-real-1" || resolvedReq.TaskId != "task-real-77" || resolvedReq.ToolCallId != "tool-call-88" || !resolvedReq.Approved {
		t.Fatalf("unexpected approval resolve payload: %+v", resolvedReq)
	}
}

func TestVV073NotesFileDeleteTwoStepAndErrorPreservesDraft(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.EndpointNoteFileDelete.Op() || op == protocol.EndpointNoteFileWrite.Op() {
			return bridge.CallReply{}, errors.New("disk read-only")
		}
		return bridge.CallReply{}, nil
	}

	st := notesStateFor(wb)
	st.mu.Lock()
	st.FilesDrawerOpen = true
	st.NoteFiles = []protocol.NoteFileMeta{{Path: "structure/spec.md", Mime: "text/markdown", Size: 42}}
	st.SelectedFilePath = "structure/spec.md"
	st.mu.Unlock()
	st.FileEditorDraft.Set("important unsaved note content")

	sh.Navigate(string(shell.RouteNotes))
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	// 1. First click only arms confirmation.
	if err := tester.Click("notes-file-delete-0"); err != nil {
		t.Fatalf("click notes-file-delete-0: %v", err)
	}
	tester.Frame()
	if slices.Contains(stub.CallOps(), protocol.EndpointNoteFileDelete.Op()) {
		t.Fatalf("expected first click not to dispatch note.file.delete")
	}

	// 2. Confirm click fails -> preserves file list, selected path, draft, and shows error banner.
	if err := tester.Click("notes-file-delete-confirm-0"); err != nil {
		t.Fatalf("click notes-file-delete-confirm-0: %v", err)
	}
	tester.Frame()

	st.mu.Lock()
	fileCount := len(st.NoteFiles)
	selPath := st.SelectedFilePath
	opErr := st.FileOpError
	st.mu.Unlock()
	if fileCount != 1 {
		t.Fatalf("expected note file preserved on delete failure, got %d", fileCount)
	}
	if selPath != "structure/spec.md" {
		t.Fatalf("expected SelectedFilePath preserved on delete failure, got %q", selPath)
	}
	if got := st.FileEditorDraft.Get(); got != "important unsaved note content" {
		t.Fatalf("expected FileEditorDraft preserved on delete failure, got %q", got)
	}
	if opErr == "" {
		t.Fatalf("expected FileOpError set on delete failure")
	}
	if _, ok := tester.Find("notes-file-error"); !ok {
		t.Fatalf("expected notes-file-error banner to be rendered")
	}
}

func TestVV073ChannelCronDeleteTwoStepAndErrorPreservesList(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.EndpointCronDelete.Op() {
			return bridge.CallReply{}, errors.New("cron locked")
		}
		return bridge.CallReply{}, nil
	}

	ex := getChannelExtra(wb)
	channelExtraMu.Lock()
	ex.crons = []protocol.Cron{{Id: "cron-1", Name: "Nightly Audit", Channel: "eng", Enabled: true}}
	channelExtraMu.Unlock()

	sh.Navigate(string(shell.RouteChannels))
	tester := myui.NewTester(sh.View, 1440, 900)
	tester.Frame()

	wb.mu.Lock()
	wb.ChannelTab = "crons"
	wb.mu.Unlock()
	sh.Bump()
	tester.Frame()

	// 1. First click arms confirmation without calling cron.delete.
	if err := tester.Click("cron-delete-cron-1"); err != nil {
		t.Fatalf("click cron-delete-cron-1: %v", err)
	}
	tester.Frame()
	if slices.Contains(stub.CallOps(), protocol.EndpointCronDelete.Op()) {
		t.Fatalf("expected first cron delete click not to dispatch cron.delete")
	}

	// 2. Confirm click fails -> preserves cron and shows error banner.
	if err := tester.Click("cron-delete-confirm-cron-1"); err != nil {
		t.Fatalf("click cron-delete-confirm-cron-1: %v", err)
	}
	tester.Frame()

	channelExtraMu.Lock()
	remaining := len(ex.crons)
	isErr := ex.statusNoticeIsErr
	channelExtraMu.Unlock()
	if remaining != 1 {
		t.Fatalf("expected cron preserved on delete error, got %d", remaining)
	}
	if !isErr {
		t.Fatalf("expected statusNoticeIsErr=true on cron delete error")
	}
	if _, ok := tester.Find("channel-cron-error"); !ok {
		t.Fatalf("expected channel-cron-error banner to be rendered")
	}
}

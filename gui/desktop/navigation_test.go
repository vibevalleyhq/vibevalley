package desktop

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestOpenLinkedNoteBeforeTreeLoadAndDiscardLateResponse(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()
	sh.Navigate("/channels")
	lookups := 0
	stub.callFn = func(op string, payload json.RawMessage) (bridge.CallReply, error) {
		if op != protocol.OpNoteGet.Op() {
			return bridge.CallReply{}, nil
		}
		lookups++
		var req protocol.NoteGetInput
		if err := json.Unmarshal(payload, &req); err != nil {
			return bridge.CallReply{}, err
		}
		switch req.ID {
		case "late":
			sh.Navigate("/settings")
		case "missing":
			return bridge.CallReply{}, nil
		}
		raw, err := json.Marshal(protocol.Note{ID: req.ID, Title: "Issue body", NoteType: protocol.NoteTypeDoc})
		return bridge.CallReply{Payload: raw}, err
	}
	sh.OpenTarget(state.RouteNotes, "linked")
	if sh.CurrentRoute() != state.RouteNotes || wb.Notes.SelectedNoteID.Peek() != "linked" || lookups != 1 {
		t.Fatalf("linked note not resolved: %s %s, %d lookups", sh.CurrentRoute(), wb.Notes.SelectedNoteID.Peek(), lookups)
	}
	if !sh.ReturnToSource() || sh.CurrentRoute() != state.RouteChannels {
		t.Fatal("missing return to source")
	}
	sh.OpenTarget(state.RouteNotes, "missing")
	if sh.CurrentRoute() != state.RouteChannels || len(sh.Toasts.Items()) == 0 {
		t.Fatal("missing target silently opened another document")
	}
	sh.OpenTarget(state.RouteNotes, "late")
	if sh.CurrentRoute() != state.RouteSettings || wb.Notes.SelectedNoteID.Peek() != "linked" {
		t.Fatal("late note stole navigation")
	}
}

func TestPaletteLocatesCurrentIssueAndReturns(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()
	sh.Navigate("/board")
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	wb.Board.SelectIssue(sh.App, "iss-2")
	tt.Frame()
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	sh.Navigate("/notes")
	tt.Frame()
	note := wb.Notes.SelectedNoteID.Peek()
	wb.Board.Filter.Set("not-matched")
	search := func(query, id, title string) {
		t.Helper()
		tt.Key(myui.Cmd, myui.KeyK)
		tt.Frame()
		if !sh.PaletteState.Open.Peek() {
			t.Fatalf("palette did not open from %s", sh.CurrentRoute())
		}
		tt.Type(query)
		tt.Frame()
		tt.Key(0, myui.KeyEnter)
		tt.Frame()
		if sh.CurrentRoute() != state.RouteBoard || sh.CurrentSubRoute() != "/"+id || wb.Board.SelectedIssue() != id || wb.Board.KeyboardState().FocusedID != id {
			t.Fatalf("wrong issue route=%s%s selected=%s focused=%s", sh.CurrentRoute(), sh.CurrentSubRoute(), wb.Board.SelectedIssue(), wb.Board.KeyboardState().FocusedID)
		}
		if _, ok := tt.Find("issue-detail-modal"); !ok || !strings.Contains(strings.Join(tt.Texts(), " "), title) {
			t.Fatalf("issue detail missing %q, got %v", title, tt.Texts())
		}
	}
	search("#101", "iss-1", "Implement native Kanban")
	search("#102", "iss-2", "Ship voice status bar")
	search("#101", "iss-1", "Implement native Kanban")
	tt.Key(myui.Cmd, myui.KeyJ)
	tt.Frame()
	if !wb.Channels.QuickSwitcherOpen() {
		t.Fatal("expected switcher above issue")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if !sh.Env.Layers.IsTop("board-issue-detail") || wb.Board.SelectedIssue() != "iss-1" {
		t.Fatal("first Escape should dismiss switcher only")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if sh.CurrentRoute() != state.RouteNotes || wb.Notes.SelectedNoteID.Peek() != note || sh.Env.Layers.Len() != 0 || wb.Board.Filter.Peek() != "not-matched" {
		t.Fatalf("return failed %s %q layers=%d", sh.CurrentRoute(), wb.Notes.SelectedNoteID.Peek(), sh.Env.Layers.Len())
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked: %v", u)
	}
	if st := tt.StaticEffects(); len(st) != 0 {
		t.Fatalf("static: %v", st)
	}
}

func TestPaletteMatchesLateIssueAndRejectsStaleTarget(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()
	sh.Navigate("/notes")
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	sh.ToggleCommandPalette()
	tt.Frame()
	tt.Type("#21")
	tt.Frame()
	var issues []protocol.Issue
	for i := 1; i <= 21; i++ {
		issues = append(issues, protocol.NewIssue(fmt.Sprintf("late-%d", i), int64(i), "Shared title", 1700000000000))
	}
	apply := func(seq int64, list []protocol.Issue) {
		sh.Bridge.ApplyBundle(protocol.SliceMaskBoard, protocol.SliceBundle{Seq: seq, Board: protocol.BoardSlice{Seq: seq, Issues: list}})
		sh.BumpSlice(protocol.SliceMaskBoard)
		tt.Frame()
	}
	apply(2, issues)
	if _, ok := tt.Find("#21 Shared title"); !ok {
		t.Fatalf("missing late issue: %v", tt.Texts())
	}
	var stale func()
	for _, item := range sh.Commands() {
		if item.ID == "issue-late-21" {
			stale = item.Action
		}
	}
	if stale == nil {
		t.Fatal("missing command")
	}
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if wb.Board.SelectedIssue() != "late-21" {
		t.Fatalf("wrong issue %q", wb.Board.SelectedIssue())
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	apply(3, issues[:20])
	stale()
	tt.Frame()
	if sh.CurrentRoute() != state.RouteNotes || wb.Board.SelectedIssue() != "" || len(sh.Toasts.Items()) == 0 {
		t.Fatalf("stale target navigated or lacked feedback: %s, %q", sh.CurrentRoute(), wb.Board.SelectedIssue())
	}
}

func TestQuickSwitcherCancelKeepsPageAndInput(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()
	input := myui.NewSignal("az")
	sh.RouteView = func(*myui.Route) { myui.TextInput(input).Label("draft").AutoFocus() }
	tt := myui.NewTester(sh.View, 1280, 800)
	defer tt.Close()
	for _, path := range []string{"/settings/appearance", "/notes", "/projects"} {
		sh.Navigate(path)
		tt.Frame()
		if err := tt.Focus("draft"); err != nil {
			t.Fatal(err)
		}
		tt.Key(myui.Cmd, myui.KeyRight)
		tt.Key(0, myui.KeyLeft)
		prev := input.Peek()
		tt.Key(myui.Cmd, myui.KeyJ)
		tt.Frame()
		tt.Type("zzz-no-match")
		tt.Frame()
		if !wb.Channels.QuickSwitcherOpen() || string(sh.CurrentRoute())+sh.CurrentSubRoute() != path {
			t.Fatalf("changed page before confirming %s", path)
		}
		tt.Key(0, myui.KeyEscape)
		tt.Frame()
		if !tt.Focused("draft") || sh.Env.Layers.Len() != 0 {
			t.Fatalf("focus was not restored on %s", path)
		}
		tt.Type("x")
		tt.Frame()
		if input.Peek() != strings.TrimSuffix(prev, "z")+"xz" {
			t.Fatalf("caret changed on %s: %q", path, input.Peek())
		}
	}
	if slices.Contains(stub.CallOps(), protocol.OpChannelDirectCreate.Op()) {
		t.Fatal("cancel created a DM")
	}
}

func TestNewItemShortcutMatchesCurrentMenu(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()
	var menu string
	sh.OnNewLabel = func(label string) { menu = label }
	sh.Navigate("/notes")
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	tt.Key(myui.Cmd, myui.KeyN)
	tt.Frame()
	if menu != "新建笔记" || !slices.Contains(stub.CallOps(), protocol.OpNoteCreate.Op()) {
		t.Fatalf("new note: %q %v", menu, stub.CallOps())
	}
	sh.Navigate("/board")
	calls := 0
	sh.OnNewChat = func() { calls++ }
	tt.Frame()
	tt.Key(myui.Cmd, myui.KeyN)
	tt.Frame()
	if menu != "新建对话" || calls != 1 {
		t.Fatalf("new chat: %q %d", menu, calls)
	}
}

func TestClearOutboxCommandRequiresCurrentConfirmation(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()
	sh.Navigate("/board")
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	apply := func(seq, n int64) {
		sh.Bridge.ApplyBundle(protocol.SliceMaskCollab, protocol.SliceBundle{Seq: seq, Collab: protocol.CollabSlice{Seq: seq, Connectors: []protocol.ConnectorStatus{{Id: protocol.ConnectorIDWeixin, Pending: n}, {Id: protocol.ConnectorIDFeishu, Pending: 3}, {Id: protocol.ConnectorIDQq}}}})
		sh.BumpSlice(protocol.SliceMaskCollab)
		tt.Frame()
	}
	apply(2, 2)
	var open func()
	for _, cmd := range sh.Commands() {
		if cmd.ID == "action-clear-outbox" {
			open = cmd.Action
		}
	}
	if open == nil {
		t.Fatal("clear action missing")
	}
	open()
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), " "), "全部渠道的 5 条") {
		t.Fatalf("missing scope/count: %v", tt.Texts())
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	open()
	tt.Frame()
	apply(3, 1)
	if err := tt.Click("确认清理"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if slices.Contains(stub.CallOps(), protocol.OpConnectorOutboxClear.Op()) {
		t.Fatalf("clear with cancelled/stale confirmation: %v", stub.CallOps())
	}
	open()
	tt.Frame()
	if err := tt.Click("确认清理"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	n := 0
	for _, op := range stub.CallOps() {
		if op == protocol.OpConnectorOutboxClear.Op() {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("expected one confirmed clear: %v", stub.CallOps())
	}
}

func TestQuickSwitcherLiveResultsSeparateTrajectoryFromDirectMessage(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()
	sh.Navigate("/notes")
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	tt.Key(myui.Cmd, myui.KeyJ)
	tt.Frame()
	tt.Type("late-worker")
	tt.Frame()
	sess := protocol.SessionView{Id: "late-run", Name: "Runner", Profile: new("late-worker")}
	sh.Bridge.ApplyBundle(protocol.SliceMaskSessions, protocol.SliceBundle{Seq: 2, Sessions: protocol.SessionsSlice{Seq: 2, Sessions: []protocol.SessionView{sess}}})
	sh.BumpSlice(protocol.SliceMaskSessions)
	tt.Frame()
	if _, ok := tt.Find("switcher-item-session-late-run"); !ok {
		t.Fatal("new session missing while open")
	}
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if sh.CurrentRoute() != state.RouteProjects || sh.CurrentSubRoute() != "/late-run" || slices.Contains(stub.CallOps(), protocol.OpChannelDirectCreate.Op()) {
		t.Fatalf("trajectory: %s, %s, %v", sh.CurrentRoute(), sh.CurrentSubRoute(), stub.CallOps())
	}
	if !sh.ReturnToSource() || sh.CurrentRoute() != state.RouteNotes {
		t.Fatal("missing return to notes")
	}
	tt.Frame()
	openDM := func() {
		t.Helper()
		tt.Key(myui.Cmd, myui.KeyJ)
		tt.Frame()
		if err := tt.Click("switcher-item-profile-late-worker"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	openDM()
	if sh.CurrentRoute() != state.RouteNotes || len(sh.Toasts.Items()) == 0 {
		t.Fatal("empty direct channel receipt navigated away")
	}
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpChannelDirectCreate.Op() {
			return bridge.CallReply{Payload: json.RawMessage(`"dm_late-worker"`)}, nil
		}
		return bridge.CallReply{}, nil
	}
	openDM()
	if sh.CurrentRoute() != state.RouteChannels || sh.CurrentSubRoute() != "/dm_late-worker" || wb.Channels.SelectedChannel() != "dm_late-worker" {
		t.Fatalf("direct channel: %s%s, selected=%s", sh.CurrentRoute(), sh.CurrentSubRoute(), wb.Channels.SelectedChannel())
	}
}

func TestBoardDetailEscapeFirstRailClick(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()
	sh.Navigate("/board")
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("#101 Implement native Kanban"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("issue-detail-modal"); !ok {
		t.Fatal("detail did not open")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if _, ok := tt.Find("issue-detail-modal-backdrop"); ok || wb.Board.SelectedIssue() != "" || sh.Env.Layers.Len() != 0 || sh.CurrentRoute() != state.RouteBoard {
		t.Fatalf("modal lingered: backdrop %v selected %q layers %d", ok, wb.Board.SelectedIssue(), sh.Env.Layers.Len())
	}
	if err := tt.Click(locales.InboxInbox()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if sh.CurrentRoute() != state.RouteInbox {
		t.Fatalf("first rail click after Escape missed: %q", sh.CurrentRoute())
	}
}

func TestBoardKeyboardSearchEscapeAfterFocusSettles(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()
	sh.Navigate("/board")
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	tt.Key(myui.Cmd, myui.KeyK)
	tt.Frame()
	tt.Type("#101")
	tt.Frame()
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	// Give the automatically focused control time to show a tooltip.
	tt.Advance(time.Second)
	tt.Frame()
	if wb.Board.SelectedIssue() != "iss-1" || !sh.Env.Layers.IsTop("board-issue-detail") {
		t.Fatal("keyboard search did not open the expected issue")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if _, ok := tt.Find("issue-detail-modal"); ok || sh.Env.Layers.Len() != 0 || wb.Board.SelectedIssue() != "" {
		t.Fatal("Escape after keyboard search must close the detail on the first press")
	}
}

func TestBoardCreateEscapeKeepsDraftAndDismissesTopLayerFirst(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()
	sh.Navigate("/board")
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	tt.Frame()
	open := func() {
		t.Helper()
		if err := tt.Click(locales.BoardNewIssue()); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !wb.Board.CreateOpen() {
			t.Fatal("form didn't open")
		}
	}
	open()
	if err := tt.Focus(locales.BoardNewIssueTitle()); err != nil {
		t.Fatal(err)
	}
	tt.Type("keep draft")
	tt.Frame()
	tt.Key(myui.Cmd, myui.KeyK)
	tt.Frame()
	if !sh.PaletteState.Open.Peek() {
		t.Fatal("palette didn't open")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if sh.PaletteState.Open.Peek() || !wb.Board.CreateOpen() {
		t.Fatal("Escape must close the top layer only")
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if wb.Board.CreateOpen() {
		t.Fatal("Escape from title did not close composer")
	}
	open()
	if err := tt.Focus(locales.BoardOptionalDescription()); err != nil {
		t.Fatal(err)
	}
	tt.Type("keep description")
	tt.Frame()
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if wb.Board.CreateOpen() {
		t.Fatal("Escape from description did not close composer")
	}
	open()
	if err := tt.Focus(locales.BoardMoreProperties()); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, myui.KeyEscape)
	tt.Frame()
	if wb.Board.CreateOpen() {
		t.Fatal("Escape from a form button did not close composer")
	}
	open()
	if err := tt.Click(locales.BoardCreate()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	var creates []protocol.IssueRequest
	for _, call := range stub.log {
		if call.Op == protocol.OpIssueCreate.Op() {
			var req protocol.IssueRequest
			if err := json.Unmarshal(call.Payload, &req); err != nil {
				t.Fatal(err)
			}
			creates = append(creates, req)
		}
	}
	if len(creates) != 1 || creates[0].Title != "keep draft" || creates[0].Description == nil || *creates[0].Description != "keep description" {
		t.Fatalf("draft discarded or submitted early: %+v", creates)
	}
}

func TestRouterPushCrossPageURLNavigation(t *testing.T) {
	wb, sh, stub := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()

	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.OpChannelDirectCreate.Op() {
			return bridge.CallReply{Payload: json.RawMessage(`"dm_orchestrator"`)}, nil
		}
		return bridge.CallReply{}, nil
	}

	sh.Navigate(string(state.RouteDashboard))
	tt := myui.NewTester(sh.View, 1440, 900)
	defer tt.Close()
	tt.Frame()

	// 1. /channels?dm=<agent> opens direct channel via URL router.
	sh.Store.Router.Push("/channels?dm=orchestrator")
	tt.Frame()
	if !slices.Contains(stub.CallOps(), protocol.OpChannelDirectCreate.Op()) {
		t.Fatalf("expected channel.direct.create on /channels?dm=orchestrator, ops=%v", stub.CallOps())
	}
	if sh.CurrentRoute() != state.RouteChannels || wb.Channels.SelectedChannel() != "dm_orchestrator" {
		t.Fatalf("expected RouteChannels with dm_orchestrator selected, got route=%s ch=%q", sh.CurrentRoute(), wb.Channels.SelectedChannel())
	}

	// 2. /board/<issueId> selects the issue via URL router.
	sh.Store.Router.Push("/board/iss-1")
	tt.Frame()
	if sh.CurrentRoute() != state.RouteBoard || wb.Board.SelectedIssue() != "iss-1" {
		t.Fatalf("expected RouteBoard with iss-1 selected, got route=%s issue=%q", sh.CurrentRoute(), wb.Board.SelectedIssue())
	}
}

func TestOpenSessionRoutesToRealHostContext(t *testing.T) {
	wb, sh, _ := newSeededWorkbench(t)
	defer wb.Close()
	defer sh.Close()

	repoDir := t.TempDir()
	issueID := protocol.IssueId("iss-99")
	chID := "chan-eng"
	sh.Bridge.ApplyBundle(protocol.SliceMaskBoard|protocol.SliceMaskCollab|protocol.SliceMaskSessions, protocol.SliceBundle{
		Seq: 10,
		Board: protocol.BoardSlice{
			Seq:    10,
			Issues: []protocol.Issue{{Id: issueID, Number: 99, Title: "Fix cache"}},
		},
		Collab: protocol.CollabSlice{
			Seq: 10,
			Chat: &protocol.Chat{
				Channels: []protocol.Channel{{Id: chID, Name: new("engineering"), Type: protocol.ChannelTypeChannel}},
			},
		},
		Sessions: protocol.SessionsSlice{
			Seq: 10,
			Sessions: []protocol.SessionView{
				{Id: "sess-issue", Name: "Issue Worker", Issue: &issueID},
				{Id: "sess-chan", Name: "Channel Helper", Channel: &chID},
				{Id: "sess-proj", Name: "Repo Chat", Cwd: &repoDir, Runtime: "claude"},
			},
		},
	})
	sh.BumpSlice(protocol.SliceMaskBoard | protocol.SliceMaskCollab | protocol.SliceMaskSessions)

	sh.OpenSession("sess-issue")
	if sh.CurrentRoute() != state.RouteBoard || wb.Board.SelectedIssue() != issueID {
		t.Fatalf("issue session: got route=%s issue=%q, want /board %q", sh.CurrentRoute(), wb.Board.SelectedIssue(), issueID)
	}

	sh.OpenSession("sess-chan")
	if sh.CurrentRoute() != state.RouteChannels || wb.Channels.SelectedChannel() != chID {
		t.Fatalf("channel session: got route=%s ch=%q, want /channels %q", sh.CurrentRoute(), wb.Channels.SelectedChannel(), chID)
	}

	sh.OpenSession("sess-proj")
	if sh.CurrentRoute() != state.RouteProjects {
		t.Fatalf("workspace session: got route=%s, want /projects", sh.CurrentRoute())
	}
	var activeSID string
	for _, r := range wb.Projects.Repos {
		if r != nil && r.ID == wb.Projects.ActiveRepoID {
			if sw := r.Layout.ActiveSessionPtr(); sw != nil {
				activeSID = sw.SessionID()
			}
		}
	}
	if activeSID != "sess-proj" {
		t.Fatalf("workspace session active tab = %q, want sess-proj", activeSID)
	}
}

package projects

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func sessionOpenFixture() func(string, json.RawMessage) (bridge.CallReply, error) {
	var n int
	return func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.EndpointSessionOpenWorkspace.Op() {
			n++
			b := json.RawMessage(fmt.Sprintf(`{"id":"session-%d","permissionMode":"ask"}`, n))
			return bridge.CallReply{Payload: b}, nil
		}
		return bridge.CallReply{Payload: json.RawMessage("{}")}, nil
	}
}

func TestDraftPreviewOnlyAppendsAfterConfirmation(t *testing.T) {
	pg, s, stub := newSeededProjectsHarness(t)
	repo := BuildRepoEntry("paper", t.TempDir(), nil, nil)
	repo.Layout.OpenChatSession("A", "antigravity", repo.Path, new("Alpha"))
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.restoreSessionUILocked(SessionKey("A"), "antigravity")
	pg.ChatDraft.Set("A  ")
	tester := myui.NewTester(func() { pg.renderTransfer(s.Env.Palette, s) }, 860, 580)
	defer tester.Close()
	for _, target := range []string{"missing", "paper"} {
		pg.PreviewDraft(s, "B", target)
		tester.Frame()
		if pg.ChatDraft.Peek() != "A  " {
			t.Fatal("preview changed draft")
		}
		err := tester.Click(locales.ProjectAppend())
		tester.Frame()
		if target == "missing" {
			if pg.ChatDraft.Peek() != "A  " || pg.transfer.Peek().text == "" {
				t.Fatal("unmatched repository used current draft")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if pg.ChatDraft.Peek() != "A  \n\nB" || pg.transfer.Peek().text != "" {
			t.Fatalf("append failed: %q", pg.ChatDraft.Peek())
		}
	}
	if len(stub.ops) != 0 {
		t.Fatalf("unexpected RPCs %v", stub.ops)
	}
}

func TestMissingWorkspaceIDPreservesDraftAndDoesNotSend(t *testing.T) {
	pg, s, stub := newSeededProjectsHarness(t)
	repo := BuildRepoEntry("paper", t.TempDir(), nil, nil)
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	pg.restoreSessionUILocked(pg.activeSessionKeyLocked(), "antigravity")
	pg.ChatDraft.Set("keep me")
	pg.submitChatComposer(s, repo, "")
	if pg.ChatDraft.Peek() != "keep me" || pg.SessionStatusNotice == "" {
		t.Fatalf("missing ID draft=%q notice=%q", pg.ChatDraft.Peek(), pg.SessionStatusNotice)
	}
	for _, op := range stub.ops {
		if op == protocol.EndpointSessionSend.Op() {
			t.Fatal("sent to an unconfirmed session")
		}
	}
}

func TestSendTimeoutChecksEventsAndReusesKey(t *testing.T) {
	for _, accepted := range []bool{true, false} {
		pg, s, stub := newSeededProjectsHarness(t)
		repo := BuildRepoEntry("paper", t.TempDir(), nil, nil)
		repo.Layout.OpenChatSession("A", "antigravity", repo.Path, new("Alpha"))
		pg.Repos = []*RepoEntry{repo}
		pg.ActiveRepoID = repo.ID
		pg.restoreSessionUILocked(SessionKey("A"), "antigravity")
		var keys []string
		stub.callFn = func(op string, body json.RawMessage) (bridge.CallReply, error) {
			switch op {
			case protocol.EndpointSessionSend.Op():
				var req protocol.SessionSendInput
				if json.Unmarshal(body, &req) != nil || req.SendKey == nil {
					t.Fatal("missing send key")
				}
				keys = append(keys, *req.SendKey)
				return bridge.CallReply{}, context.DeadlineExceeded
			case protocol.EndpointSessionEventList.Op():
				var page protocol.SessionEventPage
				if accepted {
					ev := protocol.NewSessionEvent(1, 1, 1, protocol.SessionEventTypeUserMessage, "B")
					ev.SendKey = &keys[0]
					page.Events = []protocol.SessionEvent{ev}
				}
				b, _ := json.Marshal(page)
				return bridge.CallReply{Payload: b}, nil
			}
			return bridge.CallReply{}, nil
		}
		pg.ChatDraft.Set("B")
		pg.submitChatComposer(s, repo, "A")
		msgs := optimisticMessagesSnapshot(pg, "A")
		if accepted {
			if len(keys) != 1 || len(msgs) != 0 {
				t.Fatalf("acknowledged delivery: %v %v", keys, msgs)
			}
			continue
		}
		if len(msgs) != 1 || msgs[0].status != "failed" {
			t.Fatalf("not reconciled %v", msgs)
		}
		pg.ChatDraft.Set("new draft")
		pg.retryDelivery(s, repo, msgs[0])
		pg.retryDelivery(s, repo, msgs[0])
		if len(keys) != 2 || keys[0] != keys[1] || pg.ChatDraft.Peek() != "new draft" {
			t.Fatalf("keys=%v draft=%s", keys, pg.ChatDraft.Peek())
		}
	}
}

func TestNarrowProjectToolsRetainComposerOnResize(t *testing.T) {
	pg, sh, _ := newSeededProjectsHarness(t)
	repo := BuildRepoEntry("paper", t.TempDir(), nil, nil)
	pg.Repos = []*RepoEntry{repo}
	pg.ActiveRepoID = repo.ID
	sh.Navigate("/projects")
	tester := myui.NewTester(sh.View, 1100, 720)
	defer tester.Close()
	tester.Frame()
	if _, ok := tester.Find("projects-companion-pane"); ok {
		t.Fatal("empty inspector opened before selection")
	}
	pg.ChatDraft.Set("unsent")
	if err := tester.Click("header-toggle-right-pane"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	for _, w := range []float32{1100, 1099, 860, 1100, 1099} {
		tester.Resize(w, 580)
		tester.Frame()
		_, drawer := tester.Find("project-drawer")
		_, tools := tester.Find("projects-companion-pane")
		if _, collapse := tester.Find("collapse-right-pane"); collapse == drawer {
			t.Fatalf("width %.0f: drawer=%t inner close=%t", w, drawer, collapse)
		}
		if drawer != (w < 1100) || !tools || pg.ChatDraft.Peek() != "unsent" || sh.Env.Layers.Contains("project-drawer") != drawer {
			t.Fatalf("width=%.0f drawer=%v tools=%v layers=%d draft=%q", w, drawer, tools, sh.Env.Layers.Len(), pg.ChatDraft.Peek())
		}
	}
	if !sh.Env.Layers.HandleEscape() {
		t.Fatal("no drawer to close")
	}
	tester.Frame()
	if _, ok := tester.Find("projects-companion-pane"); ok {
		t.Fatal("Escape did not close drawer")
	}
	if err := tester.Click("header-toggle-right-pane"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if !sh.Env.Layers.Contains("project-drawer") {
		t.Fatal("drawer did not reopen")
	}
}

func TestProjectSliceBeforeRepoListUsesOneTarget(t *testing.T) {
	pg, s, stub := newSeededProjectsHarness(t)
	dir := t.TempDir()
	stub.bundle.Sessions.Projects = []protocol.Project{{Id: "project-a", Name: "paper", Repositories: []string{"paper"}}}
	stub.bundle.Sessions.Seq++
	if err := s.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatal(err)
	}
	pg.syncReposFromBridgeLocked(s)
	if len(pg.Repos) != 1 {
		t.Fatal("project not projected")
	}
	original := pg.Repos[0]
	pg.ChatDraft.Set("retain")
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		b, _ := json.Marshal([]protocol.RepoSummary{{Name: "paper", Path: dir}})
		return bridge.CallReply{Payload: b}, nil
	}
	pg.fetchRepoListRPC(s)
	if len(pg.Repos) != 1 || pg.Repos[0] != original || original.Path != dir || pg.ChatDraft.Peek() != "retain" {
		t.Fatalf("duplicate target or draft changed: %d, %q, %q", len(pg.Repos), original.Path, pg.ChatDraft.Peek())
	}
}

func TestLateWorkspaceReplyDoesNotSelectOrReplaceAnotherDraft(t *testing.T) {
	pg, s, stub := newSeededProjectsHarness(t)
	a := BuildRepoEntry("one", t.TempDir(), nil, nil)
	b := BuildRepoEntry("two", t.TempDir(), nil, nil)
	pg.Repos = []*RepoEntry{a, b}
	pg.ActiveRepoID = a.ID
	pg.restoreSessionUILocked(pg.activeSessionKeyLocked(), "antigravity")
	pg.ChatDraft.Set("one")
	stub.callFn = func(op string, _ json.RawMessage) (bridge.CallReply, error) {
		if op == protocol.EndpointSessionOpenWorkspace.Op() {
			pg.selectRepo(s, b)
			pg.ChatDraft.Set("two")
			return bridge.CallReply{Payload: json.RawMessage(`{"id":"late"}`)}, nil
		}
		return bridge.CallReply{}, nil
	}
	if sid := pg.openWorkspaceSessionRPC(s, a, pg.activeSessionKeyLocked()); sid != "" || pg.ActiveRepoID != b.ID || pg.ChatDraft.Peek() != "two" {
		t.Fatalf("late workspace took focus %s %q", sid, pg.ChatDraft.Peek())
	}
	pg.selectRepo(s, a)
	if pg.ChatDraft.Peek() != "one" {
		t.Fatal("first draft lost")
	}
}

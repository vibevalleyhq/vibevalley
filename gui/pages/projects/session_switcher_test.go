package projects

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestSessionSwitcherSortsByMostRecentlyUpdatedAndMatchesPinyin(t *testing.T) {
	pg, sh, stub := newSeededProjectsHarness(t)
	stub.mu.Lock()
	stub.bundle.Sessions = protocol.SessionsSlice{
		Seq: 2,
		Sessions: []protocol.SessionView{
			{
				Id:      "sess-old",
				Name:    "旧版接口重构",
				Runtime: "claude",
				HiredAt: 1_000,
				LastRun: &protocol.LastRun{At: 2_000},
			},
			{
				Id:      "sess-mid",
				Name:    "文件树重绘",
				Runtime: "codex",
				HiredAt: 1_500,
				LastRun: &protocol.LastRun{At: 5_000},
			},
			{
				Id:      "sess-live",
				Name:    "图标体系审计",
				Runtime: "gemini",
				HiredAt: 1_200,
				LastRun: &protocol.LastRun{At: 3_000},
			},
		},
	}
	stub.mu.Unlock()
	sh.Bridge.ApplyBundle(protocol.SliceMaskSessions, stub.SnapshotBundle())

	tOld, tMid, tLive := "旧版接口重构", "文件树重绘", "图标体系审计"
	pg.Repos = []*RepoEntry{
		{
			ID:   "repo-a",
			Name: "vibevalley",
			Layout: workspace.Layout{
				Sessions: []workspace.SessionWorkspace{
					{ID: "sess-old", Runtime: "claude", Title: &tOld},
					{ID: "sess-mid", Runtime: "codex", Title: &tMid},
				},
			},
		},
		{
			ID:   "repo-b",
			Name: "设计系统",
			Layout: workspace.Layout{
				Sessions: []workspace.SessionWorkspace{
					{ID: "sess-live", Runtime: "gemini", Title: &tLive},
				},
			},
		},
	}
	// Live in-memory event makes sess-live the most recently updated session.
	pg.SessionEvents["sess-live"] = []protocol.SessionEvent{{Seq: 1, Time: 9_000}}

	items := collectSessionSwitcherEntries(pg, sh)
	if len(items) != 3 {
		t.Fatalf("expected 3 sessions, got %d", len(items))
	}
	if items[0].SessionID != "sess-live" || items[1].SessionID != "sess-mid" || items[2].SessionID != "sess-old" {
		t.Fatalf("expected recent-update order [sess-live, sess-mid, sess-old], got [%s, %s, %s]",
			items[0].SessionID, items[1].SessionID, items[2].SessionID)
	}

	// Empty query preserves recent-update order.
	all := filterSessionSwitcherEntries(items, "")
	if len(all) != 3 || all[0].SessionID != "sess-live" {
		t.Fatalf("empty query broke recency order: %+v", all)
	}

	// Pinyin initials match Chinese session title ("wjs" -> "文件树重绘").
	gotInitials := filterSessionSwitcherEntries(items, "wjs")
	if len(gotInitials) != 1 || gotInitials[0].SessionID != "sess-mid" {
		t.Fatalf("pinyin initials 'wjs' expected sess-mid, got %+v", gotInitials)
	}

	// Full pinyin match Chinese session title ("tubiao" -> "图标体系审计").
	gotFull := filterSessionSwitcherEntries(items, "tubiao")
	if len(gotFull) != 1 || gotFull[0].SessionID != "sess-live" {
		t.Fatalf("full pinyin 'tubiao' expected sess-live, got %+v", gotFull)
	}

	// Pinyin match on repo name ("sjxt" -> "设计系统").
	gotRepo := filterSessionSwitcherEntries(items, "sjxt")
	if len(gotRepo) != 1 || gotRepo[0].SessionID != "sess-live" {
		t.Fatalf("repo pinyin 'sjxt' expected sess-live, got %+v", gotRepo)
	}
}

func TestProjectsSessionSwitcherRendersAndActivatesOnClick(t *testing.T) {
	pg, sh, _ := newSeededProjectsHarness(t)
	t1, t2 := "首个会话", "拼音搜索验证"
	pg.ActiveRepoID = "repo-1"
	pg.Repos = []*RepoEntry{
		{
			ID:   "repo-1",
			Name: "alpha",
			Layout: workspace.Layout{
				Sessions: []workspace.SessionWorkspace{
					{ID: "sess-1", Runtime: "codex", Title: &t1},
					{ID: "sess-2", Runtime: "claude", Title: &t2},
				},
			},
		},
	}
	pg.Repos[0].Layout.Activate("sess-1")
	pg.SessionEvents["sess-1"] = []protocol.SessionEvent{{Seq: 1, Time: 1_000}}
	pg.SessionEvents["sess-2"] = []protocol.SessionEvent{{Seq: 1, Time: 5_000}}

	var selected string
	pg.OnSelectSession = func(sid string) { selected = sid }

	tester := myui.NewTester(func() {
		renderProjectsSessionSwitcher(sh.Env.Palette, sh, pg)
	}, 960, 640)
	defer tester.Close()

	pg.ToggleSessionSwitcher()
	tester.Frame()
	if !pg.ensureSessionSwitcher().Open.Peek() {
		t.Fatalf("expected switcher open after toggle")
	}
	pg.ensureSessionSwitcher().Query.Set("pyss")
	tester.Frame()
	if err := tester.Click("projects-session-switcher-item-sess-2"); err != nil {
		t.Fatalf("click matched pinyin session item: %v", err)
	}
	if pg.ensureSessionSwitcher().Open.Peek() {
		t.Fatalf("expected switcher to close after selecting session")
	}
	if selected != "sess-2" {
		t.Fatalf("expected OnSelectSession('sess-2'), got %q", selected)
	}
}

package board

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestBoardStartFitsAndFocuses(t *testing.T) {
	pg, sh, _ := newTestBoardHarness(t)
	pg.OnOpenProject = func(*state.App) {}
	sh.Bridge.ApplyBundle(protocol.SliceMaskBoard, protocol.SliceBundle{Seq: 2, Board: protocol.BoardSlice{Seq: 2}})
	tt, click := boardWorkflowScreen(t, sh)
	for _, lang := range []protocol.Locale{protocol.LocaleZh, protocol.LocaleEn} {
		sh.SetLocale(lang)
		for _, size := range []myui.Size{{Width: 1440, Height: 900}, {Width: 860, Height: 620}, {Width: 540, Height: 320}, {Width: 390, Height: 460}} {
			tt.Resize(size.Width, size.Height)
			tt.Frame()
			tt.Frame()
			frame, ok := tt.Find("board-start")
			content, found := tt.Find("board-start-content")
			if !ok || !found || frame.W <= 0 || frame.H <= 0 || frame.W < size.Width-130 || frame.X+frame.W > size.Width+1 || frame.Y+frame.H > size.Height+1 {
				t.Fatalf("board start must span the board body, %v %s frame=%v content=%v", size, lang, frame, content)
			}
			dx, dy := content.X+content.W/2-frame.X-frame.W/2, content.Y+content.H/2-frame.Y-frame.H/2
			if dx < -1 || dx > 1 || dy < -1 || dy > 1 {
				t.Fatalf("start not centered %v: %v vs %v", size, frame, content)
			}
			var last myui.Rect
			for _, label := range []string{locales.BoardOpenProject(), locales.BoardWriteFirstIssue()} {
				r, found := tt.Find(label)
				if !found || r.W <= 0 || r.H <= 0 || r.X < frame.X || r.X+r.W > frame.X+frame.W+1 || r.Y < frame.Y || r.Y+r.H > frame.Y+frame.H+1 || (last.Y+last.H > r.Y && last.X+last.W > r.X) {
					t.Fatalf("inaccessible %s, %v %s: frame=%v prev=%v button=%v", label, size, lang, frame, last, r)
				}
				last = r
			}
			if _, ok := tt.Find(locales.BoardNewIssue()); ok {
				t.Fatal("the toolbar duplicates the first issue action")
			}
			if _, ok := tt.Find("board-kanban"); ok {
				t.Fatal("empty lanes remain behind first-run actions")
			}
		}
	}
	click(locales.BoardWriteFirstIssue())
	if !tt.Focused(locales.BoardNewIssueTitle()) {
		t.Fatal("narrow screen lost title focus")
	}
	click(locales.CommonCancel())
	if _, ok := tt.Find(locales.BoardOpenProject()); !ok {
		t.Fatal("cancel should restore actions")
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatalf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestBoardStartRequiresConfirmedEmptyBoard(t *testing.T) {
	pg, sh, _ := newTestBoardHarness(t)
	tt, _ := boardWorkflowScreen(t, sh)
	check := func(why string, want bool) {
		t.Helper()
		tt.Frame()
		tt.Frame()
		if _, found := tt.Find("board-start"); found != want {
			t.Fatalf("%s: start visible=%v, want %v", why, found, want)
		}
	}
	seq := int64(1)
	apply := func(b protocol.BoardSlice) {
		seq++
		b.Seq = seq
		sh.Bridge.ApplyBundle(protocol.SliceMaskBoard, protocol.SliceBundle{Seq: seq, Board: b})
		sh.BumpSlice(protocol.SliceMaskBoard)
	}
	check("existing issues", false)
	pg.Filter.Set("nothing matches")
	check("filter with zero matches", false)
	if _, ok := tt.Find("board-filtered-empty"); !ok {
		t.Fatal("lost the filter reset action")
	}
	apply(protocol.BoardSlice{})
	check("query on empty workspace", false)
	pg.Filter.Set("")
	check("empty board", true)
	for _, status := range []bridge.ConnectionStatus{bridge.ConnBooting, bridge.ConnReconnecting, bridge.ConnFailed} {
		sh.Store.ConnStatus.Set(status)
		check("not connected", false)
	}
	sh.Store.ConnStatus.Set(bridge.ConnReady)
	check("reconnected", true)
	apply(protocol.BoardSlice{TotalIssues: 51})
	check("nonzero total outside this page", false)
	apply(protocol.BoardSlice{TotalByStatus: map[protocol.IssueStatus]int64{protocol.IssueStatusDone: 1}})
	check("hidden closed lane", false)
	apply(protocol.BoardSlice{BoardSummary: protocol.BoardSummary{LaneCounts: protocol.BoardLaneCounts{Backlog: 1}}})
	check("summary only", false)
	apply(protocol.BoardSlice{})
	check("all counts empty", true)
	iss := protocol.NewIssue("first", 1, "First issue", 123)
	iss.Status = protocol.IssueStatusTodo
	apply(protocol.BoardSlice{Issues: []protocol.Issue{iss}})
	check("first issue arrived", false)
	if _, ok := tt.Find(locales.BoardNewIssue()); !ok {
		t.Fatal("toolbar did not restore the new issue action")
	}
	if _, ok := tt.Find("#1 First issue"); !ok {
		t.Fatal("newly populated board did not render")
	}
}

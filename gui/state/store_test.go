package state_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	myi18n "github.com/egoist/mygo/i18n"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func TestClientStoreTracksSixSliceSignalsAndPairURL(t *testing.T) {
	srvURL, code, err := bridge.ParsePairURL("vibevalley://pair?url=http%3A%2F%2F127.0.0.1%3A7533&code=ab23cd")
	if err != nil {
		t.Fatalf("ParsePairURL failed: %v", err)
	}
	if srvURL != "http://127.0.0.1:7533" || code != "AB23CD" {
		t.Fatalf("unexpected ParsePairURL got (%q, %q)", srvURL, code)
	}

	var posted int
	st := state.NewStore(false, func(fn func()) {
		posted++
		fn()
	})
	defer st.Close()

	var bundle protocol.SliceBundle
	bundle.Board.Seq = 11
	bundle.Inbox.Seq = 7
	bundle.Inbox.Items = make([]protocol.InboxItem, 2)
	st.Bridge.ApplyBundle(protocol.SliceMaskBoard|protocol.SliceMaskInbox, bundle)

	if posted == 0 {
		t.Fatal("expected postUI callback on slice wake")
	}
	if got := st.Board.Peek().Seq; got != 11 {
		t.Fatalf("Board.Seq = %d, want 11", got)
	}
	if got := st.UnreadInboxCount(); got != 2 {
		t.Fatalf("UnreadInboxCount = %d, want 2", got)
	}
}

func TestAsyncStatusFiniteTransitions(t *testing.T) {
	var s state.AsyncStatus
	if !s.CanAutoFetch() || s.Busy() {
		t.Fatalf("expected initial AsyncIdle to allow auto-fetch")
	}
	if !s.BeginLoad() || s.CanAutoFetch() || !s.Busy() || s.Phase != state.AsyncLoading {
		t.Fatalf("expected BeginLoad to enter AsyncLoading, got %+v", s)
	}
	if s.BeginLoad() {
		t.Fatalf("duplicate BeginLoad while busy must return false")
	}
	s.Fail("connection refused")
	if s.Busy() || s.Phase != state.AsyncFailed || s.Err != "connection refused" {
		t.Fatalf("expected AsyncFailed with error, got %+v", s)
	}
	if !s.BeginLoad() {
		t.Fatalf("expected retry BeginLoad after failure to succeed")
	}
	s.Succeed("Synced")
	if !s.Loaded || s.Busy() || s.Phase != state.AsyncReady || s.Err != "" || s.Notice != "Synced" {
		t.Fatalf("expected AsyncReady with cleared Err, got %+v", s)
	}
	if !s.BeginLoad() || s.Phase != state.AsyncRefreshing {
		t.Fatalf("expected reload after Loaded to enter AsyncRefreshing, got %+v", s)
	}
	s.Fail("timeout")
	if s.Notice != "" || s.Err != "timeout" {
		t.Fatalf("expected Fail to clear stale Notice, got %+v", s)
	}
}

func TestStoreSliceSignalMatrixSyncSemantics(t *testing.T) {
	// Caller-owned Bridge: Store must NOT hijack OnWakeSlice callback.
	extBridge := bridge.NewBridge(nil)
	defer extBridge.Close()
	var externalWakes int
	extBridge.SetOnWakeSlice(func(protocol.SliceMask) { externalWakes++ })

	var seed protocol.SliceBundle
	seed.Board.Seq = 10
	seed.Sessions.Seq = 20
	seed.Collab.Seq = 30
	seed.Inbox.Seq = 40
	seed.Ops.Seq = 50
	seed.Farm.Seq = 60
	extBridge.ApplyBundle(protocol.SliceMaskEmpty, seed)
	if externalWakes != 1 {
		t.Fatalf("expected external wake before NewStoreWithBridge, got %d", externalWakes)
	}

	st := state.NewStoreWithBridge(extBridge, false, nil)
	snap := func() [6]int64 {
		return [6]int64{
			st.Board.Peek().Seq,
			st.Sessions.Peek().Seq,
			st.Collab.Peek().Seq,
			st.Inbox.Peek().Seq,
			st.Ops.Peek().Seq,
			st.Farm.Peek().Seq,
		}
	}
	if got := snap(); got != [6]int64{10, 20, 30, 40, 50, 60} {
		t.Fatalf("initial signal snapshot = %v, want [10 20 30 40 50 60]", got)
	}

	// Verify caller-owned wake hook remains intact after NewStoreWithBridge.
	extBridge.ApplyBundle(protocol.SliceMaskBoard, seed)
	if externalWakes != 2 {
		t.Fatalf("NewStoreWithBridge overwrote caller-owned Bridge wake hook: externalWakes=%d", externalWakes)
	}

	// 1. Each of the 6 single masks syncs ONLY its slice to server Seq (strict isolation even when all 6 changed in Bridge).
	next := seed
	next.Board.Seq = 11
	next.Sessions.Seq = 21
	next.Collab.Seq = 31
	next.Inbox.Seq = 41
	next.Ops.Seq = 51
	next.Farm.Seq = 61
	extBridge.ApplyBundle(protocol.SliceMaskEmpty, next)

	singleMasks := []struct {
		mask protocol.SliceMask
		idx  int
		want int64
	}{
		{protocol.SliceMaskBoard, 0, 11},
		{protocol.SliceMaskSessions, 1, 21},
		{protocol.SliceMaskCollab, 2, 31},
		{protocol.SliceMaskInbox, 3, 41},
		{protocol.SliceMaskOps, 4, 51},
		{protocol.SliceMaskFarm, 5, 61},
	}
	want := [6]int64{10, 20, 30, 40, 50, 60}
	for _, sm := range singleMasks {
		st.SyncSignalsFromBridge(sm.mask)
		want[sm.idx] = sm.want
		if got := snap(); got != want {
			t.Fatalf("SyncSignalsFromBridge(%v) = %v, want %v", sm.mask, got, want)
		}
	}

	// 2. Combined mask aligns targeted slices directly to exact server Seq (no synthetic +1 when unchanged or rolled back).
	next.Board.Seq = 25
	next.Ops.Seq = 50
	extBridge.ApplyBundle(protocol.SliceMaskBoard|protocol.SliceMaskOps, next)
	st.SyncSignalsFromBridge(protocol.SliceMaskBoard | protocol.SliceMaskOps)
	want[0] = 25
	want[4] = 50
	if got := snap(); got != want {
		t.Fatalf("SyncSignalsFromBridge(Board|Ops) = %v, want %v", got, want)
	}

	// 3. Reconnect / full reset with SliceMaskEmpty aligns ALL 6 slice signals and connection status.
	var reconnected protocol.SliceBundle
	reconnected.Board.Seq = 1
	reconnected.Sessions.Seq = 2
	reconnected.Collab.Seq = 3
	reconnected.Inbox.Seq = 4
	reconnected.Ops.Seq = 5
	reconnected.Farm.Seq = 6
	extBridge.ApplyBundle(protocol.SliceMaskEmpty, reconnected)
	st.SyncSignalsFromBridge(protocol.SliceMaskEmpty)
	if got := snap(); got != [6]int64{1, 2, 3, 4, 5, 6} {
		t.Fatalf("SyncSignalsFromBridge(Empty reconnect) = %v, want [1 2 3 4 5 6]", got)
	}
}

func TestAsyncJobGenerationGuardRejectsStaleAndCancelledRuns(t *testing.T) {
	var job state.AsyncJob
	if job.Running() {
		t.Fatalf("expected zero AsyncJob idle, got %+v", job)
	}
	gen1 := job.Begin("gif")
	if !job.Running() || job.Kind != "gif" || gen1 != 1 {
		t.Fatalf("expected gen 1 running gif, got %+v", job)
	}
	if !job.Advance(gen1, 1.5) || job.Progress != 1 {
		t.Fatalf("expected clamped progress=1, got %+v", job)
	}
	gen2 := job.Begin("mp4")
	if gen2 != 2 || job.Kind != "mp4" || job.Progress != 0 {
		t.Fatalf("expected gen 2 mp4 reset progress, got %+v", job)
	}
	if job.Advance(gen1, 0.5) || job.Succeed(gen1, "stale", 10, "stale") || job.Fail(gen1, "stale") {
		t.Fatalf("expected stale gen1 callbacks rejected, got %+v", job)
	}
	if !job.Succeed(gen2, "abc123", 4096, "exported mp4") {
		t.Fatalf("expected active gen2 Succeed, got %+v", job)
	}
	if job.Running() || job.Phase != state.AsyncReady || job.Digest != "abc123" || job.Bytes != 4096 {
		t.Fatalf("unexpected settled job: %+v", job)
	}
	gen3 := job.Begin("png")
	job.Cancel()
	if job.Running() || job.Phase != state.AsyncIdle || job.Succeed(gen3, "late", 12, "late") {
		t.Fatalf("expected cancelled gen3 rejected and idle, got %+v", job)
	}
}

func TestStoreReconcileWakesOnlyChangedForStoreRow(t *testing.T) {
	st := state.NewStore(false, nil)
	defer st.Close()

	if st.Router == nil || st.Router.Path() != "/" {
		t.Fatalf("expected Router initialized to '/', got %v", st.Router)
	}

	var seed protocol.SliceBundle
	seed.Board.Seq = 1
	seed.Board.Issues = []protocol.Issue{
		{Id: "iss-1", Title: "Alpha", Status: protocol.IssueStatusTodo},
		{Id: "iss-2", Title: "Beta", Status: protocol.IssueStatusTodo},
		{Id: "iss-3", Title: "Gamma", Status: protocol.IssueStatusTodo},
	}
	st.Bridge.ApplyBundle(protocol.SliceMaskBoard, seed)

	rowMounts := map[protocol.IssueId]int{}
	selectWakes := map[protocol.IssueId]int{}
	fieldWakes := map[protocol.IssueId]int{}
	tt := myui.NewTester(func() {
		issues := st.Board.Field(func(b *protocol.BoardSlice) *[]protocol.Issue { return &b.Issues })
		myui.Column().Children(func() {
			myui.ForStore(issues, func(i protocol.Issue) protocol.IssueId { return i.Id }, func(row *myui.Store[protocol.Issue]) {
				id := row.Peek().Id
				rowMounts[id]++
				titleMemo := row.Select(func(i *protocol.Issue) string { return i.Title })
				titleField := row.Field(func(i *protocol.Issue) *string { return &i.Title })
				myui.Effect(func() {
					_ = titleMemo.Get()
					selectWakes[id]++
				})
				myui.Effect(func() {
					_ = titleField.Get()
					fieldWakes[id]++
				})
				myui.Text(titleMemo)
			})
		})
	}, 600, 400)
	defer tt.Close()
	tt.Frame()

	for _, id := range []protocol.IssueId{"iss-1", "iss-2", "iss-3"} {
		if rowMounts[id] != 1 || selectWakes[id] != 1 || fieldWakes[id] != 1 {
			t.Fatalf("initial counts for %s: mounts=%d select=%d field=%d, want all 1",
				id, rowMounts[id], selectWakes[id], fieldWakes[id])
		}
	}

	// Update ONLY iss-2's title; iss-1 and iss-3 must NOT remount or wake their downstream bindings.
	var next protocol.SliceBundle
	next.Board.Seq = 2
	next.Board.Issues = []protocol.Issue{
		{Id: "iss-1", Title: "Alpha", Status: protocol.IssueStatusTodo},
		{Id: "iss-2", Title: "Beta Updated", Status: protocol.IssueStatusTodo},
		{Id: "iss-3", Title: "Gamma", Status: protocol.IssueStatusTodo},
	}
	st.Bridge.ApplyBundle(protocol.SliceMaskBoard, next)
	tt.Frame()

	for _, id := range []protocol.IssueId{"iss-1", "iss-2", "iss-3"} {
		if rowMounts[id] != 1 {
			t.Fatalf("row %s remounted: mounts=%d", id, rowMounts[id])
		}
	}
	if selectWakes["iss-1"] != 1 || selectWakes["iss-3"] != 1 || fieldWakes["iss-1"] != 1 || fieldWakes["iss-3"] != 1 {
		t.Fatalf("unchanged rows woke on Reconcile: select=%v field=%v", selectWakes, fieldWakes)
	}
	if selectWakes["iss-2"] != 2 || fieldWakes["iss-2"] != 2 {
		t.Fatalf("changed row iss-2 wakes: select=%d field=%d, want 2", selectWakes["iss-2"], fieldWakes["iss-2"])
	}
	if !tt.HasText("Beta Updated") {
		t.Fatal("expected updated row text to render")
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("expected empty Untracked(), got %v", u)
	}
	if s := tt.StaticEffects(); len(s) != 0 {
		t.Fatalf("expected empty StaticEffects(), got %v", s)
	}
}

func TestStoreStampsWakesNewAsyncOnOpsUpdate(t *testing.T) {
	st := state.NewStore(false, nil)
	defer st.Close()

	var fetchCalls atomic.Int32
	fetched := make(chan int64, 4)

	tt := myui.NewTester(func() {
		settingsStamp := st.Stamps.Select(func(d *protocol.DomainStamps) int64 { return d.Settings })
		data := myui.NewAsync(settingsStamp.Get, func(_ context.Context, stamp int64) (string, error) {
			fetchCalls.Add(1)
			fetched <- stamp
			return fmt.Sprintf("settings-v%d", stamp), nil
		})
		myui.Loading(func() { myui.Text("loading") }, func() {
			myui.Text(data)
		})
	}, 600, 400)
	defer tt.Close()
	tt.Frame()

	waitStamp := func(want int64) {
		t.Helper()
		select {
		case got := <-fetched:
			if got != want {
				t.Fatalf("fetched stamp = %d, want %d", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for async fetch stamp=%d", want)
		}
		deadline := time.Now().Add(2 * time.Second)
		wantText := fmt.Sprintf("settings-v%d", want)
		for time.Now().Before(deadline) {
			tt.Frame()
			if tt.HasText(wantText) {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %q to render", wantText)
	}

	// Initial load at stamp 0.
	waitStamp(0)

	// Unrelated stamp (Agents) must NOT re-trigger settings Async.
	var opsAgents protocol.SliceBundle
	opsAgents.Ops.Seq = 2
	opsAgents.Ops.Stamps = protocol.DomainStamps{Agents: 1}
	st.Bridge.ApplyBundle(protocol.SliceMaskOps, opsAgents)
	tt.Frame()
	if got := fetchCalls.Load(); got != 1 {
		t.Fatalf("unrelated Agents stamp woke Settings Async: fetchCalls=%d", got)
	}

	// Increment Settings stamp -> wakes NewAsync and renders settings-v1.
	var opsSettings protocol.SliceBundle
	opsSettings.Ops.Seq = 3
	opsSettings.Ops.Stamps = protocol.DomainStamps{Agents: 1, Settings: 1}
	st.Bridge.ApplyBundle(protocol.SliceMaskOps, opsSettings)
	tt.Frame()
	waitStamp(1)

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("expected empty Untracked(), got %v", u)
	}
	if s := tt.StaticEffects(); len(s) != 0 {
		t.Fatalf("expected empty StaticEffects(), got %v", s)
	}
}

func TestAppTrackSlicesIsolatesChromeRevAndCoarseRev(t *testing.T) {
	b := bridge.NewBridge(nil)
	defer b.Close()
	app := state.NewApp(b, false)
	defer app.Close()

	var boardRenders atomic.Int32
	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			app.TrackSlices(protocol.SliceMaskBoard)
			boardRenders.Add(1)
			myui.Text(fmt.Sprintf("board-%d", app.Store.Board.Peek().Seq))
		})
	}, 400, 300)
	defer tt.Close()
	tt.Frame()

	if got := boardRenders.Load(); got != 1 {
		t.Fatalf("expected 1 initial render, got %d", got)
	}

	// ChromeRev, coarse Store.Rev (Bump), and unrelated Farm slice must NOT wake TrackSlices(Board).
	app.BumpChrome()
	app.Bump()
	app.Bridge.ApplyBundle(protocol.SliceMaskFarm, protocol.SliceBundle{
		Farm: protocol.FarmFrame{Seq: 1},
	})
	app.BumpSlice(protocol.SliceMaskFarm)
	tt.Frame()
	if got := boardRenders.Load(); got != 1 {
		t.Fatalf("TrackSlices(Board) woke on ChromeRev/Rev/Farm: renders=%d, want 1", got)
	}

	// Advancing Board slice MUST wake TrackSlices(Board).
	app.Bridge.ApplyBundle(protocol.SliceMaskBoard, protocol.SliceBundle{
		Board: protocol.BoardSlice{Seq: 1},
	})
	app.BumpSlice(protocol.SliceMaskBoard)
	tt.Frame()
	if got := boardRenders.Load(); got != 2 {
		t.Fatalf("TrackSlices(Board) did not wake on Board slice advance: renders=%d, want 2", got)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("expected empty Untracked(), got %v", u)
	}
}

func TestAppHostCommandsAndReactiveArchivedInbox(t *testing.T) {
	app := state.NewApp(nil, false)
	defer app.Close()

	var (
		gotURL       string
		gotShare     state.ShareCardRequest
		gotLBPath    string
		gotLBTitle   string
		gotImgAlt    string
		openedFolder bool
	)
	if app.CanOpenImageLightbox() {
		t.Fatal("expected CanOpenImageLightbox() == false before wiring")
	}
	app.Port.OpenMarkdownLink = func(u string) { gotURL = u }
	app.Port.OpenShareCard = func(req state.ShareCardRequest) { gotShare = req }
	app.Port.OpenImageLightbox = func(p, title string) { gotLBPath, gotLBTitle = p, title }
	app.Port.OpenImageShare = func(_ []byte, alt, _, _ string) { gotImgAlt = alt }
	app.Port.OpenLocalProject = func() { openedFolder = true }

	if !app.CanOpenImageLightbox() {
		t.Fatal("expected CanOpenImageLightbox() == true after wiring")
	}
	app.OpenMarkdownLink("https://vibevalley.dev")
	app.OpenShareCard(state.ShareCardRequest{Text: "hello", SourceLabel: "Notes", AuthorLabel: "Alice"})
	app.OpenImageLightbox("/tmp/a.png", "Preview")
	app.OpenImageShare([]byte{1, 2}, "shot.png", "Channels", "codex")
	app.OpenLocalProject()

	if gotURL != "https://vibevalley.dev" || gotShare.Text != "hello" || gotShare.SourceLabel != "Notes" ||
		gotLBPath != "/tmp/a.png" || gotLBTitle != "Preview" || gotImgAlt != "shot.png" || !openedFolder {
		t.Fatalf("HostPort commands mismatch: url=%q share=%+v lb=(%q,%q) img=%q folder=%v",
			gotURL, gotShare, gotLBPath, gotLBTitle, gotImgAlt, openedFolder)
	}

	var renders atomic.Int32
	tt := myui.NewTester(func() {
		myui.Dynamic(func() {
			archived := app.ArchivedInbox.Get()
			renders.Add(1)
			myui.Text(fmt.Sprintf("archived=%d", len(archived)))
		})
	}, 320, 200)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("archived=0") || renders.Load() != 1 {
		t.Fatalf("initial archived render failed: texts=%v renders=%d", tt.Texts(), renders.Load())
	}

	app.ArchiveInboxItem("inb-1")
	tt.Frame()
	if !app.IsInboxArchived("inb-1") || !tt.HasText("archived=1") || renders.Load() != 2 {
		t.Fatalf("ArchiveInboxItem failed: archived=%v texts=%v renders=%d", app.IsInboxArchived("inb-1"), tt.Texts(), renders.Load())
	}

	snap := app.ArchivedInboxSnapshot()
	snap["mutated"] = true
	if app.IsInboxArchived("mutated") {
		t.Fatal("ArchivedInboxSnapshot must return a detached copy")
	}

	app.ArchiveInboxItems("inb-2", "inb-3")
	tt.Frame()
	if !tt.HasText("archived=3") {
		t.Fatalf("ArchiveInboxItems failed: texts=%v", tt.Texts())
	}

	app.UnarchiveInboxItems("inb-1", "inb-3")
	tt.Frame()
	if app.IsInboxArchived("inb-1") || !app.IsInboxArchived("inb-2") || !tt.HasText("archived=1") {
		t.Fatalf("UnarchiveInboxItems failed: texts=%v", tt.Texts())
	}

	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 || len(tt.OwnedWrites()) != 0 {
		t.Fatalf("hygiene violations: untracked=%v static=%v owned=%v", tt.Untracked(), tt.StaticEffects(), tt.OwnedWrites())
	}
}

func TestAppUnifiedThemeLocaleAndCallOp(t *testing.T) {
	app := state.NewApp(nil, false)
	defer app.Close()

	// Single locale bridge updates Store.Locale, App.Locale, and myi18n together.
	app.SetLocale(protocol.LocaleEn)
	if app.Store.Locale.Peek() != protocol.LocaleEn || app.LocaleCode() != "en" || myi18n.Locale() != "en" {
		t.Fatalf("SetLocale(en) drifted: store=%q app=%q i18n=%q", app.Store.Locale.Peek(), app.LocaleCode(), myi18n.Locale())
	}
	if !app.SyncExternalLocale("zh-Hans") {
		t.Fatal("expected SyncExternalLocale(zh-Hans) to report changed")
	}
	if app.Store.Locale.Peek() != protocol.LocaleZh || app.LocaleCode() != "zh" || myi18n.Locale() != "zh-Hans" {
		t.Fatalf("SyncExternalLocale(zh-Hans) drifted: store=%q app=%q i18n=%q", app.Store.Locale.Peek(), app.LocaleCode(), myi18n.Locale())
	}

	// Theme unification: system theme resolves via Port.ResolveSystemDark into Store.Dark & Env.Palette.Dark.
	app.Port.ResolveSystemDark = func() bool { return true }
	app.SetTheme("system")
	if app.ThemeChoice != "system" || !app.IsDark() || !app.Store.Dark.Peek() || !app.Env.Palette.Dark {
		t.Fatalf("SetTheme(system) failed: choice=%q isDark=%v storeDark=%v envDark=%v",
			app.ThemeChoice, app.IsDark(), app.Store.Dark.Peek(), app.Env.Palette.Dark)
	}

	// CallOp / CallOpVoid run synchronously in headless mode (!IsLiveUI()).
	if app.IsLiveUI() {
		t.Fatal("expected IsLiveUI() == false in headless test")
	}
	stub := &rpcStubTransport{}
	if err := app.Bridge.AttachEmbedded(stub); err != nil {
		t.Fatal(err)
	}
	var gotResp protocol.RemoteWhoami
	var gotErr error
	called := false
	app.CallOp(nil, "whoami", time.Second, protocol.OpRemoteWhoami, protocol.NoInput{}, func(resp protocol.RemoteWhoami, err error) {
		called = true
		gotResp = resp
		gotErr = err
	})
	if !called || gotErr != nil || gotResp.ServerName != "test-host" {
		t.Fatalf("CallOp headless result: called=%v err=%v resp=%+v", called, gotErr, gotResp)
	}
	voidCalled := false
	app.CallOpVoid(nil, "void-op", time.Second, protocol.OpSessionStop, protocol.SessionStopInput{Id: "sess-1"}, func(err error) {
		voidCalled = true
		if err != nil {
			t.Errorf("CallOpVoid unexpected err: %v", err)
		}
	})
	if !voidCalled {
		t.Fatal("expected CallOpVoid callback in headless mode")
	}
}

type rpcStubTransport struct{}

func (rpcStubTransport) SnapshotBundle() protocol.SliceBundle { return protocol.SliceBundle{} }
func (rpcStubTransport) SubscribeSlices(func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}
func (rpcStubTransport) Call(_ context.Context, op string, _ json.RawMessage) (bridge.CallReply, error) {
	if op == protocol.OpRemoteWhoami.Op() {
		raw, _ := json.Marshal(protocol.RemoteWhoami{ServerName: "test-host"})
		return bridge.CallReply{Payload: raw}, nil
	}
	return bridge.CallReply{Payload: json.RawMessage(`{}`)}, nil
}

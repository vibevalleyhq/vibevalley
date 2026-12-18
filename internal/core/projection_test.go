package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/game"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func testFarmHooks() *FarmHooks {
	return &FarmHooks{
		OnSessionPhase: func(state *protocol.SpaceState, f *protocol.FactSessionPhaseChanged, wasWorking bool) {
			if state.Plays == nil {
				m := map[string]protocol.SessionPlay{}
				state.Plays = &m
			}
			before := game.PlayOf(state.Plays, f.Id)
			play := before
			if f.Phase.Tag == protocol.PhaseKindWorking && f.Phase.Working != nil {
				if wasWorking {
					play = game.PlayedDoing(before, f.At, f.Phase.Working.Doing.Action, f.Phase.Working.Doing.Label)
				} else {
					play = game.PlayedRun(before, f.At)
				}
			}
			(*state.Plays)[f.Id] = play
		},
		OnSessionUpsert: func(state *protocol.SpaceState, f *protocol.FactSessionChanged, existed bool) {
			var play protocol.SessionPlay
			if existed {
				play = game.PlayOf(state.Plays, f.Session.Id)
			} else {
				others := make([]*protocol.Session, len(state.Sessions))
				for i := range state.Sessions {
					others[i] = &state.Sessions[i]
				}
				station := game.FreeStation(state.Plays, others, FarmOf(f.Session), nil)
				play = game.EmptyPlay()
				play.Station = station
			}
			if state.Plays == nil {
				m := map[string]protocol.SessionPlay{}
				state.Plays = &m
			}
			(*state.Plays)[f.Session.Id] = play
		},
		OnStation: game.Stationed,
		EffectsOf: game.GameEffectsOf,
	}
}

func testProjectFarm(input *FarmInput, live *LiveSnapshot, seq int64) protocol.FarmFrame {
	var liveSessions map[protocol.SessionId]LiveSessionOverlay
	var plays *map[string]protocol.SessionPlay
	var effects []protocol.GameEffect
	if live != nil {
		liveSessions = live.Sessions
		if live.Plays != nil {
			p := live.Plays
			plays = &p
		}
		effects = make([]protocol.GameEffect, len(live.Effects))
		copy(effects, live.Effects)
	} else {
		effects = []protocol.GameEffect{}
	}
	sessions := OverlaySessions(input.Sessions, liveSessions)
	issues := DeriveIssues(input.Issues, sessions)
	view := game.FarmViewOf(issues, sessions, plays, input.Commits, input.Progress)
	var progCp *protocol.Progress
	if input.Progress != nil {
		cp := CloneProgress(*input.Progress)
		progCp = &cp
	}
	return protocol.FarmFrame{
		Seq:      seq,
		View:     view,
		Progress: progCp,
		Effects:  effects,
	}
}

func testFarmFrameOf(state *protocol.SpaceState, effects []protocol.GameEffect, seq int64) protocol.FarmFrame {
	var progress *protocol.Progress
	if state.Progress != nil {
		cp := CloneProgress(*state.Progress)
		progress = &cp
	}
	eff := make([]protocol.GameEffect, len(effects))
	copy(eff, effects)
	return protocol.FarmFrame{
		Seq:      seq,
		View:     game.ViewOfState(state),
		Progress: progress,
		Effects:  eff,
	}
}

func testSliceBundleOf(state *protocol.SpaceState, effects []protocol.GameEffect, seq int64) protocol.SliceBundle {
	return protocol.SliceBundle{
		Seq:      seq,
		Board:    BoardSliceOf(state, seq),
		Sessions: SessionsSliceOf(state, seq),
		Collab:   CollabSliceOf(state, seq),
		Inbox:    InboxSliceOf(state, seq),
		Ops:      OpsSliceOf(state, seq),
		Farm:     testFarmFrameOf(state, effects, seq),
	}
}

func testEmptySliceBundle(seq int64) protocol.SliceBundle {
	live := &LiveSnapshot{}
	inboxIn := DefaultInboxInput()
	return protocol.SliceBundle{
		Seq:      seq,
		Board:    ProjectBoard(&BoardInput{}, live, seq),
		Sessions: ProjectSessions(&SessionInput{}, live, seq),
		Collab:   ProjectCollab(&CollabInput{}, seq),
		Inbox:    ProjectInbox(&inboxIn, live, seq),
		Ops:      ProjectOps(&OpsInput{}, seq),
		Farm:     testProjectFarm(&FarmInput{}, live, seq),
	}
}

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

func jsonDiff(path string, wantRaw, gotRaw []byte, out *[]string) {
	if len(wantRaw) == 0 {
		wantRaw = []byte("null")
	}
	if len(gotRaw) == 0 {
		gotRaw = []byte("null")
	}
	var wantObj, gotObj map[string]json.RawMessage
	if json.Unmarshal(wantRaw, &wantObj) == nil && json.Unmarshal(gotRaw, &gotObj) == nil && wantObj != nil && gotObj != nil {
		keys := make([]string, 0, len(wantObj)+len(gotObj))
		seen := make(map[string]bool, len(wantObj)+len(gotObj))
		for k := range wantObj {
			seen[k] = true
			keys = append(keys, k)
		}
		for k := range gotObj {
			if !seen[k] {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		for _, k := range keys {
			jsonDiff(path+"."+k, wantObj[k], gotObj[k], out)
		}
		return
	}
	var wantArr, gotArr []json.RawMessage
	if json.Unmarshal(wantRaw, &wantArr) == nil && json.Unmarshal(gotRaw, &gotArr) == nil && wantArr != nil && gotArr != nil && len(wantArr) == len(gotArr) {
		for i := range wantArr {
			jsonDiff(fmt.Sprintf("%s[%d]", path, i), wantArr[i], gotArr[i], out)
		}
		return
	}
	var wv, gv any
	wdec := json.NewDecoder(bytes.NewReader(wantRaw))
	wdec.UseNumber()
	_ = wdec.Decode(&wv)
	gdec := json.NewDecoder(bytes.NewReader(gotRaw))
	gdec.UseNumber()
	_ = gdec.Decode(&gv)
	wb, _ := json.Marshal(wv)
	gb, _ := json.Marshal(gv)
	if !bytes.Equal(wb, gb) {
		*out = append(*out, fmt.Sprintf("%s: want %s, got %s", path, string(wb), string(gb)))
	}
}

func jsonPointer(raw []byte, ptr string) ([]byte, bool) {
	if ptr == "" || ptr == "/" {
		return raw, true
	}
	parts := strings.Split(strings.TrimPrefix(ptr, "/"), "/")
	cur := raw
	for _, p := range parts {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(cur, &obj); err != nil || obj == nil {
			return nil, false
		}
		next, ok := obj[p]
		if !ok {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

type goldenFold struct {
	Fact    json.RawMessage `json:"fact"`
	Changed bool            `json:"changed"`
	Effects json.RawMessage `json:"effects"`
	State   json.RawMessage `json:"state"`
}

type goldenScenario struct {
	Folds []goldenFold    `json:"folds"`
	Frame json.RawMessage `json:"frame"`
}

type framePart struct {
	want     string
	got      string
	optional bool
}

var goldenFrameParts = []framePart{
	{"/seq", "/seq", false},
	{"/state/issues", "/board/issues", false},
	{"/state/commits", "/board/commits", true},
	{"/state/sessions", "/sessions/sessions", false},
	{"/state/machines", "/sessions/machines", false},
	{"/state/chat", "/collab/chat", true},
	{"/state/connectors", "/collab/connectors", false},
	{"/inbox", "/inbox/items", false},
	{"/state/call", "/inbox/call", false},
	{"/state/callReason", "/inbox/callReason", false},
	{"/state/crons", "/ops/crons", false},
	{"/state/media", "/ops/media", true},
	{"/state/progress", "/farm/progress", true},
	{"/effects", "/farm/effects", false},
}

func assertStateParity(t *testing.T, state *protocol.SpaceState, effects []protocol.GameEffect, seq int64) {
	t.Helper()
	plays := map[protocol.SessionId]protocol.SessionPlay{}
	if state.Plays != nil {
		for k, v := range *state.Plays {
			plays[k] = game.CloneSessionPlay(v)
		}
	}
	live := &LiveSnapshot{
		Sessions: map[protocol.SessionId]LiveSessionOverlay{},
		Plays:    plays,
		Effects:  append([]protocol.GameEffect{}, effects...),
	}
	var channels []protocol.Channel
	var mentions []protocol.UserMention
	if state.Chat != nil {
		channels = state.Chat.Channels
		mentions = state.Chat.UserMentions
	}
	boardIn := &BoardInput{
		Issues:   state.Issues,
		Sessions: state.Sessions,
		Channels: channels,
		Commits:  state.Commits,
	}
	sessionIn := &SessionInput{
		Sessions: state.Sessions,
		Issues:   state.Issues,
		Machines: state.Machines,
	}
	collabIn := &CollabInput{
		Chat:       state.Chat,
		Connectors: state.Connectors,
	}
	inboxIn := &InboxInput{
		Issues:            state.Issues,
		Sessions:          state.Sessions,
		Crons:             state.Crons,
		UserMentions:      mentions,
		RuntimeInboxItems: state.RuntimeInboxItems,
		Call:              state.Call,
		CallReason:        state.CallReason,
	}
	opsIn := &OpsInput{
		Crons: state.Crons,
		Media: state.Media,
	}
	farmIn := &FarmInput{
		Issues:   state.Issues,
		Sessions: state.Sessions,
		Progress: state.Progress,
		Commits:  state.Commits,
	}

	checks := []struct {
		name string
		got  any
		want any
	}{
		{"board", ProjectBoard(boardIn, live, seq), BoardSliceOf(state, seq)},
		{"sessions", ProjectSessions(sessionIn, live, seq), SessionsSliceOf(state, seq)},
		{"collab", ProjectCollab(collabIn, seq), CollabSliceOf(state, seq)},
		{"inbox", ProjectInbox(inboxIn, live, seq), InboxSliceOf(state, seq)},
		{"ops", ProjectOps(opsIn, seq), OpsSliceOf(state, seq)},
		{"farm", testProjectFarm(farmIn, live, seq), testFarmFrameOf(state, effects, seq)},
	}
	for _, c := range checks {
		wantJSON := projCanonicalJSON(t, mustMarshalJSON(t, c.want))
		gotJSON := projCanonicalJSON(t, mustMarshalJSON(t, c.got))
		if wantJSON != gotJSON {
			var diffs []string
			jsonDiff(c.name, []byte(wantJSON), []byte(gotJSON), &diffs)
			t.Fatalf("parity mismatch in %s (seq=%d):\n%s", c.name, seq, strings.Join(diffs, "\n"))
		}
	}
}

func runProjectionGolden(t *testing.T, name string) {
	t.Helper()
	SetLocale("zh")
	game.SetLocale("zh")
	path := filepath.Join("..", "..", "tests", "compat", "fixtures", "protocol", "projection", name+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read projection golden %s: %v", path, err)
	}
	var golden goldenScenario
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("unmarshal golden %s: %v", name, err)
	}

	state := EmptySpaceState()
	var seq int64
	var allEffects []protocol.GameEffect
	var problems []string

	assertStateParity(t, &state, nil, seq)

	for i, fold := range golden.Folds {
		var fact protocol.Fact
		if err := json.Unmarshal(fold.Fact, &fact); err != nil {
			t.Fatalf("%s fold %d: unmarshal fact: %v", name, i, err)
		}
		before := cloneSpaceState(&state)
		dirty := ReduceWith(&state, &fact, testFarmHooks())
		changed := !dirty.IsEmpty()
		var effects []protocol.GameEffect
		if changed {
			effects = game.GameEffectsOf(&before, &fact)
		}
		if effects == nil {
			effects = []protocol.GameEffect{}
		}
		if changed != fold.Changed {
			problems = append(problems, fmt.Sprintf("fact %d (%s) changed: want %v, got %v", i, fact.Type, fold.Changed, changed))
		}
		jsonDiff(fmt.Sprintf("fact %d (%s) effects", i, fact.Type), fold.Effects, mustMarshalJSON(t, effects), &problems)
		jsonDiff(fmt.Sprintf("fact %d (%s) state", i, fact.Type), fold.State, mustMarshalJSON(t, state), &problems)
		if changed {
			seq++
			allEffects = append(allEffects, effects...)
			assertStateParity(t, &state, allEffects, seq)
		}
	}

	bundle := testSliceBundleOf(&state, allEffects, seq)
	bundleRaw := mustMarshalJSON(t, bundle)

	for _, part := range goldenFrameParts {
		wantVal, _ := jsonPointer(golden.Frame, part.want)
		gotVal, gotOK := jsonPointer(bundleRaw, part.got)
		if part.optional && (!gotOK || string(bytes.TrimSpace(gotVal)) == "null") {
			gotVal = nil
		}
		jsonDiff(part.want, wantVal, gotVal, &problems)
	}

	// Compare frame.view (farm.view + achievements standings).
	wantView, _ := jsonPointer(golden.Frame, "/view")
	gotFarmView, _ := jsonPointer(bundleRaw, "/farm/view")
	var viewMap map[string]json.RawMessage
	if err := json.Unmarshal(gotFarmView, &viewMap); err != nil {
		t.Fatalf("%s: unmarshal farm view: %v", name, err)
	}
	viewMap["achievements"] = mustMarshalJSON(t, game.StandingsOf(state.Progress))
	gotView := mustMarshalJSON(t, viewMap)
	jsonDiff("view", wantView, gotView, &problems)

	if len(problems) > 0 {
		maxShow := min(len(problems), 30)
		t.Fatalf("%s: %d differences:\n%s", name, len(problems), strings.Join(problems[:maxShow], "\n"))
	}
}

func TestProjectionGoldenBoard(t *testing.T) {
	runProjectionGolden(t, "board")
}

func TestProjectionGoldenSessionsAndFarm(t *testing.T) {
	runProjectionGolden(t, "sessions_and_farm")
}

func TestProjectionGoldenChatCronsAndRest(t *testing.T) {
	runProjectionGolden(t, "chat_crons_and_rest")
}

func TestProjectionGoldenFamilies(t *testing.T) {
	runProjectionGolden(t, "families")
}

func TestProjectionGoldenReviewedAndAnswers(t *testing.T) {
	runProjectionGolden(t, "reviewed_and_answers")
}

func TestCoreEmptyStateAndSliceMask(t *testing.T) {
	SetLocale("zh")
	game.SetLocale("zh")
	dc := NewCoreWithFarm(EmptySpaceState(), testFarmHooks())
	bundle := testSliceBundleOf(dc.State(), nil, dc.Seq())
	if bundle.Board.BoardSummary.LaneCounts != (protocol.BoardLaneCounts{}) {
		t.Fatalf("expected zeroed lane counts, got %+v", bundle.Board.BoardSummary.LaneCounts)
	}
	if bundle.Board.BoardSummary.RunningSlots != 0 || bundle.Board.BoardSummary.MaxRunning != int64(protocol.MaxRunning) {
		t.Fatalf("unexpected running slots: %+v", bundle.Board.BoardSummary)
	}
	if len(bundle.Board.BoardSummary.ByIssue) != 0 {
		t.Fatalf("expected empty byIssue")
	}
	if bundle.Ops.MediaSummary.ActiveCount != 0 || len(bundle.Ops.MediaSummary.ActiveIds) != 0 {
		t.Fatalf("expected empty mediaSummary")
	}
	if bundle.Collab.ChannelSummary.UnreadTotal != 0 || len(bundle.Collab.ChannelSummary.UnreadUnder) != 0 {
		t.Fatalf("expected empty channelSummary")
	}

	// Empty inputs match EmptySpaceState.
	empty := EmptySpaceState()
	assertStateParity(t, &empty, nil, 0)
	eb := testEmptySliceBundle(0)
	if projCanonicalJSON(t, mustMarshalJSON(t, eb)) != projCanonicalJSON(t, mustMarshalJSON(t, bundle)) {
		t.Fatalf("EmptySliceBundle mismatch with DefaultCore().SliceBundle")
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
	if !reflect.DeepEqual(SliceMaskKinds(mask), protocol.AllSliceKinds) {
		t.Fatalf("SliceMaskKinds mismatch: %v", SliceMaskKinds(mask))
	}
}

func TestCoreReduceDirtyMasksAndFacts(t *testing.T) {
	SetLocale("zh")
	game.SetLocale("zh")
	c := NewCoreWithFarm(EmptySpaceState(), testFarmHooks())

	// CallChanged -> INBOX
	a := c.Apply([]protocol.Fact{{
		Type:        protocol.FactTypeCallChanged,
		CallChanged: &protocol.FactCallChanged{At: 1, State: protocol.CallStateLive, Reason: "on"},
	}})
	if a.Dirty != protocol.SliceMaskInbox {
		t.Fatalf("CallChanged dirty: got %d, want %d", a.Dirty, protocol.SliceMaskInbox)
	}
	// No-op CallChanged -> Empty
	if d := c.Apply([]protocol.Fact{{
		Type:        protocol.FactTypeCallChanged,
		CallChanged: &protocol.FactCallChanged{At: 2, State: protocol.CallStateLive, Reason: "on"},
	}}).Dirty; d != protocol.SliceMaskEmpty {
		t.Fatalf("no-op CallChanged dirty: got %d", d)
	}

	// IssueChanged -> BOARD | INBOX | FARM
	iss := protocol.NewIssue("i1", 1, "Task", 4)
	if d := c.Apply([]protocol.Fact{{
		Type:         protocol.FactTypeIssueChanged,
		IssueChanged: &protocol.FactIssueChanged{At: 4, Issue: iss},
	}}).Dirty; d != protocol.SliceMaskBoard|protocol.SliceMaskInbox|protocol.SliceMaskFarm {
		t.Fatalf("IssueChanged dirty: got %d", d)
	}

	// SessionChanged -> BOARD | SESSIONS | INBOX | FARM
	repo := "demo"
	s := protocol.NewSession("w1", protocol.SessionControllerIssueBoard, "Helper", "claude",
		protocol.ExecutionPolicyDirectCwd(&repo, protocol.SessionPermissionModeBypass), 5)
	s.Phase = protocol.NewPhaseWorking(5, protocol.SessionActionThinking, "")
	if d := c.Apply([]protocol.Fact{{
		Type:           protocol.FactTypeSessionChanged,
		SessionChanged: &protocol.FactSessionChanged{At: 5, Session: s},
	}}).Dirty; d != protocol.SliceMaskBoard|protocol.SliceMaskSessions|protocol.SliceMaskInbox|protocol.SliceMaskFarm {
		t.Fatalf("SessionChanged dirty: got %d", d)
	}

	// SessionPhaseChanged (doing only) -> SESSIONS | INBOX | FARM (no BOARD)
	if d := c.Apply([]protocol.Fact{{
		Type: protocol.FactTypeSessionPhaseChanged,
		SessionPhaseChanged: &protocol.FactSessionPhaseChanged{
			At: 6, Id: "w1", Phase: protocol.NewPhaseWorking(5, protocol.SessionActionReadFile, "lib.rs"),
		},
	}}).Dirty; d != protocol.SliceMaskSessions|protocol.SliceMaskInbox|protocol.SliceMaskFarm {
		t.Fatalf("doing-only SessionPhaseChanged dirty: got %d", d)
	}

	// SessionPhaseChanged (phase kind changed) -> BOARD | SESSIONS | INBOX | FARM
	if d := c.Apply([]protocol.Fact{{
		Type: protocol.FactTypeSessionPhaseChanged,
		SessionPhaseChanged: &protocol.FactSessionPhaseChanged{
			At: 7, Id: "w1", Phase: protocol.NewPhaseDone(),
		},
	}}).Dirty; d != protocol.SliceMaskBoard|protocol.SliceMaskSessions|protocol.SliceMaskInbox|protocol.SliceMaskFarm {
		t.Fatalf("kind-change SessionPhaseChanged dirty: got %d", d)
	}

	// RuntimeInboxChanged deduplicates no-ops and folds into inbox.
	seqBefore := c.Seq()
	if d := c.Apply([]protocol.Fact{{
		Type:                protocol.FactTypeRuntimeInboxChanged,
		RuntimeInboxChanged: &protocol.FactRuntimeInboxChanged{At: 8, Items: []protocol.InboxItem{}},
	}}).Dirty; d != protocol.SliceMaskEmpty || c.Seq() != seqBefore {
		t.Fatalf("empty RuntimeInboxChanged should be no-op")
	}
	w1 := "w1"
	rtItem := protocol.InboxItem{
		Id:   "durable:budget_reached:t1:300:0",
		Kind: protocol.InboxKindBudgetReached,
		From: protocol.InboxFrom{Kind: protocol.InboxFromKindRuntime},
		Who:  "Runtime",
		Text: "Budget limit reached",
		At:   300,
		Target: protocol.InboxTarget{
			Kind:    protocol.InboxTargetKindRuntime,
			Runtime: &protocol.InboxTargetRuntime{TaskId: "t1", SessionId: &w1},
		},
		Words: protocol.InboxWords{
			Label: "Budget", Title: "Budget reached", Body: "Budget limit reached", Tray: "Budget limit reached",
		},
	}
	if d := c.Apply([]protocol.Fact{{
		Type:                protocol.FactTypeRuntimeInboxChanged,
		RuntimeInboxChanged: &protocol.FactRuntimeInboxChanged{At: 9, Items: []protocol.InboxItem{rtItem}},
	}}).Dirty; d != protocol.SliceMaskInbox {
		t.Fatalf("RuntimeInboxChanged dirty: got %d", d)
	}
	if len(c.InboxSlice().Items) == 0 || c.InboxSlice().Items[0].Id != rtItem.Id {
		t.Fatalf("expected runtime item first in inbox: %+v", c.InboxSlice().Items)
	}
}

func TestProjectionLiveOverlayAndSharedContext(t *testing.T) {
	SetLocale("zh")
	game.SetLocale("zh")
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

	// Live overlay drives Working/Stuck without mutating DB session.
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
	livePhase := protocol.Phase{
		Tag: protocol.PhaseKindWorking,
		Working: &protocol.PhaseWorking{
			Since: 200, QuietSince: &quiet,
			Doing: protocol.Doing{Action: protocol.SessionActionEditFile, Label: "auth.rs"},
		},
	}
	chName := "general"
	chPtr := &chName
	brief := "updated brief"
	live := &LiveSnapshot{
		Sessions: map[protocol.SessionId]LiveSessionOverlay{
			"w1": {
				Phase:   &livePhase,
				Channel: &chPtr,
				Brief:   &brief,
			},
		},
		Plays: map[protocol.SessionId]protocol.SessionPlay{},
	}
	board := ProjectBoard(&BoardInput{Issues: []protocol.Issue{dbIssue}, Sessions: []protocol.Session{dbSess}}, live, 42)
	if board.Issues[0].Status != protocol.IssueStatusInProgress {
		t.Fatalf("expected InProgress, got %s", board.Issues[0].Status)
	}
	if board.Issues[0].Stage.State != protocol.IssueStageKindStuck || board.Issues[0].Stage.Stuck == nil || *board.Issues[0].Stage.Stuck != protocol.StuckReasonQuiet {
		t.Fatalf("expected Stuck/Quiet, got %+v", board.Issues[0].Stage)
	}
	if dbSess.Phase.IsWorking() {
		t.Fatalf("live overlay must not mutate DB session")
	}

	// SharedProjectionContextOwned + ProjectBoardWithContext parity with ProjectBoard.
	shared := PrepareSharedContextOwned([]protocol.Issue{cloneIssue(dbIssue)}, []protocol.Session{cloneSession(dbSess)}, live)
	sharedBoard := ProjectBoardWithContext(&shared, nil, nil, nil, nil, 42)
	if projCanonicalJSON(t, mustMarshalJSON(t, sharedBoard)) != projCanonicalJSON(t, mustMarshalJSON(t, board)) {
		t.Fatalf("ProjectBoardWithContext mismatch with ProjectBoard")
	}
}

func TestFreeUserSessionExcludedFromSlotsInboxFarmAndProgress(t *testing.T) {
	SetLocale("zh")
	game.SetLocale("zh")
	c := NewCoreWithFarm(EmptySpaceState(), testFarmHooks())
	repo := "demo"
	cwd := "/tmp/demo"
	freeUser := protocol.NewSession("u-free", protocol.SessionControllerUser, "Workspace", "antigravity",
		protocol.ExecutionPolicyDirectCwd(&repo, protocol.SessionPermissionModeAcceptEdits), 1)
	freeUser.Cwd = &cwd
	freeUser.Phase = protocol.NewPhaseWorking(1, protocol.SessionActionThinking, "")

	addFact := protocol.Fact{
		Type:           protocol.FactTypeSessionChanged,
		SessionChanged: &protocol.FactSessionChanged{At: 1, Session: freeUser},
	}
	failFact := protocol.Fact{
		Type: protocol.FactTypeSessionReported,
		SessionReported: &protocol.FactSessionReported{
			At: 2, Id: "u-free", Outcome: protocol.OutcomeFailed, Summary: "failed free chat", Runs: 1,
		},
	}

	before := cloneSpaceState(c.State())
	c.Apply([]protocol.Fact{addFact})
	working := testSliceBundleOf(c.State(), nil, c.Seq())
	if working.Board.BoardSummary.RunningSlots != 0 {
		t.Fatalf("free user session must not count as running slot")
	}
	if len(working.Inbox.Items) != 0 || len(working.Farm.View.Plots) != 0 || len(working.Farm.View.Plays) != 0 {
		t.Fatalf("free user session must not enter inbox or farm")
	}
	if entries := game.EntriesFor(&before, &addFact, c.State()); len(entries) != 0 {
		t.Fatalf("free user session must not emit progress entries")
	}

	beforeFail := cloneSpaceState(c.State())
	applied := c.Apply([]protocol.Fact{failFact})
	if len(applied.Effects) != 0 || len(c.InboxSlice().Items) != 0 {
		t.Fatalf("failed free user session must not emit effects or inbox items")
	}
	if entries := game.EntriesFor(&beforeFail, &failFact, c.State()); len(entries) != 0 {
		t.Fatalf("failed free user session must not emit progress entries")
	}
}

func TestI18nLocalesAndRulesOrderKeys(t *testing.T) {
	SetLocale("zh")
	game.SetLocale("zh")
	if got := sharedActionText("thinking"); got == "" || got == "thinking" {
		t.Fatalf("expected zh sharedActionText(thinking), got %q", got)
	}
	SetLocale("en")
	if got := sharedActionText("thinking"); got != "thinking" {
		t.Fatalf("expected en sharedActionText(thinking) == \"thinking\", got %q", got)
	}
	SetLocale("zh")
	game.SetLocale("zh")

	// Order keys monotonicity.
	k1, err := KeyBetween("", "")
	if err != nil || k1 != "V" {
		t.Fatalf("KeyBetween empty: got %q, %v", k1, err)
	}
	k2, err := KeyBetween(k1, "")
	if err != nil || (k1 >= k2) {
		t.Fatalf("KeyBetween after: %q vs %q, err=%v", k1, k2, err)
	}
	mid, err := KeyBetween(k1, k2)
	if err != nil || (k1 >= mid || mid >= k2) {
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
	game.SetLocale("zh")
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

package board_test

import (
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	bizboard "vibevalley.dev/vibevalley/gui/components/board"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

var uaNow = time.Date(2026, 12, 9, 13, 0, 0, 0, time.UTC).UnixMilli()

const uaMin = int64(60_000)

func uaStr(s string) *string { return &s }

func uaClean(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func uaFixture() ([]protocol.Milestone, []protocol.IssueComment, []protocol.Run) {
	yesterday := uaNow - 26*60*uaMin
	cny := protocol.JsNumber(1.5)
	end := uaNow - 30*uaMin + 90_000
	runs := []protocol.Run{{
		Id: "r1", Session: "sess-1", StartedAt: uaNow - 30*uaMin, EndedAt: &end,
		Spent: &protocol.Spent{Tokens: 10, Cny: &cny},
	}}
	ms := []protocol.Milestone{
		{At: uaNow - 50*uaMin, Kind: protocol.MilestoneKindTagsChanged, Text: "tags +ui"},
		{At: yesterday, Kind: protocol.MilestoneKindOpened, Text: "opened the issue", Who: uaStr("lucas")},
		{At: uaNow - 49*uaMin, Kind: protocol.MilestoneKindTagsChanged, Text: "tags +perf"},
		{At: uaNow - 48*uaMin, Kind: protocol.MilestoneKindTagsChanged, Text: "tags +web"},
		{At: uaNow - 30*uaMin, Kind: protocol.MilestoneKindStarted, Text: "started", Run: uaStr("r1")},
		{
			At: uaNow - 28*uaMin, Kind: protocol.MilestoneKindFailed, Text: "run failed", Run: uaStr("r1"),
			Said: uaStr("no deepseek key"), Fix: func() *protocol.Missing { m := protocol.MissingDeepseekKey; return &m }(),
		},
	}
	comments := []protocol.IssueComment{
		{
			Id: "c1", Author: protocol.ActorRefSelfUser(), Body: "hello @agent:coder-1 please look", CreatedAt: uaNow - 20*uaMin,
			Mentions:    []protocol.ActorRef{protocol.ActorRefAgent("coder-1")},
			Attachments: []protocol.Attachment{{Id: "att-1", Name: "shot.png", Type: "image/png", Size: 2048}},
		},
		{Id: "c2", Author: protocol.ActorRefAgent("coder-1"), Body: "on it", CreatedAt: uaNow - 10*uaMin},
	}
	return ms, comments, runs
}

func TestUnifiedMergeOrdersAndAttachesRunSteps(t *testing.T) {
	ms, comments, runs := uaFixture()
	items := bizboard.UnifiedMergeActivity(ms, comments, runs)
	if len(items) != len(ms)+len(comments) {
		t.Fatalf("expected %d items, got %d", len(ms)+len(comments), len(items))
	}
	for i := 1; i < len(items); i++ {
		if items[i-1].At > items[i].At {
			t.Fatalf("items not chronological at %d", i)
		}
	}
	if items[0].Milestone.Kind != protocol.MilestoneKindOpened {
		t.Fatalf("expected opened first, got %v", items[0].Milestone.Kind)
	}
	attached := 0
	for _, it := range items {
		if it.Kind == "milestone" && it.AttachRunSteps {
			attached++
			if it.Milestone.Kind != protocol.MilestoneKindFailed || it.Run == nil || it.Run.Id != "r1" {
				t.Fatalf("steps must attach to the latest run milestone with its run, got %+v", it)
			}
		}
	}
	if attached != 1 {
		t.Fatalf("expected exactly one AttachRunSteps, got %d", attached)
	}

	// Same instant: opened outranks a comment, which outranks other milestones.
	same := bizboard.UnifiedMergeActivity(
		[]protocol.Milestone{{At: 5, Kind: protocol.MilestoneKindStarted, Text: "s"}, {At: 5, Kind: protocol.MilestoneKindOpened, Text: "o"}},
		[]protocol.IssueComment{{Id: "x", CreatedAt: 5}}, nil)
	if same[0].Milestone.Kind != protocol.MilestoneKindOpened || same[1].Kind != "comment" || same[2].Milestone.Kind != protocol.MilestoneKindStarted {
		t.Fatalf("unexpected tie order: %+v", same)
	}
}

func TestUnifiedArrangeFoldsFiltersAndGroupsDays(t *testing.T) {
	ms, comments, runs := uaFixture()
	items := bizboard.UnifiedMergeActivity(ms, comments, runs)
	rows := bizboard.UnifiedArrangeActivity(items, false, nil, time.UTC)

	var days, folds, quiet int
	var foldKey string
	for _, r := range rows {
		switch r.Kind {
		case "day":
			days++
		case "fold":
			folds++
			foldKey = r.Key
			if len(r.Items) != 4 {
				t.Fatalf("expected 4 folded items (3 tag edits + started), got %d", len(r.Items))
			}
		case "item":
			if r.Quiet {
				quiet++
			}
		}
	}
	if days != 2 || folds != 1 {
		t.Fatalf("expected 2 day headers and 1 fold, got days=%d folds=%d", days, folds)
	}
	if rows[0].Kind != "day" {
		t.Fatalf("stream must open with a day header")
	}

	expanded := bizboard.UnifiedArrangeActivity(items, false, []string{foldKey}, time.UTC)
	for _, r := range expanded {
		if r.Kind == "fold" {
			t.Fatalf("expanded fold key must unfold")
		}
	}
	only := bizboard.UnifiedArrangeActivity(items, true, nil, time.UTC)
	for _, r := range only {
		if r.Kind == "item" && r.Item.Kind != "comment" {
			t.Fatalf("comments filter leaked a milestone")
		}
	}
	if len(only) != 3 { // day header + 2 comments
		t.Fatalf("expected 3 rows for comments filter, got %d", len(only))
	}
}

func TestUnifiedLabelsAndMilestoneVisuals(t *testing.T) {
	if got := bizboard.UnifiedDayLabel(uaNow, uaNow, time.UTC); got != strings.TrimSpace(locales.BoardToday()) {
		t.Fatalf("today: %q", got)
	}
	if got := bizboard.UnifiedDayLabel(uaNow-24*60*uaMin, uaNow, time.UTC); got != locales.BoardYesterday() {
		t.Fatalf("yesterday: %q", got)
	}
	if got := bizboard.UnifiedDayLabel(time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC).UnixMilli(), uaNow, time.UTC); got != time.Date(2026, 3, 2, 8, 0, 0, 0, time.UTC).Format(locales.BoardMonthDayFormat()) {
		t.Fatalf("same-year date: %q", got)
	}
	if got := bizboard.UnifiedDayLabel(time.Date(2025, 3, 2, 8, 0, 0, 0, time.UTC).UnixMilli(), uaNow, time.UTC); got != time.Date(2025, 3, 2, 8, 0, 0, 0, time.UTC).Format(locales.BoardDateFormat()) {
		t.Fatalf("prior-year date: %q", got)
	}
	if got := bizboard.UnifiedTookText(125_000); got != "2m 05s" {
		t.Fatalf("took: %q", got)
	}
	cny := protocol.JsNumber(0.456)
	end := int64(90_000)
	run := protocol.Run{StartedAt: 0, EndedAt: &end, Spent: &protocol.Spent{Cny: &cny}}
	if got := bizboard.UnifiedRunMeta(run, 999_999); got != "1m 30s · ¥0.46" {
		t.Fatalf("run meta: %q", got)
	}
	live := protocol.Run{StartedAt: 0}
	if got := bizboard.UnifiedRunMeta(live, 42_000); got != "42s" {
		t.Fatalf("live run meta: %q", got)
	}
	if bizboard.UnifiedMilestoneTone(protocol.MilestoneKindFailed) != "berry" ||
		bizboard.UnifiedMilestoneTone(protocol.MilestoneKindAsked) != "wheat" ||
		bizboard.UnifiedMilestoneTone(protocol.MilestoneKindAccepted) != "leaf" ||
		bizboard.UnifiedMilestoneTone(protocol.MilestoneKindStarted) != "muted" ||
		bizboard.UnifiedMilestoneTone(protocol.MilestoneKindTagsChanged) != "faint" {
		t.Fatalf("unexpected milestone tones")
	}
	if bizboard.UnifiedMilestoneIcon(protocol.MilestoneKindAccepted) != "ticked" || bizboard.UnifiedMilestoneIcon(protocol.MilestoneKindMentionDispatched) != "mention" {
		t.Fatalf("unexpected milestone icons")
	}
}

func TestUnifiedMentionModel(t *testing.T) {
	if s, q, ok := bizboard.UnifiedTypedMention("hi @co", 6); !ok || s != 3 || q != "co" {
		t.Fatalf("typed: %d %q %v", s, q, ok)
	}
	if s, q, ok := bizboard.UnifiedTypedMention("@", 1); !ok || s != 0 || q != "" {
		t.Fatalf("bare @: %d %q %v", s, q, ok)
	}
	if s, q, ok := bizboard.UnifiedTypedMention("你好 @代码", 6); !ok || s != 3 || q != "代码" {
		t.Fatalf("rune offsets: %d %q %v", s, q, ok)
	}
	for _, tc := range []struct {
		text  string
		caret int
	}{{"mail@host", 9}, {"a@@b", 4}, {"hi @co ", 7}, {"hi", 2}, {"hi @", 99}, {"@co", -1}} {
		if _, _, ok := bizboard.UnifiedTypedMention(tc.text, tc.caret); ok {
			t.Fatalf("expected no mention for %q@%d", tc.text, tc.caret)
		}
	}
	// Caret mid-text only sees the text before it.
	if _, q, ok := bizboard.UnifiedTypedMention("@cod rest", 3); !ok || q != "co" {
		t.Fatalf("mid caret: %q %v", q, ok)
	}

	opts := bizboard.UnifiedMentionOptions([]bizboard.UnifiedMentionAgent{
		{ID: "coder-1", Name: "Coder", Duty: "writes code"},
		{ID: "ops", Name: "运维", Duty: "deploys"},
		{ID: "bare"},
	})
	if len(opts) != 4 || opts[3].Token != "@user" || opts[0].Token != "@agent:coder-1" || opts[0].Shown != "@Coder" || opts[2].Name != "bare" || opts[2].Note != "bare" {
		t.Fatalf("unexpected options: %+v", opts)
	}
	if got := bizboard.UnifiedFilterMentions(opts, ""); len(got) != 4 {
		t.Fatalf("empty query keeps all: %d", len(got))
	}
	if got := bizboard.UnifiedFilterMentions(opts, "cod"); len(got) != 1 || got[0].ActorID != "coder-1" {
		t.Fatalf("filter cod: %+v", got)
	}
	if got := bizboard.UnifiedFilterMentions(opts, "yw"); len(got) != 1 || got[0].ActorID != "ops" {
		t.Fatalf("pinyin initials filter: %+v", got)
	}
	if got := bizboard.UnifiedFilterMentions(opts, "deploy"); len(got) != 1 || got[0].ActorID != "ops" {
		t.Fatalf("note filter: %+v", got)
	}
	if got := bizboard.UnifiedFilterMentions(opts, "zzz"); len(got) != 0 {
		t.Fatalf("no match expected: %+v", got)
	}
	many := make([]bizboard.UnifiedMentionAgent, 10)
	for i := range many {
		many[i] = bizboard.UnifiedMentionAgent{ID: "a" + string(rune('0'+i))}
	}
	if got := bizboard.UnifiedFilterMentions(bizboard.UnifiedMentionOptions(many), ""); len(got) != bizboard.UnifiedMentionMenuMax {
		t.Fatalf("menu cap: %d", len(got))
	}

	text, caret := bizboard.UnifiedInsertMention("hi @co there", 6, 3, "@Coder")
	if text != "hi @Coder  there" || caret != 10 {
		t.Fatalf("insert: %q %d", text, caret)
	}
	text, caret = bizboard.UnifiedInsertMention("你好 @代", 5, 3, "@代码")
	if text != "你好 @代码 " || caret != 7 {
		t.Fatalf("insert runes: %q %d", text, caret)
	}

	picked := []bizboard.UnifiedPickedMention{{Shown: "@Coder", Token: "@agent:coder-1"}}
	if got := bizboard.UnifiedExpandPickedMentions("@Coder, and @Coderx and @Coder", picked); got != "@agent:coder-1, and @Coderx and @agent:coder-1" {
		t.Fatalf("expand: %q", got)
	}
	if got := bizboard.UnifiedExpandPickedMentions("x", []bizboard.UnifiedPickedMention{{Shown: "@a", Token: "@a"}}); got != "x" {
		t.Fatalf("noop expand: %q", got)
	}

	nameOf := func(id string) string {
		if id == "coder-1" {
			return "Coder"
		}
		return ""
	}
	if got := bizboard.UnifiedFormatCommentMentions("ask @agent:coder-1, then @agent:ghost; mail a@agent:x", nameOf); got != "ask @Coder, then @ghost; mail a@agent:x" {
		t.Fatalf("format: %q", got)
	}
}

func uaRender(props bizboard.UnifiedActivityProps) *myui.Tester {
	return myui.NewTester(func() {
		myui.Column().Style().Children(func() {
			bizboard.UnifiedIssueActivity(design.LightPalette, props)
		})
	}, 900, 2400)
}

func uaProps() bizboard.UnifiedActivityProps {
	ms, comments, runs := uaFixture()
	return bizboard.UnifiedActivityProps{
		Timeline: &protocol.IssueTimeline{Milestones: ms}, Comments: comments, Runs: runs,
		NowMs: uaNow, Loc: time.UTC, HeadSessionID: "head-sess",
		ActorNames: map[string]string{"coder-1": "Coder"},
		MentionAgents: []bizboard.UnifiedMentionAgent{
			{ID: "coder-1", Name: "Coder", Duty: "writes code"}, {ID: "ops", Name: "Ops"},
		},
		AcceptanceEnabled: true,
	}
}

func TestUnifiedIssueActivityRendersStreamAndCallbacks(t *testing.T) {
	var gotFilter, gotBefore, gotDeleted string
	var stepsSession, stepsRun, openSession, openRun string
	var gotFix protocol.Missing
	props := uaProps()
	props.OnFilterChange = func(next string) { gotFilter = next }
	props.OnPickBeforeShot = func(id string) { gotBefore = id }
	props.OnDeleteComment = func(id string) { gotDeleted = id }
	props.OnOpenFix = func(f protocol.Missing) { gotFix = f }
	props.OnOpenRun = func(s, r string) { openSession, openRun = s, r }
	props.RenderRunSteps = func(s, r string) {
		stepsSession, stepsRun = s, r
		myui.Text("steps-slot-content")
	}

	tt := uaRender(props)
	defer tt.Close()
	tt.Frame()

	items := bizboard.UnifiedMergeActivity(props.Timeline.Milestones, props.Comments, props.Runs)
	rows := bizboard.UnifiedArrangeActivity(items, false, nil, time.UTC)
	var foldKey string
	for _, r := range rows {
		if r.Kind == "fold" {
			foldKey = r.Key
		}
	}
	for _, id := range []string{
		"issue-activity", "issue-activity-filter-all", "issue-activity-filter-comments",
		"issue-activity-fold-" + foldKey, "milestone-said", "activity-error-settings",
		"issue-comment-c1", "issue-comment-c2", "issue-comment-mention-chip-coder-1", "issue-message-body",
		"issue-evidence-before-att-1", "issue-comment-delete-c1", "issue-activity-run-meta-r1",
		"issue-activity-run-steps-r1", "issue-activity-open-run-r1", "issue-comment-input", "issue-comment-send",
	} {
		if _, ok := tt.Find(id); !ok {
			t.Fatalf("expected element %q", id)
		}
	}
	if _, ok := tt.Find("issue-comment-delete-c2"); ok {
		t.Fatalf("agent comments must not be deletable")
	}
	for _, txt := range []string{locales.BoardYesterday(), strings.TrimSpace(locales.BoardToday()), locales.BoardActivityQuietUpdates(4), "1m 30s · ¥1.50", "steps-slot-content", "no deepseek key"} {
		found := false
		for _, s := range tt.Texts() {
			if strings.Contains(s, txt) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected text %q in %v", txt, tt.Texts())
		}
	}
	if stepsSession != "sess-1" || stepsRun != "r1" {
		t.Fatalf("steps slot got %q/%q", stepsSession, stepsRun)
	}

	for label, fn := range map[string]func(){
		"issue-activity-filter-comments": func() {
			if gotFilter != "comments" {
				t.Fatalf("filter callback: %q", gotFilter)
			}
		},
		"issue-evidence-before-att-1": func() {
			if gotBefore != "att-1" {
				t.Fatalf("before shot: %q", gotBefore)
			}
		},
		"issue-comment-delete-c1": func() {
			tt.Frame()
			if gotDeleted != "" {
				t.Fatal("single click deleted a comment")
			}
			if err := tt.Click("issue-comment-confirm-c1"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if gotDeleted != "c1" {
				t.Fatalf("delete: %q", gotDeleted)
			}
		},
		"activity-error-settings": func() {
			if gotFix != protocol.MissingDeepseekKey {
				t.Fatalf("fix: %q", gotFix)
			}
		},
		"issue-activity-open-run-r1": func() {
			if openSession != "sess-1" || openRun != "r1" {
				t.Fatalf("open run: %q/%q", openSession, openRun)
			}
		},
	} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v", label, err)
		}
		fn()
	}

	// Expanding the fold reveals the quiet rows and removes the fold button.
	if err := tt.Click("issue-activity-fold-" + foldKey); err != nil {
		t.Fatalf("click fold: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("issue-activity-fold-" + foldKey); ok {
		t.Fatalf("fold should be expanded")
	}
	uaClean(t, tt)
}

func TestUnifiedIssueActivityFilterEmptyAndClosed(t *testing.T) {
	props := uaProps()
	props.Filter = bizboard.UnifiedFilterComments
	props.Timeline = nil
	props.Runs = nil
	tt := uaRender(props)
	defer tt.Close()
	tt.Frame()
	if _, ok := tt.Find("issue-comment-c1"); !ok {
		t.Fatalf("comments filter keeps comments")
	}
	if _, ok := tt.Find("milestone-said"); ok {
		t.Fatalf("no milestones expected")
	}
	uaClean(t, tt)

	empty := bizboard.UnifiedActivityProps{NowMs: uaNow, Loading: true}
	te := uaRender(empty)
	defer te.Close()
	te.Frame()
	if _, ok := te.Find("issue-activity-empty"); !ok {
		t.Fatalf("expected empty state")
	}
	if _, ok := te.Find(locales.BoardActivityReading()); !ok {
		t.Fatalf("expected loading text")
	}
	uaClean(t, te)

	closed := uaProps()
	closed.Closed = true
	closed.CommentsError = "comments unavailable"
	closed.OnDeleteComment = func(string) {}
	tc := uaRender(closed)
	defer tc.Close()
	tc.Frame()
	if _, ok := tc.Find("issue-comment-delete-c1"); ok {
		t.Fatalf("closed issue must not allow delete")
	}
	if _, ok := tc.Find("issue-activity-error"); !ok {
		t.Fatalf("expected comments error banner")
	}
	uaClean(t, tc)
}

func TestUnifiedComposerMentionPickAndSubmit(t *testing.T) {
	var sent []string
	props := uaProps()
	props.OnSubmitComment = func(text string) bool { sent = append(sent, text); return true }
	tt := uaRender(props)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("issue-comment-input"); err != nil {
		t.Fatalf("focus composer: %v", err)
	}
	tt.Type("hi @co")
	if _, ok := tt.Find("issue-mention-menu"); !ok {
		t.Fatalf("expected mention menu after typing @co")
	}
	if _, ok := tt.Find("issue-mention-opt-ops"); ok {
		t.Fatalf("query co must filter out ops")
	}
	if err := tt.Click("issue-mention-opt-coder-1"); err != nil {
		t.Fatalf("pick mention: %v", err)
	}
	tt.Frame()
	if _, ok := tt.Find("issue-mention-menu"); ok {
		t.Fatalf("menu must close after picking")
	}
	if err := tt.Click("issue-comment-input"); err != nil {
		t.Fatalf("refocus: %v", err)
	}
	tt.Type("please")
	if err := tt.Click("issue-comment-send"); err != nil {
		t.Fatalf("send: %v", err)
	}
	if len(sent) != 1 || sent[0] != "hi @agent:coder-1 please" {
		t.Fatalf("expected canonical mention in submit, got %q", sent)
	}

	// An open mention menu consumes Enter. Otherwise Enter adds a line.
	if err := tt.Click("issue-comment-input"); err != nil {
		t.Fatalf("refocus: %v", err)
	}
	tt.Type("@op")
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if len(sent) != 1 {
		t.Fatalf("Enter with menu open must pick, not submit: %q", sent)
	}
	tt.Type("go")
	tt.Key(0, myui.KeyEnter)
	tt.Frame()
	if len(sent) != 1 {
		t.Fatal("plain Enter posted a comment")
	}
	tt.Key(myui.Cmd, myui.KeyEnter)
	tt.Frame()
	if len(sent) != 2 || sent[1] != "@Ops go" && sent[1] != "@agent:ops go" {
		t.Fatalf("Enter submit: %q", sent)
	}
	if sent[1] != "@agent:ops go" {
		t.Fatalf("picked mention must be canonical: %q", sent[1])
	}
	uaClean(t, tt)
}

func TestUnifiedActivitySessionProvenanceChipClick(t *testing.T) {
	sid := "sess-42"
	sname := "DSH Fix"
	who := "DSH Fix"
	var opened string
	tt := myui.NewTester(func() {
		myui.Column().Style().Children(func() {
			bizboard.UnifiedIssueActivity(design.LightPalette, bizboard.UnifiedActivityProps{
				Timeline: &protocol.IssueTimeline{
					Milestones: []protocol.Milestone{
						{
							At:          1_700_000_000_000,
							Kind:        protocol.MilestoneKindStatusChanged,
							Who:         &who,
							Text:        "Todo → In Progress",
							SessionId:   &sid,
							SessionName: &sname,
						},
					},
				},
				NowMs: 1_700_000_010_000,
				OnOpenSession: func(sessionID string) {
					opened = sessionID
				},
			})
		})
	}, 640, 480)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("issue-activity-session-" + sid); err != nil {
		t.Fatalf("click provenance chip: %v", err)
	}
	if opened != sid {
		t.Fatalf("expected OnOpenSession(%q), got %q", sid, opened)
	}
	uaClean(t, tt)
}

func TestCommentFailedRetryKeepsMultilineDraft(t *testing.T) {
	props := uaProps()
	props.Draft = bizboard.NewCommentDraft()
	props.Draft.Text.Set("first")
	attempts := 0
	props.OnSubmitComment = func(text string) bool { attempts++; return attempts == 2 }
	tt := uaRender(props)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("issue-comment-input"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, myui.KeyEnter)
	tt.Type("second")
	tt.Frame()
	before := props.Draft.Text.Peek()
	if !strings.Contains(before, "\n") || attempts != 0 {
		t.Fatalf("draft=%q, attempts=%d", before, attempts)
	}
	tt.Key(myui.Ctrl, myui.KeyEnter)
	tt.Frame()
	if attempts != 1 || props.Draft.Text.Peek() != before {
		t.Fatal("lost draft after failure")
	}
	tt.Key(myui.Cmd, myui.KeyEnter)
	tt.Frame()
	if attempts != 2 || props.Draft.Text.Peek() != "" {
		t.Fatal("successful retry did not clear draft")
	}
}

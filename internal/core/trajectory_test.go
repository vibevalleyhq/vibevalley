package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func strP(s string) *string                           { return &s }
func i64P(n int64) *int64                             { return &n }
func boolP(b bool) *bool                              { return &b }
func intP(n int) *int                                 { return &n }
func actP(a protocol.ToolAction) *protocol.ToolAction { return &a }

func mkStep(seq int64, typ protocol.SessionEventType) protocol.SessionEvent {
	return protocol.NewSessionEvent(seq, 1, 1_700_000_000_000+seq*1_000, typ, "")
}

func mkStepAt(seq int64, typ protocol.SessionEventType, run *string, ts int64) protocol.SessionEvent {
	e := mkStep(seq, typ)
	e.Run = run
	e.Time = ts
	return e
}

func mkToolCall(seq int64, action *protocol.ToolAction, tool, input *string, ok *bool, under *int64) protocol.SessionEvent {
	e := protocol.NewSessionEvent(seq, 1, 1_700_000_000_000+seq*1_000, protocol.SessionEventTypeToolCall, "")
	e.Action = action
	e.Tool = tool
	e.Input = input
	e.Ok = ok
	e.Under = under
	return e
}

func mkToolResult(seq, call int64, ok *bool) protocol.SessionEvent {
	e := protocol.NewSessionEvent(seq, 1, 1_700_000_000_000+seq*1_000, protocol.SessionEventTypeToolResult, "")
	e.Call = &call
	e.Ok = ok
	return e
}

func canonicalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	var generic any
	if err := json.Unmarshal(b, &generic); err != nil {
		t.Fatalf("unmarshal canonical failed: %v", err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(generic); err != nil {
		t.Fatalf("re-encode canonical failed: %v", err)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func cloneProjection(p *protocol.ChatSessionProjection) protocol.ChatSessionProjection {
	b, err := json.Marshal(p)
	if err != nil {
		panic(err)
	}
	var out protocol.ChatSessionProjection
	if err := json.Unmarshal(b, &out); err != nil {
		panic(err)
	}
	return out
}

// ---------------------------------------------------------------------------
// trajectory_fold.go + trajectory_chat.go unit tests
// ---------------------------------------------------------------------------

func TestWaterfallShares(t *testing.T) {
	if got := WaterfallShares(nil); len(got) != 0 {
		t.Fatalf("expected empty, got %v", got)
	}
	zeros := WaterfallShares([]float64{0, 0, 0})
	for i, s := range zeros {
		if math.Abs(s-1.0/3.0) > 1e-12 {
			t.Fatalf("zeros[%d] = %v", i, s)
		}
	}
	neg := WaterfallShares([]float64{-5, 0})
	if !reflect.DeepEqual(neg, []float64{0.5, 0.5}) {
		t.Fatalf("neg = %v", neg)
	}
	mild := WaterfallShares([]float64{10_000, 40_000, 30_000})
	if math.Abs(mild[0]-0.125) > 1e-9 || math.Abs(mild[1]-0.5) > 1e-9 || math.Abs(mild[2]-0.375) > 1e-9 {
		t.Fatalf("mild = %v", mild)
	}

	elevenSec := 11_000.0
	sevenHours := float64((7*60 + 36) * 60_000)
	shares := WaterfallShares([]float64{elevenSec, sevenHours})
	if len(shares) != 2 || shares[0] < waterfallMinRunShare || shares[1] <= shares[0] || math.Abs(shares[0]+shares[1]-1.0) > 1e-9 {
		t.Fatalf("extreme shares = %v", shares)
	}

	withZero := WaterfallShares([]float64{0, elevenSec, sevenHours})
	if withZero[0] != 0 || withZero[1] < waterfallMinRunShare || withZero[2] <= withZero[1] || math.Abs(withZero[0]+withZero[1]+withZero[2]-1.0) > 1e-9 {
		t.Fatalf("withZero = %v", withZero)
	}
}

func TestProjectTrajectoryPerRunSummaryAndWaterfall(t *testing.T) {
	res := mkToolResult(3, 2, nil)
	res.Run = strP("r1")
	res.Time = 4_000
	log := []protocol.SessionEvent{
		mkStepAt(1, protocol.SessionEventTypeUserMessage, strP("r1"), 1_000),
		mkStepAt(2, protocol.SessionEventTypeToolCall, strP("r1"), 2_000),
		res,
		mkStepAt(4, protocol.SessionEventTypeAssistantMessage, strP("r1"), 5_000),
		mkStepAt(5, protocol.SessionEventTypeUserMessage, strP("r2"), 9_000),
		mkStepAt(6, protocol.SessionEventTypeAssistantMessage, strP("r2"), 9_500),
	}
	p := ProjectTrajectory(log, 9_500)
	if len(p.Runs) != 2 {
		t.Fatalf("runs len = %d", len(p.Runs))
	}
	if p.Runs[0].Summary.ModelMs != 2_000 || p.Runs[0].Summary.ToolMs != 2_000 {
		t.Fatalf("run0 times = %+v", p.Runs[0].Summary)
	}
	if p.Runs[0].Summary.Runs != 1 || p.Runs[0].Summary.Steps != 3 {
		t.Fatalf("run0 counts = %+v", p.Runs[0].Summary)
	}
	if p.Runs[1].Summary.ModelMs != 500 || p.Runs[1].Summary.ToolMs != 0 {
		t.Fatalf("run1 times = %+v", p.Runs[1].Summary)
	}
	if p.Summary.ModelMs != p.Runs[0].Summary.ModelMs+p.Runs[1].Summary.ModelMs {
		t.Fatalf("total modelMs mismatch: %d", p.Summary.ModelMs)
	}
	if len(p.Waterfall.Runs) != 2 {
		t.Fatalf("waterfall runs len = %d", len(p.Waterfall.Runs))
	}
	sumShare := p.Waterfall.Runs[0].Share + p.Waterfall.Runs[1].Share
	if math.Abs(sumShare-1.0) > 1e-9 {
		t.Fatalf("share sum = %v", sumShare)
	}
}

func TestCollapsedStepSummaryRaw(t *testing.T) {
	mdUser := "【现在】 2026-11-30\n\n用户说：**网关架构双周同步** — 见 [文档](https://x.dev/a)"
	if got := CollapsedStepSummaryRaw(protocol.SessionEventTypeUserMessage, mdUser); got != "网关架构双周同步 — 见 文档" {
		t.Fatalf("mdUser got %q", got)
	}
	if got := CollapsedStepSummaryRaw(protocol.SessionEventTypeAssistantMessage, "```rust\nfn main() {}\n```"); got != "fn main() {}" {
		t.Fatalf("mdCode got %q", got)
	}
	if got := CollapsedStepSummaryRaw(protocol.SessionEventTypeAssistantThinking, "```rust\nlet x = 1;"); got != "let x = 1;" {
		t.Fatalf("unclosed got %q", got)
	}

	userPrompt := strings.Join([]string{
		"【现在】2026-11-26 21:00",
		"【现状】",
		"用户的语言：zh（你说的话、写给用户和帮工的都用它）",
		"仓库（工作目录 /var/folders/xx/work 下的文件夹）：app",
		"[来源：用户]",
		"用户说：帮我把登录超时修一下",
	}, "\n")
	if got := CollapsedStepSummaryRaw(protocol.SessionEventTypeUserMessage, userPrompt); got != "帮我把登录超时修一下" {
		t.Fatalf("userPrompt got %q", got)
	}

	chatPrompt := strings.Join([]string{
		"【现在】2026-11-26 21:05",
		"【现状变了】",
		"+ - 小林（在忙）",
		"[来源：群聊]（帮工写的是它的汇报）",
		"【群聊】#general 里有给你的话：",
		"[target=#general msg=12 from=小林] 所有单元测试都通过了",
		"  │ [附件 log.txt：/tmp/log.txt]",
		"",
		"你的回答会发在 #general。",
	}, "\n")
	if got := CollapsedStepSummaryRaw(protocol.SessionEventTypeUserMessage, chatPrompt); got != "#general · 小林: 所有单元测试都通过了" {
		t.Fatalf("chatPrompt got %q", got)
	}

	cronPrompt := strings.Join([]string{
		"【现在】2026-11-26 09:00",
		"【现状】",
		"仓库（工作目录 /var/folders/xx/work 下的文件夹）：app",
		"",
		"[来源：定时]",
		"每天九点跑一遍回归测试",
	}, "\n")
	if got := CollapsedStepSummaryRaw(protocol.SessionEventTypeUserMessage, cronPrompt); got != "定时 · 每天九点跑一遍回归测试" {
		t.Fatalf("cronPrompt got %q", got)
	}

	scaffoldingOnly := "【现在】2026-11-26 09:00\n【现状】\n用户的语言：zh\n仓库（工作目录 /var/folders/xx 下的文件夹）：（还没有）"
	if got := CollapsedStepSummaryRaw(protocol.SessionEventTypeUserMessage, scaffoldingOnly); got != "" {
		t.Fatalf("scaffoldingOnly got %q", got)
	}
	if got := CollapsedStepSummaryRaw(protocol.SessionEventTypeUserMessage, "Fix login timeout"); got != "Fix login timeout" {
		t.Fatalf("plain user got %q", got)
	}
}

func TestSummaryModelAndToolTimes(t *testing.T) {
	const hour int64 = 3_600_000
	const min int64 = 60_000

	log1 := []protocol.SessionEvent{
		mkStepAt(1, protocol.SessionEventTypeUserMessage, nil, 1_000),
		mkStepAt(2, protocol.SessionEventTypeAssistantMessage, nil, 6_000),
		mkStepAt(3, protocol.SessionEventTypeUserMessage, nil, 1_000+12*hour+5*min),
		mkStepAt(4, protocol.SessionEventTypeAssistantMessage, nil, 5_000+12*hour+5*min),
	}
	s1 := TrajectorySummaryOf(log1, 5_000+12*hour+5*min)
	if s1.ModelMs != 9_000 || s1.ToolMs != 0 {
		t.Fatalf("s1 = %+v", s1)
	}

	log2 := []protocol.SessionEvent{
		mkStepAt(1, protocol.SessionEventTypeUserMessage, strP("r1"), 1_000),
		mkStepAt(2, protocol.SessionEventTypeAssistantThinking, strP("r1"), 1_000+12*hour),
		mkStepAt(3, protocol.SessionEventTypeAssistantMessage, strP("r1"), 4_000+12*hour),
	}
	s2 := TrajectorySummaryOf(log2, 4_000+12*hour)
	if s2.ModelMs != 3_000 {
		t.Fatalf("s2.ModelMs = %d", s2.ModelMs)
	}

	res := mkToolResult(4, 3, nil)
	res.Run = strP("r1")
	res.Time = 15_500
	log3 := []protocol.SessionEvent{
		mkStepAt(1, protocol.SessionEventTypeUserMessage, strP("r1"), 10_000),
		mkStepAt(2, protocol.SessionEventTypeAssistantThinking, strP("r1"), 12_000),
		mkStepAt(3, protocol.SessionEventTypeToolCall, strP("r1"), 13_000),
		res,
		mkStepAt(5, protocol.SessionEventTypeAssistantMessage, strP("r1"), 16_500),
		mkStepAt(6, protocol.SessionEventTypeToolCall, strP("r1"), 16_500),
	}
	s3 := TrajectorySummaryOf(log3, 16_500)
	if s3.ModelMs != 4_000 || s3.ToolMs != 2_500 {
		t.Fatalf("s3 = %+v", s3)
	}
}

func TestStepDurationsPairToolCallsWithResults(t *testing.T) {
	s1 := mkStepAt(1, protocol.SessionEventTypeUserMessage, strP("r1"), 1_000)
	s2 := mkStepAt(2, protocol.SessionEventTypeAssistantThinking, strP("r1"), 1_500)
	s3 := mkStepAt(3, protocol.SessionEventTypeToolCall, strP("r1"), 2_000)
	s4 := mkStepAt(4, protocol.SessionEventTypeToolCall, strP("r1"), 2_200)
	s5 := mkToolResult(5, 3, nil)
	s5.Run = strP("r1")
	s5.Time = 2_800
	s6 := mkToolResult(6, 4, nil)
	s6.Run = strP("r1")
	s6.Time = 3_700
	s7 := mkStepAt(7, protocol.SessionEventTypeAssistantMessage, strP("r1"), 4_000)
	s8 := mkStepAt(8, protocol.SessionEventTypeToolCall, strP("r2"), 5_000)

	durs := StepDurationsOf([]protocol.SessionEvent{s1, s2, s3, s4, s5, s6, s7, s8}, 7_500)
	m := make(map[int64]int64, len(durs))
	for _, d := range durs {
		m[d.Seq] = d.DurationMs
	}
	want := map[int64]int64{1: 500, 2: 500, 3: 800, 4: 1_500, 7: 0, 8: 2_500}
	for k, v := range want {
		if m[k] != v {
			t.Fatalf("seq %d: got %d, want %d", k, m[k], v)
		}
	}
}

func TestToolTargetsTelemetryBoardTokensAndGrouping(t *testing.T) {
	t1 := ExtractToolTarget(actP(protocol.ToolActionReadFile), strP("read_file"), strP(`{"file_path":"crates/runtime/src/oar/acp/mod.rs","start_line":136}`), "")
	if t1 == nil || t1.Path != "crates/runtime/src/oar/acp/mod.rs" || t1.Line == nil || *t1.Line != 136 || t1.CanDiff {
		t.Fatalf("t1 = %+v", t1)
	}
	t2 := ExtractToolTarget(actP(protocol.ToolActionEditFile), strP("replace_file_content"), strP(`{"TargetFile":"apps/mac/src/panes.rs","StartLine":42}`), "")
	if t2 == nil || t2.Path != "apps/mac/src/panes.rs" || t2.Line == nil || *t2.Line != 42 || !t2.CanDiff {
		t.Fatalf("t2 = %+v", t2)
	}
	t3 := ExtractToolTarget(actP(protocol.ToolActionReadFile), nil, nil, "apps/mac/ui/workspace/ChatPane.tsx:88")
	if t3 == nil || t3.Path != "apps/mac/ui/workspace/ChatPane.tsx" || t3.Line == nil || *t3.Line != 88 || t3.CanDiff {
		t.Fatalf("t3 = %+v", t3)
	}
	if ExtractToolTarget(actP(protocol.ToolActionRunCommand), nil, strP(`{"command":"cargo test"}`), "") != nil {
		t.Fatalf("expected nil target for RunCommand")
	}

	u := mkStep(1, protocol.SessionEventTypeUserMessage)
	u.Text = "Upgrade ACP"
	tc := mkToolCall(2, actP(protocol.ToolActionReadFile), nil, nil, nil, nil)
	tr := mkToolResult(3, 2, boolP(true))
	lu := protocol.NewSessionEvent(4, 1, 1_700_000_004_000, protocol.SessionEventTypeLlmUsage, "")
	lu.Tokens = &protocol.EventTokens{
		Input:         76_000,
		CacheRead:     62_400,
		Output:        6_800,
		Reasoning:     i64P(2_100),
		ContextUsed:   i64P(76_000),
		ContextWindow: i64P(200_000),
	}
	tel := ComputeTelemetry([]protocol.SessionEvent{u, tc, tr, lu}, nil, 200_000)
	if !tel.HasData || tel.Turns != 1 || tel.ToolCount != 1 || tel.CachedRead != 62_400 || tel.UncachedInput != 13_600 ||
		tel.Output != 6_800 || tel.Reasoning != 2_100 || tel.ContextPct != 38 || tel.CacheHitPct != 82 {
		t.Fatalf("tel = %+v", tel)
	}

	tokens := ParseBoardTokens("@verifier [done] Verified #185 with @all")
	wantTokens := []protocol.BoardTextToken{
		{Kind: protocol.BoardTextTokenKindMention, Value: "@verifier"},
		{Kind: protocol.BoardTextTokenKindText, Value: " "},
		{Kind: protocol.BoardTextTokenKindTag, Value: "[done]"},
		{Kind: protocol.BoardTextTokenKindText, Value: " Verified "},
		{Kind: protocol.BoardTextTokenKindSeq, Value: "#185"},
		{Kind: protocol.BoardTextTokenKindText, Value: " with "},
		{Kind: protocol.BoardTextTokenKindMention, Value: "@all"},
	}
	if !reflect.DeepEqual(tokens, wantTokens) {
		t.Fatalf("tokens = %+v", tokens)
	}
}

func TestGroupsChatStepsAndTodos(t *testing.T) {
	s5 := mkStep(5, protocol.SessionEventTypeAssistantThinking)
	s5.Text = "Planning edits"
	s6 := mkToolCall(6, actP(protocol.ToolActionReadFile), nil, strP(`{"path":"src/a.rs","start_line":10}`), boolP(true), nil)
	s7 := mkToolCall(7, actP(protocol.ToolActionSearch), nil, strP(`{"query":"Handshake","path":"src"}`), boolP(true), nil)
	s8 := mkToolCall(8, actP(protocol.ToolActionEditFile), strP("replace_file_content"), strP(`{"path":"src/a.rs","StartLine":15}`), boolP(true), nil)
	s9 := mkToolCall(9, actP(protocol.ToolActionEditFile), strP("replace_file_content"), strP(`{"path":"src/a.rs","StartLine":42}`), boolP(true), nil)
	s10 := mkToolCall(10, actP(protocol.ToolActionRunCommand), nil, strP(`{"command":"cargo test"}`), boolP(false), nil)

	items := GroupChatSteps([]protocol.SessionEvent{
		mkStep(1, protocol.SessionEventTypeUserMessage),
		mkStep(2, protocol.SessionEventTypeAssistantThinking),
		mkStep(3, protocol.SessionEventTypeAssistantMessage),
		mkStep(4, protocol.SessionEventTypeUserMessage),
		s5, s6, s7, s8, s9, s10,
	})
	if len(items) != 6 {
		t.Fatalf("items len = %d", len(items))
	}
	if items[4].Kind != protocol.ChatFeedItemKindStep || items[4].Step.Key != "s:5" {
		t.Fatalf("items[4] = %+v", items[4])
	}
	act := items[5].Activity
	if items[5].Kind != protocol.ChatFeedItemKindActivity || act == nil {
		t.Fatalf("items[5] = %+v", items[5])
	}
	if act.Key != "g:6" || !act.Trailing || act.Summary.TotalSteps != 5 || act.Summary.ThinkingCount != 0 ||
		act.Summary.ReadCount != 1 || act.Summary.SearchCount != 1 || act.Summary.EditCount != 2 ||
		act.Summary.CommandCount != 1 || act.Summary.TotalTools != 5 || act.Summary.FailedCount != 1 ||
		act.Summary.DurationMs != 4_000 {
		t.Fatalf("activity summary = %+v", act.Summary)
	}
	if len(act.Summary.EditedFiles) != 1 || act.Summary.EditedFiles[0].Path != "src/a.rs" ||
		act.Summary.EditedFiles[0].Line == nil || *act.Summary.EditedFiles[0].Line != 42 || !act.Summary.EditedFiles[0].CanDiff {
		t.Fatalf("editedFiles = %+v", act.Summary.EditedFiles)
	}
	if act.Summary.LatestCommand == nil || act.Summary.LatestCommand.Seq != 10 || act.Summary.LatestCommand.Command != "cargo test" ||
		act.Summary.LatestCommand.Running || !act.Summary.LatestCommand.Failed {
		t.Fatalf("latestCommand = %+v", act.Summary.LatestCommand)
	}

	todoStep := mkToolCall(1, actP(protocol.ToolActionOther), strP("update_steps"),
		strP(`{"steps":[{"status":"done","title":"Step 1"},{"status":"in_progress","title":"Step 2"},{"status":"failed","title":"Step 3"}]}`), nil, nil)
	checklist := ParseTodoChecklist(todoStep.Seq, todoStep.Type, todoStep.Tool, todoStep.Input)
	if checklist == nil || checklist.DoneCount != 1 || checklist.InProgressCount != 1 || checklist.FailedCount != 1 || checklist.TotalCount != 3 {
		t.Fatalf("checklist = %+v", checklist)
	}
	if got := FormatToolDetails(&todoStep).Headline; got != "1/3 · Step 2" {
		t.Fatalf("todo headline = %q", got)
	}
}

func TestMergeSteps(t *testing.T) {
	e1 := mkStep(1, protocol.SessionEventTypeAssistantMessage)
	e2 := mkStep(2, protocol.SessionEventTypeAssistantMessage)
	initial := MergeSteps(nil, []protocol.SessionEvent{e1, e2}, intP(DefaultStepLimit), false)
	if len(initial) != 2 || initial[0].Seq != 1 || initial[1].Seq != 2 {
		t.Fatalf("initial = %+v", initial)
	}

	e2r2 := mkStep(2, protocol.SessionEventTypeAssistantMessage)
	e2r2.Revision = 2
	replaced := MergeSteps(initial, []protocol.SessionEvent{e2r2}, intP(DefaultStepLimit), false)
	if replaced[len(replaced)-1].Revision != 2 {
		t.Fatalf("expected rev 2")
	}
	sameRev := MergeSteps(slices.Clone(replaced), []protocol.SessionEvent{e2r2}, intP(DefaultStepLimit), false)
	if sameRev[len(sameRev)-1].Revision != 2 {
		t.Fatalf("sameRev mismatch")
	}
	e2r1 := mkStep(2, protocol.SessionEventTypeAssistantMessage)
	e2r1.Revision = 1
	stale := MergeSteps(slices.Clone(replaced), []protocol.SessionEvent{e2r1}, intP(DefaultStepLimit), false)
	if stale[len(stale)-1].Revision != 2 {
		t.Fatalf("stale overwrote rev 2")
	}

	withThree := MergeSteps(replaced, []protocol.SessionEvent{mkStep(3, protocol.SessionEventTypeAssistantMessage)}, intP(DefaultStepLimit), false)
	withMid := MergeSteps(withThree, []protocol.SessionEvent{mkStep(0, protocol.SessionEventTypeUserMessage)}, intP(DefaultStepLimit), false)
	if len(withMid) != 4 || withMid[0].Seq != 0 || withMid[3].Seq != 3 {
		t.Fatalf("withMid = %+v", withMid)
	}

	var log []protocol.SessionEvent
	for i := int64(1); i <= 260; i++ {
		log = MergeSteps(log, []protocol.SessionEvent{mkStep(i, protocol.SessionEventTypeToolCall)}, intP(DefaultStepLimit), false)
	}
	if len(log) != DefaultStepLimit || log[0].Seq != 21 || log[len(log)-1].Seq != 260 {
		t.Fatalf("eviction len=%d first=%d last=%d", len(log), log[0].Seq, log[len(log)-1].Seq)
	}
}

func TestSubagentGroupsAndNestedSubagents(t *testing.T) {
	task := mkToolCall(2, nil, strP("Task"), strP(`{"description":"Find callers","prompt":"List every caller of foo()","subagent_type":"Explore"}`), boolP(true), nil)
	task.Output = strP("Found 3 callers.")
	u1 := mkStep(1, protocol.SessionEventTypeUserMessage)
	u1.Text = "find foo"
	t4 := mkStep(4, protocol.SessionEventTypeAssistantThinking)
	t4.Text = "looking"
	t4.Under = i64P(2)
	m6 := mkStep(6, protocol.SessionEventTypeAssistantMessage)
	m6.Text = "3 callers"
	steps := []protocol.SessionEvent{
		u1,
		task,
		mkToolCall(3, actP(protocol.ToolActionSearch), strP("Grep"), strP(`{"pattern":"foo\\(","path":"src"}`), nil, i64P(2)),
		t4,
		mkToolCall(5, actP(protocol.ToolActionReadFile), strP("Read"), strP(`{"file_path":"src/a.rs"}`), nil, i64P(2)),
		m6,
	}
	items := GroupChatSteps(steps)
	if len(items) != 3 || items[0].Kind != protocol.ChatFeedItemKindStep ||
		items[1].Kind != protocol.ChatFeedItemKindSubagent || items[2].Kind != protocol.ChatFeedItemKindStep {
		t.Fatalf("unexpected kinds: %+v", items)
	}
	sub := items[1].Subagent
	if sub.Key != "t:2" || sub.Task.Seq != 2 || len(sub.Steps) != 3 || sub.Steps[0].Step.Seq != 3 || sub.Steps[2].Step.Seq != 5 ||
		sub.Summary.SearchCount != 1 || sub.Summary.ReadCount != 1 || sub.Summary.ThinkingCount != 1 ||
		sub.DurationMs == nil || *sub.DurationMs != 4_000 || sub.Trailing {
		t.Fatalf("subagent = %+v", sub)
	}
	entry := chatToolEntry(&steps[1])
	if entry.Details.Headline != "Find callers" || entry.Preview == nil || entry.Preview.Kind != protocol.ToolPreviewKindSubagent {
		t.Fatalf("entry = %+v", entry)
	}

	nested := []protocol.SessionEvent{
		mkToolCall(1, nil, strP("Task"), strP(`{"description":"outer","prompt":"p"}`), nil, nil),
		mkToolCall(2, nil, strP("Task"), strP(`{"description":"inner","prompt":"q"}`), nil, i64P(1)),
		mkToolCall(3, nil, strP("Read"), strP(`{"file_path":"a"}`), nil, i64P(2)),
		mkToolCall(4, nil, strP("Read"), strP(`{"file_path":"b"}`), nil, i64P(-1)),
	}
	nItems := GroupChatSteps(nested)
	if len(nItems) != 2 || nItems[0].Kind != protocol.ChatFeedItemKindSubagent || len(nItems[0].Subagent.Steps) != 2 ||
		nItems[1].Kind != protocol.ChatFeedItemKindActivity || len(nItems[1].Activity.Steps) != 1 || nItems[1].Activity.Steps[0].Step.Seq != 4 {
		t.Fatalf("nested items = %+v", nItems)
	}
}

func TestPascalCaseReadAndSummarizeToolStep(t *testing.T) {
	ev := mkToolCall(9, actP(protocol.ToolActionReadFile), strP("read_file"),
		strP(`{"EndLine":120,"Path":"/Users/lucasay/orca/projects/vibevalley/scripts/release/regression.ts","StartLine":1,"kind":"read"}`), boolP(true), nil)
	entry := chatToolEntry(&ev)
	if entry.Target == nil || entry.Target.Path != "/Users/lucasay/orca/projects/vibevalley/scripts/release/regression.ts" ||
		entry.Target.Line == nil || *entry.Target.Line != 1 || entry.Target.CanDiff {
		t.Fatalf("target = %+v", entry.Target)
	}
	if entry.Details.Headline != "scripts/release/regression.ts:1-120" || entry.Details.FormattedInput != "" {
		t.Fatalf("details = %+v", entry.Details)
	}

	assertSum := func(step protocol.SessionEvent, wantTool, wantArg, wantRes string) {
		t.Helper()
		tn, arg, res := SummarizeToolStep(&step)
		gotT, gotA, gotR := "", "", ""
		if tn != nil {
			gotT = *tn
		}
		if arg != nil {
			gotA = *arg
		}
		if res != nil {
			gotR = *res
		}
		if gotT != wantTool || gotA != wantArg || gotR != wantRes {
			t.Fatalf("got (%q, %q, %q), want (%q, %q, %q)", gotT, gotA, gotR, wantTool, wantArg, wantRes)
		}
	}

	read := mkToolCall(1, actP(protocol.ToolActionReadFile), strP("File"),
		strP(`{"kind":"read","Path":"/Users/me/work/repo/crates/server/src/gateway.rs","StartLine":1,"EndLine":80}`), boolP(true), nil)
	read.Output = strP("Showing lines 1-80 of 420\n1: fn main() {}")
	assertSum(read, "read", "server/src/gateway.rs:1-80", "80 lines (of 420)")

	edit := mkToolCall(2, actP(protocol.ToolActionEditFile), strP("Edit"),
		strP(`{"file_path":"apps/mac/ui/ChatComposer.tsx","old_string":"a\nb","new_string":"a\nc\nd"}`), boolP(true), nil)
	assertSum(edit, "edit", "apps/mac/ui/ChatComposer.tsx", "+2 -1")

	grep := mkToolCall(3, actP(protocol.ToolActionSearch), strP("Grep"),
		strP(`{"pattern":"pub fn deferred","path":"apps/mac/src"}`), boolP(true), nil)
	grep.Output = strP("apps/mac/src/a.rs:12:pub fn deferred()\napps/mac/src/b.rs:44:pub fn deferred()\napps/mac/src/a.rs:90:pub fn deferred()")
	assertSum(grep, "grep", "pub fn deferred in apps/mac/src", "3 matches · 2 files")

	bash := mkToolCall(4, actP(protocol.ToolActionRunCommand), strP("Bash"),
		strP(`{"command":"cargo test -p v-component"}`), boolP(true), nil)
	bash.Output = strP("running 35 tests\ntest result: ok. 35 passed; 0 failed")
	assertSum(bash, "bash", "cargo test -p v-component", "test result: ok. 35 passed; 0 failed")

	mcp := mkToolCall(5, actP(protocol.ToolActionMcp), strP("mcp_vibevalley_issue_get"),
		strP(`{"id":"#447"}`), boolP(true), nil)
	mcp.Output = strP(`{"id":"iss-447","number":447}`)
	assertSum(mcp, "vibevalley_issue_get", "#447", "ok · 29 B")
}

// ---------------------------------------------------------------------------
// tool_preview.go unit tests
// ---------------------------------------------------------------------------

func plainTermLines(lines []protocol.TerminalLine) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = termLinePlainText(l)
	}
	return out
}

func TestToolPreviewEditsAndMultiHunkDiff(t *testing.T) {
	input := `{"file_path":"/repo/src/lib.rs","old_string":"fn a() {\n    1\n}","new_string":"fn a() {\n    2\n}","replace_all":false}`
	p := ToolPreview(strP("Edit"), strP(input), nil, nil)
	if p == nil || p.Kind != protocol.ToolPreviewKindEdit || p.Edit == nil {
		t.Fatalf("expected edit preview, got %+v", p)
	}
	wantPatch := "--- a//repo/src/lib.rs\n+++ b//repo/src/lib.rs\n@@ -1,3 +1,3 @@\n fn a() {\n-    1\n+    2\n }\n"
	if p.Edit.Path != "/repo/src/lib.rs" || p.Edit.Added != 1 || p.Edit.Removed != 1 || p.Edit.Created || p.Edit.Rows != 4 || p.Edit.Patch != wantPatch {
		t.Fatalf("edit = %+v", p.Edit)
	}

	multi := `{"file_path":"src/a.ts","edits":[{"old_string":"const a = 1;","new_string":"const a = 2;"},{"old_string":"b()","new_string":"b();\nc();","replace_all":true}]}`
	mp := ToolPreview(strP("MultiEdit"), strP(multi), nil, nil)
	if mp == nil || mp.Kind != protocol.ToolPreviewKindEdit || mp.Edit.Added != 3 || mp.Edit.Removed != 2 {
		t.Fatalf("multi = %+v", mp)
	}
	var hunks []string
	for _, l := range rustLines(mp.Edit.Patch) {
		if strings.HasPrefix(l, "@@") {
			hunks = append(hunks, l)
		}
	}
	if !reflect.DeepEqual(hunks, []string{"@@ -1,1 +1,1 @@", "@@ -3,1 +3,2 @@"}) {
		t.Fatalf("hunks = %v", hunks)
	}

	// Multi-hunk separation when > 6 equal lines sit between two edits.
	oldBig := "l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nl10\nl11\nl12"
	newBig := "L1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nl10\nl11\nL12"
	bigHunks := diffHunks(oldBig, newBig, 1, 1)
	if len(bigHunks) != 2 {
		t.Fatalf("expected 2 separated hunks, got %d", len(bigHunks))
	}

	writeIn := `{"file_path":"notes/todo.md","content":"# Todo\n\n- one\n"}`
	wp := ToolPreview(strP("Write"), strP(writeIn), nil, nil)
	wantWritePatch := "--- /dev/null\n+++ b/notes/todo.md\n@@ -0,0 +1,3 @@\n+# Todo\n+\n+- one\n"
	if wp == nil || wp.Kind != protocol.ToolPreviewKindEdit || wp.Edit.Added != 3 || wp.Edit.Removed != 0 || !wp.Edit.Created || wp.Edit.Patch != wantWritePatch {
		t.Fatalf("write = %+v", wp)
	}
}

func TestToolPreviewCommandsAndTerminalLines(t *testing.T) {
	input := `{"command":"cargo test -p demo","description":"Run tests","timeout":120000}`
	output := "\x1b[1m\x1b[32m   Compiling\x1b[0m demo v0.1.0\n\x1b[31merror\x1b[0m: test failed\nExit code 101"
	p := ToolPreview(strP("Bash"), strP(input), strP(output), boolP(false))
	if p == nil || p.Kind != protocol.ToolPreviewKindCommand || p.Command == nil {
		t.Fatalf("expected command preview")
	}
	c := p.Command
	if c.Command != "cargo test -p demo" || c.Description == nil || *c.Description != "Run tests" ||
		c.ExitCode == nil || *c.ExitCode != 101 || c.HiddenLines != 0 {
		t.Fatalf("cmd = %+v", c)
	}
	if !reflect.DeepEqual(plainTermLines(c.Output), []string{"   Compiling demo v0.1.0", "error: test failed"}) {
		t.Fatalf("plain = %v", plainTermLines(c.Output))
	}
	sp0 := c.Output[0].Spans[0]
	if sp0.Text != "   Compiling" || sp0.Color == nil || *sp0.Color != protocol.TerminalColorGreen || !sp0.Bold || sp0.Dim {
		t.Fatalf("sp0 = %+v", sp0)
	}
	if c.Output[1].Spans[0].Color == nil || *c.Output[1].Spans[0].Color != protocol.TerminalColorRed || c.Output[1].Spans[1].Color != nil {
		t.Fatalf("line1 spans = %+v", c.Output[1].Spans)
	}

	p2 := ToolPreview(strP("Bash"), strP(`{"command":"npm install"}`), strP("10%\r50%\r100%\ndone\n\n"), boolP(true))
	if p2.Command.ExitCode == nil || *p2.Command.ExitCode != 0 || !reflect.DeepEqual(plainTermLines(p2.Command.Output), []string{"100%", "done"}) {
		t.Fatalf("p2 = %+v", p2.Command)
	}

	bg := ToolPreview(strP("Bash"), strP(`{"command":"npm run dev","run_in_background":true}`), strP("Command running in background with ID: bash_3"), boolP(true))
	if !bg.Command.Background || bg.Command.Shell == nil || *bg.Command.Shell != "bash_3" || bg.Command.ExitCode != nil {
		t.Fatalf("bg = %+v", bg.Command)
	}
	sh := ToolPreview(strP("BashOutput"), strP(`{"bash_id":"bash_3"}`), strP("ready on :3000"), boolP(true))
	if sh.Command.Shell == nil || *sh.Command.Shell != "bash_3" || sh.Command.Command != "" {
		t.Fatalf("sh = %+v", sh.Command)
	}

	diffRaw := " a.rs | 2 +-\n 1 file changed\ndiff --git a/a.rs b/a.rs\nindex 1..2 100644\n--- a/a.rs\n+++ b/a.rs\n@@ -1,2 +1,2 @@ fn x\n keep\n-old\n+new\n"
	dLines, _ := TerminalLines(diffRaw, CommandOutputLines)
	if len(dLines) != 10 || dLines[0].Spans[0].Bold || !dLines[2].Spans[0].Bold ||
		dLines[6].Spans[0].Color == nil || *dLines[6].Spans[0].Color != protocol.TerminalColorCyan ||
		dLines[8].Spans[0].Color == nil || *dLines[8].Spans[0].Color != protocol.TerminalColorRed ||
		dLines[9].Spans[0].Color == nil || *dLines[9].Spans[0].Color != protocol.TerminalColorGreen {
		t.Fatalf("diff colors = %+v", dLines)
	}
	coloured := "\x1b[32m+new\x1b[0m\ndiff --git a/a b/a\n-old\n"
	cLines, _ := TerminalLines(coloured, CommandOutputLines)
	if cLines[2].Spans[0].Color != nil {
		t.Fatalf("already-coloured output should not be repainted")
	}

	var longBuf strings.Builder
	for i := 0; i < 450; i++ {
		longBuf.WriteString(fmt.Sprintf("line %d\n", i))
	}
	lLines, hidden := TerminalLines(longBuf.String(), CommandOutputLines)
	if len(lLines) != 400 || hidden != 50 || plainTermLines(lLines[:1])[0] != "line 50" {
		t.Fatalf("tail len=%d hidden=%d first=%q", len(lLines), hidden, plainTermLines(lLines[:1])[0])
	}
}

func TestToolPreviewPlansWebMcpPermissionsAndCodePrep(t *testing.T) {
	planIn := strP(`{"plan":"# Plan\n\n1. Write hello.txt","planFilePath":"/x.md"}`)
	if w := ToolPreview(strP("ExitPlanMode"), planIn, nil, nil); w == nil || w.Plan.Outcome != protocol.PlanOutcomeWaiting {
		t.Fatalf("waiting plan = %+v", w)
	}
	if a := ToolPreview(strP("ExitPlanMode"), planIn, strP("User has approved your plan."), boolP(true)); a == nil || a.Plan.Outcome != protocol.PlanOutcomeApproved || a.Plan.Feedback != nil {
		t.Fatalf("approved plan = %+v", a)
	}
	kept := ToolPreview(strP("ExitPlanMode"), planIn, strP("Error: also add bye.txt"), boolP(false))
	if kept == nil || kept.Plan.Outcome != protocol.PlanOutcomeKeptPlanning || kept.Plan.Feedback == nil || *kept.Plan.Feedback != "also add bye.txt" {
		t.Fatalf("kept plan = %+v", kept)
	}

	fetched := ToolPreview(strP("WebFetch"), strP(`{"url":"https://example.com","prompt":"title?"}`), strP("Example Domain\n"), boolP(true))
	if fetched == nil || fetched.Kind != protocol.ToolPreviewKindWeb || fetched.Web.Url == nil || *fetched.Web.Url != "https://example.com" ||
		fetched.Web.Excerpt == nil || *fetched.Web.Excerpt != "Example Domain" {
		t.Fatalf("fetched = %+v", fetched)
	}
	mcp := ToolPreview(strP("mcp__vibevalley__vv_issue_get"), strP(`{"id":"263"}`), nil, nil)
	if mcp == nil || mcp.Kind != protocol.ToolPreviewKindMcp || mcp.Mcp.Server != "vibevalley" || mcp.Mcp.Tool != "vv_issue_get" || len(mcp.Mcp.Fields) != 1 {
		t.Fatalf("mcp = %+v", mcp)
	}
	if ToolPreview(strP("Grep"), strP(`{"pattern":"x"}`), nil, nil) != nil {
		t.Fatalf("expected nil for Grep")
	}

	if perm := PermissionPreview("Read", strP(`{"file_path":"/etc/hosts","offset":10}`)); perm == nil || perm.Kind != protocol.ToolPreviewKindRead ||
		perm.Read.Path != "/etc/hosts" || perm.Read.Line == nil || *perm.Read.Line != 10 {
		t.Fatalf("read perm = %+v", perm)
	}
	webPerm := PermissionPreview("WebFetch", strP(`{"url":"https://example.com","prompt":"summarize"}`))
	if webPerm == nil || webPerm.Kind != protocol.ToolPreviewKindFields || len(webPerm.Fields.Fields) != 2 ||
		webPerm.Fields.Fields[0].Key != "prompt" || webPerm.Fields.Fields[1].Key != "url" {
		t.Fatalf("web perm = %+v", webPerm)
	}
	if PermissionPreview("WebFetch", strP("not json")) != nil {
		t.Fatalf("expected nil for non-json perm")
	}

	fields, ok := ParseCompactInputFields(`{"path":"src/lib.rs","limit":50,"ok":true}`)
	if !ok || len(fields) != 3 {
		t.Fatalf("compact fields = %v, %v", fields, ok)
	}
	if _, ok := ParseCompactInputFields(`{"nested":{"a":1}}`); ok {
		t.Fatalf("expected false for nested")
	}
	if _, ok := ParseCompactInputFields(`{"multi":"a\nb"}`); ok {
		t.Fatalf("expected false for multiline")
	}

	prep := PrepareToolOutputCode("Showing lines 1-2 of 10\n1: fn main() {}\n2: // ok", "Read src/main.rs", nil)
	if prep == nil || prep.Meta == nil || *prep.Meta != "Showing lines 1-2 of 10" ||
		prep.Language == nil || *prep.Language != "rust" || prep.Code != "fn main() {}\n// ok" {
		t.Fatalf("prep = %+v", prep)
	}
	jsonOut := PrepareToolOutputCode(`{"ok": true}`, "Run check", nil)
	if jsonOut == nil || jsonOut.Language == nil || *jsonOut.Language != "json" {
		t.Fatalf("jsonOut = %+v", jsonOut)
	}
	if PrepareToolOutputCode("plain text output", "Run check", nil) != nil {
		t.Fatalf("expected nil for plain output")
	}
}

// ---------------------------------------------------------------------------
// chat_blocks.go unit tests
// ---------------------------------------------------------------------------

func TestLowerDocFences(t *testing.T) {
	text := "本周进度：\n```kpi\n{\"items\":[{\"label\":\"完成\",\"value\":12,\"delta\":\"+3\"},{\"label\":\"阻塞\",\"value\":\"1\"}]}\n```\n```callout\n{\"tone\":\"warn\",\"title\":\"等你拍板\",\"text\":\"#12 要不要合\"}\n```\n"
	out := LowerDocFences(text)
	if strings.Contains(out, "```") {
		t.Fatalf("unexpected fence left: %s", out)
	}
	if !strings.Contains(out, "| 完成 | **12** (+3) |") {
		t.Fatalf("missing kpi row: %s", out)
	}
	if !strings.Contains(out, "> [!WARNING]\n> **等你拍板**\n> #12 要不要合") {
		t.Fatalf("missing callout: %s", out)
	}

	mixed := "```chart\n{\"type\":\"bar\"}\n```\n```rust\nlet kpi = 1;\n```\n```kpi\nnot json\n```\n"
	out2 := LowerDocFences(mixed)
	if !strings.HasPrefix(out2, "```chart\n{\"type\":\"bar\"}\n```\n```rust\nlet kpi = 1;\n```\n") || !strings.HasSuffix(out2, "not json\n") {
		t.Fatalf("mixed out = %q", out2)
	}
	if LowerDocFences("plain") != "plain" {
		t.Fatalf("plain mismatch")
	}
	for _, f := range ChatFences {
		if slices.Contains(DocOnlyFences, f) {
			t.Fatalf("overlap fence %q", f)
		}
	}
}

// ---------------------------------------------------------------------------
// chat_watch.go deterministic LCG tests & golden parity tests
// ---------------------------------------------------------------------------

type testLCG struct {
	state uint64
}

func (l *testLCG) below(n uint64) uint64 {
	l.state = l.state*6_364_136_223_846_793_005 + 1_442_695_040_888_963_407
	return (l.state >> 33) % n
}

var watchTestTypes = [9]protocol.SessionEventType{
	protocol.SessionEventTypeUserMessage,
	protocol.SessionEventTypeAssistantMessage,
	protocol.SessionEventTypeAssistantThinking,
	protocol.SessionEventTypeToolCall,
	protocol.SessionEventTypeToolResult,
	protocol.SessionEventTypeRunStart,
	protocol.SessionEventTypeRunEnd,
	protocol.SessionEventTypeMemoryRecalled,
	protocol.SessionEventTypePermissionRequest,
}

func watchTestEvent(seq, rev int64, typ protocol.SessionEventType) protocol.SessionEvent {
	return protocol.NewSessionEvent(seq, rev, 1_700_000_000_000+seq*1_000, typ, fmt.Sprintf("%d.%d", seq, rev))
}

func watchArriving(rng *testLCG, nextSeq *int64, kept []protocol.SessionEvent) protocol.SessionEvent {
	roll := rng.below(10)
	if roll < 2 && len(kept) > 0 {
		old := kept[int(rng.below(uint64(len(kept))))]
		again := cloneSessionEvent(old)
		again.Revision++
		again.Text = fmt.Sprintf("%d.%d", again.Seq, again.Revision)
		if again.Type == protocol.SessionEventTypeToolCall {
			again.Input = strP(fmt.Sprintf(`{"command":"echo %d"}`, again.Revision))
		}
		return again
	}
	seq := *nextSeq
	if roll == 2 && *nextSeq > 3 {
		seq = *nextSeq - 2 - int64(rng.below(2))
	} else {
		*nextSeq++
	}
	typ := watchTestTypes[int(rng.below(uint64(len(watchTestTypes))))]
	e := watchTestEvent(seq, 1, typ)
	if e.Type == protocol.SessionEventTypeToolResult {
		for i := len(kept) - 1; i >= 0; i-- {
			if kept[i].Type == protocol.SessionEventTypeToolCall {
				c := kept[i].Seq
				e.Call = &c
				break
			}
		}
		e.Output = strP(fmt.Sprintf("out %d", seq))
		e.Ok = boolP(rng.below(2) == 0)
	}
	if rng.below(4) == 0 && e.Type == protocol.SessionEventTypeLlmUsage {
		e.Tokens = &protocol.EventTokens{
			Input:     100 + seq,
			Output:    10,
			CacheRead: 50,
		}
	}
	return e
}

func watchArrivingWithSubagents(rng *testLCG, nextSeq *int64, kept []protocol.SessionEvent) protocol.SessionEvent {
	e := watchArriving(rng, nextSeq, kept)
	if e.Revision > 1 {
		return e
	}
	if e.Type == protocol.SessionEventTypeToolCall && rng.below(3) == 0 {
		e.Tool = strP("Task")
	}
	var calls []int64
	for i := range kept {
		if kept[i].Type == protocol.SessionEventTypeToolCall && kept[i].Tool != nil && *kept[i].Tool == "Task" && kept[i].Seq < e.Seq {
			calls = append(calls, kept[i].Seq)
		}
	}
	if len(calls) > 0 && rng.below(2) == 0 {
		c := calls[int(rng.below(uint64(len(calls))))]
		e.Under = &c
	}
	return e
}

func TestChatWatchFoldMatchesFullProjection(t *testing.T) {
	for seed := uint64(0); seed < 200; seed++ {
		rng := testLCG{state: seed}
		limit := 8 + int(rng.below(30))
		nextSeq := int64(1)
		var kept []protocol.SessionEvent
		initN := int(rng.below(12))
		for i := 0; i < initN; i++ {
			e := watchArriving(&rng, &nextSeq, kept)
			kept = MergeSteps(kept, []protocol.SessionEvent{e}, &limit, true)
		}
		watch := NewChatWatch(kept, nil, limit, 200_000)
		client := cloneProjection(watch.Projection())
		for step := 0; step < 60; step++ {
			e := watchArriving(&rng, &nextSeq, kept)
			kept = MergeSteps(kept, []protocol.SessionEvent{e}, &limit, true)
			delta := watch.Apply(&e, nil)
			ApplyChatDelta(&client, delta)
			if !reflect.DeepEqual(watch.Events(), kept) {
				t.Fatalf("seed %d step %d: kept events mismatch", seed, step)
			}
			truth := ProjectChatSession(kept, nil, 200_000)
			if !reflect.DeepEqual(*watch.Projection(), truth) && canonicalJSON(t, watch.Projection()) != canonicalJSON(t, truth) {
				t.Fatalf("seed %d step %d: server projection mismatch", seed, step)
			}
			if !reflect.DeepEqual(client, truth) && canonicalJSON(t, client) != canonicalJSON(t, truth) {
				t.Fatalf("seed %d step %d: client fold mismatch", seed, step)
			}
		}
		truth := ProjectChatSession(kept, nil, 200_000)
		truthJSON := canonicalJSON(t, truth)
		if canonicalJSON(t, watch.Projection()) != truthJSON || canonicalJSON(t, client) != truthJSON {
			t.Fatalf("seed %d final: canonical JSON mismatch", seed)
		}
	}
}

func TestChatWatchFoldWithSubagentGroups(t *testing.T) {
	for seed := uint64(0); seed < 1500; seed++ {
		rng := testLCG{state: seed}
		limit := 8 + int(rng.below(30))
		nextSeq := int64(1)
		var kept []protocol.SessionEvent
		initN := int(rng.below(12))
		for i := 0; i < initN; i++ {
			e := watchArrivingWithSubagents(&rng, &nextSeq, kept)
			kept = MergeSteps(kept, []protocol.SessionEvent{e}, &limit, true)
		}
		watch := NewChatWatch(kept, nil, limit, 200_000)
		client := cloneProjection(watch.Projection())
		for step := 0; step < 60; step++ {
			e := watchArrivingWithSubagents(&rng, &nextSeq, kept)
			kept = MergeSteps(kept, []protocol.SessionEvent{e}, &limit, true)
			ApplyChatDelta(&client, watch.Apply(&e, nil))
			truth := ProjectChatSession(kept, nil, 200_000)
			if !reflect.DeepEqual(*watch.Projection(), truth) {
				t.Fatalf("seed %d step %d: server subagent projection mismatch", seed, step)
			}
			if !reflect.DeepEqual(client, truth) {
				t.Fatalf("seed %d step %d: client subagent fold mismatch", seed, step)
			}
		}
	}
}

func TestChatWatchResultMovedAndAppendedTail(t *testing.T) {
	call := func(seq int64) protocol.SessionEvent {
		return watchTestEvent(seq, 1, protocol.SessionEventTypeToolCall)
	}
	res := func(seq, to int64) protocol.SessionEvent {
		e := watchTestEvent(seq, 1, protocol.SessionEventTypeToolResult)
		e.Call = &to
		e.Output = strP("out")
		e.Ok = boolP(true)
		return e
	}
	watch := NewChatWatch([]protocol.SessionEvent{call(1), call(2), res(3, 1)}, nil, 240, 200_000)
	client := cloneProjection(watch.Projection())
	moved := res(3, 2)
	ApplyChatDelta(&client, watch.Apply(&moved, nil))
	truth := ProjectChatSession([]protocol.SessionEvent{call(1), call(2), moved}, nil, 200_000)
	if !reflect.DeepEqual(*watch.Projection(), truth) || !reflect.DeepEqual(client, truth) || truth.VisibleSteps[0].Output != nil {
		t.Fatalf("moved result mismatch")
	}

	events := make([]protocol.SessionEvent, 50)
	for i := 0; i < 50; i++ {
		events[i] = watchTestEvent(int64(i+1), 1, protocol.SessionEventTypeAssistantMessage)
	}
	w2 := NewChatWatch(events, nil, 240, 200_000)
	ev51 := watchTestEvent(51, 1, protocol.SessionEventTypeAssistantMessage)
	delta := w2.Apply(&ev51, nil)
	if delta.Visible.From != 50 || len(delta.Visible.Steps) != 1 ||
		delta.Feed.From != 49 || len(delta.Feed.Items) != 2 ||
		delta.Tools.From != 0 || len(delta.Tools.Entries) != 0 {
		t.Fatalf("tail delta = %+v", delta)
	}
}

func TestGoldenChatWatchParity(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "tests", "compat", "fixtures", "protocol", "chat_watch.json")
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read %s: %v", goldenPath, err)
	}

	type chatWatchGolden struct {
		Snapshot protocol.ChatSessionProjection `json:"snapshot"`
		Deltas   []protocol.ChatProjectionDelta `json:"deltas"`
		Final    protocol.ChatSessionProjection `json:"final"`
	}
	var golden chatWatchGolden
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("unmarshal golden: %v", err)
	}

	// 1. Client-side delta fold parity: applying all golden deltas to snapshot reaches exact golden final.
	replayed := cloneProjection(&golden.Snapshot)
	for _, d := range golden.Deltas {
		ApplyChatDelta(&replayed, d)
	}
	if canonicalJSON(t, replayed) != canonicalJSON(t, golden.Final) {
		t.Fatalf("client delta replay did not match golden final")
	}

	// 2. Full server-side generator parity (exact same LCG(7) stream as crates/core/src/chat_watch.rs).
	rng := testLCG{state: 7}
	nextSeq := int64(1)
	var kept []protocol.SessionEvent
	lim := 240
	for i := 0; i < 6; i++ {
		e := watchArriving(&rng, &nextSeq, kept)
		kept = MergeSteps(kept, []protocol.SessionEvent{e}, &lim, true)
	}
	watch := NewChatWatch(kept, nil, 240, 200_000)
	snapshot := cloneProjection(watch.Projection())
	deltas := make([]protocol.ChatProjectionDelta, 0, 40)
	for i := 0; i < 40; i++ {
		e := watchArriving(&rng, &nextSeq, kept)
		kept = MergeSteps(kept, []protocol.SessionEvent{e}, &lim, true)
		deltas = append(deltas, watch.Apply(&e, nil))
	}
	produced := chatWatchGolden{
		Snapshot: snapshot,
		Deltas:   deltas,
		Final:    *watch.Projection(),
	}
	var expectedVal any
	if err := json.Unmarshal(raw, &expectedVal); err != nil {
		t.Fatalf("unmarshal expected raw: %v", err)
	}
	if got, want := canonicalJSON(t, produced), canonicalJSON(t, expectedVal); got != want {
		t.Fatalf("produced chat_watch golden differs from Rust golden!\ngot:  %s\nwant: %s", got[:min(len(got), 400)], want[:min(len(want), 400)])
	}
}

func TestGoldenSessionEventsParity(t *testing.T) {
	goldenPath := filepath.Join("..", "..", "tests", "compat", "fixtures", "protocol", "session_events.json")
	raw, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read %s: %v", goldenPath, err)
	}
	var events []protocol.SessionEvent
	if err := json.Unmarshal(raw, &events); err != nil {
		t.Fatalf("unmarshal session_events.json: %v", err)
	}
	if len(events) == 0 {
		t.Fatalf("expected non-empty session_events.json")
	}

	// Merge through MergeSteps (the fixture includes seq 1 rev 2 at the end overriding seq 1 rev 1).
	merged := MergeSteps(nil, events, intP(DefaultStepLimit), true)
	if merged[0].Seq != 1 || merged[0].Revision != 2 || merged[0].Type != protocol.SessionEventTypeRunError {
		t.Fatalf("expected seq 1 rev 2 run/error after merge, got %+v", merged[0])
	}

	// Fold through ChatWatch event-by-event and compare against full ProjectChatSession.
	watch := NewChatWatch(nil, nil, DefaultStepLimit, 200_000)
	client := cloneProjection(watch.Projection())
	var acc []protocol.SessionEvent
	for i := range events {
		acc = MergeSteps(acc, events[i:i+1], intP(DefaultStepLimit), true)
		delta := watch.Apply(&events[i], nil)
		ApplyChatDelta(&client, delta)
		truth := ProjectChatSession(acc, nil, 200_000)
		if canonicalJSON(t, watch.Projection()) != canonicalJSON(t, truth) {
			t.Fatalf("event %d: ChatWatch projection diverged from ProjectChatSession", i)
		}
		if canonicalJSON(t, client) != canonicalJSON(t, truth) {
			t.Fatalf("event %d: client fold diverged from ProjectChatSession", i)
		}
	}

	// Project full trajectory over merged session events.
	endMs := merged[len(merged)-1].Time
	proj := ProjectTrajectory(merged, endMs)
	if proj.Summary.Runs != 3 {
		// seq 1 (no run), run-1, run-3
		t.Fatalf("expected 3 runs, got %d", proj.Summary.Runs)
	}
	if proj.Summary.Input != 18400 || proj.Summary.CacheRead != 12100 || proj.Summary.Output != 2300 {
		t.Fatalf("unexpected token summary: %+v", proj.Summary)
	}
	if proj.Telemetry.InputTokens != 18400 || proj.Telemetry.CacheReadTokens != 12100 ||
		proj.Telemetry.OutputTokens != 2300 || proj.Telemetry.LlmRetries != 1 || proj.Telemetry.RunErrors != 2 {
		t.Fatalf("unexpected trajectory telemetry: %+v", proj.Telemetry)
	}
	if len(proj.StepMeta) != len(proj.Shown) {
		t.Fatalf("stepMeta len %d != shown len %d", len(proj.StepMeta), len(proj.Shown))
	}
	if proj.Waterfall.Runs == nil || len(proj.Waterfall.Runs) != 3 {
		t.Fatalf("unexpected waterfall runs: %+v", proj.Waterfall.Runs)
	}
}

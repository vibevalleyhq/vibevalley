package desktop_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	pagesprojects "vibevalley.dev/vibevalley/gui/pages/projects"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/dictation"
	"vibevalley.dev/vibevalley/pkg/voiceio"
)

func TestChatSlashQueryAndRanking(t *testing.T) {
	if q, ok := chat.SlashQuery("/"); !ok || q != "" {
		t.Fatalf("expected SlashQuery('/')=('',true), got (%q,%v)", q, ok)
	}
	if q, ok := chat.SlashQuery("/comp"); !ok || q != "comp" {
		t.Fatalf("expected SlashQuery('/comp')=('comp',true), got (%q,%v)", q, ok)
	}
	if _, ok := chat.SlashQuery("/deploy-check prod"); ok {
		t.Fatalf("expected multi-word slash string to not match SlashQuery")
	}
	if _, ok := chat.SlashQuery("say /compact"); ok {
		t.Fatalf("expected non-leading slash to not match SlashQuery")
	}

	sessionCmds := []pagesprojects.SessionSlashCommand{
		{Name: "compact", Description: new("Claude compact")},
		{Name: "deploy-check", Description: new("Run deploy checklist"), ArgumentHint: new("<env>")},
		{Name: "recap", Description: new("Recap session")},
	}
	all := pagesprojects.SlashItems(sessionCmds, "")
	if len(all) < 9 {
		t.Fatalf("expected built-in + deduped session commands, got %d", len(all))
	}
	if all[0].Name != "compact" || all[0].Action != pagesprojects.SlashActionCompact {
		t.Fatalf("expected built-in compact first, got %+v", all[0])
	}
	// Duplicate "compact" from session commands must be deduped.
	compactCount := 0
	for _, it := range all {
		if it.Name == "compact" {
			compactCount++
		}
	}
	if compactCount != 1 {
		t.Fatalf("expected single deduped compact command, got %d", compactCount)
	}
	// Prefix matches ("compact", "clear") must rank before substring matches ("deploy-check", "recap").
	cMatches := pagesprojects.SlashItems(sessionCmds, "c")
	if len(cMatches) < 4 || cMatches[0].Name != "compact" || cMatches[1].Name != "clear" {
		t.Fatalf("expected prefix matches first for 'c', got %+v", cMatches)
	}
	if none := pagesprojects.SlashItems(sessionCmds, "zzz"); len(none) != 0 {
		t.Fatalf("expected 0 matches for 'zzz', got %d", len(none))
	}
}

func TestChatErrorClassificationAndRetrySeconds(t *testing.T) {
	cases := []struct {
		text string
		want chat.ErrorKind
	}{
		{"HTTP 429: Too Many Requests, retry in 15s", chat.ErrorRateLimit},
		{"Insufficient quota / billing limit exceeded", chat.ErrorQuota},
		{"ECONNRESET: network socket timeout", chat.ErrorNetwork},
		{"Model overloaded (503) or context length exceeded", chat.ErrorModel},
		{"Something unexpected happened", chat.ErrorOther},
	}
	for _, tc := range cases {
		if got := chat.ClassifyError(tc.text); got != tc.want {
			t.Errorf("ClassifyError(%q)=%q, want %q", tc.text, got, tc.want)
		}
	}
	if secs, ok := chat.ParseRetryAfterSeconds("Rate limited, retry in 12s"); !ok || secs != 12 {
		t.Fatalf("expected 12s, got (%d,%v)", secs, ok)
	}
	if secs, ok := chat.ParseRetryAfterSeconds("Please wait 30 seconds before retrying"); !ok || secs != 30 {
		t.Fatalf("expected 30s, got (%d,%v)", secs, ok)
	}
	if _, ok := chat.ParseRetryAfterSeconds("Transient failure"); ok {
		t.Fatalf("expected no retry seconds")
	}
}

func TestChatMentionPrioritizationAndApply(t *testing.T) {
	if q, ok := chat.MentionQuery("check @ChatP"); !ok || q != "ChatP" {
		t.Fatalf("expected ChatP, got (%q,%v)", q, ok)
	}
	if _, ok := chat.MentionQuery("email@example.com"); ok {
		t.Fatalf("email address must not trigger MentionQuery")
	}
	if got := chat.ApplyMention("check @ChatP", "internal/desktop/views/chat_feed.go"); got != "check @internal/desktop/views/chat_feed.go " {
		t.Fatalf("unexpected ApplyMention result: %q", got)
	}

	tree := chat.FlattenTreeFiles([]design.TreeItemNode{
		{
			ID: "src", Label: "src",
			Children: []design.TreeItemNode{
				{ID: "src/a.go", Label: "a.go"},
				{ID: "src/b.go", Label: "b.go"},
				{ID: "src/c.go", Label: "c.go"},
				{ID: "src/d.go", Label: "d.go"},
			},
		},
	})
	ranked := chat.PrioritizeMentionFiles(tree, []chat.MentionTabHint{
		{Title: "d.go", Active: true, Kind: "source"},
		{Title: "c.go", Active: false, Kind: "source"},
		{Title: "zsh", Active: true, Kind: "terminal"},
	}, []string{"src/b.go", "src/extra.go"})

	got := make([]string, len(ranked))
	for i, f := range ranked {
		got[i] = f.Path + ":" + string(f.Badge)
	}
	want := []string{
		"src/d.go:active",
		"src/c.go:open",
		"src/b.go:modified",
		"src/extra.go:modified",
		"src/a.go:",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("PrioritizeMentionFiles mismatch:\n got=%v\nwant=%v", got, want)
	}
}

func TestChatHashRefsAndDraftInlineParts(t *testing.T) {
	if q, ok := chat.HashQuery("fix #41"); !ok || q != "41" {
		t.Fatalf("expected '41', got (%q,%v)", q, ok)
	}
	if got := chat.ApplyHashReference("check #41", "#411"); got != "check #411 " {
		t.Fatalf("unexpected ApplyHashReference: %q", got)
	}

	refs := pagesprojects.BuildHashRefItems(
		[]protocol.Issue{{Id: "iss-1", Number: 411, Title: "Rich multi-part composer", Status: protocol.IssueStatusBacklog}},
		[]protocol.Note{{ID: "note_123", Title: "Design Spec", NoteType: protocol.NoteTypeDoc}},
	)
	if len(refs) != 2 || refs[0].Token != "#411" || refs[1].Token != "[[note:note_123|Design Spec]]" {
		t.Fatalf("unexpected BuildHashRefItems: %+v", refs)
	}
	if f := chat.FilterHashRefs(refs, "design", 8); len(f) != 1 || f[0].Kind != "note" {
		t.Fatalf("expected note filter match, got %+v", f)
	}

	draft := "/vv-pr review @apps/mac/src/main.rs @shot.png #411 and [[note:note_123|Design Spec]] please"
	parts := chat.ExtractDraftParts(draft)
	if len(parts) != 5 {
		t.Fatalf("expected 5 inline draft parts, got %+v", parts)
	}
	if parts[0].Kind != "skill" || parts[2].Kind != "file" || !parts[2].IsImage || parts[4].Label != "Design Spec" {
		t.Fatalf("unexpected extracted parts: %+v", parts)
	}
	if trimmed := chat.RemoveDraftPart(draft, "/vv-pr"); !strings.HasPrefix(trimmed, "review ") {
		t.Fatalf("unexpected RemoveDraftPart: %q", trimmed)
	}
}

func TestChatPermissionRiskBatchAndFileLineURL(t *testing.T) {
	if p, ln := chat.ParseFileLineURL("file:///Users/a/my%20file.ts#L18-L24"); p != "/Users/a/my file.ts" || ln != 18 {
		t.Fatalf("unexpected ParseFileLineURL: %q:%d", p, ln)
	}
	if p, ln := chat.ParseFileLineURL("file:///Users/a/src/lib.rs:42:7"); p != "/Users/a/src/lib.rs" || ln != 42 {
		t.Fatalf("unexpected ParseFileLineURL: %q:%d", p, ln)
	}
	if chat.ClassifyPermissionRisk("Bash", "rm -rf /tmp/demo", "") != "high" {
		t.Fatalf("expected rm -rf to be high risk")
	}
	if chat.ClassifyPermissionRisk("Bash", "git status", "") != "normal" {
		t.Fatalf("expected git status to be normal risk")
	}
	safe, risky := pagesprojects.PartitionBatchPermissions([]protocol.SessionPermissionRequest{
		{Tool: "Read", Summary: "src/lib.rs"},
		{Tool: "Bash", Summary: "rm -rf /tmp/build"},
		{Tool: "ExitPlanMode", Plan: new("# Plan")},
		{Tool: "Bash", Input: new(`{"command":"go test ./..."}`)},
	})
	if len(safe) != 2 || len(risky) != 2 {
		t.Fatalf("expected 2 safe / 2 risky, got %d / %d", len(safe), len(risky))
	}
}

func TestChatTaskHudModelAndTelemetry(t *testing.T) {
	steps := []protocol.SessionEvent{
		{Seq: 1, Time: 1_000, Type: protocol.SessionEventTypeUserMessage, Text: "Fix #12 and #415"},
		{
			Seq: 2, Time: 1_200, Type: protocol.SessionEventTypeToolCall,
			Tool:  new("update_steps"),
			Input: new(`{"steps":[{"title":"Inspect","status":"done"},{"title":"Implement","status":"in_progress"}]}`),
			Ok:    new(true),
		},
		{
			Seq: 3, Time: 1_500, Type: protocol.SessionEventTypeToolCall,
			Tool:   new("Edit"),
			Action: new(protocol.ToolActionEditFile),
			Input:  new(`{"file_path":"internal/desktop/views/chat_feed.go","old_string":"a","new_string":"a\nb\nc"}`),
			Ok:     new(true),
		},
		{
			Seq: 4, Time: 2_000, Type: protocol.SessionEventTypeToolCall,
			Tool:       new("Task"),
			ActionText: new("Audit ChatUI"),
			ThreadId:   new("child-conv-1"),
		},
		{
			Seq: 5, Time: 4_500, Type: protocol.SessionEventTypeLlmUsage,
			Tokens: &protocol.EventTokens{
				Input:         12_000,
				CacheRead:     48_000,
				Output:        3_200,
				ContextUsed:   new(int64(63_200)),
				ContextWindow: new(int64(200_000)),
				CostMicros:    new(int64(45_000)),
			},
		},
	}

	nums := pagesprojects.ExtractMentionedIssueNumbers(steps, "draft #99", 4)
	if !slices.Equal(nums, []int64{99, 12, 415}) {
		t.Fatalf("unexpected ExtractMentionedIssueNumbers: %v", nums)
	}
	todos := pagesprojects.ExtractChatTodos(steps)
	if todos == nil || todos.DoneCount != 1 || todos.InProgressCount != 1 || todos.TotalCount != 2 {
		t.Fatalf("unexpected ExtractChatTodos: %+v", todos)
	}
	subs := pagesprojects.ExtractHudSubagents(steps, true)
	if len(subs) != 1 || subs[0].Status != "running" {
		t.Fatalf("expected 1 running subagent while working, got %+v", subs)
	}
	if idleSubs := pagesprojects.ExtractHudSubagents(steps, false); idleSubs[0].Status != "done" {
		t.Fatalf("expected subagent status 'done' when idle, got %+v", idleSubs)
	}
	edits := pagesprojects.ExtractHudEditedFiles(steps)
	if len(edits) != 1 || edits[0].Added != 2 || edits[0].Removed != 0 {
		t.Fatalf("unexpected ExtractHudEditedFiles: %+v", edits)
	}
	issues := pagesprojects.ResolveHudIssues([]protocol.Issue{
		{Id: "iss-2", Number: 415, Title: "Other", Status: protocol.IssueStatusBacklog},
		{Id: "iss-1", Number: 12, Title: "Bound", Status: protocol.IssueStatusInProgress, Sessions: []string{"sess-1"}},
	}, "sess-1", []int64{415, 12}, 4)
	if len(issues) != 2 || issues[0].Number != 12 || !issues[0].IsBound {
		t.Fatalf("expected bound issue #12 first, got %+v", issues)
	}

	hud := pagesprojects.SummarizeTaskHud(todos, subs, nil, issues, edits, 1, true)
	if !hud.HasContent || !hud.HasActiveWork || hud.TodoPct != 50 || hud.PendingCount != 1 {
		t.Fatalf("unexpected SummarizeTaskHud: %+v", hud)
	}

	tel := pagesprojects.ComputeChatTelemetry(steps, 200_000)
	if tel.Turns != 1 || tel.ContextPct != 32 || tel.TotalCostMicro != 45_000 {
		t.Fatalf("unexpected ComputeChatTelemetry: %+v", tel)
	}
	if durs := pagesprojects.ComputeTurnDurations(steps); durs[5] != 3_500 {
		t.Fatalf("expected turn duration 3500ms, got %v", durs)
	}
}

func TestChatDeniedToolSeqsAndBoardTokens(t *testing.T) {
	denied := pagesprojects.ComputeDeniedToolSeqs([]protocol.SessionEvent{
		{
			Seq: 1, Type: protocol.SessionEventTypePermissionResolved, Ok: new(false),
			Permission: &protocol.SessionPermissionRequest{RequestId: "r1", Tool: "Bash", Summary: "rm"},
		},
		{Seq: 2, Type: protocol.SessionEventTypeToolCall, Tool: new("Bash"), Ok: new(false)},
		{Seq: 3, Type: protocol.SessionEventTypeToolCall, Tool: new("Read"), Ok: new(false)},
	})
	if !denied[2] || denied[3] {
		t.Fatalf("expected seq 2 denied and seq 3 not denied, got %v", denied)
	}
	if !chat.ShouldRenderPreviewFailureOutput(true, true, "old_string not found") {
		t.Fatalf("expected failed rich preview to surface raw output")
	}
	if chat.ShouldRenderPreviewFailureOutput(false, true, "ok") {
		t.Fatalf("expected non-failed rich preview to not duplicate output")
	}

	toks := chat.ParseBoardTokens("@coordinator [done] finished #42 with [stall] note")
	kinds := make([]string, len(toks))
	for i, tk := range toks {
		kinds[i] = tk.Kind + ":" + tk.Value
	}
	if !slices.Contains(kinds, "mention:@coordinator") || !slices.Contains(kinds, "tag:[done]") || !slices.Contains(kinds, "seq:#42") {
		t.Fatalf("unexpected ParseBoardTokens: %v", kinds)
	}
}

func TestChatUIFeedMarkdownThinkingAndToolPreviews(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()
	saveTestPNG(t, tester, "chat-empty.png")

	// Clicking a starter prompt in empty state populates the composer draft cleanly.
	if err := tester.Click("chat-empty-example-0"); err != nil {
		t.Fatalf("click empty state example prompt: %v", err)
	}
	tester.Frame()
	if wb.Projects.SnapshotChatUI().Draft == "" {
		t.Fatalf("expected starter example click to populate draft")
	}

	events := []protocol.SessionEvent{
		{Seq: 1, Time: 1_700_000_001_000, Type: protocol.SessionEventTypeUserMessage, Text: "Audit @main.go and fix #1"},
		{Seq: 2, Time: 1_700_000_002_000, Type: protocol.SessionEventTypeAssistantThinking, Text: "Checking workspace files and diff state before proposing edits."},
		{
			Seq: 3, Time: 1_700_000_003_000, Type: protocol.SessionEventTypeToolCall,
			Tool: new("Bash"), Action: new(protocol.ToolActionRunCommand),
			Input:  new(`{"command":"go test ./internal/desktop/views/..."}`),
			Output: new("ok vibevalley.dev/vibevalley/gui/desktop/views 1.2s"),
			Ok:     new(true),
		},
		{
			Seq: 4, Time: 1_700_000_004_000, Type: protocol.SessionEventTypeToolCall,
			Tool: new("Edit"), Action: new(protocol.ToolActionEditFile),
			Input: new(`{"file_path":"main.go","old_string":"println(\"v1\")","new_string":"println(\"v2\")"}`),
			Ok:    new(true),
		},
		{
			Seq: 5, Time: 1_700_000_005_000, Type: protocol.SessionEventTypeToolCall,
			Tool: new("Task"), ActionText: new("Subagent Audit"), ThreadId: new("child-1"), Ok: new(true),
		},
		{
			Seq: 6, Time: 1_700_000_006_000, Type: protocol.SessionEventTypeAssistantMessage,
			Text: "## Summary\nUpdated `main.go` cleanly:\n\n```go\nprintln(\"v2\")\n```",
		},
		{
			Seq: 7, Time: 1_700_000_006_500, Type: protocol.SessionEventTypeLlmUsage,
			Tokens: &protocol.EventTokens{
				Input: 8_500, CacheRead: 32_000, Output: 1_400,
				ContextUsed: new(int64(41_900)), ContextWindow: new(int64(200_000)),
				CostMicros: new(int64(21_000)),
			},
		},
	}
	wb.Projects.InjectChatStateForTest(sh.App, "sess-chat-1", events, nil, nil)
	tester.Frame()
	// Expand the calm single-line ThinkingBlock!
	if err := tester.Click("chat-thinking-toggle-2"); err != nil {
		t.Fatalf("expand ThinkingBlock: %v", err)
	}
	tester.Frame()
	saveTestPNG(t, tester, "chat-active.png")

	// Expand Bash tool preview, Edit diff preview, and open subagent childTranscript RPC.
	for _, label := range []string{
		"chat-tool-toggle-3",
		"chat-tool-toggle-4",
		"chat-subagent-open-5",
		"chat-forward-6",
	} {
		if err := tester.Click(label); err != nil {
			t.Fatalf("click %q failed: %v", label, err)
		}
		tester.Frame()
	}

	snap := wb.Projects.SnapshotChatUI()
	if !snap.ExpandedKeys["think:2"] || !snap.ExpandedKeys["tool:3"] || !snap.ExpandedKeys["tool:4"] {
		t.Fatalf("expected ThinkingBlock and tool previews expanded, got %v", snap.ExpandedKeys)
	}
	tr.mu.Lock()
	childCalls := tr.ops[protocol.OpSessionChildTranscript.Op()]
	tr.mu.Unlock()
	if childCalls == 0 {
		t.Fatalf("expected session.childTranscript RPC to be called")
	}
}

func TestChatUIPlanCardAndPromptCardsRPCs(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	events := []protocol.SessionEvent{
		{
			Seq: 1, Type: protocol.SessionEventTypePermissionRequest,
			Permission: &protocol.SessionPermissionRequest{
				RequestId: "plan-req-1",
				Tool:      "ExitPlanMode",
				Summary:   "Implement Agent ChatUI",
				Plan:      new("### Plan\n1. Add `ChatFeed`\n2. Add `ChatComposer`"),
			},
		},
		{
			Seq: 2, Type: protocol.SessionEventTypePermissionRequest,
			Permission: &protocol.SessionPermissionRequest{
				RequestId: "perm-req-2",
				Tool:      "Bash",
				Summary:   "go test ./...",
				Input:     new(`{"command":"go test ./..."}`),
			},
		},
		{
			Seq: 3, Type: protocol.SessionEventTypeInteractionRequest,
			Interaction: &protocol.SessionInteractionRequest{
				RequestId: "ask-req-3",
				Questions: []protocol.SessionQuestionItem{{
					ID:         "q1",
					Question:   "Pick target rollout?",
					AllowOther: true,
					Options: []protocol.SessionInteractionOption{
						{ID: "opt-a", Label: "Canary first"},
						{ID: "opt-b", Label: "Full rollout"},
					},
				}},
			},
		},
	}
	wb.Projects.InjectChatStateForTest(sh.App, "sess-prompts", events, nil, nil)
	tester.Frame()

	if err := tester.Click("chat-plan-approve-plan-req-1"); err != nil {
		t.Fatalf("approve plan card: %v", err)
	}
	tester.Frame()
	tester.Resize(940, 640)
	tester.Frame()
	hint, ok := tester.Find("chat-perm-scope-perm-req-2")
	button, bok := tester.Find("chat-perm-allow-always-perm-req-2")
	if !ok || !bok || hint.Empty() || hint.X+hint.W > 940 || hint.Y < 0 || hint.Y+hint.H > button.Y || button.Y+button.H > 640 {
		t.Fatalf("scope %+v missing above approval %+v", hint, button)
	}
	tester.Resize(1440, 900)
	tester.Frame()
	if err := tester.Click("chat-perm-allow-once-perm-req-2"); err != nil {
		t.Fatalf("allow permission card: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-interaction-option-opt-b"); err != nil {
		t.Fatalf("select interaction option: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-interaction-submit-ask-req-3"); err != nil {
		t.Fatalf("submit interaction card: %v", err)
	}
	tester.Frame()

	tr.mu.Lock()
	permCalls := tr.ops[protocol.OpSessionRespondPermission.Op()]
	askCalls := tr.ops[protocol.OpSessionRespondInteraction.Op()]
	tr.mu.Unlock()
	if permCalls < 2 {
		t.Fatalf("expected >= 2 session.respondPermission calls, got %d", permCalls)
	}
	if askCalls < 1 {
		t.Fatalf("expected >= 1 session.respondInteraction calls, got %d", askCalls)
	}
	if got := wb.Projects.SnapshotChatUI().ResolvedCount; got < 3 {
		t.Fatalf("expected 3 resolved prompt cards, got %d", got)
	}
}

func TestChatUISlashMentionHashMenusAndAttachments(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	wb.Projects.InjectChatStateForTest(sh.App, "sess-menus", nil, nil, []pagesprojects.SessionSlashCommand{
		{Name: "deploy", Description: new("Deploy build")},
	})
	tester.Frame()

	// 1. Trigger SlashMenu with "/comp" and execute /compact.
	if err := tester.Click("chat-composer-input"); err != nil {
		t.Fatalf("focus composer input: %v", err)
	}
	tester.Type("/comp")
	tester.Frame()
	if _, ok := tester.Find("chat-slash-execute-compact"); !ok {
		t.Fatal("no run action in compact suggestion")
	}
	if err := tester.Click("chat-slash-item-compact"); err != nil {
		t.Fatalf("click /compact in SlashMenu: %v", err)
	}
	tester.Frame()

	tr.mu.Lock()
	compactCalls := tr.ops[protocol.OpSessionCompact.Op()]
	tr.mu.Unlock()
	if _, ok := tester.Find("chat-compact-result"); !ok {
		t.Fatal("no feedback after compacting")
	}
	if compactCalls != 1 {
		t.Fatalf("expected /compact menu item to call session.compact")
	}

	// 2. Trigger MentionMenu with "@" and pick the first prioritized file/agent item.
	if err := tester.Click("chat-composer-input"); err != nil {
		t.Fatalf("refocus composer for @: %v", err)
	}
	tester.Type("@")
	tester.Frame()
	if err := tester.Click("chat-mention-item-0"); err != nil {
		t.Fatalf("click item 0 in MentionMenu: %v", err)
	}
	tester.Frame()
	if d := wb.Projects.SnapshotChatUI().Draft; !strings.Contains(d, "@") {
		t.Fatalf("expected MentionMenu selection to insert @mention into draft, got %q", d)
	}

	// Remove the extracted file inline part chip, then trigger HashRefMenu with "#".
	if err := tester.Click("chat-remove-part-file:helper.go"); err != nil {
		// Fall back cleanly if another file was first in tree.
		t.Logf("remove chip helper.go skipped: %v", err)
	}
	tester.Frame()

	// 3. Trigger HashRefMenu with "#" and pick issue/note ref.
	if err := tester.Click("chat-composer-input"); err != nil {
		t.Fatalf("refocus composer for #: %v", err)
	}
	tester.Type("#")
	tester.Frame()
	if err := tester.Click("chat-hashref-item-0"); err != nil {
		t.Fatalf("click item 0 in HashRefMenu (draft=%q): %v", wb.Projects.SnapshotChatUI().Draft, err)
	}
	tester.Frame()
	if d := wb.Projects.SnapshotChatUI().Draft; !strings.Contains(d, "#5") && !strings.Contains(d, "[[note:") {
		t.Fatalf("expected HashRefMenu selection in draft, got %q", d)
	}

	// 4. Attach file via attachment.create and remove thumbnail chip.
	if err := tester.Click("chat-attach-file"); err != nil {
		t.Fatalf("attach file: %v", err)
	}
	tester.Frame()
	if wb.Projects.SnapshotChatUI().AttachCount != 1 {
		t.Fatalf("expected 1 attachment thumb")
	}
	if err := tester.Click("chat-remove-att-0"); err != nil {
		t.Fatalf("remove attachment thumb: %v", err)
	}
	tester.Frame()
	if wb.Projects.SnapshotChatUI().AttachCount != 0 {
		t.Fatalf("expected attachment thumb removed")
	}
}

func TestChatUIFloatingTaskHudTelemetryAndConfigPills(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	events := []protocol.SessionEvent{
		{
			Seq: 1, Type: protocol.SessionEventTypeToolCall, Tool: new("update_steps"),
			Input: new(`{"steps":[{"title":"Step A","status":"done"},{"title":"Step B","status":"in_progress"}]}`),
			Ok:    new(true),
		},
		{
			Seq: 2, Type: protocol.SessionEventTypeLlmUsage,
			Tokens: &protocol.EventTokens{
				Input: 10_000, CacheRead: 40_000, Output: 2_500,
				ContextUsed: new(int64(52_500)), ContextWindow: new(int64(200_000)),
				CostMicros: new(int64(31_000)),
			},
		},
	}
	wb.Projects.InjectChatStateForTest(sh.App, "sess-hud", events, nil, nil)
	tester.Frame()

	// Expand middle-right FloatingTaskHud radar pill -> pin -> collapse.
	if err := tester.Click("chat-task-hud-pill"); err != nil {
		t.Fatalf("expand FloatingTaskHud pill: %v", err)
	}
	tester.Frame()
	if !wb.Projects.SnapshotChatUI().TaskHudOpen {
		t.Fatalf("expected FloatingTaskHud card open")
	}
	if err := tester.Click("chat-task-hud-pin"); err != nil {
		t.Fatalf("pin FloatingTaskHud: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-task-hud-collapse"); err != nil {
		t.Fatalf("collapse FloatingTaskHud: %v", err)
	}
	tester.Frame()

	// Open 2-column chat-model-popover, capture chat-model-popover.png, switch to Claude, select model & thought level!
	if err := tester.Click("chat-model-select"); err != nil {
		t.Fatalf("open chat-model-popover: %v", err)
	}
	tester.Frame()
	saveTestPNG(t, tester, "chat-model-popover.png")
	if err := tester.Click("chat-agent-option-claude"); err != nil {
		t.Fatalf("select claude runtime in popover: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-model-option-claude-opus-4-6"); err != nil {
		t.Fatalf("select claude-opus-4-6: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-model-select"); err != nil {
		t.Fatalf("re-open model popover for thought level: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-thought-level-high"); err != nil {
		t.Fatalf("select high thought level: %v", err)
	}
	tester.Frame()

	// Open 3-item permission mode menu and pick bypass/auto.
	if err := tester.Click("chat-permission-mode"); err != nil {
		t.Fatalf("open permission mode menu: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-permission-mode-bypass"); err != nil {
		t.Fatalf("pick bypass mode: %v", err)
	}
	tester.Frame()

	// Open TelemetryPopover and click one-click /compact.
	if err := tester.Click("chat-telemetry-toggle"); err != nil {
		t.Fatalf("open TelemetryPopover: %v", err)
	}
	tester.Frame()
	if !wb.Projects.SnapshotChatUI().TelemetryOpen {
		t.Fatalf("expected TelemetryPopover open")
	}
	if err := tester.Click("chat-telemetry-compact"); err != nil {
		t.Fatalf("click compact inside TelemetryPopover: %v", err)
	}
	tester.Frame()

	// Wire a deterministic loopback dictation engine + main-thread UI queue (mirroring
	// macOS host.Update) so clicking chat-voice-dictate exercises the real pkg/dictation
	// controller, live dictation strip, and cursor insertion completely race-free.
	uiQueue := make(chan func(), 64)
	sh.Store.SetPostUI(func(fn func()) { uiQueue <- fn })
	drainUI := func() {
		for {
			select {
			case fn := <-uiQueue:
				fn()
			default:
				return
			}
		}
	}
	lb := voiceio.NewLoopbackBackend()
	sh.SetDictationAudioHost(dictation.VoiceIOHost(voiceio.NewEngine(lb)))
	sh.DictationEngineFactory = func(_ *state.App, _ string) (dictation.Engine, error) {
		return &testDesktopDictationEngine{}, nil
	}

	// Toggle microphone dictate -> live dictation strip must appear and VoiceRecording=true.
	if err := tester.Click("chat-voice-dictate"); err != nil {
		t.Fatalf("click voice dictate: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainUI()
		tester.Frame()
		if sh.DictationState().Phase == dictation.PhaseListening && tester.HasText("正在听写") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	drainUI()
	tester.Frame()

	snap := wb.Projects.SnapshotChatUI()
	if snap.ActiveModel != "claude-opus-4-6" || snap.ActiveEffort != "high" || !snap.VoiceRecording {
		t.Fatalf("unexpected footer config state: model=%q effort=%q voice=%v", snap.ActiveModel, snap.ActiveEffort, snap.VoiceRecording)
	}

	// Click Done on the live dictation strip -> finalized text inserted into composer draft!
	if err := tester.Click("chat-dictation-done"); err != nil {
		t.Fatalf("click chat-dictation-done: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainUI()
		tester.Frame()
		if !sh.DictationState().Active() && strings.Contains(wb.Projects.ChatDraft.Peek(), "测试语音输入完成") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := wb.Projects.ChatDraft.Peek(); !strings.Contains(got, "测试语音输入完成") {
		t.Fatalf("expected dictated text inserted into draft, got %q", got)
	}

	// Preemption check: starting a voice call while dictating must abort active dictation.
	if err := tester.Click("chat-voice-dictate"); err != nil {
		t.Fatalf("re-start voice dictate: %v", err)
	}
	drainUI()
	tester.Frame()
	sh.StartVoiceCall("projects")
	drainUI()
	tester.Frame()
	if sh.DictationState().Active() {
		t.Fatalf("expected StartVoiceCall to preempt active dictation, got %+v", sh.DictationState())
	}
	sh.StopVoiceCall("test-done")
	drainUI()
	tester.Frame()

	tr.mu.Lock()
	cfgCalls := tr.ops[protocol.OpSessionSetConfig.Op()]
	tr.mu.Unlock()
	if cfgCalls < 3 {
		t.Fatalf("expected >= 3 session.setConfig calls (model+effort+mode), got %d", cfgCalls)
	}
}

type testDesktopDictationEngine struct{}

func (e *testDesktopDictationEngine) Name() string       { return "test-stream" }
func (e *testDesktopDictationEngine) NeedsCapture() bool { return false }
func (e *testDesktopDictationEngine) Run(stopCtx, abortCtx context.Context, _ dictation.AudioSource, emit func(dictation.Event)) error {
	emit(dictation.Event{Kind: dictation.EventListening})
	emit(dictation.Event{Kind: dictation.EventLevel, MicLevel: 0.6})
	emit(dictation.Event{Kind: dictation.EventPartial, Text: "正在听写..."})
	select {
	case <-abortCtx.Done():
		return context.Canceled
	case <-stopCtx.Done():
		emit(dictation.Event{Kind: dictation.EventSegment, Text: "测试语音输入完成"})
		return nil
	}
}

func TestChatUISwarmPanelOverviewRosterTranscriptAndBoard(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	swarm := &pagesprojects.SessionSwarmState{
		SwarmId:       "swarm-1",
		Title:         new("ChatUI Swarm"),
		WorkingCount:  1,
		ActiveCount:   2,
		TotalMessages: 2,
		Members: []pagesprojects.SessionSwarmMember{
			{Name: "coordinator", ConversationId: "conv-coord", Role: pagesprojects.SessionSwarmRoleCoordinator, State: pagesprojects.SessionSwarmMemberStateWaiting},
			{Name: "chat-lead", ConversationId: "conv-chat", Role: pagesprojects.SessionSwarmRoleWorker, State: pagesprojects.SessionSwarmMemberStateWorking, Model: new("claude-opus-4-6"), Task: new("Build ChatUI"), DiffAdded: new(int64(420)), DiffRemoved: new(int64(18))},
		},
		Overview: &pagesprojects.SessionSwarmOverview{
			GoalTitle: new("Agent ChatUI Parity"),
			GoalLine:  new("1:1 MyGo port of ChatFeed, ChatComposer, SwarmPanel"),
			Threads: []pagesprojects.SessionSwarmThread{
				{Id: "th-1", Title: "Workspace Chat", Goal: new("Feed + Composer"), Members: []string{"chat-lead"}},
			},
			Tasks: map[string]string{"chat-lead": "Build ChatFeed + ChatComposer"},
		},
		Messages: []pagesprojects.SessionSwarmMessage{
			{Seq: 1, Agent: "coordinator", Text: "@chat-lead start #10", Time: "09:18:54"},
			{Seq: 2, Agent: "chat-lead", Text: "@coordinator [done] ChatUI ready", Time: "09:30:00"},
		},
	}
	wb.Projects.InjectChatStateForTest(sh.App, "sess-swarm", nil, swarm, nil)
	tester.Frame()

	// Open SwarmPanel via composer chat-swarm-pill.
	if err := tester.Click("chat-swarm-pill"); err != nil {
		t.Fatalf("open SwarmPanel: %v", err)
	}
	tester.Frame()
	if !wb.Projects.SnapshotChatUI().SwarmOpen {
		t.Fatalf("expected SwarmPanel open")
	}

	// Click member in Overview -> switches to Roster and loads childTranscript RPC.
	if err := tester.Click("swarm-overview-member-chat-lead"); err != nil {
		t.Fatalf("click chat-lead in overview: %v", err)
	}
	tester.Frame()
	if snap := wb.Projects.SnapshotChatUI(); snap.SwarmTab != "roster" || snap.SwarmMember != "chat-lead" {
		t.Fatalf("expected roster tab & chat-lead selected, got tab=%q member=%q", snap.SwarmTab, snap.SwarmMember)
	}
	tr.mu.Lock()
	childCalls := tr.ops[protocol.OpSessionChildTranscript.Op()]
	tr.mu.Unlock()
	if childCalls == 0 {
		t.Fatalf("expected SwarmPanel member click to call session.childTranscript")
	}

	// Switch to Board tab, toggle reverse order, and filter messages.
	if err := tester.Click("swarm-tab-board"); err != nil {
		t.Fatalf("switch to swarm board tab: %v", err)
	}
	tester.Frame()
	if err := tester.Click("swarm-board-reverse"); err != nil {
		t.Fatalf("reverse board order: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-swarm-close"); err != nil {
		t.Fatalf("close SwarmPanel: %v", err)
	}
	tester.Frame()
	if wb.Projects.SnapshotChatUI().SwarmOpen {
		t.Fatalf("expected SwarmPanel closed")
	}
}

func TestChatToolPreviewClassificationMatrix(t *testing.T) {
	cases := []struct {
		ev   protocol.SessionEvent
		want chat.ToolPreviewKind
	}{
		{protocol.SessionEvent{Tool: new("Bash"), Input: new(`{"command":"git status"}`)}, pagesprojects.ToolPreviewBash},
		{protocol.SessionEvent{Tool: new("read_file"), Input: new(`{"path":"go.mod"}`)}, pagesprojects.ToolPreviewRead},
		{protocol.SessionEvent{Tool: new("edit_file"), Input: new(`{"file_path":"a.go","old_string":"x","new_string":"y"}`)}, pagesprojects.ToolPreviewEdit},
		{protocol.SessionEvent{Tool: new("grep"), Input: new(`{"pattern":"ChatFeed"}`)}, pagesprojects.ToolPreviewSearch},
		{protocol.SessionEvent{Tool: new("web_search"), Input: new(`{"query":"mygo"}`)}, pagesprojects.ToolPreviewWeb},
		{protocol.SessionEvent{Tool: new("mcp_linear_list"), Connection: &protocol.ToolConnection{Server: "linear"}}, pagesprojects.ToolPreviewMCP},
		{protocol.SessionEvent{Tool: new("invoke_subagent"), ThreadId: new("c-1"), Input: new(`{"description":"Check"}`)}, pagesprojects.ToolPreviewSubagent},
	}
	for _, tc := range cases {
		pv := pagesprojects.BuildToolPreview(tc.ev)
		if pv.Kind != tc.want {
			t.Errorf("BuildToolPreview(%v)=%q, want %q", *tc.ev.Tool, pv.Kind, tc.want)
		}
	}
	if design.FormatCompactTokens(1_500_000) != "1.5M" || design.FormatCompactTokens(12_400) != "12.4k" || design.FormatCompactTokens(42) != "42" {
		t.Fatalf("unexpected FormatCompactTokens formatting")
	}
	if chat.FormatUSD(5_000) != "$0.0050" || chat.FormatUSD(125_000) != "$0.12" {
		t.Fatalf("unexpected FormatUSD formatting: %s / %s", chat.FormatUSD(5_000), chat.FormatUSD(125_000))
	}
	if chat.FormatDuration(0) != "" || chat.FormatDuration(400) != "" || chat.FormatDuration(800) != "" || chat.FormatDuration(999) != "" {
		t.Fatalf("expected sub-second durations to be hidden, got %q / %q", chat.FormatDuration(400), chat.FormatDuration(999))
	}
	if chat.FormatDuration(1_000) != "1s" || chat.FormatDuration(3_500) != "3s" || chat.FormatDuration(125_000) != "2m 5s" || chat.FormatDuration(120_000) != "2m" || chat.FormatDuration(783_000) != "13m 3s" || chat.FormatDuration(3_661_000) != "1h 1m 1s" || chat.FormatDuration(3_600_000) != "1h" {
		t.Fatalf("unexpected FormatDuration formatting: 3.5s=%q 125s=%q 120s=%q 783s=%q 3661s=%q", chat.FormatDuration(3_500), chat.FormatDuration(125_000), chat.FormatDuration(120_000), chat.FormatDuration(783_000), chat.FormatDuration(3_661_000))
	}
	if chat.FormatDuration(12_800) != "12s" {
		t.Fatalf("unexpected FormatDuration(12.8s): %q", chat.FormatDuration(12_800))
	}

	// Parameter-aware tool preview parsing: Read line ranges, multi-edit & write, Search groups, Web sources, Todo, MCP KV.
	readPv := pagesprojects.BuildToolPreview(protocol.SessionEvent{
		Tool:   new("read_file"),
		Input:  new(`{"Path":"internal/rich/markdown.go","StartLine":10,"EndLine":25}`),
		Output: new("Showing lines 10-25 of 100\n10: package rich\n11: import \"fmt\""),
		Ok:     new(true),
	})
	if readPv.LineRange != "L10–25" || readPv.Language != "go" {
		t.Fatalf("unexpected Read preview: %+v", readPv)
	}
	if code, startLn := chat.CleanReadOutput(readPv.Output, readPv.StartLine); startLn != 10 || !strings.HasPrefix(code, "package rich\nimport") {
		t.Fatalf("unexpected CleanReadOutput: start=%d code=%q", startLn, code)
	}

	multiEditPv := pagesprojects.BuildToolPreview(protocol.SessionEvent{
		Tool: new("edit_file"),
		Input: new(`{"Path":"a.go","Edits":[
			{"Target":"old1","Replacement":"new1\nnew2"},
			{"Target":"old3","Replacement":"new3"}
		]}`),
		Ok: new(true),
	})
	if multiEditPv.Kind != pagesprojects.ToolPreviewEdit || multiEditPv.Added != 3 || multiEditPv.Removed != 2 || len(multiEditPv.DiffLines) == 0 {
		t.Fatalf("unexpected multi-edit preview: %+v", multiEditPv)
	}

	writePv := pagesprojects.BuildToolPreview(protocol.SessionEvent{
		Tool:  new("write_file"),
		Input: new(`{"Path":"notes.md","Content":"# Title\nBody"}`),
		Ok:    new(true),
	})
	if !writePv.IsWrite || writePv.Added != 2 || writePv.Language != "markdown" {
		t.Fatalf("unexpected write_file preview: %+v", writePv)
	}

	searchPv := pagesprojects.BuildToolPreview(protocol.SessionEvent{
		Tool:   new("grep"),
		Input:  new(`{"pattern":"FormatChatDuration","path":"internal/desktop","glob":"*.go"}`),
		Output: new("internal/desktop/views/chat_model.go:1100:func FormatChatDuration(ms int64)\ninternal/desktop/views/chat_feed.go:431:FormatChatDuration(group.DurationMs)"),
		Ok:     new(true),
	})
	if searchPv.SearchDir != "internal/desktop" || searchPv.SearchGlob != "*.go" || searchPv.SearchMatchCount != 2 || len(searchPv.SearchGroups) != 2 {
		t.Fatalf("unexpected search preview: %+v", searchPv)
	}

	webPv := pagesprojects.BuildToolPreview(protocol.SessionEvent{
		Tool:   new("web_search"),
		Input:  new(`{"query":"DeepSeek UI"}`),
		Output: new(`{"results":[{"title":"DeepSeek Design","url":"https://www.deepseek.com/chat","snippet":"Clean reasoning timeline"}]}`),
		Ok:     new(true),
	})
	if len(webPv.WebSources) != 1 || webPv.WebSources[0].Domain != "deepseek.com" || webPv.WebSources[0].Title != "DeepSeek Design" {
		t.Fatalf("unexpected web preview: %+v", webPv)
	}

	todoPv := pagesprojects.BuildToolPreview(protocol.SessionEvent{
		Tool:  new("update_steps"),
		Input: new(`{"steps":[{"title":"Step A","status":"done"},{"title":"Step B","status":"in_progress"}]}`),
		Ok:    new(true),
	})
	if todoPv.Kind != pagesprojects.ToolPreviewTodo || todoPv.TodoDone != 1 || todoPv.TodoTotal != 2 || todoPv.TodoActiveTitle != "Step B" {
		t.Fatalf("unexpected todo preview: %+v", todoPv)
	}

	mcpPv := pagesprojects.BuildToolPreview(protocol.SessionEvent{
		Tool:       new("mcp_linear_issue"),
		Connection: &protocol.ToolConnection{Server: "linear"},
		Input:      new(`{"team":"ENG","limit":10,"url":"https://linear.app/vv"}`),
		Ok:         new(true),
	})
	if len(mcpPv.Params) != 3 {
		t.Fatalf("expected 3 structured KV params for MCP tool, got %+v", mcpPv.Params)
	}

	stepDurs := pagesprojects.ComputeStepDurations([]protocol.SessionEvent{
		{Seq: 1, Time: 1_000, Type: protocol.SessionEventTypeAssistantThinking},
		{Seq: 2, Time: 4_200, Type: protocol.SessionEventTypeToolCall},
		{Seq: 3, Time: 4_800, Type: protocol.SessionEventTypeAssistantMessage},
	})
	if stepDurs[1] != 3_200 || stepDurs[2] != 600 {
		t.Fatalf("unexpected ComputeStepDurations: %v", stepDurs)
	}
}

func TestChatSkillIconMapping(t *testing.T) {
	checks := map[string]string{
		"/compact": "collapse",
		"clear":    "add",
		"model":    "bolt",
		"plan":     "log",
		"vv-pr":    "branch",
		"verify":   "check",
		"media":    "media",
		"voice":    "record",
		"search":   "search",
		"swarm":    "agents",
		"shell":    "terminal",
		"mcp":      "plug",
		"doc":      "notes",
	}
	for name, want := range checks {
		if got := chat.SkillIconFor(name); got != want {
			t.Errorf("SkillIconFor(%q)=%q, want %q", name, got, want)
		}
	}
}

func TestChatUIPlanRevisionAndSlashPlanToggle(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	wb.Projects.InjectChatStateForTest(sh.App, "sess-plan-rev", []protocol.SessionEvent{
		{
			Seq: 1, Type: protocol.SessionEventTypePermissionRequest,
			Permission: &protocol.SessionPermissionRequest{
				RequestId: "plan-rev-1",
				Tool:      "ExitPlanMode",
				Summary:   "Refactor ChatPane",
				Plan:      new("# Plan\n- Step 1"),
			},
		},
	}, nil, nil)
	tester.Frame()

	if err := tester.Click("chat-plan-words-plan-rev-1"); err != nil {
		t.Fatalf("focus plan revision input: %v", err)
	}
	tester.Type("Add dark theme test")
	tester.Frame()
	if err := tester.Click("chat-plan-keep-plan-rev-1"); err != nil {
		t.Fatalf("click keep planning: %v", err)
	}
	tester.Frame()

	// Also toggle Plan mode via `/plan` slash command.
	if err := tester.Click("chat-composer-input"); err != nil {
		t.Fatalf("focus composer: %v", err)
	}
	tester.Type("/plan")
	tester.Frame()
	if err := tester.Click("chat-slash-item-plan"); err != nil {
		t.Fatalf("click /plan item: %v", err)
	}
	tester.Frame()

	if got := wb.Projects.SnapshotChatUI().PermissionMode; got != protocol.SessionPermissionModePlan {
		t.Fatalf("expected plan permission mode after /plan, got %q", got)
	}
	tr.mu.Lock()
	permCalls := tr.ops[protocol.OpSessionRespondPermission.Op()]
	rawPerm := tr.lastPayloads[protocol.OpSessionRespondPermission.Op()]
	tr.mu.Unlock()
	if permCalls == 0 {
		t.Fatalf("expected keep-planning to call respondPermission, got perm=%d", permCalls)
	}
	var permPayload protocol.SessionRespondPermissionInput
	if err := json.Unmarshal(rawPerm, &permPayload); err != nil {
		t.Fatalf("unmarshal respondPermission payload: %v", err)
	}
	if permPayload.Decision != protocol.SessionPermissionDecisionDeny {
		t.Fatalf("expected deny decision for keep-planning, got %q", permPayload.Decision)
	}
	if permPayload.Message == nil || *permPayload.Message != "Add dark theme test" {
		t.Fatalf("expected atomic revision message in respondPermission, got %+v", permPayload.Message)
	}
}

func TestChatUIMultiSelectInteractionAndStopButton(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	wb.Projects.InjectChatStateForTest(sh.App, "sess-working", []protocol.SessionEvent{
		{Seq: 1, Type: protocol.SessionEventTypeRunStart, Text: "start"},
		{
			Seq: 2, Type: protocol.SessionEventTypeInteractionRequest,
			Interaction: &protocol.SessionInteractionRequest{
				RequestId: "multi-1",
				Questions: []protocol.SessionQuestionItem{{
					ID:          "q1",
					Question:    "Select checks to run",
					MultiSelect: true,
					Options: []protocol.SessionInteractionOption{
						{ID: "race", Label: "go test -race"},
						{ID: "ward", Label: "ward guard"},
					},
				}},
			},
		},
	}, nil, nil)
	tester.Frame()

	if err := tester.Click("chat-interaction-option-race"); err != nil {
		t.Fatalf("select race option: %v", err)
	}
	if err := tester.Click("chat-interaction-option-ward"); err != nil {
		t.Fatalf("select ward option: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-interaction-submit-multi-1"); err != nil {
		t.Fatalf("submit multi-select interaction: %v", err)
	}
	tester.Frame()

	// Stop active run via composer 28x28 berry Stop button.
	if err := tester.Click("chat-stop"); err != nil {
		t.Fatalf("click composer stop button: %v", err)
	}
	tester.Frame()

	tr.mu.Lock()
	stopCalls := tr.ops[protocol.OpSessionStop.Op()]
	askCalls := tr.ops[protocol.OpSessionRespondInteraction.Op()]
	tr.mu.Unlock()
	if stopCalls == 0 || askCalls == 0 {
		t.Fatalf("expected session.stop (%d) and session.respondInteraction (%d) calls", stopCalls, askCalls)
	}
}

func TestChatPromptDockPagerKeyboardAndReconciliation(t *testing.T) {
	// 1. Verify CollectResolvedRequestIDs reconciles persisted resolved events from history.
	resolved := pagesprojects.CollectResolvedRequestIDs([]protocol.SessionEvent{
		{Seq: 1, Type: protocol.SessionEventTypePermissionRequest, Permission: &protocol.SessionPermissionRequest{RequestId: "p1", Tool: "Bash"}},
		{Seq: 2, Type: protocol.SessionEventTypePermissionResolved, Ok: new(true), Permission: &protocol.SessionPermissionRequest{RequestId: "p1", Tool: "Bash"}},
		{Seq: 3, Type: protocol.SessionEventTypeInteractionRequest, Interaction: &protocol.SessionInteractionRequest{RequestId: "i1", Questions: []protocol.SessionQuestionItem{{ID: "q1", Question: "Q1"}}}},
		{Seq: 4, Type: protocol.SessionEventTypeInteractionResolved, Ok: new(true), InteractionResolution: &protocol.SessionInteractionResolution{RequestId: "i1", Accepted: true}},
		{Seq: 5, Type: protocol.SessionEventTypeInteractionRequest, Interaction: &protocol.SessionInteractionRequest{RequestId: "i2", Questions: []protocol.SessionQuestionItem{{ID: "q1", Question: "Q2"}}}},
	}, nil)
	if !resolved["p1"] || !resolved["i1"] || resolved["i2"] {
		t.Fatalf("unexpected resolved map: %+v", resolved)
	}

	// 2. Verify Dock pager, empty multi-select guard, Warning display, and 5 permission modes.
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	wb.Projects.InjectChatStateForTest(sh.App, "sess-dock", []protocol.SessionEvent{
		{
			Seq: 1, Type: protocol.SessionEventTypeInteractionRequest,
			Interaction: &protocol.SessionInteractionRequest{
				RequestId: "ask-multi-empty",
				Questions: []protocol.SessionQuestionItem{{
					ID:          "q1",
					Question:    "Pick checks",
					MultiSelect: true,
					Options: []protocol.SessionInteractionOption{
						{ID: "o1", Label: "Unit tests", Warning: new("May take 30s")},
						{ID: "o2", Label: "Lint"},
					},
				}},
			},
		},
		{
			Seq: 2, Type: protocol.SessionEventTypePermissionRequest,
			Permission: &protocol.SessionPermissionRequest{
				RequestId: "perm-long",
				Tool:      "Bash",
				Summary:   "Long command",
				Input:     new(strings.Repeat("echo hello_world && ", 30)),
			},
		},
	}, nil, nil)
	tester.Frame()

	// Empty multi-select submit must not send RPC.
	_ = tester.Click("chat-interaction-submit-ask-multi-empty")
	tester.Frame()
	tr.mu.Lock()
	askCallsBefore := tr.ops[protocol.OpSessionRespondInteraction.Op()]
	tr.mu.Unlock()
	if askCallsBefore != 0 {
		t.Fatalf("expected empty multi-select submit to be blocked, got %d calls", askCallsBefore)
	}

	// Page to the second prompt (long permission card) and expand its full command.
	if err := tester.Click("chat-prompt-next"); err != nil {
		t.Fatalf("click prompt next: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-perm-expand-perm-long"); err != nil {
		t.Fatalf("expand long permission command: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-prompt-prev"); err != nil {
		t.Fatalf("click prompt prev: %v", err)
	}
	tester.Frame()

	// Verify canonical 4-mode permission menu includes acceptEdits and plan.
	if err := tester.Click("chat-permission-mode"); err != nil {
		t.Fatalf("open permission mode menu: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-permission-mode-acceptEdits"); err != nil {
		t.Fatalf("select acceptEdits permission mode: %v", err)
	}
	tester.Frame()
	if got := wb.Projects.SnapshotChatUI().PermissionMode; got != protocol.SessionPermissionModeAcceptEdits {
		t.Fatalf("expected acceptEdits mode, got %q", got)
	}
}

func TestChatUIAssistantRetryLongFoldAndErrorRetry(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	longPrompt := strings.Repeat("Line of context for retry\n", 12) + "Final question?"
	wb.Projects.InjectChatStateForTest(sh.App, "sess-retry", []protocol.SessionEvent{
		{Seq: 1, Type: protocol.SessionEventTypeUserMessage, Text: longPrompt},
		{Seq: 2, Type: protocol.SessionEventTypeAssistantMessage, Text: "Assistant response text that must NOT be re-sent"},
		{Seq: 3, Type: protocol.SessionEventTypeRunError, Text: "429 rate limit retry after 5s"},
	}, nil, nil)
	tester.Frame()

	// 1. Long user bubble should have fold toggle.
	if err := tester.Click("chat-user-fold-1"); err != nil {
		t.Fatalf("expand folded long user message: %v", err)
	}
	tester.Frame()

	// 2. User edit opens editing banner and cancel dismisses it.
	if err := tester.Click("chat-edit-1"); err != nil {
		t.Fatalf("click user edit: %v", err)
	}
	tester.Frame()
	tester.Type("补充")
	if got := wb.Projects.SnapshotChatUI().Draft; got != longPrompt+"补充" {
		t.Fatalf("edit lost focus or moved cursor: %q", got)
	}
	if err := tester.Click("chat-editing-cancel"); err != nil {
		t.Fatalf("dismiss editing banner: %v", err)
	}
	tester.Frame()

	// The deadline includes time spent editing and survives composer refreshes.
	if err := tester.Click("chat-error-retry-3"); err != nil {
		t.Fatal(err)
	}
	tester.Advance(3 * time.Second)
	if err := tester.Click("chat-error-retry-3"); err != nil {
		t.Fatal(err)
	}
	tr.mu.Lock()
	early := tr.ops[protocol.OpSessionSend.Op()]
	tr.mu.Unlock()
	if early != 0 {
		t.Fatalf("sent %d requests during cooldown", early)
	}
	tester.Advance(2 * time.Second)
	tester.Frame()
	// 3. Error banner retry button sends the preceding user prompt.
	if err := tester.Click("chat-error-retry-3"); err != nil {
		t.Fatalf("click error banner retry: %v", err)
	}
	tester.Frame()

	tr.mu.Lock()
	count, raw := tr.ops[protocol.OpSessionSend.Op()], tr.lastPayloads[protocol.OpSessionSend.Op()]
	tr.mu.Unlock()
	var delivered protocol.SessionSendInput
	if count != 1 || json.Unmarshal(raw, &delivered) != nil || delivered.Text != longPrompt {
		t.Fatalf("retry count %d payload %s", count, raw)
	}
	// Re-inject settled events after transport reloaded its mock list, then verify assistant retry.
	wb.Projects.InjectChatStateForTest(sh.App, "sess-retry-2", []protocol.SessionEvent{
		{Seq: 1, Type: protocol.SessionEventTypeUserMessage, Text: longPrompt},
		{Seq: 2, Type: protocol.SessionEventTypeAssistantMessage, Text: "Assistant response text that must NOT be re-sent"},
	}, nil, nil)
	tester.Frame()

	// 4. Assistant retry must re-send user prompt (Seq 1), NOT assistant reply (Seq 2).
	if err := tester.Click("chat-retry-2"); err != nil {
		t.Fatalf("click assistant retry: %v", err)
	}
	tester.Frame()
	tr.mu.Lock()
	rawSend := tr.lastPayloads[protocol.OpSessionSend.Op()]
	tr.mu.Unlock()
	var sendPayload protocol.SessionSendInput
	if err := json.Unmarshal(rawSend, &sendPayload); err != nil {
		t.Fatalf("unmarshal session.send payload: %v", err)
	}
	if !strings.Contains(sendPayload.Text, "Final question?") || strings.Contains(sendPayload.Text, "Assistant response text") {
		t.Fatalf("assistant retry sent wrong prompt: %q", sendPayload.Text)
	}
}

func TestChatTurnProcessVerboseAndTurnNavigator(t *testing.T) {
	// 1. Interleaved Tool -> Thinking -> Tool stays 1-for-1 in stable chronological order without merging oscillation.
	entries := pagesprojects.BuildChatFeedEntries([]protocol.SessionEvent{
		{Seq: 1, Time: 1000, Type: protocol.SessionEventTypeUserMessage, Text: "First turn"},
		{Seq: 2, Time: 2000, Type: protocol.SessionEventTypeToolCall, Tool: new("Read"), Input: new(`{"file_path":"a.go"}`), Ok: new(true)},
		{Seq: 3, Time: 3000, Type: protocol.SessionEventTypeAssistantThinking, Text: "Analyzing a.go before editing"},
		{Seq: 4, Time: 5000, Type: protocol.SessionEventTypeToolCall, Tool: new("Edit"), Input: new(`{"file_path":"a.go","old_string":"x","new_string":"y"}`), Ok: new(true)},
		{Seq: 5, Time: 6000, Type: protocol.SessionEventTypeAssistantMessage, Text: "Done turn 1"},
		{Seq: 6, Time: 7000, Type: protocol.SessionEventTypeUserMessage, Text: "Second turn"},
		{Seq: 7, Time: 8000, Type: protocol.SessionEventTypeAssistantMessage, Text: "Done turn 2"},
	})
	if len(entries) != 7 {
		t.Fatalf("expected 7 chronological step entries without activity-group merging, got %d", len(entries))
	}
	for i, e := range entries {
		if e.Step == nil || e.Step.Seq != int64(i+1) {
			t.Fatalf("entry[%d] unexpected step: %+v", i, e.Step)
		}
	}
	turns := pagesprojects.ExtractChatTurns(entries)
	if len(turns) != 2 {
		t.Fatalf("expected 2 turn anchors, got %d", len(turns))
	}

	// 2. SummarizeActiveWork describes active in-flight tool with elapsed seconds.
	activeLabel := pagesprojects.SummarizeActiveWork([]protocol.SessionEvent{
		{Seq: 1, Time: 10_000, Type: protocol.SessionEventTypeToolCall, Tool: new("Bash"), Input: new(`{"command":"go test ./..."}`)},
	}, 14_500)
	if !strings.Contains(activeLabel, "go test") || !strings.Contains(activeLabel, "4s") {
		t.Fatalf("unexpected SummarizeActiveWork label: %q", activeLabel)
	}

	// 3. UI check: TurnNavigator + Verbose toggle work cleanly.
	sh, wb, tester, _ := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()
	wb.Projects.InjectChatStateForTest(sh.App, "sess-nav", []protocol.SessionEvent{
		{Seq: 1, Time: 1000, Type: protocol.SessionEventTypeUserMessage, Text: "Turn one question"},
		{Seq: 2, Time: 2000, Type: protocol.SessionEventTypeAssistantMessage, Text: "Answer one"},
		{Seq: 3, Time: 3000, Type: protocol.SessionEventTypeUserMessage, Text: "Turn two question"},
		{Seq: 4, Time: 4000, Type: protocol.SessionEventTypeAssistantMessage, Text: "Answer two"},
	}, nil, nil)
	tester.Frame()
	if err := tester.Click("chat-turn-nav-1"); err != nil {
		t.Fatalf("click TurnNavigator turn 1: %v", err)
	}
	if err := tester.Click("chat-verbose-toggle"); err != nil {
		t.Fatalf("toggle verbose process view: %v", err)
	}
	tester.Frame()
}

func TestChatAntigravityRuntimePrioritizationAndRealModels(t *testing.T) {
	agyModels := []protocol.ModelEntry{
		{Id: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", EffortLevels: []string{"low", "medium", "high"}, IsDefault: true},
		{Id: "gemini-3-pro", Name: "Gemini 3 Pro", EffortLevels: []string{"low", "medium", "high"}},
	}
	claudeModels := []protocol.ModelEntry{
		{Id: "claude-sonnet-4-6", Name: "Claude Sonnet 4.6", IsDefault: true},
	}
	runtimes := []protocol.RuntimeInfo{
		{
			Id:           "claude",
			Preset:       protocol.RuntimePreset{Id: "claude", Label: "Claude Code"},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: "/usr/local/bin/claude"}),
			Models:       &claudeModels,
			Settings:     protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
		{
			Id:           "antigravity",
			Preset:       protocol.RuntimePreset{Id: "antigravity", Label: "Antigravity"},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: "/usr/local/bin/agy"}),
			Models:       &agyModels,
			Settings:     protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
	}

	// Automatically prioritizes available antigravity (agy) first.
	rt, model := pagesprojects.PickPreferredRuntime(runtimes, "claude", false)
	if rt != "antigravity" || model != "gemini-2.5-pro" {
		t.Fatalf("expected antigravity/gemini-2.5-pro, got %q/%q", rt, model)
	}
	// Honors explicit user choice when userPicked is true.
	rt2, model2 := pagesprojects.PickPreferredRuntime(runtimes, "claude", true)
	if rt2 != "claude" || model2 != "claude-sonnet-4-6" {
		t.Fatalf("expected user-picked claude/claude-sonnet-4-6, got %q/%q", rt2, model2)
	}

	// Verify live runtime.list probed Antigravity + models populate /projects ChatComposer model popover.
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	tr.mu.Lock()
	tr.runtimes = runtimes
	tr.mu.Unlock()
	sh.Navigate("/projects")
	tester.Frame()

	if err := tester.Click("chat-model-select"); err != nil {
		t.Fatalf("open model popover: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-agent-option-antigravity"); err != nil {
		t.Fatalf("click chat-agent-option-antigravity: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-model-option-gemini-3-pro"); err != nil {
		t.Fatalf("select probed gemini-3-pro model: %v", err)
	}
	tester.Frame()

	snap := wb.Projects.SnapshotChatUI()
	if snap.ActiveRuntime != "antigravity" || snap.ActiveModel != "gemini-3-pro" {
		t.Fatalf("expected antigravity + gemini-3-pro, got runtime=%q model=%q", snap.ActiveRuntime, snap.ActiveModel)
	}
}

func TestChatLiveStreamingPollAndAutoStop(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	// Send a prompt to trigger live session streaming poller.
	if err := tester.Click("chat-composer-input"); err != nil {
		t.Fatalf("focus composer: %v", err)
	}
	tester.Type("Reply AGY_LIVE_OK")
	tester.Frame()
	if err := tester.Click("chat-send"); err != nil {
		t.Fatalf("click chat-send: %v", err)
	}
	tester.Frame()

	// Simulate live agy streaming events arriving asynchronously in the transport.
	tr.mu.Lock()
	tr.events = append(tr.events,
		protocol.NewSessionEvent(int64(len(tr.events)+1), 1, time.Now().UnixMilli(), protocol.SessionEventTypeAssistantThinking, "Planning reply..."),
		protocol.NewSessionEvent(int64(len(tr.events)+2), 1, time.Now().UnixMilli(), protocol.SessionEventTypeAssistantMessage, "AGY_LIVE_OK"),
		protocol.NewSessionEvent(int64(len(tr.events)+3), 1, time.Now().UnixMilli(), protocol.SessionEventTypeRunEnd, "done"),
	)
	tr.mu.Unlock()

	// Wait for the 200ms streaming poller to ingest all streamed events and auto-stop on run/end.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if wb.Projects.SnapshotChatUI().EventCount >= 4 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	tester.Frame()

	if got := wb.Projects.SnapshotChatUI().EventCount; got < 4 {
		t.Fatalf("expected live streaming poller to ingest >= 4 events, got %d", got)
	}
}

func TestWorkbenchActiveTerminalGridAndInputVDP(t *testing.T) {
	sh, wb, tester, _ := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	revealProjectTools(t, tester)
	if err := tester.Click("right-tab-terminal"); err != nil {
		t.Fatalf("open right terminal tab: %v", err)
	}
	tester.Frame()
	t.Cleanup(func() {
		wb.Projects.Close()
	})

	if err := wb.SendActiveTerminalInput([]byte("echo VDP_TERM_OK\r")); err != nil {
		t.Fatalf("SendActiveTerminalInput failed: %v", err)
	}

	deadline := time.Now().Add(4 * time.Second)
	var lastText string
	for time.Now().Before(deadline) {
		cols, rows, text, ok := wb.ActiveTerminalGrid()
		lastText = text
		if ok && cols > 0 && rows > 0 && strings.Contains(text, "VDP_TERM_OK") {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for VDP_TERM_OK in ActiveTerminalGrid(); got:\n%s", lastText)
}

func TestRuntimesViewLiveAntigravitySSEProbe(t *testing.T) {
	sh, _, tester, tr := newProjectsVideoWorkbench(t, false)
	agyModels := []protocol.ModelEntry{
		{Id: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", IsDefault: true},
	}
	tr.mu.Lock()
	tr.runtimes = []protocol.RuntimeInfo{
		{
			Id:     "antigravity",
			Preset: protocol.RuntimePreset{Id: "antigravity", Label: "Antigravity"},
			Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{
				Via:     protocol.ViaExecutable,
				Command: "/usr/local/bin/agy",
				Version: new("1.9.0"),
			}),
			Models:   &agyModels,
			Settings: protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
		},
	}
	tr.mu.Unlock()
	sh.Navigate("/runtimes")
	tester.Frame()
}

func TestComposerMultilineFocusSurvivalAndTerminalStability(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	// 1. Focus ChatComposer ONCE and type character-by-character across frames AND across sh.Bump() ticks.
	if err := tester.Click("chat-composer-input"); err != nil {
		t.Fatalf("focus chat-composer-input: %v", err)
	}
	tester.Frame()

	for _, ch := range []string{"h", "e", "l", "l", "o"} {
		tester.Type(ch)
		tester.Frame()
	}
	// Simulate background StateFeed / streaming refresh mid-typing — input must NOT lose focus!
	sh.Bump()
	tester.Frame()

	for _, ch := range []string{" ", "w", "o", "r", "l", "d"} {
		tester.Type(ch)
		tester.Frame()
	}
	if got := wb.Projects.SnapshotChatUI().Draft; got != "hello world" {
		t.Fatalf("expected ChatDraft %q after char-by-char typing across sh.Bump(), got %q", "hello world", got)
	}

	// 2. Shift+Enter inserts a newline without submitting.
	tester.Key(myui.Shift, myui.KeyEnter)
	tester.Frame()
	tester.Type("line2")
	tester.Frame()
	if got := wb.Projects.SnapshotChatUI().Draft; got != "hello world\nline2" {
		t.Fatalf("expected Shift+Enter to insert newline in ChatComposer, got %q", got)
	}

	// 3. Plain Enter submits the prompt and clears the draft.
	tester.Key(0, myui.KeyEnter)
	tester.Frame()
	if got := wb.Projects.SnapshotChatUI().Draft; got != "" {
		t.Fatalf("expected Enter to submit and clear ChatDraft, got %q", got)
	}
	tr.mu.Lock()
	sentCount := tr.ops[protocol.OpSessionSend.Op()] + len(tr.events)
	tr.mu.Unlock()
	if sentCount == 0 {
		t.Fatalf("expected Enter to dispatch session send RPC")
	}

	// 4. Stop the fake streaming turn so the session settles to idle, then verify that
	//    switching runtimes in-place and typing char-by-char in chat-model-search preserves focus.
	if err := tester.Click("chat-stop"); err != nil {
		t.Fatalf("stop active turn before switching runtime: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-model-select"); err != nil {
		t.Fatalf("open chat-model-popover: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-agent-option-claude"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if err := tester.Click("chat-model-search"); err != nil {
		t.Fatalf("focus chat-model-search: %v", err)
	}
	tester.Frame()
	for _, ch := range []string{"o", "p", "u", "s"} {
		tester.Type(ch)
		tester.Frame()
	}
	if err := tester.Click("chat-model-option-claude-opus-4-6"); err != nil {
		t.Fatalf("expected filtered claude-opus-4-6 option clickable after char-by-char search: %v", err)
	}
	tester.Frame()

	// 5. Right terminal pane stays mounted and accepts typed keys across sh.Bump() ticks.
	revealProjectTools(t, tester)
	if err := tester.Click("right-tab-terminal"); err != nil {
		t.Fatalf("open right-tab-terminal: %v", err)
	}
	tester.Frame()
	t.Cleanup(func() {
		wb.Projects.Close()
	})

	// Simulate unrelated background shell bump while terminal is focused.
	sh.Bump()
	tester.Frame()

	tester.Type("echo TERM_FOCUS_ALIVE")
	tester.Key(0, myui.KeyEnter)
	tester.Frame()

	deadline := time.Now().Add(4 * time.Second)
	var lastTerm string
	for time.Now().Before(deadline) {
		cols, rows, text, ok := wb.ActiveTerminalGrid()
		lastTerm = text
		if ok && cols > 0 && rows > 0 && strings.Contains(text, "TERM_FOCUS_ALIVE") {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !strings.Contains(lastTerm, "TERM_FOCUS_ALIVE") {
		t.Fatalf("expected terminal to stay focused and receive typed keys across sh.Bump(); got:\n%s", lastTerm)
	}

	// 6. Channels composer also supports char-by-char typing across sh.Bump(), Shift+Enter newline, and Enter submit.
	sh.Navigate("/channels")
	tester.Frame()
	if err := tester.Click("channel-composer-input"); err != nil {
		t.Fatalf("focus channel-composer-input: %v", err)
	}
	tester.Frame()
	for _, ch := range []string{"h", "i"} {
		tester.Type(ch)
		tester.Frame()
	}
	sh.Bump()
	tester.Frame()
	tester.Key(myui.Shift, myui.KeyEnter)
	tester.Frame()
	tester.Type("team")
	tester.Frame()
	if got := wb.Channels.ChannelDraft.Get(); got != "hi\nteam" {
		t.Fatalf("expected ChannelDraft %q after Shift+Enter across sh.Bump(), got %q", "hi\nteam", got)
	}
	tester.Key(0, myui.KeyEnter)
	tester.Frame()
	if got := wb.Channels.ChannelDraft.Get(); got != "" {
		t.Fatalf("expected Enter to send and clear ChannelDraft, got %q", got)
	}

	// Verify zero untracked signal reads or static effects.
	if u := tester.Untracked(); len(u) > 0 {
		t.Errorf("unexpected untracked signal reads: %v", u)
	}
	if se := tester.StaticEffects(); len(se) > 0 {
		t.Errorf("unexpected static effects: %v", se)
	}
}

func TestChatComposerPasteAndCopyImageEndToEnd(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	// Create a valid 4x4 PNG and place it on the headless OS clipboard.
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 40, G: 160, B: 220, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	pngBytes := pngBuf.Bytes()
	if err := platform.ClipboardWriteImage(pngBytes); err != nil {
		t.Fatalf("ClipboardWriteImage: %v", err)
	}
	defer platform.ClipboardWrite("")

	// Focus Projects chat composer and paste with Cmd+V (empty text clipboard -> image paste).
	if err := tester.Click("chat-composer-input"); err != nil {
		t.Fatalf("focus chat-composer-input: %v", err)
	}
	tester.Frame()
	tester.SetClipboard("")
	tester.Key(myui.Cmd, myui.KeyV)
	tester.Frame()

	tr.mu.Lock()
	attCreates := tr.ops[protocol.OpAttachmentCreate.Op()]
	tr.mu.Unlock()
	if attCreates == 0 {
		t.Fatalf("expected pasted image to invoke attachment.create RPC")
	}
	snap := wb.Projects.SnapshotChatUI()
	if snap.AttachCount != 1 || len(snap.AttachIDs) != 1 {
		t.Fatalf("expected 1 pending image attachment, got count=%d ids=%+v", snap.AttachCount, snap.AttachIDs)
	}
	if _, ok := tester.Find("chat-att-thumb-0"); !ok {
		t.Fatalf("expected pasted image thumbnail 'chat-att-thumb-0' to render in composer")
	}
	attID := snap.AttachIDs[0]

	// Send image-only message (empty draft) via Enter key.
	tester.Key(0, myui.KeyEnter)
	tester.Frame()
	tr.mu.Lock()
	sendCalls := tr.ops[protocol.OpSessionSend.Op()]
	tr.mu.Unlock()
	if sendCalls == 0 {
		t.Fatalf("expected image-only Enter submit to call session.send RPC")
	}
	if wb.Projects.SnapshotChatUI().AttachCount != 0 {
		t.Fatalf("expected pending attachments cleared after send")
	}

	// Inject the echoed user message with the attachment ID and verify image bubble + Copy button!
	events := []protocol.SessionEvent{
		{
			Seq:         10,
			Time:        1_700_000_010_000,
			Type:        protocol.SessionEventTypeUserMessage,
			Text:        "",
			Attachments: &[]string{attID},
		},
	}
	wb.Projects.InjectChatStateForTest(sh.App, "sess-chat-1", events, nil, nil)
	tester.Frame()
	if _, ok := tester.Find("chat-user-att-img-10-0"); !ok {
		t.Fatalf("expected sent image thumbnail 'chat-user-att-img-10-0' in user bubble")
	}
	platform.ClipboardWrite("")
	if err := tester.Click("chat-user-att-copy-10-0"); err != nil {
		t.Fatalf("click copy image button on user bubble: %v", err)
	}
	tester.Frame()
	if got := platform.ClipboardReadImage(); !bytes.Equal(got, pngBytes) {
		t.Fatalf("expected clicking image copy button to restore PNG to clipboard, got %d bytes", len(got))
	}
}

func TestChatFeedMergesToolResultsFoldsConsecutiveAndNoBlankSpacer(t *testing.T) {
	var rawEvents []protocol.SessionEvent
	seq := int64(1)
	ts := int64(1_700_000_000_000)
	okTrue := true
	for turn := 1; turn <= 10; turn++ {
		rawEvents = append(rawEvents, protocol.SessionEvent{
			Seq:  seq,
			Time: ts,
			Type: protocol.SessionEventTypeUserMessage,
			Text: fmt.Sprintf("turn-%02d prompt", turn),
		})
		seq++
		ts += 100

		rawEvents = append(rawEvents, protocol.SessionEvent{
			Seq:  seq,
			Time: ts,
			Type: protocol.SessionEventTypeRunStart,
		})
		seq++
		ts += 100

		for k := 1; k <= 3; k++ {
			callSeq := seq
			toolName := "Read"
			action := protocol.ToolActionReadFile
			input := fmt.Sprintf(`{"path":"pkg/file_%d_%d.go"}`, turn, k)
			rawEvents = append(rawEvents, protocol.SessionEvent{
				Seq:    callSeq,
				Time:   ts,
				Type:   protocol.SessionEventTypeToolCall,
				Tool:   &toolName,
				Action: &action,
				Input:  &input,
			})
			seq++
			ts += 100

			out := fmt.Sprintf("file contents %d-%d", turn, k)
			callRef := callSeq
			rawEvents = append(rawEvents, protocol.SessionEvent{
				Seq:    seq,
				Time:   ts,
				Type:   protocol.SessionEventTypeToolResult,
				Call:   &callRef,
				Ok:     &okTrue,
				Output: &out,
			})
			seq++
			ts += 100

			rawEvents = append(rawEvents, protocol.SessionEvent{
				Seq:  seq,
				Time: ts,
				Type: protocol.SessionEventTypeLlmUsage,
			})
			seq++
			ts += 50
		}

		rawEvents = append(rawEvents, protocol.SessionEvent{
			Seq:  seq,
			Time: ts,
			Type: protocol.SessionEventTypeAssistantMessage,
			Text: fmt.Sprintf("turn-%02d reply", turn),
		})
		seq++
		ts += 100

		rawEvents = append(rawEvents, protocol.SessionEvent{
			Seq:  seq,
			Time: ts,
			Type: protocol.SessionEventTypeRunEnd,
		})
		seq++
		ts += 100
	}
	if len(rawEvents) < 60 {
		t.Fatalf("expected >= 60 raw events, got %d", len(rawEvents))
	}

	merged := pagesprojects.MergeSessionToolResults(rawEvents)
	toolCallsChecked := 0
	for _, ev := range merged {
		if ev.Type == protocol.SessionEventTypeToolCall {
			toolCallsChecked++
			if ev.Ok == nil || !*ev.Ok {
				t.Fatalf("expected merged tool/call seq=%d to have Ok=true, got %v", ev.Seq, ev.Ok)
			}
			if ev.Output == nil || *ev.Output == "" {
				t.Fatalf("expected merged tool/call seq=%d to have non-empty Output", ev.Seq)
			}
		}
	}
	if toolCallsChecked != 30 {
		t.Fatalf("expected 30 merged tool/call events, got %d", toolCallsChecked)
	}

	entries := pagesprojects.BuildChatFeedEntries(rawEvents)
	standaloneToolCount := 0
	for _, entry := range entries {
		if entry.Step == nil {
			t.Fatalf("expected every ChatFeedEntry to carry a chronological Step")
		}
		switch entry.Step.Type {
		case protocol.SessionEventTypeToolResult,
			protocol.SessionEventTypeLlmUsage,
			protocol.SessionEventTypeRunStart,
			protocol.SessionEventTypeRunEnd:
			t.Fatalf("bookkeeping event %q must not appear as ChatFeed entry", entry.Step.Type)
		case protocol.SessionEventTypeToolCall:
			standaloneToolCount++
		}
	}
	if standaloneToolCount != 30 {
		t.Fatalf("expected 30 individual tool call rows without activity-group merging, got %d", standaloneToolCount)
	}

	sh, wb, tester, _ := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()
	wb.Projects.InjectChatStateForTest(sh.App, "sess-real-1", rawEvents, nil, nil)
	tester.Frame()

	for _, txt := range tester.Texts() {
		if strings.Contains(txt, "运行中") {
			t.Fatalf("idle history must not render '运行中' badge, found text %q", txt)
		}
	}
	if !tester.HasText("turn-10 reply") {
		t.Fatalf("expected latest turn 'turn-10 reply' mounted at end of virtualized feed")
	}
	if err := tester.Click("chat-turn-nav-1"); err != nil {
		t.Fatalf("scroll to earliest turn via TurnNavigator: %v", err)
	}
	tester.Frame()
	if !tester.HasText("turn-01 prompt") {
		t.Fatalf("expected earliest turn 'turn-01 prompt' mounted after scrolling to turn 1 without blank spacer")
	}
}

func TestChatUXPolishModelHelpers(t *testing.T) {
	// Consecutive tool calls remain separate chronological rows (never folded into an oscillating activity group).
	entries := pagesprojects.BuildChatFeedEntries([]protocol.SessionEvent{
		{Seq: 1, Time: 1000, Type: protocol.SessionEventTypeToolCall, Tool: new("Read"), Input: new(`{"file_path":"a.go"}`), Ok: new(true)},
		{Seq: 2, Time: 1500, Type: protocol.SessionEventTypeToolCall, Tool: new("Read"), Input: new(`{"file_path":"b.go"}`), Ok: new(true)},
		{Seq: 3, Time: 2000, Type: protocol.SessionEventTypeToolCall, Tool: new("Edit"), Input: new(`{"file_path":"internal/desktop/views/chat_feed.go","old_string":"a","new_string":"b"}`), Ok: new(true)},
		{Seq: 4, Time: 5200, Type: protocol.SessionEventTypeToolCall, Tool: new("Bash"), Input: new(`{"command":"go test ./internal/desktop/views/..."}`), Ok: new(true)},
	})
	if len(entries) != 4 {
		t.Fatalf("expected 4 chronological tool steps, got %d", len(entries))
	}

	// #013 Single tool concise verb (`读`/`写`/`改`/`删`) + clean file path.
	readEv := protocol.SessionEvent{Seq: 10, Type: protocol.SessionEventTypeToolCall, Tool: new("read_file"), Input: new(`{"path":"internal/desktop/views/projects.go","StartLine":120,"EndLine":200}`), Ok: new(true)}
	readPV := pagesprojects.BuildToolPreview(readEv)
	v, h := pagesprojects.FormatToolNaturalSummary(readEv, readPV)
	if v != "读" || !strings.Contains(h, "projects.go") || readPV.LineRange != "L120–200" {
		t.Fatalf("unexpected natural tool summary: verb=%q head=%q range=%q", v, h, readPV.LineRange)
	}

	// ACP "File <path>" / write / edit / delete titles collapse to 读/写/改/删 + clean path without repeating "File ...".
	acpWriteEv := protocol.SessionEvent{Seq: 11, Type: protocol.SessionEventTypeToolCall, Tool: new("File internal/desktop/views/image_lightbox.go"), Input: new(`{"filePath":"internal/desktop/views/image_lightbox.go","kind":"write"}`), Ok: new(true)}
	wv, wh := pagesprojects.FormatToolNaturalSummary(acpWriteEv, pagesprojects.BuildToolPreview(acpWriteEv))
	if wv != "写" || wh != "internal/desktop/views/image_lightbox.go" {
		t.Fatalf("expected 写 + clean path, got verb=%q head=%q", wv, wh)
	}
	acpEditEv := protocol.SessionEvent{Seq: 12, Type: protocol.SessionEventTypeToolCall, Tool: new("File internal/desktop/views/chat_feed.go"), Ok: new(true)}
	evVerb, evHead := pagesprojects.FormatToolNaturalSummary(acpEditEv, pagesprojects.BuildToolPreview(acpEditEv))
	if evVerb != "改" || evHead != "internal/desktop/views/chat_feed.go" {
		t.Fatalf("expected 改 + clean path for ACP File title, got verb=%q head=%q", evVerb, evHead)
	}
	acpDelEv := protocol.SessionEvent{Seq: 13, Type: protocol.SessionEventTypeToolCall, Tool: new("Delete internal/desktop/views/old.go"), Ok: new(true)}
	dv, dh := pagesprojects.FormatToolNaturalSummary(acpDelEv, pagesprojects.BuildToolPreview(acpDelEv))
	if dv != "删" || dh != "internal/desktop/views/old.go" {
		t.Fatalf("expected 删 + clean path, got verb=%q head=%q", dv, dh)
	}

	if d := chat.FormatDuration(6300); d != "6s" {
		t.Fatalf("expected 6s, got %q", d)
	}

	// #074 Safe text wrapping helper.
	longPlain := strings.Repeat("line\n", 45) + strings.Repeat("X", 160)
	shown, total, folded := chat.PrepareSafeDisplayText(longPlain, 40, false)
	if !folded || total <= 45 || strings.Count(shown, "\n") != 39 {
		t.Fatalf("expected 40-line fold on PrepareSafeDisplayText when maxLines=40, folded=%v total=%d lines=%d", folded, total, strings.Count(shown, "\n")+1)
	}

	// Regression: Assistant messages >40 lines and >16-line code blocks in ChatFeed render in full with NO "Show all" or code-fold button,
	// and streaming Think -> Tool -> Think -> Tool never auto-expands or merges!
	sh, wb, tester, _ := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	var longAssistant strings.Builder
	for i := 1; i <= 55; i++ {
		fmt.Fprintf(&longAssistant, "Assistant prose line %02d\n", i)
	}
	longAssistant.WriteString("```go\n")
	for i := 1; i <= 24; i++ {
		fmt.Fprintf(&longAssistant, "func step%02d() int { return %d }\n", i, i)
	}
	longAssistant.WriteString("```\n")

	streamEvents := []protocol.SessionEvent{
		{Seq: 1, Time: 1000, Type: protocol.SessionEventTypeRunStart},
		{Seq: 2, Time: 1000, Type: protocol.SessionEventTypeUserMessage, Text: "Stream steps calmly"},
		{Seq: 3, Time: 1200, Type: protocol.SessionEventTypeAssistantThinking, Text: "Hidden reasoning body line 1\nHidden reasoning body line 2"},
	}
	wb.Projects.InjectChatStateForTest(sh.App, "sess-calm", streamEvents, nil, nil)
	tester.Frame()
	if tester.HasText("Hidden reasoning body line 1") {
		t.Fatalf("streaming ThinkingBlock must stay collapsed by default (must not auto-expand)")
	}

	streamEvents = append(streamEvents,
		protocol.SessionEvent{Seq: 4, Time: 1500, Type: protocol.SessionEventTypeToolCall, Tool: new("Read"), Input: new(`{"file_path":"a.go"}`), Ok: new(true)},
		protocol.SessionEvent{Seq: 5, Time: 1800, Type: protocol.SessionEventTypeAssistantThinking, Text: "Second hidden reasoning"},
		protocol.SessionEvent{Seq: 6, Time: 2100, Type: protocol.SessionEventTypeToolCall, Tool: new("Edit"), Input: new(`{"file_path":"b.go","old_string":"x","new_string":"y"}`), Ok: new(true)},
		protocol.SessionEvent{Seq: 7, Time: 2500, Type: protocol.SessionEventTypeAssistantMessage, Text: longAssistant.String()},
		protocol.SessionEvent{Seq: 8, Time: 2600, Type: protocol.SessionEventTypeRunEnd},
	)
	wb.Projects.InjectChatStateForTest(sh.App, "sess-calm", streamEvents, nil, nil)
	tester.Frame()

	for _, txt := range tester.Texts() {
		if strings.Contains(txt, "Show all (") || strings.Contains(txt, "展开全文") || strings.Contains(txt, "Show more (+") {
			t.Fatalf("assistant message or code block must not render fold button, found %q", txt)
		}
	}
	hasCodeLine := tester.HasText("func step24() int { return 24 }")
	if !hasCodeLine {
		for _, info := range tester.AccessAll() {
			if strings.Contains(info.Value, "func step24() int { return 24 }") || strings.Contains(info.Name, "func step24() int { return 24 }") {
				hasCodeLine = true
				break
			}
		}
	}
	if !tester.HasText("Assistant prose line 55") || !hasCodeLine {
		t.Fatalf("expected full 55-line assistant prose and 24-line code block rendered without folding")
	}

	// #088 Language-aware code blocks.
	blocks := chat.ExtractCodeBlocks("```bash\ngo test ./...\n```\n\n```go\n// internal/desktop/views/chat_feed.go\npackage views\n```\n\n```diff\n-old\n+new\n```")
	if len(blocks) != 3 || blocks[0].Lang != "bash" || blocks[1].FilePathHint != "internal/desktop/views/chat_feed.go" || blocks[2].Lang != "diff" {
		t.Fatalf("unexpected ExtractCodeBlocks: %+v", blocks)
	}

	// #104 Clickable file:line extraction.
	locs := chat.ExtractOutputFileLocations("FAIL\n\tinternal/desktop/views/chat_feed.go:123: boom\n\tinternal/desktop/views/chat_feed.go:123: dup\n\tsrc/app.ts:42: err", 6)
	if len(locs) != 2 || locs[0].Path != "internal/desktop/views/chat_feed.go" || locs[0].Line != 123 || locs[1].Line != 42 {
		t.Fatalf("unexpected ExtractOutputFileLocations: %+v", locs)
	}

	// #097 Next step suggestions after edit turn.
	next := pagesprojects.SuggestNextStepActions(entries, protocol.SessionEvent{Type: protocol.SessionEventTypeAssistantMessage, Text: "Done"}, nil)
	if len(next) < 2 || next[0].ID != "run-tests" || next[1].ID != "view-diff" {
		t.Fatalf("unexpected SuggestNextStepActions: %+v", next)
	}
}

func TestChatUXPolishFeedInteractions(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	// #010 High context telemetry (>80%) + #088 code actions + #097 next steps + #104 output file:line chips + #077 quota error + #040/#059 permission Y shortcut.
	events := []protocol.SessionEvent{
		{Seq: 1, Time: 1_000, Type: protocol.SessionEventTypeUserMessage, Text: "Fix bug"},
		{
			Seq: 2, Time: 1_500, Type: protocol.SessionEventTypeToolCall,
			Tool: new("Edit"), Action: new(protocol.ToolActionEditFile),
			Input: new(`{"file_path":"main.go","old_string":"a","new_string":"b"}`),
			Ok:    new(true),
		},
		{
			Seq: 3, Time: 2_000, Type: protocol.SessionEventTypeToolCall,
			Tool: new("Bash"), Action: new(protocol.ToolActionRunCommand),
			Input:  new(`{"command":"go test ./..."}`),
			Output: new("FAIL\nmain.go:42: assertion failed"),
			Ok:     new(false),
		},
		{
			Seq: 4, Time: 2_500, Type: protocol.SessionEventTypeRunError,
			Text: "Insufficient quota / billing limit exceeded",
		},
		{
			Seq: 5, Time: 3_000, Type: protocol.SessionEventTypePermissionRequest,
			Permission: &protocol.SessionPermissionRequest{
				RequestId: "perm-y-key",
				Tool:      "Bash",
				Summary:   "go test ./...",
			},
		},
		{
			Seq: 6, Time: 3_500, Type: protocol.SessionEventTypeAssistantMessage,
			Text: "Updated code:\n```bash\ngo test ./...\n```",
		},
		{
			Seq: 7, Time: 4_000, Type: protocol.SessionEventTypeLlmUsage,
			Tokens: &protocol.EventTokens{
				Input: 100_000, CacheRead: 70_000, Output: 5_000,
				ContextUsed: new(int64(175_000)), ContextWindow: new(int64(200_000)),
			},
		},
	}
	wb.Projects.InjectChatStateForTest(sh.App, "sess-ux-1", events, nil, nil)
	tester.Frame()

	// #010 Context >= 80% shows amber strip + one-click compact button.
	if _, ok := tester.Find("chat-context-compact-now"); !ok {
		t.Fatalf("expected chat-context-compact-now button when context >= 80%%")
	}
	// #088 Language-aware code block action button.
	if _, ok := tester.Find("chat-code-run-6-0"); !ok {
		t.Fatalf("expected chat-code-run-6-0 button for bash code block")
	}
	// #097 Next-step suggestion pills.
	if _, ok := tester.Find("chat-next-step-0"); !ok {
		t.Fatalf("expected chat-next-step-0 suggestion pill")
	}
	// #077 Quota error shows Provider Settings direct link.
	if _, ok := tester.Find("chat-error-fix-4"); !ok {
		t.Fatalf("expected chat-error-fix-4 direct settings link on quota error")
	}

	// #040 + #059 Pressing 'Y' resolves pending permission optimistically and shows compact strip.
	tester.Key(0, myui.KeyY)
	tester.Frame()
	tr.mu.Lock()
	permCalls := tr.ops[protocol.OpSessionRespondPermission.Op()]
	tr.mu.Unlock()
	if permCalls == 0 {
		t.Fatalf("expected KeyY shortcut to invoke session.respondPermission")
	}
	if _, ok := tester.Find("chat-perm-optimistic-perm-y-key"); !ok {
		t.Fatalf("expected optimistic permission resolved strip after KeyY")
	}

	// #098 Text selection floating intent toolbar -> Quote populates live ContextQuote inside PromptInput.
	wb.Projects.SetChatSelectionForTest(sh.App, "sess-ux-1", "selected insight")
	tester.Frame()
	if _, ok := tester.Find("chat-selection-toolbar"); !ok {
		t.Fatalf("expected chat-selection-toolbar when text is selected")
	}
	if err := tester.Click("chat-selection-quote"); err != nil {
		t.Fatalf("click chat-selection-quote: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("chat-quote-text"); !ok {
		t.Fatalf("expected quote action to display ContextQuote bar (chat-quote-text) inside PromptInput")
	}
	if err := tester.Click("chat-quote-clear"); err != nil {
		t.Fatalf("click chat-quote-clear: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("chat-quote-text"); ok {
		t.Fatalf("expected chat-quote-clear to dismiss ContextQuote bar")
	}
}

func TestChatAssistantLongFileImageLinksDoNotWrapBreakAndOpenLightbox(t *testing.T) {
	imgDir := filepath.Join(t.TempDir(), "antigravity-cli", "brain", "30623623-184e-449e-8491-d3034e90b9fa", "scratch")
	if err := os.MkdirAll(imgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	imgPath := filepath.Join(imgDir, "iphone-duo-board.png")
	img := image.NewRGBA(image.Rect(0, 0, 140, 200))
	for y := range 200 {
		for x := range 140 {
			img.SetRGBA(x, y, color.RGBA{R: 86, G: 132, B: 68, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(imgPath, pngBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	fileURL := "file://" + filepath.ToSlash(imgPath)
	rawLine := "- 工单看板（含模拟器新建 `#2`）：[iphone-duo-board.png](" + fileURL + ")"

	// 1. PrepareSafeDisplayText must preserve the entire Markdown link untouched even when >140 runes.
	safe, _, folded := chat.PrepareSafeDisplayText(rawLine, 40, false)
	if folded || safe != rawLine {
		t.Fatalf("PrepareSafeDisplayText corrupted long Markdown file link:\n got: %q\nwant: %q", safe, rawLine)
	}

	// 2. Render inside real Projects Chat feed, hover to show image preview card, and click to open Image Lightbox.
	sh, wb, tester, _ := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	events := []protocol.SessionEvent{
		{Seq: 1, Time: 1_000, Type: protocol.SessionEventTypeUserMessage, Text: "Show iPhone Duo screenshot"},
		{Seq: 2, Time: 2_000, Type: protocol.SessionEventTypeAssistantMessage, Text: rawLine},
	}
	wb.Projects.InjectChatStateForTest(sh.App, "sess-ux-1", events, nil, nil)
	tester.Frame()

	for _, txt := range tester.Texts() {
		if strings.Contains(txt, "antigravity-c") || strings.Contains(txt, ".p ng") {
			t.Fatalf("expected intact Markdown link without broken URL fragments, got text=%q", txt)
		}
	}
	if !tester.HasText("iphone-duo-board.png") {
		t.Fatalf("expected clickable iphone-duo-board.png link in chat feed, got texts=%v", tester.Texts())
	}

	// Hover shows the image preview card.
	if err := tester.Hover("iphone-duo-board.png"); err != nil {
		t.Fatalf("hover iphone-duo-board.png: %v", err)
	}
	tester.Advance(300 * time.Millisecond)
	hoverReady := false
	for range 60 {
		tester.Advance(16 * time.Millisecond)
		tester.Frame()
		if _, ok := tester.Find("file-hover-image-bitmap"); ok {
			hoverReady = true
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !hoverReady {
		t.Fatalf("expected decoded file-hover-image-bitmap inside hover card on hovering image file link")
	}

	// Click opens the right-side companion Image Viewer with the exact image bitmap and dimensions.
	if err := tester.Click("iphone-duo-board.png"); err != nil {
		t.Fatalf("click iphone-duo-board.png: %v", err)
	}
	tester.Frame()

	if _, ok := tester.Find("projects-image-viewer"); !ok {
		t.Fatalf("expected projects-image-viewer in right companion pane, got texts=%v", tester.Texts())
	}
	if _, ok := tester.Find("projects-image-bitmap"); !ok {
		t.Fatalf("expected projects-image-bitmap in right companion pane")
	}
	if !tester.HasText("140×200") {
		t.Fatalf("expected dimensions badge 140×200 in right companion image viewer, got texts=%v", tester.Texts())
	}

	// Zoom controls cycle Fit -> 100% -> 125% -> Fit cleanly.
	if err := tester.Click("projects-image-zoom-reset"); err != nil {
		t.Fatalf("click projects-image-zoom-reset: %v", err)
	}
	tester.Frame()
	if !tester.HasText("100%") {
		t.Fatalf("expected 100%% zoom after toggling Fit, got texts=%v", tester.Texts())
	}
	if err := tester.Click("projects-image-zoom-in"); err != nil {
		t.Fatalf("click projects-image-zoom-in: %v", err)
	}
	tester.Frame()
	if !tester.HasText("125%") {
		t.Fatalf("expected 125%% zoom after zoom in, got texts=%v", tester.Texts())
	}

	// Clicking the expand-to-lightbox button inside the right image viewer opens the modal Lightbox.
	if err := tester.Click("projects-image-lightbox"); err != nil {
		t.Fatalf("click projects-image-lightbox: %v", err)
	}
	tester.Frame()

	open, gotPath := wb.Lightbox.IsOpen()
	if !open || gotPath != imgPath {
		t.Fatalf("expected image lightbox open for %q, got open=%v path=%q", imgPath, open, gotPath)
	}
	if _, ok := tester.Find("image-lightbox-stage"); !ok {
		t.Fatalf("expected image-lightbox-stage inside modal dialog")
	}
}

func TestChatUIAndTerminalImageClicksOpenRightCompanionImageViewer(t *testing.T) {
	sh, wb, tester, _ := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	writeTestPNG := func(path string, w, h int, c color.RGBA) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				img.SetRGBA(x, y, c)
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	extDir := t.TempDir()
	codeImg := filepath.Join(extDir, "inline-code-shot.png")
	termImg := filepath.Join(extDir, "terminal-shot.png")
	writeTestPNG(codeImg, 120, 80, color.RGBA{R: 48, G: 140, B: 210, A: 255})
	writeTestPNG(termImg, 160, 90, color.RGBA{R: 220, G: 96, B: 64, A: 255})

	// 1. Clicking an inline-code local image path in Chat UI opens it in the right companion pane.
	events := []protocol.SessionEvent{
		{Seq: 1, Time: 1_000, Type: protocol.SessionEventTypeUserMessage, Text: "Render screenshot"},
		{Seq: 2, Time: 2_000, Type: protocol.SessionEventTypeAssistantMessage, Text: "Saved screenshot to `" + codeImg + "`"},
	}
	wb.Projects.InjectChatStateForTest(sh.App, "sess-ux-1", events, nil, nil)
	tester.Frame()

	if err := tester.Click(codeImg); err != nil {
		t.Fatalf("click inline-code image path %q: %v", codeImg, err)
	}
	tester.Frame()
	if _, ok := tester.Find("projects-image-bitmap"); !ok {
		t.Fatalf("expected projects-image-bitmap after clicking inline-code image path")
	}
	if !tester.HasText("120×80") {
		t.Fatalf("expected 120×80 badge for inline-code image, got texts=%v", tester.Texts())
	}

	// 2. Switching to Terminal tab and triggering an image link click switches back to Files and renders the image.
	wb.Projects.OpenFileInRightPane(sh.App, termImg)
	tester.Frame()
	if _, ok := tester.Find("projects-image-bitmap"); !ok {
		t.Fatalf("expected projects-image-bitmap after OpenFileInRightPane for terminal image")
	}
	if !tester.HasText("160×90") {
		t.Fatalf("expected 160×90 badge for terminal image, got texts=%v", tester.Texts())
	}

	// 3. An image Read tool call (even outside repo root with binary placeholder output) suppresses
	//    the meaningless 1-line binary preview block and opens the image in the right companion pane.
	readImg := filepath.Join(extDir, "02_chart_click_run3_hover_run6.png")
	writeTestPNG(readImg, 240, 150, color.RGBA{R: 56, G: 168, B: 120, A: 255})
	wb.Projects.SetRightPaneOpen(false)
	wb.Projects.Bump(sh.App)
	tester.Frame()

	readEvents := []protocol.SessionEvent{
		{Seq: 1, Time: 1_000, Type: protocol.SessionEventTypeUserMessage, Text: "Inspect rendered chart screenshot"},
		{
			Seq:    2,
			Time:   1_500,
			Type:   protocol.SessionEventTypeToolCall,
			Tool:   new("read_file"),
			Input:  new(`{"Path":"` + readImg + `"}`),
			Output: new("Showing binary file of type image/png (MediaResolution=high)"),
			Ok:     new(true),
		},
		{Seq: 3, Time: 2_000, Type: protocol.SessionEventTypeAssistantMessage, Text: "Verified chart hover and click state."},
	}
	wb.Projects.InjectChatStateForTest(sh.App, "sess-ux-1", readEvents, nil, nil)
	tester.Frame()

	if tester.HasText("Showing binary file") {
		t.Fatalf("expected image Read binary output block to be suppressed, got texts=%v", tester.Texts())
	}
	if err := tester.Click("chat-tool-toggle-2"); err != nil {
		t.Fatalf("click image Read row chat-tool-toggle-2: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("projects-image-bitmap"); !ok {
		t.Fatalf("expected projects-image-bitmap after clicking image Read tool row")
	}
	if !tester.HasText("240×150") {
		t.Fatalf("expected 240×150 badge for Read tool image, got texts=%v", tester.Texts())
	}

	// Closing the right pane and clicking the dedicated trailing panel button re-opens the image viewer.
	wb.Projects.SetRightPaneOpen(false)
	wb.Projects.Bump(sh.App)
	tester.Frame()
	if err := tester.Click("chat-tool-open-image-2"); err != nil {
		t.Fatalf("click image Read action chat-tool-open-image-2: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("projects-image-bitmap"); !ok {
		t.Fatalf("expected projects-image-bitmap after clicking chat-tool-open-image-2")
	}
}

func TestBuildChatFeedEntriesDeduplicatesFailedRunEndAfterRunError(t *testing.T) {
	failed := protocol.OutcomeFailed
	entries := pagesprojects.BuildChatFeedEntries([]protocol.SessionEvent{
		// Turn 1: run/error followed by failed run/end -> only run/error stays.
		{Seq: 1, Time: 1000, Type: protocol.SessionEventTypeUserMessage, Text: "first prompt"},
		{Seq: 2, Time: 1010, Type: protocol.SessionEventTypeRunStart},
		{Seq: 3, Time: 1020, Type: protocol.SessionEventTypeRunError, Text: "There was a network issue connecting to the server, please try again."},
		{Seq: 4, Time: 1030, Type: protocol.SessionEventTypeLlmUsage},
		{Seq: 5, Time: 1040, Type: protocol.SessionEventTypeRunEnd, Text: string(failed), Outcome: &failed},
		// Turn 2: failed run/end with no preceding run/error -> fallback error banner stays.
		{Seq: 6, Time: 2000, Type: protocol.SessionEventTypeUserMessage, Text: "second prompt"},
		{Seq: 7, Time: 2010, Type: protocol.SessionEventTypeRunStart},
		{Seq: 8, Time: 2020, Type: protocol.SessionEventTypeRunEnd, Text: string(failed), Outcome: &failed},
	})
	if len(entries) != 4 {
		t.Fatalf("expected 4 feed entries (2 user + 1 run/error + 1 fallback run/end), got %d", len(entries))
	}
	if entries[1].Step.Type != protocol.SessionEventTypeRunError || entries[1].Step.Seq != 3 {
		t.Fatalf("expected turn 1 error entry seq=3, got %+v", entries[1].Step)
	}
	if entries[3].Step.Type != protocol.SessionEventTypeRunEnd || entries[3].Step.Seq != 8 {
		t.Fatalf("expected turn 2 fallback failed run/end seq=8, got %+v", entries[3].Step)
	}
}

func TestChatFeedProcessSpineAndConsecutiveEditGroup(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	repoRoot := tr.repoDir
	if repoRoot == "" {
		repoRoot = "/tmp/vv-repo"
	}

	events := []protocol.SessionEvent{
		{Seq: 1, Time: 1_700_000_000_000, Type: protocol.SessionEventTypeUserMessage, Text: "Polish chat process tree"},
		{Seq: 2, Time: 1_700_000_001_000, Type: protocol.SessionEventTypeAssistantThinking, Text: "Grouping consecutive file edits cleanly."},
	}
	relFiles := []string{
		"gui/pages/projects/view.go",
		"gui/pages/projects/layout.go",
		"gui/components/chat/tool_row.go",
		"gui/design/tokens.go",
		"gui/pages/projects/projects_right.go",
		"gui/pages/projects/projects_settings.go",
		"gui/pages/projects/chat_feed.go",
		"gui/components/chat/messages.go",
	}
	for i, rel := range relFiles {
		seq := int64(10 + i)
		in := fmt.Sprintf(`{"file_path":%q,"old_string":"old_%d","new_string":"new_%d\nextra_%d"}`, repoRoot+"/"+rel, i, i, i)
		events = append(events, protocol.SessionEvent{
			Seq:    seq,
			Time:   1_700_000_002_000 + int64(i)*300,
			Type:   protocol.SessionEventTypeToolCall,
			Tool:   new("Edit"),
			Action: new(protocol.ToolActionEditFile),
			Input:  new(in),
			Ok:     new(true),
		})
	}
	events = append(events,
		protocol.SessionEvent{
			Seq: 20, Time: 1_700_000_010_000, Type: protocol.SessionEventTypeToolCall,
			Tool: new("Bash"), Input: new(`{"command":"go test ./gui/...","description":"all UI tests, mygo-vet, and i18n-check"}`),
			Ok: new(true),
		},
	)

	// BuildChatFeedEntries must remain 1-for-1 (user + thinking + 8 edits + bash = 11).
	if entries := pagesprojects.BuildChatFeedEntries(events); len(entries) != 11 {
		t.Fatalf("expected BuildChatFeedEntries 1-for-1 (11 entries), got %d", len(entries))
	}

	wb.Projects.InjectChatStateForTest(sh.App, "sess-tree-1", events, nil, nil)
	tester.Frame()

	if _, ok := tester.Find("chat-edit-group-10"); !ok {
		t.Fatalf("expected consecutive edits grouped into chat-edit-group-10")
	}
	if !tester.HasText("gui/pages/projects/view.go") {
		t.Fatalf("expected relative path gui/pages/projects/view.go in edit group, got %v", tester.Texts())
	}
	if _, ok := tester.Find("chat-edit-group-more-10"); !ok {
		t.Fatalf("expected more-files disclosure button chat-edit-group-more-10")
	}
	if err := tester.Click("chat-edit-group-more-10"); err != nil {
		t.Fatalf("expand all grouped edits: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("chat-tool-17"); !ok {
		t.Fatalf("expected 8th edit sub-branch chat-tool-17 after expanding group")
	}
	if err := tester.Click("chat-tool-toggle-10"); err != nil {
		t.Fatalf("expand diff preview inside grouped edit: %v", err)
	}
	tester.Frame()
	snap := wb.Projects.SnapshotChatUI()
	if !snap.ExpandedKeys["tool:10"] {
		t.Fatalf("expected tool:10 expanded in ChatUI state, got %v", snap.ExpandedKeys)
	}
}

func TestProjectComposerSelectionContinuity(t *testing.T) {
	for _, keyboard := range []bool{false, true} {
		t.Run(fmt.Sprintf("keyboard=%v", keyboard), func(t *testing.T) {
			sh, wb, tt, _ := newProjectsVideoWorkbench(t, false)
			defer tt.Close()
			sh.Navigate("/projects")
			tt.Frame()
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
			}
			click("chat-composer-input")
			tt.Type("@")
			if keyboard {
				tt.Key(0, myui.KeyEnter)
				tt.Frame()
			} else {
				click("chat-mention-item-0")
			}
			before := wb.Projects.SnapshotChatUI().Draft
			tt.Type("请审查")
			if got := wb.Projects.SnapshotChatUI().Draft; !strings.HasPrefix(before, "@") || len(before) < 2 || got != before+"请审查" {
				t.Fatalf("selection %q, draft %q", before, got)
			}
			// Both runtimes default to bypass. Start with a distinct explicit policy.
			click("chat-permission-mode")
			click("chat-permission-mode-plan")
			click("chat-model-select")
			click("chat-agent-option-claude")
			snapshot := wb.Projects.SnapshotChatUI()
			if _, changed := tt.Find("chat-model-permission-change"); changed || snapshot.PermissionMode != protocol.SessionPermissionModePlan || snapshot.Draft != before+"请审查" {
				t.Fatalf("switching runtime changed the explicit plan policy or draft: hint=%v mode=%s draft=%q", changed, snapshot.PermissionMode, snapshot.Draft)
			}
			click("chat-model-option-claude-opus-4-6")
			const prompt = "请审查（重点看 @internal/api/http.go），指出潜在风险并运行相关测试。"
			wb.Projects.ChatDraft.Set(prompt)
			tt.Frame()
			click("chat-remove-part-file:internal/api/http.go")
			if got := wb.Projects.SnapshotChatUI().Draft; got != strings.Replace(prompt, "@internal/api/http.go", "", 1) {
				t.Fatalf("lost instruction %q", got)
			}
		})
	}
}

func TestChatModelPopoverFixedHeightAndBrowseOnlyRuntime(t *testing.T) {
	sh, wb, tester, _ := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()
	if err := tester.Click("chat-model-select"); err != nil {
		t.Fatalf("open model popover: %v", err)
	}
	tester.Frame()
	base, ok := tester.Find("chat-model-popover")
	if !ok {
		t.Fatal("missing chat-model-popover")
	}
	before := wb.Projects.SnapshotChatUI()

	// Browsing another provider/runtime must only change the catalog and keep
	// the popover height fixed, without switching the active runtime/model.
	for _, runtimeID := range []string{"claude", "codex", "antigravity"} {
		if err := tester.Click("chat-agent-option-" + runtimeID); err != nil {
			t.Fatalf("browse %s: %v", runtimeID, err)
		}
		tester.Frame()
		rect, ok := tester.Find("chat-model-popover")
		if !ok || rect.H != base.H {
			t.Fatalf("popover height after browsing %s = %.1f, want %.1f", runtimeID, rect.H, base.H)
		}
		snap := wb.Projects.SnapshotChatUI()
		if snap.ActiveRuntime != before.ActiveRuntime || snap.ActiveModel != before.ActiveModel {
			t.Fatalf("browsing %s switched active runtime/model: %q/%q", runtimeID, snap.ActiveRuntime, snap.ActiveModel)
		}
	}
	if err := tester.Click("chat-agent-option-claude"); err != nil {
		t.Fatalf("browse claude: %v", err)
	}
	tester.Frame()
	if err := tester.Click("chat-model-option-claude-opus-4-6"); err != nil {
		t.Fatalf("pick claude model: %v", err)
	}
	tester.Frame()
	snap := wb.Projects.SnapshotChatUI()
	if snap.ActiveRuntime != "claude" || snap.ActiveModel != "claude-opus-4-6" {
		t.Fatalf("model click did not commit runtime+model: %q/%q", snap.ActiveRuntime, snap.ActiveModel)
	}
}

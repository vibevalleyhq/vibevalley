package chat_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
)

func agentThemes() []struct {
	name string
	p    design.Palette
} {
	return []struct {
		name string
		p    design.Palette
	}{{"light", design.PaperLight}, {"dark", design.PaperDark}}
}

func assertAgentClean(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("unexpected Untracked reads (%d): %v", len(got), got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("unexpected StaticEffects (%d): %v", len(got), got)
	}
}

func contextSegments(items int) []chat.AgentContextSegment {
	mk := func(n int) []chat.AgentContextItem {
		out := make([]chat.AgentContextItem, 0, n)
		for i := range n {
			out = append(out, chat.AgentContextItem{Label: fmt.Sprintf("item %d", i), Tokens: 500 + i*37})
		}
		return out
	}
	return []chat.AgentContextSegment{
		{ID: "messages", Label: "Messages", Tokens: 61_200, Items: mk(items)},
		{ID: "system", Label: "System", Tokens: 8_400, Items: mk(2)},
		{ID: "mcp", Label: "MCP", Tokens: 12_000},
		{ID: "skills", Label: "Skills", Tokens: 4_100, Items: mk(1)},
		{ID: "deferred", Label: "Deferred", Tokens: 30_000, Hatched: true},
	}
}

func TestAgentThinkingAndLimits(t *testing.T) {
	for _, th := range agentThemes() {
		for _, motionOff := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/motionOff=%v", th.name, motionOff), func(t *testing.T) {
				p := th.p
				design.SetMotionDisabled(motionOff)
				t.Cleanup(design.ResetMotionOverride)
				expanded := myui.NewSignal("")
				reasoning := myui.NewSignal(false)
				upgraded := 0
				tt := myui.NewTester(func() {
					design.ApplyTheme(p)
					myui.Column().Style(style.Padding(12), style.Gap(10), style.Width(560), style.Height(1100)).Children(func() {
						for _, m := range []chat.ThinkingMode{chat.ThinkingWave, chat.ThinkingSpin, chat.ThinkingStars, chat.ThinkingInfinity, chat.ThinkingTimer} {
							chat.AgentThinking(chat.AgentThinkingProps{Mode: m, Label: "Planning the migration", Detail: "3 files", ElapsedSec: 14, Active: true}, p)
							chat.AgentThinking(chat.AgentThinkingProps{Mode: m, Active: false}, p)
						}
						chat.ReasoningBlock(chat.ReasoningBlockProps{Streaming: true, Text: "Weighing two options…"}, p)
						chat.ReasoningBlock(chat.ReasoningBlockProps{ID: "settled", Duration: 8400 * time.Millisecond, Text: "Settled reasoning body", Expanded: reasoning}, p)
						chat.AgentLimitsCard(chat.AgentLimitsProps{
							Title: "Usage", PlanLabel: "Max", OnUpgrade: func() { upgraded++ },
							ContextLimit: 200_000, ContextSegments: contextSegments(6), Expanded: expanded,
							Quotas: []chat.AgentQuota{
								{Label: "5-hour", Ratio: 0.42, ValueLabel: "42%", ResetLabel: "Resets in 2h 14m"},
								{Label: "Weekly", Ratio: 0.93, ValueLabel: "93%", ResetLabel: "Resets Mon 09:00"},
							},
							Items: []chat.AgentLimitItem{{Label: "Requests", Used: 80, Limit: 100}},
						}, p)
						chat.AgentLimitsCard(chat.AgentLimitsProps{}, p)
						chat.AgentLimitsCard(chat.AgentLimitsProps{ContextSegments: []chat.AgentContextSegment{{Label: strings.Repeat("Long ", 30), Tokens: 0}}}, p)
					})
				}, 560, 1100)
				tt.Frame()
				if motionOff == false {
					tt.Advance(300 * time.Millisecond)
				}
				if !tt.HasText("0:14") || !tt.HasText("Thinking…") {
					t.Fatalf("missing timer or shimmer label; texts=%v", tt.Texts())
				}
				if tt.HasText("Settled reasoning body") {
					t.Fatalf("settled reasoning must start collapsed")
				}
				if !tt.HasText("Thought for 8.4s") {
					t.Fatalf("settled title missing")
				}
				if err := tt.Click("reasoning-toggle-settled"); err != nil {
					t.Fatalf("click reasoning-toggle-settled: %v", err)
				}
				if !reasoning.Peek() {
					t.Fatalf("reasoning did not expand")
				}
				if err := tt.Click("limits-seg-messages"); err != nil {
					t.Fatalf("click limits-seg-messages: %v", err)
				}
				if expanded.Peek() != "messages" {
					t.Fatalf("expanded = %q", expanded.Peek())
				}
				if err := tt.Click("limits-seg-system"); err != nil {
					t.Fatalf("click limits-seg-system: %v", err)
				}
				if expanded.Peek() != "system" {
					t.Fatalf("expanded = %q", expanded.Peek())
				}
				if err := tt.Click("limits-seg-system"); err != nil || expanded.Peek() != "" {
					t.Fatalf("second click should collapse: err=%v expanded=%q", err, expanded.Peek())
				}
				if err := tt.Click("agent-limits-upgrade"); err != nil || upgraded != 1 {
					t.Fatalf("upgrade click err=%v n=%d", err, upgraded)
				}
				assertAgentClean(t, tt)
			})
		}
	}
}

func TestComposerSuite(t *testing.T) {
	for _, th := range agentThemes() {
		for _, motionOff := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/motionOff=%v", th.name, motionOff), func(t *testing.T) {
				p := th.p
				design.SetMotionDisabled(motionOff)
				t.Cleanup(design.ResetMotionOverride)
				draft := myui.NewSignal("")
				running := myui.NewSignal(false)
				var perm chat.PermissionMode
				var sent, stopped, attach, mic, model, steered, dismissed, pillRemoved, cancelled int
				var effort int
				var steerID string
				tt := myui.NewTester(func() {
					design.ApplyTheme(p)
					myui.Column().Style(style.Padding(12), style.Gap(14), style.Width(720), style.Height(1300)).Children(func() {
						chat.ComposerLoader(chat.ComposerLoaderProps{Label: "Building", Stage: "2/4", Progress: 0.5, OnCancel: func() { cancelled++ }}, p)
						chat.ComposerLoader(chat.ComposerLoaderProps{Active: true, Body: func() {
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(60), style.Radius(16), style.Background(p.Elevated))
						}}, p)
						chat.ComposerLoader(chat.ComposerLoaderProps{Active: false, Radius: 4, Body: func() {
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(20))
						}}, p)
						chat.ComposerAttachments(chat.ComposerAttachmentsProps{Items: []chat.ComposerAttachment{
							{ID: "a", Name: "screenshot.png", Meta: "PNG · 1.2 MB", Kind: chat.AttachImage},
							{ID: "b", Name: "spec", Meta: "PDF", Kind: chat.AttachDocument, Uploading: true, Progress: 0.4},
							{ID: "c", Name: "budget.xlsx", Kind: chat.AttachSpreadsheet, Uploading: true, Progress: 0},
							{ID: "d", Name: "deck.pptx", Kind: chat.AttachPresentation, Uploading: true, Progress: 1},
							{ID: "e", Name: "main.go", Kind: chat.AttachCode},
							{ID: "f", Name: strings.Repeat("very-long-clip-name-", 8) + ".mp4", Kind: chat.AttachVideo},
						}, OnDismiss: func(string) { dismissed++ }, OnOpen: func(string) {}}, p)
						chat.ContextPills(chat.ContextPillsProps{Items: []chat.ContextPill{
							{ID: "pf", Kind: chat.PillFile, Label: "@gui/design/tokens.go"},
							{ID: "pc", Kind: chat.PillCommand, Label: "/review"},
							{ID: "pi", Kind: chat.PillIssue, Label: "#4821"},
							{ID: "pg", Kind: chat.PillGitRef, Label: "feat/agent-suite"},
						}, OnRemove: func(string) { pillRemoved++ }}, p)
						chat.QueuedPromptsBar(chat.QueuedPromptsBarProps{Items: []chat.QueuedPrompt{
							{ID: "q1", Text: "Then run the whole test suite"}, {ID: "q2", Text: strings.Repeat("and clean up ", 20)},
						}, OnSteer: func(id string) { steered++; steerID = id }, OnRemove: func(string) {}, OnClear: func() {}}, p)
						chat.ComposerPanel(chat.ComposerPanelProps{
							Draft: draft, RunningSig: running,
							Attachments: chat.ComposerAttachmentsProps{Items: []chat.ComposerAttachment{{ID: "z", Name: "x.png", Kind: chat.AttachImage}}},
							Pills:       chat.ContextPillsProps{Items: []chat.ContextPill{{ID: "zp", Kind: chat.PillFile, Label: "@a.go"}}},
							Queue:       &chat.QueuedPromptsBarProps{Items: []chat.QueuedPrompt{{ID: "pq", Text: "next"}}},
							Status:      &chat.ComposerStatusTabProps{Branch: "feat/x", Added: 120, Removed: 8, Project: "vibevalley", ContextPct: 42, OnBranch: func() {}},
							Permission:  chat.PermissionAuto, OnPermission: func(m chat.PermissionMode) { perm = m },
							Model: "Claude Opus", Engine: "claude", Effort: 2, OnEffort: func(n int) { effort = n }, OnModel: func() { model++ },
							OnAttach: func() { attach++ }, OnMic: func() { mic++ },
							OnSend: func() { sent++ }, OnStop: func() { stopped++ },
						}, p)
						chat.ComposerStatusTab(chat.ComposerStatusTabProps{Branch: strings.Repeat("branch", 30), Project: "p", ContextPct: 150}, p)
					})
				}, 720, 1300)
				tt.Frame()
				tt.Advance(120 * time.Millisecond)
				for _, label := range []string{"composer-loader-cancel", "attachment-dismiss-a", "pill-remove-pc", "queued-steer-q1",
					"composer-permission", "composer-effort", "composer-model", "composer-attach", "composer-mic", "composer-send", "composer-stop"} {
					if label == "composer-stop" {
						running.Set(true)
						tt.Frame()
					}
					if err := tt.Click(label); err != nil {
						t.Fatalf("click %s: %v", label, err)
					}
				}
				running.Set(false)
				tt.Frame()
				if err := tt.Focus("composer-input"); err != nil {
					t.Fatalf("focus input: %v", err)
				}
				tt.Type("ship it")
				if draft.Peek() != "ship it" {
					t.Fatalf("draft = %q", draft.Peek())
				}
				if cancelled != 1 || dismissed != 1 || pillRemoved != 1 || steered != 1 || steerID != "q1" || perm != chat.PermissionPlan ||
					effort != 3 || model != 1 || attach != 1 || mic != 1 || sent != 1 || stopped != 1 {
					t.Fatalf("callbacks cancel=%d dismiss=%d pill=%d steer=%d/%s perm=%q effort=%d model=%d attach=%d mic=%d sent=%d stop=%d",
						cancelled, dismissed, pillRemoved, steered, steerID, perm, effort, model, attach, mic, sent, stopped)
				}
				assertAgentClean(t, tt)
			})
		}
	}
}

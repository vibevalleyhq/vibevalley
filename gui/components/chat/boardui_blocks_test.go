package chat_test

import (
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestBoardUIAgenticBlocks(t *testing.T) {
	p := design.PaperLight
	design.SetMotionDisabled(true)
	t.Cleanup(design.ResetMotionOverride)

	cancelled := 0
	upgraded := 0
	openedURL := ""
	qSel := myui.NewSignal("fast")
	submitted := ""
	skipped := 0

	tt := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Column().Style(style.Padding(12), style.Gap(10), style.Width(640), style.Height(900)).Children(func() {
			chat.AgentThinking(chat.AgentThinkingProps{Mode: chat.ThinkingWave, Label: "Planning", Active: true}, p)
			chat.AgentThinking(chat.AgentThinkingProps{Mode: chat.ThinkingSpin, Label: "Indexing", Active: true}, p)
			chat.AgentThinking(chat.AgentThinkingProps{Mode: chat.ThinkingStars, Label: "Synthesizing", Active: true}, p)
			chat.AgentThinking(chat.AgentThinkingProps{Mode: chat.ThinkingTimer, Label: "Running tests", ElapsedSec: 12, Active: true}, p)

			chat.ComposerLoader(chat.ComposerLoaderProps{
				Label:    "Building workspace",
				Stage:    "step 2/4",
				Progress: 0.5,
				OnCancel: func() { cancelled++ },
			}, p)

			chat.AgentLimitsCard(chat.AgentLimitsProps{
				Title:     "Agent Quotas",
				PlanLabel: "Pro",
				Items: []chat.AgentLimitItem{
					{Label: "Context", Used: 64, Limit: 100, UsedLabel: "64k / 100k", ResetLabel: "Resets in 2h"},
					{Label: "Requests", Used: 92, Limit: 100, UsedLabel: "92 / 100"},
				},
				OnUpgrade: func() { upgraded++ },
			}, p)

			chat.WebSearchTrail(chat.WebSearchTrailProps{
				Query:     "mygo run-once signals",
				Searching: false,
				Sources: []chat.WebSearchSource{
					{Title: "MyGo UI Guide", Domain: "mygo.dev", Snippet: "Run-once reactive primitives.", URL: "https://mygo.dev/ui"},
				},
				OnOpen: func(src chat.WebSearchSource) { openedURL = src.URL },
			}, p)

			chat.Questionnaire(chat.QuestionnaireProps{
				Title:  "Choose strategy",
				Prompt: "How should we proceed with migration?",
				Options: []chat.QuestionOption{
					{ID: "fast", Label: "Incremental", Desc: "Land additive primitives first"},
					{ID: "full", Label: "Rewrite", Desc: "Replace all callers at once"},
				},
				Selected:    qSel,
				SubmitLabel: "Apply",
				OnSubmit:    func(v string) { submitted = v },
				OnSkip:      func() { skipped++ },
			}, p)
		})
	}, 640, 900)

	tt.Frame()

	if err := tt.Click("composer-loader-cancel"); err != nil {
		t.Fatalf("click composer-loader-cancel: %v", err)
	}
	if err := tt.Click("agent-limits-upgrade"); err != nil {
		t.Fatalf("click agent-limits-upgrade: %v", err)
	}
	if err := tt.Click("web-search-source-0"); err != nil {
		t.Fatalf("click web-search-source-0: %v", err)
	}
	if err := tt.Click("questionnaire-opt-full"); err != nil {
		t.Fatalf("click questionnaire-opt-full: %v", err)
	}
	if err := tt.Click("questionnaire-submit"); err != nil {
		t.Fatalf("click questionnaire-submit: %v", err)
	}
	if err := tt.Click("questionnaire-skip"); err != nil {
		t.Fatalf("click questionnaire-skip: %v", err)
	}

	if cancelled != 1 || upgraded != 1 || openedURL != "https://mygo.dev/ui" {
		t.Fatalf("callbacks = cancel:%d upgrade:%d url:%q", cancelled, upgraded, openedURL)
	}
	if submitted != "full" || skipped != 1 {
		t.Fatalf("questionnaire = submitted:%q skipped:%d", submitted, skipped)
	}
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("unexpected Untracked reads (%d): %v", len(got), got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("unexpected StaticEffects (%d): %v", len(got), got)
	}
}

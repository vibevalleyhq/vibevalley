package chat_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
)

type flowCase struct {
	name   string
	p      design.Palette
	motion bool
}

func flowCases() []flowCase {
	var out []flowCase
	for _, pal := range []struct {
		n string
		p design.Palette
	}{{"light", design.PaperLight}, {"dark", design.PaperDark}} {
		for _, motion := range []bool{false, true} {
			out = append(out, flowCase{fmt.Sprintf("%s/motion=%v", pal.n, motion), pal.p, motion})
		}
	}
	return out
}

// flowTester mounts body in a tall column and returns the tester; motion=true runs with animation on.
func flowTester(t *testing.T, c flowCase, h float32, body func()) *myui.Tester {
	t.Helper()
	design.SetMotionDisabled(!c.motion)
	t.Cleanup(design.ResetMotionOverride)
	tt := myui.NewTester(func() {
		design.ApplyTheme(c.p)
		myui.Column().Style(style.Padding(12), style.Gap(10), style.Width(640), style.Height(h)).Children(body)
	}, 640, h)
	tt.Frame()
	return tt
}

func flowClick(t *testing.T, tt *myui.Tester, labels ...string) {
	t.Helper()
	for _, l := range labels {
		if err := tt.Click(l); err != nil {
			t.Fatalf("click %s: %v", l, err)
		}
	}
}

func flowClean(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("unexpected Untracked reads (%d): %v", len(got), got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("unexpected StaticEffects (%d): %v", len(got), got)
	}
}

func flowAnimate(tt *myui.Tester) {
	for range 4 {
		tt.Advance(200 * time.Millisecond)
	}
}

func TestAgentFlowCards(t *testing.T) {
	for _, c := range flowCases() {
		t.Run(c.name, func(t *testing.T) {
			p := c.p
			var approve, revise, once, always, deny, prev, next, up, down, cp, retry, mute, end, opened int
			var restored []chat.CheckpointScope
			fb := myui.NewSignal(chat.FeedbackNone)
			cited := ""
			tt := flowTester(t, c, 3400, func() {
				chat.PlanApprovalCard(chat.PlanApprovalCardProps{
					Steps: []chat.PlanStep{
						{Title: "Read the settings schema", State: chat.AgentStepDone, Files: []string{"gui/pages/settings/schema.go"}},
						{Title: "Wire the store", Detail: "Replace the in-memory shadow with the store slice", State: chat.AgentStepRunning, Files: []string{"internal/store/client/settings.go", "README.md"}},
						{Title: "Add tests", State: chat.AgentStepPending},
					},
					OnApprove: func() { approve++ }, OnRevise: func() { revise++ },
				}, p)
				chat.ConfirmationCard(chat.ConfirmationCardProps{
					Title: "Run shell command", Description: "The agent wants to run a command in your workspace.",
					Command: "rm -rf ./dist && go build ./...", Risk: chat.RiskMedium, Reason: "Deletes files",
					OnAllowOnce: func() { once++ }, OnAlways: func() { always++ }, OnDeny: func() { deny++ },
				}, p)
				chat.CheckpointMarker(chat.CheckpointMarkerProps{Time: "14:02", OnRestore: func(s chat.CheckpointScope) { restored = append(restored, s) }}, p)
				myui.Row().Style(style.Gap(12)).Children(func() {
					chat.BranchPicker(chat.BranchPickerProps{Index: 2, Total: 3, OnPrev: func() { prev++ }, OnNext: func() { next++ }}, p)
					chat.FeedbackBar(chat.FeedbackBarProps{
						Selected: fb, OnUp: func() { up++ }, OnDown: func() { down++ },
						OnCopy: func() { cp++ }, OnRetry: func() { retry++ },
					}, p)
				})
				chat.WebSearchTrail(chat.WebSearchTrailProps{
					Query: "mygo run-once signals", Searching: true,
					Steps: []chat.SearchStep{
						{Kind: chat.SearchKindSearch, Title: "Searching the web", Query: "mygo run-once", State: chat.AgentStepDone, Sources: []chat.WebSearchSource{
							{Title: "MyGo UI Guide", Domain: "mygo.dev", Snippet: "Run-once reactive primitives.", URL: "https://mygo.dev/ui"},
							{Title: "Signals", Domain: "www.solidjs.com", URL: "https://solidjs.com"},
						}},
						{Kind: chat.SearchKindRead, Title: "Reading mygo.dev", State: chat.AgentStepRunning},
						{Kind: chat.SearchKindReason, Title: "Comparing results", State: chat.AgentStepPending},
					},
					OnOpen: func(s chat.WebSearchSource) { cited = s.URL },
				}, p)
				chat.InlineCitation(chat.InlineCitationProps{
					Index: 1, Source: chat.WebSearchSource{Title: "MyGo UI Guide", Domain: "mygo.dev", Snippet: "Run-once reactive primitives.", URL: "https://mygo.dev/ui"},
					OnOpen: func(s chat.WebSearchSource) { opened++; cited = s.URL },
				}, p)
				chat.VoiceConversationBar(chat.VoiceConversationBarProps{
					State: chat.VoiceSpeaking, Transcript: strings.Repeat("and then the agent said something quite long ", 12),
					Levels: []float32{0.1, 0.5, 0.9, 0.3}, OnMute: func() { mute++ }, OnEnd: func() { end++ },
				}, p)
				for _, st := range []chat.VoiceState{chat.VoiceIdle, chat.VoiceListening, chat.VoiceThinking, chat.VoiceSpeaking} {
					chat.VoiceOrb(chat.VoiceOrbProps{State: st, Level: 0.7, Size: 72}, p)
				}
			})
			if c.motion {
				flowAnimate(tt)
			}
			flowClick(t, tt, "plan-revise", "plan-approve",
				"confirmation-deny", "confirmation-always", "confirmation-allow-once",
				"branch-prev", "branch-next", "feedback-up", "feedback-down", "feedback-down", "feedback-copy", "feedback-retry",
				"voice-mute", "voice-end", "web-search-step-0-source-0")
			if err := tt.Hover("checkpoint-marker"); err != nil {
				t.Fatalf("hover checkpoint: %v", err)
			}
			flowClick(t, tt, "checkpoint-restore-code", "checkpoint-restore-chat", "checkpoint-restore-both")
			flowClick(t, tt, "inline-citation-1")
			flowClick(t, tt, "inline-citation-open-1")
			if c.motion {
				flowAnimate(tt)
			}
			if approve != 1 || revise != 1 || once != 1 || always != 1 || deny != 1 || prev != 1 || next != 1 {
				t.Fatalf("callbacks approve=%d revise=%d once=%d always=%d deny=%d prev=%d next=%d", approve, revise, once, always, deny, prev, next)
			}
			if up != 1 || down != 2 || cp != 1 || retry != 1 || mute != 1 || end != 1 || opened != 1 {
				t.Fatalf("callbacks up=%d down=%d copy=%d retry=%d mute=%d end=%d opened=%d", up, down, cp, retry, mute, end, opened)
			}
			if fb.Peek() != chat.FeedbackNone {
				t.Fatalf("feedback toggled twice should clear, got %q", fb.Peek())
			}
			if !slices.Equal(restored, []chat.CheckpointScope{chat.CheckpointCode, chat.CheckpointChat, chat.CheckpointBoth}) {
				t.Fatalf("restored = %v", restored)
			}
			if cited != "https://mygo.dev/ui" {
				t.Fatalf("cited = %q", cited)
			}
			flowClean(t, tt)
		})
	}
}

func TestAgentFlowHighRiskAndBranchEdges(t *testing.T) {
	for _, c := range flowCases() {
		t.Run(c.name, func(t *testing.T) {
			var once, prev, next int
			tt := flowTester(t, c, 700, func() {
				chat.ConfirmationCard(chat.ConfirmationCardProps{
					Title: strings.Repeat("Dangerous ", 20), Command: strings.Repeat("sudo rm -rf / --no-preserve-root ", 30),
					Risk: chat.RiskHigh, Reason: "Irreversible", OnAllowOnce: func() { once++ },
				}, c.p)
				chat.BranchPicker(chat.BranchPickerProps{Index: 1, Total: 1, OnPrev: func() { prev++ }, OnNext: func() { next++ }}, c.p)
				chat.ConfirmationCard(chat.ConfirmationCardProps{}, c.p)
			})
			flowClick(t, tt, "confirmation-allow-once", "branch-prev", "branch-next")
			if once != 1 || prev != 0 || next != 0 {
				t.Fatalf("once=%d prev=%d next=%d (edge arrows must be inert)", once, prev, next)
			}
			flowClean(t, tt)
		})
	}
}

func TestAgentFlowQuestionnaireSteps(t *testing.T) {
	for _, c := range flowCases() {
		t.Run(c.name, func(t *testing.T) {
			step := myui.NewSignal(0)
			answers := myui.NewSignalFunc(map[string][]string{}, func(a, b map[string][]string) bool { return false })
			other := myui.NewSignalFunc(map[string]string{}, func(a, b map[string]string) bool { return false })
			var got map[string][]string
			tt := flowTester(t, c, 700, func() {
				chat.Questionnaire(chat.QuestionnaireProps{
					Title: "Migration plan",
					Steps: []chat.QuestionStep{
						{ID: "s1", Title: "Strategy", Prompt: "How should we proceed?", Options: []chat.QuestionOption{{ID: "a", Label: "Incremental", Desc: "Additive first"}, {ID: "b", Label: "Rewrite"}}},
						{ID: "s2", Title: "Targets", Multi: true, Options: []chat.QuestionOption{{ID: "x", Label: "iOS"}, {ID: "y", Label: "Android"}, {ID: "z", Label: "Desktop"}}, AllowOther: true},
						{ID: "s3", Title: "Notes", Options: []chat.QuestionOption{{ID: "n", Label: "None"}}, AllowOther: true},
					},
					Step: step, Answers: answers, OtherText: other,
					OnSubmitAnswers: func(m map[string][]string) { got = m },
					OnSkip:          func() {},
				}, c.p)
			})
			if c.motion {
				flowAnimate(tt)
			}
			if tt.Click("questionnaire-prev") == nil {
				t.Fatal("Previous must not exist on the first step")
			}
			flowClick(t, tt, "questionnaire-opt-s1-a", "questionnaire-opt-s1-b")
			if v := answers.Peek()["s1"]; !slices.Equal(v, []string{"b"}) {
				t.Fatalf("single select = %v", v)
			}
			flowClick(t, tt, "questionnaire-next")
			if step.Peek() != 1 {
				t.Fatalf("step = %d, want 1", step.Peek())
			}
			flowClick(t, tt, "questionnaire-opt-s2-x", "questionnaire-opt-s2-y", "questionnaire-opt-s2-x")
			if v := answers.Peek()["s2"]; !slices.Equal(v, []string{"y"}) {
				t.Fatalf("multi select = %v", v)
			}
			flowClick(t, tt, "questionnaire-other-s2")
			tt.Type("Wear OS")
			if v := answers.Peek()["s2"]; !slices.Equal(v, []string{"y", "other:Wear OS"}) {
				t.Fatalf("Other must auto-tick on typing, got %v", v)
			}
			if other.Peek()["s2"] != "Wear OS" {
				t.Fatalf("OtherText mirror = %v", other.Peek())
			}
			flowClick(t, tt, "questionnaire-other-toggle-s2")
			if v := answers.Peek()["s2"]; !slices.Equal(v, []string{"y"}) {
				t.Fatalf("untick Other = %v", v)
			}
			flowClick(t, tt, "questionnaire-prev")
			if step.Peek() != 0 {
				t.Fatalf("step = %d, want 0", step.Peek())
			}
			flowClick(t, tt, "questionnaire-step-3")
			if step.Peek() != 2 {
				t.Fatalf("pill nav step = %d, want 2", step.Peek())
			}
			flowClick(t, tt, "questionnaire-opt-s3-n", "questionnaire-other-s3")
			tt.Type("later")
			if v := answers.Peek()["s3"]; !slices.Equal(v, []string{"other:later"}) {
				t.Fatalf("single-select Other replaces pick, got %v", v)
			}
			if tt.Click("questionnaire-next") == nil {
				t.Fatal("Next must be replaced by Submit on the last step")
			}
			flowClick(t, tt, "questionnaire-submit")
			if len(got["s1"]) != 1 || len(got["s2"]) != 1 || got["s3"][0] != "other:later" {
				t.Fatalf("submitted = %v", got)
			}
			if c.motion {
				flowAnimate(tt)
			}
			flowClean(t, tt)
		})
	}
}

func TestAgentFlowLegacyModesAndWorstCase(t *testing.T) {
	for _, c := range flowCases() {
		t.Run(c.name, func(t *testing.T) {
			sel := myui.NewSignal("a")
			var submitted string
			var skipped int
			many := make([]chat.QuestionStep, 20)
			for i := range many {
				many[i] = chat.QuestionStep{ID: fmt.Sprint("q", i), Title: strings.Repeat("Very long step title ", 8), Prompt: strings.Repeat("prompt ", 80),
					Options: []chat.QuestionOption{{ID: "o", Label: strings.Repeat("长标签 label ", 20), Desc: strings.Repeat("desc ", 60)}}, AllowOther: i%2 == 0}
			}
			tt := flowTester(t, c, 2600, func() {
				chat.Questionnaire(chat.QuestionnaireProps{
					Title: "Legacy", Prompt: "Pick", Selected: sel,
					Options:  []chat.QuestionOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}},
					OnSubmit: func(v string) { submitted = v }, OnSkip: func() { skipped++ },
				}, c.p)
				chat.WebSearchTrail(chat.WebSearchTrailProps{Query: "q", Sources: []chat.WebSearchSource{{Title: "T", Domain: "例.com"}, {}}, OnOpen: func(chat.WebSearchSource) {}}, c.p)
				chat.WebSearchTrail(chat.WebSearchTrailProps{Steps: []chat.SearchStep{{Title: strings.Repeat("x", 300), Query: strings.Repeat("y ", 200), Sources: []chat.WebSearchSource{{Title: strings.Repeat("z", 200)}}}}}, c.p)
				chat.Questionnaire(chat.QuestionnaireProps{Title: "Empty", Options: nil}, c.p)
				chat.Questionnaire(chat.QuestionnaireProps{Steps: []chat.QuestionStep{{ID: "e", Title: "No options"}}}, c.p)
				chat.PlanApprovalCard(chat.PlanApprovalCardProps{Approved: true, Steps: nil}, c.p)
				chat.PlanApprovalCard(chat.PlanApprovalCardProps{Approved: true, Steps: []chat.PlanStep{{Title: strings.Repeat("T", 300), Detail: strings.Repeat("d ", 300), Files: []string{strings.Repeat("a/", 100) + "f.go"}}}}, c.p)
				chat.InlineCitation(chat.InlineCitationProps{Index: 99, Source: chat.WebSearchSource{}}, c.p)
				chat.VoiceConversationBar(chat.VoiceConversationBarProps{State: chat.VoiceThinking, Muted: true}, c.p)
				chat.VoiceOrb(chat.VoiceOrbProps{State: chat.VoiceListening, LevelFn: func() float32 { return 9 }}, c.p)
				chat.CheckpointMarker(chat.CheckpointMarkerProps{}, c.p)
				chat.FeedbackBar(chat.FeedbackBarProps{Copied: myui.NewSignal(true)}, c.p)
				chat.BranchPicker(chat.BranchPickerProps{Index: 99, Total: 0}, c.p)
			})
			flowClick(t, tt, "questionnaire-opt-b", "questionnaire-submit", "questionnaire-skip", "web-search-source-0")
			if submitted != "b" || skipped != 1 {
				t.Fatalf("legacy questionnaire submitted=%q skipped=%d", submitted, skipped)
			}
			many2 := myui.NewSignal(0)
			tt2 := flowTester(t, c, 1400, func() {
				chat.Questionnaire(chat.QuestionnaireProps{Steps: many, Step: many2}, c.p)
			})
			flowClick(t, tt2, "questionnaire-step-20", "questionnaire-submit", "questionnaire-prev")
			if many2.Peek() != 18 {
				t.Fatalf("20-step navigation ended at %d", many2.Peek())
			}
			if c.motion {
				flowAnimate(tt)
				flowAnimate(tt2)
			}
			flowClean(t, tt)
			flowClean(t, tt2)
		})
	}
}

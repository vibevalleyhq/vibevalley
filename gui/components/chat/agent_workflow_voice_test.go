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
			var prev, next, up, down, cp, retry, mute, end, opened int
			var restored []chat.CheckpointScope
			fb := myui.NewSignal(chat.FeedbackNone)
			cited := ""
			tt := flowTester(t, c, 2400, func() {
				chat.CheckpointBar(chat.CheckpointBarProps{
					Kind:      chat.CheckpointBarCheckpoint,
					Time:      "14:02",
					Summary:   "Saved 12k tokens",
					OnRestore: func(s chat.CheckpointScope) { restored = append(restored, s) },
				}, p)
				myui.Row().Style(style.Gap(12)).Children(func() {
					chat.BranchPicker(chat.BranchPickerProps{Index: 2, Total: 3, OnPrev: func() { prev++ }, OnNext: func() { next++ }}, p)
					chat.FeedbackBar(chat.FeedbackBarProps{
						Selected: fb, OnUp: func() { up++ }, OnDown: func() { down++ },
						OnCopy: func() { cp++ }, OnRetry: func() { retry++ },
					}, p)
				})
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
			flowClick(t, tt,
				"branch-prev", "branch-next", "feedback-up", "feedback-down", "feedback-down", "feedback-copy", "feedback-retry",
				"voice-mute", "voice-end")
			if err := tt.Hover("checkpoint-bar"); err != nil {
				t.Fatalf("hover checkpoint: %v", err)
			}
			flowClick(t, tt, "checkpoint-bar-restore")
			flowClick(t, tt, "inline-citation-1")
			flowClick(t, tt, "inline-citation-open-1")
			if c.motion {
				flowAnimate(tt)
			}
			if prev != 1 || next != 1 {
				t.Fatalf("callbacks prev=%d next=%d", prev, next)
			}
			if up != 1 || down != 2 || cp != 1 || retry != 1 || mute != 1 || end != 1 || opened != 1 {
				t.Fatalf("callbacks up=%d down=%d copy=%d retry=%d mute=%d end=%d opened=%d", up, down, cp, retry, mute, end, opened)
			}
			if fb.Peek() != chat.FeedbackNone {
				t.Fatalf("feedback toggled twice should clear, got %q", fb.Peek())
			}
			if !slices.Equal(restored, []chat.CheckpointScope{chat.CheckpointBoth}) {
				t.Fatalf("restored = %v", restored)
			}
			if cited != "https://mygo.dev/ui" {
				t.Fatalf("cited = %q", cited)
			}
			flowClean(t, tt)
		})
	}
}

func TestAgentFlowBranchEdgesAndWorstCase(t *testing.T) {
	for _, c := range flowCases() {
		t.Run(c.name, func(t *testing.T) {
			var prev, next int
			tt := flowTester(t, c, 1200, func() {
				chat.BranchPicker(chat.BranchPickerProps{Index: 1, Total: 1, OnPrev: func() { prev++ }, OnNext: func() { next++ }}, c.p)
				chat.InlineCitation(chat.InlineCitationProps{Index: 99, Source: chat.WebSearchSource{}}, c.p)
				chat.VoiceConversationBar(chat.VoiceConversationBarProps{State: chat.VoiceThinking, Muted: true}, c.p)
				chat.VoiceOrb(chat.VoiceOrbProps{State: chat.VoiceListening, LevelFn: func() float32 { return 9 }}, c.p)
				chat.CheckpointBar(chat.CheckpointBarProps{Kind: chat.CheckpointBarCompacted}, c.p)
				chat.FeedbackBar(chat.FeedbackBarProps{Copied: myui.NewSignal(true)}, c.p)
				chat.BranchPicker(chat.BranchPickerProps{Index: 99, Total: 0}, c.p)
			})
			flowClick(t, tt, "branch-prev", "branch-next")
			if prev != 0 || next != 0 {
				t.Fatalf("prev=%d next=%d (edge arrows must be inert)", prev, next)
			}
			if c.motion {
				flowAnimate(tt)
			}
			flowClean(t, tt)
		})
	}
}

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

type codingHits struct {
	accept, reject, open, stop, copyOut, openTest, openFrame, commitOpen, copySHA, toggle int
	test                                                                                  chat.FailedTest
	frame                                                                                 chat.StackFrame
}

func codingDiff(n int) []chat.DiffLine {
	out := make([]chat.DiffLine, 0, n)
	for i := range n {
		k := chat.DiffLineCtx
		switch i % 3 {
		case 1:
			k = chat.DiffLineAdd
		case 2:
			k = chat.DiffLineDel
		}
		out = append(out, chat.DiffLine{Kind: k, Text: fmt.Sprintf("line %d := compute(%d)", i, i), LineNo: i + 1})
	}
	return out
}

func codingOutput(n int) []chat.TerminalLine {
	out := make([]chat.TerminalLine, 0, n)
	for i := range n {
		out = append(out, chat.TerminalLine{Text: fmt.Sprintf("output line %d", i), Stderr: i%7 == 0})
	}
	return out
}

// codingCards mounts every coding card; worst=true uses oversized or empty fixtures.
func codingCards(p design.Palette, h *codingHits, worst bool) {
	long := strings.Repeat("very/long/segment/", 30) + "file_with_a_really_long_name.go"
	cmd := "go test ./..."
	lines, diff := codingOutput(12), codingDiff(5)
	tests := []chat.FailedTest{{Name: "TestA", Message: "expected 1 got 2", File: "a_test.go"}, {Name: "TestB", Message: "boom"}}
	frames := []chat.StackFrame{{Func: "main.run", File: "cmd/app/main.go", Line: 42, Col: 7, App: true}, {Func: "runtime.goexit", File: "/usr/lib/go/runtime/asm.s", Line: 1650}}
	steps := []chat.TaskStep{
		{Title: "Reading files", DoneTitle: "Read files", State: chat.AgentStepDone, Files: []string{"a/b.go", "c.md"}, Duration: 1200 * time.Millisecond},
		{Title: "Editing", State: chat.AgentStepRunning, Detail: "Applying patch"},
		{Title: "Testing", State: chat.AgentStepPending},
		{Title: "Linting", State: chat.AgentStepFailed},
	}
	path, subject, body := "gui/components/chat/agent.go", "feat(chat): add coding cards", "Body text"
	if worst {
		path, cmd, subject, body = long, strings.Repeat("echo really-long-argument ", 40), strings.Repeat("subject ", 40), strings.Repeat("body ", 200)
		lines, diff = codingOutput(500), codingDiff(500)
		tests, frames, steps = nil, nil, nil
	}
	chat.FileEditCard(chat.FileEditCardProps{Path: path, Lines: diff, MaxLines: 4, Status: chat.FileEditPending,
		OnAccept: func() { h.accept++ }, OnReject: func() { h.reject++ }, OnOpen: func() { h.open++ }}, p)
	chat.FileEditCard(chat.FileEditCardProps{Path: path, Added: 3, Removed: 1, Status: chat.FileEditAccepted}, p)
	chat.FileEditCard(chat.FileEditCardProps{Path: path, Status: chat.FileEditRejected}, p)
	chat.TerminalCard(chat.TerminalCardProps{Command: cmd, Cwd: long, Lines: lines, MaxLines: 5, Running: true,
		OnStop: func() { h.stop++ }, OnCopy: func() { h.copyOut++ }}, p)
	chat.TerminalCard(chat.TerminalCardProps{Command: cmd, Lines: lines, MaxLines: 5, Tail: true, ExitCode: 2, Duration: 83 * time.Second}, p)
	chat.TerminalCard(chat.TerminalCardProps{Command: cmd, ExitCode: 0, Duration: 340 * time.Millisecond}, p)
	chat.TestResultsCard(chat.TestResultsCardProps{Passed: 40, Failed: len(tests), Skipped: 3, Duration: 8400 * time.Millisecond,
		Failures: tests, MaxFailures: 1, OnOpenTest: func(f chat.FailedTest) { h.openTest++; h.test = f }}, p)
	chat.TestResultsCard(chat.TestResultsCardProps{}, p)
	chat.StackTraceCard(chat.StackTraceCardProps{Title: "panic: nil pointer", Message: "invalid memory address", Frames: frames,
		OnOpenFrame: func(f chat.StackFrame) { h.openFrame++; h.frame = f }}, p)
	chat.StackTraceCard(chat.StackTraceCardProps{}, p)
	chat.CommitCard(chat.CommitCardProps{SHA: "0123456789abcdef", Subject: subject, Body: body, Author: "Ada", AuthorRole: "coder",
		Time: time.Now().Add(-3 * time.Hour), Files: 4, Added: 120, Removed: 8,
		OnOpen: func() { h.commitOpen++ }, OnCopySHA: func() { h.copySHA++ }}, p)
	chat.CommitCard(chat.CommitCardProps{SHA: "abc"}, p)
	chat.AgentTaskStream(chat.AgentTaskStreamProps{Title: "Fix bug", Steps: steps, OnToggle: func() { h.toggle++ }}, p)
	chat.AgentTaskStream(chat.AgentTaskStreamProps{Steps: steps, Collapsed: true}, p)
}

func TestAgentCodingCards(t *testing.T) {
	for _, theme := range []struct {
		name string
		p    design.Palette
	}{{"light", design.PaperLight}, {"dark", design.PaperDark}} {
		for _, motionOff := range []bool{true, false} {
			for _, worst := range []bool{false, true} {
				name := fmt.Sprintf("%s/motionOff=%v/worst=%v", theme.name, motionOff, worst)
				t.Run(name, func(t *testing.T) {
					design.SetMotionDisabled(motionOff)
					t.Cleanup(design.ResetMotionOverride)
					p, h := theme.p, &codingHits{}
					tt := myui.NewTester(func() {
						design.ApplyTheme(p)
						myui.Column().Style(style.Padding(12), style.Gap(10), style.Width(640), style.Height(6000)).Children(func() {
							codingCards(p, h, worst)
						})
					}, 640, 6000)
					tt.Frame()
					if worst {
						assertClean(t, tt)
						return
					}
					labels := []string{"file-edit-accept", "file-edit-reject", "file-edit-open", "terminal-stop", "terminal-copy",
						"test-failure-0", "stack-frame-0", "stack-frame-1", "commit-open", "commit-copy-sha", "task-stream-toggle"}
					for _, l := range labels {
						if err := tt.Click(l); err != nil {
							t.Fatalf("click %s: %v", l, err)
						}
					}
					want := codingHits{accept: 1, reject: 1, open: 1, stop: 1, copyOut: 1, openTest: 1, openFrame: 2, commitOpen: 1, copySHA: 1, toggle: 1}
					got := *h
					if got.test.Name != "TestA" || got.frame.File != "/usr/lib/go/runtime/asm.s" {
						t.Fatalf("callback payloads = %+v / %+v", got.test, got.frame)
					}
					got.test, got.frame, want.test, want.frame = chat.FailedTest{}, chat.StackFrame{}, chat.FailedTest{}, chat.StackFrame{}
					if got != want {
						t.Fatalf("callbacks = %+v, want %+v", got, want)
					}
					assertClean(t, tt)
				})
			}
		}
	}
}

func assertClean(t *testing.T, tt *myui.Tester) {
	t.Helper()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("unexpected Untracked reads (%d): %v", len(got), got)
	}
	if got := tt.StaticEffects(); len(got) != 0 {
		t.Fatalf("unexpected StaticEffects (%d): %v", len(got), got)
	}
}

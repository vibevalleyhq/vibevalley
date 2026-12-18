package chat_test

import (
	"math"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
)

func TestToolKindIconAndToolIconByNameCoverage(t *testing.T) {
	ok := true
	cases := []struct {
		name string
		in   chat.ToolStepInput
		want string
	}{
		{
			name: "Read code file",
			in:   chat.ToolStepInput{Tool: "read_file", Input: `{"Path":"gui/pages/agents/view.go"}`, Ok: &ok},
			want: "file",
		},
		{
			name: "Read image file",
			in:   chat.ToolStepInput{Tool: "read_file", Input: `{"Path":"/tmp/shots/projects.png"}`, Ok: &ok},
			want: "image",
		},
		{
			name: "Read audio file",
			in:   chat.ToolStepInput{Tool: "read_file", Input: `{"Path":"/tmp/voice.mp3"}`, Ok: &ok},
			want: "audio",
		},
		{
			name: "Read video file",
			in:   chat.ToolStepInput{Tool: "read_file", Input: `{"Path":"/tmp/demo.mp4"}`, Ok: &ok},
			want: "video",
		},
		{
			name: "Plan update_steps with steps",
			in:   chat.ToolStepInput{Tool: "update_steps", Input: `{"steps":[{"title":"Verify","status":"done"}]}`, Ok: &ok},
			want: "listOrdered",
		},
		{
			name: "Plan update_steps empty streaming",
			in:   chat.ToolStepInput{Tool: "update_steps", Input: `{}`},
			want: "listOrdered",
		},
		{
			name: "Plan enter_plan_mode",
			in:   chat.ToolStepInput{Tool: "enter_plan_mode", Input: `{}`, Ok: &ok},
			want: "listOrdered",
		},
		{
			name: "Bash command",
			in:   chat.ToolStepInput{Tool: "run_command", Input: `{"CommandLine":"go test ./..."}`, Ok: &ok},
			want: "terminal",
		},
		{
			name: "Edit file",
			in:   chat.ToolStepInput{Tool: "edit_file", Input: `{"Path":"a.go","Target":"a","Replacement":"b"}`, Ok: &ok},
			want: "edit",
		},
		{
			name: "Write file",
			in:   chat.ToolStepInput{Tool: "write_file", Input: `{"Path":"b.go","Content":"package x"}`, Ok: &ok},
			want: "add",
		},
		{
			name: "Delete file",
			in:   chat.ToolStepInput{Tool: "delete_file", Input: `{"Path":"c.go"}`, Ok: &ok},
			want: "delete",
		},
		{
			name: "Search grep",
			in:   chat.ToolStepInput{Tool: "grep", Input: `{"Pattern":"TaskMark"}`, Ok: &ok},
			want: "search",
		},
		{
			name: "List directory",
			in:   chat.ToolStepInput{Tool: "list_dir", Input: `{"Path":"gui/pages"}`, Ok: &ok},
			want: "folder",
		},
		{
			name: "Web search",
			in:   chat.ToolStepInput{Tool: "search_web", Input: `{"query":"mygo"}`, Ok: &ok},
			want: "web",
		},
		{
			name: "Subagent",
			in:   chat.ToolStepInput{Tool: "invoke_subagent", Input: `{"Role":"Researcher"}`, Ok: &ok},
			want: "agents",
		},
		{
			name: "MCP tool",
			in:   chat.ToolStepInput{Tool: "mcp_github_get_pr", Input: `{}`, Ok: &ok},
			want: "plug",
		},
		{
			name: "Ask question",
			in:   chat.ToolStepInput{Tool: "ask_question", Input: `{}`, Ok: &ok},
			want: "help",
		},
		{
			name: "Schedule timer",
			in:   chat.ToolStepInput{Tool: "schedule", Input: `{}`, Ok: &ok},
			want: "clock",
		},
		{
			name: "Generic fallback",
			in:   chat.ToolStepInput{Tool: "custom_mystery_op", Input: `{}`, Ok: &ok},
			want: "bolt",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pv := chat.BuildToolPreview(tc.in)
			got := chat.ToolKindIcon(pv)
			if got != tc.want {
				t.Fatalf("ToolKindIcon(%q, kind=%q) = %q, want %q", tc.in.Tool, pv.Kind, got, tc.want)
			}
			if !design.HasIcon(got) {
				t.Fatalf("icon %q is not registered in design", got)
			}
		})
	}
}

func TestPlanToolRowKeepsLeadingIconAlignedWithReadAndRun(t *testing.T) {
	p := design.LightPalette
	ok := true
	planPV := chat.BuildToolPreview(chat.ToolStepInput{
		Seq:   1,
		Tool:  "update_steps",
		Input: `{"steps":[{"title":"Step 1","status":"done"}]}`,
		Ok:    &ok,
	})
	readPV := chat.BuildToolPreview(chat.ToolStepInput{
		Seq:   2,
		Tool:  "read_file",
		Input: `{"Path":"gui/pages/agents/view.go"}`,
		Ok:    &ok,
	})

	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(style.Px(560))).Children(func() {
			chat.ToolUseBar(p, chat.ToolUseBarProps{
				Seq:     1,
				Preview: planPV,
				Spine:   chat.TreeSpineProps{Enabled: true, ConnectAbove: true, ConnectBelow: true},
			})
			chat.ToolUseBar(p, chat.ToolUseBarProps{
				Seq:     2,
				Preview: readPV,
				Spine:   chat.TreeSpineProps{Enabled: true, ConnectAbove: true, ConnectBelow: false},
			})
		})
	}, 600, 200)
	defer tt.Close()
	tt.Frame()

	planRect, okPlan := tt.Find("Plan")
	readRect, okRead := tt.Find("Read")
	if !okPlan || !okRead {
		t.Fatalf("expected Plan (%v) and Read (%v) labels to render", okPlan, okRead)
	}
	if math.Abs(float64(planRect.X-readRect.X)) > 1.0 {
		t.Fatalf("expected Plan verb X (%.1f) to align with Read verb X (%.1f) via leading icon slot", planRect.X, readRect.X)
	}
}

func TestComposerQueueBarStatusAndEditCallback(t *testing.T) {
	p := design.LightPalette
	draft := myui.NewSignal("")
	editedIdx := -1
	snap := chat.ComposerSnapshot{
		Zh:                 true,
		RuntimeDisplayName: "Claude Code",
		Working:            true,
		QueuedPrompts: []chat.QueuedPrompt{
			{ID: "q1", Text: "补齐待发队列单测"},
			{ID: "q2", Text: "打包 alpha 验证", Paused: false},
		},
	}

	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(style.Px(640))).Children(func() {
			chat.PromptInput(p, chat.PromptInputProps{
				DraftSig:     draft,
				ReadSnapshot: func() chat.ComposerSnapshot { return snap },
				PeekSnapshot: func() chat.ComposerSnapshot { return snap },
				OnEditQueued: func(idx int) { editedIdx = idx },
			})
		})
	}, 680, 320)
	defer tt.Close()
	tt.Frame()

	if _, ok := tt.Find("待发队列 (2)"); !ok {
		t.Fatalf("expected queue header '待发队列 (2)' to render")
	}
	if _, ok := tt.Find("本轮结束后自动发送"); !ok {
		t.Fatalf("expected armed queue status label '本轮结束后自动发送' to render")
	}
	if err := tt.Click("chat-queue-edit-0"); err != nil {
		t.Fatalf("expected chat-queue-edit-0 button to be clickable: %v", err)
	}
	tt.Frame()
	if editedIdx != 0 {
		t.Fatalf("expected OnEditQueued(0) to fire, got %d", editedIdx)
	}
}

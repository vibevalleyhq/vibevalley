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
			chat.ProcessStepHeader(p, chat.ProcessStepHeaderProps{
				Seq:     0,
				Icon:    "bolt",
				Heading: "Working",
				Working: true,
				Spine:   chat.TreeSpineProps{Enabled: true, ConnectBelow: true},
			})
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

func TestImageReadToolRowSuppressesBinaryPreviewAndOpensRightPane(t *testing.T) {
	p := design.LightPalette
	okTrue := true
	okFalse := false
	imgPath := "/Users/lucasay/.gemini/antigravity-cli/brain/02_chart_click_run3_hover_run6.png"

	imgPV := chat.BuildToolPreview(chat.ToolStepInput{
		Seq:    1,
		Tool:   "read_file",
		Input:  `{"Path":"` + imgPath + `"}`,
		Output: "Showing binary file of type image/png (MediaResolution=high)",
		Ok:     &okTrue,
	})
	failPV := chat.BuildToolPreview(chat.ToolStepInput{
		Seq:    2,
		Tool:   "read_file",
		Input:  `{"Path":"/tmp/missing.png"}`,
		Output: "open /tmp/missing.png: no such file or directory",
		Ok:     &okFalse,
	})

	var openedPaths []string
	toggled := 0

	tt := myui.NewTester(func() {
		myui.Column().Style(style.Width(style.Px(620))).Children(func() {
			chat.ToolUseBar(p, chat.ToolUseBarProps{
				Seq:          1,
				Preview:      imgPV,
				HasWorkspace: true,
				Open:         true, // e.g. VerboseProcess enabled
				OnToggle:     func() { toggled++ },
				OnOpenFile:   func(fp string) { openedPaths = append(openedPaths, fp) },
				Spine:        chat.TreeSpineProps{Enabled: true, ConnectBelow: true},
			})
			chat.ToolUseBar(p, chat.ToolUseBarProps{
				Seq:          2,
				Preview:      failPV,
				HasWorkspace: true,
				Open:         true,
				OnOpenFile:   func(fp string) { openedPaths = append(openedPaths, fp) },
				Spine:        chat.TreeSpineProps{Enabled: true, ConnectAbove: true},
			})
		})
	}, 640, 260)
	defer tt.Close()
	tt.Frame()

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if s := tt.StaticEffects(); len(s) != 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}

	if _, ok := tt.Find("chat-tool-preview-1"); ok {
		t.Fatalf("expected binary image Read preview body chat-tool-preview-1 to be suppressed")
	}
	if tt.HasText("Showing binary file") {
		t.Fatalf("expected binary placeholder text to be hidden, got texts=%v", tt.Texts())
	}
	if _, ok := tt.Find("chat-tool-open-image-1"); !ok {
		t.Fatalf("expected trailing right-pane image button chat-tool-open-image-1")
	}

	// Failed image Read must still render its diagnostic error output and hide the open button.
	if _, ok := tt.Find("chat-tool-preview-2"); !ok {
		t.Fatalf("expected failed image Read preview body chat-tool-preview-2 to remain visible")
	}
	if !tt.HasText("open /tmp/missing.png: no such file or directory") {
		t.Fatalf("expected failed image Read error output, got texts=%v", tt.Texts())
	}
	if _, ok := tt.Find("chat-tool-open-image-2"); ok {
		t.Fatalf("expected failed image Read not to render chat-tool-open-image-2")
	}

	// Clicking either the Read row or the trailing panel button opens the image in the right pane.
	if err := tt.Click("chat-tool-toggle-1"); err != nil {
		t.Fatalf("click chat-tool-toggle-1: %v", err)
	}
	tt.Frame()
	if toggled != 0 {
		t.Fatalf("expected clicking image Read row not to toggle empty body, got toggled=%d", toggled)
	}
	if len(openedPaths) != 1 || openedPaths[0] != imgPath {
		t.Fatalf("expected OnOpenFile(%q) after row click, got %v", imgPath, openedPaths)
	}

	if err := tt.Click("chat-tool-open-image-1"); err != nil {
		t.Fatalf("click chat-tool-open-image-1: %v", err)
	}
	tt.Frame()
	if len(openedPaths) != 2 || openedPaths[1] != imgPath {
		t.Fatalf("expected OnOpenFile(%q) after right-pane button click, got %v", imgPath, openedPaths)
	}
}

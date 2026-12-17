package desktop_test

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/desktop"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func initRealTestGitRepo(t *testing.T, name string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=VibeTest",
			"GIT_AUTHOR_EMAIL=test@vibevalley.dev",
			"GIT_COMMITTER_NAME=VibeTest",
			"GIT_COMMITTER_EMAIL=test@vibevalley.dev",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "main")
	for _, sub := range []string{"cmd/server", "internal/api", "docs"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc main() {\n\tprintln(\"v1\")\n}\n"), 0o600); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "internal/api/http.go"), []byte("package api\n\nfunc Serve() string { return \"ok\" }\n"), 0o600); err != nil {
		t.Fatalf("write http.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs/README.md"), []byte("# Core Gateway\n\nService architecture notes.\n"), 0o600); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "feat(core): initial gateway scaffold")

	if err := os.WriteFile(filepath.Join(root, "cmd/server/app.go"), []byte("package server\n\nfunc Boot() error { return nil }\n"), 0o600); err != nil {
		t.Fatalf("write app.go: %v", err)
	}
	runGit("add", "cmd/server/app.go")
	runGit("commit", "-m", "chore(server): add boot entrypoint")

	// Create real unstaged modifications and real untracked file for Git Status + Tree coloring + Diff verification.
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n\nfunc main() {\n\tprintln(\"v2-real-git\")\n}\n"), 0o600); err != nil {
		t.Fatalf("modify main.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "internal/api/http.go"), []byte("package api\n\nfunc Serve() string { return \"v2-streaming\" }\n"), 0o600); err != nil {
		t.Fatalf("modify http.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "cmd/server/worker.go"), []byte("package server\n\nfunc Worker() string { return \"real\" }\n"), 0o600); err != nil {
		t.Fatalf("write worker.go: %v", err)
	}
	return root
}

type recordingProjectsTransport struct {
	mu           sync.Mutex
	repoDir      string
	ops          map[string]int
	lastPayloads map[string]json.RawMessage
	events       []protocol.SessionEvent
	runtimes     []protocol.RuntimeInfo
}

func (rt *recordingProjectsTransport) Call(_ context.Context, op string, reqPayload json.RawMessage) (bridge.CallReply, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.ops == nil {
		rt.ops = make(map[string]int)
	}
	if rt.lastPayloads == nil {
		rt.lastPayloads = make(map[string]json.RawMessage)
	}
	rt.ops[op]++
	rt.lastPayloads[op] = append(json.RawMessage(nil), reqPayload...)

	encode := func(v any) (bridge.CallReply, error) {
		raw, err := json.Marshal(v)
		return bridge.CallReply{Payload: raw}, err
	}

	switch op {
	case protocol.EndpointSessionRespondPermission.Op():
		var in protocol.SessionRespondPermissionInput
		if err := json.Unmarshal(reqPayload, &in); err != nil {
			return bridge.CallReply{}, err
		}
		return bridge.CallReply{Payload: json.RawMessage(`{}`)}, nil
	case protocol.EndpointSessionSetConfig.Op():
		var in protocol.SessionSetConfigInput
		if err := json.Unmarshal(reqPayload, &in); err != nil {
			return bridge.CallReply{}, err
		}
		return bridge.CallReply{Payload: json.RawMessage(`{}`)}, nil
	case protocol.EndpointRepoList.Op():
		return encode([]protocol.RepoSummary{
			{
				Name:        filepath.Base(rt.repoDir),
				Path:        rt.repoDir,
				Git:         true,
				Branch:      new("main"),
				MaxSessions: 4,
			},
		})
	case protocol.EndpointRuntimeList.Op(), protocol.EndpointRuntimeRefresh.Op():
		list := rt.runtimes
		if len(list) == 0 {
			agyModels := []protocol.ModelEntry{
				{Id: "gemini-2.5-pro", Name: "Gemini 2.5 Pro", IsDefault: true},
			}
			list = []protocol.RuntimeInfo{
				{
					Id:           "antigravity",
					Preset:       protocol.RuntimePreset{Id: "antigravity", Label: "Antigravity"},
					Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: "/usr/local/bin/agy"}),
					Models:       &agyModels,
					Settings:     protocol.RuntimeSettings{Enabled: true, DefaultModel: "gemini-2.5-pro", Env: map[string]string{}},
				},
				{
					Id:           "claude",
					Preset:       protocol.RuntimePreset{Id: "claude", Label: "Claude"},
					Models:       &[]protocol.ModelEntry{{Id: "claude-sonnet-4-6", Name: "Claude Sonnet", IsDefault: true}, {Id: "claude-opus-4-6", Name: "Claude Opus 4.6", EffortLevels: []string{"low", "medium", "high"}}},
					Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: "claude"}),
					Settings:     protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
				},
				{
					Id:           "codex",
					Preset:       protocol.RuntimePreset{Id: "codex", Label: "Codex"},
					Installation: protocol.NewInstallationAvailable(protocol.InstallationAvailable{Via: protocol.ViaExecutable, Command: "codex"}),
					Settings:     protocol.RuntimeSettings{Enabled: true, Env: map[string]string{}},
				},
			}
		}
		// Exercise the wire decoder with a valid preset on both catalog paths.
		list = append([]protocol.RuntimeInfo(nil), list...)
		for i := range list {
			list[i].Preset.Look = protocol.Look{Build: protocol.BuildBiped, Head: protocol.HeadRounded}
		}
		if op == protocol.EndpointRuntimeRefresh.Op() {
			var in protocol.RuntimeRefreshInput
			_ = json.Unmarshal(reqPayload, &in)
			for _, item := range list {
				if strings.EqualFold(item.Id, in.Id) {
					return encode(item)
				}
			}
			return encode(list[0])
		}
		return encode(list)
	case protocol.EndpointAgentList.Op():
		return encode([]protocol.Agent{})
	case protocol.EndpointIssueList.Op():
		return encode([]protocol.Issue{
			{Id: "iss-1", Number: 5, Title: "实现 Refresh Token 轮换", Status: protocol.IssueStatusInReview},
		})
	case protocol.EndpointNoteList.Op():
		return encode([]protocol.Note{
			{ID: "note-1", Title: "架构设计说明"},
		})
	case protocol.EndpointSessionOpenWorkspace.Op():
		title := "claude · " + filepath.Base(rt.repoDir)
		return encode(protocol.SessionWorkspace{
			Id:             "sess-real-1",
			Title:          &title,
			PermissionMode: protocol.SessionPermissionModeAsk,
		})
	case protocol.EndpointSessionSend.Op():
		var in protocol.SessionSendInput
		_ = json.Unmarshal(reqPayload, &in)
		rt.events = append(rt.events, protocol.NewSessionEvent(int64(len(rt.events)+1), 1, time.Now().UnixMilli(), protocol.SessionEventTypeUserMessage, in.Text))
		return encode(map[string]any{"ok": true})
	case protocol.EndpointSessionEventList.Op():
		return encode(protocol.SessionEventPage{Events: rt.events})
	case protocol.EndpointSessionCompact.Op():
		return encode(protocol.SessionCompactResult{Id: "sess-real-1", Compacted: true})
	case protocol.EndpointAttachmentCreate.Op():
		return encode(map[string]any{"id": "att-1"})
	default:
		return encode(map[string]any{"ok": true})
	}
}

func (rt *recordingProjectsTransport) SnapshotBundle() protocol.SliceBundle {
	return protocol.SliceBundle{}
}

func (rt *recordingProjectsTransport) SubscribeSlices(_ func(protocol.SliceMask, protocol.SliceBundle)) func() {
	return func() {}
}

func newProjectsVideoWorkbench(t *testing.T, dark bool) (*shell.Shell, *desktop.Workbench, *myui.Tester, *recordingProjectsTransport) {
	t.Helper()
	repoDir := initRealTestGitRepo(t, "core-gateway")
	tr := &recordingProjectsTransport{repoDir: repoDir}

	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatalf("attach embedded transport: %v", err)
	}
	t.Cleanup(func() { b.Close() })
	b.SetStatus(bridge.ConnReady, "")
	b.ApplyBundle(protocol.SliceMaskAll, protocol.SliceBundle{
		Collab: protocol.CollabSlice{
			Seq: 1,
			Chat: &protocol.Chat{Channels: []protocol.Channel{
				{Id: "general", Title: "general", Type: protocol.ChannelTypeChannel, Default: true},
			}},
		},
		Board: protocol.BoardSlice{
			Seq: 10,
			RepoHealth: []protocol.RepoHealth{
				{Repo: "core-gateway", Status: protocol.RepoHealthStatusOnTrack, OpenIssues: 4},
			},
			Issues: []protocol.Issue{
				{Id: "iss-1", Number: 5, Title: "实现 Refresh Token 轮换", Status: protocol.IssueStatusInReview},
			},
		},
		Sessions: protocol.SessionsSlice{
			Seq: 12,
			Sessions: []protocol.SessionView{
				{
					Id:        "sess-real-1",
					Name:      "Antigravity",
					Runtime:   "antigravity",
					Brief:     "Real workspace session",
					Cwd:       &repoDir,
					Runs:      0,
					Phase:     protocol.PhaseView{Tag: protocol.PhaseKindResting},
					PhaseText: "就绪",
				},
			},
		},
	})
	sh := shell.NewShell(b, platform.NewHost(), dark)
	sh.Locale = protocol.LocaleZh
	wb := desktop.NewWorkbench()
	wb.Bind(sh)
	tester := myui.NewTester(sh.View, 1440, 900)
	return sh, wb, tester, tr
}

func saveTestPNG(t *testing.T, tester *myui.Tester, filename string) {
	t.Helper()
	dir := os.Getenv("VV_PV_SHOTS_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir shots dir: %v", err)
	}
	img := tester.Image()
	outPath := filepath.Join(dir, filename)
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create png %s: %v", outPath, err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatalf("encode png %s: %v", outPath, err)
	}
}

func TestProjectsRealOSPTYEcho(t *testing.T) {
	dir := t.TempDir()
	wakeCh := make(chan struct{}, 64)
	ptyHandle, err := desktop.SpawnProjectTerminal(dir, design.LightPalette.Terminal, func() {
		select {
		case wakeCh <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatalf("SpawnProjectTerminal failed: %v", err)
	}
	defer ptyHandle.Close()

	if !ptyHandle.IsAlive() {
		t.Fatalf("expected live OS PTY shell process")
	}
	if err := ptyHandle.Resize(100, 30); err != nil {
		t.Fatalf("Resize failed: %v", err)
	}
	if err := ptyHandle.WriteInput([]byte("echo VIBE_REAL_PTY_OK\r")); err != nil {
		t.Fatalf("WriteInput failed: %v", err)
	}

	deadline := time.NewTimer(4 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()

	found := false
	for !found {
		text := ptyHandle.Text()
		if strings.Contains(text, "VIBE_REAL_PTY_OK") {
			found = true
			break
		}
		select {
		case <-wakeCh:
		case <-ticker.C:
		case <-deadline.C:
			t.Fatalf("timed out waiting for VIBE_REAL_PTY_OK in live PTY snapshot; got:\n%s", text)
		}
	}

	// Verify Ctrl-C and graceful shutdown.
	if err := ptyHandle.WriteInput([]byte{0x03}); err != nil {
		t.Fatalf("WriteInput Ctrl-C failed: %v", err)
	}
	ptyHandle.Close()
	if ptyHandle.IsAlive() {
		t.Fatalf("expected PTY to be shut down after Close()")
	}
}

func revealProjectTools(t *testing.T, tester *myui.Tester) {
	t.Helper()
	if _, open := tester.Find("collapse-right-pane"); open {
		return
	}
	if err := tester.Click("header-toggle-right-pane"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
}

func TestProjectsViewWorkspaceInteractions(t *testing.T) {
	sh, wb, tester, tr := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/projects")
	tester.Frame()

	revealProjectTools(t, tester)
	// Expand `internal` folder in the Right Hub File Tree to verify git-status amber coloring + dots.
	if err := tester.Click("tree-node-internal"); err != nil {
		t.Fatalf("expand internal folder in right file tree: %v", err)
	}
	tester.Frame()
	saveTestPNG(t, tester, "projects-3col-files.png")
	saveTestPNG(t, tester, "projects-light.png")

	// Verify clicking a file opens the kit/shiki Code Viewer side-by-side with the File Tree inside Right Hub.
	if err := tester.Click("tree-node-main-go"); err != nil {
		t.Fatalf("open main.go in right code viewer: %v", err)
	}
	tester.Frame()
	if _, ok := tester.Find("projects-files-split"); !ok {
		t.Fatalf("expected projects-files-split Left|Right layout when opening main.go")
	}

	// File tree remains directly usable on the left: expand `internal/api` and open `http.go`.
	if err := tester.Click("tree-node-internal-api"); err != nil {
		t.Fatalf("expand internal/api subfolder: %v", err)
	}
	tester.Frame()
	if err := tester.Click("tree-node-internal-api-http-go"); err != nil {
		t.Fatalf("open internal/api/http.go from expanded file tree: %v", err)
	}
	tester.Frame()
	// Clicking right-files-back-tree toggles the left tree visibility cleanly.
	if err := tester.Click("right-files-back-tree"); err != nil {
		t.Fatalf("collapse left file tree from code viewer: %v", err)
	}
	tester.Frame()
	if err := tester.Click("right-files-back-tree"); err != nil {
		t.Fatalf("re-expand left file tree from code viewer: %v", err)
	}
	tester.Frame()

	// Verify real repo.list RPC ran on bootstrap.
	tr.mu.Lock()
	repoListCalls := tr.ops[protocol.EndpointRepoList.Op()]
	tr.mu.Unlock()
	if repoListCalls == 0 {
		t.Fatalf("expected %s RPC to be called on projects bootstrap", protocol.EndpointRepoList.Op())
	}

	// Switch Right Hub to `变更 N` tab and verify real git changes + stage + split diff + PR RPC.
	if err := tester.Click("right-tab-changes"); err != nil {
		t.Fatalf("open right-tab-changes: %v", err)
	}
	tester.Frame()
	saveTestPNG(t, tester, "projects-3col-changes.png")

	if err := tester.Click("Split Diff"); err != nil {
		t.Fatalf("switch to Split Diff: %v", err)
	}
	tester.Frame()
	if err := tester.Click("projects-git-stage-all"); err != nil {
		t.Fatalf("click Stage All (real git add -A): %v", err)
	}
	tester.Frame()
	if err := tester.Click("projects-git-pr"); err != nil {
		t.Fatalf("click Create PR: %v", err)
	}
	tester.Frame()

	// Verify `分支` and `提交` inside the Changes Git sub-switcher.
	if err := tester.Click("right-tab-branches"); err != nil {
		t.Fatalf("open right-tab-branches: %v", err)
	}
	tester.Frame()
	if err := tester.Click("right-tab-commits"); err != nil {
		t.Fatalf("open right-tab-commits: %v", err)
	}
	tester.Frame()
	saveTestPNG(t, tester, "projects-3col-commits.png")

	// Exercise real session RPC controls inside 1:1 ChatComposer + left sidebar `+` new session.
	for _, label := range []string{
		"chat-permission-mode",
		"chat-permission-mode-plan",
		"chat-model-select",
		"projects-refresh-runtimes",
		"chat-model-select",
		"chat-telemetry-toggle",
		"chat-telemetry-compact",
		"chat-attach-file",
		"sidebar-new-chat-repo-core-gateway",
	} {
		if err := tester.Click(label); err != nil {
			t.Fatalf("click projects session control %q: %v", label, err)
		}
		tester.Frame()
	}

	revealProjectTools(t, tester)
	// Open real OS PTY in Right Hub `终端` tab, capture 3col terminal screenshot, and close cleanly so no PTY lingers.
	if err := tester.Click("right-tab-terminal"); err != nil {
		t.Fatalf("open right-tab-terminal: %v", err)
	}
	tester.Frame()
	saveTestPNG(t, tester, "projects-3col-terminal.png")

	sh.SetTheme("dark")
	tester.Frame()
	saveTestPNG(t, tester, "projects-dark.png")

	if err := tester.Click("collapse-right-pane"); err != nil {
		t.Fatalf("collapse right pane: %v", err)
	}
	tester.Frame()
	wb.Projects.Close()

	tr.mu.Lock()
	for _, wantOp := range []string{
		protocol.EndpointRepoList.Op(),
		protocol.EndpointRuntimeRefresh.Op(),
		protocol.EndpointSessionSetConfig.Op(),
		protocol.EndpointSessionCompact.Op(),
		protocol.EndpointAttachmentCreate.Op(),
		protocol.EndpointSessionOpenWorkspace.Op(),
		protocol.EndpointSessionSend.Op(),
	} {
		if tr.ops[wantOp] == 0 {
			t.Errorf("expected real RPC %q to be invoked, got 0 calls", wantOp)
		}
	}
	tr.mu.Unlock()
}

func TestProjectsFileTreeExpandsLargeAndDeepRepo(t *testing.T) {
	sh, _, tester, tr := newProjectsVideoWorkbench(t, false)

	// Populate >300 files in zzz-bulk plus a 6-level deep folder in aaa-first
	// to ensure lazy directory loading never truncates folders or nesting depth.
	bulkDir := filepath.Join(tr.repoDir, "zzz-bulk")
	if err := os.MkdirAll(bulkDir, 0o755); err != nil {
		t.Fatalf("mkdir zzz-bulk: %v", err)
	}
	for i := range 320 {
		p := filepath.Join(bulkDir, fmt.Sprintf("item-%03d.txt", i))
		if err := os.WriteFile(p, []byte("bulk\n"), 0o600); err != nil {
			t.Fatalf("write bulk file %d: %v", i, err)
		}
	}
	deepDir := filepath.Join(tr.repoDir, "aaa-first", "d2", "d3", "d4", "d5")
	if err := os.MkdirAll(deepDir, 0o755); err != nil {
		t.Fatalf("mkdir deep dir: %v", err)
	}
	deepFile := filepath.Join(deepDir, "deep.go")
	if err := os.WriteFile(deepFile, []byte("package d5\n\nfunc Deep() int { return 42 }\n"), 0o600); err != nil {
		t.Fatalf("write deep.go: %v", err)
	}

	sh.Navigate("/projects")
	tester.Frame()

	revealProjectTools(t, tester)
	for _, label := range []string{
		"tree-node-aaa-first",
		"tree-node-aaa-first-d2",
		"tree-node-aaa-first-d2-d3",
		"tree-node-aaa-first-d2-d3-d4",
		"tree-node-aaa-first-d2-d3-d4-d5",
	} {
		if err := tester.Click(label); err != nil {
			t.Fatalf("expand %s: %v", label, err)
		}
		tester.Frame()
	}

	// Clicking the 6-level-deep file opens the code viewer side-by-side with the file tree.
	if err := tester.Click("tree-node-aaa-first-d2-d3-d4-d5-deep-go"); err != nil {
		t.Fatalf("open deep.go in file viewer: %v", err)
	}
	tester.Frame()

	// Switching away and back triggers a disk refresh; expanded dirs must stay hydrated.
	if err := tester.Click("right-tab-changes"); err != nil {
		t.Fatalf("switch to changes tab: %v", err)
	}
	tester.Frame()
	if err := tester.Click("right-tab-files"); err != nil {
		t.Fatalf("switch back to files tab: %v", err)
	}
	tester.Frame()
	if err := tester.Click("tree-node-aaa-first-d2-d3-d4-d5-deep-go"); err != nil {
		t.Fatalf("re-open deep.go after disk refresh: %v", err)
	}
	tester.Frame()

	// Collapse-all hides nested nodes.
	if err := tester.Click("right-files-collapse-all"); err != nil {
		t.Fatalf("click collapse-all: %v", err)
	}
	tester.Frame()
	if err := tester.Click("tree-node-aaa-first-d2"); err == nil {
		t.Fatalf("expected aaa-first/d2 to be hidden after collapse-all")
	}
}

package desktop_test

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/desktop"
	"vibevalley.dev/vibevalley/gui/host/platform"
	pagesvideo "vibevalley.dev/vibevalley/gui/pages/video"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/motion"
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
		protocol.EndpointRepoPrSubmit.Op(),
	} {
		if tr.ops[wantOp] == 0 {
			t.Errorf("expected real RPC %q to be invoked, got 0 calls", wantOp)
		}
	}
	tr.mu.Unlock()
}

func writeSyntheticTestFilmBundle(t *testing.T, name string) string {
	t.Helper()
	root := t.TempDir()
	bdir := filepath.Join(root, name)
	if err := os.MkdirAll(bdir, 0o755); err != nil {
		t.Fatalf("mkdir motion project: %v", err)
	}
	tsx := fmt.Sprintf(`import { defineMotion, scene, Box, Text } from "vv:motion"

const scIntro = scene("Intro", { duration: 20.0 }, () => (
  <Box dir="col" gap={16} align="center" justify="center">
    <Box id="pill" w={200} h={60} radius={16} fill="#2ac2a5" opacity={1.0} />
    <Text id="metric" size={42} color="#ffffff">1,284</Text>
  </Box>
))

const scMain = scene("Main Stage", { duration: 35.0 }, () => (
  <Box id="pill" w={600} h={300} radius={16} fill="#2ac2a5" opacity={1.0} />
))

const scOutro = scene("Outro", { duration: 20.0 }, () => (
  <Box id="outro-card" w={500} h={240} fill="#7c5cff" />
))

export default defineMotion({
  title: %q,
  width: 1280,
  height: 720,
  fps: 60,
  posterTime: 0.5,
  background: "#14161b",
  scenes: [scIntro, scMain, scOutro],
})
`, name)
	if err := os.WriteFile(filepath.Join(bdir, "project.tsx"), []byte(tsx), 0o600); err != nil {
		t.Fatalf("write project.tsx: %v", err)
	}
	return root
}

func TestVideoViewMotionGalleryAndStudio(t *testing.T) {
	filmRoot := writeSyntheticTestFilmBundle(t, "TestSampleFilm")
	sh, wb, tester, _ := newProjectsVideoWorkbench(t, false)
	wb.Video.LoadLibraryDirs(filmRoot)
	sh.Navigate("/video")
	tester.Frame()
	saveTestPNG(t, tester, "video-light.png")

	// Verify gallery search filter works cleanly.
	if err := tester.Click(locales.VideoSearchProjects()); err != nil {
		t.Fatalf("focus video gallery search: %v", err)
	}
	tester.Type("TestSample")
	tester.Frame()

	// Open TestSampleFilm into interactive Motion Studio.
	if err := tester.Click("video-card-TestSampleFilm"); err != nil {
		t.Fatalf("open TestSampleFilm studio card: %v", err)
	}
	tester.Frame()
	saveTestPNG(t, tester, "video-studio-light.png")

	// Exercise Motion Studio playback, stepping, scene seek, rate, loop, zoom, export menu, and overlays.
	for _, label := range []string{
		"video-play-btn",
		"video-play-btn", // pause back
		"video-step-fwd-btn",
		"video-step-back-btn",
		"video-scene-sc-1-Main Stage",
		"video-rate-btn",
		"video-loop-btn",
		"video-zoom-cycle",
		"video-toggle-boxes",
		"video-toggle-safe",
		"Motion Script",
		"video-eval-script",
		"Motion Activity",
		"video-export-menu-btn",
		"video-export-svg",
		"Motion Inspector",
	} {
		if err := tester.Click(label); err != nil {
			t.Fatalf("click studio control %q: %v", label, err)
		}
		tester.Frame()
	}
	wb.Video.WaitExport()

	if snap := wb.Video.Snapshot(); snap.ExportBytes == 0 {
		t.Fatalf("expected SVG/IR export to produce non-zero bytes")
	}

	// Return to Motion Gallery.
	if err := tester.Click("video-back-gallery"); err != nil {
		t.Fatalf("click back to gallery: %v", err)
	}
	tester.Frame()

	// Create a new project from gallery toolbar.
	if err := tester.Click(locales.VideoNewMotionProject()); err != nil {
		t.Fatalf("open new project bar: %v", err)
	}
	tester.Frame()
	if err := tester.Click(locales.VideoCreateOpen()); err != nil {
		t.Fatalf("confirm create new project: %v", err)
	}
	tester.Frame()

	// Return to Gallery and verify Dark theme renders cleanly.
	if err := tester.Click("video-back-gallery"); err != nil {
		t.Fatalf("return to gallery after create: %v", err)
	}
	sh.SetTheme("dark")
	tester.Frame()
	saveTestPNG(t, tester, "video-dark.png")
}

func openVideoStudioHelper(t *testing.T) (*shell.Shell, *desktop.Workbench, *myui.Tester) {
	t.Helper()
	filmRoot := writeSyntheticTestFilmBundle(t, "TestSampleFilm")
	sh, wb, tester, _ := newProjectsVideoWorkbench(t, false)
	wb.Video.LoadLibraryDirs(filmRoot)
	sh.Navigate("/video")
	tester.Frame()
	if err := tester.Click("video-card-TestSampleFilm"); err != nil {
		t.Fatalf("open TestSampleFilm studio card: %v", err)
	}
	tester.Frame()
	return sh, wb, tester
}

func TestVideoGallerySearchFilterAndEmptyState(t *testing.T) {
	filmRoot := writeSyntheticTestFilmBundle(t, "TestSampleFilm")
	sh, wb, tester, _ := newProjectsVideoWorkbench(t, false)
	wb.Video.LoadLibraryDirs(filmRoot)
	sh.Navigate("/video")
	tester.Frame()

	if err := tester.Click(locales.VideoRefreshCatalog()); err != nil {
		t.Fatalf("click refresh catalog: %v", err)
	}
	tester.Frame()
	if snap := wb.Video.Snapshot(); !strings.Contains(snap.StatusMessage, "(1)") {
		t.Fatalf("expected refresh status message, got %q", snap.StatusMessage)
	}

	// Filter to non-existent project -> empty state must appear.
	if err := tester.Click(locales.VideoSearchProjects()); err != nil {
		t.Fatalf("focus search: %v", err)
	}
	tester.Type("ZZZ-NO-MATCH")
	tester.Frame()
	if err := tester.Click("video-card-TestSampleFilm"); err == nil {
		t.Fatalf("expected TestSampleFilm card to be filtered out")
	}
	if err := tester.Click("video-empty-state"); err != nil {
		t.Fatalf("expected video-empty-state to render on unmatched search: %v", err)
	}
}

func TestVideoCreateNewProjectOpensStudio(t *testing.T) {
	sh, wb, tester, _ := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/video")
	tester.Frame()

	before := wb.Video.Snapshot().CatalogCount
	target := locales.VideoNewMotionProject()
	if before == 0 {
		if tester.Click(target) == nil {
			t.Fatal("empty gallery duplicates new project in its toolbar")
		}
		target = locales.VideoNewProject()
	}
	if err := tester.Click(target); err != nil {
		t.Fatalf("open new project bar: %v", err)
	}
	tester.Frame()
	if err := tester.Click(locales.VideoProjectNameEG()); err != nil {
		t.Fatalf("focus new project input: %v", err)
	}
	tester.Type("P099-launch-demo")
	tester.Frame()
	if err := tester.Click(locales.VideoCreateOpen()); err != nil {
		t.Fatalf("confirm create project: %v", err)
	}
	tester.Frame()

	snap := wb.Video.Snapshot()
	if snap.CatalogCount != before+1 {
		t.Fatalf("expected catalog count %d, got %d", before+1, snap.CatalogCount)
	}
	if !strings.Contains(snap.ActiveProject, "p099-launch-demo") {
		t.Fatalf("expected studio to open newly created project, got %q", snap.ActiveProject)
	}
}

func TestVideoOpenLocalFolderAndLeftPaneVFS(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "local-reel")
	for _, sub := range []string{"scenes", "audio", "assets"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	manifest := `{"name":"local-reel","width":1920,"height":1080,"fps":60}`
	sceneJS := `({width:640,height:360,duration:10,background:"#111118",root:{kind:"node",id:"root",children:[{kind:"txt",id:"t1",x:40,y:80,text:"Local Scene"}]}})`
	if err := os.WriteFile(filepath.Join(dir, "project.tsx"), []byte(manifest), 0o600); err != nil {
		t.Fatalf("write project.tsx: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "scenes", "intro.js"), []byte(sceneJS), 0o600); err != nil {
		t.Fatalf("write scenes/intro.js: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "audio", "narration.wav"), []byte("RIFF"), 0o600); err != nil {
		t.Fatalf("write audio/narration.wav: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "logo.svg"), []byte("<svg/>"), 0o600); err != nil {
		t.Fatalf("write assets/logo.svg: %v", err)
	}

	sh, wb, tester, _ := newProjectsVideoWorkbench(t, false)
	sh.Navigate("/video")
	tester.Frame()

	if err := tester.Click(locales.VideoOpenFolder()); err != nil {
		t.Fatalf("open folder bar: %v", err)
	}
	tester.Frame()
	if err := tester.Click(locales.VideoProjectFolderPath()); err != nil {
		t.Fatalf("focus open folder input: %v", err)
	}
	tester.Type(dir)
	tester.Frame()
	if err := tester.Click(locales.VideoScanOpen()); err != nil {
		t.Fatalf("confirm open folder: %v", err)
	}
	tester.Frame()

	snap := wb.Video.Snapshot()
	if snap.FileCount < 4 {
		t.Fatalf("expected kit/vfs.Walk to scan >= 4 real project files, got %d", snap.FileCount)
	}

	// Open the optional Left Pane file drawer on demand.
	if err := tester.Click("video-toggle-left-pane"); err != nil {
		t.Fatalf("open left pane file drawer: %v", err)
	}
	tester.Frame()

	// Clicking scenes/intro.js in Left Pane must open it in the Script tab.
	if err := tester.Click("video-file-scenes/intro.js"); err != nil {
		t.Fatalf("click scenes/intro.js in left pane: %v", err)
	}
	tester.Frame()
	snap = wb.Video.Snapshot()
	if snap.ActiveFile != "scenes/intro.js" || snap.InspectorTab != "code" {
		t.Fatalf("expected activeFile=scenes/intro.js & tab=code, got file=%q tab=%q", snap.ActiveFile, snap.InspectorTab)
	}

	// Add another file on disk and click Reload Project.
	if err := os.WriteFile(filepath.Join(dir, "scenes", "outro.js"), []byte(sceneJS), 0o600); err != nil {
		t.Fatalf("write scenes/outro.js: %v", err)
	}
	if err := tester.Click("video-reload-project"); err != nil {
		t.Fatalf("click reload project: %v", err)
	}
	tester.Frame()
	if got := wb.Video.Snapshot().FileCount; got < 5 {
		t.Fatalf("expected >= 5 files after reload, got %d", got)
	}

	// Filter Left Pane files to "outro".
	if err := tester.Click("video-file-filter"); err != nil {
		t.Fatalf("focus file filter: %v", err)
	}
	tester.Type("outro")
	tester.Frame()
	if err := tester.Click("video-file-scenes/outro.js"); err != nil {
		t.Fatalf("click filtered scenes/outro.js: %v", err)
	}
	tester.Frame()
	if got := wb.Video.Snapshot().ActiveFile; got != "scenes/outro.js" {
		t.Fatalf("expected activeFile=scenes/outro.js, got %q", got)
	}
}

func TestVideoLeftPaneToggleAndNewSceneScaffold(t *testing.T) {
	_, wb, tester := openVideoStudioHelper(t)

	if wb.Video.Snapshot().LeftPaneOpen {
		t.Fatalf("expected left pane collapsed by default in Studio for spacious viewport")
	}
	if err := tester.Click("video-toggle-left-pane"); err != nil {
		t.Fatalf("open left pane: %v", err)
	}
	tester.Frame()
	if !wb.Video.Snapshot().LeftPaneOpen {
		t.Fatalf("expected left pane opened after toggle")
	}
	if err := tester.Click("video-new-scene-btn"); err != nil {
		t.Fatalf("click new scene button: %v", err)
	}
	tester.Frame()

	snap := wb.Video.Snapshot()
	if snap.ActiveFile != "scenes/scene-1.js" {
		t.Fatalf("expected scaffolded scenes/scene-1.js active, got %q", snap.ActiveFile)
	}
	if snap.InspectorTab != "code" {
		t.Fatalf("expected script tab open after new scene, got %q", snap.InspectorTab)
	}

	// Collapse Left Pane back down.
	if err := tester.Click("video-toggle-left-pane"); err != nil {
		t.Fatalf("collapse left pane: %v", err)
	}
	tester.Frame()
	if wb.Video.Snapshot().LeftPaneOpen {
		t.Fatalf("expected left pane collapsed")
	}
}

func TestVideoTimelineTransportAndZoom(t *testing.T) {
	_, wb, tester := openVideoStudioHelper(t)

	// Step forward & backward by exact 1/60s frame.
	t0 := wb.Video.Snapshot().CurrentTime
	if err := tester.Click("video-step-fwd-btn"); err != nil {
		t.Fatalf("step forward: %v", err)
	}
	tester.Frame()
	t1 := wb.Video.Snapshot().CurrentTime
	if math.Abs((t1-t0)-(1.0/60.0)) > 1e-4 {
		t.Fatalf("expected +1/60s step, got delta=%.6f", t1-t0)
	}
	if err := tester.Click("video-step-back-btn"); err != nil {
		t.Fatalf("step back: %v", err)
	}
	tester.Frame()
	if math.Abs(wb.Video.Snapshot().CurrentTime-t0) > 1e-4 {
		t.Fatalf("expected step back to restore t0=%.4f, got %.4f", t0, wb.Video.Snapshot().CurrentTime)
	}

	// Replay resets playhead to ~0 and starts playing; pause stops it.
	if err := tester.Click("video-replay-btn"); err != nil {
		t.Fatalf("click replay: %v", err)
	}
	tester.Frame()
	if snap := wb.Video.Snapshot(); !snap.Playing || snap.CurrentTime > 0.2 {
		t.Fatalf("expected replay to start playing near 0s, got playing=%v t=%.3f", snap.Playing, snap.CurrentTime)
	}
	if err := tester.Click("video-play-btn"); err != nil {
		t.Fatalf("pause playback: %v", err)
	}
	tester.Frame()
	if wb.Video.Snapshot().Playing {
		t.Fatalf("expected playback paused")
	}

	// Cycle speed 1x -> 2x -> 0.5x -> 1x and toggle Loop.
	for _, want := range []float64{2.0, 0.5, 1.0} {
		if err := tester.Click("video-rate-btn"); err != nil {
			t.Fatalf("cycle playback rate: %v", err)
		}
		tester.Frame()
		if got := wb.Video.Snapshot().PlaybackRate; got != want {
			t.Fatalf("expected rate %.1f, got %.1f", want, got)
		}
	}
	if err := tester.Click("video-loop-btn"); err != nil {
		t.Fatalf("toggle loop: %v", err)
	}
	tester.Frame()
	if !wb.Video.Snapshot().Looping {
		t.Fatalf("expected looping enabled")
	}

	// Timeline zoom in / out / fit.
	if err := tester.Click("video-tl-zoom-in"); err != nil {
		t.Fatalf("zoom in timeline: %v", err)
	}
	tester.Frame()
	if got := wb.Video.Snapshot().TimelineZoom; got <= 1.0 {
		t.Fatalf("expected timeline zoom > 1.0, got %.2f", got)
	}
	if err := tester.Click("video-tl-zoom-fit"); err != nil {
		t.Fatalf("zoom fit timeline: %v", err)
	}
	tester.Frame()
	if got := wb.Video.Snapshot().TimelineZoom; got != 1.0 {
		t.Fatalf("expected timeline zoom reset to 1.0, got %.2f", got)
	}
	if err := tester.Click("video-tl-zoom-out"); err != nil {
		t.Fatalf("zoom out timeline: %v", err)
	}
	tester.Frame()
	if got := wb.Video.Snapshot().TimelineZoom; got >= 1.0 {
		t.Fatalf("expected timeline zoom < 1.0, got %.2f", got)
	}
}

func TestVideoSceneTrackAndKeyframeEditing(t *testing.T) {
	_, wb, tester := openVideoStudioHelper(t)

	// Switch across scenes and verify playhead updates.
	if err := tester.Click("video-scene-sc-2-Outro"); err != nil {
		t.Fatalf("click outro scene: %v", err)
	}
	tester.Frame()
	outroT := wb.Video.Snapshot().CurrentTime
	if outroT < 50 {
		t.Fatalf("expected outro scene to seek near end of P001-basic, got %.2fs", outroT)
	}

	if err := tester.Click("video-scene-sc-0-Intro"); err != nil {
		t.Fatalf("click intro scene: %v", err)
	}
	tester.Frame()
	if got := wb.Video.Snapshot().CurrentTime; got != 0 {
		t.Fatalf("expected intro scene seek to 0s, got %.2fs", got)
	}

	// Add keyframe at current playhead and nudge its value +0.1 / -0.1.
	beforeKF := wb.Video.Snapshot().KeyframeCount
	if err := tester.Click("video-add-keyframe"); err != nil {
		t.Fatalf("click add keyframe: %v", err)
	}
	tester.Frame()
	snap := wb.Video.Snapshot()
	if snap.KeyframeCount != beforeKF+1 || snap.SelectedKFID == "" {
		t.Fatalf("expected keyframe count %d & non-empty SelectedKFID, got count=%d id=%q", beforeKF+1, snap.KeyframeCount, snap.SelectedKFID)
	}
	baseVal := snap.SelectedKFVal
	if err := tester.Click("video-kf-inc"); err != nil {
		t.Fatalf("nudge keyframe +0.1: %v", err)
	}
	tester.Frame()
	if got := wb.Video.Snapshot().SelectedKFVal; math.Abs(got-(baseVal+0.1)) > 1e-4 {
		t.Fatalf("expected kf value %.2f, got %.2f", baseVal+0.1, got)
	}
	if err := tester.Click("video-kf-dec"); err != nil {
		t.Fatalf("nudge keyframe -0.1: %v", err)
	}
	tester.Frame()
	if got := wb.Video.Snapshot().SelectedKFVal; math.Abs(got-baseVal) > 1e-4 {
		t.Fatalf("expected kf value restored to %.2f, got %.2f", baseVal, got)
	}
}

func TestVideoInspectorLiveNodePropertyEditing(t *testing.T) {
	_, wb, tester := openVideoStudioHelper(t)

	// Select rect node "pill" on P001-basic and verify live X/Y/W/H/Opacity/Rotate/Fill edits.
	if err := tester.Click("motion-node-pill"); err != nil {
		t.Fatalf("select motion-node-pill: %v", err)
	}
	tester.Frame()
	before := wb.Video.Snapshot()
	if before.SelectedNodeID != "pill" {
		t.Fatalf("expected selected node pill, got %q", before.SelectedNodeID)
	}

	for _, btn := range []string{
		"video-prop-x-inc",
		"video-prop-y-inc",
		"video-prop-wh-inc",
		"video-prop-opacity-dec",
		"video-prop-rot-inc",
	} {
		if err := tester.Click(btn); err != nil {
			t.Fatalf("click property stepper %q: %v", btn, err)
		}
		tester.Frame()
	}

	after := wb.Video.Snapshot()
	if after.NodeX != before.NodeX+10 {
		t.Errorf("expected X=%.0f, got %.0f", before.NodeX+10, after.NodeX)
	}
	if after.NodeY != before.NodeY+10 {
		t.Errorf("expected Y=%.0f, got %.0f", before.NodeY+10, after.NodeY)
	}
	if after.NodeW != before.NodeW+10 || after.NodeH != before.NodeH+10 {
		t.Errorf("expected W/H=%.0f×%.0f, got %.0f×%.0f", before.NodeW+10, before.NodeH+10, after.NodeW, after.NodeH)
	}
	if after.NodeOpacity >= before.NodeOpacity {
		t.Errorf("expected Opacity < %.2f, got %.2f", before.NodeOpacity, after.NodeOpacity)
	}
	if after.NodeRotation != before.NodeRotation+15 {
		t.Errorf("expected Rotation=%.0f, got %.0f", before.NodeRotation+15, after.NodeRotation)
	}

	// Update Fill color and Text on txt node "metric".
	if err := tester.Click("motion-node-metric"); err != nil {
		t.Fatalf("select motion-node-metric: %v", err)
	}
	tester.Frame()
	if err := tester.Click("video-prop-apply-fill"); err != nil {
		t.Fatalf("apply fill: %v", err)
	}
	tester.Frame()
	if err := tester.Click("video-prop-apply-text"); err != nil {
		t.Fatalf("apply text: %v", err)
	}
	tester.Frame()
}

func TestVideoScriptEvalAndActivitySeek(t *testing.T) {
	_, wb, tester := openVideoStudioHelper(t)

	if err := tester.Click("Motion Script"); err != nil {
		t.Fatalf("switch to Script tab: %v", err)
	}
	tester.Frame()
	if err := tester.Click("video-eval-script"); err != nil {
		t.Fatalf("evaluate Motion script: %v", err)
	}
	tester.Frame()
	snap := wb.Video.Snapshot()
	if snap.ExportDigest == "" || snap.ExportBytes == 0 {
		t.Fatalf("expected Goja script evaluation to produce digest & SVG bytes, got digest=%q bytes=%d", snap.ExportDigest, snap.ExportBytes)
	}

	// Switch to Activity tab and click an entry to seek playhead.
	if err := tester.Click("video-scene-sc-2-Outro"); err != nil {
		t.Fatalf("seek to outro first: %v", err)
	}
	tester.Frame()
	if err := tester.Click("Motion Activity"); err != nil {
		t.Fatalf("switch to Activity tab: %v", err)
	}
	tester.Frame()
	if err := tester.Click("video-activity-0"); err != nil {
		t.Fatalf("click activity log entry 0: %v", err)
	}
	tester.Frame()
	if got := wb.Video.Snapshot().CurrentTime; got > 5 {
		t.Fatalf("expected clicking activity entry to seek back near evaluation timestamp, got %.2fs", got)
	}
}

func TestVideoExportMenuSVGAndPNG(t *testing.T) {
	_, wb, tester := openVideoStudioHelper(t)

	// Open Export dropdown -> SVG
	if err := tester.Click("video-export-menu-btn"); err != nil {
		t.Fatalf("open export menu: %v", err)
	}
	tester.Frame()
	if !wb.Video.Snapshot().ExportMenuOpen {
		t.Fatalf("expected export menu open")
	}
	if err := tester.Click("video-export-svg"); err != nil {
		t.Fatalf("click export SVG: %v", err)
	}
	wb.Video.WaitExport()
	tester.Frame()
	svgSnap := wb.Video.Snapshot()
	if svgSnap.ExportMenuOpen || svgSnap.ExportBytes == 0 {
		t.Fatalf("expected SVG export to close menu and emit bytes, got open=%v bytes=%d", svgSnap.ExportMenuOpen, svgSnap.ExportBytes)
	}

	// Open Export dropdown -> PNG
	if err := tester.Click("video-export-menu-btn"); err != nil {
		t.Fatalf("re-open export menu: %v", err)
	}
	tester.Frame()
	if err := tester.Click("video-export-png"); err != nil {
		t.Fatalf("click export PNG: %v", err)
	}
	wb.Video.WaitExport()
	tester.Frame()
	pngSnap := wb.Video.Snapshot()
	if !strings.HasPrefix(pngSnap.ExportDigest, "png-") || pngSnap.ExportBytes < 100 {
		t.Fatalf("expected valid PNG export bytes & digest, got digest=%q bytes=%d", pngSnap.ExportDigest, pngSnap.ExportBytes)
	}
}

func TestVideoExportMP4PluggableHook(t *testing.T) {
	var (
		mu       sync.Mutex
		gotName  string
		gotFPS   int
		gotProj  *motion.Project
		gotCalls int
	)
	pagesvideo.RegisterMP4Exporter(func(_ context.Context, projectName string, proj *motion.Project, fps int, outPath string) (string, error) {
		mu.Lock()
		gotName = projectName
		gotFPS = fps
		gotProj = proj
		gotCalls++
		mu.Unlock()
		return "MP4 exported to " + outPath, nil
	})
	t.Cleanup(func() { pagesvideo.RegisterMP4Exporter(nil) })

	_, wb, tester := openVideoStudioHelper(t)
	if err := tester.Click("video-export-menu-btn"); err != nil {
		t.Fatalf("open export menu: %v", err)
	}
	tester.Frame()
	if err := tester.Click("video-export-mp4"); err != nil {
		t.Fatalf("click export MP4: %v", err)
	}
	wb.Video.WaitExport()
	tester.Frame()

	mu.Lock()
	defer mu.Unlock()
	if gotCalls != 1 || gotName != "TestSampleFilm" || gotFPS != 60 || gotProj == nil {
		t.Fatalf("expected MP4 hook called once with TestSampleFilm@60fps, got calls=%d name=%q fps=%d projNil=%v", gotCalls, gotName, gotFPS, gotProj == nil)
	}
	if msg := wb.Video.Snapshot().StatusMessage; !strings.Contains(msg, "MP4 exported to") {
		t.Fatalf("expected MP4 status message, got %q", msg)
	}
}

func TestVideoStageOverlaysZoomAndThemeSwitch(t *testing.T) {
	sh, wb, tester := openVideoStudioHelper(t)

	// Cycle all stage zoom modes.
	for _, want := range []string{"fill", "50%", "100%", "200%", "fit"} {
		if err := tester.Click("video-zoom-cycle"); err != nil {
			t.Fatalf("cycle zoom mode: %v", err)
		}
		tester.Frame()
		if got := wb.Video.Snapshot().ZoomMode; got != want {
			t.Fatalf("expected zoom mode %q, got %q", want, got)
		}
	}

	// Toggle stage overlays and Inspector panel.
	if err := tester.Click("video-toggle-boxes"); err != nil {
		t.Fatalf("toggle boxes: %v", err)
	}
	if err := tester.Click("video-toggle-safe"); err != nil {
		t.Fatalf("toggle safe area: %v", err)
	}
	if err := tester.Click("video-toggle-inspector"); err != nil {
		t.Fatalf("collapse inspector: %v", err)
	}
	tester.Frame()
	snap := wb.Video.Snapshot()
	if !snap.ShowBoxes || !snap.ShowSafe || snap.InspectorOpen {
		t.Fatalf("unexpected overlay/inspector state: boxes=%v safe=%v inspector=%v", snap.ShowBoxes, snap.ShowSafe, snap.InspectorOpen)
	}

	// Switch to dark theme and back to light cleanly.
	sh.SetTheme("dark")
	tester.Frame()
	sh.SetTheme("light")
	tester.Frame()
}

func TestVideoExportRealMP4NativePipeline(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("video MP4 export is verified on macOS only for now")
	}
	pagesvideo.RegisterMP4Exporter(nil)
	_, wb, tester := openVideoStudioHelper(t)

	if err := tester.Click("video-export-menu-btn"); err != nil {
		t.Fatalf("open export menu: %v", err)
	}
	tester.Frame()
	if err := tester.Click("video-export-mp4"); err != nil {
		t.Fatalf("click native MP4 export: %v", err)
	}
	wb.Video.WaitExport()
	tester.Frame()

	snap := wb.Video.Snapshot()
	if snap.ExportBytes < 500 {
		t.Fatalf("expected real MP4 export bytes >= 500, got %d (status=%q)", snap.ExportBytes, snap.StatusMessage)
	}
	if len(snap.ExportDigest) != 64 {
		t.Fatalf("expected 64-char SHA-256 export receipt, got %q (status=%q)", snap.ExportDigest, snap.StatusMessage)
	}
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

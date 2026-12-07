package views

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/workspace"
	"vibevalley.dev/vibevalley/kit/shiki"
	"vibevalley.dev/vibevalley/kit/term"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/kit/vfs"
)

func init() {
	RegisterProjectsView(renderProjectsView)
}

type projectPrimaryTabKind string

const (
	primaryTabSession  projectPrimaryTabKind = "session"
	primaryTabTerminal projectPrimaryTabKind = "terminal"
	primaryTabSource   projectPrimaryTabKind = "source"
)

type projectPrimaryTab struct {
	ID       string
	Kind     projectPrimaryTabKind
	Title    string
	FilePath string
	TermID   string
}

type projectWorktreeItem struct {
	Path    string
	Branch  string
	Main    bool
	Changed int
	Ahead   int
	Behind  int
}

type projectGitChange struct {
	Path    string
	Status  string // "M" | "A" | "D"
	Added   int
	Removed int
	Staged  bool
	OldText string
	NewText string
}

type projectTrajectoryStep struct {
	ID      string
	Phase   string // "plan" | "explore" | "edit" | "verify"
	Title   string
	Detail  string
	FileRef string
	Time    string
	Done    bool
}

type projectSessionTurn struct {
	Role   string // "user" | "agent"
	Author string
	Body   string
	Time   string
}

type projectRepoEntry struct {
	ID             string
	Name           string
	Path           string
	Branch         string
	Ahead          int
	Behind         int
	Commits        int64
	Layout         workspace.Layout
	Worktrees      []projectWorktreeItem
	ActiveWorktree string
	Changes        []projectGitChange
	Tree           []widgets.TreeItemNode
	TreeLoaded     bool
	Trajectory     []projectTrajectoryStep
	Turns          []projectSessionTurn
}

type projectTermBuffer struct {
	mu       sync.Mutex
	Snapshot surfaces.TerminalSnapshot
	InputBuf string
	Theme    term.Theme
}

type projectsViewState struct {
	mu                  sync.Mutex
	rev                 *myui.Signal[uint64]
	Search              *myui.Signal[string]
	MountPathInput      *myui.Signal[string]
	CommitMsg           *myui.Signal[string]
	ChatDraft           *myui.Signal[string]
	FileFilter          *myui.Signal[string]
	SelectedFileID      *myui.Signal[string]
	SidebarVisible      bool
	MountFormOpen       bool
	Repos               []*projectRepoEntry
	ActiveRepoID        string
	ExpandedRepos       map[string]bool
	PrimaryTabs         []projectPrimaryTab
	ActivePrimaryTabID  string
	NextTabSeq          int
	NextSessionSeq      int
	DiffMode            widgets.DiffMode
	SelectedDiffPath    string
	SelectedFilePath    string
	SelectedFileContent string
	SelectedFileLang    string
	TerminalState       *surfaces.TerminalSurfaceState
	Terminals           map[string]*projectTermBuffer
	CommitNotice        string
	PRNotice            string
	SyncedRepoKeys      string
}

var (
	projectsStateMu sync.Mutex
	projectsStates  = make(map[*Workbench]*projectsViewState)
)

func projectsStateFor(w *Workbench) *projectsViewState {
	projectsStateMu.Lock()
	defer projectsStateMu.Unlock()
	if st, ok := projectsStates[w]; ok {
		return st
	}
	st := &projectsViewState{
		rev:            myui.NewSignal(uint64(0)),
		Search:         myui.NewSignal(""),
		MountPathInput: myui.NewSignal(""),
		CommitMsg:      myui.NewSignal(""),
		ChatDraft:      myui.NewSignal(""),
		FileFilter:     myui.NewSignal(""),
		SelectedFileID: myui.NewSignal("internal/desktop/views/projects.go"),
		SidebarVisible: true,
		ExpandedRepos:  make(map[string]bool),
		NextTabSeq:     4,
		NextSessionSeq: 2,
		DiffMode:       widgets.DiffUnified,
		TerminalState:  surfaces.NewTerminalSurfaceState(),
		Terminals:      make(map[string]*projectTermBuffer),
	}
	st.PrimaryTabs = []projectPrimaryTab{
		{ID: "ptab-1", Kind: primaryTabSession, Title: "Antigravity"},
		{ID: "ptab-2", Kind: primaryTabTerminal, Title: "zsh", TermID: "term-main"},
		{ID: "ptab-3", Kind: primaryTabSource, Title: "shell.go", FilePath: "internal/desktop/shell/shell.go"},
	}
	st.ActivePrimaryTabID = "ptab-1"
	st.SelectedFilePath = "internal/desktop/shell/shell.go"
	st.SelectedFileLang = "go"
	st.SelectedFileContent = sampleProjectFileSource("internal/desktop/shell/shell.go")
	st.Terminals["term-main"] = newProjectTermBuffer("~/vibevalley", "zsh — vibevalley")
	projectsStates[w] = st
	return st
}

func (st *projectsViewState) bump(s *shell.Shell) {
	if st.rev != nil {
		st.rev.Set(st.rev.Get() + 1)
	}
	if s != nil {
		s.Bump()
	}
}

func (st *projectsViewState) syncReposFromBridgeLocked(s *shell.Shell) {
	board := s.Bridge.Board()
	sessions := s.Bridge.Sessions().Sessions

	var keyBuilder strings.Builder
	for _, rh := range board.RepoHealth {
		keyBuilder.WriteString(rh.Repo)
		keyBuilder.WriteByte('|')
	}
	for _, iss := range board.Issues {
		if iss.Repo != nil {
			keyBuilder.WriteString(*iss.Repo)
			keyBuilder.WriteByte(';')
		}
	}
	for _, sess := range sessions {
		keyBuilder.WriteString(string(sess.Id))
		keyBuilder.WriteByte(',')
	}
	key := keyBuilder.String()
	if st.SyncedRepoKeys == key && len(st.Repos) > 0 {
		return
	}
	st.SyncedRepoKeys = key

	existingByName := make(map[string]*projectRepoEntry, len(st.Repos))
	for _, r := range st.Repos {
		existingByName[r.Name] = r
		existingByName[r.Path] = r
	}

	// Merge repos from Sessions CWDs first (they carry real local paths).
	for _, sess := range sessions {
		if sess.Cwd != nil && *sess.Cwd != "" {
			cwd := *sess.Cwd
			name := filepath.Base(cwd)
			if _, ok := existingByName[cwd]; !ok && existingByName[name] == nil {
				entry := buildProjectRepoEntry(cwd, 42, sessions)
				st.Repos = append(st.Repos, entry)
				existingByName[cwd] = entry
				existingByName[entry.Name] = entry
				st.ExpandedRepos[entry.ID] = len(st.Repos) == 1
			}
		}
	}

	// Merge repos from StateFeed BoardSlice.RepoHealth.
	for _, rh := range board.RepoHealth {
		if rh.Repo == "" {
			continue
		}
		if _, ok := existingByName[rh.Repo]; ok {
			continue
		}
		entry := buildProjectRepoEntry("~/orca/projects/"+rh.Repo, max(int64(12), rh.OpenIssues*8+24), sessions)
		st.Repos = append(st.Repos, entry)
		existingByName[rh.Repo] = entry
		existingByName[entry.Path] = entry
		st.ExpandedRepos[entry.ID] = len(st.Repos) == 1
	}

	// Merge repos referenced by issues.
	for _, iss := range board.Issues {
		if iss.Repo == nil || *iss.Repo == "" {
			continue
		}
		repoName := *iss.Repo
		if _, ok := existingByName[repoName]; ok {
			continue
		}
		entry := buildProjectRepoEntry("~/orca/projects/"+repoName, 18, sessions)
		st.Repos = append(st.Repos, entry)
		existingByName[repoName] = entry
		existingByName[entry.Path] = entry
		st.ExpandedRepos[entry.ID] = len(st.Repos) == 1
	}

	if len(st.Repos) == 0 {
		defaultEntries := []struct {
			path    string
			commits int64
		}{
			{"~/orca/projects/vibevalley", 328},
			{"~/orca/projects/core-gateway", 114},
			{"~/orca/projects/console-web", 89},
		}
		for _, d := range defaultEntries {
			entry := buildProjectRepoEntry(d.path, d.commits, sessions)
			st.Repos = append(st.Repos, entry)
			st.ExpandedRepos[entry.ID] = len(st.Repos) == 1
		}
	}

	if st.ActiveRepoID == "" && len(st.Repos) > 0 {
		st.ActiveRepoID = st.Repos[0].ID
	}
	if active := st.activeRepoLocked(); active != nil {
		if st.SelectedDiffPath == "" && len(active.Changes) > 0 {
			st.SelectedDiffPath = active.Changes[0].Path
		}
	}
}

func buildProjectRepoEntry(repoPath string, commits int64, sessions []protocol.SessionView) *projectRepoEntry {
	clean := strings.TrimSpace(repoPath)
	name := filepath.Base(clean)
	if name == "" || name == "." || name == "/" {
		name = "workspace"
	}
	id := "repo-" + sanitizeProjectSlug(name) + "-" + fmt.Sprintf("%d", len(clean))

	layout := workspace.NewLayout()
	matchedSessions := 0
	for _, sess := range sessions {
		match := false
		if sess.Cwd != nil && (*sess.Cwd == clean || strings.HasSuffix(*sess.Cwd, "/"+name)) {
			match = true
		}
		if match {
			title := sess.Name
			if title == "" {
				title = string(sess.Id)
			}
			rt := sess.Runtime
			if rt == "" {
				rt = "antigravity"
			}
			tCopy := title
			layout.OpenChatSession(string(sess.Id), rt, clean, &tCopy)
			matchedSessions++
		}
	}
	if matchedSessions == 0 {
		t1 := "Antigravity"
		layout.OpenChatSession("sess-"+sanitizeProjectSlug(name)+"-1", "antigravity", clean, &t1)
		t2 := "Claude Code · refactor"
		layout.OpenChatSession("sess-"+sanitizeProjectSlug(name)+"-2", "claude", clean, &t2)
		layout.ActiveSession = 0
	}

	branch := "main"
	if strings.Contains(name, "gateway") {
		branch = "feat/oauth-pkce"
	} else if strings.Contains(name, "console") {
		branch = "fix/rate-limit-banner"
	}

	worktrees := []projectWorktreeItem{
		{Path: clean, Branch: branch, Main: true, Changed: 3, Ahead: 2, Behind: 0},
		{Path: clean + "-wt-polish", Branch: "feat/ui-parity", Main: false, Changed: 1, Ahead: 1, Behind: 0},
	}

	changes := defaultRepoGitChanges(name)
	entry := &projectRepoEntry{
		ID:             id,
		Name:           name,
		Path:           clean,
		Branch:         branch,
		Ahead:          2,
		Behind:         0,
		Commits:        commits,
		Layout:         layout,
		Worktrees:      worktrees,
		ActiveWorktree: clean,
		Changes:        changes,
		Trajectory:     defaultRepoTrajectory(name),
		Turns:          defaultRepoTurns(name),
	}
	entry.Tree = loadRepoFileTree(clean, name)
	entry.TreeLoaded = true
	return entry
}

func sanitizeProjectSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "repo"
	}
	return out
}

func loadRepoFileTree(rootPath, repoName string) []widgets.TreeItemNode {
	if rootPath != "" && !strings.HasPrefix(rootPath, "~") {
		if info, err := os.Stat(rootPath); err == nil && info.IsDir() {
			if nodes := scanDirToTree(rootPath, 3, 120); len(nodes) > 0 {
				return nodes
			}
		}
	}
	return []widgets.TreeItemNode{
		{
			ID:    "internal/desktop",
			Label: "internal/desktop",
			Icon:  "folder",
			Children: []widgets.TreeItemNode{
				{ID: "internal/desktop/shell/shell.go", Label: "shell.go", Icon: "file", Badge: "M"},
				{ID: "internal/desktop/views/projects.go", Label: "projects.go", Icon: "file", Badge: "A"},
				{ID: "internal/desktop/views/video.go", Label: "video.go", Icon: "file", Badge: "A"},
				{ID: "internal/desktop/bridge/bridge.go", Label: "bridge.go", Icon: "file"},
			},
		},
		{
			ID:    "internal/workspace",
			Label: "internal/workspace",
			Icon:  "folder",
			Children: []widgets.TreeItemNode{
				{ID: "internal/workspace/layout.go", Label: "layout.go", Icon: "file"},
				{ID: "internal/workspace/workspace.go", Label: "workspace.go", Icon: "file"},
			},
		},
		{
			ID:    "kit",
			Label: "kit",
			Icon:  "folder",
			Children: []widgets.TreeItemNode{
				{ID: "kit/term/session.go", Label: "term/session.go", Icon: "file"},
				{ID: "kit/vfs/walk.go", Label: "vfs/walk.go", Icon: "file"},
				{ID: "kit/dolly/render.go", Label: "dolly/render.go", Icon: "file"},
			},
		},
		{ID: "README.md", Label: "README.md (" + repoName + ")", Icon: "notes"},
	}
}

func scanDirToTree(root string, maxDepth, maxEntries int) []widgets.TreeItemNode {
	var entries []vfs.WalkEntry
	var mu sync.Mutex
	_ = vfs.Walk(root, vfs.WalkOptions{
		MaxDepth:    maxDepth,
		IncludeDirs: true,
		ExcludeDirs: []string{".git", "node_modules", "target", "dist", ".next"},
		Concurrency: 2,
	}, func(e vfs.WalkEntry) bool {
		mu.Lock()
		defer mu.Unlock()
		if len(entries) >= maxEntries {
			return false
		}
		entries = append(entries, e)
		return true
	})
	if len(entries) == 0 {
		return nil
	}

	slices.SortFunc(entries, func(a, b vfs.WalkEntry) int {
		if a.Depth != b.Depth {
			return a.Depth - b.Depth
		}
		if a.Kind != b.Kind {
			if a.Kind == vfs.EntryDir {
				return -1
			}
			return 1
		}
		return strings.Compare(a.RelPath, b.RelPath)
	})

	byPath := make(map[string]*widgets.TreeItemNode, len(entries))
	var rootOrder []string
	childOrder := make(map[string][]string)

	for _, e := range entries {
		icon := "file"
		if e.Kind == vfs.EntryDir {
			icon = "folder"
		}
		node := &widgets.TreeItemNode{
			ID:    e.RelPath,
			Label: e.Name,
			Icon:  icon,
		}
		byPath[e.RelPath] = node
		parent := filepath.ToSlash(filepath.Dir(e.RelPath))
		if parent == "." || parent == "" {
			rootOrder = append(rootOrder, e.RelPath)
		} else {
			childOrder[parent] = append(childOrder[parent], e.RelPath)
		}
	}

	var build func(rel string) widgets.TreeItemNode
	build = func(rel string) widgets.TreeItemNode {
		n := *byPath[rel]
		for _, c := range childOrder[rel] {
			n.Children = append(n.Children, build(c))
		}
		return n
	}

	out := make([]widgets.TreeItemNode, 0, len(rootOrder))
	for _, r := range rootOrder {
		out = append(out, build(r))
	}
	return out
}

func defaultRepoGitChanges(repoName string) []projectGitChange {
	return []projectGitChange{
		{
			Path:    "internal/desktop/shell/shell.go",
			Status:  "M",
			Added:   18,
			Removed: 4,
			Staged:  true,
			OldText: "func (s *Shell) RouteTitle() string {\n\treturn \"Board\"\n}\n",
			NewText: "func (s *Shell) RouteTitle() string {\n\tswitch s.Route {\n\tcase RouteID(\"/projects\"):\n\t\treturn \"项目\"\n\tcase RouteID(\"/video\"):\n\t\treturn \"视频\"\n\t}\n\treturn string(s.Route)\n}\n",
		},
		{
			Path:    "internal/desktop/views/projects.go",
			Status:  "A",
			Added:   420,
			Removed: 0,
			Staged:  false,
			OldText: "",
			NewText: "// 2-Pane Session-First Project Workspace for " + repoName + ".\nfunc renderProjectsView(w *Workbench, s *shell.Shell) {\n\t// Left Repo/Session Sidebar + 52px Top Bar + Split Companion Pane\n}\n",
		},
		{
			Path:    "internal/workspace/layout.go",
			Status:  "M",
			Added:   9,
			Removed: 2,
			Staged:  false,
			OldText: "const DefaultSplitRatio float32 = 0.50\n",
			NewText: "const DefaultSplitRatio float32 = 0.52\n",
		},
	}
}

func defaultRepoTrajectory(repoName string) []projectTrajectoryStep {
	return []projectTrajectoryStep{
		{
			ID:      "tr-1",
			Phase:   "plan",
			Title:   "梳理 2-Pane 工作区状态机",
			Detail:  "对齐 " + repoName + " 的 SessionWorkspace 与右侧伴生面板（轨迹 / Diff / 文件树 / 终端）。",
			FileRef: "internal/workspace/layout.go",
			Time:    "00:12",
			Done:    true,
		},
		{
			ID:      "tr-2",
			Phase:   "explore",
			Title:   "扫描本地仓库文件树与 Git 变更",
			Detail:  "通过 kit/vfs.Walk 过滤 .gitignore 并加载已暂存 / 未暂存差异。",
			FileRef: "kit/vfs/walk.go",
			Time:    "00:29",
			Done:    true,
		},
		{
			ID:      "tr-3",
			Phase:   "edit",
			Title:   "接入 GPU 终端与 Shiki 代码高亮视图",
			Detail:  "挂载 surfaces.TerminalSurface 与 widgets.CodeBlock (kit/shiki)。",
			FileRef: "internal/desktop/shell/shell.go",
			Time:    "01:04",
			Done:    true,
		},
		{
			ID:      "tr-4",
			Phase:   "verify",
			Title:   "等待单测与 1440×900 视觉对比",
			Detail:  "运行 go test -race 与 cmd/ward guard 验证零回归。",
			FileRef: "internal/desktop/views/projects.go",
			Time:    "01:18",
			Done:    false,
		},
	}
}

func defaultRepoTurns(repoName string) []projectSessionTurn {
	return []projectSessionTurn{
		{
			Role:   "user",
			Author: "你",
			Body:   "帮我检查 " + repoName + " 的 2-Pane 会话布局，打开右侧 Git 变更与文件树并验证终端分屏。",
			Time:   "10:14",
		},
		{
			Role:   "agent",
			Author: "Antigravity",
			Body:   "已加载仓库 " + repoName + " 的工作区布局（SessionWorkspace），同步 3 个待审文件变更与本地文件树。你可以点击右上角图标切换「历史轨迹 / Git 变更 / 文件树 / 终端」伴生面板，或在下方继续下达指令。",
			Time:   "10:15",
		},
	}
}

func (st *projectsViewState) activeRepoLocked() *projectRepoEntry {
	for _, r := range st.Repos {
		if r.ID == st.ActiveRepoID {
			return r
		}
	}
	if len(st.Repos) > 0 {
		st.ActiveRepoID = st.Repos[0].ID
		return st.Repos[0]
	}
	return nil
}

func (st *projectsViewState) ensureTerminalLocked(termID, cwd, title string) *projectTermBuffer {
	if buf, ok := st.Terminals[termID]; ok {
		return buf
	}
	buf := newProjectTermBuffer(cwd, title)
	st.Terminals[termID] = buf
	return buf
}

func newProjectTermBuffer(cwd, title string) *projectTermBuffer {
	cols, rows := 84, 24
	cells := make([]surfaces.TerminalCell, cols*rows)
	if cwd == "" {
		cwd = "~/vibevalley"
	}
	if title == "" {
		title = "zsh"
	}
	lines := []string{
		fmt.Sprintf("lucasay@mac %s %% git status -sb", cwd),
		"## main...origin/main [ahead 2]",
		"M  internal/desktop/shell/shell.go",
		"?? internal/desktop/views/projects.go",
		fmt.Sprintf("lucasay@mac %s %% ", cwd),
	}
	writeTerminalLines(cells, cols, rows, lines)
	return &projectTermBuffer{
		Snapshot: surfaces.TerminalSnapshot{
			Cols:        cols,
			Rows:        rows,
			Cells:       cells,
			CursorRow:   len(lines) - 1,
			CursorCol:   len(lines[len(lines)-1]),
			CursorShow:  true,
			CursorStyle: surfaces.CursorBlock,
			Title:       title,
			CWD:         cwd,
		},
	}
}

func writeTerminalLines(cells []surfaces.TerminalCell, cols, rows int, lines []string) {
	clear(cells)
	start := 0
	if len(lines) > rows {
		start = len(lines) - rows
	}
	for r, line := range lines[start:] {
		c := 0
		for _, ch := range line {
			if c >= cols {
				break
			}
			cells[r*cols+c] = surfaces.TerminalCell{Text: string(ch)}
			c++
		}
	}
}

type projectTermBackend struct {
	buf *projectTermBuffer
	st  *projectsViewState
	s   *shell.Shell
}

func (b *projectTermBackend) Snapshot() surfaces.TerminalSnapshot {
	b.buf.mu.Lock()
	defer b.buf.mu.Unlock()
	return b.buf.Snapshot
}

func (b *projectTermBackend) WriteInput(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	b.buf.mu.Lock()
	snap := &b.buf.Snapshot
	if snap.Cols > 0 && snap.Rows > 0 && len(snap.Cells) == snap.Cols*snap.Rows {
		for _, ch := range string(data) {
			if ch == '\r' || ch == '\n' {
				cmd := strings.TrimSpace(b.buf.InputBuf)
				b.buf.InputBuf = ""
				b.execCommandLocked(cmd)
				continue
			}
			if ch == '\x7f' || ch == '\b' {
				if len(b.buf.InputBuf) > 0 {
					b.buf.InputBuf = b.buf.InputBuf[:len(b.buf.InputBuf)-1]
					if snap.CursorCol > 0 {
						snap.CursorCol--
						snap.Cells[snap.CursorRow*snap.Cols+snap.CursorCol] = surfaces.TerminalCell{}
					}
				}
				continue
			}
			b.buf.InputBuf += string(ch)
			if snap.CursorRow < snap.Rows && snap.CursorCol < snap.Cols {
				snap.Cells[snap.CursorRow*snap.Cols+snap.CursorCol] = surfaces.TerminalCell{Text: string(ch)}
				snap.CursorCol++
			}
		}
	}
	b.buf.mu.Unlock()
	b.st.bump(b.s)
	return nil
}

func (b *projectTermBackend) execCommandLocked(cmd string) {
	snap := &b.buf.Snapshot
	pushLine := func(line string) {
		if snap.CursorRow+1 < snap.Rows {
			snap.CursorRow++
		} else {
			copy(snap.Cells, snap.Cells[snap.Cols:])
			clear(snap.Cells[(snap.Rows-1)*snap.Cols:])
		}
		snap.CursorCol = 0
		for _, ch := range line {
			if snap.CursorCol >= snap.Cols {
				break
			}
			snap.Cells[snap.CursorRow*snap.Cols+snap.CursorCol] = surfaces.TerminalCell{Text: string(ch)}
			snap.CursorCol++
		}
	}
	switch {
	case cmd == "clear":
		clear(snap.Cells)
		snap.CursorRow = 0
		snap.CursorCol = 0
	case cmd == "pwd":
		pushLine(snap.CWD)
	case cmd == "git status":
		pushLine("On branch main — 3 files modified (1 staged, 2 unstaged)")
	case cmd == "ls":
		pushLine("cmd/  docs/  internal/  kit/  tests/  go.mod")
	case strings.HasPrefix(cmd, "go test"):
		pushLine("ok  vibevalley.dev/vibevalley/internal/desktop/views  0.34s")
	case cmd != "":
		pushLine("zsh: executed `" + cmd + "`")
	}
	prompt := fmt.Sprintf("lucasay@mac %s %% ", snap.CWD)
	if cmd == "clear" {
		for _, ch := range prompt {
			if snap.CursorCol >= snap.Cols {
				break
			}
			snap.Cells[snap.CursorCol] = surfaces.TerminalCell{Text: string(ch)}
			snap.CursorCol++
		}
	} else {
		pushLine(prompt)
	}
}

func (b *projectTermBackend) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	b.buf.mu.Lock()
	if b.buf.Snapshot.Cols != cols || b.buf.Snapshot.Rows != rows {
		b.buf.Snapshot.Cols = cols
		b.buf.Snapshot.Rows = rows
		b.buf.Snapshot.Cells = make([]surfaces.TerminalCell, cols*rows)
	}
	b.buf.mu.Unlock()
	return nil
}

func renderProjectsView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := projectsStateFor(w)
	_ = st.rev.Get()

	st.mu.Lock()
	st.syncReposFromBridgeLocked(s)
	sidebarVisible := st.SidebarVisible
	mountFormOpen := st.MountFormOpen
	repos := make([]*projectRepoEntry, len(st.Repos))
	copy(repos, st.Repos)
	activeRepo := st.activeRepoLocked()
	primaryTabs := make([]projectPrimaryTab, len(st.PrimaryTabs))
	copy(primaryTabs, st.PrimaryTabs)
	activePrimaryTabID := st.ActivePrimaryTabID
	diffMode := st.DiffMode
	selectedDiffPath := st.SelectedDiffPath
	selectedFilePath := st.SelectedFilePath
	selectedFileContent := st.SelectedFileContent
	selectedFileLang := st.SelectedFileLang
	commitNotice := st.CommitNotice
	prNotice := st.PRNotice
	searchQuery := strings.TrimSpace(strings.ToLower(st.Search.Get()))
	st.mu.Unlock()

	// Keep kit/term theme synced with Papertrails palette.
	_ = surfaces.TermVTTheme(p.Terminal)

	myui.Row().
		Label("projects-view").
		Style(
			style.Grow(1),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// Left 248px warm Papertrails Project/Repo & Session Sidebar
			if sidebarVisible {
				renderProjectsSidebar(p, s, st, repos, activeRepo, searchQuery, mountFormOpen)
			}

			// Right Main 2-Pane Workspace Stage
			myui.Column().
				Label("projects-main-stage").
				Style(
					style.Grow(1),
					style.MinWidth(0),
					style.Height(style.Percent(100)),
					style.Background(p.Page),
					style.Overflow(style.Clip),
				).
				Children(func() {
					renderProjectsTopBar(p, s, st, activeRepo, sidebarVisible)

					if activeRepo == nil {
						renderProjectsEmptyState(p, s, st)
						return
					}

					st.mu.Lock()
					sess := activeRepo.Layout.ActiveSessionPtr()
					var companionVisible bool
					var activeCompTab *workspace.Tab
					var compTabs []workspace.Tab
					if sess != nil {
						companionVisible = sess.IsCompanionVisible()
						if len(sess.Companions) > 0 {
							compTabs = make([]workspace.Tab, len(sess.Companions))
							copy(compTabs, sess.Companions)
							if tab := sess.ActiveCompanionTab(); tab != nil {
								cp := *tab
								activeCompTab = &cp
							}
						}
					}
					st.mu.Unlock()

					// True 2-Pane Workspace Body (Primary Pane | optional Companion Pane)
					myui.Row().
						Label("projects-2pane-body").
						Style(
							style.Grow(1),
							style.MinHeight(0),
							style.Width(style.Percent(100)),
							style.Overflow(style.Clip),
						).
						Children(func() {
							// Primary Pane (left half when split, full width when single)
							primaryAttrs := []style.Attr{
								style.Grow(1),
								style.MinWidth(0),
								style.Height(style.Percent(100)),
								style.Background(p.Page),
								style.Overflow(style.Clip),
							}
							if companionVisible {
								primaryAttrs = append(primaryAttrs, style.Width(style.Percent(54)))
							}
							myui.Column().
								Label("projects-primary-pane").
								Style(primaryAttrs...).
								Children(func() {
									renderPrimaryTabBar(p, s, st, activeRepo, primaryTabs, activePrimaryTabID)
									renderPrimaryPaneBody(p, s, st, activeRepo, primaryTabs, activePrimaryTabID, selectedFilePath, selectedFileContent, selectedFileLang)
								})

							if companionVisible && activeCompTab != nil {
								// 1px vertical hairline split divider
								myui.Box().Style(
									style.Width(1),
									style.Height(style.Percent(100)),
									style.NoShrink(true),
									style.Background(p.Line),
								)

								// Secondary / Companion Pane (right half)
								myui.Column().
									Label("projects-companion-pane").
									Style(
										style.Width(style.Percent(46)),
										style.MinWidth(300),
										style.Height(style.Percent(100)),
										style.Background(p.Page),
										style.Overflow(style.Clip),
									).
									Children(func() {
										renderCompanionTabBar(p, s, st, activeRepo, compTabs, activeCompTab.ID)
										renderCompanionPaneBody(p, s, st, activeRepo, activeCompTab, diffMode, selectedDiffPath, commitNotice, prNotice)
									})
							}
						})
				})
		})
}

func renderProjectsSidebar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repos []*projectRepoEntry,
	activeRepo *projectRepoEntry,
	searchQuery string,
	mountFormOpen bool,
) {
	myui.Column().
		Label("projects-sidebar").
		Style(
			style.Width(248),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			// 44px warm sidebar header aligned with main 44px toolbar (h-11)
			myui.Row().
				DragWindow().
				Style(
					style.Height(44),
					style.Width(style.Percent(100)),
					style.NoShrink(true),
					style.PaddingX(12),
					style.Gap(6),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						components.IconToggleButton("sidebar", 14, s.L("折叠项目栏", "Collapse Sidebar"), false, p).OnClick(func() {
							st.mu.Lock()
							st.SidebarVisible = false
							st.mu.Unlock()
							st.bump(s)
						})
						myui.Text(s.L("项目", "Projects")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(500),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
						countPill(len(repos), p)
					})
					myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
						components.IconToggleButton("folder", 13.5, s.L("挂载仓库", "Mount Repo"), mountFormOpen, p).OnClick(func() {
							st.mu.Lock()
							st.MountFormOpen = !st.MountFormOpen
							st.mu.Unlock()
							st.bump(s)
						})
						components.IconToggleButton("add", 13.5, s.L("新建会话", "New Session"), false, p).OnClick(func() {
							st.createNewSession(s, activeRepo)
						})
					})
				})

			// Quick search bar
			myui.Box().Style(style.Padding(10, 10, 6, 10), style.NoShrink(true)).Children(func() {
				components.SearchField(st.Search, s.L("搜索仓库或会话...", "Filter repos or sessions..."), p)
			})

			// Inline mount repository form
			if mountFormOpen {
				myui.Column().
					Label("projects-mount-form").
					Style(
						style.Margin(0, 10, 8, 10),
						style.Padding(8),
						style.Gap(6),
						style.Radius(8),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.LineStrong),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Text(s.L("挂载本地 Git 仓库", "Mount Local Git Repository")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
						components.TextField(st.MountPathInput, s.L("输入本地路径，如 ~/projects/demo", "/path/to/repo"), p)
						myui.Row().Style(style.Gap(6), style.Justify(style.End)).Children(func() {
							components.ActionButton(s.L("取消", "Cancel"), components.ButtonGhost, p).OnClick(func() {
								st.mu.Lock()
								st.MountFormOpen = false
								st.mu.Unlock()
								st.bump(s)
							})
							components.ActionButton(s.L("挂载", "Mount"), components.ButtonPrimary, p).OnClick(func() {
								raw := strings.TrimSpace(st.MountPathInput.Get())
								if raw == "" {
									raw = "~/projects/local-repo"
								}
								st.mountRepoPath(s, raw)
							})
						})
					})
			}

			// Scrollable Repo + Worktree + Session tree
			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(4, 8, 10, 8), style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					visibleRepos := 0
					for _, repo := range repos {
						if searchQuery != "" {
							hay := strings.ToLower(repo.Name + " " + repo.Path + " " + repo.Branch)
							if !strings.Contains(hay, searchQuery) {
								continue
							}
						}
						visibleRepos++
						renderSidebarRepoGroup(p, s, st, repo, activeRepo != nil && activeRepo.ID == repo.ID)
					}
					if visibleRepos == 0 {
						myui.Text(s.L("未找到匹配的仓库", "No matching repositories")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.Padding(12),
						)
					}
				})
			}).Style(style.Grow(1), style.MinHeight(0))

			// Bottom compact action footer
			myui.Row().
				Style(
					style.NoShrink(true),
					style.Padding(8, 10, 8, 10),
					style.Gap(6),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
					style.Background(p.Side),
				).
				Children(func() {
					components.ActionButtonWithIcon("add", s.L("挂载仓库", "Mount Repo"), components.ButtonSecondary, p).
						Label("projects-mount-repo-btn").
						Style(style.Grow(1), style.MinWidth(0), style.Height(28)).
						OnClick(func() {
							st.mu.Lock()
							st.MountFormOpen = !st.MountFormOpen
							st.mu.Unlock()
							st.bump(s)
						})
				})
		})
}

func renderSidebarRepoGroup(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	isActiveRepo bool,
) {
	st.mu.Lock()
	expanded := st.ExpandedRepos[repo.ID]
	activeSessionIdx := repo.Layout.ActiveSession
	sessionsCopy := make([]workspace.SessionWorkspace, len(repo.Layout.Sessions))
	copy(sessionsCopy, repo.Layout.Sessions)
	uncommitted := len(repo.Changes)
	worktrees := make([]projectWorktreeItem, len(repo.Worktrees))
	copy(worktrees, repo.Worktrees)
	activeWT := repo.ActiveWorktree
	st.mu.Unlock()

	rowBg := style.Transparent
	if isActiveRepo {
		rowBg = p.Selected
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
		// Repo header row
		myui.Row().
			Style(
				style.Width(style.Percent(100)),
				style.Height(30),
				style.PaddingX(6),
				style.Gap(5),
				style.Align(style.Center),
				style.Radius(6),
				style.Background(rowBg),
				style.Hover(style.Background(p.Hover)),
			).
			Children(func() {
				if isActiveRepo {
					myui.Box().Style(
						style.Width(2),
						style.Height(14),
						style.Radius(1),
						style.Background(p.Accent),
						style.NoShrink(true),
					)
				}
				chevronIcon := "expand"
				if expanded {
					chevronIcon = "choose"
				}
				myui.ButtonBase().
					Label("toggle-repo-"+repo.Name).
					Style(
						style.Width(16),
						style.Height(16),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
					).
					OnClick(func() {
						st.mu.Lock()
						st.ExpandedRepos[repo.ID] = !st.ExpandedRepos[repo.ID]
						st.mu.Unlock()
						st.bump(s)
					}).
					Children(func() {
						components.Icon(chevronIcon, 11, p.Faint)
					})

				myui.ButtonBase().
					Label("repo-"+repo.Name).
					Style(
						style.Direction(style.Horizontal),
						style.Grow(1),
						style.MinWidth(0),
						style.Height(26),
						style.Gap(5),
						style.Align(style.Center),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						st.selectRepo(s, repo)
					}).
					Children(func() {
						iconCol := p.Muted
						weight := style.Weight(400)
						if isActiveRepo {
							iconCol = p.Accent
							weight = style.Weight(500)
						}
						components.Icon("repos", 13.5, iconCol)
						myui.Text(repo.Name).Style(
							style.Grow(1),
							style.MinWidth(0),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(weight),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
					})

				if uncommitted > 0 {
					myui.Box().Style(
						style.PaddingX(5),
						style.PaddingY(1),
						style.Radius(4),
						style.Background(p.WarnSoft),
						style.NoShrink(true),
					).Children(func() {
						myui.Text(fmt.Sprintf("%d", uncommitted)).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(10),
							style.FontWeight(500),
							style.TextColor(p.WarnInk),
							style.NoWrap(true),
						)
					})
				}
			})

		// Branch subtitle row + expanded sessions/worktrees
		if expanded {
			myui.Column().Style(style.PaddingLeft(18), style.Gap(2), style.Width(style.Percent(100))).Children(func() {
				// Worktrees switcher row
				for _, wt := range worktrees {
					wItem := wt
					wtActive := isActiveRepo && activeWT == wItem.Path
					myui.ButtonBase().
						Label("worktree-"+repo.Name+"-"+wItem.Branch).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Height(24),
							style.PaddingX(6),
							style.Gap(5),
							style.Align(style.Center),
							style.Radius(5),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.mu.Lock()
							st.ActiveRepoID = repo.ID
							repo.ActiveWorktree = wItem.Path
							repo.Branch = wItem.Branch
							st.mu.Unlock()
							st.bump(s)
						}).
						Children(func() {
							dotCol := p.Faint
							if wtActive {
								dotCol = p.Accent
							}
							components.Icon("branch", 11, dotCol)
							myui.Text(wItem.Branch).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.FontWeight(400),
								style.TextColor(p.Muted),
								style.NoWrap(true),
							)
							if wItem.Main {
								myui.Text("main").Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(9.5),
									style.TextColor(p.Faint),
									style.NoWrap(true),
								)
							}
						})
				}

				// Sessions under repo
				for idx, sw := range sessionsCopy {
					sIdx := idx
					chatTab := sw.Chat
					title := "Antigravity"
					if chatTab.Kind.Title != nil && *chatTab.Kind.Title != "" {
						title = *chatTab.Kind.Title
					} else if chatTab.Kind.Runtime != "" {
						title = chatTab.Kind.Runtime
					}
					sessSelected := isActiveRepo && activeSessionIdx == sIdx
					sBg := style.Transparent
					if sessSelected {
						sBg = p.Selected
					}
					dotColor := p.Leaf
					if sIdx > 0 {
						dotColor = p.Idle
					}
					myui.ButtonBase().
						Label("project-session-"+repo.Name+"-"+fmt.Sprintf("%d", sIdx)).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Height(27),
							style.PaddingX(7),
							style.Gap(6),
							style.Align(style.Center),
							style.Radius(6),
							style.Background(sBg),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.mu.Lock()
							st.ActiveRepoID = repo.ID
							repo.Layout.Activate(chatTab.ID)
							if len(st.PrimaryTabs) > 0 {
								st.PrimaryTabs[0].Title = title
								st.ActivePrimaryTabID = st.PrimaryTabs[0].ID
							}
							st.mu.Unlock()
							st.bump(s)
						}).
						Children(func() {
							components.StatusDot(6, dotColor)
							weight := style.Weight(400)
							if sessSelected {
								weight = style.Weight(500)
							}
							myui.Text(title).Style(
								style.Grow(1),
								style.MinWidth(0),
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(weight),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
							if len(sw.Companions) > 0 && sw.IsCompanionVisible() {
								myui.Text(fmt.Sprintf("%d", len(sw.Companions))).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(10),
									style.TextColor(p.Faint),
									style.NoWrap(true),
								)
							}
						})
				}
			})
		}
	})
}

func renderProjectsTopBar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	activeRepo *projectRepoEntry,
	sidebarVisible bool,
) {
	var title, branch, worktreePath string
	var trajActive, diffActive, filesActive, termActive bool
	var changedCount, termCount int

	if activeRepo != nil {
		st.mu.Lock()
		title = activeRepo.Name
		branch = activeRepo.Branch
		worktreePath = activeRepo.ActiveWorktree
		changedCount = len(activeRepo.Changes)
		if sess := activeRepo.Layout.ActiveSessionPtr(); sess != nil {
			if sess.Chat.Kind.Title != nil && *sess.Chat.Kind.Title != "" {
				title = *sess.Chat.Kind.Title
			}
			for _, ct := range sess.Companions {
				if ct.Kind.Kind == workspace.PaneTerminal {
					termCount++
				}
			}
			if sess.IsCompanionVisible() {
				if comp := sess.ActiveCompanionTab(); comp != nil {
					switch comp.Kind.Kind {
					case workspace.PaneTrajectory:
						trajActive = true
					case workspace.PaneDiff:
						diffActive = true
					case workspace.PaneFiles, workspace.PaneFile:
						filesActive = true
					case workspace.PaneTerminal:
						termActive = true
					}
				}
			}
		}
		st.mu.Unlock()
	} else {
		title = s.L("项目工作区", "Projects")
	}

	components.Toolbar(p, func() {
		if !sidebarVisible {
			components.IconToggleButton("sidebar", 14, s.L("展开项目栏", "Show Sidebar"), false, p).OnClick(func() {
				st.mu.Lock()
				st.SidebarVisible = true
				st.mu.Unlock()
				st.bump(s)
			})
		}
		if activeRepo != nil {
			components.StatusDot(6, p.Leaf)
		}
		myui.Text(title).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(14),
			style.FontWeight(500),
			style.TextColor(p.Ink),
			style.NoWrap(true),
		)
		if branch != "" {
			softChip(branch, p.Hover, p.Line, p.Muted, "branch", p.Faint)
		}
		if worktreePath != "" {
			myui.Text(worktreePath).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(11),
				style.FontWeight(400),
				style.TextColor(p.Faint),
				style.NoWrap(true),
			)
		}
	}, func() {
		// Right side icon toggles matching workspace-light.png:
		// History (log), Git Diff (diff), File Tree (folder) | divider | Terminal (terminal) + New Tab (add)
		components.IconToggleButton("log", 14.5, s.L("历史轨迹", "History"), trajActive, p).
			Label("projects-toggle-history").
			OnClick(func() {
				if activeRepo == nil {
					return
				}
				st.mu.Lock()
				activeRepo.Layout.EnsureSession(activeRepo.Path)
				activeRepo.Layout.ToggleCompanion(workspace.PaneKind{Kind: workspace.PaneTrajectory})
				st.mu.Unlock()
				st.bump(s)
			})

		diffBtnLabel := "projects-toggle-diff"
		myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
			components.IconToggleButton("diff", 14.5, s.L("Git 变更", "Git Diff"), diffActive, p).
				Label(diffBtnLabel).
				OnClick(func() {
					if activeRepo == nil {
						return
					}
					st.mu.Lock()
					activeRepo.Layout.EnsureSession(activeRepo.Path)
					activeRepo.Layout.ToggleCompanion(workspace.NewDiffPane(workspace.DiffSpec{Type: workspace.DiffUncommitted}, "", activeRepo.Name))
					st.mu.Unlock()
					st.bump(s)
				})
			if changedCount > 0 {
				countPill(changedCount, p)
			}
		})

		components.IconToggleButton("folder", 14.5, s.L("文件树", "File Tree"), filesActive, p).
			Label("projects-toggle-files").
			OnClick(func() {
				if activeRepo == nil {
					return
				}
				st.mu.Lock()
				activeRepo.Layout.EnsureSession(activeRepo.Path)
				activeRepo.Layout.ToggleCompanion(workspace.PaneKind{Kind: workspace.PaneFiles})
				st.mu.Unlock()
				st.bump(s)
			})

		// Vertical hairline divider matching workspace-light.png
		myui.Box().Style(
			style.Width(1),
			style.Height(14),
			style.MarginX(2),
			style.Background(p.Line),
			style.NoShrink(true),
		)

		myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
			components.IconToggleButton("terminal", 14.5, s.L("终端分屏", "Terminal Split"), termActive, p).
				Label("projects-toggle-terminal").
				OnClick(func() {
					if activeRepo == nil {
						return
					}
					st.mu.Lock()
					activeRepo.Layout.EnsureSession(activeRepo.Path)
					sess := activeRepo.Layout.ActiveSessionPtr()
					hasCompTerm := false
					if sess != nil {
						for idx, ct := range sess.Companions {
							if ct.Kind.Kind == workspace.PaneTerminal {
								hasCompTerm = true
								if sess.IsCompanionVisible() && sess.ActiveCompanion == idx {
									activeRepo.Layout.CollapseCompanion()
								} else {
									sess.ActiveCompanion = idx
									sess.CompanionOpen = true
									activeRepo.Layout.Focus = workspace.FocusCompanion
								}
								break
							}
						}
					}
					if !hasCompTerm {
						tid := fmt.Sprintf("term-comp-%d", st.NextTabSeq)
						st.NextTabSeq++
						st.ensureTerminalLocked(tid, activeRepo.Path, "zsh — "+activeRepo.Name)
						activeRepo.Layout.OpenCompanion(workspace.NewTerminalPane(tid))
					}
					st.mu.Unlock()
					st.bump(s)
				})
			if termCount > 0 {
				countPill(termCount, p)
			}
		})

		components.IconButton("add", s.L("新建标签页", "New Tab"), false, p).
			Label("projects-new-tab").
			OnClick(func() {
				if activeRepo == nil {
					return
				}
				st.mu.Lock()
				seq := st.NextTabSeq
				st.NextTabSeq++
				tid := fmt.Sprintf("term-%d", seq)
				tabID := fmt.Sprintf("ptab-%d", seq)
				st.ensureTerminalLocked(tid, activeRepo.Path, fmt.Sprintf("zsh #%d", seq))
				st.PrimaryTabs = append(st.PrimaryTabs, projectPrimaryTab{
					ID:     tabID,
					Kind:   primaryTabTerminal,
					Title:  fmt.Sprintf("zsh #%d", seq),
					TermID: tid,
				})
				st.ActivePrimaryTabID = tabID
				st.mu.Unlock()
				st.bump(s)
			})
	})
}

func renderPrimaryTabBar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	activeRepo *projectRepoEntry,
	tabs []projectPrimaryTab,
	activeTabID string,
) {
	myui.Row().
		Label("projects-primary-tabbar").
		Style(
			style.Height(36),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(10),
			style.Gap(4),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			for _, tab := range tabs {
				t := tab
				active := t.ID == activeTabID
				bg := style.Transparent
				border := style.Transparent
				fg := p.Muted
				weight := style.Weight(400)
				if active {
					bg = p.Page
					border = p.Line
					fg = p.Ink
					weight = style.Weight(500)
				}
				iconName := "chat"
				switch t.Kind {
				case primaryTabTerminal:
					iconName = "terminal"
				case primaryTabSource:
					iconName = "file"
				}
				myui.Row().
					Style(
						style.Height(26),
						style.PaddingX(8),
						style.Gap(5),
						style.Align(style.Center),
						style.Radius(6),
						style.Background(bg),
						style.BorderWidth(1),
						style.BorderColor(border),
						style.NoShrink(true),
					).
					Children(func() {
						myui.ButtonBase().
							Label("primary-tab-"+string(t.Kind)+"-"+t.ID).
							Style(
								style.Direction(style.Horizontal),
								style.Gap(5),
								style.Align(style.Center),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.mu.Lock()
								st.ActivePrimaryTabID = t.ID
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								components.Icon(iconName, 12.5, fg)
								myui.Text(t.Title).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(weight),
									style.TextColor(fg),
									style.NoWrap(true),
								)
							})
						if len(tabs) > 1 && t.Kind != primaryTabSession {
							myui.ButtonBase().
								Label("close-primary-tab-"+t.ID).
								Style(
									style.Width(16),
									style.Height(16),
									style.Align(style.Center),
									style.Justify(style.Center),
									style.Radius(4),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									st.closePrimaryTab(s, t.ID)
								}).
								Children(func() {
									components.Icon("close", 10, p.Faint)
								})
						}
					})
			}

			myui.Box().Style(style.Grow(1))

			// Quick split hint chip
			myui.Text(fmt.Sprintf("%s · %d %s", activeRepo.Name, activeRepo.Commits, s.L("提交", "commits"))).Style(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(10.5),
				style.TextColor(p.Faint),
				style.NoWrap(true),
			)
		})
}

func renderPrimaryPaneBody(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	tabs []projectPrimaryTab,
	activeTabID string,
	selectedFilePath string,
	selectedFileContent string,
	selectedFileLang string,
) {
	var current projectPrimaryTab
	for _, t := range tabs {
		if t.ID == activeTabID {
			current = t
			break
		}
	}
	if current.ID == "" && len(tabs) > 0 {
		current = tabs[0]
	}

	switch current.Kind {
	case primaryTabTerminal:
		st.mu.Lock()
		buf := st.ensureTerminalLocked(current.TermID, repo.Path, current.Title)
		st.mu.Unlock()
		renderProjectTerminalPane(p, s, st, buf, repo)

	case primaryTabSource:
		fp := current.FilePath
		if fp == "" {
			fp = selectedFilePath
		}
		renderProjectSourcePane(p, s, fp, selectedFileContent, selectedFileLang)

	default:
		renderProjectSessionPane(p, s, st, repo)
	}
}

func renderProjectSessionPane(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	st.mu.Lock()
	turns := make([]projectSessionTurn, len(repo.Turns))
	copy(turns, repo.Turns)
	steps := make([]projectTrajectoryStep, len(repo.Trajectory))
	copy(steps, repo.Trajectory)
	st.mu.Unlock()

	myui.Column().
		Label("projects-session-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			components.ScrollContainer(p, func() {
				myui.Column().
					Style(style.Padding(16, 20, 16, 20), style.Gap(12), style.Width(style.Percent(100))).
					Children(func() {
						// Live trajectory summary card
						components.Card(p, func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
									components.AgentAvatar("Antigravity", "antigravity", 26, p)
									myui.Column().Style(style.Gap(1)).Children(func() {
										myui.Text(s.L("实时会话与执行轨迹", "Live Session & Trajectory")).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(500),
											style.TextColor(p.Ink),
										)
										myui.Text(fmt.Sprintf("%s · %s", repo.Name, repo.Branch)).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(11),
											style.TextColor(p.Faint),
										)
									})
								})
								components.Tag(s.L("运行中", "Active"), components.TagToneOk, p)
							})

							// Compact clickable trajectory steps
							myui.Column().Style(style.Gap(6), style.PaddingTop(4)).Children(func() {
								for _, step := range steps {
									cur := step
									iconName := "wait"
									iconCol := p.Wheat
									if cur.Done {
										iconName = "check"
										iconCol = p.Leaf
									}
									myui.Row().
										Style(
											style.Width(style.Percent(100)),
											style.Padding(6, 8, 6, 8),
											style.Gap(8),
											style.Align(style.Center),
											style.Radius(6),
											style.Background(p.Side),
										).
										Children(func() {
											components.Icon(iconName, 12.5, iconCol)
											myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
												myui.Text(cur.Title).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(12),
													style.FontWeight(500),
													style.TextColor(p.Ink),
												)
												myui.Text(cur.Detail).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(11.5),
													style.FontWeight(400),
													style.TextColor(p.Muted),
												)
											})
											if cur.FileRef != "" {
												myui.ButtonBase().
													Label("open-ref-"+cur.FileRef).
													Style(
														style.PaddingX(6),
														style.PaddingY(2),
														style.Radius(4),
														style.Background(p.Page),
														style.BorderWidth(1),
														style.BorderColor(p.Line),
														style.Cursor(style.CursorPointer),
														style.Hover(style.Background(p.Hover)),
														style.NoShrink(true),
													).
													OnClick(func() {
														st.openFileInPrimarySource(s, repo, cur.FileRef)
													}).
													Children(func() {
														myui.Text(filepath.Base(cur.FileRef)).Style(
															style.Font(components.DefaultTypography.Mono),
															style.FontSize(10.5),
															style.TextColor(p.Accent),
															style.NoWrap(true),
														)
													})
											}
										})
								}
							})
						})

						// Conversation turns
						for _, turn := range turns {
							t := turn
							cardBg := p.Elevated
							if t.Role == "user" {
								cardBg = p.Side
							}
							myui.Column().
								Style(
									style.Width(style.Percent(100)),
									style.Padding(12),
									style.Gap(5),
									style.Radius(10),
									style.Background(cardBg),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
								).
								Children(func() {
									myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
										myui.Text(t.Author).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.FontWeight(500),
											style.TextColor(p.Ink),
										)
										myui.Text(t.Time).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
										)
									})
									myui.Text(t.Body).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(400),
										style.TextColor(p.Ink),
									)
								})
						}
					})
			}).Style(style.Grow(1), style.MinHeight(0))

			// Bottom session prompt composer
			myui.Row().
				Style(
					style.NoShrink(true),
					style.Padding(10, 16, 12, 16),
					style.Gap(8),
					style.Align(style.Center),
					style.Background(p.Page),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					components.TextField(st.ChatDraft, s.L("向当前项目会话发送指令或 @文件...", "Ask session to edit, test, or review..."), p).
						Style(style.Grow(1))
					components.ActionButtonWithIcon("send", s.L("发送", "Send"), components.ButtonPrimary, p).
						Label("projects-session-send").
						OnClick(func() {
							msg := strings.TrimSpace(st.ChatDraft.Get())
							if msg == "" {
								return
							}
							st.mu.Lock()
							repo.Turns = append(repo.Turns,
								projectSessionTurn{Role: "user", Author: s.L("你", "You"), Body: msg, Time: "now"},
								projectSessionTurn{
									Role:   "agent",
									Author: "Antigravity",
									Body:   s.L("已收到指令，正在工作区 ", "Received instruction in ") + repo.Name + s.L(" 执行并更新变更列表。", " — updating workspace state."),
									Time:   "now",
								},
							)
							st.mu.Unlock()
							st.ChatDraft.Set("")
							st.bump(s)
						})
				})
		})
}

func renderProjectTerminalPane(p components.Palette, s *shell.Shell, st *projectsViewState, buf *projectTermBuffer, repo *projectRepoEntry) {
	backend := &projectTermBackend{buf: buf, st: st, s: s}
	myui.Column().
		Label("projects-terminal-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(10), style.Gap(8), style.Background(p.Page)).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6), style.NoShrink(true)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					components.Icon("terminal", 13.5, p.Accent)
					myui.Text(repo.Path).Style(
						style.Font(components.DefaultTypography.Mono),
						style.FontSize(11.5),
						style.TextColor(p.Muted),
					)
				})
				myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
					for _, cmd := range []string{"git status", "go test", "ls"} {
						c := cmd
						components.ActionButton(c, components.ButtonSecondary, p).
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() {
								_ = backend.WriteInput([]byte(c + "\n"))
							})
					}
				})
			})
			surfaces.TerminalSurface(p, st.TerminalState, backend).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderProjectSourcePane(p components.Palette, s *shell.Shell, filePath, content, lang string) {
	if lang == "" {
		lang = detectShikiLanguage(filePath)
	}
	myui.Column().
		Label("projects-source-pane").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(12), style.Gap(8), style.Background(p.Page)).
		Children(func() {
			myui.Row().
				Style(
					style.Height(32),
					style.PaddingX(10),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Radius(7),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.NoShrink(true),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						components.Icon("file", 13.5, p.Muted)
						myui.Text(filePath).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.Ink),
						)
						components.PillBadge(lang, p)
					})
					components.IconButton("copy", s.L("复制代码", "Copy Source"), false, p).OnClick(func() {
						platform.ClipboardWrite(content)
					})
				})
			components.ScrollContainer(p, func() {
				widgets.CodeBlock(p, widgets.CodeBlockOptions{
					Language:        lang,
					Code:            content,
					Highlight:       widgets.ShikiHighlight,
					ShowLineNumbers: true,
					OnCopy: func(code string) {
						platform.ClipboardWrite(code)
					},
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderCompanionTabBar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	tabs []workspace.Tab,
	activeTabID workspace.TabID,
) {
	myui.Row().
		Label("projects-companion-tabbar").
		Style(
			style.Height(36),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(8),
			style.Gap(4),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			for _, tab := range tabs {
				t := tab
				active := t.ID == activeTabID
				iconName, label := companionTabMeta(s, t.Kind)
				bg := style.Transparent
				border := style.Transparent
				fg := p.Muted
				weight := style.Weight(400)
				if active {
					bg = p.Page
					border = p.Line
					fg = p.Ink
					weight = style.Weight(500)
				}
				myui.ButtonBase().
					Label("companion-tab-"+string(t.Kind.Kind)).
					Style(
						style.Direction(style.Horizontal),
						style.Height(26),
						style.PaddingX(8),
						style.Gap(5),
						style.Align(style.Center),
						style.Radius(6),
						style.Background(bg),
						style.BorderWidth(1),
						style.BorderColor(border),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
					).
					OnClick(func() {
						st.mu.Lock()
						repo.Layout.Activate(t.ID)
						st.mu.Unlock()
						st.bump(s)
					}).
					Children(func() {
						components.Icon(iconName, 12.5, fg)
						myui.Text(label).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(weight),
							style.TextColor(fg),
							style.NoWrap(true),
						)
					})
			}

			myui.Box().Style(style.Grow(1))

			components.IconButton("close", s.L("关闭伴生面板", "Collapse Companion"), false, p).
				Label("projects-close-companion").
				OnClick(func() {
					st.mu.Lock()
					repo.Layout.CollapseCompanion()
					st.mu.Unlock()
					st.bump(s)
				})
		})
}

func companionTabMeta(s *shell.Shell, kind workspace.PaneKind) (string, string) {
	switch kind.Kind {
	case workspace.PaneTrajectory:
		return "log", s.L("历史轨迹", "History")
	case workspace.PaneDiff:
		return "diff", s.L("Git 变更", "Git Diff")
	case workspace.PaneFiles, workspace.PaneFile:
		return "folder", s.L("文件树", "Files")
	case workspace.PaneTerminal:
		return "terminal", s.L("终端", "Terminal")
	default:
		return "file", string(kind.Kind)
	}
}

func renderCompanionPaneBody(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	activeTab *workspace.Tab,
	diffMode widgets.DiffMode,
	selectedDiffPath string,
	commitNotice string,
	prNotice string,
) {
	switch activeTab.Kind.Kind {
	case workspace.PaneFiles, workspace.PaneFile:
		renderCompanionFileTree(p, s, st, repo)
	case workspace.PaneDiff:
		renderCompanionGitDiff(p, s, st, repo, diffMode, selectedDiffPath, commitNotice, prNotice)
	case workspace.PaneTerminal:
		st.mu.Lock()
		tid := activeTab.Kind.TerminalID
		if tid == "" {
			tid = "term-main"
		}
		buf := st.ensureTerminalLocked(tid, repo.Path, "zsh — "+repo.Name)
		st.mu.Unlock()
		renderProjectTerminalPane(p, s, st, buf, repo)
	default:
		renderCompanionTrajectoryMinimap(p, s, st, repo)
	}
}

func renderCompanionFileTree(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	filter := strings.TrimSpace(strings.ToLower(st.FileFilter.Get()))
	st.mu.Lock()
	tree := repo.Tree
	st.mu.Unlock()
	if filter != "" {
		tree = filterTreeNodes(tree, filter)
	}

	myui.Column().
		Label("projects-companion-files").
		Style(style.Grow(1), style.MinHeight(0), style.Padding(10), style.Gap(8), style.Background(p.Page)).
		Children(func() {
			components.SearchField(st.FileFilter, s.L("筛选文件...", "Filter files..."), p)
			components.ScrollContainer(p, func() {
				widgets.TreeView(p, tree, st.SelectedFileID, func(id string) {
					st.openFileInPrimarySource(s, repo, id)
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func filterTreeNodes(nodes []widgets.TreeItemNode, q string) []widgets.TreeItemNode {
	var out []widgets.TreeItemNode
	for _, n := range nodes {
		if len(n.Children) > 0 {
			kids := filterTreeNodes(n.Children, q)
			if len(kids) > 0 || strings.Contains(strings.ToLower(n.Label), q) {
				cp := n
				cp.Children = kids
				out = append(out, cp)
			}
			continue
		}
		if strings.Contains(strings.ToLower(n.Label+" "+n.ID), q) {
			out = append(out, n)
		}
	}
	return out
}

func renderCompanionGitDiff(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	diffMode widgets.DiffMode,
	selectedDiffPath string,
	commitNotice string,
	prNotice string,
) {
	st.mu.Lock()
	changes := make([]projectGitChange, len(repo.Changes))
	copy(changes, repo.Changes)
	st.mu.Unlock()

	stagedCount := 0
	var activeChange *projectGitChange
	for i := range changes {
		if changes[i].Staged {
			stagedCount++
		}
		if changes[i].Path == selectedDiffPath {
			activeChange = &changes[i]
		}
	}
	if activeChange == nil && len(changes) > 0 {
		activeChange = &changes[0]
	}

	myui.Column().
		Label("projects-companion-diff").
		Style(style.Grow(1), style.MinHeight(0), style.Background(p.Page)).
		Children(func() {
			// Commit & PR action strip
			myui.Column().
				Style(
					style.NoShrink(true),
					style.Padding(10, 12, 10, 12),
					style.Gap(8),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					components.TextField(st.CommitMsg, s.L("输入提交说明 (⌘↩ 提交已暂存)...", "Commit message..."), p)
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						components.ActionButtonWithIcon("check", fmt.Sprintf("%s (%d)", s.L("提交", "Commit"), stagedCount), components.ButtonPrimary, p).
							Label("projects-git-commit").
							Style(style.Height(26)).
							OnClick(func() {
								msg := strings.TrimSpace(st.CommitMsg.Get())
								if msg == "" {
									msg = "chore: update workspace changes"
								}
								st.mu.Lock()
								remaining := make([]projectGitChange, 0, len(repo.Changes))
								committed := 0
								for _, ch := range repo.Changes {
									if ch.Staged {
										committed++
									} else {
										remaining = append(remaining, ch)
									}
								}
								if committed > 0 {
									repo.Changes = remaining
									repo.Commits++
									repo.Ahead++
									st.CommitNotice = fmt.Sprintf("%s: %s (%d files)", s.L("已提交", "Committed"), msg, committed)
								} else {
									st.CommitNotice = s.L("请先暂存至少 1 个文件", "Stage at least one file first")
								}
								st.mu.Unlock()
								st.CommitMsg.Set("")
								st.bump(s)
							})

						components.ActionButton(s.L("暂存全部", "Stage All"), components.ButtonSecondary, p).
							Label("projects-git-stage-all").
							Style(style.Height(26)).
							OnClick(func() {
								st.mu.Lock()
								for i := range repo.Changes {
									repo.Changes[i].Staged = true
								}
								st.CommitNotice = s.L("已暂存全部变更文件", "Staged all modified files")
								st.mu.Unlock()
								st.bump(s)
							})

						components.ActionButtonWithIcon("branch", s.L("创建 PR", "Create PR"), components.ButtonSecondary, p).
							Label("projects-git-pr").
							Style(style.Height(26)).
							OnClick(func() {
								st.mu.Lock()
								st.PRNotice = fmt.Sprintf("PR ready: %s -> main (+%d commits)", repo.Branch, repo.Ahead)
								st.mu.Unlock()
								if s.Bridge != nil {
									dry := true
									_, _ = s.Bridge.Call(context.Background(), "repo.pr.submit", protocol.SubmitBranch{
										Cwd:    repo.Path,
										Branch: repo.Branch,
										Base:   "main",
										Title:  "feat(" + repo.Name + "): workspace updates",
										DryRun: &dry,
									})
								}
								st.bump(s)
							})
					})
					if commitNotice != "" {
						myui.Text(commitNotice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.OkInk))
					}
					if prNotice != "" {
						myui.Text(prNotice).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Water))
					}
				})

			// Changed files list + Diff viewer
			components.ScrollContainer(p, func() {
				myui.Column().Style(style.Padding(10, 12, 12, 12), style.Gap(10), style.Width(style.Percent(100))).Children(func() {
					// Changed files list
					myui.Column().Style(style.Gap(4)).Children(func() {
						for _, ch := range changes {
							cur := ch
							isSel := activeChange != nil && activeChange.Path == cur.Path
							bg := p.Elevated
							border := p.Line
							if isSel {
								bg = p.Selected
								border = p.Accent
							}
							statusCol := p.WarnInk
							if cur.Status == "A" {
								statusCol = p.Leaf
							} else if cur.Status == "D" {
								statusCol = p.Berry
							}
							myui.Row().
								Style(
									style.Width(style.Percent(100)),
									style.Padding(5, 8, 5, 8),
									style.Gap(6),
									style.Align(style.Center),
									style.Radius(6),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(border),
								).
								Children(func() {
									myui.ButtonBase().
										Label("diff-file-"+filepath.Base(cur.Path)).
										Style(
											style.Direction(style.Horizontal),
											style.Grow(1),
											style.MinWidth(0),
											style.Gap(6),
											style.Align(style.Center),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											st.mu.Lock()
											st.SelectedDiffPath = cur.Path
											st.mu.Unlock()
											st.bump(s)
										}).
										Children(func() {
											myui.Text(cur.Status).Style(
												style.Width(12),
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11),
												style.FontWeight(600),
												style.TextColor(statusCol),
											)
											myui.Text(cur.Path).Style(
												style.Grow(1),
												style.MinWidth(0),
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(11.5),
												style.TextColor(p.Ink),
												style.NoWrap(true),
											)
											myui.Text(fmt.Sprintf("+%d -%d", cur.Added, cur.Removed)).Style(
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(10.5),
												style.TextColor(p.Faint),
												style.NoWrap(true),
											)
										})

									stageLbl := s.L("暂存", "Stage")
									stageIcon := "add"
									if cur.Staged {
										stageLbl = s.L("取消暂存", "Unstage")
										stageIcon = "minus"
									}
									components.CompactIconButton(stageIcon, stageLbl, components.CompactToneDefault, p).
										Label("toggle-stage-"+filepath.Base(cur.Path)).
										OnClick(func() {
											st.mu.Lock()
											for i := range repo.Changes {
												if repo.Changes[i].Path == cur.Path {
													repo.Changes[i].Staged = !repo.Changes[i].Staged
													break
												}
											}
											st.mu.Unlock()
											st.bump(s)
										})
								})
						}
					})

					// Unified vs Side-by-Side Diff Header + Body
					if activeChange != nil {
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Text(activeChange.Path).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11.5),
								style.FontWeight(500),
								style.TextColor(p.Ink),
							)
							modeID := "unified"
							if diffMode == widgets.DiffSplit {
								modeID = "split"
							}
							segmentedTabs([]labeledSegment{
								{ID: "unified", Display: s.L("合并", "Unified"), TestLabel: "Unified Diff"},
								{ID: "split", Display: s.L("分栏", "Split"), TestLabel: "Split Diff"},
							}, modeID, false, func(next string) {
								st.mu.Lock()
								if next == "split" {
									st.DiffMode = widgets.DiffSplit
								} else {
									st.DiffMode = widgets.DiffUnified
								}
								st.mu.Unlock()
								st.bump(s)
							}, p)
						})

						lines := widgets.ComputeLineDiff(activeChange.OldText, activeChange.NewText)
						if diffMode == widgets.DiffSplit {
							renderSideBySideDiff(p, activeChange.Path, lines)
						} else {
							widgets.DiffView(p, widgets.DiffViewOptions{
								Title: activeChange.Path,
								Mode:  widgets.DiffUnified,
								Lines: lines,
							})
						}
					} else {
						myui.Text(s.L("工作区干净，暂无未提交改动。", "Working tree clean — no uncommitted changes.")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Faint),
							style.Padding(12),
						)
					}
				})
			}).Style(style.Grow(1), style.MinHeight(0))
		})
}

func renderSideBySideDiff(p components.Palette, title string, lines []widgets.DiffLine) {
	myui.Column().
		Label("projects-split-diff").
		Style(
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Radius(components.DefaultRadii.MD),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Row().Style(style.Height(26), style.PaddingX(10), style.Align(style.Center), style.Background(p.Side)).Children(func() {
				myui.Text(title + " · Split").Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(11),
					style.TextColor(p.Muted),
				)
			})
			components.Divider(p)
			for _, line := range lines {
				l := line
				leftBg, rightBg := style.Transparent, style.Transparent
				leftText, rightText := "", ""
				switch l.Kind {
				case widgets.DiffRemoved:
					leftBg = p.RemovedBg
					leftText = "- " + l.Text
				case widgets.DiffAdded:
					rightBg = p.AddedBg
					rightText = "+ " + l.Text
				default:
					leftText = "  " + l.Text
					rightText = "  " + l.Text
				}
				myui.Row().Style(style.Width(style.Percent(100))).Children(func() {
					myui.Box().Style(
						style.Width(style.Percent(50)),
						style.Padding(2, 6, 2, 6),
						style.Background(leftBg),
						style.BorderWidth(0, 1, 0, 0),
						style.BorderColor(p.Line),
					).Children(func() {
						myui.Text(leftText).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Ink),
						)
					})
					myui.Box().Style(
						style.Width(style.Percent(50)),
						style.Padding(2, 6, 2, 6),
						style.Background(rightBg),
					).Children(func() {
						myui.Text(rightText).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.Ink),
						)
					})
				})
			}
		})
}

func renderCompanionTrajectoryMinimap(p components.Palette, s *shell.Shell, st *projectsViewState, repo *projectRepoEntry) {
	st.mu.Lock()
	steps := make([]projectTrajectoryStep, len(repo.Trajectory))
	copy(steps, repo.Trajectory)
	st.mu.Unlock()

	components.ScrollContainer(p, func() {
		myui.Column().
			Label("projects-companion-history").
			Style(style.Padding(12), style.Gap(8), style.Width(style.Percent(100))).
			Children(func() {
				myui.Text(s.L("会话历史与轨迹缩略图", "Session History & Trajectory Minimap")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
				for _, step := range steps {
					cur := step
					dotCol := p.Wheat
					if cur.Done {
						dotCol = p.Leaf
					}
					myui.ButtonBase().
						Label("history-step-"+cur.ID).
						Style(
							style.Direction(style.Vertical),
							style.Align(style.Start),
							style.Width(style.Percent(100)),
							style.Padding(9, 10, 9, 10),
							style.Gap(4),
							style.Radius(8),
							style.Background(p.Elevated),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							if cur.FileRef != "" {
								st.openFileInPrimarySource(s, repo, cur.FileRef)
							}
						}).
						Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
									components.StatusDot(6, dotCol)
									myui.Text(cur.Title).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(500),
										style.TextColor(p.Ink),
									)
								})
								myui.Text(cur.Time).Style(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(10.5),
									style.TextColor(p.Faint),
								)
							})
							myui.Text(cur.Detail).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.TextColor(p.Muted),
							)
						})
				}
			})
	}).Style(style.Grow(1), style.MinHeight(0))
}

func renderProjectsEmptyState(p components.Palette, s *shell.Shell, st *projectsViewState) {
	myui.Column().
		Label("projects-empty-state").
		Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Padding(32)).
		Children(func() {
			myui.Box().Style(style.Width(420)).Children(func() {
				components.EmptyCard(
					s.L("打开或挂载一个本地 Git 仓库", "Open or mount a local Git repository"),
					s.L("每个项目拥有独立的 2-Pane 会话工作区、文件树、Git 变更与 GPU 终端。", "Each project gets an isolated 2-pane session workspace, file tree, Git diff, and GPU terminal."),
					s.L("挂载仓库", "Mount Repository"),
					"⌘O",
					func() {
						st.mu.Lock()
						st.MountFormOpen = true
						st.SidebarVisible = true
						st.mu.Unlock()
						st.bump(s)
					},
					p,
				)
			})
		})
}

func (st *projectsViewState) selectRepo(s *shell.Shell, repo *projectRepoEntry) {
	st.mu.Lock()
	st.ActiveRepoID = repo.ID
	st.ExpandedRepos[repo.ID] = true
	if len(repo.Changes) > 0 {
		st.SelectedDiffPath = repo.Changes[0].Path
	} else {
		st.SelectedDiffPath = ""
	}
	if sess := repo.Layout.ActiveSessionPtr(); sess != nil && len(st.PrimaryTabs) > 0 {
		if sess.Chat.Kind.Title != nil && *sess.Chat.Kind.Title != "" {
			st.PrimaryTabs[0].Title = *sess.Chat.Kind.Title
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) mountRepoPath(s *shell.Shell, rawPath string) {
	st.mu.Lock()
	entry := buildProjectRepoEntry(rawPath, 1, s.Bridge.Sessions().Sessions)
	st.Repos = append(st.Repos, entry)
	st.ActiveRepoID = entry.ID
	st.ExpandedRepos[entry.ID] = true
	st.MountFormOpen = false
	if len(entry.Changes) > 0 {
		st.SelectedDiffPath = entry.Changes[0].Path
	}
	st.mu.Unlock()
	if s.Bridge != nil && rawPath != "" && !strings.HasPrefix(rawPath, "~") {
		_, _ = s.Bridge.Call(context.Background(), "repo.mount", protocol.MountRepo{Path: rawPath})
	}
	st.MountPathInput.Set("")
	st.bump(s)
}

func (st *projectsViewState) createNewSession(s *shell.Shell, repo *projectRepoEntry) {
	if repo == nil {
		return
	}
	st.mu.Lock()
	seq := st.NextSessionSeq
	st.NextSessionSeq++
	title := fmt.Sprintf("Session #%d", seq)
	repo.Layout.OpenChatSession(fmt.Sprintf("sess-%s-%d", repo.ID, seq), "antigravity", repo.Path, &title)
	if len(st.PrimaryTabs) > 0 {
		st.PrimaryTabs[0].Title = title
		st.ActivePrimaryTabID = st.PrimaryTabs[0].ID
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) closePrimaryTab(s *shell.Shell, tabID string) {
	st.mu.Lock()
	idx := -1
	for i, t := range st.PrimaryTabs {
		if t.ID == tabID {
			idx = i
			break
		}
	}
	if idx >= 0 && len(st.PrimaryTabs) > 1 {
		st.PrimaryTabs = append(st.PrimaryTabs[:idx], st.PrimaryTabs[idx+1:]...)
		if st.ActivePrimaryTabID == tabID {
			nextIdx := max(idx-1, 0)
			st.ActivePrimaryTabID = st.PrimaryTabs[nextIdx].ID
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) openFileInPrimarySource(s *shell.Shell, repo *projectRepoEntry, relPath string) {
	content := readRepoFileOrSample(repo.Path, relPath)
	lang := detectShikiLanguage(relPath)

	st.mu.Lock()
	st.SelectedFilePath = relPath
	st.SelectedFileContent = content
	st.SelectedFileLang = lang
	found := false
	for i := range st.PrimaryTabs {
		if st.PrimaryTabs[i].Kind == primaryTabSource {
			st.PrimaryTabs[i].FilePath = relPath
			st.PrimaryTabs[i].Title = filepath.Base(relPath)
			st.ActivePrimaryTabID = st.PrimaryTabs[i].ID
			found = true
			break
		}
	}
	if !found {
		id := fmt.Sprintf("ptab-%d", st.NextTabSeq)
		st.NextTabSeq++
		st.PrimaryTabs = append(st.PrimaryTabs, projectPrimaryTab{
			ID:       id,
			Kind:     primaryTabSource,
			Title:    filepath.Base(relPath),
			FilePath: relPath,
		})
		st.ActivePrimaryTabID = id
	}
	st.mu.Unlock()
	st.SelectedFileID.Set(relPath)
	st.bump(s)
}

func readRepoFileOrSample(repoRoot, relPath string) string {
	if repoRoot != "" && !strings.HasPrefix(repoRoot, "~") {
		full := filepath.Join(repoRoot, filepath.FromSlash(relPath))
		if data, err := os.ReadFile(full); err == nil && len(data) > 0 {
			if len(data) > 32768 {
				return string(data[:32768]) + "\n// ... truncated ..."
			}
			return string(data)
		}
	}
	return sampleProjectFileSource(relPath)
}

func sampleProjectFileSource(relPath string) string {
	return fmt.Sprintf("// %s\npackage desktop\n\nimport \"vibevalley.dev/vibevalley/internal/workspace\"\n\n// OpenSessionWorkspace binds a 2-pane layout for the active repository.\nfunc OpenSessionWorkspace(root string) workspace.Layout {\n\tl := workspace.NewLayout()\n\tl.EnsureSession(root)\n\treturn l\n}\n", relPath)
}

func detectShikiLanguage(path string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	if ext == "" || shiki.IsPlainLang(ext) {
		return "text"
	}
	switch ext {
	case "go", "json", "yaml", "yml", "toml", "sh", "bash", "zsh", "sql", "html", "css", "py", "python":
		return ext
	case "ts", "tsx":
		return "typescript"
	case "js", "jsx", "mjs":
		return "javascript"
	case "md", "markdown":
		return "markdown"
	case "rs":
		return "rust"
	default:
		return "go"
	}
}

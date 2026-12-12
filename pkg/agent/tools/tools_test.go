package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

//go:fix inline
func intPtr(v int) *int { return new(v) }

//go:fix inline
func boolPtr(v bool) *bool { return new(v) }

//go:fix inline
func uint8Ptr(v uint8) *uint8 { return new(v) }

//go:fix inline
func strPtr(v string) *string { return new(v) }

func TestCodingReadOnlyAndWebToolsets(t *testing.T) {
	dir := t.TempDir()
	ws := NewWorkspace(dir)

	coding := CodingTools(ws)
	wantCoding := []string{"read", "write", "edit", "bash", "grep", "find", "ls"}
	wantSafe := []bool{true, false, false, false, true, true, true}
	if len(coding) != len(wantCoding) {
		t.Fatalf("got %d coding tools, want %d", len(coding), len(wantCoding))
	}
	for i, tool := range coding {
		if got := tool.Spec().Name; got != wantCoding[i] {
			t.Errorf("coding[%d].Name = %q, want %q", i, got, wantCoding[i])
		}
		if got := tool.ReplaySafe(); got != wantSafe[i] {
			t.Errorf("coding[%d] (%s) ReplaySafe = %v, want %v", i, tool.Spec().Name, got, wantSafe[i])
		}
		if tool.IsMCP() {
			t.Errorf("coding[%d] should not be MCP", i)
		}
	}

	ro := ReadOnlyTools(ws)
	wantRO := []string{"read", "grep", "find", "ls"}
	if len(ro) != len(wantRO) {
		t.Fatalf("got %d read-only tools, want %d", len(ro), len(wantRO))
	}
	for i, tool := range ro {
		if got := tool.Spec().Name; got != wantRO[i] {
			t.Errorf("ro[%d].Name = %q, want %q", i, got, wantRO[i])
		}
		if !tool.ReplaySafe() {
			t.Errorf("ro[%d] (%s) should be ReplaySafe", i, tool.Spec().Name)
		}
	}

	web := WebTools(nil)
	wantWeb := []string{"web_search", "web_fetch", "deep_search"}
	if len(web) != len(wantWeb) {
		t.Fatalf("got %d web tools, want %d", len(web), len(wantWeb))
	}
	for i, tool := range web {
		if got := tool.Spec().Name; got != wantWeb[i] {
			t.Errorf("web[%d].Name = %q, want %q", i, got, wantWeb[i])
		}
		if !tool.ReplaySafe() {
			t.Errorf("web[%d] (%s) should be ReplaySafe", i, tool.Spec().Name)
		}
	}
}

func TestTypedToolAdapterSchemaAndBadArgs(t *testing.T) {
	dir := t.TempDir()
	ws := NewWorkspace(dir)
	adapter := AdaptTypedTool(NewReadFile(ws))
	spec := adapter.Spec()
	if spec.Name != "read" {
		t.Fatalf("spec.Name = %q, want read", spec.Name)
	}

	type schemaShape struct {
		Type       string                     `json:"type"`
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	var parsed schemaShape
	if err := json.Unmarshal(spec.Parameters, &parsed); err != nil {
		t.Fatalf("unmarshal schema: %v", err)
	}
	if parsed.Type != "object" {
		t.Fatalf("schema.Type = %q, want object", parsed.Type)
	}
	for _, field := range []string{"path", "offset", "limit"} {
		if _, ok := parsed.Properties[field]; !ok {
			t.Errorf("schema missing property %q", field)
		}
	}
	if len(parsed.Required) != 1 || parsed.Required[0] != "path" {
		t.Errorf("schema.Required = %v, want [path]", parsed.Required)
	}

	ctx := context.Background()
	missingPath := adapter.Execute(ctx, json.RawMessage(`{}`), BackgroundToolContext())
	if !missingPath.IsError || !strings.Contains(missingPath.Text, "invalid arguments for `read`") {
		t.Errorf("expected invalid arguments error for missing path, got %+v", missingPath)
	}

	badOffset := adapter.Execute(ctx, json.RawMessage(`{"path":"a.txt","offset":"not_a_number"}`), BackgroundToolContext())
	if !badOffset.IsError || !strings.Contains(badOffset.Text, "invalid arguments for `read`") {
		t.Errorf("expected invalid arguments error for bad offset, got %+v", badOffset)
	}
}

func TestTruncateLinesAndBytes(t *testing.T) {
	var parts []string
	for i := 1; i <= 10; i++ {
		parts = append(parts, fmt.Sprintf("line %d", i))
	}
	lines := strings.Join(parts, "\n")

	tl := TruncateLines(lines, 4)
	if !tl.Truncated || tl.ShownLines != 4 || tl.TotalLines != 10 {
		t.Fatalf("unexpected TruncateLines result: %+v", tl)
	}
	if !strings.Contains(tl.Text, "showing lines 1..4 of 10") || !strings.Contains(tl.Text, "pass offset=5 to continue") {
		t.Fatalf("missing continuation hint: %s", tl.Text)
	}
	if TruncateLines(lines, 10).Truncated {
		t.Fatalf("expected non-truncated when limit == total")
	}

	utf8Text := "第一行测试内容\n第二行测试内容\n第三行测试内容"
	tb := TruncateBytes(utf8Text, 24)
	if !tb.Truncated || tb.TotalBytes != len(utf8Text) || tb.TotalLines != 3 {
		t.Fatalf("unexpected TruncateBytes result: %+v", tb)
	}
	if !strings.Contains(tb.Text, "of 3") {
		t.Fatalf("expected total lines hint in %q", tb.Text)
	}
	if TruncateBytes(utf8Text, 1000).Truncated {
		t.Fatalf("expected non-truncated for large limit")
	}
}

func TestWorkspaceConfinement(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}

	ws := NewWorkspace(root)

	if _, err := ws.ResolveConfined("src/lib.rs"); err != nil {
		t.Errorf("expected relative inside path ok, got %v", err)
	}
	if _, err := ws.ResolveConfined("../outside.txt"); err == nil {
		t.Errorf("expected .. traversal to be rejected")
	}
	if _, err := ws.ResolveConfined("nested/../../outside.txt"); err == nil {
		t.Errorf("expected nested .. traversal to be rejected")
	}
	if _, err := ws.ResolveConfined(filepath.Join(outside, "secret.txt")); err == nil {
		t.Errorf("expected outside absolute path to be rejected")
	}
	insideAbs := filepath.Join(root, "nested", "file.rs")
	if _, err := ws.ResolveConfined(insideAbs); err != nil {
		t.Errorf("expected inside absolute path ok, got %v", err)
	}

	if runtime.GOOS != "windows" {
		escapeLink := filepath.Join(root, "escape_link")
		if err := os.Symlink(outside, escapeLink); err != nil {
			t.Fatal(err)
		}
		if _, err := ws.ResolveConfined("escape_link/secret.txt"); err == nil {
			t.Errorf("expected symlink escaping root to be rejected")
		}
		if _, err := ws.ResolveConfined("escape_link/new_file.txt"); err == nil {
			t.Errorf("expected new file through escaping symlink dir to be rejected")
		}
		dangling := filepath.Join(root, "dangling_out")
		if err := os.Symlink(filepath.Join(outside, "nonexistent.txt"), dangling); err != nil {
			t.Fatal(err)
		}
		if _, err := ws.ResolveConfined("dangling_out"); err == nil {
			t.Errorf("expected dangling symlink escaping root to be rejected")
		}

		// Verify actual file tools reject symlink escapes via *os.Root.
		ctx := context.Background()
		tctx := BackgroundToolContext()
		if _, err := NewReadFile(ws).ExecuteTyped(ctx, ReadArgs{Path: "escape_link/secret.txt"}, tctx); err == nil {
			t.Errorf("ReadFile should reject escaping symlink")
		}
		if _, err := NewWriteFile(ws).ExecuteTyped(ctx, WriteArgs{Path: "escape_link/pwn.txt", Content: "x"}, tctx); err == nil {
			t.Errorf("WriteFile should reject escaping symlink")
		}
		if _, err := NewEditFile(ws).ExecuteTyped(ctx, EditArgs{Path: "escape_link/secret.txt", OldText: "top", NewText: "bot"}, tctx); err == nil {
			t.Errorf("EditFile should reject escaping symlink")
		}
		escDir := "escape_link"
		if _, err := NewLs(ws).ExecuteTyped(ctx, LsArgs{Path: &escDir}, tctx); err == nil {
			t.Errorf("Ls should reject escaping symlink")
		}
		if _, err := NewFind(ws).ExecuteTyped(ctx, FindArgs{Pattern: "*", Path: &escDir}, tctx); err == nil {
			t.Errorf("Find should reject escaping symlink")
		}
		if _, err := NewGrep(ws).ExecuteTyped(ctx, GrepArgs{Pattern: "secret", Path: &escDir}, tctx); err == nil {
			t.Errorf("Grep should reject escaping symlink")
		}

		// Symlinked workspace root alias (like macOS /var <-> /private/var) still accepts in-workspace absolute paths.
		aliasParent := t.TempDir()
		aliasRoot := filepath.Join(aliasParent, "ws_alias")
		if err := os.Symlink(root, aliasRoot); err != nil {
			t.Fatal(err)
		}
		wsAlias := NewWorkspace(aliasRoot)
		if _, err := wsAlias.ResolveConfined(filepath.Join(root, "nested", "new.txt")); err != nil {
			t.Errorf("expected canonical in-workspace absolute path ok via symlinked root, got %v", err)
		}
	}

	unconfined := NewWorkspace(root)
	unconfined.AllowOutside = true
	if got, err := unconfined.ResolveConfined(filepath.Join(outside, "secret.txt")); err != nil || got != filepath.Join(outside, "secret.txt") {
		t.Errorf("AllowOutside should permit outside path, got %q, %v", got, err)
	}
}

func TestReadFile(t *testing.T) {
	dir := t.TempDir()
	ws := NewWorkspace(dir)
	var sb strings.Builder
	for i := 1; i <= 25; i++ {
		fmt.Fprintf(&sb, "row %d\n", i)
	}
	if err := os.WriteFile(filepath.Join(dir, "many.txt"), []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "empty.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// File exceeding 30KB cap.
	bigLine := strings.Repeat("a", 500) + "\n"
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte(strings.Repeat(bigLine, 100)), 0o644); err != nil {
		t.Fatal(err)
	}

	tool := NewReadFile(ws)
	if tool.Replay() != ReplaySafe {
		t.Fatalf("expected ReplaySafe")
	}
	ctx := context.Background()
	tctx := BackgroundToolContext()

	first, err := tool.ExecuteTyped(ctx, ReadArgs{Path: "many.txt", Offset: new(1), Limit: new(5)}, tctx)
	if err != nil {
		t.Fatalf("first read: %v", err)
	}
	if !strings.Contains(first.Text, "     1\trow 1\n") || !strings.Contains(first.Text, "     5\trow 5\n") || strings.Contains(first.Text, "row 6") {
		t.Fatalf("unexpected slice output:\n%s", first.Text)
	}
	if !strings.Contains(first.Text, "showing lines 1..5 of 25; pass offset=6 to continue") {
		t.Fatalf("missing footer hint: %s", first.Text)
	}
	if first.Details == nil || first.Details.TotalLines != 25 || first.Details.StartLine != 1 || first.Details.EndLine != 5 || !first.Details.Truncated {
		t.Fatalf("unexpected details: %+v", first.Details)
	}

	tail, err := tool.ExecuteTyped(ctx, ReadArgs{Path: "many.txt", Offset: new(21), Limit: new(10)}, tctx)
	if err != nil {
		t.Fatalf("tail read: %v", err)
	}
	if !strings.Contains(tail.Text, "    25\trow 25\n") || strings.Contains(tail.Text, "pass offset=") || tail.Details.Truncated {
		t.Fatalf("unexpected tail output: %+v", tail)
	}

	empty, err := tool.ExecuteTyped(ctx, ReadArgs{Path: "empty.txt"}, tctx)
	if err != nil || empty.Text != "(empty file, 0 lines)" {
		t.Fatalf("unexpected empty result: %+v, %v", empty, err)
	}

	big, err := tool.ExecuteTyped(ctx, ReadArgs{Path: "big.txt"}, tctx)
	if err != nil || !big.Details.Truncated || !strings.Contains(big.Text, "capped at 30000 bytes") {
		t.Fatalf("expected 30KB cap on big.txt, got %+v, %v", big, err)
	}

	if _, err := tool.ExecuteTyped(ctx, ReadArgs{Path: "many.txt", Offset: new(26)}, tctx); err == nil || !strings.Contains(err.Error(), "25 lines total") {
		t.Fatalf("expected past-EOF error, got %v", err)
	}
	if _, err := tool.ExecuteTyped(ctx, ReadArgs{Path: "many.txt", Limit: new(0)}, tctx); err == nil {
		t.Fatalf("expected limit=0 error")
	}
}

func TestWriteFile(t *testing.T) {
	dir := t.TempDir()
	ws := NewWorkspace(dir)
	tool := AdaptTypedTool(NewWriteFile(ws))
	if tool.ReplaySafe() {
		t.Fatalf("write must be ReplayUnsafe")
	}
	out := tool.Execute(context.Background(), json.RawMessage(`{"path":"nested/deep/file.txt","content":"hello\nworld\n"}`), BackgroundToolContext())
	if out.IsError {
		t.Fatalf("write failed: %s", out.Text)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "nested", "deep", "file.txt"))
	if err != nil || string(raw) != "hello\nworld\n" {
		t.Fatalf("unexpected file content: %q, %v", string(raw), err)
	}

	outside := tool.Execute(context.Background(), json.RawMessage(`{"path":"../escape.txt","content":"bad"}`), BackgroundToolContext())
	if !outside.IsError {
		t.Fatalf("expected confinement error")
	}
}

func TestEditFile(t *testing.T) {
	dir := t.TempDir()
	ws := NewWorkspace(dir)
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("foo bar foo baz"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := AdaptTypedTool(NewEditFile(ws))
	if tool.ReplaySafe() {
		t.Fatalf("edit must be ReplayUnsafe")
	}
	ctx := context.Background()
	tctx := BackgroundToolContext()

	missing := tool.Execute(ctx, json.RawMessage(`{"path":"f.txt","old_text":"nope","new_text":"x"}`), tctx)
	if !missing.IsError || !strings.Contains(missing.Text, "not found") {
		t.Fatalf("expected not found, got %+v", missing)
	}
	ambiguous := tool.Execute(ctx, json.RawMessage(`{"path":"f.txt","old_text":"foo","new_text":"qux"}`), tctx)
	if !ambiguous.IsError || !strings.Contains(ambiguous.Text, "2 times") {
		t.Fatalf("expected ambiguous match error, got %+v", ambiguous)
	}
	unique := tool.Execute(ctx, json.RawMessage(`{"path":"f.txt","old_text":"bar","new_text":"BAR"}`), tctx)
	if unique.IsError {
		t.Fatalf("unique edit failed: %s", unique.Text)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "f.txt"))
	if string(got) != "foo BAR foo baz" {
		t.Fatalf("got %q", string(got))
	}
	all := tool.Execute(ctx, json.RawMessage(`{"path":"f.txt","old_text":"foo","new_text":"qux","replace_all":true}`), tctx)
	if all.IsError || !strings.Contains(all.Text, "2 replacement(s)") {
		t.Fatalf("replace_all failed: %+v", all)
	}
	got, _ = os.ReadFile(filepath.Join(dir, "f.txt"))
	if string(got) != "qux BAR qux baz" {
		t.Fatalf("got %q", string(got))
	}
}

func TestBashStreamingTimeoutCancelAndPGIDReaping(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix bash shell tests")
	}
	dir := t.TempDir()
	ws := NewWorkspace(dir)
	ws.BashTimeout = 300 * time.Millisecond
	ws.Env = map[string]string{"VV_TEST_ENV": "valley"}

	tool := AdaptTypedTool(NewBash(ws))
	if tool.ReplaySafe() {
		t.Fatalf("bash must be ReplayUnsafe")
	}

	var mu sync.Mutex
	var updates []string
	tctx := BackgroundToolContext()
	tctx.OnUpdate = func(u ToolUpdate) {
		mu.Lock()
		updates = append(updates, u.Text)
		mu.Unlock()
	}

	ok := tool.Execute(context.Background(), json.RawMessage(`{"command":"echo hi-$VV_TEST_ENV; sleep 0.05; echo 你好err >&2"}`), tctx)
	if ok.IsError {
		t.Fatalf("bash ok failed: %s", ok.Text)
	}
	if ok.Text != "hi-valley\n你好err\n" {
		t.Fatalf("unexpected output: %q", ok.Text)
	}
	mu.Lock()
	streamed := strings.Join(updates, "")
	mu.Unlock()
	if streamed != "hi-valley\n你好err\n" {
		t.Fatalf("unexpected streamed output: %q", streamed)
	}

	fail := tool.Execute(context.Background(), json.RawMessage(`{"command":"exit 3"}`), BackgroundToolContext())
	if !fail.IsError || !strings.Contains(fail.Text, "exit status 3") {
		t.Fatalf("expected exit status 3, got %+v", fail)
	}

	slow := tool.Execute(context.Background(), json.RawMessage(`{"command":"sleep 5"}`), BackgroundToolContext())
	if !slow.IsError || !strings.Contains(slow.Text, "timed out") {
		t.Fatalf("expected timeout error, got %+v", slow)
	}

	// Mid-run cancellation < 500ms.
	cancelWS := NewWorkspace(dir)
	cancelWS.BashTimeout = 30 * time.Second
	cancelTool := AdaptTypedTool(NewBash(cancelWS))
	handle := ai.NewCancelHandle()
	ready := make(chan struct{}, 1)
	cancelCtx := ToolContextWithCancel(handle.Token())
	cancelCtx.OnUpdate = func(u ToolUpdate) {
		if strings.Contains(u.Text, "ready") {
			select {
			case ready <- struct{}{}:
			default:
			}
		}
	}

	resCh := make(chan ToolOutput, 1)
	tg := kitcore.NewTaskGroup(context.Background())
	tg.Go("test-bash-cancel", func(_ context.Context) {
		resCh <- cancelTool.Execute(context.Background(), json.RawMessage(`{"command":"echo ready; sleep 30"}`), cancelCtx)
	})
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("bash command did not print ready")
	}
	started := time.Now()
	handle.Cancel()
	out := <-resCh
	elapsed := time.Since(started)
	tg.Shutdown(time.Second)

	if !out.IsError || out.Text != "aborted by the user" {
		t.Fatalf("expected aborted error, got %+v", out)
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("cancel took %v (want < 500ms)", elapsed)
	}

	// Timeout reaps SIGTERM-ignoring grandchild in process group.
	pidFile := filepath.Join(dir, "grandchild.pid")
	reapWS := NewWorkspace(dir)
	reapWS.BashTimeout = 200 * time.Millisecond
	bashTyped := NewBash(reapWS)
	cmd := fmt.Sprintf("trap '' TERM; (trap '' TERM; sleep 30) & echo $! > %s; wait", pidFile)
	reapOut, err := bashTyped.ExecuteTyped(context.Background(), BashArgs{Command: cmd}, BackgroundToolContext())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reapOut.IsError || reapOut.Details == nil || !reapOut.Details.TimedOut {
		t.Fatalf("expected timed out details, got %+v", reapOut)
	}
	pidRaw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read grandchild pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(pidRaw)))
	if err != nil {
		t.Fatalf("parse pid: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err == syscall.ESRCH {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("grandchild pid %d survived PGID reap", pid)
}

func TestLsSortedEntries(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"zeta", "alpha", "empty_dir"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "A.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	hasSymlink := false
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(root, "b.txt"), filepath.Join(root, "link")); err == nil {
			hasSymlink = true
		}
	}

	tool := AdaptTypedTool(NewLs(NewWorkspace(root)))
	if !tool.ReplaySafe() {
		t.Fatalf("ls must be ReplaySafe")
	}

	out := tool.Execute(context.Background(), json.RawMessage(`{}`), BackgroundToolContext())
	if out.IsError {
		t.Fatalf("ls failed: %s", out.Text)
	}
	gotLines := SplitLines(out.Text)
	want := []string{
		"alpha/ (dir)",
		"empty_dir/ (dir)",
		"zeta/ (dir)",
		"A.txt (2 bytes)",
		"b.txt (5 bytes)",
	}
	if hasSymlink {
		want = append(want, "link@ (symlink)")
	}
	if strings.Join(gotLines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("ls output mismatch:\ngot:\n%s\nwant:\n%s", strings.Join(gotLines, "\n"), strings.Join(want, "\n"))
	}

	capped := tool.Execute(context.Background(), json.RawMessage(`{"max_entries":2}`), BackgroundToolContext())
	if !strings.Contains(capped.Text, fmt.Sprintf("showing 2 of %d entries", len(want))) {
		t.Fatalf("expected capped footer, got %s", capped.Text)
	}

	empty := tool.Execute(context.Background(), json.RawMessage(`{"path":"empty_dir"}`), BackgroundToolContext())
	if empty.IsError || empty.Text != "(empty directory)" {
		t.Fatalf("unexpected empty dir output: %+v", empty)
	}
}

func TestFindGitignoreGlobAndCancel(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"src/nested", "target", ".git"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		".gitignore":        "target/\n*.log\n",
		".git/HEAD":         "ref: refs/heads/main\n",
		".git/hidden.rs":    "fn hidden() {}\n",
		"src/lib.rs":        "",
		"src/nested/mod.rs": "",
		"README.md":         "",
		"target/out.rs":     "",
		"debug.log":         "",
	}
	for rel, body := range files {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	tool := AdaptTypedTool(NewFind(NewWorkspace(root)))
	if !tool.ReplaySafe() {
		t.Fatalf("find must be ReplaySafe")
	}

	out := tool.Execute(context.Background(), json.RawMessage(`{"pattern":"*.rs"}`), BackgroundToolContext())
	if out.IsError {
		t.Fatalf("find failed: %s", out.Text)
	}
	if !strings.Contains(out.Text, "src/lib.rs") || !strings.Contains(out.Text, "src/nested/mod.rs") {
		t.Fatalf("missing expected matches: %s", out.Text)
	}
	if strings.Contains(out.Text, "README.md") || strings.Contains(out.Text, "target/out.rs") || strings.Contains(out.Text, ".git") {
		t.Fatalf("unexpected ignored/unmatched files in: %s", out.Text)
	}

	deepGlob := tool.Execute(context.Background(), json.RawMessage(`{"pattern":"src/**/*.rs"}`), BackgroundToolContext())
	if deepGlob.IsError || !strings.Contains(deepGlob.Text, "src/lib.rs") || !strings.Contains(deepGlob.Text, "src/nested/mod.rs") {
		t.Fatalf("expected ** glob to match nested files, got: %+v", deepGlob)
	}

	capped := tool.Execute(context.Background(), json.RawMessage(`{"pattern":"*.rs","max_results":1}`), BackgroundToolContext())
	if !strings.Contains(capped.Text, "truncated at 1 files") {
		t.Fatalf("expected truncation note, got: %s", capped.Text)
	}

	handle := ai.NewCancelHandle()
	handle.Cancel()
	cancelled := tool.Execute(context.Background(), json.RawMessage(`{"pattern":"*.rs"}`), ToolContextWithCancel(handle.Token()))
	if !cancelled.IsError || !strings.Contains(cancelled.Text, "aborted by the user") {
		t.Fatalf("expected cancellation error, got %+v", cancelled)
	}
}

func TestGrepGitignoreGlobBinaryClipAndCancel(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"src", "ignored"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	longLine := "needle " + strings.Repeat("x", 600) + "\n"
	writeFiles := map[string][]byte{
		".gitignore":        []byte("ignored/\n*.log\n"),
		"src/main.rs":       []byte("fn main() {\n    println!(\"Needle\");\n}\n"),
		"src/lib.rs":        []byte("pub fn needle_two() {}\n"),
		"src/long.txt":      []byte(longLine),
		"README.md":         []byte("needle in readme\n"),
		"ignored/secret.rs": []byte("needle in ignored\n"),
		"app.log":           []byte("needle in log\n"),
		"bin.dat":           []byte("\x00\x00needle\x00\x00"),
	}
	for rel, body := range writeFiles {
		if err := os.WriteFile(filepath.Join(root, rel), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	tool := AdaptTypedTool(NewGrep(NewWorkspace(root)))
	if !tool.ReplaySafe() {
		t.Fatalf("grep must be ReplaySafe")
	}

	rsOnly := tool.Execute(context.Background(), json.RawMessage(`{"pattern":"needle","glob":"*.rs","case_insensitive":true}`), BackgroundToolContext())
	if rsOnly.IsError {
		t.Fatalf("grep failed: %s", rsOnly.Text)
	}
	if !strings.Contains(rsOnly.Text, "src/main.rs:2:") || !strings.Contains(rsOnly.Text, "src/lib.rs:1:") {
		t.Fatalf("missing expected rs matches: %s", rsOnly.Text)
	}
	for _, forbidden := range []string{"README.md", "ignored", "app.log", "bin.dat"} {
		if strings.Contains(rsOnly.Text, forbidden) {
			t.Errorf("grep should have excluded %s: %s", forbidden, rsOnly.Text)
		}
	}

	clipped := tool.Execute(context.Background(), json.RawMessage(`{"pattern":"needle","path":"src/long.txt"}`), BackgroundToolContext())
	if clipped.IsError || !strings.HasSuffix(clipped.Text, "…") {
		t.Fatalf("expected 500-char line clip with ellipsis, got %q", clipped.Text)
	}

	limited := tool.Execute(context.Background(), json.RawMessage(`{"pattern":"needle","case_insensitive":true,"max_results":1}`), BackgroundToolContext())
	if limited.IsError || !strings.Contains(limited.Text, "truncated at 1 matches") {
		t.Fatalf("expected truncated at 1 matches, got %+v", limited)
	}

	none := tool.Execute(context.Background(), json.RawMessage(`{"pattern":"definitely_missing_token"}`), BackgroundToolContext())
	if none.IsError || none.Text != "no matches found" {
		t.Fatalf("expected no matches found, got %+v", none)
	}

	handle := ai.NewCancelHandle()
	handle.Cancel()
	cancelled := tool.Execute(context.Background(), json.RawMessage(`{"pattern":"needle"}`), ToolContextWithCancel(handle.Token()))
	if !cancelled.IsError || !strings.Contains(cancelled.Text, "aborted by the user") {
		t.Fatalf("expected cancel error, got %+v", cancelled)
	}
}

func TestSSRFGuard(t *testing.T) {
	forbiddenIPs := []string{
		"127.0.0.1",
		"::1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"0.0.0.0",
		"fc00::1",
		"fe80::1",
	}
	for _, raw := range forbiddenIPs {
		ip := netip.MustParseAddr(raw)
		if !kitnet.IsForbiddenIP(ip) {
			t.Errorf("IsForbiddenIP(%s) = false, want true", raw)
		}
	}
	if kitnet.IsForbiddenIP(netip.MustParseAddr("1.1.1.1")) {
		t.Errorf("IsForbiddenIP(1.1.1.1) = true, want false")
	}

	blockedURLs := []string{
		"http://example.com/",
		"file:///etc/passwd",
		"https://127.0.0.1/",
		"https://[::1]/",
		"https://localhost/",
		"https://10.0.0.1/secret",
		"https://172.16.0.1/internal",
		"https://192.168.1.1/router",
		"https://169.254.169.254/latest/meta-data/",
		"https://metadata.google.internal/computeMetadata/v1/",
		"https://service.local/api",
		"https://example.com:8443/alt",
		"https://user:pass@example.com/",
	}

	fetcher := NewWebFetchTool()
	for _, rawURL := range blockedURLs {
		parsed, err := url.Parse(rawURL)
		if err == nil && kitnet.IsPublicHTTPS(parsed) {
			t.Errorf("IsPublicHTTPS(%q) = true, want false", rawURL)
		}
		_, fetchErr := fetcher.FetchDocument(context.Background(), rawURL)
		if fetchErr == nil {
			t.Errorf("FetchDocument(%q) succeeded, want SSRF rejection", rawURL)
		}
	}

	okParsed, _ := url.Parse("https://example.com/docs")
	if !kitnet.IsPublicHTTPS(okParsed) {
		t.Errorf("IsPublicHTTPS(https://example.com/docs) = false, want true")
	}

	// Verify default client CheckRedirect blocks SSRF redirects and >3 hops.
	ssrfClient := newSSRFGuardedHTTPClient()
	badRedirectReq, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/admin", nil)
	if err := ssrfClient.CheckRedirect(badRedirectReq, []*http.Request{badRedirectReq}); err == nil {
		t.Errorf("expected CheckRedirect to reject loopback redirect target")
	}
	okRedirectReq, _ := http.NewRequest(http.MethodGet, "https://example.com/next", nil)
	if err := ssrfClient.CheckRedirect(okRedirectReq, []*http.Request{okRedirectReq, okRedirectReq, okRedirectReq, okRedirectReq}); err == nil {
		t.Errorf("expected CheckRedirect to reject >3 redirects")
	}
}

func TestHTMLToMarkdown(t *testing.T) {
	html := `<!doctype html>
<html>
<head><title>Rust &amp; Go Guide</title><style>body{color:red}</style></head>
<body>
<nav>Skip Nav</nav>
<!-- secret comment -->
<main>
<h1>Overview</h1>
<p>Visit <a href="/docs/start">Getting Started</a> or <a href="#top">Top</a>.</p>
<blockquote><p>Important quote</p></blockquote>
<ul><li>Item &amp; one</li><li>Item &#65;</li></ul>
<pre><code>fmt.Println("hi")</code></pre>
<script>alert('xss')</script>
</main>
<footer>Skip Footer</footer>
</body>
</html>`

	doc := ExtractReadableMarkdown(html, "https://example.com/guide/index.html", 16000)
	if doc.Title != "Rust & Go Guide" {
		t.Fatalf("title = %q, want %q", doc.Title, "Rust & Go Guide")
	}
	for _, want := range []string{
		"# Overview",
		"[Getting Started](https://example.com/docs/start)",
		"> Important quote",
		"- Item & one",
		"- Item A",
		"```",
		`fmt.Println("hi")`,
	} {
		if !strings.Contains(doc.Markdown, want) {
			t.Errorf("markdown missing %q:\n%s", want, doc.Markdown)
		}
	}
	for _, drop := range []string{"Skip Nav", "Skip Footer", "alert('xss')", "secret comment", "color:red"} {
		if strings.Contains(doc.Markdown, drop) {
			t.Errorf("markdown should have stripped %q:\n%s", drop, doc.Markdown)
		}
	}

	short := ExtractReadableMarkdown(strings.Repeat("<p>word </p>", 200), "https://example.com/", 500)
	if !short.Truncated || len([]rune(short.Markdown)) > 500 {
		t.Fatalf("expected truncation at 500 runes, got truncated=%v len=%d", short.Truncated, len([]rune(short.Markdown)))
	}
}

func TestWebFetchWithHTTPClientAndCache(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			hits.Add(1)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><head><title>Demo</title></head><body><h1>Hello</h1><p>World</p></body></html>`))
		case "/plain":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("plain body text"))
		case "/huge":
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte(strings.Repeat("x", maxFetchBytes+10)))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	fetcher := WithHTTPClient(srv.Client())
	ctx := context.Background()

	first, err := fetcher.ExecuteTyped(ctx, WebFetchArgs{URL: srv.URL + "/page"}, BackgroundToolContext())
	if err != nil {
		t.Fatalf("first fetch failed: %v", err)
	}
	if first.Details.Cached || first.Details.Title != "Demo" || !strings.Contains(first.Text, "# Demo") || !strings.Contains(first.Text, "Hello") {
		t.Fatalf("unexpected first fetch: %+v", first)
	}

	second, err := fetcher.ExecuteTyped(ctx, WebFetchArgs{URL: srv.URL + "/page"}, BackgroundToolContext())
	if err != nil {
		t.Fatalf("second fetch failed: %v", err)
	}
	if !second.Details.Cached || hits.Load() != 1 {
		t.Fatalf("expected cache hit (cached=%v hits=%d)", second.Details.Cached, hits.Load())
	}

	plain, err := fetcher.ExecuteTyped(ctx, WebFetchArgs{URL: srv.URL + "/plain"}, BackgroundToolContext())
	if err != nil || !strings.Contains(plain.Text, "plain body text") {
		t.Fatalf("unexpected plain fetch: %+v, %v", plain, err)
	}

	if _, err := fetcher.ExecuteTyped(ctx, WebFetchArgs{URL: srv.URL + "/huge"}, BackgroundToolContext()); err == nil {
		t.Fatalf("expected 2MB body cap rejection")
	}

	if _, err := fetcher.ExecuteTyped(ctx, WebFetchArgs{URL: "http://169.254.169.254/latest"}, BackgroundToolContext()); err == nil {
		t.Fatalf("expected private/metadata IP rejection even with custom client")
	}
}

func TestWebSearchProvidersAndDuckDuckGo(t *testing.T) {
	var searxHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/search" && r.Method == http.MethodPost && r.Header.Get("x-api-key") != "":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"results":[{"title":"Exa Doc","url":"https://exa.example/1","text":"Exa snippet","score":0.9}]}`))
		case r.URL.Path == "/search" && r.Method == http.MethodPost:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"results":[{"title":"Tavily Doc","url":"https://tavily.example/1","content":"Tavily snippet","score":0.95}]}`))
		case r.URL.Path == "/res/v1/web/search":
			if r.Header.Get("X-Subscription-Token") != "brave-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"web":{"results":[{"title":"Brave Doc","url":"https://brave.example/1","description":"Brave desc"}]}}`))
		case r.URL.Path == "/v1/web-search":
			if r.Header.Get("Authorization") != "Bearer bocha-key" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":{"webPages":{"value":[{"name":"Bocha Doc","url":"https://bocha.example/1","summary":"Bocha summary"}]}}}`))
		case r.URL.Path == "/search" && r.Method == http.MethodGet:
			searxHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"results":[{"title":"SearXNG Doc","url":"https://searx.example/1","content":"SearXNG snippet"}]}`))
		case r.URL.Path == "/html/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`
				<div class="result">
					<a class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2Fdoc%2F">Go &amp; <b>Docs</b></a>
					<a class="result__snippet">Official <b>Go</b> documentation.</a>
				</div>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cases := []struct {
		name      string
		settings  SearchSettings
		wantTitle string
		wantURL   string
	}{
		{"tavily", SearchSettings{Engine: SearchTavily, APIKey: "t-key", BaseURL: srv.URL}, "Tavily Doc", "https://tavily.example/1"},
		{"exa", SearchSettings{Engine: SearchExa, APIKey: "e-key", BaseURL: srv.URL}, "Exa Doc", "https://exa.example/1"},
		{"brave", SearchSettings{Engine: SearchBrave, APIKey: "brave-key", BaseURL: srv.URL}, "Brave Doc", "https://brave.example/1"},
		{"bocha", SearchSettings{Engine: SearchBocha, APIKey: "bocha-key", BaseURL: srv.URL}, "Bocha Doc", "https://bocha.example/1"},
		{"searxng", SearchSettings{Engine: SearchSearxng, BaseURL: srv.URL}, "SearXNG Doc", "https://searx.example/1"},
		{"ddg", SearchSettings{Engine: SearchAuto, BaseURL: srv.URL}, "Go & Docs", "https://go.dev/doc/"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings := tc.settings
			tool := NewWebSearchTool(func() SearchSettings { return settings }).WithHTTPClient(srv.Client())
			out, err := tool.ExecuteTyped(context.Background(), WebSearchArgs{Query: "golang", MaxResults: new(5)}, BackgroundToolContext())
			if err != nil {
				t.Fatalf("search %s failed: %v", tc.name, err)
			}
			if out.Details.ResultCount != 1 || out.Details.Results[0].Title != tc.wantTitle || out.Details.Results[0].URL != tc.wantURL {
				t.Fatalf("unexpected %s results: %+v", tc.name, out.Details)
			}
			if tc.name == "searxng" {
				// Second identical query must hit TTL cache.
				out2, err2 := tool.ExecuteTyped(context.Background(), WebSearchArgs{Query: "golang", MaxResults: new(5)}, BackgroundToolContext())
				if err2 != nil || !out2.Details.Cached || searxHits.Load() != 1 {
					t.Fatalf("expected cache hit for searxng: cached=%v hits=%d err=%v", out2.Details.Cached, searxHits.Load(), err2)
				}
			}
		})
	}

	// Missing API key must fail cleanly.
	noKey := NewWebSearchTool(func() SearchSettings { return SearchSettings{Engine: SearchTavily} })
	if _, err := noKey.ExecuteTyped(context.Background(), WebSearchArgs{Query: "test"}, BackgroundToolContext()); err == nil {
		t.Fatalf("expected error when Tavily API key is missing")
	}

	// Environment variable resolution.
	t.Setenv("VIBEVALLEY_SEARCH_ENGINE", "brave")
	t.Setenv("VIBEVALLEY_SEARCH_API_KEY", "")
	t.Setenv("BRAVE_API_KEY", "env-brave-key")
	t.Setenv("VIBEVALLEY_SEARCH_BASE_URL", "https://custom.brave.example")
	envCfg := SearchSettingsFromEnv()
	if envCfg.Engine != SearchBrave || envCfg.APIKey != "env-brave-key" || envCfg.BaseURL != "https://custom.brave.example" {
		t.Fatalf("unexpected SearchSettingsFromEnv: %+v", envCfg)
	}
}

func TestDeepSearchMultiHop(t *testing.T) {
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			q := r.URL.Query().Get("q")
			w.Header().Set("Content-Type", "application/json")
			var resp string
			if strings.Contains(q, "overview") {
				resp = fmt.Sprintf(`{"results":[{"title":"Go Concurrency Overview","url":"%s/page1","content":"Overview snippet"}]}`, srvURL)
			} else if strings.Contains(q, "best practices") || strings.Contains(q, "details") {
				resp = fmt.Sprintf(`{"results":[{"title":"Go TaskGroup Practices","url":"%s/page2","content":"TaskGroup snippet"}]}`, srvURL)
			} else {
				resp = fmt.Sprintf(`{"results":[{"title":"Go Channels Reference","url":"%s/page3","content":"Channels snippet"}]}`, srvURL)
			}
			_, _ = w.Write([]byte(resp))
		case "/page1":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><title>Concurrency Overview</title></head><body><p>Structured concurrency keeps goroutines bounded.</p></body></html>`))
		case "/page2":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><title>TaskGroup Guide</title></head><body><p>Always drain workers on shutdown.</p></body></html>`))
		case "/page3":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><title>Channels Guide</title></head><body><p>Use contexts to cancel blocked channel ops.</p></body></html>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	search := NewWebSearchTool(func() SearchSettings {
		return SearchSettings{Engine: SearchSearxng, BaseURL: srv.URL}
	}).WithHTTPClient(srv.Client())
	fetch := WithHTTPClient(srv.Client())
	deep := NewDeepSearchTool(search, fetch)

	var mu sync.Mutex
	var progress []string
	tctx := BackgroundToolContext()
	tctx.OnUpdate = func(u ToolUpdate) {
		mu.Lock()
		progress = append(progress, u.Text)
		mu.Unlock()
	}

	out, err := deep.ExecuteTyped(context.Background(), DeepSearchArgs{
		Query:      "Go structured concurrency",
		MaxHops:    new(uint8(2)),
		MaxSources: new(4),
	}, tctx)
	if err != nil {
		t.Fatalf("deep_search failed: %v", err)
	}
	if out.Details == nil || out.Details.HopsCompleted != 2 {
		t.Fatalf("expected 2 hops completed, got %+v", out.Details)
	}
	if len(out.Details.Sources) < 2 {
		t.Fatalf("expected >= 2 deduplicated sources, got %+v", out.Details.Sources)
	}
	for _, src := range out.Details.Sources {
		if !src.Fetched {
			t.Errorf("expected source %s to be fetched", src.URL)
		}
	}
	for _, section := range []string{"## Research Brief: Go structured concurrency", "### Key Findings", "### Sources", "### Related Searches"} {
		if !strings.Contains(out.Text, section) {
			t.Errorf("brief missing %q:\n%s", section, out.Text)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(progress) != 2 {
		t.Fatalf("expected 2 progress updates, got %d: %v", len(progress), progress)
	}
	var ev deepSearchUpdate
	if err := json.Unmarshal([]byte(progress[0]), &ev); err != nil || ev.Kind != "deep_search" || ev.Hop != 1 {
		t.Fatalf("invalid progress JSON %q: %v", progress[0], err)
	}
}

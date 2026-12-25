package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"vibevalley.dev/vibevalley/pkg/agent/tools"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func TestSkillsScanIndexAndLoadSkill(t *testing.T) {
	fm := frontMatter("---\nname: deploy\ndescription: >\n  Ships the app\n  to prod\nquoted: \"x y\"\n---\nbody")
	if fm["name"] != "deploy" || fm["description"] != "Ships the app to prod" || fm["quoted"] != "x y" {
		t.Fatalf("unexpected FrontMatter: %+v", fm)
	}
	if body := skillBody("---\nname: a\n---\n\nThe body.\n"); body != "The body." {
		t.Fatalf("SkillBody = %q, want %q", body, "The body.")
	}

	dirA := t.TempDir()
	dirB := t.TempDir()
	fixtures := []struct {
		dir, folder, text string
	}{
		{dirA, "deploy", "---\nname: deploy\ndescription: from a\n---\nA"},
		{dirB, "deploy2", "---\nname: deploy\ndescription: from b\n---\nB"},
		{dirB, "Lint", "---\ndescription: checks\n---\nL"},
	}
	for _, f := range fixtures {
		sub := filepath.Join(f.dir, f.folder)
		if err := os.MkdirAll(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(sub, "SKILL.md"), []byte(f.text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	skills := scanSkills([]string{dirA, dirB, "/no/such/skill/dir"})
	if len(skills) != 2 || skills[0].Name != "deploy" || skills[1].Name != "Lint" {
		t.Fatalf("unexpected scanned skills: %+v", skills)
	}
	if skills[0].Description != "from a" {
		t.Fatalf("expected first dir to win, got %q", skills[0].Description)
	}
	if idx := skillIndex(skills, 160); idx != "- deploy：from a\n- Lint：checks" {
		t.Fatalf("unexpected SkillIndex: %q", idx)
	}
	loaded, err := readSkill(skills, "deploy")
	if err != nil || !strings.HasSuffix(loaded, "\n\nA") {
		t.Fatalf("ReadSkill(deploy) = %q, %v", loaded, err)
	}
	if _, err := readSkill(skills, "nope"); err == nil || !strings.Contains(err.Error(), "有：deploy、Lint") {
		t.Fatalf("expected localized not-found list, got %v", err)
	}

	// InlineSkill test.
	inline := inlineSkill("mem", "Memory Skill", "embedded", "builtin://mem", "---\nname: Memory Skill\n---\nInline Body")
	inlineLoaded, err := readSkill([]skillInfo{inline}, "mem")
	if err != nil || !strings.HasSuffix(inlineLoaded, "\n\nInline Body") {
		t.Fatalf("ReadSkill(inline) = %q, %v", inlineLoaded, err)
	}

	// DefaultSkillDirs test.
	dirs := defaultSkillDirs("/tmp/proj")
	if len(dirs) != 3 || !strings.HasSuffix(filepath.ToSlash(dirs[2]), "/tmp/proj/.agents/skills") {
		t.Fatalf("unexpected DefaultSkillDirs: %v", dirs)
	}

	loader := newLoadSkill(func() []skillInfo {
		return scanSkills([]string{dirA, dirB})
	})
	if loader.Replay() != tools.ReplaySafe || !loader.ReplaySafe() {
		t.Fatalf("load_skill must be ReplaySafe")
	}
	if loader.Spec().Name != "load_skill" {
		t.Fatalf("spec name = %q", loader.Spec().Name)
	}

	// Test both direct Tool interface and TypedToolAdapter.
	for _, tool := range []tools.Tool{loader, tools.AdaptTypedTool(loader)} {
		ok := tool.Execute(context.Background(), json.RawMessage(`{"name":"deploy"}`), tools.BackgroundToolContext())
		if ok.IsError || !strings.HasSuffix(ok.Text, "\n\nA") {
			t.Fatalf("load_skill ok failed: %+v", ok)
		}
		bad := tool.Execute(context.Background(), json.RawMessage(`{}`), tools.BackgroundToolContext())
		if !bad.IsError || !strings.Contains(bad.Text, "invalid arguments for `load_skill`") {
			t.Fatalf("expected invalid arguments error, got %+v", bad)
		}
	}
}

func TestDiscoverContextFilesAndAssembleSystemPrompt(t *testing.T) {
	outer := t.TempDir()
	if err := os.WriteFile(filepath.Join(outer, "AGENTS.md"), []byte("outside repo"), 0o644); err != nil {
		t.Fatal(err)
	}

	repo := filepath.Join(outer, "repo")
	nested := filepath.Join(repo, "crates", "app", "src")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("repo agents"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "CLAUDE.md"), []byte("@AGENTS.md"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "crates", "app", "CLAUDE.md"), []byte("app claude"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "AGENTS.md"), []byte("   \n  "), 0o644); err != nil {
		t.Fatal(err)
	}

	found := discoverContextFiles(nested)
	if len(found) != 2 {
		t.Fatalf("expected 2 context files, got %+v", found)
	}
	if found[0].Path != filepath.Join(repo, "AGENTS.md") || found[0].Content != "repo agents" {
		t.Errorf("unexpected found[0]: %+v", found[0])
	}
	if found[1].Path != filepath.Join(repo, "crates", "app", "CLAUDE.md") || found[1].Content != "app claude" {
		t.Errorf("unexpected found[1]: %+v", found[1])
	}

	prompt := assembleSystemPrompt("  You are helpful.  ", []PromptSection{
		{Key: "Context", Content: "Follow AGENTS.md."},
		{Key: "empty", Content: "   \n "},
		{Key: "skills", Content: "## 技能\n- lint：checks"},
	})
	want := "You are helpful.\n\n## Context\nFollow AGENTS.md.\n\n## 技能\n- lint：checks"
	if prompt != want {
		t.Fatalf("AssembleSystemPrompt =\n%q\nwant:\n%q", prompt, want)
	}
	if got := assembleSystemPrompt("", []PromptSection{{Key: "", Content: "Only body"}}); got != "Only body" {
		t.Fatalf("got %q, want Only body", got)
	}
}

func TestMcpToolNameContentTextAndConfig(t *testing.T) {
	if got := intToolName("my.server", "do thing"); got != "my_server__do_thing" {
		t.Fatalf("ToolName = %q", got)
	}
	if got := len(intToolName(strings.Repeat("x", 70), "t")); got != 64 {
		t.Fatalf("ToolName length = %d, want 64", got)
	}

	text := contentText([]json.RawMessage{
		json.RawMessage(`{"type":"text","text":"a"}`),
		json.RawMessage(`{"type":"image","data":""}`),
		json.RawMessage(`{"type":"resource","resource":{"uri":"file:///x"}}`),
		json.RawMessage(`{"type":"resource","resource":{"text":"inline"}}`),
	})
	if text != "a\n[image]\n[file:///x]\ninline" {
		t.Fatalf("ContentText = %q", text)
	}

	if _, err := readMcpConfig("/no/such/mcp.json"); err == nil {
		t.Fatalf("expected error for missing mcp.json")
	}

	tmp := t.TempDir()
	badPath := filepath.Join(tmp, "bad.json")
	if err := os.WriteFile(badPath, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readMcpConfig(badPath); err == nil {
		t.Fatalf("expected error for invalid JSON")
	}

	goodPath := filepath.Join(tmp, "mcp.json")
	if err := os.WriteFile(goodPath, []byte(`{"mcpServers":{"s1":{"url":"http://127.0.0.1:9999/mcp","headers":{"Authorization":"Bearer k"}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := readMcpConfig(goodPath)
	if err != nil || !cfg.Servers["s1"].IsHTTP() || cfg.Servers["s1"].Headers["Authorization"] != "Bearer k" {
		t.Fatalf("ReadMcpConfig valid failed: %+v, %v", cfg, err)
	}
}

func TestMcpStreamableHTTPServer(t *testing.T) {
	var mu sync.Mutex
	var serverErrors []string
	recordErr := func(msg string) {
		mu.Lock()
		serverErrors = append(serverErrors, msg)
		mu.Unlock()
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-key" {
			recordErr("missing or wrong Authorization header")
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			recordErr("read body failed: " + err.Error())
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var req struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			recordErr("unmarshal req failed: " + err.Error())
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if req.Method != "initialize" && r.Header.Get("Mcp-Session-Id") != "s1" {
			recordErr(fmt.Sprintf("expected Mcp-Session-Id: s1 for %s", req.Method))
		}

		switch req.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Mcp-Session-Id", "s1")
			resp := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"http","version":"1.0"}}}`, *req.ID)
			_, _ = w.Write([]byte(resp))
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			var p struct {
				Cursor string `json:"cursor"`
			}
			_ = json.Unmarshal(req.Params, &p)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Mcp-Session-Id", "s1")
			if p.Cursor == "" {
				resp := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"ping","description":"Pings over SSE","annotations":{"readOnlyHint":true},"inputSchema":{"type":"object"}}],"nextCursor":"page2"}}`, *req.ID)
				_, _ = w.Write([]byte(resp))
			} else {
				resp := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"second","description":"Second page tool","inputSchema":{"type":"object"}}]}}`, *req.ID)
				_, _ = w.Write([]byte(resp))
			}
		case "tools/call":
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Mcp-Session-Id", "s1")
			data := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"pong"}]}}`, *req.ID)
			_, _ = fmt.Fprintf(w, "event: message\ndata: %s\n\n", data)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"error":{"code":-32601,"message":"no"}}`, *req.ID)
		}
	}))
	defer srv.Close()

	cfg := mcpConfig{
		Servers: map[string]mcpServerConfig{
			"remote": {
				URL:     srv.URL + "/mcp",
				Headers: map[string]string{"Authorization": "Bearer secret-key"},
			},
		},
	}

	hub := connectMcpHub(context.Background(), cfg)
	defer func() { _ = hub.Close() }()

	if len(hub.Failures) != 0 {
		t.Fatalf("unexpected hub failures: %+v", hub.Failures)
	}
	hubTools := hub.Tools()
	if len(hubTools) != 2 {
		t.Fatalf("expected 2 paginated tools, got %d", len(hubTools))
	}
	if hubTools[0].Spec().Name != "remote__ping" || !hubTools[0].ReplaySafe() || !hubTools[0].IsMCP() {
		t.Fatalf("unexpected tools[0]: spec=%+v replaySafe=%v isMCP=%v", hubTools[0].Spec(), hubTools[0].ReplaySafe(), hubTools[0].IsMCP())
	}
	if hubTools[1].Spec().Name != "remote__second" || hubTools[1].ReplaySafe() {
		t.Fatalf("unexpected tools[1]: spec=%+v replaySafe=%v", hubTools[1].Spec(), hubTools[1].ReplaySafe())
	}

	out := hubTools[0].Execute(context.Background(), json.RawMessage(`{}`), tools.BackgroundToolContext())
	if out.IsError || out.Text != "pong" {
		t.Fatalf("unexpected SSE call result: %+v", out)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(serverErrors) != 0 {
		t.Fatalf("server recorded errors: %v", serverErrors)
	}
}

func TestMcpStdioServerAndCancellation(t *testing.T) {
	// Part 1: echo_mcp + unreachable server.
	cfg := mcpConfig{
		Servers: map[string]mcpServerConfig{
			"echo srv": {
				Command: os.Args[0],
				Args:    []string{"-test.run=^TestHelperMCPProcess$"},
				Env:     map[string]string{"VV_MCP_HELPER_MODE": "echo"},
			},
			"gone": {
				Command: "/definitely/not/a/binary",
			},
		},
	}
	hub := connectMcpHub(context.Background(), cfg)
	if len(hub.Failures) != 1 || !strings.HasPrefix(hub.Failures[0].Message, "连不上 MCP 服务 gone") {
		t.Fatalf("unexpected failures: %+v", hub.Failures)
	}
	stdioTools := hub.Tools()
	if len(stdioTools) != 2 {
		t.Fatalf("expected 2 stdio tools, got %d", len(stdioTools))
	}
	if stdioTools[0].Spec().Name != "echo_srv__echo" || stdioTools[1].Spec().Name != "echo_srv__fail" {
		t.Fatalf("unexpected tool names: %q, %q", stdioTools[0].Spec().Name, stdioTools[1].Spec().Name)
	}
	if !strings.HasPrefix(stdioTools[0].Spec().Description, "（echo srv）") {
		t.Fatalf("unexpected description: %q", stdioTools[0].Spec().Description)
	}
	if !stdioTools[0].ReplaySafe() || stdioTools[1].ReplaySafe() {
		t.Fatalf("unexpected replaySafe flags: %v, %v", stdioTools[0].ReplaySafe(), stdioTools[1].ReplaySafe())
	}

	out := stdioTools[0].Execute(context.Background(), json.RawMessage(`{"text":"你好"}`), tools.BackgroundToolContext())
	if out.IsError || out.Text != "echo: 你好" {
		t.Fatalf("echo call failed: %+v", out)
	}
	failed := stdioTools[1].Execute(context.Background(), json.RawMessage(`{}`), tools.BackgroundToolContext())
	if !failed.IsError || failed.Text != "it broke" {
		t.Fatalf("fail tool unexpected result: %+v", failed)
	}
	if err := hub.Close(); err != nil {
		t.Fatalf("hub.Close error: %v", err)
	}

	// Part 2: cancellable MCP call sends notifications/cancelled, preserves peer, and Close() reaps child.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	port := ln.Addr().(*net.TCPAddr).Port
	cancelCfg := mcpConfig{
		Servers: map[string]mcpServerConfig{
			"slow": {
				Command: os.Args[0],
				Args:    []string{"-test.run=^TestHelperMCPProcess$"},
				Env: map[string]string{
					"VV_MCP_HELPER_MODE": "cancellable",
					"VV_MCP_TEST_PORT":   strconv.Itoa(port),
				},
			},
		},
	}

	connCh := make(chan net.Conn, 1)
	tg := kitcore.NewTaskGroup(context.Background())
	tg.Go("mcp-test-accept", func(_ context.Context) {
		c, acceptErr := ln.Accept()
		if acceptErr == nil {
			connCh <- c
		}
	})

	slowHub := connectMcpHub(context.Background(), cancelCfg)
	if len(slowHub.Failures) != 0 {
		t.Fatalf("slowHub failed: %+v", slowHub.Failures)
	}
	slowTools := slowHub.Tools()
	if len(slowTools) != 1 {
		t.Fatalf("expected 1 slow tool, got %d", len(slowTools))
	}

	var eventConn net.Conn
	select {
	case eventConn = <-connCh:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for helper event socket")
	}
	defer func() { _ = eventConn.Close() }()
	eventReader := bufio.NewReader(eventConn)

	readEventLine := func() (string, error) {
		_ = eventConn.SetReadDeadline(time.Now().Add(10 * time.Second))
		line, rErr := eventReader.ReadString('\n')
		return strings.TrimSpace(line), rErr
	}

	pidStr, err := readEventLine()
	if err != nil {
		t.Fatalf("read pid line: %v", err)
	}
	childPID, err := strconv.Atoi(pidStr)
	if err != nil {
		t.Fatalf("parse child pid %q: %v", pidStr, err)
	}

	cancelHandle := ai.NewCancelHandle()
	callResCh := make(chan tools.ToolOutput, 1)
	tg.Go("mcp-slow-call", func(_ context.Context) {
		callResCh <- slowTools[0].Execute(context.Background(), json.RawMessage(`{}`), tools.ToolContextWithCancel(cancelHandle.Token()))
	})

	beginLine, err := readEventLine()
	if err != nil {
		t.Fatalf("read begin line: %v", err)
	}
	reqID, ok := strings.CutPrefix(beginLine, "begin:")
	if !ok {
		t.Fatalf("unexpected begin line: %q", beginLine)
	}

	cancelHandle.Cancel()
	cancelLine, err := readEventLine()
	if err != nil {
		t.Fatalf("read cancel line: %v", err)
	}
	if cancelLine != "cancel:"+reqID {
		t.Fatalf("got %q, want %q", cancelLine, "cancel:"+reqID)
	}

	cancelledOut := <-callResCh
	if !cancelledOut.IsError || !strings.Contains(cancelledOut.Text, "aborted") {
		t.Fatalf("expected aborted output, got %+v", cancelledOut)
	}

	// Peer must remain healthy for subsequent calls.
	pingOut := slowTools[0].Execute(context.Background(), json.RawMessage(`{"ping":true}`), tools.BackgroundToolContext())
	if pingOut.IsError || pingOut.Text != "pong" {
		t.Fatalf("expected pong after cancelled call, got %+v", pingOut)
	}

	// Closing the hub must terminate and reap the child process.
	if err := slowHub.Close(); err != nil {
		t.Fatalf("slowHub.Close: %v", err)
	}
	if _, eofErr := readEventLine(); eofErr == nil {
		t.Fatalf("expected EOF on event socket after hub.Close")
	}

	if runtime.GOOS != "windows" {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if err := syscall.Kill(childPID, 0); err == syscall.ESRCH {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err := syscall.Kill(childPID, 0); err != syscall.ESRCH {
			t.Fatalf("MCP child pid %d was not reaped", childPID)
		}
	}
	tg.Shutdown(time.Second)
}

// TestHelperMCPProcess runs as a child MCP stdio server when invoked by TestMcpStdioServerAndCancellation.
func TestHelperMCPProcess(t *testing.T) {
	mode := os.Getenv("VV_MCP_HELPER_MODE")
	if mode == "" {
		return
	}

	var eventWriter io.Writer
	if portStr := os.Getenv("VV_MCP_TEST_PORT"); portStr != "" {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:"+portStr, 5*time.Second)
		if err != nil {
			os.Exit(2)
		}
		defer func() { _ = conn.Close() }()
		eventWriter = conn
		_, _ = fmt.Fprintf(eventWriter, "%d\n", os.Getpid())
	}

	scanner := bufio.NewReader(os.Stdin)
	writeResp := func(line string) {
		_, _ = os.Stdout.WriteString(line + "\n")
	}

	for {
		raw, err := scanner.ReadBytes('\n')
		if len(raw) > 0 {
			var msg struct {
				ID     *int64          `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if uErr := json.Unmarshal(raw, &msg); uErr == nil {
				switch msg.Method {
				case "initialize":
					writeResp(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}},"serverInfo":{"name":"helper","version":"1.0"}}}`, *msg.ID))
				case "notifications/initialized":
					// no response
				case "notifications/cancelled":
					var cp struct {
						RequestID int64 `json:"requestId"`
					}
					_ = json.Unmarshal(msg.Params, &cp)
					if eventWriter != nil {
						_, _ = fmt.Fprintf(eventWriter, "cancel:%d\n", cp.RequestID)
					}
				case "tools/list":
					if mode == "echo" {
						writeResp(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"echo","description":"Echoes text","annotations":{"readOnlyHint":true},"inputSchema":{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}},{"name":"fail","description":"Always fails","inputSchema":{"type":"object"}}]}}`, *msg.ID))
					} else {
						writeResp(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"slow","description":"Slow cancellable tool","inputSchema":{"type":"object"}}]}}`, *msg.ID))
					}
				case "tools/call":
					var p struct {
						Name      string          `json:"name"`
						Arguments json.RawMessage `json:"arguments"`
					}
					_ = json.Unmarshal(msg.Params, &p)
					if mode == "echo" {
						if p.Name == "echo" {
							var a struct {
								Text string `json:"text"`
							}
							_ = json.Unmarshal(p.Arguments, &a)
							payload, _ := json.Marshal("echo: " + a.Text)
							writeResp(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":%s}]}}`, *msg.ID, string(payload)))
						} else {
							writeResp(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"it broke"}],"isError":true}}`, *msg.ID))
						}
					} else {
						var a struct {
							Ping bool `json:"ping"`
						}
						_ = json.Unmarshal(p.Arguments, &a)
						if a.Ping {
							writeResp(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"pong"}]}}`, *msg.ID))
						} else if eventWriter != nil {
							// Do not answer; report begin:<id> and keep listening for notifications/cancelled!
							_, _ = fmt.Fprintf(eventWriter, "begin:%d\n", *msg.ID)
						}
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	os.Exit(0)
}

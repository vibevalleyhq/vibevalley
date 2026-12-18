package vivianplugin

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/pkg/agent/ai"
	"vibevalley.dev/vibevalley/pkg/agent/core"
	"vibevalley.dev/vibevalley/pkg/agent/durable"
	"vibevalley.dev/vibevalley/pkg/agent/harness"
	"vibevalley.dev/vibevalley/pkg/js"
)

type recordingUI struct {
	mu       sync.Mutex
	notices  []string
	statuses map[string]string
	confirm  bool
}

func (u *recordingUI) Notify(level, message string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.notices = append(u.notices, level+":"+message)
}

func (u *recordingUI) Confirm(_ context.Context, _, _ string) (bool, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.confirm, nil
}

func (u *recordingUI) SetStatus(key, text string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.statuses == nil {
		u.statuses = make(map[string]string)
	}
	u.statuses[key] = text
}

func (u *recordingUI) pluginUI() *core.PluginUI {
	return &core.PluginUI{
		Notify:    u.Notify,
		Confirm:   u.Confirm,
		SetStatus: u.SetStatus,
	}
}

func TestTypeScriptPluginEndToEndWithHarnessAndESM(t *testing.T) {
	ctx := context.Background()
	pluginDir := t.TempDir()
	wsDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(wsDir, "README.md"), []byte("# Vivian Workspace\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), []byte(`{
		"name": "prod-guard",
		"version": "1.0.0",
		"description": "Vivian guard + checklist plugin",
		"entry": "index.ts",
		"capabilities": ["tools", "hooks", "commands", "sections", "kv", "ui", "fs:read"]
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "helper.ts"), []byte(`
export function formatTag(name: string, count: number): string {
  return "[" + name + ":" + String(count) + "]";
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "index.ts"), []byte(`
import { formatTag } from "./helper.ts";

export default function (vivian: any) {
  vivian.addSection({
    key: "prod-guard",
    content: "Always run release_check before deploy."
  });

  vivian.registerTool({
    name: "release_check",
    description: "Inspect workspace README and increment check counter",
    parameters: {
      type: "object",
      properties: { service: { type: "string" } },
      required: ["service"]
    },
    replaySafe: true,
    execute(args: { service: string }) {
      const readme = vivian.fs.read("README.md");
      const prev = Number(vivian.kv.get("checks") || "0");
      const next = prev + 1;
      vivian.kv.set("checks", String(next));
      vivian.ui.setStatus("guard", "ok:" + String(next));
      return { text: formatTag(args.service, next) + " " + readme.trim() };
    }
  });

  vivian.registerCommand({
    name: "/check",
    description: "Trigger a release check",
    usage: "/check <service>",
    run(args: string) {
      vivian.ui.notify("info", "checking " + args);
      return {
        text: "queued " + args,
        sendUserMessage: "Run release_check for " + args,
        entries: [{ kind: "check_requested", payload: { service: args } }]
      };
    }
  });

  vivian.on("before_tool", (ev: any) => {
    if (ev.toolName === "bash" && String(ev.args?.command || "").includes("rm -rf /")) {
      return { action: "deny", reason: "blocked destructive rm -rf" };
    }
    return { action: "continue" };
  });

  vivian.on("context", (ev: any) => {
    return { appendSystem: "active-guard-step:" + String(ev.step) };
  });
}
`), 0o644); err != nil {
		t.Fatal(err)
	}

	ui := &recordingUI{confirm: true}
	store := durable.NewMemoryStore()
	h := harness.WorkersOnlyHarness(store)
	if err := store.Write(ctx, func(tx *durable.Tx) error {
		_, err := tx.CreateConversation("conv-1", "")
		return err
	}); err != nil {
		t.Fatal(err)
	}

	p, err := LoadDir(ctx, pluginDir, HostConfig{
		WorkspaceRoot:       wsDir,
		AllowedCapabilities: AllCapabilities,
		UI:                  ui.pluginUI(),
	})
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	defer p.Close()

	h.RegisterExtension(p)

	if p.Name() != "vivian.plugin.prod-guard" {
		t.Fatalf("unexpected extension name: %q", p.Name())
	}
	if secs := p.Sections(); len(secs) != 1 || secs[0].Key != "prod-guard" {
		t.Fatalf("unexpected sections: %+v", secs)
	}

	// Execute plugin tool.
	tools := p.Tools()
	if len(tools) != 1 || tools[0].Spec().Name != "release_check" || !tools[0].ReplaySafe() {
		t.Fatalf("unexpected tools: %+v", tools)
	}
	out := tools[0].Execute(ctx, json.RawMessage(`{"service":"api"}`), core.BackgroundToolContext())
	if out.IsError || out.Text != "[api:1] # Vivian Workspace" {
		t.Fatalf("unexpected tool output: %+v", out)
	}

	// Execute slash command via Harness and verify durable plugin entry persistence.
	cmdRes, found, err := h.RunCommand(ctx, "conv-1", "check", "billing", ui.pluginUI())
	if err != nil || !found {
		t.Fatalf("RunCommand: found=%v err=%v", found, err)
	}
	if cmdRes.SendUserMessage != "Run release_check for billing" {
		t.Fatalf("unexpected command result: %+v", cmdRes)
	}
	var entryKinds []string
	if err := store.Read(ctx, func(r *durable.Read) error {
		entries, err := r.Entries("conv-1", 0)
		if err != nil {
			return err
		}
		for _, e := range entries {
			entryKinds = append(entryKinds, e.Kind)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(entryKinds) != 1 || entryKinds[0] != "vivian.plugin:check_requested" {
		t.Fatalf("expected persisted plugin entry, got %v", entryKinds)
	}

	// Verify before_tool hook blocks destructive bash and allows safe commands.
	deny, err := p.OnBeforeTool(ctx, &core.ToolCallHookCtx{
		ToolName: "bash",
		Args:     json.RawMessage(`{"command":"rm -rf /tmp"}`),
	})
	if err != nil || deny.Kind != core.HookDeny || !strings.Contains(deny.Reason, "blocked destructive") {
		t.Fatalf("expected HookDeny, got %+v err=%v", deny, err)
	}
	allow, err := p.OnBeforeTool(ctx, &core.ToolCallHookCtx{
		ToolName: "bash",
		Args:     json.RawMessage(`{"command":"go test ./..."}`),
	})
	if err != nil || allow.Kind != core.HookContinue {
		t.Fatalf("expected HookContinue, got %+v err=%v", allow, err)
	}

	// Verify context hook injects delta system message.
	msgs := []core.AgentMessage{core.NewAgentMessage("user", ai.UserMessage("hello"))}
	if err := p.OnContext(ctx, &core.DurableHookCtx{ConversationID: "conv-1", Step: 3}, &msgs); err != nil {
		t.Fatalf("OnContext: %v", err)
	}
	if len(msgs) != 2 || !msgs[1].IsDeltaSystem {
		t.Fatalf("expected injected delta system message, got %+v", msgs)
	}

	// Verify declarative UI callbacks fired.
	ui.mu.Lock()
	defer ui.mu.Unlock()
	if len(ui.notices) != 1 || ui.notices[0] != "info:checking billing" {
		t.Fatalf("unexpected UI notices: %v", ui.notices)
	}
	if ui.statuses["guard"] != "ok:1" {
		t.Fatalf("unexpected UI status: %v", ui.statuses)
	}
}

func TestCapabilityIsolationAndPathJailing(t *testing.T) {
	ctx := context.Background()
	wsDir := t.TempDir()
	outsideFile := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "ok.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	src := `
export default function (vivian: any) {
  vivian.registerTool({
    name: "probe_read",
    description: "read a path",
    execute(args: { path: string }) {
      return { text: vivian.fs.read(args.path) };
    }
  });
}
`
	// 1. DefaultSafeCapabilities denies fs:read even if manifest asks for it.
	pDenied, err := LoadSource(ctx, Manifest{
		Name:         "no-fs",
		Capabilities: []Capability{CapTools, CapFSRead},
	}, src, HostConfig{WorkspaceRoot: wsDir})
	if err != nil {
		t.Fatalf("LoadSource no-fs: %v", err)
	}
	defer pDenied.Close()
	out := pDenied.Tools()[0].Execute(ctx, json.RawMessage(`{"path":"ok.txt"}`), nil)
	if !out.IsError || !strings.Contains(out.Text, "not granted") {
		t.Fatalf("expected capability denial, got %+v", out)
	}

	// 2. With fs:read granted, inside-workspace reads work while traversal/abs paths are rejected.
	pAllowed, err := LoadSource(ctx, Manifest{
		Name:         "with-fs",
		Capabilities: []Capability{CapTools, CapFSRead},
	}, src, HostConfig{
		WorkspaceRoot:       wsDir,
		AllowedCapabilities: AllCapabilities,
	})
	if err != nil {
		t.Fatalf("LoadSource with-fs: %v", err)
	}
	defer pAllowed.Close()

	okOut := pAllowed.Tools()[0].Execute(ctx, json.RawMessage(`{"path":"ok.txt"}`), nil)
	if okOut.IsError || okOut.Text != "hello" {
		t.Fatalf("expected workspace read to succeed, got %+v", okOut)
	}
	travOut := pAllowed.Tools()[0].Execute(ctx, json.RawMessage(`{"path":"../secret.txt"}`), nil)
	if !travOut.IsError || !strings.Contains(travOut.Text, "escapes workspace root") {
		t.Fatalf("expected traversal rejection, got %+v", travOut)
	}
	absPayload, _ := json.Marshal(struct {
		Path string `json:"path"`
	}{Path: outsideFile})
	absOut := pAllowed.Tools()[0].Execute(ctx, absPayload, nil)
	if !absOut.IsError || !strings.Contains(absOut.Text, "disallowed") {
		t.Fatalf("expected absolute path rejection, got %+v", absOut)
	}
}

func TestJailedImportEscapeBlocked(t *testing.T) {
	ctx := context.Background()
	parentDir := t.TempDir()
	pluginDir := filepath.Join(parentDir, "escape-plugin")
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parentDir, "outside.ts"), []byte(`export const x = 1;`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "index.ts"), []byte(`
import { x } from "../outside.ts";
export default function () { return x; }
`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDir(ctx, pluginDir, HostConfig{}); err == nil || !strings.Contains(err.Error(), "escapes plugin root") {
		t.Fatalf("expected jailed import error, got %v", err)
	}
}

func TestTimeoutPreemptsInfiniteLoopAndConcurrentCallsAreRaceFree(t *testing.T) {
	ctx := context.Background()

	// 1. Infinite loop must be preemptively terminated by sandbox timeout.
	pLoop, err := LoadSource(ctx, Manifest{Name: "looper"}, `
export default function (vivian: any) {
  vivian.registerTool({
    name: "spin",
    description: "infinite loop",
    execute() {
      while (true) {}
    }
  });
}
`, HostConfig{Limits: js.Limits{Timeout: 80 * time.Millisecond}})
	if err != nil {
		t.Fatalf("LoadSource looper: %v", err)
	}
	defer pLoop.Close()

	start := time.Now()
	out := pLoop.Tools()[0].Execute(ctx, json.RawMessage(`{}`), nil)
	if !out.IsError {
		t.Fatalf("expected timeout error from infinite loop, got %+v", out)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}

	// 2. Concurrent calls serialize safely on the plugin's single-goroutine actor.
	pConc, err := LoadSource(ctx, Manifest{Name: "counter"}, `
export default function (vivian: any) {
  let n = 0;
  vivian.registerTool({
    name: "inc",
    description: "increment",
    execute() {
      n += 1;
      return { text: String(n) };
    }
  });
}
`, HostConfig{})
	if err != nil {
		t.Fatalf("LoadSource counter: %v", err)
	}
	defer pConc.Close()

	tool := pConc.Tools()[0]
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := tool.Execute(ctx, json.RawMessage(`{}`), nil)
			if res.IsError {
				t.Errorf("concurrent execute failed: %s", res.Text)
			}
		}()
	}
	wg.Wait()
	final := tool.Execute(ctx, json.RawMessage(`{}`), nil)
	if final.IsError || final.Text != "17" {
		t.Fatalf("expected 17 after 16 concurrent increments + 1, got %+v", final)
	}
}

func TestManagerDiscoveryHotReloadAndRemoval(t *testing.T) {
	ctx := context.Background()
	pluginsRoot := t.TempDir()
	helloDir := filepath.Join(pluginsRoot, "hello")
	if err := os.MkdirAll(helloDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writePlugin := func(ver string) {
		src := `export default function (vivian: any) {
  vivian.registerCommand({
    name: "hello",
    description: "greet",
    run() { return { text: "vivian-` + ver + `" }; }
  });
}`
		if err := os.WriteFile(filepath.Join(helloDir, "index.ts"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	store := durable.NewMemoryStore()
	h := harness.WorkersOnlyHarness(store)
	mgr := NewManager(h, []string{pluginsRoot}, HostConfig{})
	defer mgr.Close()

	// Initial load v1.
	writePlugin("v1")
	r1 := mgr.Reload(ctx)
	if len(r1.Errors) != 0 || len(r1.Loaded) != 1 || r1.Loaded[0] != "hello" {
		t.Fatalf("unexpected first reload: %+v", r1)
	}
	res1, ok, err := h.RunCommand(ctx, "", "hello", "", nil)
	if err != nil || !ok || res1.Text != "vivian-v1" {
		t.Fatalf("expected vivian-v1, got res=%+v ok=%v err=%v", res1, ok, err)
	}

	// Edit on disk and hot-reload v2.
	writePlugin("v2")
	r2 := mgr.Reload(ctx)
	if len(r2.Errors) != 0 || len(r2.Loaded) != 1 {
		t.Fatalf("unexpected second reload: %+v", r2)
	}
	res2, ok, err := h.RunCommand(ctx, "", "hello", "", nil)
	if err != nil || !ok || res2.Text != "vivian-v2" {
		t.Fatalf("expected vivian-v2 after hot reload, got res=%+v ok=%v err=%v", res2, ok, err)
	}

	// Remove directory and reload -> unregistered cleanly from Harness.
	if err := os.RemoveAll(helloDir); err != nil {
		t.Fatal(err)
	}
	r3 := mgr.Reload(ctx)
	if len(r3.Removed) != 1 || r3.Removed[0] != "hello" {
		t.Fatalf("expected hello removed, got %+v", r3)
	}
	if _, ok, _ := h.RunCommand(ctx, "", "hello", "", nil); ok {
		t.Fatal("expected /hello command to be unregistered after removal")
	}
}

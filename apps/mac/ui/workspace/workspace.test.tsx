import "../infra/polyfill";
import { expect, open, test } from "nsh/test";

import { setLocale, t } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { ChatProjectionDelta, ChatSessionProjection, RuntimeInfo } from "@vibevalley/protocol";
import { EMPTY_CHAT } from "@vibevalley/protocol/store";

import { sampleBoardSlice } from "../fixtures/board";
import type { FilesFrame } from "./FileTree";
import type { GitFrame } from "./GitPanel";

type App = Awaited<ReturnType<typeof open>>;

/** A delta that replaces the whole chat with `projection`: what a test means by "the server now shows this". */
function wholeDelta(projection: ChatSessionProjection): ChatProjectionDelta {
  return {
    visible: { from: 0, steps: projection.visibleSteps },
    feed: { from: 0, items: projection.feedItems },
    tools: { from: 0, entries: projection.toolEntries },
    telemetry: projection.telemetry,
    ...(projection.latestTodos !== undefined ? { latestTodos: projection.latestTodos } : {}),
  };
}

function workspaceHost(params: Record<string, unknown>, rpcResponses: Record<string, unknown> = {}, deferOps: readonly string[] = []) {
  const queue: [string, unknown][] = [];
  const heldReplies: { op: string; reply: [string, unknown] }[] = [];
  const acts: { type: string; [key: string]: unknown }[] = [];
  const calls: { op: string; payload: unknown }[] = [];
  const subscriptions = new Map<string, { name: string; payload: unknown }>();
  const assetsDir = decodeURI(new URL("../../../../assets", import.meta.url).pathname);
  const responses: Record<string, unknown> = {
    "host.assetsDir": { path: assetsDir },
    "repo.list": [],
    ...rpcResponses,
  };
  let rev = 0;
  let boundApp: App | null = null;
  let seenPosts = 0;

  const processAction = (data: unknown) => {
    const a = data as { type: string; id?: string; op?: string; name?: string; payload?: unknown };
    if (a.type === "call") {
      const op = a.op ?? "";
      calls.push({ op, payload: a.payload });
      const answer = responses[op];
      const body = typeof answer === "function" ? (answer as (p: unknown) => unknown)(a.payload) : answer;
      // An op the test gave no answer is refused, as the server refuses an unknown op: the bridge is trusted, so a made-up
      // `data: null` would reach the page as if it were the op's result.
      const reply: [string, unknown] = [
        `reply:${a.id}`,
        op in responses ? { bizCode: 0, message: "ok", data: body } : { bizCode: 100005, message: `the test has no answer for ${op}` },
      ];
      if (deferOps.includes(op)) heldReplies.push({ op, reply });
      else queue.push(reply);
    } else if (a.type === "subscribe" && a.id !== undefined) {
      subscriptions.set(a.id, { name: a.name ?? "", payload: a.payload });
    } else if (a.type === "unsubscribe" && a.id !== undefined) {
      subscriptions.delete(a.id);
    } else if (!["watch", "unwatch", "applied", "ready"].includes(a.type)) {
      acts.push(a);
    }
  };

  const sync = (app: App | null = boundApp) => {
    if (!app) return;
    boundApp = app;
    const posts = app.host.posts();
    while (seenPosts < posts.length) {
      const msg = posts[seenPosts++];
      if (msg?.name === "action") processAction(msg.data);
    }
  };

  const pump = async (app: App) => {
    boundApp = app;
    for (let round = 0; round < 30; round++) {
      sync(app);
      if (queue.length === 0) break;
      for (const [name, data] of queue.splice(0)) await app.host.send(name, data);
    }
    sync(app);
  };

  const releaseDeferred = async (app: App, op?: string) => {
    sync(app);
    for (let i = 0; i < heldReplies.length;) {
      const entry = heldReplies[i];
      if (entry === undefined) break;
      if (op === undefined || entry.op === op) {
        queue.push(entry.reply);
        heldReplies.splice(i, 1);
      } else {
        i++;
      }
    }
    await pump(app);
  };

  const pushFrame = async (app: App, topic: string, data: unknown) => {
    sync(app);
    await app.host.send(`frame:${topic}`, { rev: ++rev, data });
    await pump(app);
  };

  /** The server ends every open `name` subscription, as a dropped connection does. */
  const endSub = async (app: App, name: string) => {
    sync(app);
    for (const [id, sub] of subscriptions) {
      if (sub.name !== name) continue;
      subscriptions.delete(id);
      queue.push([`sub:${id}`, { end: null }]);
    }
    await pump(app);
  };

  const emitSub = async (app: App, name: string, event: unknown) => {
    sync(app);
    for (const [id, sub] of subscriptions) {
      if (sub.name === name) queue.push([`sub:${id}`, { event }]);
    }
    await pump(app);
  };

  return {
    options: { params: { assetsDir, ...params }, handlers: { action: null, ready: null } },
    get acts() {
      sync();
      return acts;
    },
    get calls() {
      sync();
      return calls;
    },
    get subscriptions() {
      sync();
      return subscriptions;
    },
    clearActs: () => {
      sync();
      acts.length = 0;
    },
    clearCalls: () => {
      sync();
      calls.length = 0;
    },
    pump,
    releaseDeferred,
    pushFrame,
    emitSub,
    endSub,
  };
}

test("workspace sidebar renders 2-level Project -> Sessions tree without file/terminal tab clutter and posts session/project actions", async () => {
  const host = workspaceHost(
    { view: "sidebar" },
    {
      "repo.list": [{ name: "vibevalley", path: "/work/vibevalley", git: true, external: false, maxSessions: 4, pullRequest: { available: true, reason: "" } }],
    },
  );
  const app = await open("../ShellApp.story.tsx", { width: 280, height: 760, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  const sampleSessions = [
    {
      id: "sess-a",
      controller: "user" as const,
      name: "Antigravity",
      runtime: "antigravity",
      brief: "Fix trajectory white void",
      cwd: "/work/vibevalley",
      repo: "vibevalley",
      policy: { kind: "directCwd" as const, repo: "vibevalley", permissionMode: "acceptEdits" as const },
      bindings: [],
      hiredAt: 1_700_000_002_000,
      runs: 1,
      phase: { _tag: "working" as const, since: 1_700_000_002_000, doing: { action: "thinking" as const, label: "Working", actionText: "Working" } },
      phaseText: "Working",
    },
    {
      id: "sess-b",
      controller: "user" as const,
      name: "Claude Code",
      runtime: "claude",
      brief: "Audit sidebar model",
      cwd: "/work/vibevalley",
      repo: "vibevalley",
      policy: { kind: "directCwd" as const, repo: "vibevalley", permissionMode: "acceptEdits" as const },
      bindings: [],
      hiredAt: 1_700_000_001_000,
      runs: 1,
      phase: { _tag: "resting" as const },
      phaseText: "Idle",
    },
  ];

  await host.pushFrame(app, "slice:board", sampleBoardSlice([], 1));
  await host.pushFrame(app, "slice:sessions", { seq: 1, sessions: sampleSessions, machines: [] });
  const repoListCallsAfterFirstState = host.calls.filter((c) => c.op === "repo.list").length;
  await host.pushFrame(app, "slice:board", sampleBoardSlice([], 2));
  await host.pushFrame(app, "slice:sessions", { seq: 2, sessions: sampleSessions, machines: [] });
  expect(host.calls.filter((c) => c.op === "repo.list").length).toBe(repoListCallsAfterFirstState);
  await host.pushFrame(app, "rail", {
    panel: "files",
    projects: [
      {
        id: 1,
        name: "vibevalley",
        path: "/work/vibevalley",
        initials: "VV",
        active: true,
        attention: false,
        terminals: 1,
        shortcut: "⌘1",
        branch: "main",
        tabs: [
          { id: 101, title: "zsh", active: true, kind: "terminal", running: true, runningState: "working", runningAgent: "codex" },
          { id: 102, title: "README.md", active: false, kind: "file" },
          {
            id: 103,
            title: "Antigravity",
            active: false,
            kind: "chat",
            running: true,
            runningState: "working",
            runningAgent: "antigravity",
            attention: true,
            sessionId: "sess-a",
          },
        ],
      },
      {
        id: 2,
        name: "notes",
        path: "/tmp/notes",
        initials: "NO",
        active: false,
        attention: false,
        terminals: 0,
        tabs: [],
      },
    ],
  });

  expect(app.count("id:workspace-sidebar")).toBe(1);
  expect(app.count("id:sidebar-repo-path-vibevalley")).toBe(1);
  expect(app.texts()).toContain("vibevalley");
  expect(app.texts()).toContain("/work/vibevalley");
  expect(app.texts()).toContain("Fix trajectory white void");
  expect(app.texts()).toContain("Audit sidebar model");
  // Non-session window tabs (files, terminals) stay out of the Project -> Sessions tree.
  expect(app.texts()).not.toContain("README.md");
  expect(app.texts()).not.toContain("zsh");
  expect(app.texts()).toContain("notes");
  expect(app.texts()).toContain("/tmp/notes");
  expect(app.texts()).not.toContain("其他文件夹");
  expect(app.texts()).not.toContain("Other folders");

  host.clearActs();
  // Clicking any session row (open or persisted) routes by session_id + runtime + path so colliding tab ids can never mis-route.
  await app.press("text:Fix trajectory white void");
  expect(host.acts).toContainEqual({ type: "new_chat_at", path: "/work/vibevalley", runtime: "antigravity", session_id: "sess-a" });
  await app.press("text:Audit sidebar model");
  expect(host.acts).toContainEqual({ type: "new_chat_at", path: "/work/vibevalley", runtime: "claude", session_id: "sess-b" });

  // Hovering a project row exposes a single + (new session) button.
  host.clearActs();
  await app.hover("text:vibevalley");
  expect(app.count("id:sidebar-new-chat-repo-vibevalley")).toBe(1);
  expect(app.count("id:sidebar-new-term-repo-vibevalley")).toBe(0);
  await app.press("id:sidebar-new-chat-repo-vibevalley");
  expect(host.acts).toContainEqual({ type: "new_chat_at", path: "/work/vibevalley" });

  await app.press("text:notes");
  expect(host.acts).toContainEqual({ type: "activate_path", path: "/tmp/notes" });

  expect(app.count("label:Manage repositories")).toBe(0);
  await app.press(`label:${t("web.shell.sidebar.addRepo")}`);
  expect(host.acts).toContainEqual({ type: "add_project" });

  expect(app.count("id:sidebar-tab-working-103")).toBe(1);
  expect(app.count("id:sidebar-tab-attention-103")).toBe(1);
  expect(app.count("id:sidebar-session-more-sess-a")).toBe(0);

  await app.hover("text:Fix trajectory white void");
  expect(app.count("id:sidebar-session-more-sess-a")).toBe(1);
  host.clearActs();
  await app.press("id:sidebar-session-more-sess-a");
  expect(app.count("id:sidebar-session-menu-trajectory-sess-a")).toBe(1);
  expect(app.count("id:sidebar-session-menu-term-sess-a")).toBe(1);
  expect(app.count("id:sidebar-session-menu-close-sess-a")).toBe(1);
  await app.press("id:sidebar-session-menu-close-sess-a");
  expect(host.acts).toContainEqual({ type: "close_tab_at", path: "/work/vibevalley", tab_id: 103 });

  await app.press(`label:${t("web.shell.sidebar.collapseAll")}`);
  expect(app.texts()).not.toContain("Fix trajectory white void");
  await app.press(`label:${t("web.shell.sidebar.expandCurrent")}`);
  expect(app.texts()).toContain("Fix trajectory white void");
});

test("regression: Sidebar keeps project order stable when clicking an unopened repo or auto-mounting a folder", async () => {
  let repos = [
    { name: "alpha", path: "/work/alpha", git: true, external: false, branch: "main", maxSessions: 4, pullRequest: { available: false, reason: "" } },
    { name: "gamma", path: "/work/gamma", git: true, external: false, branch: "feat/g", maxSessions: 4, pullRequest: { available: false, reason: "" } },
  ];
  const host = workspaceHost({ view: "sidebar" }, { "repo.list": () => repos });
  const app = await open("../ShellApp.story.tsx", {
    width: 280,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    host: host.options,
  });
  await host.pump(app);
  await host.pushFrame(app, "slice:board", sampleBoardSlice([], 1));
  await host.pushFrame(app, "slice:sessions", { seq: 1, sessions: [], machines: [] });
  await host.pushFrame(app, "rail", {
    panel: "files",
    projects: [{ id: 1, name: "beta", path: "/work/beta", initials: "B", active: false, attention: false, terminals: 0, branch: "dev", tabs: [] }],
  });

  const repoOrder = () => {
    const texts = app.texts();
    return ["alpha", "beta", "gamma"].map((name) => texts.indexOf(name));
  };
  const before = repoOrder();
  expect(before[0]).toBeGreaterThanOrEqual(0);
  expect(before[0]).toBeLessThan(before[1]);
  expect(before[1]).toBeLessThan(before[2]);
  // Unopened repo already displays its branch from RepoSummary without waiting for a click.
  expect(app.texts()).toContain("feat/g");

  // Simulate clicking gamma (opens into rail.projects) and auto-mounting beta (flips vibevalley false -> true).
  repos = [
    ...repos,
    { name: "beta", path: "/work/beta", git: true, external: true, branch: "dev", maxSessions: 4, pullRequest: { available: false, reason: "" } },
  ];
  await host.pushFrame(app, "rail", {
    panel: "files",
    projects: [
      { id: 1, name: "beta", path: "/work/beta", initials: "B", active: false, attention: false, terminals: 0, branch: "dev", tabs: [] },
      { id: 2, name: "gamma", path: "/work/gamma", initials: "G", active: true, attention: false, terminals: 0, branch: "feat/g", tabs: [] },
    ],
  });
  await app.host.send("repos-changed", null);
  await host.pump(app);

  const after = repoOrder();
  expect(after[0]).toBeLessThan(after[1]);
  expect(after[1]).toBeLessThan(after[2]);
});

test("workspace sidebar header toggles collapse and demotes worktrees to inline session branch badges", async () => {
  const host = workspaceHost(
    { view: "sidebar" },
    {
      "repo.list": [{ name: "vibevalley", path: "/work/vibevalley", git: true, external: false, maxSessions: 4, pullRequest: { available: true, reason: "" } }],
    },
  );
  const app = await open("../ShellApp.story.tsx", { width: 280, height: 760, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  await host.pushFrame(app, "slice:board", sampleBoardSlice([], 1));
  await host.pushFrame(app, "slice:sessions", {
    seq: 1,
    sessions: [
      {
        id: "sess-main",
        controller: "user",
        name: "Main agent",
        runtime: "claude",
        brief: "Main work",
        cwd: "/work/vibevalley",
        repo: "vibevalley",
        policy: { kind: "directCwd", repo: "vibevalley", permissionMode: "acceptEdits" },
        bindings: [],
        hiredAt: 1_700_000_002_000,
        runs: 1,
        phase: { _tag: "working", since: 1_700_000_002_000, doing: { action: "thinking", label: "Working", actionText: "Working" } },
        phaseText: "Working",
      },
      {
        id: "sess-wt",
        controller: "user",
        name: "UI agent",
        runtime: "codex",
        brief: "Feature UI work",
        cwd: "/work/vibevalley-ui",
        repo: "vibevalley",
        policy: { kind: "directCwd", repo: "vibevalley", permissionMode: "acceptEdits" },
        bindings: [],
        hiredAt: 1_700_000_001_000,
        runs: 1,
        phase: { _tag: "resting" },
        phaseText: "Idle",
      },
    ],
    machines: [],
  });
  await host.pushFrame(app, "rail", {
    panel: "files",
    projects: [
      {
        id: 1,
        name: "vibevalley",
        path: "/work/vibevalley",
        initials: "VV",
        active: true,
        attention: false,
        terminals: 2,
        branch: "main",
        worktrees: [
          { path: "/work/vibevalley", branch: "main", main: true },
          { path: "/work/vibevalley-ui", branch: "feat/ui", main: false },
        ],
        tabs: [],
      },
      {
        id: 3,
        name: "vibevalley-ui",
        path: "/work/vibevalley-ui",
        mainRoot: "/work/vibevalley",
        initials: "VU",
        active: false,
        attention: false,
        terminals: 1,
        branch: "feat/ui",
        tabs: [],
      },
      {
        id: 2,
        name: "notes",
        path: "/tmp/notes",
        initials: "NO",
        active: false,
        attention: false,
        terminals: 0,
        tabs: [],
      },
    ],
  });

  // Header sidebar toggle posts the supported palette_select sidebar.toggle host action.
  expect(app.count("id:sidebar-toggle")).toBe(1);
  expect(app.count("id:sidebar-fold-all")).toBe(1);
  host.clearActs();
  await app.press("id:sidebar-toggle");
  expect(host.acts).toContainEqual({ type: "palette_select", id: "sidebar.toggle" });

  // Strict 2-level tree: no intermediate worktree rows; non-main worktree session shows inline branch badge.
  expect(app.count("id:sidebar-wt-row-feat/ui")).toBe(0);
  expect(app.count("id:sidebar-repo-summary-vibevalley")).toBe(0);
  expect(app.count("id:sidebar-session-branch-sess-wt")).toBe(1);
  expect(app.count("id:sidebar-session-branch-sess-main")).toBe(0);
  expect(app.texts()).toContain("Main work");
  expect(app.texts()).toContain("Feature UI work");
  expect(app.texts()).toContain("feat/ui");

  // Pressing the repo row collapses its sessions and renders the collapsed summary pill.
  await app.press("id:sidebar-repo-row-vibevalley");
  expect(app.count("id:sidebar-repo-summary-vibevalley")).toBe(1);
  expect(app.texts()).not.toContain("Main work");
  expect(app.texts()).not.toContain("Feature UI work");

  // Pressing the repo row again restores its session rows.
  await app.press("id:sidebar-repo-row-vibevalley");
  expect(app.count("id:sidebar-repo-summary-vibevalley")).toBe(0);
  expect(app.texts()).toContain("Main work");
  expect(app.texts()).toContain("Feature UI work");
});

test("regression: sidebar and GitPanel parse detached-HEAD worktrees with omitted branch/upstream fields and display shortened home path", async () => {
  const host = workspaceHost(
    { view: "sidebar" },
    {
      "repo.list": [
        { name: "vibevalley", path: "/Users/lucas/orca/vibevalley", git: true, external: false, maxSessions: 4, pullRequest: { available: true, reason: "" } },
      ],
    },
  );
  const app = await open("../ShellApp.story.tsx", { width: 280, height: 760, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  // Mimics Rust #[skip_serializing_none] omitting `branch` on a detached-HEAD worktree.
  await host.pushFrame(app, "rail", {
    panel: "files",
    projects: [
      {
        id: 1,
        name: "vibevalley",
        path: "/Users/lucas/orca/vibevalley",
        initials: "VV",
        active: true,
        attention: false,
        terminals: 4,
        branch: "main",
        worktrees: [
          { path: "/Users/lucas/orca/vibevalley", branch: "main", main: true },
          { path: "/private/tmp/vv-detached", main: false },
        ],
        tabs: [
          { id: 1, title: "git pull", active: false, kind: "terminal" },
          { id: 2, title: "Antigravity 1", active: false, kind: "chat" },
          { id: 3, title: "zsh", active: false, kind: "terminal" },
          { id: 4, title: "Antigravity 2", active: true, kind: "chat" },
        ],
      },
    ],
  });

  expect(app.count("id:sidebar-repo-path-vibevalley")).toBe(1);
  expect(app.texts()).toContain("~/orca/vibevalley");
  // Detached-HEAD worktree with omitted branch parses without crashing; terminal/window tabs stay out of the sidebar.
  expect(app.texts()).not.toContain("git pull");
  expect(app.texts()).not.toContain("zsh");

  const inspectorHost = workspaceHost({ view: "workspace-files" });
  const inspector = await open("../ShellApp.story.tsx", {
    width: 340,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    host: inspectorHost.options,
  });
  await inspectorHost.pump(inspector);
  await inspectorHost.pushFrame(inspector, "rail", { panel: "git", projects: [] });
  await inspectorHost.pushFrame(inspector, "git", {
    repo: true,
    busy: false,
    branches: [{ name: "main", head: true }],
    worktrees: [
      { path: "/work/repo", branch: "main", main: true, locked: false, current: true, changed: 0, conflicts: 0, ahead: 0, behind: 0 },
      { path: "/tmp/wt-detached", main: false, locked: false, current: false, changed: 1, conflicts: 0, ahead: 0, behind: 0 },
    ],
  });
  await inspector.press(`label:${t("web.shell.sidebar.gitBranches")}`);
  expect(inspector.texts()).toContain("/tmp/wt-detached");
  expect(inspector.texts()).toContain("(detached)");
});

test("workspace sidebar right-click opens standalone RepoDetailPanel for managed repos and local folders", async () => {
  const host = workspaceHost(
    { view: "sidebar" },
    {
      "repo.list": [
        {
          name: "vibevalley",
          path: "/work/vibevalley",
          git: true,
          external: false,
          maxSessions: 4,
          pullRequest: { available: true, reason: "gh authenticated" },
        },
      ],
      "repo.activity.get": {
        repo: "vibevalley",
        at: 1_700_000_000_000,
        days: [{ day: "2026-11-25", commits: 5 }],
        authors: [{ name: "Lucas", commits: 5 }],
        total: 128,
      },
      "repo.language.list": {
        repo: "vibevalley",
        at: 1_700_000_000_000,
        languages: [
          { name: "Rust", files: 120, code: 40_000, comments: 2_000, blanks: 4_000 },
          { name: "TypeScript", files: 80, code: 18_000, comments: 1_000, blanks: 2_000 },
        ],
      },
    },
  );
  const app = await open("../ShellApp.story.tsx", { width: 280, height: 760, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  await host.pushFrame(app, "slice:board", sampleBoardSlice([], 1));
  await host.pushFrame(app, "slice:sessions", { seq: 1, sessions: [], machines: [] });
  await host.pushFrame(app, "rail", {
    panel: "files",
    projects: [
      {
        id: 1,
        name: "vibevalley",
        path: "/work/vibevalley",
        initials: "VV",
        active: true,
        attention: false,
        terminals: 1,
        branch: "main",
        worktrees: [
          { path: "/work/vibevalley", branch: "main", main: true },
          { path: "/work/vibevalley-wt", branch: "feat/repo-detail", main: false },
        ],
        tabs: [{ id: 101, title: "zsh", active: true, kind: "terminal" }],
      },
      {
        id: 2,
        name: "notes",
        path: "/tmp/notes",
        initials: "NO",
        active: false,
        attention: false,
        terminals: 0,
        tabs: [],
      },
    ],
  });

  expect(app.count("id:workspace-repo-detail")).toBe(0);

  await app.rightClick("text:vibevalley");
  expect(app.shows(`text:${t("web.shell.sidebar.repoDetails")}`)).toBe(true);
  await app.press("id:sidebar-repo-menu-details-vibevalley");
  await host.pump(app);

  expect(app.count("id:workspace-repo-detail")).toBe(1);
  expect(app.texts()).toContain("vibevalley");
  expect(app.texts()).toContain("/work/vibevalley");
  expect(app.texts()).toContain("main");
  expect(app.texts()).toContain("128");
  expect(app.texts()).toContain("Rust");
  expect(app.texts()).toContain("TypeScript");
  expect(app.texts()).toContain("feat/repo-detail");
  expect(app.count("id:repo-detail-languages")).toBe(1);
  expect(app.count("id:repo-detail-open-full")).toBe(1);
  expect(app.count("id:repo-detail-close-folder")).toBe(0);

  host.clearActs();
  host.clearCalls();
  await app.press("id:repo-detail-copy-path");
  expect(app.clipboard()).toBe("/work/vibevalley");

  await app.press("id:repo-detail-reveal");
  expect(host.calls).toContainEqual({ op: "host.reveal", payload: "/work/vibevalley" });

  await app.press("id:repo-detail-new-chat");
  expect(host.acts).toContainEqual({ type: "new_chat_at", path: "/work/vibevalley" });

  await app.press("id:repo-detail-new-terminal");
  expect(host.acts).toContainEqual({ type: "new_terminal_at", path: "/work/vibevalley" });

  await app.press("id:repo-detail-worktree-feat/repo-detail");
  expect(host.acts).toContainEqual({ type: "activate_path", path: "/work/vibevalley-wt" });

  await app.press("id:repo-detail-open-full");
  expect(host.acts).toContainEqual({ type: "open_route", path: "/repos/vibevalley" });

  await app.keyboard.press("escape");
  expect(app.count("id:workspace-repo-detail")).toBe(0);
  expect(app.texts()).toContain("notes");

  // Local non-VibeValley folder opens detail view without full-page link and allows closing the folder.
  await app.rightClick("text:notes");
  await app.press("id:sidebar-repo-menu-details-notes");
  await host.pump(app);
  expect(app.count("id:workspace-repo-detail")).toBe(1);
  expect(app.texts()).toContain("/tmp/notes");
  expect(app.count("id:repo-detail-open-full")).toBe(0);
  expect(app.count("id:repo-detail-close-folder")).toBe(1);

  host.clearActs();
  await app.press("id:repo-detail-close-folder");
  expect(app.count("id:workspace-repo-detail")).toBe(0);
  expect(host.acts).toContainEqual({ type: "close_project", id: 2 });
});

test("workspace inspector FileTree expands, collapses, opens files, and handles context menus", async () => {
  const host = workspaceHost({ view: "workspace-files" });
  const app = await open("../ShellApp.story.tsx", { width: 320, height: 760, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  const initialFiles: FilesFrame = {
    root: "/work/app",
    name: "app",
    expanded: [],
    items: [
      { id: "/work/app/src", label: "src", tone: "dirty", children: [{ id: "/work/app/src/__loading", label: "…", tone: "placeholder" }] },
      { id: "/work/app/README.md", label: "README.md", tone: "modified" },
    ],
  };
  await host.pushFrame(app, "rail", { panel: "files", projects: [] });
  await host.pushFrame(app, "files", initialFiles);

  expect(app.count("id:workspace-files-pane")).toBe(1);
  expect(app.texts()).toContain("src");
  expect(app.texts()).toContain("README.md");

  host.clearActs();
  await app.press("text:src");
  expect(host.acts).toContainEqual({ type: "expand_dir", path: "/work/app/src" });

  await host.pushFrame(app, "files", {
    ...initialFiles,
    expanded: ["/work/app/src"],
    items: [
      {
        id: "/work/app/src",
        label: "src",
        tone: "dirty",
        children: [{ id: "/work/app/src/index.ts", label: "index.ts", tone: "added" }],
      },
      { id: "/work/app/README.md", label: "README.md", tone: "modified" },
    ],
  } satisfies FilesFrame);
  expect(app.texts()).toContain("index.ts");

  await app.press(`label:${t("web.shell.fileTree.collapseAllDirs")}`);
  expect(host.acts).toContainEqual({ type: "collapse_dir", path: "/work/app/src" });

  await app.press("text:README.md");
  expect(host.acts).toContainEqual({ type: "open_file", path: "/work/app/README.md" });

  await app.rightClick("text:README.md");
  expect(app.shows(`text:${t("web.shell.fileTree.copyRelPath")}`)).toBe(true);
  expect(app.shows(`text:${t("web.shell.fileTree.newTerminalInDir")}`)).toBe(true);
  await app.press(`text:${t("web.shell.fileTree.copyRelPath")}`);
  expect(app.clipboard()).toBe("README.md");

  await app.rightClick("text:README.md");
  await app.press(`text:${t("web.shell.fileTree.newTerminalInDir")}`);
  expect(host.acts).toContainEqual({ type: "new_terminal_at", path: "/work/app" });

  // Unsupported preview files ask whether to open with Default App or open in-app.
  host.clearActs();
  host.clearCalls();
  await host.pushFrame(app, "files", {
    root: "/work/app",
    name: "app",
    expanded: [],
    items: [
      { id: "/work/app/README.md", label: "README.md", tone: "modified" },
      { id: "/work/app/guide.pdf", label: "guide.pdf", tone: "clean" },
    ],
  } satisfies FilesFrame);
  await app.press("text:guide.pdf");
  expect(host.acts.filter((a) => a.type === "open_file")).toEqual([]);
  await host.pump(app);
  expect(app.count("id:file-unsupported-popover")).toBe(1);

  await app.press("id:file-open-default");
  expect(host.calls).toContainEqual({ op: "host.openFile", payload: { path: "/work/app/guide.pdf" } });
  await host.pump(app);
  expect(app.count("id:file-unsupported-popover")).toBe(0);

  await app.press("text:guide.pdf");
  await host.pump(app);
  expect(app.count("id:file-unsupported-popover")).toBe(1);
  await app.press("id:file-open-in-app");
  expect(host.acts).toContainEqual({ type: "open_file", path: "/work/app/guide.pdf" });
});

test("workspace inspector GitPanel drives changes, staging/commit, branches, and commits tabs", async () => {
  const host = workspaceHost({ view: "workspace-files" });
  const app = await open("../ShellApp.story.tsx", { width: 340, height: 820, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  const gitFrame: GitFrame = {
    repo: true,
    busy: false,
    branch: "main",
    ahead: 1,
    behind: 0,
    conflicts: [{ path: "src/conflict.rs", code: "UU", tone: "conflict" }],
    staged: [{ path: "src/staged.rs", code: "M", tone: "modified" }],
    changes: [{ path: "src/dirty.rs", code: "M", tone: "modified" }],
    branches: [
      { name: "main", head: true, upstream: "origin/main" },
      { name: "feat/tests", head: false },
    ],
    log: [{ id: "abc1234567", short: "abc1234", summary: "Fix sidebar panel", author: "Lucas", time: Math.floor(Date.now() / 1000) - 30 }],
  };
  await host.pushFrame(app, "rail", { panel: "git", projects: [] });
  await host.pushFrame(app, "git", gitFrame);

  expect(app.texts()).toContain("staged.rs");
  expect(app.texts()).toContain("dirty.rs");
  expect(app.texts()).toContain("conflict.rs");

  host.clearActs();
  await app.press("label:Open diff of src/dirty.rs");
  expect(host.acts).toContainEqual({ type: "open_diff", path: "src/dirty.rs", staged: false });

  await app.hover("label:Open diff of src/dirty.rs");
  await app.press(`label:${t("web.shell.git.stagePath", { path: "src/dirty.rs" })}`);
  expect(host.acts).toContainEqual({ type: "stage", paths: ["src/dirty.rs"] });

  await app.type(`text:${t("web.shell.git.commitPlaceholder")}`, "Refine workspace tests");
  await app.press(`text:${t("web.shell.git.commitStaged", { count: 1 })}`);
  expect(host.acts).toContainEqual({ type: "commit", message: "Refine workspace tests" });

  await app.press(`label:${t("web.shell.sidebar.gitBranches")}`);
  expect(app.texts()).toContain("feat/tests");
  await app.press(`label:${t("web.shell.git.switchBranch", { name: "feat/tests" })}`);
  expect(host.acts).toContainEqual({ type: "checkout", branch: "feat/tests" });

  await app.press(`label:${t("web.shell.sidebar.gitCommits")}`);
  await app.press("label:Commit abc1234: Fix sidebar panel");
  expect(host.acts).toContainEqual({ type: "open_commit", id: "abc1234567" });
});

test("workspace Palette handles commands filter/select/close and remote search/files queries", async () => {
  const host = workspaceHost({ view: "palette" });
  const app = await open("../ShellApp.story.tsx", { width: 640, height: 420, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  // Regression: Rust #[skip_serializing_none] omits `note` when None.
  await host.pushFrame(app, "palette", {
    mode: "commands",
    query: "",
    loading: false,
    items: [
      { id: "cmd-issue", label: "New issue", group: "Actions" },
      { id: "cmd-farm", label: "Open farm", group: "Navigation", detail: "Switch view" },
    ],
  });
  expect(app.count("id:palette-root")).toBe(1);
  expect(app.texts()).toContain("New issue");
  expect(app.texts()).toContain("Open farm");

  await app.type(`text:${t("web.shell.palette.placeholder.commands")}`, "farm");
  expect(app.texts()).not.toContain("New issue");
  await app.press("text:Open farm");
  expect(host.acts).toContainEqual({ type: "palette_select", id: "cmd-farm" });

  await app.keyboard.press("escape");
  expect(app.texts()).toContain("New issue");
  await app.keyboard.press("escape");
  expect(host.acts).toContainEqual({ type: "palette_close" });

  host.clearActs();
  await host.pushFrame(app, "palette", {
    mode: "files",
    query: "",
    loading: true,
    items: [{ id: "f1", label: "App.tsx", detail: "apps/mac/ui", indices: [] }],
  });
  expect(app.texts()).toContain(t("web.shell.palette.searching"));
  await app.type("id:palette-root", "Sidebar");
  expect(host.acts).toContainEqual({ type: "palette_query", query: "Sidebar" });

  host.clearActs();
  await host.pushFrame(app, "palette", {
    mode: "search",
    query: "",
    loading: false,
    note: "No code hits",
    items: [],
  });
  expect(app.texts()).toContain("No code hits");
  await app.clear("id:palette-root");
  await app.type("id:palette-root", "TODO");
  expect(host.acts).toContainEqual({ type: "search", query: "TODO" });
});

test("workspace Palette searches global commands, issues (#N/title), notes (title/type), and trajectory runs (session/agent)", async () => {
  const host = workspaceHost(
    { view: "palette" },
    {
      "note.list": [
        {
          id: "art-deck-1",
          title: "Q4 Architecture Deck",
          noteType: "doc",
          sortOrder: 1,
          by: "user",
          byName: "Lucas",
          version: 1,
          seq: 2,
          versions: [],
          at: 1_700_000_000_000,
          updated: 1_700_000_050_000,
        },
        {
          id: "art-board-2",
          title: "Palette Board",
          noteType: "canvas",
          sortOrder: 2,
          by: "coder",
          byName: "Coder",
          version: 0,
          seq: 1,
          versions: [],
          at: 1_700_000_000_000,
          updated: 1_700_000_010_000,
        },
      ],
      "session.list": [
        {
          id: "sess-run-9",
          controller: "issueBoard",
          role: "worker",
          name: "Review Bot",
          profile: "reviewer",
          runtime: "codex",
          brief: "Inspect OAuth callback edge cases",
          policy: { kind: "directCwd", repo: "vibevalley", permissionMode: "bypass" },
          bindings: [],
          hiredAt: 1_700_000_000_000,
          runs: 2,
          lastRun: { outcome: "completed", summary: "Checks passed", at: 1_700_000_040_000 },
          phase: { _tag: "done" },
        },
      ],
    },
  );
  const app = await open("../ShellApp.story.tsx", { width: 640, height: 420, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  await host.pushFrame(app, "slice:board", {
    seq: 1,
    issues: [
      {
        id: "iss-77",
        number: 77,
        bodyNoteId: "note_iss-77",
        title: "Expand Cmd+K Palette",
        description: "",
        mandate: { strength: "explicit", maxBotReviewRounds: 1, autoSubmitPr: false },
        assignments: [
          {
            id: "a-77",
            issue: "iss-77",
            agent: "reviewer",
            assignedAt: 1_700_000_000_000,
            executions: [{ kind: "worker", session: "sess-run-9", startedAt: 1_700_000_000_000 }],
          },
        ],
        priority: "high",
        createdAt: 1_700_000_000_000,
        blockedBy: [],
        status: "in_review",
        moves: [],
        deliver: "change",
        findings: [],
        questions: [],
        stage: { state: "reviewing", acts: [] },
      },
      {
        id: "iss-88",
        number: 88,
        bodyNoteId: "note_iss-88",
        title: "OAuth login flow",
        description: "",
        mandate: { strength: "explicit", maxBotReviewRounds: 1, autoSubmitPr: false },
        assignments: [
          {
            id: "a-77",
            issue: "iss-77",
            agent: "reviewer",
            assignedAt: 1_700_000_000_000,
            executions: [{ kind: "worker", session: "sess-run-9", startedAt: 1_700_000_000_000 }],
          },
        ],
        priority: "medium",
        createdAt: 1_700_000_001_000,
        blockedBy: [],
        status: "in_progress",
        moves: [],
        deliver: "change",
        findings: [],
        questions: [],
        stage: { state: "working", acts: [] },
      },
    ],
  });
  await host.pushFrame(app, "slice:sessions", { seq: 1, sessions: [], machines: [] });
  await host.pushFrame(app, "palette", {
    mode: "commands",
    query: "",
    loading: false,
    items: [
      { id: "nav.dashboard", label: "前往总览仪表盘", detail: "/dashboard", group: "导航" },
      { id: "nav.dashboard.runs", label: "前往运行轨迹", detail: "/dashboard/runs", group: "导航" },
      { id: "nav.dashboard.retro", label: "前往复盘统计", detail: "/dashboard/retro", group: "导航" },
      { id: "issue.new", label: "新建工单…", detail: "/issues/new", group: "工单" },
      { id: "issue.next_reviewable", label: "跳转到下一条待审工单", detail: "reviewable", group: "工单" },
    ],
  });

  // Empty query lists commands without cluttering with entities.
  expect(app.texts()).toContain("前往总览仪表盘");
  expect(app.texts()).not.toContain("#77 Expand Cmd+K Palette");

  // Global command matching by route/keyword works and dispatches palette_select.
  await app.type("id:palette-root", "/dashboard/retro");
  expect(app.texts()).toContain("前往复盘统计");
  expect(app.texts()).not.toContain("新建工单…");
  await app.press("text:前往复盘统计");
  expect(host.acts).toContainEqual({ type: "palette_select", id: "nav.dashboard.retro" });

  // Issue search by #N jumps directly to /issues/<id> and closes palette cleanly.
  host.clearActs();
  await app.clear("id:palette-root");
  await app.type("id:palette-root", "#77");
  expect(app.texts()).toContain("#77 Expand Cmd+K Palette");
  await app.press("text:#77 Expand Cmd+K Palette");
  expect(host.acts).toEqual([{ type: "open_route", path: "/issues/iss-77" }, { type: "palette_close" }]);

  // Issue search by title jumps directly to /issues/<id>.
  host.clearActs();
  await app.clear("id:palette-root");
  await app.type("id:palette-root", "OAuth login");
  expect(app.texts()).toContain("#88 OAuth login flow");
  await app.press("text:#88 OAuth login flow");
  expect(host.acts).toEqual([{ type: "open_route", path: "/issues/iss-88" }, { type: "palette_close" }]);

  // Note search by type ("doc") and title jumps to /notes/<id>.
  host.clearActs();
  await app.clear("id:palette-root");
  await app.type("id:palette-root", "doc");
  expect(app.texts()).toContain("Q4 Architecture Deck");
  expect(app.texts()).not.toContain("Palette Board");
  await app.press("text:Q4 Architecture Deck");
  expect(host.acts).toEqual([{ type: "open_route", path: "/notes/art-deck-1" }, { type: "palette_close" }]);

  // Trajectory run search by agent profile / session id jumps to /dashboard/runs?session=<id>.
  host.clearActs();
  await app.clear("id:palette-root");
  await app.type("id:palette-root", "reviewer");
  expect(app.texts()).toContain("Review Bot");
  await app.press("text:Review Bot");
  expect(host.acts).toEqual([{ type: "open_route", path: "/dashboard/runs?session=sess-run-9" }, { type: "palette_close" }]);
});

test("workspace ChatPane drives openWorkspace, session.watch, tool adjacent open, interaction_*, mid-turn steer, and telemetry", async () => {
  const baseSession = {
    id: "sess-ws-1",
    controller: "user" as const,
    name: "Antigravity",
    runtime: "antigravity",
    brief: "Workspace chat",
    cwd: "/work/vibevalley",
    policy: { kind: "directCwd" as const, repo: "vibevalley", permissionMode: "acceptEdits" as const },
    bindings: [],
    hiredAt: 1_700_000_000_000,
    runs: 1,
    phase: { _tag: "working" as const, since: 1_700_000_000_000, doing: { action: "thinking" as const, label: "Analyzing" } },
  };
  const host = workspaceHost(
    { view: "workspace-chat", tabId: 42, runtime: "antigravity", cwd: "/work/vibevalley", repo: "vibevalley" },
    {
      "runtime.list": [
        {
          id: "antigravity",
          preset: {
            id: "antigravity",
            label: "Antigravity",
            blurb: "ACP",
            look: { species: null, outfit: null, orchestrator: null, build: "biped", head: "rounded", body: "blue", trim: "navy", hat: "slate", eye: "ink" },
          },
          support: { steer: true, refused: {}, capabilities: ["listModels"], inProcess: false, inSessionConfig: true },
          installation: { status: "available", via: "executable", command: "agy", version: "1.5.14" },
          models: [{ id: "gemini-4-neon", name: "Gemini 4 Neon", effortLevels: ["low", "medium", "high", "xhigh"], defaultEffort: "high", isDefault: true }],
          usage: null,
          skills: null,
          mcpServers: null,
          tools: null,
          settings: { enabled: true, binPath: "", defaultModel: "gemini-4-neon", defaultEffort: "high", env: {} },
          quota: { left: 74, text: "5h window" },
          stop: "ok",
          checkedAt: 1_700_000_000_000,
        },
      ] satisfies RuntimeInfo[],
      "session.openWorkspace": {
        id: "sess-ws-1",
        session: baseSession,
        model: "gemini-4-neon",
        effort: "high",
        permissionMode: "acceptEdits",
      },
      "session.send": baseSession,
      "session.setConfig": {
        id: "sess-ws-1",
        session: baseSession,
        model: "gemini-4-neon",
        effort: "xhigh",
        permissionMode: "acceptEdits",
      },
      "session.respondInteraction": null,
      "session.respondPermission": null,
      "session.stop": null,
      "host.pickFile": { path: "/work/vibevalley/src/main.rs", name: "main.rs", type: "text/plain", size: 1200 },
    },
  );

  const app = await open("../ShellApp.story.tsx", { width: 820, height: 760, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  expect(app.count("id:workspace-chat-pane")).toBe(1);
  expect(app.count("id:chat-empty")).toBe(1);

  // Pre-chat quota popover hides empty 0-turn context and cache cards.
  await app.press("id:chat-telemetry-toggle");
  await host.pump(app);
  expect(app.count("id:chat-telemetry-drawer")).toBe(1);
  expect(app.texts()).toContain(t("web.shell.chat.telemetryQuota", { pct: 74 }));
  expect(app.texts()).not.toContain(t("web.shell.chat.telemetryContextTitle"));
  expect(app.texts()).not.toContain(t("web.shell.chat.telemetryCacheTitle"));
  await app.press("id:chat-telemetry-toggle");
  await host.pump(app);
  expect(app.count("id:chat-telemetry-drawer")).toBe(0);

  await app.type("id:chat-composer-input", "Inspect acp.rs");
  await app.press("id:chat-send");
  await host.pump(app);

  const openCall = host.calls.find((c) => c.op === "session.openWorkspace");
  expect(openCall).toBeDefined();
  expect((openCall?.payload as Record<string, unknown> | undefined)?.permissionMode).toBe("bypass");
  expect(host.calls.some((c) => c.op === "session.send")).toBe(true);
  expect(host.acts.some((a) => a.type === "bind_chat_session" && a.tab_id === 42 && a.session_id === "sess-ws-1")).toBe(true);
  expect([...host.subscriptions.values()].some((s) => s.name === "session.watch")).toBe(true);

  host.clearActs();
  await host.emitSub(app, "session.watch", {
    kind: "state",
    session: baseSession,
    title: "Upgrade Antigravity ACP",
    model: "gemini-4-neon",
    effort: "high",
    permissionMode: "acceptEdits",
    pendingPermissions: [{ requestId: "perm-1", tool: "run_command", summary: "cargo test -p vibevalley-runtime", input: '{"command":"cargo test"}' }],
    pendingInteractions: [
      {
        requestId: "interaction_01",
        question: "How should silent step_type=17 errors be reported?",
        options: [
          { id: "opt-err", label: "Surface as RunError", description: "Preserve context for retry" },
          { id: "opt-warn", label: "Warn only", warning: "May hide quota failures" },
        ],
        allowCustom: true,
      },
    ],
    tokens: { input: 76_000, cacheRead: 62_400, output: 6_800, reasoning: 2_000, contextUsed: 76_000, contextWindow: 200_000 },
  });
  const ws1Step1 = { seq: 1, revision: 1, time: 1_700_000_001_000, type: "user/message" as const, text: "Inspect acp.rs" };
  const ws1Step2 = { seq: 2, revision: 1, time: 1_700_000_002_000, type: "assistant/thinking" as const, text: "Checking ACP v2 handshake" };
  const ws1Step3 = {
    seq: 3,
    revision: 1,
    time: 1_700_000_003_000,
    type: "tool/call" as const,
    action: "edit_file" as const,
    actionText: "Edit",
    tool: "replace_file_content",
    text: "crates/runtime/src/oar/acp/mod.rs",
    input: JSON.stringify({ path: "crates/runtime/src/oar/acp/mod.rs", line: 136 }),
  };
  const ws1Step5 = { seq: 5, revision: 1, time: 1_700_000_005_000, type: "assistant/message" as const, text: "Updated ACP driver." };
  // The server folds result seq 4 into call 3 before it sends the chat.
  const ws1Merged3 = { ...ws1Step3, ok: true, output: "updated 42 lines" };
  const ws1Tel = {
    cachedRead: 62_400,
    uncachedInput: 13_600,
    totalInput: 76_000,
    output: 6_800,
    reasoning: 2_000,
    contextUsed: 76_000,
    contextWindow: 200_000,
    contextPct: 38,
    cacheHitPct: 82,
    turns: 1,
    toolCount: 1,
    hasData: true,
  };
  const ws1ToolEntry3 = {
    seq: 3,
    target: { path: "crates/runtime/src/oar/acp/mod.rs", line: 136, canDiff: true },
    details: {
      headline: "crates/runtime/src/oar/acp/mod.rs:136",
      formattedInput: JSON.stringify({ path: "crates/runtime/src/oar/acp/mod.rs", line: 136 }, null, 2),
      outputLines: 1,
    },
  };
  await host.emitSub(app, "session.watch", {
    kind: "history",
    session: "sess-ws-1",
    projection: {
      visibleSteps: [ws1Step1, ws1Step2, ws1Merged3, ws1Step5],
      feedItems: [
        { kind: "step", key: "s:1", step: ws1Step1, durationMs: 1_000, trailing: false },
        {
          kind: "activity",
          key: "g:2",
          steps: [
            { step: ws1Step2, durationMs: 1_000 },
            { step: ws1Merged3, durationMs: 2_000 },
          ],
          summary: {
            totalSteps: 2,
            thinkingCount: 1,
            readCount: 0,
            searchCount: 0,
            editCount: 1,
            commandCount: 0,
            otherToolCount: 0,
            totalTools: 1,
            runningCount: 0,
            failedCount: 0,
            startedAt: 1_700_000_002_000,
            durationMs: 3_000,
            editedFiles: [{ path: "crates/runtime/src/oar/acp/mod.rs", line: 136, canDiff: true }],
          },
          trailing: false,
        },
        { kind: "step", key: "s:5", step: ws1Step5, trailing: true },
      ],
      telemetry: ws1Tel,
      toolEntries: [ws1ToolEntry3],
    },
  });
  await host.pump(app);

  expect(host.acts.some((a) => a.type === "update_chat_tab")).toBe(false);
  expect(app.count("id:chat-header")).toBe(0);
  expect(app.count("id:chat-header-title")).toBe(0);
  // The permission mode is switched in the composer, not shown in a header.
  expect(app.count("id:chat-permission-mode")).toBe(1);
  expect(app.count("id:chat-cwd-chip")).toBe(0);

  // Completed thinking + edit cluster starts folded with an edited-file shortcut strip, then expands on demand.
  expect(app.count("id:chat-activity-g:2")).toBe(1);
  expect(app.count("id:chat-tool-3")).toBe(0);
  host.clearActs();
  await app.press(`label:${t("web.shell.chat.toolOpenFile")}`);
  await app.press(`label:${t("web.shell.chat.toolOpenDiff")}`);
  expect(host.acts).toContainEqual({ type: "open_file_adjacent", path: "crates/runtime/src/oar/acp/mod.rs", line: 136 });
  expect(host.acts).toContainEqual({ type: "open_diff_adjacent", path: "crates/runtime/src/oar/acp/mod.rs", staged: false });

  await app.press("id:chat-activity-toggle-g:2");
  await host.pump(app);
  expect(app.count("id:chat-thinking")).toBe(1);
  expect(app.count("id:chat-tool-3")).toBe(1);
  await app.press("id:chat-tool-toggle-3");
  await host.pump(app);
  expect(app.texts()).toContain(t("web.shell.chat.toolVerbEdit"));
  expect(app.texts()).toContain("path:");
  expect(app.texts()).toContain("crates/runtime/src/oar/acp/mod.rs");
  expect(app.texts()).toContain("updated 42 lines");

  // Failed tool calls auto-expand their input/output details immediately.
  const ws1Step6 = {
    seq: 6,
    revision: 1,
    time: 1_700_000_006_000,
    type: "tool/call" as const,
    action: "run_command" as const,
    actionText: "Run",
    tool: "run_command",
    text: "cargo test",
    input: JSON.stringify({ command: "cargo test -p vibevalley-runtime" }),
    output: "error: test failed",
    ok: false,
  };
  await host.emitSub(app, "session.watch", {
    kind: "event",
    session: "sess-ws-1",
    event: ws1Step6,
    delta: wholeDelta({
      visibleSteps: [ws1Step1, ws1Step2, ws1Merged3, ws1Step5, ws1Step6],
      feedItems: [
        { kind: "step", key: "s:1", step: ws1Step1, durationMs: 1_000, trailing: false },
        {
          kind: "activity",
          key: "g:2",
          steps: [
            { step: ws1Step2, durationMs: 1_000 },
            { step: ws1Merged3, durationMs: 2_000 },
          ],
          summary: {
            totalSteps: 2,
            thinkingCount: 1,
            readCount: 0,
            searchCount: 0,
            editCount: 1,
            commandCount: 0,
            otherToolCount: 0,
            totalTools: 1,
            runningCount: 0,
            failedCount: 0,
            startedAt: 1_700_000_002_000,
            durationMs: 3_000,
            editedFiles: [{ path: "crates/runtime/src/oar/acp/mod.rs", line: 136, canDiff: true }],
          },
          trailing: false,
        },
        { kind: "step", key: "s:5", step: ws1Step5, durationMs: 1_000, trailing: false },
        { kind: "step", key: "s:6", step: ws1Step6, trailing: true },
      ],
      telemetry: { ...ws1Tel, toolCount: 2 },
      toolEntries: [
        ws1ToolEntry3,
        {
          seq: 6,
          details: { headline: "$ cargo test -p vibevalley-runtime", formattedInput: "$ cargo test -p vibevalley-runtime", outputLines: 1 },
        },
      ],
    }),
  });
  await host.pump(app);
  expect(app.count("id:chat-tool-6")).toBe(1);
  expect(app.texts()).toContain("$ cargo test -p vibevalley-runtime");
  expect(app.texts()).toContain("error: test failed");

  expect(app.count("id:chat-permission-perm-1")).toBe(1);
  expect(app.count("id:chat-interaction-interaction_01")).toBe(1);

  host.clearCalls();
  await app.press("id:chat-permission-once-perm-1");
  await host.pump(app);
  expect(host.calls).toContainEqual({
    op: "session.respondPermission",
    payload: { id: "sess-ws-1", requestId: "perm-1", decision: "allowOnce" },
  });

  await app.type("id:chat-interaction-custom-interaction_01", "Retry once on 429");
  await app.press("id:chat-interaction-confirm-interaction_01");
  await host.pump(app);
  expect(host.calls).toContainEqual({
    op: "session.respondInteraction",
    payload: { id: "sess-ws-1", requestId: "interaction_01", text: "Retry once on 429" },
  });
  expect(app.count("id:chat-interaction-interaction_01")).toBe(0);

  expect(app.count("id:chat-steering-banner")).toBe(0);
  expect(app.texts()).not.toContain("你");
  expect(app.texts()).not.toContain("You");
  expect(app.count("id:chat-composer-card")).toBe(1);
  expect(app.count("id:chat-composer-attachments")).toBe(0);
  host.clearCalls();
  await app.press("id:chat-thought-level");
  expect(app.count("id:chat-thought-level-xhigh")).toBe(1);
  await app.press("id:chat-thought-level-xhigh");
  await host.pump(app);
  expect(host.calls).toContainEqual({ op: "session.setConfig", payload: { id: "sess-ws-1", effort: "xhigh" } });

  await app.press("id:chat-attach-file");
  await host.pump(app);
  expect(app.count("id:chat-composer-attachments")).toBe(1);
  expect(app.count("id:chat-attachment-main.rs")).toBe(1);

  await app.type("id:chat-composer-input", "Keep diff minimal");
  await app.press("id:chat-send");
  await host.pump(app);
  const keptSend = host.calls.find((c) => c.op === "session.send" && (c.payload as { text?: string }).text === "Keep diff minimal")?.payload as
    | { sendKey?: string }
    | undefined;
  expect(keptSend).toEqual({
    id: "sess-ws-1",
    text: "Keep diff minimal",
    sendKey: keptSend?.sendKey,
    contextFiles: [{ path: "/work/vibevalley/src/main.rs" }],
  });
  expect(keptSend?.sendKey).toBeTruthy();
  expect(app.count("id:chat-composer-attachments")).toBe(0);

  expect(app.count("id:chat-telemetry-drawer")).toBe(0);
  expect(app.count("id:chat-telemetry-toggle")).toBe(1);
  expect(app.texts()).not.toContain(t("web.shell.chat.telemetryDetails"));
  await app.press("id:chat-telemetry-toggle");
  await host.pump(app);
  expect(app.count("id:chat-telemetry-drawer")).toBe(1);
  expect(app.texts()).toContain(t("web.shell.chat.telemetryCacheTitle"));
  expect(app.texts()).toContain(t("web.shell.chat.telemetryQuota", { pct: 74 }));
  expect(app.texts()).toContain("5h window");
  await app.keyboard.press("escape");
  await host.pump(app);
  expect(app.count("id:chat-telemetry-drawer")).toBe(0);
  await app.press("id:chat-telemetry-toggle");
  await host.pump(app);
  expect(app.count("id:chat-telemetry-drawer")).toBe(1);
  await app.press("id:chat-telemetry-toggle");
  await host.pump(app);
  expect(app.count("id:chat-telemetry-drawer")).toBe(0);

  // Composer shortcuts: Cmd+/ toggles model popover, Cmd+Shift+E cycles effort, Cmd+L focuses, Cmd+U attaches, Cmd+Enter sends.
  expect(app.count("id:chat-model-popover")).toBe(0);
  await app.keyboard.press("cmd+/");
  await host.pump(app);
  expect(app.count("id:chat-model-popover")).toBe(1);
  await app.keyboard.press("cmd+/");
  await app.waitUntil(() => app.count("id:chat-model-popover") === 0);
  expect(app.count("id:chat-model-popover")).toBe(0);

  host.clearCalls();
  await app.keyboard.press("cmd+shift+e");
  await host.pump(app);
  expect(host.calls.some((c) => c.op === "session.setConfig" && typeof (c.payload as { effort?: string }).effort === "string")).toBe(true);

  await app.keyboard.press("cmd+l");
  await host.pump(app);
  await app.keyboard.press("cmd+u");
  await host.pump(app);
  expect(app.count("id:chat-attachment-main.rs")).toBe(1);

  host.clearCalls();
  await app.type("id:chat-composer-input", "alpha beta gamma");
  await host.pump(app);
  // Ctrl+W deletes previous word ("gamma"), Ctrl+A jumps to line start, Ctrl+D deletes 'a', Ctrl+E jumps to end, Ctrl+H deletes trailing space.
  await app.keyboard.press("ctrl+w");
  await host.pump(app);
  expect(app.value("id:chat-composer-input")).toBe("alpha beta ");
  await app.keyboard.press("ctrl+a");
  await app.keyboard.press("ctrl+d");
  await host.pump(app);
  expect(app.value("id:chat-composer-input")).toBe("lpha beta ");
  await app.keyboard.press("ctrl+e");
  await app.keyboard.press("ctrl+h");
  await host.pump(app);
  expect(app.value("id:chat-composer-input")).toBe("lpha beta");
  // Ctrl+A + Ctrl+F + Ctrl+K kills from index 1 to line end, leaving "l"; Ctrl+U clears to line start.
  await app.keyboard.press("ctrl+a");
  await app.keyboard.press("ctrl+f");
  await app.keyboard.press("ctrl+k");
  await host.pump(app);
  expect(app.value("id:chat-composer-input")).toBe("l");
  await app.keyboard.press("ctrl+u");
  await host.pump(app);
  expect(app.value("id:chat-composer-input")).toBe("");

  await app.type("id:chat-composer-input", "Send via mod enter");
  await app.keyboard.press("cmd+enter");
  await host.pump(app);
  expect(host.calls.some((c) => c.op === "session.send" && (c.payload as { text?: string }).text === "Send via mod enter")).toBe(true);
  expect(app.count("id:chat-composer-attachments")).toBe(0);

  // ChatPane is now purely the primary Chat UI (no duplicate 2nd topbar; Trajectory/Diff/Files/Terminal live in the unified Shell header + right companion pane).
  expect(app.count("id:chat-view-tabs")).toBe(0);

  const freshHost = workspaceHost({ view: "workspace-chat", tabId: 43, runtime: "antigravity", cwd: "/work/vibevalley" }, { "runtime.list": [] });
  const freshApp = await open("../ShellApp.story.tsx", { width: 400, height: 760, colorScheme: "light", platform: "macos", host: freshHost.options });
  await freshHost.pump(freshApp);
  expect(freshApp.count("id:chat-view-tabs")).toBe(0);
  expect(freshApp.count("id:chat-telemetry-toggle")).toBe(0);
  expect(freshApp.count("id:chat-swarm-pill")).toBe(0);
  expect(freshApp.count("id:chat-header")).toBe(0);
});

test("workspace SwarmPanel hides pill when absent, switches Overview/Roster/Board tabs, filters board, and loads child transcripts", async () => {
  const baseSession = {
    id: "sess-swarm-1",
    controller: "user" as const,
    name: "Antigravity",
    runtime: "antigravity",
    brief: "Swarm run",
    cwd: "/work/vibevalley",
    policy: { kind: "directCwd" as const, repo: "vibevalley", permissionMode: "acceptEdits" as const },
    bindings: [],
    hiredAt: 1_700_000_000_000,
    runs: 1,
    phase: { _tag: "working" as const, since: 1_700_000_000_000, doing: { action: "thinking" as const, label: "Coordinating" } },
  };
  const host = workspaceHost(
    { view: "workspace-chat", tabId: 50, sessionId: "sess-swarm-1", runtime: "antigravity", cwd: "/work/vibevalley" },
    {
      "runtime.list": [],
      "session.childTranscript": {
        conversationId: "conv-worker-1",
        steps: [
          {
            stepIndex: 1,
            source: "transcript",
            kind: "planner",
            model: "gemini-4-neon",
            thinking: "Reading swarm files",
            content: "Implemented antigravity_swarm.rs reader.",
            toolCalls: [{ name: "edit_file", args: "antigravity_swarm.rs" }],
            inputTokens: 4_200,
            outputTokens: 640,
          },
        ],
      },
    },
    ["session.childTranscript"],
  );

  const app = await open("../ShellApp.story.tsx", {
    width: 820,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: 1_700_000_000_000 },
    host: host.options,
  });
  const clock = app.clock;
  if (!clock) throw new Error("SwarmPanel test requires a manual virtual clock");
  await host.pump(app);

  await host.emitSub(app, "session.watch", {
    kind: "state",
    session: baseSession,
    permissionMode: "acceptEdits",
    pendingPermissions: [],
    pendingInteractions: [],
  });
  expect(app.count("id:chat-swarm-pill")).toBe(0);

  await host.emitSub(app, "session.watch", {
    kind: "state",
    session: baseSession,
    permissionMode: "acceptEdits",
    pendingPermissions: [],
    pendingInteractions: [],
    swarm: {
      swarmId: "swarm-1",
      title: "Antigravity Swarm V1",
      workingCount: 1,
      activeCount: 3,
      members: [
        {
          name: "coordinator",
          conversationId: "conv-coord",
          role: "coordinator",
          state: "waiting",
          wakeMode: "mentions",
          waitSince: 2,
          model: "gemini-4-neon",
        },
        {
          name: "content-hub",
          conversationId: "conv-worker-1",
          role: "worker",
          state: "working",
          model: "gemini-4-neon",
          workspaceMode: "inherit",
          task: "Build antigravity_swarm.rs",
        },
        { name: "verifier", conversationId: "conv-worker-2", role: "worker", state: "stopped", model: "gemini-4-neon" },
      ],
      overview: {
        goalTitle: "Ship Antigravity Swarm V1",
        goalLine: "OAR + Protocol + Workspace ChatUI",
        threads: [{ id: "t1", title: "Runtime & UI", goal: "Read-only swarm state", members: ["content-hub", "verifier"] }],
        tasks: { "content-hub": "Implement bounded sidecar reader", verifier: "Live GPUI verification" },
      },
      messages: [
        { seq: 1, agent: "coordinator", text: "@content-hub Implement sidecar reader for #171", time: "2026-11-22 13:50:00", kind: "brief" },
        { seq: 2, agent: "content-hub", text: "@coordinator [done] Reader ready per @all", time: "2026-11-22 13:51:00" },
      ],
      totalMessages: 2,
    },
  });

  expect(app.count("id:chat-swarm-pill")).toBe(1);
  expect(app.texts()).toContain("Swarm · 1/3");
  // SwarmPanel auto-opens when a swarm first becomes active; toggling the pill collapses and re-opens it.
  expect(app.count("id:chat-swarm-panel")).toBe(1);

  await app.press("id:chat-swarm-pill");
  expect(app.count("id:chat-swarm-panel")).toBe(0);

  await app.press("id:chat-swarm-pill");
  expect(app.count("id:chat-swarm-panel")).toBe(1);
  expect(app.count("id:swarm-overview")).toBe(1);
  expect(app.texts()).toContain("Ship Antigravity Swarm V1");
  expect(app.count("id:swarm-thread-t1")).toBe(1);

  await app.press("id:swarm-tab-board");
  expect(app.count("id:swarm-board")).toBe(1);
  expect(app.count("id:swarm-msg-1")).toBe(1);
  expect(app.count("id:swarm-msg-2")).toBe(1);

  await app.press("id:swarm-board-filter-content-hub");
  expect(app.count("id:swarm-msg-1")).toBe(0);
  expect(app.count("id:swarm-msg-2")).toBe(1);

  await app.press("id:swarm-msg-agent-2");
  expect(app.count("id:swarm-roster")).toBe(1);
  expect(host.calls).toContainEqual({
    op: "session.childTranscript",
    payload: { id: "sess-swarm-1", conversationId: "conv-worker-1", limit: 25 },
  });
  expect(app.count("id:swarm-transcript-skeleton")).toBe(0);
  await clock.fastForward(160);
  await host.pump(app);
  expect(app.count("id:swarm-transcript-skeleton")).toBe(1);

  await host.releaseDeferred(app);
  expect(app.count("id:swarm-transcript-skeleton")).toBe(0);
  expect(app.count("id:swarm-transcript-step-1")).toBe(1);
  expect(app.texts()).toContain("Implemented antigravity_swarm.rs reader.");
});

test("workspace skeletons: 150ms anti-flash gate suppresses fast loads and renders delayed FileTree, GitPanel, and Palette skeletons", async () => {
  const host = workspaceHost({ view: "workspace-files" });
  const app = await open("../ShellApp.story.tsx", {
    width: 320,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: 1_700_000_000_000 },
    host: host.options,
  });
  const clock = app.clock;
  if (!clock) throw new Error("skeleton anti-flash test requires a manual virtual clock");
  await host.pump(app);

  await host.pushFrame(app, "rail", { panel: "files", projects: [] });
  await host.pushFrame(app, "files", { root: "/work/app", name: "app", items: [], loading: true });
  expect(app.count("id:file-tree-skeleton")).toBe(0);
  expect(app.texts()).not.toContain(t("web.shell.fileTree.loading"));
  await clock.fastForward(80);
  await host.pump(app);
  expect(app.count("id:file-tree-skeleton")).toBe(0);

  await host.pushFrame(app, "files", {
    root: "/work/app",
    name: "app",
    expanded: ["/work/app/src"],
    items: [
      {
        id: "/work/app/src",
        label: "src",
        tone: "clean",
        children: [{ id: "/work/app/src/__loading", label: "…", tone: "placeholder", loading: true }],
      },
    ],
  } satisfies FilesFrame);
  await clock.fastForward(200);
  await host.pump(app);
  expect(app.count("id:file-tree-skeleton")).toBe(0);
  expect(app.count("id:file-tree-row-skeleton")).toBe(1);
  expect(app.texts()).not.toContain("…");

  await host.pushFrame(app, "files", { root: "/work/app", name: "app", items: [], loading: true });
  await clock.fastForward(100);
  await host.pump(app);
  expect(app.count("id:file-tree-skeleton")).toBe(0);
  await clock.fastForward(60);
  await host.pump(app);
  expect(app.count("id:file-tree-skeleton")).toBe(1);

  await host.pushFrame(app, "rail", { panel: "git", projects: [] });
  await host.pushFrame(app, "git", { repo: false, busy: true });
  expect(app.count("id:git-panel-skeleton")).toBe(0);
  expect(app.texts()).not.toContain(t("web.shell.git.loading"));
  await clock.fastForward(160);
  await host.pump(app);
  expect(app.count("id:git-panel-skeleton")).toBe(1);
  await host.pushFrame(app, "git", { repo: false, busy: false });
  expect(app.count("id:git-panel-skeleton")).toBe(0);
  expect(app.texts()).toContain(t("web.shell.git.notRepo"));

  const palHost = workspaceHost({ view: "palette" });
  const pal = await open("../ShellApp.story.tsx", {
    width: 640,
    height: 420,
    colorScheme: "light",
    platform: "macos",
    clock: { time: 1_700_000_000_000 },
    host: palHost.options,
  });
  const palClock = pal.clock;
  if (!palClock) throw new Error("palette skeleton test requires a manual virtual clock");
  await palHost.pump(pal);
  await palHost.pushFrame(pal, "palette", { mode: "search", query: "foo", loading: true, items: [] });
  expect(pal.count("id:palette-skeleton")).toBe(0);
  expect(pal.texts()).not.toContain(t("web.shell.palette.empty.search"));
  await palClock.fastForward(160);
  await palHost.pump(pal);
  expect(pal.count("id:palette-skeleton")).toBe(1);
  await palHost.pushFrame(pal, "palette", {
    mode: "search",
    query: "foo",
    loading: false,
    items: [{ id: "m1", label: "foo.ts", detail: "src", ranges: [] }],
  });
  expect(pal.count("id:palette-skeleton")).toBe(0);
});

test("regression: ChatPane hides thought level and omits effort for Orchestrator (Neon) with empty effortLevels", async () => {
  const baseSession = {
    id: "sess-orch-1",
    controller: "user" as const,
    name: "Antigravity",
    runtime: "antigravity",
    brief: "Orchestrator chat",
    cwd: "/work/vibevalley",
    policy: { kind: "directCwd" as const, repo: "vibevalley", permissionMode: "acceptEdits" as const },
    bindings: [],
    hiredAt: 1_700_000_000_000,
    runs: 1,
    phase: { _tag: "resting" as const },
  };
  const host = workspaceHost(
    { view: "workspace-chat", tabId: 44, runtime: "antigravity", cwd: "/work/vibevalley", repo: "vibevalley" },
    {
      "runtime.list": [
        {
          id: "antigravity",
          preset: {
            id: "antigravity",
            label: "Antigravity",
            blurb: "ACP",
            look: { species: null, outfit: null, orchestrator: null, build: "biped", head: "rounded", body: "blue", trim: "navy", hat: "slate", eye: "ink" },
          },
          support: { steer: true, refused: {}, capabilities: ["listModels"], inProcess: false, inSessionConfig: true },
          installation: { status: "available", via: "executable", command: "agy", version: "1.5.14" },
          models: [
            { id: "gemini-4-neon", name: "Gemini 4 Neon", effortLevels: ["low", "medium", "high", "xhigh"], defaultEffort: "high", isDefault: true },
            { id: "gemini-pro-orchestrator-neon", name: "Orchestrator (Neon)", effortLevels: [], isDefault: false },
          ],
          usage: null,
          skills: null,
          mcpServers: null,
          tools: null,
          settings: { enabled: true, binPath: "", defaultModel: "gemini-4-neon", defaultEffort: "high", env: {} },
          stop: "ok",
          checkedAt: 1_700_000_000_000,
        },
      ] satisfies RuntimeInfo[],
      "session.openWorkspace": {
        id: "sess-orch-1",
        session: baseSession,
        model: "gemini-pro-orchestrator-neon",
        permissionMode: "acceptEdits",
      },
      "session.send": baseSession,
      "session.setConfig": {
        id: "sess-orch-1",
        session: baseSession,
        model: "gemini-4-neon",
        permissionMode: "acceptEdits",
      },
    },
  );

  const app = await open("../ShellApp.story.tsx", { width: 820, height: 760, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  expect(app.count("id:chat-thought-level")).toBe(1);

  await app.press("id:chat-model-select");
  await app.press("id:chat-model-option-gemini-pro-orchestrator-neon");
  await host.pump(app);
  expect(app.count("id:chat-thought-level")).toBe(0);

  host.clearCalls();
  await app.type("id:chat-composer-input", "Plan the rollout");
  await app.press("id:chat-send");
  await host.pump(app);

  const openCall = host.calls.find((c) => c.op === "session.openWorkspace");
  expect(openCall).toBeDefined();
  const payload = openCall?.payload as Record<string, unknown>;
  expect(payload.model).toBe("gemini-pro-orchestrator-neon");
  expect("effort" in payload).toBe(false);
  expect(app.count("id:chat-thought-level")).toBe(0);

  host.clearCalls();
  await app.press("id:chat-model-select");
  await app.press("id:chat-model-option-gemini-4-neon");
  await host.pump(app);
  expect(app.count("id:chat-thought-level")).toBe(1);
  expect(host.calls).toContainEqual({ op: "session.setConfig", payload: { id: "sess-orch-1", model: "gemini-4-neon" } });
});

test("regression: FileTree stays mounted across rail and files frame updates without losing open state", async () => {
  const host = workspaceHost({ view: "workspace-files" });
  const app = await open("../ShellApp.story.tsx", {
    width: 320,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: 1_700_000_000_000 },
    host: host.options,
  });
  await host.pump(app);

  await host.pushFrame(app, "rail", {
    panel: "files",
    projects: [{ id: 1, name: "app", path: "/work/app", initials: "AP", active: true, attention: false, terminals: 0, tabs: [] }],
  });
  await host.pushFrame(app, "files", {
    root: "/work/app",
    name: "app",
    expanded: ["/work/app/src"],
    selected: "/work/app/src/index.ts",
    items: [
      {
        id: "/work/app/src",
        label: "src",
        tone: "dirty",
        children: [{ id: "/work/app/src/index.ts", label: "index.ts", tone: "modified" }],
      },
      { id: "/work/app/lib", label: "lib", tone: "clean", children: [{ id: "/work/app/lib/__loading", label: "…", tone: "placeholder" }] },
    ],
  } satisfies FilesFrame);

  expect(app.texts()).toContain("index.ts");
  await app.rightClick("text:index.ts");
  expect(app.shows(`text:${t("web.shell.fileTree.copyRelPath")}`)).toBe(true);

  // Rail updates while panel stays "files" must keep FileTree and its open context menu mounted.
  await host.pushFrame(app, "rail", {
    panel: "files",
    projects: [
      {
        id: 1,
        name: "app",
        path: "/work/app",
        initials: "AP",
        active: true,
        attention: true,
        terminals: 1,
        tabs: [{ id: 7, title: "zsh", active: true, kind: "terminal", running: true, runningState: "working" }],
      },
    ],
  });
  expect(app.shows(`text:${t("web.shell.fileTree.copyRelPath")}`)).toBe(true);
  expect(app.count("id:file-tree-skeleton")).toBe(0);

  // Expanding another folder pushes a new files frame; Tree stays mounted and displays both expanded folders.
  await host.pushFrame(app, "files", {
    root: "/work/app",
    name: "app",
    expanded: ["/work/app/src", "/work/app/lib"],
    selected: "/work/app/src/index.ts",
    items: [
      {
        id: "/work/app/src",
        label: "src",
        tone: "dirty",
        children: [{ id: "/work/app/src/index.ts", label: "index.ts", tone: "modified" }],
      },
      {
        id: "/work/app/lib",
        label: "lib",
        tone: "clean",
        children: [{ id: "/work/app/lib/helper.ts", label: "helper.ts", tone: "added" }],
      },
    ],
  } satisfies FilesFrame);
  expect(app.texts()).toContain("index.ts");
  expect(app.texts()).toContain("helper.ts");
  expect(app.count("id:file-tree-skeleton")).toBe(0);
});

test("regression: GitPanel preserves commit draft across rail and git frame updates and auto-clears notices", async () => {
  const host = workspaceHost({ view: "workspace-files" });
  const app = await open("../ShellApp.story.tsx", {
    width: 340,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: 1_700_000_000_000 },
    host: host.options,
  });
  const clock = app.clock;
  if (!clock) throw new Error("GitPanel reactivity test requires a manual virtual clock");
  await host.pump(app);

  const baseGit: GitFrame = {
    repo: true,
    busy: false,
    branch: "main",
    ahead: 0,
    behind: 0,
    conflicts: [],
    staged: [{ path: "src/staged.rs", code: "M", tone: "modified" }],
    changes: [{ path: "src/dirty.rs", code: "M", tone: "modified" }],
    branches: [{ name: "main", head: true, upstream: "origin/main" }],
    log: [],
  };
  await host.pushFrame(app, "rail", {
    panel: "git",
    projects: [{ id: 1, name: "app", path: "/work/app", initials: "AP", active: true, attention: false, terminals: 0, tabs: [] }],
  });
  await host.pushFrame(app, "git", baseGit);

  await app.type(`text:${t("web.shell.git.commitPlaceholder")}`, "Keep draft across frames");

  // Push both rail and git frame updates while panel stays "git"; GitPanel and its commit draft must survive.
  await host.pushFrame(app, "rail", {
    panel: "git",
    projects: [
      {
        id: 1,
        name: "app",
        path: "/work/app",
        initials: "AP",
        active: true,
        attention: true,
        terminals: 1,
        tabs: [{ id: 8, title: "zsh", active: true, kind: "terminal", running: true, runningState: "working" }],
      },
    ],
  });
  await host.pushFrame(app, "git", {
    ...baseGit,
    changes: [
      { path: "src/dirty.rs", code: "M", tone: "modified" },
      { path: "src/extra.rs", code: "A", tone: "added" },
    ],
  } satisfies GitFrame);
  expect(app.texts()).toContain("extra.rs");

  host.clearActs();
  await app.press(`text:${t("web.shell.git.commitStaged", { count: 1 })}`);
  expect(host.acts).toContainEqual({ type: "commit", message: "Keep draft across frames" });

  // Commit completion shows notice and auto-clears after 2500ms (proves timer effect is not self-cancelling).
  await host.pushFrame(app, "git", { ...baseGit, busy: true } satisfies GitFrame);
  await host.pushFrame(app, "git", { ...baseGit, busy: false, staged: [] } satisfies GitFrame);
  expect(app.texts()).toContain(t("web.shell.git.commitSuccess"));

  await clock.fastForward(2600);
  await host.pump(app);
  expect(app.texts()).not.toContain(t("web.shell.git.commitSuccess"));
});

test("regression: ChatPane sends optimistically before session.openWorkspace settles, survives empty history, and rolls back on failure", async () => {
  const baseSession = {
    id: "sess-opt-1",
    controller: "user" as const,
    name: "Antigravity",
    runtime: "antigravity",
    brief: "Optimistic chat",
    cwd: "/work/vibevalley",
    policy: { kind: "directCwd" as const, repo: "vibevalley", permissionMode: "acceptEdits" as const },
    bindings: [],
    hiredAt: 1_700_000_000_000,
    runs: 1,
    phase: { _tag: "working" as const, since: 1_700_000_000_000, doing: { action: "thinking" as const, label: "Working" } },
  };
  const host = workspaceHost(
    { view: "workspace-chat", tabId: 60, runtime: "antigravity", cwd: "/work/vibevalley", repo: "vibevalley" },
    {
      "runtime.list": [],
      "session.openWorkspace": {
        id: "sess-opt-1",
        session: baseSession,
        permissionMode: "acceptEdits",
      },
      "session.send": baseSession,
    },
    ["session.openWorkspace", "session.send"],
  );

  const app = await open("../ShellApp.story.tsx", { width: 820, height: 760, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  await app.type("id:chat-composer-input", "Optimistic check");
  await app.press("id:chat-send");

  expect(app.value("id:chat-composer-input")).toBe("");
  expect(app.count("id:chat-step--1")).toBe(1);
  expect(app.texts()).toContain("Optimistic check");

  await host.releaseDeferred(app, "session.openWorkspace");
  await host.emitSub(app, "session.watch", {
    kind: "history",
    projection: EMPTY_CHAT,
    session: "sess-opt-1",
  });
  expect(app.count("id:chat-step--1")).toBe(1);
  expect(app.texts()).toContain("Optimistic check");

  await host.releaseDeferred(app, "session.send");
  const sent = host.calls.find((c) => c.op === "session.send")?.payload as { sendKey?: string } | undefined;
  expect(sent?.sendKey).toBeTruthy();
  // The same words with another key are someone else's message, not this placeholder's echo.
  const otherEv = { seq: 1, revision: 1, time: 1_700_000_000_900, type: "user/message" as const, text: "Optimistic check", sendKey: "another" };
  await host.emitSub(app, "session.watch", { kind: "event", session: "sess-opt-1", event: otherEv, delta: wholeDelta(EMPTY_CHAT) });
  expect(app.count("id:chat-step--1")).toBe(1);
  const optEv = { seq: 2, revision: 1, time: 1_700_000_001_000, type: "user/message" as const, text: "Optimistic check", sendKey: sent?.sendKey };
  await host.emitSub(app, "session.watch", {
    kind: "event",
    session: "sess-opt-1",
    event: optEv,
    delta: wholeDelta({
      visibleSteps: [optEv],
      feedItems: [{ kind: "step", key: "s:2", step: optEv, trailing: true }],
      telemetry: {
        cachedRead: 0,
        uncachedInput: 0,
        totalInput: 0,
        output: 0,
        reasoning: 0,
        contextUsed: 0,
        contextWindow: 200_000,
        contextPct: 0,
        cacheHitPct: 0,
        turns: 1,
        toolCount: 0,
        hasData: false,
      },
      toolEntries: [],
    }),
  });
  expect(app.count("id:chat-step--1")).toBe(0);
  expect(app.count("id:chat-step-2")).toBe(1);

  const failHost = workspaceHost(
    { view: "workspace-chat", tabId: 61, runtime: "antigravity", cwd: "/work/vibevalley" },
    {
      "runtime.list": [],
      "session.openWorkspace": null,
    },
    ["session.openWorkspace"],
  );
  const failApp = await open("../ShellApp.story.tsx", { width: 820, height: 760, colorScheme: "light", platform: "macos", host: failHost.options });
  await failHost.pump(failApp);

  await failApp.type("id:chat-composer-input", "Should restore");
  await failApp.press("id:chat-send");
  expect(failApp.value("id:chat-composer-input")).toBe("");
  expect(failApp.count("id:chat-step--1")).toBe(1);

  await failHost.releaseDeferred(failApp, "session.openWorkspace");
  expect(failApp.count("id:chat-step--1")).toBe(0);
  expect(failApp.value("id:chat-composer-input")).toBe("Should restore");
  expect(failApp.count("id:chat-error")).toBe(1);
});

test("workspace ChatPane opens RichPreviewModal when clicking inline mermaid preview", async () => {
  const baseSession = {
    id: "sess-mermaid-1",
    controller: "user" as const,
    name: "Antigravity",
    runtime: "antigravity",
    brief: "Diagram chat",
    cwd: "/work/vibevalley",
    policy: { kind: "directCwd" as const, repo: "vibevalley", permissionMode: "acceptEdits" as const },
    bindings: [],
    hiredAt: 1_700_000_000_000,
    runs: 1,
    phase: { _tag: "resting" as const },
  };
  const host = workspaceHost(
    { view: "workspace-chat", tabId: 70, sessionId: "sess-mermaid-1", runtime: "antigravity", cwd: "/work/vibevalley" },
    { "runtime.list": [] },
  );
  const app = await open("../ShellApp.story.tsx", { width: 820, height: 760, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  await host.emitSub(app, "session.watch", {
    kind: "state",
    session: baseSession,
    permissionMode: "acceptEdits",
    pendingPermissions: [],
    pendingInteractions: [],
  });
  const mermaidStep = {
    seq: 1,
    revision: 1,
    time: 1_700_000_001_000,
    type: "assistant/message" as const,
    text: "Architecture:\n\n```mermaid\nflowchart TD\n  UI --> Modal\n```\n",
  };
  await host.emitSub(app, "session.watch", {
    kind: "history",
    session: "sess-mermaid-1",
    projection: {
      visibleSteps: [mermaidStep],
      feedItems: [{ kind: "step", key: "s:1", step: mermaidStep, trailing: true }],
      telemetry: {
        cachedRead: 0,
        uncachedInput: 0,
        totalInput: 0,
        output: 0,
        reasoning: 0,
        contextUsed: 0,
        contextWindow: 200_000,
        contextPct: 0,
        cacheHitPct: 0,
        turns: 0,
        toolCount: 0,
        hasData: false,
      },
      toolEntries: [],
    },
  });
  await host.pump(app);
  await app.waitFor("id:chat-step-1 >> id:diagram-expand");

  expect(app.count("id:chat-step-1 >> id:diagram-expand")).toBe(1);
  expect(app.count("id:rich-preview-modal")).toBe(0);

  await app.press("id:chat-step-1 >> id:diagram-expand");
  expect(app.count("id:rich-preview-modal")).toBe(1);
  expect(app.texts()).toContain("100%");

  await app.press("id:rich-preview-tab-source");
  expect(app.count("id:rich-preview-source-pane")).toBe(1);
  expect(app.count("id:rich-preview-modal >> id:code-block")).toBe(1);

  await app.press("id:rich-preview-close");
  expect(app.count("id:rich-preview-modal")).toBe(0);
});

test("workspace ChatPane shows collapsed activity latest command, ticks elapsed time live, and renders update_steps todo progress panel", async () => {
  const start = 1_700_000_000_000;
  const workingSession = {
    id: "sess-live-1",
    controller: "user" as const,
    name: "Antigravity",
    runtime: "antigravity",
    brief: "Live progress",
    cwd: "/work/vibevalley",
    policy: { kind: "directCwd" as const, repo: "vibevalley", permissionMode: "acceptEdits" as const },
    bindings: [],
    hiredAt: start,
    runs: 1,
    phase: { _tag: "working" as const, since: start, doing: { action: "run_command" as const, label: "Running" } },
  };
  const host = workspaceHost(
    { view: "workspace-chat", tabId: 80, sessionId: "sess-live-1", runtime: "antigravity", cwd: "/work/vibevalley" },
    { "runtime.list": [] },
  );
  const app = await open("../ShellApp.story.tsx", {
    width: 820,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    clock: { time: start },
    host: host.options,
  });
  const clock = app.clock;
  if (!clock) throw new Error("live activity timer test requires a manual virtual clock");
  await host.pump(app);

  await host.emitSub(app, "session.watch", {
    kind: "state",
    session: workingSession,
    permissionMode: "acceptEdits",
    pendingPermissions: [],
    pendingInteractions: [],
  });
  const liveStep1 = { seq: 1, revision: 1, time: start, type: "user/message" as const, text: "Run checks and track steps" };
  const liveStep2 = { seq: 2, revision: 1, time: start + 1_000, type: "assistant/thinking" as const, text: "Preparing verification" };
  const liveStep3 = {
    seq: 3,
    revision: 1,
    time: start + 2_000,
    type: "tool/call" as const,
    action: "other" as const,
    tool: "update_steps",
    text: "update_steps",
    input: JSON.stringify({
      steps: [
        { status: "done", title: "Simplify Content Hub" },
        { status: "in_progress", title: "Upgrade Chat UI" },
        { status: "pending", title: "Capture screenshots" },
      ],
      kind: "other",
    }),
    ok: true,
  };
  const liveStep4 = {
    seq: 4,
    revision: 1,
    time: start + 3_000,
    type: "tool/call" as const,
    action: "run_command" as const,
    tool: "run_command",
    text: "vp run mac:check",
    input: JSON.stringify({ command: "vp run mac:check" }),
  };
  const todoInit = {
    seq: 3,
    steps: [
      { title: "Simplify Content Hub", status: "done" as const },
      { title: "Upgrade Chat UI", status: "in_progress" as const },
      { title: "Capture screenshots", status: "pending" as const },
    ],
    doneCount: 1,
    inProgressCount: 1,
    failedCount: 0,
    totalCount: 3,
    activeStep: { title: "Upgrade Chat UI", status: "in_progress" as const },
  };
  const liveToolEntry3 = {
    seq: 3,
    details: { headline: "1/3 · Upgrade Chat UI", formattedInput: liveStep3.input, outputLines: 0 },
    todo: todoInit,
  };
  const liveToolEntry4 = {
    seq: 4,
    details: { headline: "$ vp run mac:check", formattedInput: "$ vp run mac:check", outputLines: 0 },
  };
  const liveTel = {
    cachedRead: 0,
    uncachedInput: 0,
    totalInput: 0,
    output: 0,
    reasoning: 0,
    contextUsed: 0,
    contextWindow: 200_000,
    contextPct: 0,
    cacheHitPct: 0,
    turns: 1,
    toolCount: 2,
    hasData: false,
  };
  await host.emitSub(app, "session.watch", {
    kind: "history",
    session: "sess-live-1",
    projection: {
      visibleSteps: [liveStep1, liveStep2, liveStep3, liveStep4],
      feedItems: [
        { kind: "step", key: "s:1", step: liveStep1, durationMs: 1_000, trailing: false },
        {
          kind: "activity",
          key: "g:2",
          steps: [{ step: liveStep2, durationMs: 1_000 }, { step: liveStep3, durationMs: 1_000 }, { step: liveStep4 }],
          summary: {
            totalSteps: 3,
            thinkingCount: 1,
            readCount: 0,
            searchCount: 0,
            editCount: 0,
            commandCount: 1,
            otherToolCount: 1,
            totalTools: 2,
            runningCount: 1,
            failedCount: 0,
            startedAt: start + 1_000,
            durationMs: 2_000,
            editedFiles: [],
            latestCommand: { seq: 4, command: "vp run mac:check", running: true, failed: false },
          },
          trailing: true,
        },
      ],
      latestTodos: todoInit,
      telemetry: liveTel,
      toolEntries: [liveToolEntry3, liveToolEntry4],
    },
  });
  await host.pump(app);

  // User bubble omits "你" / "You".
  expect(app.texts()).toContain("Run checks and track steps");
  expect(app.texts()).not.toContain("你");
  expect(app.texts()).not.toContain("You");

  // Todo progress panel auto-expands with current fraction and steps.
  expect(app.count("id:chat-todo-panel")).toBe(1);
  expect(app.count("id:chat-todo-list")).toBe(1);
  expect(app.texts()).toContain("1/3");
  expect(app.texts()).toContain("Simplify Content Hub");
  expect(app.texts()).toContain("Upgrade Chat UI");
  expect(app.texts()).toContain("Capture screenshots");

  // Collapse the running activity cluster to reveal the latest executed command preview.
  await app.press("id:chat-activity-toggle-g:2");
  await host.pump(app);
  expect(app.count("id:chat-activity-latest-cmd-g:2")).toBe(1);
  expect(app.texts()).toContain("$ vp run mac:check");

  // Advance clock while active and verify the group timer updates live.
  await clock.fastForward(5_000);
  await host.pump(app);
  expect(app.texts()).toContain("4s");

  // Finish running command, push updated steps, and mark session resting -> timer stops ticking.
  const liveStep4Done = { ...liveStep4, ok: true, output: "checks ok" };
  const liveStep5 = { seq: 5, revision: 1, time: start + 5_000, type: "tool/result" as const, call: 4, ok: true, text: "", output: "checks ok" };
  const liveStep6 = {
    seq: 6,
    revision: 1,
    time: start + 6_000,
    type: "tool/call" as const,
    action: "other" as const,
    tool: "update_steps",
    text: "update_steps",
    input: JSON.stringify({
      steps: [
        { status: "done", title: "Simplify Content Hub" },
        { status: "done", title: "Upgrade Chat UI" },
        { status: "done", title: "Capture screenshots" },
      ],
    }),
    ok: true,
  };
  const todoDone = {
    seq: 6,
    steps: [
      { title: "Simplify Content Hub", status: "done" as const },
      { title: "Upgrade Chat UI", status: "done" as const },
      { title: "Capture screenshots", status: "done" as const },
    ],
    doneCount: 3,
    inProgressCount: 0,
    failedCount: 0,
    totalCount: 3,
  };
  const liveToolEntry4Done = {
    seq: 4,
    details: { headline: "$ vp run mac:check", formattedInput: "$ vp run mac:check", outputLines: 1 },
  };
  const liveToolEntry6 = {
    seq: 6,
    details: { headline: "3/3", formattedInput: liveStep6.input, outputLines: 0 },
    todo: todoDone,
  };
  await host.emitSub(app, "session.watch", {
    kind: "event",
    session: "sess-live-1",
    event: liveStep5,
    delta: wholeDelta({
      visibleSteps: [liveStep1, liveStep2, liveStep3, liveStep4Done],
      feedItems: [
        { kind: "step", key: "s:1", step: liveStep1, durationMs: 1_000, trailing: false },
        {
          kind: "activity",
          key: "g:2",
          steps: [{ step: liveStep2, durationMs: 1_000 }, { step: liveStep3, durationMs: 1_000 }, { step: liveStep4Done }],
          summary: {
            totalSteps: 3,
            thinkingCount: 1,
            readCount: 0,
            searchCount: 0,
            editCount: 0,
            commandCount: 1,
            otherToolCount: 1,
            totalTools: 2,
            runningCount: 0,
            failedCount: 0,
            startedAt: start + 1_000,
            durationMs: 2_000,
            editedFiles: [],
            latestCommand: { seq: 4, command: "vp run mac:check", running: false, failed: false },
          },
          trailing: true,
        },
      ],
      latestTodos: todoInit,
      telemetry: liveTel,
      toolEntries: [liveToolEntry3, liveToolEntry4Done],
    }),
  });
  await host.emitSub(app, "session.watch", {
    kind: "event",
    session: "sess-live-1",
    event: liveStep6,
    delta: wholeDelta({
      visibleSteps: [liveStep1, liveStep2, liveStep3, liveStep4Done, liveStep6],
      feedItems: [
        { kind: "step", key: "s:1", step: liveStep1, durationMs: 1_000, trailing: false },
        {
          kind: "activity",
          key: "g:2",
          steps: [
            { step: liveStep2, durationMs: 1_000 },
            { step: liveStep3, durationMs: 1_000 },
            { step: liveStep4Done, durationMs: 3_000 },
            { step: liveStep6 },
          ],
          summary: {
            totalSteps: 4,
            thinkingCount: 1,
            readCount: 0,
            searchCount: 0,
            editCount: 0,
            commandCount: 1,
            otherToolCount: 2,
            totalTools: 3,
            runningCount: 0,
            failedCount: 0,
            startedAt: start + 1_000,
            durationMs: 5_000,
            editedFiles: [],
            latestCommand: { seq: 4, command: "vp run mac:check", running: false, failed: false },
          },
          trailing: true,
        },
      ],
      latestTodos: todoDone,
      telemetry: { ...liveTel, toolCount: 3 },
      toolEntries: [liveToolEntry3, liveToolEntry4Done, liveToolEntry6],
    }),
  });
  const liveStep7 = { seq: 7, revision: 1, time: start + 7_000, type: "run/end" as const, text: "done" };
  await host.emitSub(app, "session.watch", {
    kind: "event",
    session: "sess-live-1",
    event: liveStep7,
    delta: wholeDelta({
      visibleSteps: [liveStep1, liveStep2, liveStep3, liveStep4Done, liveStep6],
      feedItems: [
        { kind: "step", key: "s:1", step: liveStep1, durationMs: 1_000, trailing: false },
        {
          kind: "activity",
          key: "g:2",
          steps: [
            { step: liveStep2, durationMs: 1_000 },
            { step: liveStep3, durationMs: 1_000 },
            { step: liveStep4Done, durationMs: 3_000 },
            { step: liveStep6 },
          ],
          summary: {
            totalSteps: 4,
            thinkingCount: 1,
            readCount: 0,
            searchCount: 0,
            editCount: 0,
            commandCount: 1,
            otherToolCount: 2,
            totalTools: 3,
            runningCount: 0,
            failedCount: 0,
            startedAt: start + 1_000,
            durationMs: 5_000,
            editedFiles: [],
            latestCommand: { seq: 4, command: "vp run mac:check", running: false, failed: false },
          },
          trailing: true,
        },
      ],
      latestTodos: todoDone,
      telemetry: { ...liveTel, toolCount: 3 },
      toolEntries: [liveToolEntry3, liveToolEntry4Done, liveToolEntry6],
    }),
  });
  await host.emitSub(app, "session.watch", {
    kind: "state",
    session: { ...workingSession, phase: { _tag: "resting" as const } },
    permissionMode: "acceptEdits",
    pendingPermissions: [],
    pendingInteractions: [],
  });
  await host.pump(app);

  expect(app.texts()).toContain("3/3");
  expect(app.texts()).toContain("5s");
  await clock.fastForward(5_000);
  await host.pump(app);
  expect(app.texts()).toContain("5s");
  expect(app.texts()).not.toContain("10s");

  // Expanding an update_steps tool call inside the activity cluster renders the checklist instead of raw JSON.
  await app.press("id:chat-activity-toggle-g:2");
  await app.press("id:chat-tool-toggle-3");
  await host.pump(app);
  expect(app.texts()).toContain("Simplify Content Hub");
});

test("Sidebar distinguishes mounted external repos from managed repos and refreshes on repos-changed", async () => {
  setLocale("zh");
  let repos: { name: string; path: string; git: boolean; external: boolean; maxSessions: number; pullRequest: { available: boolean; reason: string } }[] = [
    {
      name: "managed-app",
      path: "/work/repos/managed-app",
      git: true,
      external: false,
      maxSessions: 2,
      pullRequest: { available: false, reason: "" },
    },
  ];
  const host = workspaceHost({ view: "sidebar" }, { "repo.list": () => repos });
  const app = await open("../ShellApp.story.tsx", {
    width: 320,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    host: host.options,
  });
  await host.pump(app);
  await host.pushFrame(app, "slice:board", sampleBoardSlice([], 1));
  await host.pushFrame(app, "slice:sessions", { seq: 1, sessions: [], machines: [] });
  await host.pushFrame(app, "rail", { projects: [], panel: "files" });
  expect(app.texts()).toContain("managed-app");

  // Server finishes auto-mounting an open Workspace git repo and emits repos-changed.
  repos = [
    ...repos,
    {
      name: "ext-repo",
      path: "/Users/dev/ext-repo",
      git: true,
      external: true,
      maxSessions: 3,
      pullRequest: { available: true, reason: "" },
    },
  ];
  await app.host.send("repos-changed", null);
  await host.pump(app);
  expect(app.texts()).toContain("ext-repo");

  // RepoDetailPanel shows the mounted external repo badge instead of managed repo badge.
  await app.rightClick("text:ext-repo");
  await app.press("id:sidebar-repo-menu-details-ext-repo");
  await host.pump(app);
  expect(app.count("id:workspace-repo-detail")).toBe(1);
  expect(app.texts()).toContain(t("web.shell.repoDetail.badgeMounted"));
});

test("regression: Sidebar renders active session worktree and issue label while RepoDetailPanel is closed", async () => {
  const host = workspaceHost(
    { view: "sidebar" },
    {
      "repo.list": [{ name: "vibevalley", path: "/work/vibevalley", git: true, external: false, maxSessions: 4, pullRequest: { available: true, reason: "" } }],
    },
  );
  const app = await open("../ShellApp.story.tsx", {
    width: 280,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    host: host.options,
  });
  await host.pump(app);

  await host.pushFrame(app, "slice:board", {
    seq: 1,
    issues: [
      {
        id: "iss-42",
        number: 42,
        bodyNoteId: "note_iss-42",
        title: "Keep sidebar sessions live",
        description: "",
        repo: "vibevalley",
        mandate: { strength: "explicit", maxBotReviewRounds: 1, autoSubmitPr: false },
        assignments: [
          {
            id: "a-42",
            issue: "iss-42",
            agent: "worker-1",
            assignedAt: 1_700_000_000_000,
            executions: [{ kind: "worker", session: "sess-wt-42", startedAt: 1_700_000_000_000 }],
          },
        ],
        assignedAgent: "worker-1",
        sessions: ["sess-wt-42"],
        priority: "high",
        createdAt: 1_700_000_000_000,
        blockedBy: [],
        status: "in_progress",
        moves: [],
        deliver: "change",
        findings: [],
        questions: [],
        stage: { state: "working", acts: [] },
      },
    ],
  });
  await host.pushFrame(app, "slice:sessions", {
    seq: 1,
    sessions: [
      {
        id: "sess-wt-42",
        name: "worker-1",
        brief: "Keep sidebar sessions live",
        controller: "daemon",
        role: "worker",
        runtime: "claude",
        profile: "worker-1",
        cwd: "/work/vibevalley-wt-42",
        policy: { kind: "directCwd", repo: "vibevalley", permissionMode: "bypass" },
        bindings: [],
        issue: "iss-42",
        repo: "vibevalley",
        hiredAt: 1_700_000_000_000,
        runs: 1,
        phaseText: "Working",
        phase: { _tag: "working", since: 1_700_000_000_000, doing: { action: "thinking", label: "Working", actionText: "Working" } },
      },
    ],
    machines: [],
  });
  await host.pushFrame(app, "rail", {
    panel: "files",
    projects: [
      {
        id: 1,
        name: "vibevalley",
        path: "/work/vibevalley",
        initials: "VV",
        active: true,
        attention: false,
        terminals: 1,
        branch: "main",
        tabs: [{ id: 101, title: "zsh", active: true, kind: "terminal" }],
      },
    ],
  });

  expect(app.count("id:workspace-repo-detail")).toBe(0);
  expect(app.texts()).toContain("#42");
  expect(app.texts()).toContain("Keep sidebar sessions live");
});

test("ChatPane drives Claude Code: permission mode switch, plan card, multi-select question, slash menu, and compaction marker", async () => {
  const session = {
    id: "sess-cc-1",
    controller: "user" as const,
    name: "Claude Code",
    runtime: "claude",
    brief: "",
    cwd: "/work/vibevalley",
    policy: { kind: "directCwd" as const, repo: "vibevalley", permissionMode: "plan" as const },
    bindings: [],
    hiredAt: 1_700_000_000_000,
    runs: 1,
    phase: { _tag: "working" as const, since: 1_700_000_000_000, doing: { action: "thinking" as const, label: "" } },
  };
  const workspace = { id: "sess-cc-1", session, model: "sonnet", permissionMode: "plan" as const };
  const host = workspaceHost(
    { view: "workspace-chat", tabId: 70, runtime: "claude", cwd: "/work/vibevalley", repo: "vibevalley" },
    {
      "runtime.list": [],
      "session.openWorkspace": workspace,
      "session.send": session,
      "session.setConfig": { ...workspace, permissionMode: "bypass" },
      "session.respondPermission": null,
      "session.respondInteraction": null,
      "session.compact": { id: "sess-cc-1", compacted: true },
    },
  );
  const app = await open("../ShellApp.story.tsx", { width: 820, height: 900, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  // Before a session the mode is what it opens with.
  await app.press("id:chat-permission-mode");
  await app.press("id:chat-permission-mode-plan");
  await app.type("id:chat-composer-input", "Add hello.txt");
  await app.press("id:chat-send");
  await host.pump(app);
  const opened = host.calls.find((c) => c.op === "session.openWorkspace");
  expect((opened?.payload as Record<string, unknown> | undefined)?.permissionMode).toBe("plan");

  await host.emitSub(app, "session.watch", {
    kind: "state",
    session,
    model: "sonnet",
    permissionMode: "plan",
    pendingPermissions: [{ requestId: "plan-1", tool: "ExitPlanMode", summary: "Proposed a plan for your approval", plan: "# Plan\n\n1. Write hello.txt" }],
    pendingInteractions: [
      {
        requestId: "ask-1#1",
        question: "Which toppings do you want?",
        header: "Toppings",
        multiSelect: true,
        allowCustom: true,
        options: [
          { id: "o0", label: "Cheese" },
          { id: "o1", label: "Olives" },
          { id: "o2", label: "Ham" },
        ],
      },
    ],
    commands: [{ name: "deploy-check", description: "Run the deploy checklist", argumentHint: "<env>" }],
  });

  // The plan is a card of its own, not a raw permission request; "keep planning" carries the words back.
  expect(app.count("id:chat-plan-plan-1")).toBe(1);
  expect(app.count("id:chat-permission-plan-1")).toBe(0);
  expect(app.texts()).toContain(t("web.shell.chat.planApprove"));
  host.clearCalls();
  await app.type("id:chat-plan-words-plan-1", "also add bye.txt");
  await app.press("id:chat-plan-keep-plan-1");
  await host.pump(app);
  expect(host.calls).toContainEqual({
    op: "session.respondPermission",
    payload: { id: "sess-cc-1", requestId: "plan-1", decision: "deny", message: "also add bye.txt" },
  });

  // A multi-select question takes several options, sent in the question's order.
  expect(app.texts()).toContain("Toppings");
  expect(app.texts()).toContain(t("web.shell.chat.interactionMulti"));
  host.clearCalls();
  await app.press("id:chat-interaction-option-o2");
  await app.press("id:chat-interaction-option-o0");
  await app.press("id:chat-interaction-confirm-ask-1#1");
  await host.pump(app);
  expect(host.calls).toContainEqual({
    op: "session.respondInteraction",
    payload: { id: "sess-cc-1", requestId: "ask-1#1", optionIds: ["o0", "o2"] },
  });

  // `/` opens the commands: the chat's own and the session's; a session command is typed in, /compact runs here.
  await app.type("id:chat-composer-input", "/");
  await host.pump(app);
  expect(app.count("id:chat-slash-menu")).toBe(1);
  expect(app.count("id:chat-slash-compact")).toBe(1);
  expect(app.count("id:chat-slash-deploy-check")).toBe(1);
  await app.type("id:chat-composer-input", "dep");
  expect(app.count("id:chat-slash-compact")).toBe(0);
  await app.press("id:chat-slash-deploy-check");
  expect(app.value("id:chat-composer-input")).toBe("/deploy-check ");
  expect(app.count("id:chat-slash-menu")).toBe(0);
  await app.clear("id:chat-composer-input");
  await app.type("id:chat-composer-input", "/comp");
  host.clearCalls();
  await app.press("id:chat-slash-compact");
  await host.pump(app);
  expect(host.calls).toContainEqual({ op: "session.compact", payload: { id: "sess-cc-1" } });
  expect(app.value("id:chat-composer-input")).toBe("");

  // The server's compaction step is a quiet marker in the feed.
  const compacted = {
    seq: 9,
    revision: 1,
    time: 1_700_000_009_000,
    type: "context/compacted" as const,
    text: "manual",
    tokens: { input: 0, cacheRead: 0, output: 0, contextUsed: 13_352 },
  };
  await host.emitSub(app, "session.watch", {
    kind: "event",
    session: "sess-cc-1",
    event: compacted,
    delta: wholeDelta({ ...EMPTY_CHAT, visibleSteps: [compacted], feedItems: [{ kind: "step", key: "s:9", step: compacted, trailing: true }] }),
  });
  expect(app.count("id:chat-compacted-9")).toBe(1);
  expect(app.texts().some((line) => line.startsWith(t("web.shell.chat.compacted")))).toBe(true);

  // With a session, switching the mode asks the server and shows what it answers.
  host.clearCalls();
  await app.press("id:chat-permission-mode");
  await app.press("id:chat-permission-mode-bypass");
  await host.pump(app);
  expect(host.calls).toContainEqual({ op: "session.setConfig", payload: { id: "sess-cc-1", permissionMode: "bypass" } });
  expect(app.texts()).toContain(t("web.shell.chat.modeBypass"));
});

test("ChatPane keeps an approved plan in the history, shows MCP calls by server and tool, images, blocking hooks, and the turn's cost", async () => {
  const host = workspaceHost(
    { view: "workspace-chat", tabId: 71, runtime: "claude", cwd: "/work/vibevalley", sessionId: "sess-cc-2" },
    { "runtime.list": [], "attachment.file": { path: "/tmp/none.png", type: "image/png" } },
  );
  const app = await open("../ShellApp.story.tsx", { width: 820, height: 1200, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  const asked = { seq: 1, revision: 1, time: 1_700_000_001_000, type: "user/message" as const, text: "what is this?", attachments: ["att-paste"] };
  const plan = {
    seq: 2,
    revision: 2,
    time: 1_700_000_002_000,
    type: "tool/call" as const,
    tool: "ExitPlanMode",
    actionText: "Other",
    text: "ExitPlanMode",
    input: JSON.stringify({ plan: "# Plan\n\n1. Write hello.txt" }),
    ok: true,
  };
  const mcp = {
    seq: 4,
    revision: 2,
    time: 1_700_000_004_000,
    type: "tool/call" as const,
    tool: "mcp__vibevalley__vv_issue_get",
    action: "mcp" as const,
    actionText: "MCP",
    text: "vv_issue_get",
    input: JSON.stringify({ id: "263" }),
    ok: true,
    output: "issue 263",
  };
  const hook = { seq: 6, revision: 1, time: 1_700_000_006_000, type: "hook/notice" as const, tool: "PreToolUse:Bash", text: "no shell today", ok: false };
  const usage = {
    seq: 7,
    revision: 1,
    time: 1_700_000_007_000,
    type: "llm/usage" as const,
    text: "",
    tokens: { input: 100, cacheRead: 0, output: 10, costMicros: 12_300 },
  };
  const steps = [asked, plan, mcp, hook, usage];
  await host.emitSub(app, "session.watch", {
    kind: "history",
    session: "sess-cc-2",
    projection: {
      ...EMPTY_CHAT,
      visibleSteps: steps,
      feedItems: steps.map((step, i) => ({ kind: "step" as const, key: `s:${step.seq}`, step, trailing: i === steps.length - 1 })),
      toolEntries: [
        {
          seq: 2,
          details: { headline: "ExitPlanMode", formattedInput: "", outputLines: 0 },
          preview: { kind: "plan" as const, plan: "# Plan\n\n1. Write hello.txt", outcome: "approved" as const },
        },
        {
          seq: 4,
          details: { headline: "id: 263", formattedInput: "", outputLines: 1 },
          preview: { kind: "mcp" as const, server: "vibevalley", tool: "vv_issue_get", fields: [{ key: "id", value: "263" }] },
        },
      ],
      telemetry: { ...EMPTY_CHAT.telemetry, turns: 1, hasData: true, costMicros: 12_300, lastTurnCostMicros: 12_300 },
    },
  });

  // The pasted image shows on the message.
  expect(app.count("id:chat-thumb-att-paste")).toBe(1);
  // The approved plan stays in the feed as a folded row that opens to the plan.
  expect(app.texts()).toContain(t("web.shell.chat.planApproved"));
  expect(app.count("id:chat-tool-plan")).toBe(0);
  await app.press("id:chat-tool-toggle-2");
  expect(app.count("id:chat-tool-plan")).toBe(1);
  expect(app.texts()).toContain("Write hello.txt");
  // An MCP call is named by its server and tool, its input as fields.
  expect(app.texts()).toContain("vibevalley · vv_issue_get");
  await app.press("id:chat-tool-toggle-4");
  expect(app.count("id:chat-permission-fields")).toBe(1);
  // A blocking hook is a quiet row; the turn's cost sits under it.
  expect(app.count("id:chat-hook-6")).toBe(1);
  expect(app.texts()).toContain(t("web.shell.chat.hookBlocked", { hook: "PreToolUse:Bash" }));
  expect(app.texts()).toContain(t("web.shell.chat.turnCost", { cost: "$0.0123" }));
});

test("ChatFeed virtualizes long chat histories with List and opens at the trailing end", async () => {
  const host = workspaceHost({ view: "workspace-chat", tabId: 88, runtime: "claude", sessionId: "sess-long-feed", cwd: "/work/vibevalley" });
  const app = await open("../ShellApp.story.tsx", { width: 820, height: 600, colorScheme: "light", platform: "macos", host: host.options });
  await host.pump(app);

  const total = 120;
  const steps = Array.from({ length: total }, (_, idx) => {
    const seq = idx + 1;
    return {
      seq,
      revision: 1,
      time: 1_700_000_000_000 + seq * 1_000,
      type: seq % 2 === 1 ? ("user/message" as const) : ("assistant/message" as const),
      text: `Message line #${seq}`,
    };
  });

  await host.emitSub(app, "session.watch", {
    kind: "history",
    session: "sess-long-feed",
    projection: {
      ...EMPTY_CHAT,
      visibleSteps: steps,
      feedItems: steps.map((step, i) => ({ kind: "step" as const, key: `s:${step.seq}`, step, trailing: i === steps.length - 1 })),
    },
  });
  await host.pump(app);

  let mounted = 0;
  for (let seq = 1; seq <= total; seq++) {
    if (app.count(`id:chat-step-${seq}`) > 0) mounted++;
  }
  expect(mounted).toBeGreaterThan(0);
  expect(mounted).toBeLessThan(60);
  expect(app.count(`id:chat-step-${total}`)).toBe(1);
  expect(app.count("id:chat-step-1")).toBe(0);
});

test("RepoDetailPanel disambiguates worktree-agent-<hash> with agent name, issue title, and muted short hash", async () => {
  const host = workspaceHost(
    { view: "sidebar" },
    {
      "repo.list": [{ name: "vibevalley", path: "/work/vibevalley", git: true, external: false, maxSessions: 4, pullRequest: { available: true, reason: "" } }],
    },
  );
  const app = await open("../ShellApp.story.tsx", {
    width: 280,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    host: host.options,
  });
  await host.pump(app);
  await host.pushFrame(app, "slice:board", {
    seq: 1,
    issues: [
      {
        id: "iss-273",
        number: 273,
        bodyNoteId: "note_iss-273",
        title: "Fix quota bar and worktree labels",
        description: "",
        status: "in_progress",
        moves: [],
        deliver: "change",
        mandate: { strength: "explicit", maxBotReviewRounds: 1, autoSubmitPr: false },
        assignments: [],
        findings: [],
        questions: [],
        priority: "high",
        repo: "vibevalley",
        tags: [],
        blockedBy: [],
        createdAt: 1_700_000_000_000,
        stage: { state: "working", acts: [] },
      },
    ],
  });
  await host.pushFrame(app, "slice:sessions", {
    seq: 1,
    sessions: [
      {
        id: "sess-wt-273",
        name: "前端",
        brief: "Fix quota bar",
        controller: "daemon",
        role: "worker",
        runtime: "claude",
        profile: "frontend",
        cwd: "/work/vibevalley/.claude/worktrees/worktree-agent-a1ad1218c897f",
        policy: { kind: "directCwd", repo: "vibevalley", permissionMode: "bypass" },
        bindings: [],
        issue: "iss-273",
        repo: "vibevalley",
        hiredAt: 1_700_000_000_000,
        runs: 1,
        phaseText: "Closed",
        phase: { _tag: "closed", at: 1_700_000_100_000, closed: "completed" },
      },
    ],
    machines: [],
  });
  await host.pushFrame(app, "rail", {
    panel: "files",
    projects: [
      {
        id: 1,
        name: "vibevalley",
        path: "/work/vibevalley",
        initials: "VV",
        active: true,
        attention: false,
        terminals: 1,
        branch: "main",
        tabs: [{ id: 101, title: "zsh", active: true, kind: "terminal" }],
        worktrees: [
          { path: "/work/vibevalley", branch: "main", main: true },
          { path: "/work/vibevalley/.claude/worktrees/worktree-agent-a1ad1218c897f", branch: "worktree-agent-a1ad1218c897f", main: false },
        ],
      },
    ],
  });

  await app.rightClick("text:vibevalley");
  await app.press("id:sidebar-repo-menu-details-vibevalley");
  await app.waitUntil(() => app.count("id:workspace-repo-detail") === 1);
  expect(app.texts()).toContain("前端 · #273 Fix quota bar and worktree labels");
  expect(app.texts()).toContain("a1ad1218");
});

test("regression: workspace chat watches its session again after the stream drops", async () => {
  const host = workspaceHost(
    { view: "workspace-chat", tabId: 90, sessionId: "sess-drop-1", runtime: "antigravity", cwd: "/work/vibevalley" },
    { "runtime.list": [] },
  );
  const app = await open("../ShellApp.story.tsx", {
    width: 820,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    host: host.options,
    clock: { time: 1_700_000_000_000 },
  });
  await host.pump(app);
  const watches = () => [...host.subscriptions.values()].filter((s) => s.name === "session.watch").length;
  expect(watches()).toBe(1);

  await host.endSub(app, "session.watch");
  expect(watches()).toBe(0);
  const clock = app.clock;
  if (!clock) throw new Error("the test needs a manual clock");
  await clock.fastForward(1_100);
  await host.pump(app);
  expect(watches()).toBe(1);
});

test("ChatPane floating middle-right Task HUD surfaces bound issues, todos, subagents, files, and pin/collapse states", async () => {
  const start = 1_700_000_000_000;
  const host = workspaceHost(
    { view: "workspace-chat", tabId: 91, sessionId: "sess-hud-1", runtime: "claude", repo: "vibevalley", cwd: "/work/vibevalley" },
    {
      "runtime.list": [{ id: "claude", name: "Claude Code", available: true, models: [{ id: "sonnet", label: "Sonnet" }] }],
      "session.send": { ok: true },
      "issue.list": [
        {
          id: "iss-423",
          number: 423,
          title: "Chat UI Floating Task HUD",
          description: "",
          mandate: { strength: "explicit", source: "user", autoSubmitPr: false, maxBotReviewRounds: 2 },
          assignments: [],
          sessions: ["sess-hud-1"],
          priority: "high",
          createdAt: start,
          blockedBy: [],
          status: "in_progress",
          moves: [],
          deliver: "code",
          findings: [],
          questions: [],
        },
        {
          id: "iss-424",
          number: 424,
          title: "MCP Redesign",
          description: "",
          mandate: { strength: "explicit", source: "user", autoSubmitPr: false, maxBotReviewRounds: 2 },
          assignments: [],
          priority: "medium",
          createdAt: start,
          blockedBy: [],
          status: "backlog",
          moves: [],
          deliver: "code",
          findings: [],
          questions: [],
        },
      ],
      "note.list": [],
    },
  );
  const app = await open("../ShellApp.story.tsx", {
    width: 1080,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    host: host.options,
    clock: { time: start },
  });
  await host.pump(app);

  // Bound session surfaces the sleek collapsed micro-pill with `#423` before active steps start.
  expect(app.count("id:chat-task-hud")).toBe(1);
  expect(app.count("id:chat-task-hud-pill")).toBe(1);
  expect(app.count("id:chat-task-hud-card")).toBe(0);
  expect(app.texts()).toContain("#423");

  const userStep = { seq: 1, revision: 1, time: start, type: "user/message" as const, text: "Implement #423 and check #424" };
  const subTask = { seq: 2, revision: 1, time: start + 1_000, type: "tool/call" as const, tool: "Task", actionText: "Audit Chat", text: "Audit Chat" };
  const editStep = { seq: 3, revision: 1, time: start + 2_000, type: "tool/call" as const, action: "edit_file" as const, tool: "Edit", text: "Edit", ok: true };
  await host.emitSub(app, "session.watch", {
    kind: "history",
    session: "sess-hud-1",
    projection: {
      visibleSteps: [userStep, subTask, editStep],
      feedItems: [
        { kind: "step", key: "s:1", step: userStep, trailing: false },
        {
          kind: "subagent",
          key: "t:2",
          task: subTask,
          steps: [],
          summary: {
            totalSteps: 1,
            thinkingCount: 0,
            readCount: 1,
            searchCount: 0,
            editCount: 0,
            commandCount: 0,
            otherToolCount: 0,
            totalTools: 1,
            runningCount: 1,
            failedCount: 0,
            startedAt: start + 1_000,
            durationMs: 0,
            editedFiles: [],
          },
          trailing: false,
        },
        { kind: "step", key: "s:3", step: editStep, trailing: true },
      ],
      latestTodos: {
        seq: 4,
        steps: [
          { title: "Build HUD", status: "done" },
          { title: "Wire ChatPane", status: "in_progress" },
        ],
        doneCount: 1,
        inProgressCount: 1,
        failedCount: 0,
        totalCount: 2,
        activeStep: { title: "Wire ChatPane", status: "in_progress" },
      },
      telemetry: {
        cachedRead: 0,
        uncachedInput: 80_000,
        totalInput: 80_000,
        output: 4_000,
        reasoning: 0,
        contextUsed: 80_000,
        contextWindow: 100_000,
        contextPct: 80,
        cacheHitPct: 0,
        turns: 2,
        toolCount: 2,
        hasData: true,
      },
      toolEntries: [
        {
          seq: 2,
          details: { headline: "Audit Chat", formattedInput: "{}", outputLines: 0 },
          preview: { kind: "subagent", description: "UI Auditor", prompt: "Audit", agent: "research" },
        },
        {
          seq: 3,
          target: { path: "apps/mac/ui/workspace/ChatPane.tsx", line: 12, canDiff: true },
          details: { headline: "ChatPane.tsx", formattedInput: "{}", outputLines: 0 },
          preview: { kind: "edit", path: "apps/mac/ui/workspace/ChatPane.tsx", patch: "", added: 18, removed: 4, rows: 22, created: false },
        },
      ],
    },
  });
  await host.pump(app);

  // Floating HUD auto-expands with issues, todos, subagents, files, and compact action (>=75%).
  expect(app.count("id:chat-task-hud-card")).toBe(1);
  expect(app.count("id:chat-task-hud-issue-423")).toBe(1);
  expect(app.count("id:chat-task-hud-issue-424")).toBe(1);
  expect(app.count("id:chat-todo-panel")).toBe(1);
  expect(app.count("id:chat-task-hud-subagent-2")).toBe(1);
  expect(app.count("id:chat-task-hud-file-ChatPane.tsx")).toBe(1);
  expect(app.count("id:chat-task-hud-compact")).toBe(1);
  expect(app.texts()).toContain("+18");
  expect(app.texts()).toContain("−4");

  // Measure a chat feed turn while HUD card is expanded; collapsing must not reflow or squeeze chat content.
  const turnWhileExpanded = app.layout("id:chat-step-1")!;

  // Clicking an issue opens its route; clicking a changed file opens adjacent diff.
  await app.press("id:chat-task-hud-issue-423");
  await app.press("id:chat-task-hud-file-ChatPane.tsx");
  await host.pump(app);
  expect(host.acts).toContainEqual({ type: "open_route", path: "/issues/iss-423" });
  expect(host.acts).toContainEqual({ type: "open_diff_adjacent", path: "apps/mac/ui/workspace/ChatPane.tsx", staged: false });

  // Collapse folds into the middle-right micro-pill; clicking pill expands again without changing feed width.
  await app.press("id:chat-task-hud-collapse");
  await host.pump(app);
  expect(app.count("id:chat-task-hud-card")).toBe(0);
  expect(app.count("id:chat-task-hud-pill")).toBe(1);
  expect(app.texts()).toContain("1/2");
  expect(app.texts()).toContain("#423");
  const turnWhileCollapsed = app.layout("id:chat-step-1")!;
  expect(Math.abs(turnWhileCollapsed.width - turnWhileExpanded.width)).toBeLessThanOrEqual(1);
  expect(Math.abs(turnWhileCollapsed.x - turnWhileExpanded.x)).toBeLessThanOrEqual(1);

  await app.press("id:chat-task-hud-pill");
  await app.press("id:chat-task-hud-pin");
  await host.pump(app);
  expect(app.count("id:chat-task-hud-card")).toBe(1);

  // Single send/stop slot: pressing send morphs the button in-place into stop; typing a steer draft swaps back in-place.
  expect(app.count("id:chat-send")).toBe(1);
  expect(app.count("id:chat-stop")).toBe(0);
  const sendBoxBefore = app.layout("id:chat-send")!;
  await app.type("id:chat-composer-input", "Run checks");
  await app.press("id:chat-send");
  await host.pump(app);
  expect(app.count("id:chat-stop")).toBe(1);
  expect(app.count("id:chat-send")).toBe(0);
  const stopBox = app.layout("id:chat-stop")!;
  expect(Math.abs(stopBox.x - sendBoxBefore.x)).toBeLessThanOrEqual(1);
  expect(Math.abs(stopBox.y - sendBoxBefore.y)).toBeLessThanOrEqual(1);
  await app.type("id:chat-composer-input", "follow up");
  await host.pump(app);
  expect(app.count("id:chat-send")).toBe(1);
  expect(app.count("id:chat-stop")).toBe(0);
  const sendBoxSteer = app.layout("id:chat-send")!;
  expect(Math.abs(sendBoxSteer.x - stopBox.x)).toBeLessThanOrEqual(1);
  expect(Math.abs(sendBoxSteer.y - stopBox.y)).toBeLessThanOrEqual(1);
  await app.clear("id:chat-composer-input");
  await host.pump(app);
  expect(app.count("id:chat-stop")).toBe(1);
  expect(app.count("id:chat-send")).toBe(0);
});

test("Trajectory renders 3-mode Swimlane Minimap by default and opens right-hand StepInspector on bar pick with prev/next navigation", async () => {
  const start = 1_700_000_000_000;
  const userStep = { seq: 1, revision: 1, time: start, run: "r1", type: "user/message" as const, text: "Fix off-by-one in ports.py" };
  const editStep = {
    seq: 2,
    revision: 1,
    time: start + 200,
    run: "r1",
    type: "tool/call" as const,
    tool: "Edit",
    action: "edit_file" as const,
    text: "",
    input: '{"file_path":"ports.py","old_string":"range(lo, hi)","new_string":"range(lo, hi + 1)"}',
    output: "Updated ports.py successfully",
    ok: true,
  };
  const replyStep = { seq: 3, revision: 1, time: start + 600, run: "r1", type: "assistant/message" as const, text: "Fixed range(lo, hi + 1)." };

  const host = workspaceHost(
    { view: "workspace-trajectory", tabId: 95, sessionId: "sess-traj-p3", runtime: "claude", repo: "vibevalley", cwd: "/work/vibevalley" },
    {
      "runtime.list": [],
      "session.event.list": {
        events: [userStep, editStep, replyStep],
        hasMore: false,
        trajectory: {
          shown: [userStep, editStep, replyStep],
          runs: [
            {
              run: "r1",
              asked: userStep,
              steps: [editStep, replyStep],
              summary: { runs: 1, steps: 3, modelMs: 400, toolMs: 14, input: 1000, cacheRead: 200, output: 150 },
            },
          ],
          waterfall: {
            runs: [{ start, end: start + 800, share: 1 }],
            spans: [
              { lane: "asked", start, end: start + 100, seq: 1 },
              { lane: "tool", start: start + 200, end: start + 214, seq: 2 },
              { lane: "model", start: start + 214, end: start + 800, seq: 3 },
            ],
          },
          summary: { runs: 1, steps: 3, modelMs: 400, toolMs: 14, input: 1000, cacheRead: 200, output: 150 },
          stepDurations: [
            { seq: 1, durationMs: 100 },
            { seq: 2, durationMs: 14 },
            { seq: 3, durationMs: 586 },
          ],
          stepMeta: [
            { seq: 1, durationMs: 100, collapsedSummary: "Fix off-by-one in ports.py" },
            {
              seq: 2,
              durationMs: 14,
              readableInput: '{\n  "file_path": "ports.py"\n}',
              toolName: "edit",
              argSummary: "ports.py",
              resultSummary: "+1 -1",
            },
            { seq: 3, durationMs: 586, collapsedSummary: "Fixed range(lo, hi + 1)." },
          ],
          telemetry: {
            input: 1000,
            cacheRead: 200,
            output: 150,
            reasoning: 0,
            contextUsed: 1200,
            contextWindow: 100000,
            contextPct: 1,
            cacheHitPct: 20,
            errorCount: 0,
            retryCount: 0,
            costMicros: 0,
          },
        },
      },
    },
  );

  const app = await open("../ShellApp.story.tsx", {
    width: 1120,
    height: 760,
    colorScheme: "light",
    platform: "macos",
    host: host.options,
    clock: { time: start + 1_000 },
  });
  await host.pump(app);

  // Full-trajectory jump button in companion pane routes to /runs?session=...
  host.clearActs();
  await app.press("id:trajectory-open-full");
  await host.pump(app);
  expect(host.acts).toContainEqual({ type: "open_route", path: "/runs?session=sess-traj-p3" });

  // Swimlane Minimap is visible by default with all 3 scale switchers.
  expect(app.count("id:waterfall")).toBe(1);
  expect(app.count("id:waterfall-scale-duration")).toBe(1);
  expect(app.count("id:waterfall-scale-turns")).toBe(1);
  expect(app.count("id:waterfall-scale-calls")).toBe(1);
  expect(app.count("id:trajectory-inspector")).toBe(0);

  // Switch scale modes (Duration -> Turns -> Calls) and pick a tool bar to open the right-hand Inspector.
  await app.press("id:waterfall-scale-calls");
  await host.pump(app);
  await app.press("id:waterfall-bar-2");
  await host.pump(app);
  expect(app.count("id:trajectory-inspector")).toBe(1);
  expect(app.texts()).toContain("edit");
  expect(app.texts()).toContain("+1 -1");

  // Switch Inspector tabs (Summary -> Payload -> Result).
  await app.press("id:trajectory-inspector-tab-payload");
  await host.pump(app);
  expect(app.texts().some((txt) => txt.includes("ports.py"))).toBe(true);
  await app.press("id:trajectory-inspector-tab-result");
  await host.pump(app);
  expect(app.texts()).toContain("Updated ports.py successfully");

  // Step forward & backward via Inspector navigation buttons, then close cleanly.
  await app.press("id:trajectory-inspector-next");
  await host.pump(app);
  expect(app.texts()).toContain("Fixed range(lo, hi + 1).");
  await app.press("id:trajectory-inspector-prev");
  await host.pump(app);
  expect(app.texts()).toContain("Updated ports.py successfully");
  await app.press("id:trajectory-inspector-close");
  await host.pump(app);
  expect(app.count("id:trajectory-inspector")).toBe(0);
});

test("WorkspaceFilesPane hides worktree switcher for a single tree and shows it only when multiple worktrees exist", async () => {
  const singleHost = workspaceHost({ view: "workspace-files", tabId: 96, cwd: "/work/vibevalley" });
  const singleApp = await open("../ShellApp.story.tsx", { width: 520, height: 760, colorScheme: "light", platform: "macos", host: singleHost.options });
  await singleHost.pump(singleApp);
  await singleHost.pushFrame(singleApp, "git", {
    isRepo: true,
    loading: false,
    branch: "main",
    staged: [],
    changes: [],
    conflicts: [],
    branches: [],
    worktrees: [{ path: "/work/vibevalley", branch: "main", main: true }],
    log: [],
  });
  expect(singleApp.count("id:workspace-files-pane")).toBe(1);
  expect(singleApp.count("id:files-companion-worktrees")).toBe(0);

  // When sibling worktrees exist, show switcher and clicking a sibling opens its Diff in the companion pane.
  await singleHost.pushFrame(singleApp, "git", {
    isRepo: true,
    loading: false,
    branch: "main",
    staged: [],
    changes: [],
    conflicts: [],
    branches: [],
    worktrees: [
      { path: "/work/vibevalley", branch: "main", main: true },
      { path: "/work/vibevalley-feat", branch: "feat/ui", main: false },
    ],
    log: [],
  });
  expect(singleApp.count("id:files-companion-worktrees")).toBe(1);
  singleHost.clearActs();
  await singleApp.press("id:files-companion-wt-feat/ui");
  await singleHost.pump(singleApp);
  expect(singleHost.acts).toContainEqual({ type: "open_diff_adjacent", path: "/work/vibevalley-feat", staged: false });
});

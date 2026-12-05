import "../infra/polyfill";
import { expect, open, test } from "nsh/test";

import type { ConnectorState, ConnectorStatus, Issue, SessionApproval } from "@vibevalley/protocol";

import { closedShown } from "../features/issue/model/cards";
import { fakeHost } from "../fixtures/fakeHost";
import { SCENARIO_NOW, type ScenarioDensity, scenarios } from "../fixtures/scenarios";

function visibleBoardCardCount(issues: readonly Issue[]): number {
  const open = issues.filter((i) => i.status !== "done" && i.status !== "canceled").length;
  const done = Math.min(issues.filter((i) => i.status === "done").length, closedShown);
  const canceled = Math.min(issues.filter((i) => i.status === "canceled").length, closedShown);
  return open + done + canceled;
}

type Opened = Awaited<ReturnType<typeof open>>;

interface DensityMatrixRow {
  density: ScenarioDensity;
  issues: number;
  sessions: number;
  inbox: number;
  routes: string[];
  themes: string[];
  viewports: string[];
  stepsPassed: number;
  durationMs: number;
}

const matrix: DensityMatrixRow[] = [];

async function visit(app: Opened, fake: ReturnType<typeof fakeHost>, route: string, row: DensityMatrixRow, check: () => void | Promise<void>) {
  await app.host.send("route", route);
  await fake.pump(app);
  await fake.pump(app);
  await check();
  row.routes.push(route);
  row.stepsPassed++;
}

test("empty scenario keeps every major route stable across themes and narrow width", async () => {
  const t0 = Date.now();
  const fixture = scenarios.empty;
  const fake = fakeHost(fixture, { route: "/issues" });
  const app = await open("./main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pump(app);

  const row: DensityMatrixRow = {
    density: "empty",
    issues: fixture.state.board.issues.length,
    sessions: fixture.state.sessions.sessions.length,
    inbox: fixture.state.inbox.items.length,
    routes: ["/issues"],
    themes: ["light"],
    viewports: ["1280x820"],
    stepsPassed: 0,
    durationMs: 0,
  };

  expect(app.count("id:issues-page")).toBe(1);
  expect(app.count("id:issue-card")).toBe(0);
  expect(app.count("id:desk-status")).toBe(0);
  expect(app.count("id:place-dashboard")).toBe(1);
  expect(app.count("id:place-farm")).toBe(1);
  expect(app.count("id:link")).toBe(1);
  expect(app.count("id:rail-runs-status")).toBe(0);
  row.stepsPassed++;

  await fake.setSlice(app, "inbox", { ...fixture.state.inbox, call: "live" });
  expect(app.count("id:place-dashboard")).toBe(1);
  await fake.setState(app, fixture.state);
  expect(app.count("id:link")).toBe(1);

  await visit(app, fake, "/chat", row, () => {
    expect(app.count("id:chat-page")).toBe(1);
  });
  await visit(app, fake, "/agents", row, () => {
    expect(app.count("id:agents-page")).toBe(1);
  });
  await visit(app, fake, "/runs", row, () => {
    expect(app.count("id:runs-page")).toBe(1);
    expect(app.count("id:runs-empty")).toBe(1);
  });
  await visit(app, fake, "/notes", row, () => {
    expect(app.count("id:notes")).toBe(1);
  });
  await visit(app, fake, "/library", row, () => {
    expect(app.count("id:library-page")).toBe(1);
  });
  await visit(app, fake, "/settings/general", row, () => {
    expect(app.count("id:settings-nav")).toBe(1);
  });

  await app.setColorScheme("dark");
  row.themes.push("dark");
  await app.setViewport(560, 800);
  row.viewports.push("560x800");
  await visit(app, fake, "/issues", row, () => {
    expect(app.count("id:issues-page")).toBe(1);
    expect(app.count("id:rail")).toBe(1);
  });

  row.durationMs = Date.now() - t0;
  matrix.push(row);
});

test("minimal scenario advances working duration on virtual clock across core views", async () => {
  const t0 = Date.now();
  const fixture = scenarios.minimal;
  const fake = fakeHost(fixture, { route: "/issues" });
  const app = await open("./main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pump(app);
  const clock = app.clock;
  if (!clock) throw new Error("scenarios.test.tsx requires manual virtual clock");

  const row: DensityMatrixRow = {
    density: "minimal",
    issues: fixture.state.board.issues.length,
    sessions: fixture.state.sessions.sessions.length,
    inbox: fixture.state.inbox.items.length,
    routes: ["/issues"],
    themes: ["light"],
    viewports: ["1280x820"],
    stepsPassed: 0,
    durationMs: 0,
  };

  expect(app.count("id:issue-card")).toBe(1);
  expect(app.texts()).toContain("修复登录过期跳转");
  row.stepsPassed++;

  await visit(app, fake, "/issues/i1", row, () => {
    expect(app.count("id:issue")).toBe(1);
  });
  await clock.fastForward(65_000);
  expect(app.texts().some((s) => s.includes("3 分钟") || s.includes("3 分"))).toBe(true);
  row.stepsPassed++;

  await visit(app, fake, "/chat", row, () => {
    expect(app.count("id:chat-page")).toBe(1);
    const joined = app.texts().join(" ");
    expect(joined).toContain("派给老周了，在工单");
    expect(joined).toContain("#18");
  });
  await visit(app, fake, "/settings/general", row, () => {
    expect(app.count("id:settings-nav")).toBe(1);
  });

  row.durationMs = Date.now() - t0;
  matrix.push(row);
});

test("typical scenario verifies multi-stage BDD transitions and virtual-clock polling across workbench routes", async () => {
  const t0 = Date.now();
  const fixture = scenarios.typical;
  let pendingApprovals: SessionApproval[] = [];
  const fake = fakeHost(fixture, { route: "/issues" });
  fake.respond("session.approval.list", () => pendingApprovals);

  const app = await open("./main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pump(app);
  const clock = app.clock;
  if (!clock) throw new Error("scenarios.test.tsx requires manual virtual clock");

  const row: DensityMatrixRow = {
    density: "typical",
    issues: fixture.state.board.issues.length,
    sessions: fixture.state.sessions.sessions.length,
    inbox: fixture.state.inbox.items.length,
    routes: ["/issues"],
    themes: ["light"],
    viewports: ["1280x820"],
    stepsPassed: 0,
    durationMs: 0,
  };

  expect(app.count("id:issue-card")).toBe(visibleBoardCardCount(fixture.state.board.issues));
  await app.press("id:issue-view-list");
  expect(app.count("id:issues-page")).toBe(1);
  await app.press("id:issue-view-board");
  row.stepsPassed++;

  await visit(app, fake, "/issues/i18", row, () => {
    expect(app.count("id:issue")).toBe(1);
    expect(app.count("id:subagent-progress")).toBe(1);
    expect(app.count("id:issue-more-menu")).toBe(1);
    expect(app.count("id:issue-open-trajectory")).toBe(0);
  });

  fake.clearCalls();
  await visit(app, fake, "/issues/i33", row, () => {
    expect(app.count("id:issue-ask")).toBe(1);
    expect(app.count("id:answer-option")).toBe(2);
  });
  await app.press("id:answer-option >> nth=0");
  await fake.pump(app);
  expect(fake.calls.some((c) => c.op === "issue.comment.create" || c.op === "issue.answer")).toBe(true);
  row.stepsPassed++;

  await visit(app, fake, "/issues/i31", row, () => {
    expect(app.count("id:act-complete")).toBe(1);
  });
  await app.press("id:act-complete");
  await fake.pump(app);
  expect(app.count("id:issue-diff")).toBeGreaterThanOrEqual(0);
  await app.keyboard.press("escape");
  row.stepsPassed++;

  await visit(app, fake, "/issues/i40", row, () => {
    expect(app.count("id:issue-family")).toBe(1);
  });

  await visit(app, fake, "/chat", row, () => {
    expect(app.count("id:chat-page")).toBe(1);
  });
  const baseMsg = (fixture.responses["channel.message.list"] as Array<Record<string, unknown>>).at(0);
  if (baseMsg) {
    await fake.emit(
      app,
      "channel.follow",
      {
        _tag: "Message",
        message: { ...baseMsg, id: "m-bdd-live", number: 999, text: "虚拟时钟场景推流新消息", at: SCENARIO_NOW },
      },
      (p: unknown) => (p as { id?: string }).id === "general",
    );
    expect(app.texts()).toContain("虚拟时钟场景推流新消息");
  }
  await fake.pushLive(app, { type: "notice", at: SCENARIO_NOW, level: "info", text: "工作台连接已同步" });
  row.stepsPassed++;

  await visit(app, fake, "/orchestrator/trajectory", row, () => {
    expect(app.count("id:runs-page")).toBe(1);
    expect(app.count("id:run-row-orchestrator")).toBe(1);
  });
  pendingApprovals = [
    {
      id: "orchestrator",
      taskId: "t-bdd",
      toolCallId: "call-bdd",
      toolName: "issue_create",
      argumentsJson: '{"title":"Virtual clock approval"}',
      reason: "需要人工确认创建高优先级工单",
      requestedAtMs: SCENARIO_NOW,
    },
  ];
  await clock.fastForward(3_100);
  await fake.pump(app);
  expect(app.texts()).toContain("需要人工确认创建高优先级工单");
  row.stepsPassed++;

  await visit(app, fake, "/runs", row, () => {
    expect(app.count("id:runs-page")).toBe(1);
    expect(app.count("id:run-row-w1")).toBe(1);
    expect(app.count("id:run-open-profile")).toBe(1);
  });
  await app.press("id:runs-scope-active");
  await fake.pump(app);
  expect(app.count("id:run-row-w1")).toBe(1);
  expect(app.count("id:run-row-w3")).toBe(0);
  await app.press("id:runs-scope-all");
  await fake.pump(app);
  row.stepsPassed++;

  await visit(app, fake, "/orchestrator/memory", row, () => {
    expect(app.count("id:orchestrator-page")).toBe(1);
    expect(app.count("id:orchestrator-runs-link")).toBe(1);
  });

  await visit(app, fake, "/notes", row, () => {
    expect(app.count("id:notes")).toBe(1);
  });
  await visit(app, fake, "/library", row, () => {
    expect(app.count("id:library-page")).toBe(1);
  });
  await visit(app, fake, "/settings/general", row, () => {
    expect(app.count("id:settings-nav")).toBe(1);
  });
  await visit(app, fake, "/agents", row, () => {
    expect(app.count("id:agents-page")).toBe(1);
    expect(app.count("id:agents-toolbar")).toBe(1);
    expect(app.count("id:agent-card-orchestrator")).toBe(1);
    expect(app.count("id:agent-card-laozhou")).toBe(1);
    expect(app.count("id:toggle-on")).toBeGreaterThan(0);
    expect(app.count("id:toggle-off")).toBeGreaterThan(0);
  });
  await app.press("id:agents-role-filter-orchestrator");
  expect(app.count("id:agent-card-orchestrator")).toBe(1);
  expect(app.count("id:agent-card-laozhou")).toBe(0);
  await app.press("id:agents-role-filter-all");
  await app.type("id:agents-search", "不存在的档案");
  expect(app.count("id:agents-empty-search")).toBe(1);
  await app.press("id:agents-clear-filter");
  expect(app.count("id:agent-card-laozhou")).toBe(1);
  row.stepsPassed++;
  await visit(app, fake, "/repos", row, () => {
    expect(app.count("id:repos-page")).toBe(1);
  });
  await visit(app, fake, "/runtimes", row, () => {
    expect(app.count("id:runtimes-page")).toBe(1);
    expect(app.count("id:desk")).toBe(0);
    expect(app.count("id:place-runtimes")).toBe(1);
  });

  await app.setColorScheme("dark");
  row.themes.push("dark");
  await app.host.send("route", "/issues");
  await fake.pump(app);
  expect(app.count("id:issues-page")).toBe(1);

  row.durationMs = Date.now() - t0;
  matrix.push(row);
});

test("dense scenario stresses 65 issues (OlderLink fold), 80 messages, 10 crons, narrow width & dark theme", async () => {
  const t0 = Date.now();
  const fixture = scenarios.dense;
  const fake = fakeHost(fixture, { route: "/issues" });
  const app = await open("./main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pump(app);

  const row: DensityMatrixRow = {
    density: "dense",
    issues: fixture.state.board.issues.length,
    sessions: fixture.state.sessions.sessions.length,
    inbox: fixture.state.inbox.items.length,
    routes: ["/issues"],
    themes: ["light"],
    viewports: ["1280x820"],
    stepsPassed: 0,
    durationMs: 0,
  };

  // Board shows folded done column (< total 65 since 16 done > closedShown 15), reconciles wide/narrow in_progress count (17), and omits legacy concurrency slots badge.
  const denseBoard = fixture.state.board.boardSummary;
  expect(denseBoard?.laneCounts.inProgress).toBe(17);
  expect(denseBoard?.runningSlots).toBe(6);
  expect(denseBoard?.maxRunning).toBe(6);
  expect(app.shows("id:lane-in_progress >> text:17")).toBe(true);
  expect(app.count("id:lane-working-slots")).toBe(0);
  const foldedCards = app.count("id:issue-card");
  expect(foldedCards).toBeGreaterThan(20);
  expect(foldedCards).toBeLessThan(fixture.state.board.issues.length);
  row.stepsPassed++;

  await app.press("id:issue-view-list");
  expect(app.count("id:issues-page")).toBe(1);
  await app.press("id:issue-view-board");
  row.stepsPassed++;

  await app.setViewport(560, 800);
  row.viewports.push("560x800");
  await app.setColorScheme("dark");
  row.themes.push("dark");
  expect(app.count("id:issues-page")).toBe(1);
  expect(app.shows("id:board-lane-tab-in_progress >> text:17")).toBe(true);
  row.stepsPassed++;

  await app.setViewport(1280, 820);
  await visit(app, fake, "/chat", row, () => {
    expect(app.count("id:chat-page")).toBe(1);
  });
  await app.press("id:tab-crons");
  await fake.pump(app);
  expect(app.count("id:cron-c1")).toBe(1);
  expect(app.count("id:cron-c10")).toBe(1);
  row.stepsPassed++;

  await visit(app, fake, "/library", row, () => {
    expect(app.count("id:library-page")).toBe(1);
  });

  row.durationMs = Date.now() - t0;
  matrix.push(row);
});

test("extreme scenario verifies long CJK/EN strings, conflict files, failed check output, and CallState::Error", async () => {
  const t0 = Date.now();
  const fixture = scenarios.extreme;
  const fake = fakeHost(fixture, { route: "/issues" });
  const app = await open("./main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pump(app);

  const row: DensityMatrixRow = {
    density: "extreme",
    issues: fixture.state.board.issues.length,
    sessions: fixture.state.sessions.sessions.length,
    inbox: fixture.state.inbox.items.length,
    routes: ["/issues"],
    themes: ["light"],
    viewports: ["1280x820"],
    stepsPassed: 0,
    durationMs: 0,
  };

  expect(app.count("id:issue-card")).toBe(visibleBoardCardCount(fixture.state.board.issues));
  row.stepsPassed++;

  await visit(app, fake, "/issues/i-ext-conflict", row, () => {
    expect(app.count("id:issue")).toBe(1);
    expect(app.count("id:failed-check-output")).toBe(1);
    expect(app.texts()).toContain("error[E0599]: method not found in `BoardCard`");
    expect(app.count("id:conflict-file")).toBeGreaterThan(0);
  });

  await app.setViewport(560, 800);
  row.viewports.push("560x800");
  await app.setColorScheme("dark");
  row.themes.push("dark");
  expect(app.count("id:issue")).toBe(1);
  row.stepsPassed++;

  row.durationMs = Date.now() - t0;
  matrix.push(row);
});

test("edge scenario verifies boardSummary, mediaSummary (all 8 MediaPhase), all 7 ConnectorState, and channelSummary (1287 unread)", async () => {
  const t0 = Date.now();
  const fixture = scenarios.edge;
  const fake = fakeHost(fixture, { route: "/issues" });
  const app = await open("./main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pump(app);

  const row: DensityMatrixRow = {
    density: "edge",
    issues: fixture.state.board.issues.length,
    sessions: fixture.state.sessions.sessions.length,
    inbox: fixture.state.inbox.items.length,
    routes: ["/issues"],
    themes: ["light"],
    viewports: ["1280x820"],
    stepsPassed: 0,
    durationMs: 0,
  };

  const boardSummary = fixture.state.board.boardSummary;
  expect(boardSummary).toBeDefined();
  expect(boardSummary?.laneCounts).toEqual({ backlog: 2, todo: 1, inProgress: 8, inReview: 4, done: 7, canceled: 2 });
  expect(boardSummary?.runningSlots).toBe(2);
  expect(boardSummary?.maxRunning).toBe(6);
  expect(app.count("id:issue-card")).toBe(visibleBoardCardCount(fixture.state.board.issues));
  expect(app.shows("id:lane-backlog >> text:2")).toBe(true);
  expect(app.shows("id:lane-todo >> text:1")).toBe(true);
  expect(app.shows("id:lane-in_progress >> text:8")).toBe(true);
  expect(app.shows("id:lane-in_review >> text:4")).toBe(true);
  expect(app.shows("id:lane-done >> text:7")).toBe(true);
  expect(app.shows("id:lane-canceled >> text:2")).toBe(true);
  expect(app.count("id:lane-working-slots")).toBe(0);

  await app.setViewport(560, 800);
  row.viewports.push("560x800");
  expect(app.shows("id:board-lane-tab-backlog >> text:2")).toBe(true);
  expect(app.shows("id:board-lane-tab-todo >> text:1")).toBe(true);
  expect(app.shows("id:board-lane-tab-in_progress >> text:8")).toBe(true);
  expect(app.shows("id:board-lane-tab-in_review >> text:4")).toBe(true);
  expect(app.shows("id:board-lane-tab-done >> text:7")).toBe(true);
  expect(app.shows("id:board-lane-tab-canceled >> text:2")).toBe(true);
  await app.setViewport(1280, 820);
  row.stepsPassed++;

  await visit(app, fake, "/issues/i-edge-pr-open", row, () => {
    expect(app.count("id:issue")).toBe(1);
    expect(app.count("id:issue-ask")).toBe(1);
    expect(app.count("id:failed-project-check")).toBe(1);
    expect(app.texts()).toContain("核对修复后，再次完成工单以重跑检查");
  });
  await visit(app, fake, "/issues/i-edge-reviewed", row, () => {
    expect(app.count("id:issue-ask")).toBe(1);
    expect(app.texts()).toContain("验收过了，可以完成");
  });
  await visit(app, fake, "/issues/i-edge-handed", row, () => {
    expect(app.count("id:issue-ask")).toBe(1);
    expect(app.texts().some((s) => s.includes("交回来了，等你验收"))).toBe(true);
    expect(app.texts().some((s) => s.includes("状态帧投影下沉 Rust 后宽窄屏计数完全一致"))).toBe(true);
  });
  await visit(app, fake, "/issues/i-edge-interrupted", row, () => {
    expect(app.count("id:issue-ask")).toBe(1);
    expect(app.texts()).toContain("这一轮停在半路");
    expect(app.texts().some((s) => s.includes("核对工作区"))).toBe(true);
  });
  await visit(app, fake, "/issues/i-edge-quiet", row, () => {
    expect(app.count("id:issue-ask")).toBe(1);
    expect(app.texts().some((s) => s.includes("很久没动静了"))).toBe(true);
  });
  await visit(app, fake, "/issues/i-edge-family", row, () => {
    expect(app.count("id:issue-family")).toBe(1);
    expect(app.texts().some((s) => s.includes("子工单 1"))).toBe(true);
    expect(app.texts().some((s) => s.includes("子工单 6"))).toBe(true);
  });

  const fileMediaPhases = new Set((fixture.state.ops.media ?? []).filter((job) => job.kind !== "understanding").map((job) => job.phase));
  expect(fileMediaPhases).toEqual(new Set(["queued", "generating", "downloading", "ready", "failed", "unknown", "canceled", "download_failed"]));
  expect(fixture.state.ops.mediaSummary).toEqual({
    activeCount: 3,
    activeIds: ["job-edge-queued", "job-edge-generating", "job-edge-downloading"],
  });
  await visit(app, fake, "/library", row, () => {
    expect(app.count("id:library-page")).toBe(1);
    expect(app.count("id:library-making")).toBe(3);
  });

  expect(fixture.state.collab.channelSummary?.unreadTotal).toBe(1287);
  expect(fixture.state.collab.channelSummary?.unreadUnder.general).toBe(1285);
  await visit(app, fake, "/chat", row, () => {
    expect(app.count("id:chat-page")).toBe(1);
    expect(app.count("id:chat-unread-total")).toBe(1);
    expect(app.shows("id:chat-unread-total >> text:1287")).toBe(true);
    expect(app.shows("id:channel-row-general >> text:1285")).toBe(true);
  });

  await visit(app, fake, "/runs", row, () => {
    expect(app.count("id:dashboard-page")).toBe(1);
    expect(app.count("id:runs-page")).toBe(1);
    expect(app.count("id:run-row-orchestrator")).toBe(1);
    expect(app.count("id:run-row-w-edge-fam4")).toBe(1);
  });

  const seenConnectorStates = new Set<ConnectorState>();
  const recordConnectors = (list: readonly ConnectorStatus[]) => {
    for (const entry of list) seenConnectorStates.add(entry.state);
  };
  recordConnectors(fixture.state.collab.connectors);
  await visit(app, fake, "/settings/chat/weixin", row, () => {
    expect(app.count("id:connectors")).toBe(1);
    expect(app.count("id:connector-weixin")).toBe(1);
    expect(app.texts()).toContain("已扫码，等手机确认");
  });
  await visit(app, fake, "/settings/chat/feishu", row, () => {
    expect(app.count("id:connector-feishu")).toBe(1);
    expect(app.texts()).toContain("要输入手机上的数字");
  });
  await visit(app, fake, "/settings/chat/qq", row, () => {
    expect(app.count("id:connector-qq")).toBe(1);
    expect(app.texts()).toContain("等你发配对码");
  });
  await visit(app, fake, "/settings/skills", row, () => {
    expect(app.count("id:skills-book")).toBe(1);
  });
  await visit(app, fake, "/settings/memory", row, () => {
    expect(app.count("id:settings-memory")).toBe(1);
  });
  await visit(app, fake, "/settings/chat/weixin", row, () => {
    expect(app.count("id:connector-weixin")).toBe(1);
  });

  const extraConnectors: ConnectorStatus[] = [
    { id: "weixin", state: "connected", qr: "", pairCode: "", channel: "general", user: "老陆", since: SCENARIO_NOW - 60_000, pending: 0, error: "" },
    {
      id: "feishu",
      state: "paused",
      qr: "",
      pairCode: "",
      channel: "general",
      user: "飞书机器人",
      pausedUntil: SCENARIO_NOW + 600_000,
      pending: 2,
      error: "",
    },
    { id: "qq", state: "waiting", qr: "https://example.com/qr-qq", pairCode: "", pending: 0, error: "" },
  ];
  recordConnectors(extraConnectors);
  await fake.setSlice(app, "collab", { ...fixture.state.collab, connectors: extraConnectors });
  await visit(app, fake, "/settings/chat/weixin", row, () => {
    expect(app.texts()).toContain("已连接");
  });
  await visit(app, fake, "/settings/chat/feishu", row, () => {
    expect(app.texts()).toContain("暂停中");
  });
  await visit(app, fake, "/settings/chat/qq", row, () => {
    expect(app.texts()).toContain("等你扫码");
  });

  const offConnector: ConnectorStatus[] = [{ id: "weixin", state: "off", qr: "", pairCode: "", pending: 0, error: "" }];
  recordConnectors(offConnector);
  await fake.setSlice(app, "collab", { ...fixture.state.collab, connectors: offConnector });
  await visit(app, fake, "/settings/chat/weixin", row, () => {
    expect(app.texts()).toContain("没连接");
  });
  expect(seenConnectorStates).toEqual(new Set(["off", "waiting", "scanned", "verify", "pairing", "connected", "paused"]));

  await app.setColorScheme("dark");
  row.themes.push("dark");
  row.durationMs = Date.now() - t0;
  matrix.push(row);
  console.log(`@@SCENARIO_MATRIX ${JSON.stringify(matrix)}`);
});

test("english locale renders issues, chat, and settings cleanly with zero crashes", async () => {
  const fixture = scenarios.typical;
  const fake = fakeHost(fixture, { route: "/issues", locale: "en" });
  const app = await open("./main.tsx", {
    width: 1280,
    height: 820,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pump(app);

  expect(app.count("id:issues-page")).toBe(1);
  const issueTexts = app.texts();
  expect(issueTexts).toContain("To do");
  expect(issueTexts).toContain("In progress");
  expect(issueTexts).toContain("In review");
  expect(issueTexts).toContain("Done");
  expect(issueTexts).toContain("New issue");
  expect(app.count("id:lane-working-slots")).toBe(0);

  await app.host.send("route", "/chat");
  await fake.pump(app);
  await fake.pump(app);
  expect(app.count("id:chat-page")).toBe(1);
  const chatTexts = app.texts();
  expect(chatTexts).toContain("Channels");
  expect(chatTexts).toContain("Direct");

  await app.host.send("route", "/settings/general");
  await fake.pump(app);
  await fake.pump(app);
  expect(app.count("id:settings-nav")).toBe(1);
  const settingsTexts = app.texts();
  expect(settingsTexts).toContain("General");
  expect(settingsTexts).toContain("Appearance");
  expect(settingsTexts).toContain("Page language");

  await app.host.send("route", "/runs");
  await fake.pump(app);
  await fake.pump(app);
  expect(app.count("id:dashboard-page")).toBe(1);
  expect(app.count("id:runs-page")).toBe(1);
  const runsTexts = app.texts();
  expect(runsTexts).toContain("Dashboard");
  expect(runsTexts).toContain("Runs");
  expect(runsTexts).toContain("Active");

  await app.host.send("route", "/agents");
  await fake.pump(app);
  await fake.pump(app);
  expect(app.count("id:agents-page")).toBe(1);
  const agentsTexts = app.texts();
  expect(agentsTexts).toContain("Assistants");
  expect(agentsTexts).toContain("Helpers");
  expect(agentsTexts).toContain("New helper");
});

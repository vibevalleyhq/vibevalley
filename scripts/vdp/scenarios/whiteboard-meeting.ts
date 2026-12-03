import { defineScenario } from "@vibevalley/vdp";

interface BoardRect {
  readonly id: string;
  readonly x: number;
  readonly y: number;
  readonly w: number;
  readonly h: number;
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function readEndpointId(v: unknown): string | undefined {
  return isRecord(v) && typeof v.id === "string" ? v.id : undefined;
}

function rectsOverlap(a: BoardRect, b: BoardRect): boolean {
  return a.x < b.x + b.w - 0.5 && a.x + a.w > b.x + 0.5 && a.y < b.y + b.h - 0.5 && a.y + a.h > b.y + 0.5;
}

function assertZeroOverlap(rects: readonly BoardRect[], label: string): void {
  for (let i = 0; i < rects.length; i++) {
    for (let j = i + 1; j < rects.length; j++) {
      const a = rects[i];
      const b = rects[j];
      if (a && b && rectsOverlap(a, b)) {
        throw new Error(`${label}: overlap between ${a.id} (${a.x},${a.y},${a.w}x${a.h}) and ${b.id} (${b.x},${b.y},${b.w}x${b.h})`);
      }
    }
  }
}

export const whiteboardMeetingScenario = defineScenario({
  id: "whiteboard-meeting",
  description:
    "5-Act 30-minute War-Room Whiteboard Meeting: blank board -> MOSS Live topics -> Antigravity 6-node flowchart -> Claude Code risks & Media visual -> decisions/todos -> one-click organize into Architecture template -> Light/Dark shots -> Wrap up minutes Doc + Issues",
  async run(v) {
    await v.resize(v.viewport.width, v.viewport.height);

    const agentMoss = {
      id: "agent:moss-live",
      name: "MOSS Live",
      avatar: "avatar-product",
      color: "water",
      status: "语音纪要与归类…",
    };
    const agentAntigravity = {
      id: "agent:antigravity",
      name: "Antigravity",
      avatar: "avatar-architect",
      color: "accent",
      status: "绘制架构流程图…",
    };
    const agentClaude = {
      id: "agent:claude-code",
      name: "Claude Code",
      avatar: "avatar-collector",
      color: "leaf",
      status: "核验代码约束…",
    };
    const agentMedia = {
      id: "agent:media",
      name: "Media",
      avatar: "avatar-product",
      color: "wheat",
      status: "贴入视觉草图…",
    };

    // Act 1 (Opening): Blank board, enter Meeting Mode, MOSS Live posts 3 goal/problem topic stickies.
    const board = await v.rpc("note.create", {
      title: "30分钟技术架构作战室 · OAuth 刷新与异步队列",
      noteType: "canvas",
      sortOrder: 1,
    });

    await v.nav(`/notes/${board.id}`);
    await v.waitRoute(`/notes/${board.id}`);
    await v.wait("note-canvas-view");
    await v.wait("wb-meeting-toggle");
    await v.wait("wb-empty-starter");

    await v.press("wb-meeting-toggle");
    await v.wait("wb-meeting-bar");
    await v.assertPresent("wb-meeting-selection");
    await v.assertPresent("wb-meeting-templates-trigger");
    await v.assertPresent("wb-meeting-wrap-up");

    for (const [stickyId, title, body] of [
      ["stk_goal_sla", "目标：令牌刷新 p99 < 80ms", "杜绝高并发 401 雪崩与重复登出"],
      ["stk_goal_scope", "边界：本期不改老版 Session Cookie", "仅覆盖桌面端与移动端 OAuth2 主链路"],
      ["stk_goal_qps", "吞吐预估：峰值 12k req/s 并发续期", "需在网关层合并同用户并发刷新请求"],
    ] as const) {
      await v.rpc("note.canvas.addSticky", {
        id: board.id,
        stickyId,
        category: "topic",
        title,
        body,
        agent: agentMoss,
      });
    }

    // Act 2 (Architecture): Antigravity draws a 6-node multi-branch flowchart with 6 labeled arrows.
    await v.rpc("note.canvas.drawFlowchart", {
      id: board.id,
      frameTitle: "Antigravity · OAuth 刷新与异步队列草图",
      frameFill: "lavender",
      direction: "lr",
      nodes: [
        { id: "n_client", title: "客户端 SDK", body: "macOS / Mobile 请求拦截", badge: "Edge", shape: "pill", fill: "leaf" },
        { id: "n_gw", title: "API 网关", body: "JWT 校验 + 401 识别", badge: "Gateway", shape: "card", fill: "water" },
        { id: "n_lock", title: "KeyLock 合并器", body: "同用户并发刷新合并为 1 次", badge: "Mutex", shape: "diamond", fill: "sun" },
        { id: "n_idp", title: "OAuth IdP 服务", body: "轮换 Refresh Token + 审计", badge: "Auth", shape: "card", fill: "lavender" },
        { id: "n_queue", title: "异步任务队列", body: "解耦慢通知、日志与 Webhook", badge: "Async", shape: "card", fill: "peach" },
        { id: "n_store", title: "SQLite / Redis", body: "令牌黑名单与幂等状态", badge: "Store", shape: "cylinder", fill: "water" },
      ],
      edges: [
        { id: "e_client_gw", from: "n_client", to: "n_gw", label: "HTTPS / Bearer" },
        { id: "e_gw_lock", from: "n_gw", to: "n_lock", label: "Token 过期" },
        { id: "e_lock_idp", from: "n_lock", to: "n_idp", label: "单飞续期" },
        { id: "e_idp_store", from: "n_idp", to: "n_store", label: "写新令牌", style: "dashed" },
        { id: "e_gw_queue", from: "n_gw", to: "n_queue", label: "异步投递", style: "dashed" },
        { id: "e_queue_store", from: "n_queue", to: "n_store", label: "落盘回执" },
      ],
      agent: agentAntigravity,
    });

    // Act 3 (Code Check & Visuals): Claude Code posts code constraints and Media pins concept wireframe.
    await v.rpc("note.canvas.addSticky", {
      id: board.id,
      stickyId: "stk_code_replay",
      category: "risk",
      title: "旧版客户端并发重放窗口",
      body: "新旧 Token 需保留 15s 宽限期防误踢",
      agent: agentClaude,
    });
    await v.rpc("note.canvas.addSticky", {
      id: board.id,
      stickyId: "stk_code_timeout",
      category: "risk",
      title: "KeyLock 分片超时防死锁",
      body: "单次 IdP 续期强制 2.5s 超时与快速失败",
      agent: agentClaude,
    });
    await v.rpc("note.canvas.pinImage", {
      id: board.id,
      elementId: "img_warroom_wireframe",
      uri: "asset/oauth-warroom-wireframe.png",
      alt: "OAuth 刷新链路与队列监控草图",
      agent: agentMedia,
    });

    // Act 4 (Interrupt & Decisions): MOSS Live posts 2 risks, 2 decisions, and 3 concrete todos.
    for (const [stickyId, category, title, body] of [
      ["stk_risk_backpressure", "risk", "队列积压时的背压降级", "超过 50k 堆积自动切快速通道并告警"],
      ["stk_risk_clock", "risk", "多端时钟漂移导致提前失效", "按服务端 Date 头校准 30s 预刷新缓冲"],
      ["stk_dec_singleflight", "decision", "采用单飞 KeyLock + 15s 双令牌宽限", "兼顾零雪崩与老版本平滑过渡"],
      ["stk_dec_async", "decision", "慢路径统一走异步队列 + 幂等键", "主链路 P99 稳定控制在 45ms 内"],
      ["stk_todo_keylock", "todo", "实现网关单飞 KeyLock 刷新中间件", "含 2.5s 超时保护与并发单测覆盖"],
      ["stk_todo_queue", "todo", "为异步队列接入背压阈值与指标看板", "超过 50k 触发告警与降级开关"],
      ["stk_todo_loadtest", "todo", "补齐 15s 双令牌宽限期集成压测", "验证 12k req/s 并发零 401 误踢"],
    ] as const) {
      await v.rpc("note.canvas.addSticky", {
        id: board.id,
        stickyId,
        category,
        title,
        body,
        agent: agentMoss,
      });
    }

    await v.wait("wb-el-n_client");
    await v.wait("wb-el-stk_todo_loadtest");

    // Act 5 (Organize & Wrap Up): One-click Organize via UI Popover -> Light/Dark shots -> Wrap up.
    await v.press("wb-meeting-templates-trigger");
    await v.wait("wb-meeting-templates-menu");
    await v.press("wb-tpl-organize-architecture");

    await v.wait("wb-el-tpl_architecture_z1");
    await v.wait("wb-el-tpl_architecture_z2");
    await v.wait("wb-el-tpl_architecture_z3");
    await v.wait("wb-el-tpl_architecture_z4");

    // Verify organized board geometry: 4 non-overlapping template frames, zero intra-frame overlap, all 6 arrows bound.
    const boardFile = await v.rpc("note.file.get", { id: board.id, path: "structure/board.json" });
    const parsedRaw: unknown = JSON.parse(boardFile.content);
    const elsRaw = isRecord(parsedRaw) && isRecord(parsedRaw.elements) ? parsedRaw.elements : undefined;
    if (!elsRaw) {
      throw new Error("Expected structure/board.json to contain an elements object");
    }
    const els: Record<string, Record<string, unknown>> = {};
    for (const [k, val] of Object.entries(elsRaw)) {
      if (isRecord(val)) els[k] = val;
    }

    const expectedFrames = ["tpl_architecture_z1", "tpl_architecture_z2", "tpl_architecture_z3", "tpl_architecture_z4"];
    const frameRects: BoardRect[] = expectedFrames.map((fid) => {
      const f = els[fid];
      if (!f) throw new Error(`Expected organized template frame ${fid} to exist`);
      return { id: fid, x: Number(f.x), y: Number(f.y), w: Number(f.w), h: Number(f.h) };
    });
    assertZeroOverlap(frameRects, "organized-template-frames");

    for (const fid of expectedFrames) {
      const childRects: BoardRect[] = Object.entries(els)
        .filter(([, el]) => el.parentId === fid && el.type !== "arrow" && el.type !== "edge")
        .map(([id, el]) => ({ id, x: Number(el.x), y: Number(el.y), w: Number(el.w), h: Number(el.h) }));
      assertZeroOverlap(childRects, `organized-children-${fid}`);
    }

    for (const [edgeId, fromId, toId] of [
      ["e_client_gw", "n_client", "n_gw"],
      ["e_gw_lock", "n_gw", "n_lock"],
      ["e_lock_idp", "n_lock", "n_idp"],
      ["e_idp_store", "n_idp", "n_store"],
      ["e_gw_queue", "n_gw", "n_queue"],
      ["e_queue_store", "n_queue", "n_store"],
    ] as const) {
      const edge = els[edgeId];
      if (!edge || readEndpointId(edge.from) !== fromId || readEndpointId(edge.to) !== toId) {
        throw new Error(`Expected arrow ${edgeId} to remain bound from ${fromId} to ${toId}`);
      }
      if (edge.parentId !== "tpl_architecture_z2") {
        throw new Error(`Expected arrow ${edgeId} to move into tpl_architecture_z2, got ${String(edge.parentId)}`);
      }
    }

    // Clear stale pre-organize region highlights, then refresh live presence badges on organized targets.
    const now = Date.now();
    const peers = [
      { ...agentAntigravity, selector: "n_lock", status: "审阅单飞刷新链路…" },
      { ...agentClaude, selector: "stk_code_timeout", status: "核验 15s 宽限约束…" },
      { ...agentMoss, selector: "stk_todo_keylock", status: "待办已归类，准备归档…" },
      { ...agentMedia, selector: "img_warroom_wireframe", status: "概念草图已归位…" },
    ];
    for (const peer of peers) {
      await v.rpc("note.presence.update", { id: board.id, peerId: peer.id });
    }
    for (const peer of peers) {
      await v.rpc("note.presence.update", {
        id: board.id,
        presence: {
          id: peer.id,
          name: peer.name,
          avatar: peer.avatar,
          color: peer.color,
          kind: "highlight",
          status: peer.status,
          nodeId: peer.selector,
          selector: peer.selector,
          path: "structure/board.json",
          updatedAt: now,
        },
      });
    }

    await v.wait("whiteboard-presence-badge-agent:antigravity");
    await v.wait("whiteboard-presence-badge-agent:claude-code");
    await v.wait("whiteboard-presence-badge-agent:moss-live");
    await v.settle(320);

    for (const theme of ["light", "dark"] as const) {
      await v.theme(theme);
      await v.settle(260);
      await v.assertPresent("wb-meeting-bar");
      await v.assertClean(`whiteboard-meeting-${theme}`);
      await v.shot(`whiteboard-meeting-${theme}`, {
        label: `30-Min War-Room Whiteboard Meeting Organized (${theme})`,
        settleMs: 200,
      });
    }

    // Trigger one-click Wrap up via the UI button and verify minutes Doc + all 3 created issues.
    await v.press("wb-meeting-wrap-up");
    await v.settle(600);
    const notes = await v.rpc("note.list", {});
    const minutesDoc = notes.find((n) => n.noteType === "doc" && n.parentId === board.id);
    if (!minutesDoc) {
      throw new Error("Expected meetingWrapUp to create a child Block Doc linked to the whiteboard");
    }
    const issues = await v.rpc("issue.list", {});
    for (const expectedTitle of ["实现网关单飞 KeyLock 刷新中间件", "为异步队列接入背压阈值与指标看板", "补齐 15s 双令牌宽限期集成压测"]) {
      const found = issues.find((i) => i.title.includes(expectedTitle));
      if (!found) {
        throw new Error(`Expected meetingWrapUp to create Issue containing "${expectedTitle}"`);
      }
    }
  },
});

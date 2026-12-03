import { defineScenario } from "@vibevalley/vdp";

export const whiteboardCollabScenario = defineScenario({
  id: "whiteboard-collab",
  description: "Multi-agent whiteboard collaborative editing: anti-overlap frames, flowchart, categorized stickies, pinned image, and live presence",
  async run(v) {
    await v.resize(v.viewport.width, v.viewport.height);

    const board = await v.rpc("note.create", {
      title: "AI 会议白板 · 多 Agent 实时协同",
      noteType: "canvas",
      sortOrder: 1,
    });

    // Allocate two non-overlapping Frames from concurrent local agents.
    const f1 = await v.rpc("note.canvas.allocateFrame", {
      id: board.id,
      title: "Claude Code · 语音总控与白板架构",
      width: 780,
      height: 360,
      fill: "water",
      agent: {
        id: "agent:claude",
        name: "Claude Code",
        avatar: "avatar-architect",
        color: "water",
        status: "分配架构区…",
      },
    });

    const f2 = await v.rpc("note.canvas.allocateFrame", {
      id: board.id,
      title: "Codex · 会议速记与风险待办",
      width: 520,
      height: 360,
      fill: "leaf",
      agent: {
        id: "agent:codex",
        name: "Codex",
        avatar: "avatar-collector",
        color: "leaf",
        status: "分配速记区…",
      },
    });

    // Agent 1 draws an auto-laid-out architecture flowchart atomically inside Frame 1.
    await v.rpc("note.canvas.drawFlowchart", {
      id: board.id,
      frameId: f1.frameId,
      direction: "lr",
      nodes: [
        { id: "n_moss", title: "MOSS Live 语音总控", body: "全双工语音 + 实时打断", badge: "Voice", shape: "pill", fill: "leaf" },
        { id: "n_orch", title: "白板调度中枢", body: "Frame 防重叠 + Loro CRDT", badge: "Hub", shape: "card", fill: "water" },
        { id: "n_agents", title: "本机专家 Agent 群", body: "Claude / Codex / Vivian", badge: "MCP", shape: "card", fill: "lavender" },
      ],
      edges: [
        { from: "n_moss", to: "n_orch", label: "Tool Call" },
        { from: "n_orch", to: "n_agents", label: "并行派单", style: "dashed" },
      ],
      agent: {
        id: "agent:claude",
        name: "Claude Code",
        avatar: "avatar-architect",
        color: "water",
        status: "绘制流程图…",
      },
    });

    // Agent 2 posts categorized sticky notes inside Frame 2.
    await v.rpc("note.canvas.addSticky", {
      id: board.id,
      frameId: f2.frameId,
      category: "topic",
      title: "多 Agent 并发画布写入",
      body: "按元素粒度落 LoroMap 避免覆盖",
      agent: { id: "agent:codex", name: "Codex", avatar: "avatar-collector", color: "leaf", status: "贴议题便签…" },
    });
    await v.rpc("note.canvas.addSticky", {
      id: board.id,
      frameId: f2.frameId,
      category: "decision",
      title: "Frame 自动防重叠分配",
      body: "服务端 per-note lock 串行排布",
      agent: { id: "agent:codex", name: "Codex", avatar: "avatar-collector", color: "leaf", status: "贴结论便签…" },
    });
    await v.rpc("note.canvas.addSticky", {
      id: board.id,
      frameId: f2.frameId,
      category: "risk",
      title: "高速并发光标防闪烁",
      body: "平滑插值 + 80ms 节流广播",
      agent: { id: "agent:codex", name: "Codex", avatar: "avatar-collector", color: "leaf", status: "记录风险便签…" },
    });
    await v.rpc("note.canvas.addSticky", {
      id: board.id,
      frameId: f2.frameId,
      category: "todo",
      title: "Phase 2 接入 MOSS Live",
      body: "绑定语音工具调用与增量修正",
      agent: { id: "agent:codex", name: "Codex", avatar: "avatar-collector", color: "leaf", status: "整理待办便签…" },
    });

    // Agent 3 pins a generated visual reference image card beside Frame 2.
    await v.rpc("note.canvas.pinImage", {
      id: board.id,
      nearElementId: f2.frameId,
      uri: "asset/war-room-concept.png",
      alt: "AI 会议白板视觉参考图",
      agent: {
        id: "agent:vivian",
        name: "Vivian · 视觉设计",
        avatar: "avatar-product",
        color: "wheat",
        status: "贴入视觉参考图…",
      },
    });

    await v.nav(`/notes/${board.id}`);
    await v.waitRoute(`/notes/${board.id}`);
    await v.wait("note-canvas-view");
    await v.wait("wb-el-n_moss");
    await v.wait("wb-el-n_orch");
    await v.wait("wb-el-n_agents");
    await v.wait("whiteboard-presence-badge-agent:claude");
    await v.wait("whiteboard-presence-badge-agent:codex");
    await v.wait("whiteboard-presence-badge-agent:vivian");

    for (const theme of ["light", "dark"] as const) {
      await v.theme(theme);
      await v.settle(240);
      await v.assertPresent("whiteboard-presence-badge-agent:claude");
      await v.assertPresent("whiteboard-presence-badge-agent:codex");
      await v.assertPresent("whiteboard-presence-badge-agent:vivian");
      await v.assertClean(`whiteboard-collab-${theme}`);
      await v.shot(`whiteboard-collab-${theme}`, {
        label: `Multi-Agent Whiteboard Collaboration (${theme})`,
        settleMs: 180,
      });
    }
  },
});

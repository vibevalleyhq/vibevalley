import { defineScenario } from "@vibevalley/vdp";

export const whiteboardMeetingScenario = defineScenario({
  id: "whiteboard-meeting",
  description: "End-to-end Whiteboard Meeting Mode: toggle bar, multi-agent frames/flowchart/stickies, wrap-up into minutes Doc + Issues, and Light/Dark shots",
  async run(v) {
    await v.resize(v.viewport.width, v.viewport.height);

    const board = await v.rpc("note.create", {
      title: "AI 会议室 · 白板实时协作",
      noteType: "canvas",
      sortOrder: 1,
    });

    const f1 = await v.rpc("note.canvas.allocateFrame", {
      id: board.id,
      title: "Claude Code · 语音总控架构",
      width: 740,
      height: 340,
      fill: "water",
      agent: {
        id: "agent:claude",
        name: "Claude Code",
        avatar: "avatar-architect",
        color: "water",
        status: "绘制架构图…",
      },
    });

    await v.rpc("note.canvas.drawFlowchart", {
      id: board.id,
      frameId: f1.frameId,
      direction: "lr",
      nodes: [
        { id: "m_moss", title: "MOSS Live 语音总控", body: "全双工语音 + 实时打断", badge: "Voice", shape: "pill", fill: "leaf" },
        { id: "m_host", title: "VoiceAgentHost", body: "Fast 工具 + AsyncDispatch", badge: "Rust", shape: "card", fill: "water" },
        { id: "m_board", title: "协同白板 CRDT", body: "Frame 防重叠 + 散会归档", badge: "Loro", shape: "card", fill: "lavender" },
      ],
      edges: [
        { from: "m_moss", to: "m_host", label: "Tool Call" },
        { from: "m_host", to: "m_board", label: "增量同步", style: "dashed" },
      ],
      agent: {
        id: "agent:claude",
        name: "Claude Code",
        avatar: "avatar-architect",
        color: "water",
        status: "绘制架构图…",
      },
    });

    const f2 = await v.rpc("note.canvas.allocateFrame", {
      id: board.id,
      title: "Codex · 会议结论与待办",
      width: 500,
      height: 340,
      fill: "leaf",
      agent: {
        id: "agent:codex",
        name: "Codex",
        avatar: "avatar-collector",
        color: "leaf",
        status: "记录会议便签…",
      },
    });

    await v.rpc("note.canvas.addSticky", {
      id: board.id,
      frameId: f2.frameId,
      category: "decision",
      title: "会议模式悬浮栏与散会归档",
      body: "一键沉淀块文档纪要并批量转工单",
      agent: { id: "agent:codex", name: "Codex", avatar: "avatar-collector", color: "leaf", status: "记录结论…" },
    });
    await v.rpc("note.canvas.addSticky", {
      id: board.id,
      frameId: f2.frameId,
      category: "risk",
      title: "浅深双主题对比度核验",
      body: "确保悬浮栏不遮挡画布工具栏",
      agent: { id: "agent:codex", name: "Codex", avatar: "avatar-collector", color: "leaf", status: "记录风险…" },
    });
    await v.rpc("note.canvas.addSticky", {
      id: board.id,
      frameId: f2.frameId,
      category: "todo",
      title: "验收白板会议散会归档流程",
      body: "核对会议纪要文档与自动创建的工单",
      agent: { id: "agent:codex", name: "Codex", avatar: "avatar-collector", color: "leaf", status: "记录待办…" },
    });

    await v.nav(`/notes/${board.id}`);
    await v.waitRoute(`/notes/${board.id}`);
    await v.wait("note-canvas-view");
    await v.wait("wb-el-m_moss");
    await v.wait("wb-meeting-toggle");

    // Toggle Meeting Mode on and verify floating meeting bar.
    await v.press("wb-meeting-toggle");
    await v.wait("wb-meeting-bar");
    await v.assertPresent("wb-meeting-selection");
    await v.assertPresent("wb-meeting-wrap-up");

    for (const theme of ["light", "dark"] as const) {
      await v.theme(theme);
      await v.settle(240);
      await v.assertPresent("wb-meeting-bar");
      await v.assertClean(`whiteboard-meeting-${theme}`);
      await v.shot(`whiteboard-meeting-${theme}`, {
        label: `Whiteboard Meeting Mode Active (${theme})`,
        settleMs: 180,
      });
    }

    // Trigger one-click Wrap up via the UI button and verify minutes Doc + created issues.
    await v.press("wb-meeting-wrap-up");
    await v.settle(600);
    const notes = await v.rpc("note.list", {});
    const minutesDoc = notes.find((n) => n.noteType === "doc" && n.parentId === board.id);
    if (!minutesDoc) {
      throw new Error("Expected meetingWrapUp to create a child Block Doc linked to the whiteboard");
    }
    const issues = await v.rpc("issue.list", {});
    const createdIssue = issues.find((i) => i.title.includes("验收白板会议散会归档流程"));
    if (!createdIssue) {
      throw new Error("Expected meetingWrapUp to create an Issue from the todo sticky");
    }
  },
});

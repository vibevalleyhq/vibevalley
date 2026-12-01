import type { NoteId } from "@vibevalley/protocol";
import { defineScenario, flattenLayoutDump, type VdpScenarioContext, type VdpUiBounds } from "@vibevalley/vdp";

import { seedNoteShowcase } from "../fixtures/note.ts";

interface BlockEditorProbe {
  readonly focusedBlockId: string | null;
  readonly activeTestId: string | null;
  readonly value: string;
  readonly selection: { readonly start: number; readonly end: number } | null;
  readonly caretBounds: VdpUiBounds | null;
  readonly caretPageBounds: VdpUiBounds | null;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function parseBounds(value: unknown): VdpUiBounds | null {
  if (value === null) return null;
  if (isRecord(value) && typeof value.x === "number" && typeof value.y === "number" && typeof value.width === "number" && typeof value.height === "number") {
    return { x: value.x, y: value.y, width: value.width, height: value.height };
  }
  throw new Error("Invalid caret bounds in doc-editor-probe");
}

function parseEditorProbe(raw: unknown): BlockEditorProbe {
  if (!isRecord(raw) || typeof raw.value !== "string") {
    throw new Error("Invalid doc-editor-probe payload");
  }
  const focusedBlockId = raw.focusedBlockId === null || typeof raw.focusedBlockId === "string" ? raw.focusedBlockId : null;
  const activeTestId = raw.activeTestId === null || typeof raw.activeTestId === "string" ? raw.activeTestId : null;
  const sel = raw.selection;
  const selection =
    sel === null ? null : isRecord(sel) && typeof sel.start === "number" && typeof sel.end === "number" ? { start: sel.start, end: sel.end } : null;
  return {
    focusedBlockId,
    activeTestId,
    value: raw.value,
    selection,
    caretBounds: parseBounds(raw.caretBounds ?? null),
    caretPageBounds: parseBounds(raw.caretPageBounds ?? null),
  };
}

async function readBounds(v: VdpScenarioContext, testId: string): Promise<VdpUiBounds> {
  const res = await v.query({ testId });
  const node = res.nodes.find((n) => n.bounds !== undefined && n.bounds !== null);
  if (!node?.bounds) {
    throw new Error(`Expected bounds on "${testId}" (found ${res.nodes.length} node(s))`);
  }
  return node.bounds;
}

async function readEditorProbe(v: VdpScenarioContext): Promise<BlockEditorProbe> {
  const res = await v.query({ testId: "doc-editor-probe" });
  const rawText = res.nodes[0]?.text;
  if (!rawText) {
    throw new Error("doc-editor-probe returned empty text");
  }
  const parsedJson: unknown = JSON.parse(rawText);
  return parseEditorProbe(parsedJson);
}

async function publishEditorCursor(
  v: VdpScenarioContext,
  noteId: NoteId,
  opts: { readonly blockId: string; readonly status: string; readonly offset?: number | undefined },
): Promise<void> {
  await v.rpc("note.presence.update", {
    id: noteId,
    presence: {
      id: "agent:frontend",
      name: "林徽 · 前端研发",
      avatar: "avatar-frontend",
      color: "water",
      kind: "cursor",
      path: "structure/doc.json",
      nodeId: opts.blockId,
      selector: opts.blockId,
      ...(opts.offset !== undefined ? { offset: opts.offset } : {}),
      status: opts.status,
      updatedAt: Date.now(),
    },
  });
}

function assertInvariant(cond: boolean, message: string): void {
  if (!cond) {
    throw new Error(`WYSIWYG editor invariant failed: ${message}`);
  }
}

export const docEditorScenario = defineScenario({
  id: "doc-editor",
  description: "WYSIWYG Block Doc caret hit-testing, zero-shift focus, inline rich-link transition, Markdown round-trip & split/merge",
  async run(v) {
    const showcase = await seedNoteShowcase(v);
    const primaryTheme = v.defaultThemes[0] ?? "light";
    await v.resize(v.viewport.width, v.viewport.height);
    await v.theme(primaryTheme);

    const p1Line1 = "Gateway OAuth2 PKCE rotation check verifies horizontal caret click landing.";
    const p1Line2 = "Second line verifies vertical onboarding checklist alignment and smooth flow.";
    const p1Text = `${p1Line1}\n${p1Line2}`;
    const p2Text = "Verify token lock metrics before rollout window opens";
    const richText = `关联后端方案 [[note:${showcase.childPageId}|OAuth2 限流规范]] 与入职清单 [[note:${showcase.onboardingDocId}|12月新员工入职]]，工单 [[issue:${showcase.issueIds[1] ?? showcase.issueIds[0]}|#2 防重放锁]] 零偏移切换。`;

    const editorNote = await v.rpc("note.create", {
      title: "版本发布与新员工入职联合验收文档",
      noteType: "doc",
      sortOrder: 5,
      content: JSON.stringify(
        {
          version: 1,
          blocks: [
            { id: "ed_h1", type: "heading", level: 1, text: "网关上线与 12 月入职联合检查单" },
            { id: "ed_p1", type: "prose", text: p1Text },
            { id: "ed_p2", type: "prose", text: p2Text },
            { id: "ed_md", type: "prose", text: "11 月考勤与网关限流核对" },
            {
              id: "ed_wrap",
              type: "prose",
              text: "core-gateway/crates/oauth2_rotation/src/refresh_lock/sliding_window_rate_limit_handler_with_postgres_idle_pool_metrics_exporter_2026_q4.rs",
            },
            { id: "ed_rich", type: "prose", text: richText },
            { id: "ed_list", type: "bulleted", text: "确认 6 位新同学笔记本资产码与门禁开通" },
            {
              id: "ed_list_2",
              type: "bulleted",
              text: "合并 Refresh Token 防重放锁与控制台 429 提示",
              children: [{ id: "ed_list_2a", type: "bulleted", text: "控制台 429 横幅文案过审" }],
            },
            { id: "ed_num_1", type: "numbered", text: "周四 20:00 灰度发布" },
            { id: "ed_num_2", type: "numbered", text: "周五 15:00 新人开发机联调" },
            { id: "ed_todo", type: "todo", checked: false, text: "周四前完成差旅报销单据抽检并发布 360 绩效通知" },
            {
              id: "ed_callout",
              type: "callout",
              tone: "info",
              title: "跨部门上线与入职窗口",
              text: "周四 20:00 执行网关灰度发布；周五 15:00 完成四楼东区 6 台新人开发机联调。",
            },
            {
              id: "ed_cols",
              type: "columns",
              children: [
                {
                  id: "ed_col0",
                  type: "column",
                  widthRatio: 1,
                  children: [{ id: "ed_col0_p", type: "prose", text: "左栏：灰度放量指标与 OAuth2 Token 锁监控正常。" }],
                },
                {
                  id: "ed_col1",
                  type: "column",
                  widthRatio: 1.5,
                  children: [{ id: "ed_col1_p", type: "prose", text: "右栏：新人设备已贴资产码，门禁权限同步完成。" }],
                },
              ],
            },
            {
              id: "ed_table",
              type: "table",
              headers: ["事项", "负责人", "状态"],
              alignments: ["left", "left", "center"],
              rows: [
                ["Refresh Token 防重放锁", "沈括", "评审中"],
                ["首批 6 台 M4 Pro 发放", "顾言", "已贴码"],
                ["新员工一对一导师匹配", "苏晴", "已完成"],
              ],
            },
          ],
        },
        null,
        2,
      ),
    });

    try {
      await v.nav(`/notes/${editorNote.id}`);
      await v.waitRoute(`/notes/${editorNote.id}`);
      await v.wait("note-block-doc-view");
      await v.wait("doc-block-input-ed_p1");
      await v.settle(60);
      await v.assertLayoutChecks(`doc-editor-initial-${primaryTheme}`, {
        tableFillsContainer: true,
        noBlankFixtureCells: "doc-table-cell-input-ed_table-",
      });

      const preP1 = await readBounds(v, "doc-block-input-ed_p1");
      const preP2 = await readBounds(v, "doc-block-input-ed_p2");
      const preRich = await readBounds(v, "doc-prose-rich-ed_rich");

      const line1Y = Math.round(preP1.y + 12);
      const leftClickX = Math.round(preP1.x + 24);
      const midClickX = Math.round(preP1.x + 190);
      const rightClickX = Math.round(preP1.x + 360);

      await v.click(leftClickX, line1Y);
      await v.settle(50);
      const barOnCaret = await v.query({ testId: "doc-format-bar-ed_p1" });
      assertInvariant(
        barOnCaret.nodes.length === 0,
        `expected selection-only bubbleMenu to stay hidden on empty caret click, found ${barOnCaret.nodes.length} bar(s)`,
      );

      const postP1 = await readBounds(v, "doc-block-input-ed_p1");
      const postP2 = await readBounds(v, "doc-block-input-ed_p2");
      assertInvariant(
        Math.abs(postP1.x - preP1.x) <= 1 && Math.abs(postP1.y - preP1.y) <= 1,
        `ed_p1 shifted on focus: pre=(${preP1.x},${preP1.y}) post=(${postP1.x},${postP1.y})`,
      );
      assertInvariant(
        Math.abs(postP2.x - preP2.x) <= 1 && Math.abs(postP2.y - preP2.y) <= 1,
        `ed_p2 shifted when ed_p1 format bar opened: pre=(${preP2.x},${preP2.y}) post=(${postP2.x},${postP2.y})`,
      );

      const leftProbe = await readEditorProbe(v);
      assertInvariant(
        leftProbe.focusedBlockId === "ed_p1" && leftProbe.selection !== null,
        `expected ed_p1 focus on left click, got ${JSON.stringify(leftProbe)}`,
      );

      await v.click(midClickX, line1Y);
      await v.settle(40);
      const midProbe = await readEditorProbe(v);

      await v.click(rightClickX, line1Y);
      await v.settle(40);
      const rightProbe = await readEditorProbe(v);

      assertInvariant(
        leftProbe.selection !== null &&
          midProbe.selection !== null &&
          rightProbe.selection !== null &&
          leftProbe.selection.start < midProbe.selection.start &&
          midProbe.selection.start < rightProbe.selection.start,
        `expected monotonic line-1 click offsets left < mid < right, got ${leftProbe.selection?.start}, ${midProbe.selection?.start}, ${rightProbe.selection?.start}`,
      );

      if (midProbe.caretPageBounds !== null) {
        const caretCenterY = midProbe.caretPageBounds.y + midProbe.caretPageBounds.height / 2;
        assertInvariant(
          Math.abs(caretCenterY - line1Y) <= 16 && Math.abs(midProbe.caretPageBounds.x - midClickX) <= 24,
          `mid click (${midClickX},${line1Y}) landed far from caretPageBounds ${JSON.stringify(midProbe.caretPageBounds)}`,
        );
      }

      const line2Y = Math.round(preP1.y + 36);
      const line2ClickX = Math.round(preP1.x + 150);
      await v.click(line2ClickX, line2Y);
      await v.settle(40);
      const line2Probe = await readEditorProbe(v);
      assertInvariant(
        line2Probe.selection !== null && line2Probe.selection.start > p1Line1.length,
        `expected line-2 click offset > ${p1Line1.length}, got ${line2Probe.selection?.start}`,
      );
      if (line2Probe.caretPageBounds !== null) {
        const caretCenterY = line2Probe.caretPageBounds.y + line2Probe.caretPageBounds.height / 2;
        assertInvariant(
          Math.abs(caretCenterY - line2Y) <= 16,
          `line-2 click Y=${line2Y} landed on wrong line: caretPageBounds=${JSON.stringify(line2Probe.caretPageBounds)}`,
        );
      }

      await v.click(Math.round(preP2.x + 120), Math.round(preP2.y + 12));
      await v.settle(40);
      const p2ClickProbe = await readEditorProbe(v);
      assertInvariant(
        p2ClickProbe.focusedBlockId === "ed_p2" &&
          p2ClickProbe.selection !== null &&
          p2ClickProbe.selection.start > 0 &&
          p2ClickProbe.selection.start < p2Text.length,
        `expected mid-sentence caret inside ed_p2, got ${JSON.stringify(p2ClickProbe)}`,
      );
      const insAt = p2ClickProbe.selection!.start;

      await publishEditorCursor(v, editorNote.id, { blockId: "ed_p2", status: "正在修订锁校验段落", offset: insAt });
      await v.wait("doc-presence-badge-agent:frontend");
      await v.type("[OK]");
      await v.settle(50);
      const p2TypedProbe = await readEditorProbe(v);
      const expectedTyped = `${p2Text.slice(0, insAt)}[OK]${p2Text.slice(insAt)}`;
      assertInvariant(p2TypedProbe.value === expectedTyped, `mid-sentence typing mismatch: expected "${expectedTyped}", got "${p2TypedProbe.value}"`);
      assertInvariant(p2TypedProbe.selection?.start === insAt + 4, `caret after typing should be ${insAt + 4}, got ${p2TypedProbe.selection?.start}`);

      await v.key("enter");
      await v.settle(60);
      const splitProbe = await readEditorProbe(v);
      assertInvariant(
        splitProbe.focusedBlockId !== null && splitProbe.focusedBlockId !== "ed_p2",
        `expected Enter to focus newly split block, got ${JSON.stringify(splitProbe)}`,
      );
      assertInvariant(
        splitProbe.value === p2Text.slice(insAt) && splitProbe.selection?.start === 0,
        `expected split tail "${p2Text.slice(insAt)}" with caret=0, got value="${splitProbe.value}" sel=${JSON.stringify(splitProbe.selection)}`,
      );

      await publishEditorCursor(v, editorNote.id, {
        blockId: splitProbe.focusedBlockId!,
        status: "正在拆分回滚检查段落",
        offset: 8,
      });
      await v.wait("doc-presence-badge-agent:frontend");
      await v.assertPresent("doc-presence-badge-agent:frontend");
      await v.assertClean(`doc-editor-split-${primaryTheme}`);
      await v.assertLayoutChecks(`doc-editor-split-${primaryTheme}`);
      await v.shot(`01-doc-editor-split-${primaryTheme}`, {
        label: `Doc Editor Mid-Sentence Split (${primaryTheme})`,
        settleMs: 70,
      });

      await publishEditorCursor(v, editorNote.id, { blockId: "ed_p2", status: "正在合并回退段落", offset: insAt });
      await v.key("backspace");
      await v.settle(60);
      const mergedProbe = await readEditorProbe(v);
      assertInvariant(mergedProbe.focusedBlockId === "ed_p2", `expected Backspace at 0 to merge back into ed_p2, got ${mergedProbe.focusedBlockId}`);
      assertInvariant(
        mergedProbe.value === expectedTyped && mergedProbe.selection?.start === insAt + 4,
        `expected lossless merge "${expectedTyped}" at caret ${insAt + 4}, got value="${mergedProbe.value}" sel=${JSON.stringify(mergedProbe.selection)}`,
      );

      await v.key("up");
      await v.settle(50);
      const upProbe = await readEditorProbe(v);
      assertInvariant(
        upProbe.focusedBlockId === "ed_p1" && upProbe.selection?.start === p1Text.length,
        `expected ArrowUp from ed_p2 to focus end of ed_p1 (${p1Text.length}), got ${JSON.stringify(upProbe)}`,
      );

      await v.key("down");
      await v.settle(50);
      const downProbe = await readEditorProbe(v);
      assertInvariant(
        downProbe.focusedBlockId === "ed_p2" && downProbe.selection?.start === 0,
        `expected ArrowDown from end of ed_p1 to focus start of ed_p2 (0), got ${JSON.stringify(downProbe)}`,
      );

      const richBeforeClick = await readBounds(v, "doc-prose-rich-ed_rich");
      assertInvariant(
        Math.abs(richBeforeClick.x - preRich.x) <= 1 && Math.abs(richBeforeClick.y - preRich.y) <= 1,
        `ed_rich drifted after split+merge roundtrip: initial=(${preRich.x},${preRich.y}) current=(${richBeforeClick.x},${richBeforeClick.y})`,
      );
      await v.click(Math.round(richBeforeClick.x + 36), Math.round(richBeforeClick.y + 12));
      await v.wait("doc-block-input-ed_rich");
      await v.settle(50);
      const richInputBounds = await readBounds(v, "doc-block-input-ed_rich");
      assertInvariant(
        Math.abs(richInputBounds.x - richBeforeClick.x) <= 1 && Math.abs(richInputBounds.y - richBeforeClick.y) <= 1,
        `InlineRichText -> Input shifted position: view=(${richBeforeClick.x},${richBeforeClick.y}) input=(${richInputBounds.x},${richInputBounds.y})`,
      );

      await v.wait("doc-block-input-ed_wrap");
      const wrapDump = flattenLayoutDump(await v.dumpLayout("workbench"));
      const findNode = (id: string) => [...wrapDump.values()].find((n) => n.id === id);
      const docRootNode = findNode("note-block-doc-view");
      const wrapNode = findNode("doc-block-input-ed_wrap");
      assertInvariant(docRootNode?.bounds !== undefined && wrapNode?.bounds !== undefined, "expected bounds for doc root and ed_wrap");
      assertInvariant(
        (wrapNode!.lineCount ?? 1) >= 2 || wrapNode!.bounds!.height >= 44,
        `expected long unspaced path to wrap onto >=2 lines (lineCount=${wrapNode!.lineCount}, height=${wrapNode!.bounds!.height})`,
      );
      assertInvariant(
        wrapNode!.bounds!.width <= docRootNode!.bounds!.width + 2,
        `ed_wrap overflowed doc width (${wrapNode!.bounds!.width} > ${docRootNode!.bounds!.width})`,
      );

      const mdPre = await readBounds(v, "doc-block-input-ed_md");
      await v.click(Math.round(mdPre.x + 80), Math.round(mdPre.y + 12));
      await v.settle(40);
      await v.key("end");
      await v.settle(30);
      await v.expectInlineStable("inline-edit-zero-shift", { targetId: "doc-block-input-ed_md" }, async () => {
        await v.type(" + ok");
      });
      await v.type(" **bold** ");
      await publishEditorCursor(v, editorNote.id, { blockId: "ed_md", status: "正在行内编辑加粗结论", offset: 30 });
      await v.wait("doc-presence-badge-agent:frontend");
      await v.settle(50);
      const mdProbe = await readEditorProbe(v);
      assertInvariant(mdProbe.value.includes("**bold**"), `expected Markdown round-trip **bold**, got "${mdProbe.value}"`);
      const mdPost = await readBounds(v, "doc-block-input-ed_md");
      assertInvariant(
        Math.abs(mdPost.height - mdPre.height) <= 1,
        `expected single-line height preservation after **bold**, pre=${mdPre.height}, post=${mdPost.height}`,
      );

      await v.assertPresent("doc-presence-badge-agent:frontend");
      await v.assertClean(`doc-editor-inline-markdown-${primaryTheme}`);
      await v.assertLayoutChecks(`doc-editor-inline-markdown-${primaryTheme}`);
      await v.shot(`02-doc-editor-inline-markdown-${primaryTheme}`, {
        label: `Doc Editor Zero-Shift Inline Markdown & Soft-Wrap (${primaryTheme})`,
        settleMs: 70,
      });

      await publishEditorCursor(v, editorNote.id, { blockId: "ed_list", status: "正在新增核对列表项", offset: 14 });
      const list0Bounds = await readBounds(v, "doc-list-item-ed_list");
      await v.click(Math.round(list0Bounds.x + 48), Math.round(list0Bounds.y + 12));
      await v.settle(40);
      await v.key("enter");
      await v.settle(80);
      const listProbe = await readEditorProbe(v);
      const newItemId = listProbe.focusedBlockId ?? "";
      assertInvariant(
        newItemId !== "" &&
          newItemId !== "ed_list" &&
          newItemId !== "ed_list_2" &&
          listProbe.activeTestId === `doc-block-input-${newItemId}` &&
          listProbe.selection?.start === 0,
        `expected Enter in a list item to focus a new list item at caret 0, got ${JSON.stringify(listProbe)}`,
      );
      await v.assertPresent(`doc-list-item-${newItemId}`);

      // `/` opens the block menu in a todo and in a heading as it does in a paragraph (#265).
      for (const blockId of ["ed_todo", "ed_h1"]) {
        const box = await readBounds(v, `doc-block-input-${blockId}`);
        await v.click(Math.round(box.x + 24), Math.round(box.y + 10));
        await v.settle(40);
        await v.key("end");
        await v.type(" /");
        await v.wait(`doc-slash-menu-${blockId}`);
        if (blockId === "ed_todo") {
          await v.shot(`02b-doc-editor-todo-slash-${primaryTheme}`, { label: `Slash Menu in a Todo (${primaryTheme})`, settleMs: 60 });
        }
        await v.key("escape");
        await v.key("backspace");
        await v.key("backspace");
        await v.settle(40);
      }

      const parentText = await readBounds(v, "doc-block-input-ed_list_2");
      const nestedItem = await readBounds(v, "doc-list-item-ed_list_2a");
      assertInvariant(
        Math.abs(nestedItem.x - parentText.x) <= 1,
        `expected a nested item's marker on its parent's text edge, parent=${JSON.stringify(parentText)} child=${JSON.stringify(nestedItem)}`,
      );

      const cols0Bounds = await readBounds(v, "doc-column-pane-ed_cols-0");
      const cols1Bounds = await readBounds(v, "doc-column-pane-ed_cols-1");
      assertInvariant(
        cols0Bounds.x + cols0Bounds.width <= cols1Bounds.x + 12,
        `expected side-by-side multi-column panes, col0=${JSON.stringify(cols0Bounds)} col1=${JSON.stringify(cols1Bounds)}`,
      );
      assertInvariant(
        cols0Bounds.width >= 160 && cols1Bounds.width >= 160,
        `expected column minWidth >= 160px, got col0=${cols0Bounds.width} col1=${cols1Bounds.width}`,
      );

      await publishEditorCursor(v, editorNote.id, { blockId: "ed_p1", status: "正在使用悬浮排版工具栏", offset: 28 });
      await v.click(midClickX, line1Y);
      await v.settle(40);
      await v.key("cmd-a");
      await v.wait("doc-format-bar-ed_p1");
      await v.wait("doc-presence-badge-agent:frontend");
      await v.assertPresent("doc-presence-badge-agent:frontend");
      await v.assertPresent("doc-presence-caret-agent:frontend");

      const h1Bounds = await readBounds(v, "doc-block-ed_h1");
      const formatBarBounds = await readBounds(v, "doc-format-bar-ed_p1");
      assertInvariant(
        formatBarBounds.y >= h1Bounds.y + h1Bounds.height - 1,
        `format bar occluded preceding block: bar.y=${formatBarBounds.y} < prevBlockBottom=${h1Bounds.y + h1Bounds.height}`,
      );

      const presenceBounds = await readBounds(v, "doc-presence-badge-agent:frontend");
      const activeProbe = await readEditorProbe(v);
      if (activeProbe.caretPageBounds !== null) {
        const cb = activeProbe.caretPageBounds;
        const horizOverlap = presenceBounds.x < cb.x + cb.width && presenceBounds.x + presenceBounds.width > cb.x;
        const vertOverlap = presenceBounds.y < cb.y + cb.height && presenceBounds.y + presenceBounds.height > cb.y;
        assertInvariant(!(horizOverlap && vertOverlap), `remote presence pill ${JSON.stringify(presenceBounds)} overlapped active caret ${JSON.stringify(cb)}`);
      }

      await v.assertClean(`doc-editor-active-${primaryTheme}`);
      await v.assertLayoutChecks(`doc-editor-active-${primaryTheme}`);
      await v.shot(`03-doc-editor-active-${primaryTheme}`, {
        label: `Doc Editor Active Selection & Floating Format Bar (${primaryTheme})`,
        settleMs: 70,
      });
    } finally {
      await v.rpc("note.presence.update", { id: editorNote.id, peerId: "agent:frontend" }).catch(() => {});
    }
  },
});

import { defineScenario, type VdpScenarioContext, type VdpWhiteboardState } from "@vibevalley/vdp";

async function waitWhiteboard(
  v: VdpScenarioContext,
  label: string,
  predicate?: (wb: VdpWhiteboardState) => boolean,
  timeoutMs = 3000,
): Promise<VdpWhiteboardState> {
  const deadline = Date.now() + timeoutMs;
  let last: VdpWhiteboardState | undefined;
  while (Date.now() < deadline) {
    const wb = await v.whiteboardState();
    if (wb !== undefined && wb.stageBounds !== null && wb.stageBounds !== undefined && (predicate === undefined || predicate(wb))) {
      return wb;
    }
    last = wb;
    await v.settle(50);
  }
  throw new Error(
    `waitWhiteboard(${label}) timed out (last=${JSON.stringify(
      last
        ? {
            noteId: last.noteId,
            tool: last.tool,
            mode: last.mode,
            count: last.elementCount,
            selected: last.selectedIds,
            ctxOpen: last.contextMenuOpen,
            controls: Object.keys(last.controls),
          }
        : null,
    )})`,
  );
}

export const whiteboardInteractionScenario = defineScenario({
  id: "whiteboard-interaction",
  description:
    "Exhaustive real-mouse/real-keyboard interaction & 100% native control coverage audit on the GPUI Metal whiteboard (tools, style bar, arrow styles, inline edit + CJK + undo, multi-select align/group, context menu clamping, wheel zoom/pan, minimap drag)",
  async run(v) {
    const primaryTheme = v.defaultThemes[0] ?? "light";
    await v.resize(v.viewport.width, v.viewport.height);
    await v.theme(primaryTheme);

    const board = await v.rpc("note.create", {
      title: "自由画布实机交互全覆盖验收",
      noteType: "canvas",
      sortOrder: 1,
    });

    await v.nav(`/notes/${board.id}`);
    await v.waitRoute(`/notes/${board.id}`);
    await v.wait("note-canvas-view");

    // Wait for native GPUI WhiteboardView to mount and publish control bounds.
    let wb = await waitWhiteboard(v, "mount", (s) => s.noteId === board.id && Object.keys(s.controls).length >= 16, 8000);
    const stage = wb.stageBounds!;
    const hitControls = new Set<string>();
    const seenTools = new Set<string>([wb.tool]);

    const clickControl = async (id: string, opts?: { readonly settleMs?: number }) => {
      wb = await waitWhiteboard(v, `ctrl:${id}`, (s) => s.controls[id] !== undefined);
      const rect = wb.controls[id]!;
      hitControls.add(id);
      await v.click(Math.round(rect.cx), Math.round(rect.cy));
      await v.settle(opts?.settleMs ?? 80);
      wb = await waitWhiteboard(v, `after:${id}`);
      seenTools.add(wb.tool);
      return wb;
    };

    const sx = (fracX: number) => Math.round(stage.x + stage.w * fracX);
    const sy = (fracY: number) => Math.round(stage.y + stage.h * fracY);

    // 1. Draw every box/shape/card/sticky/text/frame/timeline/table/sticker element using real dock button clicks + drags!
    await clickControl("wb-m-t-rect");
    v.check("tool-rect-selected", wb.tool === "shape:rect", wb.tool);
    await v.drag(sx(0.16), sy(0.2), sx(0.3), sy(0.34), { steps: 6 });
    await v.settle(100);
    wb = await waitWhiteboard(v, "rect-created", (s) => s.elementCount >= 1);
    const rectId = wb.selectedIds[0]!;
    v.check("rect-created-and-auto-return-select", wb.tool === "select" && rectId !== undefined, `${wb.tool}/${rectId}`);

    await clickControl("wb-m-t-sticky");
    await v.drag(sx(0.36), sy(0.2), sx(0.54), sy(0.36), { steps: 6 });
    await v.settle(100);
    wb = await waitWhiteboard(v, "sticky-inline-edit", (s) => s.editing !== null && s.editing !== undefined);
    hitControls.add("wb-inline-surface");
    v.check("sticky-auto-opens-inline-edit", wb.editing?.id !== undefined, wb.editing?.id ?? "none");

    // 2. Test inline editing: CJK + Shift+Enter multiline + Cmd+Z text undo + Cmd+Shift+Z text redo + Enter commit!
    await v.typeText("架构评审");
    await v.settle(50);
    await v.key("shift-enter");
    await v.typeText("第二行细节");
    await v.settle(60);
    wb = await waitWhiteboard(v, "inline-typed");
    v.check("inline-edit-multiline-cjk", wb.editing?.title === "架构评审\n第二行细节", wb.editing?.title ?? "missing");

    await v.key("cmd-z");
    await v.settle(50);
    wb = await waitWhiteboard(v, "inline-undo");
    v.check("inline-edit-text-undo", wb.editing?.title === "架构评审\n", wb.editing?.title ?? "missing");
    await v.key("cmd-shift-z");
    await v.settle(50);
    await v.key("enter");
    await v.settle(100);
    wb = await waitWhiteboard(v, "inline-commit", (s) => s.editing === null || s.editing === undefined);
    const stickyEl = wb.elements.find((e) => e.kind === "shape:sticky");
    v.check("inline-edit-committed", stickyEl?.title === "架构评审\n第二行细节", stickyEl?.title ?? "missing");

    // 3. Card, Text, Container, Timeline, Table, Sticker
    await clickControl("wb-m-t-card");
    await v.click(sx(0.68), sy(0.26));
    await v.settle(80);
    // Clicking next dock tool while inline edit is open must cleanly commit & close inline edit (Bug #3 fix!)
    await clickControl("wb-m-t-text");
    v.check("dock-click-commits-inline-edit", wb.editing === null || wb.editing === undefined, JSON.stringify(wb.editing));
    await v.click(sx(0.24), sy(0.46));
    await v.settle(80);
    await v.key("escape");
    await v.settle(60);

    await clickControl("wb-m-t-frame");
    await v.drag(sx(0.12), sy(0.54), sx(0.44), sy(0.76), { steps: 6 });
    await v.settle(80);

    await clickControl("wb-m-t-tl");
    await v.drag(sx(0.52), sy(0.56), sx(0.86), sy(0.62), { steps: 6 });
    await v.settle(80);

    await clickControl("wb-m-t-tbl");
    await v.click(sx(0.68), sy(0.74));
    await v.settle(80);

    await clickControl("wb-m-t-stk");
    await v.click(sx(0.84), sy(0.24));
    await v.settle(80);

    // 4. Pen, Highlighter, Eraser (multi-step ink + sweep erase)
    await clickControl("wb-m-t-pen");
    await v.drag(sx(0.16), sy(0.82), sx(0.32), sy(0.84), { steps: 10 });
    await v.settle(80);
    const afterPenCount = (await waitWhiteboard(v, "after-pen")).elementCount;

    await clickControl("wb-m-t-hi");
    await v.drag(sx(0.36), sy(0.82), sx(0.48), sy(0.84), { steps: 8 });
    await v.settle(80);

    await clickControl("wb-m-t-era");
    await v.drag(sx(0.15), sy(0.83), sx(0.34), sy(0.83), { steps: 10 });
    await v.settle(80);
    wb = await waitWhiteboard(v, "after-era");
    v.check("eraser-removed-pen-stroke", wb.elementCount <= afterPenCount, `${wb.elementCount} <= ${afterPenCount}`);

    // 5. Connect an Arrow between rect and sticky, then exercise all Arrow curve + stroke style bar controls!
    wb = await waitWhiteboard(v, "pre-arrow");
    const rectEl = wb.elements.find((e) => e.id === rectId)!;
    const stickyNow = wb.elements.find((e) => e.kind === "shape:sticky")!;
    await clickControl("wb-m-t-arrow");
    await v.drag(Math.round(rectEl.screenX + rectEl.screenW), Math.round(rectEl.screenCy), Math.round(stickyNow.screenX), Math.round(stickyNow.screenCy), {
      steps: 8,
    });
    await v.settle(100);
    wb = await waitWhiteboard(v, "after-arrow");
    v.check("arrow-created-and-selected", wb.selectedIds.length === 1 && wb.controls["wb-m-curve-s"] !== undefined, wb.selectedIds.join(","));
    for (const id of ["wb-m-curve-o", "wb-m-curve-l", "wb-m-curve-s", "wb-m-st-dash", "wb-m-st-solid"]) {
      await clickControl(id);
    }

    // 6. Select rect -> test hover highlight, arrow-key nudge (macOS "right" key!), all 8 fill swatches, Lock/Unlock, Duplicate, Delete + Undo!
    await clickControl("wb-m-t-sel");
    await v.hover(Math.round(rectEl.screenCx), Math.round(rectEl.screenCy));
    await v.settle(60);
    wb = await waitWhiteboard(v, "after-hover");
    v.check("hover-detects-element", wb.hoveredId === rectEl.id, wb.hoveredId ?? "none");

    await v.click(Math.round(rectEl.screenCx), Math.round(rectEl.screenCy));
    await v.settle(80);
    const beforeNudgeX = (await waitWhiteboard(v, "pre-nudge")).elements.find((e) => e.id === rectId)!.x;
    await v.key("right");
    await v.settle(80);
    const afterNudgeX = (await waitWhiteboard(v, "post-nudge")).elements.find((e) => e.id === rectId)!.x;
    v.check("macos-arrow-key-nudges-selection", afterNudgeX > beforeNudgeX, `${beforeNudgeX} -> ${afterNudgeX}`);

    for (const fillId of [
      "wb-m-fill-def",
      "wb-m-fill-sun",
      "wb-m-fill-peach",
      "wb-m-fill-leaf",
      "wb-m-fill-water",
      "wb-m-fill-lav",
      "wb-m-fill-berry",
      "wb-m-fill-side",
    ]) {
      await clickControl(fillId);
    }

    // Lock -> verify locked -> Unlock
    await clickControl("wb-m-lock");
    v.check("lock-toggles-on", wb.elements.find((e) => e.id === rectId)?.locked === true, "locked");
    await clickControl("wb-m-lock");
    v.check("lock-toggles-off", wb.elements.find((e) => e.id === rectId)?.locked === false, "unlocked");

    // Duplicate + Delete via style bar
    const countBeforeDup = wb.elementCount;
    await clickControl("wb-m-dup");
    v.check("style-bar-duplicate", wb.elementCount === countBeforeDup + 1, `${countBeforeDup} -> ${wb.elementCount}`);
    await clickControl("wb-m-del");
    v.check("style-bar-delete", wb.elementCount === countBeforeDup, `${wb.elementCount}`);

    // 7. Shift+click multi-select -> Align / Center / Distribute / Tidy + Context Menu (Group, Ungroup, Front, Back, Duplicate, Wrap, Delete)
    wb = await waitWhiteboard(v, "pre-multi");
    const rNow = wb.elements.find((e) => e.id === rectId)!;
    const sNow = wb.elements.find((e) => e.kind === "shape:sticky")!;
    await v.click(Math.round(rNow.screenCx), Math.round(rNow.screenCy));
    await v.settle(60);
    await v.click(Math.round(sNow.screenCx), Math.round(sNow.screenCy), { shift: true });
    await v.settle(80);
    wb = await waitWhiteboard(v, "post-multi");
    v.check("shift-click-multi-select", wb.selectedIds.length === 2, `${wb.selectedIds.length}`);

    for (const multiId of ["wb-m-al", "wb-m-ac", "wb-m-dh", "wb-m-tidy"]) {
      await clickControl(multiId);
    }

    // Selected-element right-click context menu: Group -> Ungroup -> Front -> Back -> Duplicate -> Wrap -> Delete
    const openSelectedCtx = async (tag: string) => {
      wb = await waitWhiteboard(v, `ctx-pre:${tag}`);
      const target = wb.elements.find((e) => wb.selectedIds.includes(e.id) && e.kind !== "arrow") ?? wb.elements.find((e) => wb.selectedIds.includes(e.id))!;
      await v.click(Math.round(target.screenX + Math.min(18, target.screenW * 0.25)), Math.round(target.screenY + Math.min(18, target.screenH * 0.25)), {
        right: true,
      });
      await v.settle(80);
      wb = await waitWhiteboard(v, `ctx-open:${tag}`, (s) => s.contextMenuOpen);
    };

    await openSelectedCtx("grp");
    await clickControl("wb-m-ctx-grp");
    await openSelectedCtx("ungrp");
    await clickControl("wb-m-ctx-ungrp");
    await openSelectedCtx("front");
    await clickControl("wb-m-ctx-front");
    await openSelectedCtx("back");
    await clickControl("wb-m-ctx-back");
    await openSelectedCtx("dup");
    await clickControl("wb-m-ctx-dup");
    await openSelectedCtx("del");
    await clickControl("wb-m-ctx-del");
    // Re-select rect & wrap in section
    wb = await waitWhiteboard(v, "pre-wrap");
    const rWrap = wb.elements.find((e) => e.id === rectId)!;
    await v.click(Math.round(rWrap.screenCx), Math.round(rWrap.screenCy), { right: true });
    await v.settle(80);
    await clickControl("wb-m-ctx-wrap");

    // Empty-canvas right-click near bottom-right corner -> verify context menu clamping + Fit + Select All
    await v.click(sx(0.95), sy(0.88), { right: true });
    await v.settle(80);
    wb = await waitWhiteboard(v, "ctx-empty-fit", (s) => s.contextMenuOpen);
    const fitBtn = wb.controls["wb-m-ctx-fit"]!;
    v.check("context-menu-clamped-inside-stage", fitBtn.x + fitBtn.w <= stage.x + stage.w + 2, `right=${fitBtn.x + fitBtn.w}, stageRight=${stage.x + stage.w}`);
    await clickControl("wb-m-ctx-fit");

    await v.click(sx(0.06), sy(0.1), { right: true });
    await v.settle(80);
    await clickControl("wb-m-ctx-all");
    v.check("ctx-select-all", wb.selectedIds.length === wb.elementCount && wb.elementCount > 0, `${wb.selectedIds.length}/${wb.elementCount}`);
    await v.key("escape");
    await v.settle(60);

    // 8. Hand pan + Wheel pan & Cmd+Wheel zoom + Zoom cluster + Minimap drag + Toggle Minimap
    await clickControl("wb-m-t-hand");
    await v.drag(sx(0.5), sy(0.5), sx(0.56), sy(0.54), { steps: 4 });
    await v.settle(80);

    const zoomBeforeWheel = (await waitWhiteboard(v, "pre-wheel")).camera.zoom;
    await v.wheel(sx(0.5), sy(0.5), 0, -60, { meta: true });
    await v.settle(80);
    const zoomAfterWheel = (await waitWhiteboard(v, "post-wheel")).camera.zoom;
    v.check("cmd-wheel-zooms", Math.abs(zoomAfterWheel - zoomBeforeWheel) > 0.01, `${zoomBeforeWheel.toFixed(2)} -> ${zoomAfterWheel.toFixed(2)}`);

    await clickControl("wb-m-zin");
    await clickControl("wb-m-zout");
    await clickControl("wb-m-zrst");
    v.check("zoom-reset-100pct", Math.abs(wb.camera.zoom - 1.0) < 0.02, wb.camera.zoom.toFixed(2));
    await clickControl("wb-m-fit");

    // Drag inside minimap
    wb = await waitWhiteboard(v, "minimap-visible", (s) => s.controls["wb-metal-minimap"] !== undefined);
    const mm = wb.controls["wb-metal-minimap"]!;
    hitControls.add("wb-metal-minimap");
    await v.drag(Math.round(mm.cx - 12), Math.round(mm.cy), Math.round(mm.cx + 12), Math.round(mm.cy + 6), { steps: 4 });
    await v.settle(80);

    // Toggle minimap off and back on
    await clickControl("wb-m-mm");
    v.check("minimap-toggles-off", wb.minimapOpen === false, String(wb.minimapOpen));
    await clickControl("wb-m-mm");
    v.check("minimap-toggles-on", wb.minimapOpen === true, String(wb.minimapOpen));

    // 9. Fit & capture clean visual screenshot of all created vector shapes, text, arrows, timeline, table, and minimap!
    await clickControl("wb-m-fit");
    await v.assertClean(`whiteboard-interaction-${primaryTheme}`);
    await v.assertLayoutChecks(`whiteboard-interaction-${primaryTheme}`);
    await v.shot(`whiteboard-interaction-${primaryTheme}`, {
      label: `Whiteboard Full Interaction Sweep (${primaryTheme})`,
      settleMs: 120,
    });

    // 10. Ask Orchestrator + Live Assistant buttons (count + smoke verify no shell errors!)
    await clickControl("wb-m-ask");
    await clickControl("wb-m-live-assistant");

    // 11. Compute & verify 100% native control coverage!
    wb = await waitWhiteboard(v, "final-state");
    const missingControls = wb.allControlIds.filter((id) => !hitControls.has(id));
    v.check(
      "native-control-coverage-100pct",
      missingControls.length === 0,
      `hit ${hitControls.size}/${wb.allControlIds.length} controls, tools=${seenTools.size}, missing=[${missingControls.join(", ")}]`,
    );
  },
});

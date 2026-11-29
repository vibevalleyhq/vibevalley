import "../../../infra/polyfill";
import { describe, expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { DocBlock } from "@vibevalley/protocol";

import { fakeHost, type FakeHost } from "../../../fixtures/fakeHost";
import { responses as noteResponses } from "../../../fixtures/notes";
import { SCENARIO_NOW, scenarios } from "../../../fixtures/scenarios";
import { arrangeMediaBlocksSideBySide } from "./BlockItem";

const TINY_PNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAgAAAAECAIAAAA8r+mnAAAAEklEQVR42mP8z8AARAwMjDAGACe8AQX6l3f9AAAAAElFTkSuQmCC";

async function mountMediaDoc(blocks: readonly DocBlock[], configure?: (fake: FakeHost) => void) {
  const fake = fakeHost(scenarios.typical, { route: "/notes/art-login", locale: "en" });
  for (const [op, answer] of Object.entries(noteResponses)) {
    fake.respond(op, answer);
  }
  fake.respond("note.doc.view", () => ({
    noteId: "art-login",
    title: "Media Layout Spec",
    blocks,
    slideCount: 1,
    wordCount: 4,
    extractedLinks: [],
  }));
  configure?.(fake);
  const app = await open("../../../app/main.tsx", {
    width: 1200,
    height: 900,
    colorScheme: "light",
    platform: "macos",
    clock: { time: SCENARIO_NOW },
    host: fake.options,
  });
  await fake.pumpUntil(app, () => app.count("id:note-block-doc-view") === 1);
  return { app, fake };
}

describe("arrangeMediaBlocksSideBySide", () => {
  test("groups 2 media blocks side-by-side, appends 3rd/4th into existing columns, caps at 4, and unwraps 1-col leftovers", () => {
    const initial: DocBlock[] = [
      { id: "m1", type: "media", mediaKind: "image", src: TINY_PNG },
      { id: "m2", type: "media", mediaKind: "image", src: TINY_PNG },
      { id: "m3", type: "media", mediaKind: "image", src: TINY_PNG },
      { id: "m4", type: "media", mediaKind: "image", src: TINY_PNG },
      { id: "m5", type: "media", mediaKind: "image", src: TINY_PNG },
    ];

    const twoCols = arrangeMediaBlocksSideBySide(initial, "m2", "m1", "right");
    const colsBlock = twoCols.find((b) => b.type === "columns");
    expect(colsBlock?.type).toBe("columns");
    if (colsBlock?.type !== "columns") throw new Error("expected columns block");
    expect(colsBlock.columns.map((c) => c.blocks.map((b) => b.id))).toEqual([["m1"], ["m2"]]);

    // Dragging m3 onto the left edge of the existing columns block prepends a 3rd column.
    const threeCols = arrangeMediaBlocksSideBySide(twoCols, "m3", colsBlock.id, "left");
    const cols3 = threeCols.find((b) => b.type === "columns");
    expect(cols3?.type).toBe("columns");
    if (cols3?.type !== "columns") throw new Error("expected 3-col block");
    expect(cols3.columns.map((c) => c.blocks.map((b) => b.id))).toEqual([["m3"], ["m1"], ["m2"]]);

    // Dragging m4 onto inner m1 (right) inserts a 4th column side-by-side.
    const fourCols = arrangeMediaBlocksSideBySide(threeCols, "m4", "m1", "right");
    const cols4 = fourCols.find((b) => b.type === "columns");
    expect(cols4?.type).toBe("columns");
    if (cols4?.type !== "columns") throw new Error("expected 4-col block");
    expect(cols4.columns.map((c) => c.blocks.map((b) => b.id))).toEqual([["m3"], ["m1"], ["m4"], ["m2"]]);

    // Refuses adding a 5th column onto a 4-column row.
    const capped = arrangeMediaBlocksSideBySide(fourCols, "m5", cols4.id, "right");
    expect(capped).toEqual(fourCols);

    // Moving m2 out of the 2-column row onto m3 unwraps the leftover 1-column container back to top-level m1.
    const regrouped = arrangeMediaBlocksSideBySide(twoCols, "m2", "m3", "left");
    expect(regrouped[0]?.id).toBe("m1");
    expect(regrouped[1]?.type).toBe("columns");
    if (regrouped[1]?.type === "columns") {
      expect(regrouped[1].columns.map((c) => c.blocks.map((b) => b.id))).toEqual([["m2"], ["m3"]]);
    }
  });
});

describe("MediaBlockView minimal shell, inline caption editing, and multi-image drag grouping", () => {
  test("renders minimal edge-to-edge shell without persistent type header or empty caption space, edits caption inline, and groups images side-by-side", async () => {
    setLocale("en");
    const { app, fake } = await mountMediaDoc([
      { id: "b_h1", type: "heading", level: 1, text: "Media Layout Spec" },
      { id: "m1", type: "media", mediaKind: "image", src: TINY_PNG },
      { id: "m2", type: "media", mediaKind: "image", src: TINY_PNG, caption: "Initial note" },
      { id: "m3", type: "media", mediaKind: "image", src: TINY_PNG },
    ]);

    await fake.pumpUntil(app, () => app.count("id:doc-media-m1") === 1);

    // 1. Minimal shell: no outer card fill, no persistent "image" label row, responsive aspect stage.
    const mediaStyle = app.viewStyle("id:doc-media-m1");
    expect(mediaStyle?.backgroundColor).toBeUndefined();
    expect(app.texts()).not.toContain("image");

    const stageLayout = app.layout("id:media-annot-stage-m1");
    expect(stageLayout).not.toBeNull();
    expect(stageLayout!.width).toBeGreaterThan(400);
    // Stage height scales responsively with width (either decoded 2:1 natural aspect or 16:9 fallback), not fixed h-64 (256px).
    const fullRatio = stageLayout!.width / stageLayout!.height;
    expect(fullRatio).toBeGreaterThan(1.7);
    expect(fullRatio).toBeLessThan(2.1);

    // Edit trigger exists and opens popover on press.
    await app.press("id:doc-media-edit-m1");
    await app.waitFor("text:video");
    await app.keyboard.press("escape");
    await app.waitFor("text:video", { state: "gone" });

    // 2. Empty caption renders nothing (zero height); populated caption renders and edits inline.
    expect(app.count("id:doc-media-caption-m1")).toBe(0);
    expect(app.count("id:doc-media-caption-input-m1")).toBe(0);
    expect(app.count("id:doc-media-caption-m2")).toBe(1);
    expect(app.texts()).toContain("Initial note");

    await app.press("id:doc-media-caption-add-m1");
    await app.waitFor("id:doc-media-caption-input-m1");
    await app.type("id:doc-media-caption-input-m1", "Hero overview");
    await app.submit("id:doc-media-caption-input-m1");
    await app.waitFor("id:doc-media-caption-m1");
    expect(app.texts()).toContain("Hero overview");

    // Clicking populated caption enters inline edit; clearing & submitting empty collapses back to zero height.
    await app.press("id:doc-media-caption-m1");
    await app.waitFor("id:doc-media-caption-input-m1");
    await app.clear("id:doc-media-caption-input-m1");
    await app.submit("id:doc-media-caption-input-m1");
    await app.waitFor("id:doc-media-caption-m1", { state: "gone" });
    expect(app.count("id:doc-media-caption-m1")).toBe(0);

    // 3. Drag m2 onto right edge of m1 to create a side-by-side 2-column image row.
    const h2 = app.layout("id:doc-drag-handle-m2")!;
    const b1 = app.layout("id:doc-block-m1")!;
    expect(h2).not.toBeNull();
    expect(b1).not.toBeNull();

    const targetRightX = b1.x + b1.width - 10;
    const targetMidY = b1.y + Math.min(24, b1.height / 2);
    await app.dragAndHold("id:doc-drag-handle-m2", {
      x: targetRightX - (h2.x + h2.width / 2),
      y: targetMidY - (h2.y + h2.height / 2),
    });
    await app.waitFor("id:doc-drop-zone-m1-right");
    await app.drop();

    await fake.pumpUntil(app, () => {
      const l1 = app.layout("id:doc-media-m1");
      const l2 = app.layout("id:doc-media-m2");
      return l1 !== null && l2 !== null && Math.abs(l1.y - l2.y) < 10 && l2.x > l1.x;
    });

    const rowM1 = app.layout("id:doc-media-m1")!;
    const rowM2 = app.layout("id:doc-media-m2")!;
    expect(Math.abs(rowM1.y - rowM2.y)).toBeLessThan(10);
    expect(rowM2.x).toBeGreaterThan(rowM1.x);
    expect(rowM1.width).toBeLessThan(stageLayout!.width);
    expect(rowM1.height).toBeLessThan(stageLayout!.height);

    // 4. Drag m3 onto right edge of the columns row (or m2) to expand to 3 side-by-side images.
    const h3 = app.layout("id:doc-drag-handle-m3")!;
    const m2Box = app.layout("id:doc-block-m2")!;
    await app.dragAndHold("id:doc-drag-handle-m3", {
      x: m2Box.x + m2Box.width - 10 - (h3.x + h3.width / 2),
      y: m2Box.y + Math.min(24, m2Box.height / 2) - (h3.y + h3.height / 2),
    });
    await app.waitFor("id:doc-drop-zone-m2-right");
    await app.drop();

    await fake.pumpUntil(app, () => {
      const l1 = app.layout("id:doc-media-m1");
      const l2 = app.layout("id:doc-media-m2");
      const l3 = app.layout("id:doc-media-m3");
      return l1 !== null && l2 !== null && l3 !== null && Math.abs(l1.y - l3.y) < 10 && l3.x > l2.x;
    });
  });
});

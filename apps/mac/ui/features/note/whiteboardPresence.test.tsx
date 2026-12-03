import "../../infra/polyfill";
import { expect, test } from "nsh/test";

import { boardPeerCursorPosition, parseBoardDocument } from "./WhiteboardView";

test("boardPeerCursorPosition flips pill left near right viewport edge", () => {
  const doc = parseBoardDocument(
    JSON.stringify({
      version: 1,
      elements: {
        ag_c3: {
          id: "ag_c3",
          type: "shape",
          shape: "sticky",
          x: 688,
          y: 132,
          w: 220,
          h: 102,
          title: "Buddy",
        },
      },
    }),
  );

  const rightEdgePos = boardPeerCursorPosition(
    { id: "agent:hr", name: "苏晴 · 招聘与入职", status: "正在新增导师带教便签", selector: "ag_c3" },
    doc,
    { panX: 0, panY: 0, zoom: 1 },
    { w: 960, h: 720 },
  );
  expect(rightEdgePos.flipLeft).toBe(true);
  expect(rightEdgePos.right).toBeGreaterThanOrEqual(16);
  expect(rightEdgePos.left).toBeUndefined();

  const centerPos = boardPeerCursorPosition(
    { id: "agent:hr", name: "苏晴", status: "编辑中", x: 100, y: 120, w: 180, h: 90 },
    doc,
    { panX: 0, panY: 0, zoom: 1 },
    { w: 1280, h: 720 },
  );
  expect(centerPos.flipLeft).toBe(false);
  expect(centerPos.left).toBeGreaterThanOrEqual(16);
  expect(centerPos.right).toBeUndefined();
});

test("boardPeerCursorPosition anchors container presence near frame header", () => {
  const doc = parseBoardDocument(
    JSON.stringify({
      version: 1,
      elements: {
        frm_arch: {
          id: "frm_arch",
          type: "container",
          x: 48,
          y: 80,
          w: 760,
          h: 420,
          title: "Backend Architecture",
        },
      },
    }),
  );
  const framePos = boardPeerCursorPosition(
    { id: "agent:claude", name: "Claude Code", status: "绘制流程图…", selector: "frm_arch" },
    doc,
    { panX: 0, panY: 0, zoom: 1 },
    { w: 1280, h: 720 },
  );
  // Anchored near top header (y + 20 = 100), not bottom of the 420px frame (y + h - 10 = 490).
  expect(framePos.top).toBe(100);
  expect(framePos.flipLeft).toBe(false);
});

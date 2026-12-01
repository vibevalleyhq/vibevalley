import "./polyfill";
import { describe, expect, test } from "nsh/test";

import type { DocBlock } from "@vibevalley/protocol";

import { collectBlockIds, findBlockById, mapBlocks, walkBlocks } from "./docBlocks";

const nestedDoc: readonly DocBlock[] = [
  { id: "b1", type: "heading", level: 1, text: "Top" },
  {
    id: "cols",
    type: "columns",
    children: [
      {
        id: "col_a",
        type: "column",
        widthRatio: 1,
        children: [
          { id: "c1", type: "prose", text: "Col 1" },
          {
            id: "tg1",
            type: "toggle",
            title: "Details",
            children: [{ id: "tg_child", type: "todo", checked: false, text: "Nested item" }],
          },
        ],
      },
      { id: "col_b", type: "column", widthRatio: 1, children: [{ id: "c2", type: "prose", text: "Col 2" }] },
    ],
  },
];

describe("doc block traversal", () => {
  test("visits and collects blocks across nested columns and toggle children", () => {
    const order: string[] = [];
    walkBlocks(nestedDoc, (b) => {
      order.push(b.id);
    });
    expect(order).toEqual(["b1", "cols", "col_a", "c1", "tg1", "tg_child", "col_b", "c2"]);
    expect([...collectBlockIds(nestedDoc)]).toEqual(["b1", "cols", "col_a", "c1", "tg1", "tg_child", "col_b", "c2"]);
    expect(findBlockById(nestedDoc, "tg_child")?.id).toBe("tg_child");
    expect(findBlockById(nestedDoc, "missing")).toBeUndefined();
  });

  test("maps nested blocks immutably across columns and children", () => {
    const updated = mapBlocks(nestedDoc, (block) => (block.id === "tg_child" && block.type === "todo" ? { ...block, checked: true } : block));
    const foundUpdated = findBlockById(updated, "tg_child");
    const foundOriginal = findBlockById(nestedDoc, "tg_child");
    expect(foundUpdated?.type === "todo" && foundUpdated.checked).toBe(true);
    expect(foundOriginal?.type === "todo" && foundOriginal.checked).toBe(false);
  });
});

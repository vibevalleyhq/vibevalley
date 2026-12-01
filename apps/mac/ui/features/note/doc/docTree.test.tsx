import "../../../infra/polyfill";
import { describe, expect, open, test } from "nsh/test";

import { setLocale } from "@vibevalley/i18n";
import "@vibevalley/i18n/catalogs";
import type { DocBlock } from "@vibevalley/protocol";

import { findParentBlock, indentBlock, mergeBlockBackward, outdentBlock, splitListItem } from "./docOps";

const ids = (blocks: readonly DocBlock[] | undefined) => (blocks ?? []).map((b) => b.id);

describe("docOps: list items as a block tree", () => {
  const list: DocBlock[] = [
    { id: "a", type: "bulleted", text: "A" },
    { id: "b", type: "bulleted", text: "B", children: [{ id: "b1", type: "bulleted", text: "B1" }] },
    { id: "c", type: "numbered", text: "" },
  ];

  test("Tab nests a block as the last child of the sibling above; the first sibling cannot nest", () => {
    expect(indentBlock(list, "a")).toBeUndefined();
    const nested = indentBlock(list, "c");
    expect(ids(nested)).toEqual(["a", "b"]);
    expect(ids(nested?.[1]?.children)).toEqual(["b1", "c"]);
  });

  test("Shift-Tab moves a child out to sit right after its parent; a top-level block stays", () => {
    expect(outdentBlock(list, "a")).toBeUndefined();
    const out = outdentBlock(list, "b1");
    expect(ids(out)).toEqual(["a", "b", "b1", "c"]);
    expect(out?.[1]?.children).toEqual([]);
  });

  test("Enter splits an item into one of the same kind; an empty item moves out a level, then becomes a paragraph", () => {
    const split = splitListItem(list, "b1", "B", "1", "new");
    expect(split?.focus).toEqual({ blockId: "new", caret: 0 });
    expect(split?.blocks[1]?.children).toEqual([
      { id: "b1", type: "bulleted", text: "B" },
      { id: "new", type: "bulleted", text: "1" },
    ]);

    const emptyNested: DocBlock[] = [{ id: "p", type: "numbered", text: "P", children: [{ id: "e", type: "numbered", text: "" }] }];
    const lifted = splitListItem(emptyNested, "e", "", "");
    expect(ids(lifted?.blocks)).toEqual(["p", "e"]);
    expect(findParentBlock(lifted?.blocks ?? [], "e")).toBeUndefined();

    const left = splitListItem(lifted?.blocks ?? [], "e", "", "");
    expect(left?.blocks[1]).toEqual({ id: "e", type: "prose", text: "" });
  });

  test("Backspace at an item's start drops its list style first; at a paragraph's start it joins the block above", () => {
    const styled = mergeBlockBackward(list, "c");
    expect(styled?.blocks[2]).toEqual({ id: "c", type: "prose", text: "" });
    const joined = mergeBlockBackward(styled?.blocks ?? [], "c");
    expect(ids(joined?.blocks)).toEqual(["a", "b"]);
    expect(joined?.focus).toEqual({ blockId: "b", caret: 1 });
  });
});

describe("BlockDocView UI: nested lists, toggles and columns", () => {
  const openTree = async (colorScheme: "light" | "dark" = "light") => {
    setLocale("en");
    return open("./docTree.story.tsx", { width: 1000, height: 900, colorScheme, platform: "macos" });
  };

  test("children render under their parent, one indent step in, and numbers come from Rust's count", async () => {
    const app = await openTree();
    expect(app.count("id:doc-children-t_b1")).toBe(1);
    expect(app.count("id:doc-children-t_b1a")).toBe(1);
    expect(app.count("id:doc-list-item-t_b1a1")).toBe(1);

    // A child's marker starts where its parent's text starts: one indent token, at every depth.
    const parentText = app.layout("id:doc-block-input-t_b1")!;
    const child = app.layout("id:doc-list-item-t_b1a")!;
    expect(Math.abs(child.x - parentText.x)).toBeLessThanOrEqual(1);
    const childText = app.layout("id:doc-block-input-t_b1a")!;
    const grandchild = app.layout("id:doc-list-item-t_b1a1")!;
    expect(Math.abs(grandchild.x - childText.x)).toBeLessThanOrEqual(1);

    // Todo children and toggle bodies use the same step.
    const todoText = app.layout("id:doc-block-input-t_t1")!;
    expect(Math.abs(app.layout("id:doc-todo-t_t1a")!.x - todoText.x)).toBeLessThanOrEqual(1);
    const toggleTitle = app.layout("id:doc-toggle-title-t_g1")!;
    expect(Math.abs(app.layout("id:doc-block-t_g1p")!.x - toggleTitle.x)).toBeLessThanOrEqual(1);

    expect(app.shows("id:doc-list-item-t_n1 >> text:1.")).toBe(true);
    expect(app.shows("id:doc-list-item-t_n2 >> text:2.")).toBe(true);
    expect(app.shows("id:doc-list-item-t_n3 >> text:3.")).toBe(true);
    expect(app.shows("id:doc-list-item-t_n2a >> text:1.")).toBe(true);
    expect(app.shows("id:doc-list-item-t_n2b >> text:2.")).toBe(true);
    expect(app.shows("id:doc-list-item-t_c1r_n >> text:1.")).toBe(true);

    // Items of one kind in a row sit flush: no gap between one item's box and the next.
    const first = app.layout("id:doc-block-t_n1")!;
    const second = app.layout("id:doc-block-t_n2")!;
    expect(Math.abs(second.y - (first.y + first.height))).toBeLessThanOrEqual(1);

    expect(app.count("id:doc-columns-t_c1")).toBe(1);
    expect(app.count("id:doc-column-pane-t_c1-0")).toBe(1);
    expect(app.count("id:doc-column-pane-t_c1-1")).toBe(1);
    expect(app.layout("id:doc-block-t_c1r_h")!.x).toBeGreaterThan(app.layout("id:doc-block-t_c1l_h")!.x + 100);
  });

  test("Tab nests the item under the one above and Shift-Tab brings it back", async () => {
    const app = await openTree();
    const field = "id:doc-block-input-t_b2";
    const before = app.layout("id:doc-list-item-t_b2")!;
    await app.press(field);
    await app.keyboard.press("tab");
    await app.waitUntil(() => (app.layout("id:doc-list-item-t_b2")?.x ?? 0) > before.x + 4);
    expect(Math.abs(app.layout("id:doc-list-item-t_b2")!.x - app.layout("id:doc-list-item-t_b1a")!.x)).toBeLessThanOrEqual(1);

    // The moved item keeps the caret, so Shift-Tab goes straight to it.
    await app.keyboard.press("shift+tab");
    await app.waitUntil(() => Math.abs((app.layout("id:doc-list-item-t_b2")?.x ?? 0) - before.x) <= 1);
  });

  test("Enter at the end of an item opens a new item of the same kind; Enter on that empty item leaves the list", async () => {
    const app = await openTree();
    expect(app.texts()).not.toContain("4.");
    await app.press("id:doc-block-input-t_n3");
    await app.keyboard.press("end");
    await app.keyboard.press("enter");
    await app.waitUntil(() => app.texts().includes("4."));

    await app.keyboard.press("enter");
    await app.waitUntil(() => !app.texts().includes("4."));
  });

  test("dark mode keeps the same tree geometry", async () => {
    const app = await openTree("dark");
    const parentText = app.layout("id:doc-block-input-t_b1")!;
    expect(Math.abs(app.layout("id:doc-list-item-t_b1a")!.x - parentText.x)).toBeLessThanOrEqual(1);
  });
});

import "../../../infra/polyfill";
import { describe, expect, open, test } from "nsh/test";

import type { BaseColumn, BaseRow } from "@vibevalley/protocol";
import { noteId } from "@vibevalley/protocol/schema";

import {
  computeGridCellAnchor,
  computeGridHeaderAnchor,
  countLeadingFrozenColumns,
  toVvBaseGridColumns,
  toVvBaseGridRows,
  VV_BASE_GRID_HEADER_HEIGHT,
  VV_BASE_GRID_ROW_INDEX_WIDTH,
} from "./baseGridAdapter";

describe("baseGridAdapter", () => {
  const columns: BaseColumn[] = [
    { id: "title", name: "Title", kind: "text", width: 240, frozen: true },
    { id: "status", name: "Status", kind: "select", width: 140 },
    { id: "done", name: "Done", kind: "checkbox" },
  ];

  const rows: BaseRow[] = [
    {
      id: "row-1",
      noteId: noteId("note-1"),
      createdAt: 1000,
      updatedAt: 2000,
      cells: {
        title: { _tag: "text", value: "Ship VvBaseGrid" },
        status: { _tag: "text", value: "in_progress" },
        done: { _tag: "bool", value: true },
      },
    },
    {
      id: "row-2",
      noteId: noteId("note-1"),
      createdAt: 1001,
      updatedAt: 2001,
      cells: {
        title: { _tag: "text", value: "Add tests" },
      },
    },
  ];

  test("maps columns with default width, width overrides, freeze flags, and summaries", () => {
    const out = toVvBaseGridColumns(columns, new Map([["title", "2 rows"]]), new Map([["status", 200]]));
    expect(out).toEqual([
      { id: "title", name: "Title", kind: "text", width: 240, frozen: true, summary: "2 rows" },
      { id: "status", name: "Status", kind: "select", width: 200, frozen: null, summary: null },
      { id: "done", name: "Done", kind: "checkbox", width: 160, frozen: null, summary: null },
    ]);
  });

  test("maps rows, resolved display text, and semantic badge tones without JSON serialization", () => {
    const out = toVvBaseGridRows(rows, columns, new Set(["row-1"]), (_row, col, raw) => {
      if (col.id === "status" && raw?._tag === "text") {
        return { text: "In Progress", tone: "info" };
      }
      return { text: raw?._tag === "text" ? raw.value : raw?._tag === "bool" ? String(raw.value) : "" };
    });
    expect(out).toHaveLength(2);
    expect(out[0]).toEqual({
      id: "row-1",
      index: 0,
      selected: true,
      cells: [
        { colId: "title", text: "Ship VvBaseGrid", tone: null, checked: null, badge: null },
        { colId: "status", text: "In Progress", tone: "info", checked: null, badge: true },
        { colId: "done", text: "true", tone: null, checked: true, badge: null },
      ],
    });
    expect(out[1]?.selected).toBeNull();
    expect(out[1]?.cells[1]?.text).toBe("");
  });

  test("counts leading frozen/primary columns and computes cell/header overlay anchors", () => {
    expect(countLeadingFrozenColumns(columns)).toBe(1);
    expect(
      countLeadingFrozenColumns([
        { id: "title", name: "Title", kind: "text", isPrimary: true },
        { id: "agent", name: "Agent", kind: "agentRef", frozen: true },
        { id: "status", name: "Status", kind: "select" },
      ]),
    ).toBe(2);

    expect(computeGridCellAnchor(columns, 2, 1, 36)).toEqual({
      x: VV_BASE_GRID_ROW_INDEX_WIDTH + 240,
      y: VV_BASE_GRID_HEADER_HEIGHT + 72,
      width: 140,
      height: 36,
    });
    expect(computeGridHeaderAnchor(columns, "done")).toEqual({
      x: VV_BASE_GRID_ROW_INDEX_WIDTH + 240 + 140,
      width: 160,
    });
  });

  test("regression: scrolled VvBaseGrid cell and header anchors subtract horizontal and vertical scroll offsets", () => {
    expect(computeGridCellAnchor(columns, 5, 2, 36, undefined, { x: 120, y: 72 })).toEqual({
      x: VV_BASE_GRID_ROW_INDEX_WIDTH + 240 + 140 - 120,
      y: VV_BASE_GRID_HEADER_HEIGHT + 5 * 36 - 72,
      width: 160,
      height: 36,
    });
    expect(computeGridHeaderAnchor(columns, "done", undefined, { x: 120, y: 72 })).toEqual({
      x: VV_BASE_GRID_ROW_INDEX_WIDTH + 240 + 140 - 120,
      width: 160,
    });
    // Clamps to grid origin / header height when scrolled past the cell
    expect(computeGridCellAnchor(columns, 1, 0, 36, undefined, { x: 500, y: 500 })).toEqual({
      x: 0,
      y: VV_BASE_GRID_HEADER_HEIGHT,
      width: 240,
      height: 36,
    });
  });

  test("BaseTableGrid wires native VvBaseGrid props, cell edit overlay, header menu, resize, and inline add-row", async () => {
    const app = await open("./baseNativeGrid.story.tsx", {
      width: 960,
      height: 600,
      colorScheme: "light",
      platform: "macos",
    });

    await app.waitFor("id:base-table-view");
    expect(app.count("id:vv-base-grid")).toBe(1);
    expect(app.texts()).toContain("frozen:1;rowH:36;cols:2;rows:1");
    expect(app.texts()).toContain("Done:ok");

    await app.press("id:vv-base-grid-gutter-r1");
    await app.waitFor("text:1:sel");

    await app.press("id:vv-base-grid-cell-r1-c_title");
    await app.waitFor("id:base-cell-input-r1-c_title");

    await app.press("id:vv-base-grid-col-c_status");
    await app.waitFor("id:base-col-menu-c_status");
    await app.press("id:base-col-menu-desc-c_status");
    await app.waitUntil(() => app.texts().some((txt) => txt.includes("sort:c_status:desc")));

    await app.press("id:stub-resize-status");
    await app.waitUntil(() => app.texts().some((txt) => txt.includes("mutateCol:update:c_status:210")));

    await app.press("id:base-add-row-inline");
    await app.waitUntil(() => app.texts().some((txt) => txt.includes("addRow")));
  });
});

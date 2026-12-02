import { describe, expect, test } from "nsh/test";

import type { BaseColumn, BaseRow, NoteId } from "@vibevalley/protocol";

import { toVvBaseGridColumns, toVvBaseGridRows } from "./baseGridAdapter";

describe("baseGridAdapter", () => {
  const columns: BaseColumn[] = [
    { id: "title", name: "Title", kind: "text", width: 240, frozen: true },
    { id: "status", name: "Status", kind: "select", width: 140 },
    { id: "done", name: "Done", kind: "checkbox" },
  ];

  const rows: BaseRow[] = [
    {
      id: "row-1",
      noteId: "note-1" as NoteId,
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
      noteId: "note-1" as NoteId,
      createdAt: 1001,
      updatedAt: 2001,
      cells: {
        title: { _tag: "text", value: "Add tests" },
      },
    },
  ];

  test("maps columns with default width, freeze flags, and summaries", () => {
    const out = toVvBaseGridColumns(columns, new Map([["title", "2 rows"]]));
    expect(out).toEqual([
      { id: "title", name: "Title", kind: "text", width: 240, frozen: true, summary: "2 rows" },
      { id: "status", name: "Status", kind: "select", width: 140, frozen: null, summary: null },
      { id: "done", name: "Done", kind: "checkbox", width: 160, frozen: null, summary: null },
    ]);
  });

  test("maps rows and cells directly without JSON serialization", () => {
    const out = toVvBaseGridRows(rows, columns, new Set(["row-1"]));
    expect(out).toHaveLength(2);
    expect(out[0]).toEqual({
      id: "row-1",
      index: 0,
      selected: true,
      cells: [
        { colId: "title", text: "Ship VvBaseGrid", tone: null, checked: null, badge: null },
        { colId: "status", text: "in_progress", tone: null, checked: null, badge: true },
        { colId: "done", text: "true", tone: null, checked: true, badge: null },
      ],
    });
    expect(out[1]?.selected).toBeNull();
    expect(out[1]?.cells[1]?.text).toBe("");
  });
});

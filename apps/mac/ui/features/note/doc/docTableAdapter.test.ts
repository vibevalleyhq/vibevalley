import { describe, expect, test } from "nsh/test";

import { DEFAULT_TABLE_COL_WIDTH, DEFAULT_TABLE_ROW_HEIGHT, MIN_TABLE_COL_WIDTH } from "./docOps";
import {
  applyDocTableColumnResize,
  DOC_TABLE_HEADER_HEIGHT,
  DOC_TABLE_MAX_VIEWPORT_HEIGHT,
  estimateDocTableHeight,
  toVvDocTablePayload,
  toVvDocTableProps,
  type TableBlockData,
} from "./docTableAdapter";

function makeTable(overrides: Partial<TableBlockData> = {}): TableBlockData {
  return {
    id: "tbl_1",
    type: "table",
    headers: ["Metric", "Before", "After", "Notes"],
    rows: [
      ["RSS", "480", "$120.5", "Baseline"],
      ["Peak", "1,024", "$32.0", "After culling"],
      ["Idle", "", "$9.5"],
    ],
    alignments: ["left", "left", "center", "left"],
    columnWidths: [200, 120, 40],
    rowHeights: [36, 34, 48],
    ...overrides,
  };
}

describe("docTableAdapter (#251 T4 VvDocTable)", () => {
  test("converts TableBlockData into typed VvDocTableProps with auto-numeric alignment, clamped sizes, and normalized rows", () => {
    const props = toVvDocTableProps(makeTable(), {
      selectedRow: 1,
      selectedCol: 2,
      striped: true,
      readOnly: true,
    });

    expect(props.columns).toEqual([
      { header: "Metric", width: 200, align: "left", sortDir: null },
      { header: "Before", width: 120, align: "right", sortDir: null },
      { header: "After", width: MIN_TABLE_COL_WIDTH, align: "center", sortDir: null },
      { header: "Notes", width: null, align: "left", sortDir: null },
    ]);
    expect(props.rows).toEqual([
      { cells: ["RSS", "480", "$120.5", "Baseline"], height: 34, selected: null },
      { cells: ["Peak", "1,024", "$32.0", "After culling"], height: 48, selected: true },
      { cells: ["Idle", "", "$9.5", ""], height: null, selected: null },
    ]);
    expect(props.rowHeight).toBe(DEFAULT_TABLE_ROW_HEIGHT);
    expect(props.selectedRow).toBe(1);
    expect(props.selectedCol).toBe(2);
    expect(props.showHeader).toBe(true);
    expect(props.striped).toBe(true);
    expect(props.readOnly).toBe(true);

    // Header selection (`row === -1`) maps to `selectedRow: null` while preserving `selectedCol`.
    const headerSel = toVvDocTableProps(makeTable(), { selectedRow: -1, selectedCol: 0 });
    expect(headerSel.selectedRow).toBeNull();
    expect(headerSel.selectedCol).toBe(0);
  });

  test("sorts numeric and text columns stably while mapping displayed rows and selection back to source indices", () => {
    const table = makeTable();

    const ascNumeric = toVvDocTablePayload(table, {
      sort: { colIndex: 2, dir: "asc" },
      selectedRow: 0,
      selectedCol: 2,
    });
    expect(ascNumeric.rowOrder).toEqual([2, 1, 0]);
    expect(ascNumeric.props.columns[2]?.sortDir).toBe("asc");
    expect(ascNumeric.props.columns[0]?.sortDir).toBeNull();
    expect(ascNumeric.props.rows.map((r) => r.cells[0])).toEqual(["Idle", "Peak", "RSS"]);
    expect(ascNumeric.props.selectedRow).toBe(2);
    expect(ascNumeric.props.rows[2]?.selected).toBe(true);

    const descNumeric = toVvDocTablePayload(table, {
      sort: { colIndex: 1, dir: "desc" },
    });
    // Empty cells remain last even when sorting descending.
    expect(descNumeric.rowOrder).toEqual([1, 0, 2]);
    expect(descNumeric.props.rows.map((r) => r.cells[1])).toEqual(["1,024", "480", ""]);

    const ascText = toVvDocTablePayload(table, {
      sort: { colIndex: 0, dir: "asc" },
    });
    expect(ascText.rowOrder).toEqual([2, 1, 0]);
    expect(ascText.props.rows.map((r) => r.cells[0])).toEqual(["Idle", "Peak", "RSS"]);
  });

  test("applies column resize events with clamping and bounds safety", () => {
    const table = makeTable({ columnWidths: undefined });
    const resized = applyDocTableColumnResize(table, 1, 240.6, [180, 140, 140, 160]);
    expect(resized.columnWidths).toEqual([180, 241, 140, 160]);

    const clamped = applyDocTableColumnResize(table, 0, 24);
    expect(clamped.columnWidths).toEqual([MIN_TABLE_COL_WIDTH, DEFAULT_TABLE_COL_WIDTH, DEFAULT_TABLE_COL_WIDTH, DEFAULT_TABLE_COL_WIDTH]);

    expect(applyDocTableColumnResize(table, -1, 200)).toBe(table);
    expect(applyDocTableColumnResize(table, 9, 200)).toBe(table);
    expect(applyDocTableColumnResize(table, 1, Number.NaN)).toBe(table);
  });

  test("estimates bounded viewport height for small and large doc tables", () => {
    const small = makeTable();
    // Header (34) + row0 (34) + row1 (48) + row2 (default 34) + border slack (2) = 152
    expect(estimateDocTableHeight(small)).toBe(DOC_TABLE_HEADER_HEIGHT + 34 + 48 + DEFAULT_TABLE_ROW_HEIGHT + 2);
    expect(estimateDocTableHeight(small, { showHeader: false })).toBe(34 + 48 + DEFAULT_TABLE_ROW_HEIGHT + 2);

    const large = makeTable({
      rows: Array.from({ length: 120 }, (_, i) => [`Row ${i}`, String(i), `$${i}`, "ok"]),
      rowHeights: undefined,
    });
    expect(estimateDocTableHeight(large)).toBe(DOC_TABLE_MAX_VIEWPORT_HEIGHT);
    expect(estimateDocTableHeight(large, { maxHeight: 320 })).toBe(320);
  });
});

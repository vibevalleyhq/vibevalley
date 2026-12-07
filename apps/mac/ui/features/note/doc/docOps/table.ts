import type { ColumnAlign, DocBlock } from "@vibevalley/protocol";

import { requireDocCore } from "./blockTree";

type TableBlock = Extract<DocBlock, { type: "table" }>;

export const DEFAULT_TABLE_COL_WIDTH = 180;
export const MIN_TABLE_COL_WIDTH = 96;
export const DEFAULT_TABLE_ROW_HEIGHT = 34;
export const MIN_TABLE_ROW_HEIGHT = 28;

export interface TableCellNavTarget {
  readonly row: number;
  readonly col: number;
  readonly addRow?: boolean;
}

function asTable(block: DocBlock, fallback: TableBlock): TableBlock {
  return block.type === "table" ? block : fallback;
}

export function tableContentWeights(headers: readonly string[], rows: readonly (readonly string[])[]): number[] {
  return requireDocCore("docTableContentWeights")(
    [...headers],
    rows.map((r) => [...r]),
  );
}

export function isNumericTableColumn(rows: readonly (readonly string[])[], col: number): boolean {
  return requireDocCore("docTableIsNumericCol")(
    rows.map((r) => [...r]),
    col,
  );
}

export function effectiveTableAlignment(align: ColumnAlign | undefined, numeric: boolean): ColumnAlign {
  return requireDocCore("docTableEffectiveAlign")(align ?? null, numeric);
}

export function computeTableColumnWidths(
  colCount: number,
  explicitWidths: readonly number[] | undefined,
  containerWidth: number,
  minColWidth = MIN_TABLE_COL_WIDTH,
  defaultColWidth = DEFAULT_TABLE_COL_WIDTH,
  contentWeights?: readonly number[],
): number[] {
  return requireDocCore("docTableColumnWidths")(
    colCount,
    explicitWidths ? [...explicitWidths] : null,
    containerWidth,
    minColWidth,
    defaultColWidth,
    contentWeights ? [...contentWeights] : null,
  );
}

export function computeTableDraggedColumnWidths(
  displayedWidths: readonly number[],
  colIdx: number,
  deltaX: number,
  containerWidth: number,
  minColWidth = MIN_TABLE_COL_WIDTH,
): number[] {
  return requireDocCore("docTableDraggedWidths")([...displayedWidths], colIdx, deltaX, containerWidth, minColWidth);
}

export function addTableRow(block: TableBlock): TableBlock {
  return asTable(requireDocCore("docTableMutate")(block, "addRow", 0, 0, null), block);
}

export function insertTableRowAt(block: TableBlock, index: number): TableBlock {
  return asTable(requireDocCore("docTableMutate")(block, "insertRowAt", index, 0, null), block);
}

export function moveTableRow(block: TableBlock, fromIndex: number, toIndex: number): TableBlock {
  return asTable(requireDocCore("docTableMutate")(block, "moveRow", fromIndex, toIndex, null), block);
}

export function removeTableRow(block: TableBlock, rowIndex: number): TableBlock {
  return asTable(requireDocCore("docTableMutate")(block, "removeRow", rowIndex, 0, null), block);
}

export function addTableColumn(block: TableBlock): TableBlock {
  return asTable(requireDocCore("docTableMutate")(block, "addColumn", 0, 0, null), block);
}

export function insertTableColumnAt(block: TableBlock, index: number): TableBlock {
  return asTable(requireDocCore("docTableMutate")(block, "insertColumnAt", index, 0, null), block);
}

export function moveTableColumn(block: TableBlock, fromIndex: number, toIndex: number): TableBlock {
  return asTable(requireDocCore("docTableMutate")(block, "moveColumn", fromIndex, toIndex, null), block);
}

export function nextTableCellTarget(
  rowCount: number,
  colCount: number,
  row: number,
  col: number,
  dir: "next" | "prev" | "down" | "up",
): TableCellNavTarget | undefined {
  const target = requireDocCore("docTableNextCell")(rowCount, colCount, row, col, dir);
  if (!target) return undefined;
  return { row: target.row, col: target.col, ...(target.addRow ? { addRow: true } : {}) };
}

export function removeTableColumn(block: TableBlock, colIndex: number): TableBlock {
  return asTable(requireDocCore("docTableMutate")(block, "removeColumn", colIndex, 0, null), block);
}

export function updateTableHeader(block: TableBlock, colIndex: number, value: string): TableBlock {
  return asTable(requireDocCore("docTableMutate")(block, "updateHeader", colIndex, 0, value), block);
}

export function updateTableCell(block: TableBlock, rowIndex: number, colIndex: number, value: string): TableBlock {
  return asTable(requireDocCore("docTableMutate")(block, "updateCell", rowIndex, colIndex, value), block);
}

export function cycleTableAlignment(block: TableBlock, colIndex: number): TableBlock {
  return asTable(requireDocCore("docTableMutate")(block, "cycleAlignment", colIndex, 0, null), block);
}

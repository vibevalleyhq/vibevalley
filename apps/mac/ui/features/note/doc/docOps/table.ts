import type { DocBlock } from "@vibevalley/protocol";

import { plainText } from "../../../../infra/rich";

type TableAlignment = "left" | "center" | "right" | "";
type TableBlock = Extract<DocBlock, { type: "table" }>;

export const DEFAULT_TABLE_COL_WIDTH = 180;
export const MIN_TABLE_COL_WIDTH = 96;
export const DEFAULT_TABLE_ROW_HEIGHT = 34;
export const MIN_TABLE_ROW_HEIGHT = 28;

function distributeProportionalWidths(weights: readonly number[], targetTotal: number, minColWidth: number): number[] {
  const count = weights.length;
  if (count === 0) return [];
  const effectiveMin = targetTotal >= count * minColWidth ? minColWidth : Math.max(1, Math.floor(targetTotal / count));
  const rawSum = weights.reduce((acc, w) => acc + w, 0);
  if (rawSum <= 0) {
    const base = Math.floor(targetTotal / count);
    const rem = targetTotal - base * count;
    return weights.map((_, idx) => base + (idx < rem ? 1 : 0));
  }

  const locked: (number | undefined)[] = Array.from({ length: count }, () => undefined);
  let remainingBudget = targetTotal;
  let unlockedWeightSum = rawSum;

  for (;;) {
    let newlyLocked = false;
    for (let i = 0; i < count; i += 1) {
      if (locked[i] !== undefined) continue;
      const w = weights[i] ?? 0;
      const share = (w / unlockedWeightSum) * remainingBudget;
      if (share < effectiveMin) {
        locked[i] = effectiveMin;
        remainingBudget -= effectiveMin;
        unlockedWeightSum -= w;
        newlyLocked = true;
      }
    }
    if (!newlyLocked || unlockedWeightSum <= 0) break;
  }

  const out: number[] = Array.from({ length: count }, () => 0);
  const remainders: { readonly idx: number; readonly frac: number }[] = [];
  let allocated = 0;

  for (let i = 0; i < count; i += 1) {
    const fixed = locked[i];
    if (fixed !== undefined) {
      out[i] = fixed;
      allocated += fixed;
    } else {
      const w = weights[i] ?? 0;
      const exact = unlockedWeightSum > 0 ? (w / unlockedWeightSum) * remainingBudget : effectiveMin;
      const floored = Math.max(effectiveMin, Math.floor(exact));
      out[i] = floored;
      allocated += floored;
      remainders.push({ idx: i, frac: exact - floored });
    }
  }

  let leftover = targetTotal - allocated;
  remainders.sort((a, b) => b.frac - a.frac);
  for (let k = 0; k < leftover && remainders.length > 0; k += 1) {
    const target = remainders[k % remainders.length];
    out[target.idx] = (out[target.idx] ?? 0) + 1;
  }
  if (leftover < 0) {
    for (let i = count - 1; i >= 0 && leftover < 0; i -= 1) {
      const canDrop = Math.max(0, (out[i] ?? 0) - effectiveMin);
      const drop = Math.min(canDrop, -leftover);
      out[i] = (out[i] ?? 0) - drop;
      leftover += drop;
    }
  }

  return out;
}

/** A cell's text as read (Rust's plain text: marks dropped, a wiki link by its label), CJK characters counted twice. */
function tableCellReadLength(raw: string): number {
  const text = plainText(raw);
  let len = 0;
  for (const ch of text) len += /[\u2E80-\u9FFF\uAC00-\uD7AF\uF900-\uFAFF\uFF00-\uFFEF]/u.test(ch) ? 2 : 1;
  return len;
}

/**
 * How wide each column wants to be, by its longest header or cell, so a short numeric column does not get the same
 * share as a column of sentences. Clamped so one long cell wraps instead of taking the whole table.
 */
export function tableContentWeights(headers: readonly string[], rows: readonly (readonly string[])[]): number[] {
  return headers.map((header, col) => {
    let longest = tableCellReadLength(header);
    for (const row of rows) longest = Math.max(longest, tableCellReadLength(row[col] ?? ""));
    return Math.min(40, Math.max(4, longest));
  });
}

const TABLE_NUMBER = /^[+\-−]?[$€¥£]?\d[\d,]*(?:\.\d+)?\s*(?:%|[kKmMbB]|ms|s|h|x|×)?$/u;

/** A column whose every filled body cell is a number (with an optional sign, currency, thousands commas or unit). */
export function isNumericTableColumn(rows: readonly (readonly string[])[], col: number): boolean {
  let filled = 0;
  for (const row of rows) {
    const cell = (row[col] ?? "").trim();
    if (cell === "") continue;
    if (!TABLE_NUMBER.test(cell)) return false;
    filled += 1;
  }
  return filled > 0;
}

/** Numbers line up on the right unless the column was centered or right-aligned on purpose. */
export function effectiveTableAlignment(align: string | undefined, numeric: boolean): "left" | "center" | "right" {
  if (align === "center" || align === "right") return align;
  return numeric ? "right" : "left";
}

/** Explicit widths wider than the container keep the horizontal scroll instead of shrinking. */
export function computeTableColumnWidths(
  colCount: number,
  explicitWidths: readonly number[] | undefined,
  containerWidth: number,
  minColWidth = MIN_TABLE_COL_WIDTH,
  defaultColWidth = DEFAULT_TABLE_COL_WIDTH,
  contentWeights?: readonly number[],
): number[] {
  if (colCount <= 0) return [];
  const baseWidths = Array.from({ length: colCount }, (_, idx) => {
    const w = explicitWidths?.[idx];
    return typeof w === "number" && Number.isFinite(w) && w >= minColWidth ? Math.round(w) : defaultColWidth;
  });
  const avail = Math.round(containerWidth);
  if (avail <= 0) return baseWidths;

  const hasExplicit = explicitWidths !== undefined && explicitWidths.length > 0;
  const rawTotal = baseWidths.reduce((sum, w) => sum + w, 0);
  if (hasExplicit && rawTotal > avail) {
    return baseWidths;
  }

  const minTotal = colCount * minColWidth;
  if (avail < minTotal) {
    return hasExplicit ? baseWidths.map((w) => Math.max(minColWidth, w)) : Array.from({ length: colCount }, () => minColWidth);
  }

  const weights = hasExplicit ? baseWidths : Array.from({ length: colCount }, (_, idx) => contentWeights?.[idx] ?? 1);
  return distributeProportionalWidths(weights, avail, minColWidth);
}

export function computeTableDraggedColumnWidths(
  displayedWidths: readonly number[],
  colIdx: number,
  deltaX: number,
  containerWidth: number,
  minColWidth = MIN_TABLE_COL_WIDTH,
): number[] {
  const count = displayedWidths.length;
  if (colIdx < 0 || colIdx >= count) return [...displayedWidths];
  const rounded = displayedWidths.map((w) => Math.max(minColWidth, Math.round(w)));
  const currentTotal = rounded.reduce((sum, w) => sum + w, 0);
  const avail = Math.round(containerWidth);
  const nextLeft = Math.max(minColWidth, Math.round((rounded[colIdx] ?? DEFAULT_TABLE_COL_WIDTH) + deltaX));

  if (avail > 0 && currentTotal <= avail + 1 && colIdx < count - 1) {
    const leftBase = rounded[colIdx] ?? DEFAULT_TABLE_COL_WIDTH;
    const rightBase = rounded[colIdx + 1] ?? DEFAULT_TABLE_COL_WIDTH;
    const actualDelta = nextLeft - leftBase;
    const nextRight = Math.max(minColWidth, rightBase - actualDelta);
    return rounded.map((w, idx) => {
      if (idx === colIdx) return nextLeft;
      if (idx === colIdx + 1) return nextRight;
      return w;
    });
  }

  return rounded.map((w, idx) => (idx === colIdx ? nextLeft : w));
}

function normalizedRowHeights(block: TableBlock): number[] | undefined {
  if (block.rowHeights === undefined) return undefined;
  const headerH =
    typeof block.rowHeights[0] === "number" && block.rowHeights[0] >= MIN_TABLE_ROW_HEIGHT ? Math.round(block.rowHeights[0]) : DEFAULT_TABLE_ROW_HEIGHT;
  const body = block.rows.map((_, idx) => {
    const h = block.rowHeights?.[idx + 1];
    return typeof h === "number" && h >= MIN_TABLE_ROW_HEIGHT ? Math.round(h) : DEFAULT_TABLE_ROW_HEIGHT;
  });
  return [headerH, ...body];
}

export function addTableRow(block: TableBlock): TableBlock {
  const emptyRow = block.headers.map(() => "");
  const heights = normalizedRowHeights(block);
  return {
    ...block,
    rows: [...block.rows, emptyRow],
    ...(heights !== undefined ? { rowHeights: [...heights, DEFAULT_TABLE_ROW_HEIGHT] } : {}),
  };
}

export function insertTableRowAt(block: TableBlock, index: number): TableBlock {
  const clamped = Math.max(0, Math.min(block.rows.length, index));
  const emptyRow = block.headers.map(() => "");
  const heights = normalizedRowHeights(block);
  return {
    ...block,
    rows: [...block.rows.slice(0, clamped), emptyRow, ...block.rows.slice(clamped)],
    ...(heights !== undefined ? { rowHeights: [...heights.slice(0, clamped + 1), DEFAULT_TABLE_ROW_HEIGHT, ...heights.slice(clamped + 1)] } : {}),
  };
}

export function moveTableRow(block: TableBlock, fromIndex: number, toIndex: number): TableBlock {
  if (fromIndex === toIndex || fromIndex < 0 || toIndex < 0 || fromIndex >= block.rows.length || toIndex >= block.rows.length) {
    return block;
  }
  const next = [...block.rows];
  const [moved] = next.splice(fromIndex, 1);
  if (moved === undefined) return block;
  next.splice(toIndex, 0, moved);
  const heights = normalizedRowHeights(block);
  let nextHeights: number[] | undefined;
  if (heights !== undefined) {
    const bodyHeights = heights.slice(1);
    const [movedH] = bodyHeights.splice(fromIndex, 1);
    if (movedH !== undefined) bodyHeights.splice(toIndex, 0, movedH);
    nextHeights = [heights[0] ?? DEFAULT_TABLE_ROW_HEIGHT, ...bodyHeights];
  }
  return { ...block, rows: next, ...(nextHeights !== undefined ? { rowHeights: nextHeights } : {}) };
}

export function removeTableRow(block: TableBlock, rowIndex: number): TableBlock {
  if (block.rows.length <= 1) return block;
  const heights = normalizedRowHeights(block);
  return {
    ...block,
    rows: block.rows.filter((_, idx) => idx !== rowIndex),
    ...(heights !== undefined ? { rowHeights: [heights[0] ?? DEFAULT_TABLE_ROW_HEIGHT, ...heights.slice(1).filter((_, idx) => idx !== rowIndex)] } : {}),
  };
}

export function addTableColumn(block: TableBlock): TableBlock {
  const colNum = block.headers.length + 1;
  return {
    ...block,
    headers: [...block.headers, `Column ${colNum}`],
    rows: block.rows.map((row) => [...row, ""]),
    alignments: [...(block.alignments ?? block.headers.map(() => "left")), "left"],
    ...(block.columnWidths !== undefined ? { columnWidths: [...block.columnWidths, 180] } : {}),
  };
}

export function insertTableColumnAt(block: TableBlock, index: number): TableBlock {
  const clamped = Math.max(0, Math.min(block.headers.length, index));
  const colNum = block.headers.length + 1;
  const baseAligns = block.headers.map((_, idx) => block.alignments?.[idx] ?? "left");
  const nextWidths = block.columnWidths ? [...block.columnWidths.slice(0, clamped), 180, ...block.columnWidths.slice(clamped)] : undefined;
  return {
    ...block,
    headers: [...block.headers.slice(0, clamped), `Column ${colNum}`, ...block.headers.slice(clamped)],
    rows: block.rows.map((row) => [...row.slice(0, clamped), "", ...row.slice(clamped)]),
    alignments: [...baseAligns.slice(0, clamped), "left", ...baseAligns.slice(clamped)],
    ...(nextWidths !== undefined ? { columnWidths: nextWidths } : {}),
  };
}

export function moveTableColumn(block: TableBlock, fromIndex: number, toIndex: number): TableBlock {
  const count = block.headers.length;
  if (fromIndex === toIndex || fromIndex < 0 || toIndex < 0 || fromIndex >= count || toIndex >= count) {
    return block;
  }
  const reorder = <T>(arr: readonly T[]): T[] => {
    const next = [...arr];
    const [moved] = next.splice(fromIndex, 1);
    if (moved === undefined) return [...arr];
    next.splice(toIndex, 0, moved);
    return next;
  };
  const baseAligns = block.headers.map((_, idx) => block.alignments?.[idx] ?? "left");
  const baseWidths = block.columnWidths ? block.headers.map((_, idx) => block.columnWidths?.[idx] ?? 180) : undefined;
  return {
    ...block,
    headers: reorder(block.headers),
    rows: block.rows.map((row) => reorder(row)),
    alignments: reorder(baseAligns),
    ...(baseWidths !== undefined ? { columnWidths: reorder(baseWidths) } : {}),
  };
}

export interface TableCellNavTarget {
  readonly row: number;
  readonly col: number;
  readonly addRow?: boolean;
}

/** Computes next table cell target for Tab / Shift+Tab / Enter navigation (`row === -1` denotes header row). */
export function nextTableCellTarget(
  rowCount: number,
  colCount: number,
  row: number,
  col: number,
  dir: "next" | "prev" | "down" | "up",
): TableCellNavTarget | undefined {
  if (colCount <= 0 || rowCount <= 0) return undefined;
  if (dir === "next") {
    if (col + 1 < colCount) return { row, col: col + 1 };
    if (row + 1 < rowCount) return { row: row + 1, col: 0 };
    return { row: rowCount, col: 0, addRow: true };
  }
  if (dir === "prev") {
    if (col - 1 >= 0) return { row, col: col - 1 };
    if (row - 1 >= 0) return { row: row - 1, col: colCount - 1 };
    return undefined;
  }
  if (dir === "down") {
    if (row + 1 < rowCount) return { row: row + 1, col };
    return { row: rowCount, col, addRow: true };
  }
  if (row - 1 >= 0) return { row: row - 1, col };
  return undefined;
}

export function removeTableColumn(block: TableBlock, colIndex: number): TableBlock {
  if (block.headers.length <= 1) return block;
  return {
    ...block,
    headers: block.headers.filter((_, idx) => idx !== colIndex),
    rows: block.rows.map((row) => row.filter((_, idx) => idx !== colIndex)),
    alignments: block.alignments?.filter((_, idx) => idx !== colIndex),
    ...(block.columnWidths !== undefined ? { columnWidths: block.columnWidths.filter((_, idx) => idx !== colIndex) } : {}),
  };
}

export function updateTableHeader(block: TableBlock, colIndex: number, value: string): TableBlock {
  return {
    ...block,
    headers: block.headers.map((h, idx) => (idx === colIndex ? value : h)),
  };
}

export function updateTableCell(block: TableBlock, rowIndex: number, colIndex: number, value: string): TableBlock {
  return {
    ...block,
    rows: block.rows.map((row, rIdx) => (rIdx === rowIndex ? row.map((cell, cIdx) => (cIdx === colIndex ? value : cell)) : row)),
  };
}

export function cycleTableAlignment(block: TableBlock, colIndex: number): TableBlock {
  const order: readonly TableAlignment[] = ["left", "center", "right"];
  const current = block.alignments?.[colIndex] ?? "left";
  const curIdx = order.findIndex((a) => a === current);
  const nextAlign = order[(curIdx + 1) % order.length] ?? "left";
  const base = block.headers.map((_, idx) => block.alignments?.[idx] ?? "left");
  base[colIndex] = nextAlign;
  return { ...block, alignments: base };
}

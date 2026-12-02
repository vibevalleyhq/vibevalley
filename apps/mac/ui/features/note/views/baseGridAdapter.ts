import type { BaseCellValue, BaseColumn, BaseRow } from "@vibevalley/protocol";

import { coreBridge, type VvBaseGridCell, type VvBaseGridColumn, type VvBaseGridRow } from "../../../infra/rich";

const DEFAULT_COLUMN_WIDTH = 160;
const MIN_COLUMN_WIDTH = 80;
const MAX_COLUMN_WIDTH = 640;
export const VV_BASE_GRID_ROW_INDEX_WIDTH = 40;
export const VV_BASE_GRID_HEADER_HEIGHT = 32;

export interface ResolvedBaseGridCell {
  readonly text: string;
  readonly tone?: string | undefined;
}

function clampGridColumnWidth(width: number | undefined): number {
  if (width === undefined || !Number.isFinite(width)) return DEFAULT_COLUMN_WIDTH;
  return Math.max(MIN_COLUMN_WIDTH, Math.min(MAX_COLUMN_WIDTH, width));
}

function fallbackCellText(cell: BaseCellValue): string {
  switch (cell._tag) {
    case "text":
      return cell.value;
    case "number":
      return String(cell.value);
    case "bool":
      return cell.value ? "true" : "false";
    case "strings":
      return cell.items.join(", ");
    case "progress":
      return cell.total !== undefined ? `${cell.current}/${cell.total}` : `${cell.current}%`;
    case "dateRange":
      return cell.end !== undefined ? `${cell.start} – ${cell.end}` : cell.start;
    case "issueRef":
      return cell.issueId;
    case "noteRef":
      return cell.noteId;
    case "agentRef":
      return cell.agentId;
    case "agentRun":
      return cell.summary ?? cell.status;
    case "compare":
      return `${cell.shots.length}`;
  }
}

/** Formats a Base cell for native `VvBaseGrid`, delegating to Rust `VvCore.baseCellText` when available. */
function formatBaseGridCellText(cell: BaseCellValue | undefined): string {
  if (cell === undefined) return "";
  return coreBridge()?.baseCellText?.(cell) ?? fallbackCellText(cell);
}

/** Counts contiguous leading frozen or primary columns so `VvBaseGrid` draws its freeze divider accurately. */
export function countLeadingFrozenColumns(columns: readonly BaseColumn[]): number {
  let count = 0;
  for (const col of columns) {
    if (col.frozen === true || col.isPrimary === true) count += 1;
    else break;
  }
  return count;
}

/** Computes the logical `(x, y, width, height)` anchor box of a cell inside `VvBaseGrid`. */
export function computeGridCellAnchor(
  columns: readonly BaseColumn[],
  rowIndex: number,
  colIndex: number,
  rowHeight: number,
  widthOverrides?: ReadonlyMap<string, number>,
): { readonly x: number; readonly y: number; readonly width: number; readonly height: number } | undefined {
  const targetCol = columns[colIndex];
  if (targetCol === undefined || rowIndex < 0) return undefined;
  let x = VV_BASE_GRID_ROW_INDEX_WIDTH;
  for (let i = 0; i < colIndex; i += 1) {
    const col = columns[i];
    if (col !== undefined) x += clampGridColumnWidth(widthOverrides?.get(col.id) ?? col.width);
  }
  const width = clampGridColumnWidth(widthOverrides?.get(targetCol.id) ?? targetCol.width);
  const rh = Number.isFinite(rowHeight) && rowHeight >= 24 ? rowHeight : 34;
  return {
    x,
    y: VV_BASE_GRID_HEADER_HEIGHT + rowIndex * rh,
    width,
    height: rh,
  };
}

/** Computes the logical `(x, width)` anchor box of a header column inside `VvBaseGrid`. */
export function computeGridHeaderAnchor(
  columns: readonly BaseColumn[],
  colId: string,
  widthOverrides?: ReadonlyMap<string, number>,
): { readonly x: number; readonly width: number } | undefined {
  const colIndex = columns.findIndex((c) => c.id === colId);
  if (colIndex < 0) return undefined;
  const anchor = computeGridCellAnchor(columns, 0, colIndex, 34, widthOverrides);
  return anchor ? { x: anchor.x, width: anchor.width } : undefined;
}

/** Converts Base columns and optional per-column summary labels into typed `VvBaseGridColumn` props. */
export function toVvBaseGridColumns(
  columns: readonly BaseColumn[],
  summaries?: ReadonlyMap<string, string>,
  widthOverrides?: ReadonlyMap<string, number>,
): VvBaseGridColumn[] {
  return columns.map((col) => {
    const summary = summaries?.get(col.id);
    return {
      id: col.id,
      name: col.name,
      kind: col.kind,
      width: widthOverrides?.get(col.id) ?? col.width ?? DEFAULT_COLUMN_WIDTH,
      frozen: col.frozen === true ? true : null,
      summary: summary !== undefined && summary.length > 0 ? summary : null,
    };
  });
}

/** Converts Base rows into typed `VvBaseGridRow` props without JSON serialization. */
export function toVvBaseGridRows(
  rows: readonly BaseRow[],
  columns: readonly BaseColumn[],
  selectedRowIds?: ReadonlySet<string>,
  resolveCell?: (row: BaseRow, col: BaseColumn, raw: BaseCellValue | undefined) => ResolvedBaseGridCell,
): VvBaseGridRow[] {
  return rows.map((row, index) => {
    const cells: VvBaseGridCell[] = columns.map((col) => {
      const raw = row.cells[col.id];
      const resolved = resolveCell ? resolveCell(row, col, raw) : undefined;
      const text = resolved !== undefined ? resolved.text : formatBaseGridCellText(raw);
      const isBadge = col.kind === "select" || col.kind === "multiSelect";
      const checked = col.kind === "checkbox" && raw?._tag === "bool" ? raw.value : null;
      return {
        colId: col.id,
        text,
        tone: resolved?.tone ?? null,
        checked,
        badge: isBadge ? true : null,
      };
    });
    return {
      id: row.id,
      index,
      cells,
      selected: selectedRowIds?.has(row.id) === true ? true : null,
    };
  });
}

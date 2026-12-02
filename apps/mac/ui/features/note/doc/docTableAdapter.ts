import type { DocBlock } from "@vibevalley/protocol";

import { plainText, type VvDocTableColumn, type VvDocTableProps, type VvDocTableRow } from "../../../infra/rich";
import {
  DEFAULT_TABLE_COL_WIDTH,
  DEFAULT_TABLE_ROW_HEIGHT,
  effectiveTableAlignment,
  isNumericTableColumn,
  MIN_TABLE_COL_WIDTH,
  MIN_TABLE_ROW_HEIGHT,
} from "./docOps";

export type TableBlockData = Extract<DocBlock, { type: "table" }>;
export type DocTableSortDir = "asc" | "desc";

export interface DocTableSortState {
  readonly colIndex: number;
  readonly dir: DocTableSortDir;
}

export interface DocTableAdapterOptions {
  readonly columnWidths?: readonly number[] | undefined;
  readonly sort?: DocTableSortState | undefined;
  readonly selectedRow?: number | undefined;
  readonly selectedCol?: number | undefined;
  readonly rowHeight?: number | undefined;
  readonly showHeader?: boolean | undefined;
  readonly striped?: boolean | undefined;
  readonly readOnly?: boolean | undefined;
  readonly formatCell?: ((raw: string) => string) | undefined;
}

export interface NativeDocTableProps extends VvDocTableProps {
  readonly rowHeight: number;
  readonly selectedRow: number | null;
  readonly selectedCol: number | null;
  readonly showHeader: boolean;
  readonly striped: boolean;
  readonly readOnly: boolean;
}

export interface NativeDocTablePayload {
  readonly props: NativeDocTableProps;
  /** Maps each displayed row index back to its source index in `block.rows`. */
  readonly rowOrder: readonly number[];
}

export const DOC_TABLE_HEADER_HEIGHT = 34;
export const DOC_TABLE_MAX_VIEWPORT_HEIGHT = 480;
const DOC_TABLE_BORDER_SLACK = 2;

const DOC_TABLE_UNIT_SCALE: Readonly<Record<string, number>> = {
  k: 1_000,
  m: 1_000_000,
  b: 1_000_000_000,
};

function parseSortableNumber(raw: string): number | undefined {
  const trimmed = raw.trim();
  if (trimmed === "" || trimmed === "-" || trimmed === "—") return undefined;
  const normalized = trimmed
    .replace(/^−/u, "-")
    .replace(/^([+-]?)[$€¥£]/u, "$1")
    .replace(/,/gu, "")
    .trim();
  const match = /^([+-]?\d+(?:\.\d+)?)\s*(%|[kKmMbB]|ms|s|h|x|×)?$/u.exec(normalized);
  if (!match) return undefined;
  const num = Number(match[1]);
  if (!Number.isFinite(num)) return undefined;
  const unit = match[2]?.toLowerCase();
  const scale = unit !== undefined ? (DOC_TABLE_UNIT_SCALE[unit] ?? 1) : 1;
  return num * scale;
}

function resolveRowOrder(rows: readonly (readonly string[])[], colCount: number, sort: DocTableSortState | undefined): number[] {
  const indices = rows.map((_, idx) => idx);
  if (!sort || sort.colIndex < 0 || sort.colIndex >= colCount) {
    return indices;
  }
  const colIdx = sort.colIndex;
  const numeric = isNumericTableColumn(rows, colIdx);
  const factor = sort.dir === "desc" ? -1 : 1;
  indices.sort((aIdx, bIdx) => {
    const aRaw = (rows[aIdx]?.[colIdx] ?? "").trim();
    const bRaw = (rows[bIdx]?.[colIdx] ?? "").trim();
    if (aRaw === "" && bRaw === "") return aIdx - bIdx;
    if (aRaw === "") return 1;
    if (bRaw === "") return -1;
    if (numeric) {
      const aNum = parseSortableNumber(aRaw);
      const bNum = parseSortableNumber(bRaw);
      if (aNum !== undefined && bNum !== undefined && aNum !== bNum) {
        return (aNum - bNum) * factor;
      }
    }
    const cmp = aRaw.localeCompare(bRaw, undefined, { numeric: true, sensitivity: "base" });
    return cmp !== 0 ? cmp * factor : aIdx - bIdx;
  });
  return indices;
}

function clampExplicitWidth(raw: number | undefined): number | null {
  if (typeof raw !== "number" || !Number.isFinite(raw) || raw <= 0) return null;
  return Math.max(MIN_TABLE_COL_WIDTH, Math.round(raw));
}

function clampExplicitRowHeight(raw: number | undefined): number | null {
  if (typeof raw !== "number" || !Number.isFinite(raw) || raw < MIN_TABLE_ROW_HEIGHT) return null;
  return Math.round(raw);
}

/** Converts a doc `TableBlockData` into typed `VvDocTableProps` plus a display-to-source row index map. */
export function toVvDocTablePayload(block: TableBlockData, options: DocTableAdapterOptions = {}): NativeDocTablePayload {
  const colCount = block.headers.length;
  const formatText = options.formatCell ?? plainText;
  const rowOrder = resolveRowOrder(block.rows, colCount, options.sort);

  const columns: VvDocTableColumn[] = block.headers.map((header, colIdx) => {
    const numeric = isNumericTableColumn(block.rows, colIdx);
    const width = clampExplicitWidth(options.columnWidths?.[colIdx] ?? block.columnWidths?.[colIdx]);
    const sortDir = options.sort && options.sort.colIndex === colIdx ? options.sort.dir : null;
    return {
      header: formatText(header),
      width,
      align: effectiveTableAlignment(block.alignments?.[colIdx], numeric),
      sortDir,
    };
  });

  const validSourceRow =
    options.selectedRow !== undefined && options.selectedRow >= 0 && options.selectedRow < block.rows.length ? options.selectedRow : undefined;
  const mappedSelectedRow = validSourceRow !== undefined ? rowOrder.indexOf(validSourceRow) : -1;
  const selectedRow = mappedSelectedRow >= 0 ? mappedSelectedRow : null;
  const selectedCol = options.selectedCol !== undefined && options.selectedCol >= 0 && options.selectedCol < colCount ? options.selectedCol : null;

  const rows: VvDocTableRow[] = rowOrder.map((sourceRowIdx, displayRowIdx) => {
    const rawRow = block.rows[sourceRowIdx] ?? [];
    const cells = Array.from({ length: colCount }, (_, colIdx) => formatText(rawRow[colIdx] ?? ""));
    const height = clampExplicitRowHeight(block.rowHeights?.[sourceRowIdx + 1]);
    return {
      cells,
      height,
      selected: selectedRow === displayRowIdx ? true : null,
    };
  });

  const rowHeight =
    typeof options.rowHeight === "number" && Number.isFinite(options.rowHeight) && options.rowHeight >= MIN_TABLE_ROW_HEIGHT
      ? Math.round(options.rowHeight)
      : DEFAULT_TABLE_ROW_HEIGHT;

  return {
    props: {
      columns,
      rows,
      rowHeight,
      selectedRow,
      selectedCol,
      showHeader: options.showHeader ?? true,
      striped: options.striped ?? false,
      readOnly: options.readOnly ?? false,
    },
    rowOrder,
  };
}

/** Converts a doc `TableBlockData` directly into typed `VvDocTableProps`. */
export function toVvDocTableProps(block: TableBlockData, options: DocTableAdapterOptions = {}): VvDocTableProps {
  return toVvDocTablePayload(block, options).props;
}

/** Applies a native `VvDocTable` column resize event onto `TableBlockData.columnWidths`. */
export function applyDocTableColumnResize(block: TableBlockData, colIndex: number, rawWidth: number, displayedWidths?: readonly number[]): TableBlockData {
  const colCount = block.headers.length;
  if (colIndex < 0 || colIndex >= colCount || !Number.isFinite(rawWidth)) {
    return block;
  }
  const nextWidth = Math.max(MIN_TABLE_COL_WIDTH, Math.round(rawWidth));
  const nextWidths = Array.from({ length: colCount }, (_, idx) => {
    if (idx === colIndex) return nextWidth;
    const base = displayedWidths?.[idx] ?? block.columnWidths?.[idx] ?? DEFAULT_TABLE_COL_WIDTH;
    return Number.isFinite(base) && base >= MIN_TABLE_COL_WIDTH ? Math.round(base) : DEFAULT_TABLE_COL_WIDTH;
  });
  return { ...block, columnWidths: nextWidths };
}

/** Computes a bounded height for `VvDocTable` inside a vertically scrolling doc container so GPUI flex scroll never collapses to 0. */
export function estimateDocTableHeight(
  block: TableBlockData,
  options: { readonly showHeader?: boolean | undefined; readonly maxHeight?: number | undefined } = {},
): number {
  const showHeader = options.showHeader ?? true;
  const maxHeight = options.maxHeight ?? DOC_TABLE_MAX_VIEWPORT_HEIGHT;
  const headerH = showHeader ? DOC_TABLE_HEADER_HEIGHT : 0;
  let bodyH = 0;
  for (let rowIdx = 0; rowIdx < block.rows.length; rowIdx += 1) {
    const explicit = clampExplicitRowHeight(block.rowHeights?.[rowIdx + 1]);
    bodyH += explicit ?? DEFAULT_TABLE_ROW_HEIGHT;
  }
  const total = headerH + bodyH + DOC_TABLE_BORDER_SLACK;
  const minHeight = Math.max(headerH + DOC_TABLE_BORDER_SLACK, DEFAULT_TABLE_ROW_HEIGHT);
  return Math.max(minHeight, Math.min(maxHeight, total));
}

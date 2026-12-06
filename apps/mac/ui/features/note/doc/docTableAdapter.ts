import type { DocBlock } from "@vibevalley/protocol";

import { coreBridge, plainText, type VvDocTableColumn, type VvDocTableProps, type VvDocTableRow } from "../../../infra/rich";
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

function resolveRowOrder(rows: readonly (readonly string[])[], colCount: number, sort: DocTableSortState | undefined): number[] {
  const fn = coreBridge()?.docTableSortOrder;
  if (!fn) throw new Error("VvCore.docTableSortOrder unavailable");
  return fn(
    rows.map((r) => [...r]),
    colCount,
    sort ? sort.colIndex : null,
    sort?.dir === "desc",
  );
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

import type { BaseCellValue, BaseColumn, BaseRow } from "@vibevalley/protocol";

import { coreBridge, type VvBaseGridCell, type VvBaseGridColumn, type VvBaseGridRow } from "../../../infra/rich";

const DEFAULT_COLUMN_WIDTH = 160;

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
export function formatBaseGridCellText(cell: BaseCellValue | undefined): string {
  if (cell === undefined) return "";
  return coreBridge()?.baseCellText?.(cell) ?? fallbackCellText(cell);
}

/** Converts Base columns and optional per-column summary labels into typed `VvBaseGridColumn` props. */
export function toVvBaseGridColumns(columns: readonly BaseColumn[], summaries?: ReadonlyMap<string, string>): VvBaseGridColumn[] {
  return columns.map((col) => {
    const summary = summaries?.get(col.id);
    return {
      id: col.id,
      name: col.name,
      kind: col.kind,
      width: col.width ?? DEFAULT_COLUMN_WIDTH,
      frozen: col.frozen === true ? true : null,
      summary: summary !== undefined && summary.length > 0 ? summary : null,
    };
  });
}

/** Converts Base rows into typed `VvBaseGridRow` props without JSON serialization. */
export function toVvBaseGridRows(rows: readonly BaseRow[], columns: readonly BaseColumn[], selectedRowIds?: ReadonlySet<string>): VvBaseGridRow[] {
  return rows.map((row, index) => {
    const cells: VvBaseGridCell[] = columns.map((col) => {
      const raw = row.cells[col.id];
      const text = formatBaseGridCellText(raw);
      const isBadge = col.kind === "select" || col.kind === "multiSelect";
      const checked = col.kind === "checkbox" && raw?._tag === "bool" ? raw.value : null;
      return {
        colId: col.id,
        text,
        tone: null,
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

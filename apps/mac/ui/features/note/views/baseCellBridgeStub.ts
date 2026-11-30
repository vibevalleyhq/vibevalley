import type { BaseCellValue } from "@vibevalley/protocol";

import { setCoreBridgeForTest, type VvCoreBridge } from "../../../infra/rich";

// Headless `nsh test` has no native `vibevalley/rich`; this stands in for the Rust base cell readings with sample-sized
// answers (the real rules are tested in crates/core/src/note/base.rs).
function cellText(cell: BaseCellValue | undefined): string {
  switch (cell?._tag) {
    case "text":
      return cell.value;
    case "number":
      return String(cell.value);
    case "bool":
      return String(cell.value);
    case "strings":
      return cell.items.join(", ");
    case "dateRange":
      return cell.end ? `${cell.start} -> ${cell.end}` : cell.start;
    case "progress":
      return `${cell.current}%`;
    case "issueRef":
      return cell.issueId;
    case "noteRef":
      return cell.noteId;
    case "agentRef":
      return cell.agentId;
    case "agentRun":
      return cell.summary ?? cell.status;
    case undefined:
      return "";
  }
}

const baseCellBridgeStub: VvCoreBridge = {
  baseCellText: (cell) => cellText(cell ?? undefined),
  baseCellNumber: (cell) => {
    const n = cell?._tag === "number" ? cell.value : Number(cellText(cell ?? undefined));
    return Number.isFinite(n) ? n : 0;
  },
  baseCellItems: (cell) =>
    cell?._tag === "strings"
      ? cell.items.filter(Boolean)
      : cellText(cell ?? undefined)
          .split(",")
          .map((s) => s.trim())
          .filter(Boolean),
  baseRowTitle: (row, col) => (col === undefined || col === null ? "" : cellText(row.cells[col]).trim()) || row.id,
  baseRatingRange: (constraints) => ({ min: constraints?.min ?? 0, max: constraints?.ratingMax ?? 5 }),
  baseDateBounds: (text) => {
    const [start, end] = text.trim().split(" -> ");
    return end === undefined ? { isRange: false, ...(start ? { start } : {}) } : { isRange: true, ...(start ? { start } : {}), end };
  },
};

/** Installs `baseCellBridgeStub` for the rest of the test file. */
export function installBaseCellBridgeStub(): () => void {
  return setCoreBridgeForTest(baseCellBridgeStub);
}

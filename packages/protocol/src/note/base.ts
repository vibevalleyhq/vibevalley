import type { BaseCellValue, BaseColumn, BaseGroupSnapshot, BaseRow, BaseSummaryConfig, BaseSummaryResult } from "./shapes.gen";

export const BASE_TIMELINE_DAY_MS = 86_400_000;
const BASE_TIMELINE_FALLBACK_START_MS = Date.UTC(2026, 0, 1);

export type BaseTimelineScale = "week" | "month";

export interface BaseTimelineTick {
  readonly key: string;
  readonly label: string;
  readonly leftPct: number;
}

export interface BaseTimelineBar {
  readonly rowId: string;
  readonly startMs: number;
  readonly endMs: number;
  readonly leftPct: number;
  readonly widthPct: number;
}

export interface BaseTimelineSpan {
  readonly dateColumnId?: string;
  readonly minMs: number;
  readonly maxMs: number;
  readonly ticks: readonly BaseTimelineTick[];
  readonly bars: readonly BaseTimelineBar[];
}

function formatJsNumber(n: number): string {
  if (Math.abs(n - Math.round(n)) < 1e-9 && Math.abs(n) < 1e15) {
    return String(Math.round(n));
  }
  return n.toFixed(4).replace(/0+$/u, "").replace(/\.$/u, "");
}

/** Canonical cell-to-text formatting matching `crates/core/src/note/base.rs::cell_as_text`. */
export function baseCellAsText(cell: BaseCellValue | undefined): string {
  if (!cell) return "";
  switch (cell._tag) {
    case "text":
      return cell.value;
    case "number":
      return formatJsNumber(cell.value);
    case "bool":
      return cell.value ? "true" : "false";
    case "strings":
      return cell.items.join(", ");
    case "progress":
      return cell.total !== undefined && cell.total > 0
        ? `${formatJsNumber(cell.current)} / ${formatJsNumber(cell.total)}`
        : `${formatJsNumber(cell.current)}%`;
    case "dateRange":
      return cell.end !== undefined && cell.end !== "" && cell.end !== cell.start ? `${cell.start} -> ${cell.end}` : cell.start;
    case "issueRef":
      return cell.issueId;
    case "noteRef":
      return cell.noteId;
    case "agentRef":
      return cell.agentId;
    case "agentRun":
      return cell.summary ?? cell.status;
  }
}

/** Canonical numeric extraction matching `crates/core/src/note/base.rs::cell_as_number`. */
export function baseCellAsNumber(cell: BaseCellValue | undefined): number | undefined {
  if (!cell) return undefined;
  switch (cell._tag) {
    case "number":
      return cell.value;
    case "progress":
      return cell.total !== undefined && cell.total > 0 ? (cell.current / cell.total) * 100 : cell.current;
    case "text": {
      const trimmed = cell.value.trim();
      if (trimmed === "") return undefined;
      const n = Number(trimmed);
      return Number.isFinite(n) ? n : undefined;
    }
    case "bool":
      return cell.value ? 1 : 0;
    case "strings":
    case "dateRange":
    case "issueRef":
    case "noteRef":
    case "agentRef":
    case "agentRun":
      return undefined;
  }
}

/** Canonical emptiness predicate matching `crates/core/src/note/base.rs::cell_is_empty`. */
export function baseCellIsEmpty(cell: BaseCellValue | undefined): boolean {
  if (!cell) return true;
  switch (cell._tag) {
    case "text":
      return cell.value.trim() === "";
    case "strings":
      return cell.items.length === 0;
    case "dateRange":
      return cell.start.trim() === "" && (cell.end === undefined || cell.end.trim() === "");
    case "issueRef":
      return cell.issueId.trim() === "";
    case "noteRef":
      return cell.noteId.trim() === "";
    case "agentRef":
      return cell.agentId.trim() === "";
    case "number":
    case "bool":
    case "progress":
    case "agentRun":
      return false;
  }
}

/** Canonical Kanban / board grouping matching `crates/core/src/note/base.rs::build_base_groups`. */
export function buildBaseGroups(
  columns: readonly BaseColumn[],
  rows: readonly BaseRow[],
  groupColId: string | undefined,
  hideEmpty: boolean,
): BaseGroupSnapshot[] {
  if (groupColId === undefined) return [];
  const col = columns.find((c) => c.id === groupColId);
  const buckets = new Map<string, string[]>();
  const order: string[] = [];
  const labelMap = new Map<string, string>();

  if (col?.options) {
    for (const opt of col.options) {
      order.push(opt.value);
      labelMap.set(opt.value, opt.label ?? opt.value);
      if (!buckets.has(opt.value)) buckets.set(opt.value, []);
    }
  }

  for (const row of rows) {
    const raw = baseCellAsText(row.cells[groupColId]).trim();
    const key = raw === "" ? "" : raw;
    if (!buckets.has(key)) {
      order.push(key);
      buckets.set(key, []);
    }
    buckets.get(key)!.push(row.id);
  }

  const out: BaseGroupSnapshot[] = [];
  for (const key of order) {
    const rowIds = buckets.get(key);
    if (!rowIds) continue;
    buckets.delete(key);
    if (rowIds.length === 0 && (key === "" || hideEmpty)) continue;
    const label = key === "" ? "Uncategorized" : (labelMap.get(key) ?? key);
    out.push({ key, label, rowIds, count: rowIds.length });
  }
  return out;
}

/** Canonical column summary aggregation matching `crates/core/src/note/base.rs::compute_base_summaries`. */
export function computeBaseSummaries(rows: readonly BaseRow[], summaries: readonly BaseSummaryConfig[]): BaseSummaryResult[] {
  return summaries.map((cfg) => {
    let value: string;
    switch (cfg.op) {
      case "count":
      case "countFilled": {
        const count = rows.filter((r) => !baseCellIsEmpty(r.cells[cfg.columnId])).length;
        value = String(count);
        break;
      }
      case "countEmpty": {
        const count = rows.filter((r) => baseCellIsEmpty(r.cells[cfg.columnId])).length;
        value = String(count);
        break;
      }
      case "percentFilled": {
        if (rows.length === 0) {
          value = "0%";
        } else {
          const count = rows.filter((r) => !baseCellIsEmpty(r.cells[cfg.columnId])).length;
          value = `${Math.floor((count * 100) / rows.length)}%`;
        }
        break;
      }
      case "unique": {
        const unique = new Set<string>();
        for (const r of rows) {
          const cell = r.cells[cfg.columnId];
          if (!cell) continue;
          const text = baseCellAsText(cell);
          if (text.trim() !== "") unique.add(text);
        }
        value = String(unique.size);
        break;
      }
      case "sum":
      case "avg":
      case "min":
      case "max": {
        const nums: number[] = [];
        for (const r of rows) {
          const n = baseCellAsNumber(r.cells[cfg.columnId]);
          if (n !== undefined) nums.push(n);
        }
        if (nums.length === 0) {
          value = "—";
        } else {
          let agg: number;
          switch (cfg.op) {
            case "sum":
              agg = nums.reduce((acc, n) => acc + n, 0);
              break;
            case "avg":
              agg = nums.reduce((acc, n) => acc + n, 0) / nums.length;
              break;
            case "min":
              agg = Math.min(...nums);
              break;
            case "max":
              agg = Math.max(...nums);
              break;
          }
          value = formatJsNumber(agg);
        }
        break;
      }
    }
    return { columnId: cfg.columnId, op: cfg.op, value };
  });
}

/** Parses a leading `YYYY-MM-DD` date string into UTC midnight milliseconds. */
export function parseIsoDayMs(raw: string): number | undefined {
  const m = /^(\d{4})-(\d{2})-(\d{2})/u.exec(raw.trim());
  if (!m) return undefined;
  const year = Number(m[1]);
  const month = Number(m[2]);
  const day = Number(m[3]);
  if (month < 1 || month > 12 || day < 1 || day > 31) return undefined;
  return Date.UTC(year, month - 1, day);
}

function formatShortUtcDate(ms: number): string {
  const d = new Date(ms);
  return `${d.getUTCMonth() + 1}/${d.getUTCDate()}`;
}

/** Canonical timeline span projection matching `crates/core/src/note/base.rs::project_base_timeline`. */
export function projectBaseTimeline(rows: readonly BaseRow[], columns: readonly BaseColumn[], scale: BaseTimelineScale): BaseTimelineSpan {
  const dateCol = columns.find((c) => c.kind === "date");
  if (rows.length === 0) {
    return {
      ...(dateCol ? { dateColumnId: dateCol.id } : {}),
      minMs: 0,
      maxMs: BASE_TIMELINE_DAY_MS * 7,
      ticks: [],
      bars: [],
    };
  }

  const rawSpans = rows.map((row) => {
    const rawDate = dateCol ? baseCellAsText(row.cells[dateCol.id]).trim() : "";
    let startMs: number | undefined;
    let endMs: number | undefined;
    if (rawDate !== "") {
      const parts = rawDate.split(/\s*(?:->|to|\/|\.\.)\s*/iu);
      startMs = parseIsoDayMs(parts[0] ?? rawDate);
      endMs = parts[1] !== undefined && parts[1] !== "" ? parseIsoDayMs(parts[1]) : startMs;
    }
    const fallbackStart = row.createdAt > 0 ? row.createdAt : BASE_TIMELINE_FALLBACK_START_MS;
    const s = startMs ?? fallbackStart;
    const e = Math.max(s + BASE_TIMELINE_DAY_MS, (endMs ?? s) + BASE_TIMELINE_DAY_MS);
    return { rowId: row.id, startMs: s, endMs: e };
  });

  const minMs = Math.min(...rawSpans.map((s) => s.startMs));
  const rawMax = Math.max(...rawSpans.map((s) => s.endMs));
  const minWindow = scale === "week" ? BASE_TIMELINE_DAY_MS * 7 : BASE_TIMELINE_DAY_MS * 28;
  const spanMs = Math.max(minWindow, rawMax - minMs);
  const maxMs = minMs + spanMs;

  const tickCount = scale === "week" ? 7 : 4;
  const ticks: BaseTimelineTick[] = Array.from({ length: tickCount }, (_, i) => {
    const tMs = minMs + Math.trunc((spanMs * i) / tickCount);
    return {
      key: `tick-${i}`,
      label: formatShortUtcDate(tMs),
      leftPct: (i / tickCount) * 100,
    };
  });

  const bars: BaseTimelineBar[] = rawSpans.map((s) => {
    const leftPct = Math.max(0, Math.min(96, ((s.startMs - minMs) / spanMs) * 100));
    const widthPct = Math.max(4, Math.min(100 - leftPct, ((s.endMs - s.startMs) / spanMs) * 100));
    return {
      rowId: s.rowId,
      startMs: s.startMs,
      endMs: s.endMs,
      leftPct,
      widthPct,
    };
  });

  return {
    ...(dateCol ? { dateColumnId: dateCol.id } : {}),
    minMs,
    maxMs,
    ticks,
    bars,
  };
}

import { t } from "@vibevalley/i18n";
import {
  type BaseDateBounds,
  type BaseRatingRange,
  type BaseTimelineSpan,
  type BaseTimelineTick,
  type BaseCellValue,
  type BaseColumn,
  type BaseColumnKind,
  type BaseRow,
  type BaseRowDensity,
  type BaseSelectOption,
  type BaseSummaryOp,
  type Note,
} from "@vibevalley/protocol";
import type { ThemeTone } from "@vibevalley/ui/components";

import type { IconName } from "../../../design/icons";
import type { DotTone } from "../../../design/Tag";
import { coreBridge } from "../../../infra/rich";

interface OptionToneLook {
  readonly bgClass: string;
  readonly textClass: string;
  readonly mixToken?: ThemeTone;
  /** The solid dot a grid cell draws in place of the tinted pill. */
  readonly dot: DotTone;
}

const OK_TONE: OptionToneLook = { bgClass: "bg-ok-soft", textClass: "text-ok-ink", dot: "leaf" };
const WARN_TONE: OptionToneLook = { bgClass: "bg-warn-soft", textClass: "text-warn-ink", dot: "wheat" };
const BAD_TONE: OptionToneLook = { bgClass: "bg-bad-soft", textClass: "text-berry", dot: "berry" };
const INFO_TONE: OptionToneLook = { bgClass: "", textClass: "text-water", mixToken: "water", dot: "water" };
const QUIET_TONE: OptionToneLook = { bgClass: "bg-hover", textClass: "text-muted", dot: "muted" };
const PLAIN_TONE: OptionToneLook = { bgClass: "bg-hover", textClass: "text-ink", dot: "faint" };

const OPTION_TONES: Readonly<Record<string, OptionToneLook>> = {
  green: OK_TONE,
  leaf: OK_TONE,
  ok: OK_TONE,
  amber: WARN_TONE,
  wheat: WARN_TONE,
  yellow: WARN_TONE,
  warn: WARN_TONE,
  red: BAD_TONE,
  berry: BAD_TONE,
  bad: BAD_TONE,
  blue: INFO_TONE,
  water: INFO_TONE,
  info: INFO_TONE,
  stone: QUIET_TONE,
  gray: QUIET_TONE,
  muted: QUIET_TONE,
};

export function optionToneLook(color: string | undefined): OptionToneLook {
  if (!color) return PLAIN_TONE;
  return OPTION_TONES[color.toLowerCase()] ?? PLAIN_TONE;
}

export function columnKindIcon(kind: BaseColumnKind): IconName {
  switch (kind) {
    case "text":
      return "edit";
    case "number":
      return "spend";
    case "select":
      return "choose";
    // Not "filter": the toolbar's filter button uses it, and a column head would read as filterable.
    case "multiSelect":
      return "catalog";
    case "date":
      return "calendar";
    case "checkbox":
      return "ticked";
    case "media":
      return "image";
    case "compare":
      return "diff";
    case "issueRef":
      return "issues";
    case "agentRef":
      return "agents";
    case "noteRef":
      return "notes";
    case "formula":
      return "bolt";
    case "agentAction":
      return "play";
    case "rating":
      return "react";
    case "progress":
      return "partly";
    case "url":
      return "link";
  }
}

export function formatBaseNumber(n: number): string {
  if (!Number.isFinite(n)) return "—";
  if (Math.abs(n - Math.round(n)) < 1e-9 && Math.abs(n) < 1e15) {
    return String(Math.round(n));
  }
  return n.toFixed(4).replace(/\.?0+$/u, "");
}

export function summaryOpLabel(op: BaseSummaryOp): string {
  switch (op) {
    case "count":
      return t("web.note.base.summary.count");
    case "countEmpty":
      return t("web.note.base.summary.countEmpty");
    case "countFilled":
      return t("web.note.base.summary.countFilled");
    case "percentFilled":
      return t("web.note.base.summary.percentFilled");
    case "unique":
      return t("web.note.base.summary.unique");
    case "sum":
      return t("web.note.base.summary.sum");
    case "avg":
      return t("web.note.base.summary.avg");
    case "min":
      return t("web.note.base.summary.min");
    case "max":
      return t("web.note.base.summary.max");
  }
}

/** A column's grid width: its saved width, else a default sized to what its kind shows (a title reads wide, a status or a date narrow). */
export function columnWidthPx(col: BaseColumn): number {
  const minForKind = col.kind === "checkbox" ? 56 : 72;
  if (typeof col.width === "number" && Number.isFinite(col.width) && col.width > 0) {
    return Math.max(minForKind, Math.min(420, Math.round(col.width)));
  }
  switch (col.kind) {
    case "checkbox":
      return 80;
    case "number":
      return 88;
    case "rating":
      return 112;
    case "progress":
      return 128;
    case "select":
      return 116;
    case "date":
      return 112;
    case "formula":
      return 112;
    case "url":
      return 160;
    case "multiSelect":
      return 160;
    case "agentRef":
      return 140;
    case "media":
      return 88;
    case "compare":
      return 176;
    case "noteRef":
    case "issueRef":
      return 200;
    case "agentAction":
      return 200;
    case "text":
      return col.isPrimary === true ? 260 : 180;
  }
}

const ISO_DAY_EXACT_RE = /^(\d{4})-(\d{2})-(\d{2})$/u;

/** A date cell's days as the server reads them on save (Rust `date_bounds`). */
export function parseDateRangeCell(raw: string): BaseDateBounds {
  return coreBridge()?.baseDateBounds?.(raw) ?? { isRange: false };
}

function shortIsoDay(iso: string, includeYear: boolean): string {
  const m = ISO_DAY_EXACT_RE.exec(iso);
  if (!m) return iso;
  const year = m[1] ?? "";
  const month = String(Number(m[2]));
  const day = String(Number(m[3]));
  return includeYear ? `${year.slice(2)}/${month}/${day}` : `${month}/${day}`;
}

/** Formats ISO date or `YYYY-MM-DD -> YYYY-MM-DD` range into compact `11/23–11/26` display text. */
export function formatCompactDateCell(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed) return "";
  const parsed = parseDateRangeCell(trimmed);
  if (parsed.isRange) {
    const { start, end } = parsed;
    if (start && end) {
      if (start === end) return shortIsoDay(start, false);
      const crossYear = start.slice(0, 4) !== end.slice(0, 4);
      return `${shortIsoDay(start, crossYear)}–${shortIsoDay(end, crossYear)}`;
    }
    if (start) return `${shortIsoDay(start, false)}–…`;
    if (end) return `…–${shortIsoDay(end, false)}`;
    return trimmed;
  }
  return parsed.start ?? trimmed;
}

function formatCellNumber(n: number): string {
  if (!Number.isFinite(n)) return "";
  if (Math.abs(n - Math.round(n)) < 1e-9 && Math.abs(n) < 1e15) {
    return String(Math.round(n));
  }
  return String(n);
}

/** A cell as display text (mirrors Rust `crates/note/src/base.rs::cell_as_text` in O(1) without per-cell FFI). */
export function baseCellAsText(cell: BaseCellValue | undefined): string {
  if (cell === undefined) return "";
  switch (cell._tag) {
    case "text":
      return cell.value;
    case "number":
      return formatCellNumber(cell.value);
    case "bool":
      return cell.value ? "true" : "false";
    case "strings":
      return cell.items.join(", ");
    case "progress":
      return cell.total !== undefined && cell.total > 0
        ? `${formatCellNumber(cell.current)} / ${formatCellNumber(cell.total)}`
        : `${formatCellNumber(cell.current)}%`;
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
    case "compare":
      return cell.shots.map((p) => p.label).join(", ");
  }
}

/** A cell as a number (mirrors Rust `crates/note/src/base.rs::cell_as_number` in O(1) without per-cell FFI). */
export function baseCellAsNumber(cell: BaseCellValue | undefined): number {
  if (cell === undefined) return 0;
  switch (cell._tag) {
    case "number":
      return cell.value;
    case "progress":
      return cell.total !== undefined && cell.total > 0 ? (cell.current / cell.total) * 100 : cell.current;
    case "text": {
      const trimmed = cell.value.trim();
      if (trimmed === "") return 0;
      const n = Number(trimmed);
      return Number.isFinite(n) ? n : 0;
    }
    case "bool":
      return cell.value ? 1 : 0;
    case "strings":
    case "dateRange":
    case "issueRef":
    case "noteRef":
    case "agentRef":
    case "agentRun":
    case "compare":
      return 0;
  }
}

/** Whether a checkbox cell is ticked: only a bool cell is, as checkbox columns hold nothing else (formulas return bool cells too). */
export function baseCellAsBool(cell: BaseCellValue | undefined): boolean {
  return cell?._tag === "bool" && cell.value;
}

/** A rating column's stars as the server accepts them (Rust `rating_range`). */
export function ratingRangeOf(col: BaseColumn): BaseRatingRange {
  return coreBridge()?.baseRatingRange?.(col.constraints) ?? { min: 0, max: 0 };
}

/** The values a multi-select or media cell holds (Rust `cell_items`); a `data:` URI stays whole. */
export function baseCellItems(cell: BaseCellValue | undefined): string[] {
  return coreBridge()?.baseCellItems?.(cell) ?? [];
}

export function findSelectOption(col: BaseColumn, value: string): BaseSelectOption | undefined {
  return col.options?.find((opt) => opt.value === value);
}

/** The row's name: its cell in the title column the server chose (`BaseViewSnapshot.primaryColumnId`), else its id. */
export function rowTitleOf(row: BaseRow, titleColumnId: string | undefined): string {
  return coreBridge()?.baseRowTitle?.(row, titleColumnId) ?? row.id;
}

export function firstMediaOfRow(row: BaseRow, columns: readonly BaseColumn[], notesById: ReadonlyMap<string, Note>): string | undefined {
  for (const col of columns) {
    if (col.kind !== "media") continue;
    const first = baseCellItems(row.cells[col.id])[0];
    if (first) return first;
  }
  if (String(row.noteId) !== "") {
    const coverPath = notesById.get(row.noteId)?.cover?.path;
    if (coverPath) return coverPath;
  }
  return undefined;
}

interface TimelineBarItem {
  readonly row: BaseRow;
  readonly title: string;
  readonly startMs: number;
  readonly endMs: number;
  readonly dateLabel: string;
  readonly leftPct: number;
  readonly widthPct: number;
}

export interface TimelineView {
  readonly dateColumnId: string | undefined;
  readonly minMs: number;
  readonly maxMs: number;
  readonly ticks: readonly BaseTimelineTick[];
  readonly bars: readonly TimelineBarItem[];
}

function formatShortUtcDate(ms: number): string {
  const d = new Date(ms);
  return `${d.getUTCMonth() + 1}/${d.getUTCDate()}`;
}

/**
 * The server's timeline (`BaseViewSnapshot.timeline`) with each bar joined to its row for drawing: the row, its title
 * and how its dates read. Rows the page no longer has are left out.
 */
export function timelineViewOf(span: BaseTimelineSpan | undefined, rowsById: ReadonlyMap<string, BaseRow>, titleColumnId: string | undefined): TimelineView {
  if (!span) return { dateColumnId: undefined, minMs: 0, maxMs: 0, ticks: [], bars: [] };
  const bars: TimelineBarItem[] = [];
  for (const bar of span.bars) {
    const row = rowsById.get(bar.rowId);
    if (!row) continue;
    const rawDate = span.dateColumnId === undefined ? "" : baseCellAsText(row.cells[span.dateColumnId]).trim();
    bars.push({
      row,
      title: rowTitleOf(row, titleColumnId),
      startMs: bar.startMs,
      endMs: bar.endMs,
      dateLabel: rawDate ? formatCompactDateCell(rawDate) : formatShortUtcDate(bar.startMs),
      leftPct: bar.leftPct,
      widthPct: bar.widthPct,
    });
  }
  return { dateColumnId: span.dateColumnId, minMs: span.minMs, maxMs: span.maxMs, ticks: span.ticks, bars };
}

/** A grid row's height at each density, in points. */
export const BASE_ROW_HEIGHT: Readonly<Record<BaseRowDensity, number>> = { compact: 28, default: 32, comfortable: 40 };

function isCellEmpty(cell: BaseCellValue | undefined): boolean {
  if (cell === undefined) return true;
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
    case "compare":
      return cell.shots.length === 0;
    case "number":
    case "bool":
    case "progress":
    case "agentRun":
      return false;
  }
}

/** Whether a board or gallery card draws the cell (mirrors Rust `crates/note/src/base.rs::card_shows_cell` in O(1) without per-cell FFI). */
export function baseCardShowsCell(col: BaseColumn, cell: BaseCellValue | undefined): boolean {
  if (isCellEmpty(cell)) return false;
  if (col.kind === "checkbox" && cell?._tag === "bool") return cell.value;
  if (col.kind === "rating" && cell?._tag === "number") return cell.value > 0;
  return true;
}

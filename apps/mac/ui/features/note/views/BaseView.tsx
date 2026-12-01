import { computed, keymap, List, PanResponder, signal, Text, untracked, View, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  BASE_DATE_RANGE_SEPARATORS,
  BaseSummaryOpValues,
  type BaseCellValue,
  type BaseColumn,
  type BaseColumnMutateRequest,
  type BaseDecoration,
  type BaseGroupSnapshot,
  type BaseRow,
  type BaseRowMutateRequest,
  type BaseRunAgentColumnRequest,
  type BaseRunAgentColumnResult,
  type BaseSummaryOp,
  type BaseUpsertRowRequest,
  type BaseSheetMeta,
  type BaseViewConfig,
  type BaseViewKind,
  type BaseViewMutateRequest,
  type BaseViewSnapshot,
  type Issue,
  type IssueId,
  type Note,
  type NoteId,
} from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { SearchField } from "../../../design/Field";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { SelectionLayer } from "../../../design/Layer";
import { Banner, Empty, Pressable, Scroll } from "../../../design/layout";
import { Menu, MenuItem } from "../../../design/Menu";
import { Popover } from "../../../design/Popover";
import { Segmented } from "../../../design/Segmented";
import { Dot, type DotTone } from "../../../design/Tag";
import { estimateLabelWidth } from "../../../design/textOverflow";
import { Bubble } from "../../../design/Tip";
import { toast } from "../../../design/toasts";
import { mix, tone } from "../../../design/tone";
import { reasonOf } from "../../../infra/api";
import { createSettled } from "../../../infra/base/dom";
import { createSelector } from "../../../infra/base/selector";
import { ready, useAgents } from "../../../infra/query";
import { createEffect } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";
import { NoteMediaProvider } from "../doc/resolveMediaSrc";
import { VisualReviewLightbox } from "../doc/VisualReviewLightbox";
import { BASE_CELL_INSET, BaseCellControl, type BaseCellNavDirection } from "./BaseCell";
import { BaseDecorationBanner, BaseGalleryCard } from "./BaseGalleryCard";
import {
  BASE_ROW_HEIGHT,
  baseCardShowsCell,
  baseCellAsText,
  columnKindIcon,
  columnWidthPx,
  findSelectOption,
  formatCompactDateCell,
  optionToneLook,
  rowTitleOf,
  timelineViewOf,
  summaryOpLabel,
} from "./baseModel";
import { BaseRowDrawer } from "./BaseRowDrawer";
import { AddColumnPopover, ColumnSchemaPopover, type ColumnQuickActions } from "./BaseSchemaPopover";
import { AddViewPopover, BaseFieldsPopover, BaseFilterPopover, BaseGroupPopover, BaseSortPopover } from "./BaseToolbarPopovers";
import { CompareReviewer, type CompareReviewWrites } from "./CompareReviewer";

const DAY_MS = 86_400_000;
// Where a timeline row's track starts and ends inside the box: the row's px-3 plus the resizable title column, and px-3.
const TIMELINE_TRACK_PADDING = 12;
const TIMELINE_TRACK_RIGHT = 12;
const TIMELINE_TITLE_MIN = 140;
const TIMELINE_TITLE_MAX = 480;
const TIMELINE_TITLE_DEFAULT = 224;

interface BoxBounds {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

function formatUtcIsoDay(ms: number): string {
  const d = new Date(ms);
  const y = d.getUTCFullYear();
  const m = String(d.getUTCMonth() + 1).padStart(2, "0");
  const day = String(d.getUTCDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

interface BaseViewProps {
  readonly note: Note;
  readonly snapshot?: BaseViewSnapshot | undefined;
  readonly error?: string | undefined;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly activeSheetId?: string | undefined;
  readonly activeViewId?: string | undefined;
  readonly busy?: boolean | undefined;
  readonly onSelectView: (sheetId: string, viewId: string) => void;
  /** The search once typing settles: the server narrows the rows, groups and summaries it sends to it. */
  readonly onSearch?: ((query: string) => void) | undefined;
  readonly onUpsertRow: (req: BaseUpsertRowRequest) => Promise<void> | void;
  readonly onMutateColumn?: ((req: BaseColumnMutateRequest) => Promise<void> | void) | undefined;
  readonly onMutateView?: ((req: BaseViewMutateRequest) => Promise<void> | void) | undefined;
  readonly onMutateRow?: ((req: BaseRowMutateRequest) => Promise<void> | void) | undefined;
  readonly onSetRowInTree?: ((noteId: NoteId, inTree: boolean) => Promise<void> | void) | undefined;
  readonly onRunAgentColumn: (req: BaseRunAgentColumnRequest) => Promise<BaseRunAgentColumnResult | void>;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly onCreatePageForRow?: ((row: BaseRow) => Promise<NoteId | undefined>) | undefined;
}

/** The sheet's name beside the view switch; with more than one sheet it opens a list to change to another. */
function SheetPicker(props: { readonly sheets: readonly BaseSheetMeta[]; readonly active: BaseSheetMeta; readonly onPick: (id: string) => void }) {
  const title = () => (
    <View testID="base-sheet-picker" class="h-7 flex-row items-center gap-1.5 rounded-md px-2 hover:bg-hover aria-expanded:bg-selected">
      <Text class="text-sm font-semibold text-ink">{props.active.name}</Text>
      <Text class="text-2xs text-faint tabular-nums">{String(props.active.rowCount)}</Text>
      <If when={props.sheets.length > 1}>
        <Icon name="expand" size={10} tone="muted" />
      </If>
    </View>
  );
  return (
    <If when={props.sheets.length > 1} else={title()}>
      <Menu
        placement="bottom"
        align="start"
        offset={4}
        popupClass="min-w-44 max-h-80 gap-0.5 rounded-lg border border-line bg-elevated p-1 shadow-float"
        trigger={title()}
      >
        <Each of={props.sheets} key={(sh) => sh.id}>
          {(sh) => (
            <MenuItem
              testID={`base-sheet-${sh().id}`}
              onSelect={() => props.onPick(sh().id)}
              class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-hover focus:bg-hover"
            >
              <Text class={`min-w-0 flex-1 truncate text-sm ${sh().id === props.active.id ? "text-ink" : "text-muted"}`}>{sh().name}</Text>
              <Text class="text-2xs text-faint tabular-nums">{String(sh().rowCount)}</Text>
            </MenuItem>
          )}
        </Each>
      </Menu>
    </If>
  );
}

/** Two columns of three dots: no reicon draws a grip, and a ⋯ would read as a menu. Shown in place of the row number while the row is hovered. */
function RowGrip() {
  const dot = "size-0.5 rounded-full bg-faint";
  return (
    <View
      testID="base-row-grip"
      class="pointer-events-none absolute inset-0 items-center justify-center opacity-0 group-hover:opacity-100 group-focus-within:opacity-100"
    >
      <View class="flex-row gap-0.5">
        <View class="gap-0.5">
          <View class={dot} />
          <View class={dot} />
          <View class={dot} />
        </View>
        <View class="gap-0.5">
          <View class={dot} />
          <View class={dot} />
          <View class={dot} />
        </View>
      </View>
    </View>
  );
}

export function BaseView(props: BaseViewProps) {
  const allAgents = useAgents();
  const filterText = signal("");
  const selectedRowId = signal<string | undefined>(undefined);
  const reviewLightboxRowId = signal<string | undefined>(undefined);
  const compareReviewRowId = signal<string | undefined>(undefined);
  const localViewKind = signal<BaseViewKind | undefined>(undefined);
  const timelineScale = signal<"week" | "month">("week");
  const runningColumnId = signal<string | undefined>(undefined);
  const tableViewportWidth = signal<number | undefined>(undefined);
  const boardViewportWidth = signal(0);
  const galleryViewportWidth = signal(0);

  // A cell set to undefined is being cleared.
  const optimisticCells = signal<ReadonlyMap<string, Readonly<Record<string, BaseCellValue | undefined>>>>(new Map());
  const cellErrors = signal<ReadonlyMap<string, string>>(new Map());
  const focusedCell = signal<{ readonly rowId: string; readonly colId: string } | undefined>(undefined);
  // While a cell picker or editor is open, arrow keys belong to it; moving the grid focus underneath desyncs them.
  const cellEditing = signal(false);
  // Row ids present when "add row" was pressed; the first id outside this set is the new row, which gets its title opened for typing.
  const rowIdsBeforeAdd = signal<ReadonlySet<string> | undefined>(undefined);
  const editRequestKey = signal<string | undefined>(undefined);
  const summaryPickerColId = signal<string | undefined>(undefined);

  // Drag state
  const liveColWidths = signal<ReadonlyMap<string, number>>(new Map());
  const draggingRowId = signal<string | undefined>(undefined);
  const dropRowTargetId = signal<string | undefined>(undefined);
  const draggingColId = signal<string | undefined>(undefined);
  const dropColTargetId = signal<string | undefined>(undefined);
  const draggingCard = signal<{ readonly rowId: string; readonly fromLane: string } | undefined>(undefined);
  const dropLaneKey = signal<string | undefined>(undefined);
  const timelineTrackWidth = signal(600);
  const timelineDraft = signal<{ readonly rowId: string; readonly leftPct: number; readonly widthPct: number } | undefined>(undefined);

  const isRowSelected = createSelector(() => selectedRowId());
  const isCellFocused = createSelector(() => {
    const f = focusedCell();
    return f === undefined ? undefined : `${f.rowId}:${f.colId}`;
  });
  const isCellEditRequested = createSelector(() => editRequestKey());
  const isRowDropTarget = createSelector(() => {
    const dst = dropRowTargetId();
    const src = draggingRowId();
    return dst !== undefined && dst !== src ? dst : undefined;
  });

  // The grid and its header: a press there moves the cell focus itself; a press anywhere else lets it go.
  let gridRegion: ViewRef | undefined;
  let estimatedRowHeight = 32;
  const colLayouts = new Map<string, BoxBounds>();
  const laneLayouts = new Map<string, BoxBounds>();

  const agents = computed(() => ready(allAgents, []));
  const agentsById = computed(() => new Map(agents().map((a) => [a.id, a])));
  const notesById = computed(() => new Map(props.notes.map((n) => [n.id, n])));
  const issuesById = computed(() => new Map(props.issues.map((i) => [i.id, i])));

  createEffect(
    () => [props.snapshot?.activeSheetId, props.snapshot?.activeViewId, props.snapshot?.activeViewKind] as const,
    () => {
      localViewKind.set(undefined);
    },
    { defer: true },
  );

  const sheetId = computed(() => props.activeSheetId ?? props.snapshot?.activeSheetId ?? "");
  const activeView = computed(
    (): BaseViewConfig =>
      props.snapshot?.activeView ?? {
        id: props.snapshot?.activeViewId ?? props.activeViewId ?? "default",
        name: t("web.note.base.table"),
        kind: props.snapshot?.activeViewKind ?? "table",
      },
  );
  const viewKind = computed((): BaseViewKind => localViewKind() ?? props.snapshot?.activeViewKind ?? activeView().kind);
  const rowHeight = computed(() => BASE_ROW_HEIGHT[activeView().rowDensity ?? "default"]);
  const showEmptyFields = computed(() => activeView().showEmptyFields === true);
  const tableScrolledToEnd = signal(false);
  const tableScrollY = signal(0);
  const timelineTitleWidth = signal(TIMELINE_TITLE_DEFAULT);
  const timelineTitleStartWidth = signal(TIMELINE_TITLE_DEFAULT);
  const timelineTitleResizePan = PanResponder.create({
    onStartShouldSetPanResponder: () => true,
    onMoveShouldSetPanResponder: (_, g) => Math.abs(g.dx) > 2,
    onPanResponderGrant: () => {
      timelineTitleStartWidth.set(untracked(timelineTitleWidth));
    },
    onPanResponderMove: (_, g) => {
      const nextW = Math.max(TIMELINE_TITLE_MIN, Math.min(TIMELINE_TITLE_MAX, Math.round(untracked(timelineTitleStartWidth) + g.dx)));
      timelineTitleWidth.set(nextW);
    },
  });
  const rawColumns = computed(() => props.snapshot?.columns ?? []);
  // The server already left out the hidden columns and put the rest in the view's order.
  const columns = rawColumns;
  const titleColumnId = computed(() => props.snapshot?.primaryColumnId);

  const rows = computed(() => {
    const optMap = optimisticCells();
    const list = props.snapshot?.rows ?? [];
    if (optMap.size === 0) return list;
    return list.map((row) => {
      const patch = optMap.get(row.id);
      if (!patch) return row;
      const cells: Record<string, BaseCellValue> = { ...row.cells };
      for (const [colId, cell] of Object.entries(patch)) {
        if (cell === undefined) delete cells[colId];
        else cells[colId] = cell;
      }
      return { ...row, cells };
    });
  });

  const summaries = computed(() => props.snapshot?.summaries ?? []);
  const sheets = computed(() => props.snapshot?.sheets ?? []);
  const activeSheet = computed(() => sheets().find((sh) => sh.id === sheetId()) ?? sheets()[0]);
  const namedViews = computed(() => props.snapshot?.views ?? []);

  const columnsById = computed(() => new Map(columns().map((c) => [c.id, c])));
  const summaryByCol = computed(() => new Map(summaries().map((s) => [s.columnId, s])));

  const settledSearch = createSettled(filterText);
  createEffect(settledSearch, (q) => props.onSearch?.(q));
  // The server already narrowed the rows to the search (BaseViewRequest.query).
  const filteredRows = rows;

  const rowsById = computed(() => new Map(filteredRows().map((r) => [r.id, r])));
  const drawerRow = computed(() => {
    const id = selectedRowId();
    if (!id) return undefined;
    return rows().find((r) => r.id === id);
  });

  const isGlobalBusy = () => props.busy === true;

  const clearCellError = (key: string) => {
    const cur = untracked(cellErrors);
    if (!cur.has(key)) return;
    const next = new Map(cur);
    next.delete(key);
    cellErrors.set(next);
  };

  const setCellError = (key: string, msg: string) => {
    const next = new Map(untracked(cellErrors));
    next.set(key, msg);
    cellErrors.set(next);
  };

  /** Writes `nextValue` into the cell, or clears it when undefined. */
  const commitCell = (row: BaseRow, colId: string, nextValue: BaseCellValue | undefined) => {
    const errKey = `${row.id}:${colId}`;
    clearCellError(errKey);

    const prevMap = untracked(optimisticCells);
    const nextMap = new Map(prevMap);
    nextMap.set(row.id, { ...prevMap.get(row.id), [colId]: nextValue });
    optimisticCells.set(nextMap);

    void Promise.resolve(
      props.onUpsertRow({
        id: props.note.id,
        ...(sheetId() ? { sheetId: sheetId() } : {}),
        rowId: row.id,
        cells: nextValue === undefined ? {} : { [colId]: nextValue },
        ...(nextValue === undefined ? { clearCells: [colId] } : {}),
        origin: "user",
      }),
    )
      .then(() => {
        const cur = untracked(optimisticCells);
        if (cur.has(row.id)) {
          const cleared = new Map(cur);
          cleared.delete(row.id);
          optimisticCells.set(cleared);
        }
      })
      .catch((err) => {
        const cur = untracked(optimisticCells);
        if (cur.has(row.id)) {
          const reverted = new Map(cur);
          reverted.delete(row.id);
          optimisticCells.set(reverted);
        }
        const msg = reasonOf(err);
        setCellError(errKey, msg);
        toast(msg, "bad");
      });
  };

  const addRow = (preset?: Readonly<Record<string, BaseCellValue>>) => {
    focusedCell.set(undefined);
    rowIdsBeforeAdd.set(new Set(untracked(filteredRows).map((r) => r.id)));
    // Only what the page chose (a lane's cell); the server fills each column's defaultValue, as for any other writer.
    const cells: Record<string, BaseCellValue> = { ...preset };
    void Promise.resolve(
      props.onUpsertRow({
        id: props.note.id,
        ...(sheetId() ? { sheetId: sheetId() } : {}),
        cells,
        origin: "user",
      }),
    ).catch((err) => {
      rowIdsBeforeAdd.set(undefined);
      toast(reasonOf(err), "bad");
    });
  };

  createEffect(
    () => {
      const before = rowIdsBeforeAdd();
      return before === undefined ? undefined : filteredRows().find((r) => !before.has(r.id));
    },
    (added) => {
      if (added === undefined) return;
      rowIdsBeforeAdd.set(undefined);
      const colId = titleColumnId();
      if (colId === undefined) return;
      focusedCell.set({ rowId: added.id, colId });
      editRequestKey.set(`${added.id}:${colId}`);
    },
  );

  const runAgentColumn = (columnId: string, rowIds?: readonly string[]) => {
    runningColumnId.set(columnId);
    void Promise.resolve(
      props.onRunAgentColumn({
        id: props.note.id,
        ...(sheetId() ? { sheetId: sheetId() } : {}),
        columnId,
        ...(rowIds ? { rowIds: [...rowIds] } : {}),
        origin: "user",
      }),
    )
      .then((res) => {
        if (res && typeof res === "object" && "executed" in res) {
          toast(t("web.note.base.agentRanToast", { n: res.executed }));
        }
      })
      .catch((err) => toast(reasonOf(err), "bad"))
      .finally(() => {
        if (untracked(runningColumnId) === columnId) runningColumnId.set(undefined);
      });
  };

  const navigateCell = (rowId: string, colId: string, dir: BaseCellNavDirection) => {
    const rowList = untracked(filteredRows);
    const colList = untracked(columns);
    const rIdx = rowList.findIndex((r) => r.id === rowId);
    const cIdx = colList.findIndex((c) => c.id === colId);
    if (rIdx < 0 || cIdx < 0) return;

    let nr = rIdx;
    let nc = cIdx;
    switch (dir) {
      case "up":
        nr = Math.max(0, rIdx - 1);
        break;
      case "down":
        nr = Math.min(rowList.length - 1, rIdx + 1);
        break;
      case "left":
        nc = Math.max(0, cIdx - 1);
        break;
      case "right":
        nc = Math.min(colList.length - 1, cIdx + 1);
        break;
      case "next":
        if (cIdx + 1 < colList.length) nc = cIdx + 1;
        else if (rIdx + 1 < rowList.length) {
          nr = rIdx + 1;
          nc = 0;
        }
        break;
      case "prev":
        if (cIdx > 0) nc = cIdx - 1;
        else if (rIdx > 0) {
          nr = rIdx - 1;
          nc = Math.max(0, colList.length - 1);
        }
        break;
    }
    const targetRow = rowList[nr];
    const targetCol = colList[nc];
    if (targetRow !== undefined && targetCol !== undefined) {
      focusedCell.set({ rowId: targetRow.id, colId: targetCol.id });
    }
  };

  createEffect(
    () => (cellEditing() ? undefined : focusedCell()),
    (cur) => {
      if (cur === undefined) return;
      const offs = [
        keymap.bind("up", () => navigateCell(cur.rowId, cur.colId, "up"), { when: "always" }),
        keymap.bind("down", () => navigateCell(cur.rowId, cur.colId, "down"), { when: "always" }),
        keymap.bind("left", () => navigateCell(cur.rowId, cur.colId, "left"), { when: "always" }),
        keymap.bind("right", () => navigateCell(cur.rowId, cur.colId, "right"), { when: "always" }),
        keymap.bind("tab", () => navigateCell(cur.rowId, cur.colId, "next"), { when: "always" }),
        keymap.bind("shift+tab", () => navigateCell(cur.rowId, cur.colId, "prev"), { when: "always" }),
      ];
      return () => {
        for (const off of offs) off();
      };
    },
  );

  /** The lanes as the server grouped them; a view with no group column draws one lane of every row. */
  const groupColumnId = computed(() => props.snapshot?.groupColumnId);
  const groupColumn = computed(() => {
    const id = groupColumnId();
    return id === undefined ? undefined : rawColumns().find((c) => c.id === id);
  });
  const boardGroups = computed((): readonly BaseGroupSnapshot[] => {
    if (groupColumnId() !== undefined) return props.snapshot?.groups ?? [];
    const ids = filteredRows().map((r) => r.id);
    return [{ key: "_all", label: props.note.title, rowIds: ids, count: ids.length }];
  });
  const laneLabel = (g: BaseGroupSnapshot) => (g.uncategorized === true ? t("web.note.base.uncategorized") : g.label);

  const timelineData = computed(() => timelineViewOf(props.snapshot?.timeline?.[timelineScale()], rowsById(), titleColumnId()));
  // A bar takes its row's stage: the grouped select column, else the first select column, in the option's own tone.
  const timelineStageColumn = computed(() => {
    const grouped = groupColumn();
    return grouped?.kind === "select" ? grouped : columns().find((c) => c.kind === "select");
  });
  const timelineBarTone = (row: BaseRow): DotTone => {
    const col = timelineStageColumn();
    const cell = col === undefined ? undefined : row.cells[col.id];
    if (col === undefined || cell?._tag !== "text") return "idle";
    const look = optionToneLook(findSelectOption(col, cell.value)?.color);
    return look.dot === "muted" || look.dot === "faint" ? "idle" : look.dot;
  };
  const timelineTodayPct = computed((): number | undefined => {
    const tl = timelineData();
    const span = tl.maxMs - tl.minMs;
    if (span <= 0) return undefined;
    const pct = ((Date.now() - tl.minMs) / span) * 100;
    return pct >= 0 && pct <= 100 ? pct : undefined;
  });

  const previewCandidates = computed(() => {
    const tColId = titleColumnId();
    const gColId = groupColumnId();
    return columns().filter((c) => c.kind !== "media" && c.kind !== "agentAction" && c.id !== tColId && c.id !== gColId);
  });
  // Unless the view asks for empty fields, a card leaves out the ones the row has nothing in, so each card shows up to three that say something.
  const previewColumnsOf = (row: BaseRow): readonly BaseColumn[] =>
    previewCandidates()
      .filter((c) => showEmptyFields() || baseCardShowsCell(c, row.cells[c.id]))
      .slice(0, 3);

  const formatPreviewCell = (row: BaseRow, col: BaseColumn): string => {
    const cell = row.cells[col.id];
    if (cell === undefined) return "";
    switch (cell._tag) {
      case "noteRef":
        return notesById().get(cell.noteId)?.title ?? cell.noteId;
      case "issueRef": {
        const iss = issuesById().get(cell.issueId);
        return iss ? `#${iss.number} ${iss.title}` : cell.issueId;
      }
      case "agentRef":
        return agentsById().get(cell.agentId)?.name ?? cell.agentId;
      case "bool":
        return cell.value ? "✓" : "";
      case "strings":
        return cell.items.map((v) => findSelectOption(col, v)?.label ?? v).join(", ");
      case "text": {
        if (col.kind === "select") {
          return findSelectOption(col, cell.value)?.label ?? cell.value;
        }
        if (col.kind === "date") {
          return formatCompactDateCell(cell.value);
        }
        return cell.value;
      }
      default:
        return baseCellAsText(cell);
    }
  };

  const minColWidthForFit = (col: BaseColumn): number => {
    switch (col.kind) {
      case "checkbox":
        return 64;
      case "number":
      case "select":
        return 92;
      case "rating":
        return 108;
      case "progress":
        return 116;
      case "date":
      case "formula":
        return 112;
      case "agentRef":
      case "media":
      case "multiSelect":
        return 120;
      case "compare":
        return 140;
      case "url":
      case "noteRef":
      case "issueRef":
      case "agentAction":
        return 136;
      case "text":
        return 144;
    }
  };

  const resolvedColumnWidths = computed((): ReadonlyMap<string, number> => {
    const cols = columns();
    const live = liveColWidths();
    const rawWidths = cols.map((col) => live.get(col.id) ?? columnWidthPx(col));
    const chromeWidth = 40 + 64 + 26;
    const rawColsTotal = rawWidths.reduce((sum, w) => sum + w, 0);
    const rawTotal = chromeWidth + rawColsTotal;
    const avail = tableViewportWidth();
    const out = new Map<string, number>();

    if (live.size === 0 && avail !== undefined && avail > chromeWidth + 160 && rawTotal > avail && rawTotal <= avail * 1.35) {
      const targetCols = Math.max(0, avail - chromeWidth);
      const scale = rawColsTotal > 0 ? targetCols / rawColsTotal : 1;
      for (let i = 0; i < cols.length; i++) {
        const col = cols[i];
        const raw = rawWidths[i];
        if (col === undefined || raw === undefined) continue;
        out.set(col.id, Math.max(minColWidthForFit(col), Math.floor(raw * scale)));
      }
      return out;
    }

    if (live.size === 0 && avail !== undefined && avail > 200 && rawTotal > avail) {
      const leadingPx = 40 + 24;
      let acc = leadingPx;
      let fitCount = 0;
      for (let i = 0; i < rawWidths.length; i++) {
        const w = rawWidths[i] ?? 0;
        if (acc + w <= avail) {
          acc += w;
          fitCount = i + 1;
        } else {
          break;
        }
      }
      const sliver = avail - acc;
      if (fitCount > 0 && fitCount < cols.length && sliver > 0 && sliver < 84) {
        const perCol = Math.floor(sliver / fitCount);
        let rem = sliver - perCol * fitCount;
        for (let i = 0; i < cols.length; i++) {
          const col = cols[i];
          const raw = rawWidths[i];
          if (col === undefined || raw === undefined) continue;
          const extra = i < fitCount ? perCol + (rem-- > 0 ? 1 : 0) : 0;
          out.set(col.id, raw + extra);
        }
        return out;
      }
    }

    for (let i = 0; i < cols.length; i++) {
      const col = cols[i];
      const raw = rawWidths[i];
      if (col === undefined || raw === undefined) continue;
      out.set(col.id, raw);
    }
    return out;
  });

  const colWidthOf = (col: BaseColumn): number => resolvedColumnWidths().get(col.id) ?? columnWidthPx(col);
  const totalTableWidth = computed(() => 40 + 64 + 24 + (props.onMutateColumn ? 96 : 0) + columns().reduce((sum, col) => sum + colWidthOf(col), 0));
  const BOARD_LANE_WIDTH = 256;
  const BOARD_GAP = 12;
  const boardOverflows = computed(() => {
    const avail = boardViewportWidth();
    const need = boardGroups().length * (BOARD_LANE_WIDTH + BOARD_GAP) - BOARD_GAP + 2 * BOARD_GAP;
    return avail > 0 && need > avail + 2;
  });

  const GALLERY_GAP = 12;
  const galleryCardWidth = computed((): number | undefined => {
    const avail = galleryViewportWidth() - 2 * GALLERY_GAP;
    if (avail <= 0) return undefined;
    const gallery = activeView().gallery;
    const book = gallery?.aspectRatio === "2:3";
    const min = gallery?.cardSize === "sm" ? (book ? 176 : 224) : gallery?.cardSize === "lg" ? (book ? 240 : 320) : book ? 208 : 272;
    const cols = Math.max(1, Math.floor((avail + GALLERY_GAP) / (min + GALLERY_GAP)));
    return Math.floor((avail - GALLERY_GAP * (cols - 1)) / cols);
  });

  const tableOverflows = computed(() => {
    const avail = tableViewportWidth();
    return avail !== undefined && avail > 0 && totalTableWidth() > avail + 2;
  });

  const switchViewKind = (next: BaseViewKind) => {
    localViewKind.set(next);
    const matched = namedViews().find((v) => v.kind === next);
    props.onSelectView(sheetId(), matched?.id ?? next);
  };

  const updateDecoration = (nextDec: BaseDecoration) => {
    if (!props.onMutateView) return;
    const view = untracked(activeView);
    void Promise.resolve(
      props.onMutateView({
        id: props.note.id,
        sheetId: untracked(sheetId),
        op: "update",
        viewId: view.id,
        view: { ...view, decoration: nextDec },
      }),
    );
  };

  const reorderRow = (sourceId: string, targetId: string) => {
    if (!props.onMutateRow || sourceId === targetId) return;
    const ids = untracked(rows).map((r) => r.id);
    const fromIdx = ids.indexOf(sourceId);
    const toIdx = ids.indexOf(targetId);
    if (fromIdx < 0 || toIdx < 0) return;
    const nextOrder = [...ids];
    const [moved] = nextOrder.splice(fromIdx, 1);
    if (moved === undefined) return;
    nextOrder.splice(toIdx, 0, moved);
    void Promise.resolve(
      props.onMutateRow({
        id: props.note.id,
        sheetId: untracked(sheetId),
        op: "reorder",
        rowIds: nextOrder,
      }),
    ).catch((err) => toast(reasonOf(err), "bad"));
  };

  const reorderColumn = (sourceColId: string, targetColId: string) => {
    if (!props.onMutateView || sourceColId === targetColId) return;
    const ids = untracked(columns).map((c) => c.id);
    const fromIdx = ids.indexOf(sourceColId);
    const toIdx = ids.indexOf(targetColId);
    if (fromIdx < 0 || toIdx < 0) return;
    const nextOrder = [...ids];
    const [moved] = nextOrder.splice(fromIdx, 1);
    if (moved === undefined) return;
    nextOrder.splice(toIdx, 0, moved);
    const view = untracked(activeView);
    void Promise.resolve(
      props.onMutateView({
        id: props.note.id,
        sheetId: untracked(sheetId),
        op: "update",
        viewId: view.id,
        view: { ...view, columnOrder: nextOrder },
      }),
    ).catch((err) => toast(reasonOf(err), "bad"));
  };

  const patchActiveView = (patch: (view: BaseViewConfig) => BaseViewConfig) => {
    if (!props.onMutateView) return;
    const view = untracked(activeView);
    void Promise.resolve(
      props.onMutateView({
        id: props.note.id,
        sheetId: untracked(sheetId),
        op: "update",
        viewId: view.id,
        view: patch(view),
      }),
    ).catch((err) => toast(reasonOf(err), "bad"));
  };

  const quickActionsFor = (col: BaseColumn): ColumnQuickActions | undefined => {
    if (!props.onMutateView) return undefined;
    const groupable = col.kind === "select" || col.kind === "multiSelect" || col.kind === "text" || col.kind === "agentRef";
    return {
      onSort: (desc) => patchActiveView((v) => ({ ...v, sorts: [{ columnId: col.id, desc }] })),
      onGroup: groupable ? () => patchActiveView((v) => ({ ...v, groupBy: col.id })) : undefined,
      onHide: col.isPrimary === true ? undefined : () => patchActiveView((v) => ({ ...v, hiddenColumns: [...new Set([...(v.hiddenColumns ?? []), col.id])] })),
    };
  };

  const setColumnSummaryOp = (colId: string, op: BaseSummaryOp | undefined) => {
    if (!props.onMutateView) return;
    const view = untracked(activeView);
    const existing = view.summaries ?? [];
    const filtered = existing.filter((s) => s.columnId !== colId);
    const nextSummaries = op ? [...filtered, { columnId: colId, op }] : filtered;
    void Promise.resolve(
      props.onMutateView({
        id: props.note.id,
        sheetId: untracked(sheetId),
        op: "update",
        viewId: view.id,
        view: { ...view, summaries: nextSummaries },
      }),
    ).catch((err) => toast(reasonOf(err), "bad"));
  };

  /** A compare cell opens the compare reviewer at its row; any other media cell the review lightbox. */
  const openMedia = (rowId: string, colId: string) => {
    if (columns().find((c) => c.id === colId)?.kind === "compare") compareReviewRowId.set(rowId);
    else reviewLightboxRowId.set(rowId);
  };
  const compareWrites: CompareReviewWrites = {
    setCells: (rowId, cells) => {
      const row = untracked(filteredRows).find((r) => r.id === rowId);
      if (!row) return;
      for (const [colId, value] of Object.entries(cells)) commitCell(row, colId, value);
    },
    addRow: (cells, rowId) =>
      void Promise.resolve(
        props.onUpsertRow({
          id: props.note.id,
          ...(sheetId() ? { sheetId: sheetId() } : {}),
          ...(rowId ? { rowId } : {}),
          cells: { ...cells },
          origin: "user",
        }),
      ).catch((err) => toast(reasonOf(err), "bad")),
  };

  const reviewLightboxIndex = computed(() => {
    const id = reviewLightboxRowId();
    if (id === undefined) return undefined;
    const idx = filteredRows().findIndex((r) => r.id === id);
    return idx >= 0 ? idx : undefined;
  });

  useVdpNode({ testId: "note-base-view", role: "region" });

  return (
    <NoteMediaProvider noteId={() => props.note.id}>
      <View testID="note-base-view" class="min-h-0 min-w-0 flex-1 bg-page">
        <BaseDecorationBanner
          baseNoteId={props.note.id}
          title={props.note.title}
          decoration={props.snapshot?.decoration ?? activeView().decoration}
          canMutate={props.onMutateView !== undefined}
          onUpdateDecoration={updateDecoration}
        />

        <View class="shrink-0 gap-2 border-b border-line bg-side px-3 py-2">
          <View class="min-w-0 flex-row flex-wrap items-center gap-1.5">
            <If when={activeSheet()}>
              {(sheet) => (
                <>
                  <SheetPicker
                    sheets={sheets()}
                    active={sheet()}
                    onPick={(id) => {
                      localViewKind.set(undefined);
                      props.onSelectView(id, "");
                    }}
                  />
                  <View class="mx-1 h-4 w-px bg-line" />
                </>
              )}
            </If>

            <Segmented
              look="quiet"
              testid="base-view-switcher"
              label={t("web.note.page.viewMode")}
              value={viewKind()}
              onChange={switchViewKind}
              options={[
                { value: "table", label: t("web.note.base.table"), icon: "issues" },
                { value: "board", label: t("web.note.base.board"), icon: "catalog" },
                { value: "gallery", label: t("web.note.base.gallery"), icon: "image" },
                { value: "timeline", label: t("web.note.base.timeline"), icon: "clock" },
              ]}
            />

            <If when={props.onMutateView !== undefined}>
              <AddViewPopover
                noteId={props.note.id}
                sheetId={sheetId()}
                onMutateView={(req) => props.onMutateView?.(req)}
                onCreatedView={(vid) => props.onSelectView(sheetId(), vid)}
              />
            </If>
            <If when={(props.snapshot?.decoration ?? activeView().decoration)?.subtitle}>
              {(sub) => (
                <Text testID="base-decoration-subtitle" class="ml-2 min-w-0 flex-1 truncate text-right text-xs text-faint">
                  {sub()}
                </Text>
              )}
            </If>
          </View>

          <View class="flex-row flex-wrap items-center gap-0.5">
            <If when={props.onMutateView !== undefined}>
              <BaseFilterPopover
                noteId={props.note.id}
                sheetId={sheetId()}
                activeView={activeView()}
                columns={rawColumns()}
                canMutate={props.onMutateView !== undefined}
                onMutateView={(req) => props.onMutateView?.(req)}
              />
              <BaseSortPopover
                noteId={props.note.id}
                sheetId={sheetId()}
                activeView={activeView()}
                columns={rawColumns()}
                canMutate={props.onMutateView !== undefined}
                onMutateView={(req) => props.onMutateView?.(req)}
              />
              <BaseGroupPopover
                noteId={props.note.id}
                sheetId={sheetId()}
                activeView={activeView()}
                columns={rawColumns()}
                canMutate={props.onMutateView !== undefined}
                onMutateView={(req) => props.onMutateView?.(req)}
              />
              <BaseFieldsPopover
                noteId={props.note.id}
                sheetId={sheetId()}
                activeView={activeView()}
                columns={rawColumns()}
                canMutate={props.onMutateView !== undefined}
                onMutateView={(req) => props.onMutateView?.(req)}
                viewKind={viewKind()}
              />
            </If>
            <SearchField
              quiet
              testid="base-filter-input"
              value={filterText()}
              onInput={(v) => filterText.set(v)}
              placeholder={t("web.note.base.filterPlaceholder")}
              label={t("web.note.base.filterPlaceholder")}
              class="w-36"
            />
            <View class="flex-1" />
            <Text testID="base-rows-count" class="text-2xs text-muted tabular-nums">
              {t("web.note.base.rowsCount", { n: filteredRows().length })}
            </Text>
            {/* The table adds rows from its own last line; the other views have no such line. */}
            <If when={viewKind() !== "table"}>
              <Button size="control" tone="primary" icon="add" testID="base-add-row" disabled={isGlobalBusy()} onPress={() => addRow()}>
                {t("web.note.base.addRow")}
              </Button>
            </If>
          </View>
        </View>

        <If when={props.error}>
          {(err) => (
            <View class="px-3 pt-2">
              <Banner tone="bad" icon="warn" testID="base-view-error">
                {err()}
              </Banner>
            </View>
          )}
        </If>

        <View class="min-h-0 min-w-0 flex-1 flex-row">
          <SelectionLayer active={focusedCell() !== undefined} name="base-cells" inside={() => gridRegion} onClear={() => focusedCell.set(undefined)} />
          <View
            ref={(el) => {
              gridRegion = el;
            }}
            class="min-h-0 min-w-0 flex-1"
          >
            <If when={props.snapshot !== undefined} else={<Empty icon="log">{t("web.note.base.empty")}</Empty>}>
              <If when={viewKind() === "table"}>
                <Scroll
                  testID="base-table-view"
                  class="min-h-0 flex-1"
                  contentClass="pb-3"
                  onScroll={(e) => {
                    const y = Math.max(0, Math.round(e.offset.y));
                    if (y !== untracked(tableScrollY)) tableScrollY.set(y);
                  }}
                >
                  <If when={filteredRows().length > 0} else={<Empty icon="log">{t("web.note.base.empty")}</Empty>}>
                    <View
                      class="relative w-full"
                      onLayout={(e) => {
                        const w = Math.floor(e.bounds.size.width);
                        if (w > 0 && w !== untracked(tableViewportWidth)) tableViewportWidth.set(w);
                      }}
                    >
                      <Scroll
                        horizontal
                        testID="base-table-scroll"
                        class="w-full"
                        contentClass={`min-w-full flex-row ${tableOverflows() ? "pr-6" : ""}`}
                        onScroll={(e) => {
                          const atEnd = e.offset.x + e.size.width >= e.contentSize.width - 2;
                          if (atEnd !== untracked(tableScrolledToEnd)) tableScrolledToEnd.set(atEnd);
                        }}
                      >
                        <View class="bg-page" style={{ minWidth: totalTableWidth() }}>
                          {/* Sticky positioning follows the nearest scroll view, the horizontal one here, so the header follows the vertical offset itself. */}
                          <View
                            testID="base-table-header"
                            class="relative z-30 min-h-7 flex-row items-center border-b border-line bg-page px-3"
                            style={{ transform: [{ translateY: tableScrollY() }] }}
                          >
                            <View class="w-8 shrink-0 items-center justify-center">
                              <Text class="text-2xs text-faint">#</Text>
                            </View>
                            <Each of={columns()} key={(col) => col.id}>
                              {(col) => {
                                const isFrozen = () => col().frozen === true || col().isPrimary === true;
                                const startWidth = signal(0);
                                const resizePan = PanResponder.create({
                                  onStartShouldSetPanResponder: () => props.onMutateColumn !== undefined,
                                  onMoveShouldSetPanResponder: (_, g) => props.onMutateColumn !== undefined && Math.abs(g.dx) > 2,
                                  onPanResponderGrant: () => {
                                    startWidth.set(colWidthOf(col()));
                                  },
                                  onPanResponderMove: (_, g) => {
                                    const nextW = Math.max(72, Math.min(480, Math.round(untracked(startWidth) + g.dx)));
                                    const cur = new Map(untracked(liveColWidths));
                                    cur.set(col().id, nextW);
                                    liveColWidths.set(cur);
                                  },
                                  onPanResponderRelease: () => {
                                    const finalW = untracked(liveColWidths).get(col().id);
                                    if (finalW !== undefined && props.onMutateColumn) {
                                      void Promise.resolve(
                                        props.onMutateColumn({
                                          id: props.note.id,
                                          sheetId: untracked(sheetId),
                                          op: "update",
                                          columnId: col().id,
                                          column: { ...col(), width: finalW },
                                        }),
                                      );
                                    }
                                  },
                                });

                                const colReorderPan = PanResponder.create({
                                  onStartShouldSetPanResponder: () => false,
                                  onMoveShouldSetPanResponder: (_, g) =>
                                    props.onMutateView !== undefined && Math.abs(g.dx) > 10 && Math.abs(g.dx) > Math.abs(g.dy),
                                  onPanResponderGrant: () => {
                                    draggingColId.set(col().id);
                                    dropColTargetId.set(undefined);
                                  },
                                  onPanResponderMove: (_, g) => {
                                    const own = colLayouts.get(col().id);
                                    if (!own) return;
                                    const cx = own.x + own.width / 2 + g.dx;
                                    let bestId: string | undefined;
                                    for (const [cid, b] of colLayouts) {
                                      if (cx >= b.x && cx <= b.x + b.width) {
                                        bestId = cid;
                                        break;
                                      }
                                    }
                                    dropColTargetId.set(bestId);
                                  },
                                  onPanResponderRelease: () => {
                                    const src = untracked(draggingColId);
                                    const dst = untracked(dropColTargetId);
                                    draggingColId.set(undefined);
                                    dropColTargetId.set(undefined);
                                    if (src && dst && src !== dst) reorderColumn(src, dst);
                                  },
                                });

                                // The name starts on the cell inset like the values below it (numbers end on it), and the kind icon
                                // sits at the far end, so it never pushes the name off the column's edge.
                                const alignsEnd = () => col().kind === "number";
                                const headerTrigger = (
                                  <View
                                    role="button"
                                    testID={`base-col-header-${col().id}`}
                                    class={`h-6 min-w-0 flex-1 flex-row items-center gap-1.5 rounded-sm ${BASE_CELL_INSET} hover:bg-hover`}
                                  >
                                    <If when={alignsEnd()}>
                                      <Icon name={columnKindIcon(col().kind)} size={11} tone="faint" />
                                    </If>
                                    <Text class={`min-w-0 flex-1 truncate text-xs font-medium text-muted ${alignsEnd() ? "text-right" : ""}`}>
                                      {`${col().name}${col().constraints?.required === true ? " *" : ""}`}
                                    </Text>
                                    <If when={!alignsEnd()}>
                                      <Icon name={columnKindIcon(col().kind)} size={11} tone="faint" />
                                    </If>
                                  </View>
                                );

                                return (
                                  <View
                                    {...colReorderPan.panHandlers}
                                    onLayout={(e) => {
                                      colLayouts.set(col().id, {
                                        x: e.bounds.origin.x,
                                        y: e.bounds.origin.y,
                                        width: e.bounds.size.width,
                                        height: e.bounds.size.height,
                                      });
                                    }}
                                    class={`relative shrink-0 grow-0 flex-row items-center justify-between gap-1 overflow-hidden px-1.5 ${
                                      isFrozen() ? "sticky left-0 z-10 border-r border-line bg-page" : ""
                                    } ${dropColTargetId() === col().id && draggingColId() !== col().id ? "bg-selected" : ""}`}
                                    style={{ width: colWidthOf(col()) }}
                                  >
                                    <If when={props.onMutateColumn !== undefined} else={headerTrigger}>
                                      <ColumnSchemaPopover
                                        noteId={props.note.id}
                                        sheetId={sheetId()}
                                        column={col()}
                                        canMutate={props.onMutateColumn !== undefined}
                                        onMutateColumn={(req) => props.onMutateColumn?.(req)}
                                        trigger={headerTrigger}
                                        quick={quickActionsFor(col())}
                                      />
                                    </If>
                                    <If when={col().kind === "agentAction"}>
                                      <Button
                                        size="compact"
                                        tone="plain"
                                        icon="play"
                                        testID={`base-run-column-${col().id}`}
                                        disabled={isGlobalBusy() || runningColumnId() === col().id}
                                        onPress={() => runAgentColumn(col().id)}
                                      >
                                        {runningColumnId() === col().id ? t("web.note.base.runningAgentColumn") : t("web.note.base.runAgentColumn")}
                                      </Button>
                                    </If>
                                    <View
                                      testID={`base-col-resize-${col().id}`}
                                      {...resizePan.panHandlers}
                                      class="absolute top-0 right-0 bottom-0 w-1 hover:bg-focus"
                                    />
                                  </View>
                                );
                              }}
                            </Each>
                            <If when={props.onMutateColumn !== undefined}>
                              <AddColumnPopover
                                noteId={props.note.id}
                                sheetId={sheetId()}
                                disabled={isGlobalBusy()}
                                onMutateColumn={(req) => props.onMutateColumn?.(req)}
                              />
                            </If>
                          </View>

                          <List testID="base-table-rows" viewport="parent" each={filteredRows()} keyExtractor={(r) => r.id} estimatedItemSize={rowHeight()}>
                            {(row, idx) => {
                              const selected = () => isRowSelected(row().id);
                              const isDropTarget = () => isRowDropTarget(row().id);
                              // The row number is the handle: a press selects the row, a vertical drag past a few points moves it.
                              const rowDragPan = PanResponder.create({
                                onMoveShouldSetPanResponder: (_, g) => props.onMutateRow !== undefined && Math.abs(g.dy) > 3,
                                onPanResponderGrant: () => {
                                  draggingRowId.set(row().id);
                                  dropRowTargetId.set(undefined);
                                },
                                onPanResponderMove: (_, g) => {
                                  const list = untracked(filteredRows);
                                  if (list.length === 0) return;
                                  const step = Math.max(24, estimatedRowHeight);
                                  const targetIdx = Math.max(0, Math.min(list.length - 1, untracked(idx) + Math.round(g.dy / step)));
                                  dropRowTargetId.set(list[targetIdx]?.id);
                                },
                                onPanResponderRelease: () => {
                                  const src = untracked(draggingRowId);
                                  const dst = untracked(dropRowTargetId);
                                  draggingRowId.set(undefined);
                                  dropRowTargetId.set(undefined);
                                  if (src && dst && src !== dst) reorderRow(src, dst);
                                },
                              });

                              return (
                                <View
                                  testID={`base-table-row-${row().id}`}
                                  onLayout={(e) => {
                                    if (e.bounds.size.height > 0) estimatedRowHeight = e.bounds.size.height;
                                  }}
                                  style={{ minHeight: rowHeight() }}
                                  class={`group relative flex-row items-center border-t border-line px-3 ${
                                    selected() ? "bg-selected" : "bg-page hover:bg-hover"
                                  } ${isDropTarget() ? "border-t-2 border-t-focus" : ""}`}
                                >
                                  <View testID={`base-row-drag-${row().id}`} {...rowDragPan.panHandlers} class="w-8 shrink-0 flex-row items-center">
                                    <Pressable
                                      role="button"
                                      testID={`base-row-open-${row().id}`}
                                      onPress={() => selectedRowId.set(row().id)}
                                      class="relative h-6 min-w-0 flex-1 items-center justify-center rounded-xs hover:bg-selected"
                                    >
                                      <View
                                        class={`absolute inset-0 items-center justify-center ${props.onMutateRow !== undefined ? "group-hover:opacity-0 group-focus-within:opacity-0" : ""}`}
                                      >
                                        <Text class="text-2xs text-faint tabular-nums">{String(idx() + 1)}</Text>
                                      </View>
                                      <If when={props.onMutateRow !== undefined}>
                                        <RowGrip />
                                      </If>
                                    </Pressable>
                                  </View>

                                  <Each of={columns()} key={(col) => col.id}>
                                    {(col) => {
                                      const isFrozen = () => col().frozen === true || col().isPrimary === true;
                                      return (
                                        <View
                                          class={`shrink-0 grow-0 overflow-hidden px-1.5 ${
                                            isFrozen() ? "sticky left-0 z-10 border-r border-line bg-page" : ""
                                          }`}
                                          style={{ width: colWidthOf(col()) }}
                                        >
                                          <BaseCellControl
                                            rowId={row().id}
                                            col={col()}
                                            cell={row().cells[col().id]}
                                            baseNoteId={props.note.id}
                                            notesById={notesById()}
                                            issuesById={issuesById()}
                                            agentsById={agentsById()}
                                            notes={props.notes}
                                            issues={props.issues}
                                            agents={agents()}
                                            busy={isGlobalBusy() || (col().kind === "agentAction" && runningColumnId() === col().id)}
                                            dense
                                            focused={isCellFocused(`${row().id}:${col().id}`)}
                                            errorMessage={cellErrors().get(`${row().id}:${col().id}`)}
                                            onFocusCell={() => focusedCell.set({ rowId: row().id, colId: col().id })}
                                            onNavigateCell={(dir) => navigateCell(row().id, col().id, dir)}
                                            onEditingChange={(v) => cellEditing.set(v)}
                                            editRequested={isCellEditRequested(`${row().id}:${col().id}`)}
                                            onEditRequestHandled={() => editRequestKey.set(undefined)}
                                            onCommitCell={(colId, next) => commitCell(row(), colId, next)}
                                            onRunAgentRow={(colId, rId) => runAgentColumn(colId, [rId])}
                                            onOpenNote={props.onOpenNote}
                                            onOpenIssue={props.onOpenIssue}
                                            onOpenMedia={openMedia}
                                          />
                                        </View>
                                      );
                                    }}
                                  </Each>

                                  <View class="absolute top-0 right-1.5 bottom-0 z-20 justify-center">
                                    <View class="pointer-events-auto flex-row items-center gap-1 rounded-sm bg-elevated px-1 opacity-0 shadow-float group-hover:opacity-100 focus-within:opacity-100">
                                      <If when={row().noteId}>
                                        <Icon name="notes" size={12} tone="accent" />
                                      </If>
                                      <IconButton
                                        icon="open"
                                        size={12}
                                        label={t("web.issue.peek.expand")}
                                        testid={`base-row-peek-${row().id}`}
                                        onClick={() => selectedRowId.set(row().id)}
                                      />
                                    </View>
                                  </View>
                                </View>
                              );
                            }}
                          </List>

                          <Pressable
                            testID="base-add-row-inline"
                            accessibilityLabel={t("web.note.base.addRow")}
                            onPress={() => {
                              if (!untracked(isGlobalBusy)) addRow();
                            }}
                            class="h-8 flex-row items-center gap-1.5 border-t border-line px-3 hover:bg-hover"
                          >
                            <Icon name="add" size={12} tone="faint" />
                            <Text class="text-xs text-faint">{t("web.note.base.addRowInline")}</Text>
                          </Pressable>

                          <If when={summaries().length > 0 || props.onMutateView !== undefined}>
                            {/* Until a column has a summary the row stays blank; hovering a cell offers one. */}
                            <View
                              testID="base-table-summary"
                              class={`min-h-8 flex-row items-center border-t border-line px-3 ${summaries().length > 0 ? "bg-side" : ""}`}
                            >
                              <View class="w-8 shrink-0 items-center justify-center">
                                <If when={summaries().length > 0}>
                                  <Text class="text-2xs font-semibold text-muted">Σ</Text>
                                </If>
                              </View>
                              <Each of={columns()} key={(col) => col.id}>
                                {(col) => {
                                  const sum = () => summaryByCol().get(col().id);
                                  const summaryTrigger = (
                                    <View
                                      role="button"
                                      testID={`base-summary-cell-${col().id}`}
                                      class={`group relative h-6 w-full justify-center rounded-sm ${BASE_CELL_INSET} hover:bg-hover focus-visible:bg-hover`}
                                    >
                                      <If
                                        when={sum()}
                                        else={
                                          <Text class="absolute inset-x-1.5 truncate text-2xs text-faint opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 focus-visible:opacity-100">
                                            {t("web.note.base.addSummary")}
                                          </Text>
                                        }
                                      >
                                        {(res) => (
                                          <Text class={`truncate text-xs font-semibold text-ink tabular-nums ${col().kind === "number" ? "text-right" : ""}`}>
                                            {`${summaryOpLabel(res().op)}: ${res().value}`}
                                          </Text>
                                        )}
                                      </If>
                                    </View>
                                  );
                                  return (
                                    <View class="shrink-0 grow-0 overflow-hidden px-1.5" style={{ width: colWidthOf(col()) }}>
                                      <If when={props.onMutateView !== undefined} else={summaryTrigger}>
                                        <Popover
                                          open={summaryPickerColId() === col().id}
                                          onOpenChange={(e) => summaryPickerColId.set(e.open ? col().id : undefined)}
                                          placement="top"
                                          align="start"
                                          offset={4}
                                          popupClass="w-44 gap-0.5 rounded-lg border border-line bg-elevated p-1 shadow-float"
                                          trigger={summaryTrigger}
                                        >
                                          <View class="gap-0.5">
                                            <View
                                              role="button"
                                              onPress={() => {
                                                setColumnSummaryOp(col().id, undefined);
                                                summaryPickerColId.set(undefined);
                                              }}
                                              class="h-6 justify-center rounded-sm px-2 hover:bg-hover"
                                            >
                                              <Text class="text-xs text-faint">{t("web.base.form.unset")}</Text>
                                            </View>
                                            <Each of={BaseSummaryOpValues} key={(op) => op}>
                                              {(op) => (
                                                <View
                                                  role="button"
                                                  onPress={() => {
                                                    setColumnSummaryOp(col().id, op());
                                                    summaryPickerColId.set(undefined);
                                                  }}
                                                  class="h-6 flex-row items-center justify-between rounded-sm px-2 hover:bg-hover"
                                                >
                                                  <Text class="text-xs text-ink">{summaryOpLabel(op())}</Text>
                                                  <If when={sum()?.op === op()}>
                                                    <Icon name="check" size={11} tone="accent" />
                                                  </If>
                                                </View>
                                              )}
                                            </Each>
                                          </View>
                                        </Popover>
                                      </If>
                                    </View>
                                  );
                                }}
                              </Each>
                            </View>
                          </If>
                        </View>
                      </Scroll>
                      <If when={tableOverflows() && !tableScrolledToEnd()}>
                        <View
                          testID="base-table-overflow-fade"
                          class="pointer-events-none absolute top-0 right-0 bottom-0 z-40 w-10"
                          style={{ backgroundImage: `linear-gradient(to right, ${mix("page", 0)}, ${mix("page", 0.92)})` }}
                        />
                      </If>
                    </View>
                  </If>
                </Scroll>
              </If>

              <If when={viewKind() === "board"}>
                <Pressable
                  role="region"
                  testID="base-board-view"
                  class="relative min-h-0 flex-1"
                  onLayout={(e) => {
                    const w = Math.floor(e.bounds.size.width);
                    if (w !== untracked(boardViewportWidth)) boardViewportWidth.set(w);
                  }}
                >
                  <Scroll horizontal testID="base-board-view" class="min-h-0 flex-1" contentClass="flex-row items-start gap-3 p-3">
                    <Each of={boardGroups()} key={(g) => g.key}>
                      {(group) => {
                        const opt = () => {
                          const col = groupColumn();
                          return col ? findSelectOption(col, group().key) : undefined;
                        };
                        const toneLook = () => optionToneLook(opt()?.color);
                        return (
                          <View
                            testID={`base-board-lane-${group().key}`}
                            onLayout={(e) => {
                              laneLayouts.set(group().key, {
                                x: e.bounds.origin.x,
                                y: e.bounds.origin.y,
                                width: e.bounds.size.width,
                                height: e.bounds.size.height,
                              });
                            }}
                            class={`w-64 shrink-0 gap-2 rounded-lg p-1.5 ${dropLaneKey() === group().key ? "bg-selected" : "bg-side"}`}
                          >
                            <View class="h-6 flex-row items-center gap-1.5 px-1.5">
                              <If when={groupColumn() !== undefined}>
                                <Dot tone={toneLook().dot} size={7} ring={false} />
                              </If>
                              <Text class="min-w-0 shrink truncate text-xs font-semibold text-ink">{laneLabel(group())}</Text>
                              <Text class="text-2xs text-faint tabular-nums">{String(group().count)}</Text>
                            </View>

                            <View class="gap-2">
                              <Each of={group().rowIds} key={(id) => id}>
                                {(rowId) => {
                                  const row = () => rowsById().get(rowId());
                                  const cardPan = PanResponder.create({
                                    onStartShouldSetPanResponder: () => false,
                                    onMoveShouldSetPanResponder: (_, g) => Math.hypot(g.dx, g.dy) > 8,
                                    onPanResponderGrant: () => {
                                      draggingCard.set({ rowId: rowId(), fromLane: group().key });
                                      dropLaneKey.set(group().key);
                                    },
                                    onPanResponderMove: (_, g) => {
                                      const ownLane = laneLayouts.get(group().key);
                                      if (!ownLane) return;
                                      const px = ownLane.x + ownLane.width / 2 + g.dx;
                                      let hitLane = group().key;
                                      for (const [lKey, b] of laneLayouts) {
                                        if (px >= b.x && px <= b.x + b.width) {
                                          hitLane = lKey;
                                          break;
                                        }
                                      }
                                      dropLaneKey.set(hitLane);
                                    },
                                    onPanResponderRelease: () => {
                                      const drag = untracked(draggingCard);
                                      const targetLane = untracked(dropLaneKey);
                                      draggingCard.set(undefined);
                                      dropLaneKey.set(undefined);
                                      const targetRow = rowsById().get(rowId());
                                      const gid = groupColumnId();
                                      const lane = targetLane === undefined ? undefined : boardGroups().find((g) => g.key === targetLane);
                                      if (drag && lane && targetLane !== drag.fromLane && targetRow && gid !== undefined) {
                                        if (lane.uncategorized === true) commitCell(targetRow, gid, undefined);
                                        else if (lane.cell) commitCell(targetRow, gid, lane.cell);
                                      }
                                    },
                                  });

                                  return (
                                    <If when={row()}>
                                      {(r) => (
                                        <View
                                          role="button"
                                          testID={`base-board-card-${r().id}`}
                                          {...cardPan.panHandlers}
                                          onPress={() => selectedRowId.set(r().id)}
                                          class={`gap-1.5 rounded-md border p-2.5 ${
                                            isRowSelected(r().id) ? "border-accent bg-selected" : "border-line bg-page hover:border-faint"
                                          }`}
                                        >
                                          <View class="flex-row items-center justify-between gap-2">
                                            <Text class="min-w-0 flex-1 truncate text-sm font-medium text-ink">{rowTitleOf(r(), titleColumnId())}</Text>
                                            <If when={r().noteId}>
                                              <Icon name="notes" size={12} tone="accent" />
                                            </If>
                                          </View>
                                          <If when={previewColumnsOf(r()).length > 0}>
                                            <View class="gap-1">
                                              <Each of={previewColumnsOf(r())} key={(c) => c.id}>
                                                {(col) => (
                                                  <View class="flex-row items-center gap-2">
                                                    <Text class="w-16 shrink-0 truncate text-2xs text-faint">{col().name}</Text>
                                                    <Text class="min-w-0 flex-1 truncate text-xs text-ink">{formatPreviewCell(r(), col()) || "—"}</Text>
                                                  </View>
                                                )}
                                              </Each>
                                            </View>
                                          </If>
                                        </View>
                                      )}
                                    </If>
                                  );
                                }}
                              </Each>
                            </View>
                            <View
                              role="button"
                              testID={`base-board-add-${group().key}`}
                              accessibilityLabel={t("web.note.base.addRow")}
                              onPress={() => {
                                if (untracked(isGlobalBusy)) return;
                                const gid = groupColumnId();
                                const cell = group().cell;
                                addRow(gid !== undefined && cell ? { [gid]: cell } : undefined);
                              }}
                              class="h-7 flex-row items-center gap-1.5 rounded-md px-1.5 hover:bg-hover"
                            >
                              <Icon name="add" size={12} tone="faint" />
                              <Text class="text-xs text-faint">{t("web.note.base.addRowInline")}</Text>
                            </View>
                          </View>
                        );
                      }}
                    </Each>
                  </Scroll>
                  <If when={boardOverflows()}>
                    <View
                      testID="base-board-overflow-hint"
                      class="pointer-events-none absolute top-0 right-0 bottom-0 w-10 items-center justify-center"
                      style={{ backgroundColor: mix("page", 0.7) }}
                    >
                      <Icon name="next" size={14} tone="faint" />
                    </View>
                  </If>
                </Pressable>
              </If>

              <If when={viewKind() === "gallery"}>
                <Scroll testID="base-gallery-view" class="min-h-0 flex-1" contentClass="p-3">
                  <If when={filteredRows().length > 0} else={<Empty icon="image">{t("web.note.base.empty")}</Empty>}>
                    <View
                      class="w-full flex-row flex-wrap items-start gap-3"
                      onLayout={(e) => {
                        const w = Math.floor(e.bounds.size.width) + 2 * GALLERY_GAP;
                        if (w !== untracked(galleryViewportWidth)) galleryViewportWidth.set(w);
                      }}
                    >
                      <Each of={filteredRows()} key={(r) => r.id}>
                        {(row) => (
                          <BaseGalleryCard
                            baseNoteId={props.note.id}
                            row={row()}
                            columns={columns()}
                            titleColumnId={titleColumnId()}
                            gallery={activeView().gallery}
                            showEmptyFields={showEmptyFields()}
                            width={galleryCardWidth()}
                            notes={props.notes}
                            issues={props.issues}
                            agents={agents()}
                            notesById={notesById()}
                            issuesById={issuesById()}
                            agentsById={agentsById()}
                            busy={isGlobalBusy()}
                            onPeekRow={() => selectedRowId.set(row().id)}
                            onCommitCell={(colId, next) => commitCell(row(), colId, next)}
                            onRunAgentRow={(colId, rId) => runAgentColumn(colId, [rId])}
                            onOpenNote={props.onOpenNote}
                            onOpenIssue={props.onOpenIssue}
                            onOpenMedia={openMedia}
                          />
                        )}
                      </Each>
                    </View>
                  </If>
                </Scroll>
              </If>

              <If when={viewKind() === "timeline"}>
                <Scroll testID="base-timeline-view" class="min-h-0 flex-1" contentClass="gap-3 p-3">
                  <View class="flex-row items-center justify-between gap-2">
                    <Text class="text-xs font-medium text-muted">
                      {timelineData().dateColumnId
                        ? (columnsById().get(timelineData().dateColumnId ?? "")?.name ?? t("web.note.base.timeline"))
                        : t("web.note.base.timeline")}
                    </Text>
                    <Segmented
                      testid="base-timeline-scale"
                      label={t("web.issue.timeline.scale.label")}
                      value={timelineScale()}
                      onChange={(s) => timelineScale.set(s)}
                      options={[
                        { value: "week", label: t("web.issue.timeline.scale.week") },
                        { value: "month", label: t("web.issue.timeline.scale.month") },
                      ]}
                    />
                  </View>

                  <If when={timelineData().bars.length > 0} else={<Empty icon="clock">{t("web.note.base.empty")}</Empty>}>
                    <View class="relative overflow-hidden rounded-lg border border-line bg-page">
                      <View class="flex-row items-center border-b border-line bg-side px-3 py-2">
                        <View class="relative shrink-0 flex-row items-center pr-3" style={{ width: timelineTitleWidth() }}>
                          <Text class="min-w-0 flex-1 truncate text-xs font-semibold text-muted">{t("web.note.page.title")}</Text>
                          <View
                            testID="base-timeline-title-resize"
                            {...timelineTitleResizePan.panHandlers}
                            class="absolute top-0 right-0 bottom-0 w-1.5 hover:bg-accent"
                          />
                        </View>
                        <View
                          class="relative h-5 min-w-0 flex-1 flex-row items-center"
                          onLayout={(e) => {
                            const w = Math.floor(e.bounds.size.width);
                            if (w > 40) timelineTrackWidth.set(w);
                          }}
                        >
                          <Each of={timelineData().ticks} key={(tk) => tk.key}>
                            {(tk) => (
                              <Text class="absolute text-2xs text-faint tabular-nums" style={{ left: `${tk().leftPct}%` }}>
                                {tk().label}
                              </Text>
                            )}
                          </Each>
                        </View>
                      </View>

                      <Each of={timelineData().bars} key={(b) => b.row.id}>
                        {(bar) => {
                          const selected = () => isRowSelected(bar().row.id);
                          const activeDraft = () => {
                            const d = timelineDraft();
                            return d && d.rowId === bar().row.id ? d : undefined;
                          };
                          const barLeft = () => activeDraft()?.leftPct ?? bar().leftPct;
                          const barWidth = () => activeDraft()?.widthPct ?? bar().widthPct;
                          const barTone = () => timelineBarTone(bar().row);
                          // The title goes in the bar when it fits whole; otherwise beside it, never cut on the bar.
                          const titleFitsInBar = () => estimateLabelWidth(bar().title) + 16 <= (barWidth() / 100) * timelineTrackWidth();
                          const labelOnLeft = () => barLeft() + barWidth() > 70;
                          const barTip = () => `${bar().title} · ${bar().dateLabel}`;

                          const makeTimelinePan = (mode: "move" | "start" | "end") =>
                            PanResponder.create({
                              onStartShouldSetPanResponder: () => mode !== "move" && timelineData().dateColumnId !== undefined,
                              onMoveShouldSetPanResponder: (_, g) => timelineData().dateColumnId !== undefined && Math.abs(g.dx) > 4,
                              onPanResponderMove: (_, g) => {
                                const w = Math.max(100, untracked(timelineTrackWidth));
                                const deltaPct = (g.dx / w) * 100;
                                const b = bar();
                                if (mode === "move") {
                                  const leftPct = Math.max(0, Math.min(100 - b.widthPct, b.leftPct + deltaPct));
                                  timelineDraft.set({ rowId: b.row.id, leftPct, widthPct: b.widthPct });
                                } else if (mode === "start") {
                                  const maxLeft = b.leftPct + b.widthPct - 4;
                                  const leftPct = Math.max(0, Math.min(maxLeft, b.leftPct + deltaPct));
                                  timelineDraft.set({ rowId: b.row.id, leftPct, widthPct: b.leftPct + b.widthPct - leftPct });
                                } else {
                                  const widthPct = Math.max(4, Math.min(100 - b.leftPct, b.widthPct + deltaPct));
                                  timelineDraft.set({ rowId: b.row.id, leftPct: b.leftPct, widthPct });
                                }
                              },
                              onPanResponderRelease: (_, g) => {
                                timelineDraft.set(undefined);
                                const dateColId = timelineData().dateColumnId;
                                if (!dateColId) return;
                                const tl = timelineData();
                                const w = Math.max(100, untracked(timelineTrackWidth));
                                const spanMs = Math.max(DAY_MS, tl.maxMs - tl.minMs);
                                const deltaDays = Math.round((g.dx / w) * (spanMs / DAY_MS));
                                if (deltaDays === 0) return;

                                const b = bar();
                                let nextStart = b.startMs;
                                let nextEnd = b.endMs - DAY_MS;
                                if (mode === "move") {
                                  nextStart += deltaDays * DAY_MS;
                                  nextEnd += deltaDays * DAY_MS;
                                } else if (mode === "start") {
                                  nextStart = Math.min(nextEnd, nextStart + deltaDays * DAY_MS);
                                } else {
                                  nextEnd = Math.max(nextStart, nextEnd + deltaDays * DAY_MS);
                                }
                                const sStr = formatUtcIsoDay(nextStart);
                                const eStr = formatUtcIsoDay(nextEnd);
                                const col = columnsById().get(dateColId);
                                if (col?.constraints?.isRange === true || b.row.cells[dateColId]?._tag === "dateRange") {
                                  commitCell(b.row, dateColId, { _tag: "dateRange", start: sStr, end: eStr });
                                } else {
                                  const serialized = sStr === eStr ? sStr : `${sStr} ${BASE_DATE_RANGE_SEPARATORS[0]} ${eStr}`;
                                  commitCell(b.row, dateColId, { _tag: "text", value: serialized });
                                }
                              },
                            });

                          const movePan = makeTimelinePan("move");
                          const startPan = makeTimelinePan("start");
                          const endPan = makeTimelinePan("end");

                          return (
                            <View
                              role="button"
                              testID={`base-timeline-row-${bar().row.id}`}
                              onPress={() => selectedRowId.set(bar().row.id)}
                              class={`flex-row items-center border-t border-line px-3 py-2 ${selected() ? "bg-selected" : "bg-page hover:bg-hover"}`}
                            >
                              <View class="shrink-0 flex-row items-center gap-1.5 pr-3" style={{ width: timelineTitleWidth() }}>
                                <Text class="min-w-0 flex-1 truncate text-xs font-medium text-ink">{bar().title}</Text>
                                <If when={bar().row.noteId}>
                                  <Icon name="notes" size={11} tone="accent" />
                                </If>
                              </View>
                              <View class="relative h-7 min-w-0 flex-1 justify-center">
                                <View
                                  {...movePan.panHandlers}
                                  testID={`base-timeline-bar-${bar().row.id}`}
                                  tooltip={<Bubble text={barTip()} />}
                                  class="absolute h-5 flex-row items-center overflow-hidden rounded-sm border px-2"
                                  style={{
                                    left: `${barLeft()}%`,
                                    width: `${barWidth()}%`,
                                    borderColor: selected() ? tone("accent") : barTone() === "idle" ? tone("line-strong") : mix(barTone(), 0.6),
                                    backgroundColor: mix(barTone(), barTone() === "idle" ? 0.18 : 0.22),
                                  }}
                                >
                                  <View
                                    testID={`base-timeline-resize-start-${bar().row.id}`}
                                    {...startPan.panHandlers}
                                    class="absolute top-0 bottom-0 left-0 w-1.5"
                                  />
                                  <If when={titleFitsInBar()}>
                                    <Text class="min-w-0 flex-1 truncate text-2xs font-medium text-ink">{bar().title}</Text>
                                  </If>
                                  <View
                                    testID={`base-timeline-resize-end-${bar().row.id}`}
                                    {...endPan.panHandlers}
                                    class="absolute top-0 right-0 bottom-0 w-1.5"
                                  />
                                </View>
                                <If when={!titleFitsInBar() && activeDraft() === undefined}>
                                  <Text
                                    testID={`base-timeline-label-${bar().row.id}`}
                                    class={`pointer-events-none absolute truncate text-2xs text-muted ${labelOnLeft() ? "pr-1.5 text-right" : "pl-1.5"}`}
                                    style={
                                      labelOnLeft()
                                        ? { right: `${100 - barLeft()}%`, maxWidth: `${barLeft()}%` }
                                        : { left: `${barLeft() + barWidth()}%`, maxWidth: `${100 - barLeft() - barWidth()}%` }
                                    }
                                  >
                                    {bar().title}
                                  </Text>
                                </If>
                              </View>
                            </View>
                          );
                        }}
                      </Each>
                      <If when={timelineTodayPct()}>
                        {(pct) => (
                          <View
                            class="pointer-events-none absolute top-0 bottom-0"
                            style={{ left: TIMELINE_TRACK_PADDING + timelineTitleWidth(), right: TIMELINE_TRACK_RIGHT }}
                          >
                            <View testID="base-timeline-today" class="absolute top-0 bottom-0 w-px bg-accent" style={{ left: `${pct()}%` }} />
                          </View>
                        )}
                      </If>
                    </View>
                  </If>
                </Scroll>
              </If>
            </If>
          </View>

          <BaseRowDrawer
            row={drawerRow()}
            baseNoteId={props.note.id}
            columns={columns()}
            titleColumnId={titleColumnId()}
            notes={props.notes}
            issues={props.issues}
            agents={agents()}
            notesById={notesById()}
            issuesById={issuesById()}
            agentsById={agentsById()}
            busy={isGlobalBusy()}
            canCreatePage={props.onCreatePageForRow !== undefined}
            cellErrors={cellErrors()}
            onClose={() => selectedRowId.set(undefined)}
            onCommitCell={commitCell}
            onRunAgentRow={(colId, rowId) => runAgentColumn(colId, [rowId])}
            onOpenNote={props.onOpenNote}
            onOpenIssue={props.onOpenIssue}
            onOpenMedia={openMedia}
            onCreatePageForRow={props.onCreatePageForRow}
            onSetRowInTree={props.onSetRowInTree}
            onDeleteRow={
              props.onMutateRow
                ? (rid) =>
                    props.onMutateRow?.({
                      id: props.note.id,
                      sheetId: untracked(sheetId),
                      op: "delete",
                      rowIds: [rid],
                    })
                : undefined
            }
          />
        </View>

        <CompareReviewer
          open={compareReviewRowId() !== undefined}
          rows={filteredRows()}
          columns={columns()}
          noteId={props.note.id}
          startRowId={compareReviewRowId()}
          writes={compareWrites}
          onClose={() => compareReviewRowId.set(undefined)}
        />
        <VisualReviewLightbox
          rows={filteredRows()}
          columns={columns()}
          rowIndex={reviewLightboxIndex()}
          noteId={props.note.id}
          issues={props.issues}
          onRowIndex={(nextIdx) => {
            if (nextIdx === undefined) {
              reviewLightboxRowId.set(undefined);
              return;
            }
            const target = filteredRows().at(nextIdx);
            if (target) reviewLightboxRowId.set(target.id);
          }}
          onOpenIssue={props.onOpenIssue}
        />
      </View>
    </NoteMediaProvider>
  );
}

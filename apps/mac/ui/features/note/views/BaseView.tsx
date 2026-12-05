import { computed, keymap, PanResponder, signal, Text, untracked, View, type JSX, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  BASE_DATE_RANGE_SEPARATORS,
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
import { SelectionLayer } from "../../../design/Layer";
import { Banner, Empty, Pressable, Scroll } from "../../../design/layout";
import { Menu, MenuItem } from "../../../design/Menu";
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
import { nativeTimelineComponent, type VvBaseGridProps, type VvTimelineProps } from "../../../infra/rich";
import { createEffect } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";
import { NoteMediaProvider } from "../doc/resolveMediaSrc";
import { VisualReviewLightbox } from "../doc/VisualReviewLightbox";
import type { BaseCellNavDirection } from "./BaseCell";
import { BaseDecorationBanner, BaseGalleryCard } from "./BaseGalleryCard";
import type { ResolvedBaseGridCell } from "./baseGridAdapter";
import {
  BASE_ROW_HEIGHT,
  baseCardShowsCell,
  baseCellAsText,
  findSelectOption,
  formatCompactDateCell,
  optionToneLook,
  rowTitleOf,
  timelineViewOf,
} from "./baseModel";
import { BaseRowDrawer } from "./BaseRowDrawer";
import type { ColumnQuickActions } from "./BaseSchemaPopover";
import { BaseTableGrid } from "./BaseTableGrid";
import { buildShiftedTimelineCell, toVvTimelineProps } from "./baseTimelineAdapter";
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
  /** Optional native `VvBaseGrid` component override for stories/tests (`null` exercises interactive TS grid). */
  readonly gridComponent?: ((gridProps: VvBaseGridProps) => JSX.Element) | null | undefined;
  /** Optional native `VvTimeline` component override for stories/tests (`null` exercises interactive TS timeline). */
  readonly timelineComponent?: ((timelineProps: VvTimelineProps) => JSX.Element) | null | undefined;
}

function NativeTimelineHost(props: {
  readonly component: (p: VvTimelineProps) => JSX.Element;
  readonly items: VvTimelineProps["items"];
  readonly ticks: VvTimelineProps["ticks"];
  readonly dayWidth: number;
  readonly labelWidth: number;
  readonly todayDay: number | null;
  readonly readOnly: boolean;
  readonly onSelectItem: NonNullable<VvTimelineProps["onSelectItem"]>;
  readonly onShiftItem: NonNullable<VvTimelineProps["onShiftItem"]>;
}) {
  const Comp = untracked(() => props.component);
  return (
    <Comp
      testID="base-timeline-native"
      items={props.items}
      ticks={props.ticks}
      dayWidth={props.dayWidth}
      labelWidth={props.labelWidth}
      todayDay={props.todayDay}
      readOnly={props.readOnly}
      onSelectItem={props.onSelectItem}
      onShiftItem={props.onShiftItem}
      class="min-h-80 w-full flex-1 overflow-hidden rounded-lg border border-line bg-page"
    />
  );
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

export function BaseView(props: BaseViewProps) {
  const allAgents = useAgents();
  const filterText = signal("");
  const selectedRowId = signal<string | undefined>(undefined);
  const reviewLightboxRowId = signal<string | undefined>(undefined);
  const compareReviewRowId = signal<string | undefined>(undefined);
  const localViewKind = signal<BaseViewKind | undefined>(undefined);
  const timelineScale = signal<"week" | "month">("week");
  const runningColumnId = signal<string | undefined>(undefined);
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

  // Drag state
  const draggingCard = signal<{ readonly rowId: string; readonly fromLane: string } | undefined>(undefined);
  const dropLaneKey = signal<string | undefined>(undefined);
  const timelineTrackWidth = signal(600);
  const timelineDraft = signal<{ readonly rowId: string; readonly leftPct: number; readonly widthPct: number } | undefined>(undefined);

  const isRowSelected = createSelector(() => selectedRowId());

  // The grid and its header: a press there moves the cell focus itself; a press anywhere else lets it go.
  let gridRegion: ViewRef | undefined;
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

  let optimisticSeq = 0;
  const optimisticCellSeq = new Map<string, number>();

  const clearOptimisticCell = (rowId: string, colId: string, seq: number) => {
    const key = `${rowId}:${colId}`;
    if (optimisticCellSeq.get(key) !== seq) return;
    optimisticCellSeq.delete(key);
    const cur = untracked(optimisticCells);
    const rowCells = cur.get(rowId);
    if (!rowCells || !(colId in rowCells)) return;
    const nextRow = { ...rowCells };
    delete nextRow[colId];
    const nextMap = new Map(cur);
    if (Object.keys(nextRow).length === 0) {
      nextMap.delete(rowId);
    } else {
      nextMap.set(rowId, nextRow);
    }
    optimisticCells.set(nextMap);
  };

  /** Writes `nextValue` into the cell, or clears it when undefined. */
  const commitCell = (row: BaseRow, colId: string, nextValue: BaseCellValue | undefined) => {
    const errKey = `${row.id}:${colId}`;
    clearCellError(errKey);

    const seq = ++optimisticSeq;
    optimisticCellSeq.set(errKey, seq);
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
        clearOptimisticCell(row.id, colId, seq);
      })
      .catch((err) => {
        clearOptimisticCell(row.id, colId, seq);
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
  const nativeTimeline = computed(() => (props.timelineComponent !== undefined ? (props.timelineComponent ?? undefined) : nativeTimelineComponent()));
  const nativeTimelinePayload = computed(() =>
    toVvTimelineProps(timelineData(), {
      scale: timelineScale(),
      barTone: timelineBarTone,
      isSelected: isRowSelected,
    }),
  );
  const handleNativeTimelineShift = (id: string, deltaDays: number) => {
    const tl = timelineData();
    const dateColId = tl.dateColumnId;
    if (dateColId === undefined) return;
    const bar = tl.bars.find((b) => b.row.id === id);
    if (bar === undefined) return;
    const nextCell = buildShiftedTimelineCell(bar, deltaDays, dateColId, columnsById().get(dateColId));
    if (nextCell !== undefined) commitCell(bar.row, dateColId, nextCell);
  };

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

  const resolveGridCell = (row: BaseRow, col: BaseColumn, raw: BaseCellValue | undefined): ResolvedBaseGridCell => {
    const text = formatPreviewCell(row, col);
    if (col.kind === "select" && raw?._tag === "text" && raw.value !== "") {
      const look = optionToneLook(findSelectOption(col, raw.value)?.color);
      const semanticTone = look.dot === "leaf" ? "ok" : look.dot === "wheat" ? "warn" : look.dot === "berry" ? "bad" : look.dot === "water" ? "info" : "muted";
      return { text, tone: semanticTone };
    }
    return { text };
  };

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

        <View class="shrink-0 flex-row flex-wrap items-center justify-between gap-2 border-b border-line bg-side px-3 py-1.5">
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
                <Text testID="base-decoration-subtitle" class="ml-2 min-w-0 truncate text-xs text-faint">
                  {sub()}
                </Text>
              )}
            </If>
          </View>

          <View class="ml-auto flex-row flex-wrap items-center gap-1">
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
              class="w-32"
            />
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
                <BaseTableGrid
                  gridComponent={props.gridComponent}
                  noteId={props.note.id}
                  sheetId={sheetId()}
                  columns={columns()}
                  rows={filteredRows()}
                  summaries={summaries()}
                  summaryByCol={summaryByCol()}
                  rowHeight={rowHeight()}
                  busy={isGlobalBusy()}
                  runningColumnId={runningColumnId()}
                  selectedRowId={selectedRowId()}
                  focusedCell={focusedCell()}
                  editRequestKey={editRequestKey()}
                  cellErrors={cellErrors()}
                  notes={props.notes}
                  issues={props.issues}
                  agents={agents()}
                  notesById={notesById()}
                  issuesById={issuesById()}
                  agentsById={agentsById()}
                  resolveGridCell={resolveGridCell}
                  quickActionsFor={quickActionsFor}
                  onSelectRow={(rid) => selectedRowId.set(rid)}
                  onFocusCell={(cell) => focusedCell.set(cell)}
                  onNavigateCell={navigateCell}
                  onCellEditingChange={(v) => cellEditing.set(v)}
                  onRequestEditCell={(key) => editRequestKey.set(key)}
                  onCommitCell={commitCell}
                  onAddRow={() => addRow()}
                  onReorderRow={reorderRow}
                  onRunAgentColumn={runAgentColumn}
                  onSetColumnSummaryOp={setColumnSummaryOp}
                  onMutateColumn={props.onMutateColumn}
                  onMutateRow={props.onMutateRow}
                  onMutateViewDefined={props.onMutateView !== undefined}
                  onOpenNote={props.onOpenNote}
                  onOpenIssue={props.onOpenIssue}
                  onOpenMedia={openMedia}
                />
              </If>

              <If when={viewKind() === "board"}>
                <Pressable
                  role="region"
                  testID="base-board-view"
                  class="relative min-h-0 min-w-0 w-full flex-1"
                  onLayout={(e) => {
                    const w = Math.floor(e.bounds.size.width);
                    if (w !== untracked(boardViewportWidth)) boardViewportWidth.set(w);
                  }}
                >
                  <Scroll horizontal testID="base-board-scroll" class="min-h-0 min-w-0 w-full flex-1" contentClass="min-h-full flex-row items-start gap-3 p-3">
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
                            class={`w-64 min-w-64 shrink-0 gap-2 rounded-lg p-1.5 ${dropLaneKey() === group().key ? "bg-selected" : "bg-side"}`}
                            style={{ width: BOARD_LANE_WIDTH, minWidth: BOARD_LANE_WIDTH }}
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
                    <If
                      when={nativeTimeline()}
                      else={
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
                      }
                    >
                      {(NativeTimeline) => (
                        <NativeTimelineHost
                          component={NativeTimeline()}
                          items={nativeTimelinePayload().items}
                          ticks={nativeTimelinePayload().ticks}
                          dayWidth={nativeTimelinePayload().dayWidth}
                          labelWidth={timelineTitleWidth()}
                          todayDay={nativeTimelinePayload().todayDay}
                          readOnly={timelineData().dateColumnId === undefined}
                          onSelectItem={(ev) => selectedRowId.set(ev.id)}
                          onShiftItem={(ev) => handleNativeTimelineShift(ev.id, ev.deltaDays)}
                        />
                      )}
                    </If>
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

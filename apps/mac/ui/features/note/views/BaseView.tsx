import { computed, keymap, signal, Text, untracked, View, type JSX, type ViewRef } from "nsh";

import { t } from "@vibevalley/i18n";
import {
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
import { SelectionLayer } from "../../../design/Layer";
import { Banner, Empty, Scroll } from "../../../design/layout";
import { Segmented } from "../../../design/Segmented";
import { toast } from "../../../design/toasts";
import { reasonOf } from "../../../infra/api";
import { createSettled } from "../../../infra/base/dom";
import { createSelector } from "../../../infra/base/selector";
import { ready, useAgents, useAgentsMap } from "../../../infra/query";
import { type VvBaseGridProps, type VvTimelineProps } from "../../../infra/rich";
import { createEffect } from "../../../infra/solid";
import { useVdpNode } from "../../../infra/vdpProbe";
import { NoteMediaProvider } from "../doc/resolveMediaSrc";
import { VisualReviewLightbox } from "../doc/VisualReviewLightbox";
import { BaseBoardView } from "./BaseBoardView";
import type { BaseCellNavDirection } from "./BaseCell";
import { BaseDecorationBanner, BaseGalleryCard } from "./BaseGalleryCard";
import type { ResolvedBaseGridCell } from "./baseGridAdapter";
import { BASE_ROW_HEIGHT, baseCardShowsCell, baseCellAsText, findSelectOption, formatCompactDateCell, optionToneLook } from "./baseModel";
import { BaseRowDrawer } from "./BaseRowDrawer";
import type { ColumnQuickActions } from "./BaseSchemaPopover";
import { BaseTableGrid } from "./BaseTableGrid";
import { BaseTimelineView, SheetPicker } from "./BaseTimelineView";
import { AddViewPopover, BaseFieldsPopover, BaseFilterPopover, BaseGroupPopover, BaseSortPopover } from "./BaseToolbarPopovers";
import { CompareReviewer, type CompareReviewWrites } from "./CompareReviewer";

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

const EMPTY_OPTIMISTIC_CELLS: ReadonlyMap<string, Readonly<Record<string, BaseCellValue | undefined>>> = new Map();
const EMPTY_CELL_ERRORS: ReadonlyMap<string, string> = new Map();

export function BaseView(props: BaseViewProps) {
  const allAgents = useAgents();
  const filterText = signal("");
  const selectedRowId = signal<string | undefined>(undefined);
  const reviewLightboxRowId = signal<string | undefined>(undefined);
  const compareReviewRowId = signal<string | undefined>(undefined);
  const localViewKind = signal<BaseViewKind | undefined>(undefined);
  const runningColumnId = signal<string | undefined>(undefined);
  const galleryViewportWidth = signal(0);

  // A cell set to undefined is being cleared.
  const optimisticCells = signal<ReadonlyMap<string, Readonly<Record<string, BaseCellValue | undefined>>>>(EMPTY_OPTIMISTIC_CELLS);
  const cellErrors = signal<ReadonlyMap<string, string>>(EMPTY_CELL_ERRORS);
  const focusedCell = signal<{ readonly rowId: string; readonly colId: string } | undefined>(undefined);
  // While a cell picker or editor is open, arrow keys belong to it; moving the grid focus underneath desyncs them.
  const cellEditing = signal(false);
  // Row ids present when "add row" was pressed; the first id outside this set is the new row, which gets its title opened for typing.
  const rowIdsBeforeAdd = signal<ReadonlySet<string> | undefined>(undefined);
  const editRequestKey = signal<string | undefined>(undefined);

  const isRowSelected = createSelector(() => selectedRowId());

  // The grid and its header: a press there moves the cell focus itself; a press anywhere else lets it go.
  let gridRegion: ViewRef | undefined;

  const agents = computed(() => ready(allAgents, []));
  const agentsById = useAgentsMap();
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
    const currentSummaryOp = activeView()?.summaries?.find((s) => s.columnId === col.id)?.op;
    return {
      onSort: (desc) => patchActiveView((v) => ({ ...v, sorts: [{ columnId: col.id, desc }] })),
      onGroup: groupable ? () => patchActiveView((v) => ({ ...v, groupBy: col.id })) : undefined,
      onHide: col.isPrimary === true ? undefined : () => patchActiveView((v) => ({ ...v, hiddenColumns: [...new Set([...(v.hiddenColumns ?? []), col.id])] })),
      summaryOp: currentSummaryOp,
      onSetSummaryOp: (op) => setColumnSummaryOp(col.id, op),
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
                <BaseBoardView
                  groups={boardGroups()}
                  groupColumnId={groupColumnId()}
                  groupColumn={groupColumn()}
                  rowsById={rowsById()}
                  titleColumnId={titleColumnId()}
                  isRowSelected={isRowSelected}
                  isGlobalBusy={isGlobalBusy}
                  previewColumnsOf={previewColumnsOf}
                  formatPreviewCell={formatPreviewCell}
                  onSelectRow={(id) => selectedRowId.set(id)}
                  onCommitCell={commitCell}
                  onAddRow={addRow}
                />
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
                <BaseTimelineView
                  timelineProjection={props.snapshot?.timeline}
                  rowsById={rowsById()}
                  columns={columns()}
                  columnsById={columnsById()}
                  titleColumnId={titleColumnId() ?? ""}
                  groupColumn={groupColumn()}
                  isRowSelected={isRowSelected}
                  onSelectRow={(id) => selectedRowId.set(id)}
                  onCommitCell={commitCell}
                  timelineComponent={props.timelineComponent}
                />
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

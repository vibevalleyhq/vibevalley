import { computed, List, PanResponder, signal, Text, untracked, View, type JSX } from "nsh";

import { t } from "@vibevalley/i18n";
import {
  BaseSummaryOpValues,
  type Agent,
  type BaseCellValue,
  type BaseColumn,
  type BaseColumnMutateRequest,
  type BaseRow,
  type BaseRowMutateRequest,
  type BaseSummaryOp,
  type BaseSummaryResult,
  type Issue,
  type IssueId,
  type Note,
  type NoteId,
} from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { Empty, Pressable, Scroll } from "../../../design/layout";
import { Popover } from "../../../design/Popover";
import { createSelector } from "../../../infra/base/selector";
import { richNative, type VvBaseGridProps } from "../../../infra/rich";
import { BASE_CELL_INSET, BaseCellControl, type BaseCellNavDirection } from "./BaseCell";
import {
  computeGridCellAnchor,
  computeGridHeaderAnchor,
  countLeadingFrozenColumns,
  toVvBaseGridColumns,
  toVvBaseGridRows,
  VV_BASE_GRID_HEADER_HEIGHT,
  type GridScrollOffset,
  type ResolvedBaseGridCell,
} from "./baseGridAdapter";
import { columnKindIcon, columnWidthPx, summaryOpLabel } from "./baseModel";
import { AddColumnPopover, ColumnSchemaPopover, type ColumnQuickActions } from "./BaseSchemaPopover";

interface BaseTableGridProps {
  readonly gridComponent?: ((gridProps: VvBaseGridProps) => JSX.Element) | null | undefined;
  readonly noteId: NoteId;
  readonly sheetId: string;
  readonly columns: readonly BaseColumn[];
  readonly rows: readonly BaseRow[];
  readonly summaries: readonly BaseSummaryResult[];
  readonly summaryByCol: ReadonlyMap<string, BaseSummaryResult>;
  readonly rowHeight: number;
  readonly busy: boolean;
  readonly runningColumnId: string | undefined;
  readonly selectedRowId: string | undefined;
  readonly focusedCell: { readonly rowId: string; readonly colId: string } | undefined;
  readonly editRequestKey: string | undefined;
  readonly cellErrors: ReadonlyMap<string, string>;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly agents: readonly Agent[];
  readonly notesById: ReadonlyMap<string, Note>;
  readonly issuesById: ReadonlyMap<string, Issue>;
  readonly agentsById: ReadonlyMap<string, Agent>;
  readonly resolveGridCell: (row: BaseRow, col: BaseColumn, raw: BaseCellValue | undefined) => ResolvedBaseGridCell;
  readonly quickActionsFor: (col: BaseColumn) => ColumnQuickActions | undefined;
  readonly onSelectRow: (rowId: string | undefined) => void;
  readonly onFocusCell: (cell: { readonly rowId: string; readonly colId: string } | undefined) => void;
  readonly onNavigateCell: (rowId: string, colId: string, dir: BaseCellNavDirection) => void;
  readonly onCellEditingChange: (editing: boolean) => void;
  readonly onRequestEditCell: (key: string | undefined) => void;
  readonly onCommitCell: (row: BaseRow, colId: string, next: BaseCellValue | undefined) => void;
  readonly onAddRow: () => void;
  readonly onReorderRow: (sourceId: string, targetId: string) => void;
  readonly onRunAgentColumn: (colId: string, rowIds?: readonly string[]) => void;
  readonly onSetColumnSummaryOp: (colId: string, op: BaseSummaryOp | undefined) => void;
  readonly onMutateColumn?: ((req: BaseColumnMutateRequest) => Promise<void> | void) | undefined;
  readonly onMutateRow?: ((req: BaseRowMutateRequest) => Promise<void> | void) | undefined;
  readonly onMutateViewDefined: boolean;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly onOpenMedia: (rowId: string, colId: string) => void;
}

/** Two columns of three dots shown in place of the row number while hovered. */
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

/** Native Rust `VvBaseGrid` table host with anchored cell/column popovers and inline add-row footer. */
function renderGridCellControl(
  props: BaseTableGridProps,
  row: () => BaseRow,
  col: () => BaseColumn,
  focused: () => boolean,
  editRequested: () => boolean,
  onNavigate?: (dir: BaseCellNavDirection) => void,
) {
  return (
    <BaseCellControl
      rowId={row().id}
      col={col()}
      cell={row().cells[col().id]}
      baseNoteId={props.noteId}
      notesById={props.notesById}
      issuesById={props.issuesById}
      agentsById={props.agentsById}
      notes={props.notes}
      issues={props.issues}
      agents={props.agents}
      busy={props.busy || (col().kind === "agentAction" && props.runningColumnId === col().id)}
      dense
      focused={focused()}
      errorMessage={props.cellErrors.get(`${row().id}:${col().id}`)}
      onFocusCell={() => props.onFocusCell({ rowId: row().id, colId: col().id })}
      onNavigateCell={onNavigate ?? ((dir) => props.onNavigateCell(row().id, col().id, dir))}
      onEditingChange={props.onCellEditingChange}
      editRequested={editRequested()}
      onEditRequestHandled={() => props.onRequestEditCell(undefined)}
      onCommitCell={(colId, next) => props.onCommitCell(row(), colId, next)}
      onRunAgentRow={(colId, rId) => props.onRunAgentColumn(colId, [rId])}
      onOpenNote={props.onOpenNote}
      onOpenIssue={props.onOpenIssue}
      onOpenMedia={props.onOpenMedia}
    />
  );
}

function renderNativeGrid(props: BaseTableGridProps, Grid: (gridProps: VvBaseGridProps) => JSX.Element) {
  const liveColWidths = signal<ReadonlyMap<string, number>>(new Map());
  const scrollOffset = signal<GridScrollOffset>({ x: 0, y: 0 });
  const pressedAnchor = signal<
    { readonly rowId: string; readonly colId: string; readonly x: number; readonly y: number; readonly width: number; readonly height: number } | undefined
  >(undefined);
  const pressedHeaderAnchor = signal<{ readonly colId: string; readonly x: number; readonly width: number } | undefined>(undefined);
  const activeHeaderColId = signal<string | undefined>(undefined);

  const summaryTextByCol = computed(() => {
    const out = new Map<string, string>();
    for (const [colId, res] of props.summaryByCol) {
      out.set(colId, `${summaryOpLabel(res.op)}: ${res.value}`);
    }
    return out;
  });
  const gridColumns = computed(() => toVvBaseGridColumns(props.columns, summaryTextByCol(), liveColWidths()));
  const selectedSet = computed(() => (props.selectedRowId !== undefined ? new Set([props.selectedRowId]) : undefined));
  const gridRows = computed(() => toVvBaseGridRows(props.rows, props.columns, selectedSet(), props.resolveGridCell));
  const frozenCount = computed(() => countLeadingFrozenColumns(props.columns));
  const agentActionCols = computed(() => props.columns.filter((c) => c.kind === "agentAction"));

  const activeCellOverlay = computed(() => {
    const focus = props.focusedCell;
    if (!focus) return undefined;
    const rowIdx = props.rows.findIndex((r) => r.id === focus.rowId);
    const colIdx = props.columns.findIndex((c) => c.id === focus.colId);
    const row = rowIdx >= 0 ? props.rows[rowIdx] : undefined;
    const col = colIdx >= 0 ? props.columns[colIdx] : undefined;
    if (!row || !col) return undefined;
    const pressed = pressedAnchor();
    const anchor =
      pressed && pressed.rowId === row.id && pressed.colId === col.id
        ? { x: pressed.x, y: pressed.y, width: pressed.width, height: pressed.height }
        : computeGridCellAnchor(props.columns, rowIdx, colIdx, props.rowHeight, liveColWidths(), scrollOffset());
    return anchor ? { row, col, anchor } : undefined;
  });

  const activeHeaderOverlay = computed(() => {
    const colId = activeHeaderColId();
    if (colId === undefined) return undefined;
    const col = props.columns.find((c) => c.id === colId);
    const pressedHdr = pressedHeaderAnchor();
    const anchor =
      col && pressedHdr && pressedHdr.colId === col.id
        ? { x: pressedHdr.x, width: pressedHdr.width }
        : col
          ? computeGridHeaderAnchor(props.columns, col.id, liveColWidths(), scrollOffset())
          : undefined;
    return col && anchor ? { col, anchor } : undefined;
  });

  return (
    <View testID="base-table-view" class="min-h-0 min-w-0 flex-1">
      <If when={props.rows.length > 0} else={<Empty icon="log">{t("web.note.base.empty")}</Empty>}>
        <View class="relative min-h-0 min-w-0 flex-1 px-3 pt-2">
          <Grid
            columns={gridColumns()}
            rows={gridRows()}
            rowHeight={props.rowHeight}
            frozenCount={frozenCount()}
            readOnly={props.busy}
            class="min-h-0 min-w-0 flex-1"
            onPressCell={(ev) => {
              pressedAnchor.set({
                rowId: ev.rowId,
                colId: ev.colId,
                x: ev.anchorX,
                y: ev.anchorY,
                width: ev.anchorW,
                height: ev.anchorH,
              });
              props.onFocusCell({ rowId: ev.rowId, colId: ev.colId });
              props.onRequestEditCell(`${ev.rowId}:${ev.colId}`);
            }}
            onToggleRowSelect={(ev) => {
              props.onSelectRow(props.selectedRowId === ev.rowId ? undefined : ev.rowId);
            }}
            onOpenRow={(ev) => {
              props.onSelectRow(ev.rowId);
            }}
            onPressHeader={(ev) => {
              if (props.onMutateColumn !== undefined || props.onMutateViewDefined) {
                pressedHeaderAnchor.set({ colId: ev.colId, x: ev.anchorX, width: ev.anchorW });
                activeHeaderColId.set(ev.colId);
              }
            }}
            onScroll={(ev) => {
              pressedAnchor.set(undefined);
              pressedHeaderAnchor.set(undefined);
              scrollOffset.set({ x: ev.scrollX, y: ev.scrollY });
            }}
            onResizeColumn={(ev) => {
              const width = Math.max(80, Math.min(640, Math.round(ev.width)));
              const next = new Map(untracked(liveColWidths));
              next.set(ev.colId, width);
              liveColWidths.set(next);
              const col = props.columns.find((c) => c.id === ev.colId);
              if (col && props.onMutateColumn) {
                void Promise.resolve(
                  props.onMutateColumn({
                    id: props.noteId,
                    sheetId: props.sheetId,
                    op: "update",
                    columnId: col.id,
                    column: { ...col, width },
                  }),
                );
              }
            }}
          />

          <If when={activeCellOverlay()}>
            {(ov) => (
              <View
                class="absolute z-20 justify-center rounded-sm bg-page px-1 shadow-float"
                style={{
                  left: ov().anchor.x + 12,
                  top: ov().anchor.y + 8,
                  width: ov().anchor.width,
                  height: ov().anchor.height,
                }}
              >
                {renderGridCellControl(
                  props,
                  () => ov().row,
                  () => ov().col,
                  () => true,
                  () => props.editRequestKey === `${ov().row.id}:${ov().col.id}`,
                  (dir) => {
                    pressedAnchor.set(undefined);
                    props.onNavigateCell(ov().row.id, ov().col.id, dir);
                  },
                )}
              </View>
            )}
          </If>

          <If when={activeHeaderOverlay()}>
            {(hdr) => (
              <View
                class="pointer-events-none absolute z-30"
                style={{
                  left: hdr().anchor.x + 12,
                  top: 8,
                  width: hdr().anchor.width,
                  height: VV_BASE_GRID_HEADER_HEIGHT,
                }}
              >
                <ColumnSchemaPopover
                  defaultOpen
                  onDismiss={() => {
                    pressedHeaderAnchor.set(undefined);
                    activeHeaderColId.set(undefined);
                  }}
                  noteId={props.noteId}
                  sheetId={props.sheetId}
                  column={hdr().col}
                  canMutate={props.onMutateColumn !== undefined}
                  onMutateColumn={(req) => props.onMutateColumn?.(req)}
                  trigger={<View class="size-full" />}
                  quick={props.quickActionsFor(hdr().col)}
                />
              </View>
            )}
          </If>
        </View>
      </If>

      <View class="shrink-0 flex-row flex-wrap items-center justify-between gap-2 border-t border-line bg-page px-3 py-1">
        <Pressable
          testID="base-add-row-inline"
          accessibilityLabel={t("web.note.base.addRow")}
          onPress={() => {
            if (!props.busy) props.onAddRow();
          }}
          class="h-7 flex-row items-center gap-1.5 rounded-sm px-1.5 hover:bg-hover"
        >
          <Icon name="add" size={12} tone="faint" />
          <Text class="text-xs text-faint">{t("web.note.base.addRowInline")}</Text>
        </Pressable>
        <View class="flex-row items-center gap-1.5">
          <Each of={agentActionCols()} key={(col) => col.id}>
            {(col) => (
              <Button
                size="compact"
                tone="plain"
                icon="play"
                testID={`base-run-column-${col().id}`}
                disabled={props.busy || props.runningColumnId === col().id}
                onPress={() => props.onRunAgentColumn(col().id)}
              >
                {props.runningColumnId === col().id ? t("web.note.base.runningAgentColumn") : t("web.note.base.runAgentColumn")}
              </Button>
            )}
          </Each>
          <If when={props.onMutateColumn !== undefined}>
            <AddColumnPopover noteId={props.noteId} sheetId={props.sheetId} disabled={props.busy} onMutateColumn={(req) => props.onMutateColumn?.(req)} />
          </If>
        </View>
      </View>
    </View>
  );
}

/** Headless/widget fallback table used when `vibevalley/rich` is unavailable (`nsh test`) or a column embeds Compare thumbnails. */
function renderTableFallback(props: BaseTableGridProps) {
  const liveColWidths = signal<ReadonlyMap<string, number>>(new Map());
  const draggingRowId = signal<string | undefined>(undefined);
  const dropRowTargetId = signal<string | undefined>(undefined);
  const summaryPickerColId = signal<string | undefined>(undefined);
  let estimatedRowHeight = 32;

  const isRowSelected = createSelector(() => props.selectedRowId);
  const isCellFocused = createSelector(() => {
    const f = props.focusedCell;
    return f === undefined ? undefined : `${f.rowId}:${f.colId}`;
  });
  const isCellEditRequested = createSelector(() => props.editRequestKey);
  const isRowDropTarget = createSelector(() => {
    const dst = dropRowTargetId();
    const src = draggingRowId();
    return dst !== undefined && dst !== src ? dst : undefined;
  });

  const colWidthOf = (col: BaseColumn): number => liveColWidths().get(col.id) ?? columnWidthPx(col);
  const totalWidth = computed(() => 40 + 64 + 24 + (props.onMutateColumn ? 96 : 0) + props.columns.reduce((sum, col) => sum + colWidthOf(col), 0));

  return (
    <Scroll testID="base-table-view" class="min-h-0 flex-1" contentClass="pb-3">
      <If when={props.rows.length > 0} else={<Empty icon="log">{t("web.note.base.empty")}</Empty>}>
        <Scroll horizontal testID="base-table-scroll" class="w-full" contentClass="min-w-full flex-row">
          <View class="bg-page" style={{ minWidth: totalWidth() }}>
            <View testID="base-table-header" class="relative z-30 min-h-7 flex-row items-center border-b border-line bg-page px-3">
              <View class="w-8 shrink-0 items-center justify-center">
                <Text class="text-2xs text-faint">#</Text>
              </View>
              <Each of={props.columns} key={(col) => col.id}>
                {(col) => {
                  const isFrozen = () => col().frozen === true || col().isPrimary === true;
                  const startWidth = signal(0);
                  const resizePan = PanResponder.create({
                    onStartShouldSetPanResponder: () => props.onMutateColumn !== undefined,
                    onMoveShouldSetPanResponder: (_, g) => props.onMutateColumn !== undefined && Math.abs(g.dx) > 2,
                    onPanResponderGrant: () => startWidth.set(colWidthOf(col())),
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
                            id: props.noteId,
                            sheetId: props.sheetId,
                            op: "update",
                            columnId: col().id,
                            column: { ...col(), width: finalW },
                          }),
                        );
                      }
                    },
                  });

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
                      class={`relative shrink-0 grow-0 flex-row items-center justify-between gap-1 overflow-hidden px-1.5 ${
                        isFrozen() ? "sticky left-0 z-10 border-r border-line bg-page" : ""
                      }`}
                      style={{ width: colWidthOf(col()) }}
                    >
                      <If when={props.onMutateColumn !== undefined} else={headerTrigger}>
                        <ColumnSchemaPopover
                          noteId={props.noteId}
                          sheetId={props.sheetId}
                          column={col()}
                          canMutate={props.onMutateColumn !== undefined}
                          onMutateColumn={(req) => props.onMutateColumn?.(req)}
                          trigger={headerTrigger}
                          quick={props.quickActionsFor(col())}
                        />
                      </If>
                      <If when={col().kind === "agentAction"}>
                        <Button
                          size="compact"
                          tone="plain"
                          icon="play"
                          testID={`base-run-column-${col().id}`}
                          disabled={props.busy || props.runningColumnId === col().id}
                          onPress={() => props.onRunAgentColumn(col().id)}
                        >
                          {props.runningColumnId === col().id ? t("web.note.base.runningAgentColumn") : t("web.note.base.runAgentColumn")}
                        </Button>
                      </If>
                      <View testID={`base-col-resize-${col().id}`} {...resizePan.panHandlers} class="absolute top-0 right-0 bottom-0 w-1 hover:bg-focus" />
                    </View>
                  );
                }}
              </Each>
              <If when={props.onMutateColumn !== undefined}>
                <AddColumnPopover noteId={props.noteId} sheetId={props.sheetId} disabled={props.busy} onMutateColumn={(req) => props.onMutateColumn?.(req)} />
              </If>
            </View>

            <List testID="base-table-rows" viewport="parent" each={props.rows} keyExtractor={(r) => r.id} estimatedItemSize={props.rowHeight}>
              {(row, idx) => {
                const selected = () => isRowSelected(row().id);
                const isDropTarget = () => isRowDropTarget(row().id);
                const rowDragPan = PanResponder.create({
                  onMoveShouldSetPanResponder: (_, g) => props.onMutateRow !== undefined && Math.abs(g.dy) > 3,
                  onPanResponderGrant: () => {
                    draggingRowId.set(row().id);
                    dropRowTargetId.set(undefined);
                  },
                  onPanResponderMove: (_, g) => {
                    const list = props.rows;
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
                    if (src && dst && src !== dst) props.onReorderRow(src, dst);
                  },
                });

                return (
                  <View
                    testID={`base-table-row-${row().id}`}
                    onLayout={(e) => {
                      if (e.bounds.size.height > 0) estimatedRowHeight = e.bounds.size.height;
                    }}
                    style={{ minHeight: props.rowHeight }}
                    class={`group relative flex-row items-center border-t border-line px-3 ${
                      selected() ? "bg-selected" : "bg-page hover:bg-hover"
                    } ${isDropTarget() ? "border-t-2 border-t-focus" : ""}`}
                  >
                    <View testID={`base-row-drag-${row().id}`} {...rowDragPan.panHandlers} class="w-8 shrink-0 flex-row items-center">
                      <Pressable
                        role="button"
                        testID={`base-row-open-${row().id}`}
                        onPress={() => props.onSelectRow(row().id)}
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

                    <Each of={props.columns} key={(col) => col.id}>
                      {(col) => {
                        const isFrozen = () => col().frozen === true || col().isPrimary === true;
                        return (
                          <View
                            class={`shrink-0 grow-0 overflow-hidden px-1.5 ${isFrozen() ? "sticky left-0 z-10 border-r border-line bg-page" : ""}`}
                            style={{ width: colWidthOf(col()) }}
                          >
                            {renderGridCellControl(
                              props,
                              row,
                              col,
                              () => isCellFocused(`${row().id}:${col().id}`),
                              () => isCellEditRequested(`${row().id}:${col().id}`),
                            )}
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
                          onClick={() => props.onSelectRow(row().id)}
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
                if (!props.busy) props.onAddRow();
              }}
              class="h-8 flex-row items-center gap-1.5 border-t border-line px-3 hover:bg-hover"
            >
              <Icon name="add" size={12} tone="faint" />
              <Text class="text-xs text-faint">{t("web.note.base.addRowInline")}</Text>
            </Pressable>

            <If when={props.summaries.length > 0 || props.onMutateViewDefined}>
              <View
                testID="base-table-summary"
                class={`min-h-8 flex-row items-center border-t border-line px-3 ${props.summaries.length > 0 ? "bg-side" : ""}`}
              >
                <View class="w-8 shrink-0 items-center justify-center">
                  <If when={props.summaries.length > 0}>
                    <Text class="text-2xs font-semibold text-muted">Σ</Text>
                  </If>
                </View>
                <Each of={props.columns} key={(col) => col.id}>
                  {(col) => {
                    const sum = () => props.summaryByCol.get(col().id);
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
                        <If when={props.onMutateViewDefined} else={summaryTrigger}>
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
                                  props.onSetColumnSummaryOp(col().id, undefined);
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
                                      props.onSetColumnSummaryOp(col().id, op());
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
      </If>
    </Scroll>
  );
}

/** Switches to native Rust `VvBaseGrid` in the desktop host unless `vibevalley/rich` is absent or Compare shots need inline thumbnails. */
export function BaseTableGrid(props: BaseTableGridProps) {
  const native = richNative();
  const nativeGridComp = () => {
    if (props.gridComponent !== undefined) return props.gridComponent ?? undefined;
    return props.columns.some((c) => c.kind === "compare") ? undefined : native?.VvBaseGrid;
  };

  return (
    <If when={nativeGridComp()} else={renderTableFallback(props)}>
      {(gridComp) => renderNativeGrid(props, untracked(gridComp))}
    </If>
  );
}

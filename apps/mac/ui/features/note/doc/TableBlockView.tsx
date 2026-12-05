import { computed, effect, PanResponder, Scroll, signal, untracked, View, type JSX, type ViewStyle } from "nsh";
import { MenuSeparator } from "nsh/base";

import { t } from "@vibevalley/i18n";
import { type DocBlock, type Issue, type IssueId, type Note, type NoteId } from "@vibevalley/protocol";

import { Icon } from "../../../design/Icon";
import { ContextMenu } from "../../../design/Menu";
import { motionClass, popupTransition } from "../../../design/motion";
import { Bubble } from "../../../design/Tip";
import { nativeDocTableComponent, type VvDocTableProps } from "../../../infra/rich";
import type { FocusRequest } from "./blockEditorShared";
import {
  addTableColumn,
  addTableRow,
  computeTableColumnWidths,
  computeTableDraggedColumnWidths,
  cycleTableAlignment,
  DEFAULT_TABLE_COL_WIDTH,
  DEFAULT_TABLE_ROW_HEIGHT,
  effectiveTableAlignment,
  insertTableColumnAt,
  insertTableRowAt,
  isNumericTableColumn,
  MIN_TABLE_COL_WIDTH,
  MIN_TABLE_ROW_HEIGHT,
  moveTableColumn,
  moveTableRow,
  nextTableCellTarget,
  removeTableColumn,
  removeTableRow,
  tableContentWeights,
  updateTableCell,
  updateTableHeader,
} from "./docOps";
import { applyDocTableColumnResize, estimateDocTableHeight, toVvDocTablePayload, type DocTableSortState } from "./docTableAdapter";
import { DocMenuItem } from "./inlineSlash";
import { RichInlineField, type RichInlineFieldRef } from "./RichInlineField";

type TableBlockData = Extract<DocBlock, { type: "table" }>;

const menuPopupClass = `min-w-44 gap-0.5 rounded-lg border border-line-strong bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`;

function alignTextClass(align: "left" | "center" | "right"): string {
  switch (align) {
    case "center":
      return "text-center";
    case "right":
      return "text-right";
    case "left":
      return "text-left";
  }
}

/** The first column starts on the page's text edge and the last ends on its right edge; the rest keep 12px apart. */
function tableCellPadClass(colIdx: number, colCount: number): string {
  const left = colIdx === 0 ? "pl-0" : "pl-3";
  const right = colIdx === colCount - 1 ? "pr-0" : "pr-3";
  return `${left} ${right}`;
}

function NativeDocTableHost(props: {
  readonly component: (p: VvDocTableProps) => JSX.Element;
  readonly testID: string;
  readonly columns: VvDocTableProps["columns"];
  readonly rows: VvDocTableProps["rows"];
  readonly rowHeight: number;
  readonly selectedRow: number | null;
  readonly selectedCol: number | null;
  readonly showHeader: boolean;
  readonly striped: boolean;
  readonly readOnly: boolean;
  readonly onSelectCell: NonNullable<VvDocTableProps["onSelectCell"]>;
  readonly onPressHeader: NonNullable<VvDocTableProps["onPressHeader"]>;
  readonly onResizeColumn: NonNullable<VvDocTableProps["onResizeColumn"]>;
}) {
  const Comp = untracked(() => props.component);
  return (
    <Comp
      testID={props.testID}
      columns={props.columns}
      rows={props.rows}
      rowHeight={props.rowHeight}
      selectedRow={props.selectedRow}
      selectedCol={props.selectedCol}
      showHeader={props.showHeader}
      striped={props.striped}
      readOnly={props.readOnly}
      onSelectCell={props.onSelectCell}
      onPressHeader={props.onPressHeader}
      onResizeColumn={props.onResizeColumn}
      class="size-full min-w-0"
    />
  );
}

export function TableBlockView(props: {
  readonly block: TableBlockData;
  readonly notes?: readonly Note[] | undefined;
  readonly issues?: readonly Issue[] | undefined;
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus?: (() => void) | undefined;
  readonly onUpdate: (next: TableBlockData) => void;
  readonly onOpenNote?: ((id: NoteId) => void) | undefined;
  readonly onOpenIssue?: ((id: IssueId) => void) | undefined;
  /** Optional native `VvDocTable` component override for stories/tests; defaults to `vibevalley/rich` when present. */
  readonly docTableComponent?: ((tableProps: VvDocTableProps) => JSX.Element) | undefined;
  readonly readOnly?: boolean | undefined;
}) {
  const cellRefs = new Map<string, RichInlineFieldRef>();
  const headerRefs = new Map<number, RichInlineFieldRef>();
  const rowMeasuredHeights = new Map<number, number>();
  const activeSelection = signal<{ readonly row: number; readonly col: number } | undefined>(undefined);
  const inlineEditing = signal(false);
  const sortState = signal<DocTableSortState | undefined>(undefined);
  const containerWidth = signal(0);
  let lastFocusSeq = -1;
  let suppressNextCellFocus = false;

  effect(() => {
    const req = props.focusRequest;
    if (req && req.blockId === props.block.id && req.seq !== lastFocusSeq) {
      lastFocusSeq = req.seq;
      if (props.readOnly !== true) {
        inlineEditing.set(true);
      }
      if (props.block.rows.length > 0) {
        queueMicrotask(() => cellRefs.get("0:0")?.focus("end"));
      } else {
        queueMicrotask(() => headerRefs.get(0)?.focus("end"));
      }
    }
  });
  const activeColResizeIdx = signal<number | undefined>(undefined);
  const draftWidths = signal<readonly number[] | undefined>(undefined);
  const activeRowResizeIdx = signal<number | undefined>(undefined);
  const draftRowHeights = signal<readonly number[] | undefined>(undefined);

  const selectCell = (row: number, col: number) => activeSelection.set({ row, col });
  const isColSelected = (col: number) => activeSelection()?.col === col;
  const isRowSelected = (row: number) => activeSelection()?.row === row;

  const contentWeights = computed(() => tableContentWeights(props.block.headers, props.block.rows));
  const numericCols = computed(() => props.block.headers.map((_, colIdx) => isNumericTableColumn(props.block.rows, colIdx)));
  const alignOf = (colIdx: number) => effectiveTableAlignment(props.block.alignments?.[colIdx], numericCols()[colIdx] === true);
  const cellTextClass = (colIdx: number) => `${alignTextClass(alignOf(colIdx))} ${numericCols()[colIdx] === true ? "tabular-nums" : ""}`;

  const displayedColWidths = computed(() =>
    computeTableColumnWidths(props.block.headers.length, draftWidths() ?? props.block.columnWidths, containerWidth(), undefined, undefined, contentWeights()),
  );

  const colWidthOf = (colIdx: number): number => displayedColWidths()[colIdx] ?? DEFAULT_TABLE_COL_WIDTH;

  const colStyleOf = (colIdx: number): ViewStyle => {
    if (containerWidth() > 0) {
      return { width: colWidthOf(colIdx) };
    }
    const raw = draftWidths()?.[colIdx] ?? props.block.columnWidths?.[colIdx];
    const weight = typeof raw === "number" && raw >= MIN_TABLE_COL_WIDTH ? raw : (contentWeights()[colIdx] ?? 1);
    return { flexGrow: weight, flexShrink: 1, flexBasis: 0, minWidth: MIN_TABLE_COL_WIDTH };
  };

  const effectiveRowHeights = computed(() => draftRowHeights() ?? props.block.rowHeights);

  const rowMinHeightOf = (visualRowIdx: number): number | undefined => {
    const h = effectiveRowHeights()?.[visualRowIdx];
    return typeof h === "number" && h >= MIN_TABLE_ROW_HEIGHT ? h : undefined;
  };

  const snapshotRowHeights = (): number[] => {
    const totalRows = 1 + props.block.rows.length;
    return Array.from({ length: totalRows }, (_, idx) => {
      const persisted = props.block.rowHeights?.[idx];
      if (typeof persisted === "number" && persisted >= MIN_TABLE_ROW_HEIGHT) return Math.round(persisted);
      const measured = rowMeasuredHeights.get(idx);
      if (typeof measured === "number" && measured >= MIN_TABLE_ROW_HEIGHT) return Math.round(measured);
      return DEFAULT_TABLE_ROW_HEIGHT;
    });
  };

  const commitWidths = (widths: readonly number[]) => {
    props.onUpdate({ ...props.block, columnWidths: [...widths] });
  };

  const commitRowHeights = (heights: readonly number[]) => {
    props.onUpdate({ ...props.block, rowHeights: [...heights] });
  };

  const setColumnWidth = (colIdx: number, rawWidth: number) => {
    const nextWidth = Math.max(MIN_TABLE_COL_WIDTH, Math.round(rawWidth));
    const widths = displayedColWidths().map((w, idx) => (idx === colIdx ? nextWidth : w));
    commitWidths(widths);
  };

  const makeTableResizePan = (opts: {
    readonly getIdx: () => number;
    readonly snapshot: () => readonly number[];
    readonly activeIdx: typeof activeColResizeIdx;
    readonly draft: typeof draftWidths;
    readonly compute: (base: readonly number[], idx: number, g: { readonly dx: number; readonly dy: number }) => readonly number[];
    readonly commit: (next: readonly number[]) => void;
  }) => {
    let baseValues: readonly number[] | undefined;
    return PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onMoveShouldSetPanResponder: () => true,
      onPanResponderTerminationRequest: () => false,
      onPanResponderGrant: () => {
        baseValues = opts.snapshot();
        opts.activeIdx.set(opts.getIdx());
      },
      onPanResponderMove: (_e, g) => {
        if (!baseValues) return;
        opts.draft.set(opts.compute(baseValues, opts.getIdx(), g));
      },
      onPanResponderRelease: () => {
        baseValues = undefined;
        opts.activeIdx.set(undefined);
        const pending = untracked(opts.draft);
        opts.draft.set(undefined);
        suppressNextCellFocus = true;
        queueMicrotask(() => {
          suppressNextCellFocus = false;
        });
        if (pending) opts.commit(pending);
      },
      onPanResponderTerminate: () => {
        baseValues = undefined;
        opts.activeIdx.set(undefined);
        opts.draft.set(undefined);
      },
    });
  };

  const makeColResizePan = (getColIdx: () => number) =>
    makeTableResizePan({
      getIdx: getColIdx,
      snapshot: () => [...untracked(displayedColWidths)],
      activeIdx: activeColResizeIdx,
      draft: draftWidths,
      compute: (base, colIdx, g) => computeTableDraggedColumnWidths(base, colIdx, g.dx, untracked(containerWidth)),
      commit: commitWidths,
    });

  const makeRowResizePan = (getVisualRowIdx: () => number) =>
    makeTableResizePan({
      getIdx: getVisualRowIdx,
      snapshot: snapshotRowHeights,
      activeIdx: activeRowResizeIdx,
      draft: draftRowHeights,
      compute: (base, idx, g) => {
        const nextHeight = Math.max(MIN_TABLE_ROW_HEIGHT, Math.round((base[idx] ?? DEFAULT_TABLE_ROW_HEIGHT) + g.dy));
        return base.map((h, i) => (i === idx ? nextHeight : h));
      },
      commit: commitRowHeights,
    });

  const stripLeadingPlus = (label: string): string => label.replace(/^\+\s*/u, "");

  const focusCell = (row: number, col: number) => {
    selectCell(row, col);
    queueMicrotask(() => cellRefs.get(`${row}:${col}`)?.focus("end"));
  };

  const totalTableWidth = computed(() => displayedColWidths().reduce((sum, w) => sum + w, 0));
  const headerRowResizePan = makeRowResizePan(() => 0);

  const activeNativeDocTable = () => (props.readOnly === true || !inlineEditing() ? (props.docTableComponent ?? nativeDocTableComponent()) : undefined);
  const nativeTablePayload = computed(() =>
    toVvDocTablePayload(props.block, {
      columnWidths: containerWidth() > 0 ? displayedColWidths() : props.block.columnWidths,
      sort: sortState(),
      selectedRow: activeSelection()?.row,
      selectedCol: activeSelection()?.col,
      readOnly: props.readOnly === true,
    }),
  );
  const nativeTableHeight = computed(() => estimateDocTableHeight(props.block));

  return (
    <View
      testID={`doc-table-${props.block.id}`}
      onLayout={(e) => {
        const inner = Math.max(0, Math.round(e.bounds.size.width));
        if (Math.abs(inner - untracked(containerWidth)) > 1) {
          containerWidth.set(inner);
        }
      }}
      class="group/table relative w-full min-w-0"
    >
      <If
        when={activeNativeDocTable()}
        else={
          /* Rules between rows and a stronger one under the header; no box, so cell text keeps the page's left edge. */
          <View class="w-full min-w-0 overflow-hidden">
            <Scroll horizontal scrollbar={false} class="w-full min-w-0" contentClass="flex-row">
              <View style={containerWidth() > 0 ? { minWidth: totalTableWidth() } : undefined} class="w-full">
                <View
                  onLayout={(e) => rowMeasuredHeights.set(0, Math.round(e.bounds.size.height))}
                  style={rowMinHeightOf(0) !== undefined ? { minHeight: rowMinHeightOf(0) } : undefined}
                  class="relative flex-row border-b border-line-strong"
                >
                  <Each of={props.block.headers} key={(_, colIdx) => String(colIdx)}>
                    {(header, colIdx) => {
                      const selectedCol = () => isColSelected(colIdx());
                      const colResizePan = makeColResizePan(colIdx);
                      return (
                        <ContextMenu
                          popupClass={menuPopupClass}
                          popupStartingClass={popupTransition("opacity-0")}
                          popupEndingClass={popupTransition("opacity-0")}
                          onOpenChange={(e) => {
                            if (e.open) selectCell(-1, colIdx());
                          }}
                          trigger={
                            <View
                              style={colStyleOf(colIdx())}
                              // Centered: a header made of inline code has a shorter line box and would sit higher than its neighbours.
                              class={`group relative min-w-0 shrink-0 justify-center overflow-hidden py-1.5 ${tableCellPadClass(colIdx(), props.block.headers.length)} ${selectedCol() ? "bg-selected" : ""}`}
                            >
                              <RichInlineField
                                ref={(el) => {
                                  headerRefs.set(colIdx(), el);
                                }}
                                testID={`doc-table-header-${props.block.id}-${colIdx()}`}
                                blockId={props.block.id}
                                value={header()}
                                placeholder={`Col ${colIdx() + 1}`}
                                notes={props.notes}
                                issues={props.issues}
                                enterBehavior="submit"
                                lineHeightPx={20}
                                contentClass="px-0 py-0"
                                textClass={`w-full min-w-0 text-xs font-semibold leading-5 text-ink ${alignTextClass(alignOf(colIdx()))}`}
                                onFocus={() => {
                                  selectCell(-1, colIdx());
                                  props.onFocus?.();
                                }}
                                onUpdate={(nextHeader) => props.onUpdate(updateTableHeader(props.block, colIdx(), nextHeader))}
                                onOpenNote={props.onOpenNote}
                                onOpenIssue={props.onOpenIssue}
                              />
                              <View
                                {...colResizePan.panHandlers}
                                testID={`doc-table-resize-${props.block.id}-${colIdx()}`}
                                class={`absolute top-0 right-0 bottom-0 z-10 w-1.5 cursor-col-resize ${activeColResizeIdx() === colIdx() ? "bg-accent" : "hover:bg-accent"}`}
                              />
                            </View>
                          }
                        >
                          <DocMenuItem
                            testID={`doc-table-align-${props.block.id}-${colIdx()}`}
                            icon="indent"
                            iconSize={12}
                            label={t("web.note.doc.tableAlign")}
                            onSelect={() => props.onUpdate(cycleTableAlignment(props.block, colIdx()))}
                          />
                          <DocMenuItem
                            testID={`doc-table-ins-col-left-${props.block.id}-${colIdx()}`}
                            icon="add"
                            iconSize={12}
                            label={stripLeadingPlus(t("web.note.doc.addCol"))}
                            onSelect={() => props.onUpdate(insertTableColumnAt(props.block, colIdx()))}
                          />
                          <DocMenuItem
                            testID={`doc-table-ins-col-${props.block.id}-${colIdx()}`}
                            icon="add"
                            iconSize={12}
                            label={t("web.note.doc.tableInsertColAfter")}
                            onSelect={() => props.onUpdate(insertTableColumnAt(props.block, colIdx() + 1))}
                          />
                          <If when={colIdx() > 0}>
                            <DocMenuItem
                              testID={`doc-table-col-left-${props.block.id}-${colIdx()}`}
                              icon="previous"
                              iconSize={12}
                              label={t("web.note.doc.tableMoveColLeft")}
                              onSelect={() => props.onUpdate(moveTableColumn(props.block, colIdx(), colIdx() - 1))}
                            />
                          </If>
                          <If when={colIdx() < props.block.headers.length - 1}>
                            <DocMenuItem
                              testID={`doc-table-col-right-${props.block.id}-${colIdx()}`}
                              icon="next"
                              iconSize={12}
                              label={t("web.note.doc.tableMoveColRight")}
                              onSelect={() => props.onUpdate(moveTableColumn(props.block, colIdx(), colIdx() + 1))}
                            />
                          </If>
                          <DocMenuItem icon="enlarge" iconSize={12} label="+48px" onSelect={() => setColumnWidth(colIdx(), colWidthOf(colIdx()) + 48)} />
                          <DocMenuItem icon="minus" iconSize={12} label="-48px" onSelect={() => setColumnWidth(colIdx(), colWidthOf(colIdx()) - 48)} />
                          <If when={props.block.headers.length > 1}>
                            <MenuSeparator class="my-1 h-px bg-line" />
                            <DocMenuItem
                              testID={`doc-table-del-col-${props.block.id}-${colIdx()}`}
                              icon="delete"
                              iconSize={12}
                              danger
                              label={t("web.note.doc.tableDeleteCol")}
                              onSelect={() => props.onUpdate(removeTableColumn(props.block, colIdx()))}
                            />
                          </If>
                        </ContextMenu>
                      );
                    }}
                  </Each>
                  <View
                    {...headerRowResizePan.panHandlers}
                    testID={`doc-table-row-resize-${props.block.id}-0`}
                    class={`absolute right-0 bottom-0 left-0 z-10 h-1.5 cursor-row-resize ${activeRowResizeIdx() === 0 ? "bg-accent" : "hover:bg-accent"}`}
                  />
                </View>
                <Each of={props.block.rows} key={(_, rowIdx) => String(rowIdx)}>
                  {(row, rowIdx) => {
                    const visualRowIdx = () => rowIdx() + 1;
                    const rowResizePan = makeRowResizePan(visualRowIdx);
                    return (
                      <View
                        onLayout={(e) => rowMeasuredHeights.set(visualRowIdx(), Math.round(e.bounds.size.height))}
                        style={rowMinHeightOf(visualRowIdx()) !== undefined ? { minHeight: rowMinHeightOf(visualRowIdx()) } : undefined}
                        class={`relative flex-row border-b border-line last:border-b-0 ${isRowSelected(rowIdx()) ? "bg-hover" : ""}`}
                      >
                        <Each of={props.block.headers} key={(_, colIdx) => String(colIdx)}>
                          {(_, colIdx) => {
                            const cell = () => row()[colIdx()] ?? "";
                            const cellActive = () => {
                              const sel = activeSelection();
                              return sel?.row === rowIdx() && sel.col === colIdx();
                            };
                            const cellColResizePan = makeColResizePan(colIdx);
                            return (
                              <ContextMenu
                                popupClass={menuPopupClass}
                                popupStartingClass={popupTransition("opacity-0")}
                                popupEndingClass={popupTransition("opacity-0")}
                                onOpenChange={(e) => {
                                  if (e.open) selectCell(rowIdx(), colIdx());
                                }}
                                trigger={
                                  <View
                                    role="button"
                                    focusable={false}
                                    testID={`doc-table-cell-${props.block.id}-${rowIdx()}-${colIdx()}`}
                                    onPress={() => {
                                      if (suppressNextCellFocus) return;
                                      if (!cellActive()) focusCell(rowIdx(), colIdx());
                                    }}
                                    style={colStyleOf(colIdx())}
                                    class={`relative min-w-0 shrink-0 overflow-hidden py-1.5 ${tableCellPadClass(colIdx(), props.block.headers.length)} ${cellActive() ? "bg-selected" : ""}`}
                                  >
                                    <RichInlineField
                                      ref={(el) => {
                                        cellRefs.set(`${rowIdx()}:${colIdx()}`, el);
                                      }}
                                      testID={`doc-table-cell-input-${props.block.id}-${rowIdx()}-${colIdx()}`}
                                      blockId={props.block.id}
                                      value={cell()}
                                      placeholder="…"
                                      notes={props.notes}
                                      issues={props.issues}
                                      enterBehavior="submit"
                                      lineHeightPx={20}
                                      contentClass="px-0 py-0.5"
                                      textClass={`w-full min-w-0 text-xs leading-5 text-ink ${cellTextClass(colIdx())}`}
                                      onFocus={() => {
                                        selectCell(rowIdx(), colIdx());
                                        props.onFocus?.();
                                      }}
                                      onUpdate={(nextText) => props.onUpdate(updateTableCell(props.block, rowIdx(), colIdx(), nextText))}
                                      onOpenNote={props.onOpenNote}
                                      onOpenIssue={props.onOpenIssue}
                                      onSubmit={() => {
                                        const nextTarget = nextTableCellTarget(props.block.rows.length, props.block.headers.length, rowIdx(), colIdx(), "down");
                                        if (!nextTarget || nextTarget.addRow === true) {
                                          const newRowIdx = props.block.rows.length;
                                          props.onUpdate(addTableRow(props.block));
                                          focusCell(newRowIdx, colIdx());
                                        } else {
                                          focusCell(nextTarget.row, nextTarget.col);
                                        }
                                      }}
                                      onTab={(shiftKey) => {
                                        const target = nextTableCellTarget(
                                          props.block.rows.length,
                                          props.block.headers.length,
                                          rowIdx(),
                                          colIdx(),
                                          shiftKey ? "prev" : "next",
                                        );
                                        if (target && target.addRow !== true) {
                                          focusCell(target.row, target.col);
                                        } else if (!shiftKey) {
                                          const newRowIdx = props.block.rows.length;
                                          props.onUpdate(addTableRow(props.block));
                                          focusCell(newRowIdx, 0);
                                        }
                                        return true;
                                      }}
                                    />
                                    <View
                                      {...cellColResizePan.panHandlers}
                                      class={`absolute top-0 right-0 bottom-0 z-10 w-1.5 cursor-col-resize ${activeColResizeIdx() === colIdx() ? "bg-accent" : "hover:bg-accent"}`}
                                    />
                                  </View>
                                }
                              >
                                <DocMenuItem
                                  testID={`doc-table-ins-row-above-${props.block.id}-${rowIdx()}`}
                                  icon="add"
                                  iconSize={12}
                                  label={stripLeadingPlus(t("web.note.doc.addRow"))}
                                  onSelect={() => {
                                    props.onUpdate(insertTableRowAt(props.block, rowIdx()));
                                    focusCell(rowIdx(), colIdx());
                                  }}
                                />
                                <DocMenuItem
                                  testID={`doc-table-ins-row-${props.block.id}-${rowIdx()}`}
                                  icon="add"
                                  iconSize={12}
                                  label={t("web.note.doc.tableInsertRowBelow")}
                                  onSelect={() => {
                                    const targetRow = rowIdx() + 1;
                                    props.onUpdate(insertTableRowAt(props.block, targetRow));
                                    focusCell(targetRow, colIdx());
                                  }}
                                />
                                <If when={rowIdx() > 0}>
                                  <DocMenuItem
                                    testID={`doc-table-row-up-${props.block.id}-${rowIdx()}`}
                                    icon="moveUp"
                                    iconSize={12}
                                    label={t("web.note.doc.moveUp")}
                                    onSelect={() => props.onUpdate(moveTableRow(props.block, rowIdx(), rowIdx() - 1))}
                                  />
                                </If>
                                <If when={rowIdx() < props.block.rows.length - 1}>
                                  <DocMenuItem
                                    testID={`doc-table-row-down-${props.block.id}-${rowIdx()}`}
                                    icon="moveDown"
                                    iconSize={12}
                                    label={t("web.note.doc.moveDown")}
                                    onSelect={() => props.onUpdate(moveTableRow(props.block, rowIdx(), rowIdx() + 1))}
                                  />
                                </If>
                                <If when={props.block.rows.length > 1}>
                                  <DocMenuItem
                                    testID={`doc-table-del-row-${props.block.id}-${rowIdx()}`}
                                    icon="delete"
                                    iconSize={12}
                                    danger
                                    label={t("web.note.doc.tableDeleteRow")}
                                    onSelect={() => props.onUpdate(removeTableRow(props.block, rowIdx()))}
                                  />
                                </If>
                                <MenuSeparator class="my-1 h-px bg-line" />
                                <DocMenuItem
                                  testID={`doc-table-cell-align-${props.block.id}-${rowIdx()}-${colIdx()}`}
                                  icon="indent"
                                  iconSize={12}
                                  label={t("web.note.doc.tableAlign")}
                                  onSelect={() => props.onUpdate(cycleTableAlignment(props.block, colIdx()))}
                                />
                                <DocMenuItem
                                  testID={`doc-table-cell-ins-col-${props.block.id}-${rowIdx()}-${colIdx()}`}
                                  icon="add"
                                  iconSize={12}
                                  label={t("web.note.doc.tableInsertColAfter")}
                                  onSelect={() => props.onUpdate(insertTableColumnAt(props.block, colIdx() + 1))}
                                />
                                <If when={props.block.headers.length > 1}>
                                  <DocMenuItem
                                    testID={`doc-table-cell-del-col-${props.block.id}-${rowIdx()}-${colIdx()}`}
                                    icon="delete"
                                    iconSize={12}
                                    danger
                                    label={t("web.note.doc.tableDeleteCol")}
                                    onSelect={() => props.onUpdate(removeTableColumn(props.block, colIdx()))}
                                  />
                                </If>
                              </ContextMenu>
                            );
                          }}
                        </Each>
                        <View
                          {...rowResizePan.panHandlers}
                          testID={`doc-table-row-resize-${props.block.id}-${visualRowIdx()}`}
                          class={`absolute right-0 bottom-0 left-0 z-10 h-1.5 cursor-row-resize ${activeRowResizeIdx() === visualRowIdx() ? "bg-accent" : "hover:bg-accent"}`}
                        />
                      </View>
                    );
                  }}
                </Each>
              </View>
            </Scroll>
          </View>
        }
      >
        {(NativeDocTable) => (
          <View testID={`doc-table-native-wrap-${props.block.id}`} style={{ height: nativeTableHeight() }} class="w-full min-w-0">
            <NativeDocTableHost
              component={NativeDocTable()}
              testID={`doc-table-native-${props.block.id}`}
              columns={nativeTablePayload().props.columns}
              rows={nativeTablePayload().props.rows}
              rowHeight={nativeTablePayload().props.rowHeight}
              selectedRow={nativeTablePayload().props.selectedRow}
              selectedCol={nativeTablePayload().props.selectedCol}
              showHeader={nativeTablePayload().props.showHeader}
              striped={nativeTablePayload().props.striped}
              readOnly={nativeTablePayload().props.readOnly}
              onSelectCell={(ev) => {
                const sourceRow = untracked(nativeTablePayload).rowOrder[ev.rowIndex] ?? ev.rowIndex;
                selectCell(sourceRow, ev.colIndex);
                props.onFocus?.();
                if (props.readOnly !== true) {
                  inlineEditing.set(true);
                  queueMicrotask(() => cellRefs.get(`${sourceRow}:${ev.colIndex}`)?.focus("end"));
                }
              }}
              onPressHeader={(ev) => {
                const dir = ev.sortDir;
                sortState.set(dir === "asc" || dir === "desc" ? { colIndex: ev.colIndex, dir } : undefined);
              }}
              onResizeColumn={(ev) => {
                if (props.readOnly === true) return;
                props.onUpdate(applyDocTableColumnResize(props.block, ev.colIndex, ev.width, untracked(displayedColWidths)));
              }}
            />
          </View>
        )}
      </If>
      <If when={props.readOnly !== true}>
        <View
          role="button"
          testID={`doc-table-add-col-edge-${props.block.id}`}
          accessibilityLabel={stripLeadingPlus(t("web.note.doc.addCol"))}
          tooltip={<Bubble text={stripLeadingPlus(t("web.note.doc.addCol"))} />}
          onPress={() => props.onUpdate(addTableColumn(props.block))}
          class="pointer-events-none absolute top-1.5 right-1.5 z-20 size-5 items-center justify-center rounded-sm border border-line bg-elevated/95 opacity-0 shadow-float hover:bg-hover group-hover/table:pointer-events-auto group-hover/table:opacity-100 focus-within:pointer-events-auto focus-within:opacity-100"
        >
          <Icon name="add" size={11} tone="muted" />
        </View>
        <View
          role="button"
          testID={`doc-table-add-row-edge-${props.block.id}`}
          accessibilityLabel={stripLeadingPlus(t("web.note.doc.addRow"))}
          tooltip={<Bubble text={stripLeadingPlus(t("web.note.doc.addRow"))} />}
          onPress={() => props.onUpdate(addTableRow(props.block))}
          class="pointer-events-none absolute bottom-1.5 left-1.5 z-20 size-5 items-center justify-center rounded-sm border border-line bg-elevated/95 opacity-0 shadow-float hover:bg-hover group-hover/table:pointer-events-auto group-hover/table:opacity-100 focus-within:pointer-events-auto focus-within:opacity-100"
        >
          <Icon name="add" size={11} tone="muted" />
        </View>
      </If>
    </View>
  );
}

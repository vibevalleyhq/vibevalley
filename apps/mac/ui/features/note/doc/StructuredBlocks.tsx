import { Clipboard, computed, effect, PanResponder, Scroll, signal, Text, untracked, View, type JSX, type StyleProp, type ViewRef, type ViewStyle } from "nsh";
import { Editor, Input, MenuItem, MenuSeparator, type EditorRef } from "nsh/base";

import { t } from "@vibevalley/i18n";
import { CalloutToneValues, type DocBlock, type Issue, type IssueId, type Note, type NoteId } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { TextInput } from "../../../design/Field";
import { useDesignHost } from "../../../design/host";
import { Icon } from "../../../design/Icon";
import { IconButton } from "../../../design/IconButton";
import { ContextMenu, Menu } from "../../../design/Menu";
import { motionClass, popupTransition } from "../../../design/motion";
import { Popover } from "../../../design/Popover";
import { Bubble } from "../../../design/Tip";
import { toast } from "../../../design/toasts";
import { mix } from "../../../design/tone";
import { useTimeout } from "../../../infra/base/timer";
import { nativeDocTableComponent, type VvDocTableProps } from "../../../infra/rich";
import { useVdpNode } from "../../../infra/vdpProbe";
import type { FocusRequest } from "./blockEditorShared";
import {
  addTableColumn,
  addTableRow,
  calloutToneLabel,
  calloutVisualOf,
  columnRatios,
  columnsOf,
  computeTableColumnWidths,
  computeTableDraggedColumnWidths,
  cycleTableAlignment,
  DEFAULT_TABLE_COL_WIDTH,
  DEFAULT_TABLE_ROW_HEIGHT,
  effectiveTableAlignment,
  extractTocEntries,
  insertColumnAt,
  insertTableColumnAt,
  insertTableRowAt,
  isNumericTableColumn,
  makeBlockId,
  MIN_TABLE_COL_WIDTH,
  MIN_TABLE_ROW_HEIGHT,
  moveTableColumn,
  moveTableRow,
  nextTableCellTarget,
  removeTableColumn,
  removeTableRow,
  resetColumnsRatio,
  setColumnsCount,
  setColumnsRatioPreset,
  tableContentWeights,
  updateColumnWidthRatios,
  updateTableCell,
  updateTableHeader,
} from "./docOps";
import { applyDocTableColumnResize, estimateDocTableHeight, toVvDocTablePayload, type DocTableSortState } from "./docTableAdapter";
import { useInlineSlash } from "./inlineSlash";
import { LinkCard } from "./LinkCard";
import { RichInlineField, type RichInlineFieldRef } from "./RichInlineField";

type ToggleBlockData = Extract<DocBlock, { type: "toggle" }>;
type CalloutBlockData = Extract<DocBlock, { type: "callout" }>;
type CodeBlockData = Extract<DocBlock, { type: "code" }>;
type TableBlockData = Extract<DocBlock, { type: "table" }>;
type BookmarkBlockData = Extract<DocBlock, { type: "bookmark" }>;
type TocBlockData = Extract<DocBlock, { type: "toc" }>;
type ColumnsBlockData = Extract<DocBlock, { type: "columns" }>;
type PageBreakBlockData = Extract<DocBlock, { type: "pageBreak" }>;

const menuPopupClass = `min-w-44 gap-0.5 rounded-lg border border-line-strong bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`;
import { menuRowClass } from "../../../design/MenuRow";
import { reportIgnored } from "../../../infra/uiLogger";

export function ToggleBlockView(props: {
  readonly block: ToggleBlockData;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus?: (() => void) | undefined;
  readonly onUpdate: (next: ToggleBlockData) => void;
  /** Opens the toggle and puts an empty paragraph first in its body. */
  readonly onAddChild: () => void;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly renderChildren: (children: () => readonly DocBlock[]) => JSX.Element;
}) {
  const isCollapsed = () => props.block.collapsed === true;
  const children = () => props.block.children ?? [];

  return (
    <View testID={`doc-toggle-${props.block.id}`} class="min-w-0 py-1">
      {/* The 16px button and 8px gap put the title on the same 24px edge as list text. */}
      <View class="min-w-0 flex-row items-start gap-2">
        <View
          role="button"
          testID={`doc-toggle-btn-${props.block.id}`}
          accessibilityLabel={props.block.title || t("web.note.doc.slash.toggle.label")}
          tooltip={<Bubble text={props.block.title || t("web.note.doc.slash.toggle.label")} />}
          accessibilityState={{ expanded: !isCollapsed() }}
          onPress={() => props.onUpdate({ ...props.block, collapsed: !isCollapsed() })}
          class="h-6 w-4 shrink-0 items-center justify-center rounded-xs hover:bg-hover"
        >
          <Icon name={isCollapsed() ? "next" : "choose"} size={12} tone="muted" />
        </View>
        <RichInlineField
          testID={`doc-toggle-title-${props.block.id}`}
          blockId={props.block.id}
          value={props.block.title}
          placeholder={t("web.note.doc.toggleTitlePlaceholder")}
          notes={props.notes}
          issues={props.issues}
          enterBehavior="submit"
          onSubmit={props.onAddChild}
          lineHeightPx={20}
          contentClass="px-0 py-0.5"
          class="min-w-0 flex-1"
          textClass="w-full min-w-0 text-sm font-semibold leading-5 text-ink"
          focusRequest={props.focusRequest}
          onFocus={props.onFocus}
          onUpdate={(nextTitle) => props.onUpdate({ ...props.block, title: nextTitle })}
          onOpenNote={props.onOpenNote}
          onOpenIssue={props.onOpenIssue}
        />
      </View>
      {/* Children start on the title's edge: 8px + 1px rule + 15px = the indent token's 24px. */}
      <If when={!isCollapsed()}>
        <View testID={`doc-toggle-body-${props.block.id}`} class="mt-1 ml-2 min-w-0 gap-0 border-l border-line pl-[15px]">
          <If
            when={children().length > 0}
            else={
              <View role="button" testID={`doc-toggle-empty-${props.block.id}`} onPress={props.onAddChild} class="min-w-0 py-0.5">
                <Text class="text-sm leading-5 text-faint">{t("web.note.doc.toggleBodyPlaceholder")}</Text>
              </View>
            }
          >
            {props.renderChildren(children)}
          </If>
        </View>
      </If>
    </View>
  );
}

export function CalloutBlockView(props: {
  readonly block: CalloutBlockData;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly focused: boolean;
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus?: (() => void) | undefined;
  readonly onUpdate: (next: CalloutBlockData) => void;
  readonly onInsertAfter: (newBlock: DocBlock) => void;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
}) {
  // A pick never replaces the callout (its tone and title would go): the chosen block lands below it.
  const slash = useInlineSlash({
    blockId: () => props.block.id,
    text: () => props.block.text,
    focused: () => props.focused,
    onText: (text) => props.onUpdate({ ...props.block, text }),
    onInsertAfter: (next) => props.onInsertAfter(next),
  });
  const toneOpen = signal(false);
  const visual = () => calloutVisualOf(props.block.tone);
  const tint = () => visual().tint;

  // A 3px rule and a faint ground; no border, so stacked callouts read as notes in the text, not a column of cards.
  return (
    <View
      testID={`doc-callout-${props.block.id}`}
      class="min-w-0 flex-row overflow-hidden rounded-sm"
      style={{ backgroundColor: tint() !== undefined ? mix(tint()?.token ?? "ink", tint()?.part ?? 0) : "transparent" }}
    >
      <View class={`w-[3px] shrink-0 self-stretch ${visual().barClass}`} />
      {/* 3px rule + 9px = the 12px inner edge every framed block's text starts on. */}
      <View class="min-w-0 flex-1 gap-0.5 py-2 pr-3 pl-[9px]">
        <View class="min-w-0 flex-row items-start gap-1">
          <Popover
            open={toneOpen()}
            onOpenChange={(e) => toneOpen.set(e.open)}
            placement="bottom"
            align="start"
            offset={4}
            popupClass="flex-row items-center gap-1 rounded-lg border border-line bg-elevated p-1 shadow-float"
            trigger={
              <View
                role="button"
                testID={`doc-callout-tone-trigger-${props.block.id}`}
                accessibilityLabel={visual().label}
                tooltip={<Bubble text={visual().label} />}
                class="-ml-1 size-5 shrink-0 items-center justify-center rounded-xs hover:bg-hover"
              >
                <Icon name={visual().icon} size={14} tone={visual().iconTone} />
              </View>
            }
          >
            <Each of={CalloutToneValues} key={(toneKey) => toneKey}>
              {(toneKey) => {
                const active = () => visual().tone === toneKey();
                return (
                  <View
                    role="button"
                    focusable={false}
                    testID={`doc-callout-tone-${toneKey()}-${props.block.id}`}
                    onPress={() => {
                      props.onUpdate({ ...props.block, tone: toneKey() });
                      toneOpen.set(false);
                    }}
                    class={`rounded-xs px-2 py-1 ${active() ? "bg-selected" : "hover:bg-hover"}`}
                  >
                    <Text class={`text-2xs font-medium ${active() ? "text-ink" : "text-muted"}`}>{calloutToneLabel(toneKey())}</Text>
                  </View>
                );
              }}
            </Each>
          </Popover>
          <RichInlineField
            testID={`doc-callout-title-${props.block.id}`}
            blockId={props.block.id}
            value={props.block.title ?? ""}
            placeholder={visual().label}
            notes={props.notes}
            issues={props.issues}
            enterBehavior="submit"
            lineHeightPx={20}
            class="min-w-0 flex-1"
            contentClass="px-0.5 py-0"
            textClass="w-full min-w-0 text-sm font-semibold leading-5 text-ink"
            onFocus={props.onFocus}
            onUpdate={(nextTitle) => props.onUpdate({ ...props.block, title: nextTitle || undefined })}
            onOpenNote={props.onOpenNote}
            onOpenIssue={props.onOpenIssue}
          />
        </View>
        <View ref={slash.anchorRef} class="relative min-w-0">
          <RichInlineField
            ref={slash.field.ref}
            testID={`doc-callout-text-${props.block.id}`}
            blockId={props.block.id}
            value={props.block.text}
            placeholder={t("web.note.doc.calloutPlaceholder")}
            notes={props.notes}
            issues={props.issues}
            focusRequest={props.focusRequest}
            popupOpen={slash.popupOpen()}
            onFocus={() => {
              slash.focus(true);
              props.onFocus?.();
            }}
            onBlur={() => slash.focus(false)}
            onSelectionChange={slash.field.onSelectionChange}
            onCapturedPopupKey={slash.field.onCapturedPopupKey}
            onUpdate={(nextText, ctx) => {
              slash.noteInput(ctx);
              props.onUpdate({ ...props.block, text: nextText });
            }}
            onOpenNote={props.onOpenNote}
            onOpenIssue={props.onOpenIssue}
          />
          {slash.menu(`doc-slash-menu-${props.block.id}`)}
        </View>
      </View>
    </View>
  );
}

const CODE_LANGUAGES = ["typescript", "rust", "python", "json", "sql", "bash", "markdown", "plaintext"] as const;

export function CodeBlockView(props: {
  readonly block: CodeBlockData;
  readonly focusRequest?: FocusRequest | undefined;
  readonly onFocus?: (() => void) | undefined;
  readonly onUpdate: (next: CodeBlockData) => void;
}) {
  const copied = signal(false);
  const codeFocused = signal(false);
  const copyTimer = useTimeout();
  let editorRef: EditorRef | undefined;
  let lastFocusSeq = -1;

  effect(() => {
    const req = props.focusRequest;
    if (req && req.blockId === props.block.id && req.seq !== lastFocusSeq) {
      lastFocusSeq = req.seq;
      queueMicrotask(() => editorRef?.focus());
    }
  });

  const copyCode = () => {
    void Clipboard.write({ text: props.block.code })
      .then(() => {
        copied.set(true);
        toast(t("web.base.rich.copied"));
        copyTimer(() => copied.set(false), 1400);
      })
      .catch((err) => reportIgnored("structuredBlock.op", err));
  };

  return (
    <View testID={`doc-code-${props.block.id}`} class="group relative overflow-hidden rounded-lg border border-line bg-code-bg px-3 py-2.5">
      <Editor
        ref={(el) => {
          editorRef = el;
        }}
        testID={`doc-code-input-${props.block.id}`}
        value={props.block.code}
        language={props.block.language || "plaintext"}
        minRows={2}
        maxRows={18}
        lineNumbers={false}
        folding={false}
        scrollBeyondLastLine={false}
        softWrap
        activeLine={codeFocused()}
        // The default active-line fill is a gray close to code-bg and swallows syntax colors; a faint accent tint keeps them legible in both themes.
        styles={{ activeLine: { backgroundColor: mix("accent", 0.07) } }}
        indentGuides={codeFocused()}
        onFocus={() => {
          codeFocused.set(true);
          props.onFocus?.();
        }}
        onBlur={() => codeFocused.set(false)}
        onChange={(e) => props.onUpdate({ ...props.block, code: e.value })}
        class="w-full"
      />
      <View class="absolute top-1.5 right-1.5 z-10 flex-row items-center gap-1 rounded-md border border-line bg-page px-1.5 py-0.5 opacity-0 shadow-float group-hover:opacity-100 focus-within:opacity-100">
        <Menu
          placement="bottom"
          align="end"
          offset={4}
          popupClass={menuPopupClass}
          popupStartingClass={popupTransition("opacity-0")}
          popupEndingClass={popupTransition("opacity-0")}
          trigger={
            <View role="button" testID={`doc-code-lang-${props.block.id}`} class="rounded-xs px-1.5 py-0.5 hover:bg-hover">
              <Text class="font-mono text-2xs text-muted">{props.block.language || "plaintext"}</Text>
            </View>
          }
        >
          <Each of={CODE_LANGUAGES} key={(lang) => lang}>
            {(lang) => (
              <MenuItem onSelect={() => props.onUpdate({ ...props.block, language: lang() })} class={menuRowClass}>
                <Text class="min-w-0 flex-1 font-mono text-xs text-ink">{lang()}</Text>
                <If when={(props.block.language || "plaintext") === lang()}>
                  <Icon name="check" size={12} tone="accent" />
                </If>
              </MenuItem>
            )}
          </Each>
        </Menu>
        <IconButton
          icon={copied() ? "check" : "copy"}
          size={12}
          label={t("web.base.rich.copy")}
          onClick={copyCode}
          testid={`doc-code-copy-${props.block.id}`}
        />
      </View>
    </View>
  );
}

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

  const makeColResizePan = (getColIdx: () => number) => {
    let baseWidths: readonly number[] | undefined;
    return PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onMoveShouldSetPanResponder: () => true,
      onPanResponderTerminationRequest: () => false,
      onPanResponderGrant: () => {
        const colIdx = getColIdx();
        baseWidths = [...untracked(displayedColWidths)];
        activeColResizeIdx.set(colIdx);
      },
      onPanResponderMove: (_e, g) => {
        if (!baseWidths) return;
        const colIdx = getColIdx();
        draftWidths.set(computeTableDraggedColumnWidths(baseWidths, colIdx, g.dx, untracked(containerWidth)));
      },
      onPanResponderRelease: () => {
        baseWidths = undefined;
        activeColResizeIdx.set(undefined);
        const pending = untracked(draftWidths);
        draftWidths.set(undefined);
        suppressNextCellFocus = true;
        queueMicrotask(() => {
          suppressNextCellFocus = false;
        });
        if (pending) commitWidths(pending);
      },
      onPanResponderTerminate: () => {
        baseWidths = undefined;
        activeColResizeIdx.set(undefined);
        draftWidths.set(undefined);
      },
    });
  };

  const makeRowResizePan = (getVisualRowIdx: () => number) => {
    let baseHeights: readonly number[] | undefined;
    return PanResponder.create({
      onStartShouldSetPanResponder: () => true,
      onMoveShouldSetPanResponder: () => true,
      onPanResponderTerminationRequest: () => false,
      onPanResponderGrant: () => {
        const visualRowIdx = getVisualRowIdx();
        baseHeights = snapshotRowHeights();
        activeRowResizeIdx.set(visualRowIdx);
      },
      onPanResponderMove: (_e, g) => {
        if (!baseHeights) return;
        const visualRowIdx = getVisualRowIdx();
        const base = baseHeights[visualRowIdx] ?? DEFAULT_TABLE_ROW_HEIGHT;
        const nextHeight = Math.max(MIN_TABLE_ROW_HEIGHT, Math.round(base + g.dy));
        draftRowHeights.set(baseHeights.map((h, idx) => (idx === visualRowIdx ? nextHeight : h)));
      },
      onPanResponderRelease: () => {
        baseHeights = undefined;
        activeRowResizeIdx.set(undefined);
        const pending = untracked(draftRowHeights);
        draftRowHeights.set(undefined);
        suppressNextCellFocus = true;
        queueMicrotask(() => {
          suppressNextCellFocus = false;
        });
        if (pending) commitRowHeights(pending);
      },
      onPanResponderTerminate: () => {
        baseHeights = undefined;
        activeRowResizeIdx.set(undefined);
        draftRowHeights.set(undefined);
      },
    });
  };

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
                          <MenuItem
                            testID={`doc-table-align-${props.block.id}-${colIdx()}`}
                            onSelect={() => props.onUpdate(cycleTableAlignment(props.block, colIdx()))}
                            class={menuRowClass}
                          >
                            <Icon name="indent" size={12} tone="muted" />
                            <Text class="min-w-0 flex-1 text-xs text-ink">{t("web.note.doc.tableAlign")}</Text>
                          </MenuItem>
                          <MenuItem
                            testID={`doc-table-ins-col-left-${props.block.id}-${colIdx()}`}
                            onSelect={() => props.onUpdate(insertTableColumnAt(props.block, colIdx()))}
                            class={menuRowClass}
                          >
                            <Icon name="add" size={12} tone="muted" />
                            <Text class="min-w-0 flex-1 text-xs text-ink">{stripLeadingPlus(t("web.note.doc.addCol"))}</Text>
                          </MenuItem>
                          <MenuItem
                            testID={`doc-table-ins-col-${props.block.id}-${colIdx()}`}
                            onSelect={() => props.onUpdate(insertTableColumnAt(props.block, colIdx() + 1))}
                            class={menuRowClass}
                          >
                            <Icon name="add" size={12} tone="muted" />
                            <Text class="min-w-0 flex-1 text-xs text-ink">{t("web.note.doc.tableInsertColAfter")}</Text>
                          </MenuItem>
                          <If when={colIdx() > 0}>
                            <MenuItem
                              testID={`doc-table-col-left-${props.block.id}-${colIdx()}`}
                              onSelect={() => props.onUpdate(moveTableColumn(props.block, colIdx(), colIdx() - 1))}
                              class={menuRowClass}
                            >
                              <Icon name="previous" size={12} tone="muted" />
                              <Text class="min-w-0 flex-1 text-xs text-ink">{t("web.note.doc.tableMoveColLeft")}</Text>
                            </MenuItem>
                          </If>
                          <If when={colIdx() < props.block.headers.length - 1}>
                            <MenuItem
                              testID={`doc-table-col-right-${props.block.id}-${colIdx()}`}
                              onSelect={() => props.onUpdate(moveTableColumn(props.block, colIdx(), colIdx() + 1))}
                              class={menuRowClass}
                            >
                              <Icon name="next" size={12} tone="muted" />
                              <Text class="min-w-0 flex-1 text-xs text-ink">{t("web.note.doc.tableMoveColRight")}</Text>
                            </MenuItem>
                          </If>
                          <MenuItem onSelect={() => setColumnWidth(colIdx(), colWidthOf(colIdx()) + 48)} class={menuRowClass}>
                            <Icon name="enlarge" size={12} tone="muted" />
                            <Text class="min-w-0 flex-1 text-xs text-ink">+48px</Text>
                          </MenuItem>
                          <MenuItem onSelect={() => setColumnWidth(colIdx(), colWidthOf(colIdx()) - 48)} class={menuRowClass}>
                            <Icon name="minus" size={12} tone="muted" />
                            <Text class="min-w-0 flex-1 text-xs text-ink">-48px</Text>
                          </MenuItem>
                          <If when={props.block.headers.length > 1}>
                            <MenuSeparator class="my-1 h-px bg-line" />
                            <MenuItem
                              testID={`doc-table-del-col-${props.block.id}-${colIdx()}`}
                              onSelect={() => props.onUpdate(removeTableColumn(props.block, colIdx()))}
                              class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-bad-soft focus:bg-bad-soft"
                            >
                              <Icon name="delete" size={12} tone="berry" />
                              <Text class="min-w-0 flex-1 text-xs text-berry">{t("web.note.doc.tableDeleteCol")}</Text>
                            </MenuItem>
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
                                <MenuItem
                                  testID={`doc-table-ins-row-above-${props.block.id}-${rowIdx()}`}
                                  onSelect={() => {
                                    props.onUpdate(insertTableRowAt(props.block, rowIdx()));
                                    focusCell(rowIdx(), colIdx());
                                  }}
                                  class={menuRowClass}
                                >
                                  <Icon name="add" size={12} tone="muted" />
                                  <Text class="min-w-0 flex-1 text-xs text-ink">{stripLeadingPlus(t("web.note.doc.addRow"))}</Text>
                                </MenuItem>
                                <MenuItem
                                  testID={`doc-table-ins-row-${props.block.id}-${rowIdx()}`}
                                  onSelect={() => {
                                    const targetRow = rowIdx() + 1;
                                    props.onUpdate(insertTableRowAt(props.block, targetRow));
                                    focusCell(targetRow, colIdx());
                                  }}
                                  class={menuRowClass}
                                >
                                  <Icon name="add" size={12} tone="muted" />
                                  <Text class="min-w-0 flex-1 text-xs text-ink">{t("web.note.doc.tableInsertRowBelow")}</Text>
                                </MenuItem>
                                <If when={rowIdx() > 0}>
                                  <MenuItem
                                    testID={`doc-table-row-up-${props.block.id}-${rowIdx()}`}
                                    onSelect={() => props.onUpdate(moveTableRow(props.block, rowIdx(), rowIdx() - 1))}
                                    class={menuRowClass}
                                  >
                                    <Icon name="moveUp" size={12} tone="muted" />
                                    <Text class="min-w-0 flex-1 text-xs text-ink">{t("web.note.doc.moveUp")}</Text>
                                  </MenuItem>
                                </If>
                                <If when={rowIdx() < props.block.rows.length - 1}>
                                  <MenuItem
                                    testID={`doc-table-row-down-${props.block.id}-${rowIdx()}`}
                                    onSelect={() => props.onUpdate(moveTableRow(props.block, rowIdx(), rowIdx() + 1))}
                                    class={menuRowClass}
                                  >
                                    <Icon name="moveDown" size={12} tone="muted" />
                                    <Text class="min-w-0 flex-1 text-xs text-ink">{t("web.note.doc.moveDown")}</Text>
                                  </MenuItem>
                                </If>
                                <If when={props.block.rows.length > 1}>
                                  <MenuItem
                                    testID={`doc-table-del-row-${props.block.id}-${rowIdx()}`}
                                    onSelect={() => props.onUpdate(removeTableRow(props.block, rowIdx()))}
                                    class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-bad-soft focus:bg-bad-soft"
                                  >
                                    <Icon name="delete" size={12} tone="berry" />
                                    <Text class="min-w-0 flex-1 text-xs text-berry">{t("web.note.doc.tableDeleteRow")}</Text>
                                  </MenuItem>
                                </If>
                                <MenuSeparator class="my-1 h-px bg-line" />
                                <MenuItem
                                  testID={`doc-table-cell-align-${props.block.id}-${rowIdx()}-${colIdx()}`}
                                  onSelect={() => props.onUpdate(cycleTableAlignment(props.block, colIdx()))}
                                  class={menuRowClass}
                                >
                                  <Icon name="indent" size={12} tone="muted" />
                                  <Text class="min-w-0 flex-1 text-xs text-ink">{t("web.note.doc.tableAlign")}</Text>
                                </MenuItem>
                                <MenuItem
                                  testID={`doc-table-cell-ins-col-${props.block.id}-${rowIdx()}-${colIdx()}`}
                                  onSelect={() => props.onUpdate(insertTableColumnAt(props.block, colIdx() + 1))}
                                  class={menuRowClass}
                                >
                                  <Icon name="add" size={12} tone="muted" />
                                  <Text class="min-w-0 flex-1 text-xs text-ink">{t("web.note.doc.tableInsertColAfter")}</Text>
                                </MenuItem>
                                <If when={props.block.headers.length > 1}>
                                  <MenuItem
                                    testID={`doc-table-cell-del-col-${props.block.id}-${rowIdx()}-${colIdx()}`}
                                    onSelect={() => props.onUpdate(removeTableColumn(props.block, colIdx()))}
                                    class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-bad-soft focus:bg-bad-soft"
                                  >
                                    <Icon name="delete" size={12} tone="berry" />
                                    <Text class="min-w-0 flex-1 text-xs text-berry">{t("web.note.doc.tableDeleteCol")}</Text>
                                  </MenuItem>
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

function domainOf(rawUrl: string): string {
  const m = /^https?:\/\/([^/?#]+)/iu.exec(rawUrl.trim());
  return m?.[1] ?? rawUrl;
}

export function BookmarkBlockView(props: { readonly block: BookmarkBlockData; readonly onUpdate: (next: DocBlock) => void }) {
  const host = useDesignHost();
  const inspectorOpen = signal(false);

  const upgradeToEmbed = () => {
    const raw = props.block.url.trim();
    if (!raw) return;
    props.onUpdate({
      id: props.block.id,
      type: "embed",
      url: raw,
      mode: "card",
      ...(props.block.title || props.block.description
        ? {
            meta: {
              provider: "web",
              canonicalUrl: raw,
              ...(props.block.title ? { title: props.block.title } : {}),
              ...(props.block.description ? { description: props.block.description } : {}),
              siteName: domainOf(raw),
            },
          }
        : {}),
    });
  };

  return (
    <LinkCard
      testID={`doc-bookmark-${props.block.id}`}
      pressTestID={`doc-bookmark-open-${props.block.id}`}
      title={props.block.title || props.block.url || t("web.note.doc.bookmarkEdit")}
      domain={props.block.url.trim() ? domainOf(props.block.url) : undefined}
      description={props.block.description}
      onOpen={() => {
        if (props.block.url.trim()) {
          void host.openExternal(props.block.url);
        } else {
          inspectorOpen.set(true);
        }
      }}
      actions={
        <>
          <If when={props.block.url.trim().length > 0}>
            <Button size="compact" tone="quiet" testID={`doc-bookmark-upgrade-${props.block.id}`} onPress={upgradeToEmbed}>
              {t("web.note.embed.upgradeCard")}
            </Button>
            <IconButton
              icon="open"
              size={12}
              label={t("web.note.doc.bookmarkOpen")}
              onClick={() => void host.openExternal(props.block.url)}
              testid={`doc-bookmark-ext-${props.block.id}`}
            />
          </If>
          <Popover
            open={inspectorOpen()}
            onOpenChange={(e) => inspectorOpen.set(e.open)}
            placement="bottom"
            align="end"
            offset={6}
            popupClass="w-80 gap-2 rounded-lg border border-line bg-elevated p-3 shadow-float"
            trigger={
              <View
                role="button"
                testID={`doc-bookmark-edit-${props.block.id}`}
                accessibilityLabel={t("web.note.doc.bookmarkEdit")}
                tooltip={<Bubble text={t("web.note.doc.bookmarkEdit")} />}
                class="rounded-xs p-1 hover:bg-hover"
              >
                <Icon name="edit" size={13} tone="muted" />
              </View>
            }
          >
            <TextInput
              testID={`doc-bookmark-url-${props.block.id}`}
              value={props.block.url}
              placeholder="https://..."
              onInput={(v) => props.onUpdate({ ...props.block, url: v })}
            />
            <TextInput
              testID={`doc-bookmark-title-${props.block.id}`}
              value={props.block.title ?? ""}
              placeholder={t("web.note.doc.titleOptional")}
              onInput={(v) => props.onUpdate({ ...props.block, title: v || undefined })}
            />
            <TextInput
              testID={`doc-bookmark-desc-${props.block.id}`}
              value={props.block.description ?? ""}
              placeholder={t("web.note.doc.descOptional")}
              onInput={(v) => props.onUpdate({ ...props.block, description: v || undefined })}
            />
          </Popover>
        </>
      }
    />
  );
}

export function TocBlockView(props: {
  readonly block: TocBlockData;
  readonly allBlocks: readonly DocBlock[];
  readonly onUpdate: (next: TocBlockData) => void;
  readonly onScrollToBlock?: ((blockId: string) => void) | undefined;
  readonly outlineShown?: boolean | undefined;
}) {
  const maxLevel = () => props.block.maxLevel ?? 3;
  const entries = computed(() => extractTocEntries(props.allBlocks, maxLevel()));
  // Beside the outline rail the same headings would show twice; folded until asked for.
  const opened = signal(false);
  const folded = () => props.outlineShown === true && !opened();

  return (
    <View testID={`doc-toc-${props.block.id}`} class="group relative min-w-0 gap-1.5 border-l-2 border-line py-1 pl-3">
      <View class="relative min-h-6 flex-row items-center pr-24">
        <View
          role="button"
          testID={`doc-toc-fold-${props.block.id}`}
          accessibilityState={{ expanded: !folded() }}
          onPress={() => opened.set(folded())}
          class="flex-row items-center gap-1 rounded-xs px-0.5 hover:bg-hover"
        >
          <If when={props.outlineShown === true}>
            <Icon name={folded() ? "expand" : "choose"} size={10} tone="faint" />
          </If>
          <Text class="text-2xs font-semibold text-faint">{t("web.note.doc.tocTitle")}</Text>
        </View>
        <View class="absolute top-0 right-0 flex-row items-center gap-1 opacity-0 group-hover:opacity-100 focus-within:opacity-100">
          <Each of={[1, 2, 3] as const} key={(lvl) => String(lvl)}>
            {(lvl) => (
              <View
                role="button"
                testID={`doc-toc-level-${lvl()}-${props.block.id}`}
                onPress={() => props.onUpdate({ ...props.block, maxLevel: lvl() })}
                class={`rounded-xs px-1.5 py-0.5 ${maxLevel() === lvl() ? "bg-selected" : "hover:bg-hover"}`}
              >
                <Text class={`font-mono text-2xs ${maxLevel() === lvl() ? "font-semibold text-ink" : "text-faint"}`}>{`H${lvl()}`}</Text>
              </View>
            )}
          </Each>
        </View>
      </View>
      <If when={!folded()}>
        <If when={entries().length > 0} else={<Text class="text-xs text-faint">{t("web.note.doc.tocEmpty")}</Text>}>
          <View class="gap-0.5">
            <Each of={entries()} key={(entry) => entry.blockId}>
              {(entry) => (
                <View
                  role="button"
                  testID={`doc-toc-entry-${entry().blockId}`}
                  onPress={() => props.onScrollToBlock?.(entry().blockId)}
                  class="rounded-sm py-0.5 pr-2 hover:bg-hover"
                  style={{ paddingLeft: 4 + Math.max(0, entry().level - 1) * 14 }}
                >
                  <Text class={`truncate text-xs ${entry().level === 1 ? "font-medium text-ink" : "text-muted"}`}>{entry().text}</Text>
                </View>
              )}
            </Each>
          </View>
        </If>
      </If>
    </View>
  );
}

export { MathBlockView } from "./MathBlockView";

const MIN_COLUMN_WIDTH_PX = 160;
// Wide enough for the next column's children to hang their drag handles in it, as the page's own gutter does.
const SPLITTER_WIDTH_PX = 32;
const STACK_BREAKPOINT_PX = 640;

function ColumnPaneBox(props: {
  readonly testId: string;
  readonly class: string;
  readonly style: StyleProp<ViewStyle> | undefined;
  readonly onLayout: (bounds: { readonly x: number; readonly y: number; readonly width: number; readonly height: number }) => void;
  readonly children: JSX.Element;
}) {
  let paneRef: ViewRef | undefined;
  useVdpNode({
    testId: untracked(() => props.testId),
    role: "region",
    getRef: () => paneRef,
  });
  return (
    <View
      ref={(el) => {
        paneRef = el;
      }}
      testID={props.testId}
      onLayout={(e) => props.onLayout({ x: e.bounds.origin.x, y: e.bounds.origin.y, width: e.bounds.size.width, height: e.bounds.size.height })}
      style={props.style}
      class={props.class}
    >
      {props.children}
    </View>
  );
}

export function ColumnsBlockView(props: {
  readonly block: ColumnsBlockData;
  readonly dropColumnId?: string | undefined;
  readonly onUpdate: (next: ColumnsBlockData) => void;
  readonly onRemoveColumn?: ((colIdx: number) => void) | undefined;
  readonly onUnstack?: (() => void) | undefined;
  readonly onColumnLayout?:
    | ((columnId: string, bounds: { readonly x: number; readonly y: number; readonly width: number; readonly height: number }) => void)
    | undefined;
  readonly renderChildren: (children: () => readonly DocBlock[]) => JSX.Element;
}) {
  const containerWidth = signal(0);
  const activeSplit = signal<{ readonly colIdx: number; readonly startX: number; readonly baseRatios: readonly number[] } | undefined>(undefined);
  const draftRatios = signal<readonly number[] | undefined>(undefined);
  const hoveredSplitter = signal<number | undefined>(undefined);

  const columns = computed(() => columnsOf(props.block));
  const isStacked = computed(() => containerWidth() > 0 && containerWidth() < STACK_BREAKPOINT_PX);
  const effectiveRatios = computed(() => draftRatios() ?? columnRatios(props.block));

  const finishSplitDrag = () => {
    const pending = untracked(draftRatios);
    activeSplit.set(undefined);
    draftRatios.set(undefined);
    if (pending) {
      props.onUpdate(updateColumnWidthRatios(props.block, pending));
    }
  };

  return (
    <View
      testID={`doc-columns-${props.block.id}`}
      onLayout={(e) => {
        const w = e.bounds.size.width;
        if (Math.abs(w - untracked(containerWidth)) > 1) {
          containerWidth.set(w);
        }
      }}
      onMouseMove={(e) => {
        const drag = untracked(activeSplit);
        if (!drag) return;
        if (!e.pressedButton) {
          finishSplitDrag();
          return;
        }
        const cols = columns();
        const avail = Math.max(cols.length * MIN_COLUMN_WIDTH_PX, untracked(containerWidth) - (cols.length - 1) * SPLITTER_WIDTH_PX);
        const ratioSum = drag.baseRatios.reduce((acc, r) => acc + r, 0);
        const total = ratioSum > 0 ? ratioSum : cols.length;
        const leftBase = drag.baseRatios[drag.colIdx] ?? 1;
        const rightBase = drag.baseRatios[drag.colIdx + 1] ?? 1;
        const pairPx = (avail * (leftBase + rightBase)) / total;
        const deltaX = e.pagePosition.x - drag.startX;
        const minPx = Math.min(MIN_COLUMN_WIDTH_PX, pairPx / 2);
        const nextLeftPx = Math.max(minPx, Math.min(pairPx - minPx, (avail * leftBase) / total + deltaX));
        const nextRightPx = Math.max(minPx, pairPx - nextLeftPx);
        const pairRatioSum = leftBase + rightBase;
        const nextLeftRatio = (nextLeftPx / pairPx) * pairRatioSum;
        const nextRightRatio = (nextRightPx / pairPx) * pairRatioSum;
        draftRatios.set(
          drag.baseRatios.map((r, idx) => {
            if (idx === drag.colIdx) return nextLeftRatio;
            if (idx === drag.colIdx + 1) return nextRightRatio;
            return r;
          }),
        );
      }}
      onMouseUp={finishSplitDrag}
      onMouseLeave={finishSplitDrag}
      class="group/cols relative min-w-0 py-1"
    >
      {/* Floating controls: an invisible row in the flow would leave a blank band above every column block. */}
      <View class="absolute -top-6 right-0 z-10 flex-row items-center gap-1 rounded-md border border-line bg-elevated px-1 py-0.5 opacity-0 shadow-float group-hover/cols:opacity-100 focus-within:opacity-100">
        <Each of={[2, 3, 4] as const} key={(n) => `cols-${n}`}>
          {(n) => (
            <View
              role="button"
              testID={`doc-columns-count-${n()}-${props.block.id}`}
              onPress={() => props.onUpdate(setColumnsCount(props.block, n()))}
              class={`rounded-xs px-1.5 py-0.5 ${columns().length === n() ? "bg-selected" : "hover:bg-hover"}`}
            >
              <Text class={`font-mono text-2xs ${columns().length === n() ? "font-semibold text-accent" : "text-faint"}`}>{`${n()}c`}</Text>
            </View>
          )}
        </Each>
        <If when={columns().length === 2}>
          <View
            role="button"
            testID={`doc-columns-preset-1-2-${props.block.id}`}
            onPress={() => props.onUpdate(setColumnsRatioPreset(props.block, [1, 2]))}
            class="rounded-xs px-1.5 py-0.5 hover:bg-hover"
          >
            <Text class="font-mono text-2xs text-faint">1:2</Text>
          </View>
          <View
            role="button"
            testID={`doc-columns-preset-2-1-${props.block.id}`}
            onPress={() => props.onUpdate(setColumnsRatioPreset(props.block, [2, 1]))}
            class="rounded-xs px-1.5 py-0.5 hover:bg-hover"
          >
            <Text class="font-mono text-2xs text-faint">2:1</Text>
          </View>
        </If>
        <If when={columns().length === 3}>
          <View
            role="button"
            testID={`doc-columns-preset-1-2-1-${props.block.id}`}
            onPress={() => props.onUpdate(setColumnsRatioPreset(props.block, [1, 2, 1]))}
            class="rounded-xs px-1.5 py-0.5 hover:bg-hover"
          >
            <Text class="font-mono text-2xs text-faint">1:2:1</Text>
          </View>
        </If>
        <View
          role="button"
          testID={`doc-columns-equalize-${props.block.id}`}
          onPress={() => props.onUpdate(resetColumnsRatio(props.block))}
          class="rounded-xs px-1.5 py-0.5 hover:bg-hover"
        >
          <Text class="text-2xs text-faint">{t("web.note.doc.columnsResetRatio")}</Text>
        </View>
        <If when={props.onUnstack !== undefined}>
          <View
            role="button"
            testID={`doc-columns-unstack-${props.block.id}`}
            onPress={() => props.onUnstack?.()}
            class="rounded-xs px-1.5 py-0.5 hover:bg-hover"
          >
            <Text class="text-2xs text-muted">{t("web.note.doc.columnsUnstack")}</Text>
          </View>
        </If>
      </View>

      <View class={isStacked() ? "min-w-0 flex-col gap-3" : "min-w-0 flex-row items-start gap-0"}>
        <Each of={columns()} key={(col) => col.id}>
          {(col, colIdx) => {
            const ratio = () => effectiveRatios()[colIdx()] ?? 1;
            const isDropTarget = () => props.dropColumnId === col().id;
            const isSplitterActive = () => activeSplit()?.colIdx === colIdx() || hoveredSplitter() === colIdx();
            const paneStyle = () => {
              if (isStacked()) return undefined;
              const avail = Math.max(320, containerWidth() - (columns().length - 1) * SPLITTER_WIDTH_PX);
              const perColMin = containerWidth() > 0 ? Math.min(MIN_COLUMN_WIDTH_PX, Math.floor(avail / columns().length)) : 0;
              return { flexGrow: ratio(), flexShrink: 1, flexBasis: 0, minWidth: perColMin };
            };
            return (
              <>
                <ColumnPaneBox
                  testId={`doc-column-pane-${props.block.id}-${colIdx()}`}
                  onLayout={(bounds) => props.onColumnLayout?.(col().id, bounds)}
                  style={paneStyle()}
                  class={`group/colpane relative min-w-0 gap-0 rounded-md py-0.5 ${isDropTarget() ? "border border-accent bg-selected" : "border border-transparent"}`}
                >
                  <View class="absolute top-0 right-0 z-10 flex-row items-center gap-0.5 opacity-0 group-hover/colpane:opacity-100 focus-within:opacity-100">
                    <Menu
                      placement="bottom"
                      align="end"
                      offset={4}
                      popupClass={menuPopupClass}
                      popupStartingClass={popupTransition("opacity-0")}
                      popupEndingClass={popupTransition("opacity-0")}
                      trigger={
                        <View
                          testID={`doc-column-menu-${props.block.id}-${colIdx()}`}
                          accessibilityLabel={t("web.note.page.more")}
                          class="size-5 items-center justify-center rounded-xs hover:bg-hover"
                        >
                          <Icon name="more" size={11} tone="faint" />
                        </View>
                      }
                    >
                      <If when={columns().length < 4}>
                        <MenuItem
                          testID={`doc-column-insert-left-${props.block.id}-${colIdx()}`}
                          onSelect={() => props.onUpdate(insertColumnAt(props.block, colIdx()))}
                          class={menuRowClass}
                        >
                          <Icon name="add" size={12} tone="muted" />
                          <Text class="min-w-0 flex-1 text-xs text-ink">{t("web.note.doc.columnsInsertLeft")}</Text>
                        </MenuItem>
                        <MenuItem
                          testID={`doc-column-insert-right-${props.block.id}-${colIdx()}`}
                          onSelect={() => props.onUpdate(insertColumnAt(props.block, colIdx() + 1))}
                          class={menuRowClass}
                        >
                          <Icon name="add" size={12} tone="muted" />
                          <Text class="min-w-0 flex-1 text-xs text-ink">{t("web.note.doc.columnsInsertRight")}</Text>
                        </MenuItem>
                      </If>
                      <MenuItem
                        testID={`doc-column-reset-ratio-${props.block.id}-${colIdx()}`}
                        onSelect={() => props.onUpdate(resetColumnsRatio(props.block))}
                        class={menuRowClass}
                      >
                        <Icon name="refresh" size={12} tone="muted" />
                        <Text class="min-w-0 flex-1 text-xs text-ink">{t("web.note.doc.columnsResetRatio")}</Text>
                      </MenuItem>
                      <If when={props.onRemoveColumn !== undefined}>
                        <MenuSeparator class="my-1 h-px bg-line" />
                        <MenuItem
                          testID={`doc-column-remove-${props.block.id}-${colIdx()}`}
                          onSelect={() => props.onRemoveColumn?.(colIdx())}
                          class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-bad-soft focus:bg-bad-soft"
                        >
                          <Icon name="delete" size={12} tone="berry" />
                          <Text class="min-w-0 flex-1 text-xs text-berry">{t("web.note.doc.columnsRemoveCol")}</Text>
                        </MenuItem>
                      </If>
                    </Menu>
                  </View>
                  {props.renderChildren(() => col().children ?? [])}
                  <If when={(col().children ?? []).length === 0}>
                    <Button
                      size="compact"
                      tone="quiet"
                      icon="add"
                      testID={`doc-column-add-${props.block.id}-${colIdx()}`}
                      onPress={() => {
                        const colId = col().id;
                        const nextCols = columns().map((c) =>
                          c.id === colId ? { ...c, children: [...(c.children ?? []), { id: makeBlockId(), type: "prose" as const, text: "" }] } : c,
                        );
                        props.onUpdate({ ...props.block, children: nextCols });
                      }}
                    >
                      {t("web.note.doc.addBlock")}
                    </Button>
                  </If>
                </ColumnPaneBox>

                <If when={!isStacked() && colIdx() < columns().length - 1}>
                  <View
                    testID={`doc-column-splitter-${props.block.id}-${colIdx()}`}
                    onMouseEnter={() => hoveredSplitter.set(colIdx())}
                    onMouseLeave={() => {
                      if (untracked(hoveredSplitter) === colIdx()) hoveredSplitter.set(undefined);
                    }}
                    onPressDown={(e) => {
                      if (e.clickCount >= 2) {
                        activeSplit.set(undefined);
                        draftRatios.set(undefined);
                        props.onUpdate(resetColumnsRatio(props.block));
                        return;
                      }
                      activeSplit.set({
                        colIdx: colIdx(),
                        startX: e.pagePosition.x,
                        baseRatios: columnRatios(props.block),
                      });
                    }}
                    class="w-8 shrink-0 self-stretch items-center justify-center"
                  >
                    <View
                      class={`h-full w-px ${
                        activeSplit()?.colIdx === colIdx() ? "bg-accent" : isSplitterActive() ? "bg-line-strong" : "bg-transparent group-hover/cols:bg-line"
                      }`}
                    />
                  </View>
                </If>
              </>
            );
          }}
        </Each>
      </View>
    </View>
  );
}

export function PageBreakBlockView(props: {
  readonly block: PageBreakBlockData;
  readonly slideIndex: number;
  readonly onUpdate: (next: PageBreakBlockData) => void;
}) {
  return (
    <View testID={`doc-page-break-${props.block.id}`} class="my-2 min-w-0 gap-1.5 border-t border-dashed border-line-strong pt-3">
      <View class="min-w-0 flex-row items-start gap-2">
        <View class="mt-0.5 shrink-0 rounded-sm bg-side px-1.5 py-0.5">
          <Text class="text-2xs font-semibold text-accent">{t("web.note.doc.slideLabel", { n: props.slideIndex })}</Text>
        </View>
        <Input
          testID={`doc-page-break-title-${props.block.id}`}
          value={props.block.title ?? ""}
          placeholder={t("web.note.doc.slideTitlePlaceholder")}
          multiline
          scrollbar={false}
          submitBehavior="submit"
          onChange={(e) => props.onUpdate({ ...props.block, title: e.value || undefined })}
          class="min-w-0 flex-1 bg-transparent px-1 py-0 text-xs font-medium text-ink placeholder:text-faint"
        />
      </View>
      <If when={props.block.speakerNotes !== undefined}>
        <Input
          testID={`doc-page-break-notes-${props.block.id}`}
          value={props.block.speakerNotes ?? ""}
          placeholder={t("web.note.doc.speakerNotesPlaceholder")}
          multiline
          scrollbar={false}
          submitBehavior="submit"
          onChange={(e) => props.onUpdate({ ...props.block, speakerNotes: e.value || undefined })}
          class="min-w-0 w-full bg-transparent px-1 py-0.5 text-xs text-muted placeholder:text-faint"
        />
      </If>
    </View>
  );
}

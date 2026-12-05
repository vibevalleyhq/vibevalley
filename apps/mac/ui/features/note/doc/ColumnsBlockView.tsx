import { computed, signal, Text, untracked, View, type JSX, type StyleProp, type ViewRef, type ViewStyle } from "nsh";
import { MenuSeparator } from "nsh/base";

import { t } from "@vibevalley/i18n";
import { type DocBlock } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Icon } from "../../../design/Icon";
import { Menu } from "../../../design/Menu";
import { motionClass, popupTransition } from "../../../design/motion";
import { useVdpNode } from "../../../infra/vdpProbe";
import {
  columnRatios,
  columnsOf,
  insertColumnAt,
  makeBlockId,
  resetColumnsRatio,
  setColumnsCount,
  setColumnsRatioPreset,
  updateColumnWidthRatios,
} from "./docOps";
import { DocMenuItem } from "./inlineSlash";

type ColumnsBlockData = Extract<DocBlock, { type: "columns" }>;

const menuPopupClass = `min-w-44 gap-0.5 rounded-lg border border-line-strong bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`;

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
                        <DocMenuItem
                          testID={`doc-column-insert-left-${props.block.id}-${colIdx()}`}
                          icon="add"
                          iconSize={12}
                          label={t("web.note.doc.columnsInsertLeft")}
                          onSelect={() => props.onUpdate(insertColumnAt(props.block, colIdx()))}
                        />
                        <DocMenuItem
                          testID={`doc-column-insert-right-${props.block.id}-${colIdx()}`}
                          icon="add"
                          iconSize={12}
                          label={t("web.note.doc.columnsInsertRight")}
                          onSelect={() => props.onUpdate(insertColumnAt(props.block, colIdx() + 1))}
                        />
                      </If>
                      <DocMenuItem
                        testID={`doc-column-reset-ratio-${props.block.id}-${colIdx()}`}
                        icon="refresh"
                        iconSize={12}
                        label={t("web.note.doc.columnsResetRatio")}
                        onSelect={() => props.onUpdate(resetColumnsRatio(props.block))}
                      />
                      <If when={props.onRemoveColumn !== undefined}>
                        <MenuSeparator class="my-1 h-px bg-line" />
                        <DocMenuItem
                          testID={`doc-column-remove-${props.block.id}-${colIdx()}`}
                          icon="delete"
                          iconSize={12}
                          danger
                          label={t("web.note.doc.columnsRemoveCol")}
                          onSelect={() => props.onRemoveColumn?.(colIdx())}
                        />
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

import { computed, effect, PanResponder, Scroll, Text, untracked, View, type ViewRef } from "nsh";
import { MenuSeparator } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { DocBlock } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Icon } from "../../../design/Icon";
import { Region } from "../../../design/layout";
import { Menu } from "../../../design/Menu";
import { motionClass, popupTransition } from "../../../design/motion";
import { Keyed } from "../../../infra/base/dom";
import { ready, useAgents } from "../../../infra/query";
import { useVdpNode } from "../../../infra/vdpProbe";
import { filterRemotePresences } from "../PresenceBadges";
import { isOwnSuggestionAuthor, suggestionAuthorName } from "../suggestionAuthor";
import { suggestionDiffLines } from "../suggestionDiff";
import { childIndentClass, isCardLikeBlock, outerBlockSpacingClass } from "./blockEditorShared";
import {
  addTableColumn,
  addTableRow,
  type BlockSuggestionDiff,
  type BlockType,
  columnsOf,
  extractBlockTitle,
  findBlockById,
  isTurnIntoActive,
  makeBlockId,
  moveBlockToDropTarget,
  resetColumnsRatio,
  setColumnsCount,
  slashCommandLabel,
  TURN_INTO_OPTIONS,
  turnBlockInto,
} from "./docOps";
import { DocMenuItem } from "./inlineSlash";
import { RichInlineBlockBridgeContext, type RichInlineBlockBridge } from "./RichInlineField";

export type { BlockEditorProbeSnapshot, BlockEditorTelemetryPatch, FocusRequest } from "./blockEditorShared";

import { BlockDocContext, useBlockDocContext, type BlockItemProps } from "./blockDocContext";
export { BlockDocContext, type BlockItemProps };

const menuPopupClass = `min-w-52 gap-0.5 rounded-lg border border-line-strong bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`;
const BLOCK_TYPES_WITH_OPTIONS: ReadonlySet<BlockType> = new Set(["heading", "quote", "toggle", "columns", "kpi", "pageBreak", "table"]);

import { laysOutOwnChildren, renderBlockContent, renderChildBlocks } from "./BlockContentRenderer";
import {
  activeMediaDragId,
  activeMediaDropPreview,
  arrangeMediaBlocksSideBySide,
  dropTargetRefs,
  hitMediaDropTarget,
  MAX_MEDIA_ROW_COLUMNS,
  measuredDropBoxes,
  type MediaDropSide,
  refreshDropBoxes,
} from "./mediaDropLayout";
export { arrangeMediaBlocksSideBySide };

function gutterTopClass(block: DocBlock, compact: boolean): string {
  // A column's first child hangs its handles where the columns block's own would sit, so those move up beside its floating controls.
  if (block.type === "columns") return "-top-6";
  if (block.type === "todo" || block.type === "bulleted" || block.type === "numbered") {
    return compact ? "top-1" : "top-0.5";
  }
  if (block.type === "prose") {
    return compact ? "top-2" : "top-1.5";
  }
  if (block.type === "heading") {
    if (block.level === 1) return compact ? "top-3" : "top-2.5";
    if (block.level === 2) return compact ? "top-2.5" : "top-2";
    return compact ? "top-2" : "top-1.5";
  }
  return compact ? "top-2.5" : "top-2";
}

export function BlockItem(props: BlockItemProps) {
  const ctx = useBlockDocContext();
  const agentsQuery = useAgents();
  const diffOf = (sug: BlockSuggestionDiff) => suggestionDiffLines(sug.beforeText, sug.afterText, sug.isDelete);
  const rootEmbedded = () => props.embedded === true && (props.depth ?? 0) === 0;
  const compact = () => (props.depth ?? 0) > 0 || ctx.compactGutter();
  // Toggle and column children start on their parent's text edge; their handles hang in the parent's indent.
  const nested = () => (props.depth ?? 0) > 0;
  const compactLine = () => props.block.type === "todo" || props.block.type === "bulleted" || props.block.type === "numbered";
  const childCount = () => (laysOutOwnChildren(props.block.type) ? 0 : (props.block.children ?? []).length);
  const childrenCollapsed = () => props.block.collapsed === true;
  const setChildrenCollapsed = (collapsed: boolean) => {
    const { collapsed: _was, ...rest } = props.block;
    ctx.onUpdateBlock(props.block.id, collapsed ? { ...rest, collapsed: true } : rest);
  };
  const blockPresences = () => filterRemotePresences(ctx.presences() ?? []).filter((p) => p.nodeId === props.block.id || p.selector === props.block.id);
  const isFocusedBlock = () => ctx.focusedBlockId() === props.block.id;
  const isSelectedSubtle = () => !isCardLikeBlock(props.block.type) && (ctx.highlightedBlockId() === props.block.id || blockPresences().length > 0);
  const stripLeadingPlus = (label: string): string => label.replace(/^\+\s*/u, "");

  const isDropKind = (kind: "before" | "after" | "column-left" | "column-right") => {
    const dt = ctx.dropTarget();
    return dt?.kind === kind && dt.targetBlockId === props.block.id;
  };
  const dropBefore = () => isDropKind("before");
  const dropAfter = () => isDropKind("after");
  const dropColLeft = () => isDropKind("column-left");
  const dropColRight = () => isDropKind("column-right");
  const canSideDropMedia = computed(() => {
    const draggedId = activeMediaDragId();
    if (!draggedId || draggedId === props.block.id) return false;
    if (props.block.type === "media") return true;
    if (props.block.type === "columns") {
      const remainingCols = columnsOf(props.block).filter((col) => (col.children ?? []).some((cb) => cb.id !== draggedId));
      return remainingCols.length > 0 && remainingCols.length < MAX_MEDIA_ROW_COLUMNS;
    }
    return false;
  });
  const previewSide = () => {
    const p = activeMediaDropPreview();
    return p?.targetId === props.block.id ? p.side : undefined;
  };
  const dropZoneLeftOffsetClass = () => (rootEmbedded() || nested() ? "left-0" : compact() ? "left-7" : "left-9");

  const applyMediaDropCommit = (draggedId: string, targetBlock: DocBlock, side: MediaDropSide) => {
    const curBlocks = untracked(ctx.allBlocks);
    if (side === "before" || side === "after") {
      const nextBlocks = moveBlockToDropTarget(curBlocks, draggedId, { kind: side, targetBlockId: targetBlock.id });
      if (ctx.onReplaceDoc) {
        ctx.onReplaceDoc(nextBlocks);
        return;
      }
      const draggedBlock = findBlockById(curBlocks, draggedId);
      if (!draggedBlock) return;
      ctx.onDeleteBlock(draggedId);
      if (side === "before" && ctx.onInsertBefore) {
        ctx.onInsertBefore(targetBlock.id, draggedBlock);
      } else {
        ctx.onInsertAfter(targetBlock.id, draggedBlock);
      }
      return;
    }
    const nextBlocks = arrangeMediaBlocksSideBySide(curBlocks, draggedId, targetBlock.id, side);
    if (ctx.onReplaceDoc) {
      ctx.onReplaceDoc(nextBlocks);
      return;
    }
    const hostsTarget = (b: DocBlock) => b.type === "columns" && columnsOf(b).some((c) => (c.children ?? []).some((cb) => cb.id === targetBlock.id));
    const existingHost = curBlocks.find(hostsTarget);
    const updatedTarget = targetBlock.type === "columns" ? findBlockById(nextBlocks, targetBlock.id) : nextBlocks.find(hostsTarget);
    ctx.onDeleteBlock(draggedId);
    if (updatedTarget && updatedTarget.type === "columns") {
      const updateTargetId = targetBlock.type === "columns" ? targetBlock.id : (existingHost?.id ?? targetBlock.id);
      ctx.onUpdateBlock(updateTargetId, updatedTarget);
    }
  };

  const handleMediaSideDrop = (side: "left" | "right") => {
    const draggedId = untracked(activeMediaDragId);
    activeMediaDragId.set(undefined);
    activeMediaDropPreview.set(undefined);
    const targetBlock = untracked(() => props.block);
    if (!draggedId || draggedId === targetBlock.id) return;
    const parentHandlesSide =
      ctx.onReplaceDoc === undefined &&
      targetBlock.type !== "columns" &&
      untracked(() => ctx.dropTarget()?.kind === "column-left" || ctx.dropTarget()?.kind === "column-right");
    if (parentHandlesSide) return;
    if (ctx.onReplaceDoc === undefined) {
      queueMicrotask(() => applyMediaDropCommit(draggedId, targetBlock, side));
      return;
    }
    applyMediaDropCommit(draggedId, targetBlock, side);
  };

  const hasRemoteCaret = computed(() => blockPresences().length > 0);
  const inlineBridge: RichInlineBlockBridge = {
    getGapFromPrevBlockBottom: () => ctx.getGapFromPrevBlockBottom(props.block.id),
    onPasteMarkdownBlocks: ctx.onPasteMarkdownBlocks,
    onRegisterCaretResolver: ctx.onRegisterCaretResolver,
    hasRemoteCaret: () => hasRemoteCaret(),
    onExtendSelection: ctx.onExtendSelection,
    onUndoFallback: ctx.onUndoFallback,
    onRedoFallback: ctx.onRedoFallback,
    onIndent: ctx.onIndentBlock,
    onPopupOpen: ctx.onPopupOpen,
  };

  let blockRef: ViewRef | undefined;
  let childrenRef: ViewRef | undefined;
  useVdpNode({
    testId: `doc-block-${props.block.id}`,
    role: "group",
    getRef: () => blockRef,
  });
  useVdpNode({
    testId: `doc-children-${props.block.id}`,
    role: "list",
    getRef: () => childrenRef,
  });

  effect(() => {
    const id = props.block.id;
    const getter = () => blockRef;
    dropTargetRefs.set(id, getter);
    return () => {
      if (dropTargetRefs.get(id) === getter) {
        dropTargetRefs.delete(id);
        measuredDropBoxes.delete(id);
      }
    };
  });

  const mediaDragPan = PanResponder.create({
    onStartShouldSetPanResponder: () => false,
    onMoveShouldSetPanResponder: (e, g) =>
      untracked(() => props.block.type === "media") && e.modifiers?.shift !== true && (Math.abs(g.dx) > 4 || Math.abs(g.dy) > 4),
    onPanResponderGrant: () => {
      const id = untracked(() => props.block.id);
      activeMediaDragId.set(id);
      activeMediaDropPreview.set(undefined);
      refreshDropBoxes();
    },
    onPanResponderMove: (_e, g) => {
      const id = untracked(() => props.block.id);
      const curBlocks = untracked(ctx.allBlocks);
      const hit = hitMediaDropTarget(id, g.moveX, g.moveY, curBlocks);
      const prev = untracked(activeMediaDropPreview);
      if (prev?.targetId !== hit?.targetId || prev?.side !== hit?.side) {
        activeMediaDropPreview.set(hit);
      }
    },
    onPanResponderRelease: (_e, g) => {
      const id = untracked(() => props.block.id);
      const curBlocks = untracked(ctx.allBlocks);
      const hit = hitMediaDropTarget(id, g.moveX, g.moveY, curBlocks) ?? untracked(activeMediaDropPreview);
      activeMediaDragId.set(undefined);
      activeMediaDropPreview.set(undefined);
      if (!hit) return;
      const targetBlock = findBlockById(curBlocks, hit.targetId);
      if (!targetBlock) return;
      if (ctx.onReplaceDoc === undefined) {
        queueMicrotask(() => applyMediaDropCommit(id, targetBlock, hit.side));
        return;
      }
      applyMediaDropCommit(id, targetBlock, hit.side);
    },
    onPanResponderTerminate: () => {
      activeMediaDragId.set(undefined);
      activeMediaDropPreview.set(undefined);
    },
  });

  return (
    <View
      ref={(el) => {
        blockRef = el;
      }}
      testID={`doc-block-${props.block.id}`}
      onMouseUp={() => {
        if (untracked(activeMediaDragId) !== undefined) {
          activeMediaDragId.set(undefined);
          activeMediaDropPreview.set(undefined);
        }
      }}
      onLayout={(e) => {
        if (props.block.type === "media" || props.block.type === "columns") {
          void blockRef?.measure().then(
            (m) => {
              if (m) {
                measuredDropBoxes.set(props.block.id, {
                  x: m.pagePosition.x,
                  y: m.pagePosition.y,
                  width: m.bounds.size.width,
                  height: m.bounds.size.height,
                });
              }
            },
            () => {},
          );
        }
        ctx.onBlockLayout(props.block.id, {
          x: e.bounds.origin.x,
          y: e.bounds.origin.y,
          width: e.bounds.size.width,
          height: e.bounds.size.height,
        });
      }}
      class={`group relative flex-row items-start rounded-md pr-1 ${compactLine() ? "py-0" : "py-0.5"} ${
        rootEmbedded() || nested() ? "pl-0" : compact() ? "pl-7" : "pl-11"
      } ${outerBlockSpacingClass(props.block, props.prevBlock)} ${ctx.isSelected(props.block.id) ? "bg-selected/70" : ""}`}
    >
      <If when={dropBefore() || previewSide() === "before"}>
        <View testID={`doc-drop-guide-${props.block.id}-before`} class="pointer-events-none absolute top-0 right-1 left-9 z-30 h-0.5 rounded-full bg-accent" />
      </If>
      <If when={dropAfter() || previewSide() === "after"}>
        <View
          testID={`doc-drop-guide-${props.block.id}-after`}
          class="pointer-events-none absolute right-1 bottom-0 left-9 z-30 h-0.5 rounded-full bg-accent"
        />
      </If>
      <If when={dropColLeft() || previewSide() === "left"}>
        <View
          testID={`doc-drop-zone-${props.block.id}-left`}
          class={`pointer-events-none absolute top-0 bottom-0 ${dropZoneLeftOffsetClass()} z-30 w-6 items-center justify-center rounded-l-md border-l-2 border-accent bg-selected`}
        />
      </If>
      <If when={dropColRight() || previewSide() === "right"}>
        <View
          testID={`doc-drop-zone-${props.block.id}-right`}
          class="pointer-events-none absolute top-0 right-0 bottom-0 z-30 w-6 items-center justify-center rounded-r-md border-r-2 border-accent bg-selected"
        />
      </If>
      <If when={canSideDropMedia()}>
        <View
          testID={`doc-media-drop-left-${props.block.id}`}
          accessibilityLabel={t("web.note.doc.columnsDropHere")}
          onMouseEnter={() => activeMediaDropPreview.set({ targetId: props.block.id, side: "left" })}
          onMouseMove={() => activeMediaDropPreview.set({ targetId: props.block.id, side: "left" })}
          onMouseLeave={() => {
            const p = untracked(activeMediaDropPreview);
            if (p?.targetId === props.block.id && p.side === "left") activeMediaDropPreview.set(undefined);
          }}
          onMouseUp={() => handleMediaSideDrop("left")}
          class={`absolute top-0 bottom-0 ${dropZoneLeftOffsetClass()} z-30 w-10`}
        />
        <View
          testID={`doc-media-drop-right-${props.block.id}`}
          accessibilityLabel={t("web.note.doc.columnsDropHere")}
          onMouseEnter={() => activeMediaDropPreview.set({ targetId: props.block.id, side: "right" })}
          onMouseMove={() => activeMediaDropPreview.set({ targetId: props.block.id, side: "right" })}
          onMouseLeave={() => {
            const p = untracked(activeMediaDropPreview);
            if (p?.targetId === props.block.id && p.side === "right") activeMediaDropPreview.set(undefined);
          }}
          onMouseUp={() => handleMediaSideDrop("right")}
          class="absolute top-0 right-0 bottom-0 z-30 w-10"
        />
      </If>

      <View
        class={`absolute flex-row items-center justify-end gap-0.5 ${isFocusedBlock() ? "opacity-100" : "opacity-0 group-hover:opacity-100 focus-within:opacity-100"} ${gutterTopClass(
          props.block,
          compact(),
        )} ${rootEmbedded() ? "-left-10 w-9 pr-0.5" : nested() ? "-left-7 w-7 pr-0.5" : compact() ? "left-0 w-7 pr-0.5" : "left-0.5 w-10"}`}
      >
        <View
          {...mediaDragPan.panHandlers}
          role="button"
          testID={`doc-drag-handle-${props.block.id}`}
          accessibilityLabel={t("web.note.doc.columnsDropHere")}
          onPressDown={(e) => {
            if (e.modifiers?.shift !== true && props.block.type === "media") {
              activeMediaDragId.set(props.block.id);
              activeMediaDropPreview.set(undefined);
            }
            ctx.onStartDragBlock(props.block.id, e.pagePosition, e.modifiers?.shift === true);
          }}
          onPress={(e) => {
            if (e.modifiers?.shift) {
              ctx.onSelectBlockPress(props.block.id, true);
            }
          }}
          class={`${compact() ? "h-4 w-3.5" : "h-5 w-4"} shrink-0 items-center justify-center rounded-xs hover:bg-hover`}
        >
          <View class="gap-0.5">
            <View class="flex-row gap-0.5">
              <View class="size-0.5 rounded-full bg-muted" />
              <View class="size-0.5 rounded-full bg-muted" />
            </View>
            <View class="flex-row gap-0.5">
              <View class="size-0.5 rounded-full bg-muted" />
              <View class="size-0.5 rounded-full bg-muted" />
            </View>
            <View class="flex-row gap-0.5">
              <View class="size-0.5 rounded-full bg-muted" />
              <View class="size-0.5 rounded-full bg-muted" />
            </View>
          </View>
        </View>
        <Menu
          placement="bottom"
          align="start"
          offset={4}
          popupClass={menuPopupClass}
          popupStartingClass={popupTransition("opacity-0")}
          popupEndingClass={popupTransition("opacity-0")}
          trigger={
            <View
              testID={`doc-gutter-menu-${props.block.id}`}
              accessibilityLabel={t("web.note.page.more")}
              class={`${compact() ? "size-4" : "size-5"} shrink-0 items-center justify-center rounded-xs hover:bg-hover focus-visible:outline-2 focus-visible:outline-focus aria-expanded:bg-selected aria-expanded:opacity-100`}
            >
              <Icon name="more" size={12} tone="muted" />
            </View>
          }
        >
          <Scroll class="max-h-96" contentClass="gap-0.5">
            <Text class="px-2 pt-0.5 pb-0.5 text-2xs font-semibold text-faint">{t("web.note.doc.groupInsert")}</Text>
            <If when={ctx.onInsertBefore !== undefined}>
              <DocMenuItem
                testID={`doc-menu-insert-before-${props.block.id}`}
                icon="add"
                label={t("web.note.doc.insertBefore")}
                onSelect={() => ctx.onInsertBefore?.(props.block.id, { id: makeBlockId(), type: "prose", text: "" })}
              />
            </If>
            <DocMenuItem
              testID={`doc-menu-insert-after-${props.block.id}`}
              icon="add"
              label={t("web.note.doc.insertAfter")}
              onSelect={() => ctx.onInsertAfter(props.block.id, { id: makeBlockId(), type: "prose", text: "" })}
            />
            <If when={childCount() > 0}>
              <DocMenuItem
                testID={`doc-menu-fold-${props.block.id}`}
                icon={childrenCollapsed() ? "next" : "choose"}
                label={childrenCollapsed() ? t("web.note.doc.expandChildren") : t("web.note.doc.collapseChildren")}
                onSelect={() => setChildrenCollapsed(!childrenCollapsed())}
              />
            </If>
            <MenuSeparator class="my-1 h-px bg-line" />
            <If when={BLOCK_TYPES_WITH_OPTIONS.has(props.block.type)}>
              <Text class="px-2 pt-0.5 pb-0.5 text-2xs font-semibold text-faint">{t("web.note.doc.groupBlockOptions")}</Text>
              <If when={props.block.type === "heading"}>
                <Each of={[1, 2, 3] as const} key={(lv) => `h${lv}`}>
                  {(lv) => (
                    <DocMenuItem
                      testID={`doc-menu-heading-${lv()}-${props.block.id}`}
                      icon="edit"
                      label={`H${lv()}`}
                      onSelect={() => {
                        if (props.block.type === "heading") ctx.onUpdateBlock(props.block.id, { ...props.block, level: lv() });
                      }}
                    />
                  )}
                </Each>
              </If>
              <If when={props.block.type === "quote"}>
                <DocMenuItem
                  testID={`doc-quote-attr-toggle-${props.block.id}`}
                  icon="reply"
                  label={t("web.note.doc.attributionPlaceholder")}
                  onSelect={() => {
                    if (props.block.type === "quote") {
                      ctx.onUpdateBlock(props.block.id, { ...props.block, attribution: props.block.attribution === undefined ? "" : undefined });
                    }
                  }}
                />
              </If>
              <If when={props.block.type === "toggle"}>
                <DocMenuItem
                  testID={`doc-toggle-add-child-${props.block.id}`}
                  icon="add"
                  label={t("web.note.doc.addBlock")}
                  onSelect={() => {
                    if (props.block.type === "toggle") {
                      ctx.onUpdateBlock(props.block.id, {
                        ...props.block,
                        collapsed: false,
                        children: [...(props.block.children ?? []), { id: makeBlockId(), type: "prose", text: "" }],
                      });
                    }
                  }}
                />
              </If>
              <If when={props.block.type === "columns"}>
                <Each of={[2, 3, 4] as const} key={(n) => `menu-cols-${n}`}>
                  {(n) => (
                    <DocMenuItem
                      testID={`doc-columns-${n()}-${props.block.id}`}
                      icon="sidebar"
                      label={t("web.note.doc.columnsCount", { n: n() })}
                      onSelect={() => {
                        if (props.block.type === "columns") ctx.onUpdateBlock(props.block.id, setColumnsCount(props.block, n()));
                      }}
                    />
                  )}
                </Each>
                <DocMenuItem
                  testID={`doc-columns-menu-reset-${props.block.id}`}
                  icon="refresh"
                  label={t("web.note.doc.columnsResetRatio")}
                  onSelect={() => {
                    if (props.block.type === "columns") ctx.onUpdateBlock(props.block.id, resetColumnsRatio(props.block));
                  }}
                />
                <DocMenuItem
                  testID={`doc-columns-menu-unstack-${props.block.id}`}
                  icon="indent"
                  label={t("web.note.doc.columnsUnstack")}
                  onSelect={() => ctx.onUnstackColumns(props.block.id)}
                />
              </If>
              <If when={props.block.type === "kpi"}>
                <DocMenuItem
                  testID={`doc-kpi-add-${props.block.id}`}
                  icon="add"
                  label={t("web.note.doc.add")}
                  onSelect={() => {
                    if (props.block.type === "kpi") {
                      ctx.onUpdateBlock(props.block.id, {
                        ...props.block,
                        items: [...props.block.items, { label: t("web.note.doc.slash.kpi.label"), value: "0", tone: "ok" }],
                      });
                    }
                  }}
                />
              </If>
              <If when={props.block.type === "pageBreak"}>
                <DocMenuItem
                  testID={`doc-page-break-notes-toggle-${props.block.id}`}
                  icon="notes"
                  label={t("web.note.doc.speakerNotesPlaceholder")}
                  onSelect={() => {
                    if (props.block.type === "pageBreak") {
                      ctx.onUpdateBlock(props.block.id, { ...props.block, speakerNotes: props.block.speakerNotes === undefined ? "" : undefined });
                    }
                  }}
                />
              </If>
              <If when={props.block.type === "table"}>
                <DocMenuItem
                  testID={`doc-table-add-row-${props.block.id}`}
                  icon="add"
                  label={stripLeadingPlus(t("web.note.doc.addRow"))}
                  onSelect={() => {
                    if (props.block.type === "table") ctx.onUpdateBlock(props.block.id, addTableRow(props.block));
                  }}
                />
                <DocMenuItem
                  testID={`doc-table-add-col-${props.block.id}`}
                  icon="add"
                  label={stripLeadingPlus(t("web.note.doc.addCol"))}
                  onSelect={() => {
                    if (props.block.type === "table") ctx.onUpdateBlock(props.block.id, addTableColumn(props.block));
                  }}
                />
              </If>
              <MenuSeparator class="my-1 h-px bg-line" />
            </If>
            <Text class="px-2 pt-0.5 pb-0.5 text-2xs font-semibold text-faint">{t("web.note.doc.turnInto")}</Text>
            <Each of={TURN_INTO_OPTIONS} key={(opt) => opt.key}>
              {(opt) => (
                <DocMenuItem
                  testID={`doc-turn-into-${opt().key}-${props.block.id}`}
                  icon={opt().icon}
                  label={slashCommandLabel(opt().key)}
                  checked={isTurnIntoActive(props.block, opt())}
                  onSelect={() => ctx.onUpdateBlock(props.block.id, turnBlockInto(props.block, opt().type, { headingLevel: opt().headingLevel }))}
                />
              )}
            </Each>
            <MenuSeparator class="my-1 h-px bg-line" />
            <Text class="px-2 pt-0.5 pb-0.5 text-2xs font-semibold text-faint">{t("web.note.doc.groupActions")}</Text>
            <DocMenuItem
              testID={`doc-menu-up-${props.block.id}`}
              icon="moveUp"
              label={t("web.note.doc.moveUp")}
              onSelect={() => ctx.onMoveBlock(props.block.id, "up")}
            />
            <DocMenuItem
              testID={`doc-menu-down-${props.block.id}`}
              icon="moveDown"
              label={t("web.note.doc.moveDown")}
              onSelect={() => ctx.onMoveBlock(props.block.id, "down")}
            />
            <DocMenuItem
              testID={`doc-menu-dup-${props.block.id}`}
              icon="copy"
              label={t("web.note.doc.duplicate")}
              onSelect={() => ctx.onDuplicateBlock(props.block.id)}
            />
            <If when={ctx.hasCreateIssueFromBlock()}>
              <DocMenuItem
                testID={`doc-menu-issue-${props.block.id}`}
                icon="issues"
                iconTone="accent"
                label={t("web.note.doc.convertToIssue")}
                onSelect={() => {
                  void ctx.onCreateIssueFromBlock(extractBlockTitle(props.block), props.block.id);
                }}
              />
            </If>
            <MenuSeparator class="my-1 h-px bg-line" />
            <DocMenuItem
              testID={`doc-menu-delete-${props.block.id}`}
              icon="delete"
              danger
              label={t("web.note.page.delete")}
              onSelect={() => ctx.onDeleteBlock(props.block.id)}
            />
          </Scroll>
        </Menu>
      </View>

      <View class={`min-w-0 flex-1 rounded-sm ${isSelectedSubtle() ? "bg-hover" : ""}`}>
        <RichInlineBlockBridgeContext.Provider value={inlineBridge}>
          <Keyed key={props.block.type}>
            {() =>
              renderBlockContent(
                untracked(() => props.block.type),
                props,
                ctx,
                BlockItem,
              )
            }
          </Keyed>
        </RichInlineBlockBridgeContext.Provider>
        <If when={childCount() > 0}>
          <If
            when={!childrenCollapsed()}
            else={
              <View
                role="button"
                testID={`doc-children-hidden-${props.block.id}`}
                onPress={() => setChildrenCollapsed(false)}
                class={`self-start ${childIndentClass}`}
              >
                <Text class="text-xs leading-5 text-faint hover:text-muted">{t("web.note.doc.hiddenChildren", { n: childCount() })}</Text>
              </View>
            }
          >
            <View
              ref={(el) => {
                childrenRef = el;
              }}
              testID={`doc-children-${props.block.id}`}
              onLayout={(e) =>
                ctx.onBlockLayout(`${props.block.id}:children`, {
                  x: e.bounds.origin.x,
                  y: e.bounds.origin.y,
                  width: e.bounds.size.width,
                  height: e.bounds.size.height,
                })
              }
              class={`min-w-0 gap-0 ${childIndentClass}`}
            >
              {renderChildBlocks(
                BlockItem,
                () => props.block.children ?? [],
                () => props.depth ?? 0,
              )}
            </View>
          </If>
        </If>
        <If when={ctx.suggestionFor(props.block.id)}>
          {(sug) => (
            // A Region reads its test id once: remount the card when the block's suggestion is replaced in place.
            <Keyed key={sug().suggestion.id}>
              {() => (
                <Region
                  testID={`doc-block-suggestion-${sug().suggestion.id}`}
                  class="mt-1 gap-1.5 rounded-md border border-line bg-elevated px-2.5 py-2 shadow-float"
                >
                  <View class="flex-row items-center justify-between gap-2">
                    <If
                      when={!isOwnSuggestionAuthor(sug().suggestion.author)}
                      else={
                        <View class="min-w-0 flex-row items-center gap-1.5">
                          <Icon name="diff" size={12} tone="muted" />
                          <Text testID={`doc-suggestion-label-${sug().suggestion.id}`} class="text-2xs font-semibold text-muted">
                            {t("web.note.doc.suggestionYours")}
                          </Text>
                        </View>
                      }
                    >
                      <View class="min-w-0 flex-row items-center gap-1.5">
                        <Icon name="diff" size={12} tone="warn-ink" />
                        <Text testID={`doc-suggestion-label-${sug().suggestion.id}`} class="text-2xs font-semibold text-warn-ink">
                          {t("web.note.doc.suggestionDiffLabel")}
                        </Text>
                        <Text class="truncate text-2xs text-muted">{suggestionAuthorName(sug().suggestion.author, ready(agentsQuery, []))}</Text>
                      </View>
                    </If>
                    <View class="shrink-0 flex-row items-center gap-1">
                      <Button
                        size="compact"
                        tone="quiet"
                        testID={`doc-suggestion-reject-${sug().suggestion.id}`}
                        onPress={() => ctx.onRejectSuggestion(sug().suggestion.id)}
                      >
                        {isOwnSuggestionAuthor(sug().suggestion.author) ? t("web.note.doc.suggestionWithdraw") : t("web.note.doc.suggestionReject")}
                      </Button>
                      <Button
                        size="compact"
                        tone="primary"
                        testID={`doc-suggestion-accept-${sug().suggestion.id}`}
                        onPress={() => ctx.onAcceptSuggestion(sug().suggestion.id)}
                      >
                        {t("web.note.doc.suggestionAccept")}
                      </Button>
                    </View>
                  </View>
                  {/* Before → after: red is the current text with the span that goes away, green the suggested text with the span that comes in. */}
                  <If
                    when={sug().isDelete || sug().beforeText !== sug().afterText}
                    else={<Text class="text-2xs text-muted">{t("web.note.doc.suggestionSameText")}</Text>}
                  >
                    <If when={diffOf(sug()).removed}>
                      {(line) => (
                        <Region
                          testID={`doc-suggestion-del-${sug().suggestion.id}`}
                          text={() => `${line().pre}${line().changed}${line().suf}`}
                          class="rounded-xs bg-bad-soft px-2 py-0.5"
                        >
                          <Text class="text-xs text-muted">
                            {line().pre}
                            <Text class="font-semibold text-berry line-through">{line().changed}</Text>
                            {line().suf}
                          </Text>
                        </Region>
                      )}
                    </If>
                    <If when={diffOf(sug()).added}>
                      {(line) => (
                        <Region
                          testID={`doc-suggestion-add-${sug().suggestion.id}`}
                          text={() => `${line().pre}${line().changed}${line().suf}`}
                          class="rounded-xs bg-ok-soft px-2 py-0.5"
                        >
                          <Text class="text-xs text-muted">
                            {line().pre}
                            <Text class="font-semibold text-ok-ink underline">{line().changed}</Text>
                            {line().suf}
                          </Text>
                        </Region>
                      )}
                    </If>
                  </If>
                </Region>
              )}
            </Keyed>
          )}
        </If>
      </View>
    </View>
  );
}

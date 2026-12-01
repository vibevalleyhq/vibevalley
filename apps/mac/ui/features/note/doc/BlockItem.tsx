import { computed, effect, PanResponder, Scroll, signal, Text, untracked, View, type JSX, type ViewRef } from "nsh";
import { MenuItem, MenuSeparator } from "nsh/base";

import { t } from "@vibevalley/i18n";
import type { DocBlock, Issue, IssueId, MediaAnnotation, Note, NoteId, NotePresence, SuggestionId } from "@vibevalley/protocol";

import { Button } from "../../../design/Button";
import { Icon } from "../../../design/Icon";
import { Region } from "../../../design/layout";
import type { Picture } from "../../../design/Lightbox";
import { Menu } from "../../../design/Menu";
import { motionClass, popupTransition } from "../../../design/motion";
import { Keyed } from "../../../infra/base/dom";
import { ready, useAgents } from "../../../infra/query";
import { docListOrdinals } from "../../../infra/rich";
import { useVdpNode } from "../../../infra/vdpProbe";
import { filterRemotePresences } from "../PresenceBadges";
import { isOwnSuggestionAuthor, suggestionAuthorName } from "../suggestionAuthor";
import { suggestionDiffLines } from "../suggestionDiff";
import { HostedBaseEmbed } from "./baseEmbedHost";
import {
  type RegisterCaretResolver,
  type BlockEditorTelemetryPatch,
  type FocusRequest,
  childIndentClass,
  isCardLikeBlock,
  outerBlockSpacingClass,
} from "./blockEditorShared";
import {
  addTableColumn,
  addTableRow,
  type BlockDropTarget,
  type BlockFocusTarget,
  type BlockSuggestionDiff,
  type BlockType,
  columnsOf,
  deleteBlockById,
  extractBlockTitle,
  findBlockById,
  isTurnIntoActive,
  makeBlockId,
  moveBlockToDropTarget,
  replaceBlockById,
  resetColumnsRatio,
  setColumnsCount,
  slashCommandLabel,
  TURN_INTO_OPTIONS,
  turnBlockInto,
} from "./docOps";
import { DollyMotionBlockView } from "./DollyMotionBlockView";
import {
  BaseEmbedBlockView,
  ChartBlockView,
  CompareBlockView,
  DiagramBlockView,
  IssueCardBlockView,
  IssueListBlockView,
  KpiBlockView,
  MediaBlockView,
  PreviewBlockView,
} from "./EmbedBlocks";
import { HeadingBlockView, TodoBlockView } from "./HeadingTodoBlocks";
import { ListItemBlockView, QuoteBlockView } from "./ListQuoteBlocks";
import type { DocAnnotationIndex, DocAnnotationRef } from "./mediaAnnotationModel";
import { ProseBlockView } from "./ProseBlockView";
import { RichEmbedBlockView } from "./RichEmbedBlockView";
import { RichInlineBlockBridgeContext, type RichInlineBlockBridge } from "./RichInlineField";
import {
  BookmarkBlockView,
  CalloutBlockView,
  CodeBlockView,
  ColumnsBlockView,
  MathBlockView,
  PageBreakBlockView,
  TableBlockView,
  TocBlockView,
  ToggleBlockView,
} from "./StructuredBlocks";
import { SvgArtifactBlockView } from "./SvgArtifactBlockView";
import { WidgetBlockView } from "./WidgetBlockView";

export type { BlockEditorProbeSnapshot, BlockEditorTelemetryPatch, FocusRequest } from "./blockEditorShared";

interface BlockItemProps {
  readonly block: DocBlock;
  readonly prevBlock?: DocBlock | undefined;
  readonly allBlocks: readonly DocBlock[];
  readonly slideIndices: ReadonlyMap<string, number>;
  readonly note?: Note | undefined;
  readonly notes: readonly Note[];
  readonly issues: readonly Issue[];
  readonly focusedBlockId?: string | undefined;
  readonly focusRequest?: FocusRequest | undefined;
  readonly highlighted?: boolean | undefined;
  readonly selected?: boolean | undefined;
  readonly dropTarget?: BlockDropTarget | undefined;
  readonly blockSuggestion?: BlockSuggestionDiff | undefined;
  readonly presences?: readonly NotePresence[] | undefined;
  readonly depth?: number | undefined;
  /** This block's number in a numbered list among its siblings (`docListOrdinals`); 0 or absent when it has none. */
  readonly ordinal?: number | undefined;
  readonly embedded?: boolean | undefined;
  readonly compactGutter?: boolean | undefined;
  readonly isSelectedFn?: ((id: string) => boolean) | undefined;
  readonly suggestionForFn?: ((id: string) => BlockSuggestionDiff | undefined) | undefined;
  readonly getGapFromPrevBlockBottom?: ((blockId: string) => number) | undefined;
  readonly onFocusBlock?: ((id: string) => void) | undefined;
  readonly onRequestFocus?: ((target: BlockFocusTarget) => void) | undefined;
  readonly onFocusAdjacent?: ((id: string, dir: "prev" | "next") => void) | undefined;
  readonly onExtendSelection?: ((blockId: string, dir: "prev" | "next") => void) | undefined;
  readonly onSplitBlock?: ((id: string, selStart: number, selEnd: number) => void) | undefined;
  readonly onMergeBackward?: ((id: string) => void) | undefined;
  /** Enter in a list item or todo: the caret's text before and after, as inline Markdown. */
  readonly onSplitListItem?: ((id: string, beforeMarkdown: string, afterMarkdown: string) => void) | undefined;
  /** Tab nests `id` under the sibling above it; Shift-Tab (`outdent`) moves it out one level. */
  readonly onIndentBlock?: ((id: string, outdent: boolean) => void) | undefined;
  readonly onPopupOpen?: ((id: string, open: boolean) => void) | undefined;
  /** The opening H1 that repeats the note's title (`DocView.titleEchoBlockId`): drawn as one quiet line. */
  readonly titleEchoBlockId?: string | undefined;
  readonly onUpdateBlock: (id: string, next: DocBlock) => void;
  readonly onReplaceDoc?: ((nextBlocks: readonly DocBlock[]) => void) | undefined;
  readonly onInsertBefore?: ((beforeId: string, newBlock: DocBlock) => void) | undefined;
  readonly onInsertAfter: (afterId: string, newBlock: DocBlock) => void;
  readonly onMoveBlock: (id: string, direction: "up" | "down") => void;
  readonly onDuplicateBlock: (id: string) => void;
  readonly onDeleteBlock: (id: string) => void;
  readonly onPasteMarkdownBlocks?: ((blockId: string, blocks: readonly DocBlock[], beforeText: string, afterText: string) => void) | undefined;
  readonly onRegisterCaretResolver?: RegisterCaretResolver | undefined;
  readonly onUndoFallback?: (() => boolean) | undefined;
  readonly onRedoFallback?: (() => boolean) | undefined;
  readonly onStartDragBlock?: ((blockId: string, pagePosition: { readonly x: number; readonly y: number }, shiftKey: boolean) => void) | undefined;
  readonly onSelectBlockPress?: ((blockId: string, shiftKey: boolean) => void) | undefined;
  readonly onRemoveColumn?: ((columnsBlockId: string, colIdx: number) => void) | undefined;
  readonly onUnstackColumns?: ((columnsBlockId: string) => void) | undefined;
  readonly onBlockLayout?:
    | ((blockId: string, bounds: { readonly x: number; readonly y: number; readonly width: number; readonly height: number }) => void)
    | undefined;
  readonly onColumnLayout?:
    | ((columnId: string, bounds: { readonly x: number; readonly y: number; readonly width: number; readonly height: number }) => void)
    | undefined;
  readonly onAcceptSuggestion?: ((suggestionId: SuggestionId) => void) | undefined;
  readonly onRejectSuggestion?: ((suggestionId: SuggestionId) => void) | undefined;
  readonly onCreateIssueFromBlock?: ((title: string, blockId: string) => Promise<IssueId | undefined>) | undefined;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly onScrollToBlock?: ((blockId: string) => void) | undefined;
  /** The page's outline rail is showing, so an in-doc table of contents starts folded. */
  readonly outlineShown?: boolean | undefined;
  readonly onOpenLightbox?: ((pic: Picture) => void) | undefined;
  readonly onOpenMediaLightbox?: ((blockId: string) => void) | undefined;
  readonly annotationIndex?: DocAnnotationIndex | undefined;
  readonly selectedAnnotationId?: string | undefined;
  readonly highlightedBaseRowId?: string | undefined;
  readonly onSelectAnnotation?: ((blockId: string, annId: string | undefined, baseRowId?: string) => void) | undefined;
  readonly onJumpToBaseRow?: ((rowId: string, annId: string) => void) | undefined;
  readonly onSelectReviewRow?: ((rowId: string, ref?: DocAnnotationRef) => void) | undefined;
  readonly onCreateIssueFromAnnotation?: ((ann: MediaAnnotation, blockId: string) => Promise<IssueId | undefined>) | undefined;
  readonly onRequestAiImage?: ((afterBlockId: string) => void) | undefined;
  readonly onEditorTelemetry?: ((patch: BlockEditorTelemetryPatch) => void) | undefined;
}

const menuPopupClass = `min-w-52 gap-0.5 rounded-lg border border-line-strong bg-elevated p-1 shadow-float ${motionClass("transition-opacity duration-120 ease-out")}`;
import { menuRowClass } from "../../../design/MenuRow";
const BLOCK_TYPES_WITH_OPTIONS: ReadonlySet<BlockType> = new Set(["heading", "quote", "toggle", "columns", "kpi", "pageBreak", "table"]);

const MAX_MEDIA_ROW_COLUMNS = 4;
const activeMediaDragId = signal<string | undefined>(undefined);
type MediaDropSide = "left" | "right" | "before" | "after";
const activeMediaDropPreview = signal<{ readonly targetId: string; readonly side: MediaDropSide } | undefined>(undefined);

interface DropBox {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

const dropTargetRefs = new Map<string, () => ViewRef | undefined>();
const measuredDropBoxes = new Map<string, DropBox>();

function refreshDropBoxes(): void {
  for (const [id, getRef] of dropTargetRefs) {
    const ref = getRef();
    if (!ref) continue;
    void ref.measure().then(
      (m) => {
        if (m) {
          measuredDropBoxes.set(id, {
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
}

function hitMediaDropTarget(
  draggedId: string,
  pageX: number,
  pageY: number,
  blocks: readonly DocBlock[],
): { readonly targetId: string; readonly side: MediaDropSide } | undefined {
  let columnsMatch: { readonly targetId: string; readonly side: MediaDropSide } | undefined;
  let verticalFallback: { readonly targetId: string; readonly side: "before" | "after" } | undefined;
  for (const [targetId, box] of measuredDropBoxes) {
    if (targetId === draggedId) continue;
    if (pageY < box.y - 4 || pageY > box.y + box.height + 4) continue;
    if (pageX < box.x - 8 || pageX > box.x + box.width + 8) continue;
    const targetBlock = findBlockById(blocks, targetId);
    if (!targetBlock) continue;
    const edgeW = Math.max(36, Math.min(72, box.width * 0.28));
    const verticalSide: "before" | "after" = pageY < box.y + box.height / 2 ? "before" : "after";
    if (targetBlock.type === "media") {
      if (pageX >= box.x && pageX <= box.x + edgeW) return { targetId, side: "left" };
      if (pageX >= box.x + box.width - edgeW && pageX <= box.x + box.width + 8) return { targetId, side: "right" };
      return { targetId, side: verticalSide };
    }
    if (targetBlock.type === "columns") {
      const remainingCols = columnsOf(targetBlock).filter((col) => (col.children ?? []).some((cb) => cb.id !== draggedId));
      if (remainingCols.length > 0 && remainingCols.length < MAX_MEDIA_ROW_COLUMNS) {
        if (pageX >= box.x && pageX <= box.x + edgeW) columnsMatch = { targetId, side: "left" };
        else if (pageX >= box.x + box.width - edgeW && pageX <= box.x + box.width + 8) columnsMatch = { targetId, side: "right" };
      }
      if (pageY <= box.y + 8) verticalFallback ??= { targetId, side: "before" };
      else if (pageY >= box.y + box.height - 8) verticalFallback ??= { targetId, side: "after" };
      continue;
    }
    verticalFallback ??= { targetId, side: verticalSide };
  }
  return columnsMatch ?? verticalFallback;
}

function pruneMediaColumns(blocks: readonly DocBlock[]): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.type === "columns") {
      const cols = columnsOf(b);
      const nonEmpty = cols.filter((c) => (c.children ?? []).length > 0);
      if (nonEmpty.length === 0) continue;
      if (nonEmpty.length === 1 && nonEmpty[0] !== undefined) {
        out.push(...(nonEmpty[0].children ?? []));
        continue;
      }
      out.push(nonEmpty.length === cols.length ? b : { ...b, children: nonEmpty });
      continue;
    }
    if (b.children) {
      out.push({ ...b, children: pruneMediaColumns(b.children) });
      continue;
    }
    out.push(b);
  }
  return out;
}

export function arrangeMediaBlocksSideBySide(blocks: readonly DocBlock[], draggedId: string, targetId: string, side: "left" | "right"): DocBlock[] {
  if (draggedId === targetId) return [...blocks];
  const draggedBlock = findBlockById(blocks, draggedId);
  const targetBlock = findBlockById(blocks, targetId);
  if (!draggedBlock || !targetBlock || draggedBlock.type === "columns") return [...blocks];

  if (targetBlock.type === "columns") {
    const remainingCols = columnsOf(targetBlock)
      .map((col) => ({ ...col, children: (col.children ?? []).filter((cb) => cb.id !== draggedId) }))
      .filter((col) => col.children.length > 0);
    if (remainingCols.length === 0 || remainingCols.length >= MAX_MEDIA_ROW_COLUMNS) {
      return [...blocks];
    }
    const withoutDragged = deleteBlockById(blocks, draggedId);
    const newCol: DocBlock = { id: makeBlockId("col"), type: "column", children: [draggedBlock] };
    const nextCols = side === "left" ? [newCol, ...remainingCols] : [...remainingCols, newCol];
    const replaced = replaceBlockById(withoutDragged, targetBlock.id, () => ({
      ...targetBlock,
      children: nextCols,
    }));
    return pruneMediaColumns(replaced);
  }

  const moved = moveBlockToDropTarget(blocks, draggedId, {
    kind: side === "left" ? "column-left" : "column-right",
    targetBlockId: targetId,
  });
  return pruneMediaColumns(moved);
}

function renderNestedChild(child: () => DocBlock, props: BlockItemProps, prevChild: () => DocBlock | undefined, ordinal: () => number): JSX.Element {
  return (
    <BlockItem
      block={child()}
      prevBlock={prevChild()}
      ordinal={ordinal()}
      allBlocks={props.allBlocks}
      slideIndices={props.slideIndices}
      note={props.note}
      notes={props.notes}
      issues={props.issues}
      focusedBlockId={props.focusedBlockId}
      focusRequest={props.focusRequest}
      selected={props.isSelectedFn?.(child().id)}
      dropTarget={props.dropTarget}
      blockSuggestion={props.suggestionForFn?.(child().id)}
      presences={props.presences}
      depth={(props.depth ?? 0) + 1}
      embedded={false}
      compactGutter={props.compactGutter}
      isSelectedFn={props.isSelectedFn}
      suggestionForFn={props.suggestionForFn}
      getGapFromPrevBlockBottom={props.getGapFromPrevBlockBottom}
      onFocusBlock={props.onFocusBlock}
      onRequestFocus={props.onRequestFocus}
      onFocusAdjacent={props.onFocusAdjacent}
      onExtendSelection={props.onExtendSelection}
      onSplitBlock={props.onSplitBlock}
      onMergeBackward={props.onMergeBackward}
      onSplitListItem={props.onSplitListItem}
      onIndentBlock={props.onIndentBlock}
      onPopupOpen={props.onPopupOpen}
      onUpdateBlock={props.onUpdateBlock}
      onReplaceDoc={props.onReplaceDoc}
      onInsertBefore={props.onInsertBefore}
      onInsertAfter={props.onInsertAfter}
      onMoveBlock={props.onMoveBlock}
      onDuplicateBlock={props.onDuplicateBlock}
      onDeleteBlock={props.onDeleteBlock}
      onPasteMarkdownBlocks={props.onPasteMarkdownBlocks}
      onRegisterCaretResolver={props.onRegisterCaretResolver}
      onUndoFallback={props.onUndoFallback}
      onRedoFallback={props.onRedoFallback}
      onStartDragBlock={props.onStartDragBlock}
      onSelectBlockPress={props.onSelectBlockPress}
      onRemoveColumn={props.onRemoveColumn}
      onUnstackColumns={props.onUnstackColumns}
      onBlockLayout={props.onBlockLayout}
      onColumnLayout={props.onColumnLayout}
      onAcceptSuggestion={props.onAcceptSuggestion}
      onRejectSuggestion={props.onRejectSuggestion}
      onCreateIssueFromBlock={props.onCreateIssueFromBlock}
      onOpenNote={props.onOpenNote}
      onOpenIssue={props.onOpenIssue}
      onRequestAiImage={props.onRequestAiImage}
      onScrollToBlock={props.onScrollToBlock}
      outlineShown={props.outlineShown}
      onOpenLightbox={props.onOpenLightbox}
      onOpenMediaLightbox={props.onOpenMediaLightbox}
      annotationIndex={props.annotationIndex}
      selectedAnnotationId={props.selectedAnnotationId}
      highlightedBaseRowId={props.highlightedBaseRowId}
      onSelectAnnotation={props.onSelectAnnotation}
      onJumpToBaseRow={props.onJumpToBaseRow}
      onSelectReviewRow={props.onSelectReviewRow}
      onCreateIssueFromAnnotation={props.onCreateIssueFromAnnotation}
      onEditorTelemetry={props.onEditorTelemetry}
    />
  );
}

/** One sibling list of child blocks, each numbered among its siblings by Rust. */
function renderChildBlocks(children: () => readonly DocBlock[], props: BlockItemProps): JSX.Element {
  const ordinals = computed(() => docListOrdinals(children()));
  return (
    <Each of={children()} key={(child) => child.id}>
      {(child, idx) =>
        renderNestedChild(
          child,
          props,
          () => children()[idx() - 1],
          () => ordinals()[idx()] ?? 0,
        )
      }
    </Each>
  );
}

/** Toggles and column rows lay out their own `children`; every other block shows them indented below itself. */
function laysOutOwnChildren(type: BlockType): boolean {
  return type === "toggle" || type === "columns" || type === "column";
}

function renderBlockContent(blockType: BlockType, props: BlockItemProps): JSX.Element {
  switch (blockType) {
    case "prose":
      return (
        <If when={props.block.type === "prose" ? props.block : undefined}>
          {(b) => (
            <ProseBlockView
              block={b()}
              notes={props.notes}
              issues={props.issues}
              focused={props.focusedBlockId === b().id}
              focusRequest={props.focusRequest}
              onFocus={() => props.onFocusBlock?.(b().id)}
              onFocusAdjacent={(dir) => props.onFocusAdjacent?.(b().id, dir)}
              onSplit={props.onSplitBlock ? (s, e) => props.onSplitBlock?.(b().id, s, e) : undefined}
              onMergeBackward={props.onMergeBackward ? () => props.onMergeBackward?.(b().id) : undefined}
              onUpdate={(next) => props.onUpdateBlock(b().id, next)}
              onInsertAfter={(nb) => props.onInsertAfter(b().id, nb)}
              onDelete={() => props.onDeleteBlock(b().id)}
              onOpenNote={props.onOpenNote}
              onOpenIssue={props.onOpenIssue}
              onRequestAiImage={props.onRequestAiImage}
              onEditorTelemetry={props.onEditorTelemetry}
            />
          )}
        </If>
      );
    case "heading":
      return (
        <If when={props.block.type === "heading" ? props.block : undefined}>
          {(b) => (
            <HeadingBlockView
              block={b()}
              echoesTitle={props.titleEchoBlockId === b().id}
              notes={props.notes}
              issues={props.issues}
              focused={props.focusedBlockId === b().id}
              focusRequest={props.focusRequest}
              onFocus={() => props.onFocusBlock?.(b().id)}
              onFocusAdjacent={(dir) => props.onFocusAdjacent?.(b().id, dir)}
              onSplit={props.onSplitBlock ? (s, e) => props.onSplitBlock?.(b().id, s, e) : undefined}
              onMergeBackward={props.onMergeBackward ? () => props.onMergeBackward?.(b().id) : undefined}
              onUpdate={(next) => props.onUpdateBlock(b().id, next)}
              onReplace={(next) => props.onUpdateBlock(b().id, next)}
              onInsertAfter={(nb) => props.onInsertAfter(b().id, nb)}
              onOpenNote={props.onOpenNote}
              onOpenIssue={props.onOpenIssue}
              onEditorTelemetry={props.onEditorTelemetry}
            />
          )}
        </If>
      );
    case "bulleted":
    case "numbered":
      return (
        <If when={props.block.type === "bulleted" || props.block.type === "numbered" ? props.block : undefined}>
          {(b) => (
            <ListItemBlockView
              block={b()}
              ordinal={props.ordinal ?? 0}
              depth={props.depth ?? 0}
              notes={props.notes}
              issues={props.issues}
              focused={props.focusedBlockId === b().id}
              focusRequest={props.focusRequest}
              onFocus={() => props.onFocusBlock?.(b().id)}
              onFocusAdjacent={(dir) => props.onFocusAdjacent?.(b().id, dir)}
              onSplit={(before, after) => props.onSplitListItem?.(b().id, before, after)}
              onMergeBackward={props.onMergeBackward ? () => props.onMergeBackward?.(b().id) : undefined}
              onUpdate={(next) => props.onUpdateBlock(b().id, next)}
              onReplace={(next) => props.onUpdateBlock(b().id, next)}
              onInsertAfter={(nb) => props.onInsertAfter(b().id, nb)}
              onOpenNote={props.onOpenNote}
              onOpenIssue={props.onOpenIssue}
              onEditorTelemetry={props.onEditorTelemetry}
            />
          )}
        </If>
      );
    case "todo":
      return (
        <If when={props.block.type === "todo" ? props.block : undefined}>
          {(b) => (
            <TodoBlockView
              block={b()}
              notes={props.notes}
              issues={props.issues}
              focused={props.focusedBlockId === b().id}
              focusRequest={props.focusRequest}
              onFocus={() => props.onFocusBlock?.(b().id)}
              onFocusAdjacent={(dir) => props.onFocusAdjacent?.(b().id, dir)}
              onSplit={(before, after) => props.onSplitListItem?.(b().id, before, after)}
              onMergeBackward={props.onMergeBackward ? () => props.onMergeBackward?.(b().id) : undefined}
              onUpdate={(next) => props.onUpdateBlock(b().id, next)}
              onReplace={(next) => props.onUpdateBlock(b().id, next)}
              onInsertAfter={(nb) => props.onInsertAfter(b().id, nb)}
              onOpenNote={props.onOpenNote}
              onOpenIssue={props.onOpenIssue}
              onEditorTelemetry={props.onEditorTelemetry}
            />
          )}
        </If>
      );
    case "quote":
      return (
        <If when={props.block.type === "quote" ? props.block : undefined}>
          {(b) => (
            <QuoteBlockView
              block={b()}
              notes={props.notes}
              issues={props.issues}
              focused={props.focusedBlockId === b().id}
              focusRequest={props.focusRequest}
              onFocus={() => props.onFocusBlock?.(b().id)}
              onFocusAdjacent={(dir) => props.onFocusAdjacent?.(b().id, dir)}
              onMergeBackward={props.onMergeBackward ? () => props.onMergeBackward?.(b().id) : undefined}
              onUpdate={(next) => props.onUpdateBlock(b().id, next)}
              onReplace={(next) => props.onUpdateBlock(b().id, next)}
              onInsertAfter={(nb) => props.onInsertAfter(b().id, nb)}
              onOpenNote={props.onOpenNote}
              onOpenIssue={props.onOpenIssue}
              onEditorTelemetry={props.onEditorTelemetry}
            />
          )}
        </If>
      );
    case "divider":
      return (
        <View testID={`doc-divider-${props.block.id}`} class="py-3">
          <View class="h-px w-full bg-line" />
        </View>
      );
    case "toggle":
      return (
        <If when={props.block.type === "toggle" ? props.block : undefined}>
          {(b) => (
            <ToggleBlockView
              block={b()}
              notes={props.notes}
              issues={props.issues}
              focusRequest={props.focusRequest}
              onFocus={() => props.onFocusBlock?.(b().id)}
              onUpdate={(next) => props.onUpdateBlock(b().id, next)}
              onAddChild={() => {
                const child: DocBlock = { id: makeBlockId(), type: "prose", text: "" };
                props.onUpdateBlock(b().id, { ...b(), collapsed: false, children: [child, ...(b().children ?? [])] });
                props.onRequestFocus?.({ blockId: child.id, caret: "start" });
              }}
              onOpenNote={props.onOpenNote}
              onOpenIssue={props.onOpenIssue}
              renderChildren={(children) => renderChildBlocks(children, props)}
            />
          )}
        </If>
      );
    case "callout":
      return (
        <If when={props.block.type === "callout" ? props.block : undefined}>
          {(b) => (
            <CalloutBlockView
              block={b()}
              notes={props.notes}
              issues={props.issues}
              focused={props.focusedBlockId === b().id}
              focusRequest={props.focusRequest}
              onFocus={() => props.onFocusBlock?.(b().id)}
              onUpdate={(next) => props.onUpdateBlock(b().id, next)}
              onInsertAfter={(nb) => props.onInsertAfter(b().id, nb)}
              onOpenNote={props.onOpenNote}
              onOpenIssue={props.onOpenIssue}
            />
          )}
        </If>
      );
    case "code":
      return (
        <If when={props.block.type === "code" ? props.block : undefined}>
          {(b) => (
            <CodeBlockView
              block={b()}
              focusRequest={props.focusRequest}
              onFocus={() => props.onFocusBlock?.(b().id)}
              onUpdate={(next) => props.onUpdateBlock(b().id, next)}
            />
          )}
        </If>
      );
    case "table":
      return (
        <If when={props.block.type === "table" ? props.block : undefined}>
          {(b) => (
            <TableBlockView
              block={b()}
              notes={props.notes}
              issues={props.issues}
              focusRequest={props.focusRequest}
              onFocus={() => props.onFocusBlock?.(b().id)}
              onUpdate={(next) => props.onUpdateBlock(b().id, next)}
              onOpenNote={props.onOpenNote}
              onOpenIssue={props.onOpenIssue}
            />
          )}
        </If>
      );
    case "bookmark":
      return (
        <If when={props.block.type === "bookmark" ? props.block : undefined}>
          {(b) => <BookmarkBlockView block={b()} onUpdate={(next) => props.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "toc":
      return (
        <If when={props.block.type === "toc" ? props.block : undefined}>
          {(b) => (
            <TocBlockView
              block={b()}
              allBlocks={props.allBlocks}
              onUpdate={(next) => props.onUpdateBlock(b().id, next)}
              onScrollToBlock={props.onScrollToBlock}
              outlineShown={props.outlineShown}
            />
          )}
        </If>
      );
    case "math":
      return (
        <If when={props.block.type === "math" ? props.block : undefined}>
          {(b) => <MathBlockView block={b()} onUpdate={(next) => props.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "svgArtifact":
      return (
        <If when={props.block.type === "svgArtifact" ? props.block : undefined}>
          {(b) => <SvgArtifactBlockView block={b()} onUpdate={(next) => props.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "embed":
      return (
        <If when={props.block.type === "embed" ? props.block : undefined}>
          {(b) => <RichEmbedBlockView block={b()} onUpdate={(next) => props.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "motionScene":
      return (
        <If when={props.block.type === "motionScene" ? props.block : undefined}>
          {(b) => <DollyMotionBlockView block={b()} onUpdate={(next) => props.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "widget":
      return (
        <If when={props.block.type === "widget" ? props.block : undefined}>
          {(b) => <WidgetBlockView block={b()} onUpdate={(next) => props.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "columns":
      return (
        <If when={props.block.type === "columns" ? props.block : undefined}>
          {(b) => {
            const dropCol = () => {
              const dt = props.dropTarget;
              return dt?.kind === "into-column" ? dt.columnId : undefined;
            };
            return (
              <ColumnsBlockView
                block={b()}
                dropColumnId={dropCol()}
                onUpdate={(next) => props.onUpdateBlock(b().id, next)}
                onRemoveColumn={props.onRemoveColumn ? (cIdx) => props.onRemoveColumn?.(b().id, cIdx) : undefined}
                onUnstack={props.onUnstackColumns ? () => props.onUnstackColumns?.(b().id) : undefined}
                onColumnLayout={props.onColumnLayout}
                renderChildren={(children) => renderChildBlocks(children, props)}
              />
            );
          }}
        </If>
      );
    case "column":
      return renderChildBlocks(() => props.block.children ?? [], props);
    case "pageBreak":
      return (
        <If when={props.block.type === "pageBreak" ? props.block : undefined}>
          {(b) => <PageBreakBlockView block={b()} slideIndex={props.slideIndices.get(b().id) ?? 2} onUpdate={(next) => props.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "kpi":
      return (
        <If when={props.block.type === "kpi" ? props.block : undefined}>
          {(b) => <KpiBlockView block={b()} onUpdate={(next) => props.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "chart":
      return (
        <If when={props.block.type === "chart" ? props.block : undefined}>
          {(b) => <ChartBlockView block={b()} onUpdate={(next) => props.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "diagram":
      return (
        <If when={props.block.type === "diagram" ? props.block : undefined}>
          {(b) => <DiagramBlockView block={b()} onUpdate={(next) => props.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "compare":
      return (
        <If when={props.block.type === "compare" ? props.block : undefined}>
          {(b) => (
            <CompareBlockView
              block={b()}
              issues={props.issues}
              selectedAnnotationId={props.selectedAnnotationId}
              onUpdate={(next) => props.onUpdateBlock(b().id, next)}
              onSelectAnnotation={(annId, rowId) => props.onSelectAnnotation?.(b().id, annId, rowId)}
              onJumpToBaseRow={props.onJumpToBaseRow}
              onOpenIssue={props.onOpenIssue}
              onCreateIssueFromAnnotation={props.onCreateIssueFromAnnotation}
              onOpenLightbox={props.onOpenLightbox}
            />
          )}
        </If>
      );
    case "media":
      return (
        <If when={props.block.type === "media" ? props.block : undefined}>
          {(b) => (
            <MediaBlockView
              block={b()}
              issues={props.issues}
              selectedAnnotationId={props.selectedAnnotationId}
              onUpdate={(next) => props.onUpdateBlock(b().id, next)}
              onSelectAnnotation={(annId, rowId) => props.onSelectAnnotation?.(b().id, annId, rowId)}
              onJumpToBaseRow={props.onJumpToBaseRow}
              onOpenIssue={props.onOpenIssue}
              onCreateIssueFromAnnotation={props.onCreateIssueFromAnnotation}
              onOpenMediaLightbox={props.onOpenMediaLightbox}
              onOpenLightbox={props.onOpenLightbox}
            />
          )}
        </If>
      );
    case "preview":
      return (
        <If when={props.block.type === "preview" ? props.block : undefined}>
          {(b) => <PreviewBlockView block={b()} note={props.note} onUpdate={(next) => props.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "baseEmbed":
      return (
        <If when={props.block.type === "baseEmbed" ? props.block : undefined}>
          {(b) => (
            <HostedBaseEmbed noteId={b().noteId}>
              <BaseEmbedBlockView
                block={b()}
                notes={props.notes}
                issues={props.issues}
                highlightedRowId={props.highlightedBaseRowId}
                annotationByRowId={props.annotationIndex?.byBaseRowId}
                annotationById={props.annotationIndex?.byAnnotationId}
                onUpdate={(next) => props.onUpdateBlock(b().id, next)}
                onOpenNote={props.onOpenNote}
                onOpenIssue={props.onOpenIssue}
                onSelectReviewRow={props.onSelectReviewRow}
              />
            </HostedBaseEmbed>
          )}
        </If>
      );
    case "issueCard":
      return (
        <If when={props.block.type === "issueCard" ? props.block : undefined}>
          {(b) => (
            <IssueCardBlockView block={b()} issues={props.issues} onUpdate={(next) => props.onUpdateBlock(b().id, next)} onOpenIssue={props.onOpenIssue} />
          )}
        </If>
      );
    case "issueList":
      return (
        <If when={props.block.type === "issueList" ? props.block : undefined}>
          {(b) => (
            <IssueListBlockView block={b()} issues={props.issues} onUpdate={(next) => props.onUpdateBlock(b().id, next)} onOpenIssue={props.onOpenIssue} />
          )}
        </If>
      );
  }
}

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
  const agentsQuery = useAgents();
  const diffOf = (sug: BlockSuggestionDiff) => suggestionDiffLines(sug.beforeText, sug.afterText, sug.isDelete);
  const rootEmbedded = () => props.embedded === true && (props.depth ?? 0) === 0;
  const compact = () => (props.depth ?? 0) > 0 || props.compactGutter === true;
  // Toggle and column children start on their parent's text edge; their handles hang in the parent's indent.
  const nested = () => (props.depth ?? 0) > 0;
  const compactLine = () => props.block.type === "todo" || props.block.type === "bulleted" || props.block.type === "numbered";
  const childCount = () => (laysOutOwnChildren(props.block.type) ? 0 : (props.block.children ?? []).length);
  const childrenCollapsed = () => props.block.collapsed === true;
  const setChildrenCollapsed = (collapsed: boolean) => {
    const { collapsed: _was, ...rest } = props.block;
    props.onUpdateBlock(props.block.id, collapsed ? { ...rest, collapsed: true } : rest);
  };
  const blockPresences = () => filterRemotePresences(props.presences ?? []).filter((p) => p.nodeId === props.block.id || p.selector === props.block.id);
  const isFocusedBlock = () => props.focusedBlockId === props.block.id;
  const isSelectedSubtle = () => !isCardLikeBlock(props.block.type) && (props.highlighted === true || blockPresences().length > 0);
  const stripLeadingPlus = (label: string): string => label.replace(/^\+\s*/u, "");

  const dropBefore = () => props.dropTarget?.kind === "before" && props.dropTarget.targetBlockId === props.block.id;
  const dropAfter = () => props.dropTarget?.kind === "after" && props.dropTarget.targetBlockId === props.block.id;
  const dropColLeft = () => props.dropTarget?.kind === "column-left" && props.dropTarget.targetBlockId === props.block.id;
  const dropColRight = () => props.dropTarget?.kind === "column-right" && props.dropTarget.targetBlockId === props.block.id;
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
    const curBlocks = untracked(() => props.allBlocks);
    if (side === "before" || side === "after") {
      const nextBlocks = moveBlockToDropTarget(curBlocks, draggedId, { kind: side, targetBlockId: targetBlock.id });
      if (props.onReplaceDoc) {
        props.onReplaceDoc(nextBlocks);
        return;
      }
      const draggedBlock = findBlockById(curBlocks, draggedId);
      if (!draggedBlock) return;
      props.onDeleteBlock(draggedId);
      if (side === "before" && props.onInsertBefore) {
        props.onInsertBefore(targetBlock.id, draggedBlock);
      } else {
        props.onInsertAfter(targetBlock.id, draggedBlock);
      }
      return;
    }
    const nextBlocks = arrangeMediaBlocksSideBySide(curBlocks, draggedId, targetBlock.id, side);
    if (props.onReplaceDoc) {
      props.onReplaceDoc(nextBlocks);
      return;
    }
    const hostsTarget = (b: DocBlock) => b.type === "columns" && columnsOf(b).some((c) => (c.children ?? []).some((cb) => cb.id === targetBlock.id));
    const existingHost = curBlocks.find(hostsTarget);
    const updatedTarget = targetBlock.type === "columns" ? findBlockById(nextBlocks, targetBlock.id) : nextBlocks.find(hostsTarget);
    props.onDeleteBlock(draggedId);
    if (updatedTarget && updatedTarget.type === "columns") {
      const updateTargetId = targetBlock.type === "columns" ? targetBlock.id : (existingHost?.id ?? targetBlock.id);
      props.onUpdateBlock(updateTargetId, updatedTarget);
    }
  };

  const handleMediaSideDrop = (side: "left" | "right") => {
    const draggedId = untracked(activeMediaDragId);
    activeMediaDragId.set(undefined);
    activeMediaDropPreview.set(undefined);
    const targetBlock = untracked(() => props.block);
    if (!draggedId || draggedId === targetBlock.id) return;
    const parentHandlesSide =
      props.onReplaceDoc === undefined &&
      props.onStartDragBlock !== undefined &&
      targetBlock.type !== "columns" &&
      untracked(() => props.dropTarget?.kind === "column-left" || props.dropTarget?.kind === "column-right");
    if (parentHandlesSide) return;
    if (props.onReplaceDoc === undefined && props.onStartDragBlock !== undefined) {
      queueMicrotask(() => applyMediaDropCommit(draggedId, targetBlock, side));
      return;
    }
    applyMediaDropCommit(draggedId, targetBlock, side);
  };

  const hasRemoteCaret = computed(() => blockPresences().length > 0);
  const inlineBridge: RichInlineBlockBridge = {
    getGapFromPrevBlockBottom: () => props.getGapFromPrevBlockBottom?.(props.block.id) ?? 0,
    onPasteMarkdownBlocks: (blockId, pastedBlocks, beforeText, afterText) => props.onPasteMarkdownBlocks?.(blockId, pastedBlocks, beforeText, afterText),
    onRegisterCaretResolver: (blockId, resolver) => props.onRegisterCaretResolver?.(blockId, resolver) ?? (() => {}),
    hasRemoteCaret: () => hasRemoteCaret(),
    onExtendSelection: (blockId, dir) => props.onExtendSelection?.(blockId, dir),
    onUndoFallback: () => props.onUndoFallback?.() ?? false,
    onRedoFallback: () => props.onRedoFallback?.() ?? false,
    onIndent: (blockId, outdent) => props.onIndentBlock?.(blockId, outdent),
    onPopupOpen: (blockId, open) => props.onPopupOpen?.(blockId, open),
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
      const curBlocks = untracked(() => props.allBlocks);
      const hit = hitMediaDropTarget(id, g.moveX, g.moveY, curBlocks);
      const prev = untracked(activeMediaDropPreview);
      if (prev?.targetId !== hit?.targetId || prev?.side !== hit?.side) {
        activeMediaDropPreview.set(hit);
      }
    },
    onPanResponderRelease: (_e, g) => {
      const id = untracked(() => props.block.id);
      const curBlocks = untracked(() => props.allBlocks);
      const hit = hitMediaDropTarget(id, g.moveX, g.moveY, curBlocks) ?? untracked(activeMediaDropPreview);
      activeMediaDragId.set(undefined);
      activeMediaDropPreview.set(undefined);
      if (!hit) return;
      const targetBlock = findBlockById(curBlocks, hit.targetId);
      if (!targetBlock) return;
      if (props.onReplaceDoc === undefined && props.onStartDragBlock !== undefined) {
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
        props.onBlockLayout?.(props.block.id, {
          x: e.bounds.origin.x,
          y: e.bounds.origin.y,
          width: e.bounds.size.width,
          height: e.bounds.size.height,
        });
      }}
      class={`group relative flex-row items-start rounded-md pr-1 ${compactLine() ? "py-0" : "py-0.5"} ${
        rootEmbedded() || nested() ? "pl-0" : compact() ? "pl-7" : "pl-11"
      } ${outerBlockSpacingClass(props.block, props.prevBlock)} ${props.selected === true ? "bg-selected/70" : ""}`}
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
            props.onStartDragBlock?.(props.block.id, e.pagePosition, e.modifiers?.shift === true);
          }}
          onPress={(e) => {
            if (e.modifiers?.shift) {
              props.onSelectBlockPress?.(props.block.id, true);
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
            <If when={props.onInsertBefore !== undefined}>
              <MenuItem
                testID={`doc-menu-insert-before-${props.block.id}`}
                onSelect={() => props.onInsertBefore?.(props.block.id, { id: makeBlockId(), type: "prose", text: "" })}
                class={menuRowClass}
              >
                <Icon name="add" size={13} tone="muted" />
                <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.insertBefore")}</Text>
              </MenuItem>
            </If>
            <MenuItem
              testID={`doc-menu-insert-after-${props.block.id}`}
              onSelect={() => props.onInsertAfter(props.block.id, { id: makeBlockId(), type: "prose", text: "" })}
              class={menuRowClass}
            >
              <Icon name="add" size={13} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.insertAfter")}</Text>
            </MenuItem>
            <If when={childCount() > 0}>
              <MenuItem testID={`doc-menu-fold-${props.block.id}`} onSelect={() => setChildrenCollapsed(!childrenCollapsed())} class={menuRowClass}>
                <Icon name={childrenCollapsed() ? "next" : "choose"} size={13} tone="muted" />
                <Text class="min-w-0 flex-1 truncate text-xs text-ink">
                  {childrenCollapsed() ? t("web.note.doc.expandChildren") : t("web.note.doc.collapseChildren")}
                </Text>
              </MenuItem>
            </If>
            <MenuSeparator class="my-1 h-px bg-line" />
            <If when={BLOCK_TYPES_WITH_OPTIONS.has(props.block.type)}>
              <Text class="px-2 pt-0.5 pb-0.5 text-2xs font-semibold text-faint">{t("web.note.doc.groupBlockOptions")}</Text>
              <If when={props.block.type === "heading"}>
                <Each of={[1, 2, 3] as const} key={(lv) => `h${lv}`}>
                  {(lv) => (
                    <MenuItem
                      testID={`doc-menu-heading-${lv()}-${props.block.id}`}
                      onSelect={() => {
                        if (props.block.type === "heading") {
                          props.onUpdateBlock(props.block.id, { ...props.block, level: lv() });
                        }
                      }}
                      class={menuRowClass}
                    >
                      <Icon name="edit" size={13} tone="muted" />
                      <Text class="min-w-0 flex-1 truncate text-xs text-ink">{`H${lv()}`}</Text>
                    </MenuItem>
                  )}
                </Each>
              </If>
              <If when={props.block.type === "quote"}>
                <MenuItem
                  testID={`doc-quote-attr-toggle-${props.block.id}`}
                  onSelect={() => {
                    if (props.block.type === "quote") {
                      props.onUpdateBlock(props.block.id, {
                        ...props.block,
                        attribution: props.block.attribution === undefined ? "" : undefined,
                      });
                    }
                  }}
                  class={menuRowClass}
                >
                  <Icon name="reply" size={13} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.attributionPlaceholder")}</Text>
                </MenuItem>
              </If>
              <If when={props.block.type === "toggle"}>
                <MenuItem
                  testID={`doc-toggle-add-child-${props.block.id}`}
                  onSelect={() => {
                    if (props.block.type === "toggle") {
                      props.onUpdateBlock(props.block.id, {
                        ...props.block,
                        collapsed: false,
                        children: [...(props.block.children ?? []), { id: makeBlockId(), type: "prose", text: "" }],
                      });
                    }
                  }}
                  class={menuRowClass}
                >
                  <Icon name="add" size={13} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.addBlock")}</Text>
                </MenuItem>
              </If>
              <If when={props.block.type === "columns"}>
                <Each of={[2, 3, 4] as const} key={(n) => `menu-cols-${n}`}>
                  {(n) => (
                    <MenuItem
                      testID={`doc-columns-${n()}-${props.block.id}`}
                      onSelect={() => {
                        if (props.block.type === "columns") {
                          props.onUpdateBlock(props.block.id, setColumnsCount(props.block, n()));
                        }
                      }}
                      class={menuRowClass}
                    >
                      <Icon name="sidebar" size={13} tone="muted" />
                      <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.columnsCount", { n: n() })}</Text>
                    </MenuItem>
                  )}
                </Each>
                <MenuItem
                  testID={`doc-columns-menu-reset-${props.block.id}`}
                  onSelect={() => {
                    if (props.block.type === "columns") {
                      props.onUpdateBlock(props.block.id, resetColumnsRatio(props.block));
                    }
                  }}
                  class={menuRowClass}
                >
                  <Icon name="refresh" size={13} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.columnsResetRatio")}</Text>
                </MenuItem>
                <If when={props.onUnstackColumns !== undefined}>
                  <MenuItem
                    testID={`doc-columns-menu-unstack-${props.block.id}`}
                    onSelect={() => props.onUnstackColumns?.(props.block.id)}
                    class={menuRowClass}
                  >
                    <Icon name="indent" size={13} tone="muted" />
                    <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.columnsUnstack")}</Text>
                  </MenuItem>
                </If>
              </If>
              <If when={props.block.type === "kpi"}>
                <MenuItem
                  testID={`doc-kpi-add-${props.block.id}`}
                  onSelect={() => {
                    if (props.block.type === "kpi") {
                      props.onUpdateBlock(props.block.id, {
                        ...props.block,
                        items: [...props.block.items, { label: t("web.note.doc.slash.kpi.label"), value: "0", tone: "ok" }],
                      });
                    }
                  }}
                  class={menuRowClass}
                >
                  <Icon name="add" size={13} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.add")}</Text>
                </MenuItem>
              </If>
              <If when={props.block.type === "pageBreak"}>
                <MenuItem
                  testID={`doc-page-break-notes-toggle-${props.block.id}`}
                  onSelect={() => {
                    if (props.block.type === "pageBreak") {
                      props.onUpdateBlock(props.block.id, {
                        ...props.block,
                        speakerNotes: props.block.speakerNotes === undefined ? "" : undefined,
                      });
                    }
                  }}
                  class={menuRowClass}
                >
                  <Icon name="notes" size={13} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.speakerNotesPlaceholder")}</Text>
                </MenuItem>
              </If>
              <If when={props.block.type === "table"}>
                <MenuItem
                  testID={`doc-table-add-row-${props.block.id}`}
                  onSelect={() => {
                    if (props.block.type === "table") {
                      props.onUpdateBlock(props.block.id, addTableRow(props.block));
                    }
                  }}
                  class={menuRowClass}
                >
                  <Icon name="add" size={13} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-xs text-ink">{stripLeadingPlus(t("web.note.doc.addRow"))}</Text>
                </MenuItem>
                <MenuItem
                  testID={`doc-table-add-col-${props.block.id}`}
                  onSelect={() => {
                    if (props.block.type === "table") {
                      props.onUpdateBlock(props.block.id, addTableColumn(props.block));
                    }
                  }}
                  class={menuRowClass}
                >
                  <Icon name="add" size={13} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-xs text-ink">{stripLeadingPlus(t("web.note.doc.addCol"))}</Text>
                </MenuItem>
              </If>
              <MenuSeparator class="my-1 h-px bg-line" />
            </If>
            <Text class="px-2 pt-0.5 pb-0.5 text-2xs font-semibold text-faint">{t("web.note.doc.turnInto")}</Text>
            <Each of={TURN_INTO_OPTIONS} key={(opt) => opt.key}>
              {(opt) => (
                <MenuItem
                  testID={`doc-turn-into-${opt().key}-${props.block.id}`}
                  onSelect={() => {
                    const next = turnBlockInto(props.block, opt().type, { headingLevel: opt().headingLevel });
                    props.onUpdateBlock(props.block.id, next);
                  }}
                  class={menuRowClass}
                >
                  <Icon name={opt().icon} size={13} tone="muted" />
                  <Text class="min-w-0 flex-1 truncate text-xs text-ink">{slashCommandLabel(opt().key)}</Text>
                  <If when={isTurnIntoActive(props.block, opt())}>
                    <Icon name="check" size={12} tone="accent" />
                  </If>
                </MenuItem>
              )}
            </Each>
            <MenuSeparator class="my-1 h-px bg-line" />
            <Text class="px-2 pt-0.5 pb-0.5 text-2xs font-semibold text-faint">{t("web.note.doc.groupActions")}</Text>
            <MenuItem testID={`doc-menu-up-${props.block.id}`} onSelect={() => props.onMoveBlock(props.block.id, "up")} class={menuRowClass}>
              <Icon name="moveUp" size={13} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.moveUp")}</Text>
            </MenuItem>
            <MenuItem testID={`doc-menu-down-${props.block.id}`} onSelect={() => props.onMoveBlock(props.block.id, "down")} class={menuRowClass}>
              <Icon name="moveDown" size={13} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.moveDown")}</Text>
            </MenuItem>
            <MenuItem testID={`doc-menu-dup-${props.block.id}`} onSelect={() => props.onDuplicateBlock(props.block.id)} class={menuRowClass}>
              <Icon name="copy" size={13} tone="muted" />
              <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.duplicate")}</Text>
            </MenuItem>
            <If when={props.onCreateIssueFromBlock !== undefined}>
              <MenuItem
                testID={`doc-menu-issue-${props.block.id}`}
                onSelect={() => {
                  const title = extractBlockTitle(props.block);
                  void props.onCreateIssueFromBlock?.(title, props.block.id);
                }}
                class={menuRowClass}
              >
                <Icon name="issues" size={13} tone="accent" />
                <Text class="min-w-0 flex-1 truncate text-xs text-ink">{t("web.note.doc.convertToIssue")}</Text>
              </MenuItem>
            </If>
            <MenuSeparator class="my-1 h-px bg-line" />
            <MenuItem
              testID={`doc-menu-delete-${props.block.id}`}
              onSelect={() => props.onDeleteBlock(props.block.id)}
              class="h-7 flex-row items-center gap-2 rounded-md px-2 hover:bg-bad-soft focus:bg-bad-soft"
            >
              <Icon name="delete" size={13} tone="berry" />
              <Text class="min-w-0 flex-1 truncate text-xs text-berry">{t("web.note.page.delete")}</Text>
            </MenuItem>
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
                props.onBlockLayout?.(`${props.block.id}:children`, {
                  x: e.bounds.origin.x,
                  y: e.bounds.origin.y,
                  width: e.bounds.size.width,
                  height: e.bounds.size.height,
                })
              }
              class={`min-w-0 gap-0 ${childIndentClass}`}
            >
              {renderChildBlocks(() => props.block.children ?? [], props)}
            </View>
          </If>
        </If>
        <If when={props.blockSuggestion}>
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
                        onPress={() => props.onRejectSuggestion?.(sug().suggestion.id)}
                      >
                        {isOwnSuggestionAuthor(sug().suggestion.author) ? t("web.note.doc.suggestionWithdraw") : t("web.note.doc.suggestionReject")}
                      </Button>
                      <Button
                        size="compact"
                        tone="primary"
                        testID={`doc-suggestion-accept-${sug().suggestion.id}`}
                        onPress={() => props.onAcceptSuggestion?.(sug().suggestion.id)}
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

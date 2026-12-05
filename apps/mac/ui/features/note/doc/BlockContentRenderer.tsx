import { computed, View, type JSX } from "nsh";

import type { DocBlock } from "@vibevalley/protocol";

import { docListOrdinals } from "../../../infra/rich";
import { HostedBaseEmbed } from "./baseEmbedHost";
import type { BlockDocContextValue, BlockItemProps } from "./blockDocContext";
import { type BlockType, makeBlockId } from "./docOps";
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
import { ProseBlockView } from "./ProseBlockView";
import { RichEmbedBlockView } from "./RichEmbedBlockView";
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

export function renderChildBlocks(
  ItemComponent: (props: BlockItemProps) => JSX.Element,
  children: () => readonly DocBlock[],
  parentDepth: () => number,
): JSX.Element {
  const ordinals = computed(() => docListOrdinals(children()));
  return (
    <Each of={children()} key={(child) => child.id}>
      {(child, idx) => (
        <ItemComponent block={child()} prevBlock={children()[idx() - 1]} ordinal={ordinals()[idx()] ?? 0} depth={parentDepth() + 1} embedded={false} />
      )}
    </Each>
  );
}

/** Toggles and column rows lay out their own `children`; every other block shows them indented below itself. */
export function laysOutOwnChildren(type: BlockType): boolean {
  return type === "toggle" || type === "columns" || type === "column";
}

export function renderBlockContent(
  blockType: BlockType,
  props: BlockItemProps,
  ctx: BlockDocContextValue,
  ItemComponent: (props: BlockItemProps) => JSX.Element,
): JSX.Element {
  switch (blockType) {
    case "prose":
      return (
        <If when={props.block.type === "prose" ? props.block : undefined}>
          {(b) => (
            <ProseBlockView
              block={b()}
              notes={ctx.notes()}
              issues={ctx.issues()}
              focused={ctx.focusedBlockId() === b().id}
              focusRequest={ctx.focusRequest()}
              onFocus={() => ctx.onFocusBlock(b().id)}
              onFocusAdjacent={(dir) => ctx.onFocusAdjacent(b().id, dir)}
              onSplit={(s, e) => ctx.onSplitBlock(b().id, s, e)}
              onMergeBackward={() => ctx.onMergeBackward(b().id)}
              onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
              onInsertAfter={(nb) => ctx.onInsertAfter(b().id, nb)}
              onDelete={() => ctx.onDeleteBlock(b().id)}
              onOpenNote={ctx.onOpenNote}
              onOpenIssue={ctx.onOpenIssue}
              onRequestAiImage={ctx.onRequestAiImage}
              onEditorTelemetry={ctx.onEditorTelemetry}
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
              echoesTitle={ctx.titleEchoBlockId() === b().id}
              notes={ctx.notes()}
              issues={ctx.issues()}
              focused={ctx.focusedBlockId() === b().id}
              focusRequest={ctx.focusRequest()}
              onFocus={() => ctx.onFocusBlock(b().id)}
              onFocusAdjacent={(dir) => ctx.onFocusAdjacent(b().id, dir)}
              onSplit={(s, e) => ctx.onSplitBlock(b().id, s, e)}
              onMergeBackward={() => ctx.onMergeBackward(b().id)}
              onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
              onReplace={(next) => ctx.onUpdateBlock(b().id, next)}
              onInsertAfter={(nb) => ctx.onInsertAfter(b().id, nb)}
              onOpenNote={ctx.onOpenNote}
              onOpenIssue={ctx.onOpenIssue}
              onEditorTelemetry={ctx.onEditorTelemetry}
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
              notes={ctx.notes()}
              issues={ctx.issues()}
              focused={ctx.focusedBlockId() === b().id}
              focusRequest={ctx.focusRequest()}
              onFocus={() => ctx.onFocusBlock(b().id)}
              onFocusAdjacent={(dir) => ctx.onFocusAdjacent(b().id, dir)}
              onSplit={(before, after) => ctx.onSplitListItem(b().id, before, after)}
              onMergeBackward={() => ctx.onMergeBackward(b().id)}
              onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
              onReplace={(next) => ctx.onUpdateBlock(b().id, next)}
              onInsertAfter={(nb) => ctx.onInsertAfter(b().id, nb)}
              onOpenNote={ctx.onOpenNote}
              onOpenIssue={ctx.onOpenIssue}
              onEditorTelemetry={ctx.onEditorTelemetry}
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
              notes={ctx.notes()}
              issues={ctx.issues()}
              focused={ctx.focusedBlockId() === b().id}
              focusRequest={ctx.focusRequest()}
              onFocus={() => ctx.onFocusBlock(b().id)}
              onFocusAdjacent={(dir) => ctx.onFocusAdjacent(b().id, dir)}
              onSplit={(before, after) => ctx.onSplitListItem(b().id, before, after)}
              onMergeBackward={() => ctx.onMergeBackward(b().id)}
              onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
              onReplace={(next) => ctx.onUpdateBlock(b().id, next)}
              onInsertAfter={(nb) => ctx.onInsertAfter(b().id, nb)}
              onOpenNote={ctx.onOpenNote}
              onOpenIssue={ctx.onOpenIssue}
              onEditorTelemetry={ctx.onEditorTelemetry}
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
              notes={ctx.notes()}
              issues={ctx.issues()}
              focused={ctx.focusedBlockId() === b().id}
              focusRequest={ctx.focusRequest()}
              onFocus={() => ctx.onFocusBlock(b().id)}
              onFocusAdjacent={(dir) => ctx.onFocusAdjacent(b().id, dir)}
              onMergeBackward={() => ctx.onMergeBackward(b().id)}
              onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
              onReplace={(next) => ctx.onUpdateBlock(b().id, next)}
              onInsertAfter={(nb) => ctx.onInsertAfter(b().id, nb)}
              onOpenNote={ctx.onOpenNote}
              onOpenIssue={ctx.onOpenIssue}
              onEditorTelemetry={ctx.onEditorTelemetry}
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
              notes={ctx.notes()}
              issues={ctx.issues()}
              focusRequest={ctx.focusRequest()}
              onFocus={() => ctx.onFocusBlock(b().id)}
              onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
              onAddChild={() => {
                const child: DocBlock = { id: makeBlockId(), type: "prose", text: "" };
                ctx.onUpdateBlock(b().id, { ...b(), collapsed: false, children: [child, ...(b().children ?? [])] });
                ctx.onRequestFocus({ blockId: child.id, caret: "start" });
              }}
              onOpenNote={ctx.onOpenNote}
              onOpenIssue={ctx.onOpenIssue}
              renderChildren={(children) => renderChildBlocks(ItemComponent, children, () => props.depth ?? 0)}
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
              notes={ctx.notes()}
              issues={ctx.issues()}
              focused={ctx.focusedBlockId() === b().id}
              focusRequest={ctx.focusRequest()}
              onFocus={() => ctx.onFocusBlock(b().id)}
              onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
              onInsertAfter={(nb) => ctx.onInsertAfter(b().id, nb)}
              onOpenNote={ctx.onOpenNote}
              onOpenIssue={ctx.onOpenIssue}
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
              focusRequest={ctx.focusRequest()}
              onFocus={() => ctx.onFocusBlock(b().id)}
              onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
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
              notes={ctx.notes()}
              issues={ctx.issues()}
              focusRequest={ctx.focusRequest()}
              onFocus={() => ctx.onFocusBlock(b().id)}
              onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
              onOpenNote={ctx.onOpenNote}
              onOpenIssue={ctx.onOpenIssue}
            />
          )}
        </If>
      );
    case "bookmark":
      return (
        <If when={props.block.type === "bookmark" ? props.block : undefined}>
          {(b) => <BookmarkBlockView block={b()} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "toc":
      return (
        <If when={props.block.type === "toc" ? props.block : undefined}>
          {(b) => (
            <TocBlockView
              block={b()}
              allBlocks={ctx.allBlocks()}
              onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
              onScrollToBlock={ctx.onScrollToBlock}
              outlineShown={ctx.outlineShown()}
            />
          )}
        </If>
      );
    case "math":
      return (
        <If when={props.block.type === "math" ? props.block : undefined}>
          {(b) => <MathBlockView block={b()} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "svgArtifact":
      return (
        <If when={props.block.type === "svgArtifact" ? props.block : undefined}>
          {(b) => <SvgArtifactBlockView block={b()} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "embed":
      return (
        <If when={props.block.type === "embed" ? props.block : undefined}>
          {(b) => <RichEmbedBlockView block={b()} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "motionScene":
      return (
        <If when={props.block.type === "motionScene" ? props.block : undefined}>
          {(b) => <DollyMotionBlockView block={b()} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "widget":
      return (
        <If when={props.block.type === "widget" ? props.block : undefined}>
          {(b) => <WidgetBlockView block={b()} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "columns":
      return (
        <If when={props.block.type === "columns" ? props.block : undefined}>
          {(b) => {
            const dropCol = () => {
              const dt = ctx.dropTarget();
              return dt?.kind === "into-column" ? dt.columnId : undefined;
            };
            return (
              <ColumnsBlockView
                block={b()}
                dropColumnId={dropCol()}
                onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
                onRemoveColumn={(cIdx) => ctx.onRemoveColumn(b().id, cIdx)}
                onUnstack={() => ctx.onUnstackColumns(b().id)}
                onColumnLayout={ctx.onColumnLayout}
                renderChildren={(children) => renderChildBlocks(ItemComponent, children, () => props.depth ?? 0)}
              />
            );
          }}
        </If>
      );
    case "column":
      return renderChildBlocks(
        ItemComponent,
        () => props.block.children ?? [],
        () => props.depth ?? 0,
      );
    case "pageBreak":
      return (
        <If when={props.block.type === "pageBreak" ? props.block : undefined}>
          {(b) => <PageBreakBlockView block={b()} slideIndex={ctx.slideIndices().get(b().id) ?? 2} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "kpi":
      return (
        <If when={props.block.type === "kpi" ? props.block : undefined}>
          {(b) => <KpiBlockView block={b()} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "chart":
      return (
        <If when={props.block.type === "chart" ? props.block : undefined}>
          {(b) => <ChartBlockView block={b()} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "diagram":
      return (
        <If when={props.block.type === "diagram" ? props.block : undefined}>
          {(b) => <DiagramBlockView block={b()} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "compare":
      return (
        <If when={props.block.type === "compare" ? props.block : undefined}>
          {(b) => (
            <CompareBlockView
              block={b()}
              issues={ctx.issues()}
              selectedAnnotationId={ctx.selectedAnnotationId()}
              onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
              onSelectAnnotation={(annId, rowId) => ctx.onSelectAnnotation(b().id, annId, rowId)}
              onJumpToBaseRow={ctx.onJumpToBaseRow}
              onOpenIssue={ctx.onOpenIssue}
              onCreateIssueFromAnnotation={ctx.hasCreateIssueFromBlock() ? ctx.onCreateIssueFromAnnotation : undefined}
              onOpenLightbox={ctx.onOpenLightbox}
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
              issues={ctx.issues()}
              selectedAnnotationId={ctx.selectedAnnotationId()}
              onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
              onSelectAnnotation={(annId, rowId) => ctx.onSelectAnnotation(b().id, annId, rowId)}
              onJumpToBaseRow={ctx.onJumpToBaseRow}
              onOpenIssue={ctx.onOpenIssue}
              onCreateIssueFromAnnotation={ctx.hasCreateIssueFromBlock() ? ctx.onCreateIssueFromAnnotation : undefined}
              onOpenMediaLightbox={ctx.onOpenMediaLightbox}
              onOpenLightbox={ctx.onOpenLightbox}
            />
          )}
        </If>
      );
    case "preview":
      return (
        <If when={props.block.type === "preview" ? props.block : undefined}>
          {(b) => <PreviewBlockView block={b()} note={ctx.note()} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} />}
        </If>
      );
    case "baseEmbed":
      return (
        <If when={props.block.type === "baseEmbed" ? props.block : undefined}>
          {(b) => (
            <HostedBaseEmbed noteId={b().noteId}>
              <BaseEmbedBlockView
                block={b()}
                notes={ctx.notes()}
                issues={ctx.issues()}
                highlightedRowId={ctx.highlightedBaseRowId()}
                annotationByRowId={ctx.annotationIndex()?.byBaseRowId}
                annotationById={ctx.annotationIndex()?.byAnnotationId}
                onUpdate={(next) => ctx.onUpdateBlock(b().id, next)}
                onOpenNote={ctx.onOpenNote}
                onOpenIssue={ctx.onOpenIssue}
                onSelectReviewRow={ctx.onSelectReviewRow}
              />
            </HostedBaseEmbed>
          )}
        </If>
      );
    case "issueCard":
      return (
        <If when={props.block.type === "issueCard" ? props.block : undefined}>
          {(b) => <IssueCardBlockView block={b()} issues={ctx.issues()} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} onOpenIssue={ctx.onOpenIssue} />}
        </If>
      );
    case "issueList":
      return (
        <If when={props.block.type === "issueList" ? props.block : undefined}>
          {(b) => <IssueListBlockView block={b()} issues={ctx.issues()} onUpdate={(next) => ctx.onUpdateBlock(b().id, next)} onOpenIssue={ctx.onOpenIssue} />}
        </If>
      );
  }
}

import type { DocBlock, Issue, IssueId, MediaAnnotation, Note, NoteId, NotePresence, SuggestionId } from "@vibevalley/protocol";

import type { Picture } from "../../../design/Lightbox";
import { createContext, useContext } from "../../../infra/solid";
import type { BlockEditorTelemetryPatch, FocusRequest, RegisterCaretResolver } from "./blockEditorShared";
import type { BlockDropTarget, BlockFocusTarget, BlockSuggestionDiff } from "./docOps";
import type { DocAnnotationIndex, DocAnnotationRef } from "./mediaAnnotationModel";

export interface BlockDocContextValue {
  readonly allBlocks: () => readonly DocBlock[];
  readonly slideIndices: () => ReadonlyMap<string, number>;
  readonly note: () => Note | undefined;
  readonly notes: () => readonly Note[];
  readonly issues: () => readonly Issue[];
  readonly focusedBlockId: () => string | undefined;
  readonly focusRequest: () => FocusRequest | undefined;
  readonly highlightedBlockId: () => string | undefined;
  readonly isSelected: (id: string) => boolean;
  readonly dropTarget: () => BlockDropTarget | undefined;
  readonly suggestionFor: (id: string) => BlockSuggestionDiff | undefined;
  readonly presences: () => readonly NotePresence[] | undefined;
  readonly compactGutter: () => boolean;
  readonly titleEchoBlockId: () => string | undefined;
  readonly outlineShown: () => boolean;
  readonly annotationIndex: () => DocAnnotationIndex | undefined;
  readonly selectedAnnotationId: () => string | undefined;
  readonly highlightedBaseRowId: () => string | undefined;
  readonly getGapFromPrevBlockBottom: (blockId: string) => number;
  readonly onFocusBlock: (id: string) => void;
  readonly onRequestFocus: (target: BlockFocusTarget) => void;
  readonly onFocusAdjacent: (id: string, dir: "prev" | "next") => void;
  readonly onExtendSelection: (blockId: string, dir: "prev" | "next") => void;
  readonly onSplitBlock: (id: string, selStart: number, selEnd: number) => void;
  readonly onMergeBackward: (id: string) => void;
  readonly onSplitListItem: (id: string, beforeMarkdown: string, afterMarkdown: string) => void;
  readonly onIndentBlock: (id: string, outdent: boolean) => void;
  readonly onPopupOpen: (id: string, open: boolean) => void;
  readonly onUpdateBlock: (id: string, next: DocBlock) => void;
  readonly onReplaceDoc?: ((nextBlocks: readonly DocBlock[]) => void) | undefined;
  readonly onInsertBefore?: ((beforeId: string, newBlock: DocBlock) => void) | undefined;
  readonly onInsertAfter: (afterId: string, newBlock: DocBlock) => void;
  readonly onMoveBlock: (id: string, direction: "up" | "down") => void;
  readonly onDuplicateBlock: (id: string) => void;
  readonly onDeleteBlock: (id: string) => void;
  readonly onPasteMarkdownBlocks: (blockId: string, blocks: readonly DocBlock[], beforeText: string, afterText: string) => void;
  readonly onRegisterCaretResolver: RegisterCaretResolver;
  readonly onUndoFallback: () => boolean;
  readonly onRedoFallback: () => boolean;
  readonly onStartDragBlock: (blockId: string, pagePosition: { readonly x: number; readonly y: number }, shiftKey: boolean) => void;
  readonly onSelectBlockPress: (blockId: string, shiftKey: boolean) => void;
  readonly onRemoveColumn: (columnsBlockId: string, colIdx: number) => void;
  readonly onUnstackColumns: (columnsBlockId: string) => void;
  readonly onBlockLayout: (blockId: string, bounds: { readonly x: number; readonly y: number; readonly width: number; readonly height: number }) => void;
  readonly onColumnLayout: (columnId: string, bounds: { readonly x: number; readonly y: number; readonly width: number; readonly height: number }) => void;
  readonly onAcceptSuggestion: (suggestionId: SuggestionId) => void;
  readonly onRejectSuggestion: (suggestionId: SuggestionId) => void;
  readonly hasCreateIssueFromBlock: () => boolean;
  readonly onCreateIssueFromBlock: (title: string, blockId: string) => Promise<IssueId | undefined>;
  readonly onOpenNote: (id: NoteId) => void;
  readonly onOpenIssue: (id: IssueId) => void;
  readonly onScrollToBlock: (blockId: string) => void;
  readonly onOpenLightbox: (pic: Picture) => void;
  readonly onOpenMediaLightbox: (blockId: string) => void;
  readonly onSelectAnnotation: (blockId: string, annId: string | undefined, baseRowId?: string) => void;
  readonly onJumpToBaseRow: (rowId: string, annId: string) => void;
  readonly onSelectReviewRow: (rowId: string, ref?: DocAnnotationRef) => void;
  readonly onCreateIssueFromAnnotation: (ann: MediaAnnotation, blockId: string) => Promise<IssueId | undefined>;
  readonly onRequestAiImage: (afterBlockId: string) => void;
  readonly onEditorTelemetry: (patch: BlockEditorTelemetryPatch) => void;
}

export const BlockDocContext = createContext<BlockDocContextValue | undefined>(undefined);

export function useBlockDocContext(): BlockDocContextValue {
  const ctx = useContext(BlockDocContext);
  if (!ctx) throw new Error("BlockItem must be rendered inside BlockDocContext.Provider");
  return ctx;
}

export interface BlockItemProps {
  readonly block: DocBlock;
  readonly prevBlock?: DocBlock | undefined;
  readonly depth?: number | undefined;
  /** This block's number in a numbered list among its siblings (`docListOrdinals`); 0 or absent when it has none. */
  readonly ordinal?: number | undefined;
  readonly embedded?: boolean | undefined;
}

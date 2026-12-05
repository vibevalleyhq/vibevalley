import { Clipboard, untracked } from "nsh";

import { t } from "@vibevalley/i18n";
import type { DocBlock } from "@vibevalley/protocol";

import { toast } from "../../../design/toasts";
import {
  type BlockFocusTarget,
  blocksToMarkdown,
  collectBlocksByIdSet,
  deleteBlockById,
  deleteSelectedBlocks,
  duplicateBlockById,
  duplicateSelectedBlocks,
  findBlockById,
  indentBlock,
  insertBlockAfter,
  insertBlockBefore,
  makeBlockId,
  mergeBlockBackward,
  moveBlockById,
  moveSelectedBlocks,
  neighborBlockId,
  outdentBlock,
  removeColumnAt,
  replaceBlockById,
  replaceBlockWithManyById,
  selectContiguousBlockIds,
  splitBlockAtSelection,
  splitListItem,
  turnSelectedBlocksInto,
  unstackColumnsById,
} from "./docOps";

const isReviewSlashIntent = (text: string): boolean => /\/(?:review(?:-table)?|zoucha|duibi|走查表?|对照)/iu.test(text);

interface WritableSignal<T> {
  (): T;
  set(next: T): void;
}

export function createBlockDocMutations(deps: {
  readonly blocks: WritableSignal<readonly DocBlock[]>;
  readonly dirty: () => boolean;
  readonly focusedBlockId: () => string | undefined;
  readonly selectedBlockIds: WritableSignal<ReadonlySet<string>>;
  readonly selectionAnchorId: WritableSignal<string | undefined>;
  readonly commitBlocks: (next: readonly DocBlock[], opts?: { readonly skipUndoPush?: boolean | undefined }) => void;
  readonly requestFocus: (target: BlockFocusTarget) => void;
  readonly materializeReviewTableForBlock: (blockId: string) => void;
  readonly onAppendBlock?: ((block: DocBlock, afterBlockId?: string) => Promise<void> | void) | undefined;
}) {
  const { blocks, dirty, focusedBlockId, selectedBlockIds, selectionAnchorId, commitBlocks, requestFocus, materializeReviewTableForBlock } = deps;

  const handlePasteMarkdownBlocks = (blockId: string, pastedBlocks: readonly DocBlock[], beforeText: string, afterText: string) => {
    const cur = untracked(blocks);
    const next = replaceBlockWithManyById(cur, blockId, pastedBlocks, { beforeText, afterText });
    commitBlocks(next.blocks);
    const targetFocusId = next.focusBlockId ?? pastedBlocks.at(-1)?.id ?? blockId;
    requestFocus({ blockId: targetFocusId, caret: "end" });
  };

  const handleExtendSelection = (blockId: string, dir: "prev" | "next") => {
    const cur = untracked(blocks);
    const target = neighborBlockId(cur, blockId, dir);
    if (target === undefined) return;
    const anchor = untracked(selectionAnchorId) ?? blockId;
    selectionAnchorId.set(anchor);
    selectedBlockIds.set(selectContiguousBlockIds(cur, anchor, target));
    requestFocus({ blockId: target, caret: dir === "prev" ? "start" : "end" });
  };

  const handleSelectBlockPress = (blockId: string, shiftKey: boolean) => {
    const cur = untracked(blocks);
    if (shiftKey) {
      const anchor = untracked(selectionAnchorId) ?? untracked(focusedBlockId) ?? blockId;
      selectionAnchorId.set(anchor);
      selectedBlockIds.set(selectContiguousBlockIds(cur, anchor, blockId));
      return;
    }
    const existing = untracked(selectedBlockIds);
    if (existing.size === 1 && existing.has(blockId)) {
      selectedBlockIds.set(new Set());
      selectionAnchorId.set(undefined);
      return;
    }
    selectionAnchorId.set(blockId);
    selectedBlockIds.set(new Set([blockId]));
  };

  const handleBatchMove = (direction: "up" | "down") => {
    const sel = untracked(selectedBlockIds);
    if (sel.size === 0) return;
    commitBlocks(moveSelectedBlocks(untracked(blocks), sel, direction));
  };

  const handleBatchDuplicate = () => {
    const sel = untracked(selectedBlockIds);
    if (sel.size === 0) return;
    commitBlocks(duplicateSelectedBlocks(untracked(blocks), sel));
  };

  const handleBatchDelete = () => {
    const sel = untracked(selectedBlockIds);
    if (sel.size === 0) return;
    const before = untracked(blocks);
    const next = deleteSelectedBlocks(before, sel);
    selectedBlockIds.set(new Set());
    selectionAnchorId.set(undefined);
    let after: readonly DocBlock[];
    if (next.length === 0) {
      const fresh: DocBlock = { id: makeBlockId(), type: "prose", text: "" };
      requestFocus({ blockId: fresh.id, caret: 0 });
      after = [fresh];
    } else {
      after = next;
    }
    commitBlocks(after);
    toast(t("web.note.doc.batchDeleted", { n: sel.size }), "info", {
      undo: () => {
        if (untracked(blocks) === after) commitBlocks(before);
      },
    });
  };

  const handleBatchTurnInto = (type: Parameters<typeof turnSelectedBlocksInto>[2], opts?: Parameters<typeof turnSelectedBlocksInto>[3]) => {
    const sel = untracked(selectedBlockIds);
    if (sel.size === 0) return;
    commitBlocks(turnSelectedBlocksInto(untracked(blocks), sel, type, opts));
  };

  const handleBatchCopyMarkdown = () => {
    const sel = untracked(selectedBlockIds);
    if (sel.size === 0) return;
    const picked = collectBlocksByIdSet(untracked(blocks), sel);
    const md = blocksToMarkdown(picked);
    if (!md) return;
    void Clipboard.write({ text: md });
    toast(t("web.note.doc.batchCopyMd"));
  };

  const handleRemoveColumn = (columnsBlockId: string, colIdx: number) => {
    commitBlocks(removeColumnAt(untracked(blocks), columnsBlockId, colIdx));
  };

  const handleUnstackColumns = (columnsBlockId: string) => {
    commitBlocks(unstackColumnsById(untracked(blocks), columnsBlockId));
  };

  const handleUpdateBlock = (id: string, next: DocBlock) => {
    const cur = untracked(blocks);
    const prevBlock = findBlockById(cur, id);
    const typeChanged = prevBlock !== undefined && prevBlock.type !== next.type;
    commitBlocks(replaceBlockById(cur, id, () => next));
    if (prevBlock?.type === "prose" && next.type === "baseEmbed" && next.noteId === "" && isReviewSlashIntent(prevBlock.text)) {
      materializeReviewTableForBlock(next.id);
    }
    if (typeChanged && untracked(focusedBlockId) === id) {
      requestFocus({ blockId: next.id, caret: "end" });
    }
  };

  const handleInsertBefore = (beforeId: string, newBlock: DocBlock) => {
    const next = insertBlockBefore(untracked(blocks), beforeId, newBlock);
    requestFocus({ blockId: newBlock.id, caret: "start" });
    commitBlocks(next);
  };

  const handleInsertAfter = (afterId: string, newBlock: DocBlock) => {
    const cur = untracked(blocks);
    const afterBlock = findBlockById(cur, afterId);
    const next = insertBlockAfter(cur, afterId, newBlock);
    requestFocus({ blockId: newBlock.id, caret: "start" });
    commitBlocks(next);
    if (afterBlock?.type === "prose" && newBlock.type === "baseEmbed" && newBlock.noteId === "" && isReviewSlashIntent(afterBlock.text)) {
      materializeReviewTableForBlock(newBlock.id);
    }
  };

  const handleSplitBlock = (id: string, selStart: number, selEnd: number) => {
    const res = splitBlockAtSelection(untracked(blocks), id, selStart, selEnd);
    if (!res) return;
    requestFocus(res.focus);
    commitBlocks(res.blocks);
  };

  const handleSplitListItem = (id: string, beforeMarkdown: string, afterMarkdown: string) => {
    const res = splitListItem(untracked(blocks), id, beforeMarkdown, afterMarkdown);
    if (!res) return;
    requestFocus(res.focus);
    commitBlocks(res.blocks);
  };

  const handleIndentBlock = (id: string, outdent: boolean) => {
    const cur = untracked(blocks);
    const next = outdent ? outdentBlock(cur, id) : indentBlock(cur, id);
    if (!next) return;
    requestFocus({ blockId: id, caret: "end" });
    commitBlocks(next);
  };

  const handleMergeBackward = (id: string) => {
    const res = mergeBlockBackward(untracked(blocks), id);
    if (!res) return;
    if (res.blocks.length === 0) {
      const fresh: DocBlock = { id: makeBlockId(), type: "prose", text: "" };
      requestFocus({ blockId: fresh.id, caret: 0 });
      commitBlocks([fresh]);
      return;
    }
    commitBlocks(res.blocks);
    requestFocus(res.focus);
  };

  const handleAppendTail = () => {
    const cur = untracked(blocks);
    const tailId = cur.at(-1)?.id;
    const newBlock: DocBlock = { id: makeBlockId(), type: "prose", text: "" };
    const next = insertBlockAfter(cur, tailId, newBlock);
    requestFocus({ blockId: newBlock.id, caret: "start" });
    blocks.set(next);
    if (deps.onAppendBlock && !untracked(dirty)) {
      void deps.onAppendBlock(newBlock, tailId);
    } else {
      commitBlocks(next);
    }
  };

  const handleMoveBlock = (id: string, direction: "up" | "down") => {
    commitBlocks(moveBlockById(untracked(blocks), id, direction));
  };

  const handleDuplicateBlock = (id: string) => {
    commitBlocks(duplicateBlockById(untracked(blocks), id));
  };

  const handleDeleteBlock = (id: string) => {
    const cur = untracked(blocks);
    const prevId = neighborBlockId(cur, id, "prev");
    const next = deleteBlockById(cur, id);
    if (next.length === 0) {
      const fresh: DocBlock = { id: makeBlockId(), type: "prose", text: "" };
      requestFocus({ blockId: fresh.id, caret: 0 });
      commitBlocks([fresh]);
      return;
    }
    commitBlocks(next);
    if (prevId !== undefined) requestFocus({ blockId: prevId, caret: "end" });
  };

  const handleFocusAdjacent = (id: string, dir: "prev" | "next") => {
    const target = neighborBlockId(untracked(blocks), id, dir);
    if (target !== undefined) {
      requestFocus({ blockId: target, caret: dir === "prev" ? "end" : "start" });
    }
  };

  return {
    handlePasteMarkdownBlocks,
    handleExtendSelection,
    handleSelectBlockPress,
    handleBatchMove,
    handleBatchDuplicate,
    handleBatchDelete,
    handleBatchTurnInto,
    handleBatchCopyMarkdown,
    handleRemoveColumn,
    handleUnstackColumns,
    handleUpdateBlock,
    handleInsertBefore,
    handleInsertAfter,
    handleSplitBlock,
    handleSplitListItem,
    handleIndentBlock,
    handleMergeBackward,
    handleAppendTail,
    handleMoveBlock,
    handleDuplicateBlock,
    handleDeleteBlock,
    handleFocusAdjacent,
  };
}

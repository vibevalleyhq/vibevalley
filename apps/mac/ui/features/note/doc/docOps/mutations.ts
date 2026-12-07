import type { DocBlock, DocMutationOp, Suggestion } from "@vibevalley/protocol";

import { parseJsonSafe } from "../../../../infra/base/json";
import { same } from "../../../../infra/base/same";
import { walkBlocks } from "../../../../infra/docBlocks";
import { type BlockFocusTarget, deleteBlockById, findAndRemoveBlock, insertBlockAfter, replaceBlockById } from "./blockTree";
import { extractBlockText } from "./slashCommands";

export interface BlockSuggestionDiff {
  readonly suggestion: Suggestion;
  readonly blockId: string;
  readonly beforeText: string;
  readonly afterText: string;
  readonly isDelete: boolean;
}

function isDocBlockCandidate(v: unknown): v is DocBlock {
  return typeof v === "object" && v !== null && "id" in v && typeof v.id === "string" && "type" in v && typeof v.type === "string";
}

function parseDocBlocksFromSuggestionJson(raw: string): readonly DocBlock[] | undefined {
  const res = parseJsonSafe(raw);
  if (!res.ok) return undefined;
  const parsed = res.value;
  if (typeof parsed !== "object" || parsed === null || !("blocks" in parsed) || !Array.isArray(parsed.blocks)) {
    return undefined;
  }
  return parsed.blocks.filter(isDocBlockCandidate);
}

export function extractBlockSuggestions(blocks: readonly DocBlock[], suggestions: readonly Suggestion[]): readonly BlockSuggestionDiff[] {
  const open = suggestions.filter((s) => s.status === "open" && s.path === "structure/doc.json");
  if (open.length === 0 || blocks.length === 0) return [];
  const byId = new Map<string, DocBlock>();
  walkBlocks(blocks, (b) => byId.set(b.id, b));
  const out: BlockSuggestionDiff[] = [];

  for (const sug of open) {
    const target = sug.change.target?.trim();
    if (target !== undefined && target !== "" && byId.has(target)) {
      const blk = byId.get(target)!;
      out.push({
        suggestion: sug,
        blockId: target,
        beforeText: extractBlockText(blk),
        afterText: sug.change.delete === true ? "" : (sug.change.content ?? sug.change.patch ?? ""),
        isDelete: sug.change.delete === true,
      });
      continue;
    }
    if (sug.change.content !== undefined && sug.change.content !== "") {
      const parsedBlocks = parseDocBlocksFromSuggestionJson(sug.change.content);
      if (parsedBlocks !== undefined) {
        const matched = parsedBlocks.find((pb) => {
          const orig = byId.get(pb.id);
          return orig !== undefined && !same(orig, pb);
        });
        if (matched !== undefined) {
          const orig = byId.get(matched.id)!;
          out.push({
            suggestion: sug,
            blockId: matched.id,
            beforeText: extractBlockText(orig),
            afterText: extractBlockText(matched),
            isDelete: false,
          });
          continue;
        }
      }
    }
    const fallbackBlock = blocks[0];
    if (fallbackBlock !== undefined) {
      out.push({
        suggestion: sug,
        blockId: fallbackBlock.id,
        beforeText: extractBlockText(fallbackBlock),
        afterText: sug.change.delete === true ? "" : (sug.change.summary ?? sug.change.content ?? sug.change.patch ?? ""),
        isDelete: sug.change.delete === true,
      });
    }
  }
  return out;
}

interface IndexedBlockLoc {
  readonly block: DocBlock;
  readonly parentId: string | undefined;
  readonly afterBlockId: string | undefined;
}

function indexBlocks(blocks: readonly DocBlock[]): { readonly map: Map<string, IndexedBlockLoc>; readonly order: string[] } {
  const map = new Map<string, IndexedBlockLoc>();
  const order: string[] = [];

  const walk = (list: readonly DocBlock[], parentId: string | undefined) => {
    let prevId: string | undefined;
    for (const b of list) {
      map.set(b.id, { block: b, parentId, afterBlockId: prevId });
      order.push(b.id);
      prevId = b.id;
      if (b.children) {
        walk(b.children, b.id);
      }
    }
  };
  walk(blocks, undefined);
  return { map, order };
}

function primaryTextOfBlock(block: DocBlock): string | undefined {
  switch (block.type) {
    case "prose":
    case "heading":
    case "bulleted":
    case "numbered":
    case "todo":
    case "quote":
    case "callout":
      return block.text;
    case "toggle":
      return block.title;
    case "code":
      return block.code;
    case "math":
      return block.expression;
    case "diagram":
      return block.source;
    default:
      return undefined;
  }
}

function sameBlockOwnFields(a: DocBlock, b: DocBlock): boolean {
  if (a === b) return true;
  if (a.type !== b.type || a.id !== b.id) return false;
  return same({ ...a, children: undefined }, { ...b, children: undefined });
}

function computeUnicodeTextDiff(blockId: string, prevText: string, nextText: string): Extract<DocMutationOp, { op: "textDiff" }> | undefined {
  if (prevText === nextText) return undefined;
  const prevChars = [...prevText];
  const nextChars = [...nextText];
  let prefix = 0;
  while (prefix < prevChars.length && prefix < nextChars.length && prevChars[prefix] === nextChars[prefix]) {
    prefix += 1;
  }
  let suffix = 0;
  while (
    suffix < prevChars.length - prefix &&
    suffix < nextChars.length - prefix &&
    prevChars[prevChars.length - 1 - suffix] === nextChars[nextChars.length - 1 - suffix]
  ) {
    suffix += 1;
  }
  const deleteCount = prevChars.length - prefix - suffix;
  const insert = nextChars.slice(prefix, nextChars.length - suffix).join("");
  return { op: "textDiff", blockId, offset: prefix, deleteCount, insert };
}

function withPrimaryText(block: DocBlock, text: string): DocBlock {
  switch (block.type) {
    case "prose":
    case "heading":
    case "bulleted":
    case "numbered":
    case "todo":
    case "quote":
    case "callout":
      return { ...block, text };
    case "toggle":
      return { ...block, title: text };
    case "code":
      return { ...block, code: text };
    case "math":
      return { ...block, expression: text };
    case "diagram":
      return { ...block, source: text };
    default:
      return block;
  }
}

export function computeDocMutationOps(prevBlocks: readonly DocBlock[], nextBlocks: readonly DocBlock[]): DocMutationOp[] {
  const prevIdx = indexBlocks(prevBlocks);
  const nextIdx = indexBlocks(nextBlocks);
  const ops: DocMutationOp[] = [];

  for (const prevId of prevIdx.order) {
    if (!nextIdx.map.has(prevId)) {
      const loc = prevIdx.map.get(prevId)!;
      if (loc.parentId === undefined || nextIdx.map.has(loc.parentId)) {
        ops.push({ op: "deleteBlock", blockId: prevId });
      }
    }
  }

  for (const nextId of nextIdx.order) {
    const nextLoc = nextIdx.map.get(nextId)!;
    const prevLoc = prevIdx.map.get(nextId);
    if (!prevLoc) {
      // Only emit InsertBlock if parent isn't also newly inserted (newly inserted parent carries its children).
      if (nextLoc.parentId !== undefined && !prevIdx.map.has(nextLoc.parentId)) {
        continue;
      }
      ops.push({
        op: "insertBlock",
        block: nextLoc.block,
        ...(nextLoc.parentId !== undefined ? { parentId: nextLoc.parentId } : {}),
        ...(nextLoc.afterBlockId !== undefined ? { afterBlockId: nextLoc.afterBlockId } : {}),
      });
      continue;
    }

    if (prevLoc.parentId !== nextLoc.parentId || prevLoc.afterBlockId !== nextLoc.afterBlockId) {
      ops.push({
        op: "moveBlock",
        blockId: nextId,
        ...(nextLoc.parentId !== undefined ? { parentId: nextLoc.parentId } : {}),
        ...(nextLoc.afterBlockId !== undefined ? { afterBlockId: nextLoc.afterBlockId } : {}),
      });
    }

    if (!sameBlockOwnFields(prevLoc.block, nextLoc.block)) {
      const prevPrimary = primaryTextOfBlock(prevLoc.block);
      const nextPrimary = primaryTextOfBlock(nextLoc.block);
      if (
        prevLoc.block.type === nextLoc.block.type &&
        prevPrimary !== undefined &&
        nextPrimary !== undefined &&
        sameBlockOwnFields(withPrimaryText(prevLoc.block, ""), withPrimaryText(nextLoc.block, ""))
      ) {
        const diff = computeUnicodeTextDiff(nextId, prevPrimary, nextPrimary);
        if (diff) ops.push(diff);
      } else {
        ops.push({ op: "updateBlock", block: nextLoc.block });
      }
    }
  }

  return ops;
}

function applyDocMutationOpsToBlocks(blocks: readonly DocBlock[], ops: readonly DocMutationOp[]): DocBlock[] {
  let cur: DocBlock[] = [...blocks];
  for (const op of ops) {
    switch (op.op) {
      case "insertBlock": {
        const cleaned = findAndRemoveBlock(cur, op.block.id).blocks;
        if (op.parentId !== undefined) {
          cur = replaceBlockById(cleaned, op.parentId, (parent) => {
            const children = [...(parent.children ?? [])];
            if (op.afterBlockId !== undefined) {
              const pos = children.findIndex((b) => b.id === op.afterBlockId);
              children.splice(pos >= 0 ? pos + 1 : children.length, 0, op.block);
            } else {
              children.unshift(op.block);
            }
            return { ...parent, children };
          });
        } else {
          cur = op.afterBlockId !== undefined ? insertBlockAfter(cleaned, op.afterBlockId, op.block) : [op.block, ...cleaned];
        }
        break;
      }
      case "updateBlock":
        cur = replaceBlockById(cur, op.block.id, () => op.block);
        break;
      case "moveBlock": {
        const removedRes = findAndRemoveBlock(cur, op.blockId);
        if (!removedRes.removed) break;
        const moved = removedRes.removed;
        cur = applyDocMutationOpsToBlocks(removedRes.blocks, [
          {
            op: "insertBlock",
            block: moved,
            ...(op.parentId !== undefined ? { parentId: op.parentId } : {}),
            ...(op.afterBlockId !== undefined ? { afterBlockId: op.afterBlockId } : {}),
          },
        ]);
        break;
      }
      case "deleteBlock":
        cur = deleteBlockById(cur, op.blockId);
        break;
      case "textDiff":
        cur = replaceBlockById(cur, op.blockId, (b) => {
          const curText = primaryTextOfBlock(b);
          if (curText === undefined) return b;
          const chars = [...curText];
          const start = Math.max(0, Math.min(chars.length, op.offset));
          const end = Math.max(start, Math.min(chars.length, start + op.deleteCount));
          const updated = `${chars.slice(0, start).join("")}${op.insert}${chars.slice(end).join("")}`;
          return withPrimaryText(b, updated);
        });
        break;
    }
  }
  return cur;
}

interface UndoEntry {
  readonly undoOps: readonly DocMutationOp[];
  readonly redoOps: readonly DocMutationOp[];
  readonly beforeFocus?: BlockFocusTarget | undefined;
  readonly afterFocus?: BlockFocusTarget | undefined;
}

/** Typing this soon (ms) after the previous keystroke in the same block undoes as one step. */
const UNDO_TYPING_GROUP_MS = 500;

function typingBlockIdOf(ops: readonly DocMutationOp[]): string | undefined {
  let blockId: string | undefined;
  for (const op of ops) {
    if (op.op !== "textDiff" || (blockId !== undefined && op.blockId !== blockId)) return undefined;
    blockId = op.blockId;
  }
  return blockId;
}

/** The doc's one undo history: text fields route Mod-z here instead of keeping their own, so a field's undo is never recorded back as a new edit. */
export class LocalDocUndoStack {
  private undoStack: UndoEntry[] = [];
  private redoStack: UndoEntry[] = [];
  private readonly maxEntries = 100;
  private typingGroup: { readonly blockId: string; readonly at: number } | undefined;

  constructor(private readonly now: () => number = Date.now) {}

  clear(): void {
    this.undoStack = [];
    this.redoStack = [];
    this.typingGroup = undefined;
  }

  canUndo(): boolean {
    return this.undoStack.length > 0;
  }

  canRedo(): boolean {
    return this.redoStack.length > 0;
  }

  record(
    prevBlocks: readonly DocBlock[],
    nextBlocks: readonly DocBlock[],
    focus?: { readonly before?: BlockFocusTarget | undefined; readonly after?: BlockFocusTarget | undefined },
  ): void {
    const redoOps = computeDocMutationOps(prevBlocks, nextBlocks);
    if (redoOps.length === 0) return;
    const undoOps = computeDocMutationOps(nextBlocks, prevBlocks);
    this.redoStack = [];
    const at = this.now();
    const typingBlockId = typingBlockIdOf(redoOps);
    const group = this.typingGroup;
    const last = this.undoStack.at(-1);
    this.typingGroup = typingBlockId !== undefined ? { blockId: typingBlockId, at } : undefined;
    if (last !== undefined && group !== undefined && group.blockId === typingBlockId && at - group.at <= UNDO_TYPING_GROUP_MS) {
      this.undoStack[this.undoStack.length - 1] = {
        undoOps: [...undoOps, ...last.undoOps],
        redoOps: [...last.redoOps, ...redoOps],
        beforeFocus: last.beforeFocus,
        afterFocus: focus?.after ?? last.afterFocus,
      };
      return;
    }
    this.undoStack.push({
      undoOps,
      redoOps,
      beforeFocus: focus?.before,
      afterFocus: focus?.after,
    });
    if (this.undoStack.length > this.maxEntries) {
      this.undoStack.shift();
    }
  }

  undo(currentBlocks: readonly DocBlock[]): { readonly blocks: DocBlock[]; readonly focus?: BlockFocusTarget | undefined } | undefined {
    this.typingGroup = undefined;
    const entry = this.undoStack.pop();
    if (!entry) return undefined;
    this.redoStack.push(entry);
    return {
      blocks: applyDocMutationOpsToBlocks(currentBlocks, entry.undoOps),
      focus: entry.beforeFocus,
    };
  }

  redo(currentBlocks: readonly DocBlock[]): { readonly blocks: DocBlock[]; readonly focus?: BlockFocusTarget | undefined } | undefined {
    this.typingGroup = undefined;
    const entry = this.redoStack.pop();
    if (!entry) return undefined;
    this.undoStack.push(entry);
    return {
      blocks: applyDocMutationOpsToBlocks(currentBlocks, entry.redoOps),
      focus: entry.afterFocus,
    };
  }
}

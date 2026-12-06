import type { DocBlock, DocMutationOp, Suggestion } from "@vibevalley/protocol";

import { walkBlocks } from "../../../../infra/docBlocks";
import { type BlockFocusTarget, requireDocCore } from "./blockTree";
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
  try {
    const parsed: unknown = JSON.parse(raw);
    if (typeof parsed !== "object" || parsed === null || !("blocks" in parsed) || !Array.isArray(parsed.blocks)) {
      return undefined;
    }
    return parsed.blocks.filter(isDocBlockCandidate);
  } catch {
    return undefined;
  }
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
          return orig !== undefined && JSON.stringify(orig) !== JSON.stringify(pb);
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

export function computeDocMutationOps(prevBlocks: readonly DocBlock[], nextBlocks: readonly DocBlock[]): DocMutationOp[] {
  return requireDocCore("docComputeMutationOps")([...prevBlocks], [...nextBlocks]);
}

function applyDocMutationOpsToBlocks(blocks: readonly DocBlock[], ops: readonly DocMutationOp[]): DocBlock[] {
  return requireDocCore("docApplyMutationOps")([...blocks], [...ops]);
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

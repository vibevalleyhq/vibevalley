import type { DocBlock } from "@vibevalley/protocol";

import { collectBlockIds, findBlockById, mapBlocks } from "../../../../infra/docBlocks";
import { coreBridge, richNative, type VvCoreBridge, type VvCoreModule, type VvDocBlocksWithFocus } from "../../../../infra/rich";

export { collectBlockIds, findBlockById };

export interface BlockFocusTarget {
  readonly blockId: string;
  readonly caret?: "start" | "end" | number | undefined;
  readonly itemIndex?: number | undefined;
}

interface TocEntry {
  readonly blockId: string;
  readonly level: number;
  readonly text: string;
}

interface DocStats {
  readonly blockCount: number;
  readonly wordCount: number;
  readonly slideCount: number;
}

export function requireDocCore<K extends keyof VvCoreModule>(name: K): VvCoreModule[K] {
  const override = coreBridge()?.[name];
  if (override !== undefined) return override;
  const nativeBridge: VvCoreBridge | undefined = richNative();
  const native = nativeBridge?.[name];
  if (native !== undefined) return native;
  throw new Error(`VvCore.${name} unavailable`);
}

function fromRustFocus(res: VvDocBlocksWithFocus | null): { readonly blocks: DocBlock[]; readonly focus: BlockFocusTarget } | undefined {
  if (!res) return undefined;
  const caret: BlockFocusTarget["caret"] =
    res.focus.caretKind === "start"
      ? "start"
      : res.focus.caretKind === "end"
        ? "end"
        : res.focus.caretKind === "offset"
          ? (res.focus.caretOffset ?? 0)
          : undefined;
  return {
    blocks: res.blocks,
    focus: { blockId: res.focus.blockId, ...(caret !== undefined ? { caret } : {}) },
  };
}

/** The `column` blocks of a columns block, in order. */
export function columnsOf(block: DocBlock): readonly DocBlock[] {
  return (block.children ?? []).filter((c) => c.type === "column");
}

export function cloneBlockWithFreshIds(block: DocBlock): DocBlock {
  return requireDocCore("docCloneBlock")(block);
}

export function insertBlockAfter(blocks: readonly DocBlock[], afterId: string | undefined, newBlock: DocBlock): DocBlock[] {
  return requireDocCore("docInsertBlock")([...blocks], afterId ?? null, newBlock, false);
}

export function insertBlockBefore(blocks: readonly DocBlock[], beforeId: string | undefined, newBlock: DocBlock): DocBlock[] {
  return requireDocCore("docInsertBlock")([...blocks], beforeId ?? null, newBlock, true);
}

export function replaceBlockById(blocks: readonly DocBlock[], id: string, updater: (block: DocBlock) => DocBlock): DocBlock[] {
  return mapBlocks(blocks, (b) => (b.id === id ? updater(b) : b));
}

export function deleteBlockById(blocks: readonly DocBlock[], id: string): DocBlock[] {
  return requireDocCore("docDeleteBlock")([...blocks], id);
}

export function moveBlockById(blocks: readonly DocBlock[], id: string, direction: "up" | "down"): DocBlock[] {
  return requireDocCore("docMoveBlock")([...blocks], id, direction === "up");
}

export function duplicateBlockById(blocks: readonly DocBlock[], id: string): DocBlock[] {
  return requireDocCore("docDuplicateBlock")([...blocks], id);
}

export function pruneEmptyColumnsContainers(blocks: readonly DocBlock[]): DocBlock[] {
  return requireDocCore("docPruneEmptyColumns")([...blocks]);
}

export function isListItem(block: DocBlock): boolean {
  return block.type === "bulleted" || block.type === "numbered" || block.type === "todo";
}

export function indentBlock(blocks: readonly DocBlock[], id: string): DocBlock[] | undefined {
  return requireDocCore("docIndentBlock")([...blocks], id) ?? undefined;
}

export function outdentBlock(blocks: readonly DocBlock[], id: string): DocBlock[] | undefined {
  return requireDocCore("docOutdentBlock")([...blocks], id) ?? undefined;
}

export function splitListItem(
  blocks: readonly DocBlock[],
  id: string,
  beforeText: string,
  afterText: string,
  newId?: string,
): { readonly blocks: DocBlock[]; readonly focus: BlockFocusTarget } | undefined {
  return fromRustFocus(requireDocCore("docSplitListItem")([...blocks], id, beforeText, afterText, newId ?? null));
}

export function extractTocEntries(blocks: readonly DocBlock[], maxLevel = 3): readonly TocEntry[] {
  return requireDocCore("docTocEntries")([...blocks], maxLevel);
}

export function computeDocStats(blocks: readonly DocBlock[]): DocStats {
  return requireDocCore("docStats")([...blocks]);
}

export function computeSlideIndices(blocks: readonly DocBlock[]): ReadonlyMap<string, number> {
  const entries = requireDocCore("docSlideIndices")([...blocks]);
  return new Map(entries.map((entry) => [entry.blockId, entry.slide]));
}

export function splitBlockAtSelection(
  blocks: readonly DocBlock[],
  blockId: string,
  selStart: number,
  selEnd = selStart,
  newId?: string,
): { readonly blocks: DocBlock[]; readonly focus: BlockFocusTarget } | undefined {
  return fromRustFocus(requireDocCore("docSplitBlock")([...blocks], blockId, selStart, selEnd, newId ?? null));
}

export function mergeBlockBackward(
  blocks: readonly DocBlock[],
  blockId: string,
): { readonly blocks: DocBlock[]; readonly focus: BlockFocusTarget } | undefined {
  return fromRustFocus(requireDocCore("docMergeBackward")([...blocks], blockId));
}

export function neighborBlockId(blocks: readonly DocBlock[], currentId: string, dir: "prev" | "next"): string | undefined {
  return requireDocCore("docNeighborId")([...blocks], currentId, dir === "prev") ?? undefined;
}

export function replaceBlockWithManyById(
  blocks: readonly DocBlock[],
  targetId: string,
  inserted: readonly DocBlock[],
  opts?: { readonly beforeText?: string; readonly afterText?: string },
): { readonly blocks: DocBlock[]; readonly focusBlockId?: string | undefined } {
  const res = requireDocCore("docReplaceWithMany")([...blocks], targetId, [...inserted], opts?.beforeText ?? "", opts?.afterText ?? "");
  return { blocks: res.blocks, focusBlockId: res.focusBlockId ?? undefined };
}

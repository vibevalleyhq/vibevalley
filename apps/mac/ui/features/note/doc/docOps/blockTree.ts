import type { DocBlock } from "@vibevalley/protocol";

import { collectBlockIds, findBlockById, mapBlocks, walkBlocks } from "../../../../infra/docBlocks";
import { backspaceAtStart, listItemEnter } from "./editRules";
import { makeBlockId } from "./slashCommands";

export { collectBlockIds, findBlockById };

/** The `column` blocks of a columns block, in order. */
export function columnsOf(block: DocBlock): readonly DocBlock[] {
  return (block.children ?? []).filter((c) => c.type === "column");
}

export function cloneBlockWithFreshIds(block: DocBlock): DocBlock {
  const children = block.children?.map(cloneBlockWithFreshIds);
  return { ...block, id: makeBlockId(), ...(children !== undefined ? { children } : {}) };
}

export function insertBlockAfter(blocks: readonly DocBlock[], afterId: string | undefined, newBlock: DocBlock): DocBlock[] {
  if (afterId === undefined) return [...blocks, newBlock];
  const res = insertBlockAfterRec(blocks, afterId, newBlock);
  return res.inserted ? res.blocks : [...res.blocks, newBlock];
}

export function insertBlockBefore(blocks: readonly DocBlock[], beforeId: string | undefined, newBlock: DocBlock): DocBlock[] {
  if (beforeId === undefined) return [newBlock, ...blocks];
  const res = insertBlockBeforeRec(blocks, beforeId, newBlock);
  return res.inserted ? res.blocks : [newBlock, ...res.blocks];
}

function insertBlockBeforeRec(blocks: readonly DocBlock[], beforeId: string, newBlock: DocBlock): { readonly blocks: DocBlock[]; readonly inserted: boolean } {
  let inserted = false;
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (!inserted && b.id === beforeId) {
      out.push(newBlock);
      inserted = true;
    }
    let next = b;
    if (!inserted && b.children && b.children.length > 0) {
      const childRes = insertBlockBeforeRec(b.children, beforeId, newBlock);
      if (childRes.inserted) {
        inserted = true;
        next = { ...b, children: childRes.blocks };
      }
    }
    out.push(next);
  }
  return { blocks: out, inserted };
}

function insertBlockAfterRec(blocks: readonly DocBlock[], afterId: string, newBlock: DocBlock): { readonly blocks: DocBlock[]; readonly inserted: boolean } {
  let inserted = false;
  const out: DocBlock[] = [];
  for (const b of blocks) {
    let next = b;
    if (!inserted && b.children && b.children.length > 0) {
      const childRes = insertBlockAfterRec(b.children, afterId, newBlock);
      if (childRes.inserted) {
        inserted = true;
        next = { ...b, children: childRes.blocks };
      }
    }
    out.push(next);
    if (!inserted && b.id === afterId) {
      out.push(newBlock);
      inserted = true;
    }
  }
  return { blocks: out, inserted };
}

export function replaceBlockById(blocks: readonly DocBlock[], id: string, updater: (block: DocBlock) => DocBlock): DocBlock[] {
  return mapBlocks(blocks, (b) => (b.id === id ? updater(b) : b));
}

export function deleteBlockById(blocks: readonly DocBlock[], id: string): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.id === id) continue;
    let next = b;
    if (next.children) {
      next = { ...next, children: deleteBlockById(next.children, id) };
    }
    out.push(next);
  }
  return out;
}

export function moveBlockById(blocks: readonly DocBlock[], id: string, direction: "up" | "down"): DocBlock[] {
  const idx = blocks.findIndex((b) => b.id === id);
  if (idx !== -1) {
    const target = direction === "up" ? idx - 1 : idx + 1;
    if (target < 0 || target >= blocks.length) return [...blocks];
    const next = [...blocks];
    const a = next[idx];
    const b = next[target];
    if (a !== undefined && b !== undefined) {
      next[idx] = b;
      next[target] = a;
    }
    return next;
  }
  return blocks.map((b) => {
    let next = b;
    if (next.children) {
      next = { ...next, children: moveBlockById(next.children, id, direction) };
    }
    return next;
  });
}

export function duplicateBlockById(blocks: readonly DocBlock[], id: string): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.id === id) {
      out.push(b, cloneBlockWithFreshIds(b));
      continue;
    }
    let next = b;
    if (next.children) {
      next = { ...next, children: duplicateBlockById(next.children, id) };
    }
    out.push(next);
  }
  return out;
}

export function findAndRemoveBlock(blocks: readonly DocBlock[], targetId: string): { readonly blocks: DocBlock[]; readonly removed?: DocBlock | undefined } {
  let removed: DocBlock | undefined;
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.id === targetId) {
      removed = b;
      continue;
    }
    let next = b;
    if (removed === undefined && next.children) {
      const res = findAndRemoveBlock(next.children, targetId);
      if (res.removed !== undefined) {
        removed = res.removed;
        next = { ...next, children: res.blocks };
      }
    }
    out.push(next);
  }
  return { blocks: out, removed };
}

export function pruneEmptyColumnsContainers(blocks: readonly DocBlock[]): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.type === "columns" && columnsOf(b).every((col) => (col.children ?? []).length === 0)) continue;
    let next = b;
    if (next.children) {
      next = { ...next, children: pruneEmptyColumnsContainers(next.children) };
    }
    out.push(next);
  }
  return out;
}

/** The block whose `children` hold `id`; none for a top-level block or a missing id. */
export function findParentBlock(blocks: readonly DocBlock[], id: string, parent?: DocBlock): DocBlock | undefined {
  for (const b of blocks) {
    if (b.id === id) return parent;
    if (b.children) {
      const found = findParentBlock(b.children, id, b);
      if (found !== undefined) return found;
    }
  }
  return undefined;
}

/** Whether `block` is one item of a list: bulleted, numbered or a todo. */
export function isListItem(block: DocBlock): boolean {
  return block.type === "bulleted" || block.type === "numbered" || block.type === "todo";
}

function canHoldIndentedChild(block: DocBlock): boolean {
  return block.type !== "columns" && block.type !== "column";
}

/**
 * Tab: `id` becomes the last child of the sibling right before it (opening that sibling if it was folded). None when
 * the block is first among its siblings, the sibling cannot hold children, or the block is a column.
 */
export function indentBlock(blocks: readonly DocBlock[], id: string): DocBlock[] | undefined {
  const parent = findParentBlock(blocks, id);
  const siblings = parent?.children ?? blocks;
  const idx = siblings.findIndex((b) => b.id === id);
  const prev = siblings[idx - 1];
  const moved = siblings[idx];
  if (prev === undefined || moved === undefined || moved.type === "column" || !canHoldIndentedChild(prev)) return undefined;
  const without = deleteBlockById(blocks, id);
  return replaceBlockById(without, prev.id, (p) => {
    const { collapsed: _open, ...rest } = p;
    return { ...rest, children: [...(p.children ?? []), moved] };
  });
}

/** Shift-Tab: `id` leaves its parent and lands right after it. None at the top level or directly inside a column. */
export function outdentBlock(blocks: readonly DocBlock[], id: string): DocBlock[] | undefined {
  const parent = findParentBlock(blocks, id);
  if (parent === undefined || parent.type === "column" || parent.type === "columns") return undefined;
  const moved = findBlockById(blocks, id);
  if (moved === undefined) return undefined;
  return insertBlockAfter(deleteBlockById(blocks, id), parent.id, moved);
}

/**
 * Enter in a list item: the text before the caret stays and a new item of the same kind takes the rest. An empty item
 * leaves the list instead: nested, it moves out one level; at the top it becomes a paragraph.
 */
export function splitListItem(
  blocks: readonly DocBlock[],
  id: string,
  beforeText: string,
  afterText: string,
  newId = makeBlockId(),
): { readonly blocks: DocBlock[]; readonly focus: BlockFocusTarget } | undefined {
  const item = findBlockById(blocks, id);
  if (item === undefined || !isListItem(item)) return undefined;
  const parent = findParentBlock(blocks, id);
  const action = listItemEnter(beforeText === "" && afterText === "", parent !== undefined && isListItem(parent));
  if (action === "outdent") {
    const outdented = outdentBlock(blocks, id);
    if (outdented !== undefined) return { blocks: outdented, focus: { blockId: id, caret: 0 } };
  }
  if (action !== "split") {
    const prose: DocBlock = { id, type: "prose", text: "", ...(item.children !== undefined ? { children: item.children } : {}) };
    return { blocks: replaceBlockById(blocks, id, () => prose), focus: { blockId: id, caret: 0 } };
  }
  const kept = replaceBlockById(blocks, id, (b) => (b.type === "bulleted" || b.type === "numbered" || b.type === "todo" ? { ...b, text: beforeText } : b));
  const next: DocBlock =
    item.type === "todo"
      ? { id: newId, type: "todo", checked: false, text: afterText }
      : { id: newId, type: item.type === "numbered" ? "numbered" : "bulleted", text: afterText };
  return { blocks: insertBlockAfter(kept, id, next), focus: { blockId: newId, caret: 0 } };
}

interface TocEntry {
  readonly blockId: string;
  readonly level: number;
  readonly text: string;
}

export function extractTocEntries(blocks: readonly DocBlock[], maxLevel = 3): readonly TocEntry[] {
  const clampedMax = Math.max(1, Math.min(6, maxLevel));
  const out: TocEntry[] = [];
  walkBlocks(blocks, (b) => {
    if (b.type === "heading" && b.level <= clampedMax && b.text.trim() !== "") {
      out.push({ blockId: b.id, level: b.level, text: b.text.trim() });
    }
  });
  return out;
}

interface DocStats {
  readonly blockCount: number;
  readonly wordCount: number;
  readonly slideCount: number;
}

function countTextWords(text: string | undefined): number {
  if (!text) return 0;
  const trimmed = text.trim();
  if (!trimmed) return 0;
  return trimmed.split(/\s+/u).length;
}

export function computeDocStats(blocks: readonly DocBlock[]): DocStats {
  let blockCount = 0;
  let wordCount = 0;
  let pageBreaks = 0;

  walkBlocks(blocks, (b) => {
    blockCount += 1;
    switch (b.type) {
      case "prose":
      case "heading":
      case "bulleted":
      case "numbered":
      case "todo":
        wordCount += countTextWords(b.text);
        break;
      case "quote":
        wordCount += countTextWords(b.text) + countTextWords(b.attribution);
        break;
      case "toggle":
        wordCount += countTextWords(b.title);
        break;
      case "callout":
        wordCount += countTextWords(b.title) + countTextWords(b.text);
        break;
      case "code":
        wordCount += countTextWords(b.code);
        break;
      case "table":
        for (const h of b.headers) wordCount += countTextWords(h);
        for (const row of b.rows) {
          for (const cell of row) wordCount += countTextWords(cell);
        }
        break;
      case "bookmark":
        wordCount += countTextWords(b.title) + countTextWords(b.description);
        break;
      case "math":
        wordCount += countTextWords(b.expression);
        break;
      case "svgArtifact":
        wordCount += countTextWords(b.title);
        break;
      case "embed":
        wordCount += countTextWords(b.meta?.title) + countTextWords(b.meta?.description) + countTextWords(b.caption);
        break;
      case "motionScene":
      case "widget":
        wordCount += countTextWords(b.title);
        break;
      case "pageBreak":
        pageBreaks += 1;
        break;
      case "columns":
      case "column":
      case "divider":
      case "toc":
      case "kpi":
      case "chart":
      case "diagram":
      case "compare":
      case "media":
      case "preview":
      case "baseEmbed":
      case "issueCard":
      case "issueList":
        break;
    }
  });

  return { blockCount, wordCount, slideCount: pageBreaks + 1 };
}

/** Computes 1-based slide index after each `pageBreak` block in document order. */
export function computeSlideIndices(blocks: readonly DocBlock[]): ReadonlyMap<string, number> {
  const map = new Map<string, number>();
  let slide = 1;
  walkBlocks(blocks, (b) => {
    if (b.type === "pageBreak") {
      slide += 1;
      map.set(b.id, slide);
    }
  });
  return map;
}

export interface BlockFocusTarget {
  readonly blockId: string;
  readonly caret?: "start" | "end" | number | undefined;
  readonly itemIndex?: number | undefined;
}

function splitBlocksInList(
  blocks: readonly DocBlock[],
  blockId: string,
  selStart: number,
  selEnd: number,
  newId: string,
): { readonly blocks: DocBlock[]; readonly focus?: BlockFocusTarget | undefined } {
  const out: DocBlock[] = [];
  let focus: BlockFocusTarget | undefined;

  for (const b of blocks) {
    if (focus === undefined && b.id === blockId) {
      if (b.type === "prose" || b.type === "heading" || b.type === "todo" || b.type === "bulleted" || b.type === "numbered") {
        const s = Math.max(0, Math.min(b.text.length, Math.min(selStart, selEnd)));
        const e = Math.max(0, Math.min(b.text.length, Math.max(selStart, selEnd)));
        const before = b.text.slice(0, s);
        const after = b.text.slice(e);

        if ((b.type === "todo" || b.type === "bulleted" || b.type === "numbered") && b.text === "") {
          out.push({ id: b.id, type: "prose", text: "", ...(b.children !== undefined ? { children: b.children } : {}) });
          focus = { blockId: b.id, caret: 0 };
          continue;
        }
        if (b.type === "heading" && s === 0 && b.text.length > 0) {
          out.push({ id: b.id, type: "prose", text: "" }, { ...b, id: newId, text: after });
          focus = { blockId: newId, caret: 0 };
          continue;
        }
        if (b.type === "heading") {
          out.push({ ...b, text: before }, { id: newId, type: "prose", text: after });
          focus = { blockId: newId, caret: 0 };
          continue;
        }
        if (b.type === "todo") {
          out.push({ ...b, text: before }, { id: newId, type: "todo", checked: false, text: after });
          focus = { blockId: newId, caret: 0 };
          continue;
        }
        if (b.type === "bulleted" || b.type === "numbered") {
          out.push({ ...b, text: before }, { id: newId, type: b.type, text: after });
          focus = { blockId: newId, caret: 0 };
          continue;
        }
        out.push({ ...b, text: before }, { id: newId, type: "prose", text: after });
        focus = { blockId: newId, caret: 0 };
        continue;
      }
    }

    let next = b;
    if (focus === undefined && next.children && next.children.length > 0) {
      const childRes = splitBlocksInList(next.children, blockId, selStart, selEnd, newId);
      if (childRes.focus !== undefined) {
        focus = childRes.focus;
        next = { ...next, children: childRes.blocks };
      }
    }
    out.push(next);
  }

  return { blocks: out, focus };
}

export function splitBlockAtSelection(
  blocks: readonly DocBlock[],
  blockId: string,
  selStart: number,
  selEnd = selStart,
  newId = makeBlockId(),
): { readonly blocks: DocBlock[]; readonly focus: BlockFocusTarget } | undefined {
  const res = splitBlocksInList(blocks, blockId, selStart, selEnd, newId);
  if (res.focus === undefined) return undefined;
  return { blocks: res.blocks, focus: res.focus };
}

type TextHolder = Extract<DocBlock, { type: "prose" | "heading" | "todo" | "quote" | "bulleted" | "numbered" }>;

function holdsText(block: DocBlock): block is TextHolder {
  return (
    block.type === "prose" ||
    block.type === "heading" ||
    block.type === "todo" ||
    block.type === "quote" ||
    block.type === "bulleted" ||
    block.type === "numbered"
  );
}

function mergeBackwardInList(blocks: readonly DocBlock[], blockId: string): { readonly blocks: DocBlock[]; readonly focus?: BlockFocusTarget | undefined } {
  const idx = blocks.findIndex((b) => b.id === blockId);
  if (idx !== -1) {
    const cur = blocks[idx];
    const prev = idx > 0 ? blocks[idx - 1] : undefined;
    const curText = holdsText(cur) ? cur.text : "";
    switch (backspaceAtStart(cur, prev, curText === "")) {
      case "becomeParagraph": {
        const next = [...blocks];
        next[idx] = { id: cur.id, type: "prose", text: curText, ...(cur.children !== undefined ? { children: cur.children } : {}) };
        return { blocks: next, focus: { blockId: cur.id, caret: 0 } };
      }
      case "joinPrevious": {
        if (prev === undefined || !holdsText(prev)) break;
        const joinOffset = prev.text.length;
        const mergedPrev: DocBlock = {
          ...prev,
          text: `${prev.text}${curText}`,
          ...(cur.children !== undefined && cur.children.length > 0 ? { children: [...(prev.children ?? []), ...cur.children] } : {}),
        };
        return { blocks: [...blocks.slice(0, idx - 1), mergedPrev, ...blocks.slice(idx + 1)], focus: { blockId: prev.id, caret: joinOffset } };
      }
      case "removeEmpty":
        if (prev !== undefined) return { blocks: [...blocks.slice(0, idx), ...blocks.slice(idx + 1)], focus: { blockId: prev.id, caret: "end" } };
        break;
      case "nothing":
        break;
    }
    return { blocks: [...blocks] };
  }

  let focus: BlockFocusTarget | undefined;
  const out = blocks.map((b) => {
    let next = b;
    if (focus === undefined && next.children && next.children.length > 0) {
      const childRes = mergeBackwardInList(next.children, blockId);
      if (childRes.focus !== undefined) {
        focus = childRes.focus;
        next = { ...next, children: childRes.blocks };
      }
    }
    return next;
  });
  return { blocks: out, focus };
}

export function mergeBlockBackward(
  blocks: readonly DocBlock[],
  blockId: string,
): { readonly blocks: DocBlock[]; readonly focus: BlockFocusTarget } | undefined {
  const res = mergeBackwardInList(blocks, blockId);
  if (res.focus === undefined) return undefined;
  return { blocks: res.blocks, focus: res.focus };
}

export function neighborBlockId(blocks: readonly DocBlock[], currentId: string, dir: "prev" | "next"): string | undefined {
  const flat: string[] = [];
  walkBlocks(blocks, (b) => flat.push(b.id));
  const idx = flat.indexOf(currentId);
  if (idx === -1) return undefined;
  return dir === "prev" ? flat[idx - 1] : flat[idx + 1];
}

export function replaceBlockWithManyById(
  blocks: readonly DocBlock[],
  targetId: string,
  inserted: readonly DocBlock[],
  opts?: { readonly beforeText?: string; readonly afterText?: string },
): { readonly blocks: DocBlock[]; readonly focusBlockId?: string | undefined } {
  if (inserted.length === 0) return { blocks: [...blocks], focusBlockId: targetId };
  const beforeText = opts?.beforeText ?? "";
  const afterText = opts?.afterText ?? "";
  let focusBlockId: string | undefined;

  const buildReplacement = (original: DocBlock): DocBlock[] => {
    const out: DocBlock[] = [];
    if (beforeText !== "") {
      out.push(
        original.type === "heading"
          ? { id: original.id, type: "heading", level: original.level, text: beforeText }
          : { id: original.id, type: "prose", text: beforeText },
      );
      out.push(...inserted);
    } else {
      const [first, ...rest] = inserted;
      out.push({ ...first, id: original.id });
      out.push(...rest);
    }
    if (afterText !== "") {
      const tail: DocBlock = { id: makeBlockId(), type: "prose", text: afterText };
      out.push(tail);
      focusBlockId = tail.id;
    } else {
      focusBlockId = out.at(-1)?.id;
    }
    return out;
  };

  const walk = (list: readonly DocBlock[]): { readonly list: DocBlock[]; readonly done: boolean } => {
    const out: DocBlock[] = [];
    let done = false;
    for (const b of list) {
      if (!done && b.id === targetId) {
        out.push(...buildReplacement(b));
        done = true;
        continue;
      }
      let next = b;
      if (!done && next.children) {
        const res = walk(next.children);
        if (res.done) {
          done = true;
          next = { ...next, children: res.list };
        }
      }
      out.push(next);
    }
    return { list: out, done };
  };

  const res = walk(blocks);
  return { blocks: res.list, focusBlockId };
}

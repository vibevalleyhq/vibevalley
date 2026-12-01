import type { DocBlock } from "@vibevalley/protocol";

import { walkBlocks } from "../../../../infra/docBlocks";
import { cloneBlockWithFreshIds, pruneEmptyColumnsContainers } from "./blockTree";
import { type BlockType, turnBlockInto } from "./slashCommands";

function flattenSelectableBlockIds(blocks: readonly DocBlock[]): string[] {
  const ids: string[] = [];
  walkBlocks(blocks, (b) => ids.push(b.id));
  return ids;
}

export function selectContiguousBlockIds(blocks: readonly DocBlock[], anchorId: string, focusId: string): ReadonlySet<string> {
  const flat = flattenSelectableBlockIds(blocks);
  const a = flat.indexOf(anchorId);
  const b = flat.indexOf(focusId);
  if (a === -1 && b === -1) return new Set();
  if (a === -1) return new Set([focusId]);
  if (b === -1) return new Set([anchorId]);
  const lo = Math.min(a, b);
  const hi = Math.max(a, b);
  return new Set(flat.slice(lo, hi + 1));
}

export function collectBlocksByIdSet(blocks: readonly DocBlock[], selectedIds: ReadonlySet<string>): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (selectedIds.has(b.id)) {
      out.push(b);
      continue;
    }
    if (b.children) {
      out.push(...collectBlocksByIdSet(b.children, selectedIds));
    }
  }
  return out;
}

export function moveSelectedBlocks(blocks: readonly DocBlock[], selectedIds: ReadonlySet<string>, direction: "up" | "down"): DocBlock[] {
  if (selectedIds.size === 0) return [...blocks];
  const moveInList = (list: readonly DocBlock[]): DocBlock[] => {
    const next = list.map((b) => {
      let cur = b;
      if (cur.children) cur = { ...cur, children: moveInList(cur.children) };
      return cur;
    });
    if (direction === "up") {
      for (let i = 1; i < next.length; i++) {
        if (selectedIds.has(next[i].id) && !selectedIds.has(next[i - 1].id)) {
          const tmp = next[i - 1];
          next[i - 1] = next[i];
          next[i] = tmp;
        }
      }
    } else {
      for (let i = next.length - 2; i >= 0; i--) {
        if (selectedIds.has(next[i].id) && !selectedIds.has(next[i + 1].id)) {
          const tmp = next[i + 1];
          next[i + 1] = next[i];
          next[i] = tmp;
        }
      }
    }
    return next;
  };
  return moveInList(blocks);
}

export function duplicateSelectedBlocks(blocks: readonly DocBlock[], selectedIds: ReadonlySet<string>): DocBlock[] {
  if (selectedIds.size === 0) return [...blocks];
  const walk = (list: readonly DocBlock[]): DocBlock[] => {
    const out: DocBlock[] = [];
    for (const b of list) {
      if (selectedIds.has(b.id)) {
        out.push(b, cloneBlockWithFreshIds(b));
        continue;
      }
      let next = b;
      if (next.children) next = { ...next, children: walk(next.children) };
      out.push(next);
    }
    return out;
  };
  return walk(blocks);
}

export function deleteSelectedBlocks(blocks: readonly DocBlock[], selectedIds: ReadonlySet<string>): DocBlock[] {
  if (selectedIds.size === 0) return [...blocks];
  const walk = (list: readonly DocBlock[]): DocBlock[] => {
    const out: DocBlock[] = [];
    for (const b of list) {
      if (selectedIds.has(b.id)) continue;
      let next = b;
      if (next.children) next = { ...next, children: walk(next.children) };
      out.push(next);
    }
    return out;
  };
  return pruneEmptyColumnsContainers(walk(blocks));
}

export function turnSelectedBlocksInto(
  blocks: readonly DocBlock[],
  selectedIds: ReadonlySet<string>,
  targetType: BlockType,
  opts?: { readonly headingLevel?: 1 | 2 | 3 },
): DocBlock[] {
  if (selectedIds.size === 0) return [...blocks];
  const walk = (list: readonly DocBlock[]): DocBlock[] =>
    list.map((b) => {
      if (selectedIds.has(b.id) && b.type !== "columns" && b.type !== "column") {
        return turnBlockInto(b, targetType, opts);
      }
      let next = b;
      if (next.children) next = { ...next, children: walk(next.children) };
      return next;
    });
  return walk(blocks);
}

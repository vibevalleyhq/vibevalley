import type { DocBlock } from "@vibevalley/protocol";

import { walkBlocks } from "../../../../infra/docBlocks";
import {
  columnsOf,
  findAndRemoveBlock,
  findParentBlock,
  insertBlockAfter,
  insertBlockBefore,
  pruneEmptyColumnsContainers,
  replaceBlockById,
} from "./blockTree";
import { makeBlockId, makeColumn } from "./slashCommands";

export type ColumnsBlock = Extract<DocBlock, { type: "columns" }>;

export { columnsOf };

function columnRatio(column: DocBlock): number {
  return column.type === "column" ? (column.widthRatio ?? 1) : 1;
}

/** Each column's width ratio, 1 when it names none. */
export function columnRatios(block: DocBlock): number[] {
  return columnsOf(block).map(columnRatio);
}

function withColumns(block: ColumnsBlock, columns: readonly DocBlock[]): ColumnsBlock {
  return { ...block, children: [...columns] };
}

export function setColumnsCount(block: ColumnsBlock, count: 2 | 3 | 4): ColumnsBlock {
  const cols = [...columnsOf(block)];
  while (cols.length < count) cols.push(makeColumn());
  if (cols.length > count) {
    const trimmed = cols.slice(0, count);
    const overflow = cols.slice(count).flatMap((c) => c.children ?? []);
    const last = trimmed[count - 1];
    if (last !== undefined && overflow.length > 0) {
      trimmed[count - 1] = { ...last, children: [...(last.children ?? []), ...overflow] };
    }
    return withColumns(block, trimmed);
  }
  return withColumns(block, cols);
}

export function insertColumnAt(block: ColumnsBlock, index: number): ColumnsBlock {
  const cols = [...columnsOf(block)];
  if (cols.length >= 4) return block;
  cols.splice(Math.max(0, Math.min(cols.length, index)), 0, makeColumn());
  return withColumns(block, cols);
}

/** Removes one column, moving its content into a neighbour; with two columns left the row dissolves into its content. */
export function removeColumnAt(blocks: readonly DocBlock[], columnsBlockId: string, colIndex: number): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.id === columnsBlockId && b.type === "columns") {
      const cols = columnsOf(b);
      if (colIndex < 0 || colIndex >= cols.length) {
        out.push(b);
        continue;
      }
      if (cols.length <= 2) {
        out.push(...cols.flatMap((c) => c.children ?? []));
        continue;
      }
      const removed = cols[colIndex]?.children ?? [];
      const nextCols = cols.filter((_, idx) => idx !== colIndex);
      const mergeIdx = Math.min(colIndex, nextCols.length - 1);
      const target = nextCols[mergeIdx];
      if (removed.length > 0 && target !== undefined) {
        nextCols[mergeIdx] = { ...target, children: [...(target.children ?? []), ...removed] };
      }
      out.push(withColumns(b, nextCols));
      continue;
    }
    out.push(b.children ? { ...b, children: removeColumnAt(b.children, columnsBlockId, colIndex) } : b);
  }
  return out;
}

function setColumnRatio(column: DocBlock, ratio: number | undefined): DocBlock {
  if (column.type !== "column") return column;
  if (ratio === undefined) {
    const { widthRatio: _removed, ...rest } = column;
    return rest;
  }
  return { ...column, widthRatio: ratio };
}

export function setColumnsRatioPreset(block: ColumnsBlock, ratios: readonly number[]): ColumnsBlock {
  return withColumns(
    block,
    columnsOf(block).map((col, idx) => setColumnRatio(col, ratios[idx] ?? 1)),
  );
}

export function resetColumnsRatio(block: ColumnsBlock): ColumnsBlock {
  return withColumns(
    block,
    columnsOf(block).map((col) => setColumnRatio(col, undefined)),
  );
}

export function updateColumnWidthRatios(block: ColumnsBlock, ratios: readonly number[]): ColumnsBlock {
  return withColumns(
    block,
    columnsOf(block).map((col, idx) => {
      const nextRatio = ratios[idx];
      return nextRatio !== undefined && Number.isFinite(nextRatio) && nextRatio > 0 ? setColumnRatio(col, Math.round(nextRatio * 100) / 100) : col;
    }),
  );
}

export function unstackColumnsById(blocks: readonly DocBlock[], columnsBlockId: string): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.id === columnsBlockId && b.type === "columns") {
      out.push(...columnsOf(b).flatMap((c) => c.children ?? []));
      continue;
    }
    out.push(b.children ? { ...b, children: unstackColumnsById(b.children, columnsBlockId) } : b);
  }
  return out;
}

export type BlockDropTarget =
  | { readonly kind: "before"; readonly targetBlockId: string }
  | { readonly kind: "after"; readonly targetBlockId: string }
  | { readonly kind: "column-left"; readonly targetBlockId: string }
  | { readonly kind: "column-right"; readonly targetBlockId: string }
  | { readonly kind: "into-column"; readonly columnId: string };

function findBlockShallowOrNested(blocks: readonly DocBlock[], id: string): DocBlock | undefined {
  let found: DocBlock | undefined;
  walkBlocks(blocks, (b) => {
    if (found === undefined && b.id === id) found = b;
  });
  return found;
}

function isDescendantBlock(container: DocBlock, targetId: string): boolean {
  let matched = false;
  if (container.children) {
    walkBlocks(container.children, (b) => {
      if (b.id === targetId) matched = true;
    });
  }
  return matched;
}

/** Moves `draggedId` onto `target`, creating 2-column layouts on `column-left`/`column-right` and preventing nested `Columns`. */
export function moveBlockToDropTarget(blocks: readonly DocBlock[], draggedId: string, target: BlockDropTarget): DocBlock[] {
  const draggedBlock = findBlockShallowOrNested(blocks, draggedId);
  if (!draggedBlock) return [...blocks];

  if (target.kind === "before" || target.kind === "after") {
    if (draggedId === target.targetBlockId) return [...blocks];
    if (isDescendantBlock(draggedBlock, target.targetBlockId)) return [...blocks];
    const removedRes = findAndRemoveBlock(blocks, draggedId);
    if (!removedRes.removed) return [...blocks];
    const inserted =
      target.kind === "before"
        ? insertBlockBefore(removedRes.blocks, target.targetBlockId, removedRes.removed)
        : insertBlockAfter(removedRes.blocks, target.targetBlockId, removedRes.removed);
    return pruneEmptyColumnsContainers(inserted);
  }

  if (draggedBlock.type === "columns" || draggedBlock.type === "column") {
    return [...blocks];
  }

  if (target.kind === "into-column") {
    const removedRes = findAndRemoveBlock(blocks, draggedId);
    if (!removedRes.removed) return [...blocks];
    const moved = removedRes.removed;
    const updated = replaceBlockById(removedRes.blocks, target.columnId, (col) =>
      col.type === "column" ? { ...col, children: [...(col.children ?? []), moved] } : col,
    );
    return pruneEmptyColumnsContainers(updated);
  }

  if (draggedId === target.targetBlockId) return [...blocks];
  const targetBlock = findBlockShallowOrNested(blocks, target.targetBlockId);
  if (!targetBlock || targetBlock.type === "columns" || targetBlock.type === "column") return [...blocks];
  // A block inside a column becomes a new column of that row instead of nesting a second row.
  const hostColumn = findParentBlock(blocks, target.targetBlockId);
  const hostColumns = hostColumn?.type === "column" ? findParentBlock(blocks, hostColumn.id) : undefined;
  if (hostColumn !== undefined && hostColumns?.type === "columns") {
    const cols = columnsOf(hostColumns);
    if (cols.length >= 4) return [...blocks];
    const removedRes = findAndRemoveBlock(blocks, draggedId);
    if (!removedRes.removed) return [...blocks];
    const moved = removedRes.removed;
    const targetColIdx = Math.max(
      0,
      cols.findIndex((c) => c.id === hostColumn.id),
    );
    const insertColIdx = target.kind === "column-left" ? targetColIdx : targetColIdx + 1;
    const updated = replaceBlockById(removedRes.blocks, hostColumns.id, (colBlock) => {
      if (colBlock.type !== "columns") return colBlock;
      const nextCols = [...columnsOf(colBlock)];
      nextCols.splice(insertColIdx, 0, makeColumn(makeBlockId("col"), [moved]));
      return withColumns(colBlock, nextCols);
    });
    return pruneEmptyColumnsContainers(updated);
  }

  const removedRes = findAndRemoveBlock(blocks, draggedId);
  if (!removedRes.removed) return [...blocks];
  const moved = removedRes.removed;
  const synthesized = replaceBlockById(removedRes.blocks, target.targetBlockId, (tb) => {
    const left = target.kind === "column-left" ? moved : tb;
    const right = target.kind === "column-left" ? tb : moved;
    return { id: makeBlockId("cols"), type: "columns", children: [makeColumn(makeBlockId("col"), [left]), makeColumn(makeBlockId("col"), [right])] };
  });
  return pruneEmptyColumnsContainers(synthesized);
}

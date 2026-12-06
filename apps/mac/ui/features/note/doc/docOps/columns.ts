import type { DocBlock } from "@vibevalley/protocol";

import { columnsOf, requireDocCore } from "./blockTree";

export type ColumnsBlock = Extract<DocBlock, { type: "columns" }>;

export { columnsOf };

export type BlockDropTarget =
  | { readonly kind: "before"; readonly targetBlockId: string }
  | { readonly kind: "after"; readonly targetBlockId: string }
  | { readonly kind: "column-left"; readonly targetBlockId: string }
  | { readonly kind: "column-right"; readonly targetBlockId: string }
  | { readonly kind: "into-column"; readonly columnId: string };

function asColumns(block: DocBlock, fallback: ColumnsBlock): ColumnsBlock {
  return block.type === "columns" ? block : fallback;
}

/** Each column's width ratio, 1 when it names none. */
export function columnRatios(block: DocBlock): number[] {
  return columnsOf(block).map((col) => (col.type === "column" ? (col.widthRatio ?? 1) : 1));
}

export function setColumnsCount(block: ColumnsBlock, count: 2 | 3 | 4): ColumnsBlock {
  return asColumns(requireDocCore("docSetColumnsCount")(block, count), block);
}

export function insertColumnAt(block: ColumnsBlock, index: number): ColumnsBlock {
  return asColumns(requireDocCore("docInsertColumnAt")(block, index), block);
}

/** Removes one column, moving its content into a neighbour; with two columns left the row dissolves into its content. */
export function removeColumnAt(blocks: readonly DocBlock[], columnsBlockId: string, colIndex: number): DocBlock[] {
  return requireDocCore("docRemoveColumnAt")([...blocks], columnsBlockId, colIndex);
}

export function setColumnsRatioPreset(block: ColumnsBlock, ratios: readonly number[]): ColumnsBlock {
  return asColumns(requireDocCore("docColumnsRatios")(block, "preset", [...ratios]), block);
}

export function resetColumnsRatio(block: ColumnsBlock): ColumnsBlock {
  return asColumns(requireDocCore("docColumnsRatios")(block, "reset", []), block);
}

export function updateColumnWidthRatios(block: ColumnsBlock, ratios: readonly number[]): ColumnsBlock {
  return asColumns(requireDocCore("docColumnsRatios")(block, "update", [...ratios]), block);
}

export function unstackColumnsById(blocks: readonly DocBlock[], columnsBlockId: string): DocBlock[] {
  return requireDocCore("docUnstackColumns")([...blocks], columnsBlockId);
}

/** Moves `draggedId` onto `target`, creating 2-column layouts on `column-left`/`column-right` and preventing nested `Columns`. */
export function moveBlockToDropTarget(blocks: readonly DocBlock[], draggedId: string, target: BlockDropTarget): DocBlock[] {
  const targetId = target.kind === "into-column" ? target.columnId : target.targetBlockId;
  return requireDocCore("docMoveToDropTarget")([...blocks], draggedId, target.kind, targetId);
}

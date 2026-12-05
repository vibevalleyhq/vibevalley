import { signal, type ViewRef } from "nsh";

import type { DocBlock } from "@vibevalley/protocol";

import { columnsOf, deleteBlockById, findBlockById, makeBlockId, moveBlockToDropTarget, replaceBlockById } from "./docOps";

export const MAX_MEDIA_ROW_COLUMNS = 4;
export const activeMediaDragId = signal<string | undefined>(undefined);
export type MediaDropSide = "left" | "right" | "before" | "after";
export const activeMediaDropPreview = signal<{ readonly targetId: string; readonly side: MediaDropSide } | undefined>(undefined);

interface DropBox {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

export const dropTargetRefs = new Map<string, () => ViewRef | undefined>();
export const measuredDropBoxes = new Map<string, DropBox>();

export function refreshDropBoxes(): void {
  for (const [id, getRef] of dropTargetRefs) {
    const ref = getRef();
    if (!ref) continue;
    void ref.measure().then(
      (m) => {
        if (m) {
          measuredDropBoxes.set(id, {
            x: m.pagePosition.x,
            y: m.pagePosition.y,
            width: m.bounds.size.width,
            height: m.bounds.size.height,
          });
        }
      },
      () => {},
    );
  }
}

export function hitMediaDropTarget(
  draggedId: string,
  pageX: number,
  pageY: number,
  blocks: readonly DocBlock[],
): { readonly targetId: string; readonly side: MediaDropSide } | undefined {
  let columnsMatch: { readonly targetId: string; readonly side: MediaDropSide } | undefined;
  let verticalFallback: { readonly targetId: string; readonly side: "before" | "after" } | undefined;
  for (const [targetId, box] of measuredDropBoxes) {
    if (targetId === draggedId) continue;
    if (pageY < box.y - 4 || pageY > box.y + box.height + 4) continue;
    if (pageX < box.x - 8 || pageX > box.x + box.width + 8) continue;
    const targetBlock = findBlockById(blocks, targetId);
    if (!targetBlock) continue;
    const edgeW = Math.max(36, Math.min(72, box.width * 0.28));
    const verticalSide: "before" | "after" = pageY < box.y + box.height / 2 ? "before" : "after";
    if (targetBlock.type === "media") {
      if (pageX >= box.x && pageX <= box.x + edgeW) return { targetId, side: "left" };
      if (pageX >= box.x + box.width - edgeW && pageX <= box.x + box.width + 8) return { targetId, side: "right" };
      return { targetId, side: verticalSide };
    }
    if (targetBlock.type === "columns") {
      const remainingCols = columnsOf(targetBlock).filter((col) => (col.children ?? []).some((cb) => cb.id !== draggedId));
      if (remainingCols.length > 0 && remainingCols.length < MAX_MEDIA_ROW_COLUMNS) {
        if (pageX >= box.x && pageX <= box.x + edgeW) columnsMatch = { targetId, side: "left" };
        else if (pageX >= box.x + box.width - edgeW && pageX <= box.x + box.width + 8) columnsMatch = { targetId, side: "right" };
      }
      if (pageY <= box.y + 8) verticalFallback ??= { targetId, side: "before" };
      else if (pageY >= box.y + box.height - 8) verticalFallback ??= { targetId, side: "after" };
      continue;
    }
    verticalFallback ??= { targetId, side: verticalSide };
  }
  return columnsMatch ?? verticalFallback;
}

function pruneMediaColumns(blocks: readonly DocBlock[]): DocBlock[] {
  const out: DocBlock[] = [];
  for (const b of blocks) {
    if (b.type === "columns") {
      const cols = columnsOf(b);
      const nonEmpty = cols.filter((c) => (c.children ?? []).length > 0);
      if (nonEmpty.length === 0) continue;
      if (nonEmpty.length === 1 && nonEmpty[0] !== undefined) {
        out.push(...(nonEmpty[0].children ?? []));
        continue;
      }
      out.push(nonEmpty.length === cols.length ? b : { ...b, children: nonEmpty });
      continue;
    }
    if (b.children) {
      out.push({ ...b, children: pruneMediaColumns(b.children) });
      continue;
    }
    out.push(b);
  }
  return out;
}

export function arrangeMediaBlocksSideBySide(blocks: readonly DocBlock[], draggedId: string, targetId: string, side: "left" | "right"): DocBlock[] {
  if (draggedId === targetId) return [...blocks];
  const draggedBlock = findBlockById(blocks, draggedId);
  const targetBlock = findBlockById(blocks, targetId);
  if (!draggedBlock || !targetBlock || draggedBlock.type === "columns") return [...blocks];

  if (targetBlock.type === "columns") {
    const remainingCols = columnsOf(targetBlock)
      .map((col) => ({ ...col, children: (col.children ?? []).filter((cb) => cb.id !== draggedId) }))
      .filter((col) => col.children.length > 0);
    if (remainingCols.length === 0 || remainingCols.length >= MAX_MEDIA_ROW_COLUMNS) {
      return [...blocks];
    }
    const withoutDragged = deleteBlockById(blocks, draggedId);
    const newCol: DocBlock = { id: makeBlockId("col"), type: "column", children: [draggedBlock] };
    const nextCols = side === "left" ? [newCol, ...remainingCols] : [...remainingCols, newCol];
    const replaced = replaceBlockById(withoutDragged, targetBlock.id, () => ({
      ...targetBlock,
      children: nextCols,
    }));
    return pruneMediaColumns(replaced);
  }

  const moved = moveBlockToDropTarget(blocks, draggedId, {
    kind: side === "left" ? "column-left" : "column-right",
    targetBlockId: targetId,
  });
  return pruneMediaColumns(moved);
}

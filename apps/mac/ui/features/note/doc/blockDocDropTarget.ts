import { signal, untracked, type ViewRef } from "nsh";

import type { DocBlock } from "@vibevalley/protocol";

import { type BlockDropTarget, columnsOf, findBlockById, moveBlockToDropTarget, selectContiguousBlockIds } from "./docOps";

export interface LayoutBox {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

const pendingLayoutBatches = new WeakMap<object, Map<string, LayoutBox>>();

export function updateLayoutMap(
  sig: { (): ReadonlyMap<string, LayoutBox>; set(next: ReadonlyMap<string, LayoutBox>): void },
  id: string,
  bounds: LayoutBox,
): boolean {
  const queued = pendingLayoutBatches.get(sig);
  const prev = queued?.get(id) ?? untracked(sig).get(id);
  if (
    prev &&
    Math.abs(prev.x - bounds.x) <= 0.5 &&
    Math.abs(prev.y - bounds.y) <= 0.5 &&
    Math.abs(prev.width - bounds.width) <= 0.5 &&
    Math.abs(prev.height - bounds.height) <= 0.5
  ) {
    return false;
  }
  if (queued) {
    queued.set(id, bounds);
    return true;
  }
  const batch = new Map<string, LayoutBox>([[id, bounds]]);
  pendingLayoutBatches.set(sig, batch);
  queueMicrotask(() => {
    pendingLayoutBatches.delete(sig);
    const next = new Map(untracked(sig));
    for (const [k, v] of batch) next.set(k, v);
    sig.set(next);
  });
  return true;
}

function findBlockAtLocalY(vis: readonly DocBlock[], layouts: ReadonlyMap<string, LayoutBox>, ly: number): DocBlock | undefined {
  if (vis.length === 0) return undefined;
  for (const b of vis) {
    const box = layouts.get(b.id);
    if (box && ly >= box.y && ly <= box.y + box.height) return b;
  }
  const first = vis[0];
  const firstBox = first !== undefined ? layouts.get(first.id) : undefined;
  if (first !== undefined && firstBox && ly < firstBox.y) return first;
  return vis.at(-1);
}

function computeBlockDropTarget(params: {
  readonly draggedId: string;
  readonly local: { readonly x: number; readonly y: number };
  readonly blocks: readonly DocBlock[];
  readonly visibleBlocks: readonly DocBlock[];
  readonly blockLayouts: ReadonlyMap<string, LayoutBox>;
  readonly nestedBlockLayouts: ReadonlyMap<string, LayoutBox>;
  readonly columnLayouts: ReadonlyMap<string, LayoutBox>;
  readonly embedded: boolean;
}): BlockDropTarget | undefined {
  const { draggedId, local, blocks, visibleBlocks: vis, blockLayouts: layouts, nestedBlockLayouts: childMap, columnLayouts: colMap, embedded } = params;
  const draggedIsColumns = findBlockById(blocks, draggedId)?.type === "columns";

  // Each child's box is relative to its parent's children list (`<id>:children`), which sits in the parent's own box.
  const hitChildList = (children: readonly DocBlock[], listTop: number): BlockDropTarget | undefined => {
    for (const child of children) {
      if (child.id === draggedId) continue;
      const childBox = childMap.get(child.id);
      if (!childBox) continue;
      const childTop = listTop + childBox.y;
      if (local.y < childTop || local.y > childTop + childBox.height) continue;
      return (
        hitNestedChildren(child, childTop) ??
        (local.y < childTop + childBox.height * 0.5 ? { kind: "before", targetBlockId: child.id } : { kind: "after", targetBlockId: child.id })
      );
    }
    return undefined;
  };
  const hitNestedChildren = (parent: DocBlock, parentTop: number): BlockDropTarget | undefined => {
    if (parent.collapsed === true || parent.type === "columns") return undefined;
    const list = childMap.get(`${parent.id}:children`);
    return list ? hitChildList(parent.children ?? [], parentTop + list.y) : undefined;
  };

  for (const b of vis) {
    const box = layouts.get(b.id);
    if (!box) continue;
    if (local.y < box.y - 4 || local.y > box.y + box.height + 4) continue;
    if (b.id === draggedId) return undefined;

    if (b.type === "columns" && !draggedIsColumns) {
      if (local.y <= box.y + 8) return { kind: "before", targetBlockId: b.id };
      if (local.y >= box.y + box.height - 8) return { kind: "after", targetBlockId: b.id };
      const cols = columnsOf(b);
      const ratioOf = (col: DocBlock) => Math.max(0.2, col.type === "column" ? (col.widthRatio ?? 1) : 1);
      const contentLeft = box.x + (embedded ? 0 : 44);
      const contentWidth = Math.max(120, box.width - (embedded ? 0 : 44));
      const totalRatio = cols.reduce((acc, c) => acc + ratioOf(c), 0);
      let cursorX = contentLeft;
      for (let i = 0; i < cols.length; i += 1) {
        const col = cols[i];
        if (col === undefined) continue;
        const w = (contentWidth * ratioOf(col)) / Math.max(0.2, totalRatio);
        if (local.x <= cursorX + w || i === cols.length - 1) {
          const colBox = colMap.get(col.id);
          if (colBox) {
            const hit = hitChildList(col.children ?? [], box.y + colBox.y);
            if (hit) return hit;
          }
          return { kind: "into-column", columnId: col.id };
        }
        cursorX += w;
      }
    }

    if (b.type !== "columns" && (b.children ?? []).length > 0) {
      const hit = hitNestedChildren(b, box.y);
      if (hit) return hit;
    }

    if (!draggedIsColumns && b.type !== "columns") {
      const contentLeft = box.x + (embedded ? 0 : 36);
      const rightEdge = box.x + box.width;
      if (local.x >= contentLeft && local.x <= contentLeft + 24) {
        return { kind: "column-left", targetBlockId: b.id };
      }
      if (local.x >= rightEdge - 24 && local.x <= rightEdge + 8) {
        return { kind: "column-right", targetBlockId: b.id };
      }
    }

    return local.y < box.y + box.height * 0.5 ? { kind: "before", targetBlockId: b.id } : { kind: "after", targetBlockId: b.id };
  }

  const first = vis[0];
  const last = vis.at(-1);
  const firstBox = first !== undefined ? layouts.get(first.id) : undefined;
  if (first !== undefined && firstBox && local.y < firstBox.y && first.id !== draggedId) {
    return { kind: "before", targetBlockId: first.id };
  }
  if (last !== undefined && last.id !== draggedId) {
    return { kind: "after", targetBlockId: last.id };
  }
  return undefined;
}

interface WritableSignal<T> {
  (): T;
  set(next: T): void;
}

interface PagePoint {
  readonly x: number;
  readonly y: number;
}

export interface BlockDocPointerDeps {
  readonly blocks: () => readonly DocBlock[];
  readonly visibleBlocks: () => readonly DocBlock[];
  readonly blockLayouts: () => ReadonlyMap<string, LayoutBox>;
  readonly nestedBlockLayouts: () => ReadonlyMap<string, LayoutBox>;
  readonly columnLayouts: () => ReadonlyMap<string, LayoutBox>;
  readonly embedded: () => boolean;
  readonly getListRef: () => ViewRef | undefined;
  readonly selectedBlockIds: WritableSignal<ReadonlySet<string>>;
  readonly selectionAnchorId: WritableSignal<string | undefined>;
  readonly onSelectBlockPress: (blockId: string, shiftKey: boolean) => void;
  readonly commitBlocks: (next: readonly DocBlock[]) => void;
}

export function createBlockDocPointerController(deps: BlockDocPointerDeps) {
  const pointerSelecting = signal<{ readonly anchorId: string; readonly active: boolean; readonly startY: number } | undefined>(undefined);
  const draggingBlock = signal<{ readonly draggedId: string; readonly startX: number; readonly startY: number; readonly active: boolean } | undefined>(
    undefined,
  );
  const dropTarget = signal<BlockDropTarget | undefined>(undefined);
  const listPageOrigin = signal<PagePoint | undefined>(undefined);

  const refreshListPageOrigin = () => {
    void deps
      .getListRef()
      ?.measure()
      .then((m) => {
        if (!m) return;
        const prev = untracked(listPageOrigin);
        if (prev && Math.abs(prev.x - m.pagePosition.x) <= 0.5 && Math.abs(prev.y - m.pagePosition.y) <= 0.5) return;
        listPageOrigin.set({ x: m.pagePosition.x, y: m.pagePosition.y });
      });
  };

  const resolveListLocalPoint = (pagePosition: PagePoint): PagePoint | undefined => {
    const origin = untracked(listPageOrigin);
    if (!origin) return undefined;
    return { x: pagePosition.x - origin.x, y: pagePosition.y - origin.y };
  };

  const findBlockAtY = (ly: number): DocBlock | undefined => findBlockAtLocalY(untracked(deps.visibleBlocks), untracked(deps.blockLayouts), ly);

  const computeDropTargetAtPoint = (draggedId: string, pagePos: PagePoint): BlockDropTarget | undefined => {
    const local = resolveListLocalPoint(pagePos);
    if (!local) return undefined;
    return computeBlockDropTarget({
      draggedId,
      local,
      blocks: untracked(deps.blocks),
      visibleBlocks: untracked(deps.visibleBlocks),
      blockLayouts: untracked(deps.blockLayouts),
      nestedBlockLayouts: untracked(deps.nestedBlockLayouts),
      columnLayouts: untracked(deps.columnLayouts),
      embedded: deps.embedded(),
    });
  };

  const handleStartDragBlock = (blockId: string, pagePosition: PagePoint, shiftKey: boolean) => {
    if (shiftKey) {
      deps.onSelectBlockPress(blockId, true);
      return;
    }
    refreshListPageOrigin();
    draggingBlock.set({ draggedId: blockId, startX: pagePosition.x, startY: pagePosition.y, active: false });
    dropTarget.set(undefined);
  };

  const handlePressDown = (e: { readonly pagePosition: PagePoint; readonly modifiers: { readonly shift: boolean } }) => {
    if (untracked(draggingBlock)) return;
    refreshListPageOrigin();
    const local = resolveListLocalPoint(e.pagePosition);
    if (!local) return;
    const hit = findBlockAtY(local.y);
    if (!hit) return;
    if (e.modifiers.shift) {
      deps.onSelectBlockPress(hit.id, true);
      return;
    }
    pointerSelecting.set({ anchorId: hit.id, active: false, startY: e.pagePosition.y });
  };

  const handleMouseMove = (e: { readonly pagePosition: PagePoint }) => {
    const drag = untracked(draggingBlock);
    if (drag) {
      const movedDist = Math.hypot(e.pagePosition.x - drag.startX, e.pagePosition.y - drag.startY);
      if (!drag.active && movedDist >= 4) {
        draggingBlock.set({ ...drag, active: true });
      }
      if (drag.active || movedDist >= 4) {
        dropTarget.set(computeDropTargetAtPoint(drag.draggedId, e.pagePosition));
      }
      return;
    }
    const selDrag = untracked(pointerSelecting);
    if (selDrag) {
      if (!selDrag.active && Math.abs(e.pagePosition.y - selDrag.startY) >= 12) {
        pointerSelecting.set({ ...selDrag, active: true });
      }
      if (selDrag.active || Math.abs(e.pagePosition.y - selDrag.startY) >= 12) {
        const local = resolveListLocalPoint(e.pagePosition);
        if (!local) return;
        const hit = findBlockAtY(local.y);
        if (hit) {
          deps.selectionAnchorId.set(selDrag.anchorId);
          deps.selectedBlockIds.set(selectContiguousBlockIds(untracked(deps.blocks), selDrag.anchorId, hit.id));
        }
      }
    }
  };

  const handleMouseUp = (e: { readonly pagePosition: PagePoint }) => {
    const drag = untracked(draggingBlock);
    if (drag) {
      const target = untracked(dropTarget) ?? (drag.active ? computeDropTargetAtPoint(drag.draggedId, e.pagePosition) : undefined);
      draggingBlock.set(undefined);
      dropTarget.set(undefined);
      if (drag.active && target) {
        deps.commitBlocks(moveBlockToDropTarget(untracked(deps.blocks), drag.draggedId, target));
      }
      return;
    }
    if (untracked(pointerSelecting)) {
      pointerSelecting.set(undefined);
    }
  };

  const handleMouseLeave = () => {
    if (untracked(pointerSelecting)) pointerSelecting.set(undefined);
  };

  const reset = () => {
    pointerSelecting.set(undefined);
    draggingBlock.set(undefined);
    dropTarget.set(undefined);
  };

  return {
    dropTarget,
    listPageOrigin,
    refreshListPageOrigin,
    handleStartDragBlock,
    handlePressDown,
    handleMouseMove,
    handleMouseUp,
    handleMouseLeave,
    reset,
  };
}

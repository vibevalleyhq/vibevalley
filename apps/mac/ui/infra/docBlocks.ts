import type { DocBlock, DocColumn } from "@vibevalley/protocol";

function visitBlocksUntil(blocks: readonly DocBlock[], visitor: (block: DocBlock) => boolean): boolean {
  for (const block of blocks) {
    if (visitor(block)) return true;
    if (block.children && block.children.length > 0 && visitBlocksUntil(block.children, visitor)) {
      return true;
    }
    if (block.type === "columns") {
      for (const col of block.columns) {
        if (visitBlocksUntil(col.blocks, visitor)) return true;
      }
    }
  }
  return false;
}

/**
 * Exhaustively visits every `DocBlock` in pre-order across top-level blocks,
 * nested `children` (including `toggle` sub-blocks), and `columns` cells.
 */
export function visitBlocks(blocks: readonly DocBlock[], visitor: (block: DocBlock) => void): void {
  visitBlocksUntil(blocks, (block) => {
    visitor(block);
    return false;
  });
}

/**
 * Recursively transforms every `DocBlock` across `children` and `columns`, returning updated copies
 * only along branches whose blocks change.
 */
export function mapBlocks(blocks: readonly DocBlock[], mapper: (block: DocBlock) => DocBlock): DocBlock[] {
  return blocks.map((block) => {
    let next: DocBlock = block;
    if (block.children && block.children.length > 0) {
      next = { ...next, children: mapBlocks(block.children, mapper) };
    }
    if (next.type === "columns") {
      const columns: DocColumn[] = next.columns.map((col) => ({
        ...col,
        blocks: mapBlocks(col.blocks, mapper),
      }));
      next = { ...next, columns };
    }
    return mapper(next);
  });
}

/** Finds the first `DocBlock` matching `id` anywhere in the document tree (including `columns` and `children`). */
export function findBlockById(blocks: readonly DocBlock[], id: string): DocBlock | undefined {
  let found: DocBlock | undefined;
  visitBlocksUntil(blocks, (block) => {
    if (block.id === id) {
      found = block;
      return true;
    }
    return false;
  });
  return found;
}

/** Collects every `DocBlock.id` across the document tree (including `columns` and `children`). */
export function collectBlockIds(blocks: readonly DocBlock[]): Set<string> {
  const ids = new Set<string>();
  visitBlocks(blocks, (block) => {
    ids.add(block.id);
  });
  return ids;
}

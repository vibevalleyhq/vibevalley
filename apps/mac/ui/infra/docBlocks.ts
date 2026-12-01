import type { DocBlock } from "@vibevalley/protocol";

function visitBlocksUntil(blocks: readonly DocBlock[], visitor: (block: DocBlock) => boolean): boolean {
  for (const block of blocks) {
    if (visitor(block)) return true;
    if (block.children && block.children.length > 0 && visitBlocksUntil(block.children, visitor)) {
      return true;
    }
  }
  return false;
}

/** Visits every `DocBlock` in pre-order, parents before their `children`. */
export function walkBlocks(blocks: readonly DocBlock[], visitor: (block: DocBlock) => void): void {
  visitBlocksUntil(blocks, (block) => {
    visitor(block);
    return false;
  });
}

/** Transforms every `DocBlock` bottom-up through `children`, copying only the branches whose blocks change. */
export function mapBlocks(blocks: readonly DocBlock[], mapper: (block: DocBlock) => DocBlock): DocBlock[] {
  return blocks.map((block) => {
    const next: DocBlock = block.children && block.children.length > 0 ? { ...block, children: mapBlocks(block.children, mapper) } : block;
    return mapper(next);
  });
}

/** Finds the first `DocBlock` matching `id` anywhere in the block tree. */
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

/** Collects every `DocBlock.id` across the block tree. */
export function collectBlockIds(blocks: readonly DocBlock[]): Set<string> {
  const ids = new Set<string>();
  walkBlocks(blocks, (block) => {
    ids.add(block.id);
  });
  return ids;
}

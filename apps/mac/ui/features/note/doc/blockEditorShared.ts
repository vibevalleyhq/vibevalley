import { computed, effect, keymap, signal, untracked } from "nsh";

import type { DocBlock } from "@vibevalley/protocol";

import { isListItem } from "./docOps";

export interface FocusRequest {
  readonly blockId: string;
  readonly caret?: "start" | "end" | number | undefined;
  readonly itemIndex?: number | undefined;
  readonly seq: number;
}

export interface BlockEditorCaretRect {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

/** Unregistering leaves a newer registration for the same block alone: a block's fields come and go in no fixed order. */
export type RegisterCaretResolver = (blockId: string, resolver: (charOffset: number) => BlockEditorCaretRect | undefined) => () => void;

export interface BlockEditorProbeSnapshot {
  readonly focusedBlockId: string | null;
  readonly activeTestId: string | null;
  readonly value: string;
  readonly selection: { readonly start: number; readonly end: number } | null;
  readonly caretBounds: BlockEditorCaretRect | null;
  readonly caretPageBounds: BlockEditorCaretRect | null;
}

export interface BlockEditorTelemetryPatch {
  readonly focusedBlockId?: string | undefined;
  readonly activeTestId?: string | undefined;
  readonly value?: string | undefined;
  readonly selection?: { readonly start: number; readonly end: number } | undefined;
  readonly caretBounds?: BlockEditorCaretRect | undefined;
  readonly caretPageBounds?: BlockEditorCaretRect | undefined;
}

/**
 * The one step a nested block moves right: a list marker or checkbox slot (16px) plus its gap (8px), so a child's
 * marker starts on its parent's text edge. Toggle bodies and list children both use it.
 */
export const childIndentClass = "pl-6";

export function headingTextClass(level: number): string {
  switch (level) {
    case 1:
      return "text-2xl font-bold leading-8";
    case 2:
      return "text-xl font-semibold leading-7";
    default:
      return "text-base font-semibold leading-6";
  }
}

const CARD_LIKE_BLOCKS: ReadonlySet<DocBlock["type"]> = new Set([
  "kpi",
  "table",
  "callout",
  "code",
  "diagram",
  "chart",
  "baseEmbed",
  "media",
  "compare",
  "quote",
  "issueCard",
  "issueList",
  "preview",
  "bookmark",
  "math",
  "columns",
  "toggle",
  "toc",
  "pageBreak",
]);

export function isCardLikeBlock(type: DocBlock["type"]): boolean {
  return CARD_LIKE_BLOCKS.has(type);
}

/** Shared keyboard navigation state (`activeIndex`, clamping, reset on query change, Up/Down/Enter/Escape bindings) for floating doc pickers. */
export function useFloatingListNav<T>(opts: {
  readonly open: () => boolean;
  readonly items: () => readonly T[];
  readonly resetKey: () => string;
  readonly onSelect: (item: T) => void;
  readonly onClose: () => void;
}) {
  const activeIndex = signal(0);

  effect(() => {
    const len = opts.items().length;
    if (len === 0 || untracked(activeIndex) >= len) {
      activeIndex.set(0);
    }
  });

  effect(() => {
    void opts.resetKey();
    activeIndex.set(0);
  });

  const isNavActive = computed(() => opts.open() && opts.items().length > 0);
  effect(() => {
    if (!isNavActive()) return;
    return keymap.bind(
      {
        up: () => {
          const list = untracked(opts.items);
          if (list.length === 0) return;
          activeIndex.set((untracked(activeIndex) - 1 + list.length) % list.length);
        },
        down: () => {
          const list = untracked(opts.items);
          if (list.length === 0) return;
          activeIndex.set((untracked(activeIndex) + 1) % list.length);
        },
        enter: () => {
          const list = untracked(opts.items);
          const chosen = list[untracked(activeIndex)];
          if (chosen !== undefined) opts.onSelect(chosen);
        },
        escape: () => opts.onClose(),
      },
      { when: "always" },
    );
  });

  const isEmptyOpen = computed(() => opts.open() && opts.items().length === 0);
  effect(() => {
    if (!isEmptyOpen()) return;
    return keymap.bind({ escape: () => opts.onClose() }, { when: "always" });
  });

  return activeIndex;
}

export function outerBlockSpacingClass(block: DocBlock, prevBlock?: DocBlock): string {
  if (prevBlock === undefined) {
    return block.type === "heading" ? "mt-1 mb-0.5" : "";
  }
  if (block.type === "heading") {
    switch (block.level) {
      case 1:
        return "mt-5 mb-0.5";
      case 2:
        return "mt-4 mb-0.5";
      default:
        return "mt-3 mb-0.5";
    }
  }
  // Items of one kind in a row read as one list; a bulleted item right after a numbered one starts a new list.
  if (isListItem(block) && isListItem(prevBlock)) {
    return block.type === prevBlock.type ? "mt-0" : "mt-3";
  }
  if (prevBlock.type === "heading") {
    return "mt-1";
  }
  if (CARD_LIKE_BLOCKS.has(block.type) || CARD_LIKE_BLOCKS.has(prevBlock.type)) {
    return "mt-2.5";
  }
  return "mt-1.5";
}

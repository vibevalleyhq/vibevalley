import { signal } from "nsh";

/**
 * What a transient surface is, which decides what a press outside it does:
 * a `floating` one (popover, menu, panel) closes and swallows the press, an `edit` one commits and lets it through,
 * a `selection` one clears and lets it through, a `pane` (a drawer laid out beside the page) ignores it.
 * Escape closes a floating one, cancels an edit, clears a selection, closes a pane.
 */
export type LayerKind = "floating" | "edit" | "selection" | "pane";

export interface LayerSpec {
  readonly kind: LayerKind;
  /** What a test or VDP reads the layer as (`base-cell-edit`, `display-menu`). */
  readonly name: string;
  /** A press landed outside the layer while it was the top one that hears presses; a `pane` has none and lets the layers under it hear them. */
  readonly outside?: (() => void) | undefined;
  /** Escape while it was the top one. */
  readonly escape: () => void;
}

export interface LayerHandle {
  readonly isTop: () => boolean;
  /** Reports a press outside the layer; it acts only when the layer is the top one and the press dismissed no other layer. */
  pressOutside(): boolean;
  /** Reports Escape; it acts only when the layer is the top one. */
  escape(): boolean;
  /** The surface left its transient state: the layer comes off the stack. */
  close(): void;
}

export interface LayerStack {
  open(spec: LayerSpec): LayerHandle;
  /** A layer the platform closed on a press itself (a `Menu` popup): the same press must not dismiss the layer under it. */
  spendPress(): void;
  /** The open layers, bottom first. */
  readonly entries: () => readonly { readonly kind: LayerKind; readonly name: string }[];
}

interface Entry {
  readonly id: number;
  readonly spec: LayerSpec;
}

/**
 * One press reaches every layer's outside sentinel in the same dispatch; the first layer it dismisses spends it, and the
 * sentinels that report it after find it spent until the dispatch is over (`afterDispatch`), so stacked layers close one
 * at a time.
 */
export function createLayerStack(afterDispatch: (fn: () => void) => void = (fn) => void setTimeout(fn, 0)): LayerStack {
  const stack = signal<readonly Entry[]>([]);
  let nextId = 1;
  let spent = false;

  const spendPress = () => {
    if (spent) return;
    spent = true;
    afterDispatch(() => {
      spent = false;
    });
  };

  return {
    open(spec) {
      const entry: Entry = { id: nextId++, spec };
      stack.update((list) => [...list, entry]);
      const isTop = () => {
        const list = stack();
        return list[list.length - 1]?.id === entry.id;
      };
      const isTopHearingPresses = () => {
        const list = stack().filter((e) => e.spec.outside !== undefined);
        return list[list.length - 1]?.id === entry.id;
      };
      return {
        isTop,
        pressOutside() {
          const outside = entry.spec.outside;
          if (outside === undefined || !isTopHearingPresses() || spent) return false;
          spendPress();
          outside();
          return true;
        },
        escape() {
          if (!isTop()) return false;
          entry.spec.escape();
          return true;
        },
        close() {
          stack.update((list) => list.filter((e) => e.id !== entry.id));
        },
      };
    },
    spendPress,
    entries: () => stack().map((e) => ({ kind: e.spec.kind, name: e.spec.name })),
  };
}

/** The app's one stack: every popover, menu, floating panel, inline edit and selection registers here while it is open. */
export const layers = createLayerStack();

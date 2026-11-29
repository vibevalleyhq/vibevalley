import { signal, untracked } from "nsh";

export type Tone = "info" | "bad";

/** One button on a toast: the way back from what the toast reports. */
export interface ToastAction {
  readonly label: string;
  readonly run: () => unknown;
}

export interface ToastOptions {
  /** Puts back what was just done; shows 撤销 and answers ⌘Z while the toast is up. */
  readonly undo?: () => unknown;
  /** Another way back (丢弃, 重新打开…), when undo is not the word. */
  readonly action?: ToastAction;
}

interface Toast {
  readonly id: number;
  readonly text: string;
  readonly tone: Tone;
  readonly action?: ToastAction & { readonly undo: boolean };
}

const list = signal<readonly Toast[]>([]);

export const toasts = {
  get: (): readonly Toast[] => list(),
  update: (fn: (prev: readonly Toast[]) => readonly Toast[]): void => {
    list.set(fn(untracked(list)));
  },
};

/** A plain toast is read in four seconds; one with a way back stays a beat longer so the hand can reach it. */
export const TOAST_MS = 4000;
export const TOAST_ACTION_MS = 5000;

let last = 0;

function drop(id: number) {
  toasts.update((items) => items.filter((t) => t.id !== id));
}

/** A line at the bottom: what happened, or why it did not; with `undo`, the way back for five seconds. */
export function toast(text: string, tone: Tone = "info", options?: ToastOptions) {
  const id = ++last;
  const action = options?.undo
    ? { label: "", run: options.undo, undo: true }
    : options?.action
      ? { label: options.action.label, run: options.action.run, undo: false }
      : undefined;
  toasts.update((items) => [...items, action ? { id, text, tone, action } : { id, text, tone }]);
  setTimeout(() => drop(id), action ? TOAST_ACTION_MS : TOAST_MS);
  return id;
}

/** Runs a toast's way back once and takes the toast down, so a second press cannot undo twice. */
export function runToastAction(id: number) {
  const item = untracked(list).find((t) => t.id === id);
  if (!item?.action) return;
  drop(id);
  void item.action.run();
}

/** The newest toast that can still be undone, for ⌘Z. */
export function latestUndo(): number | undefined {
  const items = list();
  for (let i = items.length - 1; i >= 0; i--) if (items[i]?.action?.undo === true) return items[i]?.id;
  return undefined;
}

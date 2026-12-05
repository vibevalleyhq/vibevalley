import { signal, untracked } from "nsh";

export type Tone = "info" | "bad";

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

/** A toast with a way back stays a beat longer, so the hand can reach it. */
const TOAST_MS = 4000;
const TOAST_ACTION_MS = 5000;
const TOAST_BAD_MS = 6000;
const MAX_VISIBLE_TOASTS = 3;

let last = 0;
const timers = new Map<number, ReturnType<typeof setTimeout>>();

function clearTimer(id: number) {
  const handle = timers.get(id);
  if (handle !== undefined) {
    clearTimeout(handle);
    timers.delete(id);
  }
}

function scheduleDrop(id: number, delayMs: number) {
  clearTimer(id);
  timers.set(
    id,
    setTimeout(() => {
      timers.delete(id);
      drop(id);
    }, delayMs),
  );
}

function drop(id: number) {
  clearTimer(id);
  toasts.update((items) => items.filter((t) => t.id !== id));
}

export function dismissToast(id: number) {
  drop(id);
}

export function pauseToast(id: number) {
  clearTimer(id);
}

export function resumeToast(id: number) {
  const item = untracked(list).find((t) => t.id === id);
  if (!item) return;
  scheduleDrop(id, item.action ? TOAST_ACTION_MS : item.tone === "bad" ? TOAST_BAD_MS : TOAST_MS);
}

export function toast(text: string, tone: Tone = "info", options?: ToastOptions) {
  const id = ++last;
  const action = options?.undo
    ? { label: "", run: options.undo, undo: true }
    : options?.action
      ? { label: options.action.label, run: options.action.run, undo: false }
      : undefined;
  toasts.update((items) => {
    const next = [...items, action ? { id, text, tone, action } : { id, text, tone }];
    if (next.length > MAX_VISIBLE_TOASTS) {
      for (const evicted of next.slice(0, next.length - MAX_VISIBLE_TOASTS)) {
        clearTimer(evicted.id);
      }
      return next.slice(-MAX_VISIBLE_TOASTS);
    }
    return next;
  });
  scheduleDrop(id, action ? TOAST_ACTION_MS : tone === "bad" ? TOAST_BAD_MS : TOAST_MS);
  return id;
}

/** Drops the toast before running it, so a second press cannot undo twice. */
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
